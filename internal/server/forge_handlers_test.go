package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func attachTestForgeService(t *testing.T, env *integrationEnv) *gitforge.Service {
	t.Helper()
	svc, err := gitforge.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	env.srv.deps.Forge = svc
	return svc
}

func TestForgeInstanceCRUDMaskingAndConnectionTest(t *testing.T) {
	env := newIntegrationEnv(t, "secret-token")

	// Guard: when s.deps.Forge is nil, endpoints must return 503 Service Unavailable.
	env.srv.deps.Forge = nil
	env.doJSON(t, http.MethodGet, "/api/forges", nil, http.StatusServiceUnavailable)

	attachTestForgeService(t, env)

	const (
		gitlabToken = "glpat-custom-secret-998877"
		gheToken    = "ghp_enterprise_secret_123456"
	)

	gitlabMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != gitlabToken {
			http.Error(w, `{"message":"401 Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       7,
				"username": "gitlab-bot",
				"name":     "GitLab Bot",
			})
		case "/api/v4/version":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "17.4.0-ee",
			})
		case "/api/v4/projects":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":                  42,
					"name":                "backend",
					"path_with_namespace": "acme/platform/backend",
					"description":         "Core backend service",
					"visibility":          "private",
					"default_branch":      "main",
					"web_url":             "https://git.acme.local/acme/platform/backend",
					"http_url_to_repo":    "https://git.acme.local/acme/platform/backend.git",
					"ssh_url_to_repo":     "git@git.acme.local:acme/platform/backend.git",
					"star_count":          12,
					"open_issues_count":   3,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer gitlabMock.Close()

	gheMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+gheToken {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/user":
			w.Header().Set("X-GitHub-Enterprise-Version", "3.14.1")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"login": "ghe-admin",
				"name":  "GHE Admin",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer gheMock.Close()

	// 1. Add self-hosted GitLab instance
	glAddRaw := env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":      "Acme Self-Hosted GitLab",
		"provider":  "gitlab",
		"baseUrl":   gitlabMock.URL,
		"token":     gitlabToken,
		"isDefault": true,
	}, http.StatusCreated)
	glAdd := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, glAddRaw)
	if glAdd.Instance.ID == "" {
		t.Fatalf("expected non-empty GitLab instance ID")
	}
	if glAdd.Instance.Token != "" {
		t.Fatalf("expected raw token to be stripped on add, got %q", glAdd.Instance.Token)
	}
	if !glAdd.Instance.HasToken || glAdd.Instance.TokenHint == "" {
		t.Fatalf("expected hasToken=true and non-empty tokenHint, got %+v", glAdd.Instance)
	}
	if strings.Contains(string(glAddRaw), gitlabToken) {
		t.Fatalf("raw GitLab token leaked in POST /api/forges response")
	}

	// 2. Add GitHub Enterprise instance
	gheAddRaw := env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Acme GitHub Enterprise",
		"provider": "github",
		"baseUrl":  gheMock.URL,
		"token":    gheToken,
	}, http.StatusCreated)
	gheAdd := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, gheAddRaw)
	if gheAdd.Instance.ID == "" || gheAdd.Instance.Token != "" || !gheAdd.Instance.HasToken {
		t.Fatalf("unexpected GitHub Enterprise instance response: %+v", gheAdd.Instance)
	}
	if strings.Contains(string(gheAddRaw), gheToken) {
		t.Fatalf("raw GHE token leaked in POST /api/forges response")
	}

	// 3. GET /api/forges verifies both instances exist and raw tokens are never leaked
	listRaw := env.doJSON(t, http.MethodGet, "/api/forges", nil, http.StatusOK)
	if strings.Contains(string(listRaw), gitlabToken) || strings.Contains(string(listRaw), gheToken) {
		t.Fatalf("raw secret token leaked in GET /api/forges: %s", string(listRaw))
	}
	listResp := decodeJSON[struct {
		Instances []gitforge.InstanceConfig `json:"instances"`
	}](t, listRaw)
	if len(listResp.Instances) != 2 {
		t.Fatalf("expected 2 instances, got %d", len(listResp.Instances))
	}
	for _, inst := range listResp.Instances {
		if inst.Token != "" {
			t.Fatalf("expected masked token for %s, got non-empty token", inst.ID)
		}
		if !inst.HasToken || inst.TokenHint == "" {
			t.Fatalf("expected hasToken=true and tokenHint for %s", inst.ID)
		}
	}

	// 4. PUT /api/forges/{forgeId} updates metadata while preserving existing token
	updRaw := env.doJSON(t, http.MethodPut, "/api/forges/"+glAdd.Instance.ID, map[string]any{
		"name":             "Acme GitLab Production",
		"defaultNamespace": "acme/platform",
		"isDefault":        true,
	}, http.StatusOK)
	updResp := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, updRaw)
	if updResp.Instance.Name != "Acme GitLab Production" || !updResp.Instance.HasToken || updResp.Instance.Token != "" {
		t.Fatalf("unexpected update result: %+v", updResp.Instance)
	}

	// 5. POST /api/forges/{forgeId}/test against both mock servers
	glTestRaw := env.doJSON(t, http.MethodPost, "/api/forges/"+glAdd.Instance.ID+"/test", nil, http.StatusOK)
	glTest := decodeJSON[gitforge.ConnectionTestResult](t, glTestRaw)
	if !glTest.OK || glTest.Username != "gitlab-bot" || glTest.Version != "17.4.0-ee" || glTest.Provider != gitforge.ProviderGitLab {
		t.Fatalf("unexpected GitLab test result: %+v", glTest)
	}

	gheTestRaw := env.doJSON(t, http.MethodPost, "/api/forges/"+gheAdd.Instance.ID+"/test", nil, http.StatusOK)
	gheTest := decodeJSON[gitforge.ConnectionTestResult](t, gheTestRaw)
	if !gheTest.OK || gheTest.Username != "ghe-admin" || gheTest.Version != "3.14.1" || gheTest.Provider != gitforge.ProviderGitHub {
		t.Fatalf("unexpected GHE test result: %+v", gheTest)
	}

	// 6. GET /api/forges/{forgeId}/repos
	reposRaw := env.doJSON(t, http.MethodGet, "/api/forges/"+glAdd.Instance.ID+"/repos?q=backend&limit=10", nil, http.StatusOK)
	reposResp := decodeJSON[struct {
		Repos []gitforge.RemoteRepo `json:"repos"`
	}](t, reposRaw)
	if len(reposResp.Repos) != 1 || reposResp.Repos[0].FullPath != "acme/platform/backend" {
		t.Fatalf("unexpected forge repos response: %+v", reposResp.Repos)
	}

	// 7. DELETE /api/forges/{forgeId}
	delRaw := env.doJSON(t, http.MethodDelete, "/api/forges/"+gheAdd.Instance.ID, nil, http.StatusOK)
	delResp := decodeJSON[struct {
		Deleted bool `json:"deleted"`
	}](t, delRaw)
	if !delResp.Deleted {
		t.Fatalf("expected deleted=true")
	}

	// Deleting again returns 404
	env.doJSON(t, http.MethodDelete, "/api/forges/"+gheAdd.Instance.ID, nil, http.StatusNotFound)

	listAfter := decodeJSON[struct {
		Instances []gitforge.InstanceConfig `json:"instances"`
	}](t, env.doJSON(t, http.MethodGet, "/api/forges", nil, http.StatusOK))
	if len(listAfter.Instances) != 1 || listAfter.Instances[0].ID != glAdd.Instance.ID {
		t.Fatalf("expected only GitLab instance remaining, got %+v", listAfter.Instances)
	}
}

func TestWorkspaceForgeIssuesPRsPipelinesAndDebug(t *testing.T) {
	env := newIntegrationEnv(t, "secret-token")
	env.srv.deps.Registry.Register(&stubServerProvider{})
	attachTestForgeService(t, env)

	const (
		gitlabToken = "glpat-workspace-secret-445566"
		traceLog    = "Running go test ./...\nFAIL\tgithub.com/acme/backend/pkg/api\t0.123s\npanic: nil pointer dereference\n"
	)

	var (
		mu              sync.Mutex
		issueComments   []string
		prComments      []string
		mergedPRs       []string
		retriedPipeline string
	)

	gitlabMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != gitlabToken {
			http.Error(w, `{"message":"401 Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(path, "/issues"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"iid":         12,
					"title":       "Fix webhook retry backoff",
					"description": "Backoff should cap at 30s",
					"state":       "opened",
					"author":      map[string]any{"username": "alice"},
					"labels":      []string{"bug", "backend"},
					"web_url":     "https://git.acme.local/acme/platform/backend/-/issues/12",
				},
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/issues"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":         13,
				"title":       body["title"],
				"description": body["description"],
				"state":       "opened",
				"author":      map[string]any{"username": "gitlab-bot"},
				"labels":      []string{"enhancement"},
				"web_url":     "https://git.acme.local/acme/platform/backend/-/issues/13",
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/issues/12/notes"):
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			issueComments = append(issueComments, body.Body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/merge_requests"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"iid":           5,
					"title":         "feat: add healthz endpoint",
					"description":   "Adds /healthz probe",
					"state":         "opened",
					"draft":         false,
					"author":        map[string]any{"username": "bob"},
					"source_branch": "feat/healthz",
					"target_branch": "main",
					"web_url":       "https://git.acme.local/acme/platform/backend/-/merge_requests/5",
					"merge_status":  "can_be_merged",
					"labels":        []string{"api"},
				},
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/merge_requests"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":           6,
				"title":         body["title"],
				"description":   body["description"],
				"state":         "opened",
				"draft":         true,
				"author":        map[string]any{"username": "gitlab-bot"},
				"source_branch": body["source_branch"],
				"target_branch": body["target_branch"],
				"web_url":       "https://git.acme.local/acme/platform/backend/-/merge_requests/6",
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/merge_requests/5/notes"):
			var body struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			prComments = append(prComments, body.Body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":2}`))

		case r.Method == http.MethodPut && strings.HasSuffix(path, "/merge_requests/5/merge"):
			mu.Lock()
			mergedPRs = append(mergedPRs, "5")
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"iid":5,"state":"merged"}`))

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/pipelines"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":      901,
					"iid":     44,
					"name":    "CI Test Suite",
					"ref":     "main",
					"sha":     "abc1234",
					"status":  "failed",
					"web_url": "https://git.acme.local/acme/platform/backend/-/pipelines/901",
				},
			})

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/pipelines/901/jobs"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":      5001,
					"name":    "go-test",
					"stage":   "test",
					"status":  "failed",
					"web_url": "https://git.acme.local/acme/platform/backend/-/jobs/5001",
				},
			})

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/jobs/5001/trace"):
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(traceLog))

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/pipelines/901/retry"):
			mu.Lock()
			retriedPipeline = "901"
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":901,"status":"pending"}`))

		case r.Method == http.MethodGet && strings.HasSuffix(path, "/releases"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":    "v1.2.0",
					"name":        "Release v1.2.0",
					"description": "Stable release",
					"released_at": "2026-01-10T12:00:00Z",
				},
			})

		case r.Method == http.MethodPost && strings.HasSuffix(path, "/releases"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":    body["tag_name"],
				"name":        body["name"],
				"description": body["description"],
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer gitlabMock.Close()

	// Register custom GitLab instance matching our local git remote URL
	addResp := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Acme Internal GitLab",
		"provider": "gitlab",
		"baseUrl":  gitlabMock.URL,
		"token":    gitlabToken,
	}, http.StatusCreated))

	// Create temporary Git repository pointing origin to our mock GitLab server (with nested subgroup!)
	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "remote", "add", "origin", gitlabMock.URL+"/acme/platform/backend.git")

	ws, err := env.store.AddWorkspace("ForgeBackend", repoDir, "Core", "stub-subagent")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. Detect workspace forge mapping
	detectResp := decodeJSON[struct {
		WorkspaceID string                       `json:"workspaceId"`
		Repos       []gitforge.DetectedForgeRepo `json:"repos"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/detect", nil, http.StatusOK))
	if detectResp.WorkspaceID != ws.ID || len(detectResp.Repos) != 1 {
		t.Fatalf("unexpected detect response: %+v", detectResp)
	}
	d := detectResp.Repos[0]
	if !d.Detected || d.Provider != gitforge.ProviderGitLab || d.InstanceID != addResp.Instance.ID || d.FullPath != "acme/platform/backend" || !d.HasAuth {
		t.Fatalf("unexpected detected repo: %+v", d)
	}

	// 2. Issues: list, create, comment
	issuesResp := decodeJSON[struct {
		Repo   gitforge.DetectedForgeRepo `json:"repo"`
		Issues []gitforge.Issue           `json:"issues"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/issues?state=open&limit=10", nil, http.StatusOK))
	if issuesResp.Repo.FullPath != "acme/platform/backend" || len(issuesResp.Issues) != 1 || issuesResp.Issues[0].Number != 12 {
		t.Fatalf("unexpected issues response: %+v", issuesResp)
	}

	createdIssueResp := decodeJSON[struct {
		Issue gitforge.Issue             `json:"issue"`
		Repo  gitforge.DetectedForgeRepo `json:"repo"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/issues", map[string]any{
		"title":  "Add metrics endpoint",
		"body":   "Expose /metrics",
		"labels": []string{"enhancement"},
	}, http.StatusCreated))
	if createdIssueResp.Issue.Number != 13 || createdIssueResp.Issue.Title != "Add metrics endpoint" {
		t.Fatalf("unexpected created issue: %+v", createdIssueResp.Issue)
	}

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/issues/12/comment", map[string]any{
		"body": "Investigating this now",
	}, http.StatusOK)

	// 3. PRs / MRs: list, create, comment, merge
	prsResp := decodeJSON[struct {
		Repo gitforge.DetectedForgeRepo `json:"repo"`
		PRs  []gitforge.PullRequest     `json:"prs"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs?state=open&limit=10", nil, http.StatusOK))
	if len(prsResp.PRs) != 1 || prsResp.PRs[0].Number != 5 || prsResp.PRs[0].SourceBranch != "feat/healthz" {
		t.Fatalf("unexpected prs response: %+v", prsResp)
	}

	createdPRResp := decodeJSON[struct {
		PR   gitforge.PullRequest       `json:"pr"`
		Repo gitforge.DetectedForgeRepo `json:"repo"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs", map[string]any{
		"title":        "Refactor auth middleware",
		"body":         "Cleanup",
		"sourceBranch": "refactor/auth",
		"targetBranch": "main",
		"draft":        true,
	}, http.StatusCreated))
	if createdPRResp.PR.Number != 6 || createdPRResp.PR.SourceBranch != "refactor/auth" {
		t.Fatalf("unexpected created pr: %+v", createdPRResp.PR)
	}

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/5/comment", map[string]any{
		"body": "LGTM!",
	}, http.StatusOK)

	mergeResp := decodeJSON[struct {
		Merged bool `json:"merged"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/5/merge", map[string]any{
		"method":       "squash",
		"deleteBranch": true,
	}, http.StatusOK))
	if !mergeResp.Merged {
		t.Fatalf("expected merged=true")
	}

	// 4. Pipelines: list, logs, retry, AI debug
	pipesResp := decodeJSON[struct {
		Repo      gitforge.DetectedForgeRepo `json:"repo"`
		Pipelines []gitforge.CIPipeline      `json:"pipelines"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/pipelines?limit=10", nil, http.StatusOK))
	if len(pipesResp.Pipelines) != 1 || pipesResp.Pipelines[0].ID != "901" || pipesResp.Pipelines[0].Status != "failed" {
		t.Fatalf("unexpected pipelines response: %+v", pipesResp)
	}
	if len(pipesResp.Pipelines[0].Jobs) != 1 || pipesResp.Pipelines[0].Jobs[0].Name != "go-test" {
		t.Fatalf("expected 1 enriched job on pipeline 901, got %+v", pipesResp.Pipelines[0].Jobs)
	}

	logsResp := decodeJSON[struct {
		PipelineID string `json:"pipelineId"`
		Log        string `json:"log"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/pipelines/901/logs", nil, http.StatusOK))
	if logsResp.PipelineID != "901" || !strings.Contains(logsResp.Log, "panic: nil pointer dereference") {
		t.Fatalf("unexpected pipeline log response: %+v", logsResp)
	}

	retryResp := decodeJSON[struct {
		Retried bool `json:"retried"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/pipelines/901/retry", nil, http.StatusOK))
	if !retryResp.Retried {
		t.Fatalf("expected retried=true")
	}

	debugResp := decodeJSON[struct {
		Job        *runner.Job                `json:"job"`
		PipelineID string                     `json:"pipelineId"`
		Repo       gitforge.DetectedForgeRepo `json:"repo"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/pipelines/901/debug", map[string]any{}, http.StatusAccepted))
	if debugResp.Job == nil || debugResp.Job.Mode != "ci_debug" || debugResp.PipelineID != "901" {
		t.Fatalf("unexpected debug pipeline response: %+v", debugResp)
	}
	for _, want := range []string{"GitLab CI", "acme/platform/backend", "901", "panic: nil pointer dereference"} {
		if !strings.Contains(debugResp.Job.Prompt, want) {
			t.Fatalf("expected debug prompt to contain %q, got:\n%s", want, debugResp.Job.Prompt)
		}
	}

	// 5. Releases: list & create
	relsResp := decodeJSON[struct {
		Releases []gitforge.Release `json:"releases"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/releases?limit=10", nil, http.StatusOK))
	if len(relsResp.Releases) != 1 || relsResp.Releases[0].TagName != "v1.2.0" {
		t.Fatalf("unexpected releases response: %+v", relsResp)
	}

	createdRelResp := decodeJSON[struct {
		Release gitforge.Release `json:"release"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases", map[string]any{
		"tagName":   "v1.3.0",
		"targetRef": "main",
		"name":      "Release v1.3.0",
		"body":      "Changelog entry",
	}, http.StatusCreated))
	if createdRelResp.Release.TagName != "v1.3.0" {
		t.Fatalf("unexpected created release: %+v", createdRelResp.Release)
	}

	// Verify mock side effects
	mu.Lock()
	defer mu.Unlock()
	if len(issueComments) != 1 || issueComments[0] != "Investigating this now" {
		t.Fatalf("unexpected recorded issue comments: %+v", issueComments)
	}
	if len(prComments) != 1 || prComments[0] != "LGTM!" {
		t.Fatalf("unexpected recorded PR comments: %+v", prComments)
	}
	if len(mergedPRs) != 1 || mergedPRs[0] != "5" {
		t.Fatalf("unexpected merged PRs: %+v", mergedPRs)
	}
	if retriedPipeline != "901" {
		t.Fatalf("expected retried pipeline 901, got %q", retriedPipeline)
	}
}
