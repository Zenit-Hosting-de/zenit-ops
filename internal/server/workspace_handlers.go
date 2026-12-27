package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- Workspaces, Harness, Docs, Subagents, Runner ---

type workspaceView struct {
	config.Workspace
	Runtime runner.WorkspaceRuntimeState `json:"runtime"`
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	list := s.deps.Store.ListWorkspaces()
	views := make([]workspaceView, len(list))
	for i, ws := range list {
		views[i] = workspaceView{
			Workspace: ws,
			Runtime:   s.deps.Runner.State(ws.ID),
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": views})
}

func (s *Server) handleAddWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name            string `json:"name"`
		Path            string `json:"path"`
		Group           string `json:"group"`
		DefaultProvider string `json:"defaultProvider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	ws, err := s.deps.Store.AddWorkspace(body.Name, body.Path, body.Group, body.DefaultProvider)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, workspaceView{
		Workspace: ws,
		Runtime:   s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleUpdateWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name            string `json:"name"`
		Group           string `json:"group"`
		DefaultProvider string `json:"defaultProvider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	ws, err := s.deps.Store.UpdateWorkspace(id, body.Name, body.Group, body.DefaultProvider)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, workspaceView{
		Workspace: ws,
		Runtime:   s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, hadWS := s.deps.Store.GetWorkspace(id)
	s.deps.Runner.StopWorkspace(id, true)
	if s.deps.DevStack != nil && hadWS {
		_ = s.deps.DevStack.StopAll(ws)
	}
	if s.repoChats != nil {
		_, _ = s.repoChats.StopAll(id)
	}
	s.getSelfDev().CancelWorkspace(id)
	if s.deps.Pipeline != nil {
		for _, run := range s.deps.Pipeline.ListRuns(id) {
			if run != nil && (run.Status == pipeline.RunRunning || run.Status == pipeline.RunAwaitingApproval || run.Status == pipeline.RunBlocked) {
				_, _ = s.deps.Pipeline.Abort(id, run.ID)
			}
		}
	}
	if s.deps.Scheduler != nil {
		for _, sched := range s.deps.Scheduler.List(id) {
			_ = s.deps.Scheduler.Delete(id, sched.ID)
		}
	}
	if err := s.deps.Store.DeleteWorkspace(id); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleSetupHarness(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	res, err := config.SetupHarness(ws.Path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "harness",
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("1-Klick Harness-Setup (.agent/) abgeschlossen: %d erstellt, %d aktualisiert, %d geschützt/übersprungen.", len(res.Created), len(res.Updated), len(res.Skipped)),
		Data:        map[string]any{"result": res},
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReadDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	content, err := config.ReadDoc(ws.Path, name)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "content": content})
}

func (s *Server) handleWriteDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := config.WriteDoc(ws.Path, name, body.Content); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "user",
		Type:        bus.EventHandoff,
		Message:     fmt.Sprintf("%s gespeichert.", name),
	})
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "saved": true})
}

func (s *Server) handleListSubagents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	agents, err := config.ListSubagents(ws.Path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": agents})
}

func (s *Server) handleSaveSubagent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := config.SaveSubagent(ws.Path, name, body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "saved": true})
}

func (s *Server) handleRunJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Provider     string                `json:"provider"`
		Model        string                `json:"model"`
		Effort       string                `json:"effort"`
		Mode         string                `json:"mode"`
		Prompt       string                `json:"prompt"`
		AgentName    string                `json:"agentName"`
		Subagent     string                `json:"subagent"`
		Access       string                `json:"access"`
		TimeoutSec   int                   `json:"timeoutSec"`
		RunID        string                `json:"runId"`
		ParentSpanID string                `json:"parentSpanId"`
		Context      runner.ContextOptions `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:     body.Provider,
		Model:        body.Model,
		Effort:       body.Effort,
		Mode:         body.Mode,
		Prompt:       body.Prompt,
		AgentName:    body.AgentName,
		Subagent:     body.Subagent,
		Access:       body.Access,
		TimeoutSec:   body.TimeoutSec,
		RunID:        body.RunID,
		ParentSpanID: body.ParentSpanID,
		TaskSummary:  body.Prompt,
		Context:      body.Context,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleStopWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		ClearQueue bool `json:"clearQueue"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	stopped, cleared := s.deps.Runner.StopWorkspace(id, body.ClearQueue)
	writeJSON(w, http.StatusOK, map[string]any{
		"stoppedActive": stopped,
		"clearedQueue":  cleared,
		"runtime":       s.deps.Runner.State(id),
	})
}

func (s *Server) handleCancelQueuedJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	jobID := r.PathValue("jobId")
	ok := s.deps.Runner.CancelQueuedJob(id, jobID)
	if !ok {
		writeErr(w, http.StatusNotFound, "queued job not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled": jobID,
		"runtime":  s.deps.Runner.State(id),
	})
}

func (s *Server) handleWorkspaceEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	events := s.deps.Bus.History(id, limit)
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}
