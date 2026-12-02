package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

func doWave2GitForgeJSON(t *testing.T, handler http.Handler, method, target string, payload any, wantStatus int) []byte {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s: expected status %d, got %d; body=%s", method, target, wantStatus, rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func TestWave2ForgeListReposSearchFallback(t *testing.T) {
	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const glToken = "glpat-search-fallback-123"
	var (
		mu              sync.Mutex
		recordedQueries []string
	)

	glMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != glToken {
			http.Error(w, `{"message":"401 Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v4/projects" {
			q := r.URL.Query().Get("search")
			mu.Lock()
			recordedQueries = append(recordedQueries, q)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":                  101,
					"name":                "repo-" + q,
					"path_with_namespace": "acme/" + q,
					"web_url":             "https://git.acme.local/acme/" + q,
					"http_url_to_repo":    "https://git.acme.local/acme/" + q + ".git",
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer glMock.Close()

	addResp := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Search Test GitLab",
		"provider": "gitlab",
		"baseUrl":  glMock.URL,
		"token":    glToken,
	}, http.StatusCreated))

	// 1. Frontend sends ?search=... (P0 bug fix)
	respSearch := decodeJSON[struct {
		Repos []gitforge.RemoteRepo `json:"repos"`
	}](t, env.doJSON(t, http.MethodGet, "/api/forges/"+addResp.Instance.ID+"/repos?search=backend&limit=10", nil, http.StatusOK))
	if len(respSearch.Repos) != 1 || respSearch.Repos[0].Name != "repo-backend" {
		t.Fatalf("expected search=backend result, got %+v", respSearch.Repos)
	}

	// 2. Legacy/CLI ?q=... still works
	respQ := decodeJSON[struct {
		Repos []gitforge.RemoteRepo `json:"repos"`
	}](t, env.doJSON(t, http.MethodGet, "/api/forges/"+addResp.Instance.ID+"/repos?q=frontend&limit=10", nil, http.StatusOK))
	if len(respQ.Repos) != 1 || respQ.Repos[0].Name != "repo-frontend" {
		t.Fatalf("expected q=frontend result, got %+v", respQ.Repos)
	}

	// 3. When both are provided, q takes precedence over search
	respBoth := decodeJSON[struct {
		Repos []gitforge.RemoteRepo `json:"repos"`
	}](t, env.doJSON(t, http.MethodGet, "/api/forges/"+addResp.Instance.ID+"/repos?q=primary&search=secondary", nil, http.StatusOK))
	if len(respBoth.Repos) != 1 || respBoth.Repos[0].Name != "repo-primary" {
		t.Fatalf("expected q=primary precedence, got %+v", respBoth.Repos)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recordedQueries) != 3 || recordedQueries[0] != "backend" || recordedQueries[1] != "frontend" || recordedQueries[2] != "primary" {
		t.Fatalf("unexpected upstream search queries: %+v", recordedQueries)
	}
}

func TestWave2CloneForgeSecurityAndAdvancedCloneGroup(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	// Add a dummy forge instance for /api/forges/{forgeId}/clone tests
	addResp := decodeJSON[struct {
		Instance gitforge.InstanceConfig `json:"instance"`
	}](t, env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Local GitLab",
		"provider": "gitlab",
		"baseUrl":  "https://git.example.local",
		"token":    "glpat-dummy-token",
	}, http.StatusCreated))
	forgeID := addResp.Instance.ID

	// Create a symlink inside a benign temp dir pointing to the protected DataDir
	safeTemp := t.TempDir()
	symlinkToDataDir := filepath.Join(safeTemp, "escape-link")
	if err := os.Symlink(env.srv.deps.DataDir, symlinkToDataDir); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	// Security consistency checks on POST /api/forges/{forgeId}/clone
	forbiddenTargets := []struct {
		name       string
		targetDir  string
		folderName string
	}{
		{name: "dataDir direct", targetDir: env.srv.deps.DataDir, folderName: "repo"},
		{name: "tilde ssh", targetDir: "~/.ssh", folderName: "repo"},
		{name: "tilde zenit-ops", targetDir: "~/.zenit-ops", folderName: "repo"},
		{name: "symlink to dataDir", targetDir: symlinkToDataDir, folderName: "repo"},
		{name: "nested under symlink to dataDir", targetDir: filepath.Join(symlinkToDataDir, "nested"), folderName: "repo"},
		{name: "restricted folderName .ssh", targetDir: safeTemp, folderName: ".ssh"},
		{name: "restricted folderName .zenit-ops", targetDir: safeTemp, folderName: ".zenit-ops"},
		{name: "traversal into .ssh", targetDir: safeTemp, folderName: "../.ssh"},
	}
	for _, tc := range forbiddenTargets {
		t.Run("forge-clone/"+tc.name, func(t *testing.T) {
			env.doJSON(t, http.MethodPost, "/api/forges/"+forgeID+"/clone", map[string]any{
				"cloneUrl":   "https://git.example.local/acme/app.git",
				"targetDir":  tc.targetDir,
				"folderName": tc.folderName,
			}, http.StatusForbidden)
		})
		t.Run("advanced-clone/"+tc.name, func(t *testing.T) {
			env.doJSON(t, http.MethodPost, "/api/git/clone", map[string]any{
				"cloneUrl":   "https://git.example.local/acme/app.git",
				"targetDir":  tc.targetDir,
				"folderName": tc.folderName,
			}, http.StatusForbidden)
		})
	}

	// Empty targetDir & non-restricted folderName traversal -> 400
	env.doJSON(t, http.MethodPost, "/api/forges/"+forgeID+"/clone", map[string]any{
		"cloneUrl":  "https://git.example.local/acme/app.git",
		"targetDir": "",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/forges/"+forgeID+"/clone", map[string]any{
		"cloneUrl":   "https://git.example.local/acme/app.git",
		"targetDir":  safeTemp,
		"folderName": "../escape-dir",
	}, http.StatusBadRequest)

	// Verify POST /api/git/clone honors optional `group` when addAsWorkspace=true
	httpRoot := t.TempDir()
	bareRepoPath := filepath.Join(httpRoot, "grouped.git")
	if err := os.MkdirAll(bareRepoPath, 0o755); err != nil {
		t.Fatalf("mkdir bareRepoPath: %v", err)
	}
	runGitCmd(t, bareRepoPath, "init", "--bare", "-b", "main")

	seedDir := t.TempDir()
	runGitCmd(t, seedDir, "init", "-b", "main")
	initTestGitIdentity(t, seedDir)
	runGitCmd(t, seedDir, "remote", "add", "origin", bareRepoPath)
	writeTestFile(t, seedDir, "README.md", "# Grouped\n")
	runGitCmd(t, seedDir, "add", ".")
	runGitCmd(t, seedDir, "commit", "-m", "init")
	runGitCmd(t, seedDir, "push", "-u", "origin", "main")
	runGitCmd(t, bareRepoPath, "update-server-info")

	gitHTTP := httptest.NewServer(http.FileServer(http.Dir(httpRoot)))
	defer gitHTTP.Close()

	cloneTarget := t.TempDir()
	cloneResp := decodeJSON[struct {
		Clone     gitforge.CloneResult `json:"clone"`
		Workspace *config.Workspace    `json:"workspace"`
	}](t, env.doJSON(t, http.MethodPost, "/api/git/clone", map[string]any{
		"cloneUrl":       gitHTTP.URL + "/grouped.git",
		"targetDir":      cloneTarget,
		"folderName":     "grouped-app",
		"branch":         "main",
		"addAsWorkspace": true,
		"workspaceName":  "Grouped App",
		"group":          "Platform",
	}, http.StatusCreated))
	if cloneResp.Workspace == nil {
		t.Fatalf("expected workspace to be registered")
	}
	if cloneResp.Workspace.Name != "Grouped App" || cloneResp.Workspace.Group != "Platform" {
		t.Fatalf("expected Name='Grouped App' Group='Platform', got %+v", cloneResp.Workspace)
	}
}

func TestWave2ForgePRReviewIssueStateAndCIJobHandlers(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	const ghToken = "ghp_wave2_review_secret_987654"
	var (
		mu              sync.Mutex
		submittedEvents []string
		submittedInline int
		issueStates     []string
		canceledRuns    []string
	)

	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ghToken {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/pulls/42":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":          42,
				"title":           "feat: add PR review studio",
				"body":            "Full diff and inline comments",
				"state":           "open",
				"draft":           false,
				"mergeable":       true,
				"mergeable_state": "clean",
				"additions":       25,
				"deletions":       7,
				"changed_files":   3,
				"html_url":        "https://ghe.acme.local/acme/service/pull/42",
				"user":            map[string]any{"login": "alice"},
				"head":            map[string]any{"ref": "feat/review", "sha": "headsha123"},
				"base":            map[string]any{"ref": "main", "sha": "basesha456"},
				"labels":          []map[string]any{{"name": "devops"}},
			})

		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/pulls/42/files":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"filename":  "internal/api/review.go",
					"status":    "modified",
					"additions": 20,
					"deletions": 5,
					"changes":   25,
					"patch":     "@@ -1,2 +1,3 @@\n package api\n+// review\n",
				},
			})

		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/issues/42/comments":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":         1001,
					"body":       "Looks promising overall",
					"html_url":   "https://ghe.acme.local/acme/service/pull/42#issuecomment-1001",
					"user":       map[string]any{"login": "bob"},
					"created_at": "2026-06-01T10:00:00Z",
				},
			})

		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/pulls/42/comments":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id":         2001,
					"body":       "Check nil guard here",
					"path":       "internal/api/review.go",
					"line":       14,
					"side":       "RIGHT",
					"html_url":   "https://ghe.acme.local/acme/service/pull/42#discussion_r2001",
					"user":       map[string]any{"login": "carol"},
					"created_at": "2026-06-01T10:05:00Z",
				},
			})

		case r.Method == http.MethodPost && path == "/api/v3/repos/acme/service/pulls/42/reviews":
			var reqBody struct {
				Event    string `json:"event"`
				Body     string `json:"body"`
				Comments []any  `json:"comments"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			mu.Lock()
			submittedEvents = append(submittedEvents, reqBody.Event)
			submittedInline += len(reqBody.Comments)
			mu.Unlock()
			state := "COMMENTED"
			if reqBody.Event == "APPROVE" {
				state = "APPROVED"
			} else if reqBody.Event == "REQUEST_CHANGES" {
				state = "CHANGES_REQUESTED"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           3001,
				"state":        state,
				"body":         reqBody.Body,
				"html_url":     "https://ghe.acme.local/acme/service/pull/42#pullrequestreview-3001",
				"user":         map[string]any{"login": "reviewer"},
				"submitted_at": "2026-06-01T11:00:00Z",
			})

		case r.Method == http.MethodPatch && path == "/api/v3/repos/acme/service/issues/12":
			var reqBody struct {
				State string `json:"state"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			mu.Lock()
			issueStates = append(issueStates, reqBody.State)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   12,
				"title":    "Fix flaky test",
				"state":    reqBody.State,
				"html_url": "https://ghe.acme.local/acme/service/issues/12",
				"user":     map[string]any{"login": "alice"},
			})

		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/actions/jobs/5001":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         5001,
				"name":       "unit-tests",
				"status":     "completed",
				"conclusion": "failure",
			})

		case r.Method == http.MethodGet && path == "/api/v3/repos/acme/service/actions/jobs/5001/logs":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("step 1: go test ./...\nFAIL internal/api 0.42s\n"))

		case r.Method == http.MethodPost && path == "/api/v3/repos/acme/service/actions/runs/901/cancel":
			mu.Lock()
			canceledRuns = append(canceledRuns, "901")
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	// Register GHE instance
	env.doJSON(t, http.MethodPost, "/api/forges", map[string]any{
		"name":     "Acme GHE",
		"provider": "github",
		"baseUrl":  ghMock.URL,
		"token":    ghToken,
	}, http.StatusCreated)

	// Workspace with root repo + layer repo pointing at mock GHE
	rootRepo := t.TempDir()
	runGitCmd(t, rootRepo, "init")
	runGitCmd(t, rootRepo, "remote", "add", "origin", ghMock.URL+"/acme/other.git")

	layerRepo := filepath.Join(rootRepo, "services", "api")
	if err := os.MkdirAll(layerRepo, 0o755); err != nil {
		t.Fatalf("mkdir layerRepo: %v", err)
	}
	runGitCmd(t, layerRepo, "init")
	runGitCmd(t, layerRepo, "remote", "add", "origin", ghMock.URL+"/acme/service.git")

	ws, err := env.store.AddWorkspace("ForgeReviewWS", rootRepo, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "api", Name: "API Service", Path: filepath.Join("services", "api")},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}", env.srv.handleWorkspaceForgePRDetail)
	mux.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}/files", env.srv.handleWorkspaceForgePRFiles)
	mux.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}/comments", env.srv.handleWorkspaceForgePRComments)
	mux.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/review", env.srv.handleWorkspaceForgePRReview)
	mux.HandleFunc("POST /api/workspaces/{id}/forge/issues/{number}/state", env.srv.handleWorkspaceForgeIssueState)
	mux.HandleFunc("GET /api/workspaces/{id}/forge/pipelines/jobs/{jobId}/log", env.srv.handleWorkspaceForgeJobLog)
	mux.HandleFunc("POST /api/workspaces/{id}/forge/pipelines/{pipelineId}/cancel", env.srv.handleWorkspaceForgeCancelPipeline)

	// 1. PR Detail via layerId=api
	prDetailResp := decodeJSON[struct {
		PR   gitforge.PullRequest       `json:"pr"`
		Repo gitforge.DetectedForgeRepo `json:"repo"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/42?layerId=api", nil, http.StatusOK))
	if prDetailResp.PR.Number != 42 || prDetailResp.PR.Mergeable != "clean" ||
		prDetailResp.PR.Additions != 25 || prDetailResp.PR.Deletions != 7 ||
		prDetailResp.PR.ChangedFiles != 3 || prDetailResp.PR.HeadSHA != "headsha123" ||
		prDetailResp.PR.BaseSHA != "basesha456" {
		t.Fatalf("unexpected PR detail: %+v", prDetailResp.PR)
	}
	if prDetailResp.Repo.FullPath != "acme/service" || prDetailResp.Repo.LayerID != "api" {
		t.Fatalf("unexpected resolved repo: %+v", prDetailResp.Repo)
	}

	// Invalid PR number -> 400; unknown layer -> 404
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/0?layerId=api", nil, http.StatusBadRequest)
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/42?layerId=missing", nil, http.StatusNotFound)

	// 2. PR Files
	prFilesResp := decodeJSON[struct {
		Files []gitforge.PRFileDiff `json:"files"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/42/files?layerId=api", nil, http.StatusOK))
	if len(prFilesResp.Files) != 1 || prFilesResp.Files[0].Path != "internal/api/review.go" || prFilesResp.Files[0].Additions != 20 {
		t.Fatalf("unexpected PR files: %+v", prFilesResp.Files)
	}

	// 3. PR Comments (general + inline)
	prCommentsResp := decodeJSON[struct {
		Comments []gitforge.PRComment `json:"comments"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/42/comments?layerId=api", nil, http.StatusOK))
	if len(prCommentsResp.Comments) != 2 {
		t.Fatalf("expected 2 PR comments, got %+v", prCommentsResp.Comments)
	}
	if prCommentsResp.Comments[1].Path != "internal/api/review.go" || prCommentsResp.Comments[1].Line != 14 {
		t.Fatalf("unexpected inline comment: %+v", prCommentsResp.Comments[1])
	}

	// 4. PR Review submission + validation
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/review", map[string]any{
		"layerId": "api",
		"event":   "INVALID_EVENT",
		"body":    "nope",
	}, http.StatusBadRequest)
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/review", map[string]any{
		"layerId": "api",
		"event":   "REQUEST_CHANGES",
	}, http.StatusBadRequest)
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/review", map[string]any{
		"layerId": "api",
		"event":   "COMMENT",
		"comments": []map[string]any{
			{"path": "a.go", "line": 0, "body": "bad line"},
		},
	}, http.StatusBadRequest)

	reviewResp := decodeJSON[struct {
		Review gitforge.PRReviewResult `json:"review"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/review", map[string]any{
		"layerId": "api",
		"event":   "REQUEST_CHANGES",
		"body":    "Please fix nil check",
		"comments": []map[string]any{
			{"path": "internal/api/review.go", "line": 14, "side": "RIGHT", "body": "Guard nil here"},
		},
	}, http.StatusOK))
	if reviewResp.Review.State != "CHANGES_REQUESTED" || reviewResp.Review.ID != "3001" {
		t.Fatalf("unexpected review response: %+v", reviewResp.Review)
	}

	approveResp := decodeJSON[struct {
		Review gitforge.PRReviewResult `json:"review"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/prs/42/review", map[string]any{
		"layerId": "api",
		"event":   "APPROVE",
	}, http.StatusOK))
	if approveResp.Review.State != "APPROVED" {
		t.Fatalf("expected APPROVED, got %+v", approveResp.Review)
	}

	// 5. Issue State update + validation
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/issues/12/state", map[string]any{
		"layerId": "api",
		"state":   "archived",
	}, http.StatusBadRequest)

	closedIssueResp := decodeJSON[struct {
		Issue gitforge.Issue `json:"issue"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/issues/12/state", map[string]any{
		"layerId": "api",
		"state":   "closed",
	}, http.StatusOK))
	if closedIssueResp.Issue.State != "closed" || closedIssueResp.Issue.Number != 12 {
		t.Fatalf("unexpected closed issue response: %+v", closedIssueResp.Issue)
	}

	reopenedIssueResp := decodeJSON[struct {
		Issue gitforge.Issue `json:"issue"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/issues/12/state", map[string]any{
		"layerId": "api",
		"state":   "open",
	}, http.StatusOK))
	if reopenedIssueResp.Issue.State != "open" {
		t.Fatalf("unexpected reopened issue response: %+v", reopenedIssueResp.Issue)
	}

	// 6. CI Job Log
	jobLogResp := decodeJSON[struct {
		Repo gitforge.DetectedForgeRepo `json:"repo"`
		gitforge.CIJobLog
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/pipelines/jobs/5001/log?layerId=api", nil, http.StatusOK))
	if jobLogResp.JobID != "5001" || jobLogResp.JobName != "unit-tests" || !strings.Contains(jobLogResp.Log, "FAIL internal/api") {
		t.Fatalf("unexpected job log response: %+v", jobLogResp)
	}

	// 7. Cancel Pipeline
	cancelResp := decodeJSON[struct {
		Canceled   bool   `json:"canceled"`
		PipelineID string `json:"pipelineId"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/pipelines/901/cancel", map[string]any{
		"layerId": "api",
	}, http.StatusOK))
	if !cancelResp.Canceled || cancelResp.PipelineID != "901" {
		t.Fatalf("unexpected cancel response: %+v", cancelResp)
	}

	// Verify upstream side effects
	mu.Lock()
	defer mu.Unlock()
	if len(submittedEvents) != 2 || submittedEvents[0] != "REQUEST_CHANGES" || submittedEvents[1] != "APPROVE" || submittedInline != 1 {
		t.Fatalf("unexpected review submissions: events=%+v inline=%d", submittedEvents, submittedInline)
	}
	if len(issueStates) != 2 || issueStates[0] != "closed" || issueStates[1] != "open" {
		t.Fatalf("unexpected issue state updates: %+v", issueStates)
	}
	if len(canceledRuns) != 1 || canceledRuns[0] != "901" {
		t.Fatalf("unexpected canceled runs: %+v", canceledRuns)
	}

	// Guard: nil forge service -> 503
	env.srv.deps.Forge = nil
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/forge/prs/42", nil, http.StatusServiceUnavailable)
}

func TestWave2GitClientPatchConflictBlameAndFileAtCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init", "-b", "main")
	initTestGitIdentity(t, repoDir)

	initialContent := "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\n"
	writeTestFile(t, repoDir, "app.txt", initialContent)
	runGitCmd(t, repoDir, "add", "app.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: initial app.txt")
	firstSHA := strings.TrimSpace(runGitOutput(t, repoDir, "rev-parse", "HEAD"))

	v2Content := "line1\nline2-v2\nline3\nline4\nline5\nline6\nline7\nline8\n"
	writeTestFile(t, repoDir, "app.txt", v2Content)
	runGitCmd(t, repoDir, "add", "app.txt")
	runGitCmd(t, repoDir, "commit", "-m", "chore: update line2")

	env := newIntegrationEnv(t, "secret-token")
	ws, err := env.store.AddWorkspace("GitClientWave2WS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/workspaces/{id}/git/client/stage-patch", env.srv.handleGitClientStagePatch)
	mux.HandleFunc("POST /api/workspaces/{id}/git/client/unstage-patch", env.srv.handleGitClientUnstagePatch)
	mux.HandleFunc("POST /api/workspaces/{id}/git/client/discard-patch", env.srv.handleGitClientDiscardPatch)
	mux.HandleFunc("GET /api/workspaces/{id}/git/client/conflict/detail", env.srv.handleGitClientConflictDetail)
	mux.HandleFunc("POST /api/workspaces/{id}/git/client/conflict/save", env.srv.handleGitClientSaveConflict)
	mux.HandleFunc("GET /api/workspaces/{id}/git/client/blame", env.srv.handleGitClientBlame)
	mux.HandleFunc("GET /api/workspaces/{id}/git/client/file-at-commit", env.srv.handleGitClientFileAtCommit)

	// 1. Blame + maxLines cap
	blameResp := decodeJSON[struct {
		Path  string             `json:"path"`
		Lines []gitops.BlameLine `json:"lines"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/blame?path=app.txt&maxLines=3", nil, http.StatusOK))
	if blameResp.Path != "app.txt" || len(blameResp.Lines) != 3 {
		t.Fatalf("expected 3 blame lines, got %+v", blameResp)
	}
	if blameResp.Lines[1].Content != "line2-v2" || blameResp.Lines[1].Summary != "chore: update line2" {
		t.Fatalf("unexpected blame line 2: %+v", blameResp.Lines[1])
	}
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/blame", nil, http.StatusBadRequest)

	// 2. FileAtCommit
	fileAtResp := decodeJSON[struct {
		SHA     string `json:"sha"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/file-at-commit?sha="+firstSHA+"&path=app.txt", nil, http.StatusOK))
	if fileAtResp.Content != initialContent {
		t.Fatalf("expected v1 content %q, got %q", initialContent, fileAtResp.Content)
	}
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/file-at-commit?path=app.txt", nil, http.StatusBadRequest)
	doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/file-at-commit?sha="+firstSHA, nil, http.StatusBadRequest)

	// 3. Stage, Unstage & Discard Patch (two separated hunks)
	writeTestFile(t, repoDir, "app.txt", "line1-mod\nline2-v2\nline3\nline4\nline5\nline6\nline7\nline8-mod\n")
	hunk1Patch := strings.Join([]string{
		"diff --git a/app.txt b/app.txt",
		"--- a/app.txt",
		"+++ b/app.txt",
		"@@ -1 +1 @@",
		"-line1",
		"+line1-mod",
		"",
	}, "\n")

	stagePatchResp := decodeJSON[struct {
		Action  string                   `json:"action"`
		Success bool                     `json:"success"`
		Status  gitops.WorkingTreeStatus `json:"status"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stage-patch", map[string]any{
		"patch": hunk1Patch,
	}, http.StatusOK))
	if !stagePatchResp.Success || len(stagePatchResp.Status.Staged) != 1 || len(stagePatchResp.Status.Unstaged) != 1 {
		t.Fatalf("expected partial staged+unstaged after stage-patch, got %+v", stagePatchResp)
	}

	unstagePatchResp := decodeJSON[struct {
		Success bool                     `json:"success"`
		Status  gitops.WorkingTreeStatus `json:"status"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/unstage-patch", map[string]any{
		"patch": hunk1Patch,
	}, http.StatusOK))
	if !unstagePatchResp.Success || len(unstagePatchResp.Status.Staged) != 0 || len(unstagePatchResp.Status.Unstaged) != 1 {
		t.Fatalf("expected 0 staged and 1 unstaged after unstage-patch, got %+v", unstagePatchResp)
	}

	discardPatchResp := decodeJSON[struct {
		Success bool                     `json:"success"`
		Status  gitops.WorkingTreeStatus `json:"status"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/discard-patch", map[string]any{
		"patch": hunk1Patch,
	}, http.StatusOK))
	if !discardPatchResp.Success || len(discardPatchResp.Status.Unstaged) != 1 {
		t.Fatalf("expected hunk2 still unstaged after discarding hunk1, got %+v", discardPatchResp)
	}
	afterDiscardRaw, err := os.ReadFile(filepath.Join(repoDir, "app.txt"))
	if err != nil {
		t.Fatalf("read app.txt: %v", err)
	}
	if !strings.HasPrefix(string(afterDiscardRaw), "line1\n") || !strings.Contains(string(afterDiscardRaw), "line8-mod") {
		t.Fatalf("expected line1 reverted and line8-mod preserved, got %q", string(afterDiscardRaw))
	}
	// Clean working tree before conflict test
	runGitCmd(t, repoDir, "checkout", "--", "app.txt")

	// Empty patch validation -> 400
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stage-patch", map[string]any{
		"patch": "   ",
	}, http.StatusBadRequest)

	// 4. Conflict Detail & Save Conflict
	writeTestFile(t, repoDir, "conflict.txt", "base line\n")
	runGitCmd(t, repoDir, "add", "conflict.txt")
	runGitCmd(t, repoDir, "commit", "-m", "base conflict file")

	runGitCmd(t, repoDir, "checkout", "-b", "feature/conflict")
	writeTestFile(t, repoDir, "conflict.txt", "theirs line\n")
	runGitCmd(t, repoDir, "add", "conflict.txt")
	runGitCmd(t, repoDir, "commit", "-m", "theirs change")

	runGitCmd(t, repoDir, "checkout", "main")
	writeTestFile(t, repoDir, "conflict.txt", "ours line\n")
	runGitCmd(t, repoDir, "add", "conflict.txt")
	runGitCmd(t, repoDir, "commit", "-m", "ours change")

	mergeCmd := exec.Command("git", "merge", "feature/conflict")
	mergeCmd.Dir = repoDir
	if out, mErr := mergeCmd.CombinedOutput(); mErr == nil {
		t.Fatalf("expected merge conflict, got clean merge: %s", string(out))
	}

	conflictDetail := decodeJSON[struct {
		gitops.ConflictDetail
		Current string `json:"current"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/conflict/detail?path=conflict.txt", nil, http.StatusOK))
	if conflictDetail.Base != "base line\n" || conflictDetail.Ours != "ours line\n" || conflictDetail.Theirs != "theirs line\n" {
		t.Fatalf("unexpected 3-way conflict detail: %+v", conflictDetail.ConflictDetail)
	}
	if conflictDetail.Current == "" || conflictDetail.Current != conflictDetail.Working {
		t.Fatalf("expected current to mirror working content, got current=%q working=%q", conflictDetail.Current, conflictDetail.Working)
	}
	if conflictDetail.OursTheirsSwapped || conflictDetail.InProgressOp != "merge" {
		t.Fatalf("expected merge conflict with oursTheirsSwapped=false, got %+v", conflictDetail.ConflictDetail)
	}

	// Save conflict resolution with stage=true
	saveResp := decodeJSON[struct {
		Success bool                     `json:"success"`
		Staged  bool                     `json:"staged"`
		Status  gitops.WorkingTreeStatus `json:"status"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/conflict/save", map[string]any{
		"path":    "conflict.txt",
		"content": "ours + theirs resolved\n",
		"stage":   true,
	}, http.StatusOK))
	if !saveResp.Success || !saveResp.Staged || len(saveResp.Status.Conflicted) != 0 {
		t.Fatalf("expected conflict cleared & staged, got %+v", saveResp)
	}
	resolvedBytes, err := os.ReadFile(filepath.Join(repoDir, "conflict.txt"))
	if err != nil {
		t.Fatalf("read conflict.txt: %v", err)
	}
	if string(resolvedBytes) != "ours + theirs resolved\n" {
		t.Fatalf("unexpected resolved content: %q", string(resolvedBytes))
	}

	// Path traversal rejected on save-conflict -> 400
	doWave2GitForgeJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/conflict/save", map[string]any{
		"path":    "../escape.txt",
		"content": "bad",
		"stage":   false,
	}, http.StatusBadRequest)
}

func TestWave2WorktreeMergeOptionsRemoveBranchAndLockUnlock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init", "-b", "main")
	initTestGitIdentity(t, repoDir)
	writeTestFile(t, repoDir, "main.txt", "root\n")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "initial commit")

	env := newIntegrationEnv(t, "secret-token")
	ws, err := env.store.AddWorkspace("WorktreeWave2WS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Helper to create worktree through live route
	createWT := func(name, branch string) worktree.WorktreeInfo {
		t.Helper()
		resp := decodeJSON[struct {
			Worktree worktree.WorktreeInfo `json:"worktree"`
		}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees", map[string]any{
			"name":   name,
			"branch": branch,
		}, http.StatusCreated))
		return resp.Worktree
	}

	// 1. Lock & Unlock worktree
	wtLock := createWT("lock-demo", "agent/lock-demo")
	wtMux := http.NewServeMux()
	wtMux.HandleFunc("POST /api/workspaces/{id}/worktrees/lock", env.srv.handleLockWorktree)
	wtMux.HandleFunc("POST /api/workspaces/{id}/worktrees/unlock", env.srv.handleUnlockWorktree)

	lockResp := decodeJSON[struct {
		Locked bool   `json:"locked"`
		Path   string `json:"path"`
		Reason string `json:"reason"`
	}](t, doWave2GitForgeJSON(t, wtMux, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/lock", map[string]any{
		"path":   wtLock.Path,
		"reason": "active agent session",
	}, http.StatusOK))
	if !lockResp.Locked || lockResp.Reason != "active agent session" {
		t.Fatalf("unexpected lock response: %+v", lockResp)
	}

	// Verify list reflects locked=true
	listLocked := decodeJSON[worktree.ListResponse](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/worktrees", nil, http.StatusOK))
	foundLocked := false
	for _, wt := range listLocked.Worktrees {
		if canonicalWorktreePath(wt.Path) == canonicalWorktreePath(wtLock.Path) && wt.Locked {
			foundLocked = true
		}
	}
	if !foundLocked {
		t.Fatalf("expected worktree %s to be marked locked in list: %+v", wtLock.Path, listLocked.Worktrees)
	}

	// Security: arbitrary non-workspace path cannot be locked -> 403
	doWave2GitForgeJSON(t, wtMux, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/lock", map[string]any{
		"path": t.TempDir(),
	}, http.StatusForbidden)
	// Main worktree cannot be locked -> 400
	doWave2GitForgeJSON(t, wtMux, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/lock", map[string]any{
		"path": repoDir,
	}, http.StatusBadRequest)

	// Unlock worktree
	unlockResp := decodeJSON[struct {
		Locked   bool `json:"locked"`
		Unlocked bool `json:"unlocked"`
	}](t, doWave2GitForgeJSON(t, wtMux, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/unlock", map[string]any{
		"path": wtLock.Path,
	}, http.StatusOK))
	if unlockResp.Locked || !unlockResp.Unlocked {
		t.Fatalf("unexpected unlock response: %+v", unlockResp)
	}

	// 2. Remove worktree with deleteBranch=true
	rmResp := decodeJSON[struct {
		Removed       string `json:"removed"`
		BranchDeleted bool   `json:"branchDeleted"`
	}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/remove", map[string]any{
		"path":         wtLock.Path,
		"force":        true,
		"deleteBranch": true,
	}, http.StatusOK))
	if !rmResp.BranchDeleted {
		t.Fatalf("expected branchDeleted=true, got %+v", rmResp)
	}
	verifyBranchGone := exec.Command("git", "rev-parse", "--verify", "refs/heads/agent/lock-demo")
	verifyBranchGone.Dir = repoDir
	if err := verifyBranchGone.Run(); err == nil {
		t.Fatalf("expected branch agent/lock-demo to be deleted after remove with deleteBranch=true")
	}

	// 3. Merge worktree with strategy=squash, forceDirtySource, deleteAfterMerge, deleteBranch
	wtSquash := createWT("squash-demo", "agent/squash-demo")
	writeTestFile(t, wtSquash.Path, "feature.txt", "squash feature\n")
	runGitCmd(t, wtSquash.Path, "add", "feature.txt")
	runGitCmd(t, wtSquash.Path, "commit", "-m", "feat: add feature.txt")
	// Leave uncommitted dirty file in source worktree
	writeTestFile(t, wtSquash.Path, "dirty.tmp", "uncommitted\n")

	// Without forceDirtySource -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/merge", map[string]any{
		"branch":   "agent/squash-demo",
		"strategy": "squash",
	}, http.StatusBadRequest)

	// With forceDirtySource + deleteAfterMerge + deleteBranch -> 200
	mergeSquash := decodeJSON[worktree.MergeResult](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/merge", map[string]any{
		"branch":           "agent/squash-demo",
		"strategy":         "squash",
		"forceDirtySource": true,
		"deleteAfterMerge": true,
		"deleteBranch":     true,
	}, http.StatusOK))
	if !mergeSquash.Merged || mergeSquash.Strategy != "squash" || !mergeSquash.WorktreeDeleted || !mergeSquash.BranchDeleted {
		t.Fatalf("unexpected squash merge result: %+v", mergeSquash)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "feature.txt")); err != nil {
		t.Fatalf("expected feature.txt merged into main repo: %v", err)
	}
	if _, err := os.Stat(wtSquash.Path); !os.IsNotExist(err) {
		t.Fatalf("expected worktree %s to be deleted after merge", wtSquash.Path)
	}

	// 4. Merge worktree with strategy=ff-only
	wtFF := createWT("ff-demo", "agent/ff-demo")
	writeTestFile(t, wtFF.Path, "ff.txt", "fast-forward\n")
	runGitCmd(t, wtFF.Path, "add", "ff.txt")
	runGitCmd(t, wtFF.Path, "commit", "-m", "feat: ff commit")

	mergeFF := decodeJSON[worktree.MergeResult](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/merge", map[string]any{
		"branch":   "agent/ff-demo",
		"strategy": "ff-only",
	}, http.StatusOK))
	if !mergeFF.Merged || mergeFF.Strategy != "ff-only" {
		t.Fatalf("unexpected ff-only merge result: %+v", mergeFF)
	}
}

func TestWave2GitClientLayerAndRebaseConflict(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	rootDir := t.TempDir()
	runGitCmd(t, rootDir, "init", "-b", "main")
	initTestGitIdentity(t, rootDir)
	writeTestFile(t, rootDir, "root.txt", "root\n")
	runGitCmd(t, rootDir, "add", ".")
	runGitCmd(t, rootDir, "commit", "-m", "root init")

	layerDir := filepath.Join(rootDir, "web")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}
	runGitCmd(t, layerDir, "init", "-b", "main")
	initTestGitIdentity(t, layerDir)
	writeTestFile(t, layerDir, "ui.txt", "base-ui\n")
	runGitCmd(t, layerDir, "add", ".")
	runGitCmd(t, layerDir, "commit", "-m", "layer base")
	layerBaseSHA := strings.TrimSpace(runGitOutput(t, layerDir, "rev-parse", "HEAD"))

	runGitCmd(t, layerDir, "checkout", "-b", "feat/ui")
	writeTestFile(t, layerDir, "ui.txt", "feat-ui\n")
	runGitCmd(t, layerDir, "add", ".")
	runGitCmd(t, layerDir, "commit", "-m", "feat ui change")

	runGitCmd(t, layerDir, "checkout", "main")
	writeTestFile(t, layerDir, "ui.txt", "main-ui\n")
	runGitCmd(t, layerDir, "add", ".")
	runGitCmd(t, layerDir, "commit", "-m", "main ui change")

	// Switch to feat/ui and trigger rebase conflict onto main
	runGitCmd(t, layerDir, "checkout", "feat/ui")
	rebaseCmd := exec.Command("git", "rebase", "main")
	rebaseCmd.Dir = layerDir
	if out, rErr := rebaseCmd.CombinedOutput(); rErr == nil {
		t.Fatalf("expected rebase conflict, got clean rebase: %s", string(out))
	}

	env := newIntegrationEnv(t, "secret-token")
	ws, err := env.store.AddWorkspace("MultiLayerGitWS", rootDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "web", Name: "Web UI", Path: "web"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{id}/git/client/conflict/detail", env.srv.handleGitClientConflictDetail)
	mux.HandleFunc("GET /api/workspaces/{id}/git/client/file-at-commit", env.srv.handleGitClientFileAtCommit)

	// Rebase conflict detail on layerId=web must report oursTheirsSwapped=true
	detail := decodeJSON[struct {
		gitops.ConflictDetail
		Current string `json:"current"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/conflict/detail?path=ui.txt&layerId=web", nil, http.StatusOK))
	if !detail.OursTheirsSwapped || detail.InProgressOp != "rebase" {
		t.Fatalf("expected rebase oursTheirsSwapped=true, got %+v", detail.ConflictDetail)
	}
	if detail.Base != "base-ui\n" || detail.Ours != "main-ui\n" || detail.Theirs != "feat-ui\n" {
		t.Fatalf("unexpected rebase 3-way conflict contents: %+v", detail.ConflictDetail)
	}

	// FileAtCommit on layerId=web resolves inside layer repo
	fileResp := decodeJSON[struct {
		Content string `json:"content"`
	}](t, doWave2GitForgeJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/file-at-commit?sha="+layerBaseSHA+"&path=ui.txt&layerId=web", nil, http.StatusOK))
	if fileResp.Content != "base-ui\n" {
		t.Fatalf("expected layer base content, got %q", fileResp.Content)
	}
}
