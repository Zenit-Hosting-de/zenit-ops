package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/repochats"
)

func (s *Server) handleListRepoChats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	sessions := s.getRepoChats().EnsureWorkspaceChats(ws)
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleSendRepoChatMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req repochats.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sessions, startedLayers, err := s.getRepoChats().SendMessage(ws, req)
	if err != nil {
		status := http.StatusBadRequest
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "läuft bereits") || strings.Contains(lower, "already running") {
			status = http.StatusConflict
		} else if strings.Contains(lower, "budget") {
			status = http.StatusTooManyRequests
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"sessions":      sessions,
		"startedLayers": startedLayers,
	})
}

func (s *Server) handleStopRepoChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	s.getRepoChats().EnsureWorkspaceChats(ws)
	sess, _ := s.getRepoChats().StopChat(ws.ID, layerID)
	if sess.LayerID == "" {
		if existing, found := s.getRepoChats().GetSession(ws, layerID); found {
			sess = existing
		} else {
			writeErr(w, http.StatusNotFound, "repo chat layer not found")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (s *Server) handleStopAllRepoChats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	stopped, sessions := s.getRepoChats().StopAll(ws.ID)
	if len(sessions) == 0 {
		sessions = s.getRepoChats().EnsureWorkspaceChats(ws)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stopped":  stopped,
		"sessions": sessions,
	})
}

func (s *Server) handleResetRepoChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	sess, err := s.getRepoChats().ResetChat(ws, layerID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (s *Server) handleOpenRepoChatTerminal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	res, err := s.getRepoChats().OpenInTerminal(ws, layerID, body.Provider, body.Model)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOpenRepoChatTerminals(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerIDs []string `json:"layerIds"`
		Provider string   `json:"provider"`
		Model    string   `json:"model"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	results, err := s.getRepoChats().OpenMultipleInTerminals(ws, body.LayerIDs, body.Provider, body.Model)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	launchedCount := 0
	for _, res := range results {
		if res.Launched {
			launchedCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results":       results,
		"launchedCount": launchedCount,
	})
}

func (s *Server) handleAnswerRepoChatQuestions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req repochats.AnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sess, err := s.getRepoChats().AnswerQuestions(ws, layerID, req)
	if err != nil {
		status := http.StatusBadRequest
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "nicht gefunden") || strings.Contains(lower, "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(lower, "läuft bereits") || strings.Contains(lower, "already running") {
			status = http.StatusConflict
		} else if strings.Contains(lower, "budget") {
			status = http.StatusTooManyRequests
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"session": sess})
}

func (s *Server) handleAnswerRepoChatQuestionsBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req repochats.BatchAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sessions, startedLayers, err := s.getRepoChats().AnswerBatch(ws, req)
	if err != nil {
		status := http.StatusBadRequest
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "läuft bereits") || strings.Contains(lower, "already running") {
			status = http.StatusConflict
		} else if strings.Contains(lower, "budget") {
			status = http.StatusTooManyRequests
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"sessions":      sessions,
		"startedLayers": startedLayers,
	})
}
