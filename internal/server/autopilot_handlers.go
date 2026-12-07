package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func (s *Server) requireAutopilot(w http.ResponseWriter) bool {
	if s.deps.Autopilot == nil {
		writeErr(w, http.StatusServiceUnavailable, "autopilot engine not configured")
		return false
	}
	return true
}

func (s *Server) resolveAutopilotProvider(ws config.Workspace) string {
	if prov := strings.TrimSpace(ws.DefaultProvider); prov != "" {
		return prov
	}
	if s.deps.Store != nil {
		return strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	return ""
}

// handleGetAutopilot handles GET /api/workspaces/{id}/autopilot.
func (s *Server) handleGetAutopilot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	cfg := s.deps.Autopilot.GetConfig(ws.ID)
	goals := s.deps.Autopilot.ListGoalsWithProgress(ws.ID)
	if goals == nil {
		goals = []autopilot.Goal{}
	}

	activeRuns := 0
	if s.deps.Pipeline != nil {
		for _, run := range s.deps.Pipeline.ListRuns(ws.ID) {
			if run == nil {
				continue
			}
			switch run.Status {
			case pipeline.RunRunning, pipeline.RunAwaitingApproval, pipeline.RunBlocked:
				activeRuns++
			}
		}
	}

	queuedTasks := 0
	if s.deps.Tasks != nil {
		for _, t := range s.deps.Tasks.List(ws.ID) {
			if t.Status == tasks.StatusBacklog {
				queuedTasks++
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"autopilot":   cfg,
		"goals":       goals,
		"activeRuns":  activeRuns,
		"queuedTasks": queuedTasks,
	})
}

// handleUpdateAutopilot handles PUT /api/workspaces/{id}/autopilot.
func (s *Server) handleUpdateAutopilot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	var body struct {
		Enabled                *bool     `json:"enabled"`
		MaxConcurrentPipelines *int      `json:"maxConcurrentPipelines"`
		AutoCreatePRs          *bool     `json:"autoCreatePRs"`
		AutoPRDraft            *bool     `json:"autoPRDraft"`
		AutoMergeToDevelop     *bool     `json:"autoMergeToDevelop"`
		AutoMergeTargetBranch  *string   `json:"autoMergeTargetBranch"`
		ProtectedBranches      *[]string `json:"protectedBranches"`
		UseWorktrees           *bool     `json:"useWorktrees"`
		EnableVerifier         *bool     `json:"enableVerifier"`
		MaxVerifierFixLoops    *int      `json:"maxVerifierFixLoops"`
		AutoPlan               *bool     `json:"autoPlan"`
		DefaultStartLayer      *string   `json:"defaultStartLayer"`
		PauseOnFailure         *bool     `json:"pauseOnFailure"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	// Read-modify-write under the store lock: concurrent saves of different fields must not lose either.
	updated, err := s.deps.Autopilot.UpdateConfig(ws.ID, func(cfg *autopilot.WorkspaceConfig) {
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.MaxConcurrentPipelines != nil {
			cfg.MaxConcurrentPipelines = *body.MaxConcurrentPipelines
		}
		if body.AutoCreatePRs != nil {
			cfg.AutoCreatePRs = *body.AutoCreatePRs
		}
		if body.AutoPRDraft != nil {
			cfg.AutoPRDraft = *body.AutoPRDraft
		}
		if body.AutoMergeToDevelop != nil {
			cfg.AutoMergeToDevelop = *body.AutoMergeToDevelop
		}
		if body.AutoMergeTargetBranch != nil {
			cfg.AutoMergeTargetBranch = strings.TrimSpace(*body.AutoMergeTargetBranch)
		}
		if body.ProtectedBranches != nil {
			cfg.ProtectedBranches = append([]string(nil), (*body.ProtectedBranches)...)
		}
		if body.UseWorktrees != nil {
			cfg.UseWorktrees = *body.UseWorktrees
		}
		if body.EnableVerifier != nil {
			cfg.EnableVerifier = *body.EnableVerifier
		}
		if body.MaxVerifierFixLoops != nil {
			cfg.MaxVerifierFixLoops = *body.MaxVerifierFixLoops
		}
		if body.AutoPlan != nil {
			cfg.AutoPlan = *body.AutoPlan
		}
		if body.DefaultStartLayer != nil {
			cfg.DefaultStartLayer = strings.TrimSpace(*body.DefaultStartLayer)
		}
		if body.PauseOnFailure != nil {
			cfg.PauseOnFailure = *body.PauseOnFailure
		}
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if updated.Enabled {
		s.deps.Autopilot.NotifyWorkspace(ws.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"autopilot": updated})
}

// handleTickAutopilot handles POST /api/workspaces/{id}/autopilot/tick.
func (s *Server) handleTickAutopilot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	res := s.deps.Autopilot.TickWorkspace(ws.ID)
	writeJSON(w, http.StatusOK, res)
}

// handleListGoals handles GET /api/workspaces/{id}/goals.
func (s *Server) handleListGoals(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	goals := s.deps.Autopilot.ListGoalsWithProgress(ws.ID)
	if goals == nil {
		goals = []autopilot.Goal{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"goals": goals})
}

// handleCreateGoal handles POST /api/workspaces/{id}/goals.
func (s *Server) handleCreateGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	var body struct {
		Title                 string                  `json:"title"`
		Description           string                  `json:"description"`
		Priority              tasks.Priority          `json:"priority"`
		TargetLayers          []string                `json:"targetLayers"`
		TargetReleaseTag      string                  `json:"targetReleaseTag"`
		AutoCreatePRs         *bool                   `json:"autoCreatePRs"`
		AutoPRDraft           *bool                   `json:"autoPRDraft"`
		AutoMergeToDevelop    *bool                   `json:"autoMergeToDevelop"`
		AutoMergeTargetBranch *string                 `json:"autoMergeTargetBranch"`
		ProtectedBranches     *[]string               `json:"protectedBranches"`
		UseWorktrees          *bool                   `json:"useWorktrees"`
		EnableVerifier        *bool                   `json:"enableVerifier"`
		MaxVerifierFixLoops   *int                    `json:"maxVerifierFixLoops"`
		AutoPlan              *bool                   `json:"autoPlan"`
		MaxRetriesPerTask     *int                    `json:"maxRetriesPerTask"`
		MaxConcurrentRuns     *int                    `json:"maxConcurrentRuns"`
		StopOnFailure         *bool                   `json:"stopOnFailure"`
		AutoDecompose         string                  `json:"autoDecompose"`
		AutoStart             bool                    `json:"autoStart"`
		Tickets               []autopilot.TicketDraft `json:"tickets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	wsCfg := s.deps.Autopilot.GetConfig(ws.ID)
	goal := autopilot.Goal{
		Title:                 body.Title,
		Description:           body.Description,
		Priority:              body.Priority,
		TargetLayers:          body.TargetLayers,
		TargetReleaseTag:      body.TargetReleaseTag,
		AutoCreatePRs:         wsCfg.AutoCreatePRs,
		AutoPRDraft:           wsCfg.AutoPRDraft,
		AutoMergeToDevelop:    wsCfg.AutoMergeToDevelop,
		AutoMergeTargetBranch: wsCfg.AutoMergeTargetBranch,
		ProtectedBranches:     append([]string(nil), wsCfg.ProtectedBranches...),
		UseWorktrees:          wsCfg.UseWorktrees,
		EnableVerifier:        wsCfg.EnableVerifier,
		MaxVerifierFixLoops:   wsCfg.MaxVerifierFixLoops,
		AutoPlan:              wsCfg.AutoPlan,
		MaxRetriesPerTask:     1,
		MaxConcurrentRuns:     wsCfg.MaxConcurrentPipelines,
		StopOnFailure:         wsCfg.PauseOnFailure,
	}
	if body.AutoCreatePRs != nil {
		goal.AutoCreatePRs = *body.AutoCreatePRs
	}
	if body.AutoPRDraft != nil {
		goal.AutoPRDraft = *body.AutoPRDraft
	}
	if body.AutoMergeToDevelop != nil {
		goal.AutoMergeToDevelop = *body.AutoMergeToDevelop
	}
	if body.AutoMergeTargetBranch != nil {
		goal.AutoMergeTargetBranch = strings.TrimSpace(*body.AutoMergeTargetBranch)
	}
	if body.ProtectedBranches != nil {
		goal.ProtectedBranches = append([]string(nil), (*body.ProtectedBranches)...)
	}
	if body.UseWorktrees != nil {
		goal.UseWorktrees = *body.UseWorktrees
	}
	if body.EnableVerifier != nil {
		goal.EnableVerifier = *body.EnableVerifier
	}
	if body.MaxVerifierFixLoops != nil {
		goal.MaxVerifierFixLoops = *body.MaxVerifierFixLoops
	}
	if body.AutoPlan != nil {
		goal.AutoPlan = *body.AutoPlan
	}
	if body.MaxRetriesPerTask != nil {
		goal.MaxRetriesPerTask = *body.MaxRetriesPerTask
	}
	if body.MaxConcurrentRuns != nil {
		goal.MaxConcurrentRuns = *body.MaxConcurrentRuns
	}
	if body.StopOnFailure != nil {
		goal.StopOnFailure = *body.StopOnFailure
	}

	created, err := s.deps.Autopilot.CreateGoal(ws.ID, goal)
	if err != nil {
		if errors.Is(err, autopilot.ErrInvalidGoal) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	decomposeJobID := ""
	decomposeMode := strings.ToLower(strings.TrimSpace(body.AutoDecompose))
	if len(body.Tickets) > 0 && s.deps.Tasks != nil {
		if _, err := autopilot.MaterializeTickets(s.deps.Tasks, ws.ID, created.ID, body.Tickets); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if decomposeMode == "instant" {
		if _, err := s.deps.Autopilot.DecomposeGoalInstant(ws.ID, created.ID); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if decomposeMode == "ai" && s.deps.Runner != nil {
		prompt := autopilot.BuildAIDecomposePrompt(ws, created)
		if job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
			Provider:    s.resolveAutopilotProvider(ws),
			Mode:        "goal_decompose",
			Prompt:      prompt,
			AgentName:   "master->goal-planner",
			TaskSummary: fmt.Sprintf("AI Goal Decompose: %s", created.Title),
		}); err == nil && job != nil {
			decomposeJobID = job.ID
		}
	}

	if body.AutoStart {
		if _, err := s.deps.Autopilot.StartGoal(ws.ID, created.ID); err == nil {
			s.deps.Autopilot.NotifyWorkspace(ws.ID)
		}
	}

	refreshed, ok := s.deps.Autopilot.GetGoalWithProgress(ws.ID, created.ID)
	if !ok {
		refreshed = created
	}

	linkedTasks := []tasks.Task{}
	if s.deps.Tasks != nil {
		if list := s.deps.Tasks.ListByGoal(ws.ID, created.ID); list != nil {
			linkedTasks = list
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"goal":           refreshed,
		"tasks":          linkedTasks,
		"decomposeJobId": decomposeJobID,
	})
}

// handleUpdateGoal handles PUT /api/workspaces/{id}/goals/{goalId}.
func (s *Server) handleUpdateGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	goalID := r.PathValue("goalId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	var patch autopilot.GoalPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	updated, err := s.deps.Autopilot.UpdateGoal(ws.ID, goalID, patch)
	if err != nil {
		if errors.Is(err, autopilot.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, autopilot.ErrInvalidGoal) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, updated)
}

// handleDeleteGoal handles DELETE /api/workspaces/{id}/goals/{goalId}.
func (s *Server) handleDeleteGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	goalID := r.PathValue("goalId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	deleteTasks := parseForgeBoolQuery(r.URL.Query().Get("deleteTasks"))
	if err := s.deps.Autopilot.DeleteGoal(ws.ID, goalID, deleteTasks); err != nil {
		if errors.Is(err, autopilot.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"deleted": goalID})
}

// handleDecomposeGoal handles POST /api/workspaces/{id}/goals/{goalId}/decompose.
func (s *Server) handleDecomposeGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	goalID := r.PathValue("goalId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	g, ok := s.deps.Autopilot.GetGoalWithProgress(ws.ID, goalID)
	if !ok {
		writeErr(w, http.StatusNotFound, autopilot.ErrNotFound.Error())
		return
	}

	var body struct {
		Mode string `json:"mode"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json payload")
			return
		}
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode == "" {
		mode = "instant"
	}

	switch mode {
	case "instant":
		createdTasks, err := s.deps.Autopilot.DecomposeGoalInstant(ws.ID, goalID)
		if err != nil {
			if errors.Is(err, autopilot.ErrNotFound) {
				writeErr(w, http.StatusNotFound, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if createdTasks == nil {
			createdTasks = []tasks.Task{}
		}
		refreshed, found := s.deps.Autopilot.GetGoalWithProgress(ws.ID, goalID)
		if found {
			g = refreshed
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"goal":  g,
			"tasks": createdTasks,
		})

	case "ai":
		if s.deps.Runner == nil {
			writeErr(w, http.StatusServiceUnavailable, "runner service not available")
			return
		}
		prompt := autopilot.BuildAIDecomposePrompt(ws, g)
		job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
			Provider:    s.resolveAutopilotProvider(ws),
			Mode:        "goal_decompose",
			Prompt:      prompt,
			AgentName:   "master->goal-planner",
			TaskSummary: fmt.Sprintf("AI Goal Decompose: %s", g.Title),
		})
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		existingTasks := []tasks.Task{}
		if s.deps.Tasks != nil {
			if list := s.deps.Tasks.ListByGoal(ws.ID, goalID); list != nil {
				existingTasks = list
			}
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"goal":  g,
			"tasks": existingTasks,
			"jobId": job.ID,
		})

	default:
		writeErr(w, http.StatusBadRequest, "mode must be 'instant' or 'ai'")
	}
}

// handleStartGoal handles POST /api/workspaces/{id}/goals/{goalId}/start.
func (s *Server) handleStartGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	goalID := r.PathValue("goalId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	started, err := s.deps.Autopilot.StartGoal(ws.ID, goalID)
	if err != nil {
		if errors.Is(err, autopilot.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	tick := s.deps.Autopilot.TickWorkspace(ws.ID)
	refreshed, found := s.deps.Autopilot.GetGoalWithProgress(ws.ID, goalID)
	if !found {
		refreshed = started
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"goal": refreshed,
		"tick": tick,
	})
}

// handlePauseGoal handles POST /api/workspaces/{id}/goals/{goalId}/pause.
func (s *Server) handlePauseGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	goalID := r.PathValue("goalId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !s.requireAutopilot(w) {
		return
	}

	paused, err := s.deps.Autopilot.PauseGoal(ws.ID, goalID)
	if err != nil {
		if errors.Is(err, autopilot.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"goal": paused})
}
