package server

import (
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
)

type workspaceRepoTarget struct {
	ws         config.Workspace
	layer      *config.LayerConfig
	layerID    string
	targetName string
	repoPath   string
}

type unifiedReleasePlanResponse struct {
	WorkspaceID         string                   `json:"workspaceId"`
	WorkspaceName       string                   `json:"workspaceName"`
	LayerID             string                   `json:"layerId"`
	RepoPath            string                   `json:"repoPath"`
	Branch              string                   `json:"branch"`
	DirtyCount          int                      `json:"dirtyCount"`
	Changelog           gitforge.ChangelogResult `json:"changelog"`
	Checklist           []releases.ChecklistItem `json:"checklist"`
	RemoteReleases      []gitforge.Release       `json:"remoteReleases"`
	RemoteReleasesError string                   `json:"remoteReleasesError,omitempty"`
}

func (s *Server) resolveWorkspaceRepoTarget(w http.ResponseWriter, r *http.Request, layerID string) (*workspaceRepoTarget, bool) {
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

	return &workspaceRepoTarget{
		ws:         ws,
		layer:      selectedLayer,
		layerID:    resolvedLayerID,
		targetName: targetName,
		repoPath:   targetPath,
	}, true
}

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseForgeBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func writeGitSyncResult(w http.ResponseWriter, operation string, res gitforge.GitSyncResult, err error) {
	if res.Operation == "" {
		res.Operation = operation
	}
	if err != nil || !res.OK {
		res.OK = false
		if res.Error == "" && err != nil {
			res.Error = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Git Sync, Branches, Tags & Unified Release Pipeline Handlers ---

func (s *Server) handleWorkspaceForgeSyncStatus(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceRepoTarget(w, r, "")
	if !ok {
		return
	}
	instanceID := strings.TrimSpace(r.URL.Query().Get("instanceId"))

	status, err := s.deps.Forge.SyncStatus(r.Context(), target.repoPath, instanceID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	if status.LocalBranches == nil {
		status.LocalBranches = []string{}
	}
	if status.LocalTags == nil {
		status.LocalTags = []string{}
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleWorkspaceForgeFetch(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		Remote        string `json:"remote"`
		Prune         bool   `json:"prune"`
		Tags          *bool  `json:"tags"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	tags := true
	if body.Tags != nil {
		tags = *body.Tags
	}

	res, err := s.deps.Forge.Fetch(r.Context(), target.repoPath, gitforge.GitFetchRequest{
		InstanceID:    firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
		Remote:        strings.TrimSpace(body.Remote),
		Prune:         body.Prune,
		Tags:          tags,
		UseTokenHTTPS: body.UseTokenHTTPS,
	})
	writeGitSyncResult(w, "fetch", res, err)
}

func (s *Server) handleWorkspaceForgePull(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		Remote        string `json:"remote"`
		Branch        string `json:"branch"`
		Rebase        bool   `json:"rebase"`
		Autostash     bool   `json:"autostash"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := s.deps.Forge.Pull(r.Context(), target.repoPath, gitforge.GitPullRequest{
		InstanceID:    firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
		Remote:        strings.TrimSpace(body.Remote),
		Branch:        strings.TrimSpace(body.Branch),
		Rebase:        body.Rebase,
		Autostash:     body.Autostash,
		UseTokenHTTPS: body.UseTokenHTTPS,
	})
	writeGitSyncResult(w, "pull", res, err)
}

func (s *Server) handleWorkspaceForgePush(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID        string `json:"layerId"`
		InstanceID     string `json:"instanceId"`
		Remote         string `json:"remote"`
		Branch         string `json:"branch"`
		CommitMessage  string `json:"commitMessage"`
		SetUpstream    bool   `json:"setUpstream"`
		PushTags       bool   `json:"pushTags"`
		ForceWithLease bool   `json:"forceWithLease"`
		UseTokenHTTPS  bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := s.deps.Forge.Push(r.Context(), target.repoPath, gitforge.GitPushRequest{
		InstanceID:     firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
		Remote:         strings.TrimSpace(body.Remote),
		Branch:         strings.TrimSpace(body.Branch),
		CommitMessage:  body.CommitMessage,
		SetUpstream:    body.SetUpstream,
		PushTags:       body.PushTags,
		ForceWithLease: body.ForceWithLease,
		UseTokenHTTPS:  body.UseTokenHTTPS,
	})
	writeGitSyncResult(w, "push", res, err)
}

func (s *Server) handleWorkspaceForgeBranches(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceRepoTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	instanceID := strings.TrimSpace(q.Get("instanceId"))
	repoOverride := strings.TrimSpace(q.Get("repo"))
	limit := parseForgeIntQuery(q.Get("limit"), 50, 200)

	status, err := s.deps.Forge.SyncStatus(r.Context(), target.repoPath, instanceID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	localBranches := status.LocalBranches
	if localBranches == nil {
		localBranches = []string{}
	}

	remoteBranches := []gitforge.BranchInfo{}
	var remoteBranchesErr string
	client, detected, resolveErr := s.deps.Forge.ResolveClient(r.Context(), target.repoPath, instanceID, repoOverride)
	if resolveErr != nil {
		remoteBranchesErr = resolveErr.Error()
	} else if strings.TrimSpace(detected.FullPath) != "" {
		branches, listErr := client.ListBranches(r.Context(), detected.FullPath, limit)
		if listErr != nil {
			remoteBranchesErr = listErr.Error()
		} else if branches != nil {
			remoteBranches = branches
		}
	}

	resp := map[string]any{
		"localBranches":  localBranches,
		"remoteBranches": remoteBranches,
		"currentBranch":  status.Branch,
	}
	if remoteBranchesErr != "" {
		resp["remoteBranchesError"] = remoteBranchesErr
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleWorkspaceForgeSwitchBranch(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		Branch     string `json:"branch"`
		Create     bool   `json:"create"`
		StartPoint string `json:"startPoint"`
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

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := s.deps.Forge.SwitchBranch(r.Context(), target.repoPath, gitforge.SwitchBranchRequest{
		Branch:     branch,
		Create:     body.Create,
		StartPoint: strings.TrimSpace(body.StartPoint),
	})
	writeGitSyncResult(w, "switch_branch", res, err)
}

func (s *Server) handleWorkspaceForgeCreateTag(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		TagName       string `json:"tagName"`
		TargetRef     string `json:"targetRef"`
		Message       string `json:"message"`
		Annotated     bool   `json:"annotated"`
		Push          bool   `json:"push"`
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

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := s.deps.Forge.CreateAndPushTag(r.Context(), target.repoPath, gitforge.CreateTagRequest{
		InstanceID:    firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
		TagName:       tagName,
		TargetRef:     strings.TrimSpace(body.TargetRef),
		Message:       body.Message,
		Annotated:     body.Annotated,
		Push:          body.Push,
		UseTokenHTTPS: body.UseTokenHTTPS,
	})
	if err != nil || !res.OK {
		res.OK = false
		if res.TagName == "" {
			res.TagName = tagName
		}
		if res.Error == "" && err != nil {
			res.Error = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleWorkspaceForgeChangelog(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		FromTag       string `json:"fromTag"`
		NextTag       string `json:"nextTag"`
		Bump          string `json:"bump"`
		RepoName      string `json:"repoName"`
		FetchTags     bool   `json:"fetchTags"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
		MaxCommits    int    `json:"maxCommits"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := s.deps.Forge.BuildReleaseChangelog(r.Context(), target.repoPath, gitforge.ChangelogRequest{
		InstanceID:    firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
		FromTag:       strings.TrimSpace(body.FromTag),
		NextTag:       strings.TrimSpace(body.NextTag),
		Bump:          strings.TrimSpace(body.Bump),
		RepoName:      firstNonEmptyTrimmed(body.RepoName, target.targetName),
		FetchTags:     body.FetchTags,
		UseTokenHTTPS: body.UseTokenHTTPS,
		MaxCommits:    body.MaxCommits,
	})
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	if res.Tags == nil {
		res.Tags = []string{}
	}
	if res.Commits == nil {
		res.Commits = []gitops.CommitInfo{}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWorkspaceForgeUnifiedReleasePlan(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceRepoTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	instanceID := strings.TrimSpace(q.Get("instanceId"))
	repoOverride := strings.TrimSpace(q.Get("repo"))
	bump := strings.TrimSpace(q.Get("bump"))
	fetchTags := parseForgeBoolQuery(q.Get("fetchTags"))
	useTokenHTTPS := parseForgeBoolQuery(q.Get("useTokenHttps"))

	syncStatus, syncErr := s.deps.Forge.SyncStatus(r.Context(), target.repoPath, instanceID)
	if syncErr != nil && isForgeNotFoundErr(syncErr) {
		writeErr(w, http.StatusNotFound, syncErr.Error())
		return
	}

	changelog, err := s.deps.Forge.BuildReleaseChangelog(r.Context(), target.repoPath, gitforge.ChangelogRequest{
		InstanceID:    instanceID,
		Bump:          bump,
		RepoName:      target.targetName,
		FetchTags:     fetchTags,
		UseTokenHTTPS: useTokenHTTPS,
	})
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	if changelog.Tags == nil {
		changelog.Tags = []string{}
	}
	if changelog.Commits == nil {
		changelog.Commits = []gitops.CommitInfo{}
	}
	if changelog.Detected.LayerID == "" {
		changelog.Detected.LayerID = target.layerID
		changelog.Detected.LayerName = target.targetName
	}

	checklist := []releases.ChecklistItem{}
	if s.deps.Releases != nil {
		if plan, planErr := s.deps.Releases.Plan(r.Context(), target.ws.ID, target.targetName, target.repoPath); planErr == nil && plan != nil && plan.Checklist != nil {
			checklist = plan.Checklist
		}
	}

	remoteReleases := []gitforge.Release{}
	remoteReleasesErr := ""
	client, detected, resolveErr := s.deps.Forge.ResolveClient(r.Context(), target.repoPath, instanceID, repoOverride)
	if resolveErr != nil {
		remoteReleasesErr = resolveErr.Error()
	} else if strings.TrimSpace(detected.FullPath) == "" {
		remoteReleasesErr = "remote repository path could not be resolved"
	} else {
		rels, listErr := client.ListReleases(r.Context(), detected.FullPath, 20)
		if listErr != nil {
			remoteReleasesErr = listErr.Error()
		} else if rels != nil {
			remoteReleases = rels
		}
	}

	writeJSON(w, http.StatusOK, unifiedReleasePlanResponse{
		WorkspaceID:         target.ws.ID,
		WorkspaceName:       target.ws.Name,
		LayerID:             target.layerID,
		RepoPath:            target.repoPath,
		Branch:              syncStatus.Branch,
		DirtyCount:          syncStatus.DirtyCount,
		Changelog:           changelog,
		Checklist:           checklist,
		RemoteReleases:      remoteReleases,
		RemoteReleasesError: remoteReleasesErr,
	})
}

func (s *Server) handleWorkspaceForgePublishRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID string `json:"layerId"`
		gitforge.PublishReleaseRequest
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

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	req := body.PublishReleaseRequest
	req.InstanceID = firstNonEmptyTrimmed(req.InstanceID, r.URL.Query().Get("instanceId"))
	req.Repo = firstNonEmptyTrimmed(req.Repo, r.URL.Query().Get("repo"))
	req.TagName = tagName
	req.TargetRef = strings.TrimSpace(req.TargetRef)
	req.Name = strings.TrimSpace(req.Name)

	res, err := s.deps.Forge.PublishRelease(r.Context(), target.repoPath, req)
	if res.Steps == nil {
		res.Steps = []gitforge.ReleaseStepStatus{}
	}
	if err != nil || !res.OK {
		res.OK = false
		if res.TagName == "" {
			res.TagName = tagName
		}
		if res.Error == "" && err != nil {
			res.Error = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}
