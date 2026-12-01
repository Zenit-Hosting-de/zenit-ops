package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func resolveRepoTarget(ws config.Workspace, layerID string) (repoPath, resolvedLayerID, layerName string, err error) {
	layerID = strings.TrimSpace(layerID)
	if layerID == "" {
		return ws.Path, "", ws.Name, nil
	}
	layer, found := findLayer(ws, layerID)
	if !found {
		return "", "", "", fmt.Errorf("layer %q not found", layerID)
	}
	return resolveWorkspaceLayerPath(ws.Path, layer.Path), layer.ID, layer.Name, nil
}

// --- Code Knowledge Graph (Graphify-inspired) & Optimal AI Repo Setup ---

func (s *Server) handleGetCodeGraph(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	repoPath, layerID, layerName, err := resolveRepoTarget(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	g, err := codegraph.LoadOrBuild(repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	g.LayerID = layerID
	g.LayerName = layerName
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleBuildCodeGraph(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Layer string `json:"layer"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	repoPath, layerID, layerName, err := resolveRepoTarget(ws, body.Layer)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	g, err := codegraph.BuildGraph(repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, _, wErr := codegraph.WriteArtifacts(repoPath, g); wErr != nil {
		writeErr(w, http.StatusInternalServerError, wErr.Error())
		return
	}
	g.LayerID = layerID
	g.LayerName = layerName

	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "codegraph",
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("Code Knowledge Graph aktualisiert (%s): %d Dateien, %d Knoten, %d Beziehungen.", layerName, g.FileCount, g.NodeCount, g.EdgeCount),
	})
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleQueryCodeGraph(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeErr(w, http.StatusBadRequest, "query parameter q is required")
		return
	}
	repoPath, _, _, err := resolveRepoTarget(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	g, err := codegraph.LoadOrBuild(repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res := codegraph.Query(g, query, 18)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTraceCodeGraphPath(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" || to == "" {
		writeErr(w, http.StatusBadRequest, "from and to parameters are required")
		return
	}
	repoPath, _, _, err := resolveRepoTarget(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	g, err := codegraph.LoadOrBuild(repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res := codegraph.TracePath(g, from, to)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExplainCodeGraphNode(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("node"))
	if nodeID == "" {
		writeErr(w, http.StatusBadRequest, "node parameter is required")
		return
	}
	repoPath, _, _, err := resolveRepoTarget(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	g, err := codegraph.LoadOrBuild(repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	explain, found := codegraph.Explain(g, nodeID)
	if !found {
		writeErr(w, http.StatusNotFound, "node not found in graph")
		return
	}
	writeJSON(w, http.StatusOK, explain)
}

func (s *Server) handleAuditRepoReadiness(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	repoPath, layerID, _, err := resolveRepoTarget(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	audit := codegraph.AuditRepo(ws.ID, layerID, repoPath)
	writeJSON(w, http.StatusOK, audit)
}

func (s *Server) handleOptimizeRepo(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Layer          string `json:"layer"`
		InstallGitHook bool   `json:"installGitHook"`
		RebuildGraph   bool   `json:"rebuildGraph"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	repoPath, layerID, layerName, err := resolveRepoTarget(ws, body.Layer)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	res, err := codegraph.OptimizeRepo(ws.ID, layerID, repoPath, codegraph.OptimizeOptions{
		InstallGitHook: body.InstallGitHook,
		RebuildGraph:   body.RebuildGraph,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if res.Graph != nil {
		res.Graph.LayerID = layerID
		res.Graph.LayerName = layerName
	}

	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "repo-optimizer",
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("Repo-Setup optimiert (%s): Readiness %d%% (%s), %d erstellt, %d aktualisiert.", layerName, res.Audit.Score, res.Audit.Grade, len(res.Created), len(res.Updated)),
	})
	writeJSON(w, http.StatusOK, res)
}

// --- Context-Guard & Structured Handoff / Handout System ---

func (s *Server) handleGetContextPressure(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" {
		switch ws.DefaultProvider {
		case "antigravity":
			model = "gemini-4-neon"
		case "claude-code":
			model = "claude-sonnet-4-6"
		case "codex":
			model = "gpt-5.4"
		default:
			model = ws.DefaultProvider
		}
	}

	var since time.Time
	var lastHandoffAt *time.Time
	if s.deps.Handoff != nil {
		if latest, found := s.deps.Handoff.Latest(ws.ID); found {
			t := latest.CreatedAt
			since = t
			lastHandoffAt = &t
		}
	}
	if since.IsZero() {
		since = time.Now().UTC().Add(-12 * time.Hour)
	}

	tokens, jobCount := s.deps.Tracker.TokensSince(ws.ID, since)
	pressure := handoff.EvaluatePressure(ws.ID, model, tokens, jobCount, lastHandoffAt)
	writeJSON(w, http.StatusOK, pressure)
}

func (s *Server) handleListHandoffs(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Handoff == nil {
		writeJSON(w, http.StatusOK, map[string]any{"handoffs": []handoff.HandoffRecord{}})
		return
	}
	list, err := s.deps.Handoff.List(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoffs": list})
}

func (s *Server) handleCreateHandoff(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Handoff == nil {
		writeErr(w, http.StatusServiceUnavailable, "handoff store not configured")
		return
	}
	var body struct {
		LayerID   string   `json:"layerId"`
		Title     string   `json:"title"`
		Summary   string   `json:"summary"`
		NextSteps []string `json:"nextSteps"`
		Trigger   string   `json:"trigger"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	repoPath, layerID, layerName, err := resolveRepoTarget(ws, body.LayerID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	// Collect live git status
	gitSt := gitops.Status(r.Context(), repoPath)
	changedFiles := make([]string, 0, len(gitSt.ChangedFiles))
	for _, ch := range gitSt.ChangedFiles {
		changedFiles = append(changedFiles, fmt.Sprintf("%s (%s)", ch.Path, ch.Status))
		if len(changedFiles) >= 25 {
			break
		}
	}

	// Collect open Kanban tasks
	var openTasks []string
	if s.deps.Tasks != nil {
		for _, t := range s.deps.Tasks.List(ws.ID) {
			if t.Status != "done" {
				openTasks = append(openTasks, fmt.Sprintf("[%s/%s] %s", t.Status, t.Priority, t.Title))
				if len(openTasks) >= 12 {
					break
				}
			}
		}
	}

	// Collect pinned/recent Long-Term Memory decisions
	var keyDecisions []string
	if s.deps.Memory != nil {
		for _, m := range s.deps.Memory.List(ws.ID, "") {
			if m.Pinned || m.Type == "adr" || m.Type == "api_contract" || m.Type == "gotcha" {
				keyDecisions = append(keyDecisions, fmt.Sprintf("[%s] %s", m.Type, m.Title))
				if len(keyDecisions) >= 10 {
					break
				}
			}
		}
	}

	// Collect Code Knowledge Graph hotspots (if graph exists or can be loaded quickly)
	var graphHighlights []string
	if g, gErr := codegraph.LoadOrBuild(repoPath); gErr == nil && g != nil {
		for i, node := range g.GodNodes {
			if i >= 8 {
				break
			}
			graphHighlights = append(graphHighlights, fmt.Sprintf("%s (%s · Grad %d)", node.Label, node.Subsystem, node.Degree))
		}
	}

	// Collect recent EventBus summaries
	var recentEvents []string
	if evs := s.deps.Bus.History(ws.ID, 15); len(evs) > 0 {
		for _, ev := range evs {
			msg := strings.TrimSpace(ev.Message)
			if msg != "" && (ev.Type == bus.EventHandoff || ev.Type == bus.EventTask || ev.Type == bus.EventChat) {
				if len(msg) > 140 {
					msg = msg[:140] + "…"
				}
				recentEvents = append(recentEvents, fmt.Sprintf("[%s] %s", ev.AgentName, msg))
				if len(recentEvents) >= 8 {
					break
				}
			}
		}
	}

	var since time.Time
	if latest, found := s.deps.Handoff.Latest(ws.ID); found {
		since = latest.CreatedAt
	} else {
		since = time.Now().UTC().Add(-12 * time.Hour)
	}
	prevTokens, _ := s.deps.Tracker.TokensSince(ws.ID, since)

	rec, err := s.deps.Handoff.Create(handoff.CreateInput{
		WorkspaceID:       ws.ID,
		WorkspaceName:     layerName,
		RepoPath:          repoPath,
		LayerID:           layerID,
		Title:             body.Title,
		Trigger:           body.Trigger,
		Branch:            gitSt.Branch,
		Summary:           body.Summary,
		ChangedFiles:      changedFiles,
		RecentEvents:      recentEvents,
		OpenTasks:         openTasks,
		KeyDecisions:      keyDecisions,
		GraphHighlights:   graphHighlights,
		NextSteps:         body.NextSteps,
		PreviousTokens:    prevTokens,
		SyncToRepoHandoff: true,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "handoff",
		Type:        bus.EventHandoff,
		Message:     fmt.Sprintf("Handoff-Paket %s erstellt (~%d Tokens, ~%d Tokens Kontext komprimiert).", rec.ID, rec.TokenEstimate, rec.SavedTokensEstimate),
		Data:        map[string]any{"handoffId": rec.ID},
	})
	writeJSON(w, http.StatusCreated, map[string]any{"handoff": rec})
}

func (s *Server) handleDeleteHandoff(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	handoffID := r.PathValue("handoffId")
	if s.deps.Handoff == nil {
		writeErr(w, http.StatusServiceUnavailable, "handoff store not configured")
		return
	}
	if err := s.deps.Handoff.Delete(wsID, handoffID); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": handoffID})
}

func (s *Server) handleResumeFromHandoff(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Handoff == nil {
		writeErr(w, http.StatusServiceUnavailable, "handoff store not configured")
		return
	}
	rec, found := s.deps.Handoff.Get(ws.ID, r.PathValue("handoffId"))
	if !found {
		writeErr(w, http.StatusNotFound, "handoff not found")
		return
	}

	var body struct {
		Provider    string `json:"provider"`
		Model       string `json:"model"`
		Effort      string `json:"effort"`
		LayerID     string `json:"layerId"`
		ExtraPrompt string `json:"extraPrompt"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = rec.LayerID
	}
	scopedWS := ws
	agentName := "master->handoff"
	if layerID != "" {
		if layer, ok := findLayer(ws, layerID); ok {
			scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
			agentName = "agent:" + layer.ID
			if strings.TrimSpace(body.Provider) == "" && layer.Provider != "" {
				body.Provider = layer.Provider
			}
			if strings.TrimSpace(body.Model) == "" && layer.Model != "" {
				body.Model = layer.Model
			}
			if strings.TrimSpace(body.Effort) == "" && layer.Effort != "" {
				body.Effort = layer.Effort
			}
		}
	}

	resumePrompt := s.deps.Handoff.BuildResumePrompt(rec, body.ExtraPrompt)
	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    body.Provider,
		Model:       body.Model,
		Effort:      body.Effort,
		Mode:        "handoff",
		Prompt:      resumePrompt,
		AgentName:   agentName,
		LayerID:     layerID,
		TaskSummary: "Handoff: " + rec.Title,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"handoff": rec,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}
