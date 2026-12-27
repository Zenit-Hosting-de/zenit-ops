package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type mockCDPHandler func(conn *websocket.Conn, req cdpRequest) (result any, cdpErr *cdpError, skip bool)

func newMockCDPSession(t *testing.T, handler mockCDPHandler, onEvent func(*cdpSession, string, json.RawMessage)) *cdpSession {
	t.Helper()

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			res, cErr, skip := handler(conn, req)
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
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial mock CDP ws: %v", err)
	}

	sess := &cdpSession{
		ws:          wsConn,
		onEvent:     onEvent,
		pending:     make(map[int64]chan cdpMessage),
		loadWaiters: make(map[chan struct{}]struct{}),
		done:        make(chan struct{}),
	}
	go sess.readLoop()
	t.Cleanup(func() { _ = sess.close() })
	return sess
}

func TestFindBrowserBinaryAndIsExecutableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX executable permission bits")
	}

	dir := t.TempDir()
	nonExec := filepath.Join(dir, "not-exec")
	if err := os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	execFile := filepath.Join(dir, "fake-chrome")
	if err := os.WriteFile(execFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if isExecutableFile(filepath.Join(dir, "missing")) {
		t.Error("expected missing file to return false")
	}
	if isExecutableFile(dir) {
		t.Error("expected directory to return false")
	}
	if isExecutableFile(nonExec) {
		t.Error("expected non-executable file to return false")
	}
	if !isExecutableFile(execFile) {
		t.Error("expected executable file to return true")
	}

	t.Setenv("ZENIT_BROWSER_BIN", execFile)
	if got := FindBrowserBinary(); got != execFile {
		t.Errorf("FindBrowserBinary() = %q, want %q", got, execFile)
	}

	t.Setenv("PATH", dir)
	t.Setenv("ZENIT_BROWSER_BIN", "fake-chrome")
	if got := FindBrowserBinary(); got != execFile {
		t.Errorf("FindBrowserBinary() via LookPath = %q, want %q", got, execFile)
	}

	// Unusable ZENIT_BROWSER_BIN falls through without returning the bogus path.
	bogus := filepath.Join(dir, "does-not-exist-browser")
	t.Setenv("ZENIT_BROWSER_BIN", bogus)
	t.Setenv("PATH", t.TempDir())
	if got := FindBrowserBinary(); got == bogus {
		t.Errorf("FindBrowserBinary() should not return non-existent ZENIT_BROWSER_BIN %q", bogus)
	}
}

func TestParseCDPKeySpec(t *testing.T) {
	tests := []struct {
		raw  string
		want cdpKeySpec
	}{
		{"Enter", cdpKeySpec{key: "Enter", code: "Enter", text: "\r", vk: 13}},
		{"return", cdpKeySpec{key: "Enter", code: "Enter", text: "\r", vk: 13}},
		{"Ctrl+Shift+Tab", cdpKeySpec{key: "Tab", code: "Tab", vk: 9, modifiers: 2 | 8}},
		{"Option+Meta+esc", cdpKeySpec{key: "Escape", code: "Escape", vk: 27, modifiers: 1 | 4}},
		{"Command+Backspace", cdpKeySpec{key: "Backspace", code: "Backspace", vk: 8, modifiers: 4}},
		{"Super+del", cdpKeySpec{key: "Delete", code: "Delete", vk: 46, modifiers: 4}},
		{" ", cdpKeySpec{key: " ", code: "Space", text: " ", vk: 32}},
		{"Alt+space", cdpKeySpec{key: " ", code: "Space", text: " ", vk: 32, modifiers: 1}},
		{"up", cdpKeySpec{key: "ArrowUp", code: "ArrowUp", vk: 38}},
		{"ArrowDown", cdpKeySpec{key: "ArrowDown", code: "ArrowDown", vk: 40}},
		{"left", cdpKeySpec{key: "ArrowLeft", code: "ArrowLeft", vk: 37}},
		{"right", cdpKeySpec{key: "ArrowRight", code: "ArrowRight", vk: 39}},
		{"home", cdpKeySpec{key: "Home", code: "Home", vk: 36}},
		{"end", cdpKeySpec{key: "End", code: "End", vk: 35}},
		{"pageup", cdpKeySpec{key: "PageUp", code: "PageUp", vk: 33}},
		{"pagedown", cdpKeySpec{key: "PageDown", code: "PageDown", vk: 34}},
		{"f1", cdpKeySpec{key: "F1", code: "F1", vk: 112}},
		{"F12", cdpKeySpec{key: "F12", code: "F12", vk: 123}},
		{"Control+a", cdpKeySpec{key: "a", code: "KeyA", text: "a", vk: 'A', modifiers: 2}},
		{"Z", cdpKeySpec{key: "Z", code: "KeyZ", text: "Z", vk: 'Z', modifiers: 8}},
		{"7", cdpKeySpec{key: "7", code: "Digit7", text: "7", vk: '7'}},
		{"/", cdpKeySpec{key: "/", code: "", text: "/"}},
		{"f13", cdpKeySpec{key: "f13", code: "f13"}},
		{"Ctrl+f0", cdpKeySpec{key: "f0", code: "f0", modifiers: 2}},
		{"CustomKey", cdpKeySpec{key: "CustomKey", code: "CustomKey"}},
	}

	for _, tc := range tests {
		got := parseCDPKeySpec(tc.raw)
		if got != tc.want {
			t.Errorf("parseCDPKeySpec(%q) = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
}

func TestIsTextualErrorMimeAndTruncateUTF8Bytes(t *testing.T) {
	mimeTests := []struct {
		mime string
		want bool
	}{
		{"", true},
		{"text/plain; charset=utf-8", true},
		{"TEXT/HTML", true},
		{"application/json", true},
		{"application/problem+json", true},
		{"application/xml", true},
		{"application/xhtml+xml", true},
		{"application/javascript", true},
		{"application/ecmascript", true},
		{"application/x-www-form-urlencoded", true},
		{"application/graphql-response+json", true},
		{"application/vnd.api+json", true},
		{"application/svg+xml", true},
		{"image/png", false},
		{"application/octet-stream", false},
		{"video/mp4", false},
	}
	for _, tc := range mimeTests {
		if got := isTextualErrorMime(tc.mime); got != tc.want {
			t.Errorf("isTextualErrorMime(%q) = %v, want %v", tc.mime, got, tc.want)
		}
	}

	truncTests := []struct {
		s        string
		maxBytes int
		want     string
	}{
		{"hello", 0, "hello"},
		{"hello", -3, "hello"},
		{"hello", 5, "hello"},
		{"hello", 3, "hel"},
		{"😀a", 4, "…"},
		{"a😀x", 5, "a…"},
		{"abcdef", 5, "ab…"},
		{"ééé", 6, "ééé"},
		{"ééé", 5, "é…"},
	}
	for _, tc := range truncTests {
		if got := truncateUTF8Bytes(tc.s, tc.maxBytes); got != tc.want {
			t.Errorf("truncateUTF8Bytes(%q, %d) = %q, want %q", tc.s, tc.maxBytes, got, tc.want)
		}
	}
}

func TestParseShotFileNameAndPruneScreenshotsEdgeCases(t *testing.T) {
	if ts, seq := parseShotFileName("other.png"); ts != 0 || seq != 0 {
		t.Errorf("parseShotFileName(other.png) = (%d,%d), want (0,0)", ts, seq)
	}
	if ts, seq := parseShotFileName("shot-onlyone.png"); ts != 0 || seq != 0 {
		t.Errorf("parseShotFileName(shot-onlyone.png) = (%d,%d), want (0,0)", ts, seq)
	}
	if ts, seq := parseShotFileName("shot-1700000000000-000042.png"); ts != 1700000000000 || seq != 42 {
		t.Errorf("parseShotFileName valid = (%d,%d), want (1700000000000,42)", ts, seq)
	}

	// Non-positive maxKeep and nonexistent dir should be safe no-ops.
	pruneScreenshots(filepath.Join(t.TempDir(), "missing"), 5)

	dir := t.TempDir()
	pruneScreenshots(dir, 0)

	// Subdir and non-PNG file must be ignored; identical modTimes tie-break by ts, seq, then name.
	if err := os.Mkdir(filepath.Join(dir, "subdir.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	sameTime := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	files := []string{
		"shot-200-000002.png",
		"shot-200-000001.png",
		"shot-100-000099.png",
		"other-b.png",
		"other-a.png",
	}
	for _, name := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, sameTime, sameTime); err != nil {
			t.Fatal(err)
		}
	}

	pruneScreenshots(dir, 2)

	for _, keep := range []string{"shot-200-000002.png", "shot-200-000001.png", "subdir.png", "notes.txt"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Errorf("expected %s to be kept: %v", keep, err)
		}
	}
	for _, drop := range []string{"shot-100-000099.png", "other-b.png", "other-a.png"} {
		if _, err := os.Stat(filepath.Join(dir, drop)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be pruned", drop)
		}
	}
}

func TestBrowserURLAndSelfTargetHelpers(t *testing.T) {
	RegisterSelfListenAddr("")
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	// Duplicate registration and nil Manager SetSelfListenAddr must be safe.
	RegisterSelfListenAddr("10.0.0.5:8888")
	RegisterSelfListenAddr("10.0.0.5:8888")
	browserSelfListenMu.RLock()
	gotLen := len(browserSelfListenAddrs)
	browserSelfListenMu.RUnlock()
	if gotLen != 1 {
		t.Fatalf("expected 1 registered self listen addr after duplicate, got %d", gotLen)
	}
	var nilMgr *Manager
	nilMgr.SetSelfListenAddr("127.0.0.1:9999")

	if got := browserNormalizeHost(" [::1] "); got != "::1" {
		t.Errorf("browserNormalizeHost = %q, want ::1", got)
	}
	if got := browserNormalizeHost("Example.COM..."); got != "example.com" {
		t.Errorf("browserNormalizeHost = %q, want example.com", got)
	}

	uHTTP, _ := url.Parse("http://example.com/a")
	uHTTPS, _ := url.Parse("https://example.com/a")
	uPort, _ := url.Parse("https://example.com:8443/a")
	if got := browserEffectivePort(uHTTP); got != "80" {
		t.Errorf("browserEffectivePort(http) = %q, want 80", got)
	}
	if got := browserEffectivePort(uHTTPS); got != "443" {
		t.Errorf("browserEffectivePort(https) = %q, want 443", got)
	}
	if got := browserEffectivePort(uPort); got != "8443" {
		t.Errorf("browserEffectivePort(8443) = %q, want 8443", got)
	}

	for _, h := range []string{"metadata.google.internal", "metadata.goog", "instance-data", "[::ffff:169.254.169.254]", "100.100.100.200"} {
		if !browserIsBlockedMetadataHost(h) {
			t.Errorf("expected metadata host %q to be blocked", h)
		}
	}
	if browserIsBlockedMetadataHost("example.com") {
		t.Error("expected example.com not to be blocked")
	}
	if browserIsBlockedMetadataAddr(netip.Addr{}) {
		t.Error("expected invalid netip.Addr not to be blocked")
	}
	if !browserIsBlockedMetadataAddr(netip.MustParseAddr("ff02::1")) {
		t.Error("expected link-local multicast ff02::1 to be blocked")
	}
	if browserIsBlockedMetadataAddr(netip.MustParseAddr("1.1.1.1")) {
		t.Error("expected 1.1.1.1 not to be blocked")
	}

	for _, h := range []string{"127.0.0.1", "127.0.0.2", "localhost", "::1", "0.0.0.0", "::", "::ffff:127.0.0.1"} {
		if !browserIsLoopbackOrUnspecified(h) {
			t.Errorf("expected %q to be loopback/unspecified", h)
		}
	}
	for _, h := range []string{"8.8.8.8", "example.com"} {
		if browserIsLoopbackOrUnspecified(h) {
			t.Errorf("expected %q not to be loopback/unspecified", h)
		}
	}

	specTests := []struct {
		spec, wantHost, wantPort string
	}{
		{"", "", ""},
		{"http://Example.COM:8080/x", "example.com", "8080"},
		{"https://example.com", "example.com", "443"},
		{":3333", "", "3333"},
		{"127.0.0.1:9000", "127.0.0.1", "9000"},
		{"[::1]:9001", "::1", "9001"},
		{"4567", "", "4567"},
		{"Example.COM", "example.com", ""},
	}
	for _, tc := range specTests {
		h, p := browserParseHostPortSpec(tc.spec)
		if h != tc.wantHost || p != tc.wantPort {
			t.Errorf("browserParseHostPortSpec(%q) = (%q,%q), want (%q,%q)", tc.spec, h, p, tc.wantHost, tc.wantPort)
		}
	}

	// isSelfPort / isSelfTarget across env vars, instance addr, and registered addr.
	mgr := NewManager("")
	t.Cleanup(func() { _ = mgr.Close() })
	if mgr.isSelfPort("") {
		t.Error("expected empty port not to match self port")
	}
	if !mgr.isSelfTarget("10.0.0.5", "8888") {
		t.Error("expected registered non-loopback self target 10.0.0.5:8888 to match")
	}
	if mgr.isSelfTarget("", "8888") || mgr.isSelfTarget("10.0.0.5", "") {
		t.Error("expected empty host or port not to match self target")
	}
	mgr.SetSelfListenAddr("192.168.1.50:7777")
	if !mgr.isSelfTarget("192.168.1.50", "7777") {
		t.Error("expected instance non-loopback self target to match")
	}
	if !mgr.isSelfPort("7777") {
		t.Error("expected instance port 7777 to match")
	}

	t.Setenv("ZENIT_OPS_PORT", "6111")
	t.Setenv("ZENIT_OPS_URL", "https://ops.local:6222")
	if !nilMgr.isSelfPort("6111") || !nilMgr.isSelfPort("6222") {
		t.Error("expected ZENIT_OPS_PORT and ZENIT_OPS_URL ports to match")
	}
	if nilMgr.isSelfPort("3333") {
		t.Error("expected fallback port 3333 not to match when explicit env ports are set")
	}

	// validateNavigationURL edge cases (parse error, empty host, nil ctx).
	if _, err := mgr.validateNavigationURL(context.Background(), "://bad"); err == nil {
		t.Error("expected parse error for invalid URL")
	}
	if _, err := mgr.validateNavigationURL(context.Background(), "http:///nohost"); err == nil {
		t.Error("expected error for empty host")
	}
	// Pass nil context with IP literal and DNS hostname (canceled context via background? use nil for branch coverage).
	//nolint:staticcheck // intentionally testing nil context fallback
	if _, err := mgr.validateNavigationURL(nil, "http://127.0.0.1:4200/"); err != nil {
		t.Errorf("expected loopback IP with nil ctx to succeed, got %v", err)
	}
	//nolint:staticcheck // intentionally testing nil context fallback
	if _, err := mgr.validateNavigationURL(nil, "http://localhost.invalid:4200/"); err != nil {
		t.Errorf("expected unresolved host to pass best-effort DNS check, got %v", err)
	}
}

func TestRingBuffersWaitPendingAndHandleCDPEvent(t *testing.T) {
	mgr := NewManager("")
	t.Cleanup(func() { _ = mgr.Close() })

	// Overflow both ring buffers beyond maxLogEntries.
	for i := 0; i < maxLogEntries+10; i++ {
		mgr.appendConsole(ConsoleEntry{Level: "log", Text: fmt.Sprintf("c-%d", i)})
		mgr.appendNetworkError(NetworkError{URL: fmt.Sprintf("http://example.com/%d", i), Status: 500})
	}
	logs := mgr.ConsoleLogs()
	if len(logs) != maxLogEntries || logs[0].Text != "c-10" || logs[len(logs)-1].Text != fmt.Sprintf("c-%d", maxLogEntries+9) {
		t.Fatalf("unexpected console ring buffer: len=%d first=%q last=%q", len(logs), logs[0].Text, logs[len(logs)-1].Text)
	}
	netErrs := mgr.NetworkErrors()
	if len(netErrs) != maxLogEntries || netErrs[0].URL != "http://example.com/10" {
		t.Fatalf("unexpected network error ring buffer: len=%d first=%q", len(netErrs), netErrs[0].URL)
	}

	// waitPendingErrorBodies nil, idle, timeout, and canceled ctx branches.
	var nilMgr *Manager
	nilMgr.waitPendingErrorBodies(context.Background(), 5*time.Millisecond)
	mgr.waitPendingErrorBodies(context.Background(), 5*time.Millisecond)

	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	mgr.waitPendingErrorBodies(context.Background(), 10*time.Millisecond)
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	mgr.waitPendingErrorBodies(cCtx, 5*time.Second)
	mgr.errBodyWG.Done()
	mgr.pendingBodies.Add(-1)

	mgr.ClearLogs()

	// Runtime.consoleAPICalled: invalid JSON ignored.
	mgr.handleCDPEvent(nil, "Runtime.consoleAPICalled", json.RawMessage(`{bad`))
	// All arg variants & level normalization & stackTrace.
	mgr.handleCDPEvent(nil, "Runtime.consoleAPICalled", json.RawMessage(`{
		"type":"warning",
		"args":[
			{"type":"string","value":"hello"},
			{"type":"number","value":42},
			{"type":"object","description":"MyObj"},
			{"type":"number","unserializableValue":"NaN"},
			{"type":"undefined"}
		],
		"stackTrace":{"callFrames":[{"url":"http://app/main.js","lineNumber":9}]}
	}`))
	mgr.handleCDPEvent(nil, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"assert","args":[{"type":"string","value":"fail"}]}`))
	mgr.handleCDPEvent(nil, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"info","args":[{"type":"string","value":"i"}]}`))
	mgr.handleCDPEvent(nil, "Runtime.consoleAPICalled", json.RawMessage(`{"type":"table","args":[{"type":"string","value":"t"}]}`))

	// Runtime.exceptionThrown: invalid JSON, with and without exception.description.
	mgr.handleCDPEvent(nil, "Runtime.exceptionThrown", json.RawMessage(`{bad`))
	mgr.handleCDPEvent(nil, "Runtime.exceptionThrown", json.RawMessage(`{"exceptionDetails":{"text":"Uncaught","url":"http://app/a.js","lineNumber":2,"exception":{"description":"TypeError: boom"}}}`))
	mgr.handleCDPEvent(nil, "Runtime.exceptionThrown", json.RawMessage(`{"exceptionDetails":{"text":"FallbackText","url":"http://app/b.js","lineNumber":4}}`))

	logs = mgr.ConsoleLogs()
	if len(logs) != 6 {
		t.Fatalf("expected 6 console entries, got %d: %+v", len(logs), logs)
	}
	if logs[0].Level != "warn" || logs[0].Text != "hello 42 MyObj NaN undefined" || logs[0].URL != "http://app/main.js" || logs[0].Line != 10 {
		t.Errorf("unexpected warning console entry: %+v", logs[0])
	}
	if logs[1].Level != "error" || logs[2].Level != "info" || logs[3].Level != "log" {
		t.Errorf("unexpected normalized levels: %s, %s, %s", logs[1].Level, logs[2].Level, logs[3].Level)
	}
	if logs[4].Text != "TypeError: boom" || logs[4].Line != 3 || logs[5].Text != "FallbackText" || logs[5].Line != 5 {
		t.Errorf("unexpected exception entries: %+v, %+v", logs[4], logs[5])
	}

	// Network.requestWillBeSent: invalid JSON, empty requestId, overflow reset.
	mgr.handleCDPEvent(nil, "Network.requestWillBeSent", json.RawMessage(`{bad`))
	mgr.handleCDPEvent(nil, "Network.requestWillBeSent", json.RawMessage(`{"requestId":""}`))
	for i := 0; i < maxTrackedRequests+1; i++ {
		mgr.handleCDPEvent(nil, "Network.requestWillBeSent", json.RawMessage(fmt.Sprintf(
			`{"requestId":"r-%d","type":"Fetch","request":{"url":"http://app/%d","method":"POST"}}`, i, i,
		)))
	}
	mgr.stateMu.RLock()
	reqMetaLen := len(mgr.reqMeta)
	mgr.stateMu.RUnlock()
	if reqMetaLen != 1 {
		t.Errorf("expected reqMeta reset to 1 after overflow, got %d", reqMetaLen)
	}

	// Network.responseReceived: invalid JSON, docStatus, fallback URL/type, textual vs non-textual, pending overflow.
	mgr.handleCDPEvent(nil, "Network.responseReceived", json.RawMessage(`{bad`))
	lastID := fmt.Sprintf("r-%d", maxTrackedRequests)
	mgr.handleCDPEvent(nil, "Network.responseReceived", json.RawMessage(fmt.Sprintf(
		`{"requestId":"%s","type":"Document","response":{"status":200}}`, lastID,
	)))
	mgr.handleCDPEvent(nil, "Network.responseReceived", json.RawMessage(fmt.Sprintf(
		`{"requestId":"%s","type":"","response":{"url":"","status":502,"statusText":"Bad Gateway","mimeType":"application/json"}}`, lastID,
	)))
	mgr.handleCDPEvent(nil, "Network.responseReceived", json.RawMessage(`{"requestId":"bin-1","type":"Image","response":{"url":"http://app/a.png","status":404,"mimeType":"image/png"}}`))

	mgr.stateMu.Lock()
	mgr.pendingErrBodies = nil
	mgr.stateMu.Unlock()
	mgr.handleCDPEvent(nil, "Network.responseReceived", json.RawMessage(`{"requestId":"reset-1","type":"Fetch","response":{"url":"http://app/r","status":500,"mimeType":"text/plain"}}`))

	// Network.loadingFinished: invalid JSON, empty id, missing id, present id with nil sess.
	mgr.handleCDPEvent(nil, "Network.loadingFinished", json.RawMessage(`{bad`))
	mgr.handleCDPEvent(nil, "Network.loadingFinished", json.RawMessage(`{"requestId":""}`))
	mgr.handleCDPEvent(nil, "Network.loadingFinished", json.RawMessage(`{"requestId":"unknown"}`))
	mgr.handleCDPEvent(nil, "Network.loadingFinished", json.RawMessage(`{"requestId":"reset-1"}`))

	// Network.loadingFailed: invalid JSON, canceled, fallback type.
	mgr.handleCDPEvent(nil, "Network.loadingFailed", json.RawMessage(`{bad`))
	mgr.handleCDPEvent(nil, "Network.loadingFailed", json.RawMessage(fmt.Sprintf(`{"requestId":"%s","canceled":true,"errorText":"aborted"}`, lastID)))
	mgr.handleCDPEvent(nil, "Network.loadingFailed", json.RawMessage(fmt.Sprintf(`{"requestId":"%s","type":"","errorText":"ERR_FAILED"}`, lastID)))

	netErrs = mgr.NetworkErrors()
	if len(netErrs) != 4 {
		t.Fatalf("expected 4 network errors, got %d: %+v", len(netErrs), netErrs)
	}
	if netErrs[0].URL != fmt.Sprintf("http://app/%d", maxTrackedRequests) || netErrs[0].ResourceType != "Fetch" || netErrs[0].Method != "POST" {
		t.Errorf("expected fallback metadata on responseReceived error, got %+v", netErrs[0])
	}
	if netErrs[3].ResourceType != "Fetch" || netErrs[3].ErrorText != "ERR_FAILED" {
		t.Errorf("expected fallback metadata on loadingFailed error, got %+v", netErrs[3])
	}
}

func TestDiscoverPageTargetWS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[
			{"type":"service_worker","webSocketDebuggerUrl":"ws://127.0.0.1/sw"},
			{"type":"page","webSocketDebuggerUrl":"ws://127.0.0.1/page1"}
		]`))
	}))
	t.Cleanup(srv.Close)

	host := strings.TrimPrefix(srv.URL, "http://")
	got, err := discoverPageTargetWS(context.Background(), host)
	if err != nil || got != "ws://127.0.0.1/page1" {
		t.Fatalf("discoverPageTargetWS() = (%q, %v), want ws://127.0.0.1/page1", got, err)
	}

	emptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(emptySrv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := discoverPageTargetWS(ctx, strings.TrimPrefix(emptySrv.URL, "http://")); err == nil {
		t.Error("expected context timeout error when no page target exists")
	}
}

func TestCDPSessionAndFetchErrorResponseBody(t *testing.T) {
	var events []string
	var evMu sync.Mutex

	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		switch req.Method {
		case "Echo":
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`not-json`))
			_ = conn.WriteJSON(map[string]any{"id": 99999, "result": map[string]any{}})
			_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired"})
			_ = conn.WriteJSON(map[string]any{"method": "Custom.event", "params": map[string]any{"ok": true}})
			return map[string]any{"ok": true}, nil, false
		case "Fail":
			return nil, &cdpError{Code: -32000, Message: "boom"}, false
		case "Hang":
			return nil, nil, true
		case "Network.getResponseBody":
			params, _ := req.Params.(map[string]any)
			switch params["requestId"] {
			case "plain":
				return map[string]any{"body": "plain-err"}, nil, false
			case "b64ok":
				return map[string]any{"body": base64.StdEncoding.EncodeToString([]byte("b64-err")), "base64Encoded": true}, nil, false
			case "b64bad":
				return map[string]any{"body": "!!!invalid!!!", "base64Encoded": true}, nil, false
			case "b64nul":
				return map[string]any{"body": base64.StdEncoding.EncodeToString([]byte("a\x00b")), "base64Encoded": true}, nil, false
			case "plainnul":
				return map[string]any{"body": "a\x00b"}, nil, false
			case "empty":
				return map[string]any{"body": ""}, nil, false
			case "badjson":
				return "not-an-object", nil, false
			case "cdperr":
				return nil, &cdpError{Code: -1, Message: "gone"}, false
			}
		}
		return map[string]any{}, nil, false
	}, func(_ *cdpSession, method string, _ json.RawMessage) {
		evMu.Lock()
		events = append(events, method)
		evMu.Unlock()
	})

	waiter := sess.addLoadWaiter()
	defer sess.removeLoadWaiter(waiter)
	// Double notify should not block on buffered channel of size 1.
	sess.notifyLoadWaiters()
	<-waiter

	if _, err := sess.call(context.Background(), "Echo", nil); err != nil {
		t.Fatalf("Echo call failed: %v", err)
	}
	<-waiter

	evMu.Lock()
	evCopy := append([]string(nil), events...)
	evMu.Unlock()
	if len(evCopy) < 2 {
		t.Errorf("expected loadEventFired and Custom.event callbacks, got %v", evCopy)
	}

	if _, err := sess.call(context.Background(), "Fail", nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("expected CDP error boom, got %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := sess.call(ctx, "Hang", nil); err == nil {
		t.Error("expected context deadline error for hanging call")
	}

	mgr := NewManager("")
	t.Cleanup(func() { _ = mgr.Close() })

	cases := []struct {
		reqID    string
		wantBody string
	}{
		{"plain", "plain-err"},
		{"b64ok", "b64-err"},
		{"b64bad", ""},
		{"b64nul", ""},
		{"plainnul", ""},
		{"empty", ""},
		{"badjson", ""},
		{"cdperr", ""},
	}
	for _, tc := range cases {
		seq := mgr.appendNetworkError(NetworkError{URL: "http://app/" + tc.reqID, Status: 500})
		mgr.pendingBodies.Add(1)
		mgr.errBodyWG.Add(1)
		mgr.fetchErrorResponseBody(sess, tc.reqID, seq)
	}
	// nil sess and empty requestID guards.
	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	mgr.fetchErrorResponseBody(nil, "x", 999)
	mgr.pendingBodies.Add(1)
	mgr.errBodyWG.Add(1)
	mgr.fetchErrorResponseBody(sess, "", 999)

	errs := mgr.NetworkErrors()
	for i, tc := range cases {
		if errs[i].ResponseBody != tc.wantBody {
			t.Errorf("fetchErrorResponseBody(%q) body = %q, want %q", tc.reqID, errs[i].ResponseBody, tc.wantBody)
		}
	}

	// Idempotent close and closed-session call guard.
	if err := sess.close(); err != nil {
		t.Errorf("first close error: %v", err)
	}
	if err := sess.close(); err != nil {
		t.Errorf("second close error: %v", err)
	}
	if _, err := sess.call(context.Background(), "Echo", nil); err == nil {
		t.Error("expected error calling closed session")
	}
}

func TestManagerMethodsWithMockCDPAndAtomicScreenshot(t *testing.T) {
	pngSample := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	pngB64 := base64.StdEncoding.EncodeToString(pngSample)

	var (
		mu             sync.Mutex
		shotMode       = "ok"
		sawBeyondVP    bool
		evalHandler    func(expr string) (any, *cdpError)
		viewportErr    *cdpError
		mouseErr       *cdpError
		navResp        map[string]any
		navTriggerLoad bool
		lastKeyParams  []map[string]any
	)

	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	sess := newMockCDPSession(t, func(conn *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case "Page.captureScreenshot":
			params, _ := req.Params.(map[string]any)
			sawBeyondVP, _ = params["captureBeyondViewport"].(bool)
			switch shotMode {
			case "ok":
				return map[string]any{"data": pngB64}, nil, false
			case "empty":
				return map[string]any{"data": ""}, nil, false
			case "badb64":
				return map[string]any{"data": "%%%"}, nil, false
			default:
				return nil, &cdpError{Code: -1, Message: "shot fail"}, false
			}
		case "Emulation.setDeviceMetricsOverride":
			if viewportErr != nil {
				return nil, viewportErr, false
			}
			return map[string]any{}, nil, false
		case "Page.navigate":
			if navTriggerLoad {
				_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired"})
			}
			return navResp, nil, false
		case "Runtime.evaluate":
			params, _ := req.Params.(map[string]any)
			expr, _ := params["expression"].(string)
			if evalHandler != nil {
				res, err := evalHandler(expr)
				return res, err, false
			}
			return map[string]any{"result": map[string]any{"type": "undefined"}}, nil, false
		case "Input.dispatchKeyEvent":
			params, _ := req.Params.(map[string]any)
			lastKeyParams = append(lastKeyParams, params)
			return map[string]any{}, nil, false
		case "Input.dispatchMouseEvent":
			if mouseErr != nil {
				return nil, mouseErr, false
			}
			return map[string]any{}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)
	mgr.sess = sess
	t.Cleanup(func() { _ = mgr.Close() })

	ctx := context.Background()

	// Screenshot atomic write with 0700 dir and 0600 file perms.
	gotBytes, savedPath, dataURL, err := mgr.Screenshot(ctx, true)
	if err != nil {
		t.Fatalf("Screenshot failed: %v", err)
	}
	if !reflect.DeepEqual(gotBytes, pngSample) || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected screenshot bytes/dataURL")
	}
	mu.Lock()
	gotBeyondVP := sawBeyondVP
	mu.Unlock()
	if !gotBeyondVP {
		t.Error("expected captureBeyondViewport=true for fullPage screenshot")
	}
	if savedPath == "" {
		t.Fatal("expected savedPath to be set")
	}
	if fileData, err := os.ReadFile(savedPath); err != nil || !reflect.DeepEqual(fileData, pngSample) {
		t.Fatalf("saved screenshot mismatch: err=%v len=%d", err, len(fileData))
	}
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(filepath.Dir(savedPath))
		if err != nil {
			t.Fatal(err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Errorf("screenshots dir perm = %o, want 0700", perm)
		}
		fileInfo, err := os.Stat(savedPath)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fileInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("screenshot file perm = %o, want 0600", perm)
		}
	}

	for _, mode := range []string{"empty", "badb64", "err"} {
		mu.Lock()
		shotMode = mode
		mu.Unlock()
		if _, _, _, err := mgr.Screenshot(ctx, false); err == nil {
			t.Errorf("expected Screenshot error for mode %q", mode)
		}
	}

	// SetViewport validation & error.
	if err := mgr.SetViewport(ctx, 50, 500); err == nil {
		t.Error("expected error for viewport < 100")
	}
	mu.Lock()
	viewportErr = &cdpError{Code: -1, Message: "vp fail"}
	mu.Unlock()
	if err := mgr.SetViewport(ctx, 800, 600); err == nil {
		t.Error("expected SetViewport CDP error")
	}
	mu.Lock()
	viewportErr = nil
	mu.Unlock()

	// Eval branches: undefined, description, exception with/without description, unmarshal err, CDP err.
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
	}
	mu.Unlock()
	if v, err := mgr.Eval(ctx, "void 0"); err != nil || v != nil {
		t.Errorf("Eval undefined = (%#v, %v), want (nil, nil)", v, err)
	}
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "description": "Window"}}, nil
	}
	mu.Unlock()
	if v, err := mgr.Eval(ctx, "window"); err != nil || v != "Window" {
		t.Errorf("Eval description = (%#v, %v), want Window", v, err)
	}
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught"}}, nil
	}
	mu.Unlock()
	if _, err := mgr.Eval(ctx, "throw 1"); err == nil || !strings.Contains(err.Error(), "Uncaught") {
		t.Errorf("Eval exception text = %v", err)
	}
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "RefErr"}}}, nil
	}
	mu.Unlock()
	if _, err := mgr.Eval(ctx, "missing"); err == nil || !strings.Contains(err.Error(), "RefErr") {
		t.Errorf("Eval exception description = %v", err)
	}
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return "bad-shape", nil
	}
	mu.Unlock()
	if _, err := mgr.Eval(ctx, "x"); err == nil {
		t.Error("expected Eval unmarshal error")
	}

	// DOMSnapshot normalizes nil slices & default maxChars.
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"url": "http://app/", "title": "T"}}}, nil
	}
	mu.Unlock()
	snap, err := mgr.DOMSnapshot(ctx, 0)
	if err != nil || snap.Headings == nil || snap.Elements == nil {
		t.Fatalf("unexpected DOMSnapshot: (%+v, %v)", snap, err)
	}

	// Click, Type, PressKey, Hover, SelectOption, WaitFor validation & error branches.
	if _, err := mgr.Click(ctx, "  "); err == nil {
		t.Error("expected empty click target error")
	}
	if err := mgr.Type(ctx, " ", "hi", true); err == nil {
		t.Error("expected empty type selector error")
	}
	if err := mgr.PressKey(ctx, "", "   "); err == nil {
		t.Error("expected empty key error")
	}
	if _, err := mgr.Hover(ctx, ""); err == nil {
		t.Error("expected empty hover target error")
	}
	if _, err := mgr.SelectOption(ctx, "", "v"); err == nil {
		t.Error("expected empty select target error")
	}
	if err := mgr.WaitFor(ctx, "", 10); err == nil {
		t.Error("expected empty wait selector error")
	}

	// Unexpected non-map response paths.
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "string", "value": "oops"}}, nil
	}
	mu.Unlock()
	if _, err := mgr.Click(ctx, "#btn"); err == nil {
		t.Error("expected unexpected click response error")
	}
	if err := mgr.Type(ctx, "#in", "a", true); err == nil {
		t.Error("expected unexpected type response error")
	}
	if _, err := mgr.Hover(ctx, "#h"); err == nil {
		t.Error("expected unexpected hover response error")
	}
	if _, err := mgr.SelectOption(ctx, "#s", "v"); err == nil {
		t.Error("expected unexpected select response error")
	}

	// ok=false without message paths.
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"ok": false}}}, nil
	}
	mu.Unlock()
	if _, err := mgr.Click(ctx, "#btn"); err == nil {
		t.Error("expected click ok=false error")
	}
	if err := mgr.Type(ctx, "#in", "a", true); err == nil {
		t.Error("expected type ok=false error")
	}
	if err := mgr.PressKey(ctx, "#in", "Enter"); err == nil {
		t.Error("expected press_key focus ok=false error")
	}
	if _, err := mgr.Hover(ctx, "#h"); err == nil {
		t.Error("expected hover ok=false error")
	}
	if _, err := mgr.SelectOption(ctx, "#s", "v"); err == nil {
		t.Error("expected select ok=false error")
	}

	// Successful PressKey with space key and Ctrl modifier (no text sent on Ctrl).
	mu.Lock()
	lastKeyParams = nil
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"ok": true, "selectedValue": "pro", "selectedText": "Pro", "x": 10, "y": 20, "description": "btn"}}}, nil
	}
	mu.Unlock()
	if err := mgr.PressKey(ctx, "#in", " "); err != nil {
		t.Fatalf("PressKey space failed: %v", err)
	}
	if err := mgr.PressKey(ctx, "", "Ctrl+a"); err != nil {
		t.Fatalf("PressKey Ctrl+a failed: %v", err)
	}
	mu.Lock()
	keyEvents := append([]map[string]any(nil), lastKeyParams...)
	mu.Unlock()
	if len(keyEvents) != 4 {
		t.Fatalf("expected 4 key events, got %d", len(keyEvents))
	}
	if _, hasText := keyEvents[0]["text"]; !hasText {
		t.Error("expected Space keyDown to include text")
	}
	if _, hasText := keyEvents[2]["text"]; hasText {
		t.Error("expected Ctrl+a keyDown to omit text")
	}

	// SelectOption formatting when selectedText != selectedValue vs equal.
	if got, err := mgr.SelectOption(ctx, "#s", "pro"); err != nil || got != "Pro (pro)" {
		t.Errorf("SelectOption = (%q, %v), want Pro (pro)", got, err)
	}
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"ok": true, "selectedValue": "pro", "selectedText": "pro"}}}, nil
	}
	mouseErr = &cdpError{Code: -1, Message: "mouse fail"}
	mu.Unlock()
	if got, err := mgr.SelectOption(ctx, "#s", "pro"); err != nil || got != "pro" {
		t.Errorf("SelectOption equal = (%q, %v), want pro", got, err)
	}
	if _, err := mgr.Hover(ctx, "#h"); err == nil {
		t.Error("expected Hover mouseMoved error")
	}

	// WaitFor timeout branch.
	mu.Lock()
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "boolean", "value": false}}, nil
	}
	mu.Unlock()
	if err := mgr.WaitFor(ctx, "#never", 10); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("expected WaitFor timeout error, got %v", err)
	}

	// navigateInternal errorText & no-loaderId success.
	mu.Lock()
	navResp = map[string]any{"errorText": "net::ERR_NAME_NOT_RESOLVED"}
	navTriggerLoad = false
	mu.Unlock()
	if _, err := mgr.navigateInternal(ctx, "http://127.0.0.1:4200/", true); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("expected navigation errorText, got %v", err)
	}

	mu.Lock()
	navResp = map[string]any{"frameId": "f1", "loaderId": "l1"}
	navTriggerLoad = true
	evalHandler = func(string) (any, *cdpError) {
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"url": "http://127.0.0.1:4200/ok", "title": "OK"}}}, nil
	}
	mu.Unlock()
	navRes, err := mgr.navigateInternal(ctx, "http://127.0.0.1:4200/", false)
	if err != nil || navRes.URL != "http://127.0.0.1:4200/ok" || navRes.Title != "OK" {
		t.Errorf("navigateInternal = (%+v, %v)", navRes, err)
	}
}

func TestBrowserNormalizeHost(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{" [::1] ", "::1"},
		{"[::1].", "::1"},
		{"[::1]...", "::1"},
		{"[fe80::1].", "fe80::1"},
		{"Example.COM...", "example.com"},
		{" [FE80::1]. ", "fe80::1"},
	}
	for _, tc := range tests {
		if got := browserNormalizeHost(tc.in); got != tc.want {
			t.Errorf("browserNormalizeHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if !browserIsLoopbackOrUnspecified("[::1].") {
		t.Error("expected [::1]. to be loopback/unspecified")
	}
	if !browserIsBlockedMetadataHost("[fe80::1].") {
		t.Error("expected [fe80::1]. to be blocked as link-local/metadata host")
	}
}
