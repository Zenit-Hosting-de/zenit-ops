package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- Autonomous AI Environment Architect & Smart MCP Provisioner ---

func resolveEnvArchBinaryPath() string {
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return "zenit-ops"
	}
	return exePath
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	err := json.NewDecoder(r.Body).Decode(dst)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (s *Server) handleEnvArchCatalog(w http.ResponseWriter, r *http.Request) {
	exePath := resolveEnvArchBinaryPath()
	writeJSON(w, http.StatusOK, envarch.Catalog(".", exePath))
}

func (s *Server) handleEnvArchAnalyze(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req envarch.AnalyzeRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(req.BinaryPath) == "" {
		req.BinaryPath = resolveEnvArchBinaryPath()
	}

	res := envarch.Analyze(ws, "", req)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEnvArchApply(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req envarch.ApplyRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(req.BinaryPath) == "" {
		req.BinaryPath = resolveEnvArchBinaryPath()
	}

	res, err := envarch.Apply(r.Context(), ws, "", req, s.deps.Memory, s.deps.Store)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if !req.DryRun && s.deps.Bus != nil {
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = fmt.Sprintf(
				"KI-Umgebungs-Setup (%s): %d erstellt, %d aktualisiert, %d geschützt/übersprungen, %d MCP-Server, Readiness %s (%d/100).",
				res.Profile.ProjectType,
				res.CreatedCount,
				res.UpdatedCount,
				res.SkippedCount,
				len(res.AppliedMCPs),
				res.ReadinessGrade,
				res.ReadinessScore,
			)
		}
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "env-architect",
			Type:        bus.EventTask,
			Message:     msg,
			Data: map[string]any{
				"projectType":       res.Profile.ProjectType,
				"createdCount":      res.CreatedCount,
				"updatedCount":      res.UpdatedCount,
				"skippedCount":      res.SkippedCount,
				"appliedMcps":       len(res.AppliedMCPs),
				"writtenClients":    res.WrittenClients,
				"memorySeededCount": res.MemorySeededCount,
				"graphNodes":        res.GraphNodes,
				"graphEdges":        res.GraphEdges,
				"readinessScore":    res.ReadinessScore,
				"readinessGrade":    res.ReadinessGrade,
			},
		})
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEnvArchAISetup(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req envarch.AISetupRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(req.BinaryPath) == "" {
		req.BinaryPath = resolveEnvArchBinaryPath()
	}

	applied, err := envarch.Apply(r.Context(), ws, "", req.ApplyRequest, s.deps.Memory, s.deps.Store)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	prompt := envarch.BuildArchitectPrompt(applied.Profile, applied, req.Goal)

	prov := strings.TrimSpace(req.Provider)
	if prov == "" {
		prov = strings.TrimSpace(ws.DefaultProvider)
	}
	if prov == "" {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	model := strings.TrimSpace(req.Model)
	effort := strings.TrimSpace(req.Effort)
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	taskSummary := "KI-Umgebungs-Architekt: " + applied.Profile.ProjectType
	if strings.TrimSpace(applied.Profile.ProjectType) == "" {
		taskSummary = "KI-Umgebungs-Architekt: " + ws.Name
	}

	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "round",
		Prompt:      prompt,
		AgentName:   "env-architect",
		TaskSummary: taskSummary,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"apply":   applied,
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleEnvArchMCPPreview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		SelectedMCPIDs []string                `json:"selectedMcpIds"`
		CustomMCPs     []envarch.MCPServerSpec `json:"customMcps"`
		TargetClients  []string                `json:"targetClients"`
		SelectedStacks []string                `json:"selectedStacks"`
		ProjectHint    string                  `json:"projectHint"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	exePath := resolveEnvArchBinaryPath()
	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		ProjectHint:    body.ProjectHint,
		SelectedStacks: body.SelectedStacks,
		BinaryPath:     exePath,
	})
	mcps := envarch.ResolveSelectedMCPs(profile, exePath, body.SelectedMCPIDs, body.CustomMCPs)
	files, err := envarch.PlanMCPConfigs(ws.Path, "", body.TargetClients, mcps)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if files == nil {
		files = []envarch.PlannedFile{}
	}
	if mcps == nil {
		mcps = []envarch.MCPServerSpec{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"files": files,
		"mcps":  mcps,
	})
}
