package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// LayerRepoStatus combines a layer's configuration with its live Git status and harness flags.
type LayerRepoStatus struct {
	Layer        config.LayerConfig `json:"layer"`
	ResolvedPath string             `json:"resolvedPath"`
	HasHarness   bool               `json:"hasHarness"`
	HasAgentDir  bool               `json:"hasAgentDir"`
	HasClaudeDir bool               `json:"hasClaudeDir"`
	Git          gitops.RepoStatus  `json:"git"`
}

func isHubOrchestratorRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func (s *Server) handleCreateSolution(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name                        string               `json:"name"`
		Group                       string               `json:"group"`
		DefaultProvider             string               `json:"defaultProvider"`
		SetupHarnessAll             bool                 `json:"setupHarnessAll"`
		InstallRecommendedSubagents bool                 `json:"installRecommendedSubagents"`
		Layers                      []config.LayerConfig `json:"layers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	ws, err := s.deps.Store.AddSolutionWorkspace(body.Name, body.Group, body.DefaultProvider, body.Layers)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	harnessResults := make(map[string]*config.HarnessResult)
	if body.SetupHarnessAll {
		seen := make(map[string]bool)
		for _, l := range ws.Layers {
			if isHubOrchestratorRole(l.Role) {
				continue
			}
			p := resolveWorkspaceLayerPath(ws.Path, l.Path)
			if seen[p] {
				continue
			}
			seen[p] = true
			if res, err := config.SetupHarness(p); err == nil {
				harnessResults[l.ID] = res
			}
		}
		ws, _ = s.deps.Store.GetWorkspace(ws.ID)
	}

	installedSubagents := 0
	if body.InstallRecommendedSubagents && ws.Path != "" {
		if installed, err := config.InstallSubagentBundle(ws.Path, []string{"recommended"}, false); err == nil {
			installedSubagents = len(installed)
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"workspace": workspaceView{
			Workspace: ws,
			Runtime:   s.deps.Runner.State(ws.ID),
		},
		"harnessResults":     harnessResults,
		"installedSubagents": installedSubagents,
	})
}

func (s *Server) handleMultiGitStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	layers := ws.Layers
	if len(layers) == 0 {
		layers = []config.LayerConfig{
			{
				ID:       "main",
				Name:     ws.Name,
				Role:     "repo",
				Path:     ws.Path,
				Provider: ws.DefaultProvider,
			},
		}
	}

	repos := make([]LayerRepoStatus, 0, len(layers))
	for _, l := range layers {
		p := resolveWorkspaceLayerPath(ws.Path, l.Path)
		_, hErr := os.Stat(filepath.Join(p, "AGENTS.md"))
		_, aDirErr := os.Stat(filepath.Join(p, config.AgentDirName))
		_, cDirErr := os.Stat(filepath.Join(p, ".claude"))
		_, cFileErr := os.Stat(filepath.Join(p, "CLAUDE.md"))
		repos = append(repos, LayerRepoStatus{
			Layer:        l,
			ResolvedPath: p,
			HasHarness:   hErr == nil,
			HasAgentDir:  aDirErr == nil,
			HasClaudeDir: cDirErr == nil || cFileErr == nil,
			Git:          gitops.Status(r.Context(), p),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) handleLayerHarness(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	layer, found := findLayer(ws, layerID)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}
	targetDir := resolveWorkspaceLayerPath(ws.Path, layer.Path)
	res, err := config.SetupHarness(targetDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pol, err := s.deps.Store.GetPolicy(ws.ID); err == nil {
		_ = config.SyncPolicyRuleFile(targetDir, pol)
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "harness:" + layer.ID,
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("Harness (.agent/) für Repo-Ebene %s eingerichtet (%d erstellt).", layer.Name, len(res.Created)),
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunLayerJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layerID := r.PathValue("layerId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	layer, found := findLayer(ws, layerID)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	var body struct {
		Provider string                `json:"provider"`
		Model    string                `json:"model"`
		Effort   string                `json:"effort"`
		Mode     string                `json:"mode"`
		Prompt   string                `json:"prompt"`
		Context  runner.ContextOptions `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = layer.Provider
	}
	if prov == "" {
		prov = ws.DefaultProvider
	}
	model := strings.TrimSpace(body.Model)
	if model == "" {
		model = layer.Model
	}
	effort := strings.TrimSpace(body.Effort)
	if effort == "" {
		effort = layer.Effort
	}

	// Build scoped workspace view pointing directly at the selected layer's own Git repo
	scopedWS := ws
	scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        body.Mode,
		Prompt:      body.Prompt,
		AgentName:   "agent:" + layer.ID,
		LayerID:     layer.ID,
		TaskSummary: body.Prompt,
		Context:     body.Context,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"layer":   layer,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func findLayer(ws config.Workspace, layerID string) (config.LayerConfig, bool) {
	for _, l := range ws.Layers {
		if l.ID == layerID {
			return l, true
		}
	}
	return config.LayerConfig{}, false
}

func resolveWorkspaceLayerPath(wsPath, layerPath string) string {
	return config.ResolveLayerPath(wsPath, layerPath)
}
