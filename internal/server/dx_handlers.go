package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- System Doctor ---

func (s *Server) handleSystemDoctor(w http.ResponseWriter, r *http.Request) {
	dataDir := strings.TrimSpace(s.deps.DataDir)
	if dataDir == "" && s.deps.Store != nil {
		dataDir = strings.TrimSpace(s.deps.Store.DataDir())
	}
	report := doctor.Run(r.Context(), dataDir, s.deps.Store)
	writeJSON(w, http.StatusOK, report)
}

// --- Saved Templates CRUD ---

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspaceId"))
	templates := s.getDXStore().ListTemplates(wsID)
	if templates == nil {
		templates = []config.SavedTemplate{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": templates})
}

func (s *Server) handleSaveTemplate(w http.ResponseWriter, r *http.Request) {
	var body config.SavedTemplate
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	saved, err := s.getDXStore().UpsertTemplate(body)
	if err != nil {
		if errors.Is(err, config.ErrBuiltinTemplateImmutable) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": saved})
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	tplID := strings.TrimSpace(r.PathValue("tplId"))
	if err := s.getDXStore().DeleteTemplate(tplID); err != nil {
		switch {
		case errors.Is(err, config.ErrBuiltinTemplateImmutable):
			writeErr(w, http.StatusForbidden, err.Error())
		case errors.Is(err, config.ErrDXItemNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": tplID})
}

// --- User Favorites CRUD ---

func (s *Server) handleListFavorites(w http.ResponseWriter, r *http.Request) {
	favorites := s.getDXStore().ListFavorites()
	if favorites == nil {
		favorites = []config.UserFavorite{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"favorites": favorites})
}

func (s *Server) handleAddFavorite(w http.ResponseWriter, r *http.Request) {
	var body config.UserFavorite
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	saved, err := s.getDXStore().AddFavorite(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"favorite": saved})
}

func (s *Server) handleRemoveFavorite(w http.ResponseWriter, r *http.Request) {
	favID := strings.TrimSpace(r.PathValue("favId"))
	if err := s.getDXStore().RemoveFavorite(favID); err != nil {
		if errors.Is(err, config.ErrDXItemNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": favID})
}

// --- User Recents CRUD ---

func (s *Server) handleListRecents(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > 100 {
				n = 100
			}
			limit = n
		}
	}
	recents := s.getDXStore().ListRecents(limit)
	if recents == nil {
		recents = []config.UserRecent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"recents": recents})
}

func (s *Server) handleRecordRecent(w http.ResponseWriter, r *http.Request) {
	var body config.UserRecent
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	list, err := s.getDXStore().RecordRecent(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var recorded config.UserRecent
	if len(list) > 0 {
		recorded = list[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"recent":  recorded,
		"recents": list,
	})
}

// --- Job Rerun ---

func (s *Server) handleRerunJob(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	jobID := r.PathValue("jobId")
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	orig, found := s.deps.Runner.GetHistoryJob(wsID, jobID)
	if !found {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}

	prompt := strings.TrimSpace(orig.RawPrompt)
	if prompt == "" {
		prompt = strings.TrimSpace(orig.Prompt)
	}
	if prompt == "" {
		writeErr(w, http.StatusBadRequest, "original job has no prompt to rerun")
		return
	}

	scopedWS := ws
	if lid := strings.TrimSpace(orig.LayerID); lid != "" {
		if layer, ok := findLayer(ws, lid); ok {
			scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	taskSummary := strings.TrimSpace(orig.TaskSummary)
	if taskSummary == "" {
		taskSummary = prompt
	}

	newJob, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    orig.Provider,
		Model:       orig.Model,
		Effort:      orig.Effort,
		Mode:        orig.Mode,
		Prompt:      prompt,
		AgentName:   orig.AgentName,
		Subagent:    orig.Subagent,
		Access:      orig.Access,
		LayerID:     orig.LayerID,
		TimeoutSec:  orig.TimeoutSec,
		TaskSummary: taskSummary,
		Context:     orig.Context,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     newJob,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}
