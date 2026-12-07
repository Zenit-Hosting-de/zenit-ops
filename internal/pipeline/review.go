package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

var prNumberURLRe = regexp.MustCompile(`/(?:pull|pulls|merge_requests)/([0-9]+)(?:[/?#]|$)`)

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

// MergeRunWorktrees merges all changed non-hub layer feature branches locally into their main
// repositories using internal/worktree.MergeIntoMain, auto-committing any uncommitted worktree edits
// first and optionally cleaning up merged worktrees and branches.
func (e *Engine) MergeRunWorktrees(ctx context.Context, ws config.Workspace, runID, strategy string, cleanupAfterMerge bool) ([]PipelineMergeLayerResult, error) {
	strat := strings.ToLower(strings.TrimSpace(strategy))
	if strat == "" {
		strat = "no-ff"
	}
	switch strat {
	case "no-ff", "squash", "ff-only":
	default:
		return nil, fmt.Errorf("ungültige Merge-Strategie %q (erlaubt: no-ff, squash, ff-only)", strategy)
	}

	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != ws.ID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	if rt.activeCount > 0 {
		e.mu.RUnlock()
		return nil, errors.New("cannot merge worktrees while layers are still running")
	}
	snap := cloneRun(rt.run)
	e.mu.RUnlock()

	review, err := e.ReviewRunWithOptions(ctx, ws.ID, runID, true, "")
	if err != nil {
		return nil, err
	}

	shortTicket := truncateRunes(strings.TrimSpace(snap.Ticket), 72, "...")
	results := make([]PipelineMergeLayerResult, 0, len(review.Layers))
	mergedCount := 0

	for _, lr := range review.Layers {
		le := snap.Layers[lr.LayerID]
		res := PipelineMergeLayerResult{
			LayerID:      lr.LayerID,
			LayerName:    lr.LayerName,
			RepoPath:     lr.RepoPath,
			SourceBranch: lr.Branch,
			Strategy:     strat,
		}

		if !lr.HasChanges {
			res.Skipped = true
			res.Message = "Keine Änderungen vorhanden"
			results = append(results, res)
			continue
		}
		// Without a worktree the work dir is the user's main checkout: never stage/commit there.
		if le == nil || !le.UsingWorktree {
			res.Skipped = true
			res.Message = "Kein Worktree aktiv"
			results = append(results, res)
			continue
		}
		if strings.TrimSpace(lr.RepoPath) == "" || strings.TrimSpace(lr.Branch) == "" {
			res.Error = "Repository-Pfad oder Quell-Branch fehlt"
			results = append(results, res)
			continue
		}

		// Commit uncommitted changes in the worktree so worktree.MergeIntoMain merges the complete work,
		// excluding Zenit's ephemeral state/done_*.md and untracked .zenit-graph cache files.
		workDir := strings.TrimSpace(lr.WorkDir)
		if workDir == "" {
			workDir = lr.RepoPath
		}
		forceDirtySource := false
		if st := gitops.Status(ctx, workDir); st.IsGitRepo && !st.Clean {
			commitMsg := fmt.Sprintf("feat(%s): %s", lr.LayerID, shortTicket)
			if addOut, addErr := gitCmd(ctx, workDir, "add", "-A").CombinedOutput(); addErr != nil {
				res.Error = fmt.Sprintf("git add fehlgeschlagen: %s", strings.TrimSpace(string(addOut)))
				results = append(results, res)
				continue
			}
			_ = gitCmd(ctx, workDir, "reset", "HEAD", "--", "state/done_*.md", ".zenit-graph").Run()
			if cOut, cErr := gitCommitCmd(ctx, workDir, commitMsg).CombinedOutput(); cErr != nil {
				if !strings.Contains(strings.ToLower(string(cOut)), "nothing to commit") {
					res.Error = fmt.Sprintf("git commit fehlgeschlagen: %s", strings.TrimSpace(string(cOut)))
					results = append(results, res)
					continue
				}
			}
			if postSt := gitops.Status(ctx, workDir); postSt.IsGitRepo && !postSt.Clean && onlyEphemeralPipelineFilesDirty(postSt.ChangedFiles) {
				forceDirtySource = true
			}
		}

		// Unlink auto-linked dependency symlinks before worktree removal on cleanupAfterMerge.
		if cleanupAfterMerge && le != nil && le.UsingWorktree && le.WorktreeRoot != "" {
			for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules"), filepath.Join("web", "node_modules")} {
				dst := filepath.Join(le.WorktreeRoot, rel)
				if info, lErr := os.Lstat(dst); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
					_ = os.Remove(dst)
				}
			}
		}

		mergeCommitMsg := fmt.Sprintf("Merge pipeline %s (%s): %s", runID, lr.LayerID, shortTicket)
		mRes, mErr := worktree.MergeIntoMain(ctx, lr.RepoPath, lr.Branch, worktree.MergeOptions{
			Strategy:         strat,
			ForceDirtySource: forceDirtySource,
			DeleteAfterMerge: cleanupAfterMerge,
			DeleteBranch:     cleanupAfterMerge,
			CommitMessage:    mergeCommitMsg,
		})
		res.TargetBranch = mRes.TargetBranch
		res.Merged = mRes.Merged
		res.CommitSHA = mRes.CommitSHA
		res.WorktreeDeleted = mRes.WorktreeDeleted
		res.BranchDeleted = mRes.BranchDeleted
		res.Message = mRes.Message
		if mErr != nil {
			res.Error = mErr.Error()
		}
		if mRes.Merged {
			mergedCount++
		}
		if mRes.WorktreeDeleted {
			e.mu.Lock()
			if curRT, exists := e.runs[runID]; exists {
				if curLE := curRT.run.Layers[lr.LayerID]; curLE != nil {
					curLE.UsingWorktree = false
					curLE.WorktreeRoot = ""
					curLE.WorkDir = curLE.RepoPath
				}
				e.persistRunLocked(curRT)
			}
			e.mu.Unlock()
		}
		results = append(results, res)
	}

	if e.bus != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Lokaler Multi-Repo Merge abgeschlossen (%d/%d Ebenen gemergt, Strategie: %s)", mergedCount, len(results), strat),
			Data:        map[string]any{"pipelineRunId": runID, "mergeResults": results, "strategy": strat},
		})
	}

	return results, nil
}

func cleanBranchPatterns(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveAutoMergeConfig(run *PipelineRun) (string, []string) {
	target := DefaultAutoMergeTargetBranch
	var protected []string
	if run != nil {
		if t := strings.TrimSpace(run.AutoMergeTargetBranch); t != "" {
			target = t
		}
		protected = cleanBranchPatterns(run.ProtectedBranches)
	}
	if len(protected) == 0 {
		protected = DefaultProtectedBranches
	}
	return target, protected
}

// isAllowedAutoMergeTarget rejects empty or invalid branch names as well as any branch matching
// a pattern in protected (defaulting to DefaultProtectedBranches) via case-insensitive exact match
// or prefix/* glob (e.g. "release/*", "hotfix/*"). Any other valid branch name is permitted.
func isAllowedAutoMergeTarget(branch string, protected []string) bool {
	if branch == "" || strings.TrimSpace(branch) != branch {
		return false
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") ||
		strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.Contains(branch, "@{") ||
		strings.ContainsAny(branch, " \t\r\n\x00~^:?*[\\") {
		return false
	}
	lb := strings.ToLower(branch)
	if strings.HasPrefix(lb, "refs/") {
		return false
	}

	patterns := cleanBranchPatterns(protected)
	if len(patterns) == 0 {
		patterns = DefaultProtectedBranches
	}
	for _, p := range patterns {
		lp := strings.ToLower(p)
		if lp == "*" {
			return false
		}
		if strings.HasSuffix(lp, "/*") {
			prefix := strings.TrimSuffix(lp, "*")
			if strings.HasPrefix(lb, prefix) {
				return false
			}
			continue
		}
		if lb == lp {
			return false
		}
	}
	return true
}

// hasLocalBranch reports whether repoPath has a local refs/heads/<branch> branch.
func hasLocalBranch(ctx context.Context, repoPath, branch string) bool {
	if strings.TrimSpace(repoPath) == "" || strings.TrimSpace(branch) == "" {
		return false
	}
	return gitCmd(ctx, repoPath, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

// commitsAheadOfBranch returns the number of commits reachable from sourceBranch that are not yet
// in targetBranch (`git rev-list --count <targetBranch>..<sourceBranch>`).
func commitsAheadOfBranch(ctx context.Context, repoPath, targetBranch, sourceBranch string) int {
	repoPath = strings.TrimSpace(repoPath)
	targetBranch = strings.TrimSpace(targetBranch)
	sourceBranch = strings.TrimSpace(sourceBranch)
	if repoPath == "" || targetBranch == "" || sourceBranch == "" || targetBranch == sourceBranch {
		return 0
	}
	out, err := gitCmd(ctx, repoPath, "rev-list", "--count", targetBranch+".."+sourceBranch, "--").Output()
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func formatAutoMergeHistoryMessage(targetBranch string, res PipelineMergeLayerResult) string {
	target := strings.TrimSpace(res.TargetBranch)
	if target == "" {
		target = targetBranch
	}
	if res.Merged {
		sha := strings.TrimSpace(res.CommitSHA)
		if sha != "" {
			return fmt.Sprintf("Auto-Merge nach '%s' erfolgreich (%s → %s, Commit %s)", target, res.SourceBranch, target, sha)
		}
		return fmt.Sprintf("Auto-Merge nach '%s' erfolgreich (%s → %s)", target, res.SourceBranch, target)
	}
	if errMsg := strings.TrimSpace(res.Error); errMsg != "" {
		return fmt.Sprintf("Auto-Merge nach '%s' fehlgeschlagen für %s: %s", targetBranch, res.LayerID, errMsg)
	}
	if res.Skipped {
		reason := strings.TrimSpace(res.Message)
		if reason == "" {
			reason = "übersprungen"
		}
		if strings.HasPrefix(reason, "Auto-Merge") {
			return reason
		}
		return fmt.Sprintf("Auto-Merge nach '%s' übersprungen für %s: %s", targetBranch, res.LayerID, reason)
	}
	msg := strings.TrimSpace(res.Message)
	if msg == "" {
		return fmt.Sprintf("Auto-Merge nach '%s' für %s abgeschlossen", targetBranch, res.LayerID)
	}
	return fmt.Sprintf("Auto-Merge nach '%s' für %s: %s", targetBranch, res.LayerID, msg)
}

func (e *Engine) recordAutoMergeHistory(runID, targetBranch string, results []PipelineMergeLayerResult, topErr error) *PipelineRun {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil {
		e.mu.Unlock()
		return nil
	}
	now := time.Now().UTC()
	status, statusErr := autoMergeOutcome(targetBranch, results, topErr)
	if rt.run.AutoMergeToDevelop {
		rt.run.AutoMergeStatus = status
		rt.run.AutoMergeError = statusErr
	}
	if topErr != nil {
		rt.run.History = append(rt.run.History, TransitionRecord{
			Timestamp: now,
			LayerID:   rt.run.StartLayer,
			State:     StateDone,
			Message:   fmt.Sprintf("Auto-Merge nach '%s' fehlgeschlagen: %v", targetBranch, topErr),
		})
	} else if len(results) == 0 {
		rt.run.History = append(rt.run.History, TransitionRecord{
			Timestamp: now,
			LayerID:   rt.run.StartLayer,
			State:     StateDone,
			Message:   fmt.Sprintf("Auto-Merge nach '%s' übersprungen: Keine geeigneten Worktree-Ebenen vorhanden", targetBranch),
		})
	} else {
		for _, res := range results {
			layerID := strings.TrimSpace(res.LayerID)
			if layerID == "" {
				layerID = rt.run.StartLayer
			}
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: now,
				LayerID:   layerID,
				State:     StateDone,
				Message:   formatAutoMergeHistoryMessage(targetBranch, res),
			})
		}
	}
	rt.run.UpdatedAt = now
	e.persistRunLocked(rt)
	snap := cloneRun(rt.run)
	notify := rt.run.AutoMergeToDevelop
	e.mu.Unlock()
	if notify {
		e.notifyRunLifecycle(snap)
	}
	return snap
}

// autoMergeOutcome condenses merge results into the run's AutoMergeStatus ("merged", "failed", "skipped") and reason.
func autoMergeOutcome(targetBranch string, results []PipelineMergeLayerResult, topErr error) (string, string) {
	if topErr != nil {
		return "failed", topErr.Error()
	}
	if len(results) == 0 {
		return "skipped", "Keine geeigneten Worktree-Ebenen vorhanden"
	}
	var failed, skipped []string
	for _, res := range results {
		switch {
		case strings.TrimSpace(res.Error) != "":
			failed = append(failed, res.LayerID+": "+strings.TrimSpace(res.Error))
		case res.Skipped && strings.HasPrefix(strings.TrimSpace(res.Message), "Auto-Merge übersprungen"):
			// Only skips of repos with changes (target branch missing, dirty checkout) carry this prefix.
			skipped = append(skipped, formatAutoMergeHistoryMessage(targetBranch, res))
		}
	}
	if len(failed) > 0 {
		return "failed", strings.Join(failed, "; ")
	}
	if len(skipped) > 0 {
		return "skipped", strings.Join(skipped, "; ")
	}
	return "merged", ""
}

// AutoMergeRunToDevelop automatically merges completed worktree layer branches into the
// configured local target branch (default "develop") after a pipeline run finishes with RunDone
// and passing review/verifier gates. Protected branches are never touched: repositories without
// the configured local target branch are skipped with a clear log event.
func (e *Engine) AutoMergeRunToDevelop(ctx context.Context, workspaceID, runID string) ([]PipelineMergeLayerResult, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	if rt.activeCount > 0 {
		e.mu.RUnlock()
		return nil, errors.New("cannot auto-merge worktrees while layers are still running")
	}
	if rt.run.Status != RunDone {
		e.mu.RUnlock()
		return nil, fmt.Errorf("auto-merge requires run status DONE, got %s", rt.run.Status)
	}
	if !rt.run.AutoMergeToDevelop || !rt.run.UseWorktrees {
		e.mu.RUnlock()
		return nil, nil
	}
	if syn := rt.run.Synthesis; syn != nil {
		if syn.Verdict == "CHANGES_REQUESTED" || syn.Verdict == "FAILED" || syn.VerifierVerdict == "CHANGES_REQUESTED" || syn.VerifierVerdict == VerifierVerdictUnverified || syn.CriticalFindings > 0 {
			e.mu.RUnlock()
			return nil, fmt.Errorf("auto-merge blocked by review/verifier gate (verdict=%s, verifier=%s, critical=%d)", syn.Verdict, syn.VerifierVerdict, syn.CriticalFindings)
		}
	}
	snap := cloneRun(rt.run)
	e.mu.RUnlock()

	targetBranch, protectedBranches := resolveAutoMergeConfig(snap)
	if !isAllowedAutoMergeTarget(targetBranch, protectedBranches) {
		return nil, fmt.Errorf("auto-merge target %q is not allowed (protected or invalid)", targetBranch)
	}

	review, err := e.ReviewRunWithOptions(ctx, workspaceID, runID, true, "")
	if err != nil {
		return nil, err
	}

	shortTicket := truncateRunes(strings.TrimSpace(snap.Ticket), 72, "...")
	cleanupAfterMerge := !snap.AutoCreatePRs
	results := make([]PipelineMergeLayerResult, 0, len(review.Layers))
	mergedCount := 0
	skippedCount := 0

	for _, lr := range review.Layers {
		le := snap.Layers[lr.LayerID]
		res := PipelineMergeLayerResult{
			LayerID:      lr.LayerID,
			LayerName:    lr.LayerName,
			RepoPath:     lr.RepoPath,
			SourceBranch: lr.Branch,
			TargetBranch: targetBranch,
			Strategy:     "no-ff",
		}

		if le == nil || le.Status != StateDone {
			res.Skipped = true
			res.Message = "Layer ist nicht im Status DONE"
			skippedCount++
			results = append(results, res)
			continue
		}
		if !le.UsingWorktree {
			res.Skipped = true
			res.Message = "Kein Worktree aktiv"
			skippedCount++
			results = append(results, res)
			continue
		}
		if strings.TrimSpace(lr.RepoPath) == "" || strings.TrimSpace(lr.Branch) == "" {
			res.Error = "Repository-Pfad oder Quell-Branch fehlt"
			results = append(results, res)
			continue
		}
		sourceBranch := strings.TrimSpace(lr.Branch)
		if sourceBranch == targetBranch {
			res.Skipped = true
			res.Message = fmt.Sprintf("Quell-Branch entspricht bereits '%s'", targetBranch)
			skippedCount++
			results = append(results, res)
			continue
		}

		// Hard guard: only merge when local refs/heads/<targetBranch> exists. Never touch protected branches.
		if !hasLocalBranch(ctx, lr.RepoPath, targetBranch) {
			msg := fmt.Sprintf("Auto-Merge übersprungen für %s: Ziel-Branch '%s' nicht vorhanden", lr.LayerID, targetBranch)
			res.Skipped = true
			res.TargetBranch = ""
			res.Message = msg
			skippedCount++
			if e.bus != nil {
				e.bus.Publish(bus.Event{
					WorkspaceID: workspaceID,
					Provider:    "pipeline",
					AgentName:   "master",
					RunID:       runID,
					Type:        bus.EventHandoff,
					Message:     msg,
					Data: map[string]any{
						"pipelineRunId":      runID,
						"layerId":            lr.LayerID,
						"autoMergeToDevelop": true,
						"targetBranch":       targetBranch,
						"skipped":            true,
					},
				})
			}
			results = append(results, res)
			continue
		}

		// Also check git rev-list --count <targetBranch>..<sourceBranch> so already-committed
		// clean worktrees are merged even when BaseBranch was unset or differed from targetBranch.
		aheadCount := commitsAheadOfBranch(ctx, lr.RepoPath, targetBranch, sourceBranch)
		if !lr.HasChanges && aheadCount == 0 {
			res.Skipped = true
			res.Message = "Keine Änderungen vorhanden"
			skippedCount++
			results = append(results, res)
			continue
		}

		// Commit uncommitted changes in the worktree before merging into targetBranch,
		// excluding ephemeral Zenit pipeline artifacts.
		workDir := strings.TrimSpace(lr.WorkDir)
		if workDir == "" {
			workDir = lr.RepoPath
		}
		forceDirtySource := false
		if st := gitops.Status(ctx, workDir); st.IsGitRepo && !st.Clean {
			commitMsg := fmt.Sprintf("feat(%s): %s", lr.LayerID, shortTicket)
			if addOut, addErr := gitCmd(ctx, workDir, "add", "-A").CombinedOutput(); addErr != nil {
				res.Error = fmt.Sprintf("git add fehlgeschlagen: %s", strings.TrimSpace(string(addOut)))
				results = append(results, res)
				continue
			}
			_ = gitCmd(ctx, workDir, "reset", "HEAD", "--", "state/done_*.md", ".zenit-graph").Run()
			if cOut, cErr := gitCommitCmd(ctx, workDir, commitMsg).CombinedOutput(); cErr != nil {
				if !strings.Contains(strings.ToLower(string(cOut)), "nothing to commit") {
					res.Error = fmt.Sprintf("git commit fehlgeschlagen: %s", strings.TrimSpace(string(cOut)))
					results = append(results, res)
					continue
				}
			}
			if postSt := gitops.Status(ctx, workDir); postSt.IsGitRepo && !postSt.Clean && onlyEphemeralPipelineFilesDirty(postSt.ChangedFiles) {
				forceDirtySource = true
			}
		}

		// Ensure the repository HEAD is strictly on targetBranch before invoking worktree.MergeIntoMain.
		headOut, headErr := gitCmd(ctx, lr.RepoPath, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if headErr != nil {
			res.Error = fmt.Sprintf("Aktueller Branch konnte nicht ermittelt werden: %v", headErr)
			results = append(results, res)
			continue
		}
		prevBranch := strings.TrimSpace(string(headOut))
		switchedFrom := ""
		if prevBranch != targetBranch {
			if repoSt := gitops.Status(ctx, lr.RepoPath); !repoSt.IsGitRepo || hasTrackedChanges(repoSt.ChangedFiles) {
				res.Skipped = true
				res.Message = fmt.Sprintf("Auto-Merge übersprungen für %s: Haupt-Repository auf %q ist nicht sauber", lr.LayerID, prevBranch)
				skippedCount++
				results = append(results, res)
				continue
			}
			if coOut, coErr := gitCmd(ctx, lr.RepoPath, "checkout", targetBranch).CombinedOutput(); coErr != nil {
				res.Error = fmt.Sprintf("Checkout auf '%s' fehlgeschlagen: %s", targetBranch, strings.TrimSpace(string(coOut)))
				results = append(results, res)
				continue
			}
			switchedFrom = prevBranch
		}

		// Final strict target verification immediately prior to merge.
		verifyOut, verifyErr := gitCmd(ctx, lr.RepoPath, "rev-parse", "--abbrev-ref", "HEAD").Output()
		verifiedHead := strings.TrimSpace(string(verifyOut))
		if verifyErr != nil || verifiedHead != targetBranch || !isAllowedAutoMergeTarget(verifiedHead, protectedBranches) {
			if switchedFrom != "" {
				_ = gitCmd(ctx, lr.RepoPath, "checkout", switchedFrom).Run()
			}
			res.Error = fmt.Sprintf("Auto-Merge blockiert für %s: Ziel-Branch %q ist nicht erlaubt (erwartet '%s')", lr.LayerID, verifiedHead, targetBranch)
			results = append(results, res)
			continue
		}

		if cleanupAfterMerge && le.WorktreeRoot != "" {
			for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules"), filepath.Join("web", "node_modules")} {
				dst := filepath.Join(le.WorktreeRoot, rel)
				if info, lErr := os.Lstat(dst); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
					_ = os.Remove(dst)
				}
			}
		}

		mergeCommitMsg := fmt.Sprintf("Merge pipeline %s (%s) into %s: %s", runID, lr.LayerID, targetBranch, shortTicket)
		mRes, mErr := worktree.MergeIntoMain(ctx, lr.RepoPath, lr.Branch, worktree.MergeOptions{
			Strategy:         "no-ff",
			ForceDirtySource: forceDirtySource,
			DeleteAfterMerge: cleanupAfterMerge,
			DeleteBranch:     cleanupAfterMerge,
			CommitMessage:    mergeCommitMsg,
		})

		if switchedFrom != "" {
			_ = gitCmd(ctx, lr.RepoPath, "checkout", switchedFrom).Run()
		}

		res.TargetBranch = mRes.TargetBranch
		res.Merged = mRes.Merged
		res.CommitSHA = mRes.CommitSHA
		res.WorktreeDeleted = mRes.WorktreeDeleted
		res.BranchDeleted = mRes.BranchDeleted
		res.Message = mRes.Message
		if mErr != nil {
			res.Error = mErr.Error()
		}
		if mRes.Merged {
			mergedCount++
		}
		if mRes.WorktreeDeleted {
			e.mu.Lock()
			if curRT, exists := e.runs[runID]; exists {
				if curLE := curRT.run.Layers[lr.LayerID]; curLE != nil {
					curLE.UsingWorktree = false
					curLE.WorktreeRoot = ""
					curLE.WorkDir = curLE.RepoPath
				}
				e.persistRunLocked(curRT)
			}
			e.mu.Unlock()
		}
		results = append(results, res)
	}

	updatedSnap := e.recordAutoMergeHistory(runID, targetBranch, results, nil)

	if e.bus != nil {
		data := map[string]any{
			"pipelineRunId":      runID,
			"autoMergeToDevelop": true,
			"targetBranch":       targetBranch,
			"mergeResults":       results,
			"mergedCount":        mergedCount,
			"skippedCount":       skippedCount,
		}
		if updatedSnap != nil {
			data["pipelineRun"] = updatedSnap
		}
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Auto-Merge nach '%s' abgeschlossen (%d gemergt, %d übersprungen von %d Ebenen)", targetBranch, mergedCount, skippedCount, len(results)),
			Data:        data,
		})
	}

	return results, nil
}

func (e *Engine) autoMergeRunToDevelop(workspaceID, runID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	targetBranch := DefaultAutoMergeTargetBranch
	e.mu.RLock()
	if rt, ok := e.runs[runID]; ok && rt != nil && rt.run != nil {
		targetBranch, _ = resolveAutoMergeConfig(rt.run)
	}
	e.mu.RUnlock()

	if _, err := e.AutoMergeRunToDevelop(ctx, workspaceID, runID); err != nil {
		updatedSnap := e.recordAutoMergeHistory(runID, targetBranch, nil, err)
		if e.bus != nil {
			data := map[string]any{
				"pipelineRunId":      runID,
				"autoMergeToDevelop": true,
				"targetBranch":       targetBranch,
				"error":              err.Error(),
			}
			if updatedSnap != nil {
				data["pipelineRun"] = updatedSnap
			}
			e.bus.Publish(bus.Event{
				WorkspaceID: workspaceID,
				Provider:    "pipeline",
				AgentName:   "master",
				RunID:       runID,
				Type:        bus.EventHandoff,
				Message:     fmt.Sprintf("Auto-Merge nach '%s' fehlgeschlagen: %v", targetBranch, err),
				Data:        data,
			})
		}
	}
}

type createdPREntry struct {
	layerID   string
	layerName string
	workDir   string
	url       string
}

// CreateLinkedPRs pushes branches and creates cross-referenced GitHub/GitLab Pull/Merge Requests
// across all changed repos in a pipeline run, ordered so upstream dependencies (e.g. zenit-ui, backend)
// are opened first and linked from downstream PRs (frontend, daemon, workers).
// When req.DryRun is true, it returns planned PR preview metadata without pushing or creating any PRs.
func (e *Engine) CreateLinkedPRs(ctx context.Context, workspaceID, runID string, req CreatePRsRequest) (*LinkedPRsResult, error) {
	review, err := e.ReviewRunWithOptions(ctx, workspaceID, runID, true, "")
	if err != nil {
		return nil, err
	}

	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	snap := cloneRun(rt.run)
	prFn := e.prCreator
	customPRCreator := e.customPRCreator
	forgeSvc := e.forgeSvc
	backlinker := e.prBacklinker
	layerCfgs := make(map[string]config.LayerConfig, len(rt.layerConfigs))
	for k, v := range rt.layerConfigs {
		layerCfgs[k] = v
	}
	if e.store != nil {
		if ws, found := e.store.GetWorkspace(workspaceID); found {
			for _, lc := range ws.Layers {
				layerCfgs[lc.ID] = lc
			}
		}
	}
	e.mu.RUnlock()

	if !req.DryRun && prFn == nil {
		return nil, errors.New("PR creator not configured")
	}

	filterSet := make(map[string]bool)
	for _, id := range req.LayerIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			filterSet[trimmed] = true
		}
	}

	// Order upstream layers first (ui-lib, backend, then frontend/daemon/worker/other)
	ordered := make([]gitops.LayerReviewDiff, 0, len(review.Layers))
	roleRank := func(role string) int {
		switch strings.ToLower(strings.TrimSpace(role)) {
		case "ui-lib":
			return 0
		case "backend":
			return 1
		case "daemon", "worker", "service":
			return 2
		case "frontend":
			return 3
		default:
			return 4
		}
	}
	for _, lr := range review.Layers {
		if len(filterSet) > 0 && !filterSet[lr.LayerID] {
			continue
		}
		ordered = append(ordered, lr)
	}
	for i := 0; i < len(ordered); i++ {
		for j := i + 1; j < len(ordered); j++ {
			if roleRank(ordered[j].Role) < roleRank(ordered[i].Role) {
				ordered[i], ordered[j] = ordered[j], ordered[i]
			}
		}
	}

	out := &LinkedPRsResult{
		RunID:   runID,
		DryRun:  req.DryRun,
		Results: make([]gitops.PRResult, 0, len(ordered)),
	}
	if req.DryRun {
		out.Preview = make([]PRPreviewItem, 0, len(ordered))
	}

	var createdEntries []createdPREntry
	createdURLs := make(map[string]string)

	shortTicket := truncateRunes(strings.TrimSpace(snap.Ticket), 72, "...")
	prefix := strings.TrimSpace(req.TitlePrefix)

	// Precompute planned changed layer titles for dry-run cross-link preview.
	var plannedChanged []string
	if req.DryRun {
		for _, lr := range ordered {
			if lr.HasChanges {
				plannedChanged = append(plannedChanged, lr.LayerID)
			}
		}
	}

	for _, lr := range ordered {
		if !lr.HasChanges {
			out.Results = append(out.Results, gitops.PRResult{
				LayerID:  lr.LayerID,
				RepoPath: lr.RepoPath,
				Branch:   lr.Branch,
				Skipped:  true,
				Message:  "Keine Änderungen vorhanden",
			})
			continue
		}

		title := fmt.Sprintf("[%s] %s", lr.LayerName, shortTicket)
		if prefix != "" {
			title = fmt.Sprintf("%s [%s] %s", prefix, lr.LayerName, shortTicket)
		}

		le := snap.Layers[lr.LayerID]
		var body strings.Builder
		fmt.Fprintf(&body, "## Zenit Ops Multi-Repo Pipeline (`%s`)\n\n", runID)
		fmt.Fprintf(&body, "- **Ebene / Rolle:** `%s` (%s)\n", lr.LayerName, lr.Role)
		fmt.Fprintf(&body, "- **Ticket:** %s\n", snap.Ticket)
		if le != nil && le.Summary != "" {
			fmt.Fprintf(&body, "- **Zusammenfassung:** %s\n", le.Summary)
		}
		if le != nil && le.HookStatus != "" {
			fmt.Fprintf(&body, "- **postHook:** `%s`\n", le.HookStatus)
		}
		if req.DryRun && len(plannedChanged) > 1 {
			body.WriteString("\n### Geplante verknüpfte PRs\n")
			for _, otherID := range plannedChanged {
				if otherID != lr.LayerID {
					fmt.Fprintf(&body, "- `%s`: *(wird beim Live-Lauf verknüpft)*\n", otherID)
				}
			}
		} else if len(createdEntries) > 0 {
			body.WriteString("\n### Verknüpfte Upstream-PRs\n")
			for _, entry := range createdEntries {
				fmt.Fprintf(&body, "- `%s`: %s\n", entry.layerID, entry.url)
			}
		}
		if lr.DiffStat != "" {
			fmt.Fprintf(&body, "\n### Änderungen\n```\n%s\n```\n", lr.DiffStat)
		}

		commitMsg := fmt.Sprintf("feat(%s): %s", lr.LayerID, shortTicket)

		if req.DryRun {
			changedFiles := make([]string, 0, len(lr.ChangedFiles))
			for _, f := range lr.ChangedFiles {
				changedFiles = append(changedFiles, fmt.Sprintf("[%s] %s", f.Status, f.Path))
			}
			out.Preview = append(out.Preview, PRPreviewItem{
				LayerID:      lr.LayerID,
				LayerName:    lr.LayerName,
				Role:         lr.Role,
				RepoPath:     lr.RepoPath,
				Branch:       lr.Branch,
				BaseBranch:   lr.BaseBranch,
				Title:        title,
				Body:         body.String(),
				CommitMsg:    commitMsg,
				Draft:        req.Draft,
				ChangedFiles: changedFiles,
				CommitCount:  lr.CommitCount,
				DiffStat:     lr.DiffStat,
			})
			out.Results = append(out.Results, gitops.PRResult{
				LayerID:  lr.LayerID,
				RepoPath: lr.RepoPath,
				Branch:   lr.Branch,
				Title:    title,
				Created:  false,
				Skipped:  false,
				Message:  "Dry-Run Vorschau (kein Push / kein PR erstellt)",
			})
			continue
		}

		layerCfg := layerCfgs[lr.LayerID]
		autoMergeWhenGreen := layerCfg.AutoMergeWhenGreen ||
			strings.EqualFold(strings.TrimSpace(layerCfg.DeployMode), "gitlab-ci") ||
			snap.AutoMergeToDevelop
		if req.AutoMergeWhenGreen != nil {
			autoMergeWhenGreen = *req.AutoMergeWhenGreen
		}

		var prRes gitops.PRResult
		var prErr error
		targetBranch := strings.TrimSpace(layerCfg.TargetBranch)
		if !customPRCreator && forgeSvc != nil && targetBranch != "" {
			prRes, prErr = createForgePRWithTarget(ctx, forgeSvc, lr.WorkDir, targetBranch, lr.Branch, title, body.String(), commitMsg, req.Draft)
		} else {
			prRes, prErr = prFn(ctx, lr.WorkDir, lr.Branch, title, body.String(), commitMsg, req.Draft)
		}
		prRes.LayerID = lr.LayerID
		if prErr != nil && prRes.Error == "" {
			prRes.Error = prErr.Error()
		}
		if prRes.URL != "" && !req.Draft && autoMergeWhenGreen && !customPRCreator && forgeSvc != nil {
			if prNum, okNum := parsePRNumberFromURL(prRes.URL); okNum {
				if amErr := forgeSvc.EnableAutoMergeForPR(ctx, lr.WorkDir, prNum, true); amErr == nil {
					if prRes.Message != "" {
						prRes.Message += " · Auto-Merge aktiv (bei grüner CI)"
					} else {
						prRes.Message = "Auto-Merge aktiv (bei grüner CI)"
					}
				} else {
					prRes.Message = strings.TrimSpace(prRes.Message + fmt.Sprintf(" (Auto-Merge Warnung: %v)", amErr))
				}
			}
		}
		if prRes.URL != "" {
			createdURLs[lr.LayerID] = prRes.URL
			createdEntries = append(createdEntries, createdPREntry{
				layerID:   lr.LayerID,
				layerName: lr.LayerName,
				workDir:   lr.WorkDir,
				url:       prRes.URL,
			})
			e.mu.Lock()
			if curRT, exists := e.runs[runID]; exists {
				if curLE, ok := curRT.run.Layers[lr.LayerID]; ok {
					curLE.PRURL = prRes.URL
				}
				e.persistRunLocked(curRT)
			}
			e.mu.Unlock()
		}
		out.Results = append(out.Results, prRes)
	}

	if req.DryRun {
		return out, nil
	}

	// Best-effort non-fatal back-link pass: add downstream PR links onto earlier upstream PRs.
	if len(createdEntries) > 1 {
		var linkComment strings.Builder
		fmt.Fprintf(&linkComment, "### Verknüpfte Multi-Repo PRs (Zenit Ops Pipeline `%s`)\n", runID)
		for _, entry := range createdEntries {
			fmt.Fprintf(&linkComment, "- **%s** (`%s`): %s\n", entry.layerName, entry.layerID, entry.url)
		}
		commentBody := linkComment.String()

		// Comment on all upstream PRs created before the final PR so every PR has the complete cross-link set.
		for _, entry := range createdEntries[:len(createdEntries)-1] {
			_ = postPRBacklinkBestEffort(ctx, entry.workDir, entry.url, commentBody, backlinker, forgeSvc, customPRCreator)
		}
	}

	e.mu.RLock()
	var updatedSnap *PipelineRun
	if curRT, exists := e.runs[runID]; exists {
		updatedSnap = snapshotRunLocked(curRT)
	}
	e.mu.RUnlock()

	if updatedSnap != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Cross-Repo PR-Erstellung abgeschlossen (%d PRs verknüpft)", len(createdURLs)),
			Data:        map[string]any{"pipelineRun": updatedSnap, "prResults": out.Results},
		})
		if len(createdURLs) > 0 {
			e.notifyRunLifecycle(updatedSnap)
		}
	}

	if len(createdEntries) > 0 {
		e.autoReviewCreatedPRsAsync(workspaceID, runID, createdEntries)
	}

	return out, nil
}

func postPRBacklinkBestEffort(
	ctx context.Context,
	workDir, prURL, commentBody string,
	backlinker PRBacklinker,
	forgeSvc *gitforge.Service,
	customPRCreator bool,
) error {
	if strings.TrimSpace(prURL) == "" || strings.TrimSpace(commentBody) == "" {
		return nil
	}
	if backlinker != nil {
		return backlinker(ctx, workDir, prURL, commentBody)
	}
	if forgeSvc != nil {
		num, ok := parsePRNumberFromURL(prURL)
		if !ok {
			return nil
		}
		client, detected, err := forgeSvc.ResolveClient(ctx, workDir, "", "")
		if err != nil || client == nil || strings.TrimSpace(detected.FullPath) == "" {
			return nil
		}
		commentCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return client.CommentPullRequest(commentCtx, detected.FullPath, num, commentBody)
	}
	if customPRCreator {
		return nil
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return nil
	}
	if !strings.Contains(strings.ToLower(prURL), "/pull/") {
		return nil
	}
	ghCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ghCtx, "gh", "pr", "comment", prURL, "--body", commentBody)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1")
	return cmd.Run()
}

func parsePRNumberFromURL(rawURL string) (int, bool) {
	m := prNumberURLRe.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// hasTrackedChanges ignores untracked files (Zenit's own .zenit-graph/ cache in the user's checkout):
// git checkout/merge refuse to overwrite them anyway.
func hasTrackedChanges(files []gitops.FileChange) bool {
	for _, f := range files {
		if !f.Untracked {
			return true
		}
	}
	return false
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
		if err := commitWIPIfDirty(ctx, t.wtRoot, runID, t.layerID); err != nil {
			continue
		}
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
	if e.store != nil {
		// os.Remove only deletes an empty dir, so a run dir still holding a kept worktree survives.
		_ = os.Remove(filepath.Join(e.store.DataDir(), "worktrees", runID))
	}
	return removed, nil
}

// commitWIPIfDirty commits uncommitted worktree edits to the layer branch so a forced
// worktree removal never discards work.
func commitWIPIfDirty(ctx context.Context, dir, runID, layerID string) error {
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo || st.Clean || onlyEphemeralPipelineFilesDirty(st.ChangedFiles) {
		return nil
	}
	if out, err := gitCmd(ctx, dir, "add", "-A").CombinedOutput(); err != nil {
		return fmt.Errorf("git add: %s", strings.TrimSpace(string(out)))
	}
	_ = gitCmd(ctx, dir, "reset", "-q", "HEAD", "--", "state/done_*.md", ".zenit-graph").Run()
	msg := fmt.Sprintf("wip(%s): uncommitted work before worktree cleanup (pipeline %s)", layerID, runID)
	if out, err := gitCommitCmd(ctx, dir, msg).CombinedOutput(); err != nil && !strings.Contains(strings.ToLower(string(out)), "nothing to commit") {
		return fmt.Errorf("git commit: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// NewForgePRCreator builds a PRCreator backed by gitforge.Service so multi-repo pipelines
// automatically create Pull Requests on GitHub / GitHub Enterprise and Merge Requests on
// GitLab.com / custom self-hosted GitLab instances, falling back to gitops.CreateLinkedPR when needed.
func NewForgePRCreator(forgeSvc *gitforge.Service) PRCreator {
	if forgeSvc == nil {
		return gitops.CreateLinkedPR
	}
	return func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		return createForgePRWithTarget(ctx, forgeSvc, workDir, "", branch, title, body, commitMsg, draft)
	}
}

func createForgePRWithTarget(ctx context.Context, forgeSvc *gitforge.Service, workDir, targetBranch, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
	res := gitops.PRResult{
		RepoPath: workDir,
		Branch:   branch,
		Title:    title,
	}
	st := gitops.Status(ctx, workDir)
	if !st.IsGitRepo {
		res.Error = "Kein Git-Repository"
		return res, fmt.Errorf("not a git repository: %s", workDir)
	}
	if res.Branch == "" {
		res.Branch = st.Branch
	}

	// Detect whether this repository points to a GitHub/GitLab (or custom) forge
	detected := forgeSvc.DetectRepo(ctx, workDir)
	if !detected.Detected {
		return gitops.CreateLinkedPR(ctx, workDir, res.Branch, title, body, commitMsg, draft)
	}

	// Commit uncommitted worktree changes before pushing
	if !st.Clean {
		if strings.TrimSpace(commitMsg) == "" {
			commitMsg = title
		}
		addCmd := gitCmd(ctx, workDir, "add", "-A")
		if out, err := addCmd.CombinedOutput(); err != nil {
			res.Error = fmt.Sprintf("git add fehlgeschlagen: %s", strings.TrimSpace(string(out)))
			return res, err
		}
		resetCmd := gitCmd(ctx, workDir, "reset", "HEAD", "--", "state/done_*.md")
		_ = resetCmd.Run()

		commitCmd := gitCommitCmd(ctx, workDir, commitMsg)
		if out, err := commitCmd.CombinedOutput(); err != nil {
			if !strings.Contains(strings.ToLower(string(out)), "nothing to commit") {
				res.Error = fmt.Sprintf("git commit fehlgeschlagen: %s", strings.TrimSpace(string(out)))
				return res, err
			}
		}
	}

	// Skip creating a redundant MR if the branch is already completely merged into origin/<targetBranch>.
	if tb := strings.TrimSpace(targetBranch); tb != "" && !strings.HasPrefix(tb, "-") && !strings.ContainsAny(tb, " \t\r\n\x00") {
		if cntOut, err := gitCmd(ctx, workDir, "rev-list", "--count", "origin/"+tb+"..HEAD", "--").Output(); err == nil {
			var ahead int
			_, _ = fmt.Sscanf(strings.TrimSpace(string(cntOut)), "%d", &ahead)
			if ahead == 0 {
				res.Skipped = true
				res.Message = fmt.Sprintf("Branch %s ist bereits in %s gemerged — kein neuer MR nötig", res.Branch, tb)
				return res, nil
			}
		}
	}

	pr, err := forgeSvc.CreatePRForWorktree(ctx, workDir, targetBranch, res.Branch, title, body, draft)
	if err != nil {
		// For standard github.com without a configured PAT, fall back to `gh` CLI
		if detected.Provider == gitforge.ProviderGitHub && strings.Contains(strings.ToLower(detected.BaseURL), "github.com") {
			return gitops.CreateLinkedPR(ctx, workDir, res.Branch, title, body, commitMsg, draft)
		}
		res.Error = err.Error()
		return res, err
	}

	res.URL = pr.URL
	res.Created = true
	hostLabel := detected.InstanceName
	if hostLabel == "" {
		hostLabel = detected.BaseURL
	}
	if detected.Provider == gitforge.ProviderGitLab {
		res.Message = fmt.Sprintf("GitLab Merge Request !%d (%s) erstellt", pr.Number, hostLabel)
	} else {
		res.Message = fmt.Sprintf("GitHub Pull Request #%d (%s) erstellt", pr.Number, hostLabel)
	}
	return res, nil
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
