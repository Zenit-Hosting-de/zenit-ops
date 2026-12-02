package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func resolveSubagentTargetPath(ws config.Workspace, layerID string) (string, error) {
	trimmed := strings.TrimSpace(layerID)
	targetPath := strings.TrimSpace(ws.Path)
	if trimmed != "" && !strings.EqualFold(trimmed, "root") {
		layer, found := findLayer(ws, trimmed)
		if !found {
			return "", fmt.Errorf("%w: %s", errGraphLayerNotFound, trimmed)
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

func normalizeSubagentRefParam(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimSuffix(trimmed, ".md")
	trimmed = strings.TrimSuffix(trimmed, ".MD")
	lower := strings.ToLower(strings.TrimSpace(trimmed))
	var sb strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else if r == ' ' || r == '.' {
			sb.WriteByte('-')
		}
	}
	return strings.Trim(sb.String(), "-_")
}

func writeSubagentConfigErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errGraphLayerNotFound),
		errors.Is(err, config.ErrSubagentNotFound),
		errors.Is(err, config.ErrSubagentTemplateNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, config.ErrProtectedPath):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, config.ErrSubagentExists):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, config.ErrInvalidSubagent):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) handleSubagentCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"templates":  config.BuiltinSubagentCatalog(),
		"categories": config.SubagentCategories(),
	})
}

func (s *Server) handleInstallSubagentTemplates(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		TemplateIDs []string `json:"templateIds"`
		TemplateID  string   `json:"templateId"`
		Overwrite   bool     `json:"overwrite"`
		LayerID     string   `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	targetPath, err := resolveSubagentTargetPath(ws, layerID)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}

	singleID := strings.TrimSpace(body.TemplateID)
	var installed []config.SubagentSpec

	if len(body.TemplateIDs) == 0 && singleID != "" {
		sel := strings.ToLower(singleID)
		if sel == "all" || sel == "*" || sel == "recommended" {
			installed, err = config.InstallSubagentBundle(targetPath, []string{sel}, body.Overwrite)
			if err != nil {
				writeSubagentConfigErr(w, err)
				return
			}
		} else {
			spec, instErr := config.InstallSubagentTemplate(targetPath, singleID, body.Overwrite)
			if instErr != nil {
				writeSubagentConfigErr(w, instErr)
				return
			}
			installed = []config.SubagentSpec{spec}
		}
	} else {
		ids := make([]string, 0, len(body.TemplateIDs)+1)
		for _, tid := range body.TemplateIDs {
			if trimmed := strings.TrimSpace(tid); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
		if singleID != "" {
			ids = append(ids, singleID)
		}
		if len(ids) == 0 {
			writeErr(w, http.StatusBadRequest, "templateId or templateIds is required")
			return
		}
		installed, err = config.InstallSubagentBundle(targetPath, ids, body.Overwrite)
		if err != nil {
			writeSubagentConfigErr(w, err)
			return
		}
	}
	if installed == nil {
		installed = []config.SubagentSpec{}
	}

	agents, err := config.ListSubagents(targetPath)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}
	if agents == nil {
		agents = []config.AgentFile{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"installed": installed,
		"agents":    agents,
	})
}

func (s *Server) handleSaveSubagentSpec(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		config.SubagentSpec
		LayerID string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	targetPath, err := resolveSubagentTargetPath(ws, layerID)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}

	spec := body.SubagentSpec
	pathName := strings.TrimSpace(r.PathValue("name"))
	if pathName != "" {
		if strings.Contains(pathName, "..") || strings.ContainsAny(pathName, `/\`) {
			writeErr(w, http.StatusBadRequest, "invalid subagent name")
			return
		}
		if config.IsProtectedPath(pathName) {
			writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
			return
		}
		normPath := normalizeSubagentRefParam(pathName)
		if normPath == "" {
			writeErr(w, http.StatusBadRequest, "invalid subagent name")
			return
		}
		if rawBodyID := strings.TrimSpace(spec.ID); rawBodyID != "" {
			if strings.Contains(rawBodyID, "..") || strings.ContainsAny(rawBodyID, `/\`) {
				writeErr(w, http.StatusBadRequest, "invalid subagent id")
				return
			}
			normBody := normalizeSubagentRefParam(rawBodyID)
			if !strings.EqualFold(normBody, normPath) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("subagent id %q does not match path parameter %q", spec.ID, pathName))
				return
			}
		}
		spec.ID = normPath
	} else if strings.TrimSpace(spec.ID) == "" && strings.TrimSpace(spec.Name) == "" {
		writeErr(w, http.StatusBadRequest, "subagent id is required")
		return
	}

	saved, err := config.SaveSubagentSpec(targetPath, spec)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}

	agents, err := config.ListSubagents(targetPath)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}
	if agents == nil {
		agents = []config.AgentFile{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"spec":   saved,
		"agents": agents,
	})
}

func (s *Server) handleDeleteSubagent(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "subagent name is required")
		return
	}

	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	targetPath, err := resolveSubagentTargetPath(ws, layerID)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}

	if err := config.DeleteSubagentSpec(targetPath, name); err != nil {
		writeSubagentConfigErr(w, err)
		return
	}

	agents, err := config.ListSubagents(targetPath)
	if err != nil {
		writeSubagentConfigErr(w, err)
		return
	}
	if agents == nil {
		agents = []config.AgentFile{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": name,
		"agents":  agents,
	})
}

func (s *Server) handleDiffSubagentWorktree(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := strings.TrimSpace(r.PathValue("runId"))
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}
	if runID == "" {
		writeErr(w, http.StatusBadRequest, "runId is required")
		return
	}

	diff, err := s.deps.Runner.DiffSubagentWorktree(id, runID)
	if err != nil {
		status := http.StatusConflict
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleMergeSubagentWorktree(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := strings.TrimSpace(r.PathValue("runId"))
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}
	if runID == "" {
		writeErr(w, http.StatusBadRequest, "runId is required")
		return
	}

	var body struct {
		Strategy string `json:"strategy"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	res, err := s.deps.Runner.MergeSubagentWorktree(r.Context(), ws, runID, body.Strategy)
	if err != nil {
		status := http.StatusConflict
		lower := strings.ToLower(err.Error())
		switch {
		case strings.Contains(lower, "not found"):
			status = http.StatusNotFound
		case strings.Contains(lower, "invalid merge strategy"):
			status = http.StatusBadRequest
		}
		if res != nil {
			writeJSON(w, status, map[string]any{
				"error":  err.Error(),
				"result": res,
			})
			return
		}
		writeErr(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCleanupSubagentWorktree(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := strings.TrimSpace(r.PathValue("runId"))
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}
	if runID == "" {
		writeErr(w, http.StatusBadRequest, "runId is required")
		return
	}

	if err := s.deps.Runner.CleanupSubagentWorktree(id, runID); err != nil {
		status := http.StatusConflict
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}

	resp := map[string]any{
		"cleaned": true,
		"runId":   runID,
	}
	if run, found := s.deps.Runner.GetSubagentRun(id, runID); found {
		resp["run"] = run
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSpawnSubagent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req runner.SpawnSubagentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	run, err := s.deps.Runner.SpawnSubagent(r.Context(), ws, req)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	statusCode := http.StatusAccepted
	if req.Wait {
		statusCode = http.StatusOK
	}
	writeJSON(w, statusCode, map[string]any{
		"run":     run,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleListSubagentRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runs := s.deps.Runner.ListSubagentRuns(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"runs":    runs,
		"runtime": s.deps.Runner.State(id),
	})
}

func (s *Server) handleGetSubagentRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	run, ok := s.deps.Runner.GetSubagentRun(id, runID)
	if !ok {
		writeErr(w, http.StatusNotFound, "subagent run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleCancelSubagentRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	run, err := s.deps.Runner.CancelSubagentRun(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":     run,
		"runtime": s.deps.Runner.State(id),
	})
}

func (s *Server) handlePipelinePrePlan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ticket := strings.TrimSpace(body.Ticket)
	if ticket == "" {
		writeErr(w, http.StatusBadRequest, "ticket is required")
		return
	}
	plan := pipeline.BuildGraphPrePlan(ws, ticket)
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}
