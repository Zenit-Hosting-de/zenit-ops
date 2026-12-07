package browser

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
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
	RegisterSelfListenAddr("")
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
		"http://127.0.0.1:3333/api/workspaces",
		"http://localhost:3333/api/health",
		"http://[::1]:3333/",
	}
	for _, raw := range blocked {
		if err := mgr.ValidateTargetURL(ctx, raw); err == nil {
			t.Errorf("ValidateTargetURL(%q) expected SSRF/scheme block error, got nil", raw)
		}
		if _, err := mgr.Navigate(ctx, raw); err == nil {
			t.Errorf("Navigate(%q) expected SSRF/scheme block error, got nil", raw)
		}
		if _, err := mgr.AuditPage(ctx, raw); err == nil {
			t.Errorf("AuditPage(%q) expected SSRF/scheme block error, got nil", raw)
		}
	}

	// Port 4310 is NOT unconditionally blocked unless explicitly registered.
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:4310/api/health"); err != nil {
		t.Errorf("expected unregistered port 4310 to pass ValidateTargetURL, got: %v", err)
	}

	// Instance-level SetSelfListenAddr and package-level RegisterSelfListenAddr both block target
	// and override the default 3333 fallback.
	mgr.SetSelfListenAddr("127.0.0.1:59991")
	if err := mgr.ValidateTargetURL(ctx, "http://localhost:59991/admin"); err == nil {
		t.Errorf("expected SetSelfListenAddr port 59991 to be blocked")
	}
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:3333/api/health"); err != nil {
		t.Errorf("expected port 3333 to be allowed when explicit SetSelfListenAddr is configured, got: %v", err)
	}
	mgr.SetSelfListenAddr("")

	RegisterSelfListenAddr(":59992")
	t.Cleanup(func() { RegisterSelfListenAddr("") })
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:59992/api"); err == nil {
		t.Errorf("expected RegisterSelfListenAddr port 59992 to be blocked")
	}
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:3333/api"); err != nil {
		t.Errorf("expected port 3333 to be allowed when RegisterSelfListenAddr is set, got: %v", err)
	}

	// Normal loopback dev port remains allowed by URL validator
	if err := mgr.ValidateTargetURL(ctx, "http://127.0.0.1:4200/dashboard"); err != nil {
		t.Errorf("expected normal loopback dev port to pass ValidateTargetURL, got: %v", err)
	}
}

func TestCustomScenariosCRUDAndPersistedJSONOmitsBase64(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	wsID := "ws-custom-1"
	if got := mgr.ListScenariosForWorkspace(wsID, ""); len(got) != 0 {
		t.Fatalf("expected 0 initial scenarios, got %d", len(got))
	}

	// Validation
	if _, err := mgr.SaveScenario(wsID, TestScenario{Name: "", Steps: []TestStep{{Action: "wait"}}}); err == nil {
		t.Error("expected error for empty scenario name")
	}
	if _, err := mgr.SaveScenario(wsID, TestScenario{Name: "No Steps"}); err == nil {
		t.Error("expected error for empty steps")
	}

	// Create
	saved, err := mgr.SaveScenario(wsID, TestScenario{
		Name:        "Login Smoke",
		Description: "Checks login form",
		BaseURL:     "http://127.0.0.1:4200",
		Steps: []TestStep{
			{Action: "navigate", Target: "/login"},
			{Action: "assert_url", Value: "/login"},
		},
	})
	if err != nil {
		t.Fatalf("SaveScenario failed: %v", err)
	}
	if !strings.HasPrefix(saved.ID, "bs-") {
		t.Errorf("expected generated bs- ID, got %q", saved.ID)
	}

	// Verify file location and 0600 permissions
	scPath := filepath.Join(dataDir, "browser-scenarios", "ws-custom-1.json")
	info, err := os.Stat(scPath)
	if err != nil {
		t.Fatalf("scenario file missing at %s: %v", scPath, err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("scenario file perm = %o, want 0600", info.Mode().Perm())
	}

	// Update in place
	saved.Name = "Login Smoke v2"
	updated, err := mgr.SaveScenario(wsID, saved)
	if err != nil {
		t.Fatalf("update SaveScenario failed: %v", err)
	}
	if updated.ID != saved.ID || updated.Name != "Login Smoke v2" {
		t.Errorf("unexpected updated scenario: %+v", updated)
	}

	list := mgr.ListScenariosForWorkspace(wsID, "")
	if len(list) != 1 || list[0].Name != "Login Smoke v2" {
		t.Fatalf("unexpected ListScenariosForWorkspace result: %+v", list)
	}

	// Delete
	if err := mgr.DeleteScenario(wsID, saved.ID); err != nil {
		t.Fatalf("DeleteScenario failed: %v", err)
	}
	if len(mgr.ListScenariosForWorkspace(wsID, "")) != 0 {
		t.Errorf("expected 0 scenarios after delete")
	}
	if err := mgr.DeleteScenario(wsID, "missing-id"); err == nil {
		t.Error("expected error deleting missing scenario")
	}

	// Verify persistTestRun strips base64 data URLs when ScreenshotPath is present
	run := TestRunResult{
		ID:                  "bt-strip-1",
		WorkspaceID:         wsID,
		ScenarioName:        "Strip Check",
		Passed:              true,
		FinalScreenshot:     "data:image/png;base64,HUGE_BASE64_BLOB",
		FinalScreenshotPath: filepath.Join(dataDir, "screenshots", "shot-1.png"),
		Steps: []StepResult{
			{
				Index:             0,
				Action:            "screenshot",
				Passed:            true,
				ScreenshotDataURL: "data:image/png;base64,STEP_BASE64_BLOB",
				ScreenshotPath:    filepath.Join(dataDir, "screenshots", "shot-0.png"),
			},
		},
	}
	if err := mgr.persistTestRun(wsID, run); err != nil {
		t.Fatalf("persistTestRun failed: %v", err)
	}
	rawJSON, err := os.ReadFile(filepath.Join(dataDir, "browser-tests", "ws-custom-1.json"))
	if err != nil {
		t.Fatalf("read persisted test runs: %v", err)
	}
	if strings.Contains(string(rawJSON), "HUGE_BASE64_BLOB") || strings.Contains(string(rawJSON), "STEP_BASE64_BLOB") {
		t.Errorf("persisted JSON should omit base64 data URLs when file paths exist:\n%s", string(rawJSON))
	}
	reloadedRuns := mgr.ListTestRuns(wsID, 5)
	if len(reloadedRuns) != 1 || reloadedRuns[0].FinalScreenshotPath == "" || reloadedRuns[0].FinalScreenshot != "" {
		t.Errorf("unexpected reloaded run screenshot fields: %+v", reloadedRuns)
	}
}

func TestPruneScreenshotsRetainsLatest100(t *testing.T) {
	dir := t.TempDir()
	baseTime := time.Now().Add(-2 * time.Hour)

	for i := 1; i <= 115; i++ {
		name := fmt.Sprintf("shot-%d-%06d.png", baseTime.UnixMilli()+int64(i)*1000, i)
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := baseTime.Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(full, mt, mt)
	}
	// Non-PNG file must not be pruned
	nonPNG := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(nonPNG, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	pruneScreenshots(dir, maxRetainedScreenshots)

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	pngCount := 0
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		if strings.HasSuffix(e.Name(), ".png") {
			pngCount++
		}
	}
	if pngCount != maxRetainedScreenshots {
		t.Fatalf("expected %d retained PNG screenshots, got %d", maxRetainedScreenshots, pngCount)
	}
	if _, err := os.Stat(nonPNG); err != nil {
		t.Errorf("non-PNG file was unexpectedly removed: %v", err)
	}
	// Oldest file (seq 1) must be deleted, newest (seq 115) must remain
	oldestName := fmt.Sprintf("shot-%d-%06d.png", baseTime.UnixMilli()+1000, 1)
	newestName := fmt.Sprintf("shot-%d-%06d.png", baseTime.UnixMilli()+115000, 115)
	if _, err := os.Stat(filepath.Join(dir, oldestName)); !os.IsNotExist(err) {
		t.Errorf("expected oldest screenshot %s to be pruned", oldestName)
	}
	if _, err := os.Stat(filepath.Join(dir, newestName)); err != nil {
		t.Errorf("expected newest screenshot %s to be retained (files=%d): %v", newestName, len(names), err)
	}
}

func TestBrowserMultiPageErrorsResponseBodyNewStepsAndConcurrency(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser test: no Chrome/Chromium/Edge binary available")
	}

	largeErrorPayload := `{"error":"db_connection_failed","detail":"` + strings.Repeat("Ä", 3000) + `"}`

	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/fail-500", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(largeErrorPayload))
	})
	mux.HandleFunc("/page1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="de"><head><title>Page 1</title></head><body>
			<h1>Page One</h1>
			<script>
				console.error('PAGE1_CONSOLE_ERR');
				fetch('/api/fail-500').catch(() => {});
			</script>
		</body></html>`))
	})
	mux.HandleFunc("/page2", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="de"><head><title>Page 2</title></head><body>
			<h1>Page Two</h1>
			<input id="search" type="text" placeholder="Search" onkeydown="if(event.key==='Enter'){document.getElementById('search-out').textContent='ENTER:'+this.value;}" />
			<div id="search-out"></div>
			<button id="hover-btn" type="button" onmouseenter="document.getElementById('hover-tip').style.display='block'">Hover Me</button>
			<div id="hover-tip" style="display:none">Hovered Tooltip</div>
			<label for="plan-select">Plan</label>
			<select id="plan-select" onchange="document.getElementById('plan-out').textContent='PLAN:'+this.value">
				<option value="basic">Basic</option>
				<option value="pro">Pro Tier</option>
				<option value="enterprise">Enterprise</option>
			</select>
			<div id="plan-out"></div>
			<div id="hidden-box" style="display:none">Hidden Content</div>
			<button id="goto-done" type="button" onclick="location.href='/done?ok=1'">Go Done</button>
		</body></html>`))
	})
	mux.HandleFunc("/done", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="de"><head><meta name="viewport" content="width=device-width, initial-scale=1" /><title>Done Page</title></head><body><main><h1>Done</h1></main></body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	dataDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. Multi-page RunTest: errors from /page1 MUST persist across navigation to /page2 and /done,
	// 500 ResponseBody MUST be captured and bounded to 4 KB, and all new steps must pass!
	sc := TestScenario{
		ID:      "multi-page-extended",
		Name:    "Multi-Page + New Steps",
		BaseURL: srv.URL,
		Steps: []TestStep{
			{Action: "navigate", Target: "/page1"},
			{Action: "wait", TimeoutMs: 300},
			{Action: "navigate", Target: "/page2"},
			{Action: "assert_not_visible", Target: "#hidden-box"},
			{Action: "assert_not_visible", Target: "#hover-tip"},
			{Action: "type", Target: "#search", Value: "zenit"},
			{Action: "press_key", Target: "#search", Value: "Enter"},
			{Action: "assert_text", Target: "#search-out", Value: "ENTER:zenit"},
			{Action: "hover", Target: "#hover-btn"},
			{Action: "assert_selector", Target: "#hover-tip"},
			{Action: "select_option", Target: "#plan-select", Value: "pro"},
			{Action: "assert_text", Target: "#plan-out", Value: "PLAN:pro"},
			{Action: "click", Target: "#goto-done"},
			{Action: "assert_url", Value: "/done?ok=1"},
		},
	}

	res, err := mgr.RunTest(ctx, "ws-multi-page", sc)
	if err != nil {
		t.Fatalf("RunTest failed: %v", err)
	}
	if !res.Passed {
		t.Fatalf("expected all steps to pass, got steps: %+v", res.Steps)
	}

	// Verify page1 console error survived subsequent navigations to /page2 and /done
	sawPage1Console := false
	for _, ce := range res.ConsoleErrors {
		if strings.Contains(ce.Text, "PAGE1_CONSOLE_ERR") {
			sawPage1Console = true
		}
	}
	if !sawPage1Console {
		t.Errorf("expected PAGE1_CONSOLE_ERR preserved across multi-page navigation, got: %+v", res.ConsoleErrors)
	}

	// Verify page1 HTTP 500 error AND its bounded UTF-8 response body were captured and preserved
	saw500WithBody := false
	for _, ne := range res.NetworkErrors {
		if ne.Status == http.StatusInternalServerError && strings.Contains(ne.URL, "/api/fail-500") {
			if !strings.Contains(ne.ResponseBody, "db_connection_failed") {
				t.Errorf("expected 500 NetworkError.ResponseBody to contain error JSON, got %q", ne.ResponseBody)
			}
			if len(ne.ResponseBody) > maxErrorResponseBodyBytes {
				t.Errorf("ResponseBody exceeded 4 KB bound: len=%d", len(ne.ResponseBody))
			}
			if !utf8.ValidString(ne.ResponseBody) {
				t.Errorf("ResponseBody is not valid UTF-8")
			}
			saw500WithBody = true
		}
	}
	if !saw500WithBody {
		t.Errorf("expected preserved HTTP 500 NetworkError with captured body, got: %+v", res.NetworkErrors)
	}

	// Verify live result keeps data URL, while persisted JSON strips base64 and retains FinalScreenshotPath
	if !strings.HasPrefix(res.FinalScreenshot, "data:image/png;base64,") || res.FinalScreenshotPath == "" {
		t.Errorf("expected both FinalScreenshot and FinalScreenshotPath on live result")
	}
	persisted := mgr.ListTestRuns("ws-multi-page", 5)
	if len(persisted) != 1 || persisted[0].FinalScreenshot != "" || persisted[0].FinalScreenshotPath == "" {
		t.Errorf("expected persisted run to strip base64 and keep path, got: %+v", persisted)
	}

	// 2. Verify runMu serializes concurrent RunTest & AuditPage calls without race or state corruption
	var wg sync.WaitGroup
	var runErr, auditErr error
	var concRun *TestRunResult
	var concAudit PageAuditReport

	wg.Add(2)
	go func() {
		defer wg.Done()
		concRun, runErr = mgr.RunTest(ctx, "ws-conc", TestScenario{
			Name:    "Concurrent Smoke",
			BaseURL: srv.URL,
			Steps: []TestStep{
				{Action: "navigate", Target: "/done"},
				{Action: "assert_url", Value: "/done"},
				{Action: "assert_no_console_errors"},
			},
		})
	}()
	go func() {
		defer wg.Done()
		concAudit, auditErr = mgr.AuditPage(ctx, srv.URL+"/done")
	}()
	wg.Wait()

	if runErr != nil || concRun == nil || !concRun.Passed {
		t.Errorf("concurrent RunTest failed: err=%v res=%+v", runErr, concRun)
	}
	if auditErr != nil || concAudit.Grade != "A" {
		t.Errorf("concurrent AuditPage failed: err=%v report=%+v", auditErr, concAudit)
	}
}
