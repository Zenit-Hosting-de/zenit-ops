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
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
)

type integrationEnv struct {
	dataDir    string
	token      string
	srv        *Server
	ts         *httptest.Server
	client     *http.Client
	tracker    *telemetry.Tracker
	browserMgr *browser.Manager
	wsRunner   *runner.Runner
	store      *config.Store
}

func newIntegrationEnv(t *testing.T, token string) *integrationEnv {
	t.Helper()

	dataDir := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}

	auth := NewAuthenticatorWithToken(token)
	eventBus := bus.New(filepath.Join(dataDir, "logs"))

	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("telemetry.NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()

	cfg := store.Snapshot()
	registry := providers.NewRegistry(cfg.CustomProvider)

	wsRunner := runner.New(eventBus, registry, store, tracker, guardian, collector)
	pipeEngine := pipeline.NewEngine(eventBus, registry, store, tracker, guardian)

	relService, err := releases.NewService(dataDir)
	if err != nil {
		t.Fatalf("releases.NewService: %v", err)
	}
	k8sService := k8s.NewService()

	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	handoffStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	schedEngine, err := scheduler.NewEngine(
		dataDir,
		eventBus,
		scheduler.DefaultExecutor(store, wsRunner, handoffStore, tracker),
	)
	if err != nil {
		t.Fatalf("scheduler.NewEngine: %v", err)
	}

	browserMgr := browser.NewManager(dataDir)
	devstackMgr := devstack.NewManager(dataDir, eventBus)
	graphEngine := codegraph.NewEngine(store, eventBus)
	selfUpdater := updater.New("0.9.0-test")

	wsRunner.SetSSHStore(sshStore)
	wsRunner.SetMemoryStore(memStore)
	wsRunner.SetHandoffStore(handoffStore)
	pipeEngine.SetSSHStore(sshStore)
	pipeEngine.SetMemoryStore(memStore)

	srv := New(Dependencies{
		Version:     "0.9.0-test",
		DataDir:     dataDir,
		Port:        3333,
		LocalURL:    "http://127.0.0.1:3333",
		LANURL:      "http://192.168.1.50:3333",
		Auth:        auth,
		Store:       store,
		Bus:         eventBus,
		Registry:    registry,
		Runner:      wsRunner,
		Pipeline:    pipeEngine,
		Tracker:     tracker,
		Guardian:    guardian,
		Releases:    relService,
		Kubernetes:  k8sService,
		SSH:         sshStore,
		Memory:      memStore,
		Tasks:       taskStore,
		Handoff:     handoffStore,
		Scheduler:   schedEngine,
		Browser:     browserMgr,
		DevStack:    devstackMgr,
		GraphEngine: graphEngine,
		Updater:     selfUpdater,
	})

	ts := httptest.NewServer(srv.Handler())

	env := &integrationEnv{
		dataDir:    dataDir,
		token:      token,
		srv:        srv,
		ts:         ts,
		client:     &http.Client{Timeout: 15 * time.Second},
		tracker:    tracker,
		browserMgr: browserMgr,
		wsRunner:   wsRunner,
		store:      store,
	}

	t.Cleanup(func() {
		for _, ws := range store.ListWorkspaces() {
			wsRunner.StopWorkspace(ws.ID, true)
		}
		graphEngine.StopWatcher()
		devstackMgr.StopAllGlobal()
		ts.Close()
		_ = browserMgr.Close()
		// Runs write their state in the background; settle them before TempDir is removed.
		pipeEngine.AbortAllActive()
		pipeEngine.FlushPersistence()
	})

	return env
}

func (e *integrationEnv) doJSON(t *testing.T, method, path string, payload any, wantStatus int) []byte {
	t.Helper()

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s %s payload: %v", method, path, err)
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, e.ts.URL+path, body)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: got status %d, want %d; body=%s", method, path, resp.StatusCode, wantStatus, string(respBody))
	}
	return respBody
}

func decodeJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal JSON failed: %v\nraw=%s", err, string(raw))
	}
	return out
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\noutput: %s", strings.Join(args, " "), err, string(out))
	}
}

type fixtureRepo struct {
	path                  string
	claudeMDContent       string
	claudeSettingsContent string
}

func createFixtureGitRepo(t *testing.T) fixtureRepo {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	repoDir := t.TempDir()

	claudeMDContent := "# Protected CLAUDE.md\nZenit Ops MUST NEVER modify or overwrite this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"owner\": \"claude-code\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-fixture\n\ngo 1.22\n",
		"internal/greeter/greeter.go": `package greeter

import "fmt"

// Greet returns a deterministic greeting message.
func Greet(name string) string {
	return fmt.Sprintf("Hello, %s!", name)
}
`,
		"main.go": `package main

import (
	"fmt"

	"example.com/zenit-fixture/internal/greeter"
)

func runMainFlow() string {
	return greeter.Greet("Zenit")
}

func main() {
	fmt.Println(runMainFlow())
}
`,
		"package.json": `{
  "name": "zenit-fixture",
  "version": "1.0.0",
  "scripts": {
    "build": "echo fixture-build",
    "test": "echo fixture-test",
    "lint": "echo fixture-lint"
  }
}
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	for rel, content := range files {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "config", "user.name", "Zenit Integration Test")
	runGitCmd(t, repoDir, "config", "user.email", "integration@zenit.local")
	runGitCmd(t, repoDir, "add", "-A")
	runGitCmd(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-m", "initial fixture commit")

	return fixtureRepo{
		path:                  repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func assertProtectedClaudeFilesUntouched(t *testing.T, fx fixtureRepo) {
	t.Helper()

	gotMD, err := os.ReadFile(filepath.Join(fx.path, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if string(gotMD) != fx.claudeMDContent {
		t.Fatalf("CLAUDE.md was modified!\ngot:  %q\nwant: %q", string(gotMD), fx.claudeMDContent)
	}

	gotSettings, err := os.ReadFile(filepath.Join(fx.path, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	if string(gotSettings) != fx.claudeSettingsContent {
		t.Fatalf(".claude/settings.json was modified!\ngot:  %q\nwant: %q", string(gotSettings), fx.claudeSettingsContent)
	}
}

func TestIntegrationAuthLocalVsLAN(t *testing.T) {
	const testToken = "ZNT8AUTH"
	env := newIntegrationEnv(t, testToken)
	defer env.browserMgr.Close()

	// 1. Live loopback HTTP requests via httptest.NewServer (127.0.0.1) succeed without Bearer token.
	t.Run("loopback_http_without_token", func(t *testing.T) {
		healthBody := env.doJSON(t, http.MethodGet, "/api/health", nil, http.StatusOK)
		health := decodeJSON[map[string]any](t, healthBody)
		if health["status"] != "ok" {
			t.Fatalf("expected health status ok, got %v", health["status"])
		}

		wsBody := env.doJSON(t, http.MethodGet, "/api/workspaces", nil, http.StatusOK)
		wsResp := decodeJSON[struct {
			Workspaces []any `json:"workspaces"`
		}](t, wsBody)
		if wsResp.Workspaces == nil {
			t.Fatalf("expected non-nil workspaces array")
		}

		sysBody := env.doJSON(t, http.MethodGet, "/api/system/info", nil, http.StatusOK)
		sysInfo := decodeJSON[map[string]any](t, sysBody)
		if local, _ := sysInfo["localSession"].(bool); !local {
			t.Fatalf("expected localSession=true on loopback, got %v", sysInfo["localSession"])
		}
		if tok, _ := sysInfo["lanAccessToken"].(string); tok != testToken {
			t.Fatalf("expected lanAccessToken=%q on local loopback, got %q", testToken, tok)
		}
	})

	handler := env.srv.Handler()

	// 2. Simulated LAN requests via httptest.NewRequest + srv.Handler().ServeHTTP enforce Bearer auth.
	t.Run("lan_requests_require_valid_token", func(t *testing.T) {
		// Public health endpoint remains accessible from LAN without token.
		healthReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/health", nil)
		healthReq.RemoteAddr = "192.168.10.55:49152"
		healthRec := httptest.NewRecorder()
		handler.ServeHTTP(healthRec, healthReq)
		if healthRec.Code != http.StatusOK {
			t.Fatalf("LAN GET /api/health: got %d, want 200", healthRec.Code)
		}

		// Protected endpoint from LAN without token -> 401 Unauthorized.
		noTokReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
		noTokReq.RemoteAddr = "192.168.10.55:49152"
		noTokRec := httptest.NewRecorder()
		handler.ServeHTTP(noTokRec, noTokReq)
		if noTokRec.Code != http.StatusUnauthorized {
			t.Fatalf("LAN GET /api/workspaces without token: got %d, want 401", noTokRec.Code)
		}

		// Protected endpoint from LAN with wrong Bearer token -> 401 Unauthorized.
		badTokReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
		badTokReq.RemoteAddr = "192.168.10.55:49152"
		badTokReq.Header.Set("Authorization", "Bearer WRONG999")
		badTokRec := httptest.NewRecorder()
		handler.ServeHTTP(badTokRec, badTokReq)
		if badTokRec.Code != http.StatusUnauthorized {
			t.Fatalf("LAN GET /api/workspaces with wrong token: got %d, want 401", badTokRec.Code)
		}

		// Protected endpoint from LAN with valid Bearer token -> 200 OK.
		okReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
		okReq.RemoteAddr = "192.168.10.55:49152"
		okReq.Header.Set("Authorization", "Bearer "+testToken)
		okRec := httptest.NewRecorder()
		handler.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusOK {
			t.Fatalf("LAN GET /api/workspaces with valid Bearer token: got %d, want 200; body=%s", okRec.Code, okRec.Body.String())
		}

		// Authenticated LAN GET /api/system/info must NOT leak lanAccessToken.
		lanSysReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/system/info", nil)
		lanSysReq.RemoteAddr = "192.168.10.55:49152"
		lanSysReq.Header.Set("Authorization", "Bearer "+testToken)
		lanSysRec := httptest.NewRecorder()
		handler.ServeHTTP(lanSysRec, lanSysReq)
		if lanSysRec.Code != http.StatusOK {
			t.Fatalf("LAN GET /api/system/info with Bearer token: got %d, want 200", lanSysRec.Code)
		}
		lanSys := decodeJSON[map[string]any](t, lanSysRec.Body.Bytes())
		if local, _ := lanSys["localSession"].(bool); local {
			t.Fatalf("expected localSession=false for LAN request")
		}
		if _, leaked := lanSys["lanAccessToken"]; leaked {
			t.Fatalf("lanAccessToken must not be exposed on non-local LAN requests")
		}

		// Loopback with reverse-proxy X-Forwarded-For header is treated as non-local -> 401 without token.
		proxyReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/workspaces", nil)
		proxyReq.RemoteAddr = "127.0.0.1:49152"
		proxyReq.Header.Set("X-Forwarded-For", "10.0.0.25")
		proxyRec := httptest.NewRecorder()
		handler.ServeHTTP(proxyRec, proxyReq)
		if proxyRec.Code != http.StatusUnauthorized {
			t.Fatalf("loopback + X-Forwarded-For without token: got %d, want 401", proxyRec.Code)
		}

		// Loopback with X-Forwarded-For succeeds when valid Bearer token is provided.
		proxyAuthedReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/workspaces", nil)
		proxyAuthedReq.RemoteAddr = "127.0.0.1:49152"
		proxyAuthedReq.Header.Set("X-Forwarded-For", "10.0.0.25")
		proxyAuthedReq.Header.Set("Authorization", "Bearer "+testToken)
		proxyAuthedRec := httptest.NewRecorder()
		handler.ServeHTTP(proxyAuthedRec, proxyAuthedReq)
		if proxyAuthedRec.Code != http.StatusOK {
			t.Fatalf("loopback + X-Forwarded-For with valid Bearer token: got %d, want 200", proxyAuthedRec.Code)
		}

		// POST /api/auth/verify validates LAN tokens accurately.
		verifyBadReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"NOPE"}`))
		verifyBadReq.RemoteAddr = "192.168.10.55:49152"
		verifyBadRec := httptest.NewRecorder()
		handler.ServeHTTP(verifyBadRec, verifyBadReq)
		if verifyBadRec.Code != http.StatusUnauthorized {
			t.Fatalf("LAN POST /api/auth/verify invalid token: got %d, want 401", verifyBadRec.Code)
		}

		verifyGoodReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"`+testToken+`"}`))
		verifyGoodReq.RemoteAddr = "192.168.10.55:49152"
		verifyGoodRec := httptest.NewRecorder()
		handler.ServeHTTP(verifyGoodRec, verifyGoodReq)
		if verifyGoodRec.Code != http.StatusOK {
			t.Fatalf("LAN POST /api/auth/verify valid token: got %d, want 200", verifyGoodRec.Code)
		}
	})
}

func TestIntegrationFullWorkstationAPI(t *testing.T) {
	env := newIntegrationEnv(t, "E2ETOKEN")
	defer env.browserMgr.Close()

	fx := createFixtureGitRepo(t)

	// 1. GET /api/health -> 200
	healthRaw := env.doJSON(t, http.MethodGet, "/api/health", nil, http.StatusOK)
	health := decodeJSON[map[string]any](t, healthRaw)
	if health["status"] != "ok" || health["name"] != "zenit-ops" || health["version"] != "0.9.0-test" {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// 2. POST /api/workspaces -> creates workspace for temp Git repo fixture
	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            "Fixture Workstation",
		"path":            fx.path,
		"group":           "Integration",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	ws := decodeJSON[workspaceView](t, wsRaw)
	if ws.ID == "" {
		t.Fatalf("expected created workspace ID to be non-empty")
	}
	if filepath.Clean(ws.Path) != filepath.Clean(fx.path) {
		t.Fatalf("workspace path mismatch: got %q, want %q", ws.Path, fx.path)
	}
	wsID := ws.ID

	// 3. GET /api/workspaces/{id}/repo/audit & POST /api/workspaces/{id}/repo/optimize
	beforeAuditRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/repo/audit", nil, http.StatusOK)
	beforeAudit := decodeJSON[codegraph.RepoAuditResult](t, beforeAuditRaw)
	if beforeAudit.GraphExists {
		t.Fatalf("expected graphExists=false before optimize")
	}

	optRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+wsID+"/repo/optimize", map[string]any{
		"rebuildGraph":   true,
		"installGitHook": false,
	}, http.StatusOK)
	optRes := decodeJSON[codegraph.RepoOptimizeResult](t, optRaw)
	if optRes.Audit.Score <= beforeAudit.Score {
		t.Fatalf("expected readiness score to improve after optimize: before=%d, after=%d", beforeAudit.Score, optRes.Audit.Score)
	}

	// Verify .zenit-graph/GRAPH_REPORT.md and .agentignore were created.
	graphReportPath := filepath.Join(fx.path, ".zenit-graph", "GRAPH_REPORT.md")
	graphReportBytes, err := os.ReadFile(graphReportPath)
	if err != nil || len(strings.TrimSpace(string(graphReportBytes))) == 0 {
		t.Fatalf("expected non-empty %s, err=%v", graphReportPath, err)
	}
	agentIgnorePath := filepath.Join(fx.path, ".agentignore")
	agentIgnoreBytes, err := os.ReadFile(agentIgnorePath)
	if err != nil || len(strings.TrimSpace(string(agentIgnoreBytes))) == 0 {
		t.Fatalf("expected non-empty %s, err=%v", agentIgnorePath, err)
	}
	// Verify CLAUDE.md and .claude/ were NEVER touched.
	assertProtectedClaudeFilesUntouched(t, fx)

	afterAuditRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/repo/audit", nil, http.StatusOK)
	afterAudit := decodeJSON[codegraph.RepoAuditResult](t, afterAuditRaw)
	if !afterAudit.GraphExists || afterAudit.Score <= beforeAudit.Score {
		t.Fatalf("expected improved audit after optimize: before=%d after=%d graphExists=%v", beforeAudit.Score, afterAudit.Score, afterAudit.GraphExists)
	}

	// 4. GET /api/workspaces/{id}/graph & GET /api/workspaces/{id}/graph/query?q=main
	graphRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/graph", nil, http.StatusOK)
	graphSummary := decodeJSON[codegraph.CodeGraphSummary](t, graphRaw)
	if graphSummary.FileCount == 0 || graphSummary.NodeCount == 0 || len(graphSummary.Nodes) == 0 {
		t.Fatalf("expected populated code graph, got files=%d nodes=%d", graphSummary.FileCount, graphSummary.NodeCount)
	}

	queryRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/graph/query?q=main", nil, http.StatusOK)
	queryRes := decodeJSON[codegraph.GraphQueryResult](t, queryRaw)
	if len(queryRes.MatchedNodes) == 0 {
		t.Fatalf("expected graph query q=main to match at least one node")
	}
	if strings.TrimSpace(queryRes.ContextSnippet) == "" {
		t.Fatalf("expected non-empty contextSnippet for graph query q=main")
	}

	// 5. POST /api/workspaces/{id}/context/preview
	previewRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+wsID+"/context/preview", map[string]any{
		"mode":   "round",
		"prompt": "Update main.go to log startup diagnostics using greeter.Greet",
	}, http.StatusOK)
	preview := decodeJSON[runner.ContextBreakdown](t, previewRaw)
	if len(preview.Sections) == 0 {
		t.Fatalf("expected non-empty context preview sections")
	}
	if preview.TotalTokens <= 0 || preview.PromptTokens <= 0 {
		t.Fatalf("expected positive token counts, got total=%d prompt=%d", preview.TotalTokens, preview.PromptTokens)
	}

	// 6. GET /api/workflows/templates -> returns 6 templates
	tplRaw := env.doJSON(t, http.MethodGet, "/api/workflows/templates", nil, http.StatusOK)
	tplResp := decodeJSON[struct {
		Templates []WorkflowTemplate `json:"templates"`
	}](t, tplRaw)
	if len(tplResp.Templates) != 6 {
		t.Fatalf("expected 6 workflow templates, got %d", len(tplResp.Templates))
	}
	for _, tpl := range tplResp.Templates {
		if tpl.ID == "" || tpl.Title == "" || tpl.Prompt == "" {
			t.Fatalf("invalid workflow template entry: %+v", tpl)
		}
	}

	// Record a deterministic usage entry so context pressure & telemetry summary have real attribution data.
	env.tracker.Record(telemetry.UsageRecord{
		WorkspaceID:   wsID,
		Provider:      "antigravity",
		Model:         "gemini-4-neon",
		Purpose:       "round",
		AgentName:     "master",
		LayerID:       "root",
		TaskSummary:   "Integration test run",
		JobID:         "job-integration-1",
		ContextTokens: 850,
		InputTokens:   2400,
		OutputTokens:  600,
		Source:        "integration-test",
	})

	// 7. POST /api/workspaces/{id}/handoffs & GET /api/workspaces/{id}/handoffs & GET /api/workspaces/{id}/context/pressure
	createHandoffRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+wsID+"/handoffs", map[string]any{
		"title":     "Integration Checkpoint",
		"summary":   "Verified repo optimization and code graph indexing.",
		"nextSteps": []string{"Run diff review", "Verify automations"},
		"trigger":   handoff.TriggerManual,
	}, http.StatusCreated)
	createdHandoff := decodeJSON[struct {
		Handoff handoff.HandoffRecord `json:"handoff"`
	}](t, createHandoffRaw)
	if createdHandoff.Handoff.ID == "" || createdHandoff.Handoff.TokenEstimate <= 0 || strings.TrimSpace(createdHandoff.Handoff.Markdown) == "" {
		t.Fatalf("invalid created handoff: %+v", createdHandoff.Handoff)
	}

	listHandoffsRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/handoffs", nil, http.StatusOK)
	listHandoffs := decodeJSON[struct {
		Handoffs []handoff.HandoffRecord `json:"handoffs"`
	}](t, listHandoffsRaw)
	if len(listHandoffs.Handoffs) != 1 || listHandoffs.Handoffs[0].ID != createdHandoff.Handoff.ID {
		t.Fatalf("expected 1 listed handoff matching %q, got %+v", createdHandoff.Handoff.ID, listHandoffs.Handoffs)
	}

	pressureRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/context/pressure", nil, http.StatusOK)
	pressure := decodeJSON[handoff.ContextPressure](t, pressureRaw)
	if pressure.WorkspaceID != wsID || pressure.ContextWindow <= 0 || pressure.Model == "" {
		t.Fatalf("invalid context pressure payload: %+v", pressure)
	}
	if pressure.Level != handoff.LevelHealthy && pressure.Level != handoff.LevelWarning && pressure.Level != handoff.LevelCritical {
		t.Fatalf("unexpected context pressure level: %q", pressure.Level)
	}
	if pressure.LastHandoffAt == nil {
		t.Fatalf("expected lastHandoffAt to be populated after creating a handoff")
	}

	// 8. GET /api/workspaces/{id}/review/diff -> scans real git repo diff cleanly
	mainGoPath := filepath.Join(fx.path, "main.go")
	origMain, err := os.ReadFile(mainGoPath)
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	updatedMain := string(origMain) + "\nfunc healthBanner() string {\n\treturn \"ok\"\n}\n"
	if err := os.WriteFile(mainGoPath, []byte(updatedMain), 0o644); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}

	reviewRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/review/diff", nil, http.StatusOK)
	reviewRep := decodeJSON[reviewer.Report](t, reviewRaw)
	if reviewRep.ScannedRepos != 1 {
		t.Fatalf("expected scannedRepos=1, got %d", reviewRep.ScannedRepos)
	}
	if reviewRep.ChangedFiles < 1 || reviewRep.Additions <= 0 {
		t.Fatalf("expected changedFiles>=1 and additions>0 for modified main.go, got changed=%d adds=%d", reviewRep.ChangedFiles, reviewRep.Additions)
	}
	if reviewRep.CriticalCount != 0 || !reviewRep.SafeToCommit {
		t.Fatalf("expected clean diff review (critical=0, safeToCommit=true), got critical=%d safe=%v findings=%+v", reviewRep.CriticalCount, reviewRep.SafeToCommit, reviewRep.Findings)
	}

	// 9. GET /api/workspaces/{id}/scripts -> discovers fixture package.json & go.mod scripts
	scriptsRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/scripts", nil, http.StatusOK)
	scriptsResp := decodeJSON[struct {
		Scripts []scripts.ProjectScript `json:"scripts"`
	}](t, scriptsRaw)
	if len(scriptsResp.Scripts) == 0 {
		t.Fatalf("expected discovered scripts from package.json and go.mod")
	}
	var foundNPM, foundGo bool
	for _, sc := range scriptsResp.Scripts {
		switch sc.Source {
		case "npm":
			foundNPM = true
		case "go":
			foundGo = true
		}
	}
	if !foundNPM || !foundGo {
		t.Fatalf("expected both npm and go scripts to be discovered, got foundNPM=%v foundGo=%v scripts=%+v", foundNPM, foundGo, scriptsResp.Scripts)
	}

	// 10. Automations full lifecycle: POST -> GET -> POST .../run -> DELETE -> GET
	createAutoRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+wsID+"/automations", map[string]any{
		"name":            "Fixture Readiness Audit",
		"kind":            scheduler.KindRepoAudit,
		"intervalMinutes": 60,
		"enabled":         true,
	}, http.StatusCreated)
	createdAuto := decodeJSON[struct {
		Schedule scheduler.Task `json:"schedule"`
	}](t, createAutoRaw)
	schedID := createdAuto.Schedule.ID
	if schedID == "" {
		t.Fatalf("expected created automation schedule ID")
	}

	listAutoRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/automations", nil, http.StatusOK)
	listAuto := decodeJSON[struct {
		Schedules []scheduler.Task `json:"schedules"`
	}](t, listAutoRaw)
	if len(listAuto.Schedules) != 1 || listAuto.Schedules[0].ID != schedID {
		t.Fatalf("expected 1 automation schedule %q, got %+v", schedID, listAuto.Schedules)
	}

	runAutoRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+wsID+"/automations/"+schedID+"/run", nil, http.StatusOK)
	runAuto := decodeJSON[struct {
		Schedule scheduler.Task `json:"schedule"`
	}](t, runAutoRaw)
	if runAuto.Schedule.RunCount != 1 || runAuto.Schedule.LastStatus != scheduler.StatusOK || strings.TrimSpace(runAuto.Schedule.LastSummary) == "" {
		t.Fatalf("unexpected automation run result: %+v", runAuto.Schedule)
	}

	delAutoRaw := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+wsID+"/automations/"+schedID, nil, http.StatusOK)
	delAuto := decodeJSON[map[string]any](t, delAutoRaw)
	if delAuto["deleted"] != schedID {
		t.Fatalf("expected deleted=%q, got %v", schedID, delAuto["deleted"])
	}

	listAutoAfterRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/automations", nil, http.StatusOK)
	listAutoAfter := decodeJSON[struct {
		Schedules []scheduler.Task `json:"schedules"`
	}](t, listAutoAfterRaw)
	if len(listAutoAfter.Schedules) != 0 {
		t.Fatalf("expected 0 automation schedules after delete, got %d", len(listAutoAfter.Schedules))
	}

	// 11. GET /api/mcp/info -> returns all 96 MCP tools (including Self-Dev, Goals/Autopilot, Pipeline Control Plane, Release Plan, Environments & K8s-over-SSH tools) and all 5 client config snippets
	mcpRaw := env.doJSON(t, http.MethodGet, "/api/mcp/info?workspaceId="+wsID, nil, http.StatusOK)
	mcpInfo := decodeJSON[mcp.Info](t, mcpRaw)
	if len(mcpInfo.Tools) != 96 {
		t.Fatalf("expected 96 MCP tools, got %d", len(mcpInfo.Tools))
	}
	toolSet := make(map[string]bool, len(mcpInfo.Tools))
	for _, tool := range mcpInfo.Tools {
		toolSet[tool.Name] = true
	}
	wantTools := []string{
		"zenit_browser_navigate",
		"zenit_browser_dom",
		"zenit_browser_click",
		"zenit_browser_type",
		"zenit_browser_eval",
		"zenit_browser_screenshot",
		"zenit_browser_console",
		"zenit_browser_test",
		"zenit_browser_audit",
		"zenit_env_analyze",
		"zenit_env_status",
		"zenit_service_list",
		"zenit_service_logs",
		"zenit_worktree_list",
		"zenit_worktree_create",
		"zenit_env_check",
		"zenit_api_routes",
		"zenit_api_request",
		"zenit_graph_impact",
		"zenit_graph_context_pack",
		"zenit_graph_analytics",
		"zenit_graph_symbol",
		"zenit_graph_hotspots",
		"zenit_graph_diff_impact",
		"zenit_graph_subgraph",
		"zenit_graph_arch_check",
		"zenit_graph_communities",
		"zenit_graph_history",
		"zenit_graph_export",
		"zenit_graph_gql",
		"zenit_graph_contracts",
		"zenit_graph_plan",
		"zenit_graph_alerts",
		"zenit_graph_callchain",
		"zenit_graph_brief",
		"zenit_migrate_agent",
	}
	for _, name := range wantTools {
		if !toolSet[name] {
			t.Fatalf("missing expected MCP tool %q in /api/mcp/info", name)
		}
	}
	wantSnippetClients := []string{"antigravity", "claude-code", "codex", "gemini-cli", "cursor"}
	if len(mcpInfo.Snippets) != len(wantSnippetClients) {
		t.Fatalf("expected %d MCP client config snippets, got %d", len(wantSnippetClients), len(mcpInfo.Snippets))
	}
	for _, client := range wantSnippetClients {
		if strings.TrimSpace(mcpInfo.Snippets[client]) == "" {
			t.Fatalf("expected non-empty MCP snippet for client %q", client)
		}
	}

	// 12. GET /api/browser/status, GET /api/browser/presets, GET /api/workspaces/{id}/browser/tests
	browserStatusRaw := env.doJSON(t, http.MethodGet, "/api/browser/status", nil, http.StatusOK)
	browserStatus := decodeJSON[browser.StatusInfo](t, browserStatusRaw)
	if browserStatus.Running {
		t.Fatalf("expected browser not running before navigation")
	}
	if browserStatus.ViewportWidth <= 0 || browserStatus.ViewportHeight <= 0 {
		t.Fatalf("expected positive default browser viewport, got %dx%d", browserStatus.ViewportWidth, browserStatus.ViewportHeight)
	}

	presetsRaw := env.doJSON(t, http.MethodGet, "/api/browser/presets", nil, http.StatusOK)
	presetsResp := decodeJSON[struct {
		Scenarios []browser.TestScenario `json:"scenarios"`
	}](t, presetsRaw)
	if len(presetsResp.Scenarios) == 0 {
		t.Fatalf("expected non-empty browser preset scenarios")
	}

	browserTestsRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/browser/tests", nil, http.StatusOK)
	var browserTestsObj map[string]json.RawMessage
	if err := json.Unmarshal(browserTestsRaw, &browserTestsObj); err != nil {
		t.Fatalf("unmarshal browser tests map: %v", err)
	}
	if strings.TrimSpace(string(browserTestsObj["runs"])) == "null" {
		t.Fatalf("expected non-nil runs JSON array in /api/workspaces/{id}/browser/tests")
	}
	browserTestsResp := decodeJSON[struct {
		Runs []browser.TestRunResult `json:"runs"`
	}](t, browserTestsRaw)
	if browserTestsResp.Runs == nil {
		t.Fatalf("expected non-nil runs slice")
	}

	// 13. GET /api/workspaces/{id}/jobs/history -> returns valid non-nil jobs array
	jobsHistRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+wsID+"/jobs/history", nil, http.StatusOK)
	var jobsHistObj map[string]json.RawMessage
	if err := json.Unmarshal(jobsHistRaw, &jobsHistObj); err != nil {
		t.Fatalf("unmarshal jobs history map: %v", err)
	}
	if strings.TrimSpace(string(jobsHistObj["jobs"])) == "null" {
		t.Fatalf("expected non-nil jobs JSON array, got null")
	}
	jobsHist := decodeJSON[struct {
		Jobs []runner.Job `json:"jobs"`
	}](t, jobsHistRaw)
	if jobsHist.Jobs == nil {
		t.Fatalf("expected non-nil jobs slice")
	}

	// 14. GET /api/telemetry/summary -> returns valid summary with attribution fields
	telemetryRaw := env.doJSON(t, http.MethodGet, "/api/telemetry/summary", nil, http.StatusOK)
	summary := decodeJSON[telemetry.UsageSummary](t, telemetryRaw)
	if summary.TodayTokens < 3000 || summary.WeeklyTokens < 3000 {
		t.Fatalf("expected today/weekly tokens >= 3000, got today=%d weekly=%d", summary.TodayTokens, summary.WeeklyTokens)
	}
	if len(summary.Budgets) == 0 {
		t.Fatalf("expected non-empty budgets map in telemetry summary")
	}
	if len(summary.ByPurpose) == 0 || len(summary.ByAgent) == 0 || len(summary.ByWorkspace) == 0 || len(summary.TopRuns) == 0 {
		t.Fatalf("expected populated attribution fields (byPurpose=%d, byAgent=%d, byWorkspace=%d, topRuns=%d)",
			len(summary.ByPurpose), len(summary.ByAgent), len(summary.ByWorkspace), len(summary.TopRuns))
	}
	if summary.ByWorkspace[0].WorkspaceID != wsID {
		t.Fatalf("expected attribution workspaceId=%q, got %q", wsID, summary.ByWorkspace[0].WorkspaceID)
	}

	// Final invariant: CLAUDE.md and .claude/ remain completely untouched across the entire workstation flow.
	assertProtectedClaudeFilesUntouched(t, fx)
}
