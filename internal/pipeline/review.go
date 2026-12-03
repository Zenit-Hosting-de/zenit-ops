package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// ReviewRun inspects git diffs across all repos/worktrees touched by a pipeline run.
func (e *Engine) ReviewRun(ctx context.Context, workspaceID, runID string) (*PipelineReview, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	snap := cloneRun(rt.run)
	e.mu.RUnlock()

	review := &PipelineReview{
		RunID:       snap.ID,
		WorkspaceID: snap.WorkspaceID,
		Ticket:      snap.Ticket,
		Layers:      make([]gitops.LayerReviewDiff, 0, len(snap.LayerOrder)),
	}

	for _, id := range snap.LayerOrder {
		le := snap.Layers[id]
		if le == nil {
			continue
		}
		if isReadOnlyOrchestrator(le.Role, le.Access) {
			continue
		}
		targetDir := le.WorkDir
		if targetDir == "" {
			targetDir = le.RepoPath
		}
		diff := gitops.InspectReviewDiff(ctx, targetDir, le.BaseBranch)
		diff.LayerID = le.LayerID
		diff.LayerName = le.LayerName
		diff.Role = le.Role
		diff.RepoPath = le.RepoPath
		diff.UsingWorktree = le.UsingWorktree
		diff.PRURL = le.PRURL
		if diff.Branch == "" {
			diff.Branch = le.Branch
		}
		if diff.HasChanges {
			review.ChangedRepos++
		}
		review.Layers = append(review.Layers, diff)
	}

	return review, nil
}

// CreateLinkedPRs pushes branches and creates cross-referenced GitHub Pull Requests across all
// changed repos in a pipeline run, ordered so upstream dependencies (e.g. zenit-ui, backend)
// are opened first and linked from downstream PRs (frontend, daemon, workers).
func (e *Engine) CreateLinkedPRs(ctx context.Context, workspaceID, runID string, req CreatePRsRequest) (*LinkedPRsResult, error) {
	review, err := e.ReviewRun(ctx, workspaceID, runID)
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
	e.mu.RUnlock()

	if prFn == nil {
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
		Results: make([]gitops.PRResult, 0, len(ordered)),
	}
	createdURLs := make(map[string]string)

	shortTicket := truncateRunes(strings.TrimSpace(snap.Ticket), 72, "...")
	prefix := strings.TrimSpace(req.TitlePrefix)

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
		if len(createdURLs) > 0 {
			body.WriteString("\n### Verknüpfte Upstream-PRs\n")
			for upID, upURL := range createdURLs {
				fmt.Fprintf(&body, "- `%s`: %s\n", upID, upURL)
			}
		}
		if lr.DiffStat != "" {
			fmt.Fprintf(&body, "\n### Änderungen\n```\n%s\n```\n", lr.DiffStat)
		}

		commitMsg := fmt.Sprintf("feat(%s): %s", lr.LayerID, shortTicket)
		prRes, prErr := prFn(ctx, lr.WorkDir, lr.Branch, title, body.String(), commitMsg, req.Draft)
		prRes.LayerID = lr.LayerID
		if prErr != nil && prRes.Error == "" {
			prRes.Error = prErr.Error()
		}
		if prRes.URL != "" {
			createdURLs[lr.LayerID] = prRes.URL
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

	e.mu.RLock()
	var updatedSnap *PipelineRun
	if curRT, exists := e.runs[runID]; exists {
		updatedSnap = cloneRun(curRT.run)
	}
	e.mu.RUnlock()

	if updatedSnap != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "master",
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Cross-Repo PR-Erstellung abgeschlossen (%d PRs verknüpft)", len(createdURLs)),
			Data:        map[string]any{"pipelineRun": updatedSnap, "prResults": out.Results},
		})
		if len(createdURLs) > 0 {
			e.notifyRunLifecycle(updatedSnap)
		}
	}

	return out, nil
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
					le.WorkDir = le.RepoPath
				}
				e.persistRunLocked(curRT)
			}
			e.mu.Unlock()
		}
	}
	return removed, nil
}

// NewForgePRCreator builds a PRCreator backed by gitforge.Service so multi-repo pipelines
// automatically create Pull Requests on GitHub / GitHub Enterprise and Merge Requests on
// GitLab.com / custom self-hosted GitLab instances, falling back to gitops.CreateLinkedPR when needed.
func NewForgePRCreator(forgeSvc *gitforge.Service) PRCreator {
	if forgeSvc == nil {
		return gitops.CreateLinkedPR
	}
	return func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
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

			commitCmd := gitCmd(ctx, workDir, "commit", "-m", commitMsg)
			if out, err := commitCmd.CombinedOutput(); err != nil {
				if !strings.Contains(strings.ToLower(string(out)), "nothing to commit") {
					res.Error = fmt.Sprintf("git commit fehlgeschlagen: %s", strings.TrimSpace(string(out)))
					return res, err
				}
			}
		}

		pr, err := forgeSvc.CreatePRForWorktree(ctx, workDir, "", res.Branch, title, body, draft)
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
