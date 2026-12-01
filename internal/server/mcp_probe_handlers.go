package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
)

// --- Live MCP Prober & Interactive Tool Playground ---

func (s *Server) handleProbeMCPServers(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		ServerIDs []string `json:"serverIds"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	results := mcp.ProbeWorkspaceConfigs(r.Context(), ws.Path, resolveEnvArchBinaryPath(), body.ServerIDs)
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
		Tool string         `json:"tool"`
		Args map[string]any `json:"args"`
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

	res := mcp.CallLocalTool(r.Context(), mcp.Options{
		DataDir:       s.resolveServerDataDir(),
		WorkspacePath: ws.Path,
		WorkspaceID:   ws.ID,
		Version:       s.deps.Version,
	}, toolName, body.Args)

	writeJSON(w, http.StatusOK, res)
}
