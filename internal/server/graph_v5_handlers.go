package server

import (
	"errors"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// --- v1.7.0: Graph Engine v5 (Semantic Similarity, Duplicate Detection, Git Arch Diff, Refactor Preview, Memory Sync & Benchmark) ---

func (s *Server) handleGraphSimilar(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	file := strings.TrimSpace(r.URL.Query().Get("file"))
	if file == "" {
		writeErr(w, http.StatusBadRequest, "file is required")
		return
	}

	limit := 10
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	g, rootPath, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.FindSimilarFiles(g, rootPath, file, limit))
}

func (s *Server) handleGraphDuplicates(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	minSim := 0.50
	if rawMinSim := strings.TrimSpace(r.URL.Query().Get("minSimilarity")); rawMinSim != "" {
		if parsed, err := strconv.ParseFloat(rawMinSim, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 && parsed <= 1 {
			minSim = parsed
		}
	}

	limit := 25
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	g, rootPath, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, codegraph.DetectDuplicates(g, rootPath, minSim, limit))
}

func (s *Server) handleGraphGitArchDiff(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	baseRef := strings.TrimSpace(r.URL.Query().Get("base"))
	if baseRef == "" {
		baseRef = "HEAD~1"
	}

	g, rootPath, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	report, err := codegraph.ComputeGitArchDiff(g, rootPath, baseRef)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphRefactorPreview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Symbol  string `json:"symbol"`
		NewName string `json:"newName"`
		Layer   string `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	symbol := strings.TrimSpace(body.Symbol)
	if symbol == "" {
		writeErr(w, http.StatusBadRequest, "symbol is required")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	rootPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	g, idx, err := s.graphEngine().GetIndexed(rootPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	report := codegraph.PreviewSymbolRefactor(g, idx, rootPath, symbol, strings.TrimSpace(body.NewName))
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphMemorySync(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory store is not configured")
		return
	}

	var body struct {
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

	rootPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	g, idx, err := s.graphEngine().GetIndexed(rootPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	report, err := codegraph.SyncGraphToMemory(g, idx, rootPath, ws.ID, s.deps.Memory)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphBenchmark(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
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

	rootPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}
	if config.IsProtectedPath(filepath.Join(rootPath, ".zenit-graph")) {
		writeGraphLoadErr(w, config.ErrProtectedPath)
		return
	}

	report, err := codegraph.BenchmarkEngine(rootPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, report)
}

// --- v1.8.0: Autonomous Agent Brief ---

func (s *Server) handleGraphBrief(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	maxTokens := 800
	if rawTokens := strings.TrimSpace(r.URL.Query().Get("maxTokens")); rawTokens != "" {
		if parsed, err := strconv.Atoi(rawTokens); err == nil && parsed > 0 {
			maxTokens = parsed
		}
	}

	// Writing the brief file needs POST (CSRF-checked); GET ?write=true stays a pure read.
	rawWrite := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("write")))
	shouldWrite := r.Method == http.MethodPost && (rawWrite == "true" || rawWrite == "1" || rawWrite == "yes")

	layerID := strings.TrimSpace(r.URL.Query().Get("layer"))
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	if strings.EqualFold(layerID, "root") {
		if _, found := findLayer(ws, layerID); !found {
			layerID = ""
		}
	}
	rootPath, err := resolveGraphRepoPath(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}
	if config.IsProtectedPath(filepath.Join(rootPath, ".zenit-graph")) {
		writeGraphLoadErr(w, config.ErrProtectedPath)
		return
	}

	g, idx, err := s.graphEngine().GetIndexed(rootPath)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	report := codegraph.GenerateAgentBrief(g, idx, rootPath, maxTokens)
	if shouldWrite {
		writtenPath, err := codegraph.WriteAgentBriefFile(rootPath, report)
		if err != nil {
			writeGraphLoadErr(w, err)
			return
		}
		report.WrittenPath = writtenPath
	}

	writeJSON(w, http.StatusOK, report)
}
