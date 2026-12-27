package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- DevOps Module 1: Releases ---

func resolveReleaseTarget(ws config.Workspace, layerID string) (string, string, string) {
	layerID = strings.TrimSpace(layerID)
	if layerID != "" {
		for _, l := range ws.Layers {
			if l.ID == layerID {
				resolved := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
				name := strings.TrimSpace(l.Name)
				if name == "" {
					name = l.ID
				}
				return ws.ID + ":" + l.ID, ws.Name + " / " + name, resolved
			}
		}
	}
	return ws.ID, ws.Name, ws.Path
}

func (s *Server) handleReleasePlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("workspaceId"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	key, name, repoPath := resolveReleaseTarget(ws, layerID)
	plan, err := s.deps.Releases.Plan(r.Context(), key, name, repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleUpdateReleaseChecklist(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("workspaceId")
	var body struct {
		LayerID   string                   `json:"layerId"`
		Checklist []releases.ChecklistItem `json:"checklist"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	key := wsID
	if layerID != "" {
		key = wsID + ":" + layerID
	}
	updated, err := s.deps.Releases.UpdateChecklist(key, body.Checklist)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checklist": updated})
}

func (s *Server) handleRefineReleaseNotes(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("workspaceId"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Provider string `json:"provider"`
		LayerID  string `json:"layerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	key, name, repoPath := resolveReleaseTarget(ws, layerID)
	plan, err := s.deps.Releases.Plan(r.Context(), key, name, repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	prompt := s.deps.Releases.BuildRefinePrompt(plan)
	scopedWS := ws
	if repoPath != "" {
		scopedWS.Path = repoPath
	}
	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:  body.Provider,
		Mode:      "release_notes",
		Prompt:    prompt,
		AgentName: "master->release",
		LayerID:   layerID,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}
