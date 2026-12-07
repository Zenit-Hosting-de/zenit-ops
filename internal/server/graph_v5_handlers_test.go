package server

import (
	"bytes"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type graphV5Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func runGitFixtureCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Zenit Test",
		"GIT_AUTHOR_EMAIL=test@zenit-ops.local",
		"GIT_COMMITTER_NAME=Zenit Test",
		"GIT_COMMITTER_EMAIL=test@zenit-ops.local",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\noutput:\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func createGraphV5FixtureRepo(t *testing.T, name string) graphV5Fixture {
	t.Helper()

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (Graph v5 - " + name + ")\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.7.0\",\n  \"fixture\": \"" + name + "\"\n}\n"

	initialFiles := map[string]string{
		"go.mod": "module example.com/zenit-graphv5-" + name + "\n\ngo 1.22\n",
		"internal/billing/types.go": `package billing

type Invoice struct {
	ID            string ` + "`json:\"id\"`" + `
	CustomerID    string ` + "`json:\"customerId\"`" + `
	SubtotalCent  int    ` + "`json:\"subtotalCent\"`" + `
	DiscountCent  int    ` + "`json:\"discountCent\"`" + `
	TaxRatePct    int    ` + "`json:\"taxRatePct\"`" + `
	CurrencyCode  string ` + "`json:\"currencyCode\"`" + `
}

type InvoiceBreakdown struct {
	InvoiceID    string ` + "`json:\"invoiceId\"`" + `
	NetCent      int    ` + "`json:\"netCent\"`" + `
	TaxCent      int    ` + "`json:\"taxCent\"`" + `
	GrossCent    int    ` + "`json:\"grossCent\"`" + `
	CurrencyCode string ` + "`json:\"currencyCode\"`" + `
}
`,
		"internal/billing/repo.go": `package billing

func LoadInvoice(id string) Invoice {
	return Invoice{
		ID:           id,
		CustomerID:   "cust-001",
		SubtotalCent: 10000,
		DiscountCent: 1000,
		TaxRatePct:   19,
		CurrencyCode: "EUR",
	}
}
`,
		// Substantial file (>15 non-empty lines, >20 tokens) for similarity & duplicate detection.
		"internal/billing/invoice_calc.go": `package billing

import "fmt"

func ComputeInvoiceTotal(id string) int {
	inv := LoadInvoice(id)
	breakdown := BuildInvoiceBreakdown(inv)
	return breakdown.GrossCent
}

func BuildInvoiceBreakdown(inv Invoice) InvoiceBreakdown {
	netCent := inv.SubtotalCent - inv.DiscountCent
	if netCent < 0 {
		netCent = 0
	}
	taxRate := inv.TaxRatePct
	if taxRate < 0 {
		taxRate = 0
	}
	taxCent := (netCent * taxRate) / 100
	grossCent := netCent + taxCent
	currency := inv.CurrencyCode
	if currency == "" {
		currency = "EUR"
	}
	return InvoiceBreakdown{
		InvoiceID:    inv.ID,
		NetCent:      netCent,
		TaxCent:      taxCent,
		GrossCent:    grossCent,
		CurrencyCode: currency,
	}
}

func FormatInvoiceLedgerLine(inv Invoice) string {
	bd := BuildInvoiceBreakdown(inv)
	return fmt.Sprintf("invoice=%s customer=%s net=%d tax=%d gross=%d %s",
		inv.ID, inv.CustomerID, bd.NetCent, bd.TaxCent, bd.GrossCent, bd.CurrencyCode)
}
`,
		// Near-duplicate of invoice_calc.go to reliably trigger FindSimilarFiles & DetectDuplicates.
		"internal/billing/invoice_calc_legacy.go": `package billing

import "fmt"

func ComputeLegacyInvoiceTotal(id string) int {
	inv := LoadInvoice(id)
	breakdown := BuildLegacyInvoiceBreakdown(inv)
	return breakdown.GrossCent
}

func BuildLegacyInvoiceBreakdown(inv Invoice) InvoiceBreakdown {
	netCent := inv.SubtotalCent - inv.DiscountCent
	if netCent < 0 {
		netCent = 0
	}
	taxRate := inv.TaxRatePct
	if taxRate < 0 {
		taxRate = 0
	}
	taxCent := (netCent * taxRate) / 100
	grossCent := netCent + taxCent
	currency := inv.CurrencyCode
	if currency == "" {
		currency = "EUR"
	}
	return InvoiceBreakdown{
		InvoiceID:    inv.ID,
		NetCent:      netCent,
		TaxCent:      taxCent,
		GrossCent:    grossCent,
		CurrencyCode: currency,
	}
}

func FormatLegacyInvoiceLedgerLine(inv Invoice) string {
	bd := BuildLegacyInvoiceBreakdown(inv)
	return fmt.Sprintf("legacy invoice=%s customer=%s net=%d tax=%d gross=%d %s",
		inv.ID, inv.CustomerID, bd.NetCent, bd.TaxCent, bd.GrossCent, bd.CurrencyCode)
}
`,
		"internal/billing/invoice_calc_test.go": `package billing

import "testing"

func TestComputeInvoiceTotal(t *testing.T) {
	got := ComputeInvoiceTotal("inv-42")
	if got != 10710 {
		t.Fatalf("got %d, want 10710", got)
	}
}
`,
		"internal/api/routes.go": `package api

import (
	"encoding/json"
	"net/http"

	"example.com/zenit-graphv5-` + name + `/internal/billing"
)

func HandleGetInvoiceTotal(w http.ResponseWriter, r *http.Request) {
	total := billing.ComputeInvoiceTotal("inv-42")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"total": total})
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/invoices/total", HandleGetInvoiceTotal)
}
`,
		"frontend/src/app/invoices.service.ts": `export class InvoicesService {
	constructor(private readonly http: any) {}

	loadInvoiceTotal() {
		return this.http.get('/api/v1/invoices/total');
	}
}
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	writeFixtureFiles(t, repoDir, initialFiles)

	// Initialize real git repository with commit 1.
	runGitFixtureCmd(t, repoDir, "init")
	runGitFixtureCmd(t, repoDir, "add", ".")
	runGitFixtureCmd(t, repoDir, "commit", "-m", "initial billing architecture")

	// Commit 2: modify routes.go to add a new handler + route, and add a new audit module.
	commit2Files := map[string]string{
		"internal/api/routes.go": `package api

import (
	"encoding/json"
	"net/http"

	"example.com/zenit-graphv5-` + name + `/internal/billing"
)

func HandleGetInvoiceTotal(w http.ResponseWriter, r *http.Request) {
	total := billing.ComputeInvoiceTotal("inv-42")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"total": total})
}

func HandleExportInvoiceAudit(w http.ResponseWriter, r *http.Request) {
	inv := billing.LoadInvoice("inv-42")
	line := billing.FormatInvoiceLedgerLine(inv)
	if line == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"audit": line})
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/invoices/total", HandleGetInvoiceTotal)
	mux.HandleFunc("GET /api/v1/invoices/audit", HandleExportInvoiceAudit)
}
`,
		"internal/audit/ledger.go": `package audit

import "example.com/zenit-graphv5-` + name + `/internal/billing"

func BuildAuditRecord(invoiceID string) string {
	inv := billing.LoadInvoice(invoiceID)
	if inv.ID == "" {
		return "unknown"
	}
	return billing.FormatInvoiceLedgerLine(inv)
}
`,
	}
	writeFixtureFiles(t, repoDir, commit2Files)
	runGitFixtureCmd(t, repoDir, "add", ".")
	runGitFixtureCmd(t, repoDir, "commit", "-m", "add invoice audit route and module")

	return graphV5Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func (f graphV5Fixture) assertClaudeUntouched(t *testing.T) {
	t.Helper()

	gotMD, err := os.ReadFile(filepath.Join(f.repoDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if string(gotMD) != f.claudeMDContent {
		t.Fatalf("CLAUDE.md was modified!\ngot:  %q\nwant: %q", string(gotMD), f.claudeMDContent)
	}

	gotSettings, err := os.ReadFile(filepath.Join(f.repoDir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	if string(gotSettings) != f.claudeSettingsContent {
		t.Fatalf(".claude/settings.json was modified!\ngot:  %q\nwant: %q", string(gotSettings), f.claudeSettingsContent)
	}
}

func addGraphV5Workspace(t *testing.T, env *integrationEnv, name, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            repoDir,
		"group":           "GraphV5",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestGraphV5EndpointsEndToEnd(t *testing.T) {
	env := newIntegrationEnv(t, "graphv5-token")
	fix := createGraphV5FixtureRepo(t, "e2e")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV5Workspace(t, env, "graphv5-core", fix.repoDir)

	// -------------------------------------------------------------------------
	// 1. GET /api/workspaces/{id}/graph/similar
	// -------------------------------------------------------------------------
	// Missing or blank file parameter -> 400 Bad Request
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/similar", nil, http.StatusBadRequest)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/similar?file=%20%20", nil, http.StatusBadRequest)
	// Missing workspace / missing layer -> 404 Not Found
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/similar?file=internal/billing/invoice_calc.go", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/similar?file=internal/billing/invoice_calc.go&layer=nonexistent", nil, http.StatusNotFound)

	similarURL := "/api/workspaces/" + ws.ID + "/graph/similar?file=" + url.QueryEscape("internal/billing/invoice_calc.go") + "&limit=5"
	rawSim := env.doJSON(t, http.MethodGet, similarURL, nil, http.StatusOK)
	simReport := decodeJSON[codegraph.SimilarityReport](t, rawSim)
	if simReport.TargetFile != "internal/billing/invoice_calc.go" {
		t.Fatalf("expected targetFile=internal/billing/invoice_calc.go, got %q", simReport.TargetFile)
	}
	if simReport.AnalyzedFiles < 2 {
		t.Fatalf("expected analyzedFiles >= 2, got %d", simReport.AnalyzedFiles)
	}
	if len(simReport.Matches) == 0 {
		t.Fatalf("expected at least 1 similar file match, got none: %+v", simReport)
	}
	if simReport.Matches[0].File != "internal/billing/invoice_calc_legacy.go" {
		t.Fatalf("expected top similar match to be internal/billing/invoice_calc_legacy.go, got %+v", simReport.Matches)
	}
	if simReport.Matches[0].Similarity < 0.50 {
		t.Fatalf("expected high similarity >= 0.50 for near-duplicate file, got %.4f", simReport.Matches[0].Similarity)
	}
	if simReport.Summary == "" {
		t.Fatalf("expected non-empty similarity summary")
	}
	for _, m := range simReport.Matches {
		if strings.Contains(m.File, ".env") || strings.Contains(m.File, ".git/") {
			t.Fatalf("similarity leaked protected secret/system file: %+v", m)
		}
	}

	// -------------------------------------------------------------------------
	// 2. GET /api/workspaces/{id}/graph/duplicates
	// -------------------------------------------------------------------------
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/duplicates", nil, http.StatusNotFound)

	rawDup := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/duplicates?minSimilarity=0.45&limit=10", nil, http.StatusOK)
	dupReport := decodeJSON[codegraph.DuplicateReport](t, rawDup)
	if dupReport.AnalyzedFiles < 2 {
		t.Fatalf("expected duplicates analyzedFiles >= 2, got %d", dupReport.AnalyzedFiles)
	}
	if dupReport.DuplicateCount < 1 || len(dupReport.Pairs) == 0 {
		t.Fatalf("expected at least 1 duplicate pair, got %+v", dupReport)
	}
	foundLegacyPair := false
	for _, p := range dupReport.Pairs {
		if (p.FileA == "internal/billing/invoice_calc.go" && p.FileB == "internal/billing/invoice_calc_legacy.go") ||
			(p.FileB == "internal/billing/invoice_calc.go" && p.FileA == "internal/billing/invoice_calc_legacy.go") {
			foundLegacyPair = true
		}
	}
	if !foundLegacyPair {
		t.Fatalf("expected duplicate pair between invoice_calc.go and invoice_calc_legacy.go, got %+v", dupReport.Pairs)
	}
	if dupReport.Summary == "" {
		t.Fatalf("expected non-empty duplicates summary")
	}

	// Default query params (no minSimilarity/limit) must also succeed cleanly.
	rawDupDefault := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/duplicates", nil, http.StatusOK)
	dupDefault := decodeJSON[codegraph.DuplicateReport](t, rawDupDefault)
	if dupDefault.MinSimilarity != 0.50 {
		t.Fatalf("expected default minSimilarity == 0.50, got %.2f", dupDefault.MinSimilarity)
	}

	// -------------------------------------------------------------------------
	// 3. GET /api/workspaces/{id}/graph/git-diff
	// -------------------------------------------------------------------------
	// Invalid / unknown git refs must return 400 Bad Request
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/git-diff?base=refs/heads/nonexistent-branch-xyz", nil, http.StatusBadRequest)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/git-diff?base="+url.QueryEscape("HEAD;rm -rf /"), nil, http.StatusBadRequest)
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/git-diff", nil, http.StatusNotFound)

	// Default base=HEAD~1 against real 2-commit git repo
	rawDiff := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/git-diff", nil, http.StatusOK)
	diffReport := decodeJSON[codegraph.GitArchDiffReport](t, rawDiff)
	if diffReport.BaseRef != "HEAD~1" {
		t.Fatalf("expected baseRef=HEAD~1, got %q", diffReport.BaseRef)
	}
	if diffReport.BaseCommit == "" || diffReport.HeadCommit == "" || diffReport.BaseCommit == diffReport.HeadCommit {
		t.Fatalf("expected distinct non-empty commits, got base=%q head=%q", diffReport.BaseCommit, diffReport.HeadCommit)
	}
	if diffReport.ChangedFiles < 2 {
		t.Fatalf("expected changedFiles >= 2 (routes.go + audit/ledger.go), got %+v", diffReport)
	}
	if diffReport.AddedFiles < 1 || diffReport.ModifiedFiles < 1 {
		t.Fatalf("expected addedFiles >= 1 and modifiedFiles >= 1, got %+v", diffReport)
	}
	if diffReport.AddedSymbols < 1 {
		t.Fatalf("expected addedSymbols >= 1, got %+v", diffReport)
	}
	foundAuditDelta := false
	for _, fd := range diffReport.FileDeltas {
		if fd.File == "internal/audit/ledger.go" && fd.Status == "added" {
			foundAuditDelta = true
			break
		}
	}
	if !foundAuditDelta {
		t.Fatalf("expected FileDeltas to include added internal/audit/ledger.go, got %+v", diffReport.FileDeltas)
	}
	if diffReport.Summary == "" {
		t.Fatalf("expected non-empty git arch diff summary")
	}

	// -------------------------------------------------------------------------
	// 4. POST /api/workspaces/{id}/graph/refactor-preview
	// -------------------------------------------------------------------------
	// Validation errors -> 400 Bad Request
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/refactor-preview", map[string]any{
		"symbol": "",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/refactor-preview", map[string]any{
		"symbol": "   ",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/missing-ws/graph/refactor-preview", map[string]any{
		"symbol": "ComputeInvoiceTotal",
	}, http.StatusNotFound)

	// Clean rename preview (no conflict) + verify disk file remains unmodified (dry-run)
	calcBefore, err := os.ReadFile(filepath.Join(fix.repoDir, "internal/billing/invoice_calc.go"))
	if err != nil {
		t.Fatalf("read invoice_calc.go before refactor preview: %v", err)
	}

	rawRefClean := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/refactor-preview", map[string]any{
		"symbol":  "ComputeInvoiceTotal",
		"newName": "CalculateInvoiceGrandTotal",
	}, http.StatusOK)
	refClean := decodeJSON[codegraph.SymbolRefactorPreview](t, rawRefClean)
	if refClean.Symbol != "ComputeInvoiceTotal" || refClean.NewName != "CalculateInvoiceGrandTotal" {
		t.Fatalf("unexpected symbol/newName in refactor preview: %+v", refClean)
	}
	if refClean.NameConflict {
		t.Fatalf("expected nameConflict=false for fresh name, got conflictDetail=%q", refClean.ConflictDetail)
	}
	if refClean.TotalReferences < 3 || refClean.AffectedFiles < 3 {
		t.Fatalf("expected >= 3 references across >= 3 files (calc, test, routes), got refs=%d files=%d (%+v)",
			refClean.TotalReferences, refClean.AffectedFiles, refClean)
	}
	foundPreviewLine := false
	for _, occ := range refClean.Occurrences {
		if strings.Contains(occ.PreviewLine, "CalculateInvoiceGrandTotal") {
			foundPreviewLine = true
			break
		}
	}
	if !foundPreviewLine {
		t.Fatalf("expected occurrence previewLine containing CalculateInvoiceGrandTotal, got %+v", refClean.Occurrences)
	}
	if len(refClean.RecommendedTests) == 0 {
		t.Fatalf("expected recommendedTests to include invoice_calc_test.go, got %+v", refClean)
	}
	calcAfter, err := os.ReadFile(filepath.Join(fix.repoDir, "internal/billing/invoice_calc.go"))
	if err != nil {
		t.Fatalf("read invoice_calc.go after refactor preview: %v", err)
	}
	if string(calcAfter) != string(calcBefore) {
		t.Fatalf("refactor-preview must be dry-run only, but invoice_calc.go was modified on disk")
	}

	// Rename preview WITH conflict detection (LoadInvoice already exists in internal/billing)
	rawRefConflict := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/refactor-preview", map[string]any{
		"symbol":  "ComputeInvoiceTotal",
		"newName": "LoadInvoice",
	}, http.StatusOK)
	refConflict := decodeJSON[codegraph.SymbolRefactorPreview](t, rawRefConflict)
	if !refConflict.NameConflict {
		t.Fatalf("expected nameConflict=true when renaming ComputeInvoiceTotal -> LoadInvoice, got %+v", refConflict)
	}
	if strings.TrimSpace(refConflict.ConflictDetail) == "" {
		t.Fatalf("expected non-empty conflictDetail when nameConflict=true")
	}

	// -------------------------------------------------------------------------
	// 5. POST /api/workspaces/{id}/graph/memory-sync (empty body + idempotency + memStore persistence)
	// -------------------------------------------------------------------------
	env.doJSON(t, http.MethodPost, "/api/workspaces/missing-ws/graph/memory-sync", nil, http.StatusNotFound)

	// First sync with empty body (EOF tolerated cleanly)
	rawSync1 := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/memory-sync", nil, http.StatusOK)
	sync1 := decodeJSON[codegraph.MemorySyncReport](t, rawSync1)
	if sync1.WorkspaceID != ws.ID {
		t.Fatalf("expected workspaceId=%s, got %q", ws.ID, sync1.WorkspaceID)
	}
	if sync1.Created < 1 {
		t.Fatalf("expected created >= 1 on initial memory-sync, got %+v", sync1)
	}
	if sync1.Updated != 0 || sync1.Unchanged != 0 {
		t.Fatalf("expected updated=0 and unchanged=0 on initial sync, got %+v", sync1)
	}
	if len(sync1.Items) != sync1.Created {
		t.Fatalf("expected len(items)==%d, got %d", sync1.Created, len(sync1.Items))
	}
	if sync1.Summary == "" {
		t.Fatalf("expected non-empty memory-sync summary")
	}

	// Verify entries persisted in memStore
	persisted1 := env.srv.deps.Memory.List(ws.ID, "")
	if len(persisted1) < sync1.Created {
		t.Fatalf("expected >= %d persisted entries in memStore, got %d", sync1.Created, len(persisted1))
	}
	foundGraphEntry := false
	for _, entry := range persisted1 {
		if strings.HasPrefix(entry.Title, "[Graph]") && entry.Source == "codegraph-auto" {
			foundGraphEntry = true
			break
		}
	}
	if !foundGraphEntry {
		t.Fatalf("expected persisted [Graph] entry with source=codegraph-auto in memStore, got %+v", persisted1)
	}

	// Second sync with empty JSON object must be 100% idempotent
	rawSync2 := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/memory-sync", map[string]any{}, http.StatusOK)
	sync2 := decodeJSON[codegraph.MemorySyncReport](t, rawSync2)
	if sync2.Created != 0 || sync2.Updated != 0 || sync2.Unchanged != sync1.Created {
		t.Fatalf("expected idempotent 2nd sync (created=0, updated=0, unchanged=%d), got %+v", sync1.Created, sync2)
	}
	persisted2 := env.srv.deps.Memory.List(ws.ID, "")
	if len(persisted2) != len(persisted1) {
		t.Fatalf("expected memStore entry count to stay %d after idempotent sync, got %d", len(persisted1), len(persisted2))
	}

	// -------------------------------------------------------------------------
	// 6. POST /api/workspaces/{id}/graph/benchmark (empty body + valid grade/metrics)
	// -------------------------------------------------------------------------
	env.doJSON(t, http.MethodPost, "/api/workspaces/missing-ws/graph/benchmark", nil, http.StatusNotFound)

	rawBench := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/benchmark", nil, http.StatusOK)
	bench := decodeJSON[codegraph.GraphBenchmarkReport](t, rawBench)
	if bench.TotalFiles < 5 || bench.TotalNodes < 5 {
		t.Fatalf("expected totalFiles >= 5 and totalNodes >= 5, got %+v", bench)
	}
	switch bench.Grade {
	case "S", "A", "B", "C":
	default:
		t.Fatalf("expected valid benchmark grade (S/A/B/C), got %q", bench.Grade)
	}
	if bench.ColdBuildMs < 0 || bench.WarmBuildMs < 0 {
		t.Fatalf("expected non-negative build timings, got cold=%d warm=%d", bench.ColdBuildMs, bench.WarmBuildMs)
	}
	if bench.SpeedupFactor <= 0 {
		t.Fatalf("expected speedupFactor > 0, got %.2f", bench.SpeedupFactor)
	}
	if bench.CacheHitRate < 0 || bench.CacheHitRate > 100 {
		t.Fatalf("expected cacheHitRate in [0,100], got %.2f", bench.CacheHitRate)
	}
	if bench.MemoryAllocKB == 0 {
		t.Fatalf("expected memoryAllocKB > 0")
	}
	if bench.Summary == "" {
		t.Fatalf("expected non-empty benchmark summary")
	}

	// -------------------------------------------------------------------------
	// 7. GET /api/workspaces/{id}/graph/brief (v1.8.0: Agent Brief + ?maxTokens & ?write=true)
	// -------------------------------------------------------------------------
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/brief", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/brief?layer=nonexistent", nil, http.StatusNotFound)

	// Default brief (read-only, no file write)
	rawBriefDefault := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/brief", nil, http.StatusOK)
	briefDefault := decodeJSON[codegraph.AgentBriefReport](t, rawBriefDefault)
	if briefDefault.TotalFiles < 5 || briefDefault.TotalNodes < 5 {
		t.Fatalf("expected totalFiles >= 5 and totalNodes >= 5 in brief, got %+v", briefDefault)
	}
	if strings.TrimSpace(briefDefault.BriefMarkdown) == "" {
		t.Fatalf("expected non-empty briefMarkdown")
	}
	if briefDefault.EstimatedTokens <= 0 {
		t.Fatalf("expected estimatedTokens > 0, got %d", briefDefault.EstimatedTokens)
	}
	if briefDefault.WrittenPath != "" {
		t.Fatalf("expected empty writtenPath when write is omitted, got %q", briefDefault.WrittenPath)
	}
	if briefDefault.Summary == "" {
		t.Fatalf("expected non-empty brief summary")
	}
	if strings.Contains(briefDefault.BriefMarkdown, ".env") || strings.Contains(briefDefault.BriefMarkdown, ".git/") {
		t.Fatalf("agent brief leaked protected secret/system path: %s", briefDefault.BriefMarkdown)
	}

	// Token-budgeted brief WITH write=true -> persists .zenit-graph/agent-brief.md
	rawBriefWrite := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/brief?maxTokens=600&write=true", nil, http.StatusOK)
	briefWrite := decodeJSON[codegraph.AgentBriefReport](t, rawBriefWrite)
	if strings.TrimSpace(briefWrite.BriefMarkdown) == "" {
		t.Fatalf("expected non-empty briefMarkdown with maxTokens=600&write=true")
	}
	expectedBriefPath := filepath.Join(fix.repoDir, ".zenit-graph", "agent-brief.md")
	if filepath.Clean(briefWrite.WrittenPath) != filepath.Clean(expectedBriefPath) {
		t.Fatalf("expected writtenPath=%q, got %q", expectedBriefPath, briefWrite.WrittenPath)
	}
	briefFileBytes, err := os.ReadFile(expectedBriefPath)
	if err != nil {
		t.Fatalf("expected %s to exist after write=true: %v", expectedBriefPath, err)
	}
	if strings.TrimSpace(string(briefFileBytes)) == "" {
		t.Fatalf("expected non-empty %s content", expectedBriefPath)
	}
	if string(briefFileBytes) != briefWrite.BriefMarkdown {
		t.Fatalf("disk brief content mismatch with response briefMarkdown")
	}
}

func TestGraphV5MemorySyncUnavailableWhenMemoryNil(t *testing.T) {
	env := newIntegrationEnv(t, "graphv5-nil-mem")
	fix := createGraphV5FixtureRepo(t, "nilmem")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV5Workspace(t, env, "graphv5-nilmem", fix.repoDir)

	origMem := env.srv.deps.Memory
	env.srv.deps.Memory = nil
	t.Cleanup(func() { env.srv.deps.Memory = origMem })

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/memory-sync", nil, http.StatusServiceUnavailable)
}

func TestGraphV5InvalidJSONBodiesRejected(t *testing.T) {
	env := newIntegrationEnv(t, "graphv5-badjson")
	fix := createGraphV5FixtureRepo(t, "badjson")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV5Workspace(t, env, "graphv5-badjson", fix.repoDir)

	for _, ep := range []string{
		"/api/workspaces/" + ws.ID + "/graph/refactor-preview",
		"/api/workspaces/" + ws.ID + "/graph/memory-sync",
		"/api/workspaces/" + ws.ID + "/graph/benchmark",
	} {
		req, err := http.NewRequest(http.MethodPost, env.ts.URL+ep, bytes.NewBufferString("{bad-json"))
		if err != nil {
			t.Fatalf("new request %s: %v", ep, err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatalf("do %s: %v", ep, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST %s with invalid JSON: got %d, want 400", ep, resp.StatusCode)
		}
	}
}

func TestGraphV5ProtectedPathRejected(t *testing.T) {
	env := newIntegrationEnv(t, "graphv5-guard")
	fix := createGraphV5FixtureRepo(t, "protected")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV5Workspace(t, env, "graphv5-protected", fix.repoDir)

	// Verify .agent/ layer works cleanly (vendor-neutral standard is NOT blocked).
	agentDir := filepath.Join(fix.repoDir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "README.md"), []byte("# Agent\n"), 0o644); err != nil {
		t.Fatalf("write .agent/README.md: %v", err)
	}
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/layers", map[string]any{
		"layers": []config.LayerConfig{
			{ID: "agentdir", Name: "Agent Dir", Role: "other", Path: agentDir},
		},
	}, http.StatusOK)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/brief?layer=agentdir", nil, http.StatusOK)

	// Attach a protected .git/hooks layer to ensure both PUT /layers and every v5 endpoint return 403 Forbidden.
	protectedDir := filepath.Join(fix.repoDir, ".git", "hooks")
	if err := os.MkdirAll(protectedDir, 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	injectProtectedLayerForTest(t, env, ws.ID, config.LayerConfig{
		ID:   "secret",
		Name: "Protected Git Hooks",
		Role: "other",
		Path: protectedDir,
	})

	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/similar?file=pre-commit&layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/duplicates?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/git-diff?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/brief?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/brief?layer=secret&write=true", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/refactor-preview", map[string]any{
		"layer":  "secret",
		"symbol": "protected",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/memory-sync", map[string]any{
		"layer": "secret",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/benchmark", map[string]any{
		"layer": "secret",
	}, http.StatusForbidden)
}

func TestWritingRoutesNeedPOST(t *testing.T) {
	env := newIntegrationEnv(t, "cross-site-get-token")
	repoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := addTestWorkspace(t, env, "cross-site", repoDir)

	do := func(method, path string, hdr map[string]string) int {
		t.Helper()
		req, err := http.NewRequest(method, env.ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	base := "/api/workspaces/" + ws.ID
	brief := filepath.Join(repoDir, ".zenit-graph", "agent-brief.md")
	history := filepath.Join(repoDir, ".zenit-graph", "history.jsonl")
	writing := []string{base + "/graph/brief?write=true", base + "/graph/history"}
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site"}
	// GET forms stay available but are pure reads, so a cross-site GET has no side effect.
	for _, path := range append(writing, base+"/graph/brief") {
		if got := do(http.MethodGet, path, crossSite); got != http.StatusOK {
			t.Fatalf("GET %s: got %d, want 200", path, got)
		}
	}
	// The writing POST forms are covered by the global CSRF check.
	for _, hdr := range []map[string]string{crossSite, {"Origin": "https://evil.example"}} {
		for _, path := range append(writing, base+"/forge/releases/plan?fetchTags=true") {
			if got := do(http.MethodPost, path, hdr); got != http.StatusForbidden {
				t.Fatalf("POST %s with %v: got %d, want 403", path, hdr, got)
			}
		}
	}
	for _, p := range []string{brief, history} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("GET or cross-site POST wrote %s: %v", p, err)
		}
	}

	sameOrigin := map[string]string{"Sec-Fetch-Site": "same-origin"}
	for _, path := range writing {
		if got := do(http.MethodPost, path, sameOrigin); got != http.StatusOK {
			t.Fatalf("same-origin POST %s: got %d", path, got)
		}
	}
	for _, p := range []string{brief, history} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("same-origin POST did not write %s: %v", p, err)
		}
	}
}
