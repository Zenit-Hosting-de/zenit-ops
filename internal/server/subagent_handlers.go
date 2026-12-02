package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func (s *Server) handleSpawnSubagent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req runner.SpawnSubagentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	run, err := s.deps.Runner.SpawnSubagent(r.Context(), ws, req)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	statusCode := http.StatusAccepted
	if req.Wait {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, map[string]any{
		"run":     run,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleListSubagentRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runs := s.deps.Runner.ListSubagentRuns(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"runs":    runs,
		"runtime": s.deps.Runner.State(id),
	})
}

func (s *Server) handleGetSubagentRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	run, ok := s.deps.Runner.GetSubagentRun(id, runID)
	if !ok {
		writeErr(w, http.StatusNotFound, "subagent run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleCancelSubagentRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	run, err := s.deps.Runner.CancelSubagentRun(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":     run,
		"runtime": s.deps.Runner.State(id),
	})
}

func (s *Server) handlePipelinePrePlan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ticket := strings.TrimSpace(body.Ticket)
	if ticket == "" {
		writeErr(w, http.StatusBadRequest, "ticket is required")
		return
	}
	plan := pipeline.BuildGraphPrePlan(ws, ticket)
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}
