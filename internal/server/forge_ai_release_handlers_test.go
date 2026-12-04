package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func initTestRepoWithCommit(t *testing.T, dir string) {
	t.Helper()
	runGitCmd(t, dir, "init", "-b", "main")
	initTestGitIdentity(t, dir)
	writeTestFile(t, dir, "README.md", "# Test Repo\n")
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "chore: initial commit")
}

func registerRunnerCleanup(t *testing.T, env *integrationEnv, wsID string) {
	t.Helper()
	t.Cleanup(func() {
		if env == nil || env.srv == nil || env.srv.deps.Runner == nil {
			return
		}
		_, _ = env.srv.deps.Runner.StopWorkspace(wsID, true)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			st := env.srv.deps.Runner.State(wsID)
			if st.ActiveJob == nil && len(st.ActiveJobs) == 0 && len(st.Queue) == 0 {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	})
}

func TestLayerChecklistKeyConsistency(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	rootDir := t.TempDir()
	backendDir := filepath.Join(rootDir, "backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatalf("mkdir backend: %v", err)
	}
	initTestRepoWithCommit(t, rootDir)
	initTestRepoWithCommit(t, backendDir)

	ws, err := env.store.AddWorkspace("MultiRepo", rootDir, "core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend API", Path: "backend", Role: "backend"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	customChecklist := []releases.ChecklistItem{
		{ID: "tests", Label: "Backend Tests", Done: true},
		{ID: "contracts", Label: "API Contracts", Done: true},
	}

	env.doJSON(t, http.MethodPut, "/api/releases/"+ws.ID+"/checklist", map[string]any{
		"layerId":   "backend",
		"checklist": customChecklist,
	}, http.StatusOK)

	// 1. Check /api/releases/{wsId}?layerId=backend
	relPlanRaw := env.doJSON(t, http.MethodGet, "/api/releases/"+ws.ID+"?layerId=backend", nil, http.StatusOK)
	relPlan := decodeJSON[releases.ReleasePlan](t, relPlanRaw)
	if len(relPlan.Checklist) != 2 || !relPlan.Checklist[0].Done || relPlan.Checklist[0].Label != "Backend Tests" {
		t.Fatalf("unexpected /api/releases checklist: %+v", relPlan.Checklist)
	}

	// 2. Check /api/workspaces/{id}/forge/releases/plan?layerId=backend -> must match!
	unifiedRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/releases/plan?layerId=backend", nil, http.StatusOK)
	unified := decodeJSON[unifiedReleasePlanResponse](t, unifiedRaw)
	if len(unified.Checklist) != 2 || !unified.Checklist[0].Done || unified.Checklist[0].Label != "Backend Tests" {
		t.Fatalf("expected unified release plan checklist to match layer checklist, got: %+v", unified.Checklist)
	}

	// 3. Root checklist must remain independent (default 5 unchecked items)
	rootUnifiedRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/releases/plan", nil, http.StatusOK)
	rootUnified := decodeJSON[unifiedReleasePlanResponse](t, rootUnifiedRaw)
	if len(rootUnified.Checklist) == 2 && rootUnified.Checklist[0].Label == "Backend Tests" {
		t.Fatalf("root checklist unexpectedly inherited layer checklist: %+v", rootUnified.Checklist)
	}
}

func TestWorkspaceForgePRAIReviewAndFix(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const ghToken = "ghp_test_ai_pr_review_token_123456"
	var ghMock *httptest.Server
	ghMock = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ghToken {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/pulls/12":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":          12,
				"title":           "feat: add payment webhook",
				"body":            "Implements webhook verification.",
				"state":           "open",
				"draft":           false,
				"html_url":        ghMock.URL + "/acme/app/pull/12",
				"mergeable":       false,
				"mergeable_state": "dirty",
				"additions":       25,
				"deletions":       3,
				"changed_files":   2,
				"user":            map[string]any{"login": "dev1"},
				"head":            map[string]any{"ref": "feat/webhook", "sha": "abc1234"},
				"base":            map[string]any{"ref": "main", "sha": "def5678"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/pulls/12/files":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"filename":  "internal/webhook.go",
					"status":    "modified",
					"additions": 3,
					"deletions": 0,
					"changes":   3,
					"patch":     "@@ -10,0 +11,3 @@\n+func verify() {\n+\tapiKey := \"ghp_1234567890abcdefghijklmnop\"\n+}",
				},
				{
					"filename":  "internal/webhook_test.go",
					"status":    "added",
					"additions": 2,
					"deletions": 0,
					"changes":   2,
					"patch":     "@@ -0,0 +1,2 @@\n+package internal\n+// ok",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/issues/12/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":       101,
					"body":     "Please remove hardcoded token and resolve merge conflict.",
					"html_url": ghMock.URL + "/acme/app/pull/12#issuecomment-101",
					"user":     map[string]any{"login": "reviewer1"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/pulls/12/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/actions/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"workflow_runs": []map[string]any{
					{
						"id":          777,
						"name":        "CI",
						"head_branch": "feat/webhook",
						"head_sha":    "abc1234",
						"status":      "completed",
						"conclusion":  "failure",
						"html_url":    ghMock.URL + "/acme/app/actions/runs/777",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/actions/runs/777/jobs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jobs": []map[string]any{
					{
						"id":         888,
						"name":       "unit-tests",
						"status":     "completed",
						"conclusion": "failure",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/actions/jobs/888/logs":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("FAIL internal/webhook_test.go:12 expected 200 got 401\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	addRes := env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":      "Mock GHE",
		"provider":  "github",
		"baseUrl":   ghMock.URL,
		"token":     ghToken,
		"isDefault": true,
	}, http.StatusCreated)
	instID := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, addRes).Instance.ID

	repoDir := t.TempDir()
	initTestRepoWithCommit(t, repoDir)
	runGitCmd(t, repoDir, "remote", "add", "origin", ghMock.URL+"/acme/app.git")

	ws, err := env.store.AddWorkspace("AppRepo", repoDir, "core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	registerRunnerCleanup(t, env, ws.ID)

	// 1. Invalid PR number -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/notanumber/ai-review", map[string]any{}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/0/ai-fix", map[string]any{}, http.StatusBadRequest)

	// 2. AI PR Review with launchAgent=false -> static_only + catches leaked token
	staticRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/12/ai-review", map[string]any{
		"instanceId":  instID,
		"repo":        "acme/app",
		"launchAgent": false,
	}, http.StatusOK)
	staticResp := decodeJSON[struct {
		PR           gitforge.PullRequest `json:"pr"`
		FilesCount   int                  `json:"filesCount"`
		StaticReview reviewer.Report      `json:"staticReview"`
		SafeToMerge  bool                 `json:"safeToMerge"`
		JobID        string               `json:"jobId"`
		Status       string               `json:"status"`
	}](t, staticRaw)

	if staticResp.Status != "static_only" {
		t.Fatalf("expected status=static_only, got %q", staticResp.Status)
	}
	if staticResp.JobID != "" {
		t.Fatalf("expected empty jobId for static_only, got %q", staticResp.JobID)
	}
	if staticResp.FilesCount != 2 {
		t.Fatalf("expected filesCount=2, got %d", staticResp.FilesCount)
	}
	if staticResp.SafeToMerge {
		t.Fatalf("expected safeToMerge=false due to leaked GitHub token in patch")
	}
	if staticResp.StaticReview.CriticalCount < 1 {
		t.Fatalf("expected at least 1 critical finding, got %+v", staticResp.StaticReview)
	}

	// 3. AI PR Review with launchAgent=true -> queued job
	queuedRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/12/ai-review", map[string]any{
		"instanceId":       instID,
		"repo":             "acme/app",
		"launchAgent":      true,
		"autoSubmitReview": true,
	}, http.StatusAccepted)
	queuedResp := decodeJSON[struct {
		JobID  string `json:"jobId"`
		Status string `json:"status"`
	}](t, queuedRaw)
	if queuedResp.Status != "queued" || queuedResp.JobID == "" {
		t.Fatalf("expected queued job for AI PR review, got %+v", queuedResp)
	}

	// 4. AI PR Auto-Fix -> queued job, detects comments & conflicts
	fixRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/12/ai-fix", map[string]any{
		"instanceId":   instID,
		"repo":         "acme/app",
		"instructions": "Use env var for webhook secret",
	}, http.StatusAccepted)
	fixResp := decodeJSON[struct {
		PR               gitforge.PullRequest `json:"pr"`
		JobID            string               `json:"jobId"`
		CommentsIncluded int                  `json:"commentsIncluded"`
		HasConflicts     bool                 `json:"hasConflicts"`
		Status           string               `json:"status"`
	}](t, fixRaw)
	if fixResp.Status != "queued" || fixResp.JobID == "" {
		t.Fatalf("expected queued job for AI PR fix, got %+v", fixResp)
	}
	if fixResp.CommentsIncluded != 1 {
		t.Fatalf("expected commentsIncluded=1, got %d", fixResp.CommentsIncluded)
	}
	if !fixResp.HasConflicts {
		t.Fatalf("expected hasConflicts=true for dirty PR")
	}
}

func TestWorkspaceForgeCreateAndMergePRTaskSync(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const ghToken = "ghp_test_task_sync_token_998877"
	var ghMock *httptest.Server
	ghMock = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ghToken {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v3/repos/acme/app/pulls":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   42,
				"title":    "feat: sync task PR",
				"state":    "open",
				"html_url": ghMock.URL + "/acme/app/pull/42",
				"head":     map[string]any{"ref": "feat/pr-sync"},
				"base":     map[string]any{"ref": "main"},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v3/repos/acme/app/pulls/42/merge":
			_ = json.NewEncoder(w).Encode(map[string]any{"merged": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/app/pulls/42":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   42,
				"title":    "feat: sync task PR",
				"state":    "closed",
				"merged":   true,
				"html_url": ghMock.URL + "/acme/app/pull/42",
				"head":     map[string]any{"ref": "feat/pr-sync"},
				"base":     map[string]any{"ref": "main"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	addRes := env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":      "Mock GHE Sync",
		"provider":  "github",
		"baseUrl":   ghMock.URL,
		"token":     ghToken,
		"isDefault": true,
	}, http.StatusCreated)
	instID := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, addRes).Instance.ID

	repoDir := t.TempDir()
	initTestRepoWithCommit(t, repoDir)
	runGitCmd(t, repoDir, "remote", "add", "origin", ghMock.URL+"/acme/app.git")

	ws, err := env.store.AddWorkspace("SyncApp", repoDir, "core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	createdTask, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{
		Title:  "Implement PR sync",
		Status: tasks.StatusInProgress,
		Branch: "feat/pr-sync",
	})
	if err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}

	// Create PR -> attaches pr.URL to matching task by branch
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs", map[string]any{
		"instanceId":   instID,
		"repo":         "acme/app",
		"title":        "feat: sync task PR",
		"sourceBranch": "feat/pr-sync",
		"targetBranch": "main",
	}, http.StatusCreated)

	updatedTask, ok := env.srv.deps.Tasks.Get(ws.ID, createdTask.ID)
	if !ok {
		t.Fatalf("expected task to exist")
	}
	expectedURL := ghMock.URL + "/acme/app/pull/42"
	if len(updatedTask.PRURLs) != 1 || updatedTask.PRURLs[0] != expectedURL {
		t.Fatalf("expected task PRURLs=[%s], got %v", expectedURL, updatedTask.PRURLs)
	}

	// Merge PR -> transitions matching in_progress task to done
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/merge", map[string]any{
		"instanceId": instID,
		"repo":       "acme/app",
		"method":     "squash",
	}, http.StatusOK)

	mergedTask, ok := env.srv.deps.Tasks.Get(ws.ID, createdTask.ID)
	if !ok {
		t.Fatalf("expected task to exist after merge")
	}
	if mergedTask.Status != tasks.StatusDone {
		t.Fatalf("expected task status to transition to done on PR merge, got %q", mergedTask.Status)
	}
}

func TestWorktreeCreatePRValidation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	repoDir := t.TempDir()
	initTestRepoWithCommit(t, repoDir)
	ws, err := env.store.AddWorkspace("WTWorkspace", repoDir, "core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Missing worktreePath -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/pr", map[string]any{
		"title": "feat: test",
	}, http.StatusBadRequest)

	// Missing title -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/pr", map[string]any{
		"worktreePath": repoDir,
	}, http.StatusBadRequest)

	// Protected path (.git) -> 403
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/pr", map[string]any{
		"worktreePath": filepath.Join(repoDir, ".git"),
		"title":        "feat: evil",
	}, http.StatusForbidden)

	// Path not belonging to workspace -> 403
	outsideDir := t.TempDir()
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/pr", map[string]any{
		"worktreePath": outsideDir,
		"title":        "feat: outside",
	}, http.StatusForbidden)
}

func TestWorkspaceForgeReleasePreflightAndAIPlan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const ghToken = "ghp_test_preflight_token_445566"
	var ghMock *httptest.Server
	ghMock = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ghToken {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/release-app/actions/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"workflow_runs": []map[string]any{
					{
						"id":          500,
						"name":        "Build & Test",
						"head_branch": "main",
						"status":      "completed",
						"conclusion":  "success",
						"html_url":    ghMock.URL + "/acme/release-app/actions/runs/500",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/release-app/pulls":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"number":    9,
					"title":     "feat: release preflight gate",
					"state":     "closed",
					"merged_at": "2026-12-01T10:00:00Z",
					"html_url":  ghMock.URL + "/acme/release-app/pull/9",
					"user":      map[string]any{"login": "alice"},
					"head":      map[string]any{"ref": "feat/preflight"},
					"base":      map[string]any{"ref": "main"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	addRes := env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":      "Mock Release GHE",
		"provider":  "github",
		"baseUrl":   ghMock.URL,
		"token":     ghToken,
		"isDefault": true,
	}, http.StatusCreated)
	instID := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, addRes).Instance.ID

	repoDir := t.TempDir()
	initTestRepoWithCommit(t, repoDir)
	runGitCmd(t, repoDir, "remote", "add", "origin", ghMock.URL+"/acme/release-app.git")
	runGitCmd(t, repoDir, "tag", "v1.0.0")
	writeTestFile(t, repoDir, "feature.go", "package main\n")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "feat: add release preflight gate")

	ws, err := env.store.AddWorkspace("ReleaseApp", repoDir, "core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	registerRunnerCleanup(t, env, ws.ID)

	// Mark all checklist items done
	env.doJSON(t, http.MethodPut, "/api/releases/"+ws.ID+"/checklist", map[string]any{
		"checklist": []releases.ChecklistItem{
			{ID: "tests", Label: "Tests green", Done: true},
		},
	}, http.StatusOK)

	// Add a completed task
	if _, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{
		Title:    "Prepare v1.1.0 release",
		Status:   tasks.StatusDone,
		Priority: tasks.PriorityHigh,
	}); err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}

	// 1. Preflight check
	preflightRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/preflight", map[string]any{
		"instanceId": instID,
		"repo":       "acme/release-app",
		"targetRef":  "main",
	}, http.StatusOK)
	report := decodeJSON[releases.ReleasePreflightReport](t, preflightRaw)

	if len(report.Checks) != 5 {
		t.Fatalf("expected 5 preflight checks, got %d: %+v", len(report.Checks), report.Checks)
	}
	if !report.Ready {
		t.Fatalf("expected Ready=true, got blockers=%v", report.Blockers)
	}
	if report.Score != 100 {
		t.Fatalf("expected Score=100 for all-pass preflight, got %d (checks=%+v)", report.Score, report.Checks)
	}
	if len(report.IncludedPRs) != 1 || report.IncludedPRs[0].Number != 9 {
		t.Fatalf("expected 1 included PR (#9), got %+v", report.IncludedPRs)
	}
	if len(report.IncludedTasks) != 1 || report.IncludedTasks[0].Title != "Prepare v1.1.0 release" {
		t.Fatalf("expected 1 included task, got %+v", report.IncludedTasks)
	}

	// 2. AI Release Plan
	aiPlanRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/ai-plan", map[string]any{
		"instanceId":   instID,
		"repo":         "acme/release-app",
		"instructions": "Keep release notes concise",
	}, http.StatusAccepted)
	aiPlan := decodeJSON[struct {
		JobID        string                          `json:"jobId"`
		Status       string                          `json:"status"`
		Preflight    releases.ReleasePreflightReport `json:"preflight"`
		SuggestedTag string                          `json:"suggestedTag"`
	}](t, aiPlanRaw)

	if aiPlan.Status != "queued" || aiPlan.JobID == "" {
		t.Fatalf("expected queued AI release plan job, got %+v", aiPlan)
	}
	if aiPlan.SuggestedTag != "v1.1.0" {
		t.Fatalf("expected suggestedTag=v1.1.0, got %q", aiPlan.SuggestedTag)
	}
	if !aiPlan.Preflight.Ready || aiPlan.Preflight.Score != 100 {
		t.Fatalf("expected embedded preflight ready=true score=100, got %+v", aiPlan.Preflight)
	}
}
