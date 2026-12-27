package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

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
