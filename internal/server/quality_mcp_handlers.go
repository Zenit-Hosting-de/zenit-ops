package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- Cross-Repo Quality Gate, Native MCP Info & Persistent Job History ---

func (s *Server) handleGetLatestQuality(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	rep, found := quality.LoadLatest(s.deps.Store.DataDir(), ws.ID)
	if !found {
		writeJSON(w, http.StatusOK, map[string]any{"report": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": rep})
}

func (s *Server) handleRunQualityChecks(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		LayerID string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.LayerID)
	if layerID != "" {
		if len(ws.Layers) > 0 {
			if _, found := findLayer(ws, layerID); !found {
				writeErr(w, http.StatusNotFound, fmt.Sprintf("layer %q not found", layerID))
				return
			}
		} else if layerID != "root" {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("layer %q not found", layerID))
			return
		}
	}

	rep, err := quality.RunWorkspace(r.Context(), s.deps.Store.DataDir(), ws, layerID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if s.deps.Bus != nil {
		statusLabel := "PASS"
		if !rep.Passed {
			statusLabel = "FAIL"
		}
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "quality-gate",
			Type:        bus.EventTask,
			Message: fmt.Sprintf(
				"Quality Gate %s (%s): %d/%d Checks bestanden (%d fehlgeschlagen, %.1fs).",
				statusLabel,
				ws.Name,
				rep.PassedChecks,
				rep.TotalChecks,
				rep.FailedChecks,
				rep.DurationSec,
			),
			Data: map[string]any{
				"reportId":     rep.ID,
				"passed":       rep.Passed,
				"totalChecks":  rep.TotalChecks,
				"passedChecks": rep.PassedChecks,
				"failedChecks": rep.FailedChecks,
			},
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"report": rep})
}

func (s *Server) handleAutofixQuality(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		CheckID  string `json:"checkId"`
		LayerID  string `json:"layerId"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	rep, found := quality.LoadLatest(s.deps.Store.DataDir(), ws.ID)
	if !found {
		writeErr(w, http.StatusNotFound, "no quality report found for workspace")
		return
	}

	checkID := strings.TrimSpace(body.CheckID)
	reqLayerID := strings.TrimSpace(body.LayerID)
	if checkID == "" && reqLayerID != "" {
		for _, c := range rep.Checks {
			if !c.Passed && c.LayerID == reqLayerID {
				checkID = c.ID
				break
			}
		}
	}

	check, prompt, ok := quality.BuildAutofixPrompt(rep, checkID)
	if !ok {
		writeErr(w, http.StatusBadRequest, "no failing quality check found to autofix")
		return
	}

	scopedWS := ws
	if strings.TrimSpace(check.RepoPath) != "" {
		scopedWS.Path = check.RepoPath
	}

	targetLayerID := reqLayerID
	if check.LayerID != "" && check.LayerID != "root" {
		targetLayerID = check.LayerID
	}

	prov := strings.TrimSpace(body.Provider)
	model := strings.TrimSpace(body.Model)
	effort := strings.TrimSpace(body.Effort)

	if targetLayerID != "" {
		if layer, exists := findLayer(ws, targetLayerID); exists {
			if strings.TrimSpace(check.RepoPath) == "" {
				scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
			}
			if prov == "" && strings.TrimSpace(layer.Provider) != "" {
				prov = strings.TrimSpace(layer.Provider)
			}
			if model == "" && strings.TrimSpace(layer.Model) != "" {
				model = strings.TrimSpace(layer.Model)
			}
			if effort == "" && strings.TrimSpace(layer.Effort) != "" {
				effort = strings.TrimSpace(layer.Effort)
			}
		}
	}

	if prov == "" {
		prov = strings.TrimSpace(ws.DefaultProvider)
	}
	if prov == "" {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	agentName := "autofix"
	if targetLayerID != "" {
		agentName = "autofix:" + targetLayerID
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "ci_debug",
		Prompt:      prompt,
		AgentName:   agentName,
		LayerID:     targetLayerID,
		TaskSummary: "Autofix: " + check.Name,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleGetMCPInfo(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspaceId"))
	wsPath := ""
	if wsID != "" {
		if ws, ok := s.deps.Store.GetWorkspace(wsID); ok {
			wsPath = ws.Path
		}
	}

	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		exePath = "zenit-ops"
	}

	writeJSON(w, http.StatusOK, mcp.BuildInfo(exePath, wsPath))
}

func (s *Server) handleGetJobHistory(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	jobs := s.deps.Runner.JobHistory(ws.ID, limit)
	if jobs == nil {
		jobs = []runner.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}
