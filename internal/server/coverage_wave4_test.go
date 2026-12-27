package server

import (
	"bufio"
	"bytes"
	"context"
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

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

func wave4WriteFile(t *testing.T, dir, relPath, content string) string {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
	return full
}

func wave4ClosedLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func wave4RawJSONHandler(
	t *testing.T,
	handler http.HandlerFunc,
	method string,
	target string,
	pathVals map[string]string,
	rawBody string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(rawBody))
	req.RemoteAddr = "127.0.0.1:42424"
	if rawBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pathVals {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func wave4AssertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int, label string) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("%s: status = %d, want %d; body=%s", label, rec.Code, want, rec.Body.String())
	}
}

func wave4AddWorkspace(t *testing.T, env *integrationEnv, name, dir string) config.Workspace {
	t.Helper()
	ws, err := env.store.AddWorkspace(name, dir, "wave4", "")
	if err != nil {
		t.Fatalf("AddWorkspace(%s): %v", name, err)
	}
	registerRunnerCleanup(t, env, ws.ID)
	return ws
}

func wave4AddMultiLayerWorkspace(t *testing.T, env *integrationEnv, name string, layerDirs map[string]string) config.Workspace {
	t.Helper()
	layers := make([]config.LayerConfig, 0, len(layerDirs))
	for id, dir := range layerDirs {
		layers = append(layers, config.LayerConfig{
			ID:       id,
			Name:     strings.ToUpper(id),
			Role:     id,
			Path:     dir,
			Provider: "mock-wave4",
			Model:    "mock-model",
			Effort:   "low",
		})
	}
	ws, err := env.store.AddSolutionWorkspace(name, "wave4", "mock-wave4", layers)
	if err != nil {
		t.Fatalf("AddSolutionWorkspace(%s): %v", name, err)
	}
	registerRunnerCleanup(t, env, ws.ID)
	return ws
}

type wave4NoFlushWriter struct {
	header http.Header
	code   int
	buf    bytes.Buffer
}

func (w *wave4NoFlushWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *wave4NoFlushWriter) WriteHeader(code int) {
	w.code = code
}

func (w *wave4NoFlushWriter) Write(p []byte) (int, error) {
	return w.buf.Write(p)
}

func TestWave4AuthWSOriginMiddlewareAndCoreHandlers(t *testing.T) {
	// Direct checkWebSocketOrigin checks.
	if checkWebSocketOrigin(nil) {
		t.Fatal("expected checkWebSocketOrigin(nil) = false")
	}
	rNoOrigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/api/events/ws", nil)
	if !checkWebSocketOrigin(rNoOrigin) {
		t.Fatal("expected empty Origin to be allowed for non-browser WS client")
	}
	rCross := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/api/events/ws", nil)
	rCross.Header.Set("Sec-Fetch-Site", "cross-site")
	if checkWebSocketOrigin(rCross) {
		t.Fatal("expected cross-site WS request to be blocked")
	}
	rBadOrigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/api/events/ws", nil)
	rBadOrigin.Header.Set("Origin", "https://evil.example")
	if checkWebSocketOrigin(rBadOrigin) {
		t.Fatal("expected evil Origin to be blocked")
	}
	rLoopback := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4444/api/events/ws", nil)
	rLoopback.Host = "127.0.0.1:4444"
	rLoopback.Header.Set("Origin", "http://127.0.0.1:4444")
	if !checkWebSocketOrigin(rLoopback) {
		t.Fatal("expected matching loopback Origin to be allowed")
	}

	env := newIntegrationEnv(t, "WAVE4TOK")
	mockProv := &triageMockProvider{id: "mock-wave4", output: "ok"}
	env.srv.deps.Registry.Register(mockProv)

	// Nil-server fallbacks for origin checkers.
	var nilSrv *Server
	if nilSrv.isAllowedOrigin(rLoopback, "http://127.0.0.1:4444") != true {
		t.Fatal("expected nil Server isAllowedOrigin to fall back safely")
	}
	if !nilSrv.checkWebSocketOrigin(rNoOrigin) {
		t.Fatal("expected nil Server checkWebSocketOrigin to allow empty Origin")
	}

	// trackedResponseWriter methods.
	nf := &wave4NoFlushWriter{}
	tw := &trackedResponseWriter{ResponseWriter: nf}
	if tw.Unwrap() != nf {
		t.Fatal("trackedResponseWriter.Unwrap mismatch")
	}
	if _, _, err := tw.Hijack(); err == nil {
		t.Fatal("expected Hijack error on non-hijacker ResponseWriter")
	}
	tw.Flush()
	if _, err := tw.Write([]byte("hi")); err != nil || !tw.wroteHeader {
		t.Fatalf("trackedResponseWriter.Write failed: wroteHeader=%v err=%v", tw.wroteHeader, err)
	}
	recFlush := httptest.NewRecorder()
	twFlush := &trackedResponseWriter{ResponseWriter: recFlush}
	twFlush.Flush()
	if !twFlush.wroteHeader || !recFlush.Flushed {
		t.Fatal("expected Flush to delegate and mark wroteHeader")
	}

	// Server.Handler() middleware branches: HSTS, OPTIONS rejected, CSRF cross-site,
	// disallowed Origin on POST, body too large (413), and panic recovery (500).
	h := env.srv.Handler()
	env.srv.mux.HandleFunc("GET /api/wave4/panic", func(w http.ResponseWriter, r *http.Request) {
		panic("boom-wave4")
	})

	reqHSTS := httptest.NewRequest(http.MethodGet, "http://ops.example.com/api/health", nil)
	reqHSTS.RemoteAddr = "127.0.0.1:51234"
	reqHSTS.Header.Set("X-Forwarded-Proto", "https")
	recHSTS := httptest.NewRecorder()
	h.ServeHTTP(recHSTS, reqHSTS)
	wave4AssertStatus(t, recHSTS, http.StatusOK, "health HSTS")
	if recHSTS.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header on trusted reverse proxy https request")
	}

	reqOptBad := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:3333/api/workspaces", nil)
	reqOptBad.RemoteAddr = "127.0.0.1:51234"
	reqOptBad.Header.Set("Origin", "https://evil.example")
	recOptBad := httptest.NewRecorder()
	h.ServeHTTP(recOptBad, reqOptBad)
	wave4AssertStatus(t, recOptBad, http.StatusForbidden, "bad OPTIONS origin")

	reqCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", strings.NewReader(`{}`))
	reqCSRF.RemoteAddr = "127.0.0.1:51234"
	reqCSRF.Header.Set("Sec-Fetch-Site", "cross-site")
	recCSRF := httptest.NewRecorder()
	h.ServeHTTP(recCSRF, reqCSRF)
	wave4AssertStatus(t, recCSRF, http.StatusForbidden, "CSRF cross-site")

	reqOriginPost := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", strings.NewReader(`{}`))
	reqOriginPost.RemoteAddr = "127.0.0.1:51234"
	reqOriginPost.Header.Set("Origin", "https://evil.example")
	recOriginPost := httptest.NewRecorder()
	h.ServeHTTP(recOriginPost, reqOriginPost)
	wave4AssertStatus(t, recOriginPost, http.StatusForbidden, "disallowed POST origin")

	reqTooBig := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", strings.NewReader(`{}`))
	reqTooBig.RemoteAddr = "127.0.0.1:51234"
	reqTooBig.ContentLength = maxAPIBodyBytes + 1
	recTooBig := httptest.NewRecorder()
	h.ServeHTTP(recTooBig, reqTooBig)
	wave4AssertStatus(t, recTooBig, http.StatusRequestEntityTooLarge, "body too large")

	reqPanic := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/wave4/panic", nil)
	reqPanic.RemoteAddr = "127.0.0.1:51234"
	recPanic := httptest.NewRecorder()
	h.ServeHTTP(recPanic, reqPanic)
	wave4AssertStatus(t, recPanic, http.StatusInternalServerError, "panic recovery")

	// handleAuthStatus: local and remote branches (including rate limit).
	reqAuthLocal := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/auth/status", nil)
	reqAuthLocal.RemoteAddr = "127.0.0.1:50000"
	recAuthLocal := httptest.NewRecorder()
	env.srv.handleAuthStatus(recAuthLocal, reqAuthLocal)
	wave4AssertStatus(t, recAuthLocal, http.StatusOK, "auth status local")

	reqAuthRemoteOK := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
	reqAuthRemoteOK.RemoteAddr = "203.0.113.10:50000"
	reqAuthRemoteOK.Header.Set("X-Zenit-Token", "WAVE4TOK")
	recAuthRemoteOK := httptest.NewRecorder()
	env.srv.handleAuthStatus(recAuthRemoteOK, reqAuthRemoteOK)
	wave4AssertStatus(t, recAuthRemoteOK, http.StatusOK, "auth status remote valid")
	stOK := decodeJSON[map[string]any](t, recAuthRemoteOK.Body.Bytes())
	if stOK["authenticated"] != true || stOK["tokenRequired"] != true {
		t.Fatalf("unexpected remote auth status: %+v", stOK)
	}

	gotLimited := false
	for i := 0; i < 8; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
		req.RemoteAddr = "203.0.113.11:50000"
		req.Header.Set("X-Zenit-Token", "WRONGTOK")
		rec := httptest.NewRecorder()
		env.srv.handleAuthStatus(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			gotLimited = true
			break
		}
	}
	if !gotLimited {
		t.Fatal("expected handleAuthStatus to rate limit repeated remote failures")
	}

	// handleAuthVerify: local, remote valid, remote invalid, rate limited.
	recVerLocal := callHandlerJSON(t, env.srv.handleAuthVerify, http.MethodPost, "/api/auth/verify", nil, map[string]any{})
	wave4AssertStatus(t, recVerLocal, http.StatusOK, "auth verify local")

	reqVerRemoteOK := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"WAVE4TOK"}`))
	reqVerRemoteOK.RemoteAddr = "203.0.113.12:50000"
	recVerRemoteOK := httptest.NewRecorder()
	env.srv.handleAuthVerify(recVerRemoteOK, reqVerRemoteOK)
	wave4AssertStatus(t, recVerRemoteOK, http.StatusOK, "auth verify remote valid")

	reqVerRemoteBad := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"NOPE"}`))
	reqVerRemoteBad.RemoteAddr = "203.0.113.13:50000"
	recVerRemoteBad := httptest.NewRecorder()
	env.srv.handleAuthVerify(recVerRemoteBad, reqVerRemoteBad)
	wave4AssertStatus(t, recVerRemoteBad, http.StatusUnauthorized, "auth verify remote invalid")

	// Rate-limited IP from handleAuthStatus stays blocked on handleAuthVerify.
	reqVerLim := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"NOPE"}`))
	reqVerLim.RemoteAddr = "203.0.113.11:50000"
	recVerLim := httptest.NewRecorder()
	env.srv.handleAuthVerify(recVerLim, reqVerLim)
	wave4AssertStatus(t, recVerLim, http.StatusTooManyRequests, "auth verify rate limited")

	// Stream ticket, system info (local vs remote), providers, telemetry, budgets.
	recTicket := callHandlerJSON(t, env.srv.handleIssueStreamTicket, http.MethodPost, "/api/auth/stream-ticket", nil, nil)
	wave4AssertStatus(t, recTicket, http.StatusOK, "issue stream ticket")
	ticketPayload := decodeJSON[map[string]any](t, recTicket.Body.Bytes())
	if ticketPayload["ticket"] == "" {
		t.Fatalf("expected non-empty ticket, got %+v", ticketPayload)
	}

	reqSysLocal := httptest.NewRequest(http.MethodGet, "/api/system/info", nil)
	reqSysLocal.RemoteAddr = "127.0.0.1:40000"
	recSysLocal := httptest.NewRecorder()
	env.srv.handleSystemInfo(recSysLocal, reqSysLocal)
	wave4AssertStatus(t, recSysLocal, http.StatusOK, "system info local")
	if !strings.Contains(recSysLocal.Body.String(), "WAVE4TOK") {
		t.Fatal("expected local system info to expose lanAccessToken")
	}

	reqSysRemote := httptest.NewRequest(http.MethodGet, "/api/system/info", nil)
	reqSysRemote.RemoteAddr = "203.0.113.20:40000"
	recSysRemote := httptest.NewRecorder()
	env.srv.handleSystemInfo(recSysRemote, reqSysRemote)
	wave4AssertStatus(t, recSysRemote, http.StatusOK, "system info remote")
	if strings.Contains(recSysRemote.Body.String(), "WAVE4TOK") {
		t.Fatal("remote system info must not expose lanAccessToken")
	}

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListProviders, http.MethodGet, "/api/providers", nil, nil), http.StatusOK, "list providers")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSetDefaultProvider, http.MethodPut, "/api/providers/default", nil, `{bad`), http.StatusBadRequest, "default provider bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetDefaultProvider, http.MethodPut, "/api/providers/default", nil, map[string]any{"provider": ""}), http.StatusBadRequest, "default provider empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetDefaultProvider, http.MethodPut, "/api/providers/default", nil, map[string]any{"provider": "does-not-exist"}), http.StatusBadRequest, "default provider unknown")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetDefaultProvider, http.MethodPut, "/api/providers/default", nil, map[string]any{"provider": "mock-wave4"}), http.StatusOK, "default provider valid")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSetCustomProvider, http.MethodPut, "/api/providers/custom", nil, `{bad`), http.StatusBadRequest, "custom provider bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetCustomProvider, http.MethodPut, "/api/providers/custom", nil, map[string]any{"name": "MyCLI", "binary": "nonexistent-cli-wave4"}), http.StatusOK, "custom provider valid")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTelemetrySummary, http.MethodGet, "/api/telemetry/summary", nil, nil), http.StatusOK, "telemetry summary")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSystemMetrics, http.MethodGet, "/api/telemetry/metrics", nil, nil), http.StatusOK, "system metrics")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateBudget, http.MethodPut, "/api/telemetry/budgets/mock-wave4", map[string]string{"provider": "mock-wave4"}, `{bad`), http.StatusBadRequest, "budget bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateBudget, http.MethodPut, "/api/telemetry/budgets/mock-wave4", map[string]string{"provider": "mock-wave4"}, map[string]any{"dailyTokens": 10000}), http.StatusOK, "budget valid")
}

func TestWave4EventsWSAndSSEReplayAndFilters(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4EVT")
	wsID := "ws-evt-wave4"

	// parseEventFilter covers agentName fallback and type lists.
	reqFilter := httptest.NewRequest(http.MethodGet, "/api/events/stream?workspaceId=w1&runId=r1&layerId=l1&agentName=qa&types=task,chat&excludeTypes=stdout", nil)
	f := parseEventFilter(reqFilter)
	if f.WorkspaceID != "w1" || f.RunID != "r1" || f.LayerID != "l1" || f.AgentName != "qa" || len(f.Types) != 2 || len(f.ExcludeTypes) != 1 {
		t.Fatalf("unexpected parsed filter: %+v", f)
	}

	// Non-Flusher writer returns 500.
	nf := &wave4NoFlushWriter{}
	env.srv.handleEventsSSE(nf, reqFilter)
	if nf.code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for non-flusher SSE writer, got %d", nf.code)
	}

	// Publish historical events for replay.
	ev1 := env.srv.deps.Bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    "zenit-ops",
		AgentName:   "agent-a",
		Type:        bus.EventTask,
		Message:     "first-task",
	})
	_ = env.srv.deps.Bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    "zenit-ops",
		AgentName:   "agent-a",
		Type:        bus.EventStdout,
		Message:     "noise-stdout",
	})
	env.srv.deps.Bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    "zenit-ops",
		AgentName:   "agent-a",
		Type:        bus.EventTask,
		Message:     "second-task",
	})

	// SSE replay with lastEventId + filter + live event.
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(
		sseCtx,
		http.MethodGet,
		env.ts.URL+"/api/events/stream?workspaceId="+wsID+"&sinceId="+ev1.ID+"&types=task&tail=10",
		nil,
	)
	if err != nil {
		t.Fatalf("new SSE req: %v", err)
	}
	sseResp, err := env.client.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", sseResp.StatusCode)
	}
	reader := bufio.NewReader(sseResp.Body)
	var sawSecond, sawLive bool
	ssePubDone := make(chan struct{})
	go func() {
		defer close(ssePubDone)
		time.Sleep(80 * time.Millisecond)
		env.srv.deps.Bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "zenit-ops",
			AgentName:   "agent-a",
			Type:        bus.EventTask,
			Message:     "live-sse-task",
		})
	}()
	for !(sawSecond && sawLive) {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "second-task") {
			sawSecond = true
		}
		if strings.Contains(line, "live-sse-task") {
			sawLive = true
		}
	}
	sseCancel()
	<-ssePubDone
	if !sawSecond || !sawLive {
		t.Fatalf("SSE expected second-task=%v and live-sse-task=%v", sawSecond, sawLive)
	}

	// WebSocket replay + filter + live event.
	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=" + wsID + "&tail=2&types=task"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	wsPubDone := make(chan struct{})
	go func() {
		defer close(wsPubDone)
		time.Sleep(80 * time.Millisecond)
		env.srv.deps.Bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "zenit-ops",
			AgentName:   "agent-a",
			Type:        bus.EventStdout,
			Message:     "filtered-out-ws",
		})
		env.srv.deps.Bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "zenit-ops",
			AgentName:   "agent-a",
			Type:        bus.EventTask,
			Message:     "live-ws-task",
		})
	}()

	var gotWSLive bool
	for i := 0; i < 6; i++ {
		var ev bus.Event
		if err := conn.ReadJSON(&ev); err != nil {
			break
		}
		if ev.Message == "live-ws-task" {
			gotWSLive = true
			break
		}
		if ev.Message == "filtered-out-ws" {
			t.Fatal("WS filter failed to exclude stdout event")
		}
	}
	<-wsPubDone
	if !gotWSLive {
		t.Fatal("expected live-ws-task over WebSocket")
	}

	// Cross-site WS upgrade rejected.
	hdr := http.Header{"Sec-Fetch-Site": []string{"cross-site"}}
	c, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if resp != nil {
		defer resp.Body.Close()
	}
	if err == nil {
		_ = c.Close()
		t.Fatal("expected cross-site WS dial to fail")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("expected 403 for cross-site WS (err=%v), got resp=%v status=%d", err, resp != nil, status)
	}
}

func TestWave4SSHGroupsKeysAndAgentExec(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	env := newIntegrationEnv(t, "WAVE4SSH")
	closedPort := wave4ClosedLoopbackPort(t)
	wsDir := t.TempDir()
	ws := wave4AddMultiLayerWorkspace(t, env, "SSHWS", map[string]string{
		"frontend": wsDir,
		"infra":    wsDir,
	})

	if !containsString([]string{"a", "b"}, "b") || containsString([]string{"a"}, "z") {
		t.Fatal("containsString helper mismatch")
	}

	// Nil SSH store guard on ResetSSHHostKey.
	origSSH := env.srv.deps.SSH
	env.srv.deps.SSH = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResetSSHHostKey, http.MethodPost, "/api/ssh/hosts/h1/reset-key", map[string]string{"hostId": "h1"}, nil), http.StatusServiceUnavailable, "reset host key nil ssh")
	env.srv.deps.SSH = origSSH

	// Host CRUD + validation + refused loopback Test/Exec.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListSSHHosts, http.MethodGet, "/api/ssh/hosts", nil, nil), http.StatusOK, "list ssh hosts")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAddSSHHost, http.MethodPost, "/api/ssh/hosts", nil, `{bad`), http.StatusBadRequest, "add host bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAddSSHHost, http.MethodPost, "/api/ssh/hosts", nil, map[string]any{"name": ""}), http.StatusBadRequest, "add host empty")

	recHost := callHandlerJSON(t, env.srv.handleAddSSHHost, http.MethodPost, "/api/ssh/hosts", nil, map[string]any{
		"name": "LocalRefused",
		"host": "127.0.0.1",
		"port": closedPort,
		"user": "tester",
	})
	wave4AssertStatus(t, recHost, http.StatusCreated, "add ssh host")
	host := decodeJSON[sshclient.Host](t, recHost.Body.Bytes())
	hVals := map[string]string{"hostId": host.ID}

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateSSHHost, http.MethodPut, "/api/ssh/hosts/"+host.ID, hVals, `{bad`), http.StatusBadRequest, "update host bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateSSHHost, http.MethodPut, "/api/ssh/hosts/missing", map[string]string{"hostId": "missing"}, map[string]any{"name": "X"}), http.StatusNotFound, "update host missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateSSHHost, http.MethodPut, "/api/ssh/hosts/"+host.ID, hVals, map[string]any{"name": "LocalRefused2", "host": "127.0.0.1", "port": closedPort, "user": "tester"}), http.StatusOK, "update host ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestSSHHost, http.MethodPost, "/api/ssh/hosts/missing/test", map[string]string{"hostId": "missing"}, nil), http.StatusNotFound, "test host missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestSSHHost, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/test", hVals, nil), http.StatusOK, "test host refused")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHHost, http.MethodPost, "/api/ssh/hosts/missing/exec", map[string]string{"hostId": "missing"}, map[string]any{"command": "uptime"}), http.StatusNotFound, "exec host missing")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleExecSSHHost, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/exec", hVals, `{bad`), http.StatusBadRequest, "exec host bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHHost, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/exec", hVals, map[string]any{"command": "   "}), http.StatusBadRequest, "exec host empty cmd")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHHost, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/exec", hVals, map[string]any{"command": "uptime"}), http.StatusOK, "exec host refused")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResetSSHHostKey, http.MethodPost, "/api/ssh/hosts/x/reset-key", map[string]string{"hostId": "  "}, nil), http.StatusBadRequest, "reset host key empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResetSSHHostKey, http.MethodPost, "/api/ssh/hosts/missing/reset-key", map[string]string{"hostId": "missing"}, nil), http.StatusNotFound, "reset host key missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResetSSHHostKey, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/reset-key", hVals, nil), http.StatusOK, "reset host key ok")

	// SSH Key Vault lifecycle.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListSSHKeys, http.MethodGet, "/api/ssh/keys", nil, nil), http.StatusOK, "list ssh keys")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDiscoverSSHKeys, http.MethodGet, "/api/ssh/keys/discover", nil, nil), http.StatusOK, "discover ssh keys")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleGenerateSSHKey, http.MethodPost, "/api/ssh/keys/generate", nil, `{bad`), http.StatusBadRequest, "gen key bad json")
	recKey := callHandlerJSON(t, env.srv.handleGenerateSSHKey, http.MethodPost, "/api/ssh/keys/generate", nil, map[string]any{
		"name":           "wave4-key",
		"comment":        "wave4@test",
		"passphrase":     "SecretPass!123",
		"savePassphrase": true,
	})
	wave4AssertStatus(t, recKey, http.StatusCreated, "generate ssh key")
	genKey := decodeJSON[sshclient.SSHKey](t, recKey.Body.Bytes())
	kVals := map[string]string{"keyId": genKey.ID}

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleImportSSHKey, http.MethodPost, "/api/ssh/keys/import", nil, `{bad`), http.StatusBadRequest, "import key bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleImportSSHKey, http.MethodPost, "/api/ssh/keys/import", nil, map[string]any{"name": "bad", "privateKey": "not-a-key"}), http.StatusBadRequest, "import key invalid")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAssignSSHKeyToHosts, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/assign", kVals, `{bad`), http.StatusBadRequest, "assign key bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAssignSSHKeyToHosts, http.MethodPost, "/api/ssh/keys/missing/assign", map[string]string{"keyId": "missing"}, map[string]any{"hostIds": []string{host.ID}}), http.StatusNotFound, "assign key missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAssignSSHKeyToHosts, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/assign", kVals, map[string]any{"hostIds": []string{host.ID}}), http.StatusOK, "assign key ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUnlockSSHKey, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/unlock", kVals, `{bad`), http.StatusBadRequest, "unlock key bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockSSHKey, http.MethodPost, "/api/ssh/keys/missing/unlock", map[string]string{"keyId": "missing"}, map[string]any{"passphrase": "x"}), http.StatusNotFound, "unlock key missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockSSHKey, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/unlock", kVals, map[string]any{"passphrase": "wrong"}), http.StatusBadRequest, "unlock key wrong pass")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockSSHKey, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/unlock", kVals, map[string]any{"passphrase": "SecretPass!123", "remember": true}), http.StatusOK, "unlock key ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLockSSHKey, http.MethodPost, "/api/ssh/keys/"+genKey.ID+"/lock", kVals, map[string]any{"forgetPassphrase": false}), http.StatusOK, "lock key ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHKeyPassphrase, http.MethodDelete, "/api/ssh/keys/missing/passphrase", map[string]string{"keyId": "missing"}, nil), http.StatusNotFound, "delete key pass missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHKeyPassphrase, http.MethodDelete, "/api/ssh/keys/"+genKey.ID+"/passphrase", kVals, nil), http.StatusOK, "delete key pass ok")

	// Groups CRUD + Exec + policy checks.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListSSHGroups, http.MethodGet, "/api/ssh/groups", nil, nil), http.StatusOK, "list groups")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateSSHGroup, http.MethodPost, "/api/ssh/groups", nil, `{bad`), http.StatusBadRequest, "create group bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateSSHGroup, http.MethodPost, "/api/ssh/groups", nil, map[string]any{"name": ""}), http.StatusBadRequest, "create group empty name")
	recGrp := callHandlerJSON(t, env.srv.handleCreateSSHGroup, http.MethodPost, "/api/ssh/groups", nil, map[string]any{
		"name":         "OpsRO",
		"accessMode":   sshclient.AccessReadOnly,
		"defaultKeyId": genKey.ID,
		"hostIds":      []string{host.ID},
	})
	wave4AssertStatus(t, recGrp, http.StatusCreated, "create ssh group")
	grp := decodeJSON[sshclient.SSHGroup](t, recGrp.Body.Bytes())
	gVals := map[string]string{"groupId": grp.ID}

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateSSHGroup, http.MethodPut, "/api/ssh/groups/missing", map[string]string{"groupId": "missing"}, map[string]any{"name": "X"}), http.StatusNotFound, "update group missing")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateSSHGroup, http.MethodPut, "/api/ssh/groups/"+grp.ID, gVals, `{bad`), http.StatusBadRequest, "update group bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateSSHGroup, http.MethodPut, "/api/ssh/groups/"+grp.ID, gVals, map[string]any{
		"name":       "OpsRO-Updated",
		"accessMode": sshclient.AccessReadOnly,
		"hostIds":    []string{host.ID},
	}), http.StatusOK, "update group ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/missing/exec", map[string]string{"groupId": "missing"}, map[string]any{"command": "uptime"}), http.StatusNotFound, "exec group missing")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/"+grp.ID+"/exec", gVals, `{bad`), http.StatusBadRequest, "exec group bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/"+grp.ID+"/exec", gVals, map[string]any{"command": ""}), http.StatusBadRequest, "exec group empty cmd")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/"+grp.ID+"/exec", gVals, map[string]any{"command": "rm -rf /tmp/x"}), http.StatusForbidden, "exec group blocked by ro policy")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/"+grp.ID+"/exec", gVals, map[string]any{"command": "uptime", "hostId": "unknown-host"}), http.StatusBadRequest, "exec group unknown host")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExecSSHGroup, http.MethodPost, "/api/ssh/groups/"+grp.ID+"/exec", gVals, map[string]any{"command": "uptime"}), http.StatusOK, "exec group ok with refused host")

	// Set workspace SSH groups & test handleAgentSSHExec guards.
	wsVals := map[string]string{"id": ws.ID}
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSetWorkspaceSSHGroups, http.MethodPut, "/api/workspaces/"+ws.ID+"/ssh-groups", wsVals, `{bad`), http.StatusBadRequest, "set ws ssh groups bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetWorkspaceSSHGroups, http.MethodPut, "/api/workspaces/missing/ssh-groups", map[string]string{"id": "missing"}, map[string]any{"sshGroups": []string{grp.ID}}), http.StatusNotFound, "set ws ssh groups missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetWorkspaceSSHGroups, http.MethodPut, "/api/workspaces/"+ws.ID+"/ssh-groups", wsVals, map[string]any{"sshGroups": []string{grp.ID, "ghost-group"}}), http.StatusOK, "set ws ssh groups ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/missing/ssh-exec", map[string]string{"id": "missing"}, map[string]any{"groupId": grp.ID, "command": "uptime"}), http.StatusNotFound, "agent exec missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, `{bad`), http.StatusBadRequest, "agent exec bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": "", "command": ""}), http.StatusBadRequest, "agent exec missing fields")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/layers/nope/ssh-exec", map[string]string{"id": ws.ID, "layerId": "nope"}, map[string]any{"groupId": grp.ID, "command": "uptime"}), http.StatusNotFound, "agent exec missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": "denied-grp", "command": "uptime"}), http.StatusForbidden, "agent exec unapproved group")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": grp.ID, "command": "git push --force"}), http.StatusForbidden, "agent exec workspace policy block")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": "ghost-group", "command": "uptime"}), http.StatusNotFound, "agent exec ghost group")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": grp.ID, "command": "rm /tmp/wave4-test"}), http.StatusForbidden, "agent exec group ro block")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/ssh-exec", wsVals, map[string]any{"groupId": grp.ID, "command": "uptime", "hostId": "bad-host"}), http.StatusBadRequest, "agent exec error")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAgentSSHExec, http.MethodPost, "/api/workspaces/"+ws.ID+"/layers/frontend/ssh-exec", map[string]string{"id": ws.ID, "layerId": "frontend"}, map[string]any{"groupId": grp.ID, "command": "uptime"}), http.StatusOK, "agent exec layer fallback ok")

	// Clean up group, key, host (plus not-found checks).
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHGroup, http.MethodDelete, "/api/ssh/groups/"+grp.ID, gVals, nil), http.StatusOK, "delete group ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHGroup, http.MethodDelete, "/api/ssh/groups/missing", map[string]string{"groupId": "missing"}, nil), http.StatusNotFound, "delete group missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHKey, http.MethodDelete, "/api/ssh/keys/"+genKey.ID, kVals, nil), http.StatusOK, "delete key ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHKey, http.MethodDelete, "/api/ssh/keys/missing", map[string]string{"keyId": "missing"}, nil), http.StatusNotFound, "delete key missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHHost, http.MethodDelete, "/api/ssh/hosts/"+host.ID, hVals, nil), http.StatusOK, "delete host ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteSSHHost, http.MethodDelete, "/api/ssh/hosts/missing", map[string]string{"hostId": "missing"}, nil), http.StatusNotFound, "delete host missing")
}

func TestWave4EnvironmentsExtraK8sDBAndBrowserTest(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	defer netguard.ClearSelfListenAddrs()

	env := newIntegrationEnv(t, "WAVE4ENV")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})
	wsDir := t.TempDir()
	ws := wave4AddWorkspace(t, env, "EnvWS", wsDir)
	_, err := env.store.UpdateWorkspace(ws.ID, ws.Name, ws.Group, "mock-wave4")
	if err != nil {
		t.Fatalf("update workspace provider: %v", err)
	}

	// Local health probe target.
	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer healthSrv.Close()

	createdEnv, err := env.srv.deps.Environments.Create(ws.ID, environments.Environment{
		Name:          "Prod App",
		Slug:          "prod-app",
		Kind:          environments.KindProd,
		KubeContext:   "prod-ctx",
		KubeNamespace: "app-ns",
		BaseURL:       healthSrv.URL,
		HealthURL:     healthSrv.URL,
		Credentials: []environments.Credential{
			{ID: "cred-1", Label: "Admin", Role: "admin", Username: "admin@example.com", Password: "SecretCred!1", LoginURL: healthSrv.URL + "/login", Context: "MFA disabled"},
		},
		Database: environments.DatabaseConfig{
			Enabled:  true,
			Engine:   "postgres",
			Host:     "127.0.0.1",
			Port:     wave4ClosedLoopbackPort(t),
			Database: "appdb",
			Username: "appuser",
			ReadOnly: true,
		},
	})
	if err != nil {
		t.Fatalf("create environment: %v", err)
	}
	eVals := map[string]string{"id": ws.ID, "envId": createdEnv.ID}
	missVals := map[string]string{"id": ws.ID, "envId": "missing"}

	// Environment health probe.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentHealth, http.MethodPost, "/api/e/health", missVals, nil), http.StatusNotFound, "env health missing")
	recHealth := callHandlerJSON(t, env.srv.handleEnvironmentHealth, http.MethodPost, "/api/e/health", eVals, nil)
	wave4AssertStatus(t, recHealth, http.StatusOK, "env health ok")
	healthRes := decodeJSON[environments.HealthProbeResult](t, recHealth.Body.Bytes())
	if !healthRes.OK || healthRes.StatusCode != http.StatusOK {
		t.Fatalf("unexpected health probe result: %+v", healthRes)
	}

	// K8s & PodLogs with nil Kubernetes and with fakeDeepK8s.
	origK8s := env.srv.deps.Kubernetes
	env.srv.deps.Kubernetes = nil
	recK8sNil := callHandlerJSON(t, env.srv.handleEnvironmentK8s, http.MethodGet, "/api/e/k8s", eVals, nil)
	wave4AssertStatus(t, recK8sNil, http.StatusOK, "env k8s nil svc")
	if !strings.Contains(recK8sNil.Body.String(), "not configured") {
		t.Fatalf("expected nil k8s error in body: %s", recK8sNil.Body.String())
	}
	recLogNil := callHandlerJSON(t, env.srv.handleEnvironmentK8sPodLogs, http.MethodGet, "/api/e/logs?tail=50", map[string]string{"id": ws.ID, "envId": createdEnv.ID, "podName": "web-1"}, nil)
	wave4AssertStatus(t, recLogNil, http.StatusOK, "env pod logs nil svc")

	env.srv.deps.Kubernetes = &fakeDeepK8s{currentContext: "prod-ctx"}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentK8s, http.MethodGet, "/api/e/k8s", missVals, nil), http.StatusNotFound, "env k8s missing env")
	recK8s := callHandlerJSON(t, env.srv.handleEnvironmentK8s, http.MethodGet, "/api/e/k8s", eVals, nil)
	wave4AssertStatus(t, recK8s, http.StatusOK, "env k8s ok")
	if !strings.Contains(recK8s.Body.String(), "web-1") || !strings.Contains(recK8s.Body.String(), "api-svc") {
		t.Fatalf("expected fakeDeepK8s pods and services in response: %s", recK8s.Body.String())
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentK8sPodLogs, http.MethodGet, "/api/e/logs", eVals, nil), http.StatusBadRequest, "env pod logs missing podName")
	recPodLog := callHandlerJSON(t, env.srv.handleEnvironmentK8sPodLogs, http.MethodGet, "/api/e/logs?tail=9999", map[string]string{"id": ws.ID, "envId": createdEnv.ID, "podName": "web-1"}, nil)
	wave4AssertStatus(t, recPodLog, http.StatusOK, "env pod logs clamped tail")
	logResp := decodeJSON[map[string]any](t, recPodLog.Body.Bytes())
	if logResp["tail"] != float64(2000) || logResp["logs"] != "legacy-logs" {
		t.Fatalf("unexpected pod log response: %+v", logResp)
	}
	env.srv.deps.Kubernetes = origK8s

	// Knowledge category mappings & LTM sync + delete.
	if mapKnowledgeCategoryToMemoryType("incident") != memory.TypeGotcha ||
		mapKnowledgeCategoryToMemoryType("testing") != memory.TypeConvention ||
		mapKnowledgeCategoryToMemoryType("architecture") != memory.TypeADR ||
		mapKnowledgeCategoryToMemoryType("other") != memory.TypeInfra {
		t.Fatal("mapKnowledgeCategoryToMemoryType mismatch")
	}
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAddEnvironmentKnowledge, http.MethodPost, "/api/e/k", eVals, `{bad`), http.StatusBadRequest, "add knowledge bad json")
	recKnow := callHandlerJSON(t, env.srv.handleAddEnvironmentKnowledge, http.MethodPost, "/api/e/k", eVals, map[string]any{
		"category": "incident",
		"title":    "OOM Spike",
		"content":  "Bump memory limit on worker",
		"tags":     []string{"k8s", "oom"},
		"source":   "operator",
	})
	wave4AssertStatus(t, recKnow, http.StatusCreated, "add knowledge ok")
	knowResp := decodeJSON[struct {
		Entry environments.KnowledgeEntry `json:"entry"`
	}](t, recKnow.Body.Bytes())
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteEnvironmentKnowledge, http.MethodDelete, "/api/e/k/x", map[string]string{"id": ws.ID, "envId": createdEnv.ID, "entryId": "missing"}, nil), http.StatusNotFound, "delete knowledge missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteEnvironmentKnowledge, http.MethodDelete, "/api/e/k/"+knowResp.Entry.ID, map[string]string{"id": ws.ID, "envId": createdEnv.ID, "entryId": knowResp.Entry.ID}, nil), http.StatusOK, "delete knowledge ok")

	// DB Test, Tables, Query validation paths.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBTest, http.MethodPost, "/api/e/db/test", missVals, nil), http.StatusNotFound, "db test missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBTest, http.MethodPost, "/api/e/db/test", eVals, nil), http.StatusOK, "db test refused")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBTables, http.MethodGet, "/api/e/db/tables", missVals, nil), http.StatusNotFound, "db tables missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBTables, http.MethodGet, "/api/e/db/tables", eVals, nil), http.StatusOK, "db tables refused")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleEnvironmentDBQuery, http.MethodPost, "/api/e/db/query", eVals, `{bad`), http.StatusBadRequest, "db query bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBQuery, http.MethodPost, "/api/e/db/query", eVals, map[string]any{"query": "   "}), http.StatusBadRequest, "db query empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBQuery, http.MethodPost, "/api/e/db/query", eVals, map[string]any{"query": "DROP TABLE users"}), http.StatusBadRequest, "db query unsafe prod blocked")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentDBQuery, http.MethodPost, "/api/e/db/query", eVals, map[string]any{"query": "SELECT 1", "maxRows": 10}), http.StatusOK, "db query refused")

	// DB Snippets CRUD + fallback when DataDir unavailable.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListEnvironmentDBSnippets, http.MethodGet, "/api/e/db/snippets", missVals, nil), http.StatusNotFound, "snippets list missing")
	recSnips := callHandlerJSON(t, env.srv.handleListEnvironmentDBSnippets, http.MethodGet, "/api/e/db/snippets", eVals, nil)
	wave4AssertStatus(t, recSnips, http.StatusOK, "snippets list ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateEnvironmentDBSnippet, http.MethodPost, "/api/e/db/snippets", eVals, `{bad`), http.StatusBadRequest, "snippet create bad json")
	recSnipCreate := callHandlerJSON(t, env.srv.handleCreateEnvironmentDBSnippet, http.MethodPost, "/api/e/db/snippets", eVals, map[string]any{
		"name":     "Active Conns",
		"query":    "SELECT count(*) FROM pg_stat_activity",
		"category": "diagnostics",
	})
	wave4AssertStatus(t, recSnipCreate, http.StatusCreated, "snippet create ok")
	snip := decodeJSON[environments.SQLSnippet](t, recSnipCreate.Body.Bytes())
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteEnvironmentDBSnippet, http.MethodDelete, "/api/e/db/snippets/x", map[string]string{"id": ws.ID, "envId": createdEnv.ID, "snippetId": "  "}, nil), http.StatusBadRequest, "snippet delete empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteEnvironmentDBSnippet, http.MethodDelete, "/api/e/db/snippets/missing", map[string]string{"id": ws.ID, "envId": createdEnv.ID, "snippetId": "missing"}, nil), http.StatusNotFound, "snippet delete missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteEnvironmentDBSnippet, http.MethodDelete, "/api/e/db/snippets/"+snip.ID, map[string]string{"id": ws.ID, "envId": createdEnv.ID, "snippetId": snip.ID}, nil), http.StatusOK, "snippet delete ok")

	// Empty DataDir falls back to built-in snippets.
	noDataSrv := &Server{deps: Dependencies{Store: nil, Environments: env.srv.deps.Environments}}
	if _, err := noDataSrv.getEnvironmentSnippetStore(); err == nil {
		t.Fatal("expected error when DataDir and Store are empty")
	}

	// handleEnvironmentBrowserTest branches.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", missVals, nil), http.StatusNotFound, "browser test missing env")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, `{bad`), http.StatusBadRequest, "browser test bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, map[string]any{"mode": "bogus"}), http.StatusBadRequest, "browser test unsupported mode")

	origBrowser := env.srv.deps.Browser
	env.srv.deps.Browser = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, map[string]any{"mode": "audit"}), http.StatusServiceUnavailable, "browser test audit nil browser")
	env.srv.deps.Browser = origBrowser
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, map[string]any{"mode": "audit", "url": "http://169.254.169.254/latest/meta-data/"}), http.StatusBadRequest, "browser test audit SSRF blocked")

	origRunner := env.srv.deps.Runner
	env.srv.deps.Runner = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, map[string]any{"mode": "ai_qa"}), http.StatusServiceUnavailable, "browser test ai_qa nil runner")
	env.srv.deps.Runner = origRunner

	recQA := callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", eVals, map[string]any{
		"mode":         "ai_qa",
		"credentialId": "cred-1",
		"instructions": "Verify login screen renders cleanly.",
		"provider":     "mock-wave4",
	})
	wave4AssertStatus(t, recQA, http.StatusAccepted, "browser test ai_qa queued")
	if strings.Contains(recQA.Body.String(), "SecretCred!1") {
		t.Fatal("plaintext credential password leaked in browser test response")
	}

	// Environment without baseUrl rejects missing url.
	emptyURLEnv, err := env.srv.deps.Environments.Create(ws.ID, environments.Environment{Name: "NoURL", Slug: "no-url", Kind: environments.KindDev})
	if err != nil {
		t.Fatalf("create empty URL env: %v", err)
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnvironmentBrowserTest, http.MethodPost, "/api/e/bt", map[string]string{"id": ws.ID, "envId": emptyURLEnv.ID}, map[string]any{}), http.StatusBadRequest, "browser test missing url")
}

func TestWave4BrowserHandlersValidationAndScenarios(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	defer netguard.ClearSelfListenAddrs()

	env := newIntegrationEnv(t, "WAVE4BRW")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})
	ws := wave4AddWorkspace(t, env, "BrowserWS", t.TempDir())
	wsVals := map[string]string{"id": ws.ID}

	// Nil browser manager returns 503 via requireBrowser.
	origBrowser := env.srv.deps.Browser
	env.srv.deps.Browser = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserStatus, http.MethodGet, "/api/browser/status", nil, nil), http.StatusServiceUnavailable, "status nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserNavigate, http.MethodPost, "/api/browser/navigate", nil, map[string]any{"url": "http://example.com"}), http.StatusServiceUnavailable, "navigate nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserScreenshot, http.MethodPost, "/api/browser/screenshot", nil, nil), http.StatusServiceUnavailable, "screenshot nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserDOM, http.MethodGet, "/api/browser/dom", nil, nil), http.StatusServiceUnavailable, "dom nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserClick, http.MethodPost, "/api/browser/click", nil, nil), http.StatusServiceUnavailable, "click nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserType, http.MethodPost, "/api/browser/type", nil, nil), http.StatusServiceUnavailable, "type nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserEval, http.MethodPost, "/api/browser/eval", nil, nil), http.StatusServiceUnavailable, "eval nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserLogs, http.MethodGet, "/api/browser/logs", nil, nil), http.StatusServiceUnavailable, "logs nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserClose, http.MethodPost, "/api/browser/close", nil, nil), http.StatusServiceUnavailable, "close nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserTests, http.MethodGet, "/api/b/tests", wsVals, nil), http.StatusServiceUnavailable, "list tests nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunBrowserTest, http.MethodPost, "/api/b/test", wsVals, nil), http.StatusServiceUnavailable, "run test nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserScenarios, http.MethodGet, "/api/b/scenarios", wsVals, nil), http.StatusServiceUnavailable, "list scenarios nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSaveBrowserScenario, http.MethodPost, "/api/b/scenarios", wsVals, nil), http.StatusServiceUnavailable, "save scenario nil browser")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteBrowserScenario, http.MethodDelete, "/api/b/scenarios/s1", map[string]string{"id": ws.ID, "scenarioId": "s1"}, nil), http.StatusServiceUnavailable, "delete scenario nil browser")
	env.srv.deps.Browser = origBrowser

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserStatus, http.MethodGet, "/api/browser/status", nil, nil), http.StatusOK, "browser status")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserPresets, http.MethodGet, "/api/browser/presets", nil, nil), http.StatusOK, "browser presets default")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserPresets, http.MethodGet, "/api/browser/presets?baseUrl=http://127.0.0.1:4299", nil, nil), http.StatusOK, "browser presets custom")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserLogs, http.MethodGet, "/api/browser/logs", nil, nil), http.StatusOK, "browser logs")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserClose, http.MethodPost, "/api/browser/close", nil, nil), http.StatusOK, "browser close")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleBrowserNavigate, http.MethodPost, "/api/browser/navigate", nil, `{bad`), http.StatusBadRequest, "navigate bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBrowserNavigate, http.MethodPost, "/api/browser/navigate", nil, map[string]any{"url": "http://169.254.169.254/latest/meta-data/"}), http.StatusBadRequest, "navigate SSRF blocked")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleBrowserClick, http.MethodPost, "/api/browser/click", nil, `{bad`), http.StatusBadRequest, "click bad json")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleBrowserType, http.MethodPost, "/api/browser/type", nil, `{bad`), http.StatusBadRequest, "type bad json")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleBrowserEval, http.MethodPost, "/api/browser/eval", nil, `{bad`), http.StatusBadRequest, "eval bad json")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserTests, http.MethodGet, "/api/b/tests", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "list tests missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserTests, http.MethodGet, "/api/b/tests?limit=5", wsVals, nil), http.StatusOK, "list tests ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunBrowserTest, http.MethodPost, "/api/b/test", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "run test missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRunBrowserTest, http.MethodPost, "/api/b/test", wsVals, `{bad`), http.StatusBadRequest, "run test bad json")

	// Scenarios CRUD.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserScenarios, http.MethodGet, "/api/b/scenarios", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "list scenarios missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListBrowserScenarios, http.MethodGet, "/api/b/scenarios", wsVals, nil), http.StatusOK, "list scenarios ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSaveBrowserScenario, http.MethodPost, "/api/b/scenarios", wsVals, `{bad`), http.StatusBadRequest, "save scenario bad json")
	recSave := callHandlerJSON(t, env.srv.handleSaveBrowserScenario, http.MethodPost, "/api/b/scenarios", wsVals, browser.TestScenario{
		Name:    "Smoke",
		BaseURL: "http://127.0.0.1:4299",
		Steps:   []browser.TestStep{{Action: "navigate", Target: "http://127.0.0.1:4299"}},
	})
	wave4AssertStatus(t, recSave, http.StatusCreated, "save scenario POST")
	savedSc := decodeJSON[struct {
		Scenario browser.TestScenario `json:"scenario"`
	}](t, recSave.Body.Bytes()).Scenario
	recPut := callHandlerJSON(t, env.srv.handleSaveBrowserScenario, http.MethodPut, "/api/b/scenarios/"+savedSc.ID, map[string]string{"id": ws.ID, "scenarioId": savedSc.ID}, browser.TestScenario{
		Name:    "Smoke Updated",
		BaseURL: "http://127.0.0.1:4299",
		Steps:   []browser.TestStep{{Action: "navigate", Target: "http://127.0.0.1:4299"}},
	})
	wave4AssertStatus(t, recPut, http.StatusOK, "save scenario PUT")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteBrowserScenario, http.MethodDelete, "/api/b/scenarios/x", map[string]string{"id": ws.ID, "scenarioId": ""}, nil), http.StatusBadRequest, "delete scenario empty id")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteBrowserScenario, http.MethodDelete, "/api/b/scenarios/missing", map[string]string{"id": ws.ID, "scenarioId": "missing"}, nil), http.StatusNotFound, "delete scenario missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteBrowserScenario, http.MethodDelete, "/api/b/scenarios/"+savedSc.ID, map[string]string{"id": ws.ID, "scenarioId": savedSc.ID}, nil), http.StatusOK, "delete scenario ok")

	// Launch browser QA agent (without running Chrome smoke test).
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchBrowserTestAgent, http.MethodPost, "/api/b/qa", map[string]string{"id": "missing"}, map[string]any{"url": "http://127.0.0.1:4299"}), http.StatusNotFound, "qa agent missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleLaunchBrowserTestAgent, http.MethodPost, "/api/b/qa", wsVals, `{bad`), http.StatusBadRequest, "qa agent bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchBrowserTestAgent, http.MethodPost, "/api/b/qa", wsVals, map[string]any{"url": "  "}), http.StatusBadRequest, "qa agent empty url")
	runSmoke := false
	recQA := callHandlerJSON(t, env.srv.handleLaunchBrowserTestAgent, http.MethodPost, "/api/b/qa", wsVals, map[string]any{
		"url":           "http://127.0.0.1:4299",
		"focus":         "header navigation",
		"provider":      "mock-wave4",
		"runSmokeFirst": runSmoke,
	})
	wave4AssertStatus(t, recQA, http.StatusAccepted, "qa agent accepted")
}

func TestWave4QualityMCPAndJobHistory(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4QLT")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})
	wsDir := t.TempDir()
	ws := wave4AddMultiLayerWorkspace(t, env, "QualityWS", map[string]string{"api": wsDir})
	singleDir := t.TempDir()
	singleWS := wave4AddWorkspace(t, env, "SingleQualityWS", singleDir)
	wsVals := map[string]string{"id": ws.ID}

	// Latest report missing -> nil.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetLatestQuality, http.MethodGet, "/api/q/latest", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "quality latest missing ws")
	recNone := callHandlerJSON(t, env.srv.handleGetLatestQuality, http.MethodGet, "/api/q/latest", wsVals, nil)
	wave4AssertStatus(t, recNone, http.StatusOK, "quality latest empty")

	// Run quality checks validation + empty repo fast run.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunQualityChecks, http.MethodPost, "/api/q/run", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "quality run missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRunQualityChecks, http.MethodPost, "/api/q/run", wsVals, `{bad`), http.StatusBadRequest, "quality run bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunQualityChecks, http.MethodPost, "/api/q/run", wsVals, map[string]any{"layerId": "unknown"}), http.StatusNotFound, "quality run unknown multi layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunQualityChecks, http.MethodPost, "/api/q/run", map[string]string{"id": singleWS.ID}, map[string]any{"layerId": "not-root"}), http.StatusNotFound, "quality run unknown single layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunQualityChecks, http.MethodPost, "/api/q/run", wsVals, map[string]any{"layerId": "api"}), http.StatusOK, "quality run empty repo")

	// Autofix: no report -> 404; passing report -> 400; failing report -> 202.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAutofixQuality, http.MethodPost, "/api/q/fix", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "autofix missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAutofixQuality, http.MethodPost, "/api/q/fix", wsVals, `{bad`), http.StatusBadRequest, "autofix bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAutofixQuality, http.MethodPost, "/api/q/fix", map[string]string{"id": singleWS.ID}, map[string]any{}), http.StatusNotFound, "autofix no report")

	passRep := &quality.Report{
		ID:            "rep-pass",
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Passed:        true,
		TotalChecks:   1,
		PassedChecks:  1,
		Checks:        []quality.CheckResult{{ID: "c-pass", LayerID: "api", RepoPath: wsDir, Name: "vet", Command: "go vet", Passed: true}},
		CreatedAt:     time.Now().UTC(),
	}
	if err := quality.SaveReport(env.dataDir, passRep); err != nil {
		t.Fatalf("SaveReport pass: %v", err)
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAutofixQuality, http.MethodPost, "/api/q/fix", wsVals, map[string]any{}), http.StatusBadRequest, "autofix all passing")

	failRep := &quality.Report{
		ID:            "rep-fail",
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Passed:        false,
		TotalChecks:   1,
		FailedChecks:  1,
		Checks:        []quality.CheckResult{{ID: "c-fail", LayerID: "api", RepoPath: wsDir, Name: "unit", Command: "go test", Passed: false, ExitCode: 1, Output: "FAIL TestFoo"}},
		CreatedAt:     time.Now().UTC(),
	}
	if err := quality.SaveReport(env.dataDir, failRep); err != nil {
		t.Fatalf("SaveReport fail: %v", err)
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetLatestQuality, http.MethodGet, "/api/q/latest", wsVals, nil), http.StatusOK, "quality latest saved")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAutofixQuality, http.MethodPost, "/api/q/fix", wsVals, map[string]any{
		"layerId":  "api",
		"provider": "mock-wave4",
	}), http.StatusAccepted, "autofix queued")

	// MCP info & Job history.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetMCPInfo, http.MethodGet, "/api/mcp/info", nil, nil), http.StatusOK, "mcp info global")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetMCPInfo, http.MethodGet, "/api/mcp/info?workspaceId="+ws.ID, nil, nil), http.StatusOK, "mcp info workspace")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetJobHistory, http.MethodGet, "/api/j/hist", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "job history missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetJobHistory, http.MethodGet, "/api/j/hist?limit=10", wsVals, nil), http.StatusOK, "job history ok")
}

func TestWave4FSBrowseAndScanRepos(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	env := newIntegrationEnv(t, "WAVE4FS")

	// Create sensitive dirs and a symlink pointing at .ssh.
	sshDir := filepath.Join(fakeHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".zenit-ops"), 0o700); err != nil {
		t.Fatalf("mkdir .zenit-ops: %v", err)
	}
	symToSSH := filepath.Join(fakeHome, "ssh-link")
	if err := os.Symlink(sshDir, symToSSH); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// Create a multi-repo suite under fakeHome/Projects/suite.
	suiteRoot := filepath.Join(fakeHome, "Projects", "suite")
	repos := map[string]string{
		"suite-backend":  "go.mod",
		"suite-frontend": "angular.json",
		"suite-daemon":   "Cargo.toml",
		"suite-worker":   "pyproject.toml",
		"suite-ui":       "package.json",
	}
	for name, marker := range repos {
		dir := filepath.Join(suiteRoot, name)
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatalf("mkdir .git: %v", err)
		}
		wave4WriteFile(t, dir, marker, "ok\n")
		wave4WriteFile(t, dir, "Dockerfile", "FROM scratch\n")
		wave4WriteFile(t, dir, "AGENTS.md", "# agents\n")
		if err := os.MkdirAll(filepath.Join(dir, ".agent"), 0o755); err != nil {
			t.Fatalf("mkdir .agent: %v", err)
		}
		wave4WriteFile(t, dir, "CLAUDE.md", "# claude\n")
	}
	// Extra non-repo dir under fakeHome/Projects.
	if err := os.MkdirAll(filepath.Join(fakeHome, "Projects", "node_modules", "ignored"), 0o755); err != nil {
		t.Fatalf("mkdir node_modules: %v", err)
	}
	// Repo directly inside fakeHome must NOT turn fakeHome itself into a solution group.
	for _, rootRepo := range []string{"solo-one", "solo-two"} {
		if err := os.MkdirAll(filepath.Join(fakeHome, rootRepo, ".git"), 0o755); err != nil {
			t.Fatalf("mkdir root repo: %v", err)
		}
	}

	// Register one repo so Registered flag sorting is exercised.
	wave4AddWorkspace(t, env, "BackendReg", filepath.Join(suiteRoot, "suite-backend"))

	// Pure helper coverage.
	if !isSameOrWithinPath(sshDir, fakeHome) || isSameOrWithinPath(fakeHome, sshDir) {
		t.Fatal("isSameOrWithinPath mismatch")
	}
	if !hasSensitiveDirSegment(filepath.Join(fakeHome, ".ssh", "id_ed25519")) || hasSensitiveDirSegment(suiteRoot) {
		t.Fatal("hasSensitiveDirSegment mismatch")
	}
	if roleSortRank("backend") >= roleSortRank("frontend") || roleSortRank("daemon") >= roleSortRank("ui-lib") || roleSortRank("worker") >= roleSortRank("other") {
		t.Fatal("roleSortRank ordering mismatch")
	}
	if inferRepoRole("my-api", nil) != "backend" || inferRepoRole("web-portal", nil) != "frontend" ||
		inferRepoRole("zenit-daemon", nil) != "daemon" || inferRepoRole("billing-worker", nil) != "worker" ||
		inferRepoRole("design-ui", nil) != "ui-lib" || inferRepoRole("plain", []string{"Go"}) != "backend" ||
		inferRepoRole("plain", []string{"React"}) != "frontend" || inferRepoRole("plain", nil) != "service" {
		t.Fatal("inferRepoRole mismatch")
	}
	if !shouldSkipScanDir(".git") || !shouldSkipScanDir("node_modules") || shouldSkipScanDir("src") {
		t.Fatal("shouldSkipScanDir mismatch")
	}

	// handleFSBrowse cases.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse", nil, nil), http.StatusOK, "fs browse default home")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path=~", nil, nil), http.StatusOK, "fs browse tilde")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path="+sshDir, nil, nil), http.StatusForbidden, "fs browse .ssh forbidden")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path="+env.dataDir, nil, nil), http.StatusForbidden, "fs browse dataDir forbidden")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path="+symToSSH, nil, nil), http.StatusForbidden, "fs browse symlink to .ssh forbidden")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path="+filepath.Join(fakeHome, "nope"), nil, nil), http.StatusNotFound, "fs browse missing")

	recSuite := callHandlerJSON(t, env.srv.handleFSBrowse, http.MethodGet, "/api/fs/browse?path="+suiteRoot, nil, nil)
	wave4AssertStatus(t, recSuite, http.StatusOK, "fs browse suite")

	// handleFSScanRepos.
	recScan := callHandlerJSON(t, env.srv.handleFSScanRepos, http.MethodGet, "/api/fs/scan-repos", nil, nil)
	wave4AssertStatus(t, recScan, http.StatusOK, "fs scan repos")
	scanRes := decodeJSON[struct {
		Repos          []DirEntry              `json:"repos"`
		SolutionGroups []DetectedSolutionGroup `json:"solutionGroups"`
	}](t, recScan.Body.Bytes())
	if len(scanRes.Repos) < 5 {
		t.Fatalf("expected >=5 repos scanned, got %d", len(scanRes.Repos))
	}
	foundSuite := false
	for _, g := range scanRes.SolutionGroups {
		if g.ParentPath == filepath.Clean(fakeHome) {
			t.Fatal("HOME directory must not be grouped as a solution group")
		}
		if g.Name == "suite" && len(g.Repos) == 5 && !g.AlreadyRegistered {
			foundSuite = true
		}
	}
	if !foundSuite {
		t.Fatalf("expected suite solution group in %+v", scanRes.SolutionGroups)
	}
}

func TestWave4MemoryLTMAndRulesHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4MEM")
	wsDir := t.TempDir()
	ws := wave4AddWorkspace(t, env, "MemWS", wsDir)
	wsVals := map[string]string{"id": ws.ID}
	missVals := map[string]string{"id": "missing"}

	// Workspace markdown memory handlers.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetWorkspaceMemory, http.MethodGet, "/api/m", missVals, nil), http.StatusNotFound, "get memory missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetWorkspaceMemory, http.MethodGet, "/api/m", wsVals, nil), http.StatusOK, "get memory ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSaveWorkspaceMemory, http.MethodPut, "/api/m", missVals, map[string]any{"content": "x"}), http.StatusNotFound, "save memory missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSaveWorkspaceMemory, http.MethodPut, "/api/m", wsVals, `{bad`), http.StatusBadRequest, "save memory bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSaveWorkspaceMemory, http.MethodPut, "/api/m", wsVals, map[string]any{"content": "# Memory\nHello\n"}), http.StatusOK, "save memory ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAppendWorkspaceMemory, http.MethodPost, "/api/m/a", missVals, map[string]any{"entry": "x"}), http.StatusNotFound, "append memory missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAppendWorkspaceMemory, http.MethodPost, "/api/m/a", wsVals, `{bad`), http.StatusBadRequest, "append memory bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAppendWorkspaceMemory, http.MethodPost, "/api/m/a", wsVals, map[string]any{"entry": "   "}), http.StatusBadRequest, "append memory empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAppendWorkspaceMemory, http.MethodPost, "/api/m/a", wsVals, map[string]any{"category": "decision", "entry": "Use Go 1.24"}), http.StatusOK, "append memory ok")

	// LTM handlers with nil Memory store -> 503.
	origMem := env.srv.deps.Memory
	env.srv.deps.Memory = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListLTM, http.MethodGet, "/api/ltm", wsVals, nil), http.StatusServiceUnavailable, "ltm list nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSearchLTM, http.MethodGet, "/api/ltm/s", wsVals, nil), http.StatusServiceUnavailable, "ltm search nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateLTM, http.MethodPost, "/api/ltm", wsVals, nil), http.StatusServiceUnavailable, "ltm create nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateLTM, http.MethodPut, "/api/ltm/e1", map[string]string{"id": ws.ID, "entryId": "e1"}, nil), http.StatusServiceUnavailable, "ltm update nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteLTM, http.MethodDelete, "/api/ltm/e1", map[string]string{"id": ws.ID, "entryId": "e1"}, nil), http.StatusServiceUnavailable, "ltm delete nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", wsVals, nil), http.StatusServiceUnavailable, "ltm extract nil mem")
	env.srv.deps.Memory = origMem

	// LTM CRUD + search + extract.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListLTM, http.MethodGet, "/api/ltm", missVals, nil), http.StatusNotFound, "ltm list missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSearchLTM, http.MethodGet, "/api/ltm/s", missVals, nil), http.StatusNotFound, "ltm search missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateLTM, http.MethodPost, "/api/ltm", wsVals, `{bad`), http.StatusBadRequest, "ltm create bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateLTM, http.MethodPost, "/api/ltm", wsVals, map[string]any{"title": ""}), http.StatusBadRequest, "ltm create invalid")
	recLTM := callHandlerJSON(t, env.srv.handleCreateLTM, http.MethodPost, "/api/ltm", wsVals, map[string]any{
		"type":    memory.TypeADR,
		"title":   "Use SQLite",
		"content": "Embedded store for local ops",
		"tags":    []string{"db"},
		"pinned":  true,
		"source":  "wave4",
	})
	wave4AssertStatus(t, recLTM, http.StatusCreated, "ltm create ok")
	ltmEntry := decodeJSON[memory.Entry](t, recLTM.Body.Bytes())
	eVals := map[string]string{"id": ws.ID, "entryId": ltmEntry.ID}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListLTM, http.MethodGet, "/api/ltm?type=adr", wsVals, nil), http.StatusOK, "ltm list ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSearchLTM, http.MethodGet, "/api/ltm/s?q=SQLite&type=adr", wsVals, nil), http.StatusOK, "ltm search ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateLTM, http.MethodPut, "/api/ltm/"+ltmEntry.ID, eVals, `{bad`), http.StatusBadRequest, "ltm update bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateLTM, http.MethodPut, "/api/ltm/missing", map[string]string{"id": ws.ID, "entryId": "missing"}, map[string]any{"title": "X"}), http.StatusNotFound, "ltm update missing")
	recUpd := callHandlerJSON(t, env.srv.handleUpdateLTM, http.MethodPut, "/api/ltm/"+ltmEntry.ID, eVals, map[string]any{
		"type":    memory.TypeADR,
		"title":   "Use SQLite WAL",
		"content": "Updated content",
	})
	wave4AssertStatus(t, recUpd, http.StatusOK, "ltm update preserves pinned")
	if !decodeJSON[memory.Entry](t, recUpd.Body.Bytes()).Pinned {
		t.Fatal("expected omitted pinned field to preserve existing true value")
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteLTM, http.MethodDelete, "/api/ltm/missing", map[string]string{"id": ws.ID, "entryId": "missing"}, nil), http.StatusNotFound, "ltm delete missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteLTM, http.MethodDelete, "/api/ltm/"+ltmEntry.ID, eVals, nil), http.StatusOK, "ltm delete ok")

	origPipe := env.srv.deps.Pipeline
	env.srv.deps.Pipeline = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", wsVals, nil), http.StatusServiceUnavailable, "ltm extract nil pipeline")
	env.srv.deps.Pipeline = origPipe
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", missVals, nil), http.StatusNotFound, "ltm extract missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", wsVals, `{bad`), http.StatusBadRequest, "ltm extract bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", wsVals, map[string]any{"runId": "missing"}), http.StatusNotFound, "ltm extract missing run")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExtractLTM, http.MethodPost, "/api/ltm/extract", wsVals, nil), http.StatusOK, "ltm extract no runs")

	if got := collectPipelineSummaries(nil); got != nil {
		t.Fatalf("expected nil summaries for nil run, got %+v", got)
	}
	sums := collectPipelineSummaries(&pipeline.PipelineRun{
		LayerOrder: []string{"api"},
		Layers: map[string]*pipeline.LayerExecution{
			"api": {LayerID: "api", LayerName: "API", Summary: "Added route", ContractChanged: true, ContractSnippet: "GET /v1"},
			"web": {LayerID: "web", Summary: "Updated view"},
			"nil": nil,
		},
	})
	if len(sums) != 3 {
		t.Fatalf("expected 3 summaries, got %v", sums)
	}

	// Rules & policies handlers.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListRulePresets, http.MethodGet, "/api/rules/presets", nil, nil), http.StatusOK, "rule presets")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetPolicies, http.MethodGet, "/api/p", missVals, nil), http.StatusNotFound, "get policies missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetPolicies, http.MethodGet, "/api/p", wsVals, nil), http.StatusOK, "get policies ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSetPolicies, http.MethodPut, "/api/p", wsVals, `{bad`), http.StatusBadRequest, "set policies bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetPolicies, http.MethodPut, "/api/p", missVals, config.DefaultPolicy()), http.StatusNotFound, "set policies missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSetPolicies, http.MethodPut, "/api/p", wsVals, config.DefaultPolicy()), http.StatusOK, "set policies ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListRuleFiles, http.MethodGet, "/api/r", missVals, nil), http.StatusNotFound, "list rule files missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListRuleFiles, http.MethodGet, "/api/r", wsVals, nil), http.StatusOK, "list rule files ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleSaveRuleFile, http.MethodPut, "/api/r/test.md", map[string]string{"id": ws.ID, "name": "test.md"}, `{bad`), http.StatusBadRequest, "save rule bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleSaveRuleFile, http.MethodPut, "/api/r/test.md", map[string]string{"id": ws.ID, "name": "wave4-rule.md"}, map[string]any{"content": "# Rule\n"}), http.StatusOK, "save rule ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteRuleFile, http.MethodDelete, "/api/r/00", map[string]string{"id": ws.ID, "name": "00-single-point-of-contact.md"}, nil), http.StatusForbidden, "delete core rule forbidden")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteRuleFile, http.MethodDelete, "/api/r/ok", map[string]string{"id": ws.ID, "name": "wave4-rule.md"}, nil), http.StatusOK, "delete custom rule ok")
}

func TestWave4ProjectExportImportMetaAndPRReview(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4PRJ")
	wsDir := t.TempDir()
	ws := wave4AddWorkspace(t, env, "Export WS", wsDir)
	wsVals := map[string]string{"id": ws.ID}
	_, _ = env.srv.deps.Memory.Create(ws.ID, memory.Entry{Type: memory.TypeADR, Title: "Keep API", Content: "Stable"})

	// Export, import, meta.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExportWorkspace, http.MethodGet, "/api/export", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "export missing")
	recExp := callHandlerJSON(t, env.srv.handleExportWorkspace, http.MethodGet, "/api/export?download=true", wsVals, nil)
	wave4AssertStatus(t, recExp, http.StatusOK, "export ok")
	if !strings.Contains(recExp.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected attachment Content-Disposition, got %q", recExp.Header().Get("Content-Disposition"))
	}
	if recExp.Header().Get("X-Zenit-Backup-Path") == "" {
		t.Fatal("expected X-Zenit-Backup-Path header")
	}

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleImportWorkspace, http.MethodPost, "/api/import", nil, `{bad`), http.StatusBadRequest, "import bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleImportWorkspace, http.MethodPost, "/api/import", nil, map[string]any{
		"schemaVersion": config.ProjectBlueprintSchemaVersion,
		"workspace":     config.ProjectBlueprintWorkspace{Name: "Bad", Path: filepath.Join(wsDir, ".env")},
	}), http.StatusForbidden, "import protected path")
	importDir := t.TempDir()
	recImp := callHandlerJSON(t, env.srv.handleImportWorkspace, http.MethodPost, "/api/import", nil, map[string]any{
		"schemaVersion": config.ProjectBlueprintSchemaVersion,
		"workspace":     config.ProjectBlueprintWorkspace{Name: "ImportedWS", Path: importDir},
		"memoryEntries": []memory.Entry{{Type: memory.TypeGotcha, Title: "Imported note", Content: "Remember"}},
	})
	wave4AssertStatus(t, recImp, http.StatusCreated, "import ok")
	impResp := decodeJSON[map[string]any](t, recImp.Body.Bytes())
	if impResp["importedMemories"] != float64(1) {
		t.Fatalf("expected 1 imported memory, got %+v", impResp)
	}

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateWorkspaceMeta, http.MethodPatch, "/api/meta", wsVals, `{bad`), http.StatusBadRequest, "meta bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateWorkspaceMeta, http.MethodPatch, "/api/meta", map[string]string{"id": "missing"}, map[string]any{"description": "x"}), http.StatusNotFound, "meta missing ws")
	desc := "Updated description"
	pinned := true
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateWorkspaceMeta, http.MethodPatch, "/api/meta", wsVals, config.ProjectMetaPatch{Description: &desc, Pinned: &pinned}), http.StatusOK, "meta ok")

	// PR Review handlers.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetGlobalPRReviewConfig, http.MethodGet, "/api/pr-review/global", nil, nil), http.StatusOK, "get global pr review")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateGlobalPRReviewConfig, http.MethodPut, "/api/pr-review/global", nil, `{bad`), http.StatusBadRequest, "update global pr review bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateGlobalPRReviewConfig, http.MethodPut, "/api/pr-review/global", nil, config.PRReviewPolicy{AutoReviewPipelinePRs: true, Effort: "medium"}), http.StatusOK, "update global pr review ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetWorkspacePRReviewConfig, http.MethodGet, "/api/pr/cfg", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "get ws pr cfg missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetWorkspacePRReviewConfig, http.MethodGet, "/api/pr/cfg", wsVals, nil), http.StatusOK, "get ws pr cfg ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateWorkspacePRReviewConfig, http.MethodPut, "/api/pr/cfg", wsVals, `{bad`), http.StatusBadRequest, "update ws pr cfg bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateWorkspacePRReviewConfig, http.MethodPut, "/api/pr/cfg", map[string]string{"id": "missing"}, map[string]any{}), http.StatusNotFound, "update ws pr cfg missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateWorkspacePRReviewConfig, http.MethodPut, "/api/pr/cfg", wsVals, map[string]any{"policy": config.PRReviewPolicy{PostComment: false}}), http.StatusOK, "set ws pr override")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateWorkspacePRReviewConfig, http.MethodPut, "/api/pr/cfg", wsVals, map[string]any{"clearOverride": true}), http.StatusOK, "clear ws pr override")

	origPipe := env.srv.deps.Pipeline
	env.srv.deps.Pipeline = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorkspaceOpenPRs, http.MethodGet, "/api/pr/open", wsVals, nil), http.StatusServiceUnavailable, "open prs nil pipe")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorkspacePRReviews, http.MethodGet, "/api/pr/hist", wsVals, nil), http.StatusServiceUnavailable, "pr hist nil pipe")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunWorkspacePRReview, http.MethodPost, "/api/pr/run", wsVals, nil), http.StatusServiceUnavailable, "pr run nil pipe")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunWorkspaceBatchPRReview, http.MethodPost, "/api/pr/run-all", wsVals, nil), http.StatusServiceUnavailable, "pr batch nil pipe")
	env.srv.deps.Pipeline = origPipe

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorkspaceOpenPRs, http.MethodGet, "/api/pr/open", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "open prs missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorkspacePRReviews, http.MethodGet, "/api/pr/hist", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "pr hist missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorkspacePRReviews, http.MethodGet, "/api/pr/hist", wsVals, nil), http.StatusOK, "pr hist ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunWorkspacePRReview, http.MethodPost, "/api/pr/run", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "pr run missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRunWorkspacePRReview, http.MethodPost, "/api/pr/run", wsVals, `{bad`), http.StatusBadRequest, "pr run bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunWorkspaceBatchPRReview, http.MethodPost, "/api/pr/run-all", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "pr batch missing ws")
}

func TestWave4SolutionUsabilityCodeAndHandoffs(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4SOL")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})

	repoA := t.TempDir()
	initTestRepoWithCommit(t, repoA)
	wave4WriteFile(t, repoA, "main.go", "package main\n\n// TODO: wire metrics\nfunc alphaHelper() string {\n\treturn betaHelper()\n}\n\nfunc betaHelper() string {\n\treturn \"ok\"\n}\n")
	wave4WriteFile(t, repoA, ".env", "SECRET=do-not-expose\n")
	runGitCmd(t, repoA, "add", "main.go")
	runGitCmd(t, repoA, "commit", "-m", "feat: add helpers")

	// isHubOrchestratorRole & create solution.
	if !isHubOrchestratorRole("orchestrator") || !isHubOrchestratorRole("hub") || isHubOrchestratorRole("backend") {
		t.Fatal("isHubOrchestratorRole mismatch")
	}
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateSolution, http.MethodPost, "/api/solutions", nil, `{bad`), http.StatusBadRequest, "create solution bad json")
	recSol := callHandlerJSON(t, env.srv.handleCreateSolution, http.MethodPost, "/api/solutions", nil, map[string]any{
		"name":                        "SuiteSol",
		"group":                       "wave4",
		"defaultProvider":             "mock-wave4",
		"setupHarnessAll":             true,
		"installRecommendedSubagents": true,
		"layers": []config.LayerConfig{
			{ID: "hub", Name: "Hub", Role: "orchestrator", Path: repoA},
			{ID: "api", Name: "API", Role: "backend", Path: repoA, Provider: "mock-wave4", Model: "m1", Effort: "low"},
		},
	})
	wave4AssertStatus(t, recSol, http.StatusCreated, "create solution ok")
	ws := decodeJSON[struct {
		Workspace workspaceView `json:"workspace"`
	}](t, recSol.Body.Bytes()).Workspace.Workspace
	registerRunnerCleanup(t, env, ws.ID)
	wsVals := map[string]string{"id": ws.ID}

	repoSingle := t.TempDir()
	initTestRepoWithCommit(t, repoSingle)
	singleWS := wave4AddWorkspace(t, env, "SingleSol", repoSingle)
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleMultiGitStatus, http.MethodGet, "/api/mg", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "multi-git missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleMultiGitStatus, http.MethodGet, "/api/mg", map[string]string{"id": singleWS.ID}, nil), http.StatusOK, "multi-git single")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleMultiGitStatus, http.MethodGet, "/api/mg", wsVals, nil), http.StatusOK, "multi-git multi")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLayerHarness, http.MethodPost, "/api/l/h", map[string]string{"id": ws.ID, "layerId": "missing"}, nil), http.StatusNotFound, "layer harness missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLayerHarness, http.MethodPost, "/api/l/h", map[string]string{"id": ws.ID, "layerId": "api"}, nil), http.StatusOK, "layer harness ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunLayerJob, http.MethodPost, "/api/l/run", map[string]string{"id": ws.ID, "layerId": "missing"}, map[string]any{"prompt": "hi"}), http.StatusNotFound, "run layer missing")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRunLayerJob, http.MethodPost, "/api/l/run", map[string]string{"id": ws.ID, "layerId": "api"}, `{bad`), http.StatusBadRequest, "run layer bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunLayerJob, http.MethodPost, "/api/l/run", map[string]string{"id": ws.ID, "layerId": "api"}, map[string]any{"prompt": "Check API"}), http.StatusAccepted, "run layer accepted")

	// Usability handlers.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handlePreviewContext, http.MethodPost, "/api/ctx", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "preview ctx missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handlePreviewContext, http.MethodPost, "/api/ctx", wsVals, `{bad`), http.StatusBadRequest, "preview ctx bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handlePreviewContext, http.MethodPost, "/api/ctx", wsVals, map[string]any{"layerId": "nope"}), http.StatusNotFound, "preview ctx missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handlePreviewContext, http.MethodPost, "/api/ctx", wsVals, map[string]any{"layerId": "api", "mode": "round", "prompt": "hi"}), http.StatusOK, "preview ctx ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAuditWorkspaceAll, http.MethodGet, "/api/audit", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "audit all missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAuditWorkspaceAll, http.MethodGet, "/api/audit", wsVals, nil), http.StatusOK, "audit all ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleOptimizeWorkspaceAll, http.MethodPost, "/api/opt", wsVals, `{bad`), http.StatusBadRequest, "optimize all bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleOptimizeWorkspaceAll, http.MethodPost, "/api/opt", wsVals, map[string]any{"rebuildGraph": false}), http.StatusOK, "optimize all ok")
	recTpl := callHandlerJSON(t, env.srv.handleWorkflowTemplates, http.MethodGet, "/api/workflows/templates", nil, nil)
	wave4AssertStatus(t, recTpl, http.StatusOK, "workflow templates")

	// Code handlers.
	deduped, ok := resolveWorkspaceRepoTargets(ws, "")
	if !ok || len(deduped) != 1 {
		t.Fatalf("expected deduplicated targets len=1, got %d ok=%v", len(deduped), ok)
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeSearch, http.MethodGet, "/api/code/s", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "code search missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeSearch, http.MethodGet, "/api/code/s?q=", wsVals, nil), http.StatusOK, "code search empty q")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeSearch, http.MethodGet, "/api/code/s?q=alpha&layer=nope", wsVals, nil), http.StatusNotFound, "code search missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeSearch, http.MethodGet, "/api/code/s?q=[bad&regex=true", wsVals, nil), http.StatusBadRequest, "code search invalid regex")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeSearch, http.MethodGet, "/api/code/s?q=alphaHelper&caseSensitive=true&limit=5&contextLines=1&pathGlob=*.go", wsVals, nil), http.StatusOK, "code search valid")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f", wsVals, nil), http.StatusBadRequest, "code file missing path")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f?path=main.go&layer=nope", wsVals, nil), http.StatusNotFound, "code file missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f?path=.env", wsVals, nil), http.StatusForbidden, "code file protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f?path=../../etc/passwd", wsVals, nil), http.StatusBadRequest, "code file traversal")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f?path=nope.go", wsVals, nil), http.StatusNotFound, "code file missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeFilePreview, http.MethodGet, "/api/code/f?path=main.go&startLine=2&lines=5", wsVals, nil), http.StatusOK, "code file valid")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeTodos, http.MethodGet, "/api/code/t", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "code todos missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCodeTodos, http.MethodGet, "/api/code/t?layer=nope", wsVals, nil), http.StatusNotFound, "code todos missing layer")
	recTodos := callHandlerJSON(t, env.srv.handleCodeTodos, http.MethodGet, "/api/code/t?limit=10", wsVals, nil)
	wave4AssertStatus(t, recTodos, http.StatusOK, "code todos ok")
	if !strings.Contains(recTodos.Body.String(), "wire metrics") {
		t.Fatalf("expected TODO comment in response: %s", recTodos.Body.String())
	}

	// Graph & Handoff handlers.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleBuildCodeGraph, http.MethodPost, "/api/g/b", wsVals, map[string]any{"layer": "api"}), http.StatusOK, "build code graph")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetCodeGraph, http.MethodGet, "/api/g?layer=api", wsVals, nil), http.StatusOK, "get code graph")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleQueryCodeGraph, http.MethodGet, "/api/g/q", wsVals, nil), http.StatusBadRequest, "query graph empty q")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleQueryCodeGraph, http.MethodGet, "/api/g/q?q=alphaHelper&layer=api", wsVals, nil), http.StatusOK, "query graph ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTraceCodeGraphPath, http.MethodGet, "/api/g/p?from=a", wsVals, nil), http.StatusBadRequest, "trace graph missing to")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTraceCodeGraphPath, http.MethodGet, "/api/g/p?from=alphaHelper&to=betaHelper&layer=api", wsVals, nil), http.StatusOK, "trace graph ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExplainCodeGraphNode, http.MethodGet, "/api/g/e", wsVals, nil), http.StatusBadRequest, "explain graph missing node")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleExplainCodeGraphNode, http.MethodGet, "/api/g/e?node=definitely-missing-node", wsVals, nil), http.StatusNotFound, "explain graph missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAuditRepoReadiness, http.MethodGet, "/api/g/audit?layer=api", wsVals, nil), http.StatusOK, "audit repo readiness")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleOptimizeRepo, http.MethodPost, "/api/g/opt", wsVals, map[string]any{"layer": "api"}), http.StatusOK, "optimize repo")

	// Seed open task, pinned LTM, and bus event for handoff creation.
	_, _ = env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Finish metrics", Status: tasks.StatusInProgress, Priority: tasks.PriorityHigh})
	_, _ = env.srv.deps.Memory.Create(ws.ID, memory.Entry{Type: memory.TypeADR, Title: "Keep Graph", Content: "Use codegraph", Pinned: true})
	env.srv.deps.Bus.Publish(bus.Event{WorkspaceID: ws.ID, AgentName: "api", Type: bus.EventTask, Message: strings.Repeat("event ", 30)})

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetContextPressure, http.MethodGet, "/api/cp", wsVals, nil), http.StatusOK, "context pressure default")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetContextPressure, http.MethodGet, "/api/cp?model=claude-sonnet-4-6", wsVals, nil), http.StatusOK, "context pressure model")

	origHandoff := env.srv.deps.Handoff
	env.srv.deps.Handoff = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListHandoffs, http.MethodGet, "/api/h", wsVals, nil), http.StatusOK, "list handoffs nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateHandoff, http.MethodPost, "/api/h", wsVals, nil), http.StatusServiceUnavailable, "create handoff nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteHandoff, http.MethodDelete, "/api/h/x", map[string]string{"id": ws.ID, "handoffId": "x"}, nil), http.StatusServiceUnavailable, "delete handoff nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResumeFromHandoff, http.MethodPost, "/api/h/x/r", map[string]string{"id": ws.ID, "handoffId": "x"}, nil), http.StatusServiceUnavailable, "resume handoff nil")
	env.srv.deps.Handoff = origHandoff

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateHandoff, http.MethodPost, "/api/h", wsVals, map[string]any{"layerId": "missing"}), http.StatusNotFound, "create handoff missing layer")
	recH := callHandlerJSON(t, env.srv.handleCreateHandoff, http.MethodPost, "/api/h", wsVals, map[string]any{
		"layerId":   "api",
		"title":     "Wave4 Handoff",
		"summary":   "Ready to continue",
		"nextSteps": []string{"Verify metrics"},
		"trigger":   "manual",
	})
	wave4AssertStatus(t, recH, http.StatusCreated, "create handoff ok")
	hRec := decodeJSON[struct {
		Handoff handoff.HandoffRecord `json:"handoff"`
	}](t, recH.Body.Bytes()).Handoff

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListHandoffs, http.MethodGet, "/api/h", wsVals, nil), http.StatusOK, "list handoffs ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResumeFromHandoff, http.MethodPost, "/api/h/missing/r", map[string]string{"id": ws.ID, "handoffId": "missing"}, nil), http.StatusNotFound, "resume handoff missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleResumeFromHandoff, http.MethodPost, "/api/h/"+hRec.ID+"/r", map[string]string{"id": ws.ID, "handoffId": hRec.ID}, map[string]any{"extraPrompt": "Go!"}), http.StatusAccepted, "resume handoff ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteHandoff, http.MethodDelete, "/api/h/missing", map[string]string{"id": ws.ID, "handoffId": "missing"}, nil), http.StatusNotFound, "delete handoff missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteHandoff, http.MethodDelete, "/api/h/"+hRec.ID, map[string]string{"id": ws.ID, "handoffId": hRec.ID}, nil), http.StatusOK, "delete handoff ok")
}

func TestWave4AutomationsReviewScriptsAndWorktrees(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	defer netguard.ClearSelfListenAddrs()

	env := newIntegrationEnv(t, "WAVE4AUT")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})

	repoDir := t.TempDir()
	initTestRepoWithCommit(t, repoDir)
	wave4WriteFile(t, repoDir, "README.md", "# Test Repo\nmodified line\n")
	ws := wave4AddWorkspace(t, env, "AutoWTWS", repoDir)
	wsVals := map[string]string{"id": ws.ID}

	// Automations nil scheduler branches.
	origSched := env.srv.deps.Scheduler
	env.srv.deps.Scheduler = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListAutomations, http.MethodGet, "/api/a", wsVals, nil), http.StatusOK, "list automations nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateAutomation, http.MethodPost, "/api/a", wsVals, nil), http.StatusServiceUnavailable, "create automation nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateAutomation, http.MethodPut, "/api/a/s1", map[string]string{"id": ws.ID, "scheduleId": "s1"}, nil), http.StatusServiceUnavailable, "update automation nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteAutomation, http.MethodDelete, "/api/a/s1", map[string]string{"id": ws.ID, "scheduleId": "s1"}, nil), http.StatusServiceUnavailable, "delete automation nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunAutomationNow, http.MethodPost, "/api/a/s1/run", map[string]string{"id": ws.ID, "scheduleId": "s1"}, nil), http.StatusServiceUnavailable, "run automation nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTriggerAutomationEvent, http.MethodPost, "/api/a/trig", wsVals, nil), http.StatusServiceUnavailable, "trigger automation nil")
	env.srv.deps.Scheduler = origSched

	// Automations CRUD & trigger.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListAutomations, http.MethodGet, "/api/a", wsVals, nil), http.StatusOK, "list automations ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateAutomation, http.MethodPost, "/api/a", wsVals, `{bad`), http.StatusBadRequest, "create automation bad json")
	enabledFalse := false
	recAuto := callHandlerJSON(t, env.srv.handleCreateAutomation, http.MethodPost, "/api/a", wsVals, map[string]any{
		"name":            "Nightly Audit",
		"kind":            scheduler.KindRepoAudit,
		"intervalMinutes": 60,
		"enabled":         enabledFalse,
	})
	wave4AssertStatus(t, recAuto, http.StatusCreated, "create automation ok")
	sched := decodeJSON[struct {
		Schedule scheduler.Task `json:"schedule"`
	}](t, recAuto.Body.Bytes()).Schedule
	sVals := map[string]string{"id": ws.ID, "scheduleId": sched.ID}

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUpdateAutomation, http.MethodPut, "/api/a/"+sched.ID, sVals, `{bad`), http.StatusBadRequest, "update automation bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateAutomation, http.MethodPut, "/api/a/missing", map[string]string{"id": ws.ID, "scheduleId": "missing"}, map[string]any{"name": "X"}), http.StatusNotFound, "update automation missing")
	newName := "Nightly Audit v2"
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUpdateAutomation, http.MethodPut, "/api/a/"+sched.ID, sVals, scheduler.TaskPatch{Name: &newName}), http.StatusOK, "update automation ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunAutomationNow, http.MethodPost, "/api/a/missing/run", map[string]string{"id": ws.ID, "scheduleId": "missing"}, nil), http.StatusNotFound, "run automation missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunAutomationNow, http.MethodPost, "/api/a/"+sched.ID+"/run", sVals, nil), http.StatusOK, "run automation now ok")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleTriggerAutomationEvent, http.MethodPost, "/api/a/trig", wsVals, `{bad`), http.StatusBadRequest, "trigger bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTriggerAutomationEvent, http.MethodPost, "/api/a/trig", wsVals, map[string]any{"event": "bad.event"}), http.StatusBadRequest, "trigger bad event")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTriggerAutomationEvent, http.MethodPost, "/api/a/trig", wsVals, map[string]any{"event": scheduler.TriggerPipelineCompleted}), http.StatusOK, "trigger valid event")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteAutomation, http.MethodDelete, "/api/a/missing", map[string]string{"id": ws.ID, "scheduleId": "missing"}, nil), http.StatusNotFound, "delete automation missing")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteAutomation, http.MethodDelete, "/api/a/"+sched.ID, sVals, nil), http.StatusOK, "delete automation ok")

	// Webhook test endpoint: validation, SSRF self/metadata blocks, loopback 200 & 500.
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", map[string]string{"id": "missing"}, map[string]any{"url": whSrv.URL}), http.StatusNotFound, "test webhook missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, `{bad`), http.StatusBadRequest, "test webhook bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, map[string]any{"url": "ftp://example.com"}), http.StatusBadRequest, "test webhook bad scheme")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, map[string]any{"url": "http://169.254.169.254/latest"}), http.StatusBadRequest, "test webhook metadata blocked")
	netguard.RegisterSelfListenAddr(whSrv.URL)
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, map[string]any{"url": whSrv.URL}), http.StatusBadRequest, "test webhook self blocked")
	netguard.ClearSelfListenAddrs()

	recWHOK := callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, map[string]any{"url": whSrv.URL + "/ok"})
	wave4AssertStatus(t, recWHOK, http.StatusOK, "test webhook 200")
	if decodeJSON[map[string]any](t, recWHOK.Body.Bytes())["ok"] != true {
		t.Fatalf("expected ok=true, got %s", recWHOK.Body.String())
	}
	recWHFail := callHandlerJSON(t, env.srv.handleTestAutomationWebhook, http.MethodPost, "/api/a/wh", wsVals, map[string]any{"url": whSrv.URL + "/fail"})
	wave4AssertStatus(t, recWHFail, http.StatusOK, "test webhook 500")
	if decodeJSON[map[string]any](t, recWHFail.Body.Bytes())["ok"] != false {
		t.Fatalf("expected ok=false, got %s", recWHFail.Body.String())
	}

	// Diff review & project scripts.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleScanDiffReview, http.MethodGet, "/api/rev", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "diff review missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleScanDiffReview, http.MethodGet, "/api/rev?scope=invalid-scope", wsVals, nil), http.StatusBadRequest, "diff review invalid scope")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleScanDiffReview, http.MethodGet, "/api/rev?layerId=missing", wsVals, nil), http.StatusNotFound, "diff review missing layer")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleScanDiffReview, http.MethodGet, "/api/rev", wsVals, nil), http.StatusOK, "diff review ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchAIDiffReview, http.MethodPost, "/api/rev/ai", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "ai review missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchAIDiffReview, http.MethodPost, "/api/rev/ai", wsVals, map[string]any{"scope": "invalid-scope"}), http.StatusBadRequest, "ai review invalid scope")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchAIDiffReview, http.MethodPost, "/api/rev/ai", wsVals, map[string]any{"provider": "mock-wave4"}), http.StatusAccepted, "ai review accepted")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListProjectScripts, http.MethodGet, "/api/scripts", map[string]string{"id": "missing"}, nil), http.StatusNotFound, "scripts missing ws")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListProjectScripts, http.MethodGet, "/api/scripts", wsVals, nil), http.StatusOK, "scripts list ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunProjectScript, http.MethodPost, "/api/scripts/run", map[string]string{"id": "missing"}, map[string]any{"scriptId": "x"}), http.StatusNotFound, "run script missing ws")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRunProjectScript, http.MethodPost, "/api/scripts/run", wsVals, `{bad`), http.StatusBadRequest, "run script bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRunProjectScript, http.MethodPost, "/api/scripts/run", wsVals, map[string]any{"scriptId": "missing-script"}), http.StatusNotFound, "run script missing")

	// Worktree helpers & full lifecycle.
	if isProtectedWorktreePath("") {
		t.Fatal("empty worktree path must not be protected")
	}
	if !isProtectedWorktreePath(filepath.Join(repoDir, ".env")) {
		t.Fatal(".env must be protected")
	}
	if isProtectedWorktreePath("/tmp/safe/.zenit-ops/worktrees/ws1/feat-a") {
		t.Fatal("safe managed worktree path should be allowed")
	}
	if !isProtectedWorktreePath("/tmp/safe/.zenit-ops/worktrees/.env") {
		t.Fatal("protected file inside worktrees dir must be blocked")
	}
	if canonicalWorktreePath("") != "" {
		t.Fatal("expected empty canonical path for empty input")
	}

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListWorktrees, http.MethodGet, "/api/wt", wsVals, nil), http.StatusOK, "list worktrees")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateWorktree, http.MethodPost, "/api/wt", wsVals, `{bad`), http.StatusBadRequest, "create wt bad json")
	recWT := callHandlerJSON(t, env.srv.handleCreateWorktree, http.MethodPost, "/api/wt", wsVals, worktree.CreateRequest{
		Name:   "wave4-wt",
		Branch: "agent/wave4-wt",
	})
	wave4AssertStatus(t, recWT, http.StatusCreated, "create worktree ok")
	wtInfo := decodeJSON[struct {
		Worktree worktree.WorktreeInfo `json:"worktree"`
	}](t, recWT.Body.Bytes()).Worktree

	// Add a commit inside the worktree so merge succeeds cleanly.
	wave4WriteFile(t, wtInfo.Path, "wt_feature.txt", "hello from worktree\n")
	runGitCmd(t, wtInfo.Path, "add", "wt_feature.txt")
	runGitCmd(t, wtInfo.Path, "commit", "-m", "feat: worktree change")

	// Diff / Lock / Unlock / Launch / PR / Merge / Remove / Prune.
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDiffWorktree, http.MethodGet, "/api/wt/diff", wsVals, nil), http.StatusBadRequest, "diff wt empty path")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDiffWorktree, http.MethodGet, "/api/wt/diff?path=.env", wsVals, nil), http.StatusForbidden, "diff wt protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDiffWorktree, http.MethodGet, "/api/wt/diff?path="+t.TempDir(), wsVals, nil), http.StatusForbidden, "diff wt unregistered")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDiffWorktree, http.MethodGet, "/api/wt/diff?path="+wtInfo.Path, wsVals, nil), http.StatusOK, "diff wt ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleLockWorktree, http.MethodPost, "/api/wt/lock", wsVals, `{bad`), http.StatusBadRequest, "lock wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLockWorktree, http.MethodPost, "/api/wt/lock", wsVals, map[string]any{"path": ""}), http.StatusBadRequest, "lock wt empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLockWorktree, http.MethodPost, "/api/wt/lock", wsVals, map[string]any{"path": ".env"}), http.StatusForbidden, "lock wt protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLockWorktree, http.MethodPost, "/api/wt/lock", wsVals, map[string]any{"path": t.TempDir()}), http.StatusForbidden, "lock wt unregistered")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLockWorktree, http.MethodPost, "/api/wt/lock", wsVals, map[string]any{"path": wtInfo.Path, "reason": "testing"}), http.StatusOK, "lock wt ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleUnlockWorktree, http.MethodPost, "/api/wt/unlock", wsVals, `{bad`), http.StatusBadRequest, "unlock wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockWorktree, http.MethodPost, "/api/wt/unlock", wsVals, map[string]any{"path": ""}), http.StatusBadRequest, "unlock wt empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockWorktree, http.MethodPost, "/api/wt/unlock", wsVals, map[string]any{"path": ".env"}), http.StatusForbidden, "unlock wt protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockWorktree, http.MethodPost, "/api/wt/unlock", wsVals, map[string]any{"path": t.TempDir()}), http.StatusForbidden, "unlock wt unregistered")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleUnlockWorktree, http.MethodPost, "/api/wt/unlock", wsVals, map[string]any{"path": wtInfo.Path}), http.StatusOK, "unlock wt ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, `{bad`), http.StatusBadRequest, "launch wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, map[string]any{"worktreePath": "", "prompt": "x"}), http.StatusBadRequest, "launch wt empty path")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, map[string]any{"worktreePath": wtInfo.Path, "prompt": ""}), http.StatusBadRequest, "launch wt empty prompt")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, map[string]any{"worktreePath": ".env", "prompt": "x"}), http.StatusForbidden, "launch wt protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, map[string]any{"worktreePath": t.TempDir(), "prompt": "x"}), http.StatusForbidden, "launch wt unregistered")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleLaunchWorktreeAgent, http.MethodPost, "/api/wt/launch", wsVals, map[string]any{"worktreePath": wtInfo.Path, "prompt": "Inspect", "provider": "mock-wave4"}), http.StatusAccepted, "launch wt ok")

	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateWorktreePR, http.MethodPost, "/api/wt/pr", wsVals, nil), http.StatusServiceUnavailable, "create wt pr nil forge")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleMergeWorktree, http.MethodPost, "/api/wt/merge", wsVals, `{bad`), http.StatusBadRequest, "merge wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleMergeWorktree, http.MethodPost, "/api/wt/merge", wsVals, map[string]any{"branch": ""}), http.StatusBadRequest, "merge wt empty branch")
	// Revert README edit in main repo so merge succeeds cleanly.
	runGitCmd(t, repoDir, "checkout", "--", "README.md")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleMergeWorktree, http.MethodPost, "/api/wt/merge", wsVals, map[string]any{"branch": wtInfo.Branch, "strategy": "no-ff"}), http.StatusOK, "merge wt ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleRemoveWorktree, http.MethodPost, "/api/wt/rm", wsVals, `{bad`), http.StatusBadRequest, "remove wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRemoveWorktree, http.MethodPost, "/api/wt/rm", wsVals, map[string]any{"path": ""}), http.StatusBadRequest, "remove wt empty")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRemoveWorktree, http.MethodPost, "/api/wt/rm", wsVals, map[string]any{"path": ".env"}), http.StatusForbidden, "remove wt protected")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRemoveWorktree, http.MethodPost, "/api/wt/rm", wsVals, map[string]any{"path": t.TempDir()}), http.StatusForbidden, "remove wt unregistered")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRemoveWorktree, http.MethodPost, "/api/wt/rm", wsVals, map[string]any{"path": wtInfo.Path, "force": true, "deleteBranch": true}), http.StatusOK, "remove wt ok")

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handlePruneWorktrees, http.MethodPost, "/api/wt/prune", wsVals, `{bad`), http.StatusBadRequest, "prune wt bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handlePruneWorktrees, http.MethodPost, "/api/wt/prune", wsVals, map[string]any{}), http.StatusOK, "prune wt ok")
}

func TestWave4DevStackDaemonUpdateLauncherAndDeleteCascade(t *testing.T) {
	env := newIntegrationEnv(t, "WAVE4OPS")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "mock-wave4", output: "ok"})
	ws := wave4AddWorkspace(t, env, "OpsWS", t.TempDir())
	wsVals := map[string]string{"id": ws.ID}

	// DevStack services CRUD + logs + AI debug prompt.
	origDS := env.srv.deps.DevStack
	env.srv.deps.DevStack = nil
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListServices, http.MethodGet, "/api/s", wsVals, nil), http.StatusServiceUnavailable, "list svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleCreateService, http.MethodPost, "/api/s", wsVals, nil), http.StatusServiceUnavailable, "create svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteService, http.MethodDelete, "/api/s/x", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "delete svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStartAllServices, http.MethodPost, "/api/s/start-all", wsVals, nil), http.StatusServiceUnavailable, "start-all nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStopAllServices, http.MethodPost, "/api/s/stop-all", wsVals, nil), http.StatusServiceUnavailable, "stop-all nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStartService, http.MethodPost, "/api/s/x/start", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "start svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStopService, http.MethodPost, "/api/s/x/stop", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "stop svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRestartService, http.MethodPost, "/api/s/x/restart", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "restart svc nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetServiceLogs, http.MethodGet, "/api/s/x/logs", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "svc logs nil")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAIDebugService, http.MethodPost, "/api/s/x/ai", map[string]string{"id": ws.ID, "serviceId": "x"}, nil), http.StatusServiceUnavailable, "svc ai nil")
	env.srv.deps.DevStack = origDS

	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleCreateService, http.MethodPost, "/api/s", wsVals, `{bad`), http.StatusBadRequest, "create svc bad json")
	recSvc := callHandlerJSON(t, env.srv.handleCreateService, http.MethodPost, "/api/s", wsVals, devstack.CreateServiceRequest{
		ID:       "wave4-echo",
		Name:     "Echo",
		Category: "custom",
		Command:  "true",
	})
	wave4AssertStatus(t, recSvc, http.StatusCreated, "create svc ok")
	svcVals := map[string]string{"id": ws.ID, "serviceId": "wave4-echo"}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleListServices, http.MethodGet, "/api/s", wsVals, nil), http.StatusOK, "list svc ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStartService, http.MethodPost, "/api/s/missing/start", map[string]string{"id": ws.ID, "serviceId": "missing"}, nil), http.StatusNotFound, "start missing svc")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStopService, http.MethodPost, "/api/s/missing/stop", map[string]string{"id": ws.ID, "serviceId": "missing"}, nil), http.StatusOK, "stop missing svc")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleRestartService, http.MethodPost, "/api/s/missing/restart", map[string]string{"id": ws.ID, "serviceId": "missing"}, nil), http.StatusNotFound, "restart missing svc")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleGetServiceLogs, http.MethodGet, "/api/s/wave4-echo/logs?limit=9999", svcVals, nil), http.StatusOK, "svc logs ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleStopAllServices, http.MethodPost, "/api/s/stop-all", wsVals, nil), http.StatusOK, "stop-all ok")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAIDebugService, http.MethodPost, "/api/s/missing/ai", map[string]string{"id": ws.ID, "serviceId": "missing"}, nil), http.StatusNotFound, "ai debug missing svc")
	wave4AssertStatus(t, wave4RawJSONHandler(t, env.srv.handleAIDebugService, http.MethodPost, "/api/s/wave4-echo/ai", svcVals, `{bad`), http.StatusBadRequest, "ai debug bad json")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleAIDebugService, http.MethodPost, "/api/s/wave4-echo/ai", svcVals, map[string]any{"provider": "mock-wave4", "note": "Check exit code"}), http.StatusAccepted, "ai debug accepted")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteService, http.MethodDelete, "/api/s/missing", map[string]string{"id": ws.ID, "serviceId": "missing"}, nil), http.StatusNotFound, "delete missing svc")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteService, http.MethodDelete, "/api/s/wave4-echo", svcVals, nil), http.StatusOK, "delete svc ok")

	longLine := strings.Repeat("x", maxPromptLogsBytes+100)
	promptTrunc := buildServiceDebugPrompt(ws, devstack.ServiceRuntime{
		Spec:         devstack.ServiceSpec{ID: "s1", Name: "API", Port: 8080, HealthURL: "http://127.0.0.1:8080/health"},
		PortConflict: true,
		LastError:    "port busy",
	}, []devstack.LogLine{{Timestamp: time.Now(), Stream: "stderr", Level: "error", Text: longLine}}, "note")
	if !strings.Contains(promptTrunc, "gekürzt") || !strings.Contains(promptTrunc, "port busy") {
		t.Fatal("expected buildServiceDebugPrompt truncation and last error")
	}

	// Daemon handlers isolated to temp HOME, XDG_CONFIG_HOME, and empty PATH (no systemctl calls).
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDaemonStatus, http.MethodGet, "/api/system/daemon", nil, nil), http.StatusOK, "daemon status")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDaemonLogs, http.MethodGet, "/api/system/daemon/logs?tail=9999", nil, nil), http.StatusOK, "daemon logs")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleEnableAutostart, http.MethodPost, "/api/system/autostart/enable", nil, nil), http.StatusOK, "enable autostart")
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDisableAutostart, http.MethodPost, "/api/system/autostart/disable", nil, nil), http.StatusOK, "disable autostart")

	// Update handlers with already-canceled context (no external HTTP calls).
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	reqChk := httptest.NewRequest(http.MethodGet, "/api/system/update", nil).WithContext(cancelCtx)
	recChk := httptest.NewRecorder()
	env.srv.handleCheckUpdate(recChk, reqChk)
	wave4AssertStatus(t, recChk, http.StatusOK, "check update canceled")

	reqApp := httptest.NewRequest(http.MethodPost, "/api/system/update/apply", nil).WithContext(cancelCtx)
	recApp := httptest.NewRecorder()
	env.srv.handleApplyUpdate(recApp, reqApp)
	if recApp.Code != http.StatusBadRequest {
		t.Fatalf("apply update canceled: status = %d, want 400", recApp.Code)
	}

	// Launcher helpers.
	if classifyLANInterface("docker0") != lanIfaceSkip ||
		classifyLANInterface("veth123") != lanIfaceSkip ||
		classifyLANInterface("tailscale0") != lanIfaceLowPriority ||
		classifyLANInterface("eth0") != lanIfacePreferred ||
		classifyLANInterface("") != lanIfacePreferred {
		t.Fatal("classifyLANInterface mismatch")
	}
	gotIP := selectLANIPFromCandidates([]lanIfaceCandidate{
		{name: "docker0", flags: net.FlagUp, ips: []net.IP{net.ParseIP("172.17.0.1")}},
		{name: "tailscale0", flags: net.FlagUp, ips: []net.IP{net.ParseIP("100.64.0.2")}},
		{name: "eth0", flags: net.FlagUp, ips: []net.IP{net.ParseIP("192.168.10.5")}},
	})
	if gotIP != "192.168.10.5" {
		t.Fatalf("expected preferred LAN IP 192.168.10.5, got %s", gotIP)
	}
	fallbackIP := selectLANIPFromCandidates([]lanIfaceCandidate{
		{name: "lo", flags: net.FlagUp | net.FlagLoopback, ips: []net.IP{net.ParseIP("127.0.0.1")}},
		{name: "tailscale0", flags: net.FlagUp, ips: []net.IP{net.ParseIP("100.64.0.2")}},
	})
	if fallbackIP != "100.64.0.2" {
		t.Fatalf("expected fallback tailscale IP, got %s", fallbackIP)
	}
	if selectLANIPFromCandidates(nil) != "127.0.0.1" {
		t.Fatal("expected 127.0.0.1 fallback when no candidates")
	}
	if DetectLANIP() == "" {
		t.Fatal("expected non-empty DetectLANIP")
	}
	if err := startAndReap(exec.Command("/nonexistent/binary/wave4")); err == nil {
		t.Fatal("expected startAndReap error for missing binary")
	}
	if runtime.GOOS == "linux" {
		t.Setenv("DISPLAY", "")
		t.Setenv("WAYLAND_DISPLAY", "")
		if got := OpenAppWindow("http://127.0.0.1:4200"); got != "headless-no-display" {
			t.Fatalf("expected headless-no-display, got %q", got)
		}
	}

	// DeleteWorkspace cascade cleans up scheduler & stops workspace cleanly.
	_, err := env.srv.deps.Scheduler.Create(ws.ID, scheduler.Task{
		Name:            "Cascade",
		Kind:            scheduler.KindRepoAudit,
		IntervalMinutes: 60,
		Enabled:         false,
	})
	if err != nil {
		t.Fatalf("create cascade schedule: %v", err)
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteWorkspace, http.MethodDelete, "/api/workspaces/"+ws.ID, wsVals, nil), http.StatusOK, "delete workspace cascade")
	if got := env.srv.deps.Scheduler.List(ws.ID); len(got) != 0 {
		t.Fatalf("expected scheduler tasks removed on workspace delete, got %d", len(got))
	}
	wave4AssertStatus(t, callHandlerJSON(t, env.srv.handleDeleteWorkspace, http.MethodDelete, "/api/workspaces/"+ws.ID, wsVals, nil), http.StatusNotFound, "delete workspace missing")
}
