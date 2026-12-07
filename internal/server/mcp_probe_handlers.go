package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
)

// --- Live MCP Prober & Interactive Tool Playground ---

func resolveMCPTargetPath(ws config.Workspace, bodyLayerID string, r *http.Request) (string, error) {
	layerID := strings.TrimSpace(bodyLayerID)
	if layerID == "" && r != nil {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	if layerID == "" && r != nil {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	targetPath := strings.TrimSpace(ws.Path)
	if layerID != "" && !strings.EqualFold(layerID, "root") {
		layer, found := findLayer(ws, layerID)
		if !found {
			return "", fmt.Errorf("%w: %s", errGraphLayerNotFound, layerID)
		}
		targetPath = config.ResolveLayerPath(ws.Path, layer.Path, layer.Role)
	}
	if targetPath == "" {
		return "", errors.New("workspace path is empty")
	}
	if config.IsProtectedPath(targetPath) {
		return "", config.ErrProtectedPath
	}
	return targetPath, nil
}

func (s *Server) handleProbeMCPServers(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		ServerIDs []string `json:"serverIds"`
		LayerID   string   `json:"layerId"`
		Confirm   bool     `json:"confirm"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetPath, err := resolveMCPTargetPath(ws, body.LayerID, r)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	results, plan := mcp.ProbeWorkspaceConfigs(r.Context(), targetPath, resolveEnvArchBinaryPath(), body.ServerIDs, body.Confirm)
	if len(plan) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"results":              []mcp.ProbeResult{},
			"requiresConfirmation": true,
			"commands":             plan,
		})
		return
	}
	if results == nil {
		results = []mcp.ProbeResult{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func (s *Server) handleCallMCPTool(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Tool    string         `json:"tool"`
		Args    map[string]any `json:"args"`
		LayerID string         `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	toolName := strings.TrimSpace(body.Tool)
	if toolName == "" {
		writeErr(w, http.StatusBadRequest, "tool is required")
		return
	}

	targetPath, err := resolveMCPTargetPath(ws, body.LayerID, r)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	res := mcp.CallLocalTool(r.Context(), mcp.Options{
		DataDir:       s.resolveServerDataDir(),
		WorkspacePath: targetPath,
		WorkspaceID:   ws.ID,
		Version:       s.deps.Version,
	}, toolName, body.Args)

	writeJSON(w, http.StatusOK, res)
}
