package server

import (
	"encoding/json"
	"net/http"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func (s *Server) handleListRulePresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"presets": config.BuiltinRulePresets(),
	})
}

func (s *Server) handleGetPolicies(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pol, err := s.deps.Store.GetPolicy(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":        pol,
		"promptPreview": config.RenderPolicyPromptBlock(pol),
	})
}

func (s *Server) handleSetPolicies(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body config.PolicyConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "ungültige Policy-Daten")
		return
	}
	updated, err := s.deps.Store.SetPolicy(id, body)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: id,
		Provider:    "zenit-ops",
		AgentName:   "policy",
		Type:        bus.EventTask,
		Message:     "Workspace-Regeln & Policies aktualisiert und synchronisiert.",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":        updated,
		"promptPreview": config.RenderPolicyPromptBlock(updated),
	})
}

func (s *Server) handleListRuleFiles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	files, err := config.ListRuleFiles(ws.Path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": files})
}

func (s *Server) handleSaveRuleFile(w http.ResponseWriter, r *http.Request) {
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
	if err := config.SaveRuleFile(ws.Path, name, body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "saved": true})
}

func (s *Server) handleDeleteRuleFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := config.DeleteRuleFile(ws.Path, name); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}
