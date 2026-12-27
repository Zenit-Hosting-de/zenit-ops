package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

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
				lcOut := strings.ToLower(string(cOut))
				if !strings.Contains(lcOut, "nothing to commit") && !strings.Contains(lcOut, "nothing added to commit") {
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
	defer e.mu.Unlock()

	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil {
		return nil
	}
	now := time.Now().UTC()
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
	return cloneRun(rt.run)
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
		if syn.Verdict == "CHANGES_REQUESTED" || syn.Verdict == "FAILED" || syn.VerifierVerdict == "CHANGES_REQUESTED" || syn.CriticalFindings > 0 {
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
				lcOut := strings.ToLower(string(cOut))
				if !strings.Contains(lcOut, "nothing to commit") && !strings.Contains(lcOut, "nothing added to commit") {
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
			if repoSt := gitops.Status(ctx, lr.RepoPath); !repoSt.IsGitRepo || !repoSt.Clean {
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
