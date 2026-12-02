package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

func createGraphV5TestRepo(t *testing.T, withGitHistory bool) string {
	t.Helper()
	repo := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv5cli\n\ngo 1.24.0\n")
	writeFile("internal/billing/invoice.go", `package billing

import "strings"

type InvoiceRecord struct {
	CustomerID  string
	Currency    string
	AmountCents int64
	Reference   string
}

func FormatInvoiceReference(rec InvoiceRecord) string {
	customer := strings.TrimSpace(strings.ToUpper(rec.CustomerID))
	currency := strings.TrimSpace(strings.ToUpper(rec.Currency))
	reference := strings.TrimSpace(rec.Reference)
	if customer == "" {
		customer = "UNKNOWN"
	}
	if currency == "" {
		currency = "EUR"
	}
	if reference == "" {
		reference = "INV-DEFAULT"
	}
	return customer + "-" + currency + "-" + reference
}

func CalculateInvoiceTotal(items []int64, taxPercent int64) int64 {
	var subtotal int64
	for _, item := range items {
		if item > 0 {
			subtotal += item
		}
	}
	tax := (subtotal * taxPercent) / 100
	return subtotal + tax
}
`)
	// Near-duplicate file for TF-IDF + 5-gram shingle similarity & duplicate scanning
	writeFile("internal/billing/receipt.go", `package billing

import "strings"

type ReceiptRecord struct {
	CustomerID  string
	Currency    string
	AmountCents int64
	Reference   string
}

func FormatReceiptReference(rec ReceiptRecord) string {
	customer := strings.TrimSpace(strings.ToUpper(rec.CustomerID))
	currency := strings.TrimSpace(strings.ToUpper(rec.Currency))
	reference := strings.TrimSpace(rec.Reference)
	if customer == "" {
		customer = "UNKNOWN"
	}
	if currency == "" {
		currency = "EUR"
	}
	if reference == "" {
		reference = "RCP-DEFAULT"
	}
	return customer + "-" + currency + "-" + reference
}

func CalculateReceiptTotal(items []int64, taxPercent int64) int64 {
	var subtotal int64
	for _, item := range items {
		if item > 0 {
			subtotal += item
		}
	}
	tax := (subtotal * taxPercent) / 100
	return subtotal + tax
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv5cli/internal/billing"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/invoices", func(w http.ResponseWriter, r *http.Request) {
		_ = billing.FormatInvoiceReference(billing.InvoiceRecord{CustomerID: "c1"})
		w.WriteHeader(http.StatusOK)
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv5cli/internal/api"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux)
}
`)

	if withGitHistory {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git binary required for graph-diff CLI test")
		}
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=Zenit CLI Test",
				"GIT_AUTHOR_EMAIL=cli@zenit.local",
				"GIT_COMMITTER_NAME=Zenit CLI Test",
				"GIT_COMMITTER_EMAIL=cli@zenit.local",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
			}
		}

		runGit("init")
		runGit("add", ".")
		runGit("commit", "-m", "initial commit")

		writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv5cli/internal/billing"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/invoices", func(w http.ResponseWriter, r *http.Request) {
		_ = billing.FormatInvoiceReference(billing.InvoiceRecord{CustomerID: "c1"})
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/invoices/recalculate", handleRecalculate)
}

func handleRecalculate(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = billing.CalculateInvoiceTotal([]int64{100, 200}, 19)
	}
	w.WriteHeader(http.StatusAccepted)
}
`)
		runGit("add", "internal/api/routes.go")
		runGit("commit", "-m", "add recalculate route and handler")
	}

	return repo
}

func TestRun_GraphV5Similar(t *testing.T) {
	repo := createGraphV5TestRepo(t, false)
	dataDir := t.TempDir()

	// 1. Human-readable --file similarity report
	var fileOut, fileErr bytes.Buffer
	handled, code := Run([]string{"graph-similar", repo, "--file", "internal/billing/invoice.go", "--limit", "5"}, &fileOut, &fileErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-similar --file failed: handled=%v code=%d stderr=%q", handled, code, fileErr.String())
	}
	fileText := fileOut.String()
	for _, want := range []string{
		"Zenit Ops Code-Ähnlichkeit (Graph v5):",
		"Zieldatei:",
		"internal/billing/invoice.go",
		"internal/billing/receipt.go",
		"Ähnlichste Dateien",
	} {
		if !strings.Contains(fileText, want) {
			t.Fatalf("graph-similar --file output missing %q:\n%s", want, fileText)
		}
	}

	// 2. JSON --file similarity report
	var fileJSONOut, fileJSONErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", repo, "--file=internal/billing/invoice.go", "--limit=5", "--json"}, &fileJSONOut, &fileJSONErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-similar --file --json failed: handled=%v code=%d stderr=%q", handled, code, fileJSONErr.String())
	}
	var simReport codegraph.SimilarityReport
	if err := json.Unmarshal(fileJSONOut.Bytes(), &simReport); err != nil {
		t.Fatalf("unmarshal SimilarityReport JSON: %v\n%s", err, fileJSONOut.String())
	}
	if simReport.TargetFile != "internal/billing/invoice.go" || len(simReport.Matches) == 0 {
		t.Fatalf("unexpected SimilarityReport: %+v", simReport)
	}
	if simReport.Matches[0].File != "internal/billing/receipt.go" {
		t.Fatalf("expected top match internal/billing/receipt.go, got %+v", simReport.Matches[0])
	}

	// 3. Human-readable duplicates mode (omitted --file AND explicit --duplicates)
	var dupOut, dupErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", repo, "--duplicates", "--min", "0.4", "--limit", "10"}, &dupOut, &dupErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-similar --duplicates failed: handled=%v code=%d stderr=%q", handled, code, dupErr.String())
	}
	dupText := dupOut.String()
	for _, want := range []string{
		"Zenit Ops Duplikat-Scanner (Graph v5):",
		"Schwellenwert:",
		"Duplikat-Paare:",
		"internal/billing/invoice.go",
		"internal/billing/receipt.go",
	} {
		if !strings.Contains(dupText, want) {
			t.Fatalf("graph-similar --duplicates output missing %q:\n%s", want, dupText)
		}
	}

	// 4. JSON duplicates mode (when --file is omitted)
	var dupJSONOut, dupJSONErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", repo, "--min=0.4", "--json"}, &dupJSONOut, &dupJSONErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-similar --json failed: handled=%v code=%d stderr=%q", handled, code, dupJSONErr.String())
	}
	var dupReport codegraph.DuplicateReport
	if err := json.Unmarshal(dupJSONOut.Bytes(), &dupReport); err != nil {
		t.Fatalf("unmarshal DuplicateReport JSON: %v\n%s", err, dupJSONOut.String())
	}
	if dupReport.DuplicateCount < 1 || len(dupReport.Pairs) < 1 {
		t.Fatalf("expected at least 1 duplicate pair, got %+v", dupReport)
	}

	// 5. Help & validation errors
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", "--help"}, &helpOut, &helpErr, "1.7.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-similar") {
		t.Fatalf("graph-similar --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badMinOut, badMinErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", repo, "--min", "1.5"}, &badMinOut, &badMinErr, "1.7.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --min 1.5, got handled=%v code=%d", handled, code)
	}

	var badLimOut, badLimErr bytes.Buffer
	handled, code = Run([]string{"graph-similar", repo, "--limit", "0"}, &badLimOut, &badLimErr, "1.7.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --limit 0, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV5Diff(t *testing.T) {
	repo := createGraphV5TestRepo(t, true)
	dataDir := t.TempDir()

	// 1. Human-readable German architectural diff
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"graph-diff", repo, "--base", "HEAD~1"}, &out, &errBuf, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-diff failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	text := out.String()
	for _, want := range []string{
		"Zenit Ops Git-Architektur-Diff (Graph v5):",
		"Vergleich:",
		"HEAD~1",
		"Risiko:",
		"Symbole:",
		"Zyklen-Delta:",
		"API-Routen-Delta:",
		"Datei-Deltas",
		"internal/api/routes.go",
		"handleRecalculate",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("graph-diff output missing %q:\n%s", want, text)
		}
	}

	// 2. JSON output
	var jsonOut, jsonErr bytes.Buffer
	handled, code = Run([]string{"graph-diff", repo, "--base=HEAD~1", "--json"}, &jsonOut, &jsonErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-diff --json failed: handled=%v code=%d stderr=%q", handled, code, jsonErr.String())
	}
	var diffReport codegraph.GitArchDiffReport
	if err := json.Unmarshal(jsonOut.Bytes(), &diffReport); err != nil {
		t.Fatalf("unmarshal GitArchDiffReport JSON: %v\n%s", err, jsonOut.String())
	}
	if diffReport.BaseRef != "HEAD~1" || diffReport.ChangedFiles < 1 || diffReport.AddedSymbols < 1 {
		t.Fatalf("unexpected GitArchDiffReport: %+v", diffReport)
	}
	if len(diffReport.NewRoutes) == 0 || len(diffReport.FileDeltas) == 0 {
		t.Fatalf("expected new routes and file deltas, got %+v", diffReport)
	}

	// 3. Help & errors
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-diff", "--help"}, &helpOut, &helpErr, "1.7.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-diff") {
		t.Fatalf("graph-diff --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badFlagOut, badFlagErr bytes.Buffer
	handled, code = Run([]string{"graph-diff", "--unknown-flag"}, &badFlagOut, &badFlagErr, "1.7.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}

	var badRefOut, badRefErr bytes.Buffer
	handled, code = Run([]string{"graph-diff", repo, "--base", "refs/does/not/exist"}, &badRefOut, &badRefErr, "1.7.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for unresolvable git ref, got handled=%v code=%d stderr=%q", handled, code, badRefErr.String())
	}
}

func TestRun_GraphV5Bench(t *testing.T) {
	repo := createGraphV5TestRepo(t, false)
	dataDir := t.TempDir()

	// 1. Human-readable German scorecard
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"graph-bench", repo}, &out, &errBuf, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-bench failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	text := out.String()
	for _, want := range []string{
		"Zenit Ops Graph-Engine-Benchmark (Graph v5):",
		"Performance-Note:",
		"Cold Build:",
		"Warm Cache Build:",
		"Speedup:",
		"Cache-Hit:",
		"Speicherverbrauch:",
		"KB",
		"Index-Aufbau:",
		"BM25-Suche:",
		"GQL-Abfrage:",
		"Impact-BFS:",
		"Context-Pack:",
		"µs",
		"Ähnlichkeit:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("graph-bench output missing %q:\n%s", want, text)
		}
	}

	// 2. JSON output
	var jsonOut, jsonErr bytes.Buffer
	handled, code = Run([]string{"graph-bench", repo, "--json"}, &jsonOut, &jsonErr, "1.7.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-bench --json failed: handled=%v code=%d stderr=%q", handled, code, jsonErr.String())
	}
	var benchReport codegraph.GraphBenchmarkReport
	if err := json.Unmarshal(jsonOut.Bytes(), &benchReport); err != nil {
		t.Fatalf("unmarshal GraphBenchmarkReport JSON: %v\n%s", err, jsonOut.String())
	}
	if benchReport.Grade != "S" && benchReport.Grade != "A" && benchReport.Grade != "B" && benchReport.Grade != "C" {
		t.Fatalf("unexpected benchmark grade: %q", benchReport.Grade)
	}
	if benchReport.TotalFiles == 0 || benchReport.TotalNodes == 0 || strings.TrimSpace(benchReport.Summary) == "" {
		t.Fatalf("unexpected GraphBenchmarkReport: %+v", benchReport)
	}

	// 3. Help & validation errors
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-bench", "--help"}, &helpOut, &helpErr, "1.7.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-bench") {
		t.Fatalf("graph-bench --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"graph-bench", "--unknown-flag"}, &badOut, &badErr, "1.7.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV5Brief(t *testing.T) {
	repo := createGraphV5TestRepo(t, false)
	dataDir := t.TempDir()

	// 1. Human-readable Markdown brief output
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"graph-brief", repo, "--tokens", "700"}, &out, &errBuf, "1.8.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-brief failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	text := out.String()
	for _, want := range []string{
		"# Code Knowledge Graph",
		"Architektur-Gesundheit",
		"Guardrails",
		"zenit_graph_context_pack",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("graph-brief human output missing %q:\n%s", want, text)
		}
	}

	// Ensure --write was NOT set so .zenit-graph/agent-brief.md does not exist yet
	briefPath := filepath.Join(repo, ".zenit-graph", "agent-brief.md")
	if _, err := os.Stat(briefPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist without --write", briefPath)
	}

	// 2. JSON output without --write
	var jsonOut, jsonErr bytes.Buffer
	handled, code = Run([]string{"graph-brief", repo, "--tokens=600", "--json"}, &jsonOut, &jsonErr, "1.8.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-brief --json failed: handled=%v code=%d stderr=%q", handled, code, jsonErr.String())
	}
	var briefReport codegraph.AgentBriefReport
	if err := json.Unmarshal(jsonOut.Bytes(), &briefReport); err != nil {
		t.Fatalf("unmarshal AgentBriefReport JSON: %v\n%s", err, jsonOut.String())
	}
	if briefReport.TotalFiles == 0 || briefReport.TotalNodes == 0 || briefReport.HealthGrade == "" || briefReport.EstimatedTokens <= 0 {
		t.Fatalf("unexpected AgentBriefReport: %+v", briefReport)
	}
	if strings.TrimSpace(briefReport.BriefMarkdown) == "" || strings.TrimSpace(briefReport.Summary) == "" {
		t.Fatalf("expected non-empty briefMarkdown and summary: %+v", briefReport)
	}
	if briefReport.WrittenPath != "" {
		t.Fatalf("expected empty writtenPath without --write, got %q", briefReport.WrittenPath)
	}

	// 3. --write + --json writes .zenit-graph/agent-brief.md and sets writtenPath
	var writeOut, writeErr bytes.Buffer
	handled, code = Run([]string{"graph-brief", repo, "--tokens", "800", "--write", "--json"}, &writeOut, &writeErr, "1.8.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-brief --write --json failed: handled=%v code=%d stderr=%q", handled, code, writeErr.String())
	}
	var writtenReport codegraph.AgentBriefReport
	if err := json.Unmarshal(writeOut.Bytes(), &writtenReport); err != nil {
		t.Fatalf("unmarshal written AgentBriefReport JSON: %v\n%s", err, writeOut.String())
	}
	if writtenReport.WrittenPath != briefPath {
		t.Fatalf("expected writtenPath=%q, got %q", briefPath, writtenReport.WrittenPath)
	}
	diskBytes, err := os.ReadFile(briefPath)
	if err != nil {
		t.Fatalf("expected %s to be written on disk: %v", briefPath, err)
	}
	if string(diskBytes) != writtenReport.BriefMarkdown {
		t.Fatalf("disk agent-brief.md does not match report BriefMarkdown")
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude")); !os.IsNotExist(err) {
		t.Fatalf(".claude directory must NEVER be created")
	}

	// 4. Help & validation errors
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-brief", "--help"}, &helpOut, &helpErr, "1.8.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-brief") {
		t.Fatalf("graph-brief --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badTokOut, badTokErr bytes.Buffer
	handled, code = Run([]string{"graph-brief", repo, "--tokens", "0"}, &badTokOut, &badTokErr, "1.8.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --tokens 0, got handled=%v code=%d", handled, code)
	}

	var badFlagOut, badFlagErr bytes.Buffer
	handled, code = Run([]string{"graph-brief", "--unknown-flag"}, &badFlagOut, &badFlagErr, "1.8.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV5HelpDocumentsCommandsAnd49Tools(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.9.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"zenit-ops graph-similar",
		"zenit-ops graph-diff",
		"zenit-ops graph-bench",
		"zenit-ops graph-brief",
		"zenit-ops migrate-agent",
		"64 Tools",
		"Graph Intelligence v2/v3/v4/v5",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
