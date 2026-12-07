package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

func (s *Server) handleGetLayers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	layers, err := s.deps.Store.GetLayers(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"layers": layers})
}

func (s *Server) handleSetLayers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Layers []config.LayerConfig `json:"layers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.deps.Store.SetLayers(id, body.Layers)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"layers": updated})
}

func (s *Server) handleListPipelineRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runs := s.deps.Pipeline.ListRuns(id)
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetPipelineRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	run, err := s.deps.Pipeline.GetWorkspaceRun(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleDeletePipelineRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	if err := s.deps.Pipeline.DeleteRun(id, runID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "runId": runID})
}

type pipelineArtifactItem struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	LayerID string `json:"layerId,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Content any    `json:"content,omitempty"`
	Summary string `json:"summary,omitempty"`
}

func (s *Server) handleGetPipelineArtifacts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	raw, err := s.deps.Pipeline.ReadRunArtifacts(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	items := []pipelineArtifactItem{}
	var byLayer map[string]any
	if artMap, ok := raw["artifacts"].(map[string]any); ok {
		byLayer = artMap
		keys := make([]string, 0, len(artMap))
		for k := range artMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := artMap[k]
			summary := ""
			if m, ok := val.(map[string]any); ok {
				if sv, ok := m["summary"].(string); ok {
					summary = strings.TrimSpace(sv)
				}
			}
			items = append(items, pipelineArtifactItem{
				Name:    k + ".json",
				Path:    "artifacts/" + k + ".json",
				LayerID: k,
				Kind:    "layer_artifact",
				Content: val,
				Summary: summary,
			})
		}
	}

	resp := map[string]any{
		"runId":       runID,
		"workspaceId": id,
		"artifacts":   items,
	}
	if byLayer != nil {
		resp["artifactsByLayer"] = byLayer
	}
	if plan, ok := raw["plan"]; ok && plan != nil {
		resp["plan"] = plan
	}
	if synthesis, ok := raw["synthesis"]; ok && synthesis != nil {
		resp["synthesis"] = synthesis
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetPipelineLive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	snap, err := s.deps.Pipeline.GetLiveSnapshot(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// pipelineStarter picks StartRunByUser for UI button actions. Only the browser UI sends an (allowed)
// Origin; MCP, CLI and scripts do not and keep the start gate.
func (s *Server) pipelineStarter(r *http.Request) func(config.Workspace, pipeline.StartRequest) (*pipeline.PipelineRun, error) {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && s.isAllowedOrigin(r, origin) {
		return s.deps.Pipeline.StartRunByUser
	}
	return s.deps.Pipeline.StartRun
}

func (s *Server) handleStartPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req pipeline.StartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	run, err := s.pipelineStarter(r)(ws, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleApprovePipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var body struct {
		Approved    bool   `json:"approved"`
		Reason      string `json:"reason"`
		LayerID     string `json:"layerId"`
		TargetLayer string `json:"targetLayer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(body.TargetLayer)
	}
	var (
		run *pipeline.PipelineRun
		err error
	)
	if layerID != "" {
		run, err = s.deps.Pipeline.ApproveLayer(id, runID, layerID, body.Approved, body.Reason)
	} else {
		run, err = s.deps.Pipeline.Approve(id, runID, body.Approved, body.Reason)
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleRetryPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var body struct {
		LayerID    string  `json:"layerId"`
		Note       string  `json:"note"`
		Message    string  `json:"message"`
		LayerOnly  bool    `json:"layerOnly"`
		AllFailed  bool    `json:"allFailed"`
		Provider   string  `json:"provider"`
		Model      string  `json:"model"`
		Effort     string  `json:"effort"`
		MaxCostUSD float64 `json:"maxCostUsd"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = strings.TrimSpace(body.Message)
	}
	run, err := s.deps.Pipeline.RetryWithOptions(id, runID, pipeline.RetryOptions{
		LayerID:    strings.TrimSpace(body.LayerID),
		Note:       note,
		LayerOnly:  body.LayerOnly,
		AllFailed:  body.AllFailed,
		Provider:   strings.TrimSpace(body.Provider),
		Model:      strings.TrimSpace(body.Model),
		Effort:     strings.TrimSpace(body.Effort),
		MaxCostUSD: body.MaxCostUSD,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleRetryPipelineHook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var body struct {
		LayerID string `json:"layerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	run, err := s.deps.Pipeline.RetryHookOnly(id, runID, strings.TrimSpace(body.LayerID))
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleSkipPipelineHook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var body struct {
		LayerID string `json:"layerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	run, err := s.deps.Pipeline.SkipFailedHook(id, runID, body.LayerID)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleResumePipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	run, err := s.deps.Pipeline.ResumeRun(ws, runID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) handleClonePipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var overrides pipeline.StartRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&overrides); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json payload")
			return
		}
	}
	run, err := s.deps.Pipeline.CloneRun(ws, runID, overrides)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleMergePipelineWorktrees(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Strategy          string `json:"strategy"`
		CleanupAfterMerge bool   `json:"cleanupAfterMerge"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json payload")
			return
		}
	}
	strategy := strings.ToLower(strings.TrimSpace(body.Strategy))
	if strategy == "" || strategy == "merge" {
		strategy = "no-ff"
	}
	results, err := s.deps.Pipeline.MergeRunWorktrees(r.Context(), ws, runID, strategy, body.CleanupAfterMerge)
	if err != nil {
		lower := strings.ToLower(err.Error())
		switch {
		case strings.Contains(lower, "not found"):
			writeErr(w, http.StatusNotFound, err.Error())
		case strings.Contains(lower, "ungültige") || strings.Contains(lower, "invalid"):
			writeErr(w, http.StatusBadRequest, err.Error())
		default:
			writeErr(w, http.StatusConflict, err.Error())
		}
		return
	}
	if results == nil {
		results = []pipeline.PipelineMergeLayerResult{}
	}
	allOk := true
	mergedCount, skippedCount, failedCount := 0, 0, 0
	for _, item := range results {
		if strings.TrimSpace(item.Error) != "" || (!item.Merged && !item.Skipped) {
			allOk = false
			failedCount++
		} else if item.Merged {
			mergedCount++
		} else if item.Skipped {
			skippedCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runId":             runID,
		"workspaceId":       id,
		"strategy":          strategy,
		"cleanupAfterMerge": body.CleanupAfterMerge,
		"merged":            results,
		"results":           results,
		"allOk":             allOk,
		"mergedCount":       mergedCount,
		"skippedCount":      skippedCount,
		"failedCount":       failedCount,
		"summary":           fmt.Sprintf("%d gemergt, %d übersprungen, %d fehlgeschlagen", mergedCount, skippedCount, failedCount),
	})
}

func (s *Server) handleAbortPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	run, err := s.deps.Pipeline.Abort(id, runID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleRespondPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var body struct {
		LayerID string `json:"layerId"`
		Answer  string `json:"answer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	run, err := s.deps.Pipeline.RespondBlocked(id, runID, body.LayerID, body.Answer)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleReviewPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	statOnlyRaw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("statOnly")))
	statOnly := statOnlyRaw == "true" || statOnlyRaw == "1"
	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	rev, err := s.deps.Pipeline.ReviewRunWithOptions(r.Context(), id, runID, statOnly, layerID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

func (s *Server) handleCreateLinkedPRs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var req pipeline.CreatePRsRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if !req.DryRun {
		rawDry := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("dryRun")))
		if rawDry == "true" || rawDry == "1" {
			req.DryRun = true
		}
	}
	res, err := s.deps.Pipeline.CreateLinkedPRs(r.Context(), id, runID, req)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCleanupPipelineWorktrees(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	removed, err := s.deps.Pipeline.CleanupWorktrees(r.Context(), id, runID)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (s *Server) handleDeployPipeline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := r.PathValue("runId")
	var req pipeline.DeployRunOptions
	_ = json.NewDecoder(r.Body).Decode(&req)
	if !req.DryRun {
		rawDry := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("dryRun")))
		if rawDry == "true" || rawDry == "1" {
			req.DryRun = true
		}
	}
	if req.Async && !req.DryRun {
		if err := s.deps.Pipeline.StartAsyncDeploy(id, runID, req); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"runId":    runID,
			"async":    true,
			"accepted": true,
			"allOk":    true,
			"results":  []pipeline.PipelineDeployLayerResult{},
		})
		return
	}
	results, err := s.deps.Pipeline.DeployRunWithOptions(r.Context(), id, runID, req)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	allOK := true
	for _, item := range results {
		if item.Status == "failed" {
			allOK = false
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runId":   runID,
		"dryRun":  req.DryRun,
		"allOk":   allOK,
		"results": results,
	})
}
