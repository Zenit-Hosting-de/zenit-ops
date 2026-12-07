package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func callHandlerJSON(
	t *testing.T,
	handler http.HandlerFunc,
	method string,
	targetURL string,
	pathVals map[string]string,
	body any,
) *httptest.ResponseRecorder {
	t.Helper()
	var reqBody *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reqBody = bytes.NewReader(raw)
	} else {
		reqBody = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, targetURL, reqBody)
	req.RemoteAddr = "127.0.0.1:42424"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pathVals {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestWave2AuthReverseProxyOriginCheck(t *testing.T) {
	t.Setenv("ZENIT_TRUST_PROXY", "")

	cases := []struct {
		name       string
		trustEnv   string
		remoteAddr string
		host       string
		fwdProto   string
		fwdHost    string
		origin     string
		want       bool
	}{
		{
			name:       "loopback proxy https matches r.Host",
			remoteAddr: "127.0.0.1:54321",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "https://ops.example.com",
			want:       true,
		},
		{
			name:       "ipv6 loopback proxy https matches r.Host",
			remoteAddr: "[::1]:54321",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "https://ops.example.com",
			want:       true,
		},
		{
			name:       "loopback proxy https matches X-Forwarded-Host",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:3333",
			fwdProto:   "https",
			fwdHost:    "ops.example.com",
			origin:     "https://ops.example.com",
			want:       true,
		},
		{
			name:       "loopback proxy https matches X-Forwarded-Host with explicit port",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:3333",
			fwdProto:   "https",
			fwdHost:    "ops.example.com:8443",
			origin:     "https://ops.example.com:8443",
			want:       true,
		},
		{
			name:       "loopback proxy rejects evil origin",
			remoteAddr: "127.0.0.1:54321",
			host:       "ops.example.com",
			fwdProto:   "https",
			fwdHost:    "ops.example.com",
			origin:     "https://evil.com",
			want:       false,
		},
		{
			name:       "loopback proxy rejects http downgrade when X-Forwarded-Proto is https",
			remoteAddr: "127.0.0.1:54321",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "http://ops.example.com",
			want:       false,
		},
		{
			name:       "loopback proxy rejects invalid X-Forwarded-Host",
			remoteAddr: "127.0.0.1:54321",
			host:       "127.0.0.1:3333",
			fwdProto:   "https",
			fwdHost:    "evil.com/injected",
			origin:     "https://evil.com",
			want:       false,
		},
		{
			name:       "untrusted non-loopback proxy ignores X-Forwarded-Proto",
			remoteAddr: "203.0.113.9:44321",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "https://ops.example.com",
			want:       false,
		},
		{
			name:       "untrusted non-loopback proxy ignores spoofed X-Forwarded-Host",
			remoteAddr: "203.0.113.9:44321",
			host:       "192.168.1.50:3333",
			fwdProto:   "https",
			fwdHost:    "evil.com",
			origin:     "https://evil.com",
			want:       false,
		},
		{
			name:       "ZENIT_TRUST_PROXY=true allows non-loopback proxy https origin",
			trustEnv:   "true",
			remoteAddr: "172.18.0.2:40000",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "https://ops.example.com",
			want:       true,
		},
		{
			name:       "ZENIT_TRUST_PROXY=true still blocks evil origin",
			trustEnv:   "true",
			remoteAddr: "172.18.0.2:40000",
			host:       "ops.example.com",
			fwdProto:   "https",
			origin:     "https://evil.com",
			want:       false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZENIT_TRUST_PROXY", tc.trustEnv)
			req := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/workspaces", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			if tc.fwdProto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.fwdProto)
			}
			if tc.fwdHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.fwdHost)
			}
			got := isAllowedOriginWithConfig(req, tc.origin, 3333, "http://127.0.0.1:3333", "http://192.168.1.50:3333")
			if got != tc.want {
				t.Fatalf("isAllowedOriginWithConfig() = %v, want %v", got, tc.want)
			}
		})
	}

	// End-to-end check through Server.Handler(): TLS proxy POST succeeds with valid token,
	// while Sec-Fetch-Site: cross-site and evil Origin are still blocked with 403.
	t.Setenv("ZENIT_ALLOWED_HOSTS", "ops.example.com")
	env := newIntegrationEnv(t, "PROXYTOK")
	h := env.srv.Handler()
	wsDir := t.TempDir()

	okReq := httptest.NewRequest(http.MethodPost, "http://ops.example.com/api/workspaces",
		strings.NewReader(`{"name":"Proxied","path":`+jsonQuote(wsDir)+`}`))
	okReq.RemoteAddr = "127.0.0.1:50001"
	okReq.Host = "ops.example.com"
	okReq.Header.Set("Content-Type", "application/json")
	okReq.Header.Set("X-Forwarded-Proto", "https")
	okReq.Header.Set("X-Forwarded-For", "198.51.100.20")
	okReq.Header.Set("Origin", "https://ops.example.com")
	okReq.Header.Set("Authorization", "Bearer PROXYTOK")
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("proxied HTTPS POST got %d, want 201 (body=%s)", okRec.Code, okRec.Body.String())
	}

	crossSiteReq := httptest.NewRequest(http.MethodPost, "http://ops.example.com/api/workspaces",
		strings.NewReader(`{"name":"Evil","path":`+jsonQuote(wsDir)+`}`))
	crossSiteReq.RemoteAddr = "127.0.0.1:50002"
	crossSiteReq.Host = "ops.example.com"
	crossSiteReq.Header.Set("Content-Type", "application/json")
	crossSiteReq.Header.Set("X-Forwarded-Proto", "https")
	crossSiteReq.Header.Set("Origin", "https://ops.example.com")
	crossSiteReq.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSiteReq.Header.Set("Authorization", "Bearer PROXYTOK")
	crossRec := httptest.NewRecorder()
	h.ServeHTTP(crossRec, crossSiteReq)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site must return 403, got %d", crossRec.Code)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestWave2LauncherLANSelectionAndHeadlessLinux(t *testing.T) {
	up := net.FlagUp
	upLoop := net.FlagUp | net.FlagLoopback

	// 1. Virtual/container bridges skipped; real LAN preferred over tailscale0.
	got := selectLANIPFromCandidates([]lanIfaceCandidate{
		{name: "lo", flags: upLoop, ips: []net.IP{net.ParseIP("127.0.0.1")}},
		{name: "docker0", flags: up, ips: []net.IP{net.ParseIP("172.17.0.1")}},
		{name: "veth8a91c", flags: up, ips: []net.IP{net.ParseIP("172.18.0.2")}},
		{name: "br-91ab3c", flags: up, ips: []net.IP{net.ParseIP("172.19.0.1")}},
		{name: "virbr0", flags: up, ips: []net.IP{net.ParseIP("192.168.122.1")}},
		{name: "cni0", flags: up, ips: []net.IP{net.ParseIP("10.244.0.1")}},
		{name: "flannel.1", flags: up, ips: []net.IP{net.ParseIP("10.244.1.0")}},
		{name: "podman0", flags: up, ips: []net.IP{net.ParseIP("10.88.0.1")}},
		{name: "tailscale0", flags: up, ips: []net.IP{net.ParseIP("100.64.10.5")}},
		{name: "eth0", flags: up, ips: []net.IP{net.ParseIP("192.168.1.42")}},
	})
	if got != "192.168.1.42" {
		t.Fatalf("expected real LAN IP 192.168.1.42 over bridges and tailscale0, got %q", got)
	}

	// 2. Falls back to tailscale0 when only virtual bridges + tailscale exist.
	gotTS := selectLANIPFromCandidates([]lanIfaceCandidate{
		{name: "docker0", flags: up, ips: []net.IP{net.ParseIP("172.17.0.1")}},
		{name: "tailscale0", flags: up, ips: []net.IP{net.ParseIP("100.64.10.5")}},
	})
	if gotTS != "100.64.10.5" {
		t.Fatalf("expected fallback tailscale0 IP 100.64.10.5, got %q", gotTS)
	}

	// 3. Returns 127.0.0.1 when only virtual bridges exist.
	gotNone := selectLANIPFromCandidates([]lanIfaceCandidate{
		{name: "docker0", flags: up, ips: []net.IP{net.ParseIP("172.17.0.1")}},
		{name: "br-1234", flags: up, ips: []net.IP{net.ParseIP("172.20.0.1")}},
	})
	if gotNone != "127.0.0.1" {
		t.Fatalf("expected 127.0.0.1 when only bridge interfaces exist, got %q", gotNone)
	}

	// 4. OpenAppWindow on headless Linux without DISPLAY/WAYLAND_DISPLAY returns headless-no-display.
	if runtime.GOOS == "linux" {
		t.Setenv("DISPLAY", "")
		t.Setenv("WAYLAND_DISPLAY", "")
		res := OpenAppWindow("http://127.0.0.1:3333")
		if res != "headless-no-display" {
			t.Fatalf("OpenAppWindow on headless Linux = %q, want %q", res, "headless-no-display")
		}
	}
}

func TestWave2DaemonLogsHandler(t *testing.T) {
	env := newIntegrationEnv(t, "DAEMONLOG")

	// Missing log file returns 200 with empty logs and default tail=200.
	recEmpty := callHandlerJSON(t, env.srv.handleDaemonLogs, http.MethodGet, "/api/system/daemon/logs", nil, nil)
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("empty daemon logs got %d, want 200", recEmpty.Code)
	}
	emptyResp := decodeJSON[struct {
		Logs  string   `json:"logs"`
		Lines []string `json:"lines"`
		Tail  int      `json:"tail"`
	}](t, recEmpty.Body.Bytes())
	if emptyResp.Logs != "" || len(emptyResp.Lines) != 0 || emptyResp.Tail != 200 {
		t.Fatalf("unexpected empty daemon logs response: %+v", emptyResp)
	}

	// Write 8 log lines and request tail=3.
	logContent := "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\n"
	if err := os.WriteFile(daemon.LogFilePath(env.dataDir), []byte(logContent), 0o600); err != nil {
		t.Fatalf("write daemon.log: %v", err)
	}

	recTail := callHandlerJSON(t, env.srv.handleDaemonLogs, http.MethodGet, "/api/system/daemon/logs?tail=3", nil, nil)
	if recTail.Code != http.StatusOK {
		t.Fatalf("tail=3 daemon logs got %d, want 200", recTail.Code)
	}
	tailResp := decodeJSON[struct {
		Logs  string   `json:"logs"`
		Lines []string `json:"lines"`
		Tail  int      `json:"tail"`
	}](t, recTail.Body.Bytes())
	if tailResp.Tail != 3 || len(tailResp.Lines) != 3 || tailResp.Lines[0] != "line6" || tailResp.Lines[2] != "line8" {
		t.Fatalf("unexpected tail=3 response: %+v", tailResp)
	}

	// Oversized tail clamped to 2000.
	recClamp := callHandlerJSON(t, env.srv.handleDaemonLogs, http.MethodGet, "/api/system/daemon/logs?tail=99999", nil, nil)
	clampResp := decodeJSON[struct {
		Tail int `json:"tail"`
	}](t, recClamp.Body.Bytes())
	if clampResp.Tail != 2000 {
		t.Fatalf("expected clamped tail=2000, got %d", clampResp.Tail)
	}
}

type worktreeWriterStubProvider struct{}

func (p *worktreeWriterStubProvider) ID() string     { return "stub-wt-writer" }
func (p *worktreeWriterStubProvider) Name() string   { return "Stub WT Writer" }
func (p *worktreeWriterStubProvider) Binary() string { return "stub-wt" }
func (p *worktreeWriterStubProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.ID(), Name: p.Name(), Found: true}
}
func (p *worktreeWriterStubProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *worktreeWriterStubProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (p *worktreeWriterStubProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	target := filepath.Join(req.WorkspacePath, "subagent_feature.txt")
	if err := os.WriteFile(target, []byte("created by subagent in worktree\n"), 0o644); err != nil {
		return err
	}
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: wrote subagent_feature.txt"})
	return nil
}

func TestWave2SubagentStudioAndWorktreeLifecycleHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "SUBSTUDIO")
	env.srv.deps.Registry.Register(&worktreeWriterStubProvider{})

	rootDir := t.TempDir()
	layerDir := filepath.Join(rootDir, "backend-layer")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}

	ws, err := env.store.AddWorkspace("SubStudioWS", rootDir, "Core", "stub-wt-writer")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: "backend-layer"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// 1. Catalog endpoint
	catRec := callHandlerJSON(t, env.srv.handleSubagentCatalog, http.MethodGet, "/api/subagents/catalog", nil, nil)
	if catRec.Code != http.StatusOK {
		t.Fatalf("handleSubagentCatalog got %d, want 200", catRec.Code)
	}
	catResp := decodeJSON[struct {
		Templates  []config.SubagentTemplate `json:"templates"`
		Categories []string                  `json:"categories"`
	}](t, catRec.Body.Bytes())
	if len(catResp.Templates) < 10 || len(catResp.Categories) < 5 {
		t.Fatalf("expected built-in templates and categories, got %d templates, %d categories", len(catResp.Templates), len(catResp.Categories))
	}

	// 2. Install single template + duplicate conflict + overwrite
	instRec := callHandlerJSON(t, env.srv.handleInstallSubagentTemplates, http.MethodPost, "/api/workspaces/"+ws.ID+"/agents/install",
		map[string]string{"id": ws.ID},
		map[string]any{"templateId": "security-auditor"},
	)
	if instRec.Code != http.StatusOK {
		t.Fatalf("install security-auditor got %d, want 200 (%s)", instRec.Code, instRec.Body.String())
	}
	instResp := decodeJSON[struct {
		Installed []config.SubagentSpec `json:"installed"`
		Agents    []config.AgentFile    `json:"agents"`
	}](t, instRec.Body.Bytes())
	if len(instResp.Installed) != 1 || instResp.Installed[0].ID != "security-auditor" || len(instResp.Agents) == 0 {
		t.Fatalf("unexpected install response: %+v", instResp)
	}

	conflictRec := callHandlerJSON(t, env.srv.handleInstallSubagentTemplates, http.MethodPost, "/api/workspaces/"+ws.ID+"/agents/install",
		map[string]string{"id": ws.ID},
		map[string]any{"templateId": "security-auditor", "overwrite": false},
	)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("duplicate install without overwrite got %d, want 409", conflictRec.Code)
	}

	// Install bundle into specific layer
	bundleRec := callHandlerJSON(t, env.srv.handleInstallSubagentTemplates, http.MethodPost, "/api/workspaces/"+ws.ID+"/agents/install",
		map[string]string{"id": ws.ID},
		map[string]any{"templateIds": []string{"code-quality", "api-architect"}, "layerId": "backend"},
	)
	if bundleRec.Code != http.StatusOK {
		t.Fatalf("bundle install into layer got %d, want 200 (%s)", bundleRec.Code, bundleRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(layerDir, ".agent", "agents", "code-quality.md")); err != nil {
		t.Fatalf("expected code-quality.md in backend layer: %v", err)
	}

	// 3. Save custom SubagentSpec (including path mismatch check)
	mismatchRec := callHandlerJSON(t, env.srv.handleSaveSubagentSpec, http.MethodPut, "/api/workspaces/"+ws.ID+"/agents/spec/custom-qa",
		map[string]string{"id": ws.ID, "name": "custom-qa"},
		map[string]any{"id": "different-id", "title": "Mismatch"},
	)
	if mismatchRec.Code != http.StatusBadRequest {
		t.Fatalf("mismatched path/body ID got %d, want 400", mismatchRec.Code)
	}

	saveRec := callHandlerJSON(t, env.srv.handleSaveSubagentSpec, http.MethodPut, "/api/workspaces/"+ws.ID+"/agents/spec/custom-qa",
		map[string]string{"id": ws.ID, "name": "custom-qa"},
		map[string]any{
			"id":          "custom-qa",
			"title":       "Custom QA Analyst",
			"description": "Verifies API contracts",
			"tier":        config.TierVerifier,
			"access":      config.AccessReadOnly,
			"body":        "# Custom QA\nVerify contracts.",
		},
	)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save custom spec got %d, want 200 (%s)", saveRec.Code, saveRec.Body.String())
	}
	saveResp := decodeJSON[struct {
		Spec   config.SubagentSpec `json:"spec"`
		Agents []config.AgentFile  `json:"agents"`
	}](t, saveRec.Body.Bytes())
	if saveResp.Spec.ID != "custom-qa" || saveResp.Spec.Title != "Custom QA Analyst" {
		t.Fatalf("unexpected saved spec: %+v", saveResp.Spec)
	}

	// 4. Delete subagent
	delRec := callHandlerJSON(t, env.srv.handleDeleteSubagent, http.MethodDelete, "/api/workspaces/"+ws.ID+"/agents/custom-qa",
		map[string]string{"id": ws.ID, "name": "custom-qa"}, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete custom-qa got %d, want 200 (%s)", delRec.Code, delRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootDir, ".agent", "agents", "custom-qa.md")); !os.IsNotExist(err) {
		t.Fatalf("expected custom-qa.md to be deleted, stat err=%v", err)
	}
	delMissing := callHandlerJSON(t, env.srv.handleDeleteSubagent, http.MethodDelete, "/api/workspaces/"+ws.ID+"/agents/does-not-exist",
		map[string]string{"id": ws.ID, "name": "does-not-exist"}, nil)
	if delMissing.Code != http.StatusNotFound {
		t.Fatalf("delete missing subagent got %d, want 404", delMissing.Code)
	}

	// 5. Worktree Diff -> Merge -> Cleanup lifecycle (requires git)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}
	gitDir := t.TempDir()
	writeTestFile(t, gitDir, "README.md", "# Worktree Lifecycle Repo\n")
	runGitCmd(t, gitDir, "init")
	runGitCmd(t, gitDir, "config", "user.name", "Zenit Test")
	runGitCmd(t, gitDir, "config", "user.email", "test@zenit.local")
	runGitCmd(t, gitDir, "add", ".")
	runGitCmd(t, gitDir, "commit", "-m", "initial commit")

	wtWS, err := env.store.AddWorkspace("WorktreeWS", gitDir, "Core", "stub-wt-writer")
	if err != nil {
		t.Fatalf("AddWorkspace(wtWS): %v", err)
	}
	if _, err := config.SaveSubagentSpec(gitDir, config.SubagentSpec{
		ID:       "wt-builder",
		Title:    "Worktree Builder",
		Tier:     config.TierBuilder,
		Access:   config.AccessWorktreeWrite,
		Worktree: true,
		Body:     "# WT Builder",
	}); err != nil {
		t.Fatalf("SaveSubagentSpec: %v", err)
	}
	runGitCmd(t, gitDir, "add", ".")
	runGitCmd(t, gitDir, "commit", "-m", "add wt-builder subagent spec")

	run, err := env.srv.deps.Runner.SpawnSubagent(context.Background(), wtWS, runner.SpawnSubagentRequest{
		Subagent:     "wt-builder",
		Prompt:       "Create feature file",
		Provider:     "stub-wt-writer",
		UseWorktree:  true,
		KeepWorktree: true,
		Wait:         true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent: %v", err)
	}
	if !run.UsingWorktree || run.Status != runner.JobCompleted {
		t.Fatalf("expected completed worktree subagent run, got %+v", run)
	}

	diffRec := callHandlerJSON(t, env.srv.handleDiffSubagentWorktree, http.MethodGet,
		"/api/workspaces/"+wtWS.ID+"/subagents/runs/"+run.ID+"/diff",
		map[string]string{"id": wtWS.ID, "runId": run.ID}, nil)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("handleDiffSubagentWorktree got %d, want 200 (%s)", diffRec.Code, diffRec.Body.String())
	}
	diffResp := decodeJSON[runner.SubagentWorktreeDiff](t, diffRec.Body.Bytes())
	if !diffResp.HasChanges || len(diffResp.ChangedFiles) == 0 {
		t.Fatalf("expected worktree diff changes, got %+v", diffResp)
	}

	badStratRec := callHandlerJSON(t, env.srv.handleMergeSubagentWorktree, http.MethodPost,
		"/api/workspaces/"+wtWS.ID+"/subagents/runs/"+run.ID+"/merge",
		map[string]string{"id": wtWS.ID, "runId": run.ID},
		map[string]any{"strategy": "bogus"},
	)
	if badStratRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid merge strategy got %d, want 400", badStratRec.Code)
	}

	mergeRec := callHandlerJSON(t, env.srv.handleMergeSubagentWorktree, http.MethodPost,
		"/api/workspaces/"+wtWS.ID+"/subagents/runs/"+run.ID+"/merge",
		map[string]string{"id": wtWS.ID, "runId": run.ID},
		map[string]any{"strategy": "squash"},
	)
	if mergeRec.Code != http.StatusOK {
		t.Fatalf("handleMergeSubagentWorktree got %d, want 200 (%s)", mergeRec.Code, mergeRec.Body.String())
	}
	mergeResp := decodeJSON[runner.SubagentMergeResult](t, mergeRec.Body.Bytes())
	if !mergeResp.Merged || mergeResp.CommitSHA == "" {
		t.Fatalf("expected merged worktree result, got %+v", mergeResp)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "subagent_feature.txt")); err != nil {
		t.Fatalf("expected merged file in main repo: %v", err)
	}

	cleanRec := callHandlerJSON(t, env.srv.handleCleanupSubagentWorktree, http.MethodPost,
		"/api/workspaces/"+wtWS.ID+"/subagents/runs/"+run.ID+"/cleanup",
		map[string]string{"id": wtWS.ID, "runId": run.ID}, nil)
	if cleanRec.Code != http.StatusOK {
		t.Fatalf("handleCleanupSubagentWorktree got %d, want 200 (%s)", cleanRec.Code, cleanRec.Body.String())
	}
	cleanResp := decodeJSON[struct {
		Cleaned bool               `json:"cleaned"`
		Run     runner.SubagentRun `json:"run"`
	}](t, cleanRec.Body.Bytes())
	if !cleanResp.Cleaned || !cleanResp.Run.WorktreeCleaned {
		t.Fatalf("expected cleaned worktree response, got %+v", cleanResp)
	}
}

func TestWave2GraphAPIConnectionsMultiProjectAndBriefHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "GRAPHMP")

	backendDir := t.TempDir()
	writeTestFile(t, backendDir, "go.mod", "module example.com/orders-backend\n\ngo 1.22\n")
	writeTestFile(t, backendDir, "internal/orders/handler.go", `package orders

import "net/http"

func HandleListOrders(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("status")
	w.WriteHeader(http.StatusOK)
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/orders", HandleListOrders)
	mux.HandleFunc("POST /api/v1/orders", HandleListOrders)
}
`)

	frontendDir := t.TempDir()
	writeTestFile(t, frontendDir, "package.json", `{"name":"orders-web","version":"1.0.0"}`)
	writeTestFile(t, frontendDir, "src/orders.service.ts", `export class OrdersService {
  constructor(private readonly http: any) {}

  listOrders() {
    return this.http.get('/api/v1/orders?status=open');
  }

  brokenEndpoint() {
    return this.http.get('/api/v1/missing-endpoint');
  }
}
`)

	wsBackend, err := env.store.AddWorkspace("OrdersBackend", backendDir, "Platform", "")
	if err != nil {
		t.Fatalf("AddWorkspace backend: %v", err)
	}
	wsFrontend, err := env.store.AddWorkspace("OrdersFrontend", frontendDir, "Platform", "")
	if err != nil {
		t.Fatalf("AddWorkspace frontend: %v", err)
	}
	// Attach layers to wsBackend so federated single-workspace tests also exercise cross-layer API connections.
	if _, err := env.store.SetLayers(wsBackend.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: backendDir},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: frontendDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// 1. handleGraphAPIConnections (single-repo layer)
	singleRec := callHandlerJSON(t, env.srv.handleGraphAPIConnections, http.MethodGet,
		"/api/workspaces/"+wsBackend.ID+"/graph/api-connections?layer=backend",
		map[string]string{"id": wsBackend.ID}, nil)
	if singleRec.Code != http.StatusOK {
		t.Fatalf("single-layer api-connections got %d, want 200 (%s)", singleRec.Code, singleRec.Body.String())
	}
	singleAPI := decodeJSON[codegraph.APIConnectionMap](t, singleRec.Body.Bytes())
	if singleAPI.Summary.TotalBackendRoutes < 2 {
		t.Fatalf("expected >= 2 backend routes in single-layer api-connections, got %+v", singleAPI.Summary)
	}

	// 2. handleGraphAPIConnections (?federated=true)
	fedAPIRec := callHandlerJSON(t, env.srv.handleGraphAPIConnections, http.MethodGet,
		"/api/workspaces/"+wsBackend.ID+"/graph/api-connections?federated=true",
		map[string]string{"id": wsBackend.ID}, nil)
	if fedAPIRec.Code != http.StatusOK {
		t.Fatalf("federated api-connections got %d, want 200 (%s)", fedAPIRec.Code, fedAPIRec.Body.String())
	}
	fedAPI := decodeJSON[codegraph.APIConnectionMap](t, fedAPIRec.Body.Bytes())
	if fedAPI.Summary.MatchedCount < 1 || fedAPI.Summary.BrokenCallCount < 1 {
		t.Fatalf("expected matched and broken calls in federated api-connections, got %+v", fedAPI.Summary)
	}

	// 3. handleMultiProjectGraph with empty workspaceIds (all registered workspaces)
	mpAllRec := callHandlerJSON(t, env.srv.handleMultiProjectGraph, http.MethodPost,
		"/api/graph/multi-project", nil, map[string]any{})
	if mpAllRec.Code != http.StatusOK {
		t.Fatalf("handleMultiProjectGraph(all) got %d, want 200 (%s)", mpAllRec.Code, mpAllRec.Body.String())
	}
	mpAll := decodeJSON[codegraph.FederatedGraphSummary](t, mpAllRec.Body.Bytes())
	if mpAll.LayerCount < 2 || mpAll.Unified == nil || mpAll.Unified.Analytics == nil || mpAll.APIConnections == nil {
		t.Fatalf("expected rich multi-project FederatedGraphSummary, got layers=%d unified=%v api=%v",
			mpAll.LayerCount, mpAll.Unified != nil, mpAll.APIConnections != nil)
	}

	// 4. handleMultiProjectGraph with explicit workspaceIds
	mpSelRec := callHandlerJSON(t, env.srv.handleMultiProjectGraph, http.MethodPost,
		"/api/graph/multi-project", nil, map[string]any{
			"workspaceIds": []string{wsBackend.ID, wsFrontend.ID},
		})
	if mpSelRec.Code != http.StatusOK {
		t.Fatalf("handleMultiProjectGraph(selected) got %d, want 200 (%s)", mpSelRec.Code, mpSelRec.Body.String())
	}

	// Unknown workspaceId returns 404
	mpUnknown := callHandlerJSON(t, env.srv.handleMultiProjectGraph, http.MethodPost,
		"/api/graph/multi-project", nil, map[string]any{
			"workspaceIds": []string{"ws-does-not-exist"},
		})
	if mpUnknown.Code != http.StatusNotFound {
		t.Fatalf("unknown workspaceId in multi-project graph got %d, want 404", mpUnknown.Code)
	}

	// 5. handleMultiProjectImpact
	impRec := callHandlerJSON(t, env.srv.handleMultiProjectImpact, http.MethodPost,
		"/api/graph/multi-project/impact", nil, map[string]any{
			"workspaceIds": []string{wsBackend.ID, wsFrontend.ID},
			"target":       "GET /api/v1/orders",
			"maxDepth":     4,
		})
	if impRec.Code != http.StatusOK {
		t.Fatalf("handleMultiProjectImpact got %d, want 200 (%s)", impRec.Code, impRec.Body.String())
	}
	impReport := decodeJSON[codegraph.ImpactReport](t, impRec.Body.Bytes())
	if len(impReport.ResolvedSeeds) == 0 {
		t.Fatalf("expected resolved seed for GET /api/v1/orders, got %+v", impReport)
	}

	// Missing target returns 400
	impMissing := callHandlerJSON(t, env.srv.handleMultiProjectImpact, http.MethodPost,
		"/api/graph/multi-project/impact", nil, map[string]any{
			"workspaceId": wsBackend.ID,
		})
	if impMissing.Code != http.StatusBadRequest {
		t.Fatalf("missing target in multi-project impact got %d, want 400", impMissing.Code)
	}

	// 6. handleGraphBrief with layer + maxTokens + write=true
	briefRec := callHandlerJSON(t, env.srv.handleGraphBrief, http.MethodPost,
		"/api/workspaces/"+wsBackend.ID+"/graph/brief?layer=backend&maxTokens=500&write=true",
		map[string]string{"id": wsBackend.ID}, nil)
	if briefRec.Code != http.StatusOK {
		t.Fatalf("handleGraphBrief got %d, want 200 (%s)", briefRec.Code, briefRec.Body.String())
	}
	brief := decodeJSON[codegraph.AgentBriefReport](t, briefRec.Body.Bytes())
	if brief.WrittenPath == "" || strings.TrimSpace(brief.BriefMarkdown) == "" {
		t.Fatalf("expected written brief with markdown, got %+v", brief)
	}
	if _, err := os.Stat(brief.WrittenPath); err != nil {
		t.Fatalf("expected brief file on disk at %s: %v", brief.WrittenPath, err)
	}
}

func TestWave2TaskHandlersModeJobIDFallbackAndForgeFields(t *testing.T) {
	env := newIntegrationEnv(t, "TASKWAVE2")
	env.srv.deps.Registry.Register(&stubServerProvider{})

	repoDir := t.TempDir()
	ws, err := env.store.AddWorkspace("TaskWS", repoDir, "Core", "stub-subagent")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. Create task with forgeIssueUrl, forgeProvider, branch
	createRec := callHandlerJSON(t, env.srv.handleCreateTask, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/tasks",
		map[string]string{"id": ws.ID},
		map[string]any{
			"title":         "Implement OAuth Refresh",
			"description":   "Support token rotation",
			"priority":      "high",
			"forgeIssueUrl": "https://gitlab.example.com/team/app/-/issues/42",
			"forgeProvider": "gitlab",
			"branch":        "feat/oauth-refresh",
		},
	)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("handleCreateTask got %d, want 201 (%s)", createRec.Code, createRec.Body.String())
	}
	created := decodeJSON[tasks.Task](t, createRec.Body.Bytes())
	if created.ForgeIssueURL != "https://gitlab.example.com/team/app/-/issues/42" ||
		created.ForgeProvider != "gitlab" ||
		created.Branch != "feat/oauth-refresh" {
		t.Fatalf("expected forge/branch fields persisted on create, got %+v", created)
	}

	// 2. Update task forge/branch fields
	updRec := callHandlerJSON(t, env.srv.handleUpdateTask, http.MethodPut,
		"/api/workspaces/"+ws.ID+"/tasks/"+created.ID,
		map[string]string{"id": ws.ID, "taskId": created.ID},
		map[string]any{
			"forgeIssueUrl": "https://github.com/org/repo/issues/99",
			"forgeProvider": "github",
			"branch":        "feat/oauth-refresh-v2",
		},
	)
	if updRec.Code != http.StatusOK {
		t.Fatalf("handleUpdateTask got %d, want 200 (%s)", updRec.Code, updRec.Body.String())
	}
	updated := decodeJSON[tasks.Task](t, updRec.Body.Bytes())
	if updated.ForgeIssueURL != "https://github.com/org/repo/issues/99" ||
		updated.ForgeProvider != "github" ||
		updated.Branch != "feat/oauth-refresh-v2" {
		t.Fatalf("expected forge/branch fields updated, got %+v", updated)
	}

	// 3. Launch task with mode="pipeline" on workspace with 0 layers -> fallbackMode="agent", Mode="task", JobID persisted!
	launchRec := callHandlerJSON(t, env.srv.handleLaunchTask, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/tasks/"+created.ID+"/launch",
		map[string]string{"id": ws.ID, "taskId": created.ID},
		map[string]any{"mode": "pipeline"},
	)
	if launchRec.Code != http.StatusAccepted {
		t.Fatalf("handleLaunchTask got %d, want 202 (%s)", launchRec.Code, launchRec.Body.String())
	}
	launchResp := decodeJSON[struct {
		Task         tasks.Task `json:"task"`
		Job          runner.Job `json:"job"`
		FallbackMode string     `json:"fallbackMode"`
		Notice       string     `json:"notice"`
	}](t, launchRec.Body.Bytes())
	if launchResp.Job.ID != "" {
		jobID := launchResp.Job.ID
		t.Cleanup(func() {
			env.wsRunner.CancelJob(ws.ID, jobID)
			waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, _, err := env.wsRunner.WaitJob(waitCtx, jobID); err != nil {
				t.Errorf("wait for launched task job %s cleanup: %v", jobID, err)
			}
		})
	}

	if launchResp.Job.Mode != "task" {
		t.Fatalf("expected job.Mode == \"task\", got %q", launchResp.Job.Mode)
	}
	if launchResp.Job.ID == "" || launchResp.Task.JobID != launchResp.Job.ID {
		t.Fatalf("expected task.JobID (%q) to equal job.ID (%q)", launchResp.Task.JobID, launchResp.Job.ID)
	}
	if launchResp.FallbackMode != "agent" || strings.TrimSpace(launchResp.Notice) == "" {
		t.Fatalf("expected fallbackMode=agent and notice when launching pipeline on 0-layer workspace, got %+v", launchResp)
	}

	// Verify JobID was actually persisted in TaskStore
	storedTask, ok := env.srv.deps.Tasks.Get(ws.ID, created.ID)
	if !ok || storedTask.JobID != launchResp.Job.ID || storedTask.Status != tasks.StatusInProgress {
		t.Fatalf("expected persisted task with JobID=%q and in_progress, got ok=%v task=%+v", launchResp.Job.ID, ok, storedTask)
	}
}

func TestWave2MCPProbeAndCallLayerIDSupport(t *testing.T) {
	env := newIntegrationEnv(t, "MCPLAYER")

	rootDir := t.TempDir()
	layerDir := filepath.Join(rootDir, "api-service")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}
	// Put an MCP config exclusively in the layer directory's .agent/mcp.json (not in rootDir).
	writeTestFile(t, layerDir, ".agent/mcp.json", `{
  "mcpServers": {
    "layer-demo": {
      "command": "nonexistent-mcp-binary-wave2-test",
      "args": []
    }
  }
}`)

	ws, err := env.store.AddWorkspace("MCPLayerWS", rootDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: "api-service"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// 1. Probe with layerId in body discovers layer's .agent/mcp.json
	probeRec := callHandlerJSON(t, env.srv.handleProbeMCPServers, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/mcp/probe",
		map[string]string{"id": ws.ID},
		map[string]any{"layerId": "backend", "confirm": true},
	)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("handleProbeMCPServers(layerId=backend) got %d, want 200 (%s)", probeRec.Code, probeRec.Body.String())
	}
	probeResp := decodeJSON[struct {
		Results []mcp.ProbeResult `json:"results"`
	}](t, probeRec.Body.Bytes())
	foundLayerDemo := false
	for _, r := range probeResp.Results {
		if r.ID == "layer-demo" || r.Name == "layer-demo" {
			foundLayerDemo = true
		}
	}
	if !foundLayerDemo {
		t.Fatalf("expected layer-demo MCP server discovered via layerId=backend, got %+v", probeResp.Results)
	}

	// 2. Probe with unknown layerId returns 404
	probe404 := callHandlerJSON(t, env.srv.handleProbeMCPServers, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/mcp/probe?layerId=missing",
		map[string]string{"id": ws.ID}, nil)
	if probe404.Code != http.StatusNotFound {
		t.Fatalf("handleProbeMCPServers(unknown layer) got %d, want 404", probe404.Code)
	}

	// 3. Call MCP tool with layerId in body
	callRec := callHandlerJSON(t, env.srv.handleCallMCPTool, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/mcp/call",
		map[string]string{"id": ws.ID},
		map[string]any{
			"tool":    "zenit_env_check",
			"layerId": "backend",
			"args":    map[string]any{},
		},
	)
	if callRec.Code != http.StatusOK {
		t.Fatalf("handleCallMCPTool(layerId=backend) got %d, want 200 (%s)", callRec.Code, callRec.Body.String())
	}

	// 4. Call MCP tool with unknown layerId returns 404
	call404 := callHandlerJSON(t, env.srv.handleCallMCPTool, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/mcp/call",
		map[string]string{"id": ws.ID},
		map[string]any{
			"tool":    "zenit_env_check",
			"layerId": "unknown-layer",
		},
	)
	if call404.Code != http.StatusNotFound {
		t.Fatalf("handleCallMCPTool(unknown layer) got %d, want 404", call404.Code)
	}
}
