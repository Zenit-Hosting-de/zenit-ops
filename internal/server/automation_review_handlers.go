package server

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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
)

// --- Scheduled Automations ---

func (s *Server) handleListAutomations(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeJSON(w, http.StatusOK, map[string]any{"schedules": []scheduler.Task{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": s.deps.Scheduler.List(ws.ID)})
}

func (s *Server) handleCreateAutomation(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeErr(w, http.StatusServiceUnavailable, "scheduler not configured")
		return
	}
	var body struct {
		Name             string                   `json:"name"`
		Kind             scheduler.AutomationKind `json:"kind"`
		IntervalMinutes  int                      `json:"intervalMinutes"`
		CronExpr         string                   `json:"cronExpr"`
		TimeoutMinutes   int                      `json:"timeoutMinutes"`
		Enabled          *bool                    `json:"enabled"`
		LayerID          string                   `json:"layerId"`
		Prompt           string                   `json:"prompt"`
		ScriptID         string                   `json:"scriptId"`
		Subagent         string                   `json:"subagent"`
		Provider         string                   `json:"provider"`
		Model            string                   `json:"model"`
		Effort           string                   `json:"effort"`
		TriggerEvent     string                   `json:"triggerEvent"`
		OnSuccessTaskID  string                   `json:"onSuccessTaskId"`
		OnFailureTaskID  string                   `json:"onFailureTaskId"`
		NotifyWebhookURL string                   `json:"notifyWebhookUrl"`
		NotifyOn         string                   `json:"notifyOn"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	created, err := s.deps.Scheduler.Create(ws.ID, scheduler.Task{
		Name:             body.Name,
		Kind:             body.Kind,
		IntervalMinutes:  body.IntervalMinutes,
		CronExpr:         body.CronExpr,
		TimeoutMinutes:   body.TimeoutMinutes,
		Enabled:          enabled,
		LayerID:          body.LayerID,
		Prompt:           body.Prompt,
		ScriptID:         body.ScriptID,
		Subagent:         body.Subagent,
		Provider:         body.Provider,
		Model:            body.Model,
		Effort:           body.Effort,
		TriggerEvent:     body.TriggerEvent,
		OnSuccessTaskID:  body.OnSuccessTaskID,
		OnFailureTaskID:  body.OnFailureTaskID,
		NotifyWebhookURL: body.NotifyWebhookURL,
		NotifyOn:         body.NotifyOn,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"schedule": created})
}

func (s *Server) handleUpdateAutomation(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeErr(w, http.StatusServiceUnavailable, "scheduler not configured")
		return
	}
	scheduleID := r.PathValue("scheduleId")
	var patch scheduler.TaskPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.deps.Scheduler.Update(ws.ID, scheduleID, scheduler.TaskPatch{
		Name:             patch.Name,
		IntervalMinutes:  patch.IntervalMinutes,
		CronExpr:         patch.CronExpr,
		TimeoutMinutes:   patch.TimeoutMinutes,
		Enabled:          patch.Enabled,
		LayerID:          patch.LayerID,
		Prompt:           patch.Prompt,
		ScriptID:         patch.ScriptID,
		Subagent:         patch.Subagent,
		Provider:         patch.Provider,
		Model:            patch.Model,
		Effort:           patch.Effort,
		TriggerEvent:     patch.TriggerEvent,
		OnSuccessTaskID:  patch.OnSuccessTaskID,
		OnFailureTaskID:  patch.OnFailureTaskID,
		NotifyWebhookURL: patch.NotifyWebhookURL,
		NotifyOn:         patch.NotifyOn,
	})
	if err != nil {
		if errors.Is(err, scheduler.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedule": updated})
}

func (s *Server) handleDeleteAutomation(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeErr(w, http.StatusServiceUnavailable, "scheduler not configured")
		return
	}
	scheduleID := r.PathValue("scheduleId")
	if err := s.deps.Scheduler.Delete(ws.ID, scheduleID); err != nil {
		if errors.Is(err, scheduler.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": scheduleID})
}

func (s *Server) handleRunAutomationNow(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeErr(w, http.StatusServiceUnavailable, "scheduler not configured")
		return
	}
	scheduleID := r.PathValue("scheduleId")
	res, err := s.deps.Scheduler.RunNow(r.Context(), ws.ID, scheduleID)
	if err != nil {
		switch {
		case errors.Is(err, scheduler.ErrNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
		case errors.Is(err, scheduler.ErrAlreadyRunning):
			writeErr(w, http.StatusConflict, err.Error())
		default:
			writeErr(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedule": res})
}

func (s *Server) handleTriggerAutomationEvent(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Scheduler == nil {
		writeErr(w, http.StatusServiceUnavailable, "scheduler not configured")
		return
	}
	var body struct {
		Event string `json:"event"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	evName := strings.TrimSpace(body.Event)
	if evName != scheduler.TriggerPipelineCompleted &&
		evName != scheduler.TriggerDeploySucceeded &&
		evName != scheduler.TriggerDeployFailed {
		writeErr(w, http.StatusBadRequest, "unsupported trigger event (allowed: pipeline.completed, deploy.succeeded, deploy.failed)")
		return
	}
	dispatched := s.deps.Scheduler.TriggerEvent(context.Background(), ws.ID, evName)
	writeJSON(w, http.StatusOK, map[string]any{
		"event":      evName,
		"dispatched": dispatched,
	})
}

func (s *Server) handleTestAutomationWebhook(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetURL := strings.TrimSpace(body.URL)
	if !strings.HasPrefix(strings.ToLower(targetURL), "http://") && !strings.HasPrefix(strings.ToLower(targetURL), "https://") {
		writeErr(w, http.StatusBadRequest, "Webhook-URL muss mit http:// oder https:// beginnen")
		return
	}
	webhookPolicy := netguard.URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	}
	parsedURL, err := netguard.ValidateOutboundURL(targetURL, webhookPolicy)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("Webhook-URL blockiert: %v", err))
		return
	}
	label := strings.TrimSpace(body.Name)
	if label == "" {
		label = "Zenit Ops Test-Webhook"
	}
	msg := fmt.Sprintf("🔔 [Zenit Ops] Test-Benachrichtigung für %s (%s)", label, ws.Name)
	payload, _ := json.Marshal(map[string]any{
		"event":       "automation.test",
		"workspaceId": ws.ID,
		"workspace":   ws.Name,
		"taskName":    label,
		"ok":          true,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"content":     msg,
		"text":        msg,
	})

	start := time.Now()
	reqCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, parsedURL.String(), bytes.NewReader(payload))
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("ungültige URL: %v", err))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Zenit-Ops-Automation/1.0")
	client := netguard.NewHardenedHTTPClient(10*time.Second, 5, webhookPolicy)
	if tr, ok := client.Transport.(*http.Transport); ok {
		defer tr.CloseIdleConnections()
	}
	resp, err := client.Do(req)
	durMs := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"durationMs": durMs,
			"error":      err.Error(),
		})
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	okResp := resp.StatusCode >= 200 && resp.StatusCode < 300
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         okResp,
		"statusCode": resp.StatusCode,
		"durationMs": durMs,
	})
}

// --- Pre-Commit Diff Security & AI Code Reviewer ---

func writeDiffReviewScanErr(w http.ResponseWriter, err error) {
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "not found"):
		writeErr(w, http.StatusNotFound, err.Error())
	case strings.Contains(lower, "invalid git diff range scope"), strings.Contains(lower, "unsupported review scope"):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) handleScanDiffReview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	q := r.URL.Query()
	layerID := strings.TrimSpace(q.Get("layer"))
	if layerID == "" {
		layerID = strings.TrimSpace(q.Get("layerId"))
	}
	scope := strings.TrimSpace(q.Get("scope"))
	rep, _, err := reviewer.ScanWorkspaceWithOptions(r.Context(), ws, reviewer.ScanOptions{
		LayerFilter: layerID,
		Scope:       scope,
	})
	if err != nil {
		writeDiffReviewScanErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleLaunchAIDiffReview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerID  string `json:"layerId"`
		Scope    string `json:"scope"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	rep, diffText, err := reviewer.ScanWorkspaceWithOptions(r.Context(), ws, reviewer.ScanOptions{
		LayerFilter: strings.TrimSpace(body.LayerID),
		Scope:       strings.TrimSpace(body.Scope),
	})
	if err != nil {
		writeDiffReviewScanErr(w, err)
		return
	}
	prompt := reviewer.BuildAIReviewPrompt(rep, diffText)

	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = ws.DefaultProvider
	}
	if prov == "" {
		prov = s.deps.Store.Snapshot().DefaultProvider
	}
	model := strings.TrimSpace(body.Model)
	effort := strings.TrimSpace(body.Effort)
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	scopedWS := ws
	if body.LayerID != "" {
		if layer, found := findLayer(ws, body.LayerID); found {
			scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "verifier",
		Prompt:      prompt,
		AgentName:   "master->reviewer",
		LayerID:     body.LayerID,
		TaskSummary: fmt.Sprintf("KI Diff-Review (%d Dateien, +%d/-%d)", rep.ChangedFiles, rep.Additions, rep.Deletions),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"report":  rep,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

// --- Project Script Auto-Discovery & Safe Runner ---

func (s *Server) handleListProjectScripts(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scripts": scripts.DiscoverWorkspace(ws)})
}

func (s *Server) handleRunProjectScript(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		ScriptID string `json:"scriptId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	res, err := scripts.RunByID(r.Context(), ws, body.ScriptID)
	if err != nil {
		if errors.Is(err, scripts.ErrScriptNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	evType := bus.EventTask
	statusText := "erfolgreich"
	if !res.OK {
		evType = bus.EventError
		statusText = fmt.Sprintf("fehlgeschlagen (Exit %d)", res.ExitCode)
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "script:" + res.Name,
		Type:        evType,
		Message:     fmt.Sprintf("Skript %q (%s) %s in %.1fs.", res.Name, res.Command, statusText, res.DurationSec),
	})
	writeJSON(w, http.StatusOK, res)
}
