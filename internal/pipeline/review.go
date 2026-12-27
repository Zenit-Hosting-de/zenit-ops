package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// ReviewRun inspects git diffs across all repos/worktrees touched by a pipeline run in parallel.
func (e *Engine) ReviewRun(ctx context.Context, workspaceID, runID string) (*PipelineReview, error) {
	return e.ReviewRunWithOptions(ctx, workspaceID, runID, false, "")
}

// ReviewRunWithOptions inspects git diffs across non-hub layers of a pipeline run in parallel.
// When statOnly is true, full unified diff bodies are omitted for faster overview responses.
// When layerFilter is non-empty, only the matching layer ID is inspected.
func (e *Engine) ReviewRunWithOptions(ctx context.Context, workspaceID, runID string, statOnly bool, layerFilter string) (*PipelineReview, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	snap := cloneRun(rt.run)
	e.mu.RUnlock()

	filterID := strings.TrimSpace(layerFilter)
	review := &PipelineReview{
		RunID:       snap.ID,
		WorkspaceID: snap.WorkspaceID,
		Ticket:      snap.Ticket,
		Layers:      []gitops.LayerReviewDiff{},
	}

	type reviewTarget struct {
		le        *LayerExecution
		targetDir string
	}
	targets := make([]reviewTarget, 0, len(snap.LayerOrder))
	for _, id := range snap.LayerOrder {
		le := snap.Layers[id]
		if le == nil {
			continue
		}
		if isReadOnlyOrchestrator(le.Role, le.Access) {
			continue
		}
		if (le.Status == StateSkipped || le.Status == StateIdle) && strings.TrimSpace(le.WorktreeRoot) == "" {
			continue
		}
		if isLayerWorktreeCleaned(snap, le) {
			continue
		}
		if filterID != "" && le.LayerID != filterID && id != filterID {
			continue
		}
		targetDir := le.WorkDir
		if targetDir == "" {
			targetDir = le.RepoPath
		}
		targets = append(targets, reviewTarget{le: le, targetDir: targetDir})
	}

	if len(targets) == 0 {
		return review, nil
	}

	diffs := make([]gitops.LayerReviewDiff, len(targets))
	var wg sync.WaitGroup
	wg.Add(len(targets))
	for i, t := range targets {
		i, t := i, t
		go func() {
			defer wg.Done()
			var diff gitops.LayerReviewDiff
			if statOnly {
				diff = inspectReviewDiffStatOnly(ctx, t.targetDir, t.le.BaseBranch)
			} else {
				diff = gitops.InspectReviewDiff(ctx, t.targetDir, t.le.BaseBranch)
			}
			diff.LayerID = t.le.LayerID
			diff.LayerName = t.le.LayerName
			diff.Role = t.le.Role
			diff.RepoPath = t.le.RepoPath
			diff.UsingWorktree = t.le.UsingWorktree
			diff.PRURL = t.le.PRURL
			if diff.Branch == "" {
				diff.Branch = t.le.Branch
			}
			diffs[i] = diff
		}()
	}
	wg.Wait()

	for _, diff := range diffs {
		if diff.HasChanges {
			review.ChangedRepos++
		}
	}
	review.Layers = diffs
	return review, nil
}

func inspectReviewDiffStatOnly(ctx context.Context, workDir, baseBranch string) gitops.LayerReviewDiff {
	out := gitops.LayerReviewDiff{
		WorkDir:      workDir,
		BaseBranch:   strings.TrimSpace(baseBranch),
		ChangedFiles: []gitops.FileChange{},
	}
	if out.BaseBranch != "" && (strings.HasPrefix(out.BaseBranch, "-") || strings.ContainsAny(out.BaseBranch, " \t\r\n\x00")) {
		out.Error = fmt.Sprintf("ungültiger Base-Branch: %q", baseBranch)
		return out
	}

	st := gitops.Status(ctx, workDir)
	if !st.IsGitRepo {
		out.Error = "Kein Git-Repository"
		return out
	}
	out.Branch = st.Branch

	seen := make(map[string]bool)
	for _, f := range st.ChangedFiles {
		if !seen[f.Path] {
			seen[f.Path] = true
			out.ChangedFiles = append(out.ChangedFiles, f)
		}
	}

	compareRef := ""
	if out.BaseBranch != "" && out.BaseBranch != out.Branch {
		if cntOut, err := gitCmd(ctx, workDir, "rev-list", "--count", out.BaseBranch+"..HEAD", "--").Output(); err == nil {
			var n int
			_, _ = fmt.Sscanf(strings.TrimSpace(string(cntOut)), "%d", &n)
			out.CommitCount = n
		}
		if out.CommitCount > 0 {
			compareRef = out.BaseBranch
			if nameStatus, err := gitCmd(ctx, workDir, "diff", "--name-status", out.BaseBranch+"...HEAD", "--").Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(nameStatus)), "\n") {
					fields := strings.Split(line, "\t")
					if len(fields) < 2 {
						continue
					}
					statusCode := strings.TrimSpace(fields[0])
					filePath := strings.TrimSpace(fields[len(fields)-1])
					oldPath := ""
					if len(fields) >= 3 {
						oldPath = strings.TrimSpace(fields[1])
					}
					if filePath != "" && !seen[filePath] {
						seen[filePath] = true
						out.ChangedFiles = append(out.ChangedFiles, gitops.FileChange{
							Status:  statusCode,
							Path:    filePath,
							OldPath: oldPath,
						})
					}
				}
			}
		}
	}

	diffTarget := "HEAD"
	if compareRef != "" {
		diffTarget = compareRef
	}
	if statOut, err := gitCmd(ctx, workDir, "diff", "--stat", diffTarget, "--").Output(); err == nil {
		out.DiffStat = strings.TrimSpace(string(statOut))
	}
	var untracked []string
	for _, f := range st.ChangedFiles {
		if f.Status == "??" || f.Status == "?" {
			untracked = append(untracked, f.Path)
		}
	}
	if len(untracked) > 0 {
		preview := untracked
		extra := ""
		if len(preview) > 3 {
			extra = fmt.Sprintf(" (+%d weitere)", len(preview)-3)
			preview = preview[:3]
		}
		note := fmt.Sprintf(" + %d untracked: %s%s", len(untracked), strings.Join(preview, ", "), extra)
		if out.DiffStat != "" {
			out.DiffStat += "\n" + strings.TrimSpace(note)
		} else {
			out.DiffStat = strings.TrimSpace(note)
		}
	}

	out.HasChanges = len(out.ChangedFiles) > 0 || out.CommitCount > 0 || out.DiffStat != ""
	return out
}

func onlyEphemeralPipelineFilesDirty(files []gitops.FileChange) bool {
	if len(files) == 0 {
		return true
	}
	for _, f := range files {
		p := filepath.ToSlash(strings.TrimSpace(f.Path))
		if p == ".zenit-graph" || strings.HasPrefix(p, ".zenit-graph/") {
			continue
		}
		if strings.HasPrefix(p, "state/done_") && strings.HasSuffix(p, ".md") {
			continue
		}
		return false
	}
	return true
}

// CleanupWorktrees removes all isolated git worktrees created for a pipeline run.
func (e *Engine) CleanupWorktrees(ctx context.Context, workspaceID, runID string) (int, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return 0, errors.New("pipeline run not found")
	}
	if rt.activeCount > 0 {
		e.mu.Unlock()
		return 0, errors.New("cannot cleanup worktrees while layers are still running")
	}
	type target struct {
		layerID string
		repo    string
		wtRoot  string
	}
	var targets []target
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le != nil && le.UsingWorktree && le.WorktreeRoot != "" {
			targets = append(targets, target{layerID: id, repo: le.RepoPath, wtRoot: le.WorktreeRoot})
		}
	}
	e.mu.Unlock()

	removed := 0
	for _, t := range targets {
		if err := gitops.RemoveWorktree(ctx, t.repo, t.wtRoot); err == nil {
			removed++
			e.mu.Lock()
			if curRT, exists := e.runs[runID]; exists {
				if le := curRT.run.Layers[t.layerID]; le != nil {
					le.UsingWorktree = false
					le.WorktreeRoot = ""
					le.WorktreeCleaned = true
					le.WorkDir = ""
				}
				e.persistRunLocked(curRT)
			}
			e.mu.Unlock()
		}
	}
	return removed, nil
}

func gitCommitCmd(ctx context.Context, dir, message string) *exec.Cmd {
	var args []string
	if out, err := gitCmd(ctx, dir, "config", "user.name").Output(); err != nil || strings.TrimSpace(string(out)) == "" {
		args = append(args, "-c", "user.name=Zenit Ops")
	}
	if out, err := gitCmd(ctx, dir, "config", "user.email").Output(); err != nil || strings.TrimSpace(string(out)) == "" {
		args = append(args, "-c", "user.email=zenit-ops@local")
	}
	args = append(args, "commit", "-m", message)
	return gitCmd(ctx, dir, args...)
}

func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(),
		"LC_ALL=C",
		"LANGUAGE=C",
		"GIT_TERMINAL_PROMPT=0",
	)
	return cmd
}

func truncateRunes(s string, maxRunes int, suffix string) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + suffix
}
