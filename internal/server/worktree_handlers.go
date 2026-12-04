package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

// --- Git Worktree Studio & Isolated Agent Sandboxes ---

func resolveWorktreeRepoPath(ws config.Workspace, layerID string) string {
	trimmedLayer := strings.TrimSpace(layerID)
	if trimmedLayer != "" {
		if layer, ok := findLayer(ws, trimmedLayer); ok {
			return resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}
	return ws.Path
}

func (s *Server) resolveServerDataDir() string {
	if d := strings.TrimSpace(s.deps.DataDir); d != "" {
		return d
	}
	if s.deps.Store != nil {
		if d := strings.TrimSpace(s.deps.Store.DataDir()); d != "" {
			return d
		}
	}
	if d, err := config.DefaultDataDir(); err == nil && strings.TrimSpace(d) != "" {
		return d
	}
	return ""
}

func canonicalWorktreePath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = filepath.Clean(trimmed)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func isProtectedWorktreePath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	const marker = "/.zenit-ops/worktrees/"
	lower := strings.ToLower(slash)
	if idx := strings.Index(lower, marker); idx >= 0 {
		prefix := slash[:idx]
		rest := slash[idx+len(marker):]
		if prefix != "" && config.IsProtectedPath(prefix) {
			return true
		}
		if rest == "" {
			return false
		}
		return config.IsProtectedPath(rest)
	}
	return config.IsProtectedPath(trimmed)
}

func (s *Server) verifyWorkspaceWorktree(ctx context.Context, ws config.Workspace, layerID, wtPath string) (worktree.WorktreeInfo, string, bool) {
	trimmed := strings.TrimSpace(wtPath)
	if trimmed == "" || isProtectedWorktreePath(trimmed) {
		return worktree.WorktreeInfo{}, "", false
	}
	targetCanon := canonicalWorktreePath(trimmed)
	if targetCanon == "" || isProtectedWorktreePath(targetCanon) {
		return worktree.WorktreeInfo{}, "", false
	}

	var candidateRepos []string
	seen := make(map[string]bool)
	addRepo := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := canonicalWorktreePath(p)
		if !seen[key] {
			seen[key] = true
			candidateRepos = append(candidateRepos, p)
		}
	}

	if strings.TrimSpace(layerID) != "" {
		addRepo(resolveWorktreeRepoPath(ws, layerID))
	} else {
		addRepo(ws.Path)
		for _, layer := range ws.Layers {
			addRepo(resolveWorkspaceLayerPath(ws.Path, layer.Path))
		}
	}

	dataDir := s.resolveServerDataDir()
	for _, repoPath := range candidateRepos {
		listResp, err := worktree.List(ctx, dataDir, ws.ID, repoPath)
		if err != nil {
			continue
		}
		for _, wt := range listResp.Worktrees {
			if canonicalWorktreePath(wt.Path) == targetCanon {
				return wt, repoPath, true
			}
		}
	}

	return worktree.WorktreeInfo{}, "", false
}

func (s *Server) handleListWorktrees(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	repoPath := resolveWorktreeRepoPath(ws, layerID)

	res, err := worktree.List(r.Context(), s.resolveServerDataDir(), ws.ID, repoPath)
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

func (s *Server) handleCreateWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req worktree.CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	repoPath := resolveWorktreeRepoPath(ws, req.LayerID)
	info, err := worktree.Create(r.Context(), s.resolveServerDataDir(), ws.ID, repoPath, req)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"worktree": info,
	})
}

func (s *Server) handleDiffWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	wtPath := strings.TrimSpace(r.URL.Query().Get("path"))
	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	if wtPath == "" {
		writeErr(w, http.StatusBadRequest, "path query parameter is required")
		return
	}
	if config.IsProtectedPath(wtPath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, _, valid := s.verifyWorkspaceWorktree(r.Context(), ws, layerID, wtPath)
	if !valid {
		writeErr(w, http.StatusForbidden, "requested path is not a registered worktree of this workspace")
		return
	}

	diff, err := worktree.Diff(r.Context(), matched.Path, 64*1024)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleRemoveWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Path         string `json:"path"`
		Force        bool   `json:"force"`
		DeleteBranch bool   `json:"deleteBranch"`
		LayerID      string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	wtPath := strings.TrimSpace(body.Path)
	if wtPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if config.IsProtectedPath(wtPath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, matchedRepo, valid := s.verifyWorkspaceWorktree(r.Context(), ws, body.LayerID, wtPath)
	if !valid {
		writeErr(w, http.StatusForbidden, "requested path is not a registered worktree of this workspace")
		return
	}

	repoPath := matchedRepo
	if strings.TrimSpace(repoPath) == "" {
		repoPath = resolveWorktreeRepoPath(ws, body.LayerID)
	}
	if err := worktree.Remove(r.Context(), repoPath, matched.Path, body.Force, worktree.RemoveOptions{
		DeleteBranch: body.DeleteBranch,
	}); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"removed":       wtPath,
		"branchDeleted": body.DeleteBranch && matched.Branch != "" && !matched.IsDetached,
	})
}

func (s *Server) handleLockWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Path    string `json:"path"`
		Reason  string `json:"reason"`
		LayerID string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	wtPath := strings.TrimSpace(body.Path)
	if wtPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if config.IsProtectedPath(wtPath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, matchedRepo, valid := s.verifyWorkspaceWorktree(r.Context(), ws, body.LayerID, wtPath)
	if !valid {
		writeErr(w, http.StatusForbidden, "requested path is not a registered worktree of this workspace")
		return
	}

	repoPath := matchedRepo
	if strings.TrimSpace(repoPath) == "" {
		repoPath = resolveWorktreeRepoPath(ws, body.LayerID)
	}
	if err := worktree.LockWorktree(r.Context(), repoPath, matched.Path, body.Reason); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"locked": true,
		"path":   matched.Path,
		"reason": strings.TrimSpace(body.Reason),
	})
}

func (s *Server) handleUnlockWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Path    string `json:"path"`
		LayerID string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	wtPath := strings.TrimSpace(body.Path)
	if wtPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if config.IsProtectedPath(wtPath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, matchedRepo, valid := s.verifyWorkspaceWorktree(r.Context(), ws, body.LayerID, wtPath)
	if !valid {
		writeErr(w, http.StatusForbidden, "requested path is not a registered worktree of this workspace")
		return
	}

	repoPath := matchedRepo
	if strings.TrimSpace(repoPath) == "" {
		repoPath = resolveWorktreeRepoPath(ws, body.LayerID)
	}
	if err := worktree.UnlockWorktree(r.Context(), repoPath, matched.Path); err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"locked":   false,
		"unlocked": true,
		"path":     matched.Path,
	})
}

func (s *Server) handlePruneWorktrees(w http.ResponseWriter, r *http.Request) {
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

	repoPath := resolveWorktreeRepoPath(ws, body.LayerID)
	out, err := worktree.Prune(r.Context(), repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"output": out,
	})
}

func (s *Server) handleMergeWorktree(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Branch           string `json:"branch"`
		LayerID          string `json:"layerId"`
		Strategy         string `json:"strategy"`
		DeleteAfterMerge bool   `json:"deleteAfterMerge"`
		DeleteBranch     bool   `json:"deleteBranch"`
		ForceDirtySource bool   `json:"forceDirtySource"`
		CommitMessage    string `json:"commitMessage"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Branch) == "" {
		writeErr(w, http.StatusBadRequest, "branch is required")
		return
	}

	repoPath := resolveWorktreeRepoPath(ws, body.LayerID)
	res, err := worktree.MergeIntoMain(r.Context(), repoPath, body.Branch, worktree.MergeOptions{
		Strategy:         strings.TrimSpace(body.Strategy),
		ForceDirtySource: body.ForceDirtySource,
		DeleteAfterMerge: body.DeleteAfterMerge,
		DeleteBranch:     body.DeleteBranch,
		CommitMessage:    body.CommitMessage,
	})
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(strings.ToLower(err.Error()), "konflikt") || strings.Contains(strings.ToLower(err.Error()), "conflict") {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{
			"error":  err.Error(),
			"result": res,
		})
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLaunchWorktreeAgent(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		WorktreePath string `json:"worktreePath"`
		Branch       string `json:"branch"`
		Prompt       string `json:"prompt"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		Effort       string `json:"effort"`
		LayerID      string `json:"layerId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.WorktreePath) == "" {
		writeErr(w, http.StatusBadRequest, "worktreePath is required")
		return
	}
	if strings.TrimSpace(body.Prompt) == "" {
		writeErr(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if config.IsProtectedPath(body.WorktreePath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, _, valid := s.verifyWorkspaceWorktree(r.Context(), ws, body.LayerID, body.WorktreePath)
	if !valid {
		writeErr(w, http.StatusForbidden, "worktreePath is not a registered worktree of this workspace")
		return
	}

	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		branch = matched.Branch
	}
	if branch == "" {
		branch = matched.ID
	}

	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = strings.TrimSpace(ws.DefaultProvider)
	}
	if prov == "" {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	model := strings.TrimSpace(body.Model)
	effort := strings.TrimSpace(body.Effort)
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	// Run the agent strictly inside the isolated worktree sandbox directory.
	sandboxWS := ws
	sandboxWS.Path = matched.Path

	job, err := s.deps.Runner.EnqueueWithOptions(sandboxWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "round",
		Prompt:      strings.TrimSpace(body.Prompt),
		AgentName:   "worktree-agent",
		LayerID:     strings.TrimSpace(body.LayerID),
		TaskSummary: "Worktree " + branch,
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

func (s *Server) handleCreateWorktreePR(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		WorktreePath string `json:"worktreePath"`
		LayerID      string `json:"layerId"`
		Title        string `json:"title"`
		Body         string `json:"body"`
		TargetBranch string `json:"targetBranch"`
		Draft        bool   `json:"draft"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	wtPath := strings.TrimSpace(body.WorktreePath)
	if wtPath == "" {
		writeErr(w, http.StatusBadRequest, "worktreePath is required")
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	if config.IsProtectedPath(wtPath) {
		writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
		return
	}

	matched, _, valid := s.verifyWorkspaceWorktree(r.Context(), ws, body.LayerID, wtPath)
	if !valid {
		writeErr(w, http.StatusForbidden, "worktreePath is not a registered worktree of this workspace")
		return
	}

	pr, err := s.deps.Forge.CreatePRForWorktree(
		r.Context(),
		matched.Path,
		strings.TrimSpace(body.TargetBranch),
		matched.Branch,
		title,
		body.Body,
		body.Draft,
	)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	s.attachPRToMatchingTasks(ws.ID, "", matched.Branch, strings.TrimSpace(pr.URL))

	writeJSON(w, http.StatusCreated, map[string]any{
		"pr":  pr,
		"url": pr.URL,
	})
}
