package server

import (
	"encoding/json"
	"net/http"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

func (s *Server) handleGetGlobalPRReviewConfig(w http.ResponseWriter, r *http.Request) {
	global := s.deps.Store.GetGlobalPRReviewPolicy()
	cfg := s.deps.Store.Snapshot()
	resolved := config.ResolvePRReviewPolicy(&global, nil, cfg.DefaultProvider)
	writeJSON(w, http.StatusOK, map[string]any{
		"global":    global,
		"effective": resolved,
	})
}

func (s *Server) handleUpdateGlobalPRReviewConfig(w http.ResponseWriter, r *http.Request) {
	var body config.PRReviewPolicy
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	saved, err := s.deps.Store.SetGlobalPRReviewPolicy(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg := s.deps.Store.Snapshot()
	resolved := config.ResolvePRReviewPolicy(&saved, nil, cfg.DefaultProvider)
	writeJSON(w, http.StatusOK, map[string]any{
		"global":    saved,
		"effective": resolved,
	})
}

func (s *Server) handleGetWorkspacePRReviewConfig(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	global := s.deps.Store.GetGlobalPRReviewPolicy()
	eff, _ := s.deps.Store.EffectivePRReviewPolicy(wsID)
	writeJSON(w, http.StatusOK, map[string]any{
		"global":      global,
		"override":    ws.PRReview,
		"hasOverride": ws.PRReview != nil,
		"effective":   eff,
	})
}

func (s *Server) handleUpdateWorkspacePRReviewConfig(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	var body struct {
		ClearOverride bool                   `json:"clearOverride,omitempty"`
		Policy        *config.PRReviewPolicy `json:"policy,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	var override *config.PRReviewPolicy
	if !body.ClearOverride {
		override = body.Policy
	}
	ws, err := s.deps.Store.SetWorkspacePRReviewPolicy(wsID, override)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	global := s.deps.Store.GetGlobalPRReviewPolicy()
	eff, _ := s.deps.Store.EffectivePRReviewPolicy(wsID)
	writeJSON(w, http.StatusOK, map[string]any{
		"global":      global,
		"override":    ws.PRReview,
		"hasOverride": ws.PRReview != nil,
		"effective":   eff,
	})
}

func (s *Server) handleListWorkspaceOpenPRs(w http.ResponseWriter, r *http.Request) {
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	wsID := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	prs, err := s.deps.Pipeline.ListWorkspaceOpenPRs(r.Context(), ws)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	eff, _ := s.deps.Store.EffectivePRReviewPolicy(wsID)
	writeJSON(w, http.StatusOK, map[string]any{
		"prs":       prs,
		"effective": eff,
	})
}

func (s *Server) handleListWorkspacePRReviews(w http.ResponseWriter, r *http.Request) {
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	wsID := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(wsID); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	reports := s.deps.Pipeline.ListPRReviews(wsID)
	writeJSON(w, http.StatusOK, map[string]any{
		"reviews": reports,
	})
}

func (s *Server) handleRunWorkspacePRReview(w http.ResponseWriter, r *http.Request) {
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	wsID := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req pipeline.ReviewForgePRRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	report, err := s.deps.Pipeline.ReviewForgePR(r.Context(), ws, req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"review": report,
	})
}

func (s *Server) handleRunWorkspaceBatchPRReview(w http.ResponseWriter, r *http.Request) {
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	wsID := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req pipeline.BatchReviewPRsRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	res, err := s.deps.Pipeline.ReviewWorkspaceOpenPRs(r.Context(), ws, req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
