package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestStoreCRUDAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	wsID := "ws-alpha"

	// Empty list returns non-nil slice.
	if got := store.List(wsID, ""); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", got)
	}

	// Validation errors.
	if _, err := store.Create(wsID, Entry{Type: TypeADR, Title: "", Content: "body"}); err == nil {
		t.Fatal("expected error on empty title")
	}
	if _, err := store.Create(wsID, Entry{Type: TypeADR, Title: "t", Content: "   "}); err == nil {
		t.Fatal("expected error on empty content")
	}
	if _, err := store.Create(wsID, Entry{Type: EntryType("invalid"), Title: "t", Content: "body"}); err == nil {
		t.Fatal("expected error on invalid type")
	}
	if _, err := store.Create("../escape", Entry{Type: TypeADR, Title: "t", Content: "body"}); err == nil {
		t.Fatal("expected error on path-traversal workspaceId")
	}

	// Create entry.
	created, err := store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Use PostgreSQL Advisory Locks",
		Content: "All distributed cron jobs acquire an advisory lock before running.",
		Tags:    []string{"postgres", "locking", "Postgres", "  "},
		Pinned:  true,
		Source:  "manual",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.WorkspaceID != wsID || created.Type != TypeADR {
		t.Fatalf("unexpected created entry: %+v", created)
	}
	if len(created.Tags) != 2 || created.Tags[0] != "postgres" || created.Tags[1] != "locking" {
		t.Fatalf("expected deduplicated tags, got %#v", created.Tags)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("expected timestamps to be set: %+v", created)
	}

	// Verify exact JSON field names expected by frontend/src/app/core/models.ts.
	rawJSON, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(rawJSON, &fields); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, key := range []string{"id", "workspaceId", "type", "title", "content", "tags", "pinned", "source", "createdAt", "updatedAt"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("expected JSON field %q in %s", key, string(rawJSON))
		}
	}

	// Verify persisted file exists with 0600 permissions.
	storeFile := filepath.Join(dataDir, "memory", wsID+".json")
	info, err := os.Stat(storeFile)
	if err != nil {
		t.Fatalf("stat store file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file mode 0600, got %o", perm)
	}

	// Update entry.
	time.Sleep(5 * time.Millisecond)
	updated, err := store.Update(wsID, created.ID, Entry{
		Type:    TypeGotcha,
		Title:   "PostgreSQL Advisory Lock Pitfall",
		Content: "Session-level advisory locks must be released before returning conn to pool.",
		Tags:    []string{"postgres", "pgbouncer"},
		Pinned:  false,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Type != TypeGotcha || updated.Pinned || updated.Title != "PostgreSQL Advisory Lock Pitfall" {
		t.Fatalf("unexpected updated entry: %+v", updated)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("expected UpdatedAt to advance: created=%v updated=%v", created.CreatedAt, updated.UpdatedAt)
	}

	// Reload in a brand new Store instance.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	got, ok := reloaded.Get(wsID, created.ID)
	if !ok {
		t.Fatalf("expected entry %q after reload", created.ID)
	}
	if got.Title != updated.Title || got.Content != updated.Content || got.Type != TypeGotcha || got.Pinned {
		t.Fatalf("reloaded entry mismatch: got=%+v want=%+v", got, updated)
	}

	// Delete entry and confirm ErrNotFound on repeat.
	if err := reloaded.Delete(wsID, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := reloaded.Delete(wsID, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}

	// Reload again to confirm deletion persisted.
	reloaded2, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload2 NewStore: %v", err)
	}
	if list := reloaded2.List(wsID, ""); len(list) != 0 {
		t.Fatalf("expected 0 entries after delete reload, got %d", len(list))
	}
}

func TestPinnedFirstAndNewestSorting(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-sort"

	e1, _ := store.Create(wsID, Entry{Type: TypeConvention, Title: "Old Unpinned", Content: "first", Pinned: false})
	time.Sleep(5 * time.Millisecond)
	e2, _ := store.Create(wsID, Entry{Type: TypeADR, Title: "Older Pinned", Content: "second", Pinned: true})
	time.Sleep(5 * time.Millisecond)
	e3, _ := store.Create(wsID, Entry{Type: TypeConvention, Title: "Newest Unpinned", Content: "third", Pinned: false})
	time.Sleep(5 * time.Millisecond)
	e4, _ := store.Create(wsID, Entry{Type: TypeInfra, Title: "Newer Pinned", Content: "fourth", Pinned: true})

	got := store.List(wsID, "")
	if len(got) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(got))
	}
	wantOrder := []string{e4.ID, e2.ID, e3.ID, e1.ID}
	for i, wantID := range wantOrder {
		if got[i].ID != wantID {
			t.Fatalf("position %d: got %q (%s), want %q", i, got[i].ID, got[i].Title, wantID)
		}
	}

	// Filter by type.
	onlyConv := store.List(wsID, string(TypeConvention))
	if len(onlyConv) != 2 || onlyConv[0].ID != e3.ID || onlyConv[1].ID != e1.ID {
		t.Fatalf("unexpected convention filter result: %+v", onlyConv)
	}
}

func TestSearchRelevanceRanking(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-search"

	_, _ = store.Create(wsID, Entry{
		Type:    TypeConvention,
		Title:   "Frontend Routing Guide",
		Content: "Always lazy load feature routes in Angular standalone components.",
		Tags:    []string{"angular", "routing"},
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeGotcha,
		Title:   "Billing Webhook Signature Verification",
		Content: "Stripe webhook payload must be verified using the raw body before JSON decoding.",
		Tags:    []string{"billing", "stripe", "webhook"},
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeAPIContract,
		Title:   "Billing Invoice Endpoint",
		Content: "GET /v2/billing/invoices returns cursor-paginated items.",
		Tags:    []string{"billing", "api"},
	})

	results := store.Search(wsID, "STRIPE webhook billing", "")
	if len(results) < 2 {
		t.Fatalf("expected at least 2 matches, got %d", len(results))
	}
	if results[0].Title != "Billing Webhook Signature Verification" {
		t.Fatalf("expected webhook entry ranked first, got %q", results[0].Title)
	}

	// Filter by type narrows results.
	filtered := store.Search(wsID, "billing", string(TypeAPIContract))
	if len(filtered) != 1 || filtered[0].Type != TypeAPIContract {
		t.Fatalf("expected 1 api_contract result, got %+v", filtered)
	}

	// Search by EntryType name matches too.
	byType := store.Search(wsID, "api_contract", "")
	if len(byType) != 1 || byType[0].Title != "Billing Invoice Endpoint" {
		t.Fatalf("expected type search hit, got %+v", byType)
	}
}

func TestRenderRelevantPromptBlock(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-prompt"

	// Empty store renders empty string.
	if got := store.RenderRelevantPromptBlock(wsID, "auth jwt", 3000); got != "" {
		t.Fatalf("expected empty prompt block for empty store, got %q", got)
	}

	_, _ = store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Global Security Invariant",
		Content: "Never bypass tenant isolation middleware on any route.",
		Tags:    []string{"security", "tenant"},
		Pinned:  true,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeGotcha,
		Title:   "OAuth2 Refresh Token Rotation",
		Content: "Refresh tokens are single-use; reuse revokes the entire session family.",
		Tags:    []string{"auth", "oauth2", "tokens"},
		Pinned:  false,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeSnippet,
		Title:   "CSS Grid Utility",
		Content: "Use gap-4 grid-cols-12 for dashboard cards.",
		Tags:    []string{"css", "ui"},
		Pinned:  false,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeInfra,
		Title:   "Auth Redis Session Store",
		Content: strings.Repeat("OAuth2 token session details for Redis cluster failover. ", 15),
		Tags:    []string{"auth", "redis"},
		Pinned:  false,
	})

	// Tight maxChars: pinned entry MUST always be included, relevant auth entry included, unrelated CSS excluded.
	block := store.RenderRelevantPromptBlock(wsID, "oauth2 refresh token", 420)
	if !strings.HasPrefix(block, "## Langzeit-Speicher (Projekt-Wissen & ADRs)\n") {
		t.Fatalf("unexpected header in prompt block:\n%s", block)
	}
	if !strings.Contains(block, "Global Security Invariant") {
		t.Fatalf("expected pinned entry to always be included:\n%s", block)
	}
	if !strings.Contains(block, "OAuth2 Refresh Token Rotation") {
		t.Fatalf("expected top relevant non-pinned entry to be included:\n%s", block)
	}
	if strings.Contains(block, "CSS Grid Utility") {
		t.Fatalf("did not expect unrelated CSS entry in prompt block:\n%s", block)
	}
	if runes := utf8.RuneCountInString(block); runes > 420 {
		t.Fatalf("expected prompt block <= 420 runes, got %d:\n%s", runes, block)
	}
}

func TestImportEntriesDeduplication(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-import"

	_, err = store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Use Go stdlib ServeMux",
		Content: "Go 1.22+ ServeMux supports method and path values natively.",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	imported := store.ImportEntries(wsID, []Entry{
		// Duplicate by Title+Type (case/whitespace insensitive) -> skipped.
		{Type: TypeADR, Title: "  use go stdlib servemux ", Content: "duplicate content"},
		// Same title, different type -> allowed.
		{Type: TypeSnippet, Title: "Use Go stdlib ServeMux", Content: "mux.HandleFunc(\"GET /api/items/{id}\", h)"},
		// Duplicate within same batch -> only first kept.
		{Type: TypeGotcha, Title: "Atomic File Writes", Content: "Always rename temp files in same directory."},
		{Type: TypeGotcha, Title: "atomic file writes", Content: "Second copy in same batch."},
		// Empty content -> skipped.
		{Type: TypeInfra, Title: "Broken", Content: "   "},
	})
	if imported != 2 {
		t.Fatalf("expected 2 imported entries, got %d", imported)
	}
	if all := store.List(wsID, ""); len(all) != 3 {
		t.Fatalf("expected 3 total entries, got %d", len(all))
	}
}

func TestSyncToMarkdownAndProtectedPaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Seed protected files and verify they remain completely untouched.
	gitDir := filepath.Join(wsDir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	gitConfigPath := filepath.Join(gitDir, "config")
	envPath := filepath.Join(wsDir, ".env")
	const gitConfigOrig = "[core]\n\trepositoryformatversion = 0\n"
	const envOrig = "SECRET_KEY=do_not_touch\n"
	if err := os.WriteFile(gitConfigPath, []byte(gitConfigOrig), 0o644); err != nil {
		t.Fatalf("write .git/config: %v", err)
	}
	if err := os.WriteFile(envPath, []byte(envOrig), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-md"

	_, _ = store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Single Point of Contact",
		Content: "Master agent orchestrates all subagents.",
		Tags:    []string{"spoc", "architecture"},
		Pinned:  true,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeGotcha,
		Title:   "SQLite WAL Mode",
		Content: "Enable busy_timeout=5000 before concurrent writes.",
		Tags:    []string{"sqlite"},
		Pinned:  false,
	})

	if err := store.SyncToMarkdown(wsID, wsDir); err != nil {
		t.Fatalf("SyncToMarkdown: %v", err)
	}

	mdPath := filepath.Join(wsDir, ".agent", "memory.md")
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read .agent/memory.md: %v", err)
	}
	md := string(raw)
	for _, needle := range []string{
		"# Projekt-Gedächtnis (Zenit Ops)",
		"[PINNED] Single Point of Contact",
		"SQLite WAL Mode",
		"`spoc`",
	} {
		if !strings.Contains(md, needle) {
			t.Errorf("expected %q in generated memory.md:\n%s", needle, md)
		}
	}

	// Verify protected paths are strictly refused.
	for _, forbidden := range []string{
		filepath.Join(wsDir, ".git"),
		filepath.Join(wsDir, ".git", "hooks"),
		filepath.Join(wsDir, ".env"),
		filepath.Join(wsDir, ".access_token"),
	} {
		if err := store.SyncToMarkdown(wsID, forbidden); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("SyncToMarkdown(%q): expected ErrProtectedPath, got %v", forbidden, err)
		}
	}

	// Verify .git/config and .env are intact.
	if b, err := os.ReadFile(gitConfigPath); err != nil || string(b) != gitConfigOrig {
		t.Fatalf(".git/config was modified! err=%v content=%q", err, string(b))
	}
	if b, err := os.ReadFile(envPath); err != nil || string(b) != envOrig {
		t.Fatalf(".env was modified! err=%v content=%q", err, string(b))
	}
}

func TestExtractFromPipelineSummaryDeduplication(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-pipe"

	summaries := []string{
		"[backend] Added cursor pagination to GET /api/v2/invoices OpenAPI endpoint and updated DTO schema.",
		"[frontend] Avoid calling signal.set inside computed() — use effect() or linkedSignal workaround for Angular gotcha.",
		"done", // too short -> ignored
	}
	qaPairs := [][2]string{
		{"Should deleted workspaces retain their historical telemetry logs?", "Yes, keep telemetry logs for 90 days for billing audits."},
		{"Empty answer test?", "   "},
	}

	created, err := store.ExtractFromPipelineSummary(wsID, "run-123", "Add billing invoice pagination", summaries, qaPairs)
	if err != nil {
		t.Fatalf("ExtractFromPipelineSummary: %v", err)
	}
	if len(created) != 3 {
		t.Fatalf("expected 3 extracted entries, got %d: %+v", len(created), created)
	}

	for _, e := range created {
		if e.Source != "pipeline:run-123" {
			t.Errorf("expected source pipeline:run-123, got %q", e.Source)
		}
		hasAuto := false
		hasPipe := false
		for _, tag := range e.Tags {
			if tag == "auto-extracted" {
				hasAuto = true
			}
			if tag == "pipeline" {
				hasPipe = true
			}
		}
		if !hasAuto || !hasPipe {
			t.Errorf("expected auto-extracted and pipeline tags on %+v", e)
		}
	}

	// Re-running with the same summaries & Q&As must deduplicate to 0 new entries.
	createdAgain, err := store.ExtractFromPipelineSummary(wsID, "run-123", "Add billing invoice pagination", summaries, qaPairs)
	if err != nil {
		t.Fatalf("second ExtractFromPipelineSummary: %v", err)
	}
	if len(createdAgain) != 0 {
		t.Fatalf("expected 0 duplicate entries on re-extract, got %d: %+v", len(createdAgain), createdAgain)
	}

	// Verify persistence across reload.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	if all := reloaded.List(wsID, ""); len(all) != 3 {
		t.Fatalf("expected 3 persisted extracted entries after reload, got %d", len(all))
	}
}

func TestStoreConcurrentRaceSafety(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-race"

	var wg sync.WaitGroup
	const workers = 8
	const iterations = 15

	for w := 0; w < workers; w++ {
		workerID := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				created, err := store.Create(wsID, Entry{
					Type:    TypeConvention,
					Title:   fmt.Sprintf("Worker %d Entry %d", workerID, i),
					Content: fmt.Sprintf("Concurrent knowledge item from worker %d iteration %d.", workerID, i),
					Tags:    []string{"concurrency", fmt.Sprintf("w%d", workerID)},
					Pinned:  i%5 == 0,
				})
				if err != nil {
					t.Errorf("Create failed: %v", err)
					return
				}

				_ = store.List(wsID, "")
				_ = store.Search(wsID, "concurrent knowledge", "")
				_ = store.RenderRelevantPromptBlock(wsID, "worker entry", 1500)

				if i%3 == 0 {
					_, _ = store.Update(wsID, created.ID, Entry{
						Title:  created.Title + " (updated)",
						Pinned: !created.Pinned,
					})
				}
				if i%4 == 0 {
					_ = store.SyncToMarkdown(wsID, wsDir)
				}
				if i%6 == 0 {
					_ = store.Delete(wsID, created.ID)
				}
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = store.ImportEntries(wsID, []Entry{
				{Type: TypeInfra, Title: fmt.Sprintf("Imported %d", i), Content: "Kubernetes deployment note."},
			})
			_, _ = store.ExtractFromPipelineSummary(
				wsID,
				fmt.Sprintf("run-%d", i),
				"Concurrent pipeline run",
				[]string{fmt.Sprintf("[infra] Updated deployment manifest %d for staging cluster.", i)},
				[][2]string{{fmt.Sprintf("Question %d?", i), fmt.Sprintf("Answer %d.", i)}},
			)
		}
	}()

	wg.Wait()

	// Verify final state can be cleanly reloaded from disk without corruption.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload after concurrent stress: %v", err)
	}
	if len(reloaded.List(wsID, "")) == 0 {
		t.Fatal("expected non-empty entries after concurrent stress")
	}
}

func TestStoreMultiProcessConcurrentWritesAndStaleLockRecovery(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	daemonStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("daemonStore NewStore: %v", err)
	}
	mcpStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("mcpStore NewStore: %v", err)
	}

	wsID := "ws-mp-mem"

	// 1. Entry created in mcpStore must be visible immediately in daemonStore via mtime check
	createdByMCP, err := mcpStore.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "MCP Saved ADR",
		Content: "Persisted from standalone MCP CLI process.",
		Tags:    []string{"mcp"},
		Pinned:  true,
	})
	if err != nil {
		t.Fatalf("mcpStore.Create: %v", err)
	}
	got, ok := daemonStore.Get(wsID, createdByMCP.ID)
	if !ok || got.Title != "MCP Saved ADR" {
		t.Fatalf("daemonStore missed cross-process write: ok=%v got=%+v", ok, got)
	}

	// 2. Concurrent creates across BOTH store instances must never lose entries
	const perStore = 12
	var wg sync.WaitGroup
	errCh := make(chan error, perStore*2)
	for i := 0; i < perStore; i++ {
		i := i
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := daemonStore.Create(wsID, Entry{
				Type:    TypeConvention,
				Title:   fmt.Sprintf("Daemon Rule %d", i),
				Content: fmt.Sprintf("Daemon content %d", i),
			}); err != nil {
				errCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := mcpStore.Create(wsID, Entry{
				Type:    TypeGotcha,
				Title:   fmt.Sprintf("MCP Gotcha %d", i),
				Content: fmt.Sprintf("MCP content %d", i),
			}); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	wantTotal := 1 + perStore*2
	if got := len(daemonStore.List(wsID, "")); got != wantTotal {
		t.Fatalf("daemonStore lost entries: got %d, want %d", got, wantTotal)
	}
	if got := len(mcpStore.List(wsID, "")); got != wantTotal {
		t.Fatalf("mcpStore lost entries: got %d, want %d", got, wantTotal)
	}

	// SyncToMarkdown reflects cross-process state consistently
	if err := daemonStore.SyncToMarkdown(wsID, wsDir); err != nil {
		t.Fatalf("SyncToMarkdown: %v", err)
	}
	rawMD, err := os.ReadFile(filepath.Join(wsDir, ".agent", "memory.md"))
	if err != nil {
		t.Fatalf("read memory.md: %v", err)
	}
	if !strings.Contains(string(rawMD), "MCP Saved ADR") || !strings.Contains(string(rawMD), "MCP Gotcha 0") {
		t.Fatalf("memory.md missing cross-process entries:\n%s", string(rawMD))
	}

	// 3. Stale lock (>10s old) recovery
	lockPath := filepath.Join(dataDir, "memory", wsID+".json.lock")
	if err := os.WriteFile(lockPath, []byte("99999 stale\n"), 0o600); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}
	old := time.Now().Add(-30 * time.Second)
	if err := os.Chtimes(lockPath, old, old); err != nil {
		t.Fatalf("chtimes stale lock: %v", err)
	}
	if _, err := mcpStore.Create(wsID, Entry{
		Type:    TypeInfra,
		Title:   "Post-Recovery Entry",
		Content: "Created after stale lock recovery.",
	}); err != nil {
		t.Fatalf("expected stale lock recovery to succeed, got: %v", err)
	}
	if got := len(daemonStore.List(wsID, "")); got != wantTotal+1 {
		t.Fatalf("expected %d entries after recovery, got %d", wantTotal+1, got)
	}
}

func TestSearchStopWordsAndTFIDFRanking(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-tfidf"

	// Unrelated entry containing many DE/EN stop words ("die", "für", "mit", "the", "with", "and")
	_, _ = store.Create(wsID, Entry{
		Type:    TypeConvention,
		Title:   "Allgemeine Regeln für die und mit der UI",
		Content: "This is the note with all the rules for the frontend layout and spacing.",
		Tags:    []string{"layout"},
	})
	// Verbose doc mentioning "ratelimit" only once amidst lots of unrelated filler
	_, _ = store.Create(wsID, Entry{
		Type:    TypeInfra,
		Title:   "Cluster Operations Runbook",
		Content: strings.Repeat("Routine cluster monitoring checklist and backup verification steps. ", 12) + "Check ratelimit headers occasionally.",
		Tags:    []string{"ops"},
	})
	// Concise focused doc mentioning "ratelimit" multiple times
	_, _ = store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "API Ratelimit Strategy",
		Content: "Enforce per-tenant ratelimit buckets with burst control. Ratelimit exceeded responses return HTTP 429 and Retry-After.",
		Tags:    []string{"ratelimit", "security"},
	})

	// Query loaded with German & English stop words + target term "ratelimit"
	res := store.Search(wsID, "die für das ratelimit mit the and with", "")
	if len(res) != 2 {
		t.Fatalf("expected exactly 2 ratelimit matches (excluding stop-word-only entry), got %d: %+v", len(res), res)
	}
	if res[0].Title != "API Ratelimit Strategy" {
		t.Fatalf("expected focused high-TF entry first, got %q", res[0].Title)
	}
	if res[1].Title != "Cluster Operations Runbook" {
		t.Fatalf("expected verbose single-mention entry second, got %q", res[1].Title)
	}
}

func TestRenderRelevantPromptBlockEnforcesMaxCharsOnPinnedEntries(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-pinned-cap"

	for i := 0; i < 4; i++ {
		_, err := store.Create(wsID, Entry{
			Type:    TypeADR,
			Title:   fmt.Sprintf("Großes Pinned ADR #%d mit Umlauten äöüß", i),
			Content: strings.Repeat("Wichtige Architektur-Entscheidung zur Mandanten-Trennung und Sicherheit. ", 25),
			Tags:    []string{"security", "architecture"},
			Pinned:  true,
		})
		if err != nil {
			t.Fatalf("Create pinned %d: %v", i, err)
		}
	}

	const capChars = 500
	block := store.RenderRelevantPromptBlock(wsID, "Mandanten Sicherheit", capChars)
	if block == "" {
		t.Fatal("expected non-empty capped prompt block")
	}
	if !utf8.ValidString(block) {
		t.Fatal("rendered prompt block must be valid UTF-8")
	}
	if runes := utf8.RuneCountInString(block); runes > capChars {
		t.Fatalf("pinned entries blew past maxChars cap: got %d runes > %d:\n%s", runes, capChars, block)
	}
}
