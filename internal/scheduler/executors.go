package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address so
// scheduler webhooks cannot target Zenit Ops's own admin HTTP API.
func RegisterSelfListenAddr(addr string) {
	netguard.RegisterSelfListenAddr(addr)
}

// DefaultExecutor builds the production ExecutorFunc wired to Zenit Ops' config store,
// runner, handoff store, telemetry tracker, codegraph, quality gate, and project scripts packages.
func DefaultExecutor(store *config.Store, r *runner.Runner, h *handoff.Store, tracker *telemetry.Tracker) ExecutorFunc {
	return NewExecutorWithOptions(ExecutorOptions{
		Store:   store,
		Runner:  r,
		Handoff: h,
		Tracker: tracker,
	})
}

// NewExecutorWithOptions builds an ExecutorFunc with optional PipelineStarter and ScriptRunner hooks.
func NewExecutorWithOptions(opts ExecutorOptions) ExecutorFunc {
	scriptRunner := opts.ScriptRunner
	if scriptRunner == nil {
		scriptRunner = scripts.RunByID
	}

	return func(ctx context.Context, task Task) (string, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if opts.Store == nil {
			return "", errors.New("config store not configured")
		}
		ws, ok := opts.Store.GetWorkspace(task.WorkspaceID)
		if !ok {
			return "", fmt.Errorf("workspace %q not found", task.WorkspaceID)
		}

		switch task.Kind {
		case KindGraphRefresh:
			return executeGraphRefresh(ws, task)
		case KindQualityGate:
			return executeQualityGate(ctx, opts.Store.DataDir(), ws, task)
		case KindRepoAudit:
			return executeRepoAudit(ws, task)
		case KindSafetyHandoff:
			return executeSafetyHandoff(ctx, ws, task, opts.Handoff, opts.Tracker)
		case KindCustomPrompt:
			return executeCustomPrompt(ctx, ws, task, opts.Runner)
		case KindPipeline:
			return executePipeline(ctx, ws, task, opts.PipelineStarter)
		case KindScript:
			return executeScript(ctx, ws, task, scriptRunner)
		case KindWebhook:
			return executeWebhook(ctx, ws, task)
		case KindSSHCheck:
			return executeSSHCheck(ctx, opts.SSHStore, task)
		case KindDeploy:
			if opts.DeployRunner == nil {
				return "", errors.New("Deploy-Runner nicht konfiguriert")
			}
			return opts.DeployRunner(ctx, ws, task)
		default:
			return "", fmt.Errorf("unsupported automation kind: %s", task.Kind)
		}
	}
}

func executeGraphRefresh(ws config.Workspace, task Task) (string, error) {
	if layerFilter := strings.TrimSpace(task.LayerID); layerFilter != "" {
		repoPath, layerID, layerName, err := resolveWorkspaceLayer(ws, layerFilter)
		if err != nil {
			return "", err
		}
		g, err := codegraph.BuildGraph(repoPath)
		if err != nil {
			return "", err
		}
		g.LayerID = layerID
		g.LayerName = layerName
		if _, _, err := codegraph.WriteArtifacts(repoPath, g); err != nil {
			return "", err
		}
		return fmt.Sprintf("Code-Graph für %s aktualisiert: %d Dateien, %d Knoten, %d Kanten.", layerName, g.FileCount, g.NodeCount, g.EdgeCount), nil
	}

	rep, err := codegraph.OptimizeWorkspace(ws, codegraph.OptimizeOptions{RebuildGraph: true})
	if err != nil {
		return rep.Message, err
	}
	if strings.TrimSpace(rep.Message) != "" {
		return rep.Message, nil
	}
	return fmt.Sprintf("Code-Graph aktualisiert: %d Knoten, %d Kanten (Score %d/100).", rep.TotalNodes, rep.TotalEdges, rep.AverageScoreAfter), nil
}

func executeQualityGate(ctx context.Context, dataDir string, ws config.Workspace, task Task) (string, error) {
	rep, err := quality.RunWorkspace(ctx, dataDir, ws, task.LayerID)
	if err != nil {
		return "", err
	}
	if rep.TotalChecks == 0 {
		return fmt.Sprintf("Quality-Gate abgeschlossen: keine Checks erkannt (%.1fs).", rep.DurationSec), nil
	}
	if rep.Passed {
		return fmt.Sprintf("Quality-Gate bestanden: %d/%d Checks erfolgreich (%.1fs).", rep.PassedChecks, rep.TotalChecks, rep.DurationSec), nil
	}

	failedNames := make([]string, 0, 3)
	for _, chk := range rep.Checks {
		if !chk.Passed {
			label := chk.Name
			if chk.LayerName != "" {
				label = chk.LayerName + "/" + chk.Name
			}
			failedNames = append(failedNames, label)
			if len(failedNames) >= 3 {
				break
			}
		}
	}
	summary := fmt.Sprintf("Quality-Gate fehlgeschlagen: %d/%d Checks fehlgeschlagen (%s).", rep.FailedChecks, rep.TotalChecks, strings.Join(failedNames, ", "))
	return summary, errors.New(summary)
}

func executeRepoAudit(ws config.Workspace, task Task) (string, error) {
	if layerFilter := strings.TrimSpace(task.LayerID); layerFilter != "" {
		repoPath, layerID, layerName, err := resolveWorkspaceLayer(ws, layerFilter)
		if err != nil {
			return "", err
		}
		audit := codegraph.AuditRepo(ws.ID, layerID, repoPath)
		return fmt.Sprintf("AI-Readiness Audit (%s): Score %d/100 (Note %s) · %d Empfehlung(en).", layerName, audit.Score, audit.Grade, len(audit.Recommendations)), nil
	}

	rep := codegraph.AuditWorkspace(ws)
	return fmt.Sprintf("AI-Readiness Audit (%d Repos): Durchschnitt %d/100 (Note %s) · %d/%d bereit.", rep.TotalRepos, rep.AverageScore, rep.Grade, rep.ReadyRepos, rep.TotalRepos), nil
}

func executeSafetyHandoff(ctx context.Context, ws config.Workspace, task Task, h *handoff.Store, tracker *telemetry.Tracker) (string, error) {
	if h == nil {
		return "", errors.New("handoff store not configured")
	}

	now := time.Now().UTC()
	var since time.Time
	var lastAt *time.Time
	if latest, ok := h.Latest(ws.ID); ok {
		t := latest.CreatedAt
		since = t
		lastAt = &t
	} else {
		since = now.Add(-safetyHandoffLookback)
	}

	var tokens int64
	var jobCount int
	if tracker != nil {
		tokens, jobCount = tracker.TokensSince(ws.ID, since)
	}

	model := resolveModelForPressure(ws, task)
	pressure := handoff.EvaluatePressure(ws.ID, model, tokens, jobCount, lastAt)
	if !pressure.RecommendHandoff {
		return fmt.Sprintf("Kontext-Auslastung stabil (%.1f%% / %s · %d Tokens seit letztem Handoff) — kein Safety-Handoff nötig.", pressure.PercentUsed, pressure.Level, pressure.EstimatedTokens), nil
	}

	repoPath := ws.Path
	layerID := strings.TrimSpace(task.LayerID)
	wsName := ws.Name
	if layerID != "" {
		resolvedPath, resolvedLayerID, resolvedName, err := resolveWorkspaceLayer(ws, layerID)
		if err != nil {
			return "", err
		}
		repoPath = resolvedPath
		layerID = resolvedLayerID
		wsName = resolvedName
	}

	var branch string
	var changedFiles []string
	if strings.TrimSpace(repoPath) != "" {
		gitCtx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
		gitSt := gitops.Status(gitCtx, repoPath)
		cancel()
		branch = gitSt.Branch
		for _, ch := range gitSt.ChangedFiles {
			changedFiles = append(changedFiles, fmt.Sprintf("%s (%s)", ch.Path, ch.Status))
			if len(changedFiles) >= 25 {
				break
			}
		}
	}

	rec, err := h.Create(handoff.CreateInput{
		WorkspaceID:   ws.ID,
		WorkspaceName: wsName,
		RepoPath:      repoPath,
		LayerID:       layerID,
		Title:         fmt.Sprintf("Geplanter Safety-Handoff (%.0f%% Kontext)", pressure.PercentUsed),
		Trigger:       handoff.TriggerContextThreshold,
		Branch:        branch,
		Summary: fmt.Sprintf(
			"Automatischer Safety-Handoff durch Scheduler (%s) bei %.1f%% Kontext-Auslastung (%d Tokens über %d Jobs).",
			task.Name,
			pressure.PercentUsed,
			tokens,
			jobCount,
		),
		ChangedFiles: changedFiles,
		NextSteps: []string{
			"Frische Agent-Session mit dem generierten Resume-Prompt starten (`.agent/HANDOFF.md`).",
			"Offene Änderungen im Working Tree prüfen und den nächsten Arbeitsschritt gezielt fortsetzen.",
		},
		PreviousTokens:    tokens,
		SyncToRepoHandoff: true,
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(
		"Safety-Handoff %s erstellt (%.1f%% Kontext · ~%d Tokens komprimiert, ~%d Tokens gespart).",
		rec.ID,
		pressure.PercentUsed,
		rec.TokenEstimate,
		rec.SavedTokensEstimate,
	), nil
}

func executeCustomPrompt(ctx context.Context, ws config.Workspace, task Task, r *runner.Runner) (string, error) {
	if r == nil {
		return "", errors.New("runner not configured")
	}
	prompt := strings.TrimSpace(task.Prompt)
	if prompt == "" {
		return "", errors.New("custom_prompt automation requires a non-empty prompt")
	}

	scopedWS := ws
	resolvedLayerID := strings.TrimSpace(task.LayerID)
	if resolvedLayerID != "" {
		repoPath, lid, _, err := resolveWorkspaceLayer(ws, resolvedLayerID)
		if err != nil {
			return "", err
		}
		scopedWS.Path = repoPath
		resolvedLayerID = lid
	}

	timeoutSec := clampTimeoutMinutes(task.TimeoutMinutes) * 60
	job, err := r.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    task.Provider,
		Model:       task.Model,
		Effort:      task.Effort,
		Mode:        "scheduled",
		Prompt:      prompt,
		AgentName:   "automation:" + task.ID,
		Subagent:    task.Subagent,
		LayerID:     resolvedLayerID,
		TaskSummary: task.Name,
		TimeoutSec:  timeoutSec,
	})
	if err != nil {
		return "", err
	}

	finalJob, found, waitErr := r.WaitJob(ctx, job.ID)
	if waitErr != nil {
		_ = r.CancelJob(ws.ID, job.ID)
		summary := fmt.Sprintf("Agent-Job %s abgebrochen/Timeout (%s): %v", job.ID, job.Provider, waitErr)
		return summary, waitErr
	}
	if !found {
		summary := fmt.Sprintf("Agent-Job %s nicht mehr auffindbar (%s).", job.ID, job.Provider)
		return summary, errors.New(summary)
	}

	var dur time.Duration
	if !finalJob.FinishedAt.IsZero() {
		if !finalJob.StartedAt.IsZero() {
			dur = finalJob.FinishedAt.Sub(finalJob.StartedAt)
		} else if !finalJob.CreatedAt.IsZero() {
			dur = finalJob.FinishedAt.Sub(finalJob.CreatedAt)
		}
	}
	durSec := roundSec(dur)
	if durSec < 0 {
		durSec = 0
	}
	snippet := compactSnippet(finalJob.Output, 240)

	switch finalJob.Status {
	case runner.JobCompleted:
		if snippet != "" {
			return fmt.Sprintf("Agent-Job %s abgeschlossen (%s, %.1fs): %s", finalJob.ID, finalJob.Provider, durSec, snippet), nil
		}
		return fmt.Sprintf("Agent-Job %s abgeschlossen (%s, %.1fs).", finalJob.ID, finalJob.Provider, durSec), nil
	case runner.JobCanceled:
		summary := fmt.Sprintf("Agent-Job %s abgebrochen (%s, %.1fs).", finalJob.ID, finalJob.Provider, durSec)
		return summary, errors.New(summary)
	default:
		errMsg := strings.TrimSpace(finalJob.Error)
		if errMsg == "" {
			errMsg = snippet
		}
		if errMsg == "" {
			errMsg = fmt.Sprintf("status=%s", finalJob.Status)
		}
		summary := fmt.Sprintf("Agent-Job %s fehlgeschlagen (%s, %.1fs): %s", finalJob.ID, finalJob.Provider, durSec, errMsg)
		return summary, errors.New(errMsg)
	}
}

func executePipeline(ctx context.Context, ws config.Workspace, task Task, starter PipelineStarter) (string, error) {
	if starter == nil {
		return "", errors.New("pipeline executor not configured")
	}
	if strings.TrimSpace(task.Prompt) == "" {
		return "", errors.New("pipeline automation requires a non-empty prompt")
	}
	return starter(ctx, ws, task)
}

func executeScript(ctx context.Context, ws config.Workspace, task Task, runScript ScriptRunner) (string, error) {
	if runScript == nil {
		return "", errors.New("script runner not configured")
	}
	scriptID := strings.TrimSpace(task.ScriptID)
	if scriptID == "" {
		scriptID = strings.TrimSpace(task.Prompt)
	}
	if scriptID == "" {
		return "", errors.New("script automation requires a non-empty scriptId")
	}

	res, err := runScript(ctx, ws, scriptID)
	if err != nil {
		return "", err
	}
	label := strings.TrimSpace(res.Name)
	if label == "" {
		label = scriptID
	}
	snippet := compactSnippet(res.Output, 220)
	if res.OK {
		if snippet != "" {
			return fmt.Sprintf("Script %q erfolgreich (%.1fs): %s", label, res.DurationSec, snippet), nil
		}
		return fmt.Sprintf("Script %q erfolgreich abgeschlossen (%.1fs).", label, res.DurationSec), nil
	}
	summary := fmt.Sprintf("Script %q fehlgeschlagen (Exit %d, %.1fs)", label, res.ExitCode, res.DurationSec)
	if snippet != "" {
		summary += ": " + snippet
	}
	return summary, errors.New(summary)
}

// IsValidKind reports whether kind is one of the supported AutomationKind constants.
func IsValidKind(kind AutomationKind) bool {
	switch kind {
	case KindGraphRefresh, KindQualityGate, KindRepoAudit, KindSafetyHandoff, KindCustomPrompt, KindPipeline, KindScript, KindWebhook, KindSSHCheck, KindDeploy:
		return true
	default:
		return false
	}
}

func executeSSHCheck(ctx context.Context, sshStore *sshclient.Store, task Task) (string, error) {
	if sshStore == nil {
		return "", errors.New("SSH-Store nicht konfiguriert")
	}
	raw := strings.TrimSpace(task.Prompt)
	if raw == "" {
		return "", errors.New("ssh_check benötigt '<host> | <befehl>' (z. B. 'zenitd-dev | systemctl is-active zenitd')")
	}
	target := raw
	cmd := "systemctl is-active zenitd"
	if idx := strings.Index(raw, "|"); idx >= 0 {
		target = strings.TrimSpace(raw[:idx])
		if c := strings.TrimSpace(raw[idx+1:]); c != "" {
			cmd = c
		}
	}
	if target == "" {
		return "", errors.New("ssh_check Ziel-Host darf nicht leer sein")
	}
	for _, h := range sshStore.List() {
		if h.ID == target || strings.EqualFold(strings.TrimSpace(h.Name), target) || strings.EqualFold(strings.TrimSpace(h.Host), target) {
			res := sshStore.ExecOnHost(ctx, h.ID, cmd)
			out := strings.TrimSpace(res.Output)
			if !res.OK || res.Error != "" {
				errMsg := res.Error
				if errMsg == "" {
					errMsg = out
				}
				return "", fmt.Errorf("SSH-Check auf %s fehlgeschlagen: %s", h.Name, errMsg)
			}
			return fmt.Sprintf("SSH-Check auf %s OK: %s", h.Name, out), nil
		}
	}
	for _, g := range sshStore.ListGroups() {
		if g.ID == target || strings.EqualFold(strings.TrimSpace(g.Name), target) {
			results, err := sshStore.ExecOnGroup(ctx, g.ID, "", cmd)
			if err != nil {
				return "", fmt.Errorf("SSH-Gruppen-Check auf %s fehlgeschlagen: %w", g.Name, err)
			}
			var failed []string
			for _, r := range results {
				if !r.OK || r.Error != "" {
					failed = append(failed, r.HostName)
				}
			}
			if len(failed) > 0 {
				return "", fmt.Errorf("SSH-Check auf Gruppe %s fehlgeschlagen (%s)", g.Name, strings.Join(failed, ", "))
			}
			return fmt.Sprintf("SSH-Check auf Gruppe %s OK (%d Hosts)", g.Name, len(results)), nil
		}
	}
	return "", fmt.Errorf("SSH-Ziel %q nicht in /ssh gefunden", target)
}

func executeWebhook(ctx context.Context, ws config.Workspace, task Task) (string, error) {
	hookURL := strings.TrimSpace(task.Prompt)
	if !strings.HasPrefix(strings.ToLower(hookURL), "http://") && !strings.HasPrefix(strings.ToLower(hookURL), "https://") {
		return "", fmt.Errorf("webhook automation requires a valid http(s):// URL, got %q", hookURL)
	}
	webhookPolicy := netguard.URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	}
	parsedURL, err := netguard.ValidateOutboundURL(hookURL, webhookPolicy)
	if err != nil {
		return "", fmt.Errorf("webhook URL blocked: %w", err)
	}
	payload := map[string]any{
		"event":         "scheduled_webhook",
		"taskId":        task.ID,
		"taskName":      task.Name,
		"workspaceId":   ws.ID,
		"workspaceName": ws.Name,
		"layerId":       strings.TrimSpace(task.LayerID),
		"timestamp":     time.Now().UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parsedURL.String(), bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := netguard.NewHardenedHTTPClient(15*time.Second, 5, webhookPolicy)
	if tr, ok := client.Transport.(*http.Transport); ok {
		defer tr.CloseIdleConnections()
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("webhook request failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	_ = resp.Body.Close()
	bodyText := strings.TrimSpace(string(body))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, bodyText)
	}
	if bodyText != "" {
		return fmt.Sprintf("Webhook ausgelöst (HTTP %d): %s", resp.StatusCode, bodyText), nil
	}
	return fmt.Sprintf("Webhook ausgelöst (HTTP %d).", resp.StatusCode), nil
}
