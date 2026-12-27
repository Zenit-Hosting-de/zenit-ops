package codegraph

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func simWriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func simWriteBytes(t *testing.T, root, rel string, content []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, content, 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func simGraphWithFiles(root string, specs []struct {
	rel       string
	subsystem string
	language  string
}) *CodeGraphSummary {
	nodes := make([]GraphNode, 0, len(specs))
	for _, s := range specs {
		nodes = append(nodes, GraphNode{
			ID:        s.rel,
			Label:     filepath.Base(s.rel),
			Kind:      "file",
			File:      s.rel,
			Subsystem: s.subsystem,
			Language:  s.language,
		})
	}
	return &CodeGraphSummary{
		RootPath:  root,
		FileCount: len(nodes),
		NodeCount: len(nodes),
		Nodes:     nodes,
	}
}

const sampleInvoiceGoA = `package billing

import "math"

// CalculateInvoiceTotals computes invoice subtotal, tax, and grand total.
type InvoiceLineItem struct {
	SKU             string
	Description     string
	UnitPriceCents  int64
	Quantity        int64
	DiscountPercent float64
}

/* LedgerTotals summarizes the final monetary breakdown
   for customer invoicing and accounting exports. */
type LedgerTotals struct {
	SubtotalCents int64
	DiscountCents int64
	TaxCents      int64
	GrandTotal    int64
}

func CalculateInvoiceTotals(items []InvoiceLineItem, vatRate float64) LedgerTotals {
	var subtotal int64
	var totalDiscount int64
	for _, item := range items {
		gross := item.UnitPriceCents * item.Quantity
		discount := int64(math.Round(float64(gross) * item.DiscountPercent / 100.0))
		subtotal += gross
		totalDiscount += discount
	}
	netAmount := subtotal - totalDiscount
	if netAmount < 0 {
		netAmount = 0
	}
	taxAmount := int64(math.Round(float64(netAmount) * vatRate))
	return LedgerTotals{
		SubtotalCents: subtotal,
		DiscountCents: totalDiscount,
		TaxCents:      taxAmount,
		GrandTotal:    netAmount + taxAmount,
	}
}
`

const sampleInvoiceGoB = `package billing

import "math"

// ComputeRecurringInvoiceTotals mirrors invoice line calculation with minor rounding tweaks.
type InvoiceLineItem struct {
	SKU             string
	Description     string
	UnitPriceCents  int64
	Quantity        int64
	DiscountPercent float64
}

type LedgerTotals struct {
	SubtotalCents int64
	DiscountCents int64
	TaxCents      int64
	GrandTotal    int64
}

func ComputeRecurringInvoiceTotals(items []InvoiceLineItem, vatRate float64) LedgerTotals {
	var subtotal int64
	var totalDiscount int64
	for _, item := range items {
		gross := item.UnitPriceCents * item.Quantity
		discount := int64(math.Round(float64(gross) * item.DiscountPercent / 100.0))
		subtotal += gross
		totalDiscount += discount
	}
	netAmount := subtotal - totalDiscount
	if netAmount < 0 {
		netAmount = 0
	}
	taxAmount := int64(math.Round(float64(netAmount) * vatRate))
	return LedgerTotals{
		SubtotalCents: subtotal,
		DiscountCents: totalDiscount,
		TaxCents:      taxAmount,
		GrandTotal:    netAmount + taxAmount,
	}
}
`

const sampleInvoiceTS = `export interface InvoiceSummaryProps {
	invoiceLineItems: Array<{
		sku: string;
		unitPriceCents: number;
		discountPercent: number;
	}>;
	vatRate: number;
}

// Render invoice subtotal, discount and tax ledger summary
export function formatLedgerTotals(props: InvoiceSummaryProps): string {
	let subtotalCents = 0;
	let discountCents = 0;
	for (const line of props.invoiceLineItems) {
		subtotalCents += line.unitPriceCents;
		discountCents += Math.round(line.unitPriceCents * line.discountPercent);
	}
	const taxCents = Math.round((subtotalCents - discountCents) * props.vatRate);
	return [subtotalCents, discountCents, taxCents].join(":");
}
`

const sampleTerminalPTYGo = `package terminal

import (
	"sync"
	"time"
)

type SessionMultiplexer struct {
	mu          sync.Mutex
	activePipes map[string]*RingBuffer
	heartbeat   time.Duration
}

type RingBuffer struct {
	cursor   int
	capacity int
	payload  []byte
}

func NewSessionMultiplexer(heartbeat time.Duration) *SessionMultiplexer {
	return &SessionMultiplexer{
		activePipes: make(map[string]*RingBuffer),
		heartbeat:   heartbeat,
	}
}

func (m *SessionMultiplexer) AttachSocket(sessionID string, capacity int) *RingBuffer {
	m.mu.Lock()
	defer m.mu.Unlock()
	buf := &RingBuffer{
		capacity: capacity,
		payload:  make([]byte, 0, capacity),
	}
	m.activePipes[sessionID] = buf
	return buf
}

func (m *SessionMultiplexer) DetachSocket(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.activePipes, sessionID)
}
`

func TestFindSimilarFiles_NearIdenticalAndDistinct(t *testing.T) {
	dir := t.TempDir()

	simWriteFile(t, dir, "internal/billing/invoice_calc.go", sampleInvoiceGoA)
	simWriteFile(t, dir, "internal/billing/invoice_calc_v2.go", sampleInvoiceGoB)
	simWriteFile(t, dir, "web/src/billing/invoiceView.ts", sampleInvoiceTS)
	simWriteFile(t, dir, "internal/terminal/pty_mux.go", sampleTerminalPTYGo)
	// Protected .git/ identical copy — MUST never be indexed or returned.
	simWriteFile(t, dir, ".git/billing/invoice_calc.go", sampleInvoiceGoA)
	// Binary file with null bytes — MUST be skipped.
	simWriteBytes(t, dir, "assets/icon.bin", []byte("invoice\x00subtotal\x00discount\x00ledger"))
	// Oversized file > 512KB — MUST be skipped.
	simWriteFile(t, dir, "internal/billing/huge_generated.go", strings.Repeat(sampleInvoiceGoA, 600))

	g := simGraphWithFiles(dir, []struct {
		rel       string
		subsystem string
		language  string
	}{
		{"internal/billing/invoice_calc.go", "internal/billing", "go"},
		{"internal/billing/invoice_calc_v2.go", "internal/billing", "go"},
		{"web/src/billing/invoiceView.ts", "web/src", "typescript"},
		{"internal/terminal/pty_mux.go", "internal/terminal", "go"},
		{".git/billing/invoice_calc.go", ".git", "go"},
		{"assets/icon.bin", "assets", "binary"},
		{"internal/billing/huge_generated.go", "internal/billing", "go"},
		{"internal/billing/missing_on_disk.go", "internal/billing", "go"},
	})

	rep := FindSimilarFiles(g, dir, "internal/billing/invoice_calc.go", 10)

	if rep.TargetFile != "internal/billing/invoice_calc.go" {
		t.Fatalf("unexpected TargetFile: %q", rep.TargetFile)
	}
	if rep.AnalyzedFiles != 4 {
		t.Fatalf("expected 4 valid analyzed files (skipping .git, binary, >512KB, missing), got %d", rep.AnalyzedFiles)
	}
	if len(rep.Matches) < 2 {
		t.Fatalf("expected at least 2 matches (near-identical Go + domain-related TS), got %d: %+v", len(rep.Matches), rep.Matches)
	}

	top := rep.Matches[0]
	if top.File != "internal/billing/invoice_calc_v2.go" {
		t.Fatalf("expected top match internal/billing/invoice_calc_v2.go, got %q", top.File)
	}
	if top.Similarity < 0.75 {
		t.Fatalf("expected high similarity >= 0.75 for near-identical file, got %.4f", top.Similarity)
	}
	if top.SimilarityPct < 75 || top.SimilarityPct > 100 {
		t.Fatalf("unexpected SimilarityPct: %d", top.SimilarityPct)
	}
	if top.SharedShingles <= 0 {
		t.Fatalf("expected SharedShingles > 0 for near-identical file, got %d", top.SharedShingles)
	}
	if len(top.SharedTokens) == 0 || len(top.SharedTokens) > 8 {
		t.Fatalf("expected 1..8 SharedTokens, got %d (%v)", len(top.SharedTokens), top.SharedTokens)
	}
	if top.LineCount <= 20 {
		t.Fatalf("expected LineCount > 20, got %d", top.LineCount)
	}
	if top.Reason == "" {
		t.Fatalf("expected non-empty German Reason")
	}

	// Ensure TS billing file is ranked below the near-identical Go copy and unrelated terminal file is absent or far lower.
	foundTS := false
	for _, m := range rep.Matches {
		if m.File == rep.TargetFile {
			t.Fatalf("target file must not appear in its own Matches")
		}
		if strings.Contains(m.File, ".git") || m.File == "assets/icon.bin" || m.File == "internal/billing/huge_generated.go" {
			t.Fatalf("excluded file appeared in Matches: %s", m.File)
		}
		if m.File == "web/src/billing/invoiceView.ts" {
			foundTS = true
			if m.Similarity >= top.Similarity {
				t.Fatalf("expected TS file similarity (%.4f) < near-identical Go copy (%.4f)", m.Similarity, top.Similarity)
			}
		}
		if m.File == "internal/terminal/pty_mux.go" && m.Similarity > 0.20 {
			t.Fatalf("unrelated terminal file should have negligible similarity, got %.4f", m.Similarity)
		}
	}
	if !foundTS {
		t.Fatalf("expected domain-related TS file web/src/billing/invoiceView.ts in Matches, got %+v", rep.Matches)
	}

	// Verify JSON never emits null for slices.
	rawJSON, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("json marshal failed: %v", err)
	}
	if strings.Contains(string(rawJSON), `"matches":null`) || strings.Contains(string(rawJSON), `"sharedTokens":null`) {
		t.Fatalf("JSON contains null slice: %s", string(rawJSON))
	}
}

func TestFindSimilarFiles_TypeScriptNearIdentical(t *testing.T) {
	dir := t.TempDir()

	tsA := `import { apiClient } from './client';

// Fetch customer subscription entitlements and quota balances
export async function fetchSubscriptionQuota(workspaceId: string): Promise<QuotaSnapshot> {
	const endpoint = "/api/v1/subscriptions/" + workspaceId + "/quotas";
	const response = await apiClient.get(endpoint);
	const remainingSeats = Math.max(0, response.allocatedSeats - response.activeMembers);
	const storageHeadroomMb = Math.max(0, response.storageLimitMb - response.storageUsedMb);
	return {
		workspaceId,
		remainingSeats,
		storageHeadroomMb,
		renewalTimestamp: response.renewalTimestamp,
	};
}
`
	tsB := `import { apiClient } from './client';

/* Fetch tenant subscription entitlements and quota balances */
export async function loadTenantSubscriptionQuota(workspaceId: string): Promise<QuotaSnapshot> {
	const endpoint = "/api/v1/subscriptions/" + workspaceId + "/quotas";
	const response = await apiClient.get(endpoint);
	const remainingSeats = Math.max(0, response.allocatedSeats - response.activeMembers);
	const storageHeadroomMb = Math.max(0, response.storageLimitMb - response.storageUsedMb);
	return {
		workspaceId,
		remainingSeats,
		storageHeadroomMb,
		renewalTimestamp: response.renewalTimestamp,
	};
}
`
	simWriteFile(t, dir, "web/src/quota/workspaceQuota.ts", tsA)
	simWriteFile(t, dir, "web/src/quota/tenantQuota.ts", tsB)
	simWriteFile(t, dir, "internal/terminal/pty_mux.go", sampleTerminalPTYGo)

	g := simGraphWithFiles(dir, []struct {
		rel       string
		subsystem string
		language  string
	}{
		{"web/src/quota/workspaceQuota.ts", "web/src", "typescript"},
		{"web/src/quota/tenantQuota.ts", "web/src", "typescript"},
		{"internal/terminal/pty_mux.go", "internal/terminal", "go"},
	})

	rep := FindSimilarFiles(g, dir, "workspaceQuota.ts", 5)
	if rep.TargetFile != "web/src/quota/workspaceQuota.ts" {
		t.Fatalf("expected basename target resolution to web/src/quota/workspaceQuota.ts, got %q", rep.TargetFile)
	}
	if len(rep.Matches) == 0 || rep.Matches[0].File != "web/src/quota/tenantQuota.ts" {
		t.Fatalf("expected web/src/quota/tenantQuota.ts as top match, got %+v", rep.Matches)
	}
	if rep.Matches[0].Similarity < 0.75 {
		t.Fatalf("expected high similarity >= 0.75 for near-identical TS files, got %.4f", rep.Matches[0].Similarity)
	}
}

func TestFindSimilarFiles_FlexibleTargetAndNonExistent(t *testing.T) {
	dir := t.TempDir()
	simWriteFile(t, dir, "internal/billing/invoice_calc.go", sampleInvoiceGoA)
	simWriteFile(t, dir, "internal/billing/invoice_calc_v2.go", sampleInvoiceGoB)

	g := simGraphWithFiles(dir, []struct {
		rel       string
		subsystem string
		language  string
	}{
		{"internal/billing/invoice_calc.go", "internal/billing", "go"},
		{"internal/billing/invoice_calc_v2.go", "internal/billing", "go"},
	})

	// Exact, suffix, basename, and case-insensitive contains should all resolve cleanly.
	queries := []string{
		"internal/billing/invoice_calc.go",
		"billing/invoice_calc.go",
		"invoice_calc.go",
		"INVOICE_CALC.GO",
		"invoice_calc",
	}
	for _, q := range queries {
		rep := FindSimilarFiles(g, dir, q, 0) // also tests default limit=10
		if rep.TargetFile != "internal/billing/invoice_calc.go" {
			t.Fatalf("query %q resolved to %q, expected internal/billing/invoice_calc.go", q, rep.TargetFile)
		}
		if len(rep.Matches) != 1 || rep.Matches[0].File != "internal/billing/invoice_calc_v2.go" {
			t.Fatalf("query %q returned unexpected matches: %+v", q, rep.Matches)
		}
	}

	// Non-existent target.
	missing := FindSimilarFiles(g, dir, "totally_nonexistent_file.go", 5)
	if missing.Matches == nil {
		t.Fatalf("expected non-nil Matches slice for non-existent target")
	}
	if len(missing.Matches) != 0 {
		t.Fatalf("expected 0 matches for non-existent target, got %d", len(missing.Matches))
	}
	if !strings.Contains(missing.Summary, "nicht gefunden") {
		t.Fatalf("expected German not-found summary, got %q", missing.Summary)
	}

	// Protected .git/ target.
	protected := FindSimilarFiles(g, dir, ".git/config", 5)
	if protected.Matches == nil || len(protected.Matches) != 0 {
		t.Fatalf("expected empty non-nil Matches for .git target, got %+v", protected.Matches)
	}

	// Nil graph safety.
	empty := FindSimilarFiles(nil, dir, "invoice_calc.go", 5)
	if empty.Matches == nil || len(empty.Matches) != 0 {
		t.Fatalf("expected empty non-nil Matches for nil graph")
	}
}

func TestDetectDuplicates_ClonesStubsThresholdAndProtectedPaths(t *testing.T) {
	dir := t.TempDir()

	// Exact copy-paste across two different subsystems -> high severity cross-subsystem clone.
	simWriteFile(t, dir, "internal/orders/invoice_engine.go", sampleInvoiceGoA)
	simWriteFile(t, dir, "internal/checkout/invoice_engine_copy.go", sampleInvoiceGoA)
	// Near-identical copy in the same subsystem as orders -> high severity same-subsystem clone.
	simWriteFile(t, dir, "internal/orders/invoice_engine_v2.go", sampleInvoiceGoB)
	// Unrelated substantive file.
	simWriteFile(t, dir, "internal/terminal/pty_mux.go", sampleTerminalPTYGo)

	// Two identical tiny stub files (< 15 non-empty lines and < 20 tokens) -> MUST be ignored!
	tinyStub := "package stub\n\ntype EmptyMarker struct{}\n\nfunc Noop() {}\n"
	simWriteFile(t, dir, "internal/stubs/stub_a.go", tinyStub)
	simWriteFile(t, dir, "internal/stubs/stub_b.go", tinyStub)

	// Protected .git/ copy -> MUST be skipped!
	simWriteFile(t, dir, ".git/orders/invoice_engine.go", sampleInvoiceGoA)

	g := simGraphWithFiles(dir, []struct {
		rel       string
		subsystem string
		language  string
	}{
		{"internal/orders/invoice_engine.go", "internal/orders", "go"},
		{"internal/checkout/invoice_engine_copy.go", "internal/checkout", "go"},
		{"internal/orders/invoice_engine_v2.go", "internal/orders", "go"},
		{"internal/terminal/pty_mux.go", "internal/terminal", "go"},
		{"internal/stubs/stub_a.go", "internal/stubs", "go"},
		{"internal/stubs/stub_b.go", "internal/stubs", "go"},
		{".git/orders/invoice_engine.go", ".git", "go"},
	})

	// Default threshold (<= 0 defaults to 0.50) and default limit (<= 0 defaults to 25).
	rep := DetectDuplicates(g, dir, 0, 0)

	if rep.MinSimilarity != 0.50 {
		t.Fatalf("expected default MinSimilarity 0.50, got %.2f", rep.MinSimilarity)
	}
	if rep.AnalyzedFiles != 4 {
		t.Fatalf("expected 4 eligible non-stub files (skipping 2 stubs + 1 .git), got %d", rep.AnalyzedFiles)
	}
	if rep.DuplicateCount != len(rep.Pairs) || len(rep.Pairs) == 0 {
		t.Fatalf("expected detected duplicate pairs with matching DuplicateCount, got count=%d pairs=%+v", rep.DuplicateCount, rep.Pairs)
	}

	top := rep.Pairs[0]
	if top.Similarity < 0.99 || top.SimilarityPct != 100 {
		t.Fatalf("expected exact copy-pasted pair at 100%% similarity, got %.4f (%d%%)", top.Similarity, top.SimilarityPct)
	}
	if top.Severity != "high" {
		t.Fatalf("expected severity 'high', got %q", top.Severity)
	}
	if top.SharedShingles <= 0 || len(top.SharedTokens) == 0 {
		t.Fatalf("expected populated SharedShingles and SharedTokens, got shingles=%d tokens=%v", top.SharedShingles, top.SharedTokens)
	}
	if !strings.Contains(top.Suggestion, "subsystemübergreifend") {
		t.Fatalf("expected cross-subsystem German suggestion for %s ↔ %s, got %q", top.FileA, top.FileB, top.Suggestion)
	}

	foundSameSubsystem := false
	for _, p := range rep.Pairs {
		if strings.Contains(p.FileA, "stubs/") || strings.Contains(p.FileB, "stubs/") {
			t.Fatalf("tiny stub file should have been skipped: %+v", p)
		}
		if strings.Contains(p.FileA, ".git") || strings.Contains(p.FileB, ".git") {
			t.Fatalf(".git path should have been skipped: %+v", p)
		}
		if p.SubsystemA == "internal/orders" && p.SubsystemB == "internal/orders" {
			foundSameSubsystem = true
			if !strings.Contains(p.Suggestion, "Subsystem") {
				t.Fatalf("expected same-subsystem German suggestion, got %q", p.Suggestion)
			}
		}
	}
	if !foundSameSubsystem {
		t.Fatalf("expected same-subsystem near-duplicate pair in internal/orders, got %+v", rep.Pairs)
	}

	// Verify strict minSimilarity threshold filters out modified pairs while keeping exact clones.
	strictRep := DetectDuplicates(g, dir, 0.99, 25)
	if len(strictRep.Pairs) != 1 {
		t.Fatalf("expected only the 1 exact copy pair at minSimilarity=0.99, got %d: %+v", len(strictRep.Pairs), strictRep.Pairs)
	}

	// Verify limit enforcement.
	limitedRep := DetectDuplicates(g, dir, 0.50, 1)
	if len(limitedRep.Pairs) != 1 || limitedRep.DuplicateCount != 1 {
		t.Fatalf("expected limit=1 to cap Pairs to 1, got len=%d count=%d", len(limitedRep.Pairs), limitedRep.DuplicateCount)
	}

	// Verify JSON never emits null for empty results.
	noneRep := DetectDuplicates(nil, dir, 0.50, 10)
	rawJSON, err := json.Marshal(noneRep)
	if err != nil {
		t.Fatalf("json marshal failed: %v", err)
	}
	if strings.Contains(string(rawJSON), `"pairs":null`) {
		t.Fatalf("JSON contains null pairs slice: %s", string(rawJSON))
	}
}

func TestSimilarityCommentStrippingAndStopKeywords(t *testing.T) {
	goSrc := []byte(`package demo
// secretCommentToken should never appear
/* multiLineCommentToken
   hiddenBlockToken */
func ProcessOrderBatch(orderBatch string) error {
	const endpoint = "https://api.example.com/v1/checkout"
	return nil
}
`)
	interner := newSimilarityInterner()
	doc := similarityExtractFeatures(GraphNode{ID: "demo.go", Kind: "file", Language: "go"}, "demo.go", goSrc, interner)

	forbidden := []string{
		"secretcommenttoken",
		"multilinecommenttoken",
		"hiddenblocktoken",
		"package",
		"func",
		"const",
		"string",
		"error",
		"return",
		"nil",
	}
	for _, tok := range forbidden {
		if tid, exists := interner.termToID[tok]; exists && doc.tfByID[tid] > 0 {
			t.Fatalf("forbidden comment or stop-keyword token %q leaked into tf map", tok)
		}
	}

	expected := []string{"process", "order", "batch", "processorderbatch", "orderbatch", "endpoint", "checkout"}
	for _, tok := range expected {
		tid, exists := interner.termToID[tok]
		if !exists || doc.tfByID[tid] == 0 {
			t.Fatalf("expected normalized token %q in tf map, got tokens=%v", tok, interner.idToToken)
		}
	}

	// Python/Shell/YAML/TOML MUST strip '#' comments.
	pySrc := []byte("# anotherCommentToken should never appear\ndef process_invoice_batch(order_batch):\n    return order_batch\n")
	pyInterner := newSimilarityInterner()
	pyDoc := similarityExtractFeatures(GraphNode{ID: "demo.py", Kind: "file", Language: "python"}, "demo.py", pySrc, pyInterner)
	if tid, exists := pyInterner.termToID["anothercommenttoken"]; exists && pyDoc.tfByID[tid] > 0 {
		t.Fatalf("python '#' comment token leaked into tf map")
	}

	// JS/TS private fields (this.#field) and Rust attributes (#[derive]) MUST NOT be stripped as '#' comments.
	tsSrc := []byte("export class Ledger {\n  #secretBalance = 42;\n  readBalance() { return this.#secretBalance; }\n}\n")
	tsStripped := string(similarityStripCommentsForLang(tsSrc, "typescript"))
	if !strings.Contains(tsStripped, "secretBalance") {
		t.Fatalf("expected TS private field #secretBalance to be preserved, got %q", tsStripped)
	}

	rsSrc := []byte("#[derive(Debug, Clone)]\npub struct OrderRecord { pub total: i64 }\n")
	rsStripped := string(similarityStripCommentsForLang(rsSrc, "rust"))
	if !strings.Contains(rsStripped, "derive") || !strings.Contains(rsStripped, "OrderRecord") {
		t.Fatalf("expected Rust #[derive] attribute to be preserved, got %q", rsStripped)
	}

	cSrc := []byte("#include <stdio.h>\n#define MAX_ORDERS 100\nint computeOrders() { return MAX_ORDERS; }\n")
	cStripped := string(similarityStripCommentsForLang(cSrc, "c"))
	if !strings.Contains(cStripped, "MAX_ORDERS") {
		t.Fatalf("expected C preprocessor #define to be preserved, got %q", cStripped)
	}
}

func TestDetectDuplicates_RealZenitOpsRepo(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	g, err := BuildGraph(repoRoot)
	if err != nil {
		t.Fatalf("BuildGraph(%s) failed: %v", repoRoot, err)
	}

	dupBudget := 10 * time.Second
	simBudget := 3 * time.Second
	if raceDetectorEnabled {
		dupBudget = 120 * time.Second
		simBudget = 90 * time.Second
	}

	start := time.Now()
	dupReport := DetectDuplicates(g, repoRoot, 0.55, 25)
	elapsed := time.Since(start)

	if elapsed >= dupBudget {
		t.Fatalf("DetectDuplicates on real Zenit Ops repo took %v (expected < %v)", elapsed, dupBudget)
	}
	if dupReport.AnalyzedFiles < 20 {
		t.Fatalf("expected >= 20 analyzed files on real Zenit Ops repo, got %d", dupReport.AnalyzedFiles)
	}
	if dupReport.MinSimilarity != 0.55 {
		t.Fatalf("expected MinSimilarity 0.55, got %.2f", dupReport.MinSimilarity)
	}
	if dupReport.Pairs == nil {
		t.Fatalf("expected non-nil Pairs slice")
	}
	if dupReport.DuplicateCount != len(dupReport.Pairs) {
		t.Fatalf("DuplicateCount (%d) != len(Pairs) (%d)", dupReport.DuplicateCount, len(dupReport.Pairs))
	}
	if dupReport.Summary == "" {
		t.Fatalf("expected non-empty Summary")
	}

	for i, p := range dupReport.Pairs {
		if p.Similarity < 0.55 || p.Similarity > 1.0 {
			t.Fatalf("pair %d out of bounds similarity: %.4f", i, p.Similarity)
		}
		if expectedPct := int(math.Round(p.Similarity * 100)); math.Abs(float64(p.SimilarityPct-expectedPct)) > 1 {
			t.Fatalf("pair %d SimilarityPct %d inconsistent with Similarity %.4f", i, p.SimilarityPct, p.Similarity)
		}
		if p.Severity != "high" && p.Severity != "medium" && p.Severity != "low" {
			t.Fatalf("pair %d invalid severity: %q", i, p.Severity)
		}
		if p.SharedTokens == nil {
			t.Fatalf("pair %d has nil SharedTokens", i)
		}
		if p.Suggestion == "" {
			t.Fatalf("pair %d has empty Suggestion", i)
		}
		if config.IsProtectedPath(p.FileA) || config.IsProtectedPath(p.FileB) {
			t.Fatalf("pair %d leaked protected path: %s / %s", i, p.FileA, p.FileB)
		}
		if i > 0 && dupReport.Pairs[i-1].Similarity < p.Similarity {
			t.Fatalf("pairs not sorted descending by Similarity at index %d", i)
		}
	}

	// Also smoke-test FindSimilarFiles on the real repo.
	simStart := time.Now()
	simReport := FindSimilarFiles(g, repoRoot, "similarity.go", 5)
	simElapsed := time.Since(simStart)
	if simElapsed >= simBudget {
		t.Fatalf("FindSimilarFiles on real Zenit Ops repo took %v (expected < %v)", simElapsed, simBudget)
	}
	if simReport.TargetFile != "internal/codegraph/similarity.go" {
		t.Fatalf("expected TargetFile internal/codegraph/similarity.go, got %q", simReport.TargetFile)
	}
	if simReport.AnalyzedFiles < 20 {
		t.Fatalf("expected >= 20 analyzed files in FindSimilarFiles, got %d", simReport.AnalyzedFiles)
	}
	if simReport.Matches == nil {
		t.Fatalf("expected non-nil Matches slice")
	}

	t.Logf("Real repo benchmark: DetectDuplicates analyzed %d files in %v (%d pairs); FindSimilarFiles analyzed %d files in %v (%d matches)",
		dupReport.AnalyzedFiles, elapsed, dupReport.DuplicateCount, simReport.AnalyzedFiles, simElapsed, len(simReport.Matches))
}
