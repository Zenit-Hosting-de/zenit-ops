package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func writeFakeShellScript(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell script")
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func newFakeBrowserCDPServer(t *testing.T, handler mockCDPHandler) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		wsURL := "ws://" + r.Host + "/devtools/page/1"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"type": "page", "webSocketDebuggerUrl": wsURL},
		})
	})
	mux.HandleFunc("/devtools/page/1", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var req cdpRequest
			if err := json.Unmarshal(data, &req); err != nil {
				continue
			}
			var (
				res  any
				cErr *cdpError
				skip bool
			)
			if handler != nil {
				res, cErr, skip = handler(conn, req)
			}
			if skip {
				continue
			}
			resp := map[string]any{"id": req.ID}
			if cErr != nil {
				resp["error"] = cErr
			} else if res != nil {
				resp["result"] = res
			} else {
				resp["result"] = map[string]any{}
			}
			if err := conn.WriteJSON(resp); err != nil {
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func attachMockSession(t *testing.T, mgr *Manager, sess *cdpSession) {
	t.Helper()
	mgr.lifecycleMu.Lock()
	mgr.sess = sess
	mgr.lifecycleMu.Unlock()
}

func TestFindBrowserBinaryViaPATHAndStatusConsoleErrors(t *testing.T) {
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		fakeChromium := filepath.Join(dir, "chromium")
		if err := os.WriteFile(fakeChromium, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZENIT_BROWSER_BIN", "")
		t.Setenv("PATH", dir)
		if got := FindBrowserBinary(); got != fakeChromium {
			t.Errorf("FindBrowserBinary() via PATH = %q, want %q", got, fakeChromium)
		}
	}

	mgr := NewManager("")
	defer func() { _ = mgr.Close() }()
	mgr.appendConsole(ConsoleEntry{Level: "log", Text: "info line"})
	mgr.appendConsole(ConsoleEntry{Level: "error", Text: "boom 1"})
	mgr.appendConsole(ConsoleEntry{Level: "error", Text: "boom 2"})
	mgr.appendNetworkError(NetworkError{URL: "http://127.0.0.1:4200/api/fail", Status: 500})

	st := mgr.Status()
	if st.ConsoleCount != 3 || st.ConsoleErrors != 2 || st.NetworkErrors != 1 {
		t.Errorf("unexpected Status counts: %+v", st)
	}
}

func TestStartCDPSessionAndEnsureSessionWithFakeBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX fake browser scripts")
	}

	// 1. startCDPSession with non-existent executable.
	missingBin := filepath.Join(t.TempDir(), "does-not-exist-chrome")
	if _, err := startCDPSession(context.Background(), missingBin, 800, 600, nil); err == nil {
		t.Error("expected startCDPSession error for missing binary")
	}

	// 2. Fake browser prints >10 stderr lines then exits before printing DevTools URL.
	var tailLines strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&tailLines, "echo 'stderr line %d' >&2\n", i)
	}
	tailLines.WriteString("exit 1")
	exitScript := writeFakeShellScript(t, "chrome-exit", tailLines.String())
	if _, err := startCDPSession(context.Background(), exitScript, 800, 600, nil); err == nil || !strings.Contains(err.Error(), "stderr line 12") {
		t.Errorf("expected stderr tail error from exiting browser, got %v", err)
	}

	// 3. Fake browser hangs without printing DevTools URL; context expires.
	hangScript := writeFakeShellScript(t, "chrome-hang", "exec sleep 30")
	hangCtx, hangCancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer hangCancel()
	if _, err := startCDPSession(hangCtx, hangScript, 800, 600, nil); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected timeout waiting for DevTools URL, got %v", err)
	}

	// 4. Fake browser prints invalid DevTools WebSocket URL (empty host).
	badWSScript := writeFakeShellScript(t, "chrome-bad-ws", "printf 'DevTools listening on ws:///nohost\\n' >&2\nexec sleep 30")
	if _, err := startCDPSession(context.Background(), badWSScript, 800, 600, nil); err == nil || !strings.Contains(err.Error(), "invalid DevTools WebSocket URL") {
		t.Errorf("expected invalid DevTools WS URL error, got %v", err)
	}

	// 5. Fake browser points to /json/list with no page targets -> discoverPageTargetWS timeout.
	emptyListSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(emptyListSrv.Close)
	emptyHost := strings.TrimPrefix(emptyListSrv.URL, "http://")
	emptyListScript := writeFakeShellScript(t, "chrome-empty-list",
		fmt.Sprintf("printf 'DevTools listening on ws://%s/devtools/browser/1\\n' >&2\nexec sleep 30", emptyHost))
	emptyCtx, emptyCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer emptyCancel()
	if _, err := startCDPSession(emptyCtx, emptyListScript, 800, 600, nil); err == nil {
		t.Error("expected startCDPSession error when /json/list has no page target")
	}

	// 6. Fake browser points to /json/list whose page WS endpoint rejects upgrade.
	badUpgradeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/list" {
			wsURL := "ws://" + r.Host + "/bad-ws"
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{"type": "page", "webSocketDebuggerUrl": wsURL},
			})
			return
		}
		http.Error(w, "no websocket", http.StatusBadRequest)
	}))
	t.Cleanup(badUpgradeSrv.Close)
	badUpgradeHost := strings.TrimPrefix(badUpgradeSrv.URL, "http://")
	badUpgradeScript := writeFakeShellScript(t, "chrome-bad-upgrade",
		fmt.Sprintf("printf 'DevTools listening on ws://%s/devtools/browser/1\\n' >&2\nexec sleep 30", badUpgradeHost))
	if _, err := startCDPSession(context.Background(), badUpgradeScript, 800, 600, nil); err == nil || !strings.Contains(err.Error(), "connect CDP WebSocket") {
		t.Errorf("expected WebSocket dial error, got %v", err)
	}

	// 7. Full ensureSession happy path, CDP init failure path, and restart from closed session with zero viewport.
	var (
		mu         sync.Mutex
		failMethod string
		initCalls  []string
	)
	cdpSrv := newFakeBrowserCDPServer(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		defer mu.Unlock()
		initCalls = append(initCalls, req.Method)
		if failMethod != "" && req.Method == failMethod {
			return nil, &cdpError{Code: -32000, Message: "init failed"}, false
		}
		return map[string]any{}, nil, false
	})
	cdpHost := strings.TrimPrefix(cdpSrv.URL, "http://")
	okScript := writeFakeShellScript(t, "chrome-ok",
		fmt.Sprintf("printf 'DevTools listening on ws://%s/devtools/browser/1\\n' >&2\nexec sleep 30", cdpHost))
	t.Setenv("ZENIT_BROWSER_BIN", okScript)

	// 7a. Init failure on Runtime.enable closes session cleanly.
	mu.Lock()
	failMethod = "Runtime.enable"
	mu.Unlock()
	mgrFail := NewManager("")
	defer func() { _ = mgrFail.Close() }()
	if err := mgrFail.EnsureStarted(context.Background()); err == nil || !strings.Contains(err.Error(), "cdp Runtime.enable failed") {
		t.Errorf("expected Runtime.enable failure, got %v", err)
	}

	// 7b. Closed existing session is replaced and zero viewport defaults cleanly.
	mu.Lock()
	failMethod = ""
	initCalls = nil
	mu.Unlock()
	closedSess := newMockCDPSession(t, func(_ *websocket.Conn, _ cdpRequest) (any, *cdpError, bool) {
		return map[string]any{}, nil, false
	}, nil)
	_ = closedSess.close()

	mgr := NewManager("")
	defer func() { _ = mgr.Close() }()
	mgr.stateMu.Lock()
	mgr.viewportWidth = 0
	mgr.viewportHeight = 0
	mgr.stateMu.Unlock()
	attachMockSession(t, mgr, closedSess)

	if err := mgr.EnsureStarted(context.Background()); err != nil {
		t.Fatalf("EnsureStarted with fake browser failed: %v", err)
	}
	// Second EnsureStarted reuses open session.
	if err := mgr.EnsureStarted(context.Background()); err != nil {
		t.Fatalf("second EnsureStarted failed: %v", err)
	}
	if !mgr.Status().Running {
		t.Error("expected Status().Running == true after EnsureStarted")
	}

	mu.Lock()
	gotCalls := append([]string(nil), initCalls...)
	mu.Unlock()
	if len(gotCalls) != 5 {
		t.Errorf("expected 5 init CDP calls (4 enables + viewport override), got %v", gotCalls)
	}

	if err := mgr.Close(); err != nil {
		t.Errorf("Close() failed: %v", err)
	}
	if mgr.Status().Running {
		t.Error("expected Status().Running == false after Close")
	}
}

func TestDiscoverPageTargetWSRetryAndInvalidHost(t *testing.T) {
	if _, err := discoverPageTargetWS(context.Background(), "bad\nhost"); err == nil {
		t.Error("expected request creation error for invalid host with newline")
	}

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			http.Error(w, "warming up", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`[{"type":"page","webSocketDebuggerUrl":"ws://127.0.0.1/page-retry"}]`))
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, err := discoverPageTargetWS(ctx, strings.TrimPrefix(srv.URL, "http://"))
	if err != nil || got != "ws://127.0.0.1/page-retry" {
		t.Fatalf("discoverPageTargetWS retry = (%q, %v), want ws://127.0.0.1/page-retry", got, err)
	}
	if attempts.Load() < 2 {
		t.Errorf("expected at least 2 attempts, got %d", attempts.Load())
	}
}

func TestCDPSessionDisconnectAndWriteError(t *testing.T) {
	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		if req.Method == "Drop" {
			_ = conn.Close()
			return nil, nil, true
		}
		// Methodless event should be ignored by readLoop.
		_ = conn.WriteJSON(map[string]any{"id": 0})
		return map[string]any{"ok": true}, nil, false
	}, nil)

	if _, err := sess.call(context.Background(), "Ping", nil); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := sess.call(ctx, "Drop", nil); err == nil {
		t.Error("expected error when peer drops connection mid-call")
	}

	// Wait for readLoop exit and verify direct ws.Close before call returns error.
	select {
	case <-sess.done:
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for readLoop to terminate")
	}

	sess2 := newMockCDPSession(t, func(_ *websocket.Conn, _ cdpRequest) (any, *cdpError, bool) {
		return map[string]any{}, nil, false
	}, nil)
	_ = sess2.ws.Close()
	if _, err := sess2.call(context.Background(), "AfterWSClose", nil); err == nil {
		t.Error("expected error calling session after raw ws close")
	}
}

func TestEnsureSessionErrorPropagatesFromManagerMethods(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX fake browser script")
	}
	failScript := writeFakeShellScript(t, "chrome-fail-fast", "echo fail >&2\nexit 1")
	t.Setenv("ZENIT_BROWSER_BIN", failScript)

	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()
	ctx := context.Background()

	if err := mgr.SetViewport(ctx, 1024, 768); err == nil {
		t.Error("expected SetViewport ensureSession error")
	}
	if _, err := mgr.Navigate(ctx, "http://127.0.0.1:4200/"); err == nil {
		t.Error("expected Navigate ensureSession error")
	}
	if _, _, _, err := mgr.Screenshot(ctx, false); err == nil {
		t.Error("expected Screenshot ensureSession error")
	}
	if err := mgr.PressKey(ctx, "", "Enter"); err == nil {
		t.Error("expected PressKey ensureSession error")
	}
	if _, err := mgr.Hover(ctx, "#btn"); err == nil {
		t.Error("expected Hover ensureSession error")
	}
	if _, err := mgr.Eval(ctx, "1+1"); err == nil {
		t.Error("expected Eval ensureSession error")
	}
}

func TestNavigateInternalAndScreenshotEdgeCases(t *testing.T) {
	// 1. CDP error from Page.navigate, docStatus preserved, settleTimer ctx cancellation, loadCh ctx cancellation.
	var (
		mu       sync.Mutex
		navMode  = "err"
		onNav    func()
		evalResp map[string]any
	)
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 9, 8, 7, 6}
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)

	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		mode := navMode
		cb := onNav
		eResp := evalResp
		mu.Unlock()

		switch req.Method {
		case "Page.navigate":
			if cb != nil {
				cb()
			}
			switch mode {
			case "err":
				return nil, &cdpError{Code: -1, Message: "nav boom"}, false
			case "ok-load":
				_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired"})
				return map[string]any{"frameId": "f1", "loaderId": "l1"}, nil, false
			case "wait-cancel":
				return map[string]any{"frameId": "f1", "loaderId": "l1"}, nil, false
			case "wait-drop":
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"frameId": "f1", "loaderId": "l1"}})
				_ = conn.Close()
				return nil, nil, true
			case "settle-cancel":
				return map[string]any{"frameId": "f1"}, nil, false
			}
		case "Runtime.evaluate":
			return eResp, nil, false
		case "Page.captureScreenshot":
			return map[string]any{"data": pngB64}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)

	// dataDir points to a regular file so Screenshot atomic write fails gracefully and omits savedPath.
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(fileAsDir)
	attachMockSession(t, mgr, sess)
	defer func() { _ = mgr.Close() }()

	if _, savedPath, dataURL, err := mgr.Screenshot(context.Background(), false); err != nil || savedPath != "" || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Errorf("Screenshot with unwritable dataDir = (path=%q, dataURL=%q, err=%v)", savedPath, dataURL, err)
	}

	// Empty dataDir skips disk persistence.
	mgrNoDir := NewManager("")
	attachMockSession(t, mgrNoDir, sess)
	defer func() { _ = mgrNoDir.Close() }()
	if _, savedPath, dataURL, err := mgrNoDir.Screenshot(context.Background(), false); err != nil || savedPath != "" || dataURL == "" {
		t.Errorf("Screenshot with empty dataDir = (path=%q, err=%v)", savedPath, err)
	}

	// SetViewport success path.
	if err := mgr.SetViewport(context.Background(), 390, 844); err != nil {
		t.Fatalf("SetViewport success failed: %v", err)
	}
	if st := mgr.Status(); st.ViewportWidth != 390 || st.ViewportHeight != 844 {
		t.Errorf("unexpected viewport in Status: %dx%d", st.ViewportWidth, st.ViewportHeight)
	}

	// Page.navigate CDP error.
	if _, err := mgr.navigateInternal(context.Background(), "http://127.0.0.1:4200/", true); err == nil || !strings.Contains(err.Error(), "navigate failed") {
		t.Errorf("expected navigate failed error, got %v", err)
	}

	// Page.navigate success with clearLogs=false preserves prior console error and docStatus set during navigation.
	mgr.appendConsole(ConsoleEntry{Level: "error", Text: "pre-existing"})
	mu.Lock()
	navMode = "ok-load"
	onNav = func() {
		mgr.stateMu.Lock()
		mgr.docStatus = http.StatusCreated
		mgr.stateMu.Unlock()
	}
	evalResp = map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"url": "http://127.0.0.1:4200/p", "title": "P"}}}
	mu.Unlock()
	res, err := mgr.navigateInternal(context.Background(), "http://127.0.0.1:4200/p", false)
	if err != nil {
		t.Fatalf("navigateInternal ok-load failed: %v", err)
	}
	if res.Status != http.StatusCreated || res.ConsoleErrors != 1 {
		t.Errorf("unexpected navigateInternal result: %+v", res)
	}

	// settleTimer interrupted by ctx.Done().
	settleCtx, settleCancel := context.WithCancel(context.Background())
	mu.Lock()
	navMode = "settle-cancel"
	onNav = nil
	mu.Unlock()
	tSettle := time.AfterFunc(40*time.Millisecond, settleCancel)
	if _, err := mgr.navigateInternal(settleCtx, "http://127.0.0.1:4200/", true); err == nil {
		t.Error("expected ctx error during settle timer")
	}
	tSettle.Stop()
	settleCancel()

	// loadCh interrupted by ctx.Done() with no deadline on parent context.
	waitCtx, waitCancel := context.WithCancel(context.Background())
	mu.Lock()
	navMode = "wait-cancel"
	onNav = nil
	mu.Unlock()
	tWait := time.AfterFunc(40*time.Millisecond, waitCancel)
	if _, err := mgr.navigateInternal(waitCtx, "http://127.0.0.1:4200/", true); err == nil {
		t.Error("expected ctx error during load wait")
	}
	tWait.Stop()
	waitCancel()

	// loadCh interrupted by session closing mid-navigation.
	mu.Lock()
	navMode = "wait-drop"
	onNav = nil
	mu.Unlock()
	if _, err := mgr.navigateInternal(context.Background(), "http://127.0.0.1:4200/", true); err == nil || !strings.Contains(err.Error(), "session closed") {
		t.Errorf("expected session closed during navigation error, got %v", err)
	}

	// pruneScreenshots when len(shots) <= maxKeep is a no-op.
	pruneDir := t.TempDir()
	keepFile := filepath.Join(pruneDir, "shot-100-000001.png")
	if err := os.WriteFile(keepFile, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	pruneScreenshots(pruneDir, 5)
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("expected screenshot to be kept when count <= maxKeep: %v", err)
	}
}

func TestCDPEventsAsyncBodyFetchAndEdgeBranches(t *testing.T) {
	sess := newMockCDPSession(t, func(_ *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		if req.Method == "Network.getResponseBody" {
			return map[string]any{"body": `{"err":"async-body"}`}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)

	mgr := NewManager("")
	defer func() { _ = mgr.Close() }()

	// waitPendingErrorBodies completing via done channel before maxWait.
	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	go func() {
		time.Sleep(15 * time.Millisecond)
		mgr.errBodyWG.Done()
		mgr.pendingBodies.Add(-1)
	}()
	start := time.Now()
	mgr.waitPendingErrorBodies(context.Background(), 2*time.Second)
	if time.Since(start) > time.Second {
		t.Errorf("waitPendingErrorBodies should have returned promptly when wg finished")
	}

	// Runtime.consoleAPICalled error/debug/log and empty arg.
	mgr.handleCDPEvent(sess, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"error","args":[{}]}`))
	mgr.handleCDPEvent(sess, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"debug","args":[{"type":"string","value":"dbg"}]}`))
	mgr.handleCDPEvent(sess, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"log","args":[{"type":"string","value":"lg"}]}`))
	logs := mgr.ConsoleLogs()
	if len(logs) != 3 || logs[0].Level != "error" || logs[1].Level != "debug" || logs[2].Level != "log" {
		t.Fatalf("unexpected console logs: %+v", logs)
	}

	// Non-document 200 response does not record network error.
	mgr.handleCDPEvent(sess, "Network.responseReceived", json.RawMessage(`{"requestId":"ok-1","type":"Fetch","response":{"url":"http://app/ok","status":200,"mimeType":"application/json"}}`))
	if len(mgr.NetworkErrors()) != 0 {
		t.Fatalf("expected 0 network errors for 200 response")
	}

	// 500 JSON response + loadingFinished triggers async fetchErrorResponseBody with live sess.
	mgr.handleCDPEvent(sess, "Network.responseReceived", json.RawMessage(`{"requestId":"err-1","type":"Fetch","response":{"url":"http://app/fail","status":500,"statusText":"ISE","mimeType":"application/json"}}`))
	mgr.handleCDPEvent(sess, "Network.loadingFinished", json.RawMessage(`{"requestId":"err-1"}`))
	mgr.waitPendingErrorBodies(context.Background(), 2*time.Second)

	errs := mgr.NetworkErrors()
	if len(errs) != 1 || errs[0].ResponseBody != `{"err":"async-body"}` {
		t.Fatalf("expected async response body to be attached, got %+v", errs)
	}

	// Network.loadingFailed with explicit resource type.
	mgr.handleCDPEvent(sess, "Network.loadingFailed", json.RawMessage(`{"requestId":"lf-1","type":"XHR","errorText":"ERR_ABORTED"}`))
	errs = mgr.NetworkErrors()
	if len(errs) != 2 || errs[1].ResourceType != "XHR" || errs[1].ErrorText != "ERR_ABORTED" {
		t.Fatalf("unexpected loadingFailed entry: %+v", errs)
	}

	// fetchErrorResponseBody with closed session and non-matching errSeq.
	closedSess := newMockCDPSession(t, func(_ *websocket.Conn, _ cdpRequest) (any, *cdpError, bool) {
		return map[string]any{"body": "ignored"}, nil, false
	}, nil)
	_ = closedSess.close()
	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	mgr.fetchErrorResponseBody(closedSess, "err-closed", 1)

	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	mgr.fetchErrorResponseBody(sess, "err-nomatch", 999999)
}

func TestBrowserURLGuardEdgeCases(t *testing.T) {
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "onlyhost-no-port")
	RegisterSelfListenAddr("")
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	if h, p := browserParseHostPortSpec("://bad"); h != "" || p != "//bad" {
		t.Errorf("browserParseHostPortSpec(://bad) = (%q, %q), want (\"\", \"//bad\")", h, p)
	}

	mgr := NewManager("")
	defer func() { _ = mgr.Close() }()

	// Explicit specs without ports do not suppress default fallback port 3333.
	mgr.SetSelfListenAddr("onlyhost")
	RegisterSelfListenAddr("registered-onlyhost")
	if !mgr.isSelfPort("3333") {
		t.Error("expected default port 3333 to stay blocked when specs omit ports")
	}

	for _, blocked := range []string{
		"http://[::]:3333/api",
		"http://0.0.0.0:3333/api",
		"http://127.0.0.1.:3333/api",
	} {
		if err := mgr.ValidateTargetURL(context.Background(), blocked); err == nil {
			t.Errorf("expected %q to be blocked by default self-SSRF policy", blocked)
		}
	}

	// Non-loopback host mismatch with matching port should not match self target.
	mgr.SetSelfListenAddr("192.168.1.50:7777")
	if mgr.isSelfTarget("192.168.1.51", "7777") {
		t.Error("expected mismatched non-loopback host not to match self target")
	}
	if !mgr.isSelfTarget("192.168.1.50", "7777") {
		t.Error("expected exact non-loopback self target to match")
	}

	// Explicit port 80 / 443 via self listen address blocks default HTTP/HTTPS ports.
	mgr.SetSelfListenAddr("127.0.0.1:80")
	if err := mgr.ValidateTargetURL(context.Background(), "http://127.0.0.1/admin"); err == nil {
		t.Error("expected http://127.0.0.1/admin blocked when self port is 80")
	}
	mgr.SetSelfListenAddr("127.0.0.1:443")
	if err := mgr.ValidateTargetURL(context.Background(), "https://localhost/admin"); err == nil {
		t.Error("expected https://localhost/admin blocked when self port is 443")
	}
}

func TestCDPActionsErrorAndCancelBranches(t *testing.T) {
	var (
		mu     sync.Mutex
		evalFn func(expr string) (any, *cdpError)
		keyFn  func(params map[string]any) *cdpError
	)

	sess := newMockCDPSession(t, func(_ *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		ef := evalFn
		kf := keyFn
		mu.Unlock()

		switch req.Method {
		case "Runtime.evaluate":
			params, _ := req.Params.(map[string]any)
			expr, _ := params["expression"].(string)
			res, err := ef(expr)
			return res, err, false
		case "Input.dispatchKeyEvent":
			params, _ := req.Params.(map[string]any)
			if kf != nil {
				if err := kf(params); err != nil {
					return nil, err, false
				}
			}
			return map[string]any{}, nil, false
		case "Input.dispatchMouseEvent":
			return map[string]any{}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)

	mgr := NewManager("")
	attachMockSession(t, mgr, sess)
	defer func() { _ = mgr.Close() }()
	ctx := context.Background()

	// Eval CDP error and empty object result without description.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) { return nil, &cdpError{Code: -1, Message: "eval boom"} }
	mu.Unlock()
	if _, err := mgr.Eval(ctx, "1"); err == nil || !strings.Contains(err.Error(), "runtime evaluate failed") {
		t.Errorf("expected Eval CDP error, got %v", err)
	}
	if _, err := mgr.DOMSnapshot(ctx, 100); err == nil {
		t.Error("expected DOMSnapshot eval error")
	}
	if _, err := mgr.Click(ctx, "#btn"); err == nil {
		t.Error("expected Click eval error")
	}
	if err := mgr.Type(ctx, "#in", "x", true); err == nil {
		t.Error("expected Type eval error")
	}
	if err := mgr.PressKey(ctx, "#in", "Enter"); err == nil {
		t.Error("expected PressKey focus eval error")
	}
	if _, err := mgr.Hover(ctx, "#h"); err == nil {
		t.Error("expected Hover eval error")
	}
	if _, err := mgr.SelectOption(ctx, "#s", "v"); err == nil {
		t.Error("expected SelectOption eval error")
	}
	if err := mgr.WaitFor(ctx, "#w", 10); err == nil {
		t.Error("expected WaitFor eval error")
	}

	// Eval result with empty Value, Type != undefined, no Description -> returns nil, nil.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object"}}, nil
	}
	mu.Unlock()
	if v, err := mgr.Eval(ctx, "({})"); err != nil || v != nil {
		t.Errorf("expected (nil, nil) for object without value/description, got (%#v, %v)", v, err)
	}

	// DOMSnapshot unmarshal error when Eval returns wrong JSON shape.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "string", "value": "not-a-snapshot"}}, nil
	}
	mu.Unlock()
	if _, err := mgr.DOMSnapshot(ctx, 50); err == nil {
		t.Error("expected DOMSnapshot unmarshal error")
	}

	// DOMSnapshot with empty URL preserves existing currentURL.
	mgr.stateMu.Lock()
	mgr.currentURL = "http://127.0.0.1:4200/keep"
	mgr.stateMu.Unlock()
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
			"url":      "",
			"title":    "New Title",
			"headings": []string{"H1"},
			"elements": []map[string]any{{"tag": "button", "selector": "#b"}},
		}}}, nil
	}
	mu.Unlock()
	snap, err := mgr.DOMSnapshot(ctx, 500)
	if err != nil || len(snap.Headings) != 1 || len(snap.Elements) != 1 {
		t.Fatalf("unexpected DOMSnapshot: (%+v, %v)", snap, err)
	}
	if mgr.Status().CurrentURL != "http://127.0.0.1:4200/keep" || mgr.Status().Title != "New Title" {
		t.Errorf("expected currentURL preserved and title updated, got %+v", mgr.Status())
	}

	// ok=false with explicit error messages across Click, Type, PressKey, Hover, SelectOption.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"ok": false, "error": "custom boom"}}}, nil
	}
	mu.Unlock()
	if _, err := mgr.Click(ctx, "#b"); err == nil || err.Error() != "custom boom" {
		t.Errorf("Click error = %v, want custom boom", err)
	}
	if err := mgr.Type(ctx, "#i", "hi", false); err == nil || err.Error() != "custom boom" {
		t.Errorf("Type error = %v, want custom boom", err)
	}
	if err := mgr.PressKey(ctx, "#i", "Enter"); err == nil || err.Error() != "custom boom" {
		t.Errorf("PressKey error = %v, want custom boom", err)
	}
	if _, err := mgr.Hover(ctx, "#h"); err == nil || err.Error() != "custom boom" {
		t.Errorf("Hover error = %v, want custom boom", err)
	}
	if _, err := mgr.SelectOption(ctx, "#s", "v"); err == nil || err.Error() != "custom boom" {
		t.Errorf("SelectOption error = %v, want custom boom", err)
	}

	// Click success updates currentURL & title, and Click settle canceled by ctx.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
			"ok":          true,
			"description": `button#go ("Go")`,
			"url":         "http://127.0.0.1:4200/after",
			"title":       "After",
			"x":           12.5,
			"y":           24.5,
		}}}, nil
	}
	mu.Unlock()
	desc, err := mgr.Click(ctx, "#go")
	if err != nil || desc != `button#go ("Go")` {
		t.Fatalf("Click success = (%q, %v)", desc, err)
	}
	if st := mgr.Status(); st.CurrentURL != "http://127.0.0.1:4200/after" || st.Title != "After" {
		t.Errorf("unexpected Status after Click: %+v", st)
	}
	if err := mgr.Type(ctx, "#i", "hello", true); err != nil {
		t.Fatalf("Type success failed: %v", err)
	}
	hDesc, err := mgr.Hover(ctx, "#h")
	if err != nil || hDesc != `button#go ("Go")` {
		t.Fatalf("Hover success = (%q, %v)", hDesc, err)
	}

	// Click / Hover / PressKey ctx.Done() during settle timers.
	cCtx, cCancel := context.WithCancel(context.Background())
	tClick := time.AfterFunc(30*time.Millisecond, cCancel)
	if _, err := mgr.Click(cCtx, "#go"); err == nil {
		t.Error("expected Click ctx cancel during settle")
	}
	tClick.Stop()
	cCancel()

	hCtx, hCancel := context.WithCancel(context.Background())
	tHover := time.AfterFunc(30*time.Millisecond, hCancel)
	if _, err := mgr.Hover(hCtx, "#h"); err == nil {
		t.Error("expected Hover ctx cancel during settle")
	}
	tHover.Stop()
	hCancel()

	pCtx, pCancel := context.WithCancel(context.Background())
	tPress := time.AfterFunc(20*time.Millisecond, pCancel)
	if err := mgr.PressKey(pCtx, "", "CustomKey"); err == nil {
		t.Error("expected PressKey ctx cancel during settle")
	}
	tPress.Stop()
	pCancel()

	// PressKey keyDown / keyUp errors and Enter vk/text handling.
	mu.Lock()
	keyFn = func(params map[string]any) *cdpError {
		if params["type"] == "keyDown" {
			return &cdpError{Code: -1, Message: "down fail"}
		}
		return nil
	}
	mu.Unlock()
	if err := mgr.PressKey(ctx, "", "Enter"); err == nil || !strings.Contains(err.Error(), "keyDown failed") {
		t.Errorf("expected keyDown error, got %v", err)
	}
	mu.Lock()
	keyFn = func(params map[string]any) *cdpError {
		if params["type"] == "keyUp" {
			return &cdpError{Code: -1, Message: "up fail"}
		}
		return nil
	}
	mu.Unlock()
	if err := mgr.PressKey(ctx, "", "Enter"); err == nil || !strings.Contains(err.Error(), "keyUp failed") {
		t.Errorf("expected keyUp error, got %v", err)
	}

	// WaitFor default timeout success & ctx.Done() during poll sleep.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "boolean", "value": true}}, nil
	}
	mu.Unlock()
	if err := mgr.WaitFor(ctx, "#ready", 0); err != nil {
		t.Errorf("WaitFor default timeout success failed: %v", err)
	}

	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "boolean", "value": false}}, nil
	}
	mu.Unlock()
	wCtx, wCancel := context.WithCancel(context.Background())
	tWait := time.AfterFunc(20*time.Millisecond, wCancel)
	if err := mgr.WaitFor(wCtx, "#never", 5000); err == nil {
		t.Error("expected WaitFor ctx cancel during sleep")
	}
	tWait.Stop()
	wCancel()
}

func TestAuditPageAndEvaluationEdgeBranches(t *testing.T) {
	var nilMgr *Manager
	if _, err := nilMgr.AuditPage(context.Background(), "http://127.0.0.1:4200/"); err == nil {
		t.Error("expected error auditing nil Manager")
	}

	var (
		mu     sync.Mutex
		evalFn func(expr string) (any, *cdpError)
	)
	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		ef := evalFn
		mu.Unlock()
		switch req.Method {
		case "Page.navigate":
			_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired"})
			return map[string]any{"frameId": "f1", "loaderId": "l1"}, nil, false
		case "Runtime.evaluate":
			params, _ := req.Params.(map[string]any)
			expr, _ := params["expression"].(string)
			res, err := ef(expr)
			return res, err, false
		}
		return map[string]any{}, nil, false
	}, nil)

	mgr := NewManager("")
	attachMockSession(t, mgr, sess)
	defer func() { _ = mgr.Close() }()
	ctx := context.Background()

	// Empty currentURL and about:blank rejected when targetURL is empty.
	if _, err := mgr.AuditPage(ctx, ""); err == nil {
		t.Error("expected error auditing running session with empty currentURL")
	}
	mgr.stateMu.Lock()
	mgr.currentURL = "about:blank"
	mgr.stateMu.Unlock()
	if _, err := mgr.AuditPage(ctx, ""); err == nil {
		t.Error("expected error auditing about:blank")
	}

	// Eval returns CDP error.
	mgr.stateMu.Lock()
	mgr.currentURL = "http://127.0.0.1:4200/loaded"
	mgr.stateMu.Unlock()
	mu.Lock()
	evalFn = func(string) (any, *cdpError) { return nil, &cdpError{Code: -1, Message: "audit eval fail"} }
	mu.Unlock()
	if _, err := mgr.AuditPage(ctx, ""); err == nil || !strings.Contains(err.Error(), "audit evaluation failed") {
		t.Errorf("expected audit evaluation failed error, got %v", err)
	}

	// Eval returns malformed JSON string.
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "string", "value": "{bad-json"}}, nil
	}
	mu.Unlock()
	if _, err := mgr.AuditPage(ctx, ""); err == nil || !strings.Contains(err.Error(), "unmarshal audit evaluation result") {
		t.Errorf("expected audit unmarshal error, got %v", err)
	}

	// Eval returns JSON string with empty raw.URL (falls back to targetURL).
	mu.Lock()
	evalFn = func(expr string) (any, *cdpError) {
		if strings.Contains(expr, "location.href") && strings.Contains(expr, "document.title") {
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"url": "http://127.0.0.1:4200/nav", "title": "Nav"}}}, nil
		}
		return map[string]any{"result": map[string]any{"type": "string", "value": `{"title":"Audited","lang":"de","hasViewport":true,"hasMainLandmark":true,"h1Count":1}`}}, nil
	}
	mu.Unlock()
	report, err := mgr.AuditPage(ctx, "http://127.0.0.1:4200/target")
	if err != nil {
		t.Fatalf("AuditPage(targetURL) failed: %v", err)
	}
	if report.URL != "http://127.0.0.1:4200/nav" {
		t.Errorf("expected fallback URL to navigated location.href, got %q", report.URL)
	}

	// Eval returns object map (non-string branch) on already loaded page, preserving console & network errors.
	mgr.appendConsole(ConsoleEntry{Level: "log", Text: "non-error"})
	mgr.appendConsole(ConsoleEntry{Level: "error", Text: "boom"})
	mgr.appendNetworkError(NetworkError{URL: "http://127.0.0.1:4200/net", ErrorText: "ERR_RESET"})
	mu.Lock()
	evalFn = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
			"url":             "http://127.0.0.1:4200/obj",
			"title":           "Obj",
			"lang":            "en",
			"hasViewport":     true,
			"hasMainLandmark": true,
			"h1Count":         1,
		}}}, nil
	}
	mu.Unlock()
	objReport, err := mgr.AuditPage(ctx, "")
	if err != nil || objReport.URL != "http://127.0.0.1:4200/obj" || objReport.Metrics.ConsoleErrors != 1 || objReport.Metrics.NetworkErrors != 1 {
		t.Fatalf("AuditPage object payload = (%+v, %v)", objReport, err)
	}

	// evaluatePageAudit edge cases: H1Count==0, skipped heading without jump, DuplicateIDCount==0 with >5 IDs, >3 console & network errors incl status==0.
	edgeReport := evaluatePageAudit(rawDOMAudit{
		URL:                 "http://127.0.0.1:4200/edge",
		Title:               "Edge",
		Lang:                "de",
		HasViewport:         true,
		HasMainLandmark:     true,
		H1Count:             0,
		SkippedHeadingCount: 2,
		DuplicateIDs:        []string{"a", "b", "c", "d", "e", "f"},
	}, []ConsoleEntry{
		{Level: "error", Text: "   "},
		{Level: "error", Text: "e1"},
		{Level: "error", Text: "e2"},
		{Level: "error", Text: "e3"},
	}, []NetworkError{
		{URL: "http://app/1", Status: 404},
		{URL: "http://app/2", Status: 0, ErrorText: "ERR_FAILED"},
		{URL: "http://app/3", Status: 500},
		{URL: "http://app/4", Status: 503},
	}, time.Now().UTC(), 12)
	if edgeReport.Metrics.DuplicateIDCount != 6 || edgeReport.Metrics.ConsoleErrors != 4 || edgeReport.Metrics.NetworkErrors != 4 {
		t.Errorf("unexpected edge metrics: %+v", edgeReport.Metrics)
	}

	// BuildAuditFixPrompt branches: empty URL/Grade/Title/Focus, 0 findings, info-only findings (with/without selector), warning without selector/count.
	pEmpty := BuildAuditFixPrompt(PageAuditReport{OverallScore: 95}, "")
	if !strings.Contains(pEmpty, "(aktuelle Seite)") || !strings.Contains(pEmpty, "Note **A**") || !strings.Contains(pEmpty, "Keine kritischen Fehler oder Warnungen gefunden.\n") {
		t.Errorf("unexpected empty BuildAuditFixPrompt:\n%s", pEmpty)
	}
	pInfo := BuildAuditFixPrompt(PageAuditReport{
		URL:          "http://app/",
		OverallScore: 88,
		Findings: []AuditFinding{
			{ID: "i1", Category: "a11y", Severity: "info", Title: "Info 1", Detail: "D1", Selector: "h2"},
			{ID: "i2", Category: "a11y", Severity: "info", Title: "Info 2", Detail: "D2"},
		},
	}, "")
	if !strings.Contains(pInfo, "2 optionale Hinweise") || !strings.Contains(pInfo, "Selektor: `h2`") {
		t.Errorf("unexpected info-only BuildAuditFixPrompt:\n%s", pInfo)
	}
	pWarn := BuildAuditFixPrompt(PageAuditReport{
		URL:          "http://app/",
		OverallScore: 70,
		Findings: []AuditFinding{
			{ID: "w1", Category: "hygiene", Severity: "warning", Title: "Warn 1", Detail: "D1"},
		},
	}, "")
	if !strings.Contains(pWarn, "[WARNUNG]") || strings.Contains(pWarn, "(Anzahl:") {
		t.Errorf("unexpected warn BuildAuditFixPrompt:\n%s", pWarn)
	}
}

func TestTestRunnerHelpersPersistenceAndScenarioCRUD(t *testing.T) {
	// PresetScenarios empty URL default.
	presets := PresetScenarios("   ")
	if len(presets) != 3 || presets[0].BaseURL != "http://localhost:4200" {
		t.Errorf("unexpected default PresetScenarios: %+v", presets)
	}

	// resolveStepURL branches.
	if _, err := resolveStepURL("", ""); err == nil {
		t.Error("expected error for empty baseURL and target")
	}
	if got, err := resolveStepURL("http://127.0.0.1:4200/a", ""); err != nil || got != "http://127.0.0.1:4200/a" {
		t.Errorf("resolveStepURL empty target = (%q, %v)", got, err)
	}
	if got, err := resolveStepURL("", "https://example.com/x"); err != nil || got != "https://example.com/x" {
		t.Errorf("resolveStepURL absolute = (%q, %v)", got, err)
	}
	if _, err := resolveStepURL("", "/rel"); err == nil {
		t.Error("expected error for relative URL without baseURL")
	}
	if _, err := resolveStepURL("://bad", "/rel"); err == nil {
		t.Error("expected error for invalid baseURL")
	}
	if _, err := resolveStepURL("http://127.0.0.1:4200", "://bad"); err == nil {
		t.Error("expected error for invalid relative URL")
	}
	if got, err := resolveStepURL("http://127.0.0.1:4200/app/", "../login?x=1"); err != nil || got != "http://127.0.0.1:4200/login?x=1" {
		t.Errorf("resolveStepURL relative = (%q, %v)", got, err)
	}

	// parseViewportSpec branches.
	for _, tc := range []struct {
		spec string
		w, h int
	}{
		{"1440x900", 1440, 900},
		{"390×844", 390, 844},
		{"1280X720", 1280, 720},
		{"800, 600", 800, 600},
	} {
		w, h, err := parseViewportSpec(tc.spec)
		if err != nil || w != tc.w || h != tc.h {
			t.Errorf("parseViewportSpec(%q) = (%d, %d, %v), want (%d, %d, nil)", tc.spec, w, h, err, tc.w, tc.h)
		}
	}
	for _, bad := range []string{"1440", "1x2x3", "abcx900", "50x500", "500x50"} {
		if _, _, err := parseViewportSpec(bad); err == nil {
			t.Errorf("expected parseViewportSpec(%q) error", bad)
		}
	}

	// sanitizeWorkspaceFileID branches.
	if got := sanitizeWorkspaceFileID("   "); got != "default" {
		t.Errorf("sanitizeWorkspaceFileID blank = %q, want default", got)
	}
	if got := sanitizeWorkspaceFileID("..."); got != "default" {
		t.Errorf("sanitizeWorkspaceFileID dots = %q, want default", got)
	}
	if got := sanitizeWorkspaceFileID(".ws/a b:c."); got != "ws_a_b_c" {
		t.Errorf("sanitizeWorkspaceFileID = %q, want ws_a_b_c", got)
	}

	// BuildBrowserQAAgentPrompt defaults & passed run.
	promptDef := BuildBrowserQAAgentPrompt("", "", "", nil)
	if !strings.Contains(promptDef, "aktueller Workspace") || !strings.Contains(promptDef, "http://localhost:4200") {
		t.Errorf("unexpected default QA prompt:\n%s", promptDef)
	}
	promptPass := BuildBrowserQAAgentPrompt("http://127.0.0.1:4200", "", "WS", &TestRunResult{
		ScenarioName: "OK Run",
		Passed:       true,
		PassedSteps:  2,
		TotalSteps:   2,
	})
	if !strings.Contains(promptPass, "BESTANDEN") {
		t.Errorf("expected BESTANDEN in QA prompt:\n%s", promptPass)
	}

	// nil & empty dataDir guards on RunTest, ListTestRuns, SaveScenario, ListScenarios, DeleteScenario.
	var nilMgr *Manager
	if _, err := nilMgr.RunTest(context.Background(), "ws", TestScenario{Steps: []TestStep{{Action: "wait"}}}); err == nil {
		t.Error("expected RunTest nil manager error")
	}
	if _, err := nilMgr.SaveScenario("ws", TestScenario{Name: "X", Steps: []TestStep{{Action: "wait"}}}); err == nil {
		t.Error("expected SaveScenario nil manager error")
	}
	if got := nilMgr.ListScenarios("ws"); len(got) != 0 {
		t.Errorf("expected empty ListScenarios for nil manager, got %+v", got)
	}
	if err := nilMgr.DeleteScenario("ws", "id"); err == nil {
		t.Error("expected DeleteScenario nil manager error")
	}

	noDir := NewManager("")
	defer func() { _ = noDir.Close() }()
	if _, err := noDir.RunTest(context.Background(), "ws", TestScenario{}); err == nil {
		t.Error("expected RunTest empty steps error")
	}
	if got := noDir.ListTestRuns("ws", 5); len(got) != 0 {
		t.Errorf("expected empty ListTestRuns for empty dataDir")
	}
	if _, err := noDir.SaveScenario("ws", TestScenario{Name: "X", Steps: []TestStep{{Action: "wait"}}}); err == nil {
		t.Error("expected SaveScenario empty dataDir error")
	}
	if got := noDir.ListScenarios("ws"); len(got) != 0 {
		t.Errorf("expected empty ListScenarios for empty dataDir")
	}
	if err := noDir.DeleteScenario("ws", "id"); err == nil {
		t.Error("expected DeleteScenario empty dataDir error")
	}

	// Unwritable dataDir errors for persistTestRun & SaveScenario + empty scenario ID in DeleteScenario.
	fileAsDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	badMgr := NewManager(fileAsDir)
	defer func() { _ = badMgr.Close() }()
	if err := badMgr.persistTestRun("ws", TestRunResult{ID: "r1"}); err == nil {
		t.Error("expected persistTestRun error for unwritable dataDir")
	}
	if _, err := badMgr.SaveScenario("ws", TestScenario{Name: "X", Steps: []TestStep{{Action: "wait"}}}); err == nil {
		t.Error("expected SaveScenario error for unwritable dataDir")
	}
	if err := badMgr.DeleteScenario("ws", "  "); err == nil {
		t.Error("expected DeleteScenario empty ID error")
	}

	// Persist cap (maxPersistedTestRuns = 30) and corrupt JSON fallbacks.
	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()
	for i := 0; i < maxPersistedTestRuns+5; i++ {
		if err := mgr.persistTestRun("ws-cap", TestRunResult{ID: fmt.Sprintf("bt-%d", i)}); err != nil {
			t.Fatalf("persistTestRun(%d) failed: %v", i, err)
		}
	}
	capped := mgr.ListTestRuns("ws-cap", 0)
	if len(capped) != maxPersistedTestRuns || capped[0].ID != fmt.Sprintf("bt-%d", maxPersistedTestRuns+4) {
		t.Errorf("unexpected capped runs: len=%d first=%v", len(capped), capped)
	}

	if err := os.WriteFile(mgr.testRunsPath("ws-corrupt"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := mgr.ListTestRuns("ws-corrupt", 5); len(got) != 0 {
		t.Errorf("expected empty runs on corrupt JSON, got %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "browser-scenarios"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mgr.scenariosPath("ws-corrupt"), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := mgr.ListScenarios("ws-corrupt"); len(got) != 0 {
		t.Errorf("expected empty scenarios on null JSON, got %+v", got)
	}

	// readRepoScenarios additional branches: name fallback to ID, skip missing both, malformed array, empty array.
	r1 := t.TempDir()
	writeRepoScenariosFile(t, r1, `[{"id":"id-only","steps":[{"action":"wait"}]},{"steps":[{"action":"wait"}]}]`)
	if got := readRepoScenarios(r1); len(got) != 1 || got[0].ID != "id-only" || got[0].Name != "id-only" {
		t.Errorf("unexpected readRepoScenarios name fallback: %+v", got)
	}
	r2 := t.TempDir()
	writeRepoScenariosFile(t, r2, `[bad`)
	if got := readRepoScenarios(r2); got != nil {
		t.Errorf("expected nil for malformed array JSON, got %+v", got)
	}
	r3 := t.TempDir()
	writeRepoScenariosFile(t, r3, `[]`)
	if got := readRepoScenarios(r3); got != nil {
		t.Errorf("expected nil for empty array JSON, got %+v", got)
	}
}

func TestRunTestExecuteStepAllActionsAndAssertionsWithMockCDP(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)

	var (
		mu          sync.Mutex
		evalFn      func(expr string) (any, *cdpError)
		viewportErr *cdpError
		shotErr     *cdpError
		mouseErr    *cdpError
		keyErr      *cdpError
	)

	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		ef := evalFn
		ve := viewportErr
		se := shotErr
		me := mouseErr
		ke := keyErr
		mu.Unlock()

		switch req.Method {
		case "Emulation.setDeviceMetricsOverride":
			if ve != nil {
				return nil, ve, false
			}
			return map[string]any{}, nil, false
		case "Page.navigate":
			_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired"})
			return map[string]any{"frameId": "f1", "loaderId": "l1"}, nil, false
		case "Page.captureScreenshot":
			if se != nil {
				return nil, se, false
			}
			return map[string]any{"data": pngB64}, nil, false
		case "Input.dispatchKeyEvent":
			if ke != nil {
				return nil, ke, false
			}
			return map[string]any{}, nil, false
		case "Input.dispatchMouseEvent":
			if me != nil {
				return nil, me, false
			}
			return map[string]any{}, nil, false
		case "Runtime.evaluate":
			params, _ := req.Params.(map[string]any)
			expr, _ := params["expression"].(string)
			if ef != nil {
				res, err := ef(expr)
				return res, err, false
			}
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
				"ok":            true,
				"found":         true,
				"url":           "http://127.0.0.1:4200/home",
				"title":         "Home",
				"description":   "btn",
				"selectedValue": "pro",
				"selectedText":  "Pro",
				"x":             10.0,
				"y":             10.0,
			}}}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)

	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	attachMockSession(t, mgr, sess)
	defer func() { _ = mgr.Close() }()
	ctx := context.Background()

	// Default RunTest with empty Name & ID and final step = screenshot (skips extra final screenshot).
	mu.Lock()
	evalFn = func(expr string) (any, *cdpError) {
		switch {
		case expr == "location.href":
			return map[string]any{"result": map[string]any{"type": "string", "value": "http://127.0.0.1:4200/home?ok=1"}}, nil
		case strings.Contains(expr, "const sel ="):
			// assertTextWithTimeout expects {found: true}.
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"found": true}}}, nil
		case strings.Contains(expr, "const el = document.querySelector"):
			// WaitFor & assert_not_visible expect boolean true.
			return map[string]any{"result": map[string]any{"type": "boolean", "value": true}}, nil
		case expr == "'hello world'":
			return map[string]any{"result": map[string]any{"type": "string", "value": "hello world"}}, nil
		case expr == "true":
			return map[string]any{"result": map[string]any{"type": "boolean", "value": true}}, nil
		default:
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
				"ok":            true,
				"url":           "http://127.0.0.1:4200/home",
				"title":         "Home",
				"description":   "btn",
				"selectedValue": "pro",
				"selectedText":  "Pro",
				"x":             10.0,
				"y":             10.0,
			}}}, nil
		}
	}
	mu.Unlock()

	passAll, err := mgr.RunTest(ctx, "ws-mock-e2e", TestScenario{
		BaseURL: "http://127.0.0.1:4200",
		Steps: []TestStep{
			{Action: "navigate", Target: "/home"},
			{Action: "wait", Target: "#ready"},
			{Action: "wait", Value: "5"},
			{Action: "click", Target: "#btn"},
			{Action: "type", Target: "#in", Value: "abc"},
			{Action: "press_key", Target: "Enter"},
			{Action: "press_key", Target: "#in", Value: " "},
			{Action: "hover", Target: "#h"},
			{Action: "select_option", Target: "#sel", Value: "pro"},
			{Action: "assert_text", Target: "Welcome"},
			{Action: "assert_text", Target: "#msg", Value: "Welcome"},
			{Action: "assert_selector", Target: "#ready"},
			{Action: "assert_url", Target: "regex:ok=1$"},
			{Action: "assert_url", Value: "re:/home"},
			{Action: "assert_not_visible", Target: "#hidden"},
			{Action: "assert_no_console_errors"},
			{Action: "assert_no_network_errors"},
			{Action: "eval", Target: "true"},
			{Action: "eval", Target: "'hello world'", Value: "world"},
			{Action: "viewport", Target: "1280x720"},
			{Action: "screenshot", Value: "full"},
		},
	})
	if err != nil {
		t.Fatalf("RunTest passAll returned error: %v", err)
	}
	if passAll.ScenarioName != "Browser E2E Test" {
		t.Errorf("expected default ScenarioName, got %q", passAll.ScenarioName)
	}
	if !passAll.Passed || passAll.FailedSteps != 0 {
		t.Fatalf("expected passAll to pass, got steps: %+v", passAll.Steps)
	}

	// Execute failing step branches directly via RunTest (with empty dataDir so screenshot says "Screenshot erstellt").
	mgrNoDir := NewManager("")
	attachMockSession(t, mgrNoDir, sess)
	defer func() { _ = mgrNoDir.Close() }()

	if r := mgrNoDir.executeStep(ctx, 0, "http://127.0.0.1:4200", TestStep{Action: "screenshot"}); !r.Passed || r.Message != "Screenshot erstellt" {
		t.Errorf("unexpected empty-dataDir screenshot step result: %+v", r)
	}

	// Verify assert_no_console_errors and assert_no_network_errors truncation (>3 errors) before RunTest clears logs.
	mgrNoDir.appendConsole(ConsoleEntry{Level: "error", Text: "e1"})
	mgrNoDir.appendConsole(ConsoleEntry{Level: "error", Text: "e2"})
	mgrNoDir.appendConsole(ConsoleEntry{Level: "error", Text: "e3"})
	mgrNoDir.appendConsole(ConsoleEntry{Level: "error", Text: "e4"})
	mgrNoDir.appendNetworkError(NetworkError{URL: "http://app/1", Status: 404})
	mgrNoDir.appendNetworkError(NetworkError{URL: "http://app/2", Status: 0, ErrorText: "ERR_CONN"})
	mgrNoDir.appendNetworkError(NetworkError{URL: "http://app/3", Status: 500})
	mgrNoDir.appendNetworkError(NetworkError{URL: "http://app/4", Status: 502})

	if r := mgrNoDir.executeStep(ctx, 0, "", TestStep{Action: "assert_no_console_errors"}); r.Passed || !strings.Contains(r.Message, "4 Konsolenfehler") {
		t.Errorf("expected 4 console errors failure, got %+v", r)
	}
	if r := mgrNoDir.executeStep(ctx, 1, "", TestStep{Action: "assert_no_network_errors"}); r.Passed || !strings.Contains(r.Message, "4 Netzwerkfehler") {
		t.Errorf("expected 4 network errors failure, got %+v", r)
	}

	mu.Lock()
	evalFn = func(expr string) (any, *cdpError) {
		switch {
		case expr == "location.href":
			return map[string]any{"result": map[string]any{"type": "string", "value": "http://127.0.0.1:4200/other"}}, nil
		case expr == "false":
			return map[string]any{"result": map[string]any{"type": "boolean", "value": false}}, nil
		case expr == "throw 1":
			return nil, &cdpError{Code: -1, Message: "js fail"}
		case expr == "'abc'":
			return map[string]any{"result": map[string]any{"type": "string", "value": "abc"}}, nil
		case strings.Contains(expr, "const sel ="):
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"found": false, "reason": "selector not found"}}}, nil
		case strings.Contains(expr, "const el = document.querySelector"):
			return map[string]any{"result": map[string]any{"type": "boolean", "value": false}}, nil
		default:
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"ok": false, "error": "step boom"}}}, nil
		}
	}
	viewportErr = &cdpError{Code: -1, Message: "vp fail"}
	shotErr = &cdpError{Code: -1, Message: "shot fail"}
	mouseErr = &cdpError{Code: -1, Message: "mouse fail"}
	keyErr = &cdpError{Code: -1, Message: "key fail"}
	mu.Unlock()

	failCases := []TestStep{
		{Action: "navigate", Target: ""},
		{Action: "navigate", Target: "file:///etc/passwd"},
		{Action: "wait", Target: "#missing", TimeoutMs: 10},
		{Action: "click", Target: "#b"},
		{Action: "type", Target: "#i", Value: "x"},
		{Action: "press_key", Target: "Enter"},
		{Action: "hover", Target: "#h"},
		{Action: "select_option", Target: "#s", Value: "v"},
		{Action: "assert_text"},
		{Action: "assert_text", Target: "#x", Value: "missing", TimeoutMs: 10},
		{Action: "assert_selector"},
		{Action: "assert_selector", Target: "#missing", TimeoutMs: 10},
		{Action: "assert_url"},
		{Action: "assert_url", Value: "regex:[invalid"},
		{Action: "assert_url", Value: "re:[invalid"},
		{Action: "assert_url", Value: "/expected", TimeoutMs: 10},
		{Action: "assert_not_visible"},
		{Action: "assert_not_visible", Target: "#visible", TimeoutMs: 10},
		{Action: "screenshot"},
		{Action: "eval"},
		{Action: "eval", Target: "throw 1"},
		{Action: "eval", Target: "false"},
		{Action: "eval", Target: "'abc'", Value: "xyz"},
		{Action: "viewport", Value: "bad"},
		{Action: "viewport", Value: "800x600"},
		{Action: "unknown_action"},
	}

	failRun, err := mgrNoDir.RunTest(ctx, "ws-fail", TestScenario{
		ID:      "id-fallback-name",
		BaseURL: "",
		Steps:   failCases,
	})
	if err != nil {
		t.Fatalf("RunTest failRun error: %v", err)
	}
	if failRun.ScenarioName != "id-fallback-name" || failRun.Passed || failRun.FailedSteps != len(failCases) {
		t.Errorf("unexpected failRun summary: name=%q passed=%v failed=%d/%d", failRun.ScenarioName, failRun.Passed, failRun.FailedSteps, len(failCases))
	}

	// RunTest SetViewport error before steps execute.
	if _, err := mgrNoDir.RunTest(ctx, "ws-vp-err", TestScenario{
		ViewportWidth:  800,
		ViewportHeight: 600,
		Steps:          []TestStep{{Action: "wait", TimeoutMs: 5}},
	}); err == nil {
		t.Error("expected RunTest SetViewport error")
	}

	// RunTest EnsureStarted error when no live session and browser binary fails immediately.
	if runtime.GOOS != "windows" {
		failScript := writeFakeShellScript(t, "chrome-run-fail", "exit 1")
		t.Setenv("ZENIT_BROWSER_BIN", failScript)
		mgrNoSess := NewManager("")
		defer func() { _ = mgrNoSess.Close() }()
		if _, err := mgrNoSess.RunTest(ctx, "ws-no-sess", TestScenario{Steps: []TestStep{{Action: "wait", TimeoutMs: 5}}}); err == nil {
			t.Error("expected RunTest EnsureStarted error")
		}
	}

	// Canceled ctx branches inside wait (default 500ms), assert* timeouts, and RunTest loop break.
	cCtx, cCancel := context.WithCancel(context.Background())
	tCancel := time.AfterFunc(25*time.Millisecond, cCancel)
	if r := mgrNoDir.executeStep(cCtx, 0, "", TestStep{Action: "wait"}); r.Passed {
		t.Error("expected default wait step to fail on canceled ctx")
	}
	tCancel.Stop()
	cCancel()

	// RunTest loop breaks when ctx is already canceled.
	doneCtx, doneCancel := context.WithCancel(context.Background())
	doneCancel()
	canceledRun, err := mgrNoDir.RunTest(doneCtx, "ws-canceled", TestScenario{
		Steps: []TestStep{
			{Action: "wait", TimeoutMs: 100},
			{Action: "wait", TimeoutMs: 100},
		},
	})
	if err != nil || canceledRun.Passed || canceledRun.TotalSteps != 1 || !strings.Contains(canceledRun.Steps[0].Message, "canceled:") {
		t.Errorf("unexpected canceledRun: err=%v run=%+v", err, canceledRun)
	}

	// assertTextWithTimeout without reason, eval errors, and ctx.Done() during poll sleeps.
	mu.Lock()
	evalFn = func(expr string) (any, *cdpError) {
		if strings.Contains(expr, "const sel =") {
			return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"found": false}}}, nil
		}
		if expr == "location.href" {
			return map[string]any{"result": map[string]any{"type": "string", "value": "http://app/a"}}, nil
		}
		return map[string]any{"result": map[string]any{"type": "boolean", "value": false}}, nil
	}
	mu.Unlock()
	if err := mgrNoDir.assertTextWithTimeout(ctx, "", "nope", 10); err == nil || strings.Contains(err.Error(), "selector not found") {
		t.Errorf("expected assertTextWithTimeout error without reason, got %v", err)
	}
	for _, fn := range []func(context.Context) error{
		func(c context.Context) error { return mgrNoDir.assertTextWithTimeout(c, "", "nope", 5000) },
		func(c context.Context) error {
			_, e := mgrNoDir.assertURLWithTimeout(c, "/missing", 5000)
			return e
		},
		func(c context.Context) error { return mgrNoDir.assertNotVisibleWithTimeout(c, "#vis", 5000) },
	} {
		pc, pcancel := context.WithCancel(context.Background())
		pt := time.AfterFunc(20*time.Millisecond, pcancel)
		if err := fn(pc); err == nil {
			t.Error("expected assertion helper to return ctx cancel error")
		}
		pt.Stop()
		pcancel()
	}

	mu.Lock()
	evalFn = func(string) (any, *cdpError) { return nil, &cdpError{Code: -1, Message: "eval err"} }
	mu.Unlock()
	if err := mgrNoDir.assertTextWithTimeout(ctx, "#x", "y", 50); err == nil {
		t.Error("expected assertTextWithTimeout eval error")
	}
	if _, err := mgrNoDir.assertURLWithTimeout(ctx, "/y", 50); err == nil {
		t.Error("expected assertURLWithTimeout eval error")
	}
	if err := mgrNoDir.assertNotVisibleWithTimeout(ctx, "#x", 50); err == nil {
		t.Error("expected assertNotVisibleWithTimeout eval error")
	}
}
