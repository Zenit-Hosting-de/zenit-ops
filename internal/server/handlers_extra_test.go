package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
)

// --- Shared helpers & fakes (prefixed with extra* to avoid collisions) ---

func extraDoRaw(t *testing.T, handler http.Handler, method, target, remoteAddr string, headers map[string]string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func extraDoJSON(t *testing.T, handler http.Handler, method, target string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	headers := map[string]string{}
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, target, err)
		}
		body = bytes.NewReader(raw)
		headers["Content-Type"] = "application/json"
	}
	return extraDoRaw(t, handler, method, target, "127.0.0.1:41234", headers, body)
}

func extraDoCall(t *testing.T, fn http.HandlerFunc, method, target string, pathVals map[string]string, rawBody string) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if rawBody != "" {
		body = strings.NewReader(rawBody)
	}
	req := httptest.NewRequest(method, target, body)
	req.RemoteAddr = "127.0.0.1:41234"
	if rawBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pathVals {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

func extraNewWorkspace(t *testing.T, env *integrationEnv, name, path string) config.Workspace {
	t.Helper()
	ws, err := env.store.AddWorkspace(name, path, "extra", "custom")
	if err != nil {
		t.Fatalf("AddWorkspace(%s): %v", name, err)
	}
	return ws
}

func extraConfigureCustomProvider(t *testing.T, env *integrationEnv, scriptBody string) {
	t.Helper()
	scriptPath := filepath.Join(t.TempDir(), "fake-agent.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\n"+scriptBody+"\n"), 0o755); err != nil {
		t.Fatalf("write fake agent script: %v", err)
	}
	cfg := config.CustomProviderConfig{
		Label:   "Extra Fake",
		Command: scriptPath,
	}
	if err := env.store.SetCustomProvider(cfg); err != nil {
		t.Fatalf("SetCustomProvider: %v", err)
	}
	env.srv.deps.Registry.UpdateCustom(cfg)
	t.Cleanup(func() {
		for _, ws := range env.store.ListWorkspaces() {
			env.wsRunner.StopWorkspace(ws.ID, true)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			busy := false
			for _, ws := range env.store.ListWorkspaces() {
				st := env.wsRunner.State(ws.ID)
				if st.ActiveJob != nil || len(st.ActiveJobs) > 0 || len(st.Queue) > 0 {
					busy = true
					break
				}
			}
			if !busy {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		// Give bus/log file writers a brief moment to finish flushing after cancel.
		time.Sleep(30 * time.Millisecond)
	})
}

func extraRequireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
}

func extraInitGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "user.email", "extra@example.com")
	runGitCmd(t, dir, "config", "user.name", "Extra Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitCmd(t, dir, "add", "README.md")
	runGitCmd(t, dir, "commit", "-m", "init")
}

func extraInitBareAndClone(t *testing.T) (bareDir, cloneDir string) {
	t.Helper()
	bareDir = filepath.Join(t.TempDir(), "remote.git")
	runGitCmd(t, filepath.Dir(bareDir), "init", "--bare", bareDir)

	seedDir := t.TempDir()
	extraInitGitRepo(t, seedDir)
	runGitCmd(t, seedDir, "remote", "add", "origin", bareDir)
	runGitCmd(t, seedDir, "push", "-u", "origin", "main")
	runGitCmd(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

	cloneDir = filepath.Join(t.TempDir(), "clone")
	runGitCmd(t, filepath.Dir(cloneDir), "clone", bareDir, cloneDir)
	runGitCmd(t, cloneDir, "config", "user.email", "extra@example.com")
	runGitCmd(t, cloneDir, "config", "user.name", "Extra Test")
	return bareDir, cloneDir
}

type extraNonFlusherWriter struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (w *extraNonFlusherWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *extraNonFlusherWriter) WriteHeader(statusCode int) {
	w.code = statusCode
}

func (w *extraNonFlusherWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.body.Write(p)
}

type extraReleasePlanner struct {
	mu            sync.Mutex
	plan          *releases.ReleasePlan
	planErr       error
	checklistErr  error
	lastKey       string
	lastName      string
	lastRepoPath  string
	lastChecklist []releases.ChecklistItem
}

func (p *extraReleasePlanner) Plan(ctx context.Context, workspaceID, workspaceName, repoPath string) (*releases.ReleasePlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastKey = workspaceID
	p.lastName = workspaceName
	p.lastRepoPath = repoPath
	if p.planErr != nil {
		return nil, p.planErr
	}
	if p.plan != nil {
		return p.plan, nil
	}
	return &releases.ReleasePlan{
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		LatestTag:     "v1.0.0",
		Tags:          []string{"v1.0.0"},
		SuggestedNext: "v1.1.0",
		DraftMarkdown: "## Changes\n- init",
		Checklist:     []releases.ChecklistItem{{ID: "tests", Label: "Tests green", Done: true}},
	}, nil
}

func (p *extraReleasePlanner) UpdateChecklist(workspaceID string, items []releases.ChecklistItem) ([]releases.ChecklistItem, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastKey = workspaceID
	p.lastChecklist = items
	if p.checklistErr != nil {
		return nil, p.checklistErr
	}
	return items, nil
}

func (p *extraReleasePlanner) BuildRefinePrompt(plan *releases.ReleasePlan) string {
	return "Refine release notes for " + plan.WorkspaceName + " next=" + plan.SuggestedNext
}

// Minimal k8s.Inspector implementing NONE of the optional interfaces.
type extraMinimalK8s struct {
	nsErr     error
	podsErr   error
	logsErr   error
	eventsErr error
	lastCtx   string
	lastNS    string
	lastPod   string
	lastTail  int
}

func (m *extraMinimalK8s) Overview(ctx context.Context) k8s.Overview {
	return k8s.Overview{CurrentContext: "min-ctx", KubectlAvailable: true, Transport: "local"}
}

func (m *extraMinimalK8s) Namespaces(ctx context.Context, kubeContext string) ([]string, error) {
	if m.nsErr != nil {
		return nil, m.nsErr
	}
	return []string{"default", "ops"}, nil
}

func (m *extraMinimalK8s) Pods(ctx context.Context, kubeContext, namespace string) ([]k8s.PodInfo, error) {
	if m.podsErr != nil {
		return nil, m.podsErr
	}
	return []k8s.PodInfo{{Name: "api-0", Namespace: namespace, Phase: "Running"}}, nil
}

func (m *extraMinimalK8s) PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error) {
	m.lastCtx = kubeContext
	m.lastNS = namespace
	m.lastPod = podName
	m.lastTail = tailLines
	if m.logsErr != nil {
		return "", m.logsErr
	}
	return "pod-log-line", nil
}

func (m *extraMinimalK8s) PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error) {
	if m.eventsErr != nil {
		return "", m.eventsErr
	}
	return "Normal Pulled", nil
}

// Implements k8sPodLogsOptions (without k8sPodLogsContextOptions).
type extraK8sLogsOptionsOnly struct {
	extraMinimalK8s
	lastContainer string
	lastPrevious  bool
}

func (m *extraK8sLogsOptionsOnly) PodLogsWithOptions(ctx context.Context, namespace, pod, container string, tail int, previous bool) (string, error) {
	m.lastNS = namespace
	m.lastPod = pod
	m.lastContainer = container
	m.lastTail = tail
	m.lastPrevious = previous
	if m.logsErr != nil {
		return "", m.logsErr
	}
	return fmt.Sprintf("opt:%s/%s/%s/%t", namespace, pod, container, previous), nil
}

// Implements basic non-protected optional interfaces (CreateNamespace, RunCommand, Nodes, etc.).
type extraK8sBasicOps struct {
	extraMinimalK8s
	switchErr   error
	workloadErr error
	describeErr error
	yamlErr     error
	restartErr  error
	scaleErr    error
	deleteErr   error
	nodesErr    error
	createNSErr error
	execErr     error
	nilNodes    bool
	nilWL       bool
	nilNSList   bool
}

func (m *extraK8sBasicOps) SwitchContext(ctx context.Context, contextName string) error {
	return m.switchErr
}

func (m *extraK8sBasicOps) ListWorkloads(ctx context.Context, namespace string) (k8s.WorkloadList, error) {
	if m.workloadErr != nil {
		return k8s.WorkloadList{}, m.workloadErr
	}
	if m.nilWL {
		return k8s.WorkloadList{Namespace: namespace}, nil
	}
	return k8s.WorkloadList{
		Namespace:   namespace,
		Deployments: []k8s.DeploymentInfo{{Name: "web", Namespace: namespace}},
		Services:    []k8s.ServiceInfo{{Name: "web-svc", Namespace: namespace}},
		Ingresses:   []k8s.IngressInfo{{Name: "web-ing", Namespace: namespace}},
	}, nil
}

func (m *extraK8sBasicOps) DescribeResource(ctx context.Context, kind, namespace, name string) (string, error) {
	if m.describeErr != nil {
		return "", m.describeErr
	}
	return "desc:" + kind + "/" + name, nil
}

func (m *extraK8sBasicOps) GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error) {
	if m.yamlErr != nil {
		return "", m.yamlErr
	}
	return "kind: " + kind, nil
}

func (m *extraK8sBasicOps) RolloutRestartDeployment(ctx context.Context, namespace, name string) (string, error) {
	if m.restartErr != nil {
		return "", m.restartErr
	}
	return "restarted " + name + "\n", nil
}

func (m *extraK8sBasicOps) ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error) {
	if m.scaleErr != nil {
		return "", m.scaleErr
	}
	return fmt.Sprintf("scaled %s=%d", name, replicas), nil
}

func (m *extraK8sBasicOps) DeletePod(ctx context.Context, namespace, name string) (string, error) {
	if m.deleteErr != nil {
		return "", m.deleteErr
	}
	return "deleted " + name, nil
}

func (m *extraK8sBasicOps) Nodes(ctx context.Context, kubeContext string) ([]k8s.NodeInfo, error) {
	if m.nodesErr != nil {
		return nil, m.nodesErr
	}
	if m.nilNodes {
		return nil, nil
	}
	return []k8s.NodeInfo{{Name: "node-1", Status: "Ready"}}, nil
}

func (m *extraK8sBasicOps) Namespaces(ctx context.Context, kubeContext string) ([]string, error) {
	if m.nilNSList {
		return nil, nil
	}
	return m.extraMinimalK8s.Namespaces(ctx, kubeContext)
}

func (m *extraK8sBasicOps) CreateNamespace(ctx context.Context, name string, labels map[string]string) (string, error) {
	if m.createNSErr != nil {
		return "", m.createNSErr
	}
	return "namespace/" + name + " created", nil
}

func (m *extraK8sBasicOps) RunCommand(ctx context.Context, rawCommand, defaultNamespace string) (k8s.KubectlExecResult, error) {
	res := k8s.KubectlExecResult{Command: rawCommand, Transport: "local", OK: m.execErr == nil}
	if m.execErr != nil {
		res.Error = m.execErr.Error()
		return res, m.execErr
	}
	res.Output = "basic-exec-ok"
	return res, nil
}

// Implements protected namespace variants on top of extraK8sBasicOps.
type extraK8sProtectedOps struct {
	extraK8sBasicOps
	lastProtected []string
}

func (m *extraK8sProtectedOps) CreateNamespaceWithProtected(ctx context.Context, name string, labels map[string]string, protectedNamespaces []string) (string, error) {
	m.lastProtected = append([]string(nil), protectedNamespaces...)
	if m.createNSErr != nil {
		return "", m.createNSErr
	}
	return "protected-created:" + name, nil
}

func (m *extraK8sProtectedOps) RunCommandWithProtected(ctx context.Context, rawCommand, defaultNamespace string, protectedNamespaces []string) (k8s.KubectlExecResult, error) {
	m.lastProtected = append([]string(nil), protectedNamespaces...)
	res := k8s.KubectlExecResult{Command: rawCommand, Transport: "local", OK: m.execErr == nil}
	if m.execErr != nil {
		res.Error = m.execErr.Error()
		return res, m.execErr
	}
	res.Output = "protected-exec-ok"
	return res, nil
}

type extraK8sSSHRunner struct {
	mu      sync.Mutex
	lastCmd string
	lastID  string
	stdout  string
	stderr  string
	err     error
}

func (r *extraK8sSSHRunner) RunRemoteCommand(ctx context.Context, hostID, command string) (string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastID = hostID
	r.lastCmd = command
	return r.stdout, r.stderr, r.err
}

// --- 1. core_handlers.go ---

func TestHandlersExtraCore(t *testing.T) {
	env := newIntegrationEnv(t, "EXTRA-SECRET-1234")
	h := env.srv.Handler()

	// Health
	rec := extraDoJSON(t, h, http.MethodGet, "/api/health", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("GET /api/health: %d %s", rec.Code, rec.Body.String())
	}

	// Auth verify: local loopback
	rec = extraDoJSON(t, h, http.MethodPost, "/api/auth/verify", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"local":true`) {
		t.Fatalf("local auth verify: %d %s", rec.Code, rec.Body.String())
	}

	// Auth verify: remote valid via body
	rec = extraDoRaw(t, h, http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", "192.168.1.99:50001",
		map[string]string{"Content-Type": "application/json"},
		strings.NewReader(`{"token":"EXTRA-SECRET-1234"}`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"valid":true`) {
		t.Fatalf("remote body auth verify: %d %s", rec.Code, rec.Body.String())
	}

	// Auth verify: remote valid via Authorization header (empty body)
	rec = extraDoRaw(t, h, http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", "192.168.1.99:50002",
		map[string]string{"Authorization": "Bearer EXTRA-SECRET-1234"},
		nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"valid":true`) {
		t.Fatalf("remote header auth verify: %d %s", rec.Code, rec.Body.String())
	}

	// Auth verify: remote invalid -> 401, then rate limited -> 429
	got401, got429 := false, false
	for i := 0; i < 30; i++ {
		rec = extraDoRaw(t, h, http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", "192.168.1.200:50003",
			map[string]string{"Content-Type": "application/json"},
			strings.NewReader(`{"token":"WRONG"}`))
		if rec.Code == http.StatusUnauthorized {
			got401 = true
		} else if rec.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got401 || !got429 {
		t.Fatalf("expected both 401 and 429 from auth verify rate limit, got401=%v got429=%v", got401, got429)
	}

	// Stream ticket
	rec = extraDoJSON(t, h, http.MethodPost, "/api/auth/stream-ticket", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ticket"`) {
		t.Fatalf("stream-ticket: %d %s", rec.Code, rec.Body.String())
	}

	// System info: local exposes lanAccessToken, remote omits it
	rec = extraDoJSON(t, h, http.MethodGet, "/api/system/info", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lanAccessToken":"EXTRA-SECRET-1234"`) {
		t.Fatalf("local system info: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoRaw(t, h, http.MethodGet, "http://192.168.1.50:3333/api/system/info", "192.168.1.99:50004",
		map[string]string{"Authorization": "Bearer EXTRA-SECRET-1234"}, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"lanAccessToken"`) {
		t.Fatalf("remote system info should omit lanAccessToken: %d %s", rec.Code, rec.Body.String())
	}

	// Providers list & discover
	rec = extraDoJSON(t, h, http.MethodGet, "/api/providers", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"providers"`) {
		t.Fatalf("GET /api/providers: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/providers/discover", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"providers"`) {
		t.Fatalf("POST /api/providers/discover: %d %s", rec.Code, rec.Body.String())
	}

	// Set default provider validation & success
	rec = extraDoCall(t, env.srv.handleSetDefaultProvider, http.MethodPut, "/api/providers/default", nil, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("default provider bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/providers/default", map[string]string{"provider": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("default provider empty: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/providers/default", map[string]string{"provider": "does-not-exist"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("default provider unknown: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/providers/default", map[string]string{"provider": "custom"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"defaultProvider":"custom"`) {
		t.Fatalf("default provider valid: %d %s", rec.Code, rec.Body.String())
	}

	// Set custom provider validation & success
	rec = extraDoCall(t, env.srv.handleSetCustomProvider, http.MethodPut, "/api/providers/custom", nil, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("custom provider bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/providers/custom", config.CustomProviderConfig{
		Label:   "My Custom",
		Command: "/bin/echo",
		Args:    []string{"ok"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"My Custom"`) {
		t.Fatalf("custom provider valid: %d %s", rec.Code, rec.Body.String())
	}

	// Telemetry summary, system metrics, update budget
	rec = extraDoJSON(t, h, http.MethodGet, "/api/telemetry/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("telemetry summary: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/telemetry/metrics", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("telemetry metrics: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoCall(t, env.srv.handleUpdateBudget, http.MethodPut, "/api/telemetry/budgets/custom", map[string]string{"provider": "custom"}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("budget bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/telemetry/budgets/custom", config.BudgetLimit{
		DailyTokenLimit:  50000,
		WeeklyTokenLimit: 200000,
		DailyCostUSD:     10,
		WeeklyCostUSD:    50,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("budget valid: %d %s", rec.Code, rec.Body.String())
	}

	// StartMetricsLoop emits metric event and stops on cancel
	ch, unsub := env.srv.deps.Bus.Subscribe("global")
	defer unsub()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		StartMetricsLoop(ctx, env.wsRunner, env.srv.deps.Bus, 15*time.Millisecond)
	}()
	select {
	case ev := <-ch:
		if ev.Type != bus.EventMetric {
			t.Fatalf("expected metric event, got %q", ev.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for StartMetricsLoop metric event")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("StartMetricsLoop did not stop after cancel")
	}
}

// --- 2. workspace_handlers.go ---

func TestHandlersExtraWorkspace(t *testing.T) {
	env := newIntegrationEnv(t, "extra-ws-token")
	extraConfigureCustomProvider(t, env, "sleep 0.25")
	h := env.srv.Handler()
	repoDir := t.TempDir()

	// Empty list
	rec := extraDoJSON(t, h, http.MethodGet, "/api/workspaces", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"workspaces":[]`) {
		t.Fatalf("empty workspaces: %d %s", rec.Code, rec.Body.String())
	}

	// Add workspace: bad JSON, validation error, happy path
	rec = extraDoCall(t, env.srv.handleAddWorkspace, http.MethodPost, "/api/workspaces", nil, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("add workspace bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{"name": "", "path": ""})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("add workspace invalid: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces", map[string]string{
		"name":            "DemoWS",
		"path":            repoDir,
		"group":           "grp",
		"defaultProvider": "custom",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add workspace valid: %d %s", rec.Code, rec.Body.String())
	}
	created := decodeJSON[workspaceView](t, rec.Body.Bytes())
	if created.ID == "" || created.Name != "DemoWS" {
		t.Fatalf("unexpected created workspace: %+v", created)
	}

	// List workspaces returns created item
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), created.ID) {
		t.Fatalf("list workspaces missing created: %d %s", rec.Code, rec.Body.String())
	}

	// Update workspace: bad JSON, 404, valid
	rec = extraDoCall(t, env.srv.handleUpdateWorkspace, http.MethodPut, "/api/workspaces/"+created.ID, map[string]string{"id": created.ID}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update workspace bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/missing-id", map[string]string{"name": "X"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("update missing workspace: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/"+created.ID, map[string]string{
		"name":            "DemoWS-Renamed",
		"group":           "grp2",
		"defaultProvider": "custom",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"DemoWS-Renamed"`) {
		t.Fatalf("update workspace valid: %d %s", rec.Code, rec.Body.String())
	}

	// Setup harness: 404, valid
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/missing-id/harness", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("setup harness missing ws: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+created.ID+"/harness", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup harness valid: %d %s", rec.Code, rec.Body.String())
	}

	// Docs: read/write 404, bad JSON, forbidden (protected/unlisted), valid
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/missing-id/docs/HANDOFF.md", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("read doc missing ws: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+created.ID+"/docs/secret.txt", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read disallowed doc: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/missing-id/docs/HANDOFF.md", map[string]string{"content": "x"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("write doc missing ws: %d", rec.Code)
	}
	rec = extraDoCall(t, env.srv.handleWriteDoc, http.MethodPut, "/api/workspaces/"+created.ID+"/docs/HANDOFF.md",
		map[string]string{"id": created.ID, "name": "HANDOFF.md"}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("write doc bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/"+created.ID+"/docs/secret.txt", map[string]string{"content": "nope"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("write disallowed doc: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/"+created.ID+"/docs/HANDOFF.md", map[string]string{"content": "# Extra Handoff"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":true`) {
		t.Fatalf("write doc valid: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+created.ID+"/docs/HANDOFF.md", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `# Extra Handoff`) {
		t.Fatalf("read doc valid: %d %s", rec.Code, rec.Body.String())
	}

	// Subagents: list/save 404, bad JSON, invalid name, valid
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/missing-id/agents", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("list subagents missing ws: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+created.ID+"/agents", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"agents"`) {
		t.Fatalf("list subagents valid: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/missing-id/agents/helper.md", map[string]string{"content": "x"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("save subagent missing ws: %d", rec.Code)
	}
	rec = extraDoCall(t, env.srv.handleSaveSubagent, http.MethodPut, "/api/workspaces/"+created.ID+"/agents/helper.md",
		map[string]string{"id": created.ID, "name": "helper.md"}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("save subagent bad json: %d", rec.Code)
	}
	rec = extraDoCall(t, env.srv.handleSaveSubagent, http.MethodPut, "/api/workspaces/"+created.ID+"/agents/bad",
		map[string]string{"id": created.ID, "name": ".."}, `{"content":"nope"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("save subagent invalid name: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/workspaces/"+created.ID+"/agents/helper.md", map[string]string{"content": "# Helper"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":true`) {
		t.Fatalf("save subagent valid: %d %s", rec.Code, rec.Body.String())
	}

	// Run job: 404, bad JSON, conflict (unknown provider), valid 202 + cancel queued + stop
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/missing-id/run", map[string]string{"prompt": "hi"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("run job missing ws: %d", rec.Code)
	}
	rec = extraDoCall(t, env.srv.handleRunJob, http.MethodPost, "/api/workspaces/"+created.ID+"/run",
		map[string]string{"id": created.ID}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("run job bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+created.ID+"/run", map[string]string{
		"provider": "unknown-provider",
		"prompt":   "should conflict",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("run job unknown provider: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}

	// Enqueue first job (runs sleep 0.25) and second job (queued) to cover CancelQueuedJob 200 & 404.
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+created.ID+"/run", map[string]string{
		"provider": "custom",
		"prompt":   "first job",
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run first job: %d %s", rec.Code, rec.Body.String())
	}
	rec2 := extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+created.ID+"/run", map[string]string{
		"provider": "custom",
		"prompt":   "second queued job",
	})
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("run second job: %d %s", rec2.Code, rec2.Body.String())
	}
	var job2Resp struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	job2Resp = decodeJSON[struct {
		Job struct {
			ID string `json:"id"`
		} `json:"job"`
	}](t, rec2.Body.Bytes())

	rec = extraDoJSON(t, h, http.MethodDelete, "/api/workspaces/"+created.ID+"/queue/nonexistent-job", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cancel missing queued job: %d", rec.Code)
	}
	// Try canceling job2 (if still queued it returns 200).
	_ = extraDoJSON(t, h, http.MethodDelete, "/api/workspaces/"+created.ID+"/queue/"+job2Resp.Job.ID, nil)

	// Stop workspace: 404, valid
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/missing-id/stop", map[string]bool{"clearQueue": true})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("stop missing ws: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+created.ID+"/stop", map[string]bool{"clearQueue": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("stop workspace valid: %d %s", rec.Code, rec.Body.String())
	}

	// Events history: default limit and explicit limit
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+created.ID+"/events", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"events"`) {
		t.Fatalf("workspace events default: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+created.ID+"/events?limit=1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"events"`) {
		t.Fatalf("workspace events limit=1: %d %s", rec.Code, rec.Body.String())
	}

	// Delete workspace: 404, valid with scheduler task attached
	rec = extraDoJSON(t, h, http.MethodDelete, "/api/workspaces/missing-id", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing ws: %d", rec.Code)
	}
	if env.srv.deps.Scheduler != nil {
		_, _ = env.srv.deps.Scheduler.Create(created.ID, scheduler.Task{
			Name:            "cleanup-check",
			Kind:            scheduler.KindCustomPrompt,
			IntervalMinutes: 60,
			Prompt:          "noop",
			Provider:        "custom",
			TriggerEvent:    scheduler.TriggerSchedule,
			Enabled:         false,
		})
	}
	rec = extraDoJSON(t, h, http.MethodDelete, "/api/workspaces/"+created.ID, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), created.ID) {
		t.Fatalf("delete workspace valid: %d %s", rec.Code, rec.Body.String())
	}
}

// --- 3. git_handlers.go ---

func TestHandlersExtraGit(t *testing.T) {
	extraRequireGit(t)
	env := newIntegrationEnv(t, "extra-git-token")
	h := env.srv.Handler()

	// Helper branch unit checks for writeGitPullPushSyncResult
	t.Run("writeGitPullPushSyncResult branches", func(t *testing.T) {
		rec := httptest.NewRecorder()
		writeGitPullPushSyncResult(rec, "pull", gitforge.GitSyncResult{OK: true, Output: "up to date"}, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"action":"pull"`) {
			t.Fatalf("ok result: %d %s", rec.Code, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		writeGitPullPushSyncResult(rec, "push", gitforge.GitSyncResult{OK: false, Output: "rejected"}, nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error":"rejected"`) {
			t.Fatalf("failed with output: %d %s", rec.Code, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		writeGitPullPushSyncResult(rec, "push", gitforge.GitSyncResult{OK: false}, nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error":"git push failed"`) {
			t.Fatalf("failed empty: %d %s", rec.Code, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		writeGitPullPushSyncResult(rec, "pull", gitforge.GitSyncResult{}, errors.New("boom"))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error":"boom"`) {
			t.Fatalf("failed err: %d %s", rec.Code, rec.Body.String())
		}
	})

	_, cloneDir := extraInitBareAndClone(t)
	subDir := filepath.Join(cloneDir, "services", "api")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir layer: %v", err)
	}
	ws := extraNewWorkspace(t, env, "git-ws", cloneDir)
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{{ID: "api", Name: "API", Path: "services/api"}}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Non-git dir workspace for error branches
	nonGitDir := t.TempDir()
	nonGitWS := extraNewWorkspace(t, env, "nongit-ws", nonGitDir)

	// 404 on unknown workspace
	for _, tc := range []struct{ method, url string }{
		{http.MethodGet, "/api/workspaces/missing/git/status"},
		{http.MethodGet, "/api/workspaces/missing/git/diff"},
		{http.MethodPost, "/api/workspaces/missing/git/wip"},
		{http.MethodPost, "/api/workspaces/missing/git/pull"},
		{http.MethodPost, "/api/workspaces/missing/git/push"},
	} {
		rec := extraDoJSON(t, h, tc.method, tc.url, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s: got %d want 404", tc.method, tc.url, rec.Code)
		}
	}

	// Status happy path
	rec := extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/status", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isGitRepo":true`) {
		t.Fatalf("git status: %d %s", rec.Code, rec.Body.String())
	}

	// Diff error (non-git) and happy path (modified file)
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+nonGitWS.ID+"/git/diff", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git diff nongit: %d %s", rec.Code, rec.Body.String())
	}
	if err := os.WriteFile(filepath.Join(cloneDir, "README.md"), []byte("hello world\n"), 0o644); err != nil {
		t.Fatalf("modify README: %v", err)
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/diff?file=README.md", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "+hello world") {
		t.Fatalf("git diff modified: %d %s", rec.Code, rec.Body.String())
	}

	// WIP commit: dirty -> 200, clean/nongit -> 400
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/wip", map[string]string{"message": "wip: extra test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("git wip dirty: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+nonGitWS.ID+"/git/wip", map[string]string{"message": "wip"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git wip nongit: %d %s", rec.Code, rec.Body.String())
	}

	// Pull / Push without Forge (invalid JSON, unknown layer, valid push/pull against bare remote, nongit error)
	rec = extraDoCall(t, env.srv.handleGitPull, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]string{"id": ws.ID}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git pull bad json: %d", rec.Code)
	}
	rec = extraDoCall(t, env.srv.handleGitPush, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]string{"id": ws.ID}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git push bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]string{"layerId": "missing-layer"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("git pull unknown layer: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]string{"layerId": "missing-layer"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("git push unknown layer: %d", rec.Code)
	}

	// Push then pull happy path (Forge == nil)
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]string{})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("git push no-forge: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]string{"layerId": "root"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("git pull no-forge: %d %s", rec.Code, rec.Body.String())
	}
	// Error path on non-git repo (Forge == nil)
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+nonGitWS.ID+"/git/pull", map[string]string{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git pull nongit no-forge: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+nonGitWS.ID+"/git/push", map[string]string{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("git push nongit no-forge: %d", rec.Code)
	}

	// Pull / Push WITH Forge attached
	forgeSvc, err := gitforge.NewService(env.dataDir)
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	env.srv.deps.Forge = forgeSvc
	if err := os.WriteFile(filepath.Join(cloneDir, "README.md"), []byte("hello forge\n"), 0o644); err != nil {
		t.Fatalf("write README for forge: %v", err)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]any{
		"commitMessage": "forge push",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("git push with forge: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]any{
		"layerId": "api",
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
		t.Fatalf("git pull with forge layer unexpected status: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("git pull with forge root: %d %s", rec.Code, rec.Body.String())
	}
}

// --- 4. release_handlers.go ---

func TestHandlersExtraReleases(t *testing.T) {
	env := newIntegrationEnv(t, "extra-rel-token")
	extraConfigureCustomProvider(t, env, "true")
	h := env.srv.Handler()

	repoDir := t.TempDir()
	ws := extraNewWorkspace(t, env, "RelWS", repoDir)
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: "backend"},
		{ID: "noname", Path: "worker"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	wsLoaded, _ := env.store.GetWorkspace(ws.ID)

	// resolveReleaseTarget direct branch coverage
	key, name, path := resolveReleaseTarget(wsLoaded, "")
	if key != ws.ID || name != "RelWS" || path != repoDir {
		t.Fatalf("empty layer resolve mismatch: %s %s %s", key, name, path)
	}
	key, name, _ = resolveReleaseTarget(wsLoaded, "backend")
	if key != ws.ID+":backend" || name != "RelWS / Backend" {
		t.Fatalf("named layer resolve mismatch: %s %s", key, name)
	}
	key, name, _ = resolveReleaseTarget(wsLoaded, "noname")
	if key != ws.ID+":noname" || name != "RelWS / noname" {
		t.Fatalf("unnamed layer resolve mismatch: %s %s", key, name)
	}
	key, name, _ = resolveReleaseTarget(wsLoaded, "unknown")
	if key != ws.ID || name != "RelWS" {
		t.Fatalf("unknown layer fallback mismatch: %s %s", key, name)
	}

	fake := &extraReleasePlanner{}
	env.srv.deps.Releases = fake

	// 404 on unknown workspace
	rec := extraDoJSON(t, h, http.MethodGet, "/api/releases/missing-ws", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("release plan missing ws: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/releases/missing-ws/refine", map[string]string{})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("release refine missing ws: %d", rec.Code)
	}

	// Happy paths
	rec = extraDoJSON(t, h, http.MethodGet, "/api/releases/"+ws.ID+"?layerId=backend", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"suggestedNext":"v1.1.0"`) {
		t.Fatalf("release plan layer: %d %s", rec.Code, rec.Body.String())
	}

	// Checklist bad JSON, body layerId, query layerId
	rec = extraDoCall(t, env.srv.handleUpdateReleaseChecklist, http.MethodPut, "/api/releases/"+ws.ID+"/checklist",
		map[string]string{"workspaceId": ws.ID}, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("release checklist bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/releases/"+ws.ID+"/checklist?layerId=backend", map[string]any{
		"checklist": []releases.ChecklistItem{{ID: "qa", Label: "QA", Done: true}},
	})
	if rec.Code != http.StatusOK || fake.lastKey != ws.ID+":backend" {
		t.Fatalf("release checklist query layerId: %d key=%s body=%s", rec.Code, fake.lastKey, rec.Body.String())
	}

	// Refine happy path (query layerId) and enqueue conflict (bad provider)
	rec = extraDoJSON(t, h, http.MethodPost, "/api/releases/"+ws.ID+"/refine?layerId=backend", map[string]string{
		"provider": "custom",
	})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"job"`) {
		t.Fatalf("release refine valid: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/releases/"+ws.ID+"/refine", map[string]string{
		"provider": "nonexistent-provider",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("release refine conflict: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}

	// Planner error -> 500 across all 3 handlers
	fake.planErr = errors.New("plan failed")
	fake.checklistErr = errors.New("checklist failed")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/releases/"+ws.ID, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("release plan err: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPut, "/api/releases/"+ws.ID+"/checklist", map[string]any{"checklist": []releases.ChecklistItem{}})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("release checklist err: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/releases/"+ws.ID+"/refine", map[string]string{"provider": "custom"})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("release refine plan err: %d", rec.Code)
	}
}

// --- 5. streams_handlers.go ---

func TestHandlersExtraStreams(t *testing.T) {
	env := newIntegrationEnv(t, "extra-streams-token")
	eventBus := env.srv.deps.Bus

	// parseEventFilter checks agent vs agentName fallback
	req := httptest.NewRequest(http.MethodGet, "/api/events/stream?workspaceId=ws1&runId=r1&layerId=l1&agentName=builder&types=task,log&excludeTypes=metric", nil)
	f := parseEventFilter(req)
	if f.WorkspaceID != "ws1" || f.RunID != "r1" || f.LayerID != "l1" || f.AgentName != "builder" {
		t.Fatalf("unexpected filter: %+v", f)
	}

	// SSE non-flusher returns 500
	nf := &extraNonFlusherWriter{}
	env.srv.handleEventsSSE(nf, httptest.NewRequest(http.MethodGet, "/api/events/stream", nil))
	if nf.code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for non-flusher, got %d", nf.code)
	}

	// Publish events for replay/filter/tail coverage
	ev1 := eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-a", Type: bus.EventTask, Message: "one"})
	ev2 := eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-b", Type: bus.EventMetric, Message: "skip"})
	_ = ev2
	ev3 := eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-a", Type: "", Message: "empty-type"})
	ev4 := eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-a", Type: bus.EventTask, Message: "four"})

	// SSE replay with sinceId + tail clamped (>500) + filter + live event + cancel
	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest(http.MethodGet,
		"/api/events/stream?workspaceId=ws-stream&agent=agent-a&types=task&tail=999&sinceId="+ev1.ID, nil).WithContext(sseCtx)
	sseRec := httptest.NewRecorder()
	sseDone := make(chan struct{})
	go func() {
		defer close(sseDone)
		env.srv.handleEventsSSE(sseRec, sseReq)
	}()
	time.Sleep(40 * time.Millisecond)
	eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-b", Type: bus.EventMetric, Message: "filtered-live"})
	eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-a", Type: bus.EventTask, Message: "live-five"})
	time.Sleep(40 * time.Millisecond)
	sseCancel()
	<-sseDone
	sseOut := sseRec.Body.String()
	if !strings.Contains(sseOut, "retry: 3000") || !strings.Contains(sseOut, "live-five") || strings.Contains(sseOut, "filtered-live") {
		t.Fatalf("unexpected SSE output:\n%s", sseOut)
	}

	// SSE replay with lastEventId query param & no type -> "event: message"
	sseCtx2, sseCancel2 := context.WithCancel(context.Background())
	sseReq2 := httptest.NewRequest(http.MethodGet,
		"/api/events/stream?workspaceId=ws-stream&lastEventId="+ev1.ID, nil).WithContext(sseCtx2)
	sseRec2 := httptest.NewRecorder()
	sseDone2 := make(chan struct{})
	go func() {
		defer close(sseDone2)
		env.srv.handleEventsSSE(sseRec2, sseReq2)
	}()
	time.Sleep(40 * time.Millisecond)
	sseCancel2()
	<-sseDone2
	sseOut2 := sseRec2.Body.String()
	if !strings.Contains(sseOut2, ev3.ID) || !strings.Contains(sseOut2, "event: message") || !strings.Contains(sseOut2, ev4.ID) {
		t.Fatalf("expected replay to include %s (event: message) and %s, got:\n%s", ev3.ID, ev4.ID, sseOut2)
	}

	// SSE tail=1 returns only the single latest event (live-five)
	sseCtx3, sseCancel3 := context.WithCancel(context.Background())
	sseReq3 := httptest.NewRequest(http.MethodGet,
		"/api/events/stream?workspaceId=ws-stream&lastEventId="+ev1.ID+"&tail=1", nil).WithContext(sseCtx3)
	sseRec3 := httptest.NewRecorder()
	sseDone3 := make(chan struct{})
	go func() {
		defer close(sseDone3)
		env.srv.handleEventsSSE(sseRec3, sseReq3)
	}()
	time.Sleep(40 * time.Millisecond)
	sseCancel3()
	<-sseDone3
	sseOut3 := sseRec3.Body.String()
	if !strings.Contains(sseOut3, "live-five") || strings.Contains(sseOut3, ev4.ID) {
		t.Fatalf("expected tail=1 to include only latest event live-five, got:\n%s", sseOut3)
	}

	// WebSocket non-upgrade HTTP request returns early cleanly
	recNoWS := extraDoJSON(t, env.srv.Handler(), http.MethodGet, "/api/events/ws?workspaceId=ws-stream", nil)
	if recNoWS.Code != http.StatusBadRequest {
		t.Fatalf("plain HTTP GET to ws endpoint: %d", recNoWS.Code)
	}

	// WebSocket replay via sinceId + tail + filter + live event delivery
	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=ws-stream&agent=agent-a&types=task&tail=999&sinceId=" + ev1.ID
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var gotReplay bus.Event
	if err := conn.ReadJSON(&gotReplay); err != nil {
		t.Fatalf("WS read replay 1: %v", err)
	}
	if gotReplay.Message != "four" {
		t.Fatalf("expected replayed 'four', got %+v", gotReplay)
	}
	var gotReplay2 bus.Event
	if err := conn.ReadJSON(&gotReplay2); err != nil {
		t.Fatalf("WS read replay 2: %v", err)
	}
	if gotReplay2.Message != "live-five" {
		t.Fatalf("expected replayed 'live-five', got %+v", gotReplay2)
	}

	eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-b", Type: bus.EventMetric, Message: "ws-skip"})
	eventBus.Publish(bus.Event{WorkspaceID: "ws-stream", AgentName: "agent-a", Type: bus.EventTask, Message: "ws-live"})

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var gotLive bus.Event
	if err := conn.ReadJSON(&gotLive); err != nil {
		t.Fatalf("WS read live: %v", err)
	}
	if gotLive.Message != "ws-live" {
		t.Fatalf("expected live 'ws-live', got %+v", gotLive)
	}

	// Close client cleanly to exercise read-loop disconnect path.
	_ = conn.Close()

	// WebSocket replay via tail=1 only (sinceID == "" branch)
	wsURL2 := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=ws-stream&agent=agent-a&tail=1"
	conn2, _, err := websocket.DefaultDialer.Dial(wsURL2, nil)
	if err != nil {
		t.Fatalf("WS2 dial: %v", err)
	}
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(2 * time.Second))
	var gotTail bus.Event
	if err := conn2.ReadJSON(&gotTail); err != nil {
		t.Fatalf("WS2 read tail: %v", err)
	}
	if gotTail.Message != "ws-live" {
		t.Fatalf("expected tail 'ws-live', got %+v", gotTail)
	}

	// WebSocket replay via lastEventId query param (unfiltered, starts right after ev4)
	wsURL3 := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=ws-stream&lastEventId=" + ev4.ID
	conn3, _, err := websocket.DefaultDialer.Dial(wsURL3, nil)
	if err != nil {
		t.Fatalf("WS3 dial: %v", err)
	}
	defer conn3.Close()
	_ = conn3.SetReadDeadline(time.Now().Add(2 * time.Second))
	var gotAfter bus.Event
	if err := conn3.ReadJSON(&gotAfter); err != nil {
		t.Fatalf("WS3 read after: %v", err)
	}
	if gotAfter.Message != "filtered-live" {
		t.Fatalf("expected 'filtered-live' after ev4, got %+v", gotAfter)
	}
}

// --- 6. devops_handlers.go ---

func TestHandlersExtraDevOpsHelpersAndK8sMatrix(t *testing.T) {
	// Pure helpers
	if !parseDevOpsBoolQuery("1") || !parseDevOpsBoolQuery("TRUE") || !parseDevOpsBoolQuery("yes") || !parseDevOpsBoolQuery("on") {
		t.Fatalf("parseDevOpsBoolQuery true cases failed")
	}
	if parseDevOpsBoolQuery("0") || parseDevOpsBoolQuery("false") || parseDevOpsBoolQuery("") {
		t.Fatalf("parseDevOpsBoolQuery false cases failed")
	}
	if fallbackDash("  ") != "—" || fallbackDash("prod") != "prod" {
		t.Fatalf("fallbackDash mismatch")
	}
	if trimTailUTF8("abc", 0) != "abc" || trimTailUTF8("abc", 10) != "abc" {
		t.Fatalf("trimTailUTF8 short/zero mismatch")
	}
	// Multi-byte rune boundary truncation ("ä" is 2 bytes)
	trimmed := trimTailUTF8("aaaäää", 5)
	if !strings.HasPrefix(trimmed, "... [gekürzt]\n") {
		t.Fatalf("trimTailUTF8 expected prefix, got %q", trimmed)
	}
	if isK8sBlockedSecurityErr(nil) || isK8sBlockedSecurityErr(errors.New("timeout")) || !isK8sBlockedSecurityErr(errors.New("Blocked For Security")) {
		t.Fatalf("isK8sBlockedSecurityErr mismatch")
	}

	env := newIntegrationEnv(t, "extra-devops-token")
	h := env.srv.Handler()

	// 1. Kubernetes == nil -> 503 across all guarded endpoints
	env.srv.deps.Kubernetes = nil
	if env.srv.k8sForSSHHost("h1") != nil {
		t.Fatalf("expected nil from k8sForSSHHost when Kubernetes is nil")
	}
	for _, tc := range []struct{ method, url string }{
		{http.MethodGet, "/api/k8s/logs?pod=p1"},
		{http.MethodPost, "/api/k8s/context"},
		{http.MethodGet, "/api/k8s/workloads"},
		{http.MethodGet, "/api/k8s/describe?kind=pod&name=p1"},
		{http.MethodGet, "/api/k8s/yaml?kind=pod&name=p1"},
		{http.MethodPost, "/api/k8s/rollout-restart"},
		{http.MethodPost, "/api/k8s/scale"},
		{http.MethodPost, "/api/k8s/pods/delete"},
		{http.MethodPost, "/api/k8s/transport"},
		{http.MethodGet, "/api/k8s/nodes"},
		{http.MethodPost, "/api/k8s/namespaces"},
		{http.MethodPost, "/api/k8s/exec"},
	} {
		rec := extraDoJSON(t, h, tc.method, tc.url, map[string]any{})
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("nil k8s %s %s: got %d want 503", tc.method, tc.url, rec.Code)
		}
	}

	// 2. Minimal k8s.Inspector -> 501 for optional endpoints + PodLogs fallback paths
	minK8s := &extraMinimalK8s{}
	env.srv.deps.Kubernetes = minK8s
	if env.srv.k8sForSSHHost("h1") != minK8s {
		t.Fatalf("expected minimal k8s passthrough from k8sForSSHHost")
	}
	if env.srv.k8sForSSHHost("") != minK8s {
		t.Fatalf("expected empty sshHostId passthrough")
	}

	for _, tc := range []struct{ method, url string }{
		{http.MethodPost, "/api/k8s/context"},
		{http.MethodGet, "/api/k8s/workloads"},
		{http.MethodGet, "/api/k8s/describe?kind=pod&name=p1"},
		{http.MethodGet, "/api/k8s/yaml?kind=pod&name=p1"},
		{http.MethodPost, "/api/k8s/rollout-restart"},
		{http.MethodPost, "/api/k8s/scale"},
		{http.MethodPost, "/api/k8s/pods/delete"},
		{http.MethodPost, "/api/k8s/transport"},
		{http.MethodGet, "/api/k8s/nodes"},
		{http.MethodPost, "/api/k8s/namespaces"},
		{http.MethodPost, "/api/k8s/exec"},
	} {
		rec := extraDoJSON(t, h, tc.method, tc.url, map[string]any{"command": "get pods"})
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("minimal k8s %s %s: got %d want 501 (%s)", tc.method, tc.url, rec.Code, rec.Body.String())
		}
	}

	// Overview / Namespaces / Pods happy & error paths
	rec := extraDoJSON(t, h, http.MethodGet, "/api/k8s/overview", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"min-ctx"`) {
		t.Fatalf("k8s overview: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/namespaces?context=c1", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ops"`) {
		t.Fatalf("k8s namespaces ok: %d %s", rec.Code, rec.Body.String())
	}
	minK8s.nsErr = errors.New("ns err")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/namespaces", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("k8s namespaces err: %d", rec.Code)
	}
	minK8s.nsErr = nil

	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/pods?namespace=ops", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"api-0"`) {
		t.Fatalf("k8s pods ok: %d %s", rec.Code, rec.Body.String())
	}
	minK8s.podsErr = errors.New("pods err")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/pods", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("k8s pods err: %d", rec.Code)
	}
	minK8s.podsErr = nil

	// PodLogs: missing pod, minimal without context, minimal with context, logs err, events err
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/logs", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("k8s logs missing pod: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/logs?namespace=ops&pod=api-0&tail=50", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pod-log-line"`) {
		t.Fatalf("k8s logs minimal no-ctx: %d %s", rec.Code, rec.Body.String())
	}
	minK8s.eventsErr = errors.New("ev fail")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/logs?context=c1&namespace=ops&pod=api-0", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ev fail") {
		t.Fatalf("k8s logs minimal with-ctx + events err: %d %s", rec.Code, rec.Body.String())
	}
	minK8s.logsErr = errors.New("log fail")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/logs?pod=api-0", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("k8s logs err: %d", rec.Code)
	}

	// k8sPodLogsOptions interface (without context options)
	env.srv.deps.Kubernetes = &extraK8sLogsOptionsOnly{}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/logs?namespace=app&pod=web&container=c&previous=yes&tail=20", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"opt:app/web/c/true"`) {
		t.Fatalf("k8s logs options-only: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Basic ops (validation, errors, nil-slice normalization, non-protected CreateNamespace & RunCommand)
	basic := &extraK8sBasicOps{nilNodes: true, nilWL: true, nilNSList: true}
	env.srv.deps.Kubernetes = basic

	// SwitchContext validation & contextName alias & error
	rec = extraDoCall(t, env.srv.handleK8sSwitchContext, http.MethodPost, "/api/k8s/context", nil, `{bad`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("switch context bad json: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/context", map[string]string{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("switch context empty: %d", rec.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/context", map[string]string{"contextName": "eu-ctx"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"eu-ctx"`) {
		t.Fatalf("switch context alias: %d %s", rec.Code, rec.Body.String())
	}
	basic.switchErr = errors.New("bad ctx")
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/context", map[string]string{"context": "bad"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("switch context err: %d", rec.Code)
	}

	// Workloads nil slice normalization & error
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/workloads?namespace=app", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deployments":[]`) {
		t.Fatalf("workloads nil normalize: %d %s", rec.Code, rec.Body.String())
	}
	basic.workloadErr = errors.New("wl err")
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/workloads", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("workloads err: %d", rec.Code)
	}

	// Describe & YAML validation & non-security error
	for _, ep := range []string{"/api/k8s/describe", "/api/k8s/yaml"} {
		if r := extraDoJSON(t, h, http.MethodGet, ep+"?name=x", nil); r.Code != http.StatusBadRequest {
			t.Fatalf("%s missing kind: %d", ep, r.Code)
		}
		if r := extraDoJSON(t, h, http.MethodGet, ep+"?kind=pod", nil); r.Code != http.StatusBadRequest {
			t.Fatalf("%s missing name: %d", ep, r.Code)
		}
	}
	basic.describeErr = errors.New("not found")
	basic.yamlErr = errors.New("not found")
	if r := extraDoJSON(t, h, http.MethodGet, "/api/k8s/describe?kind=pod&name=p", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("describe err: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodGet, "/api/k8s/yaml?kind=pod&name=p", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("yaml err: %d", r.Code)
	}

	// RolloutRestart validation & error
	if r := extraDoCall(t, env.srv.handleK8sRolloutRestart, http.MethodPost, "/api/k8s/rollout-restart", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("rollout bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/rollout-restart", map[string]string{}); r.Code != http.StatusBadRequest {
		t.Fatalf("rollout missing name: %d", r.Code)
	}
	basic.restartErr = errors.New("restart err")
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/rollout-restart", map[string]string{"name": "api"}); r.Code != http.StatusBadRequest {
		t.Fatalf("rollout err: %d", r.Code)
	}

	// ScaleDeployment validation & error
	if r := extraDoCall(t, env.srv.handleK8sScaleDeployment, http.MethodPost, "/api/k8s/scale", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("scale bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/scale", map[string]any{"replicas": 2}); r.Code != http.StatusBadRequest {
		t.Fatalf("scale missing name: %d", r.Code)
	}
	basic.scaleErr = errors.New("scale err")
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/scale", map[string]any{"name": "api", "replicas": 2}); r.Code != http.StatusBadRequest {
		t.Fatalf("scale err: %d", r.Code)
	}

	// DeletePod validation, query fallback, body.pod alias & error
	if r := extraDoCall(t, env.srv.handleK8sDeletePod, http.MethodPost, "/api/k8s/pods/delete", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("delete pod bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/pods/delete", map[string]any{}); r.Code != http.StatusBadRequest {
		t.Fatalf("delete pod missing name: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/pods/delete?context=c1&namespace=ns1&pod=web-q", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":"web-q"`) {
		t.Fatalf("delete pod query fallback: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/pods/delete", map[string]string{"pod": "web-b"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":"web-b"`) {
		t.Fatalf("delete pod body.pod: %d %s", rec.Code, rec.Body.String())
	}
	basic.deleteErr = errors.New("delete err")
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/pods/delete?name=web-x", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("delete pod err: %d", r.Code)
	}

	// Nodes nil normalization & error
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/nodes", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nodes":[]`) {
		t.Fatalf("nodes nil normalize: %d %s", rec.Code, rec.Body.String())
	}
	basic.nodesErr = errors.New("nodes err")
	if r := extraDoJSON(t, h, http.MethodGet, "/api/k8s/nodes", nil); r.Code != http.StatusBadRequest {
		t.Fatalf("nodes err: %d", r.Code)
	}

	// CreateNamespace (basic non-protected + nil namespaces slice + validation + error)
	if r := extraDoCall(t, env.srv.handleK8sCreateNamespace, http.MethodPost, "/api/k8s/namespaces", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("create ns bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/namespaces", map[string]any{"name": "   "}); r.Code != http.StatusBadRequest {
		t.Fatalf("create ns empty name: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/namespaces", map[string]any{"name": "Staging"})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"name":"staging"`) || !strings.Contains(rec.Body.String(), `"namespaces":[]`) {
		t.Fatalf("create ns basic: %d %s", rec.Code, rec.Body.String())
	}
	basic.createNSErr = errors.New("ns create err")
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/namespaces", map[string]any{"name": "fail-ns"}); r.Code != http.StatusBadRequest {
		t.Fatalf("create ns err: %d", r.Code)
	}

	// Exec (bad JSON, basic RunCommand ok, non-security err -> 200)
	if r := extraDoCall(t, env.srv.handleK8sExec, http.MethodPost, "/api/k8s/exec", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("exec bad json: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/exec", map[string]any{"command": "get pods"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"basic-exec-ok"`) {
		t.Fatalf("exec basic ok: %d %s", rec.Code, rec.Body.String())
	}
	basic.execErr = errors.New("exit status 1")
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/exec", map[string]any{"command": "get bad"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exit status 1"`) {
		t.Fatalf("exec non-security err: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Protected ops (merged store protected namespaces + 403 security block)
	_ = env.store.SetK8sProtectedNamespaces([]string{"prod-core"})
	prot := &extraK8sProtectedOps{}
	env.srv.deps.Kubernetes = prot
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/namespaces", map[string]any{
		"name":                "feature-a",
		"protectedNamespaces": []string{"billing"},
	})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "protected-created:feature-a") {
		t.Fatalf("create ns protected: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Join(prot.lastProtected, ",") != "prod-core,billing" {
		t.Fatalf("expected merged protected namespaces, got %v", prot.lastProtected)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/exec", map[string]any{
		"command":             "get pods",
		"protectedNamespaces": []string{"vip"},
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "protected-exec-ok") {
		t.Fatalf("exec protected ok: %d %s", rec.Code, rec.Body.String())
	}
	prot.execErr = errors.New("command blocked for security")
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/exec", map[string]any{"command": "get secrets"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("exec security block: got %d want 403 (%s)", rec.Code, rec.Body.String())
	}

	// 5. Real *k8s.Service with fake SSHRunner covers SetTransport & WithSSHHost
	realK8s := k8s.NewService()
	sshFake := &extraK8sSSHRunner{stdout: `{"items":[]}`}
	realK8s.SetSSHRunner(sshFake, func(id string) (string, bool) {
		if id == "host-1" {
			return "prod-ssh", true
		}
		return "", false
	})
	env.srv.deps.Kubernetes = realK8s

	if r := extraDoCall(t, env.srv.handleK8sSetTransport, http.MethodPost, "/api/k8s/transport", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("set transport bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/transport", map[string]string{"sshHostId": "missing-host"}); r.Code != http.StatusBadRequest {
		t.Fatalf("set transport unknown host: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/transport", map[string]string{"sshHostId": "host-1"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"transport":"ssh"`) {
		t.Fatalf("set transport ssh ok: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/k8s/nodes", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nodes":[]`) {
		t.Fatalf("real k8s nodes via ssh: %d %s", rec.Code, rec.Body.String())
	}
	if scoped := env.srv.k8sForSSHHost("host-1"); scoped == nil {
		t.Fatalf("expected non-nil scoped k8s service")
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/transport", map[string]string{"sshHostId": ""})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"transport":"local"`) {
		t.Fatalf("set transport local reset: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandlersExtraDevOpsDebugAndGitHub(t *testing.T) {
	env := newIntegrationEnv(t, "extra-debug-token")
	extraConfigureCustomProvider(t, env, "true")
	h := env.srv.Handler()

	repoDir := t.TempDir()
	layerDir := filepath.Join(repoDir, "app")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layer: %v", err)
	}
	ws := extraNewWorkspace(t, env, "DebugWS", repoDir)
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "app", Name: "App", Path: "app", Provider: "custom"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// handleK8sDebugPod validation & paths
	env.srv.deps.Kubernetes = &extraMinimalK8s{
		logsErr:   errors.New("logs unavailable"),
		eventsErr: errors.New("events unavailable"),
	}
	if r := extraDoCall(t, env.srv.handleK8sDebugPod, http.MethodPost, "/api/k8s/debug", nil, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("k8s debug bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]string{"workspaceId": ws.ID}); r.Code != http.StatusBadRequest {
		t.Fatalf("k8s debug missing pod: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]string{"pod": "p1"}); r.Code != http.StatusBadRequest {
		t.Fatalf("k8s debug missing workspaceId: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]string{"pod": "p1", "workspaceId": "missing"}); r.Code != http.StatusNotFound {
		t.Fatalf("k8s debug unknown ws: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]string{"pod": "p1", "workspaceId": ws.ID, "layerId": "nope"}); r.Code != http.StatusNotFound {
		t.Fatalf("k8s debug unknown layer: %d", r.Code)
	}
	rec := extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]any{
		"context":     "prod",
		"namespace":   "api",
		"pod":         "web-1",
		"workspaceId": ws.ID,
		"layerId":     "app",
	})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"job"`) {
		t.Fatalf("k8s debug happy path: %d %s", rec.Code, rec.Body.String())
	}

	// Empty logs & events branch + default provider conflict path
	env.srv.deps.Kubernetes = &extraMinimalK8s{}
	noProvWS := extraNewWorkspace(t, env, "NoProvWS", t.TempDir())
	_, _ = env.store.UpdateWorkspace(noProvWS.ID, "NoProvWS", "extra", "invalid-provider")
	rec = extraDoJSON(t, h, http.MethodPost, "/api/k8s/debug", map[string]any{
		"pod":         "web-2",
		"workspaceId": noProvWS.ID,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("k8s debug invalid provider conflict: got %d want 409", rec.Code)
	}

	// handleListGitHubIssues / Runs: 404, non-forge fallback, and GitLab forge error branch
	if r := extraDoJSON(t, h, http.MethodGet, "/api/workspaces/missing/github/issues", nil); r.Code != http.StatusNotFound {
		t.Fatalf("github issues missing ws: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodGet, "/api/workspaces/missing/github/runs", nil); r.Code != http.StatusNotFound {
		t.Fatalf("github runs missing ws: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+ws.ID+"/github/issues?limit=5&layerId=app", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"issues"`) {
		t.Fatalf("github issues fallback: %d %s", rec.Code, rec.Body.String())
	}
	rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+ws.ID+"/github/runs?limit=5&layerId=app", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"runs"`) {
		t.Fatalf("github runs fallback: %d %s", rec.Code, rec.Body.String())
	}

	if _, err := exec.LookPath("git"); err == nil {
		glErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"gitlab boom"}`))
		}))
		t.Cleanup(glErrSrv.Close)

		forgeSvc, err := gitforge.NewService(env.dataDir)
		if err != nil {
			t.Fatalf("gitforge.NewService: %v", err)
		}
		if _, err := forgeSvc.Store().Add(gitforge.InstanceConfig{
			Name:     "Err GitLab",
			Provider: gitforge.ProviderGitLab,
			BaseURL:  glErrSrv.URL,
			Token:    "glpat-err-token-123456",
		}); err != nil {
			t.Fatalf("forge Store.Add: %v", err)
		}
		env.srv.deps.Forge = forgeSvc

		glDir := t.TempDir()
		runGitCmd(t, glDir, "init")
		runGitCmd(t, glDir, "remote", "add", "origin", glErrSrv.URL+"/acme/fail.git")
		glWS := extraNewWorkspace(t, env, "GitLabErrWS", glDir)

		rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+glWS.ID+"/github/issues", nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"provider":"gitlab"`) || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Fatalf("gitlab issues error branch: %d %s", rec.Code, rec.Body.String())
		}
		rec = extraDoJSON(t, h, http.MethodGet, "/api/workspaces/"+glWS.ID+"/github/runs", nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"provider":"gitlab"`) || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Fatalf("gitlab runs error branch: %d %s", rec.Code, rec.Body.String())
		}
	}

	// handleDebugGitHubRun: 404, empty runId, bad JSON, unknown layer, valid job, pipeline start
	if r := extraDoJSON(t, h, http.MethodPost, "/api/workspaces/missing/github/runs/123/debug", nil); r.Code != http.StatusNotFound {
		t.Fatalf("debug run missing ws: %d", r.Code)
	}
	if r := extraDoCall(t, env.srv.handleDebugGitHubRun, http.MethodPost, "/api/workspaces/"+ws.ID+"/github/runs//debug",
		map[string]string{"id": ws.ID, "runId": "   "}, ""); r.Code != http.StatusBadRequest {
		t.Fatalf("debug run empty runId: %d", r.Code)
	}
	if r := extraDoCall(t, env.srv.handleDebugGitHubRun, http.MethodPost, "/api/workspaces/"+ws.ID+"/github/runs/123/debug",
		map[string]string{"id": ws.ID, "runId": "123"}, `{bad`); r.Code != http.StatusBadRequest {
		t.Fatalf("debug run bad json: %d", r.Code)
	}
	if r := extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/github/runs/123/debug", map[string]any{"layerId": "missing"}); r.Code != http.StatusNotFound {
		t.Fatalf("debug run missing layer: %d", r.Code)
	}
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/github/runs/123/debug", map[string]any{"layerId": "app"})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"job"`) {
		t.Fatalf("debug run layer happy path: %d %s", rec.Code, rec.Body.String())
	}
	// Pipeline path (either 202 run started or 409 conflict if pipeline refuses)
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+ws.ID+"/github/runs/456/debug", map[string]any{"usePipeline": true})
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusConflict {
		t.Fatalf("debug run pipeline unexpected: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Code == http.StatusAccepted && env.srv.deps.Pipeline != nil {
		for _, run := range env.srv.deps.Pipeline.ListRuns(ws.ID) {
			if run != nil && run.Status == pipeline.RunRunning {
				_, _ = env.srv.deps.Pipeline.Abort(ws.ID, run.ID)
			}
		}
	}
	// Conflict path when default provider is invalid
	rec = extraDoJSON(t, h, http.MethodPost, "/api/workspaces/"+noProvWS.ID+"/github/runs/789/debug", map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("debug run invalid provider conflict: got %d want 409 (%s)", rec.Code, rec.Body.String())
	}
}
