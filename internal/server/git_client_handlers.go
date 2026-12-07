package server

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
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

const errGitDirPath = "invalid file path: .git access is not allowed"

// isGitDirSegment also matches the variants case-insensitive and NTFS filesystems map onto .git.
func isGitDirSegment(seg string) bool {
	s := strings.ToLower(strings.TrimRight(seg, ". "))
	return s == ".git" || strings.HasPrefix(s, ".git:") || strings.HasPrefix(s, "git~")
}

// reachesGitDir reports whether relPath names, or resolves through symlinks into, a .git
// directory of the repository; writing there (e.g. core.fsmonitor in .git/config) runs code.
func reachesGitDir(repoPath, relPath string) bool {
	for _, seg := range strings.FieldsFunc(relPath, func(r rune) bool { return r == '/' || r == '\\' }) {
		if isGitDirSegment(seg) {
			return true
		}
	}
	rel, err := filepath.Rel(gitops.CanonicalizePath(repoPath), gitops.CanonicalizePath(filepath.Join(repoPath, relPath)))
	if err != nil {
		return true
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if isGitDirSegment(seg) {
			return true
		}
	}
	return false
}

func parseNonNegativeIntQuery(raw string, def, maxVal int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 0 {
		return def
	}
	if maxVal > 0 && n > maxVal {
		return maxVal
	}
	return n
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
	absParent, err := filepath.Abs(expandLeadingTilde(req.ParentDir))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid parentDir")
		return
	}
	if s.isRestrictedPathWithAncestors(filepath.Join(absParent, strings.TrimSpace(req.FolderName))) {
		writeErr(w, http.StatusForbidden, "access denied: protected destination path")
		return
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
	if reachesGitDir(target.repoPath, filePath) {
		writeErr(w, http.StatusBadRequest, errGitDirPath)
		return
	}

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
	for _, p := range body.Paths {
		if reachesGitDir(target.repoPath, p) {
			writeErr(w, http.StatusBadRequest, errGitDirPath)
			return
		}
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
	if reachesGitDir(target.repoPath, relPath) {
		writeErr(w, http.StatusBadRequest, errGitDirPath)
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
	if reachesGitDir(target.repoPath, relPath) {
		writeErr(w, http.StatusBadRequest, errGitDirPath)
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

// --- 3. Commit History, Inspection & Rewrite Operations ---

func (s *Server) handleGitClientLog(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	branch := strings.TrimSpace(q.Get("branch"))
	author := strings.TrimSpace(q.Get("author"))
	filePath := strings.TrimSpace(q.Get("file"))
	limit := parseForgeIntQuery(q.Get("limit"), 50, 500)
	skip := parseNonNegativeIntQuery(q.Get("skip"), 0, 100000)

	commits, err := gitops.CommitLog(r.Context(), target.repoPath, query, branch, author, filePath, limit, skip)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if commits == nil {
		commits = []gitops.CommitLogEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"commits": commits,
	})
}

func (s *Server) handleGitClientCommitDetail(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	sha := strings.TrimSpace(r.PathValue("sha"))
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	detail, err := gitops.CommitDetails(r.Context(), target.repoPath, sha)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	if detail.Files == nil {
		detail.Files = []gitops.CommitFileStat{}
	}
	if detail.Commit.Parents == nil {
		detail.Commit.Parents = []string{}
	}
	if detail.Commit.Refs == nil {
		detail.Commit.Refs = []string{}
	}

	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleGitClientBlame(w http.ResponseWriter, r *http.Request) {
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
	maxLines := parseForgeIntQuery(q.Get("maxLines"), 2000, 20000)

	lines, err := gitops.BlameFile(r.Context(), target.repoPath, relPath, maxLines)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if lines == nil {
		lines = []gitops.BlameLine{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":  relPath,
		"lines": lines,
	})
}

func (s *Server) handleGitClientFileAtCommit(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	sha := firstNonEmptyTrimmed(q.Get("sha"), q.Get("ref"), r.PathValue("sha"))
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}
	relPath := firstNonEmptyTrimmed(q.Get("path"), q.Get("file"))
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	content, err := gitops.FileAtCommit(r.Context(), target.repoPath, sha, relPath)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sha":     sha,
		"path":    relPath,
		"content": content,
	})
}

func (s *Server) handleGitClientCherryPick(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		SHA     string `json:"sha"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sha := strings.TrimSpace(body.SHA)
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.CherryPick(r.Context(), target.repoPath, sha)
	writeGitActionResult(w, "cherry-pick", res, err)
}

func (s *Server) handleGitClientRevert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		SHA     string `json:"sha"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sha := strings.TrimSpace(body.SHA)
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RevertCommit(r.Context(), target.repoPath, sha)
	writeGitActionResult(w, "revert", res, err)
}

func (s *Server) handleGitClientReset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Target  string `json:"target"`
		Mode    string `json:"mode"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	resetTarget := strings.TrimSpace(body.Target)
	if resetTarget == "" {
		writeErr(w, http.StatusBadRequest, "target is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.ResetTo(r.Context(), target.repoPath, resetTarget, strings.TrimSpace(body.Mode))
	writeGitActionResult(w, "reset", res, err)
}

// --- 4. Branches, Merge, Rebase & In-Progress Operation Control ---

func (s *Server) handleGitClientBranches(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	branches, err := gitops.ListAllBranches(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if branches == nil {
		branches = []gitops.LocalBranchInfo{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"branches": branches,
	})
}

func (s *Server) handleGitClientDeleteBranch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID       string `json:"layerId"`
		Branch        string `json:"branch"`
		Force         bool   `json:"force"`
		DeleteRemote  bool   `json:"deleteRemote"`
		Remote        string `json:"remote"`
		InstanceID    string `json:"instanceId"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		writeErr(w, http.StatusBadRequest, "branch is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	localRes, localErr := gitops.DeleteBranch(r.Context(), target.repoPath, branch, body.Force)
	if localRes.Action == "" {
		localRes.Action = "delete-branch"
	}
	if localErr != nil || !localRes.Success {
		localRes.Success = false
		if strings.TrimSpace(localRes.Output) == "" && localErr != nil {
			localRes.Output = localErr.Error()
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"local": localRes,
			"error": localRes.Output,
		})
		return
	}

	var remoteRes *gitforge.GitSyncResult
	if body.DeleteRemote && s.deps.Forge != nil {
		rr, remoteErr := s.deps.Forge.DeleteRemoteBranch(
			r.Context(),
			target.repoPath,
			firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
			strings.TrimSpace(body.Remote),
			branch,
			body.UseTokenHTTPS,
		)
		if rr.Operation == "" {
			rr.Operation = "delete_remote_branch"
		}
		if remoteErr != nil || !rr.OK {
			rr.OK = false
			if rr.Error == "" && remoteErr != nil {
				rr.Error = remoteErr.Error()
			}
			rrCopy := rr
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"local":  localRes,
				"remote": &rrCopy,
				"error":  rr.Error,
			})
			return
		}
		rrCopy := rr
		remoteRes = &rrCopy
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"local":  localRes,
		"remote": remoteRes,
	})
}

func (s *Server) handleGitClientRenameBranch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	oldName := strings.TrimSpace(body.OldName)
	newName := strings.TrimSpace(body.NewName)
	if oldName == "" {
		writeErr(w, http.StatusBadRequest, "oldName is required")
		return
	}
	if newName == "" {
		writeErr(w, http.StatusBadRequest, "newName is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RenameBranch(r.Context(), target.repoPath, oldName, newName)
	writeGitActionResult(w, "rename-branch", res, err)
}

func (s *Server) handleGitClientMerge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Branch  string `json:"branch"`
		NoFF    bool   `json:"noFf"`
		Squash  bool   `json:"squash"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		writeErr(w, http.StatusBadRequest, "branch is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.MergeBranch(r.Context(), target.repoPath, branch, body.NoFF, body.Squash)
	writeGitActionResult(w, "merge", res, err)
}

func (s *Server) handleGitClientRebase(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Onto    string `json:"onto"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	onto := strings.TrimSpace(body.Onto)
	if onto == "" {
		writeErr(w, http.StatusBadRequest, "onto is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RebaseBranch(r.Context(), target.repoPath, onto)
	writeGitActionResult(w, "rebase", res, err)
}

func (s *Server) handleGitClientOpControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Op      string `json:"op"`
		Action  string `json:"action"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	op := strings.TrimSpace(body.Op)
	action := strings.TrimSpace(body.Action)
	if op == "" {
		writeErr(w, http.StatusBadRequest, "op is required")
		return
	}
	if action == "" {
		writeErr(w, http.StatusBadRequest, "action is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.ContinueOrAbortOp(r.Context(), target.repoPath, op, action)
	writeGitActionResult(w, op+"-"+action, res, err)
}

// --- 5. Stashes ---

func (s *Server) handleGitClientStashes(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	stashes, err := gitops.ListStashes(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if stashes == nil {
		stashes = []gitops.StashEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stashes": stashes,
	})
}

func (s *Server) handleGitClientCreateStash(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID          string `json:"layerId"`
		Message          string `json:"message"`
		IncludeUntracked bool   `json:"includeUntracked"`
		KeepIndex        bool   `json:"keepIndex"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.CreateStash(r.Context(), target.repoPath, body.Message, body.IncludeUntracked, body.KeepIndex)
	writeGitActionResultWithStatus(w, http.StatusCreated, "stash-push", res, err)
}

func (s *Server) handleGitClientStashDiff(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	if ref == "" {
		ref = "stash@{0}"
	}

	diff, err := gitops.StashDiff(r.Context(), target.repoPath, ref)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ref":  ref,
		"diff": diff,
	})
}

func (s *Server) handleGitClientStashAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Ref     string `json:"ref"`
		Action  string `json:"action"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action == "" {
		writeErr(w, http.StatusBadRequest, "action is required")
		return
	}
	ref := strings.TrimSpace(body.Ref)
	if ref == "" {
		ref = "stash@{0}"
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	var (
		res gitops.ActionResult
		err error
	)
	switch action {
	case "apply":
		res, err = gitops.ApplyStash(r.Context(), target.repoPath, ref, false)
	case "pop":
		res, err = gitops.ApplyStash(r.Context(), target.repoPath, ref, true)
	case "drop":
		res, err = gitops.DropStash(r.Context(), target.repoPath, ref)
	default:
		writeErr(w, http.StatusBadRequest, "action must be apply, pop, or drop")
		return
	}

	writeGitActionResult(w, "stash-"+action, res, err)
}

// --- 6. Remotes, Submodules & Tags ---

func (s *Server) handleGitClientRemotes(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	remotes, err := gitops.ListRemotes(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if remotes == nil {
		remotes = []gitops.RemoteEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"remotes": remotes,
	})
}

func (s *Server) handleGitClientSaveRemote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Name    string `json:"name"`
		URL     string `json:"url"`
		Update  bool   `json:"update"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	name := strings.TrimSpace(body.Name)
	rawURL := strings.TrimSpace(body.URL)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "url is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	if body.Update {
		res, err := gitops.SetRemoteURL(r.Context(), target.repoPath, name, rawURL)
		writeGitActionResult(w, "remote-set-url", res, err)
		return
	}
	res, err := gitops.AddRemote(r.Context(), target.repoPath, name, rawURL)
	writeGitActionResult(w, "remote-add", res, err)
}

func (s *Server) handleGitClientDeleteRemote(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "remote name is required")
		return
	}

	res, err := gitops.RemoveRemote(r.Context(), target.repoPath, name)
	writeGitActionResult(w, "remote-remove", res, err)
}

func (s *Server) handleGitClientSubmodules(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	submodules, err := gitops.ListSubmodules(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if submodules == nil {
		submodules = []gitops.SubmoduleEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"submodules": submodules,
	})
}

func (s *Server) handleGitClientUpdateSubmodules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.UpdateSubmodules(r.Context(), target.repoPath)
	writeGitActionResult(w, "submodule-update", res, err)
}

func (s *Server) handleGitClientDeleteTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID       string `json:"layerId"`
		TagName       string `json:"tagName"`
		DeleteRemote  bool   `json:"deleteRemote"`
		Remote        string `json:"remote"`
		InstanceID    string `json:"instanceId"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	tagName := strings.TrimSpace(body.TagName)
	if tagName == "" {
		writeErr(w, http.StatusBadRequest, "tagName is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	localRes, localErr := gitops.DeleteTag(r.Context(), target.repoPath, tagName)
	if localRes.Action == "" {
		localRes.Action = "delete-tag"
	}
	if localErr != nil || !localRes.Success {
		localRes.Success = false
		if strings.TrimSpace(localRes.Output) == "" && localErr != nil {
			localRes.Output = localErr.Error()
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"local": localRes,
			"error": localRes.Output,
		})
		return
	}

	var remoteRes *gitforge.GitSyncResult
	if body.DeleteRemote && s.deps.Forge != nil {
		rr, remoteErr := s.deps.Forge.DeleteRemoteTag(
			r.Context(),
			target.repoPath,
			firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
			strings.TrimSpace(body.Remote),
			tagName,
			body.UseTokenHTTPS,
		)
		if rr.Operation == "" {
			rr.Operation = "delete_remote_tag"
		}
		if remoteErr != nil || !rr.OK {
			rr.OK = false
			if rr.Error == "" && remoteErr != nil {
				rr.Error = remoteErr.Error()
			}
			rrCopy := rr
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"local":  localRes,
				"remote": &rrCopy,
				"error":  rr.Error,
			})
			return
		}
		rrCopy := rr
		remoteRes = &rrCopy
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"local":  localRes,
		"remote": remoteRes,
	})
}
