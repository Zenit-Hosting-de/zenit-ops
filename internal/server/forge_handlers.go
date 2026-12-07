package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

type workspaceForgeTarget struct {
	ws       config.Workspace
	layer    *config.LayerConfig
	repoPath string
	client   gitforge.Client
	detected gitforge.DetectedForgeRepo
}

func (s *Server) requireForge(w http.ResponseWriter) bool {
	if s == nil || s.deps.Forge == nil || s.deps.Forge.Store() == nil {
		writeErr(w, http.StatusServiceUnavailable, "git forge service not available")
		return false
	}
	return true
}

func decodeForgeJSON(r *http.Request, dst any, allowEmpty bool) error {
	if r == nil || r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	err := json.NewDecoder(r.Body).Decode(dst)
	if errors.Is(err, io.EOF) && allowEmpty {
		return nil
	}
	return err
}

func parseForgeIntQuery(raw string, def, maxVal int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return def
	}
	if maxVal > 0 && n > maxVal {
		return maxVal
	}
	return n
}

func parsePositivePathInt(r *http.Request, key string) (int, error) {
	raw := strings.TrimSpace(r.PathValue(key))
	if raw == "" {
		return 0, fmt.Errorf("%s is required", key)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid %s: %q", key, raw)
	}
	return n, nil
}

func isForgeNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not found") || strings.Contains(lower, "nicht gefunden")
}

func forgeErrorStatus(err error, fallback int) int {
	if isForgeNotFoundErr(err) {
		return http.StatusNotFound
	}
	return fallback
}

// --- 1. Forge Instance Management ---

func (s *Server) handleListForges(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	instances := s.deps.Forge.Store().List()
	if instances == nil {
		instances = []gitforge.InstanceConfig{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instances": instances,
	})
}

func (s *Server) handleAddForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var cfg gitforge.InstanceConfig
	if err := decodeForgeJSON(r, &cfg, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	created, err := s.deps.Forge.Store().Add(cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"instance": created,
	})
}

func (s *Server) handleUpdateForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	var cfg gitforge.InstanceConfig
	if err := decodeForgeJSON(r, &cfg, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.deps.Forge.Store().Update(forgeID, cfg)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instance": updated,
	})
}

func (s *Server) handleDeleteForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	if err := s.deps.Forge.Store().Delete(forgeID); err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
	})
}

func (s *Server) handleTestForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	res, err := s.deps.Forge.TestInstance(r.Context(), forgeID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func expandLeadingTilde(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			if trimmed == "~" {
				return home
			}
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

func (s *Server) isRestrictedPathWithAncestors(absPath string) bool {
	if s.isRestrictedBrowsePathOrTarget(absPath) {
		return true
	}
	// When the destination does not exist yet, walk up to the nearest existing
	// ancestor and resolve symlinks so symlinks to protected paths cannot bypass checks.
	cur := filepath.Clean(absPath)
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			if s.isRestrictedBrowsePathOrTarget(cur) {
				return true
			}
			if realCur, err := filepath.EvalSymlinks(cur); err == nil {
				parts := append([]string{realCur}, tail...)
				if s.isRestrictedBrowsePath(filepath.Join(parts...)) {
					return true
				}
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	return false
}

func (s *Server) validateCloneDestination(targetDir, folderName, cloneURL string) (int, string) {
	td := strings.TrimSpace(targetDir)
	if td == "" {
		return http.StatusBadRequest, "targetDir is required"
	}
	if strings.ContainsRune(td, 0) {
		return http.StatusBadRequest, "invalid targetDir"
	}
	fn := strings.TrimSpace(folderName)
	if strings.ContainsRune(fn, 0) {
		return http.StatusBadRequest, "invalid folderName"
	}

	absTD, err := filepath.Abs(expandLeadingTilde(td))
	if err != nil {
		return http.StatusBadRequest, "invalid targetDir: " + err.Error()
	}
	if s.isRestrictedPathWithAncestors(absTD) {
		return http.StatusForbidden, "access denied: protected destination path"
	}

	if fn == "" {
		fn = derivedCloneFolderName(cloneURL)
	}
	if fn != "" {
		joined := filepath.Join(absTD, fn)
		if s.isRestrictedPathWithAncestors(joined) {
			return http.StatusForbidden, "access denied: protected destination path"
		}
		if fn == "." || fn == ".." ||
			strings.Contains(fn, "..") ||
			strings.Contains(fn, "/") ||
			strings.Contains(fn, "\\") ||
			strings.HasPrefix(fn, "-") ||
			filepath.Clean(filepath.Dir(joined)) != filepath.Clean(absTD) {
			return http.StatusBadRequest, "invalid folderName: path traversal is not allowed"
		}
	}

	return 0, ""
}

// derivedCloneFolderName mirrors gitforge.deriveFolderNameFromURL, the folder the clone uses when none is given.
func derivedCloneFolderName(cloneURL string) string {
	raw := strings.TrimSpace(cloneURL)
	if parsed, err := gitforge.ParseRemoteURL(raw); err == nil && strings.TrimSpace(parsed.Repo) != "" {
		return strings.TrimSpace(parsed.Repo)
	}
	if u, err := url.Parse(raw); err == nil {
		base := strings.TrimSuffix(path.Base(strings.TrimRight(u.Path, "/")), ".git")
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return ""
}

func (s *Server) handleListForgeRepos(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	q := r.URL.Query()
	search := firstNonEmptyTrimmed(q.Get("q"), q.Get("search"))
	limit := parseForgeIntQuery(q.Get("limit"), 30, 100)

	client, _, err := s.deps.Forge.ClientForInstance(forgeID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	repos, err := client.ListRepos(r.Context(), search, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if repos == nil {
		repos = []gitforge.RemoteRepo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repos": repos,
	})
}

func (s *Server) handleCloneForgeRepo(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	var body struct {
		CloneURL      string `json:"cloneUrl"`
		TargetDir     string `json:"targetDir"`
		FolderName    string `json:"folderName"`
		AddWorkspace  bool   `json:"addWorkspace"`
		WorkspaceName string `json:"workspaceName"`
		Group         string `json:"group"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.CloneURL) == "" {
		writeErr(w, http.StatusBadRequest, "cloneUrl is required")
		return
	}
	if status, msg := s.validateCloneDestination(body.TargetDir, body.FolderName, body.CloneURL); status != 0 {
		writeErr(w, status, msg)
		return
	}

	res, err := s.deps.Forge.CloneRepo(r.Context(), forgeID, body.CloneURL, body.TargetDir, body.FolderName)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	var wsOptional *config.Workspace
	var wsErrMsg string
	if body.AddWorkspace && s.deps.Store != nil {
		wsName := strings.TrimSpace(body.WorkspaceName)
		if wsName == "" {
			wsName = filepath.Base(res.RepoPath)
		}
		ws, wsErr := s.deps.Store.AddWorkspace(wsName, res.RepoPath, body.Group, "")
		if wsErr != nil {
			wsErrMsg = wsErr.Error()
		} else {
			wsCopy := ws
			wsOptional = &wsCopy
		}
	}

	resp := map[string]any{
		"clone":     res,
		"workspace": wsOptional,
	}
	if wsErrMsg != "" {
		resp["workspaceError"] = wsErrMsg
	}
	writeJSON(w, http.StatusCreated, resp)
}

// --- 2. Workspace / Layer Scoped Forge Operations ---

func (s *Server) resolveWorkspaceForgeTarget(w http.ResponseWriter, r *http.Request) (*workspaceForgeTarget, bool) {
	q := r.URL.Query()
	return s.resolveWorkspaceForgeTargetWithOverrides(w, r, q.Get("layerId"), q.Get("instanceId"), q.Get("repo"))
}

func (s *Server) resolveWorkspaceForgeTargetWithOverrides(w http.ResponseWriter, r *http.Request, layerID, instanceID, repoOverride string) (*workspaceForgeTarget, bool) {
	if !s.requireForge(w) {
		return nil, false
	}
	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not available")
		return nil, false
	}

	wsID := strings.TrimSpace(r.PathValue("id"))
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return nil, false
	}

	q := r.URL.Query()
	layerID = strings.TrimSpace(layerID)
	if layerID == "" {
		layerID = strings.TrimSpace(q.Get("layerId"))
	}
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		instanceID = strings.TrimSpace(q.Get("instanceId"))
	}
	repoOverride = strings.TrimSpace(repoOverride)
	if repoOverride == "" {
		repoOverride = strings.TrimSpace(q.Get("repo"))
	}

	targetRepoPath := ws.Path
	var selectedLayer *config.LayerConfig
	if layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			lCopy := layer
			selectedLayer = &lCopy
			targetRepoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		} else if layerID != "root" {
			writeErr(w, http.StatusNotFound, "layer not found")
			return nil, false
		}
	}

	client, detected, err := s.deps.Forge.ResolveClient(r.Context(), targetRepoPath, instanceID, repoOverride)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return nil, false
	}

	if selectedLayer != nil {
		detected.LayerID = selectedLayer.ID
		detected.LayerName = selectedLayer.Name
	} else if detected.LayerID == "" {
		detected.LayerID = "root"
		detected.LayerName = ws.Name
	}

	if strings.TrimSpace(detected.FullPath) == "" {
		writeErr(w, http.StatusBadRequest, "could not resolve remote repository path (specify repo override e.g. owner/repo)")
		return nil, false
	}

	return &workspaceForgeTarget{
		ws:       ws,
		layer:    selectedLayer,
		repoPath: targetRepoPath,
		client:   client,
		detected: detected,
	}, true
}

func (s *Server) handleWorkspaceForgeDetect(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not available")
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	repos := s.deps.Forge.DetectWorkspace(r.Context(), ws)
	if repos == nil {
		repos = []gitforge.DetectedForgeRepo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspaceId": ws.ID,
		"repos":       repos,
	})
}

func (s *Server) handleWorkspaceForgeIssues(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state == "" {
		state = "open"
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 25, 100)

	issues, err := target.client.ListIssues(r.Context(), target.detected.FullPath, state, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if issues == nil {
		issues = []gitforge.Issue{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":   target.detected,
		"issues": issues,
	})
}

func (s *Server) handleWorkspaceForgeCreateIssue(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID    string   `json:"layerId"`
		InstanceID string   `json:"instanceId"`
		Repo       string   `json:"repo"`
		Title      string   `json:"title"`
		Body       string   `json:"body"`
		Labels     []string `json:"labels"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	issue, err := target.client.CreateIssue(r.Context(), target.detected.FullPath, gitforge.CreateIssueRequest{
		Title:  strings.TrimSpace(body.Title),
		Body:   body.Body,
		Labels: body.Labels,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"issue": issue,
		"repo":  target.detected,
	})
}

func (s *Server) handleWorkspaceForgeCommentIssue(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		Body       string `json:"body"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Body) == "" {
		writeErr(w, http.StatusBadRequest, "comment body is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.CommentIssue(r.Context(), target.detected.FullPath, number, body.Body); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}

func (s *Server) handleWorkspaceForgeIssueState(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		State      string `json:"state"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	var targetState string
	switch strings.ToLower(strings.TrimSpace(body.State)) {
	case "open", "opened", "reopen":
		targetState = "open"
	case "closed", "close":
		targetState = "closed"
	default:
		writeErr(w, http.StatusBadRequest, "state must be open or closed")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	issue, err := target.client.UpdateIssueState(r.Context(), target.detected.FullPath, number, targetState)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if issue.Labels == nil {
		issue.Labels = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue": issue,
		"repo":  target.detected,
	})
}

func (s *Server) handleWorkspaceForgePRs(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state == "" {
		state = "open"
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 25, 100)

	prs, err := target.client.ListPullRequests(r.Context(), target.detected.FullPath, state, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if prs == nil {
		prs = []gitforge.PullRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo": target.detected,
		"prs":  prs,
	})
}

func (s *Server) handleWorkspaceForgeCreatePR(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID      string `json:"layerId"`
		InstanceID   string `json:"instanceId"`
		Repo         string `json:"repo"`
		TaskID       string `json:"taskId"`
		Title        string `json:"title"`
		Body         string `json:"body"`
		SourceBranch string `json:"sourceBranch"`
		TargetBranch string `json:"targetBranch"`
		Draft        bool   `json:"draft"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	if strings.TrimSpace(body.SourceBranch) == "" {
		writeErr(w, http.StatusBadRequest, "sourceBranch is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	pr, err := target.client.CreatePullRequest(r.Context(), target.detected.FullPath, gitforge.CreatePRRequest{
		Title:        strings.TrimSpace(body.Title),
		Body:         body.Body,
		SourceBranch: strings.TrimSpace(body.SourceBranch),
		TargetBranch: strings.TrimSpace(body.TargetBranch),
		Draft:        body.Draft,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	s.attachPRToMatchingTasks(target.ws.ID, strings.TrimSpace(body.TaskID), strings.TrimSpace(body.SourceBranch), strings.TrimSpace(pr.URL))

	writeJSON(w, http.StatusCreated, map[string]any{
		"pr":   pr,
		"repo": target.detected,
	})
}

func (s *Server) handleWorkspaceForgeMergePR(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		Repo          string `json:"repo"`
		TaskID        string `json:"taskId"`
		Method        string `json:"method"`
		CommitMessage string `json:"commitMessage"`
		DeleteBranch  bool   `json:"deleteBranch"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	err = target.client.MergePullRequest(r.Context(), target.detected.FullPath, number, gitforge.MergePRRequest{
		Method:        strings.TrimSpace(body.Method),
		CommitMessage: body.CommitMessage,
		DeleteBranch:  body.DeleteBranch,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	if s.deps.Tasks != nil {
		var sourceBranch, prURL string
		if prDetail, detailErr := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number); detailErr == nil {
			sourceBranch = strings.TrimSpace(prDetail.SourceBranch)
			prURL = strings.TrimSpace(prDetail.URL)
		}
		s.completeTasksForMergedPR(target.ws.ID, strings.TrimSpace(body.TaskID), sourceBranch, prURL)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"merged": true,
	})
}

func (s *Server) handleWorkspaceForgeCommentPR(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		Body       string `json:"body"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.Body) == "" {
		writeErr(w, http.StatusBadRequest, "comment body is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.CommentPullRequest(r.Context(), target.detected.FullPath, number, body.Body); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}

func (s *Server) handleWorkspaceForgePRDetail(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}

	pr, err := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if pr.Labels == nil {
		pr.Labels = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pr":   pr,
		"repo": target.detected,
	})
}

func (s *Server) handleWorkspaceForgePRFiles(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}

	files, err := target.client.ListPullRequestFiles(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if files == nil {
		files = []gitforge.PRFileDiff{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"files": files,
		"repo":  target.detected,
	})
}

func (s *Server) handleWorkspaceForgePRComments(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}

	comments, err := target.client.ListPullRequestComments(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if comments == nil {
		comments = []gitforge.PRComment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"comments": comments,
		"repo":     target.detected,
	})
}

func (s *Server) handleWorkspaceForgePRReview(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID    string                         `json:"layerId"`
		InstanceID string                         `json:"instanceId"`
		Repo       string                         `json:"repo"`
		Event      string                         `json:"event"`
		Body       string                         `json:"body"`
		Comments   []gitforge.ReviewInlineComment `json:"comments"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	event := strings.ToUpper(strings.TrimSpace(body.Event))
	switch event {
	case "APPROVE", "REQUEST_CHANGES", "COMMENT":
	default:
		writeErr(w, http.StatusBadRequest, "event must be APPROVE, REQUEST_CHANGES, or COMMENT")
		return
	}
	if event != "APPROVE" && strings.TrimSpace(body.Body) == "" && len(body.Comments) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("body or inline comments are required for %s", event))
		return
	}
	for _, ic := range body.Comments {
		if strings.TrimSpace(ic.Path) == "" || ic.Line <= 0 || strings.TrimSpace(ic.Body) == "" {
			writeErr(w, http.StatusBadRequest, "inline review comment requires path, positive line, and body")
			return
		}
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	review, err := target.client.SubmitPullRequestReview(r.Context(), target.detected.FullPath, number, gitforge.SubmitReviewRequest{
		Event:    event,
		Body:     body.Body,
		Comments: body.Comments,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"review": review,
		"repo":   target.detected,
	})
}

func (s *Server) handleWorkspaceForgePipelines(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 15, 100)

	pipelines, err := target.client.ListPipelines(r.Context(), target.detected.FullPath, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if pipelines == nil {
		pipelines = []gitforge.CIPipeline{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":      target.detected,
		"pipelines": pipelines,
	})
}

func (s *Server) handleWorkspaceForgePipelineLogs(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}

	logText, err := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, pid)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":       target.detected,
		"pipelineId": pid,
		"log":        logText,
	})
}

func (s *Server) handleWorkspaceForgePipelineRetry(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.RetryPipeline(r.Context(), target.detected.FullPath, pid); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"retried": true,
	})
}

func (s *Server) handleWorkspaceForgeJobLog(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "jobId is required")
		return
	}
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}

	jobLog, err := target.client.GetPipelineJobLog(r.Context(), target.detected.FullPath, jobID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Repo gitforge.DetectedForgeRepo `json:"repo"`
		gitforge.CIJobLog
	}{
		Repo:     target.detected,
		CIJobLog: jobLog,
	})
}

func (s *Server) handleWorkspaceForgeCancelPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.CancelPipeline(r.Context(), target.detected.FullPath, pid); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled":   true,
		"pipelineId": pid,
		"repo":       target.detected,
	})
}

func (s *Server) handleWorkspaceForgeDebugPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner service not available")
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}

	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		Provider   string `json:"provider"`
		Model      string `json:"model"`
		Effort     string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	failedLog, logErr := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, pid)
	if logErr != nil {
		if strings.TrimSpace(failedLog) == "" {
			failedLog = fmt.Sprintf("(Fehler-Log konnte nicht direkt abgerufen werden: %s)", logErr.Error())
		}
	} else if strings.TrimSpace(failedLog) == "" {
		failedLog = "(Keine fehlgeschlagenen Job-Logs für diese Pipeline vorhanden.)"
	}
	logExcerpt := trimTailUTF8(strings.TrimSpace(failedLog), maxPromptLogsBytes)

	providerLabel := "Git Forge CI"
	switch target.detected.Provider {
	case gitforge.ProviderGitHub:
		providerLabel = "GitHub Actions"
	case gitforge.ProviderGitLab:
		providerLabel = "GitLab CI"
	}

	targetLabel := target.ws.Name
	if target.layer != nil {
		targetLabel = fmt.Sprintf("%s / %s", target.ws.Name, target.layer.Name)
	}

	prompt := fmt.Sprintf(`%s CI-Fehler analysieren & beheben

Metadaten:
- Provider: %s (%s)
- Instanz: %s (%s)
- Repository: %s
- Pipeline / Run-ID: %s
- Workspace: %s (%s)

Fehlgeschlagenes CI-Log:
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die genaue Ursache des fehlgeschlagenen CI-Laufs (Build-, Lint-, Typ-, Konfigurations- oder Testfehler).
2. Behebe das Problem sauber im Code bzw. in der CI/Pipeline-Konfiguration.
3. Führe die betroffenen Build-/Test-/Lint-Schritte lokal aus, um den Fix zu verifizieren.
4. Fasse Ursache, geänderte Dateien und Testergebnis kurz zusammen.`,
		providerLabel,
		providerLabel,
		fallbackDash(string(target.detected.Provider)),
		fallbackDash(target.detected.InstanceName),
		fallbackDash(target.detected.BaseURL),
		target.detected.FullPath,
		pid,
		targetLabel,
		target.repoPath,
		logExcerpt,
	)

	scopedWS := target.ws
	scopedWS.Path = target.repoPath

	prov := strings.TrimSpace(body.Provider)
	if prov == "" && target.layer != nil && strings.TrimSpace(target.layer.Provider) != "" {
		prov = strings.TrimSpace(target.layer.Provider)
	}
	if prov == "" {
		prov = target.ws.DefaultProvider
	}

	agentName := "ci-fix"
	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
		agentName = "ci-fix:" + target.layer.ID
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       strings.TrimSpace(body.Model),
		Effort:      strings.TrimSpace(body.Effort),
		Mode:        "ci_debug",
		Prompt:      prompt,
		AgentName:   agentName,
		LayerID:     layerID,
		TaskSummary: fmt.Sprintf("CI-Debug %s #%s (%s)", target.detected.FullPath, pid, target.detected.Provider),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":        job,
		"pipelineId": pid,
		"repo":       target.detected,
		"runtime":    s.deps.Runner.State(target.ws.ID),
	})
}

func (s *Server) handleWorkspaceForgeReleases(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 15, 100)

	rels, err := target.client.ListReleases(r.Context(), target.detected.FullPath, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if rels == nil {
		rels = []gitforge.Release{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":     target.detected,
		"releases": rels,
	})
}

func (s *Server) handleWorkspaceForgeCreateRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		TagName    string `json:"tagName"`
		TargetRef  string `json:"targetRef"`
		Name       string `json:"name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.TagName) == "" {
		writeErr(w, http.StatusBadRequest, "tagName is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	rel, err := target.client.CreateRelease(r.Context(), target.detected.FullPath, gitforge.CreateReleaseRequest{
		TagName:    strings.TrimSpace(body.TagName),
		TargetRef:  strings.TrimSpace(body.TargetRef),
		Name:       strings.TrimSpace(body.Name),
		Body:       body.Body,
		Draft:      body.Draft,
		Prerelease: body.Prerelease,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"release": rel,
		"repo":    target.detected,
	})
}

// --- 3. PR <-> Task Sync Helpers & AI PR Review / Auto-Fix ---

const (
	maxPRStaticDiffBytes = 256 * 1024
	maxPRPromptDiffBytes = 24 * 1024
	maxPRCommentsBytes   = 6 * 1024
)

func (s *Server) attachPRToMatchingTasks(wsID, taskID, sourceBranch, prURL string) {
	if s == nil || s.deps.Tasks == nil || strings.TrimSpace(prURL) == "" {
		return
	}
	all := s.deps.Tasks.List(wsID)
	for _, t := range all {
		matched := false
		if taskID != "" && t.ID == taskID {
			matched = true
		} else if sourceBranch != "" && strings.TrimSpace(t.Branch) != "" && strings.EqualFold(strings.TrimSpace(t.Branch), sourceBranch) {
			matched = true
		}
		if !matched {
			continue
		}
		already := false
		for _, u := range t.PRURLs {
			if strings.EqualFold(strings.TrimSpace(u), prURL) {
				already = true
				break
			}
		}
		if already {
			continue
		}
		updated := make([]string, 0, len(t.PRURLs)+1)
		updated = append(updated, t.PRURLs...)
		updated = append(updated, prURL)
		_, _ = s.deps.Tasks.Update(wsID, t.ID, tasks.TaskPatch{
			PRURLs: &updated,
		})
	}
}

func (s *Server) completeTasksForMergedPR(wsID, taskID, sourceBranch, prURL string) {
	if s == nil || s.deps.Tasks == nil {
		return
	}
	if taskID == "" && sourceBranch == "" && prURL == "" {
		return
	}
	done := tasks.StatusDone
	all := s.deps.Tasks.List(wsID)
	for _, t := range all {
		if t.Status != tasks.StatusReview && t.Status != tasks.StatusInProgress {
			continue
		}
		matched := false
		if taskID != "" && t.ID == taskID {
			matched = true
		} else if sourceBranch != "" && strings.TrimSpace(t.Branch) != "" && strings.EqualFold(strings.TrimSpace(t.Branch), sourceBranch) {
			matched = true
		} else if prURL != "" {
			for _, u := range t.PRURLs {
				if strings.EqualFold(strings.TrimSpace(u), prURL) {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		_, _ = s.deps.Tasks.Update(wsID, t.ID, tasks.TaskPatch{
			Status: &done,
		})
	}
}

func concatPRFilePatches(files []gitforge.PRFileDiff, maxBytes int) string {
	var sb strings.Builder
	for _, f := range files {
		if maxBytes > 0 && sb.Len() >= maxBytes {
			break
		}
		path := strings.TrimSpace(f.Path)
		if path == "" {
			continue
		}
		oldPath := strings.TrimSpace(f.OldPath)
		if oldPath == "" {
			oldPath = path
		}
		var chunk strings.Builder
		fmt.Fprintf(&chunk, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", oldPath, path, oldPath, path)
		if f.Binary {
			chunk.WriteString("Binary files differ\n")
		} else if strings.TrimSpace(f.Patch) != "" {
			chunk.WriteString(f.Patch)
			if !strings.HasSuffix(f.Patch, "\n") {
				chunk.WriteString("\n")
			}
		}
		entry := chunk.String()
		if maxBytes > 0 && sb.Len()+len(entry) > maxBytes {
			rem := maxBytes - sb.Len()
			if rem > 0 {
				sb.WriteString(truncateHeadUTF8(entry, rem))
			}
			break
		}
		sb.WriteString(entry)
	}
	return sb.String()
}

func truncateHeadUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func hasPRMergeConflicts(mergeable string) bool {
	m := strings.ToLower(strings.TrimSpace(mergeable))
	switch m {
	case "", "clean", "true", "mergeable", "can_be_merged", "unknown", "checking", "unchecked":
		return false
	case "dirty", "false", "conflict", "cannot_be_merged", "cannot_be_merged_recheck", "need_rebase":
		return true
	default:
		return strings.Contains(m, "conflict") || strings.Contains(m, "dirty") || strings.Contains(m, "cannot_be_merged")
	}
}

func (s *Server) resolveForgeAgentProvider(bodyProvider string, target *workspaceForgeTarget) string {
	prov := strings.TrimSpace(bodyProvider)
	if prov == "" && target.layer != nil && strings.TrimSpace(target.layer.Provider) != "" {
		prov = strings.TrimSpace(target.layer.Provider)
	}
	if prov == "" {
		prov = strings.TrimSpace(target.ws.DefaultProvider)
	}
	if prov == "" && s.deps.Store != nil {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	return prov
}

func buildPRAIReviewPrompt(target *workspaceForgeTarget, pr gitforge.PullRequest, files []gitforge.PRFileDiff, comments []gitforge.PRComment, rep reviewer.Report, diffExcerpt string, autoSubmit bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Du bist ein Senior Staff Engineer & Security Reviewer. Fuehre ein gruendliches Code-Review fuer Pull/Merge Request #%d durch.\n\n", pr.Number)
	sb.WriteString("## PR/MR Metadaten\n")
	fmt.Fprintf(&sb, "- Repository: %s (%s)\n", target.detected.FullPath, target.detected.Provider)
	fmt.Fprintf(&sb, "- Nummer & Titel: #%d — %s\n", pr.Number, pr.Title)
	fmt.Fprintf(&sb, "- Autor: %s\n", fallbackDash(pr.Author))
	fmt.Fprintf(&sb, "- Branch: `%s` -> `%s`\n", fallbackDash(pr.SourceBranch), fallbackDash(pr.TargetBranch))
	fmt.Fprintf(&sb, "- Status: %s (Mergeable: %s, Draft: %t)\n", fallbackDash(pr.State), fallbackDash(pr.Mergeable), pr.Draft)
	if strings.TrimSpace(pr.URL) != "" {
		fmt.Fprintf(&sb, "- URL: %s\n", pr.URL)
	}
	if strings.TrimSpace(pr.Body) != "" {
		sb.WriteString("\n### Beschreibung\n")
		sb.WriteString(truncateHeadUTF8(strings.TrimSpace(pr.Body), 2048))
		sb.WriteString("\n")
	}

	sb.WriteString("\n## Statische Zero-LLM Vorpruefung\n")
	fmt.Fprintf(&sb, "- SafeToMerge: %t | Geaenderte Dateien: %d (+%d/-%d)\n", rep.SafeToCommit, rep.ChangedFiles, rep.Additions, rep.Deletions)
	fmt.Fprintf(&sb, "- Befunde: %d kritisch, %d Warnungen, %d Hinweise\n", rep.CriticalCount, rep.WarningCount, rep.InfoCount)
	for i, f := range rep.Findings {
		if i >= 15 {
			fmt.Fprintf(&sb, "- ... (+%d weitere Befunde)\n", len(rep.Findings)-15)
			break
		}
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(&sb, "- [%s/%s] `%s`: %s\n", strings.ToUpper(f.Severity), f.Category, loc, f.Message)
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Bisherige PR-Kommentare\n")
		var cbuf strings.Builder
		for i, c := range comments {
			if i >= 20 || cbuf.Len() >= maxPRCommentsBytes {
				break
			}
			loc := ""
			if strings.TrimSpace(c.Path) != "" {
				loc = fmt.Sprintf(" (%s:%d)", c.Path, c.Line)
			}
			fmt.Fprintf(&cbuf, "- **%s**%s: %s\n", fallbackDash(c.Author), loc, strings.TrimSpace(c.Body))
		}
		sb.WriteString(cbuf.String())
	}

	fence := reviewer.CodeFence(diffExcerpt)
	sb.WriteString("\n## Diff-Auszug\n" + fence + "diff\n")
	if strings.TrimSpace(diffExcerpt) == "" {
		sb.WriteString("(Kein Diff-Text verfuegbar)\n")
	} else {
		sb.WriteString(diffExcerpt)
		if !strings.HasSuffix(diffExcerpt, "\n") {
			sb.WriteString("\n")
		}
	}
	sb.WriteString(fence + "\n")

	sb.WriteString(`
## Review-Kriterien & Aufgabe
1. Pruefe Korrektheit, Edge Cases, Fehlerbehandlung, Concurrency/Race-Conditions und Rueckwaertskompatibilitaet.
2. Pruefe Security (Secrets, Injection, Auth/Authz, Pfad-Traversal, Input-Validierung).
3. Pruefe Testabdeckung, Wartbarkeit und Architektur-Konsistenz.
4. Gib konkrete, priorisierte Handlungsempfehlungen mit Datei- und Zeilenangaben aus.`)

	if autoSubmit {
		fmt.Fprintf(&sb, "\n5. **Automatisches Review-Submission aktiviert**: Reiche dein Review direkt ueber das MCP-Tool `zenit_forge_prs` mit `action: \"review\"`, `number: %d`, passendem `event` (`APPROVE`, `REQUEST_CHANGES` oder `COMMENT`), `body` sowie optionalen Inline-`comments` ein.", pr.Number)
	}

	return sb.String()
}

func buildPRAIFixPrompt(target *workspaceForgeTarget, pr gitforge.PullRequest, files []gitforge.PRFileDiff, comments []gitforge.PRComment, hasConflicts bool, failedCILog, instructions string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Du bist ein Senior Software Engineer. Behebe gezielt alle offenen Review-Punkte, Merge-Konflikte und CI-Fehler fuer Pull/Merge Request #%d.\n\n", pr.Number)
	sb.WriteString("## PR/MR Kontext\n")
	fmt.Fprintf(&sb, "- Repository: %s (%s)\n", target.detected.FullPath, target.detected.Provider)
	fmt.Fprintf(&sb, "- PR/MR: #%d — %s\n", pr.Number, pr.Title)
	fmt.Fprintf(&sb, "- Source Branch: `%s` -> Target Branch: `%s`\n", fallbackDash(pr.SourceBranch), fallbackDash(pr.TargetBranch))
	fmt.Fprintf(&sb, "- Merge-Konflikte: %t (Mergeable-Status: %s)\n", hasConflicts, fallbackDash(pr.Mergeable))
	if strings.TrimSpace(pr.URL) != "" {
		fmt.Fprintf(&sb, "- URL: %s\n", pr.URL)
	}

	if len(files) > 0 {
		sb.WriteString("\n## Betroffene Dateien\n")
		for i, f := range files {
			if i >= 40 {
				fmt.Fprintf(&sb, "- ... (+%d weitere Dateien)\n", len(files)-40)
				break
			}
			fmt.Fprintf(&sb, "- `%s` (%s, +%d/-%d)\n", f.Path, f.Status, f.Additions, f.Deletions)
		}
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Offene Review-Kommentare\n")
		var cbuf strings.Builder
		for i, c := range comments {
			if i >= 25 || cbuf.Len() >= maxPRCommentsBytes {
				break
			}
			loc := ""
			if strings.TrimSpace(c.Path) != "" {
				loc = fmt.Sprintf(" (`%s:%d`)", c.Path, c.Line)
			}
			fmt.Fprintf(&cbuf, "- **%s**%s: %s\n", fallbackDash(c.Author), loc, strings.TrimSpace(c.Body))
		}
		sb.WriteString(cbuf.String())
	}

	if strings.TrimSpace(failedCILog) != "" {
		sb.WriteString("\n## Fehlgeschlagenes CI-Log fuer Branch\n```\n")
		sb.WriteString(trimTailUTF8(strings.TrimSpace(failedCILog), maxPromptLogsBytes))
		sb.WriteString("\n```\n")
	}

	if strings.TrimSpace(instructions) != "" {
		sb.WriteString("\n## Zusaetzliche Anweisungen\n")
		sb.WriteString(strings.TrimSpace(instructions))
		sb.WriteString("\n")
	}

	sb.WriteString("\n## Arbeitsanweisung\n")
	fmt.Fprintf(&sb, "1. Stelle sicher, dass du auf Branch `%s` arbeitest.\n", fallbackDash(pr.SourceBranch))
	if hasConflicts {
		fmt.Fprintf(&sb, "2. Loese alle Merge-Konflikte mit `%s` sauber auf (Rebase oder Merge).\n", fallbackDash(pr.TargetBranch))
	} else {
		sb.WriteString("2. Arbeite alle oben genannten Review-Kommentare und ggf. CI-Fehler vollstaendig ab.\n")
	}
	sb.WriteString("3. Fuehre lokale Builds, Linter und Tests aus, um die Aenderungen zu verifizieren.\n")
	sb.WriteString("4. Committe die Fixes sauber und fasse alle durchgeführten Aenderungen kurz zusammen.")

	return sb.String()
}

func (s *Server) handleWorkspaceForgePRAIReview(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID          string `json:"layerId"`
		InstanceID       string `json:"instanceId"`
		Repo             string `json:"repo"`
		LaunchAgent      *bool  `json:"launchAgent"`
		AutoSubmitReview bool   `json:"autoSubmitReview"`
		Provider         string `json:"provider"`
		Model            string `json:"model"`
		Effort           string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	pr, err := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	files, err := target.client.ListPullRequestFiles(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if files == nil {
		files = []gitforge.PRFileDiff{}
	}
	comments, _ := target.client.ListPullRequestComments(r.Context(), target.detected.FullPath, number)
	if comments == nil {
		comments = []gitforge.PRComment{}
	}

	staticDiff := concatPRFilePatches(files, maxPRStaticDiffBytes)
	findings, changedFiles, additions, deletions, touchedPaths := reviewer.AnalyzeDiff(target.detected.FullPath, staticDiff)
	if findings == nil {
		findings = []reviewer.Finding{}
	}
	var critCount, warnCount, infoCount int
	for _, f := range findings {
		switch strings.ToLower(strings.TrimSpace(f.Severity)) {
		case "critical":
			critCount++
		case "warning":
			warnCount++
		default:
			infoCount++
		}
	}
	if changedFiles == 0 && len(files) > 0 {
		changedFiles = len(files)
	}
	if additions == 0 && pr.Additions > 0 {
		additions = pr.Additions
	}
	if deletions == 0 && pr.Deletions > 0 {
		deletions = pr.Deletions
	}

	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
	}

	rep := reviewer.Report{
		WorkspaceID:     target.ws.ID,
		LayerID:         layerID,
		Scope:           fmt.Sprintf("pr:#%d", pr.Number),
		ScannedRepos:    1,
		ChangedFiles:    changedFiles,
		Additions:       additions,
		Deletions:       deletions,
		CriticalCount:   critCount,
		WarningCount:    warnCount,
		InfoCount:       infoCount,
		SafeToCommit:    critCount == 0,
		SuggestedCommit: reviewer.SuggestCommitMessage(touchedPaths, additions, deletions),
		Findings:        findings,
		ScannedAt:       time.Now().UTC(),
	}

	launchAgent := true
	if body.LaunchAgent != nil {
		launchAgent = *body.LaunchAgent
	}

	jobID := ""
	status := "static_only"
	httpStatus := http.StatusOK

	if launchAgent && s.deps.Runner != nil {
		diffExcerpt := concatPRFilePatches(files, maxPRPromptDiffBytes)
		prompt := buildPRAIReviewPrompt(target, pr, files, comments, rep, diffExcerpt, body.AutoSubmitReview)

		scopedWS := target.ws
		scopedWS.Path = target.repoPath
		prov := s.resolveForgeAgentProvider(body.Provider, target)

		job, enqueueErr := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
			Provider:    prov,
			Model:       strings.TrimSpace(body.Model),
			Effort:      strings.TrimSpace(body.Effort),
			Mode:        "pr_review",
			Prompt:      prompt,
			AgentName:   "master->pr-reviewer",
			LayerID:     layerID,
			TaskSummary: fmt.Sprintf("AI PR Review #%d: %s", pr.Number, pr.Title),
		})
		if enqueueErr != nil {
			writeErr(w, http.StatusConflict, enqueueErr.Error())
			return
		}
		jobID = job.ID
		status = "queued"
		httpStatus = http.StatusAccepted
	}

	writeJSON(w, httpStatus, map[string]any{
		"pr":           pr,
		"filesCount":   len(files),
		"staticReview": rep,
		"safeToMerge":  rep.SafeToCommit,
		"jobId":        jobID,
		"status":       status,
	})
}

func (s *Server) handleWorkspaceForgePRAIFix(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID      string `json:"layerId"`
		InstanceID   string `json:"instanceId"`
		Repo         string `json:"repo"`
		Instructions string `json:"instructions"`
		UsePipeline  bool   `json:"usePipeline"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		Effort       string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	pr, err := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	comments, _ := target.client.ListPullRequestComments(r.Context(), target.detected.FullPath, number)
	if comments == nil {
		comments = []gitforge.PRComment{}
	}
	files, _ := target.client.ListPullRequestFiles(r.Context(), target.detected.FullPath, number)
	if files == nil {
		files = []gitforge.PRFileDiff{}
	}

	// Best-effort check of latest CI pipeline for pr.SourceBranch
	var failedCILog string
	if pipelines, pErr := target.client.ListPipelines(r.Context(), target.detected.FullPath, 15); pErr == nil {
		normBranch := normalizeBranchRef(pr.SourceBranch)
		for _, p := range pipelines {
			if normBranch != "" && !strings.EqualFold(normalizeBranchRef(p.Ref), normBranch) {
				continue
			}
			stLower := strings.ToLower(strings.TrimSpace(p.Status))
			if stLower == "failed" || stLower == "failure" {
				if logText, lErr := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, p.ID); lErr == nil {
					failedCILog = logText
				}
			}
			break
		}
	}

	hasConflicts := hasPRMergeConflicts(pr.Mergeable)
	prompt := buildPRAIFixPrompt(target, pr, files, comments, hasConflicts, failedCILog, body.Instructions)

	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
	}

	if body.UsePipeline && s.deps.Pipeline != nil && len(target.ws.Layers) > 0 {
		startLayer := layerID
		if startLayer == "" {
			startLayer = target.ws.Layers[0].ID
		}
		run, runErr := s.pipelineStarter(r)(target.ws, pipeline.StartRequest{
			StartLayer: startLayer,
			Ticket:     prompt,
			AutoRetry:  true,
		})
		if runErr != nil {
			writeErr(w, http.StatusConflict, runErr.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pr":               pr,
			"pipelineRunId":    run.ID,
			"commentsIncluded": len(comments),
			"hasConflicts":     hasConflicts,
			"status":           "queued",
		})
		return
	}

	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner service not available")
		return
	}

	scopedWS := target.ws
	scopedWS.Path = target.repoPath
	prov := s.resolveForgeAgentProvider(body.Provider, target)

	job, enqueueErr := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       strings.TrimSpace(body.Model),
		Effort:      strings.TrimSpace(body.Effort),
		Mode:        "pr_fix",
		Prompt:      prompt,
		AgentName:   "master->pr-autofix",
		LayerID:     layerID,
		TaskSummary: fmt.Sprintf("AI PR Auto-Fix #%d: %s", pr.Number, pr.Title),
	})
	if enqueueErr != nil {
		writeErr(w, http.StatusConflict, enqueueErr.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"pr":               pr,
		"jobId":            job.ID,
		"commentsIncluded": len(comments),
		"hasConflicts":     hasConflicts,
		"status":           "queued",
	})
}
