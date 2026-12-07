package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
)

var (
	envSnippetStoresMu sync.Mutex
	envSnippetStores   = make(map[string]*environments.SnippetStore)
)

func (s *Server) getEnvironmentSnippetStore() (*environments.SnippetStore, error) {
	dataDir := strings.TrimSpace(s.deps.DataDir)
	if dataDir == "" && s.deps.Store != nil {
		dataDir = strings.TrimSpace(s.deps.Store.DataDir())
	}
	if dataDir == "" {
		return nil, errors.New("snippet store not configured")
	}

	envSnippetStoresMu.Lock()
	defer envSnippetStoresMu.Unlock()
	if existing, ok := envSnippetStores[dataDir]; ok {
		return existing, nil
	}
	created, err := environments.NewSnippetStore(dataDir)
	if err != nil {
		return nil, err
	}
	envSnippetStores[dataDir] = created
	return created, nil
}

// handleEnvironmentHealth handles POST /api/workspaces/{id}/environments/{envId}/health.
func (s *Server) handleEnvironmentHealth(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	// Loopback requests to the daemon skip token auth, so probing its own port must stay blocked.
	target := strings.TrimSpace(env.HealthURL)
	if target == "" {
		target = strings.TrimSpace(env.BaseURL)
	}
	if u, err := url.Parse(target); err == nil && apistudio.IsSelfTarget(u) {
		writeJSON(w, http.StatusOK, environments.HealthProbeResult{
			URL:       target,
			Error:     "Health-Check auf den eigenen Zenit-Ops-Port ist gesperrt (SSRF-Schutz).",
			CheckedAt: time.Now().UTC(),
		})
		return
	}

	res := environments.ProbeHealth(r.Context(), env)
	writeJSON(w, http.StatusOK, res)
}

// handleEnvironmentK8sPodLogs handles GET /api/workspaces/{id}/environments/{envId}/k8s/pods/{podName}/logs?tail=120.
func (s *Server) handleEnvironmentK8sPodLogs(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	podName := strings.TrimSpace(r.PathValue("podName"))
	if podName == "" {
		writeErr(w, http.StatusBadRequest, "podName is required")
		return
	}

	tail := 120
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if parsed, err := strconv.Atoi(rawTail); err == nil && parsed > 0 {
			tail = parsed
		}
	}
	if tail > 2000 {
		tail = 2000
	}

	resp := map[string]any{
		"namespace": env.KubeNamespace,
		"podName":   podName,
		"tail":      tail,
		"logs":      "",
	}
	k8sSvc := s.k8sForSSHHost(env.Database.SSHHostID)
	if k8sSvc == nil {
		resp["error"] = "kubernetes service not configured"
		writeJSON(w, http.StatusOK, resp)
		return
	}

	logs, err := k8sSvc.PodLogs(r.Context(), env.KubeContext, env.KubeNamespace, podName, tail)
	resp["logs"] = logs
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleListEnvironmentDBSnippets handles GET /api/workspaces/{id}/environments/{envId}/db/snippets.
func (s *Server) handleListEnvironmentDBSnippets(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	store, err := s.getEnvironmentSnippetStore()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"snippets": environments.BuiltInPostgresSnippets(),
		})
		return
	}
	snippets := store.List(ws.ID, env.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"snippets": snippets,
	})
}

// handleCreateEnvironmentDBSnippet handles POST /api/workspaces/{id}/environments/{envId}/db/snippets.
func (s *Server) handleCreateEnvironmentDBSnippet(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	var body environments.SQLSnippet
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	store, err := s.getEnvironmentSnippetStore()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	created, err := store.Create(ws.ID, env.ID, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleDeleteEnvironmentDBSnippet handles DELETE /api/workspaces/{id}/environments/{envId}/db/snippets/{snippetId}.
func (s *Server) handleDeleteEnvironmentDBSnippet(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	snippetID := strings.TrimSpace(r.PathValue("snippetId"))
	if snippetID == "" {
		writeErr(w, http.StatusBadRequest, "snippetId is required")
		return
	}

	store, err := s.getEnvironmentSnippetStore()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err := store.Delete(ws.ID, env.ID, snippetID); err != nil {
		if errors.Is(err, environments.ErrSnippetNotFound) || errors.Is(err, environments.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": snippetID,
	})
}
