package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

var prNumberURLRe = regexp.MustCompile(`/(?:pull|pulls|merge_requests)/([0-9]+)(?:[/?#]|$)`)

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
