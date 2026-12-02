package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testAuditPixelDataURI = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"

const testCleanAuditHTML = `<!doctype html>
<html lang="de">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Zenit Barrierefreie Seite</title>
</head>
<body>
  <main>
    <h1>Zenit Kontrollzentrum</h1>
    <h2>Übersicht</h2>
    <p>Alle Inhalte sind sauber strukturiert.</p>
    <img id="brand-logo" alt="Logo" src="` + testAuditPixelDataURI + `" width="16" height="16" />
    <form>
      <label for="project-name">Projektname</label>
      <input id="project-name" name="project" type="text" />
      <input type="hidden" name="csrf" value="token-123" />
      <input type="submit" value="Absenden" />
      <button id="save-btn" type="button">Speichern</button>
    </form>
  </main>
</body>
</html>`

const testFlawedAuditHTML = `<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
</head>
<body>
  <div id="dup">Erster Block</div>
  <div id="dup">Zweiter Block</div>
  <img src="` + testAuditPixelDataURI + `" width="16" height="16" />
  <button></button>
  <input type="text" />
  <script>
    console.error("boom");
  </script>
</body>
</html>`

func TestAuditScoreAndGradeCalculation(t *testing.T) {
	gradeCases := []struct {
		score int
		want  string
	}{
		{100, "A"},
		{90, "A"},
		{89, "B"},
		{80, "B"},
		{79, "C"},
		{70, "C"},
		{69, "D"},
		{60, "D"},
		{59, "F"},
		{0, "F"},
	}
	for _, tc := range gradeCases {
		if got := auditScoreToGrade(tc.score); got != tc.want {
			t.Errorf("auditScoreToGrade(%d) = %q, want %q", tc.score, got, tc.want)
		}
	}

	if got := clampAuditScore(-15); got != 0 {
		t.Errorf("clampAuditScore(-15) = %d, want 0", got)
	}
	if got := clampAuditScore(142); got != 100 {
		t.Errorf("clampAuditScore(142) = %d, want 100", got)
	}
	if got := computeOverallAuditScore(100, 100, 100); got != 100 {
		t.Errorf("computeOverallAuditScore(100,100,100) = %d, want 100", got)
	}

	now := time.Now().UTC()

	// Clean payload -> 100 / A / non-nil empty findings
	clean := evaluatePageAudit(rawDOMAudit{
		URL:             "http://localhost:4200/",
		Title:           "Zenit",
		Lang:            "de",
		HasViewport:     true,
		HasMainLandmark: true,
		TTFBMs:          45,
		LoadTimeMs:      320,
		DOMNodeCount:    120,
		ResourceCount:   8,
		ImageCount:      2,
		HeadingCount:    3,
		H1Count:         1,
	}, nil, nil, now, 150)

	if clean.OverallScore != 100 || clean.A11yScore != 100 || clean.PerfScore != 100 || clean.HygieneScore != 100 {
		t.Fatalf("expected perfect scores for clean page, got overall=%d a11y=%d perf=%d hygiene=%d",
			clean.OverallScore, clean.A11yScore, clean.PerfScore, clean.HygieneScore)
	}
	if clean.Grade != "A" {
		t.Errorf("expected grade A, got %q", clean.Grade)
	}
	if clean.Findings == nil || len(clean.Findings) != 0 {
		t.Errorf("expected non-nil empty findings slice, got %#v", clean.Findings)
	}
	if !strings.Contains(clean.Summary, "Note A (100/100)") {
		t.Errorf("unexpected clean summary: %q", clean.Summary)
	}

	// Heavily flawed payload -> low scores, critical findings sorted first, clamped >= 0
	flawed := evaluatePageAudit(rawDOMAudit{
		URL:                         "http://localhost:4200/broken",
		Title:                       "",
		Lang:                        "",
		HasViewport:                 false,
		HasMainLandmark:             false,
		TTFBMs:                      1200,
		LoadTimeMs:                  4500,
		DOMNodeCount:                3500,
		ResourceCount:               90,
		ImageCount:                  4,
		MissingAltImages:            3,
		FirstMissingAltSelector:     "img:nth-of-type(1)",
		UnlabeledControls:           2,
		FirstUnlabeledControlSel:    "button:nth-of-type(1)",
		DuplicateIDs:                []string{"dup", "card"},
		DuplicateIDCount:            2,
		FirstDuplicateIDSelector:    "#dup",
		HeadingCount:                4,
		H1Count:                     2,
		SecondH1Selector:            "h1:nth-of-type(2)",
		SkippedHeadingCount:         1,
		FirstSkippedHeadingSelector: "h4:nth-of-type(1)",
		FirstSkippedHeadingJump:     "h1 -> h4",
	},
		[]ConsoleEntry{{Level: "error", Text: "TypeError: boom"}},
		[]NetworkError{{URL: "http://localhost:4200/api/x", Status: 500, ErrorText: "Internal Server Error"}},
		now,
		980,
	)

	if flawed.OverallScore >= 60 {
		t.Errorf("expected flawed OverallScore < 60, got %d", flawed.OverallScore)
	}
	if flawed.Grade != "F" {
		t.Errorf("expected flawed grade F, got %q", flawed.Grade)
	}
	if flawed.A11yScore < 0 || flawed.PerfScore < 0 || flawed.HygieneScore < 0 {
		t.Errorf("scores must never be negative: a11y=%d perf=%d hygiene=%d",
			flawed.A11yScore, flawed.PerfScore, flawed.HygieneScore)
	}

	// Verify severity sorting: critical -> warning -> info
	lastRank := -1
	foundIDs := make(map[string]AuditFinding, len(flawed.Findings))
	for _, f := range flawed.Findings {
		rank := severityRank(f.Severity)
		if rank < lastRank {
			t.Errorf("findings not sorted by severity: %+v", flawed.Findings)
		}
		lastRank = rank
		foundIDs[f.ID] = f
	}
	for _, wantID := range []string{
		"a11y-missing-lang",
		"seo-missing-title",
		"a11y-multiple-h1",
		"a11y-skipped-heading",
		"a11y-missing-alt",
		"a11y-unlabeled-controls",
		"a11y-missing-main",
		"hygiene-duplicate-ids",
		"hygiene-console-errors",
		"hygiene-network-errors",
		"hygiene-missing-viewport",
		"perf-excessive-dom",
		"perf-slow-load",
		"perf-slow-ttfb",
	} {
		if _, ok := foundIDs[wantID]; !ok {
			t.Errorf("expected finding %q to be present", wantID)
		}
	}

	// Also verify > 1500 (but <= 3000) DOM warning threshold
	midDOM := evaluatePageAudit(rawDOMAudit{
		URL:             "http://localhost:4200/mid",
		Title:           "Mid",
		Lang:            "de",
		HasViewport:     true,
		HasMainLandmark: true,
		H1Count:         1,
		DOMNodeCount:    1800,
	}, nil, nil, now, 100)
	var sawLargeDOM bool
	for _, f := range midDOM.Findings {
		if f.ID == "perf-large-dom" && f.Severity == "warning" {
			sawLargeDOM = true
		}
	}
	if !sawLargeDOM {
		t.Errorf("expected perf-large-dom warning for 1800 DOM nodes, got findings=%+v", midDOM.Findings)
	}
}

func TestBuildAuditFixPrompt(t *testing.T) {
	report := PageAuditReport{
		URL:          "http://127.0.0.1:4200/dashboard",
		Title:        "Dashboard",
		OverallScore: 62,
		A11yScore:    55,
		PerfScore:    85,
		HygieneScore: 54,
		Grade:        "D",
		Metrics: AuditMetrics{
			TTFBMs:        120,
			LoadTimeMs:    640,
			DOMNodeCount:  410,
			ConsoleErrors: 1,
		},
		Findings: []AuditFinding{
			{
				ID:       "a11y-missing-alt",
				Category: "a11y",
				Severity: "critical",
				Title:    "Bilder ohne Alternativtext (2)",
				Detail:   "2 von 5 <img>-Elementen haben kein alt-Attribut.",
				Selector: "main > img:nth-of-type(1)",
				Count:    2,
			},
			{
				ID:       "hygiene-duplicate-ids",
				Category: "hygiene",
				Severity: "warning",
				Title:    "Doppelte HTML-IDs im DOM (1)",
				Detail:   "ID 'dup' ist mehrfach vorhanden.",
				Selector: "#dup",
				Count:    1,
			},
		},
	}

	prompt := BuildAuditFixPrompt(report, "Fokus auf Barrierefreiheit und Formulare")
	for _, want := range []string{
		"http://127.0.0.1:4200/dashboard",
		"62/100",
		"Note **D**",
		"Accessibility: 55/100",
		"Performance: 85/100",
		"Hygiene: 54/100",
		"Fokus auf Barrierefreiheit und Formulare",
		"[KRITISCH]",
		"main > img:nth-of-type(1)",
		"[WARNUNG]",
		"#dup",
		".zenit-graph/GRAPH_REPORT.md",
		"zenit_browser_audit",
		".claude/",
		"CLAUDE.md",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("BuildAuditFixPrompt missing expected snippet %q\nPrompt:\n%s", want, prompt)
		}
	}
}

func TestAuditPageErrorsWithoutLoadedPage(t *testing.T) {
	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()

	if _, err := mgr.AuditPage(context.Background(), ""); err == nil {
		t.Fatalf("expected error when auditing empty targetURL with no loaded page")
	}
}

func TestAuditPageEndToEnd(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser audit test: no Chrome/Chromium/Edge binary available")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/clean", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(testCleanAuditHTML))
	})
	mux.HandleFunc("/flawed", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(testFlawedAuditHTML))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mgr := NewManager(t.TempDir())
	defer func() {
		if err := mgr.Close(); err != nil {
			t.Logf("close error: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. Clean, accessible page
	cleanReport, err := mgr.AuditPage(ctx, srv.URL+"/clean")
	if err != nil {
		t.Fatalf("AuditPage(/clean) failed: %v", err)
	}
	if cleanReport.Findings == nil {
		t.Errorf("expected non-nil Findings slice on clean report")
	}
	if cleanReport.OverallScore < 90 {
		t.Errorf("expected clean OverallScore >= 90, got %d (findings=%+v)", cleanReport.OverallScore, cleanReport.Findings)
	}
	if cleanReport.Grade != "A" {
		t.Errorf("expected clean Grade == A, got %q (overall=%d)", cleanReport.Grade, cleanReport.OverallScore)
	}
	if cleanReport.Lang != "de" {
		t.Errorf("expected Lang == 'de', got %q", cleanReport.Lang)
	}
	if !cleanReport.HasViewport {
		t.Errorf("expected HasViewport == true")
	}
	if cleanReport.Metrics.MissingAltImages != 0 {
		t.Errorf("expected MissingAltImages == 0, got %d", cleanReport.Metrics.MissingAltImages)
	}
	if cleanReport.Metrics.UnlabeledControls != 0 {
		t.Errorf("expected UnlabeledControls == 0, got %d", cleanReport.Metrics.UnlabeledControls)
	}
	if cleanReport.Metrics.DuplicateIDCount != 0 {
		t.Errorf("expected DuplicateIDCount == 0, got %d", cleanReport.Metrics.DuplicateIDCount)
	}
	if cleanReport.Metrics.ConsoleErrors != 0 || cleanReport.Metrics.NetworkErrors != 0 {
		t.Errorf("expected 0 console/network errors on clean page, got console=%d network=%d",
			cleanReport.Metrics.ConsoleErrors, cleanReport.Metrics.NetworkErrors)
	}

	// 1b. Audit currently loaded page (empty targetURL)
	currentReport, err := mgr.AuditPage(ctx, "")
	if err != nil {
		t.Fatalf("AuditPage('') on already loaded page failed: %v", err)
	}
	if !strings.HasSuffix(currentReport.URL, "/clean") || currentReport.Grade != "A" {
		t.Errorf("unexpected report for current page: url=%q grade=%q score=%d",
			currentReport.URL, currentReport.Grade, currentReport.OverallScore)
	}

	// 2. Flawed page
	flawedReport, err := mgr.AuditPage(ctx, srv.URL+"/flawed")
	if err != nil {
		t.Fatalf("AuditPage(/flawed) failed: %v", err)
	}
	if flawedReport.OverallScore >= 80 {
		t.Errorf("expected flawed OverallScore < 80, got %d (grade=%s findings=%+v)",
			flawedReport.OverallScore, flawedReport.Grade, flawedReport.Findings)
	}
	if flawedReport.Metrics.MissingAltImages < 1 {
		t.Errorf("expected MissingAltImages >= 1, got %d", flawedReport.Metrics.MissingAltImages)
	}
	if flawedReport.Metrics.UnlabeledControls < 1 {
		t.Errorf("expected UnlabeledControls >= 1, got %d", flawedReport.Metrics.UnlabeledControls)
	}
	if flawedReport.Metrics.DuplicateIDCount < 1 {
		t.Errorf("expected DuplicateIDCount >= 1, got %d", flawedReport.Metrics.DuplicateIDCount)
	}
	if flawedReport.Metrics.ConsoleErrors < 1 {
		t.Errorf("expected ConsoleErrors >= 1, got %d", flawedReport.Metrics.ConsoleErrors)
	}

	byID := make(map[string]AuditFinding, len(flawedReport.Findings))
	for _, f := range flawedReport.Findings {
		byID[f.ID] = f
	}

	for _, required := range []struct {
		id       string
		severity string
		wantSel  bool
	}{
		{"a11y-missing-alt", "critical", true},
		{"a11y-unlabeled-controls", "critical", true},
		{"hygiene-duplicate-ids", "warning", true},
		{"hygiene-console-errors", "critical", false},
		{"a11y-missing-lang", "warning", true},
		{"seo-missing-title", "warning", true},
		{"a11y-missing-main", "warning", true},
	} {
		f, ok := byID[required.id]
		if !ok {
			t.Errorf("expected finding %q in flawed report, got: %+v", required.id, flawedReport.Findings)
			continue
		}
		if f.Severity != required.severity {
			t.Errorf("finding %q severity = %q, want %q", required.id, f.Severity, required.severity)
		}
		if required.wantSel && strings.TrimSpace(f.Selector) == "" {
			t.Errorf("finding %q expected non-empty selector", required.id)
		}
	}

	if dupFinding, ok := byID["hygiene-duplicate-ids"]; ok && !strings.Contains(dupFinding.Detail, "dup") {
		t.Errorf("expected duplicate ID finding detail to mention 'dup', got %q", dupFinding.Detail)
	}
	if consoleFinding, ok := byID["hygiene-console-errors"]; ok && !strings.Contains(consoleFinding.Detail, "boom") {
		t.Errorf("expected console error finding detail to mention 'boom', got %q", consoleFinding.Detail)
	}

	fixPrompt := BuildAuditFixPrompt(flawedReport, "")
	for _, want := range []string{
		"/flawed",
		".zenit-graph/GRAPH_REPORT.md",
		"zenit_browser_audit",
		".claude/",
		"CLAUDE.md",
		"#dup",
	} {
		if !strings.Contains(fixPrompt, want) {
			t.Errorf("BuildAuditFixPrompt(flawedReport) missing %q", want)
		}
	}
}

func TestAuditPageSkipsHiddenAndRejectsPlaceholderAsAccessibleName(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser audit test: no Chrome/Chromium/Edge binary available")
	}

	html := `<!doctype html>
<html lang="de">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Hidden & Placeholder Audit</title>
</head>
<body>
  <main>
    <h1>Audit Test</h1>
    <!-- Hidden elements with missing alt / missing labels MUST be skipped -->
    <img id="hidden-img-display" src="` + testAuditPixelDataURI + `" style="display:none" />
    <div style="visibility:hidden">
      <img id="hidden-img-vis" src="` + testAuditPixelDataURI + `" />
      <input id="hidden-input" type="text" />
      <button id="hidden-btn"></button>
    </div>
    <div hidden>
      <img id="hidden-attr-img" src="` + testAuditPixelDataURI + `" />
      <input id="hidden-attr-input" type="text" />
    </div>
    <!-- Visible input with ONLY placeholder MUST be flagged as unlabeled -->
    <input id="placeholder-only-input" type="email" placeholder="E-Mail eingeben" />
    <!-- Visible properly labeled input MUST pass -->
    <label for="proper-input">Name</label>
    <input id="proper-input" type="text" />
  </main>
</body>
</html>`

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	report, err := mgr.AuditPage(ctx, srv.URL+"/")
	if err != nil {
		t.Fatalf("AuditPage failed: %v", err)
	}

	if report.Metrics.MissingAltImages != 0 {
		t.Errorf("expected hidden images to be skipped (MissingAltImages == 0), got %d (findings=%+v)",
			report.Metrics.MissingAltImages, report.Findings)
	}
	if report.Metrics.UnlabeledControls != 1 {
		t.Errorf("expected exactly 1 unlabeled control (placeholder-only input; hidden controls skipped), got %d (findings=%+v)",
			report.Metrics.UnlabeledControls, report.Findings)
	}

	var foundUnlabeled bool
	for _, f := range report.Findings {
		if f.ID == "a11y-unlabeled-controls" {
			foundUnlabeled = true
			if f.Selector != "#placeholder-only-input" {
				t.Errorf("expected unlabeled finding selector #placeholder-only-input, got %q", f.Selector)
			}
			if strings.Contains(strings.ToLower(f.Detail), "placeholder") {
				t.Errorf("finding detail should no longer claim placeholder is a valid accessible name: %q", f.Detail)
			}
		}
	}
	if !foundUnlabeled {
		t.Errorf("expected a11y-unlabeled-controls finding for placeholder-only input, got: %+v", report.Findings)
	}
}
