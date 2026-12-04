package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

func TestForgeToolsSchema(t *testing.T) {
	defs := forgeTools()
	if len(defs) != 6 {
		t.Fatalf("expected 6 forge tools, got %d", len(defs))
	}

	expectedProps := map[string][]string{
		"zenit_forge_instances": {"path", "testInstanceId"},
		"zenit_forge_issues":    {"action", "path", "instanceId", "repo", "state", "limit", "title", "body", "labels", "number"},
		"zenit_forge_prs":       {"action", "path", "instanceId", "repo", "state", "limit", "title", "body", "sourceBranch", "targetBranch", "draft", "number", "method"},
		"zenit_forge_pipelines": {"action", "path", "instanceId", "repo", "pipelineId", "limit"},
		"zenit_forge_releases":  {"action", "path", "instanceId", "repo", "limit", "tagName", "targetRef", "name", "body", "draft", "prerelease"},
		"zenit_forge_repos":     {"instanceId", "search", "limit"},
	}

	seen := make(map[string]bool, len(defs))
	for _, def := range defs {
		wantProps, ok := expectedProps[def.Info.Name]
		if !ok {
			t.Errorf("unexpected forge tool %q", def.Info.Name)
			continue
		}
		if seen[def.Info.Name] {
			t.Errorf("duplicate forge tool %q", def.Info.Name)
		}
		seen[def.Info.Name] = true

		if def.Info.Category != "GitHub & GitLab" {
			t.Errorf("tool %s: expected category %q, got %q", def.Info.Name, "GitHub & GitLab", def.Info.Category)
		}
		if strings.TrimSpace(def.Info.Description) == "" {
			t.Errorf("tool %s: description must not be empty", def.Info.Name)
		}
		if def.InputSchema == nil {
			t.Errorf("tool %s: inputSchema must not be nil", def.Info.Name)
			continue
		}
		if typ, _ := def.InputSchema["type"].(string); typ != "object" {
			t.Errorf("tool %s: expected schema type 'object', got %q", def.Info.Name, typ)
		}
		props, ok := def.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Errorf("tool %s: expected schema properties map", def.Info.Name)
			continue
		}
		for _, prop := range wantProps {
			if _, exists := props[prop]; !exists {
				t.Errorf("tool %s: missing schema property %q", def.Info.Name, prop)
			}
		}
	}

	for name := range expectedProps {
		if !seen[name] {
			t.Errorf("missing expected forge tool %q", name)
		}
	}

	srv := &Server{dataDir: t.TempDir()}
	if _, handled := srv.callForgeTool(context.Background(), "zenit_not_a_forge_tool", json.RawMessage(`{}`)); handled {
		t.Fatalf("expected unhandled tool name to return handled=false")
	}
}

func TestCallForgeToolCustomGitLab(t *testing.T) {
	const (
		secretToken    = "glpat-customsecret987654"
		projectPath    = "acme/platform/backend"
		escapedProject = "acme%2Fplatform%2Fbackend"
	)

	var (
		issueCommented bool
		mrMerged       bool
		mrCommented    bool
		pipelineRetry  bool
		lastSearch     string
	)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotTok := r.Header.Get("PRIVATE-TOKEN"); gotTok != secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}

		path := r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && path == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":42,"username":"devops","name":"DevOps Bot"}`))

		case r.Method == http.MethodGet && path == "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.4.0-ee"}`))

		case r.Method == http.MethodGet && path == "/api/v4/projects":
			lastSearch = r.URL.Query().Get("search")
			_, _ = w.Write([]byte(`[{
				"id": 101,
				"name": "backend",
				"path_with_namespace": "` + projectPath + `",
				"description": "Core API backend",
				"visibility": "private",
				"default_branch": "main",
				"web_url": "https://git.internal.example/` + projectPath + `",
				"http_url_to_repo": "https://git.internal.example/` + projectPath + `.git",
				"ssh_url_to_repo": "git@git.internal.example:` + projectPath + `.git",
				"star_count": 7,
				"open_issues_count": 3,
				"updated_at": "2026-12-01T10:00:00Z"
			}]`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/issues":
			_, _ = w.Write([]byte(`[{
				"iid": 11,
				"title": "Fix webhook retry backoff",
				"description": "Add jitter to retries",
				"state": "opened",
				"author": {"username": "devops"},
				"labels": ["bug", "backend"],
				"web_url": "https://git.internal.example/` + projectPath + `/-/issues/11"
			}]`))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/issues":
			var body struct {
				Title       string `json:"title"`
				Description string `json:"description"`
				Labels      string `json:"labels"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":         12,
				"title":       body.Title,
				"description": body.Description,
				"state":       "opened",
				"author":      map[string]string{"username": "devops"},
				"labels":      strings.Split(body.Labels, ","),
				"web_url":     "https://git.internal.example/" + projectPath + "/-/issues/12",
			})

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/issues/12/notes":
			issueCommented = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":7001,"body":"Investigating now"}`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/merge_requests":
			_, _ = w.Write([]byte(`[{
				"iid": 6,
				"title": "Add rate limiter",
				"description": "Token bucket middleware",
				"state": "opened",
				"draft": false,
				"author": {"username": "devops"},
				"source_branch": "feat/rate-limit",
				"target_branch": "main",
				"web_url": "https://git.internal.example/` + projectPath + `/-/merge_requests/6",
				"detailed_merge_status": "mergeable",
				"labels": ["enhancement"]
			}]`))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/merge_requests":
			var body struct {
				Title        string `json:"title"`
				Description  string `json:"description"`
				SourceBranch string `json:"source_branch"`
				TargetBranch string `json:"target_branch"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":           7,
				"title":         body.Title,
				"description":   body.Description,
				"state":         "opened",
				"draft":         strings.HasPrefix(body.Title, "Draft:"),
				"author":        map[string]string{"username": "devops"},
				"source_branch": body.SourceBranch,
				"target_branch": body.TargetBranch,
				"web_url":       "https://git.internal.example/" + projectPath + "/-/merge_requests/7",
			})

		case r.Method == http.MethodPut && path == "/api/v4/projects/"+escapedProject+"/merge_requests/7/merge":
			mrMerged = true
			_, _ = w.Write([]byte(`{"iid":7,"state":"merged"}`))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/merge_requests/7/notes":
			mrCommented = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":8001,"body":"LGTM"}`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/pipelines":
			_, _ = w.Write([]byte(`[{
				"id": 501,
				"iid": 22,
				"ref": "main",
				"sha": "abc12345",
				"status": "failed",
				"web_url": "https://git.internal.example/` + projectPath + `/-/pipelines/501"
			}]`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/pipelines/501/jobs":
			_, _ = w.Write([]byte(`[
				{"id": 9000, "name": "lint", "stage": "check", "status": "success", "web_url": "https://git.internal.example/jobs/9000"},
				{"id": 9001, "name": "unit-tests", "stage": "test", "status": "failed", "web_url": "https://git.internal.example/jobs/9001"}
			]`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/jobs/9001/trace":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("running tests...\nFAIL: TestPaymentHandler expected 200 got 500\n"))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/pipelines/501/retry":
			pipelineRetry = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":501,"status":"running"}`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/releases":
			_, _ = w.Write([]byte(`[{
				"tag_name": "v1.0.0",
				"name": "Release 1.0.0",
				"description": "Initial release",
				"released_at": "2026-11-15T12:00:00Z",
				"_links": {"self": "https://git.internal.example/` + projectPath + `/-/releases/v1.0.0"}
			}]`))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/releases":
			var body struct {
				TagName     string `json:"tag_name"`
				Name        string `json:"name"`
				Description string `json:"description"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":    body.TagName,
				"name":        body.Name,
				"description": body.Description,
				"released_at": "2026-12-02T16:00:00Z",
				"_links": map[string]string{
					"self": "https://git.internal.example/" + projectPath + "/-/releases/" + body.TagName,
				},
			})

		default:
			t.Errorf("unexpected mock GitLab request: %s %s", r.Method, path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
		}
	}))
	defer ts.Close()

	dataDir := t.TempDir()
	store, err := gitforge.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	inst, err := store.Add(gitforge.InstanceConfig{
		Name:      "Self-Hosted GitLab",
		Provider:  gitforge.ProviderGitLab,
		BaseURL:   ts.URL,
		Token:     secretToken,
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	// Initialize a temp git repo pointing origin at the custom self-hosted GitLab server.
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("remote", "add", "origin", ts.URL+"/"+projectPath+".git")

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	call := func(name string, payload any) string {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal args for %s: %v", name, err)
		}
		res, handled := srv.callForgeTool(ctx, name, raw)
		if !handled {
			t.Fatalf("expected %s to be handled by callForgeTool", name)
		}
		if res.IsError || len(res.Content) == 0 {
			t.Fatalf("%s returned error: %+v", name, res)
		}
		return res.Content[0].Text
	}

	// 1. zenit_forge_instances (lists masked instances, auto-detects repo, tests connection)
	instOut := call("zenit_forge_instances", map[string]any{
		"testInstanceId": inst.ID,
	})
	if strings.Contains(instOut, secretToken) {
		t.Fatalf("zenit_forge_instances leaked raw PAT in output:\n%s", instOut)
	}
	var instResp struct {
		Count          int                            `json:"count"`
		Instances      []gitforge.InstanceConfig      `json:"instances"`
		Detected       gitforge.DetectedForgeRepo     `json:"detected"`
		ConnectionTest *gitforge.ConnectionTestResult `json:"connectionTest"`
	}
	if err := json.Unmarshal([]byte(instOut), &instResp); err != nil {
		t.Fatalf("decode zenit_forge_instances: %v\n%s", err, instOut)
	}
	if instResp.Count != 1 || len(instResp.Instances) != 1 || !instResp.Instances[0].HasToken || instResp.Instances[0].Token != "" {
		t.Fatalf("unexpected instances response: %+v", instResp.Instances)
	}
	if !instResp.Detected.Detected || instResp.Detected.InstanceID != inst.ID || instResp.Detected.FullPath != projectPath {
		t.Fatalf("unexpected auto-detected repo: %+v", instResp.Detected)
	}
	if instResp.ConnectionTest == nil || !instResp.ConnectionTest.OK || instResp.ConnectionTest.Username != "devops" || instResp.ConnectionTest.Version != "17.4.0-ee" {
		t.Fatalf("unexpected connectionTest: %+v", instResp.ConnectionTest)
	}

	// 2. zenit_forge_repos
	reposOut := call("zenit_forge_repos", map[string]any{
		"instanceId": inst.ID,
		"search":     "backend",
		"limit":      10,
	})
	var reposResp struct {
		Count int                   `json:"count"`
		Repos []gitforge.RemoteRepo `json:"repos"`
	}
	if err := json.Unmarshal([]byte(reposOut), &reposResp); err != nil {
		t.Fatalf("decode zenit_forge_repos: %v", err)
	}
	if reposResp.Count != 1 || len(reposResp.Repos) != 1 || reposResp.Repos[0].FullPath != projectPath {
		t.Fatalf("unexpected repos response: %+v", reposResp)
	}
	if lastSearch != "backend" {
		t.Fatalf("expected search='backend' sent to GitLab, got %q", lastSearch)
	}

	// 3. zenit_forge_issues (list, create, comment via auto-detected workspace)
	issuesListOut := call("zenit_forge_issues", map[string]any{"action": "list", "state": "open", "limit": 10})
	if !strings.Contains(issuesListOut, "Fix webhook retry backoff") {
		t.Fatalf("unexpected issues list output:\n%s", issuesListOut)
	}
	issueCreateOut := call("zenit_forge_issues", map[string]any{
		"action": "create",
		"title":  "Add circuit breaker",
		"body":   "Protect downstream calls",
		"labels": []string{"reliability", "backend"},
	})
	if !strings.Contains(issueCreateOut, `"number": 12`) || !strings.Contains(issueCreateOut, "Add circuit breaker") {
		t.Fatalf("unexpected issue create output:\n%s", issueCreateOut)
	}
	issueCommentOut := call("zenit_forge_issues", map[string]any{
		"action": "comment",
		"number": 12,
		"body":   "Investigating now",
	})
	if !strings.Contains(issueCommentOut, `"commented": true`) || !issueCommented {
		t.Fatalf("expected issue comment to succeed: %s", issueCommentOut)
	}

	// 4. zenit_forge_prs (list, create, merge, comment)
	prsListOut := call("zenit_forge_prs", map[string]any{"action": "list", "state": "open"})
	if !strings.Contains(prsListOut, "Add rate limiter") {
		t.Fatalf("unexpected prs list output:\n%s", prsListOut)
	}
	prCreateOut := call("zenit_forge_prs", map[string]any{
		"action":       "create",
		"title":        "Implement circuit breaker",
		"body":         "Closes #12",
		"sourceBranch": "feat/circuit-breaker",
		"targetBranch": "main",
		"draft":        true,
	})
	if !strings.Contains(prCreateOut, `"number": 7`) || !strings.Contains(prCreateOut, `"draft": true`) {
		t.Fatalf("unexpected pr create output:\n%s", prCreateOut)
	}
	prMergeOut := call("zenit_forge_prs", map[string]any{
		"action": "merge",
		"number": 7,
		"method": "squash",
	})
	if !strings.Contains(prMergeOut, `"merged": true`) || !mrMerged {
		t.Fatalf("expected pr merge to succeed: %s", prMergeOut)
	}
	prCommentOut := call("zenit_forge_prs", map[string]any{
		"action": "comment",
		"number": 7,
		"body":   "LGTM",
	})
	if !strings.Contains(prCommentOut, `"commented": true`) || !mrCommented {
		t.Fatalf("expected pr comment to succeed: %s", prCommentOut)
	}

	// 5. zenit_forge_pipelines (list, logs, retry)
	pipeListOut := call("zenit_forge_pipelines", map[string]any{"action": "list", "limit": 5})
	if !strings.Contains(pipeListOut, `"id": "501"`) || !strings.Contains(pipeListOut, `"unit-tests"`) {
		t.Fatalf("unexpected pipelines list output:\n%s", pipeListOut)
	}
	pipeLogsOut := call("zenit_forge_pipelines", map[string]any{
		"action":     "logs",
		"pipelineId": "501",
	})
	if !strings.Contains(pipeLogsOut, "FAIL: TestPaymentHandler expected 200 got 500") {
		t.Fatalf("unexpected pipeline logs output:\n%s", pipeLogsOut)
	}
	pipeRetryOut := call("zenit_forge_pipelines", map[string]any{
		"action":     "retry",
		"pipelineId": 501, // verify numeric pipelineId is accepted cleanly
	})
	if !strings.Contains(pipeRetryOut, `"retried": true`) || !pipelineRetry {
		t.Fatalf("expected pipeline retry to succeed: %s", pipeRetryOut)
	}

	// 6. zenit_forge_releases (list, create)
	relListOut := call("zenit_forge_releases", map[string]any{"action": "list", "limit": 5})
	if !strings.Contains(relListOut, `"tagName": "v1.0.0"`) {
		t.Fatalf("unexpected releases list output:\n%s", relListOut)
	}
	relCreateOut := call("zenit_forge_releases", map[string]any{
		"action":    "create",
		"tagName":   "v1.1.0",
		"targetRef": "main",
		"name":      "Release 1.1.0",
		"body":      "Added circuit breaker and rate limiter",
	})
	if !strings.Contains(relCreateOut, `"tagName": "v1.1.0"`) || !strings.Contains(relCreateOut, "Release 1.1.0") {
		t.Fatalf("unexpected release create output:\n%s", relCreateOut)
	}

	// Validation error cases still report handled=true and IsError=true.
	errRes, handled := srv.callForgeTool(ctx, "zenit_forge_repos", json.RawMessage(`{}`))
	if !handled || !errRes.IsError {
		t.Fatalf("expected validation error for missing instanceId, got handled=%v res=%+v", handled, errRes)
	}
	errRes, handled = srv.callForgeTool(ctx, "zenit_forge_issues", json.RawMessage(`{"action":"create"}`))
	if !handled || !errRes.IsError {
		t.Fatalf("expected validation error for missing issue title, got handled=%v res=%+v", handled, errRes)
	}
}

func TestMCPForgeControlPlaneExtendedActions(t *testing.T) {
	var issueStateUpdated, prReviewed, pipelineCanceled bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api/v3")
		switch {
		case r.Method == http.MethodGet && p == "/repos/acme/app/pulls/42":
			_, _ = w.Write([]byte(`{"number":42,"title":"Add MCP review","state":"open","html_url":"https://github.com/acme/app/pull/42","head":{"ref":"feat/mcp"},"base":{"ref":"main"},"user":{"login":"dev"}}`))
		case r.Method == http.MethodGet && p == "/repos/acme/app/pulls/42/files":
			_, _ = w.Write([]byte(`[{"filename":"internal/mcp/forge_tools.go","status":"modified","additions":20,"deletions":2,"patch":"@@ -1,2 +1,4 @@"}]`))
		case r.Method == http.MethodGet && p == "/repos/acme/app/issues/42/comments":
			_, _ = w.Write([]byte(`[{"id":10,"body":"Looks good","user":{"login":"rev"},"created_at":"2026-01-01T10:00:00Z"}]`))
		case r.Method == http.MethodGet && p == "/repos/acme/app/pulls/42/comments":
			_, _ = w.Write([]byte(`[{"id":11,"body":"Nitpick","path":"internal/mcp/forge_tools.go","line":42,"user":{"login":"rev"},"created_at":"2026-01-01T10:05:00Z"}]`))
		case r.Method == http.MethodPost && p == "/repos/acme/app/pulls/42/reviews":
			prReviewed = true
			_, _ = w.Write([]byte(`{"id":99,"state":"APPROVED","body":"LGTM","user":{"login":"bot"},"submitted_at":"2026-01-01T10:10:00Z"}`))
		case r.Method == http.MethodPatch && p == "/repos/acme/app/issues/7":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["state"] == "closed" {
				issueStateUpdated = true
			}
			_, _ = w.Write([]byte(`{"number":7,"title":"Bug","state":"closed","html_url":"https://github.com/acme/app/issues/7","user":{"login":"dev"}}`))
		case r.Method == http.MethodGet && p == "/repos/acme/app/actions/jobs/9001":
			_, _ = w.Write([]byte(`{"id":9001,"name":"go-test","status":"completed","conclusion":"failure"}`))
		case r.Method == http.MethodGet && p == "/repos/acme/app/actions/jobs/9001/logs":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("FAIL TestSomething\n"))
		case r.Method == http.MethodPost && p == "/repos/acme/app/actions/runs/500/cancel":
			pipelineCanceled = true
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := gitforge.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	inst, err := store.Add(gitforge.InstanceConfig{
		Name:     "GitHub Mock",
		Provider: gitforge.ProviderGitHub,
		BaseURL:  ts.URL,
		Token:    "ghp_test_token",
	})
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   "ws-forge-ext",
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	call := func(name string, payload map[string]any) string {
		t.Helper()
		payload["instanceId"] = inst.ID
		payload["repo"] = "acme/app"
		raw, _ := json.Marshal(payload)
		res := srv.dispatchTool(ctx, name, raw)
		if res.IsError || len(res.Content) == 0 {
			t.Fatalf("%s(%v) failed: %+v", name, payload["action"], res)
		}
		return res.Content[0].Text
	}

	// PR detail, files, comments, review
	if out := call("zenit_forge_prs", map[string]any{"action": "detail", "number": 42}); !strings.Contains(out, "Add MCP review") {
		t.Fatalf("unexpected detail output: %s", out)
	}
	if out := call("zenit_forge_prs", map[string]any{"action": "files", "number": 42}); !strings.Contains(out, "internal/mcp/forge_tools.go") {
		t.Fatalf("unexpected files output: %s", out)
	}
	if out := call("zenit_forge_prs", map[string]any{"action": "comments", "number": 42}); !strings.Contains(out, "Nitpick") {
		t.Fatalf("unexpected comments output: %s", out)
	}
	if out := call("zenit_forge_prs", map[string]any{
		"action": "review",
		"number": 42,
		"event":  "APPROVE",
		"body":   "LGTM",
	}); !prReviewed || !strings.Contains(out, "APPROVED") {
		t.Fatalf("unexpected review output (called=%v): %s", prReviewed, out)
	}

	// Issue state update
	if out := call("zenit_forge_issues", map[string]any{
		"action": "state",
		"number": 7,
		"state":  "closed",
	}); !issueStateUpdated || !strings.Contains(out, `"state": "closed"`) {
		t.Fatalf("unexpected issue state output (updated=%v): %s", issueStateUpdated, out)
	}

	// Pipeline job_log and cancel
	if out := call("zenit_forge_pipelines", map[string]any{
		"action": "job_log",
		"jobId":  "9001",
	}); !strings.Contains(out, "FAIL TestSomething") {
		t.Fatalf("unexpected job_log output: %s", out)
	}
	if out := call("zenit_forge_pipelines", map[string]any{
		"action":     "cancel",
		"pipelineId": "500",
	}); !pipelineCanceled || !strings.Contains(out, `"canceled": true`) {
		t.Fatalf("unexpected cancel output (canceled=%v): %s", pipelineCanceled, out)
	}
}
