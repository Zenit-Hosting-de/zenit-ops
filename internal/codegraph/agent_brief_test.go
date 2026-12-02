package codegraph

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func createAgentBriefFixture(t *testing.T, withDuplicates bool) string {
	t.Helper()
	repo := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/brieftest\n\ngo 1.22\n",

		"internal/core/hub.go": `package core

func NormalizeTenantID(raw string) string {
	if raw == "" {
		return "default-tenant"
	}
	return "tenant-" + raw
}

func ComputeQuotaWeight(units int) int {
	if units <= 0 {
		return 1
	}
	return units * 2
}
`,
		"internal/service/projects.go": `package service

import "example.com/brieftest/internal/core"

func DescribeProject(tenant string, units int) string {
	id := core.NormalizeTenantID(tenant)
	if core.ComputeQuotaWeight(units) > 10 {
		return id + ":large"
	}
	return id + ":standard"
}
`,
		"internal/api/routes.go": `package api

import (
	"net/http"

	"example.com/brieftest/internal/core"
	"example.com/brieftest/internal/service"
)

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects", handleProjects)
	mux.HandleFunc("POST /api/billing/preview", handleBillingPreview)
}

func handleProjects(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(service.DescribeProject("zenit", 4)))
}

func handleBillingPreview(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(core.NormalizeTenantID("billing")))
}
`,
		"frontend/src/client.ts": `export class OpsClient {
  async fetchProjects() {
    return fetch('/api/projects');
  }

  async previewBilling() {
    return fetch('/api/billing/preview');
  }
}
`,
	}

	if withDuplicates {
		// Two substantive (>=15 non-empty lines, >=20 tokens) near-identical files to trigger
		// the >=78% duplicate clone radar during RunBackgroundIntelSweep.
		files["internal/billing/invoice_calc_primary.go"] = `package billing

import "fmt"

type InvoiceLineItem struct {
	ProductSKU     string
	QuantityUnits  int
	UnitPriceCents int64
	TaxPercent     int64
}

func CalculateInvoiceTotalsPrimary(customerAccount string, lineItems []InvoiceLineItem) (int64, int64, string) {
	var subtotalCents int64
	var totalTaxCents int64
	for _, currentItem := range lineItems {
		if currentItem.QuantityUnits <= 0 {
			continue
		}
		lineGrossCents := int64(currentItem.QuantityUnits) * currentItem.UnitPriceCents
		lineTaxCents := (lineGrossCents * currentItem.TaxPercent) / 100
		subtotalCents += lineGrossCents
		totalTaxCents += lineTaxCents
	}
	grandTotalCents := subtotalCents + totalTaxCents
	receiptLabel := fmt.Sprintf("invoice-primary:%s:%d:%d", customerAccount, subtotalCents, grandTotalCents)
	return subtotalCents, grandTotalCents, receiptLabel
}
`
		files["internal/billing/invoice_calc_mirror.go"] = `package billing

import "fmt"

type MirrorLineItem struct {
	ProductSKU     string
	QuantityUnits  int
	UnitPriceCents int64
	TaxPercent     int64
}

func CalculateInvoiceTotalsMirror(customerAccount string, lineItems []MirrorLineItem) (int64, int64, string) {
	var subtotalCents int64
	var totalTaxCents int64
	for _, currentItem := range lineItems {
		if currentItem.QuantityUnits <= 0 {
			continue
		}
		lineGrossCents := int64(currentItem.QuantityUnits) * currentItem.UnitPriceCents
		lineTaxCents := (lineGrossCents * currentItem.TaxPercent) / 100
		subtotalCents += lineGrossCents
		totalTaxCents += lineTaxCents
	}
	grandTotalCents := subtotalCents + totalTaxCents
	receiptLabel := fmt.Sprintf("invoice-mirror:%s:%d:%d", customerAccount, subtotalCents, grandTotalCents)
	return subtotalCents, grandTotalCents, receiptLabel
}
`
	}

	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	return repo
}

func TestGenerateAgentBrief(t *testing.T) {
	// 1. Nil graph must return valid German fallback with non-nil slices.
	nilRep := GenerateAgentBrief(nil, nil, "/tmp/empty-repo", 800)
	if nilRep.TopGodNodes == nil || nilRep.KeySubsystems == nil || nilRep.ActiveWarnings == nil {
		t.Fatalf("expected non-nil slices on nil graph report, got %+v", nilRep)
	}
	if !strings.Contains(nilRep.Summary, "Kein Code-Graph") {
		t.Fatalf("expected German nil-graph summary, got %q", nilRep.Summary)
	}

	// 2. Full fixture brief with default 800-token budget.
	repo := createAgentBriefFixture(t, false)
	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}
	idx := BuildIndex(g)

	rep := GenerateAgentBrief(g, idx, repo, 800)
	if rep.TopGodNodes == nil || rep.KeySubsystems == nil || rep.ActiveWarnings == nil {
		t.Fatalf("expected all slices to be non-nil: %+v", rep)
	}
	if rep.TotalFiles <= 0 || rep.TotalNodes <= 0 {
		t.Fatalf("expected positive graph counts, got files=%d nodes=%d edges=%d", rep.TotalFiles, rep.TotalNodes, rep.TotalEdges)
	}
	if rep.EstimatedTokens <= 0 || rep.EstimatedTokens > 820 {
		t.Fatalf("expected EstimatedTokens within 800-token budget, got %d", rep.EstimatedTokens)
	}
	if !strings.Contains(rep.Summary, "Agent-Brief") || !strings.Contains(rep.Summary, "Health") || !strings.Contains(rep.Summary, "Modularität") {
		t.Fatalf("expected German summary with key metrics, got %q", rep.Summary)
	}
	if len(rep.TopGodNodes) == 0 {
		t.Fatalf("expected non-empty TopGodNodes, got %+v", rep.TopGodNodes)
	}
	if len(rep.KeySubsystems) == 0 {
		t.Fatalf("expected non-empty KeySubsystems, got %+v", rep.KeySubsystems)
	}
	if rep.ContractCoverage != 100 {
		t.Fatalf("expected 100%% API contract coverage on matched fixture, got %d%%", rep.ContractCoverage)
	}
	for _, want := range []string{
		"# Code Knowledge Graph — Agent Brief",
		"Zentrale Knoten (God Nodes)",
		"Wichtigste Subsysteme",
		"API-Contracts",
	} {
		if !strings.Contains(rep.BriefMarkdown, want) {
			t.Errorf("expected BriefMarkdown to contain %q, got:\n%s", want, rep.BriefMarkdown)
		}
	}

	// 3. Tight token budget (clamped to minimum 250 tokens) must truncate oversized markdown.
	tight := GenerateAgentBrief(g, idx, repo, 250)
	if tight.EstimatedTokens > 265 {
		t.Fatalf("expected tight budget (~250 tokens) to be respected, got %d tokens (%d bytes)",
			tight.EstimatedTokens, len(tight.BriefMarkdown))
	}
	if len(tight.BriefMarkdown) > len(rep.BriefMarkdown) {
		t.Fatalf("expected tight brief (%d bytes) to be no larger than default brief (%d bytes)",
			len(tight.BriefMarkdown), len(rep.BriefMarkdown))
	}
}

func TestWriteAgentBriefFileAndProtectedPaths(t *testing.T) {
	repo := createAgentBriefFixture(t, false)
	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}
	brief := GenerateAgentBrief(g, BuildIndex(g), repo, 800)

	writtenPath, err := WriteAgentBriefFile(repo, brief)
	if err != nil {
		t.Fatalf("WriteAgentBriefFile failed: %v", err)
	}
	expectedPath := filepath.Join(filepath.Clean(repo), graphDirName, "agent-brief.md")
	if writtenPath != expectedPath {
		t.Fatalf("expected written path %q, got %q", expectedPath, writtenPath)
	}

	raw, err := os.ReadFile(writtenPath)
	if err != nil {
		t.Fatalf("read written agent-brief.md failed: %v", err)
	}
	if string(raw) != brief.BriefMarkdown {
		t.Fatalf("agent-brief.md content mismatch")
	}

	// Protected paths must be strictly refused with config.ErrProtectedPath.
	protectedPaths := []string{
		filepath.Join(repo, ".git"),
		filepath.Join(repo, ".git", "hooks"),
		filepath.Join(repo, ".env"),
	}
	for _, p := range protectedPaths {
		if _, err := WriteAgentBriefFile(p, brief); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected config.ErrProtectedPath for %q, got %v", p, err)
		}
		if _, statErr := os.Stat(filepath.Join(p, graphDirName, "agent-brief.md")); !os.IsNotExist(statErr) {
			t.Fatalf("agent-brief.md must never be created under protected path %q", p)
		}
	}
}

func TestRunBackgroundIntelSweepAutonomousPipeline(t *testing.T) {
	repo := createAgentBriefFixture(t, true)
	dataDir := t.TempDir()

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore failed: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("brief-test-ws", repo, "Test", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace failed: %v", err)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore failed: %v", err)
	}

	// Nil receiver safety check for SetMemoryStore.
	var nilEngine *Engine
	nilEngine.SetMemoryStore(memStore)

	e := NewEngine(cfgStore, nil)
	e.SetMemoryStore(memStore)

	// Sweep #1: verify brief auto-refresh, duplicate clone alert, history snapshot, and memory auto-learning.
	rep1, err := e.RunBackgroundIntelSweep(repo)
	if err != nil {
		t.Fatalf("first RunBackgroundIntelSweep failed: %v", err)
	}

	// (1) .zenit-graph/agent-brief.md automatically written.
	briefPath := filepath.Join(repo, graphDirName, "agent-brief.md")
	briefBytes, err := os.ReadFile(briefPath)
	if err != nil {
		t.Fatalf("expected .zenit-graph/agent-brief.md to be generated automatically: %v", err)
	}
	if !strings.Contains(string(briefBytes), "# Code Knowledge Graph — Agent Brief") {
		t.Fatalf("unexpected agent-brief.md content:\n%s", string(briefBytes))
	}

	// (2) Temporal history snapshot recorded in .zenit-graph/history.jsonl.
	hist := LoadHistory(repo, 5)
	if len(hist.Points) == 0 {
		t.Fatalf("expected background sweep to record a temporal history snapshot")
	}

	// (3) High-severity duplicate clone radar emits a "warning" alert with Category == "duplicate".
	foundDupAlert := false
	for _, a := range rep1.Alerts {
		if a.Category == "duplicate" {
			foundDupAlert = true
			if a.Severity != "warning" {
				t.Errorf("expected duplicate alert severity 'warning', got %q", a.Severity)
			}
			if !strings.Contains(a.Detail, "%") || !strings.Contains(a.Detail, "invoice_calc") {
				t.Errorf("expected duplicate alert detail to list top clone pairs & similarity %%, got %q", a.Detail)
			}
			if len(a.Nodes) < 2 {
				t.Errorf("expected duplicate alert to reference both clone files, got %+v", a.Nodes)
			}
		}
	}
	if !foundDupAlert {
		t.Fatalf("expected 'duplicate' warning alert for high-similarity clone files, got alerts: %+v", rep1.Alerts)
	}

	// (4) Long-Term Memory entries automatically synced into memStore for registered workspace.
	entries1 := memStore.List(ws.ID, "")
	if len(entries1) == 0 {
		t.Fatalf("expected autonomous memory sync to create entries for workspace %q", ws.ID)
	}
	for _, entry := range entries1 {
		if entry.Source != memorySyncSource {
			t.Errorf("expected synced memory entry source %q, got %q (title=%q)", memorySyncSource, entry.Source, entry.Title)
		}
	}

	// Sweep #2: verify 100% idempotency — zero duplicate Long-Term Memory entries created.
	rep2, err := e.RunBackgroundIntelSweep(repo)
	if err != nil {
		t.Fatalf("second RunBackgroundIntelSweep failed: %v", err)
	}
	if rep2.TotalSweeps != 2 {
		t.Fatalf("expected TotalSweeps == 2 on second sweep, got %d", rep2.TotalSweeps)
	}

	entries2 := memStore.List(ws.ID, "")
	if len(entries2) != len(entries1) {
		t.Fatalf("expected idempotent memory sync with zero duplicates (sweep1=%d, sweep2=%d)", len(entries1), len(entries2))
	}
	idSet := make(map[string]string, len(entries1))
	for _, entry := range entries1 {
		idSet[entry.ID] = entry.Title
	}
	for _, entry := range entries2 {
		if origTitle, ok := idSet[entry.ID]; !ok || origTitle != entry.Title {
			t.Fatalf("expected identical memory entry IDs across sweeps; unexpected entry %+v", entry)
		}
	}

	// Detaching memory store via SetMemoryStore(nil) must not panic on subsequent sweeps.
	e.SetMemoryStore(nil)
	if _, err := e.RunBackgroundIntelSweep(repo); err != nil {
		t.Fatalf("sweep after SetMemoryStore(nil) failed: %v", err)
	}
}
