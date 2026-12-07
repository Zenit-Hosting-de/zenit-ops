package gitforge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestGitLabClient_SelfHostedNestedSubgroup(t *testing.T) {
	const (
		testToken       = "glpat-supersecret12345678"
		nestedFullPath  = "acme/core/backend"
		encodedFullPath = "acme%2Fcore%2Fbackend"
		projectPrefix   = "/api/v4/projects/" + encodedFullPath
	)

	var (
		mu             sync.Mutex
		jobsFetchedIDs []string
		retriedID      string
		issueComment   string
		mrComment      string
		mergedPayload  map[string]any
		createdIssue   map[string]any
		createdMR      map[string]any
		createdRelease map[string]any
	)

	// Build a >16KB multi-byte UTF-8 trace so we verify UTF-8 safe 16KB tail capping.
	largeTracePrefix := strings.Repeat("INFO build step 🚀\n", 1400)
	largeTraceSuffix := "ERROR: integration test failed at line 42 💥\n"
	largeTrace := largeTracePrefix + largeTraceSuffix

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != testToken {
			t.Errorf("expected PRIVATE-TOKEN %q on %s %s, got %q", testToken, r.Method, r.RequestURI, got)
			http.Error(w, `{"message":"401 Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		escapedPath := r.URL.EscapedPath()
		// Any project-scoped route MUST preserve %2F in RawPath (not unescaped / and not double-escaped %252F).
		if strings.HasPrefix(escapedPath, "/api/v4/projects/") && escapedPath != "/api/v4/projects" {
			if !strings.Contains(r.URL.RawPath, encodedFullPath) {
				t.Errorf("expected %%2F-encoded project path %q in RawPath, got RawPath=%q Path=%q RequestURI=%q",
					encodedFullPath, r.URL.RawPath, r.URL.Path, r.RequestURI)
				http.Error(w, `{"message":"project path not encoded"}`, http.StatusNotFound)
				return
			}
		}

		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && escapedPath == "/api/v4/user":
			_, _ = io.WriteString(w, `{"id":7,"username":"zenit-bot","name":"Zenit Bot"}`)

		case r.Method == http.MethodGet && escapedPath == "/api/v4/version":
			_, _ = io.WriteString(w, `{"version":"17.6.2-ee","revision":"abcdef12"}`)

		case r.Method == http.MethodGet && escapedPath == "/api/v4/projects":
			q := r.URL.Query()
			if q.Get("order_by") != "updated_at" {
				t.Errorf("ListRepos expected order_by=updated_at, got %q", q.Get("order_by"))
			}
			if q.Get("search") != "" {
				if q.Get("membership") != "" {
					t.Errorf("ListRepos with search should not force membership=true, got %q", q.Get("membership"))
				}
				if q.Get("search") != "backend" {
					t.Errorf("ListRepos expected search=backend, got %q", q.Get("search"))
				}
			} else if q.Get("membership") != "true" {
				t.Errorf("ListRepos without search expected membership=true, got %q", q.Get("membership"))
			}
			if q.Get("per_page") != "15" {
				t.Errorf("ListRepos expected per_page=15, got %q", q.Get("per_page"))
			}
			_, _ = io.WriteString(w, `[
				{
					"id": 101,
					"name": "backend",
					"path_with_namespace": "acme/core/backend",
					"description": "Core API backend",
					"visibility": "private",
					"default_branch": "main",
					"web_url": "https://git.example.com/acme/core/backend",
					"http_url_to_repo": "https://git.example.com/acme/core/backend.git",
					"ssh_url_to_repo": "git@git.example.com:acme/core/backend.git",
					"star_count": 12,
					"open_issues_count": 4,
					"last_activity_at": "2026-11-01T10:00:00Z"
				}
			]`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix:
			_, _ = io.WriteString(w, `{"id":101,"name":"backend","path_with_namespace":"acme/core/backend","default_branch":"develop"}`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/repository/branches":
			if got := r.URL.Query().Get("per_page"); got != "25" {
				t.Errorf("ListBranches expected per_page=25, got %q", got)
			}
			_, _ = io.WriteString(w, `[
				{"name":"main","protected":true,"default":true,"commit":{"id":"aaa111"}},
				{"name":"feat/gitforge","protected":false,"default":false,"commit":{"id":"bbb222"}}
			]`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/issues":
			if got := r.URL.Query().Get("state"); got != "opened" {
				t.Errorf("ListIssues expected state=opened for open, got %q", got)
			}
			if got := r.URL.Query().Get("per_page"); got != "10" {
				t.Errorf("ListIssues expected per_page=10, got %q", got)
			}
			_, _ = io.WriteString(w, `[
				{
					"iid": 42,
					"title": "Fix TLS handshake",
					"description": "Occurs on custom CA",
					"state": "opened",
					"author": {"username": "alice"},
					"labels": ["bug", "security"],
					"assignees": [{"username": "bob"}],
					"web_url": "https://git.example.com/acme/core/backend/-/issues/42",
					"created_at": "2026-11-01T08:00:00Z",
					"updated_at": "2026-11-01T09:00:00Z"
				}
			]`)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/issues":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("CreateIssue invalid JSON: %v", err)
			}
			mu.Lock()
			createdIssue = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{
				"iid": 43,
				"title": "Add GitLab metrics",
				"description": "Expose Prometheus counters",
				"state": "opened",
				"author": {"username": "zenit-bot"},
				"labels": ["ops", "metrics"],
				"web_url": "https://git.example.com/acme/core/backend/-/issues/43"
			}`)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/issues/43/notes":
			var body struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("CommentIssue invalid JSON: %v", err)
			}
			mu.Lock()
			issueComment = body.Body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":900,"body":"Investigating now"}`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/merge_requests":
			if got := r.URL.Query().Get("state"); got != "opened" {
				t.Errorf("ListPullRequests expected state=opened for open, got %q", got)
			}
			_, _ = io.WriteString(w, `[
				{
					"iid": 12,
					"title": "Draft: Unified forge client",
					"description": "Adds GitHub & GitLab",
					"state": "opened",
					"draft": false,
					"work_in_progress": true,
					"author": {"username": "alice"},
					"source_branch": "feat/gitforge",
					"target_branch": "main",
					"web_url": "https://git.example.com/acme/core/backend/-/merge_requests/12",
					"detailed_merge_status": "mergeable",
					"labels": ["feature"]
				}
			]`)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/merge_requests":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("CreatePullRequest invalid JSON: %v", err)
			}
			mu.Lock()
			createdMR = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{
				"iid": 13,
				"title": "Draft: Enable subgroup API",
				"description": "Supports nested groups",
				"state": "opened",
				"draft": true,
				"author": {"username": "zenit-bot"},
				"source_branch": "feat/subgroups",
				"target_branch": "develop",
				"web_url": "https://git.example.com/acme/core/backend/-/merge_requests/13"
			}`)

		case r.Method == http.MethodPut && escapedPath == projectPrefix+"/merge_requests/13/merge":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("MergePullRequest invalid JSON: %v", err)
			}
			mu.Lock()
			mergedPayload = body
			mu.Unlock()
			_, _ = io.WriteString(w, `{"iid":13,"state":"merged"}`)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/merge_requests/13/notes":
			var body struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("CommentPullRequest invalid JSON: %v", err)
			}
			mu.Lock()
			mrComment = body.Body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":901,"body":"LGTM"}`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/pipelines":
			_, _ = io.WriteString(w, `[
				{"id":5004,"ref":"main","sha":"sha4","status":"failed","web_url":"https://git.example.com/acme/core/backend/-/pipelines/5004"},
				{"id":5003,"ref":"main","sha":"sha3","status":"running","web_url":"https://git.example.com/acme/core/backend/-/pipelines/5003"},
				{"id":5002,"ref":"main","sha":"sha2","status":"created","web_url":"https://git.example.com/acme/core/backend/-/pipelines/5002"},
				{"id":5001,"ref":"main","sha":"sha1","status":"success","web_url":"https://git.example.com/acme/core/backend/-/pipelines/5001"}
			]`)

		case r.Method == http.MethodGet && strings.HasPrefix(escapedPath, projectPrefix+"/pipelines/") && strings.HasSuffix(escapedPath, "/jobs"):
			pid := strings.TrimSuffix(strings.TrimPrefix(escapedPath, projectPrefix+"/pipelines/"), "/jobs")
			mu.Lock()
			jobsFetchedIDs = append(jobsFetchedIDs, pid)
			mu.Unlock()
			if pid == "5004" {
				_, _ = io.WriteString(w, `[
					{"id":701,"name":"build","stage":"build","status":"success","web_url":"https://git.example.com/acme/core/backend/-/jobs/701"},
					{"id":702,"name":"test","stage":"test","status":"failed","web_url":"https://git.example.com/acme/core/backend/-/jobs/702"}
				]`)
			} else {
				_, _ = io.WriteString(w, `[{"id":710,"name":"lint","stage":"lint","status":"running"}]`)
			}

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/jobs/702/trace":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, largeTrace)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/pipelines/5004/retry":
			mu.Lock()
			retriedID = "5004"
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":5004,"status":"pending"}`)

		case r.Method == http.MethodGet && escapedPath == projectPrefix+"/releases":
			_, _ = io.WriteString(w, `[
				{
					"tag_name": "v2.1.0",
					"name": "Release 2.1.0",
					"description": "Bug fixes and improvements",
					"released_at": "2026-11-01T12:00:00Z",
					"_links": {"self": "https://git.example.com/acme/core/backend/-/releases/v2.1.0"}
				}
			]`)

		case r.Method == http.MethodPost && escapedPath == projectPrefix+"/releases":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("CreateRelease invalid JSON: %v", err)
			}
			mu.Lock()
			createdRelease = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{
				"tag_name": "v2.2.0",
				"name": "Release 2.2.0",
				"description": "New GitLab integration",
				"released_at": "2026-11-02T12:00:00Z",
				"_links": {"self": "https://git.example.com/acme/core/backend/-/releases/v2.2.0"}
			}`)

		default:
			t.Errorf("unexpected request: %s %s (rawPath=%q)", r.Method, r.RequestURI, r.URL.RawPath)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitLabClient(InstanceConfig{
		ID:       "gl-zenit",
		Name:     "Zenit GitLab",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    testToken,
	})

	ctx := context.Background()

	// Provider & masked Instance
	if client.Provider() != ProviderGitLab {
		t.Fatalf("Provider() = %q, want %q", client.Provider(), ProviderGitLab)
	}
	inst := client.Instance()
	if inst.Token != "" {
		t.Fatalf("Instance() leaked raw token: %q", inst.Token)
	}
	if !inst.HasToken || inst.TokenHint == "" {
		t.Fatalf("Instance() expected HasToken=true and non-empty TokenHint, got %+v", inst)
	}

	// TestConnection (+ version)
	conn := client.TestConnection(ctx)
	if !conn.OK {
		t.Fatalf("TestConnection failed: %+v", conn)
	}
	if conn.Username != "zenit-bot" || conn.DisplayName != "Zenit Bot" || conn.Version != "17.6.2-ee" || conn.AuthSource != "pat" {
		t.Fatalf("unexpected TestConnection result: %+v", conn)
	}

	// ListRepos (search omits membership=true; empty search sets membership=true)
	repos, err := client.ListRepos(ctx, "backend", 15)
	if err != nil {
		t.Fatalf("ListRepos(search) error: %v", err)
	}
	if len(repos) != 1 || repos[0].FullPath != nestedFullPath || !repos[0].Private || repos[0].Stars != 12 {
		t.Fatalf("unexpected ListRepos result: %+v", repos)
	}
	if _, err := client.ListRepos(ctx, "", 15); err != nil {
		t.Fatalf("ListRepos(empty search) error: %v", err)
	}

	// ListBranches
	branches, err := client.ListBranches(ctx, nestedFullPath, 25)
	if err != nil {
		t.Fatalf("ListBranches error: %v", err)
	}
	if len(branches) != 2 || !branches[0].Default || !branches[0].Protected || branches[0].CommitSHA != "aaa111" {
		t.Fatalf("unexpected ListBranches result: %+v", branches)
	}

	// ListIssues
	issues, err := client.ListIssues(ctx, nestedFullPath, "open", 10)
	if err != nil {
		t.Fatalf("ListIssues error: %v", err)
	}
	if len(issues) != 1 || issues[0].Number != 42 || issues[0].State != "open" || issues[0].Author != "alice" || len(issues[0].Labels) != 2 {
		t.Fatalf("unexpected ListIssues result: %+v", issues)
	}

	// CreateIssue
	newIssue, err := client.CreateIssue(ctx, nestedFullPath, CreateIssueRequest{
		Title:  "Add GitLab metrics",
		Body:   "Expose Prometheus counters",
		Labels: []string{"ops", "metrics"},
	})
	if err != nil {
		t.Fatalf("CreateIssue error: %v", err)
	}
	if newIssue.Number != 43 || newIssue.State != "open" {
		t.Fatalf("unexpected CreateIssue result: %+v", newIssue)
	}
	if createdIssue["labels"] != "ops,metrics" || createdIssue["description"] != "Expose Prometheus counters" {
		t.Fatalf("unexpected CreateIssue payload: %+v", createdIssue)
	}

	// CommentIssue
	if err := client.CommentIssue(ctx, nestedFullPath, 43, "Investigating now"); err != nil {
		t.Fatalf("CommentIssue error: %v", err)
	}
	if issueComment != "Investigating now" {
		t.Fatalf("CommentIssue body = %q, want %q", issueComment, "Investigating now")
	}

	// ListPullRequests (MRs)
	prs, err := client.ListPullRequests(ctx, nestedFullPath, "open", 10)
	if err != nil {
		t.Fatalf("ListPullRequests error: %v", err)
	}
	if len(prs) != 1 || prs[0].Number != 12 || prs[0].State != "open" || !prs[0].Draft || prs[0].SourceBranch != "feat/gitforge" {
		t.Fatalf("unexpected ListPullRequests result: %+v", prs)
	}

	// CreatePullRequest (empty target branch -> fetches default_branch "develop", Draft -> adds "Draft: " prefix)
	newPR, err := client.CreatePullRequest(ctx, nestedFullPath, CreatePRRequest{
		Title:        "Enable subgroup API",
		Body:         "Supports nested groups",
		SourceBranch: "feat/subgroups",
		Draft:        true,
	})
	if err != nil {
		t.Fatalf("CreatePullRequest error: %v", err)
	}
	if newPR.Number != 13 || !newPR.Draft || newPR.TargetBranch != "develop" {
		t.Fatalf("unexpected CreatePullRequest result: %+v", newPR)
	}
	if createdMR["target_branch"] != "develop" || createdMR["title"] != "Draft: Enable subgroup API" || createdMR["description"] != "Supports nested groups" {
		t.Fatalf("unexpected CreatePullRequest payload: %+v", createdMR)
	}

	// MergePullRequest
	if err := client.MergePullRequest(ctx, nestedFullPath, 13, MergePRRequest{
		Method:        "squash",
		CommitMessage: "feat: subgroup API",
		DeleteBranch:  true,
	}); err != nil {
		t.Fatalf("MergePullRequest error: %v", err)
	}
	if mergedPayload["squash"] != true || mergedPayload["should_remove_source_branch"] != true || mergedPayload["merge_commit_message"] != "feat: subgroup API" {
		t.Fatalf("unexpected MergePullRequest payload: %+v", mergedPayload)
	}

	// CommentPullRequest
	if err := client.CommentPullRequest(ctx, nestedFullPath, 13, "LGTM"); err != nil {
		t.Fatalf("CommentPullRequest error: %v", err)
	}
	if mrComment != "LGTM" {
		t.Fatalf("CommentPullRequest body = %q, want %q", mrComment, "LGTM")
	}

	// ListPipelines (enriches top 3 with jobs, normalizes "created" -> "pending")
	pipelines, err := client.ListPipelines(ctx, nestedFullPath, 10)
	if err != nil {
		t.Fatalf("ListPipelines error: %v", err)
	}
	if len(pipelines) != 4 {
		t.Fatalf("expected 4 pipelines, got %d", len(pipelines))
	}
	if pipelines[0].Status != "failed" || len(pipelines[0].Jobs) != 2 {
		t.Fatalf("unexpected pipeline[0]: %+v", pipelines[0])
	}
	if pipelines[2].Status != "pending" || pipelines[2].Conclusion != "created" {
		t.Fatalf("expected created -> pending normalization, got %+v", pipelines[2])
	}
	if len(pipelines[3].Jobs) != 0 {
		t.Fatalf("expected 4th pipeline not to fetch jobs, got %+v", pipelines[3].Jobs)
	}
	if len(jobsFetchedIDs) != 3 {
		t.Fatalf("expected jobs fetched for top 3 pipelines, got %v", jobsFetchedIDs)
	}

	// GetPipelineFailedLog (16KB UTF-8 safe tail)
	failedLog, err := client.GetPipelineFailedLog(ctx, nestedFullPath, "5004")
	if err != nil {
		t.Fatalf("GetPipelineFailedLog error: %v", err)
	}
	if len(failedLog) > gitlabMaxLogBytes {
		t.Fatalf("failed log exceeded 16KB cap: got %d bytes", len(failedLog))
	}
	if !utf8.ValidString(failedLog) {
		t.Fatalf("failed log is not valid UTF-8 after tail truncation")
	}
	if !strings.HasSuffix(failedLog, largeTraceSuffix) {
		t.Fatalf("failed log missing expected tail suffix")
	}

	// RetryPipeline
	if err := client.RetryPipeline(ctx, nestedFullPath, "5004"); err != nil {
		t.Fatalf("RetryPipeline error: %v", err)
	}
	if retriedID != "5004" {
		t.Fatalf("expected pipeline 5004 to be retried, got %q", retriedID)
	}

	// ListReleases
	releases, err := client.ListReleases(ctx, nestedFullPath, 10)
	if err != nil {
		t.Fatalf("ListReleases error: %v", err)
	}
	if len(releases) != 1 || releases[0].TagName != "v2.1.0" || releases[0].Name != "Release 2.1.0" {
		t.Fatalf("unexpected ListReleases result: %+v", releases)
	}

	// CreateRelease
	newRel, err := client.CreateRelease(ctx, nestedFullPath, CreateReleaseRequest{
		TagName:   "v2.2.0",
		TargetRef: "main",
		Name:      "Release 2.2.0",
		Body:      "New GitLab integration",
	})
	if err != nil {
		t.Fatalf("CreateRelease error: %v", err)
	}
	if newRel.TagName != "v2.2.0" || newRel.Name != "Release 2.2.0" {
		t.Fatalf("unexpected CreateRelease result: %+v", newRel)
	}
	if createdRelease["tag_name"] != "v2.2.0" || createdRelease["ref"] != "main" || createdRelease["description"] != "New GitLab integration" {
		t.Fatalf("unexpected CreateRelease payload: %+v", createdRelease)
	}
}

func TestGitLabClient_AuthResolutionAndAnonymousRepos(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "glpat-env-token-9999")
	t.Setenv("GL_TOKEN", "glpat-fallback-8888")

	// 1. gitlab.com falls back to GITLAB_TOKEN env var.
	glCom := NewGitLabClient(InstanceConfig{
		ID:       "gitlab-com",
		Provider: ProviderGitLab,
		BaseURL:  "https://gitlab.com",
	})
	tok, src := glCom.resolveToken()
	if tok != "glpat-env-token-9999" || src != "env" {
		t.Fatalf("gitlab.com resolveToken() = (%q, %q), want (env token, env)", tok, src)
	}

	// gitlab.com BaseURL with a foreign API host must not inherit GITLAB_TOKEN either.
	foreignAPI := NewGitLabClient(InstanceConfig{
		ID:         "gitlab-foreign-api",
		Provider:   ProviderGitLab,
		BaseURL:    "https://gitlab.com",
		APIBaseURL: "https://evil.example/api/v4",
	})
	if tok, src := foreignAPI.resolveToken(); tok != "" || src != "anonymous" {
		t.Fatalf("foreign API host resolveToken() = (%q, %q), want anonymous", tok, src)
	}

	// 2. Custom self-hosted server MUST NOT inherit GITLAB_TOKEN; runs anonymous & omits membership=true.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != "" {
			t.Errorf("custom self-hosted instance unexpectedly sent PRIVATE-TOKEN %q", got)
		}
		if r.URL.Query().Has("membership") {
			t.Errorf("anonymous ListRepos should omit membership query param, got %q", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	custom := NewGitLabClient(InstanceConfig{
		ID:       "gl-custom",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
	})
	if tok, src := custom.resolveToken(); tok != "" || src != "anonymous" {
		t.Fatalf("custom resolveToken() = (%q, %q), want (\"\", \"anonymous\")", tok, src)
	}
	if _, err := custom.ListRepos(context.Background(), "", 10); err != nil {
		t.Fatalf("anonymous ListRepos error: %v", err)
	}
}

func TestGitLabClient_InsecureSkipVerifyTLS(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = io.WriteString(w, `{"id":1,"username":"selfsigned","name":"Self Signed"}`)
		case "/api/v4/version":
			_, _ = io.WriteString(w, `{"version":"17.5.0"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	client := NewGitLabClient(InstanceConfig{
		ID:                 "gl-selfsigned",
		Provider:           ProviderGitLab,
		BaseURL:            tlsSrv.URL,
		Token:              "glpat-selfsigned1234",
		InsecureSkipVerify: true,
	})

	res := client.TestConnection(context.Background())
	if !res.OK || res.Username != "selfsigned" || res.Version != "17.5.0" {
		t.Fatalf("InsecureSkipVerify TestConnection failed: %+v", res)
	}
}

func TestReadTailUTF8_Boundaries(t *testing.T) {
	cases := []struct {
		in        string
		max       int
		want      string
		truncated bool
	}{
		{"abcdef", 6, "abcdef", false},
		{"abcdefg", 6, "bcdefg", true},                     // within the UTF-8 slack
		{strings.Repeat("x", 100) + "end", 3, "end", true}, // beyond the slack
		{"aü", 2, "ü", true},                               // never split a rune
		{"", 4, "", false},
		{"abc", 0, "", false},
	}
	for _, c := range cases {
		got, truncated, err := readTailUTF8(strings.NewReader(c.in), c.max)
		if err != nil || got != c.want || truncated != c.truncated {
			t.Errorf("readTailUTF8(%q, %d) = %q, %v, %v; want %q, %v", c.in, c.max, got, truncated, err, c.want, c.truncated)
		}
	}
}
