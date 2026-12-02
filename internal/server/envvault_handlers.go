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

func resolveEnvVaultTarget(ws config.Workspace, rawLayerID string) (repoPath string, resolvedLayerID string, found bool) {
	layerID := strings.TrimSpace(rawLayerID)
	if layerID == "" || strings.EqualFold(layerID, "root") {
		return ws.Path, "", true
	}

	layer, ok := findLayer(ws, layerID)
	if !ok {
		for _, candidate := range ws.Layers {
			if strings.EqualFold(strings.TrimSpace(candidate.Name), layerID) {
				layer = candidate
				ok = true
				break
			}
		}
	}
	if !ok {
		return "", "", false
	}

	resolved := strings.TrimSpace(config.ResolveLayerPath(ws.Path, layer.Path, layer.Role))
	if resolved == "" {
		resolved = ws.Path
	}
	return resolved, layer.ID, true
}

func extractEnvVaultLayerID(r *http.Request, bodyLayerID string) string {
	if v := strings.TrimSpace(bodyLayerID); v != "" {
		return v
	}
	if r == nil || r.URL == nil {
		return ""
	}
	if v := strings.TrimSpace(r.URL.Query().Get("layerId")); v != "" {
		return v
	}
	return strings.TrimSpace(r.URL.Query().Get("layer"))
}

func (s *Server) handleEnvVaultSync(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		envvault.SyncRequest
		LayerID string `json:"layerId"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetPath, _, found := resolveEnvVaultTarget(ws, extractEnvVaultLayerID(r, body.LayerID))
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	mcps := recommendWorkspaceMCPs(ws)
	res, err := envvault.SyncMissing(targetPath, mcps, body.SyncRequest)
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

	var body struct {
		envvault.SetVarRequest
		LayerID string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeErr(w, http.StatusBadRequest, "key is required")
		return
	}

	targetPath, resolvedLayerID, found := resolveEnvVaultTarget(ws, extractEnvVaultLayerID(r, body.LayerID))
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	if err := envvault.SetVariable(targetPath, body.SetVarRequest); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	targetFile := strings.TrimSpace(body.TargetFile)
	if targetFile == "" {
		targetFile = ".env"
	}

	// Never echo back raw secret values in the HTTP response.
	resp := map[string]any{
		"saved":      true,
		"key":        key,
		"targetFile": targetFile,
	}
	if resolvedLayerID != "" {
		resp["layerId"] = resolvedLayerID
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleEnvVaultDelete(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		LayerID    string `json:"layerId"`
		FileName   string `json:"fileName"`
		TargetFile string `json:"targetFile"`
		Key        string `json:"key"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	q := r.URL.Query()
	key := strings.TrimSpace(body.Key)
	if key == "" {
		key = strings.TrimSpace(q.Get("key"))
	}
	if key == "" {
		writeErr(w, http.StatusBadRequest, "key is required")
		return
	}

	fileName := strings.TrimSpace(body.FileName)
	if fileName == "" {
		fileName = strings.TrimSpace(body.TargetFile)
	}
	if fileName == "" {
		fileName = strings.TrimSpace(q.Get("fileName"))
	}
	if fileName == "" {
		fileName = strings.TrimSpace(q.Get("targetFile"))
	}

	targetPath, resolvedLayerID, found := resolveEnvVaultTarget(ws, extractEnvVaultLayerID(r, body.LayerID))
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	if err := envvault.DeleteVariable(targetPath, fileName, key); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "not found") || strings.Contains(lower, "does not exist") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if fileName == "" {
		fileName = ".env"
	}
	mcps := recommendWorkspaceMCPs(ws)
	report := envvault.ScanWorkspace(ws, mcps)

	resp := map[string]any{
		"deleted":  true,
		"key":      key,
		"fileName": fileName,
		"report":   report,
	}
	if resolvedLayerID != "" {
		resp["layerId"] = resolvedLayerID
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleEnvVaultSyncExample(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		LayerID string `json:"layerId"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetPath, resolvedLayerID, found := resolveEnvVaultTarget(ws, extractEnvVaultLayerID(r, body.LayerID))
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	res, err := envvault.SyncToExample(targetPath)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	mcps := recommendWorkspaceMCPs(ws)
	report := envvault.ScanWorkspace(ws, mcps)

	resp := map[string]any{
		"result":      res,
		"report":      report,
		"targetFile":  res.TargetFile,
		"addedKeys":   res.AddedKeys,
		"skippedKeys": res.SkippedKeys,
		"message":     res.Message,
	}
	if resolvedLayerID != "" {
		resp["layerId"] = resolvedLayerID
	}
	writeJSON(w, http.StatusOK, resp)
}
