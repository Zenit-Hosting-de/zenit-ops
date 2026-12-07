package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// --- v1.6.0: Graph Engine v4 (GQL-Lite, Contract Drift, Task Planner, Call-Chain Tracer & Background Intel) ---

func (s *Server) handleGraphGQL(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Query string `json:"query"`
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

	res := codegraph.ExecuteGQL(g, idx, body.Query)
	writeJSON(w, http.StatusOK, map[string]any{
		"result":  res,
		"presets": codegraph.DefaultGQLPresets(),
	})
}

func (s *Server) handleGraphContractDrift(w http.ResponseWriter, r *http.Request) {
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

	writeJSON(w, http.StatusOK, codegraph.AnalyzeContractDrift(g, repoPath))
}

func (s *Server) handleGraphAPIConnections(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	rawFed := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("federated")))
	if rawFed == "true" || rawFed == "1" {
		fed, err := codegraph.BuildFederatedGraph(ws, s.graphEngine())
		if err != nil {
			if errors.Is(err, config.ErrProtectedPath) {
				writeErr(w, http.StatusForbidden, err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if fed != nil && fed.APIConnections != nil {
			writeJSON(w, http.StatusOK, fed.APIConnections)
			return
		}
		writeJSON(w, http.StatusOK, codegraph.AnalyzeFederatedAPIConnections(fed))
		return
	}

	layerID := strings.TrimSpace(r.URL.Query().Get("layer"))
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.AnalyzeAPIConnections(g, repoPath))
}

func (s *Server) handleGraphTaskPlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Task       string   `json:"task"`
		FocusFiles []string `json:"focusFiles"`
		MaxSteps   int      `json:"maxSteps"`
		Layer      string   `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	task := strings.TrimSpace(body.Task)
	if task == "" {
		writeErr(w, http.StatusBadRequest, "task is required")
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

	g, idx, err := s.graphEngine().GetIndexed(repoPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	plan := codegraph.PlanTaskFromGraph(g, idx, repoPath, task, body.FocusFiles, body.MaxSteps)
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleGraphCallChain(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		From     string `json:"from"`
		To       string `json:"to"`
		MaxPaths int    `json:"maxPaths"`
		MaxHops  int    `json:"maxHops"`
		Layer    string `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	from := strings.TrimSpace(body.From)
	to := strings.TrimSpace(body.To)
	if from == "" || to == "" {
		writeErr(w, http.StatusBadRequest, "from and to are required")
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

	g, idx, err := s.graphEngine().GetIndexed(repoPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	report := codegraph.TraceCallChains(g, idx, from, to, body.MaxPaths, body.MaxHops)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphBackgroundIntel(w http.ResponseWriter, r *http.Request) {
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

	// A forced sweep appends a history checkpoint and rewrites LTM entries, so only POST (CSRF-checked) forces it.
	report, err := s.graphEngine().GetBackgroundIntel(repoPath, r.Method == http.MethodPost)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, report)
}
