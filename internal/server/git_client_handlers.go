package server

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// resolveWorkspaceGitTarget resolves the workspace (and optional layer) repo path for
// Git Client endpoints. When the Forge service is attached it delegates to
// resolveWorkspaceRepoTarget; when Forge is absent pure local Git operations still work.
func (s *Server) resolveWorkspaceGitTarget(w http.ResponseWriter, r *http.Request, layerID string) (*workspaceRepoTarget, bool) {
	if s != nil && s.deps.Forge != nil && s.deps.Forge.Store() != nil {
		target, ok := s.resolveWorkspaceRepoTarget(w, r, layerID)
		if !ok {
			return nil, false
		}
		if s.isRestrictedBrowsePathOrTarget(target.repoPath) {
			writeErr(w, http.StatusForbidden, "access denied: protected path")
			return nil, false
		}
		return target, true
	}
	if s == nil || s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not available")
		return nil, false
	}

	wsID := strings.TrimSpace(r.PathValue("id"))
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return nil, false
	}

	layerID = firstNonEmptyTrimmed(layerID, r.URL.Query().Get("layerId"))
	targetPath := ws.Path
	resolvedLayerID := "root"
	targetName := ws.Name
	var selectedLayer *config.LayerConfig

	if layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			lCopy := layer
			selectedLayer = &lCopy
			targetPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
			resolvedLayerID = layer.ID
			if strings.TrimSpace(layer.Name) != "" {
				targetName = strings.TrimSpace(layer.Name)
			}
		} else if layerID != "root" {
			writeErr(w, http.StatusNotFound, "layer not found")
			return nil, false
		}
	}

	if s.isRestrictedBrowsePathOrTarget(targetPath) {
		writeErr(w, http.StatusForbidden, "access denied: protected path")
		return nil, false
	}

	return &workspaceRepoTarget{
		ws:         ws,
		layer:      selectedLayer,
		layerID:    resolvedLayerID,
		targetName: targetName,
		repoPath:   targetPath,
	}, true
}

func writeGitActionResult(w http.ResponseWriter, action string, res gitops.ActionResult, err error) {
	writeGitActionResultWithStatus(w, http.StatusOK, action, res, err)
}

func writeGitActionResultWithStatus(w http.ResponseWriter, successStatus int, action string, res gitops.ActionResult, err error) {
	if res.Action == "" {
		res.Action = action
	}
	if err != nil || !res.Success {
		res.Success = false
		if strings.TrimSpace(res.Output) == "" && err != nil {
			res.Output = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, successStatus, res)
}

// --- 1. Global Git Clone & Init Handlers ---

func (s *Server) handleGitCloneAdvanced(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		gitops.AdvancedCloneRequest
		Group string `json:"group"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	req := body.AdvancedCloneRequest
	if strings.TrimSpace(req.CloneURL) == "" {
		writeErr(w, http.StatusBadRequest, "cloneUrl is required")
		return
	}
	if status, msg := s.validateCloneDestination(req.TargetDir, req.FolderName, req.CloneURL); status != 0 {
		writeErr(w, status, msg)
		return
	}

	cloneRes, err := s.deps.Forge.CloneAdvanced(r.Context(), req)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	var wsOptional *config.Workspace
	var wsErrMsg string
	if req.AddAsWorkspace && s.deps.Store != nil {
		wsName := strings.TrimSpace(req.WorkspaceName)
		if wsName == "" {
			wsName = filepath.Base(cloneRes.RepoPath)
		}
		ws, wsErr := s.deps.Store.AddWorkspace(wsName, cloneRes.RepoPath, strings.TrimSpace(body.Group), "")
		if wsErr != nil {
			wsErrMsg = wsErr.Error()
		} else {
			wsCopy := ws
			wsOptional = &wsCopy
		}
	}

	resp := map[string]any{
		"clone":     cloneRes,
		"workspace": wsOptional,
	}
	if wsErrMsg != "" {
		resp["workspaceError"] = wsErrMsg
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGitInitRepo(w http.ResponseWriter, r *http.Request) {
	var req gitops.InitRepoRequest
	if err := decodeForgeJSON(r, &req, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(req.ParentDir) == "" {
		writeErr(w, http.StatusBadRequest, "parentDir is required")
		return
	}
	if strings.TrimSpace(req.FolderName) == "" {
		writeErr(w, http.StatusBadRequest, "folderName is required")
		return
	}
	if absParent, err := filepath.Abs(strings.TrimSpace(req.ParentDir)); err == nil {
		if s.isRestrictedBrowsePathOrTarget(absParent) || s.isRestrictedBrowsePathOrTarget(filepath.Join(absParent, req.FolderName)) {
			writeErr(w, http.StatusForbidden, "access denied: protected destination path")
			return
		}
	}

	res, err := gitops.InitRepository(r.Context(), req)
	if err != nil || !res.OK {
		res.OK = false
		if res.Error == "" && err != nil {
			res.Error = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, res)
		return
	}

	if req.AddAsWorkspace && s.deps.Store != nil {
		wsName := strings.TrimSpace(req.FolderName)
		if wsName == "" {
			wsName = filepath.Base(res.RepoPath)
		}
		if ws, wsErr := s.deps.Store.AddWorkspace(wsName, res.RepoPath, "", ""); wsErr == nil {
			res.WorkspaceID = ws.ID
		}
	}

	writeJSON(w, http.StatusCreated, res)
}

// --- 2. Working Tree, Staging, Diff, Commit & Conflict Resolution ---

func normalizedWorkingStatus(ctx context.Context, repoPath string) gitops.WorkingTreeStatus {
	status := gitops.WorkingStatus(ctx, repoPath)
	if status.Staged == nil {
		status.Staged = []gitops.FileChange{}
	}
	if status.Unstaged == nil {
		status.Unstaged = []gitops.FileChange{}
	}
	if status.Untracked == nil {
		status.Untracked = []gitops.FileChange{}
	}
	if status.Conflicted == nil {
		status.Conflicted = []gitops.FileChange{}
	}
	if status.Files == nil {
		status.Files = []gitops.FileChange{}
	}
	return status
}

func (s *Server) handleGitClientStatus(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, normalizedWorkingStatus(r.Context(), target.repoPath))
}

func (s *Server) handleGitClientFileDiff(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	filePath := firstNonEmptyTrimmed(q.Get("path"), q.Get("file"))
	if filePath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	staged := parseForgeBoolQuery(q.Get("staged"))

	diff, err := gitops.FileDiff(r.Context(), target.repoPath, filePath, staged)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":   filePath,
		"staged": staged,
		"diff":   diff,
	})
}

func (s *Server) handleGitClientStage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string   `json:"layerId"`
		Paths   []string `json:"paths"`
		All     bool     `json:"all"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.StageFiles(r.Context(), target.repoPath, body.Paths, body.All)
	writeGitActionResult(w, "stage", res, err)
}

func (s *Server) handleGitClientUnstage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string   `json:"layerId"`
		Paths   []string `json:"paths"`
		All     bool     `json:"all"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.UnstageFiles(r.Context(), target.repoPath, body.Paths, body.All)
	writeGitActionResult(w, "unstage", res, err)
}

func (s *Server) handleGitClientDiscard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID          string   `json:"layerId"`
		Paths            []string `json:"paths"`
		IncludeUntracked bool     `json:"includeUntracked"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.DiscardFiles(r.Context(), target.repoPath, body.Paths, body.IncludeUntracked)
	writeGitActionResult(w, "discard", res, err)
}

func (s *Server) handleGitClientPatchOp(w http.ResponseWriter, r *http.Request, action string, applyFn func(ctx context.Context, repoDir, patch string) error) {
	var body struct {
		LayerID string `json:"layerId"`
		Patch   string `json:"patch"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Patch) == "" {
		writeErr(w, http.StatusBadRequest, "patch is required")
		return
	}
	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	if err := applyFn(r.Context(), target.repoPath, body.Patch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"action":  action,
		"success": true,
		"status":  normalizedWorkingStatus(r.Context(), target.repoPath),
	})
}

func (s *Server) handleGitClientStagePatch(w http.ResponseWriter, r *http.Request) {
	s.handleGitClientPatchOp(w, r, "stage-patch", func(ctx context.Context, repoDir, patch string) error {
		return gitops.ApplyPatchToIndex(ctx, repoDir, patch, false)
	})
}

func (s *Server) handleGitClientUnstagePatch(w http.ResponseWriter, r *http.Request) {
	s.handleGitClientPatchOp(w, r, "unstage-patch", func(ctx context.Context, repoDir, patch string) error {
		return gitops.ApplyPatchToIndex(ctx, repoDir, patch, true)
	})
}

func (s *Server) handleGitClientDiscardPatch(w http.ResponseWriter, r *http.Request) {
	s.handleGitClientPatchOp(w, r, "discard-patch", gitops.DiscardPatch)
}

func (s *Server) handleGitClientCommit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID       string `json:"layerId"`
		Message       string `json:"message"`
		Body          string `json:"body"`
		Amend         bool   `json:"amend"`
		StageAll      bool   `json:"stageAll"`
		Push          bool   `json:"push"`
		InstanceID    string `json:"instanceId"`
		Remote        string `json:"remote"`
		Branch        string `json:"branch"`
		SetUpstream   bool   `json:"setUpstream"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	commitRes, err := gitops.Commit(r.Context(), target.repoPath, gitops.CommitRequest{
		Message:  body.Message,
		Body:     body.Body,
		Amend:    body.Amend,
		StageAll: body.StageAll,
	})
	if err != nil || !commitRes.OK {
		commitRes.OK = false
		if commitRes.Error == "" && err != nil {
			commitRes.Error = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"commit": commitRes,
			"error":  commitRes.Error,
		})
		return
	}

	var pushResult *gitforge.GitSyncResult
	if body.Push {
		var (
			pr      gitforge.GitSyncResult
			pushErr error
		)
		if s.deps.Forge != nil {
			pr, pushErr = s.deps.Forge.Push(r.Context(), target.repoPath, gitforge.GitPushRequest{
				InstanceID:    firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
				Remote:        strings.TrimSpace(body.Remote),
				Branch:        strings.TrimSpace(body.Branch),
				SetUpstream:   body.SetUpstream,
				UseTokenHTTPS: body.UseTokenHTTPS,
			})
		} else {
			ar, err := gitops.Push(r.Context(), target.repoPath)
			pushErr = err
			pr = gitforge.GitSyncResult{
				OK:        err == nil && ar.Success,
				Operation: "push",
				Remote:    strings.TrimSpace(body.Remote),
				Branch:    strings.TrimSpace(body.Branch),
				Output:    ar.Output,
			}
		}
		if pr.Operation == "" {
			pr.Operation = "push"
		}
		if pushErr != nil || !pr.OK {
			pr.OK = false
			if pr.Error == "" && pushErr != nil {
				pr.Error = pushErr.Error()
			}
			prCopy := pr
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"commit":     commitRes,
				"pushResult": &prCopy,
				"error":      pr.Error,
			})
			return
		}
		prCopy := pr
		pushResult = &prCopy
	}

	resp := map[string]any{
		"commit": commitRes,
	}
	if pushResult != nil {
		resp["pushResult"] = pushResult
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGitClientResolveConflict(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID  string `json:"layerId"`
		Path     string `json:"path"`
		Strategy string `json:"strategy"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	filePath := strings.TrimSpace(body.Path)
	strategy := strings.TrimSpace(body.Strategy)
	if filePath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if strategy == "" {
		writeErr(w, http.StatusBadRequest, "strategy is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.ResolveConflict(r.Context(), target.repoPath, filePath, strategy)
	writeGitActionResult(w, "resolve-conflict", res, err)
}

func (s *Server) handleGitClientConflictDetail(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	relPath := firstNonEmptyTrimmed(q.Get("path"), q.Get("file"))
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	detail, err := gitops.GetConflictDetails(r.Context(), target.repoPath, relPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, struct {
		gitops.ConflictDetail
		Current string `json:"current"`
	}{
		ConflictDetail: detail,
		Current:        detail.Working,
	})
}

func (s *Server) handleGitClientSaveConflict(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Path    string `json:"path"`
		Content string `json:"content"`
		Stage   bool   `json:"stage"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	relPath := strings.TrimSpace(body.Path)
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	if err := gitops.SaveConflictResolution(r.Context(), target.repoPath, relPath, body.Content, body.Stage); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"action":  "save-conflict",
		"success": true,
		"path":    relPath,
		"staged":  body.Stage,
		"status":  normalizedWorkingStatus(r.Context(), target.repoPath),
	})
}
