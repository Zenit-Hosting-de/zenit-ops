package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	maxPersistedPRReviews = 100
	prReviewDiffBudget    = 24000
	prReviewTimeoutSec    = 360
)

// PRReviewFinding describes a single issue or suggestion produced by the AI MR/PR reviewer.
type PRReviewFinding struct {
	Severity   string `json:"severity"` // "critical" | "warning" | "info"
	File       string `json:"file,omitempty"`
	Line       int    `json:"line,omitempty"`
	Title      string `json:"title,omitempty"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// PRReviewReport stores the structured result of an AI review of a GitLab MR or GitHub PR.
type PRReviewReport struct {
	ID               string            `json:"id"`
	WorkspaceID      string            `json:"workspaceId"`
	LayerID          string            `json:"layerId,omitempty"`
	LayerName        string            `json:"layerName,omitempty"`
	ForgeProvider    string            `json:"forgeProvider"` // "gitlab" | "github"
	InstanceID       string            `json:"instanceId,omitempty"`
	RepoFullPath     string            `json:"repoFullPath"`
	PRNumber         int               `json:"prNumber"`
	PRTitle          string            `json:"prTitle"`
	PRURL            string            `json:"prUrl"`
	Author           string            `json:"author,omitempty"`
	SourceBranch     string            `json:"sourceBranch,omitempty"`
	TargetBranch     string            `json:"targetBranch,omitempty"`
	HeadSHA          string            `json:"headSha,omitempty"`
	Source           string            `json:"source"` // "pipeline" | "external"
	PipelineRunID    string            `json:"pipelineRunId,omitempty"`
	ReviewProvider   string            `json:"reviewProvider"`
	ReviewModel      string            `json:"reviewModel,omitempty"`
	ReviewEffort     string            `json:"reviewEffort,omitempty"`
	Verdict          string            `json:"verdict"` // "PASS" | "CHANGES_REQUESTED" | "COMMENT"
	Summary          string            `json:"summary"`
	Findings         []PRReviewFinding `json:"findings"`
	CriticalCount    int               `json:"criticalCount"`
	WarningCount     int               `json:"warningCount"`
	PostedToForge    bool              `json:"postedToForge"`
	ForgeReviewState string            `json:"forgeReviewState,omitempty"`
	PostError        string            `json:"postError,omitempty"`
	DurationSec      float64           `json:"durationSec"`
	CostUSD          float64           `json:"costUsd,omitempty"`
	ReviewedAt       time.Time         `json:"reviewedAt"`
}

// WorkspaceOpenPR enriches an open GitLab MR or GitHub PR with workspace layer metadata
// and its latest AI review status.
type WorkspaceOpenPR struct {
	gitforge.PullRequest
	LayerID       string          `json:"layerId,omitempty"`
	LayerName     string          `json:"layerName,omitempty"`
	RepoPath      string          `json:"repoPath,omitempty"`
	InstanceID    string          `json:"instanceId,omitempty"`
	RepoFullPath  string          `json:"repoFullPath"`
	IsPipelinePR  bool            `json:"isPipelinePr"`
	IsExternal    bool            `json:"isExternal"`
	LastReview    *PRReviewReport `json:"lastReview,omitempty"`
	NeedsReReview bool            `json:"needsReReview"`
}

// ReviewForgePRRequest configures an on-demand or automatic AI review of a single PR/MR.
type ReviewForgePRRequest struct {
	LayerID          string `json:"layerId,omitempty"`
	RepoPath         string `json:"repoPath,omitempty"`
	InstanceID       string `json:"instanceId,omitempty"`
	RepoFullPath     string `json:"repoFullPath,omitempty"`
	PRNumber         int    `json:"prNumber"`
	Source           string `json:"source,omitempty"` // "pipeline" | "external"
	PipelineRunID    string `json:"pipelineRunId,omitempty"`
	ProviderOverride string `json:"provider,omitempty"`
	ModelOverride    string `json:"model,omitempty"`
	EffortOverride   string `json:"effort,omitempty"`
	PostComment      *bool  `json:"postComment,omitempty"`
	AutoApprove      *bool  `json:"autoApprove,omitempty"`
}

// BatchReviewPRsRequest configures batch AI review across open MRs/PRs in a workspace.
type BatchReviewPRsRequest struct {
	OnlyExternal   bool   `json:"onlyExternal,omitempty"`
	OnlyUnreviewed *bool  `json:"onlyUnreviewed,omitempty"`
	LayerID        string `json:"layerId,omitempty"`
	MaxCount       int    `json:"maxCount,omitempty"`
}

// BatchReviewPRsResult summarizes a batch PR/MR review run.
type BatchReviewPRsResult struct {
	Reviewed int               `json:"reviewed"`
	Skipped  int               `json:"skipped"`
	Failed   int               `json:"failed"`
	Reports  []*PRReviewReport `json:"reports"`
	Errors   []string          `json:"errors,omitempty"`
}

var prReviewStoreMu sync.Mutex

func (e *Engine) prReviewStorePath(workspaceID string) string {
	if e.store == nil || strings.TrimSpace(e.store.DataDir()) == "" {
		return ""
	}
	safe := sanitizeFileToken(workspaceID)
	if safe == "" {
		return ""
	}
	return filepath.Join(e.store.DataDir(), "pipelines", "pr-reviews", safe+".json")
}

// ListPRReviews returns persisted AI PR/MR review reports for a workspace (newest first).
func (e *Engine) ListPRReviews(workspaceID string) []PRReviewReport {
	path := e.prReviewStorePath(workspaceID)
	if path == "" {
		return []PRReviewReport{}
	}
	prReviewStoreMu.Lock()
	defer prReviewStoreMu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return []PRReviewReport{}
	}
	var reports []PRReviewReport
	if err := json.Unmarshal(raw, &reports); err != nil {
		return []PRReviewReport{}
	}
	if reports == nil {
		return []PRReviewReport{}
	}
	return reports
}

func (e *Engine) appendPRReviewReport(report PRReviewReport) {
	path := e.prReviewStorePath(report.WorkspaceID)
	if path == "" {
		return
	}
	prReviewStoreMu.Lock()
	defer prReviewStoreMu.Unlock()

	var existing []PRReviewReport
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	out := make([]PRReviewReport, 0, len(existing)+1)
	out = append(out, report)
	out = append(out, existing...)
	if len(out) > maxPersistedPRReviews {
		out = out[:maxPersistedPRReviews]
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "pr-review-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Rename(tmpPath, path)
}

// ListWorkspaceOpenPRs scans all repositories/layers in a workspace in parallel and returns
// all open GitLab MRs & GitHub PRs, tagged with whether they were created by a pipeline or
// by external team members, plus their latest AI review status.
func (e *Engine) ListWorkspaceOpenPRs(ctx context.Context, ws config.Workspace) ([]WorkspaceOpenPR, error) {
	e.mu.RLock()
	forgeSvc := e.forgeSvc
	knownPipelineURLs := make(map[string]bool)
	for _, rt := range e.runs {
		if rt == nil || rt.run == nil || rt.run.WorkspaceID != ws.ID {
			continue
		}
		for _, le := range rt.run.Layers {
			if le != nil && strings.TrimSpace(le.PRURL) != "" {
				knownPipelineURLs[strings.TrimSpace(le.PRURL)] = true
			}
		}
	}
	e.mu.RUnlock()

	if forgeSvc == nil {
		return nil, errors.New("Git-Forge-Service ist nicht konfiguriert")
	}

	detectedList := forgeSvc.DetectWorkspace(ctx, ws)
	history := e.ListPRReviews(ws.ID)
	latestByKey := make(map[string]*PRReviewReport, len(history))
	for i := range history {
		rep := history[i]
		key := fmt.Sprintf("%s#%d", strings.ToLower(strings.TrimSpace(rep.RepoFullPath)), rep.PRNumber)
		if _, exists := latestByKey[key]; !exists {
			copyRep := rep
			latestByKey[key] = &copyRep
		}
	}

	// Collect known layer autoBranchPrefixes to recognize pipeline-created branches.
	prefixes := []string{"feat/zenit-", "zenit-ops/", "pipe-"}
	for _, l := range ws.Layers {
		if p := strings.TrimSpace(l.AutoBranchPrefix); p != "" {
			prefixes = append(prefixes, p)
		}
	}

	// Deduplicate repos by (instanceId, fullPath) so multi-layer workspaces pointing at the same repo don't duplicate PRs.
	type repoTarget struct {
		detected gitforge.DetectedForgeRepo
	}
	seenRepo := make(map[string]bool)
	var targets []repoTarget
	for _, d := range detectedList {
		if !d.Detected || strings.TrimSpace(d.FullPath) == "" {
			continue
		}
		rk := strings.ToLower(strings.TrimSpace(d.InstanceID) + "|" + strings.TrimSpace(d.FullPath))
		if seenRepo[rk] {
			continue
		}
		seenRepo[rk] = true
		targets = append(targets, repoTarget{detected: d})
	}

	var mu sync.Mutex
	var out []WorkspaceOpenPR
	var wg sync.WaitGroup
	for _, tgt := range targets {
		tgt := tgt
		wg.Add(1)
		go func() {
			defer wg.Done()
			reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			client, det, err := forgeSvc.ResolveClient(reqCtx, tgt.detected.RepoPath, tgt.detected.InstanceID, tgt.detected.FullPath)
			if err != nil || client == nil {
				return
			}
			prs, err := client.ListPullRequests(reqCtx, det.FullPath, "open", 30)
			if err != nil {
				return
			}
			local := make([]WorkspaceOpenPR, 0, len(prs))
			for _, pr := range prs {
				isPipe := knownPipelineURLs[strings.TrimSpace(pr.URL)]
				if !isPipe {
					sb := strings.ToLower(strings.TrimSpace(pr.SourceBranch))
					for _, p := range prefixes {
						if p != "" && strings.HasPrefix(sb, strings.ToLower(p)) {
							isPipe = true
							break
						}
					}
				}
				key := fmt.Sprintf("%s#%d", strings.ToLower(strings.TrimSpace(det.FullPath)), pr.Number)
				lastRev := latestByKey[key]
				needsRe := lastRev == nil || (strings.TrimSpace(pr.HeadSHA) != "" && strings.TrimSpace(lastRev.HeadSHA) != "" && pr.HeadSHA != lastRev.HeadSHA)
				local = append(local, WorkspaceOpenPR{
					PullRequest:   pr,
					LayerID:       tgt.detected.LayerID,
					LayerName:     tgt.detected.LayerName,
					RepoPath:      tgt.detected.RepoPath,
					InstanceID:    det.InstanceID,
					RepoFullPath:  det.FullPath,
					IsPipelinePR:  isPipe,
					IsExternal:    !isPipe,
					LastReview:    lastRev,
					NeedsReReview: needsRe,
				})
			}
			mu.Lock()
			out = append(out, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].Number > out[j].Number
	})
	if out == nil {
		out = []WorkspaceOpenPR{}
	}
	return out, nil
}

// ReviewForgePR performs an AI code review of a GitLab MR or GitHub PR using the configured
// stronger review model (global + per-project policy), optionally posts the review back to
// GitLab/GitHub, and persists the structured report.
func (e *Engine) ReviewForgePR(ctx context.Context, ws config.Workspace, req ReviewForgePRRequest) (*PRReviewReport, error) {
	if req.PRNumber <= 0 {
		return nil, errors.New("prNumber muss größer als 0 sein")
	}

	e.mu.RLock()
	forgeSvc := e.forgeSvc
	e.mu.RUnlock()
	if forgeSvc == nil {
		return nil, errors.New("Git-Forge-Service ist nicht konfiguriert")
	}

	repoPath := strings.TrimSpace(req.RepoPath)
	layerName := ""
	if repoPath == "" && strings.TrimSpace(req.LayerID) != "" {
		for _, l := range ws.Layers {
			if l.ID == req.LayerID {
				repoPath = resolveLayerExecDir(ws, l)
				layerName = l.Name
				break
			}
		}
	}
	if repoPath == "" {
		repoPath = ws.Path
	}
	if layerName == "" {
		layerName = req.LayerID
	}

	client, detected, err := forgeSvc.ResolveClient(ctx, repoPath, req.InstanceID, req.RepoFullPath)
	if err != nil {
		return nil, fmt.Errorf("Forge-Repo konnte nicht aufgelöst werden: %w", err)
	}

	// Resolve effective policy (global -> workspace override -> request override).
	var policy config.PRReviewPolicy
	if e.store != nil {
		if p, ok := e.store.EffectivePRReviewPolicy(ws.ID); ok {
			policy = p
		} else {
			cfg := e.store.Snapshot()
			policy = config.ResolvePRReviewPolicy(cfg.PRReview, ws.PRReview, ws.DefaultProvider)
		}
	} else {
		policy = config.ResolvePRReviewPolicy(nil, ws.PRReview, ws.DefaultProvider)
	}

	if strings.TrimSpace(req.ProviderOverride) != "" {
		policy.Provider = strings.TrimSpace(req.ProviderOverride)
		if strings.TrimSpace(req.ModelOverride) == "" {
			policy.Model, policy.Effort = config.DefaultStrongReviewModel(policy.Provider)
		}
	}
	if strings.TrimSpace(req.ModelOverride) != "" {
		policy.Model = strings.TrimSpace(req.ModelOverride)
	}
	if strings.TrimSpace(req.EffortOverride) != "" {
		policy.Effort = strings.TrimSpace(req.EffortOverride)
	}
	if req.PostComment != nil {
		policy.PostComment = *req.PostComment
	}
	if req.AutoApprove != nil {
		policy.AutoApproveIfClean = *req.AutoApprove
	}

	provID := strings.TrimSpace(policy.Provider)
	if provID == "" {
		provID = strings.TrimSpace(ws.DefaultProvider)
	}
	if provID == "" && e.store != nil {
		provID = e.store.Snapshot().DefaultProvider
	}
	prov, ok := e.registry.Get(provID)
	if !ok {
		return nil, fmt.Errorf("Review-Provider %q ist nicht verfügbar", provID)
	}
	if e.guardian != nil {
		if allowed, budgetSt := e.guardian.AllowRun(provID); !allowed {
			return nil, fmt.Errorf("Budget-Limit für %s erreicht: %s", provID, budgetSt.Reason)
		}
	}

	// Fetch PR details, changed files/diffs, and existing comments from GitLab/GitHub.
	pr, err := client.GetPullRequest(ctx, detected.FullPath, req.PRNumber)
	if err != nil {
		return nil, fmt.Errorf("PR/MR #%d konnte nicht geladen werden: %w", req.PRNumber, err)
	}
	files, err := client.ListPullRequestFiles(ctx, detected.FullPath, req.PRNumber)
	if err != nil {
		return nil, fmt.Errorf("PR/MR #%d Diffs konnten nicht geladen werden: %w", req.PRNumber, err)
	}
	comments, _ := client.ListPullRequestComments(ctx, detected.FullPath, req.PRNumber)

	source := strings.TrimSpace(req.Source)
	if source == "" {
		if req.PipelineRunID != "" {
			source = "pipeline"
		} else {
			source = "external"
		}
	}

	if e.bus != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    provID,
			AgentName:   "pr-reviewer",
			RunID:       req.PipelineRunID,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Starte KI-Review für %s #%d (%s) mit %s/%s", strings.ToUpper(string(detected.Provider)), pr.Number, pr.Title, provID, policy.Model),
			Data: map[string]any{
				"prNumber":     pr.Number,
				"repoFullPath": detected.FullPath,
				"reviewModel":  policy.Model,
				"source":       source,
			},
		})
	}

	prompt, diffComplete := buildForgePRReviewPrompt(ws, detected, pr, files, comments, policy.ExtraInstructions)
	startTime := time.Now()
	reviewWatchdog := providers.NewIdleWatchdog(ctx, time.Duration(prReviewTimeoutSec)*time.Second, repoPath)
	defer reviewWatchdog.Stop()

	var outBuf strings.Builder
	var costUSD float64
	recordedUsage := false
	usageMeta := telemetry.UsageMeta{
		Model:       policy.Model,
		Purpose:     "pr_review",
		AgentName:   "pr-reviewer",
		TaskSummary: fmt.Sprintf("PR #%d: %s", pr.Number, pr.Title),
		JobID:       req.PipelineRunID,
	}

	runErr := prov.Run(reviewWatchdog.Context(), providers.RunRequest{
		WorkspaceID:   ws.ID,
		WorkspacePath: repoPath,
		Prompt:        prompt,
		AgentName:     "pr-reviewer",
		Mode:          "verifier",
		Model:         policy.Model,
		Effort:        policy.Effort,
		ReadOnly:      true,
	}, func(line providers.ParsedLine) {
		reviewWatchdog.Touch()
		outBuf.WriteString(line.Message)
		outBuf.WriteByte('\n')
		if e.tracker != nil {
			if line.Usage != nil {
				rec := e.tracker.RecordFromHintWithMeta(ws.ID, provID, line.Usage, usageMeta)
				costUSD += rec.CostUSD
				if rec.TotalTokens > 0 || rec.CostUSD > 0 {
					recordedUsage = true
				}
			} else if !isDeferredStepLine(line) {
				if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, provID, line.Raw); ok {
					telemetry.ApplyMeta(parsedRec, usageMeta)
					rec := e.tracker.Record(*parsedRec)
					costUSD += rec.CostUSD
					if rec.TotalTokens > 0 || rec.CostUSD > 0 {
						recordedUsage = true
					}
				}
			}
		}
	})

	if !recordedUsage && outBuf.Len() > 0 && e.tracker != nil {
		fb := telemetry.EstimateFallbackWithMeta(ws.ID, provID, prompt, outBuf.String(), usageMeta)
		rec := e.tracker.Record(fb)
		costUSD += rec.CostUSD
	}
	if runErr != nil && strings.TrimSpace(outBuf.String()) == "" {
		return nil, fmt.Errorf("KI-Review fehlgeschlagen: %w", runErr)
	}

	verdict, summary, findings := parseForgePRReviewOutput(outBuf.String())
	critCount, warnCount := 0, 0
	for _, f := range findings {
		switch strings.ToLower(strings.TrimSpace(f.Severity)) {
		case "critical":
			critCount++
		case "warning":
			warnCount++
		}
	}
	if critCount > 0 && verdict == "PASS" {
		verdict = "CHANGES_REQUESTED"
	}

	// An aborted reviewer has not seen everything: keep its findings, but never report a pass.
	if runErr != nil && verdict == "PASS" {
		verdict = "COMMENT"
		summary = strings.TrimSpace("Review unvollständig (Reviewer wurde vorzeitig beendet). " + summary)
	}

	report := &PRReviewReport{
		ID:             fmt.Sprintf("prrev-%d-%d", pr.Number, time.Now().UTC().UnixNano()%1_000_000),
		WorkspaceID:    ws.ID,
		LayerID:        req.LayerID,
		LayerName:      layerName,
		ForgeProvider:  string(detected.Provider),
		InstanceID:     detected.InstanceID,
		RepoFullPath:   detected.FullPath,
		PRNumber:       pr.Number,
		PRTitle:        pr.Title,
		PRURL:          pr.URL,
		Author:         pr.Author,
		SourceBranch:   pr.SourceBranch,
		TargetBranch:   pr.TargetBranch,
		HeadSHA:        pr.HeadSHA,
		Source:         source,
		PipelineRunID:  req.PipelineRunID,
		ReviewProvider: provID,
		ReviewModel:    policy.Model,
		ReviewEffort:   policy.Effort,
		Verdict:        verdict,
		Summary:        summary,
		Findings:       findings,
		CriticalCount:  critCount,
		WarningCount:   warnCount,
		DurationSec:    time.Since(startTime).Seconds(),
		CostUSD:        costUSD,
		ReviewedAt:     time.Now().UTC(),
	}

	// Optionally submit review back to GitLab MR / GitHub PR.
	if policy.PostComment {
		event := "COMMENT"
		switch verdict {
		case "CHANGES_REQUESTED":
			event = "REQUEST_CHANGES"
		case "PASS":
			if policy.AutoApproveIfClean && critCount == 0 && diffComplete {
				event = "APPROVE"
			}
		}
		var inline []gitforge.ReviewInlineComment
		for _, f := range findings {
			if strings.TrimSpace(f.File) != "" && f.Line > 0 && len(inline) < 15 {
				msg := fmt.Sprintf("**[%s]** %s", strings.ToUpper(f.Severity), f.Message)
				if strings.TrimSpace(f.Suggestion) != "" {
					msg += "\n\n*Vorschlag:* " + strings.TrimSpace(f.Suggestion)
				}
				inline = append(inline, gitforge.ReviewInlineComment{
					Path: strings.TrimSpace(f.File),
					Line: f.Line,
					Side: "RIGHT",
					Body: msg,
				})
			}
		}
		reviewBody := formatForgePRReviewComment(report)
		res, postErr := client.SubmitPullRequestReview(ctx, detected.FullPath, pr.Number, gitforge.SubmitReviewRequest{
			Event:    event,
			Body:     reviewBody,
			Comments: inline,
		})
		if postErr != nil {
			// Fallback to plain comment if formal review submission (e.g. self-approval) is rejected.
			if cErr := client.CommentPullRequest(ctx, detected.FullPath, pr.Number, reviewBody); cErr == nil {
				report.PostedToForge = true
				report.ForgeReviewState = "COMMENTED"
			} else {
				report.PostError = postErr.Error()
			}
		} else {
			report.PostedToForge = true
			report.ForgeReviewState = res.State
		}
	}

	e.appendPRReviewReport(*report)

	if e.bus != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    provID,
			AgentName:   "pr-reviewer",
			RunID:       req.PipelineRunID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("KI-Review abgeschlossen für #%d (%s): %s (%d kritisch, %d Warnungen)", pr.Number, detected.FullPath, report.Verdict, critCount, warnCount),
			Data: map[string]any{
				"prReview": report,
			},
		})
	}

	return report, nil
}

// ReviewWorkspaceOpenPRs batch-reviews open MRs/PRs across all repositories of a workspace
// (ideal for reviewing team / external GitLab MRs & GitHub PRs in one click).
func (e *Engine) ReviewWorkspaceOpenPRs(ctx context.Context, ws config.Workspace, req BatchReviewPRsRequest) (*BatchReviewPRsResult, error) {
	openPRs, err := e.ListWorkspaceOpenPRs(ctx, ws)
	if err != nil {
		return nil, err
	}
	onlyUnreviewed := true
	if req.OnlyUnreviewed != nil {
		onlyUnreviewed = *req.OnlyUnreviewed
	}
	maxCount := req.MaxCount
	if maxCount <= 0 {
		maxCount = 5
	}
	if maxCount > 15 {
		maxCount = 15
	}

	var queue []WorkspaceOpenPR
	skipped := 0
	for _, pr := range openPRs {
		if pr.Draft {
			skipped++
			continue
		}
		if req.OnlyExternal && !pr.IsExternal {
			skipped++
			continue
		}
		if strings.TrimSpace(req.LayerID) != "" && pr.LayerID != strings.TrimSpace(req.LayerID) {
			skipped++
			continue
		}
		if onlyUnreviewed && !pr.NeedsReReview {
			skipped++
			continue
		}
		queue = append(queue, pr)
		if len(queue) >= maxCount {
			break
		}
	}

	res := &BatchReviewPRsResult{
		Skipped: skipped,
		Reports: []*PRReviewReport{},
	}
	if len(queue) == 0 {
		return res, nil
	}

	sem := make(chan struct{}, 2)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, item := range queue {
		item := item
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			src := "external"
			if item.IsPipelinePR {
				src = "pipeline"
			}
			rep, rErr := e.ReviewForgePR(ctx, ws, ReviewForgePRRequest{
				LayerID:      item.LayerID,
				RepoPath:     item.RepoPath,
				InstanceID:   item.InstanceID,
				RepoFullPath: item.RepoFullPath,
				PRNumber:     item.Number,
				Source:       src,
			})
			mu.Lock()
			if rErr != nil {
				res.Failed++
				res.Errors = append(res.Errors, fmt.Sprintf("%s #%d: %v", item.RepoFullPath, item.Number, rErr))
			} else if rep != nil {
				res.Reviewed++
				res.Reports = append(res.Reports, rep)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return res, nil
}

func extractPRNumberFromURL(rawURL string) int {
	m := prNumberURLRe.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// autoReviewCreatedPRsAsync triggers automatic stronger-model AI reviews on newly created
// pipeline MRs/PRs whenever the workspace/global PRReviewPolicy enables AutoReviewPipelinePRs.
func (e *Engine) autoReviewCreatedPRsAsync(workspaceID, runID string, entries []createdPREntry) {
	if e.store == nil || e.forgeSvc == nil || len(entries) == 0 {
		return
	}
	policy, ok := e.store.EffectivePRReviewPolicy(workspaceID)
	if !ok || !policy.AutoReviewPipelinePRs {
		return
	}
	ws, found := e.store.GetWorkspace(workspaceID)
	if !found {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		sem := make(chan struct{}, 2)
		var wg sync.WaitGroup
		for _, entry := range entries {
			prNum := extractPRNumberFromURL(entry.url)
			if prNum <= 0 {
				continue
			}
			entry := entry
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				_, _ = e.ReviewForgePR(ctx, ws, ReviewForgePRRequest{
					LayerID:       entry.layerID,
					RepoPath:      entry.workDir,
					PRNumber:      prNum,
					Source:        "pipeline",
					PipelineRunID: runID,
				})
			}()
		}
		wg.Wait()
	}()
}

func buildForgePRReviewPrompt(
	ws config.Workspace,
	detected gitforge.DetectedForgeRepo,
	pr gitforge.PullRequest,
	files []gitforge.PRFileDiff,
	comments []gitforge.PRComment,
	extraInstructions string,
) (prompt string, diffComplete bool) {
	diffComplete = true
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Automatisches Senior-KI MR/PR Code-Review — Read-Only]\n")
	sb.WriteString("Du prüfst einen GitLab Merge Request / GitHub Pull Request tiefgehend auf Bugs, Sicherheitslücken, Race-Conditions, Breaking Changes, fehlende Tests und Architektur-Qualität.\n")
	sb.WriteString("Verändere KEINE lokalen Dateien. Antworte ausschließlich mit einer präzisen Analyse und EXAKT EINEM JSON-Block.\n\n")

	fmt.Fprintf(&sb, "## Repository & MR/PR\n- Workspace: %s\n- Repo: `%s` (%s)\n- PR/MR: #%d — %s\n- Autor: %s\n- Branches: `%s` → `%s`\n",
		ws.Name, detected.FullPath, detected.Provider, pr.Number, pr.Title, pr.Author, pr.SourceBranch, pr.TargetBranch)
	if strings.TrimSpace(pr.Body) != "" {
		fmt.Fprintf(&sb, "\n## Beschreibung\n%s\n", truncateText(strings.TrimSpace(pr.Body), 2000))
	}
	if strings.TrimSpace(extraInstructions) != "" {
		fmt.Fprintf(&sb, "\n## Projekt-spezifische Review-Checkliste\n%s\n", truncateText(strings.TrimSpace(extraInstructions), 1500))
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Bereits vorhandene Kommentare (nicht wiederholen)\n")
		limit := len(comments)
		if limit > 8 {
			limit = 8
		}
		for i := len(comments) - limit; i < len(comments); i++ {
			c := comments[i]
			fmt.Fprintf(&sb, "- @%s: %s\n", c.Author, truncateText(strings.TrimSpace(c.Body), 240))
		}
	}

	sb.WriteString("\n## Geänderte Dateien & Diffs\n")
	remaining := prReviewDiffBudget
	for _, f := range files {
		fmt.Fprintf(&sb, "### [%s] `%s` (+%d / -%d)\n", f.Status, f.Path, f.Additions, f.Deletions)
		if f.Binary {
			sb.WriteString("*(Binärdatei)*\n")
			continue
		}
		patch := strings.TrimSpace(f.Patch)
		if patch == "" {
			// Forges omit the patch of very large files but still report changed lines.
			if f.Additions+f.Deletions > 0 {
				diffComplete = false
				sb.WriteString("*(Diff nicht verfügbar)*\n")
			}
			continue
		}
		if remaining <= 300 {
			diffComplete = false
			sb.WriteString("*(Diff aus Platzgründen ausgelassen)*\n")
			continue
		}
		perFile := 4000
		if remaining < perFile {
			perFile = remaining
		}
		clipped := truncateText(patch, perFile)
		if clipped != patch {
			diffComplete = false
		}
		remaining -= len([]rune(clipped))
		fmt.Fprintf(&sb, "```diff\n%s\n```\n", clipped)
	}

	if !diffComplete {
		sb.WriteString("\nHinweis: Der Diff ist unvollständig. Bewerte nur, was du siehst, und benenne die Lücke in der Zusammenfassung.\n")
	}

	sb.WriteString("\n## Ausgabeformat (EXAKT EIN JSON-Block)\n")
	sb.WriteString("```json\n{\n  \"verdict\": \"PASS | CHANGES_REQUESTED | COMMENT\",\n  \"summary\": \"Kompakte Gesamtbewertung auf Deutsch (2-4 Sätze)\",\n  \"findings\": [\n    {\n      \"severity\": \"critical | warning | info\",\n      \"file\": \"pfad/zur/datei.ext\",\n      \"line\": 42,\n      \"title\": \"Kurzer Titel\",\n      \"message\": \"Konkrete Fehler-/Risikobeschreibung\",\n      \"suggestion\": \"Konkreter Fix-Vorschlag\"\n    }\n  ]\n}\n```\n")
	return sb.String(), diffComplete
}

func parseForgePRReviewOutput(raw string) (verdict, summary string, findings []PRReviewFinding) {
	findings = []PRReviewFinding{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "COMMENT", "Keine Review-Ausgabe erhalten.", findings
	}

	var jsonStr string
	if matches := jsonFenceRe.FindAllStringSubmatch(trimmed, -1); len(matches) > 0 {
		jsonStr = matches[len(matches)-1][1]
	} else if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			jsonStr = trimmed[start : end+1]
		}
	}

	if jsonStr != "" {
		var parsed struct {
			Verdict  string            `json:"verdict"`
			Summary  string            `json:"summary"`
			Findings []PRReviewFinding `json:"findings"`
		}
		if err := json.Unmarshal([]byte(jsonStr), &parsed); err == nil {
			v := strings.ToUpper(strings.TrimSpace(parsed.Verdict))
			switch v {
			case "PASS", "APPROVE", "APPROVED":
				verdict = "PASS"
			case "CHANGES_REQUESTED", "REQUEST_CHANGES", "FAIL", "FAILED":
				verdict = "CHANGES_REQUESTED"
			default:
				verdict = "COMMENT"
			}
			summary = strings.TrimSpace(parsed.Summary)
			for _, f := range parsed.Findings {
				sev := strings.ToLower(strings.TrimSpace(f.Severity))
				if sev != "critical" && sev != "warning" && sev != "info" {
					sev = "info"
				}
				f.Severity = sev
				if strings.TrimSpace(f.Message) != "" {
					findings = append(findings, f)
				}
			}
			if summary == "" {
				summary = fmt.Sprintf("KI-Review abgeschlossen (%s, %d Hinweise).", verdict, len(findings))
			}
			return verdict, summary, findings
		}
	}

	// Fallback if model replied in plain prose.
	v := parseVerifierVerdict(trimmed)
	if v == "" {
		v = "COMMENT"
	}
	return v, truncateText(trimmed, 1200), findings
}

func formatForgePRReviewComment(r *PRReviewReport) string {
	var sb strings.Builder
	icon := "✅"
	if r.Verdict == "CHANGES_REQUESTED" {
		icon = "⚠️"
	} else if r.Verdict == "COMMENT" {
		icon = "💬"
	}
	fmt.Fprintf(&sb, "### %s Zenit Ops KI-Review — `%s`\n", icon, r.Verdict)
	modelLabel := r.ReviewProvider
	if r.ReviewModel != "" {
		modelLabel += " / `" + r.ReviewModel + "`"
	}
	fmt.Fprintf(&sb, "*Geprüft mit %s · Kritisch: %d · Warnungen: %d*\n\n", modelLabel, r.CriticalCount, r.WarningCount)
	sb.WriteString(r.Summary)
	sb.WriteString("\n")
	if len(r.Findings) > 0 {
		sb.WriteString("\n#### Befunde\n")
		for _, f := range r.Findings {
			loc := ""
			if f.File != "" {
				loc = fmt.Sprintf(" (`%s`", f.File)
				if f.Line > 0 {
					loc += fmt.Sprintf(":%d", f.Line)
				}
				loc += ")"
			}
			title := f.Title
			if title != "" {
				title = "**" + title + "** — "
			}
			fmt.Fprintf(&sb, "- **[%s]**%s %s%s\n", strings.ToUpper(f.Severity), loc, title, f.Message)
			if strings.TrimSpace(f.Suggestion) != "" {
				fmt.Fprintf(&sb, "  - *Vorschlag:* %s\n", strings.TrimSpace(f.Suggestion))
			}
		}
	}
	return sb.String()
}
