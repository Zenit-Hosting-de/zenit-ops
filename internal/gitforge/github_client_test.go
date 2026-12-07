package gitforge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func assertGitHubRequestHeaders(t *testing.T, r *http.Request, wantToken string) {
	t.Helper()
	if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
		t.Errorf("Accept header = %q, want %q", got, "application/vnd.github+json")
	}
	if got := r.Header.Get("X-GitHub-Api-Version"); got != "2022-11-28" {
		t.Errorf("X-GitHub-Api-Version = %q, want %q", got, "2022-11-28")
	}
	if got := r.Header.Get("User-Agent"); got != "zenit-ops" {
		t.Errorf("User-Agent = %q, want %q", got, "zenit-ops")
	}
	wantAuth := ""
	if wantToken != "" {
		wantAuth = "Bearer " + wantToken
	}
	if got := r.Header.Get("Authorization"); got != wantAuth {
		t.Errorf("Authorization = %q, want %q", got, wantAuth)
	}
}

func TestGitHubClient_ProviderAndMaskedInstance(t *testing.T) {
	client := NewGitHubClient(InstanceConfig{
		ID:         "gh-main",
		Name:       "GitHub",
		BaseURL:    "https://github.com",
		APIBaseURL: "https://api.github.com/",
		Token:      "ghp_superSecretToken1234",
	})

	if client.Provider() != ProviderGitHub {
		t.Fatalf("Provider() = %q, want %q", client.Provider(), ProviderGitHub)
	}

	masked := client.Instance()
	if masked.Token != "" {
		t.Fatalf("Instance().Token must be empty, got %q", masked.Token)
	}
	if !masked.HasToken {
		t.Fatalf("Instance().HasToken = false, want true")
	}
	if masked.TokenHint == "" || strings.Contains(masked.TokenHint, "superSecret") {
		t.Fatalf("Instance().TokenHint not properly masked: %q", masked.TokenHint)
	}
	if masked.APIBaseURL != "https://api.github.com" {
		t.Fatalf("Instance().APIBaseURL = %q, want %q", masked.APIBaseURL, "https://api.github.com")
	}
}

func TestGitHubClient_AuthResolution(t *testing.T) {
	t.Run("env token used for github.com", func(t *testing.T) {
		t.Setenv("GH_TOKEN", "gho_env_token_123")
		t.Setenv("GITHUB_TOKEN", "")
		c := NewGitHubClient(InstanceConfig{
			ID:      "gh-env",
			BaseURL: "https://github.com",
		})
		if c.authSource != "env" || c.token != "gho_env_token_123" {
			t.Fatalf("got authSource=%q token=%q, want env/gho_env_token_123", c.authSource, c.token)
		}
	})

	t.Run("env token NOT used for github.com with foreign apiBaseUrl", func(t *testing.T) {
		t.Setenv("GH_TOKEN", "gho_env_token_123")
		t.Setenv("GITHUB_TOKEN", "")
		c := NewGitHubClient(InstanceConfig{
			ID:         "gh-foreign-api",
			BaseURL:    "https://github.com",
			APIBaseURL: "http://127.0.0.1:1",
		})
		if c.token != "" || c.authSource != "anonymous" {
			t.Fatalf("foreign API host must not get GH_TOKEN; got authSource=%q token=%q", c.authSource, c.token)
		}
	})

	t.Run("env token NOT used for custom host", func(t *testing.T) {
		t.Setenv("GH_TOKEN", "gho_env_token_123")
		t.Setenv("GITHUB_TOKEN", "gho_env_token_456")
		c := NewGitHubClient(InstanceConfig{
			ID:      "ghe-local",
			BaseURL: "http://127.0.0.1:8443",
		})
		if c.authSource == "env" || c.token == "gho_env_token_123" {
			t.Fatalf("custom host should not inherit GH_TOKEN; got authSource=%q", c.authSource)
		}
	})
}

func TestGitHubClient_StandardAndEnterpriseCRUD(t *testing.T) {
	const token = "ghp_testToken987654321"

	tests := []struct {
		name      string
		apiPrefix string
		baseURL   string
		gheVer    string
	}{
		{
			name:      "standard GitHub.com",
			apiPrefix: "",
			baseURL:   "https://github.com",
		},
		{
			name:      "custom GitHub Enterprise",
			apiPrefix: "/api/v3",
			baseURL:   "https://ghe.company.de",
			gheVer:    "3.14.2",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var (
				gotCommentBody  string
				gotMergeMethod  string
				gotMergeMessage string
				gotPRBase       string
				fetchedRepoMeta bool
				rerunFailedHit  bool
				rerunAllHit     bool
			)

			mux := http.NewServeMux()
			p := tc.apiPrefix

			mux.HandleFunc(p+"/user", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if tc.gheVer != "" {
					w.Header().Set("X-GitHub-Enterprise-Version", tc.gheVer)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"login": "octocat",
					"name":  "The Octocat",
				})
			})

			mux.HandleFunc(p+"/user/repos", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if got := r.URL.Query().Get("sort"); got != "updated" {
					t.Errorf("sort = %q, want updated", got)
				}
				if got := r.URL.Query().Get("per_page"); got != "15" {
					t.Errorf("per_page = %q, want 15", got)
				}
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id":                101,
						"name":              "zenit-ops",
						"full_name":         "acme/zenit-ops",
						"description":       "Ops platform",
						"private":           true,
						"default_branch":    "main",
						"html_url":          tc.baseURL + "/acme/zenit-ops",
						"clone_url":         tc.baseURL + "/acme/zenit-ops.git",
						"ssh_url":           "git@github.com:acme/zenit-ops.git",
						"stargazers_count":  42,
						"open_issues_count": 3,
						"updated_at":        "2026-12-01T10:00:00Z",
					},
				})
			})

			mux.HandleFunc(p+"/search/repositories", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if got := r.URL.Query().Get("q"); got != "zenit" {
					t.Errorf("q = %q, want zenit", got)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"items": []map[string]any{
						{
							"id":        202,
							"name":      "zenit-ui",
							"full_name": "acme/zenit-ui",
							"html_url":  tc.baseURL + "/acme/zenit-ui",
							"clone_url": tc.baseURL + "/acme/zenit-ui.git",
						},
					},
				})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				fetchedRepoMeta = true
				_ = json.NewEncoder(w).Encode(map[string]any{
					"default_branch": "develop",
				})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/branches", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"name": "main", "protected": true, "commit": map[string]string{"sha": "abc123"}},
					{"name": "feat/forge", "protected": false, "commit": map[string]string{"sha": "def456"}},
				})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/issues", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if r.Method == http.MethodGet {
					if got := r.URL.Query().Get("state"); got != "open" {
						t.Errorf("issues state = %q, want open", got)
					}
					_ = json.NewEncoder(w).Encode([]map[string]any{
						{
							"number":   1,
							"title":    "Real bug",
							"body":     "Something broke",
							"state":    "open",
							"html_url": tc.baseURL + "/acme/zenit-ops/issues/1",
							"user":     map[string]string{"login": "alice"},
							"labels":   []map[string]string{{"name": "bug"}},
						},
						{
							"number":       2,
							"title":        "PR disguised as issue",
							"state":        "open",
							"html_url":     tc.baseURL + "/acme/zenit-ops/pull/2",
							"pull_request": map[string]string{"url": "https://api.github.com/repos/acme/zenit-ops/pulls/2"},
						},
						{
							"number":       3,
							"title":        "Issue with explicit null pull_request",
							"state":        "open",
							"html_url":     tc.baseURL + "/acme/zenit-ops/issues/3",
							"pull_request": nil,
						},
					})
					return
				}
				if r.Method == http.MethodPost {
					var req struct {
						Title  string   `json:"title"`
						Body   string   `json:"body"`
						Labels []string `json:"labels"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Fatalf("decode create issue: %v", err)
					}
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"number":   12,
						"title":    req.Title,
						"body":     req.Body,
						"state":    "open",
						"html_url": tc.baseURL + "/acme/zenit-ops/issues/12",
						"labels":   []map[string]string{{"name": "ops"}},
					})
					return
				}
				w.WriteHeader(http.StatusMethodNotAllowed)
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/issues/12/comments", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				var req struct {
					Body string `json:"body"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				gotCommentBody = req.Body
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 999})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/pulls", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if r.Method == http.MethodGet {
					_ = json.NewEncoder(w).Encode([]map[string]any{
						{
							"number":          10,
							"title":           "Open PR",
							"state":           "open",
							"draft":           true,
							"html_url":        tc.baseURL + "/acme/zenit-ops/pull/10",
							"user":            map[string]string{"login": "bob"},
							"head":            map[string]string{"ref": "feat/a"},
							"base":            map[string]string{"ref": "main"},
							"mergeable_state": "clean",
						},
						{
							"number":    11,
							"title":     "Merged PR",
							"state":     "closed",
							"merged_at": "2026-12-01T15:00:00Z",
							"html_url":  tc.baseURL + "/acme/zenit-ops/pull/11",
							"head":      map[string]string{"ref": "feat/b"},
							"base":      map[string]string{"ref": "main"},
						},
						{
							"number":    12,
							"title":     "Closed PR",
							"state":     "closed",
							"merged_at": "",
							"html_url":  tc.baseURL + "/acme/zenit-ops/pull/12",
							"head":      map[string]string{"ref": "feat/c"},
							"base":      map[string]string{"ref": "main"},
						},
					})
					return
				}
				if r.Method == http.MethodPost {
					var req struct {
						Title string `json:"title"`
						Body  string `json:"body"`
						Head  string `json:"head"`
						Base  string `json:"base"`
						Draft bool   `json:"draft"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Fatalf("decode create PR: %v", err)
					}
					gotPRBase = req.Base
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"number":   15,
						"title":    req.Title,
						"body":     req.Body,
						"state":    "open",
						"draft":    req.Draft,
						"html_url": tc.baseURL + "/acme/zenit-ops/pull/15",
						"head":     map[string]string{"ref": req.Head},
						"base":     map[string]string{"ref": req.Base},
					})
					return
				}
				w.WriteHeader(http.StatusMethodNotAllowed)
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/pulls/15/merge", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if r.Method != http.MethodPut {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				var req struct {
					MergeMethod   string `json:"merge_method"`
					CommitMessage string `json:"commit_message"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				gotMergeMethod = req.MergeMethod
				gotMergeMessage = req.CommitMessage
				_ = json.NewEncoder(w).Encode(map[string]any{"merged": true})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/actions/runs", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"workflow_runs": []map[string]any{
						{"id": 1001, "name": "CI", "head_branch": "main", "head_sha": "aaa", "status": "in_progress", "conclusion": "", "html_url": tc.baseURL + "/runs/1001"},
						{"id": 1002, "name": "Build", "head_branch": "main", "head_sha": "bbb", "status": "queued", "conclusion": "", "html_url": tc.baseURL + "/runs/1002"},
						{"id": 1003, "name": "Test", "head_branch": "main", "head_sha": "ccc", "status": "completed", "conclusion": "success", "html_url": tc.baseURL + "/runs/1003"},
						{"id": 1004, "name": "Lint", "head_branch": "main", "head_sha": "ddd", "status": "completed", "conclusion": "failure", "html_url": tc.baseURL + "/runs/1004"},
						{"id": 1005, "name": "Deploy", "head_branch": "main", "head_sha": "eee", "status": "completed", "conclusion": "cancelled", "html_url": tc.baseURL + "/runs/1005"},
						{"id": 1006, "name": "Docs", "head_branch": "main", "head_sha": "fff", "status": "completed", "conclusion": "skipped", "html_url": tc.baseURL + "/runs/1006"},
					},
				})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/actions/runs/1004/jobs", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jobs": []map[string]any{
						{"id": 500, "name": "setup", "status": "completed", "conclusion": "success"},
						{"id": 501, "name": "unit-tests", "status": "completed", "conclusion": "failure"},
					},
				})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/actions/jobs/501/logs", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				http.Redirect(w, r, "/blob/job-501.log", http.StatusFound)
			})

			mux.HandleFunc("/blob/job-501.log", func(w http.ResponseWriter, r *http.Request) {
				// >16KB payload with multi-byte UTF-8 emojis to verify UTF-8 safe 16KB tail cap.
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = w.Write([]byte(strings.Repeat("🔥log-line-prefix-", 1200) + "\nFAIL: TestCriticalPath\n"))
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/actions/runs/1004/rerun-failed-jobs", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				rerunFailedHit = true
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "No failed jobs to rerun"})
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/actions/runs/1004/rerun", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				rerunAllHit = true
				w.WriteHeader(http.StatusCreated)
			})

			mux.HandleFunc(p+"/repos/acme/zenit-ops/releases", func(w http.ResponseWriter, r *http.Request) {
				assertGitHubRequestHeaders(t, r, token)
				if r.Method == http.MethodGet {
					_ = json.NewEncoder(w).Encode([]map[string]any{
						{
							"id":           77,
							"tag_name":     "v1.0.0",
							"name":         "Release 1.0.0",
							"body":         "Initial release",
							"draft":        false,
							"prerelease":   false,
							"html_url":     tc.baseURL + "/acme/zenit-ops/releases/tag/v1.0.0",
							"published_at": "2026-12-01T00:00:00Z",
						},
					})
					return
				}
				if r.Method == http.MethodPost {
					var req struct {
						TagName         string `json:"tag_name"`
						TargetCommitish string `json:"target_commitish"`
						Name            string `json:"name"`
						Body            string `json:"body"`
						Draft           bool   `json:"draft"`
						Prerelease      bool   `json:"prerelease"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Fatalf("decode create release: %v", err)
					}
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"id":           78,
						"tag_name":     req.TagName,
						"name":         req.Name,
						"body":         req.Body,
						"draft":        req.Draft,
						"prerelease":   req.Prerelease,
						"html_url":     tc.baseURL + "/acme/zenit-ops/releases/tag/" + req.TagName,
						"published_at": "2026-12-02T00:00:00Z",
					})
					return
				}
				w.WriteHeader(http.StatusMethodNotAllowed)
			})

			srv := httptest.NewServer(mux)
			defer srv.Close()

			client := NewGitHubClient(InstanceConfig{
				ID:         "inst-1",
				Name:       tc.name,
				Provider:   ProviderGitHub,
				BaseURL:    tc.baseURL,
				APIBaseURL: srv.URL + tc.apiPrefix,
				Token:      token,
			})

			ctx := context.Background()

			// 1. TestConnection
			conn := client.TestConnection(ctx)
			if !conn.OK {
				t.Fatalf("TestConnection failed: %+v", conn)
			}
			if conn.Username != "octocat" || conn.DisplayName != "The Octocat" || conn.AuthSource != "pat" {
				t.Fatalf("unexpected TestConnection result: %+v", conn)
			}
			if tc.gheVer != "" && conn.Version != tc.gheVer {
				t.Fatalf("GHE Version = %q, want %q", conn.Version, tc.gheVer)
			}

			// 2. ListRepos (user repos & search)
			repos, err := client.ListRepos(ctx, "", 15)
			if err != nil || len(repos) != 1 || repos[0].FullPath != "acme/zenit-ops" || repos[0].Stars != 42 {
				t.Fatalf("ListRepos('') = %+v, err=%v", repos, err)
			}
			searched, err := client.ListRepos(ctx, "zenit", 10)
			if err != nil || len(searched) != 1 || searched[0].FullPath != "acme/zenit-ui" {
				t.Fatalf("ListRepos('zenit') = %+v, err=%v", searched, err)
			}

			// 3. ListBranches
			branches, err := client.ListBranches(ctx, "acme/zenit-ops", 20)
			if err != nil || len(branches) != 2 || branches[0].Name != "main" || !branches[0].Protected || branches[0].CommitSHA != "abc123" {
				t.Fatalf("ListBranches = %+v, err=%v", branches, err)
			}

			// 4. ListIssues (verifies PR item is filtered out!)
			issues, err := client.ListIssues(ctx, "acme/zenit-ops", "open", 20)
			if err != nil {
				t.Fatalf("ListIssues err = %v", err)
			}
			if len(issues) != 2 {
				t.Fatalf("ListIssues len = %d, want 2 (PR must be filtered out): %+v", len(issues), issues)
			}
			if issues[0].Number != 1 || issues[1].Number != 3 {
				t.Fatalf("ListIssues numbers = [%d, %d], want [1, 3]", issues[0].Number, issues[1].Number)
			}

			// 5. CreateIssue
			createdIssue, err := client.CreateIssue(ctx, "acme/zenit-ops", CreateIssueRequest{
				Title:  "New ops issue",
				Body:   "Details",
				Labels: []string{"ops"},
			})
			if err != nil || createdIssue.Number != 12 || createdIssue.Title != "New ops issue" {
				t.Fatalf("CreateIssue = %+v, err=%v", createdIssue, err)
			}

			// 6. CommentIssue & CommentPullRequest
			if err := client.CommentIssue(ctx, "acme/zenit-ops", 12, "Investigating"); err != nil {
				t.Fatalf("CommentIssue err = %v", err)
			}
			if gotCommentBody != "Investigating" {
				t.Fatalf("CommentIssue body = %q, want Investigating", gotCommentBody)
			}
			if err := client.CommentPullRequest(ctx, "acme/zenit-ops", 12, "LGTM"); err != nil {
				t.Fatalf("CommentPullRequest err = %v", err)
			}
			if gotCommentBody != "LGTM" {
				t.Fatalf("CommentPullRequest body = %q, want LGTM", gotCommentBody)
			}

			// 7. ListPullRequests (checks merged_at -> "merged")
			prs, err := client.ListPullRequests(ctx, "acme/zenit-ops", "all", 10)
			if err != nil || len(prs) != 3 {
				t.Fatalf("ListPullRequests = %+v, err=%v", prs, err)
			}
			if prs[0].State != "open" || !prs[0].Draft || prs[1].State != "merged" || prs[2].State != "closed" {
				t.Fatalf("unexpected PR states: %+v", prs)
			}

			// 8. CreatePullRequest with empty TargetBranch -> fetches default_branch first
			createdPR, err := client.CreatePullRequest(ctx, "acme/zenit-ops", CreatePRRequest{
				Title:        "Add GitHub client",
				Body:         "Unified client",
				SourceBranch: "feat/github",
				Draft:        true,
			})
			if err != nil {
				t.Fatalf("CreatePullRequest err = %v", err)
			}
			if !fetchedRepoMeta || gotPRBase != "develop" || createdPR.TargetBranch != "develop" || createdPR.Number != 15 {
				t.Fatalf("CreatePullRequest default branch resolution failed: fetched=%v base=%q pr=%+v", fetchedRepoMeta, gotPRBase, createdPR)
			}

			// 9. MergePullRequest (default merge, then squash)
			if err := client.MergePullRequest(ctx, "acme/zenit-ops", 15, MergePRRequest{}); err != nil {
				t.Fatalf("MergePullRequest default err = %v", err)
			}
			if gotMergeMethod != "merge" {
				t.Fatalf("default merge method = %q, want merge", gotMergeMethod)
			}
			if err := client.MergePullRequest(ctx, "acme/zenit-ops", 15, MergePRRequest{
				Method:        "squash",
				CommitMessage: "feat: squash merge",
			}); err != nil {
				t.Fatalf("MergePullRequest squash err = %v", err)
			}
			if gotMergeMethod != "squash" || gotMergeMessage != "feat: squash merge" {
				t.Fatalf("squash merge got method=%q msg=%q", gotMergeMethod, gotMergeMessage)
			}

			// 10. ListPipelines (status normalization)
			pipelines, err := client.ListPipelines(ctx, "acme/zenit-ops", 10)
			if err != nil || len(pipelines) != 6 {
				t.Fatalf("ListPipelines = %+v, err=%v", pipelines, err)
			}
			wantStatuses := []string{"running", "pending", "success", "failed", "canceled", "skipped"}
			for i, want := range wantStatuses {
				if pipelines[i].Status != want {
					t.Errorf("pipeline[%d].Status = %q, want %q (raw conclusion=%q)", i, pipelines[i].Status, want, pipelines[i].Conclusion)
				}
			}

			// 11. GetPipelineFailedLog (redirect + UTF-8 safe 16KB tail cap)
			failedLog, err := client.GetPipelineFailedLog(ctx, "acme/zenit-ops", "1004")
			if err != nil {
				t.Fatalf("GetPipelineFailedLog err = %v", err)
			}
			if len(failedLog) == 0 || len(failedLog) > 16*1024 {
				t.Fatalf("failedLog len = %d, want (0, 16384]", len(failedLog))
			}
			if !utf8.ValidString(failedLog) {
				t.Fatalf("failedLog is not valid UTF-8")
			}
			if !strings.HasSuffix(failedLog, "FAIL: TestCriticalPath\n") {
				t.Fatalf("failedLog missing expected tail: %q", failedLog[max(0, len(failedLog)-64):])
			}

			// 12. RetryPipeline (422 fallback from rerun-failed-jobs to rerun)
			if err := client.RetryPipeline(ctx, "acme/zenit-ops", "1004"); err != nil {
				t.Fatalf("RetryPipeline err = %v", err)
			}
			if !rerunFailedHit || !rerunAllHit {
				t.Fatalf("expected fallback from rerun-failed-jobs (%v) to rerun (%v)", rerunFailedHit, rerunAllHit)
			}

			// 13. ListReleases & CreateRelease
			releases, err := client.ListReleases(ctx, "acme/zenit-ops", 10)
			if err != nil || len(releases) != 1 || releases[0].TagName != "v1.0.0" {
				t.Fatalf("ListReleases = %+v, err=%v", releases, err)
			}
			createdRel, err := client.CreateRelease(ctx, "acme/zenit-ops", CreateReleaseRequest{
				TagName:    "v1.1.0",
				TargetRef:  "main",
				Name:       "Release 1.1.0",
				Body:       "Changelog",
				Prerelease: true,
			})
			if err != nil || createdRel.TagName != "v1.1.0" || !createdRel.Prerelease || createdRel.ID != "78" {
				t.Fatalf("CreateRelease = %+v, err=%v", createdRel, err)
			}
		})
	}
}

func TestGitHubClient_TestConnectionErrorAndInsecureTLS(t *testing.T) {
	// Self-signed TLS server simulating private GitHub Enterprise Server.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/user" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Bad credentials"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer tlsSrv.Close()

	client := NewGitHubClient(InstanceConfig{
		ID:                 "ghe-self-signed",
		BaseURL:            tlsSrv.URL,
		Token:              "ghp_invalid_token_value",
		InsecureSkipVerify: true,
	})

	res := client.TestConnection(context.Background())
	if res.OK {
		t.Fatalf("expected TestConnection to fail on 401")
	}
	if !strings.Contains(res.Error, "Bad credentials") {
		t.Fatalf("expected error to include 'Bad credentials', got %q", res.Error)
	}
	if strings.Contains(res.Error, "ghp_invalid_token_value") {
		t.Fatalf("error must never leak raw token: %q", res.Error)
	}
}

func TestGitHubClient_ValidateOwnerRepoAndPipelineID(t *testing.T) {
	valid := []string{"acme/zenit-ops", "acme/.github", "my-org/my.repo_1"}
	for _, p := range valid {
		owner, repo, err := githubParseOwnerRepo(p)
		if err != nil || owner == "" || repo == "" {
			t.Errorf("githubParseOwnerRepo(%q) failed unexpectedly: %v", p, err)
		}
	}

	invalid := []string{
		"",
		"onlyowner",
		"a/b/c",
		"/acme/repo",
		"acme/repo/",
		"../etc/passwd",
		"acme/..",
		"acme/.",
		"../repo",
		"acme/foo..bar",
		"acme/repo?foo=bar",
		"acme/repo#frag",
		"acme/re%20po",
		"acme/re po",
		"acme\\repo",
	}
	for _, p := range invalid {
		if _, _, err := githubParseOwnerRepo(p); err == nil {
			t.Errorf("githubParseOwnerRepo(%q) expected error, got nil", p)
		}
	}

	if _, err := githubValidatePipelineID("123456"); err != nil {
		t.Errorf("githubValidatePipelineID('123456') unexpected err: %v", err)
	}
	for _, bad := range []string{"", "../123", "abc", "123/jobs"} {
		if _, err := githubValidatePipelineID(bad); err == nil {
			t.Errorf("githubValidatePipelineID(%q) expected error, got nil", bad)
		}
	}
}
