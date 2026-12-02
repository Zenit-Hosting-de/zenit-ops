package browser

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testHTMLPage = `<!doctype html>
<html lang="de">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Zenit Browser QA Testbed</title>
  <style>
    * { box-sizing: border-box; }
    body { font-family: sans-serif; margin: 0; padding: 16px; max-width: 100%; }
    .box { max-width: 600px; }
    input, button { padding: 8px; margin: 4px 0; }
  </style>
</head>
<body>
  <main class="box">
    <h1>Zenit QA Kontrollzentrum</h1>
    <h2>Interaktives Formular</h2>
    <p id="intro">Bereit für automatisierte Browser-Tests.</p>

    <form id="qa-form" onsubmit="handleSubmit(event)">
      <label for="username-input">Benutzername</label>
      <input id="username-input" name="username" type="text" placeholder="Name eingeben" aria-label="Benutzername" />
      <button id="submit-btn" type="submit">Absenden</button>
    </form>

    <div id="result" aria-live="polite"></div>

    <div class="actions">
      <button id="err-btn" type="button" onclick="triggerConsoleError()">Fehler auslösen</button>
      <button id="net-404-btn" type="button" onclick="trigger404()">404 abrufen</button>
      <a id="docs-link" href="#docs">Dokumentation</a>
    </div>
  </main>
  <script>
    function handleSubmit(e) {
      e.preventDefault();
      const val = document.getElementById('username-input').value;
      document.getElementById('result').textContent = 'Willkommen, ' + val + '!';
    }
    function triggerConsoleError() {
      console.error('ZENIT_TEST_CONSOLE_ERROR: simulated client failure');
    }
    function trigger404() {
      fetch('/api/missing-endpoint').catch(() => {});
    }
  </script>
</body>
</html>`

func newTestHTTPServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(testHTMLPage))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/missing-endpoint", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFindBrowserBinaryAndStatus(t *testing.T) {
	bin := FindBrowserBinary()
	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	st := mgr.Status()
	if st.Available != (bin != "") {
		t.Fatalf("Status.Available=%v does not match FindBrowserBinary()=%q", st.Available, bin)
	}
	if st.BinaryPath != bin {
		t.Fatalf("Status.BinaryPath=%q, want %q", st.BinaryPath, bin)
	}
	if st.Running {
		t.Fatalf("expected Running=false before first browser action")
	}
	if st.ViewportWidth != defaultViewportWidth || st.ViewportHeight != defaultViewportHeight {
		t.Fatalf("unexpected default viewport %dx%d", st.ViewportWidth, st.ViewportHeight)
	}
}

func TestPresetScenariosAndQAPrompt(t *testing.T) {
	presets := PresetScenarios("http://127.0.0.1:4200")
	if len(presets) != 3 {
		t.Fatalf("expected 3 preset scenarios, got %d", len(presets))
	}
	for _, sc := range presets {
		if sc.ID == "" || sc.Name == "" || len(sc.Steps) == 0 {
			t.Fatalf("invalid preset scenario: %+v", sc)
		}
		if sc.BaseURL != "http://127.0.0.1:4200" {
			t.Fatalf("preset %s has BaseURL=%q", sc.ID, sc.BaseURL)
		}
	}

	lastRun := &TestRunResult{
		ID:           "bt-deadbeef",
		ScenarioName: "Smoke-Test & Zero-Error Audit",
		Passed:       false,
		TotalSteps:   4,
		PassedSteps:  3,
		FailedSteps:  1,
		DurationSec:  1.25,
		Steps: []StepResult{
			{Index: 2, Action: "assert_no_console_errors", Passed: false, Message: "1 Konsolenfehler gefunden: boom"},
		},
		ConsoleErrors: []ConsoleEntry{{Level: "error", Text: "boom"}},
		NetworkErrors: []NetworkError{{URL: "http://127.0.0.1:4200/api/fail", Status: 500, ErrorText: "Internal Server Error"}},
	}

	prompt := BuildBrowserQAAgentPrompt("http://127.0.0.1:4200", "Login & Dashboard", "Zenit Portal", lastRun)
	for _, expected := range []string{
		"qa-browser",
		"Zenit Portal",
		"http://127.0.0.1:4200",
		"Login & Dashboard",
		"zenit_browser_navigate",
		"zenit_browser_snapshot",
		"zenit_browser_click",
		"zenit_browser_console",
		"zenit_browser_network",
		"FEHLGESCHLAGEN",
		"1 Konsolenfehler gefunden: boom",
		"HTTP 500",
	} {
		if !strings.Contains(prompt, expected) {
			t.Errorf("BuildBrowserQAAgentPrompt missing %q", expected)
		}
	}
}

func TestBrowserEndToEndCDPAndRunner(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser test: no Chrome/Chromium/Edge binary available")
	}

	srv := newTestHTTPServer(t)
	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() {
		if err := mgr.Close(); err != nil {
			t.Logf("close error: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. Navigate rejects invalid schemes
	if _, err := mgr.Navigate(ctx, "file:///etc/passwd"); err == nil {
		t.Fatalf("expected error for non-http(s) URL")
	}

	// 2. Navigate to real httptest page
	navRes, err := mgr.Navigate(ctx, srv.URL)
	if err != nil {
		t.Fatalf("Navigate failed: %v", err)
	}
	if navRes.Title != "Zenit Browser QA Testbed" {
		t.Errorf("unexpected title %q", navRes.Title)
	}
	if navRes.Status != http.StatusOK {
		t.Errorf("unexpected status %d, want 200", navRes.Status)
	}
	if navRes.ConsoleErrors != 0 || navRes.NetworkErrors != 0 {
		t.Errorf("expected 0 initial errors, got console=%d network=%d", navRes.ConsoleErrors, navRes.NetworkErrors)
	}

	if st := mgr.Status(); !st.Running || st.Title != "Zenit Browser QA Testbed" {
		t.Errorf("unexpected running status after navigate: %+v", st)
	}

	// 3. DOMSnapshot
	snap, err := mgr.DOMSnapshot(ctx, 2000)
	if err != nil {
		t.Fatalf("DOMSnapshot failed: %v", err)
	}
	if snap.Title != "Zenit Browser QA Testbed" {
		t.Errorf("snapshot title=%q", snap.Title)
	}
	if len(snap.Headings) < 2 {
		t.Errorf("expected >= 2 headings, got %v", snap.Headings)
	}
	if snap.ElementCount < 4 || len(snap.Elements) < 4 {
		t.Errorf("expected >= 4 interactive elements, got count=%d len=%d", snap.ElementCount, len(snap.Elements))
	}
	if !strings.Contains(snap.TextPreview, "Zenit QA Kontrollzentrum") {
		t.Errorf("snapshot textPreview missing heading text: %q", snap.TextPreview)
	}

	// 4. Type + Click (by text fallback!) + Eval
	if err := mgr.Type(ctx, "Name eingeben", "Ada Lovelace", true); err != nil {
		t.Fatalf("Type failed: %v", err)
	}
	clickedDesc, err := mgr.Click(ctx, "Absenden")
	if err != nil {
		t.Fatalf("Click by visible text failed: %v", err)
	}
	if !strings.Contains(clickedDesc, "submit-btn") {
		t.Errorf("unexpected click description %q", clickedDesc)
	}

	if err := mgr.WaitFor(ctx, "#result", 3000); err != nil {
		t.Fatalf("WaitFor #result failed: %v", err)
	}
	val, err := mgr.Eval(ctx, `document.getElementById('result').textContent`)
	if err != nil {
		t.Fatalf("Eval failed: %v", err)
	}
	if val != "Willkommen, Ada Lovelace!" {
		t.Errorf("unexpected #result text: %#v", val)
	}

	// 5. SetViewport
	if err := mgr.SetViewport(ctx, 390, 844); err != nil {
		t.Fatalf("SetViewport failed: %v", err)
	}
	iw, err := mgr.Eval(ctx, `window.innerWidth`)
	if err != nil {
		t.Fatalf("Eval innerWidth failed: %v", err)
	}
	if w, ok := iw.(float64); !ok || int(w) != 390 {
		t.Errorf("expected window.innerWidth == 390, got %#v", iw)
	}

	// 6. Screenshot (real PNG magic bytes + persisted file)
	pngBytes, savedPath, dataURL, err := mgr.Screenshot(ctx, false)
	if err != nil {
		t.Fatalf("Screenshot failed: %v", err)
	}
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(pngBytes) < 64 || !bytes.HasPrefix(pngBytes, pngMagic) {
		t.Fatalf("screenshot is not a valid PNG (len=%d)", len(pngBytes))
	}
	if !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Errorf("unexpected screenshot dataURL prefix")
	}
	if savedPath == "" {
		t.Errorf("expected savedPath to be populated when dataDir is set")
	} else if _, statErr := os.Stat(savedPath); statErr != nil {
		t.Errorf("saved screenshot file missing at %q: %v", savedPath, statErr)
	}
	if st := mgr.Status(); st.LastScreenshot != dataURL {
		t.Errorf("expected Status().LastScreenshot to be cached")
	}

	// 7. Capture console error & 404 network error
	if _, err := mgr.Click(ctx, "#err-btn"); err != nil {
		t.Fatalf("Click #err-btn failed: %v", err)
	}
	if _, err := mgr.Click(ctx, "#net-404-btn"); err != nil {
		t.Fatalf("Click #net-404-btn failed: %v", err)
	}

	// Poll briefly for async fetch 404 + console event delivery
	deadline := time.Now().Add(3 * time.Second)
	var sawConsoleErr, sawNetErr bool
	for time.Now().Before(deadline) {
		for _, entry := range mgr.ConsoleLogs() {
			if entry.Level == "error" && strings.Contains(entry.Text, "ZENIT_TEST_CONSOLE_ERROR") {
				sawConsoleErr = true
			}
		}
		for _, ne := range mgr.NetworkErrors() {
			if ne.Status == http.StatusNotFound && strings.Contains(ne.URL, "/api/missing-endpoint") {
				sawNetErr = true
			}
		}
		if sawConsoleErr && sawNetErr {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !sawConsoleErr {
		t.Errorf("expected captured console error, got logs: %+v", mgr.ConsoleLogs())
	}
	if !sawNetErr {
		t.Errorf("expected captured 404 network error, got network errors: %+v", mgr.NetworkErrors())
	}

	// 8. RunTest: Passing scenario (all 3 built-in presets + interactive flow)
	for _, preset := range PresetScenarios(srv.URL) {
		runRes, err := mgr.RunTest(ctx, "ws-qa-1", preset)
		if err != nil {
			t.Fatalf("RunTest(%s) returned error: %v", preset.ID, err)
		}
		if !runRes.Passed || runRes.FailedSteps != 0 {
			t.Errorf("preset %s failed unexpectedly: %+v", preset.ID, runRes.Steps)
		}
		if !strings.HasPrefix(runRes.FinalScreenshot, "data:image/png;base64,") {
			t.Errorf("preset %s missing FinalScreenshot", preset.ID)
		}
	}

	interactiveScenario := TestScenario{
		ID:             "form-submit-flow",
		Name:           "Formular Submit Flow",
		BaseURL:        srv.URL,
		ViewportWidth:  1280,
		ViewportHeight: 800,
		Steps: []TestStep{
			{Action: "navigate", Target: "/"},
			{Action: "assert_selector", Target: "#username-input"},
			{Action: "type", Target: "#username-input", Value: "Grace Hopper"},
			{Action: "click", Target: "#submit-btn"},
			{Action: "assert_text", Target: "#result", Value: "Willkommen, Grace Hopper!"},
			{Action: "assert_no_console_errors"},
			{Action: "assert_no_network_errors"},
		},
	}
	passRes, err := mgr.RunTest(ctx, "ws-qa-1", interactiveScenario)
	if err != nil {
		t.Fatalf("RunTest(interactiveScenario) error: %v", err)
	}
	if !passRes.Passed || passRes.PassedSteps != len(interactiveScenario.Steps) {
		t.Fatalf("expected interactiveScenario to pass, got: %+v", passRes)
	}

	// 9. RunTest: Failing scenario (triggers console error + 404 + failed text assertion)
	failingScenario := TestScenario{
		ID:      "failing-audit",
		Name:    "Fehlererkennung Test",
		BaseURL: srv.URL,
		Steps: []TestStep{
			{Action: "navigate", Target: "/"},
			{Action: "click", Target: "#err-btn"},
			{Action: "click", Target: "#net-404-btn"},
			{Action: "wait", TimeoutMs: 300},
			{Action: "assert_no_console_errors"},
			{Action: "assert_no_network_errors"},
			{Action: "assert_text", Target: "#result", Value: "TEXT_DER_NICHT_EXISTIERT", TimeoutMs: 300},
		},
	}
	failRes, err := mgr.RunTest(ctx, "ws-qa-1", failingScenario)
	if err != nil {
		t.Fatalf("RunTest(failingScenario) returned unexpected error: %v", err)
	}
	if failRes.Passed {
		t.Fatalf("expected failingScenario to fail, but it passed")
	}
	if failRes.FailedSteps != 3 {
		t.Errorf("expected 3 failed steps, got %d (steps=%+v)", failRes.FailedSteps, failRes.Steps)
	}
	if len(failRes.ConsoleErrors) == 0 {
		t.Errorf("expected failRes.ConsoleErrors to be recorded")
	}
	if len(failRes.NetworkErrors) == 0 {
		t.Errorf("expected failRes.NetworkErrors to be recorded")
	}
	for _, st := range failRes.Steps {
		if !st.Passed && !strings.HasPrefix(st.ScreenshotDataURL, "data:image/png;base64,") {
			t.Errorf("failed step %d (%s) missing failure screenshot", st.Index, st.Action)
		}
	}

	// 10. Verify atomic persistence & ListTestRuns (newest first + 0600 file perms)
	runs := mgr.ListTestRuns("ws-qa-1", 10)
	if len(runs) != 5 {
		t.Fatalf("expected 5 persisted runs, got %d", len(runs))
	}
	if runs[0].ID != failRes.ID {
		t.Errorf("expected newest run %q first, got %q", failRes.ID, runs[0].ID)
	}
	if runs[1].ID != passRes.ID {
		t.Errorf("expected second newest run %q, got %q", passRes.ID, runs[1].ID)
	}

	limited := mgr.ListTestRuns("ws-qa-1", 2)
	if len(limited) != 2 {
		t.Errorf("expected ListTestRuns limit=2 to return 2, got %d", len(limited))
	}

	storePath := filepath.Join(dataDir, "browser-tests", "ws-qa-1.json")
	info, err := os.Stat(storePath)
	if err != nil {
		t.Fatalf("persisted runs file missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("expected file permissions 0600, got %o", perm)
	}
}

func TestBrowserURLValidationMetadataAndSelfSSRF(t *testing.T) {
	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()

	ctx := context.Background()
	blocked := []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:text/html,<h1>hi</h1>",
		"http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata.internal/",
		"http://100.100.100.200/latest/meta-data/",
		"http://127.0.0.1:4310/api/workspaces",
		"http://localhost:4310/api/health",
		"http://[::1]:4310/",
		"http://127.0.0.1:3333/api/workspaces",
	}
	for _, raw := range blocked {
		if _, err := mgr.Navigate(ctx, raw); err == nil {
			t.Errorf("Navigate(%q) expected SSRF/scheme block error, got nil", raw)
		}
		if _, err := mgr.AuditPage(ctx, raw); err == nil {
			t.Errorf("AuditPage(%q) expected SSRF/scheme block error, got nil", raw)
		}
	}

	// Instance-level SetSelfListenAddr and package-level RegisterSelfListenAddr both block target
	mgr.SetSelfListenAddr("127.0.0.1:59991")
	if err := mgr.ValidateTargetURL(ctx, "http://localhost:59991/admin"); err == nil {
		t.Errorf("expected SetSelfListenAddr port 59991 to be blocked")
	}
	mgr.SetSelfListenAddr("")

	RegisterSelfListenAddr(":59992")
	t.Cleanup(func() { RegisterSelfListenAddr("") })
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:59992/api"); err == nil {
		t.Errorf("expected RegisterSelfListenAddr port 59992 to be blocked")
	}

	// Normal loopback dev port remains allowed by URL validator
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:4200/dashboard"); err != nil {
		t.Errorf("expected normal loopback dev port to pass ValidateTargetURL, got: %v", err)
	}
}
