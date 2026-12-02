package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
)

func initTestGitIdentity(t *testing.T, dir string) {
	t.Helper()
	runGitCmd(t, dir, "config", "user.name", "Zenit Ops Test")
	runGitCmd(t, dir, "config", "user.email", "test@zenit-ops.local")
	runGitCmd(t, dir, "config", "commit.gpgsign", "false")
	runGitCmd(t, dir, "config", "tag.gpgsign", "false")
}

func runGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\noutput: %s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestWorkspaceForgeSyncAndReleasePipeline(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const gitlabToken = "glpat-sync-release-secret-778899"

	var (
		mu                sync.Mutex
		failListReleases  bool
		failCreateRelease bool
		createdReleases   []map[string]any
	)

	var gitlabMock *httptest.Server
	gitlabMock = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != gitlabToken {
			http.Error(w, `{"message":"401 Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(path, "/repository/branches"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"name":      "main",
					"protected": true,
					"default":   true,
					"commit":    map[string]any{"id": "1111aaaa"},
				},
				{
					"name":      "release/v0.2",
					"protected": false,
					"default":   false,
					"commit":    map[string]any{"id": "2222bbbb"},
				},
			})

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/releases"):
			mu.Lock()
			shouldFail := failListReleases
			mu.Unlock()
			if shouldFail {
				http.Error(w, `{"message":"gitlab upstream unavailable"}`, http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":    "v0.2.0",
					"name":        "Release v0.2.0",
					"description": "Previous stable release",
					"released_at": "2026-01-15T10:00:00Z",
					"_links": map[string]any{
						"self": gitlabMock.URL + "/acme/platform/demo/-/releases/v0.2.0",
					},
				},
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/releases"):
			mu.Lock()
			shouldFail := failCreateRelease
			mu.Unlock()
			if shouldFail {
				http.Error(w, `{"message":"release creation rejected"}`, http.StatusInternalServerError)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			createdReleases = append(createdReleases, body)
			mu.Unlock()

			tagName, _ := body["tag_name"].(string)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":    tagName,
				"name":        body["name"],
				"description": body["description"],
				"released_at": "2026-02-01T12:00:00Z",
				"_links": map[string]any{
					"self": gitlabMock.URL + "/acme/platform/demo/-/releases/" + tagName,
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer gitlabMock.Close()

	// Register self-hosted GitLab instance in Forge store
	glAdd := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Acme Self-Hosted GitLab",
		"provider": "gitlab",
		"baseUrl":  gitlabMock.URL,
		"token":    gitlabToken,
	}, http.StatusCreated))
	instID := glAdd.Instance.ID

	// Set up bare remote repo + primary working repo + peer clone
	bareDir := t.TempDir()
	runGitCmd(t, bareDir, "init", "--bare", "-b", "main")

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init", "-b", "main")
	initTestGitIdentity(t, repoDir)
	runGitCmd(t, repoDir, "remote", "add", "origin", bareDir)

	writeTestFile(t, repoDir, "README.md", "# Demo Service\n")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "feat: initial service scaffold")
	runGitCmd(t, repoDir, "tag", "-a", "v0.1.0", "-m", "Initial release v0.1.0")
	runGitCmd(t, repoDir, "push", "-u", "origin", "main")
	runGitCmd(t, repoDir, "push", "origin", "v0.1.0")

	// Peer clone pushes a new commit to bare remote so repoDir is 1 commit behind
	peerDir := filepath.Join(t.TempDir(), "peer")
	runGitCmd(t, filepath.Dir(peerDir), "clone", bareDir, peerDir)
	initTestGitIdentity(t, peerDir)
	writeTestFile(t, peerDir, "peer.txt", "from peer\n")
	runGitCmd(t, peerDir, "add", "peer.txt")
	runGitCmd(t, peerDir, "commit", "-m", "fix: peer hotfix")
	runGitCmd(t, peerDir, "push", "origin", "main")

	ws, err := env.store.AddWorkspace("DemoService", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. GET /api/workspaces/{id}/forge/sync/status
	status1 := decodeJSON[gitforge.GitSyncStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status", nil, http.StatusOK,
	))
	if !status1.IsGitRepo || status1.Branch != "main" || !status1.Clean || status1.DirtyCount != 0 {
		t.Fatalf("unexpected initial sync status: %+v", status1)
	}
	if status1.LatestTag != "v0.1.0" {
		t.Fatalf("expected latestTag=v0.1.0, got %q", status1.LatestTag)
	}
	if !slices.Contains(status1.LocalBranches, "main") {
		t.Fatalf("expected localBranches to contain main, got %+v", status1.LocalBranches)
	}

	// 2. POST /api/workspaces/{id}/forge/sync/fetch (empty body -> defaults tags: true)
	fetchRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/sync/fetch", nil, http.StatusOK,
	))
	if !fetchRes.OK || fetchRes.Operation != "fetch" {
		t.Fatalf("unexpected fetch result: %+v", fetchRes)
	}

	statusAfterFetch := decodeJSON[gitforge.GitSyncStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status", nil, http.StatusOK,
	))
	if statusAfterFetch.Behind != 1 {
		t.Fatalf("expected behind=1 after fetch, got %d (status=%+v)", statusAfterFetch.Behind, statusAfterFetch)
	}

	// 3. POST /api/workspaces/{id}/forge/sync/pull
	pullRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/sync/pull", map[string]any{
			"remote": "origin",
			"branch": "main",
		}, http.StatusOK,
	))
	if !pullRes.OK || pullRes.Operation != "pull" {
		t.Fatalf("unexpected pull result: %+v", pullRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "peer.txt")); err != nil {
		t.Fatalf("expected peer.txt to exist after pull: %v", err)
	}

	statusAfterPull := decodeJSON[gitforge.GitSyncStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status", nil, http.StatusOK,
	))
	if statusAfterPull.Behind != 0 {
		t.Fatalf("expected behind=0 after pull, got %d", statusAfterPull.Behind)
	}

	// 4. POST /api/workspaces/{id}/forge/sync/push (stage+commit dirty file + pushTags)
	writeTestFile(t, repoDir, "telemetry.txt", "metrics enabled\n")
	runGitCmd(t, repoDir, "tag", "v0.1.1-local")

	statusDirty := decodeJSON[gitforge.GitSyncStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status", nil, http.StatusOK,
	))
	if statusDirty.Clean || statusDirty.DirtyCount < 1 {
		t.Fatalf("expected dirty repo before commit+push, got %+v", statusDirty)
	}

	pushRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/sync/push", map[string]any{
			"remote":        "origin",
			"branch":        "main",
			"commitMessage": "feat(telemetry): add exporter",
			"pushTags":      true,
		}, http.StatusOK,
	))
	if !pushRes.OK || pushRes.Operation != "push" {
		t.Fatalf("unexpected push result: %+v", pushRes)
	}
	if got := runGitOutput(t, bareDir, "log", "-n", "1", "--pretty=%s", "main"); got != "feat(telemetry): add exporter" {
		t.Fatalf("expected bare repo HEAD commit message 'feat(telemetry): add exporter', got %q", got)
	}
	if got := runGitOutput(t, bareDir, "tag", "-l", "v0.1.1-local"); got != "v0.1.1-local" {
		t.Fatalf("expected pushed tag v0.1.1-local in bare repo, got %q", got)
	}

	// 5 & 6. POST /api/workspaces/{id}/forge/branches/switch + GET /api/workspaces/{id}/forge/branches
	createBranchRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/branches/switch", map[string]any{
			"branch": "feat/sync-panel",
			"create": true,
		}, http.StatusOK,
	))
	if !createBranchRes.OK || createBranchRes.Branch != "feat/sync-panel" {
		t.Fatalf("unexpected branch create/switch result: %+v", createBranchRes)
	}

	branchesResp := decodeJSON[struct {
		LocalBranches  []string              `json:"localBranches"`
		RemoteBranches []gitforge.BranchInfo `json:"remoteBranches"`
		CurrentBranch  string                `json:"currentBranch"`
	}](t, env.doJSON(
		t,
		http.MethodGet,
		"/api/workspaces/"+ws.ID+"/forge/branches?instanceId="+instID+"&repo=acme/platform/demo&limit=20",
		nil,
		http.StatusOK,
	))
	if branchesResp.CurrentBranch != "feat/sync-panel" {
		t.Fatalf("expected currentBranch=feat/sync-panel, got %q", branchesResp.CurrentBranch)
	}
	if !slices.Contains(branchesResp.LocalBranches, "main") || !slices.Contains(branchesResp.LocalBranches, "feat/sync-panel") {
		t.Fatalf("unexpected localBranches: %+v", branchesResp.LocalBranches)
	}
	if len(branchesResp.RemoteBranches) != 2 || branchesResp.RemoteBranches[0].Name != "main" {
		t.Fatalf("unexpected remoteBranches: %+v", branchesResp.RemoteBranches)
	}

	// Switch back to main
	switchMainRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/branches/switch", map[string]any{
			"branch": "main",
			"create": false,
		}, http.StatusOK,
	))
	if !switchMainRes.OK || switchMainRes.Branch != "main" {
		t.Fatalf("expected switch back to main, got %+v", switchMainRes)
	}

	// Switching to a missing branch without create=true must return 400 with GitSyncResult
	badSwitchRes := decodeJSON[gitforge.GitSyncResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/branches/switch", map[string]any{
			"branch": "nonexistent-branch",
			"create": false,
		}, http.StatusBadRequest,
	))
	if badSwitchRes.OK || badSwitchRes.Error == "" {
		t.Fatalf("expected failed GitSyncResult for missing branch, got %+v", badSwitchRes)
	}

	// 7. POST /api/workspaces/{id}/forge/tags (annotated tag + push)
	tagRes := decodeJSON[gitforge.TagResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/tags", map[string]any{
			"tagName":   "v0.2.0",
			"message":   "Release v0.2.0",
			"annotated": true,
			"push":      true,
		}, http.StatusCreated,
	))
	if !tagRes.OK || tagRes.TagName != "v0.2.0" || !tagRes.Annotated || !tagRes.Pushed {
		t.Fatalf("unexpected tag result: %+v", tagRes)
	}
	if got := runGitOutput(t, bareDir, "tag", "-l", "v0.2.0"); got != "v0.2.0" {
		t.Fatalf("expected v0.2.0 tag pushed to bare repo, got %q", got)
	}

	// Creating the same tag again must return 400 with TagResult
	dupTagRes := decodeJSON[gitforge.TagResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/tags", map[string]any{
			"tagName": "v0.2.0",
		}, http.StatusBadRequest,
	))
	if dupTagRes.OK || dupTagRes.Error == "" {
		t.Fatalf("expected failed TagResult for duplicate tag, got %+v", dupTagRes)
	}

	// Add commits since v0.2.0 for changelog & unified release plan
	writeTestFile(t, repoDir, "sync.go", "package demo\n")
	runGitCmd(t, repoDir, "add", "sync.go")
	runGitCmd(t, repoDir, "commit", "-m", "feat(sync): add unified sync api")

	writeTestFile(t, repoDir, "fix.go", "package demo\n")
	runGitCmd(t, repoDir, "add", "fix.go")
	runGitCmd(t, repoDir, "commit", "-m", "fix(sync): default fetch tags")
	runGitCmd(t, repoDir, "push", "origin", "main")

	// 8. POST /api/workspaces/{id}/forge/releases/changelog
	clRes := decodeJSON[gitforge.ChangelogResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/changelog", map[string]any{
			"bump": "minor",
		}, http.StatusOK,
	))
	if clRes.LatestTag != "v0.2.0" || clRes.NextTag != "v0.3.0" {
		t.Fatalf("expected latestTag=v0.2.0 nextTag=v0.3.0, got latest=%q next=%q", clRes.LatestTag, clRes.NextTag)
	}
	if len(clRes.Commits) < 2 || clRes.FeatureCount < 1 || clRes.FixCount < 1 {
		t.Fatalf("expected >=2 commits with feat & fix counts, got commits=%d feat=%d fix=%d", len(clRes.Commits), clRes.FeatureCount, clRes.FixCount)
	}
	if !strings.Contains(clRes.Markdown, "v0.3.0") || !strings.Contains(clRes.Markdown, "add unified sync api") {
		t.Fatalf("unexpected changelog markdown:\n%s", clRes.Markdown)
	}

	// 9. GET /api/workspaces/{id}/forge/releases/plan
	planResp := decodeJSON[struct {
		WorkspaceID         string                   `json:"workspaceId"`
		WorkspaceName       string                   `json:"workspaceName"`
		LayerID             string                   `json:"layerId"`
		RepoPath            string                   `json:"repoPath"`
		Branch              string                   `json:"branch"`
		DirtyCount          int                      `json:"dirtyCount"`
		Changelog           gitforge.ChangelogResult `json:"changelog"`
		Checklist           []releases.ChecklistItem `json:"checklist"`
		RemoteReleases      []gitforge.Release       `json:"remoteReleases"`
		RemoteReleasesError string                   `json:"remoteReleasesError"`
	}](t, env.doJSON(
		t,
		http.MethodGet,
		"/api/workspaces/"+ws.ID+"/forge/releases/plan?instanceId="+instID+"&repo=acme/platform/demo&bump=minor",
		nil,
		http.StatusOK,
	))
	if planResp.WorkspaceID != ws.ID || planResp.WorkspaceName != ws.Name || planResp.LayerID != "root" {
		t.Fatalf("unexpected unified release plan metadata: %+v", planResp)
	}
	if planResp.Branch != "main" || planResp.DirtyCount != 0 {
		t.Fatalf("expected branch=main dirtyCount=0, got branch=%q dirty=%d", planResp.Branch, planResp.DirtyCount)
	}
	if planResp.Changelog.NextTag != "v0.3.0" {
		t.Fatalf("expected changelog.nextTag=v0.3.0, got %q", planResp.Changelog.NextTag)
	}
	if len(planResp.Checklist) == 0 {
		t.Fatalf("expected persistent checklist items in unified release plan")
	}
	if len(planResp.RemoteReleases) != 1 || planResp.RemoteReleases[0].TagName != "v0.2.0" || planResp.RemoteReleasesError != "" {
		t.Fatalf("unexpected remote releases: %+v err=%q", planResp.RemoteReleases, planResp.RemoteReleasesError)
	}

	// Verify graceful degradation when remote release listing fails (endpoint must still return 200)
	mu.Lock()
	failListReleases = true
	mu.Unlock()

	degradedPlan := decodeJSON[struct {
		Changelog           gitforge.ChangelogResult `json:"changelog"`
		RemoteReleases      []gitforge.Release       `json:"remoteReleases"`
		RemoteReleasesError string                   `json:"remoteReleasesError"`
	}](t, env.doJSON(
		t,
		http.MethodGet,
		"/api/workspaces/"+ws.ID+"/forge/releases/plan?instanceId="+instID+"&repo=acme/platform/demo&bump=minor",
		nil,
		http.StatusOK,
	))
	if len(degradedPlan.RemoteReleases) != 0 || degradedPlan.RemoteReleasesError == "" {
		t.Fatalf("expected empty remoteReleases and populated remoteReleasesError, got %+v", degradedPlan)
	}
	if degradedPlan.Changelog.NextTag != "v0.3.0" {
		t.Fatalf("expected changelog still populated during remote release failure, got %+v", degradedPlan.Changelog)
	}

	mu.Lock()
	failListReleases = false
	mu.Unlock()

	// 10. POST /api/workspaces/{id}/forge/releases/publish (1-click end-to-end release)
	pubRes := decodeJSON[gitforge.PublishReleaseResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/publish", map[string]any{
			"instanceId":          instID,
			"repo":                "acme/platform/demo",
			"tagName":             "v0.3.0",
			"name":                "Release v0.3.0",
			"body":                clRes.Markdown,
			"writeChangelogFile":  true,
			"commitChangelog":     true,
			"commitMessage":       "chore(release): v0.3.0",
			"pushBranch":          true,
			"createTag":           true,
			"tagMessage":          "Release v0.3.0",
			"pushTag":             true,
			"publishForgeRelease": true,
		}, http.StatusCreated,
	))
	if !pubRes.OK || pubRes.TagName != "v0.3.0" {
		t.Fatalf("unexpected publish release result: %+v", pubRes)
	}
	if !pubRes.ChangelogWritten || !pubRes.PushedBranch || !pubRes.CreatedTag || !pubRes.PushedTag {
		t.Fatalf("expected changelog/pushBranch/createTag/pushTag all true, got %+v", pubRes)
	}
	if pubRes.Release == nil || pubRes.Release.TagName != "v0.3.0" {
		t.Fatalf("expected created forge release v0.3.0, got %+v", pubRes.Release)
	}
	if len(pubRes.Steps) == 0 {
		t.Fatalf("expected non-empty publish release steps")
	}

	if _, err := os.Stat(filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
		t.Fatalf("expected CHANGELOG.md to be written in repoDir: %v", err)
	}
	if got := runGitOutput(t, bareDir, "tag", "-l", "v0.3.0"); got != "v0.3.0" {
		t.Fatalf("expected v0.3.0 tag pushed to bare repo, got %q", got)
	}

	mu.Lock()
	gotCreatedCount := len(createdReleases)
	mu.Unlock()
	if gotCreatedCount != 1 {
		t.Fatalf("expected 1 mock GitLab release created, got %d", gotCreatedCount)
	}

	// Verify partial failure on PublishRelease returns 400 with full PublishReleaseResult including steps
	mu.Lock()
	failCreateRelease = true
	mu.Unlock()

	writeTestFile(t, repoDir, "patch.go", "package demo\n")
	runGitCmd(t, repoDir, "add", "patch.go")
	runGitCmd(t, repoDir, "commit", "-m", "fix: small patch")

	failedPub := decodeJSON[gitforge.PublishReleaseResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/publish", map[string]any{
			"instanceId":          instID,
			"repo":                "acme/platform/demo",
			"tagName":             "v0.3.1",
			"name":                "Release v0.3.1",
			"body":                "Patch release",
			"pushBranch":          true,
			"createTag":           true,
			"pushTag":             true,
			"publishForgeRelease": true,
		}, http.StatusBadRequest,
	))
	if failedPub.OK || failedPub.TagName != "v0.3.1" || failedPub.Error == "" {
		t.Fatalf("expected failed PublishReleaseResult with error, got %+v", failedPub)
	}
	if len(failedPub.Steps) == 0 {
		t.Fatalf("expected partial steps in failed PublishReleaseResult, got %+v", failedPub)
	}
	hasFailedStep := false
	for _, st := range failedPub.Steps {
		if st.Status == "failed" {
			hasFailedStep = true
			break
		}
	}
	if !hasFailedStep {
		t.Fatalf("expected at least one failed step in PublishReleaseResult, got %+v", failedPub.Steps)
	}
}

func TestWorkspaceForgeSyncGuardsAndLayerScoping(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")

	// When Forge service is nil, sync & release endpoints must return 503
	env.srv.deps.Forge = nil
	env.doJSON(t, http.MethodGet, "/api/workspaces/any/forge/sync/status", nil, http.StatusServiceUnavailable)
	env.doJSON(t, http.MethodPost, "/api/workspaces/any/forge/sync/fetch", nil, http.StatusServiceUnavailable)
	env.doJSON(t, http.MethodPost, "/api/workspaces/any/forge/releases/publish", map[string]any{"tagName": "v1.0.0"}, http.StatusServiceUnavailable)

	attachTestForgeService(t, env)

	// Unknown workspace returns 404
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/forge/sync/status", nil, http.StatusNotFound)

	// Set up workspace with a dedicated layer git repository
	rootDir := t.TempDir()
	apiDir := filepath.Join(rootDir, "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatalf("mkdir apiDir: %v", err)
	}
	runGitCmd(t, apiDir, "init", "-b", "develop")
	initTestGitIdentity(t, apiDir)
	writeTestFile(t, apiDir, "main.go", "package main\n")
	runGitCmd(t, apiDir, "add", ".")
	runGitCmd(t, apiDir, "commit", "-m", "feat: api layer init")

	ws, err := env.store.AddWorkspace("MultiLayerApp", rootDir, "Platform", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{
			ID:   "api",
			Name: "API Service",
			Role: "backend",
			Path: "api",
		},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Unknown layer returns 404
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status?layerId=unknown", nil, http.StatusNotFound)

	// Layer-scoped sync status resolves to apiDir on branch "develop"
	layerStatus := decodeJSON[gitforge.GitSyncStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/sync/status?layerId=api", nil, http.StatusOK,
	))
	if !layerStatus.IsGitRepo || layerStatus.Branch != "develop" {
		t.Fatalf("expected layer sync status on branch develop, got %+v", layerStatus)
	}

	// Layer-scoped unified release plan reports layerId="api" and repoPath=apiDir
	layerPlan := decodeJSON[struct {
		LayerID  string `json:"layerId"`
		RepoPath string `json:"repoPath"`
		Branch   string `json:"branch"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/releases/plan?layerId=api", nil, http.StatusOK,
	))
	if layerPlan.LayerID != "api" || layerPlan.RepoPath != apiDir || layerPlan.Branch != "develop" {
		t.Fatalf("unexpected layer release plan: %+v", layerPlan)
	}

	// Validation errors return 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/branches/switch", map[string]any{}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/tags", map[string]any{}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/publish", map[string]any{}, http.StatusBadRequest)
}
