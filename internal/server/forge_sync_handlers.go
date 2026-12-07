package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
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
	// Fetching tags from the remote needs POST (CSRF-checked); GET ?fetchTags=true plans from local tags.
	fetchTags := r.Method == http.MethodPost && parseForgeBoolQuery(q.Get("fetchTags"))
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
		checklistKey := releaseChecklistKey(target.ws.ID, target.layer)
		if plan, planErr := s.deps.Releases.Plan(r.Context(), checklistKey, target.targetName, target.repoPath); planErr == nil && plan != nil && plan.Checklist != nil {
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

func releaseChecklistKey(wsID string, layer *config.LayerConfig) string {
	if layer != nil && strings.TrimSpace(layer.ID) != "" {
		return wsID + ":" + strings.TrimSpace(layer.ID)
	}
	return wsID
}

func normalizeBranchRef(ref string) string {
	trimmed := strings.TrimSpace(ref)
	trimmed = strings.TrimPrefix(trimmed, "refs/heads/")
	trimmed = strings.TrimPrefix(trimmed, "refs/tags/")
	return trimmed
}

func (s *Server) buildReleasePreflight(ctx context.Context, target *workspaceRepoTarget, instanceID, repoOverride, targetRef, tag string) (releases.ReleasePreflightReport, gitforge.ChangelogResult) {
	checks := make([]releases.PreflightCheck, 0, 5)

	// 1. working_tree: gitops.Status clean check
	st := gitops.Status(ctx, target.repoPath)
	resolvedRef := strings.TrimSpace(targetRef)
	if resolvedRef == "" {
		resolvedRef = strings.TrimSpace(st.Branch)
	}
	if !st.IsGitRepo {
		checks = append(checks, releases.PreflightCheck{
			ID:      "working_tree",
			Label:   "Git Working Tree",
			Status:  "fail",
			Message: "Kein gültiges Git-Repository unter dem Zielpfad gefunden",
		})
	} else if st.Clean {
		checks = append(checks, releases.PreflightCheck{
			ID:      "working_tree",
			Label:   "Git Working Tree",
			Status:  "pass",
			Message: "Arbeitsverzeichnis ist sauber",
		})
	} else {
		dirtyFiles := make([]string, 0, 5)
		for i, cf := range st.ChangedFiles {
			if i >= 5 {
				break
			}
			dirtyFiles = append(dirtyFiles, cf.Path)
		}
		details := strings.Join(dirtyFiles, ", ")
		if len(st.ChangedFiles) > 5 {
			details += fmt.Sprintf(" (+%d weitere)", len(st.ChangedFiles)-5)
		}
		checks = append(checks, releases.PreflightCheck{
			ID:      "working_tree",
			Label:   "Git Working Tree",
			Status:  "warn",
			Message: fmt.Sprintf("%d uncommittete Änderung(en) im Arbeitsverzeichnis", len(st.ChangedFiles)),
			Details: details,
		})
	}

	// 2. checklist: persisted release checklist for (ws.ID, layerID)
	checklistKey := releaseChecklistKey(target.ws.ID, target.layer)
	if s.deps.Releases != nil {
		plan, planErr := s.deps.Releases.Plan(ctx, checklistKey, target.targetName, target.repoPath)
		if planErr != nil || plan == nil {
			errMsg := "Checkliste konnte nicht geladen werden"
			if planErr != nil {
				errMsg = planErr.Error()
			}
			checks = append(checks, releases.PreflightCheck{
				ID:      "checklist",
				Label:   "Release-Checkliste",
				Status:  "warn",
				Message: errMsg,
			})
		} else {
			total := len(plan.Checklist)
			done := 0
			openLabels := make([]string, 0)
			for _, item := range plan.Checklist {
				if item.Done {
					done++
				} else if len(openLabels) < 4 {
					openLabels = append(openLabels, item.Label)
				}
			}
			if total == 0 || done == total {
				checks = append(checks, releases.PreflightCheck{
					ID:      "checklist",
					Label:   "Release-Checkliste",
					Status:  "pass",
					Message: fmt.Sprintf("Alle %d Checklisten-Punkte erledigt", total),
				})
			} else {
				checks = append(checks, releases.PreflightCheck{
					ID:      "checklist",
					Label:   "Release-Checkliste",
					Status:  "warn",
					Message: fmt.Sprintf("%d von %d Checklisten-Punkten noch offen", total-done, total),
					Details: strings.Join(openLabels, "; "),
				})
			}
		}
	} else {
		checks = append(checks, releases.PreflightCheck{
			ID:      "checklist",
			Label:   "Release-Checkliste",
			Status:  "warn",
			Message: "Release-Checklisten-Service nicht verfügbar",
		})
	}

	// 3. security_scan: Zero-LLM static security & diff scan
	layerFilter := ""
	if target.layer != nil {
		layerFilter = target.layer.ID
	}
	scanRep, _, scanErr := reviewer.ScanWorkspace(ctx, target.ws, layerFilter)
	if scanErr != nil {
		checks = append(checks, releases.PreflightCheck{
			ID:      "security_scan",
			Label:   "Security & Diff Scan",
			Status:  "warn",
			Message: "Sicherheits-Scan konnte nicht ausgeführt werden",
			Details: scanErr.Error(),
		})
	} else if scanRep.CriticalCount > 0 {
		checks = append(checks, releases.PreflightCheck{
			ID:      "security_scan",
			Label:   "Security & Diff Scan",
			Status:  "fail",
			Message: fmt.Sprintf("%d kritische Sicherheits-/Diff-Befunde blockieren das Release", scanRep.CriticalCount),
			Details: fmt.Sprintf("%d kritisch, %d Warnungen, %d Hinweise", scanRep.CriticalCount, scanRep.WarningCount, scanRep.InfoCount),
		})
	} else if scanRep.WarningCount > 0 {
		checks = append(checks, releases.PreflightCheck{
			ID:      "security_scan",
			Label:   "Security & Diff Scan",
			Status:  "warn",
			Message: fmt.Sprintf("%d Warnung(en) im Sicherheits-/Diff-Scan", scanRep.WarningCount),
			Details: fmt.Sprintf("%d Warnungen, %d Hinweise", scanRep.WarningCount, scanRep.InfoCount),
		})
	} else {
		checks = append(checks, releases.PreflightCheck{
			ID:      "security_scan",
			Label:   "Security & Diff Scan",
			Status:  "pass",
			Message: "Keine Sicherheits- oder Diff-Befunde",
		})
	}

	// 4. ci_status & includedPRs (best-effort via Forge)
	includedPRs := []releases.IncludedPR{}
	client, detected, resolveErr := s.deps.Forge.ResolveClient(ctx, target.repoPath, instanceID, repoOverride)
	if resolveErr != nil || strings.TrimSpace(detected.FullPath) == "" {
		detail := ""
		if resolveErr != nil {
			detail = resolveErr.Error()
		}
		checks = append(checks, releases.PreflightCheck{
			ID:      "ci_status",
			Label:   "CI Pipeline Status",
			Status:  "warn",
			Message: "Kein Forge-Remote für CI-Status aufgelöst",
			Details: detail,
		})
	} else {
		pipelines, pErr := client.ListPipelines(ctx, detected.FullPath, 15)
		if pErr != nil {
			checks = append(checks, releases.PreflightCheck{
				ID:      "ci_status",
				Label:   "CI Pipeline Status",
				Status:  "warn",
				Message: "CI-Pipelines konnten nicht abgerufen werden",
				Details: pErr.Error(),
			})
		} else {
			var matchedPipeline *gitforge.CIPipeline
			normTarget := normalizeBranchRef(resolvedRef)
			for i := range pipelines {
				p := pipelines[i]
				if normTarget == "" || strings.EqualFold(normalizeBranchRef(p.Ref), normTarget) {
					pCopy := p
					matchedPipeline = &pCopy
					break
				}
			}
			if matchedPipeline == nil {
				checks = append(checks, releases.PreflightCheck{
					ID:      "ci_status",
					Label:   "CI Pipeline Status",
					Status:  "warn",
					Message: fmt.Sprintf("Keine CI-Pipeline für Branch %s gefunden", fallbackDash(normTarget)),
				})
			} else {
				stLower := strings.ToLower(strings.TrimSpace(matchedPipeline.Status))
				switch stLower {
				case "success", "passed":
					checks = append(checks, releases.PreflightCheck{
						ID:      "ci_status",
						Label:   "CI Pipeline Status",
						Status:  "pass",
						Message: fmt.Sprintf("Pipeline #%s (%s) erfolgreich", matchedPipeline.ID, fallbackDash(matchedPipeline.Name)),
						Details: matchedPipeline.URL,
					})
				case "failed", "failure":
					checks = append(checks, releases.PreflightCheck{
						ID:      "ci_status",
						Label:   "CI Pipeline Status",
						Status:  "fail",
						Message: fmt.Sprintf("Pipeline #%s (%s) fehlgeschlagen", matchedPipeline.ID, fallbackDash(matchedPipeline.Name)),
						Details: matchedPipeline.URL,
					})
				default:
					checks = append(checks, releases.PreflightCheck{
						ID:      "ci_status",
						Label:   "CI Pipeline Status",
						Status:  "warn",
						Message: fmt.Sprintf("Pipeline #%s Status: %s", matchedPipeline.ID, fallbackDash(matchedPipeline.Status)),
						Details: matchedPipeline.URL,
					})
				}
			}
		}

		// Best-effort merged/closed PRs (capped to 25)
		prs, prErr := client.ListPullRequests(ctx, detected.FullPath, "merged", 25)
		if prErr != nil || len(prs) == 0 {
			if closedPRs, cErr := client.ListPullRequests(ctx, detected.FullPath, "closed", 25); cErr == nil && len(closedPRs) > 0 {
				prs = closedPRs
			}
		}
		for i, pr := range prs {
			if i >= 25 {
				break
			}
			includedPRs = append(includedPRs, releases.IncludedPR{
				Number: pr.Number,
				Title:  pr.Title,
				Author: pr.Author,
				URL:    pr.URL,
				State:  pr.State,
			})
		}
	}

	// 5. changelog_commits: unreleased commits since last tag
	changelog, chErr := s.deps.Forge.BuildReleaseChangelog(ctx, target.repoPath, gitforge.ChangelogRequest{
		InstanceID: instanceID,
		RepoName:   target.targetName,
	})
	if chErr != nil {
		checks = append(checks, releases.PreflightCheck{
			ID:      "changelog_commits",
			Label:   "Unveröffentlichte Commits",
			Status:  "warn",
			Message: "Commits seit letztem Tag konnten nicht ermittelt werden",
			Details: chErr.Error(),
		})
	} else if len(changelog.Commits) > 0 {
		sinceLabel := "Initial-Commit"
		if strings.TrimSpace(changelog.LatestTag) != "" {
			sinceLabel = changelog.LatestTag
		}
		checks = append(checks, releases.PreflightCheck{
			ID:      "changelog_commits",
			Label:   "Unveröffentlichte Commits",
			Status:  "pass",
			Message: fmt.Sprintf("%d unveröffentlichte Commit(s) seit %s", len(changelog.Commits), sinceLabel),
		})
	} else {
		checks = append(checks, releases.PreflightCheck{
			ID:      "changelog_commits",
			Label:   "Unveröffentlichte Commits",
			Status:  "warn",
			Message: "Keine neuen Commits seit dem letzten Tag gefunden",
		})
	}

	// Collect completed / review tasks from s.deps.Tasks (best-effort)
	includedTasks := []releases.IncludedTask{}
	if s.deps.Tasks != nil {
		for _, t := range s.deps.Tasks.List(target.ws.ID) {
			if t.Status != tasks.StatusDone && t.Status != tasks.StatusReview {
				continue
			}
			if target.layer != nil && strings.TrimSpace(t.TargetLayer) != "" && t.TargetLayer != target.layer.ID {
				continue
			}
			includedTasks = append(includedTasks, releases.IncludedTask{
				ID:       t.ID,
				Title:    t.Title,
				Status:   string(t.Status),
				Priority: string(t.Priority),
				Branch:   t.Branch,
			})
			if len(includedTasks) >= 25 {
				break
			}
		}
	}

	resolvedTag := firstNonEmptyTrimmed(tag, changelog.NextTag)
	report := releases.ReleasePreflightReport{
		WorkspaceID:   target.ws.ID,
		WorkspaceName: target.ws.Name,
		LayerID:       target.layerID,
		Tag:           resolvedTag,
		TargetRef:     resolvedRef,
		Checks:        checks,
		IncludedPRs:   includedPRs,
		IncludedTasks: includedTasks,
		EvaluatedAt:   time.Now().UTC(),
	}
	releases.EvaluatePreflight(&report)
	return report, changelog
}

func (s *Server) handleWorkspaceForgeReleasePreflight(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		TargetRef  string `json:"targetRef"`
		Tag        string `json:"tag"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	instanceID := firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId"))
	repoOverride := firstNonEmptyTrimmed(body.Repo, r.URL.Query().Get("repo"))

	report, _ := s.buildReleasePreflight(r.Context(), target, instanceID, repoOverride, strings.TrimSpace(body.TargetRef), strings.TrimSpace(body.Tag))
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleWorkspaceForgeReleaseAIPlan(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner service not available")
		return
	}
	var body struct {
		LayerID      string `json:"layerId"`
		InstanceID   string `json:"instanceId"`
		Repo         string `json:"repo"`
		TargetTag    string `json:"targetTag"`
		TargetRef    string `json:"targetRef"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		Effort       string `json:"effort"`
		Instructions string `json:"instructions"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceRepoTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	instanceID := firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId"))
	repoOverride := firstNonEmptyTrimmed(body.Repo, r.URL.Query().Get("repo"))

	preflightReport, changelog := s.buildReleasePreflight(r.Context(), target, instanceID, repoOverride, strings.TrimSpace(body.TargetRef), strings.TrimSpace(body.TargetTag))
	suggestedTag := firstNonEmptyTrimmed(body.TargetTag, changelog.NextTag, "v0.1.0")
	if preflightReport.Tag == "" {
		preflightReport.Tag = suggestedTag
	}

	prompt := releases.BuildAIReleasePlanPrompt(preflightReport, changelog.LatestTag, suggestedTag, changelog.Markdown, strings.TrimSpace(body.Instructions))

	scopedWS := target.ws
	scopedWS.Path = target.repoPath

	prov := strings.TrimSpace(body.Provider)
	if prov == "" && target.layer != nil && strings.TrimSpace(target.layer.Provider) != "" {
		prov = strings.TrimSpace(target.layer.Provider)
	}
	if prov == "" {
		prov = strings.TrimSpace(target.ws.DefaultProvider)
	}
	if prov == "" && s.deps.Store != nil {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}

	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       strings.TrimSpace(body.Model),
		Effort:      strings.TrimSpace(body.Effort),
		Mode:        "release_plan",
		Prompt:      prompt,
		AgentName:   "master->release-planner",
		LayerID:     layerID,
		TaskSummary: fmt.Sprintf("AI Release Plan %s (%s)", suggestedTag, target.targetName),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"jobId":        job.ID,
		"status":       "queued",
		"preflight":    preflightReport,
		"suggestedTag": suggestedTag,
	})
}

type multiRepoReleaseLayerPlan struct {
	LayerID      string   `json:"layerId"`
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	CurrentTag   string   `json:"currentTag"`
	SuggestedTag string   `json:"suggestedTag"`
	BumpType     string   `json:"bumpType"`
	CommitsCount int      `json:"commitsCount"`
	DirtyFiles   int      `json:"dirtyFiles"`
	Ready        bool     `json:"ready"`
	Score        int      `json:"score"`
	Blockers     []string `json:"blockers"`
	Warnings     []string `json:"warnings"`
}

func isReleaseOrchestratorLayer(l config.LayerConfig) bool {
	switch strings.ToLower(strings.TrimSpace(l.Role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	}
	return strings.EqualFold(strings.TrimSpace(l.Access), config.AccessReadOnly)
}

func multiReleaseLayerRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "ui-lib", "uilib", "shared", "contracts", "sdk":
		return 0
	case "backend", "api", "server":
		return 1
	case "daemon", "worker", "service", "agent":
		return 2
	case "frontend", "web", "app", "ui", "client":
		return 3
	default:
		return 4
	}
}

func inferChangelogBumpType(ch gitforge.ChangelogResult) string {
	switch {
	case ch.BreakingCount > 0:
		return "major"
	case ch.FeatureCount > 0:
		return "minor"
	case len(ch.Commits) > 0:
		return "patch"
	default:
		return "none"
	}
}

func (s *Server) handleWorkspaceForgeMultiReleasePlan(w http.ResponseWriter, r *http.Request) {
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

	var body struct {
		InstanceID string `json:"instanceId"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	instanceID := firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId"))

	type targetItem struct {
		target *workspaceRepoTarget
		name   string
		role   string
		rank   int
		index  int
	}

	items := make([]targetItem, 0, max(1, len(ws.Layers)))
	for i, l := range ws.Layers {
		if isReleaseOrchestratorLayer(l) {
			continue
		}
		lCopy := l
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = l.ID
		}
		role := strings.TrimSpace(l.Role)
		if role == "" {
			role = "other"
		}
		items = append(items, targetItem{
			target: &workspaceRepoTarget{
				ws:         ws,
				layer:      &lCopy,
				layerID:    l.ID,
				targetName: name,
				repoPath:   resolveWorkspaceLayerPath(ws.Path, l.Path),
			},
			name:  name,
			role:  role,
			rank:  multiReleaseLayerRank(role),
			index: i,
		})
	}

	if len(items) == 0 {
		items = append(items, targetItem{
			target: &workspaceRepoTarget{
				ws:         ws,
				layer:      nil,
				layerID:    "root",
				targetName: ws.Name,
				repoPath:   ws.Path,
			},
			name:  ws.Name,
			role:  "root",
			rank:  0,
			index: 0,
		})
	} else {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].rank != items[j].rank {
				return items[i].rank < items[j].rank
			}
			return items[i].index < items[j].index
		})
	}

	layerPlans := make([]multiRepoReleaseLayerPlan, 0, len(items))
	allReady := true
	for _, item := range items {
		report, changelog := s.buildReleasePreflight(r.Context(), item.target, instanceID, "", "", "")
		st := gitops.Status(r.Context(), item.target.repoPath)
		dirtyFiles := len(st.ChangedFiles)

		blockers := report.Blockers
		if blockers == nil {
			blockers = []string{}
		}
		warnings := report.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		suggestedTag := firstNonEmptyTrimmed(changelog.NextTag, changelog.BumpOptions.Recommended, "v0.1.0")
		if !report.Ready {
			allReady = false
		}

		layerPlans = append(layerPlans, multiRepoReleaseLayerPlan{
			LayerID:      item.target.layerID,
			Name:         item.name,
			Role:         item.role,
			CurrentTag:   strings.TrimSpace(changelog.LatestTag),
			SuggestedTag: suggestedTag,
			BumpType:     inferChangelogBumpType(changelog),
			CommitsCount: len(changelog.Commits),
			DirtyFiles:   dirtyFiles,
			Ready:        report.Ready,
			Score:        report.Score,
			Blockers:     blockers,
			Warnings:     warnings,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"workspaceId": ws.ID,
		"layers":      layerPlans,
		"allReady":    allReady,
	})
}
