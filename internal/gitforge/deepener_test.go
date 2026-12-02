package gitforge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGitHubClient_ReviewWorkflowAndCIControl(t *testing.T) {
	ctx := context.Background()
	const token = "ghp_review_workflow_test_token"

	var (
		gotReviewEvent   string
		gotReviewInline  int
		gotIssueState    string
		gotAssignees     []string
		gotCancelCalled  bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/42":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":          42,
				"title":           "Add PR review endpoints",
				"body":            "Full diff + review",
				"state":           "open",
				"html_url":        "https://github.com/acme/app/pull/42",
				"mergeable":       true,
				"mergeable_state": "clean",
				"additions":       84,
				"deletions":       12,
				"changed_files":   3,
				"user":            map[string]string{"login": "alice"},
				"head":            map[string]string{"ref": "feat/review", "sha": "headsha42"},
				"base":            map[string]string{"ref": "main", "sha": "basesha42"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/42/files":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"filename":  "internal/api.go",
					"status":    "modified",
					"additions": 10,
					"deletions": 2,
					"changes":   12,
					"patch":     "@@ -1,2 +1,10 @@\n+func Review() {}",
				},
				{
					"filename":  "assets/logo.png",
					"status":    "added",
					"additions": 0,
					"deletions": 0,
					"changes":   0,
					"patch":     "",
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues/42/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":         101,
					"body":       "General comment first",
					"html_url":   "https://github.com/acme/app/pull/42#issuecomment-101",
					"created_at": "2026-12-01T10:00:00Z",
					"user":       map[string]string{"login": "alice"},
				},
				{
					"id":         103,
					"body":       "General comment third",
					"html_url":   "https://github.com/acme/app/pull/42#issuecomment-103",
					"created_at": "2026-12-01T12:00:00Z",
					"user":       map[string]string{"login": "cara"},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/42/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":         202,
					"body":       "Inline comment second",
					"path":       "internal/api.go",
					"line":       15,
					"side":       "RIGHT",
					"html_url":   "https://github.com/acme/app/pull/42#discussion_r202",
					"created_at": "2026-12-01T11:00:00Z",
					"user":       map[string]string{"login": "bob"},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls/42/reviews":
			var req struct {
				Event    string `json:"event"`
				Body     string `json:"body"`
				Comments []any  `json:"comments"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotReviewEvent = req.Event
			gotReviewInline = len(req.Comments)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           555,
				"state":        reviewEventToState(req.Event),
				"body":         req.Body,
				"html_url":     "https://github.com/acme/app/pull/42#pullrequestreview-555",
				"submitted_at": "2026-12-01T13:00:00Z",
				"user":         map[string]string{"login": "reviewer"},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			var req struct {
				Title     string   `json:"title"`
				Assignees []string `json:"assignees"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotAssignees = req.Assignees
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":    77,
				"title":     req.Title,
				"state":     "open",
				"assignees": []map[string]string{{"login": "alice"}},
			})

		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/issues/77":
			var req struct {
				State string `json:"state"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotIssueState = req.State
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 77,
				"title":  "Assigned issue",
				"state":  req.State,
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/actions/jobs/9001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         9001,
				"name":       "unit-tests",
				"status":     "completed",
				"conclusion": "failure",
			})

		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/actions/jobs/9001/logs":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, strings.Repeat("log line\n", 10000)+"END_OF_JOB_LOG\n")

		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/actions/runs/500/cancel":
			gotCancelCalled = true
			w.WriteHeader(http.StatusAccepted)

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitHubClient(InstanceConfig{
		ID:         "gh-review",
		BaseURL:    srv.URL,
		APIBaseURL: srv.URL,
		Token:      token,
	})

	// GetPullRequest
	pr, err := client.GetPullRequest(ctx, "acme/app", 42)
	if err != nil {
		t.Fatalf("GetPullRequest failed: %v", err)
	}
	if pr.Mergeable != "clean" || pr.HeadSHA != "headsha42" || pr.BaseSHA != "basesha42" || pr.Additions != 84 || pr.ChangedFiles != 3 {
		t.Fatalf("unexpected GetPullRequest result: %+v", pr)
	}

	// ListPullRequestFiles
	files, err := client.ListPullRequestFiles(ctx, "acme/app", 42)
	if err != nil || len(files) != 2 {
		t.Fatalf("ListPullRequestFiles = %+v, err=%v", files, err)
	}
	if files[0].Path != "internal/api.go" || files[0].Binary || !files[1].Binary {
		t.Fatalf("unexpected PRFileDiff entries: %+v", files)
	}

	// ListPullRequestComments (merged & sorted chronologically)
	comments, err := client.ListPullRequestComments(ctx, "acme/app", 42)
	if err != nil || len(comments) != 3 {
		t.Fatalf("ListPullRequestComments = %+v, err=%v", comments, err)
	}
	if comments[0].ID != "101" || comments[1].ID != "202" || comments[1].Path != "internal/api.go" || comments[1].Line != 15 || comments[2].ID != "103" {
		t.Fatalf("comments not properly merged/sorted: %+v", comments)
	}

	// SubmitPullRequestReview
	if _, err := client.SubmitPullRequestReview(ctx, "acme/app", 42, SubmitReviewRequest{Event: "REQUEST_CHANGES"}); err == nil {
		t.Fatal("expected REQUEST_CHANGES with empty body and no comments to fail")
	}
	rev, err := client.SubmitPullRequestReview(ctx, "acme/app", 42, SubmitReviewRequest{
		Event: "REQUEST_CHANGES",
		Body:  "Please handle nil",
		Comments: []ReviewInlineComment{
			{Path: "internal/api.go", Line: 15, Body: "Check error here"},
		},
	})
	if err != nil {
		t.Fatalf("SubmitPullRequestReview failed: %v", err)
	}
	if rev.State != "CHANGES_REQUESTED" || gotReviewEvent != "REQUEST_CHANGES" || gotReviewInline != 1 {
		t.Fatalf("unexpected review result: rev=%+v event=%q inline=%d", rev, gotReviewEvent, gotReviewInline)
	}

	// CreateIssue with assignees + UpdateIssueState
	created, err := client.CreateIssue(ctx, "acme/app", CreateIssueRequest{Title: "Assigned issue", Assignees: []string{"alice"}})
	if err != nil || created.Number != 77 || len(gotAssignees) != 1 || gotAssignees[0] != "alice" {
		t.Fatalf("CreateIssue with assignees failed: created=%+v assignees=%v err=%v", created, gotAssignees, err)
	}
	closedIssue, err := client.UpdateIssueState(ctx, "acme/app", 77, "closed")
	if err != nil || closedIssue.State != "closed" || gotIssueState != "closed" {
		t.Fatalf("UpdateIssueState failed: issue=%+v gotState=%q err=%v", closedIssue, gotIssueState, err)
	}

	// GetPipelineJobLog (tracks Truncated when > 64KB)
	jobLog, err := client.GetPipelineJobLog(ctx, "acme/app", "9001")
	if err != nil {
		t.Fatalf("GetPipelineJobLog failed: %v", err)
	}
	if jobLog.JobName != "unit-tests" || jobLog.Status != "failed" || !jobLog.Truncated || !strings.HasSuffix(jobLog.Log, "END_OF_JOB_LOG\n") {
		t.Fatalf("unexpected GetPipelineJobLog result: name=%q status=%q trunc=%v len=%d", jobLog.JobName, jobLog.Status, jobLog.Truncated, len(jobLog.Log))
	}

	// CancelPipeline
	if err := client.CancelPipeline(ctx, "acme/app", "500"); err != nil || !gotCancelCalled {
		t.Fatalf("CancelPipeline failed: called=%v err=%v", gotCancelCalled, err)
	}
}

func TestGitLabClient_ReviewWorkflowFallbackAndCIControl(t *testing.T) {
	ctx := context.Background()
	const projPath = "zenit/platform/api"
	const encoded = "zenit%2Fplatform%2Fapi"
	const prefix = "/api/v4/projects/" + encoded

	var (
		gotApprove        bool
		gotDiscussion     bool
		gotStateEvent     string
		gotJobsPerPage    string
		gotCancelCalled   bool
		diffsReturn404    = true
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && p == prefix+"/merge_requests/9":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":                   9,
				"title":                 "GitLab MR review",
				"state":                 "opened",
				"detailed_merge_status": "mergeable",
				"changes_count":         "2",
				"source_branch":         "feat/gl",
				"target_branch":         "main",
				"web_url":               "https://git.internal/zenit/platform/api/-/merge_requests/9",
				"diff_refs": map[string]string{
					"base_sha":  "glbase111",
					"start_sha": "glstart111",
					"head_sha":  "glhead222",
				},
			})

		case r.Method == http.MethodGet && p == prefix+"/merge_requests/9/diffs":
			if diffsReturn404 {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"message":"404 Not Found"}`)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"old_path": "a.go", "new_path": "a.go", "diff": "@@ -1 +1,2 @@\n-old\n+new\n+more\n"},
			})

		case r.Method == http.MethodGet && p == prefix+"/merge_requests/9/changes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"changes": []map[string]any{
					{"old_path": "old.go", "new_path": "new.go", "renamed_file": true, "diff": "@@ -1 +1 @@\n-x\n+y\n"},
				},
			})

		case r.Method == http.MethodGet && p == prefix+"/merge_requests/9/notes":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 1, "body": "added 1 commit", "system": true, "author": map[string]string{"username": "bot"}},
				{
					"id": 2, "body": "Looks good overall", "system": false,
					"author": map[string]string{"username": "alice"}, "created_at": "2026-12-01T10:00:00Z",
				},
				{
					"id": 3, "body": "Rename variable", "system": false,
					"author": map[string]string{"username": "bob"}, "created_at": "2026-12-01T11:00:00Z",
					"position": map[string]any{"new_path": "new.go", "new_line": 22},
				},
			})

		case r.Method == http.MethodPost && p == prefix+"/merge_requests/9/approve":
			gotApprove = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 99})

		case r.Method == http.MethodPost && p == prefix+"/merge_requests/9/notes":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 300, "author": map[string]string{"username": "reviewer"}, "created_at": "2026-12-01T12:00:00Z"})

		case r.Method == http.MethodPost && p == prefix+"/merge_requests/9/discussions":
			gotDiscussion = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "disc-1"})

		case r.Method == http.MethodPut && p == prefix+"/issues/14":
			var req struct {
				StateEvent string `json:"state_event"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotStateEvent = req.StateEvent
			_ = json.NewEncoder(w).Encode(map[string]any{"iid": 14, "title": "GL Issue", "state": "closed"})

		case r.Method == http.MethodGet && p == prefix+"/pipelines/701/jobs":
			gotJobsPerPage = r.URL.Query().Get("per_page")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 88, "name": "test", "stage": "test", "status": "failed"},
			})

		case r.Method == http.MethodGet && p == prefix+"/jobs/88":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 88, "name": "test", "stage": "test", "status": "failed"})

		case r.Method == http.MethodGet && p == prefix+"/jobs/88/trace":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "job 88 failed trace\n")

		case r.Method == http.MethodPost && p == prefix+"/pipelines/701/cancel":
			gotCancelCalled = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 701, "status": "canceled"})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitLabClient(InstanceConfig{
		ID:         "gl-review",
		BaseURL:    srv.URL,
		APIBaseURL: srv.URL + "/api/v4",
		Token:      "glpat-review-token",
	})

	// GetPullRequest
	mr, err := client.GetPullRequest(ctx, projPath, 9)
	if err != nil {
		t.Fatalf("GetPullRequest failed: %v", err)
	}
	if mr.Mergeable != "mergeable" || mr.HeadSHA != "glhead222" || mr.BaseSHA != "glbase111" || mr.ChangedFiles != 2 {
		t.Fatalf("unexpected MR metadata: %+v", mr)
	}

	// ListPullRequestFiles falls back to /changes on 404.
	filesFallback, err := client.ListPullRequestFiles(ctx, projPath, 9)
	if err != nil || len(filesFallback) != 1 || filesFallback[0].Status != "renamed" || filesFallback[0].OldPath != "old.go" || filesFallback[0].Additions != 1 || filesFallback[0].Deletions != 1 {
		t.Fatalf("unexpected /changes fallback files: %+v, err=%v", filesFallback, err)
	}
	// Now enable /diffs.
	diffsReturn404 = false
	filesDirect, err := client.ListPullRequestFiles(ctx, projPath, 9)
	if err != nil || len(filesDirect) != 1 || filesDirect[0].Additions != 2 || filesDirect[0].Deletions != 1 {
		t.Fatalf("unexpected /diffs files: %+v, err=%v", filesDirect, err)
	}

	// ListPullRequestComments filters out system notes and keeps inline positions.
	comments, err := client.ListPullRequestComments(ctx, projPath, 9)
	if err != nil || len(comments) != 2 {
		t.Fatalf("ListPullRequestComments = %+v, err=%v", comments, err)
	}
	if comments[1].Path != "new.go" || comments[1].Line != 22 || comments[1].Side != "RIGHT" {
		t.Fatalf("unexpected inline MR comment: %+v", comments[1])
	}

	// SubmitPullRequestReview (APPROVE + body + positioned inline comment)
	rev, err := client.SubmitPullRequestReview(ctx, projPath, 9, SubmitReviewRequest{
		Event: "APPROVE",
		Body:  "LGTM!",
		Comments: []ReviewInlineComment{
			{Path: "new.go", Line: 22, Body: "Tiny nit"},
		},
	})
	if err != nil || rev.State != "APPROVED" || !gotApprove || !gotDiscussion {
		t.Fatalf("SubmitPullRequestReview failed: rev=%+v approve=%v disc=%v err=%v", rev, gotApprove, gotDiscussion, err)
	}

	// UpdateIssueState
	closedIssue, err := client.UpdateIssueState(ctx, projPath, 14, "closed")
	if err != nil || closedIssue.State != "closed" || gotStateEvent != "close" {
		t.Fatalf("UpdateIssueState failed: issue=%+v event=%q err=%v", closedIssue, gotStateEvent, err)
	}

	// fetchPipelineJobs sends per_page=100, GetPipelineJobLog, CancelPipeline
	if _, err := client.GetPipelineFailedLog(ctx, projPath, "701"); err != nil {
		t.Fatalf("GetPipelineFailedLog failed: %v", err)
	}
	if gotJobsPerPage != "100" {
		t.Fatalf("expected fetchPipelineJobs per_page=100, got %q", gotJobsPerPage)
	}
	jLog, err := client.GetPipelineJobLog(ctx, projPath, "88")
	if err != nil || jLog.JobName != "test" || jLog.Stage != "test" || !strings.Contains(jLog.Log, "job 88 failed trace") {
		t.Fatalf("GetPipelineJobLog = %+v, err=%v", jLog, err)
	}
	if err := client.CancelPipeline(ctx, projPath, "701"); err != nil || !gotCancelCalled {
		t.Fatalf("CancelPipeline failed: called=%v err=%v", gotCancelCalled, err)
	}
}

func TestGitHubClient_PaginationIssuesAndMergedPRs(t *testing.T) {
	ctx := context.Background()

	var issuePages, prPages int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page <= 0 {
			page = 1
		}

		switch r.URL.Path {
		case "/repos/acme/prheavy/issues":
			issuePages++
			if page < 3 {
				w.Header().Set("Link", fmt.Sprintf(`<http://example/issues?page=%d>; rel="next"`, page+1))
			}
			switch page {
			case 1:
				// Page 1 has ONLY pull requests.
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 1, "title": "PR 1", "state": "open", "pull_request": map[string]string{"url": "u1"}},
					{"number": 2, "title": "PR 2", "state": "open", "pull_request": map[string]string{"url": "u2"}},
				})
			case 2:
				// Page 2 has 1 PR and 1 real issue.
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 3, "title": "PR 3", "state": "open", "pull_request": map[string]string{"url": "u3"}},
					{"number": 4, "title": "Real Issue 4", "state": "open"},
				})
			case 3:
				// Page 3 has 2 real issues.
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 5, "title": "Real Issue 5", "state": "open"},
					{"number": 6, "title": "Real Issue 6", "state": "open"},
				})
			}

		case "/repos/acme/prheavy/pulls":
			prPages++
			if page < 3 {
				w.Header().Set("Link", fmt.Sprintf(`<http://example/pulls?page=%d>; rel="next"`, page+1))
			}
			switch page {
			case 1:
				// Page 1 has ONLY closed-not-merged PRs.
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 10, "title": "Abandoned 10", "state": "closed", "merged_at": ""},
				})
			case 2:
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 11, "title": "Merged 11", "state": "closed", "merged_at": "2026-12-01T10:00:00Z"},
				})
			case 3:
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"number": 12, "title": "Merged 12", "state": "closed", "merged_at": "2026-12-01T11:00:00Z"},
				})
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitHubClient(InstanceConfig{ID: "gh-page", BaseURL: srv.URL, APIBaseURL: srv.URL, Token: "tok"})

	issues, err := client.ListIssues(ctx, "acme/prheavy", "open", 3)
	if err != nil {
		t.Fatalf("ListIssues paginated failed: %v", err)
	}
	if issuePages != 3 || len(issues) != 3 || issues[0].Number != 4 || issues[1].Number != 5 || issues[2].Number != 6 {
		t.Fatalf("expected 3 real issues across 3 pages, got pages=%d issues=%+v", issuePages, issues)
	}

	merged, err := client.ListPullRequests(ctx, "acme/prheavy", "merged", 2)
	if err != nil {
		t.Fatalf("ListPullRequests(merged) paginated failed: %v", err)
	}
	if prPages != 3 || len(merged) != 2 || merged[0].Number != 11 || merged[1].Number != 12 {
		t.Fatalf("expected 2 merged PRs across 3 pages, got pages=%d merged=%+v", prPages, merged)
	}
}

func TestPipelineFailedLog_FairPerJobBudgetsAndExpiredResilience(t *testing.T) {
	ctx := context.Background()

	// Helper payload: 12KB log ending with a distinct job marker.
	makeBigLog := func(marker string) string {
		return strings.Repeat("x", 12*1024) + "\n" + marker + "\n"
	}

	t.Run("GitHub fair budgets and expired job resilience", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/acme/ci/actions/runs/10/jobs":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jobs": []map[string]any{
						{"id": 1, "name": "lint", "status": "completed", "conclusion": "failure"},
						{"id": 2, "name": "unit", "status": "completed", "conclusion": "failure"},
						{"id": 3, "name": "e2e", "status": "completed", "conclusion": "failure"},
					},
				})
			case "/repos/acme/ci/actions/jobs/1/logs":
				_, _ = io.WriteString(w, makeBigLog("GH_JOB1_MARKER"))
			case "/repos/acme/ci/actions/jobs/2/logs":
				_, _ = io.WriteString(w, makeBigLog("GH_JOB2_MARKER"))
			case "/repos/acme/ci/actions/jobs/3/logs":
				_, _ = io.WriteString(w, makeBigLog("GH_JOB3_MARKER"))
			case "/repos/acme/ci/actions/runs/11/jobs":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jobs": []map[string]any{
						{"id": 4, "name": "expired-job", "status": "completed", "conclusion": "failure"},
						{"id": 5, "name": "live-job", "status": "completed", "conclusion": "failure"},
					},
				})
			case "/repos/acme/ci/actions/jobs/4/logs":
				w.WriteHeader(http.StatusGone)
				_, _ = io.WriteString(w, `{"message":"log expired"}`)
			case "/repos/acme/ci/actions/jobs/5/logs":
				_, _ = io.WriteString(w, "GH_LIVE_JOB_OK\n")
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewGitHubClient(InstanceConfig{ID: "gh-ci", BaseURL: srv.URL, APIBaseURL: srv.URL, Token: "tok"})
		out, err := c.GetPipelineFailedLog(ctx, "acme/ci", "10")
		if err != nil {
			t.Fatalf("GitHub GetPipelineFailedLog(3 jobs) failed: %v", err)
		}
		for _, marker := range []string{"=== Job: lint ===", "GH_JOB1_MARKER", "=== Job: unit ===", "GH_JOB2_MARKER", "=== Job: e2e ===", "GH_JOB3_MARKER"} {
			if !strings.Contains(out, marker) {
				t.Fatalf("GitHub multi-job failed log missing %q (len=%d)", marker, len(out))
			}
		}
		if len(out) > githubMaxFailedLogTotalBytes {
			t.Fatalf("GitHub multi-job failed log exceeded 24KB total budget: %d bytes", len(out))
		}

		resilient, err := c.GetPipelineFailedLog(ctx, "acme/ci", "11")
		if err != nil || !strings.Contains(resilient, "GH_LIVE_JOB_OK") {
			t.Fatalf("GitHub expired-job resilience failed: out=%q err=%v", resilient, err)
		}
	})

	t.Run("GitLab fair budgets and expired job resilience", func(t *testing.T) {
		const prefix = "/api/v4/projects/acme%2Fci"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.EscapedPath()
			switch p {
			case prefix + "/pipelines/20/jobs":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": 101, "name": "lint", "stage": "check", "status": "failed"},
					{"id": 102, "name": "unit", "stage": "test", "status": "failed"},
					{"id": 103, "name": "e2e", "stage": "verify", "status": "failed"},
				})
			case prefix + "/jobs/101/trace":
				_, _ = io.WriteString(w, makeBigLog("GL_JOB1_MARKER"))
			case prefix + "/jobs/102/trace":
				_, _ = io.WriteString(w, makeBigLog("GL_JOB2_MARKER"))
			case prefix + "/jobs/103/trace":
				_, _ = io.WriteString(w, makeBigLog("GL_JOB3_MARKER"))
			case prefix + "/pipelines/21/jobs":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": 201, "name": "expired", "stage": "test", "status": "failed"},
					{"id": 202, "name": "alive", "stage": "test", "status": "failed"},
				})
			case prefix + "/jobs/201/trace":
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"message":"trace erased"}`)
			case prefix + "/jobs/202/trace":
				_, _ = io.WriteString(w, "GL_ALIVE_JOB_OK\n")
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := NewGitLabClient(InstanceConfig{ID: "gl-ci", BaseURL: srv.URL, APIBaseURL: srv.URL + "/api/v4", Token: "glpat-tok"})
		out, err := c.GetPipelineFailedLog(ctx, "acme/ci", "20")
		if err != nil {
			t.Fatalf("GitLab GetPipelineFailedLog(3 jobs) failed: %v", err)
		}
		for _, marker := range []string{"=== Job: lint (check) ===", "GL_JOB1_MARKER", "=== Job: unit (test) ===", "GL_JOB2_MARKER", "=== Job: e2e (verify) ===", "GL_JOB3_MARKER"} {
			if !strings.Contains(out, marker) {
				t.Fatalf("GitLab multi-job failed log missing %q (len=%d)", marker, len(out))
			}
		}
		if len(out) > gitlabMaxFailedLogTotalBytes {
			t.Fatalf("GitLab multi-job failed log exceeded 24KB total budget: %d bytes", len(out))
		}

		resilient, err := c.GetPipelineFailedLog(ctx, "acme/ci", "21")
		if err != nil || !strings.Contains(resilient, "GL_ALIVE_JOB_OK") {
			t.Fatalf("GitLab expired-job resilience failed: out=%q err=%v", resilient, err)
		}
	})
}

func TestEnvTokenFallbacks_SyncAndImplicitGitHub(t *testing.T) {
	ctx := context.Background()
	t.Setenv("GH_TOKEN", "ghp_env_fallback_token_999")
	t.Setenv("GITLAB_TOKEN", "glpat_env_fallback_token_888")

	// 1. resolveEffectiveAuthToken resolves GH_TOKEN and GITLAB_TOKEN.
	ghTok, ghSrc := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com"})
	if ghTok != "ghp_env_fallback_token_999" || ghSrc != "env" {
		t.Fatalf("GitHub env fallback = (%q, %q), want (ghp_env_fallback_token_999, env)", ghTok, ghSrc)
	}
	glTok, glSrc := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://gitlab.com"})
	if glTok != "glpat_env_fallback_token_888" || glSrc != "env" {
		t.Fatalf("GitLab env fallback = (%q, %q), want (glpat_env_fallback_token_888, env)", glTok, glSrc)
	}

	// 2. syncResolveTarget picks up GH_TOKEN even when no github.com instance is saved in Store!
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	repoDir := t.TempDir()
	runDeepenerGit(t, repoDir, "init", "-b", "main")
	runDeepenerGit(t, repoDir, "remote", "add", "origin", "https://github.com/acme/demo.git")

	target, err := svc.syncResolveTarget(ctx, repoDir, "", "")
	if err != nil {
		t.Fatalf("syncResolveTarget failed: %v", err)
	}
	if !target.hasInst || !target.hasToken || target.inst.Token != "ghp_env_fallback_token_999" {
		t.Fatalf("expected syncResolveTarget to resolve GH_TOKEN for implicit github.com: %+v", target)
	}

	// 3. Verify DetectRepo reports HasAuth=true when GH_TOKEN is set.
	detected := svc.DetectRepo(ctx, repoDir)
	if !detected.Detected || !detected.HasAuth {
		t.Fatalf("expected DetectRepo to report HasAuth=true with GH_TOKEN, got %+v", detected)
	}
}

func TestStoreUpdate_PartialPreservationAndPatch(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	created, err := store.Add(InstanceConfig{
		Name:               "Self-Hosted GitLab",
		Provider:           ProviderGitLab,
		BaseURL:            "https://git.company.de/gitlab",
		Token:              "glpat-initial-secret",
		DefaultNamespace:   "platform",
		InsecureSkipVerify: true,
		IsDefault:          true,
	})
	if err != nil {
		t.Fatalf("Store.Add failed: %v", err)
	}

	// 1. Partial JSON payload omitting DefaultNamespace, InsecureSkipVerify, IsDefault must preserve them!
	var partialFromJSON InstanceConfig
	if err := json.Unmarshal([]byte(`{"name":"Renamed GitLab"}`), &partialFromJSON); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Update(created.ID, partialFromJSON)
	if err != nil {
		t.Fatalf("Store.Update(partial JSON) failed: %v", err)
	}
	if updated.Name != "Renamed GitLab" || updated.DefaultNamespace != "platform" || !updated.InsecureSkipVerify || !updated.IsDefault {
		t.Fatalf("partial JSON update clobbered omitted fields: %+v", updated)
	}

	// 2. Explicit false / empty JSON payload must clear those fields.
	var clearFromJSON InstanceConfig
	if err := json.Unmarshal([]byte(`{"defaultNamespace":"","insecureSkipVerify":false,"isDefault":false}`), &clearFromJSON); err != nil {
		t.Fatal(err)
	}
	cleared, err := store.Update(created.ID, clearFromJSON)
	if err != nil {
		t.Fatalf("Store.Update(explicit clear JSON) failed: %v", err)
	}
	if cleared.DefaultNamespace != "" || cleared.InsecureSkipVerify || cleared.IsDefault {
		t.Fatalf("explicit clear JSON did not clear fields: %+v", cleared)
	}

	// 3. Store.UpdatePatch with explicit pointers.
	ns := "core-team"
	skip := true
	patched, err := store.UpdatePatch(created.ID, InstancePatch{
		DefaultNamespace:   &ns,
		InsecureSkipVerify: &skip,
	})
	if err != nil {
		t.Fatalf("Store.UpdatePatch failed: %v", err)
	}
	if patched.DefaultNamespace != "core-team" || !patched.InsecureSkipVerify || patched.Name != "Renamed GitLab" {
		t.Fatalf("unexpected UpdatePatch result: %+v", patched)
	}
}

func TestParseRemoteURL_SelfHostedGitLabSubpath(t *testing.T) {
	p1, err := ParseRemoteURL("https://git.company.de/gitlab/org/repo.git")
	if err != nil {
		t.Fatalf("ParseRemoteURL(/gitlab/org/repo.git) failed: %v", err)
	}
	if p1.BaseURL != "https://git.company.de/gitlab" || p1.Owner != "org" || p1.Repo != "repo" || p1.FullPath != "org/repo" || p1.ProviderGuess != ProviderGitLab {
		t.Fatalf("unexpected ParseRemoteURL for /gitlab subpath: %+v", p1)
	}

	p2, err := ParseRemoteURL("https://git.company.de/gitlab/org/sub/repo.git")
	if err != nil {
		t.Fatalf("ParseRemoteURL(/gitlab/org/sub/repo.git) failed: %v", err)
	}
	if p2.BaseURL != "https://git.company.de/gitlab" || p2.Owner != "org/sub" || p2.Repo != "repo" || p2.FullPath != "org/sub/repo" {
		t.Fatalf("unexpected ParseRemoteURL for nested /gitlab subpath: %+v", p2)
	}

	// ApplyInstanceBasePath handles custom mount points like /scm and avoids double-stripping /gitlab.
	p3, err := ParseRemoteURL("https://git.company.de/scm/team/service.git")
	if err != nil {
		t.Fatal(err)
	}
	p3Applied := ApplyInstanceBasePath(p3, "https://git.company.de/scm")
	if p3Applied.BaseURL != "https://git.company.de/scm" || p3Applied.Owner != "team" || p3Applied.Repo != "service" || p3Applied.FullPath != "team/service" {
		t.Fatalf("unexpected ApplyInstanceBasePath(/scm): %+v", p3Applied)
	}

	p1NoDouble := ApplyInstanceBasePath(p1, "https://git.company.de/gitlab")
	if p1NoDouble.FullPath != "org/repo" || p1NoDouble.BaseURL != "https://git.company.de/gitlab" {
		t.Fatalf("ApplyInstanceBasePath double-stripped /gitlab: %+v", p1NoDouble)
	}
}

func TestReleasePipeline_CreateTagFalseBreakingBodyAndAncestry(t *testing.T) {
	ctx := context.Background()

	bareRemote := t.TempDir()
	runDeepenerGit(t, bareRemote, "init", "--bare")

	repoDir := t.TempDir()
	runDeepenerGit(t, repoDir, "init", "-b", "main")
	runDeepenerGit(t, repoDir, "config", "user.name", "Release Tester")
	runDeepenerGit(t, repoDir, "config", "user.email", "rel@zenit.de")
	runDeepenerGit(t, repoDir, "config", "commit.gpgsign", "false")
	runDeepenerGit(t, repoDir, "remote", "add", "origin", bareRemote)

	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644)
	runDeepenerGit(t, repoDir, "add", "main.go")
	runDeepenerGit(t, repoDir, "commit", "-m", "initial commit")
	runDeepenerGit(t, repoDir, "tag", "-a", "v1.0.0", "-m", "v1.0.0")
	firstSHA := strings.TrimSpace(runDeepenerGit(t, repoDir, "rev-parse", "HEAD"))

	// Create an unrelated side branch with a higher tag v9.0.0 to test HEAD ancestry tag detection.
	runDeepenerGit(t, repoDir, "checkout", "-b", "experiment/v9")
	_ = os.WriteFile(filepath.Join(repoDir, "exp.txt"), []byte("exp\n"), 0o644)
	runDeepenerGit(t, repoDir, "add", "exp.txt")
	runDeepenerGit(t, repoDir, "commit", "-m", "feat: experimental v9")
	runDeepenerGit(t, repoDir, "tag", "-a", "v9.0.0", "-m", "v9.0.0")

	// Switch back to main and add a commit with BREAKING CHANGE: in the commit body!
	runDeepenerGit(t, repoDir, "checkout", "main")
	_ = os.WriteFile(filepath.Join(repoDir, "api.go"), []byte("package main\n// v2\n"), 0o644)
	runDeepenerGit(t, repoDir, "add", "api.go")
	runDeepenerGit(t, repoDir, "commit", "-m", "feat(api): new auth scheme", "-m", "Details.\n\nBREAKING CHANGE: legacy header removed")
	runDeepenerGit(t, repoDir, "push", "-u", "origin", "main")

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// 1. BuildReleaseChangelog must pick v1.0.0 via git describe (not unrelated v9.0.0!)
	// and detect BREAKING CHANGE in commit body -> BreakingCount=1, Recommended=v2.0.0.
	cl, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
	if err != nil {
		t.Fatalf("BuildReleaseChangelog failed: %v", err)
	}
	if cl.LatestTag != "v1.0.0" {
		t.Fatalf("expected LatestTag=v1.0.0 from HEAD ancestry, got %q", cl.LatestTag)
	}
	if cl.BreakingCount != 1 || cl.BumpOptions.Recommended != "v2.0.0" {
		t.Fatalf("expected BreakingCount=1 and Recommended=v2.0.0 from commit body footer, got breaking=%d opts=%+v", cl.BreakingCount, cl.BumpOptions)
	}

	// 2. PublishRelease with CreateTag=false && PushTag=true MUST NOT create a missing tag!
	missingRes, missingErr := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
		TagName:             "v2.0.0",
		CreateTag:           false,
		PushTag:             true,
		PublishForgeRelease: false,
	})
	if missingErr == nil || missingRes.OK {
		t.Fatalf("expected PublishRelease(CreateTag=false, PushTag=true) to fail when tag does not exist locally: res=%+v", missingRes)
	}
	// Verify tag was NOT created locally.
	checkCmd := exec.Command("git", "-C", repoDir, "rev-parse", "-q", "--verify", "refs/tags/v2.0.0")
	if checkCmd.Run() == nil {
		t.Fatal("PublishRelease with CreateTag=false unexpectedly created local tag v2.0.0")
	}

	// 3. Create tag v2.0.0 manually pointing to firstSHA; PublishRelease(CreateTag=false, PushTag=true)
	// must push THAT existing tag without recreating or moving it to HEAD!
	runDeepenerGit(t, repoDir, "tag", "-a", "v2.0.0", firstSHA, "-m", "manual pre-existing tag")
	pushRes, pushErr := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
		TagName:             "v2.0.0",
		CreateTag:           false,
		PushTag:             true,
		PublishForgeRelease: false,
	})
	if pushErr != nil || !pushRes.OK || !pushRes.PushedTag || pushRes.CreatedTag {
		t.Fatalf("PublishRelease(CreateTag=false, PushTag=true on existing tag) failed: res=%+v err=%v", pushRes, pushErr)
	}
	if pushRes.CommitSHA != firstSHA {
		t.Fatalf("expected pushed tag CommitSHA=%s (pre-existing tag target), got %s", firstSHA, pushRes.CommitSHA)
	}
	remoteTagSHA := strings.TrimSpace(runDeepenerGit(t, bareRemote, "rev-list", "-n", "1", "refs/tags/v2.0.0"))
	if remoteTagSHA != firstSHA {
		t.Fatalf("remote tag points to %s, want %s (tag should not have been recreated)", remoteTagSHA, firstSHA)
	}
}

func runDeepenerGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}
