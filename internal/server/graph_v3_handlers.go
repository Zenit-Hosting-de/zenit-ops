package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// --- v1.5.0: Graph Engine v3 (Communities, Arch Guard, History, Subgraph & Export) ---

// resolveGraphRepoPath resolves the workspace root (or requested layer path) and enforces
// protected path checks without eagerly building or loading the graph.
func resolveGraphRepoPath(ws config.Workspace, layerID string) (string, error) {
	trimmedLayer := strings.TrimSpace(layerID)
	repoPath := strings.TrimSpace(ws.Path)
	if trimmedLayer != "" {
		layer, found := findLayer(ws, trimmedLayer)
		if !found {
			return "", fmt.Errorf("%w: %s", errGraphLayerNotFound, trimmedLayer)
		}
		repoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
	}

	if strings.TrimSpace(repoPath) == "" {
		return "", errors.New("workspace path is empty")
	}
	if config.IsProtectedPath(repoPath) {
		return "", config.ErrProtectedPath
	}
	return repoPath, nil
}

func isArchRuleValidationErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.HasPrefix(msg, "rule[") || strings.Contains(msg, "darf nicht leer sein")
}

func (s *Server) handleGraphCommunities(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	g, _, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.DetectCommunities(g))
}

func (s *Server) handleGraphArchGuard(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.EvaluateArchRules(repoPath, g, nil))
}

func (s *Server) handleSaveGraphArchRules(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Rules []codegraph.ArchRule `json:"rules"`
		Layer string               `json:"layer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	repoPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	if _, err := codegraph.SaveArchRules(repoPath, body.Rules); err != nil {
		switch {
		case errors.Is(err, config.ErrProtectedPath):
			writeErr(w, http.StatusForbidden, err.Error())
		case isArchRuleValidationErr(err):
			writeErr(w, http.StatusBadRequest, err.Error())
		default:
			writeErr(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	g, _, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.EvaluateArchRules(repoPath, g, nil))
}

func (s *Server) handleGraphHistory(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	repoPath, err := resolveGraphRepoPath(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	limit := 30
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, parseErr := strconv.Atoi(rawLimit); parseErr == nil && parsed > 0 {
			limit = parsed
		}
	}

	// Only POST (CSRF-checked) records a new checkpoint; GET just reads the history file.
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusOK, codegraph.LoadHistory(repoPath, limit))
		return
	}
	report, err := s.graphEngine().RecordAndLoadHistory(repoPath, limit)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphSubgraph(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		codegraph.SubgraphRequest
		Layer string `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	seeds := make([]string, 0, len(body.Seeds))
	for _, seed := range body.Seeds {
		if trimmed := strings.TrimSpace(seed); trimmed != "" {
			seeds = append(seeds, trimmed)
		}
	}
	if len(seeds) == 0 {
		writeErr(w, http.StatusBadRequest, "seeds is required")
		return
	}
	body.SubgraphRequest.Seeds = seeds

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	repoPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	g, idx, err := s.graphEngine().GetIndexed(repoPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	res := codegraph.ExtractSubgraph(g, idx, body.SubgraphRequest)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGraphExport(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		codegraph.ExportOptions
		Layer string `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	g, _, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	res := codegraph.ExportGraph(g, body.ExportOptions)
	writeJSON(w, http.StatusOK, res)
}
