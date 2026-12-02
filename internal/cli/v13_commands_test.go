package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
)

func createAPIStudioFixtureRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/v13cli\n\ngo 1.24.0\n",
		"internal/server/routes.go": `package server

import "net/http"

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("POST /api/users", handleCreateUser)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {}
func handleCreateUser(w http.ResponseWriter, r *http.Request) {}
`,
		"frontend/server/express_routes.js": `const express = require('express');
const app = express();
app.get('/api/users', listUsers);
app.delete('/api/users/:id', removeUser);
module.exports = app;
`,
		"CLAUDE.md": "# Protected\n",
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

func TestRun_APIRoutesDiscoveryAndFilters(t *testing.T) {
	repo := createAPIStudioFixtureRepo(t)
	dataDir := t.TempDir()

	// 1. Default unfiltered run
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"api-routes", repo}, &stdout, &stderr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("api-routes failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops API-Routen:",
		"Basis-URL (Hinweis): http://",
		"Gefundene Routen:    4",
		"METHOD",
		"PATH",
		"FRAMEWORK",
		"FILE:LINE",
		"GET",
		"POST",
		"DELETE",
		"/api/health",
		"/api/users",
		"/api/users/:id",
		"go-net-http",
		"express",
		"internal/server/routes.go:",
		"frontend/server/express_routes.js:",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("api-routes output missing %q:\n%s", want, out)
		}
	}

	// 2. Filter by --method POST
	var postOut, postErr bytes.Buffer
	handled, code = Run([]string{"api-routes", repo, "--method", "POST"}, &postOut, &postErr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("api-routes --method POST failed: handled=%v code=%d stderr=%q", handled, code, postErr.String())
	}
	pText := postOut.String()
	if !strings.Contains(pText, "Gefundene Routen:    1 (gesamt im Workspace: 4)") || !strings.Contains(pText, "/api/users") {
		t.Fatalf("unexpected --method POST output:\n%s", pText)
	}
	if strings.Contains(pText, "/api/health") || strings.Contains(pText, "DELETE") {
		t.Fatalf("--method POST should exclude GET and DELETE routes:\n%s", pText)
	}

	// 3. Filter by --filter /users
	var fltOut, fltErr bytes.Buffer
	handled, code = Run([]string{"api-routes", repo, "--filter", "/users"}, &fltOut, &fltErr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("api-routes --filter /users failed: handled=%v code=%d stderr=%q", handled, code, fltErr.String())
	}
	fText := fltOut.String()
	if !strings.Contains(fText, "Gefundene Routen:    3 (gesamt im Workspace: 4)") {
		t.Fatalf("expected 3 /users routes, got:\n%s", fText)
	}
	if strings.Contains(fText, "/api/health") {
		t.Fatalf("--filter /users should exclude /api/health:\n%s", fText)
	}

	// 4. Combined --method=GET --filter=/health
	var combOut, combErr bytes.Buffer
	handled, code = Run([]string{"api-routes", repo, "--method=GET", "--filter=/health"}, &combOut, &combErr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("api-routes combined filter failed: handled=%v code=%d stderr=%q", handled, code, combErr.String())
	}
	if !strings.Contains(combOut.String(), "Gefundene Routen:    1") || !strings.Contains(combOut.String(), "/api/health") {
		t.Fatalf("unexpected combined filter output:\n%s", combOut.String())
	}

	// 5. Help & error handling
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"api-routes", "--help"}, &helpOut, &helpErr, "1.3.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops api-routes") {
		t.Fatalf("api-routes --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"api-routes", "--unknown-flag"}, &badOut, &badErr, "1.3.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}

	var missingDirOut, missingDirErr bytes.Buffer
	handled, code = Run([]string{"api-routes", filepath.Join(repo, "does-not-exist")}, &missingDirOut, &missingDirErr, "1.3.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for nonexistent directory, got handled=%v code=%d", handled, code)
	}
}

func TestRun_AuditErrorsFormattingAndLiveBrowser(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Missing URL -> exit 2
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"audit"}, &out, &errBuf, "1.3.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for missing audit URL, got handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "Ziel-URL ist erforderlich") {
		t.Fatalf("expected clear German missing-URL error, got %q", errBuf.String())
	}

	// 2. Invalid URL -> exit 2
	out.Reset()
	errBuf.Reset()
	handled, code = Run([]string{"audit", "not-a-valid-url"}, &out, &errBuf, "1.3.0", dataDir)
	if !handled || code != 2 || !strings.Contains(errBuf.String(), "ungültige URL") {
		t.Fatalf("expected exit 2 for invalid audit URL, got handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}

	// 3. --help -> exit 0
	out.Reset()
	errBuf.Reset()
	handled, code = Run([]string{"audit", "--help"}, &out, &errBuf, "1.3.0", dataDir)
	if !handled || code != 0 || !strings.Contains(out.String(), "zenit-ops audit <url>") {
		t.Fatalf("audit --help unexpected: handled=%v code=%d out=%q", handled, code, out.String())
	}

	// 4. Report formatter unit verification (always runs even without Chrome)
	var fmtBuf bytes.Buffer
	printAuditReport(&fmtBuf, browser.PageAuditReport{
		URL:          "http://127.0.0.1:4200",
		Title:        "Demo Dashboard",
		Lang:         "de",
		HasViewport:  true,
		DurationMs:   142,
		OverallScore: 84,
		A11yScore:    76,
		PerfScore:    92,
		HygieneScore: 88,
		Grade:        "B",
		Metrics: browser.AuditMetrics{
			TTFBMs:             18,
			DOMContentLoadedMs: 65,
			LoadTimeMs:         120,
			DOMNodeCount:       240,
			ResourceCount:      12,
			ImageCount:         3,
			MissingAltImages:   1,
			HeadingCount:       4,
			H1Count:            1,
		},
		Findings: []browser.AuditFinding{
			{
				ID:       "a11y-missing-alt",
				Category: "a11y",
				Severity: "critical",
				Title:    "Bilder ohne Alternativtext (1)",
				Detail:   "1 von 3 <img>-Elementen haben kein alt-Attribut.",
				Selector: "#logo-img",
				Count:    1,
			},
		},
		Summary: "Gut, aber 1 kritisches A11y-Problem gefunden.",
	})
	formatted := fmtBuf.String()
	for _, want := range []string{
		"Zenit Ops Live Browser-Audit: http://127.0.0.1:4200",
		"84/100 (Note B)",
		"Barrierefreiheit (A11y):",
		"Performance:",
		"DOM-Hygiene:",
		"Kennzahlen (Metriken):",
		"Findings (1):",
		"[CRITICAL]",
		"Selektor: #logo-img",
	} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("formatted audit report missing %q:\n%s", want, formatted)
		}
	}

	// 5. Live browser audit against httptest.NewServer (if Chrome/Chromium/Edge is installed)
	if browser.FindBrowserBinary() == "" {
		t.Log("skipping live browser audit subtest: no Chrome/Chromium/Edge binary found")
		return
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>Zenit CLI Audit Test</title>
</head>
<body>
  <main>
    <h1>Live Audit Seite</h1>
    <img id="missing-alt-img" src="data:image/gif;base64,R0lGODlhAQABAAAAACw=" />
    <button id="empty-btn" type="button"></button>
  </main>
</body>
</html>`)
	}))
	defer ts.Close()

	var liveOut, liveErr bytes.Buffer
	handled, code = Run([]string{"audit", ts.URL}, &liveOut, &liveErr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("live audit failed: handled=%v code=%d stderr=%q", handled, code, liveErr.String())
	}
	lText := liveOut.String()
	for _, want := range []string{
		"Zenit Ops Live Browser-Audit:",
		"Gesamt-Score:",
		"(Note ",
		"Barrierefreiheit (A11y):",
		"Performance:",
		"DOM-Hygiene:",
		"Kennzahlen (Metriken):",
		"Findings (",
		"Selektor: #missing-alt-img",
	} {
		if !strings.Contains(lText, want) {
			t.Fatalf("live audit output missing %q:\n%s", want, lText)
		}
	}
}

func TestRun_HelpDocumentsV13CommandsAnd27MCPTools(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.3.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"api-routes", "audit", "49 Tools", "API-Studio"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
