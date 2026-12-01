package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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
		Name            string                   `json:"name"`
		Kind            scheduler.AutomationKind `json:"kind"`
		IntervalMinutes int                      `json:"intervalMinutes"`
		Enabled         *bool                    `json:"enabled"`
		LayerID         string                   `json:"layerId"`
		Prompt          string                   `json:"prompt"`
		Provider        string                   `json:"provider"`
		Model           string                   `json:"model"`
		Effort          string                   `json:"effort"`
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
		Name:            body.Name,
		Kind:            body.Kind,
		IntervalMinutes: body.IntervalMinutes,
		Enabled:         enabled,
		LayerID:         body.LayerID,
		Prompt:          body.Prompt,
		Provider:        body.Provider,
		Model:           body.Model,
		Effort:          body.Effort,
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
	updated, err := s.deps.Scheduler.Update(ws.ID, scheduleID, patch)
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

// --- Pre-Commit Diff Security & AI Code Reviewer ---

func (s *Server) handleScanDiffReview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	layerID := strings.TrimSpace(r.URL.Query().Get("layer"))
	rep, _, err := reviewer.ScanWorkspace(r.Context(), ws, layerID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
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
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	rep, diffText, err := reviewer.ScanWorkspace(r.Context(), ws, body.LayerID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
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
