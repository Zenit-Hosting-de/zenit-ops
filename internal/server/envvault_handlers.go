package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
)

// --- EnvVault & Secret Hygiene ---

func recommendWorkspaceMCPs(ws config.Workspace) []envarch.MCPServerSpec {
	exePath := resolveEnvArchBinaryPath()
	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		BinaryPath: exePath,
	})
	return envarch.RecommendMCPs(profile, exePath)
}

func (s *Server) handleEnvVaultReport(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	mcps := recommendWorkspaceMCPs(ws)
	report := envvault.ScanWorkspace(ws, mcps)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleEnvVaultSync(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req envvault.SyncRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	mcps := recommendWorkspaceMCPs(ws)
	res, err := envvault.SyncMissing(ws.Path, mcps, req)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEnvVaultSet(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req envvault.SetVarRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	key := strings.TrimSpace(req.Key)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "key is required")
		return
	}

	if err := envvault.SetVariable(ws.Path, req); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	targetFile := strings.TrimSpace(req.TargetFile)
	if targetFile == "" {
		targetFile = ".env"
	}

	// Never echo back raw secret values in the HTTP response.
	writeJSON(w, http.StatusOK, map[string]any{
		"saved":      true,
		"key":        key,
		"targetFile": targetFile,
	})
}
