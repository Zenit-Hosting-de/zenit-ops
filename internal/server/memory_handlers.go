package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// handleGetWorkspaceMemory handles GET /api/workspaces/{id}/memory.
func (s *Server) handleGetWorkspaceMemory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mem := config.ReadMemory(ws.ID, ws.Path)
	writeJSON(w, http.StatusOK, mem)
}

// handleSaveWorkspaceMemory handles PUT /api/workspaces/{id}/memory.
func (s *Server) handleSaveWorkspaceMemory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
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
	mem, err := config.WriteMemory(ws.ID, ws.Path, body.Content)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "memory",
			Type:        bus.EventHandoff,
			Message:     "Projekt-Gedächtnis (.agents/memory.md) gespeichert.",
		})
	}
	writeJSON(w, http.StatusOK, mem)
}

// handleAppendWorkspaceMemory handles POST /api/workspaces/{id}/memory/append.
func (s *Server) handleAppendWorkspaceMemory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Category string `json:"category"`
		Entry    string `json:"entry"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(body.Entry) == "" {
		writeErr(w, http.StatusBadRequest, "entry is required")
		return
	}
	mem, err := config.AppendMemoryEntry(ws.ID, ws.Path, body.Category, body.Entry)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "memory",
			Type:        bus.EventHandoff,
			Message:     "Neuer Eintrag im Projekt-Gedächtnis (.agents/memory.md) ergänzt.",
		})
	}
	writeJSON(w, http.StatusOK, mem)
}
