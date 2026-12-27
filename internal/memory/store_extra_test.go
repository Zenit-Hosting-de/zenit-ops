package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNewStoreAndLoadAllEdgeCases(t *testing.T) {
	// Empty / whitespace dataDir.
	if _, err := NewStore("   "); err == nil {
		t.Fatal("expected error for empty dataDir")
	}

	// dataDir points to a regular file -> MkdirAll fails.
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}
	if _, err := NewStore(blockerFile); err == nil {
		t.Fatal("expected error when dataDir is a regular file")
	}

	// loadAll ignores directories, dotfiles, non-.json files, and invalid workspace ID filenames.
	dataDir := t.TempDir()
	memDir := filepath.Join(dataDir, "memory")
	if err := os.MkdirAll(filepath.Join(memDir, "nested.json"), 0o700); err != nil {
		t.Fatalf("mkdir nested.json: %v", err)
	}
	for name, content := range map[string]string{
		".hidden.json": "{not valid json",
		"README.txt":   "ignore me",
		"..json":       "{not valid json", // trims to "." -> invalid workspaceId
		"valid.json":   `[{"title":"Legacy Entry","content":"Loaded from array","type":"UNKNOWN_TYPE","tags":["Go","go","  "]}]`,
		"empty.json":   "   \n\t  ",
	} {
		if err := os.WriteFile(filepath.Join(memDir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore with ignorable files failed: %v", err)
	}
	list := store.List("valid", "")
	if len(list) != 1 {
		t.Fatalf("expected 1 legacy entry, got %d", len(list))
	}
	e := list[0]
	if e.ID == "" || e.WorkspaceID != "valid" || e.Type != TypeConvention {
		t.Fatalf("expected normalized legacy entry, got %+v", e)
	}
	if !reflect.DeepEqual(e.Tags, []string{"Go"}) {
		t.Fatalf("expected sanitized tags [Go], got %#v", e.Tags)
	}
	if got := store.List("empty", ""); len(got) != 0 {
		t.Fatalf("expected empty list for whitespace-only file, got %+v", got)
	}

	// Calling List twice on a non-existent workspace exercises fileStamp.equal(!exists && !exists).
	if got := store.List("missing-ws", ""); len(got) != 0 {
		t.Fatalf("expected empty list for missing workspace, got %+v", got)
	}
	if got := store.List("missing-ws", ""); len(got) != 0 {
		t.Fatalf("expected empty list on second read for missing workspace, got %+v", got)
	}

	// loadAll on a missing directory succeeds cleanly.
	missingStore := &Store{
		dir:     filepath.Join(t.TempDir(), "does-not-exist"),
		entries: make(map[string][]Entry),
		stamps:  make(map[string]fileStamp),
	}
	if err := missingStore.loadAll(); err != nil {
		t.Fatalf("expected loadAll on missing dir to return nil, got %v", err)
	}

	// loadAll when dir is a regular file returns an error.
	fileStore := &Store{
		dir:     blockerFile,
		entries: make(map[string][]Entry),
		stamps:  make(map[string]fileStamp),
	}
	if err := fileStore.loadAll(); err == nil {
		t.Fatal("expected loadAll to fail when dir is a file")
	}

	// NewStore fails if a valid workspace JSON file is corrupted.
	corruptDir := t.TempDir()
	corruptMem := filepath.Join(corruptDir, "memory")
	if err := os.MkdirAll(corruptMem, 0o700); err != nil {
		t.Fatalf("mkdir corrupt mem: %v", err)
	}
	if err := os.WriteFile(filepath.Join(corruptMem, "ws-corrupt.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := NewStore(corruptDir); err == nil {
		t.Fatal("expected NewStore error on corrupted workspace file")
	}
}

func TestParseWorkspaceFileEdgeCases(t *testing.T) {
	if _, err := parseWorkspaceFile("ws", []byte("[invalid")); err == nil {
		t.Fatal("expected error for malformed JSON array")
	}
	if _, err := parseWorkspaceFile("ws", []byte("{invalid")); err == nil {
		t.Fatal("expected error for malformed JSON object")
	}

	raw := []byte(`{"workspaceId":"ws","entries":[{"id":"","workspaceId":"","type":" ADR ","title":"T","content":"C","tags":["a","A"]}]}`)
	entries, err := parseWorkspaceFile("ws", raw)
	if err != nil {
		t.Fatalf("parseWorkspaceFile: %v", err)
	}
	if len(entries) != 1 || entries[0].ID == "" || entries[0].WorkspaceID != "ws" || entries[0].Type != TypeADR {
		t.Fatalf("unexpected normalized entry: %+v", entries)
	}
	if !reflect.DeepEqual(entries[0].Tags, []string{"a"}) {
		t.Fatalf("unexpected tags: %#v", entries[0].Tags)
	}

	empty, err := parseWorkspaceFile("ws", []byte("   "))
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice for blank file, got len=%d err=%v", len(empty), err)
	}
}

func TestPersistenceCorruptionAndRecovery(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-recover"
	created, err := store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Initial Entry",
		Content: "Original valid state.",
		Tags:    []string{"init"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	filePath := store.workspaceFilePath(wsID)
	corruptPayload := []byte("{corrupt json payload!!!")
	if err := os.WriteFile(filePath, corruptPayload, 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filePath, future, future); err != nil {
		t.Fatalf("chtimes corrupt file: %v", err)
	}

	// Read paths keep serving the last good cached entries instead of panicking or wiping state.
	if got, ok := store.Get(wsID, created.ID); !ok || got.Title != "Initial Entry" {
		t.Fatalf("expected cached entry while file is corrupt, got ok=%v entry=%+v", ok, got)
	}

	// Mutating operations return errors (or 0 for ImportEntries) and leave the corrupt file untouched.
	if _, err := store.Create(wsID, Entry{Type: TypeADR, Title: "New", Content: "Body"}); err == nil {
		t.Fatal("expected Create error on corrupt file")
	}
	if _, err := store.Update(wsID, created.ID, Entry{Title: "Updated"}); err == nil {
		t.Fatal("expected Update error on corrupt file")
	}
	if err := store.Delete(wsID, created.ID); err == nil {
		t.Fatal("expected Delete error on corrupt file")
	}
	if added := store.ImportEntries(wsID, []Entry{{Type: TypeADR, Title: "Imp", Content: "Body"}}); added != 0 {
		t.Fatalf("expected ImportEntries to return 0 on corrupt file, got %d", added)
	}
	if _, err := store.ExtractFromPipelineSummary(wsID, "r1", "t", []string{"[backend] Added new REST API endpoint handling."}, nil); err == nil {
		t.Fatal("expected ExtractFromPipelineSummary error on corrupt file")
	}
	if raw, err := os.ReadFile(filePath); err != nil || string(raw) != string(corruptPayload) {
		t.Fatalf("corrupt file was unexpectedly overwritten: err=%v raw=%q", err, string(raw))
	}

	// Replace with valid legacy array JSON -> store recovers on next read.
	recovered := []byte(`[{"id":"rec-1","title":"Recovered Entry","content":"Restored from backup.","type":"infra"}]`)
	if err := os.WriteFile(filePath, recovered, 0o600); err != nil {
		t.Fatalf("write recovered file: %v", err)
	}
	future2 := future.Add(2 * time.Second)
	if err := os.Chtimes(filePath, future2, future2); err != nil {
		t.Fatalf("chtimes recovered file: %v", err)
	}
	if got, ok := store.Get(wsID, "rec-1"); !ok || got.Title != "Recovered Entry" || got.Type != TypeInfra {
		t.Fatalf("expected recovered entry, got ok=%v entry=%+v", ok, got)
	}

	// External removal of the workspace file clears cached entries on next read.
	if err := os.Remove(filePath); err != nil {
		t.Fatalf("remove workspace file: %v", err)
	}
	if list := store.List(wsID, ""); len(list) != 0 {
		t.Fatalf("expected empty list after external file removal, got %+v", list)
	}
}

func TestReloadAndSaveAndLockErrorPaths(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based error tests require non-root user")
	}

	// Stat error (non-ErrNotExist) when memory dir has no search permission.
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := os.Chmod(store.dir, 0o000); err != nil {
		t.Fatalf("chmod 0000: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(store.dir, 0o700) })

	store.mu.Lock()
	err = store.reloadWorkspaceLocked("ws-stat-err")
	store.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "stat memory file") {
		t.Fatalf("expected stat error, got %v", err)
	}
	if err := os.Chmod(store.dir, 0o700); err != nil {
		t.Fatalf("restore chmod 0700: %v", err)
	}

	// ReadFile error when target workspace file is a directory.
	dirTarget := store.workspaceFilePath("ws-isdir")
	if err := os.MkdirAll(dirTarget, 0o700); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	store.mu.Lock()
	err = store.reloadWorkspaceLocked("ws-isdir")
	store.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "read memory file") {
		t.Fatalf("expected read error for directory target, got %v", err)
	}

	// saveWorkspaceLocked: nil entries persists empty JSON array.
	store.mu.Lock()
	if err := store.saveWorkspaceLocked("ws-nil", nil); err != nil {
		store.mu.Unlock()
		t.Fatalf("saveWorkspaceLocked(nil): %v", err)
	}
	store.mu.Unlock()
	rawNil, err := os.ReadFile(store.workspaceFilePath("ws-nil"))
	if err != nil || !strings.Contains(string(rawNil), `"entries": []`) {
		t.Fatalf("expected empty JSON array for nil entries, err=%v raw=%q", err, string(rawNil))
	}

	// saveWorkspaceLocked: Rename fails when target is a non-empty directory; temp file is cleaned up.
	nonEmptyDir := store.workspaceFilePath("ws-rename-fail")
	if err := os.MkdirAll(nonEmptyDir, 0o700); err != nil {
		t.Fatalf("mkdir non-empty target: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nonEmptyDir, "child"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write child: %v", err)
	}
	store.mu.Lock()
	err = store.saveWorkspaceLocked("ws-rename-fail", []Entry{})
	store.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "rename memory store file") {
		t.Fatalf("expected rename error, got %v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(store.dir, ".ltm-*.tmp"))
	if len(matches) != 0 {
		t.Fatalf("expected temp file cleanup after failed rename, found %v", matches)
	}

	// saveWorkspaceLocked: CreateTemp fails on read-only dir.
	roDir := t.TempDir()
	roStore, err := NewStore(roDir)
	if err != nil {
		t.Fatalf("roStore NewStore: %v", err)
	}
	if err := os.Chmod(roStore.dir, 0o500); err != nil {
		t.Fatalf("chmod 0500: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(roStore.dir, 0o700) })

	roStore.mu.Lock()
	err = roStore.saveWorkspaceLocked("ws-ro", []Entry{})
	roStore.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "create temp memory store file") {
		t.Fatalf("expected CreateTemp error on read-only dir, got %v", err)
	}

	// Mutating methods fail cleanly when acquireFileLock hits permission denied.
	if _, err := roStore.Create("ws-ro", Entry{Type: TypeADR, Title: "T", Content: "C"}); err == nil {
		t.Fatal("expected Create lock error on read-only dir")
	}
	if _, err := roStore.Update("ws-ro", "id-1", Entry{Title: "T"}); err == nil {
		t.Fatal("expected Update lock error on read-only dir")
	}
	if err := roStore.Delete("ws-ro", "id-1"); err == nil {
		t.Fatal("expected Delete lock error on read-only dir")
	}
	if got := roStore.ImportEntries("ws-ro", []Entry{{Type: TypeADR, Title: "T", Content: "C"}}); got != 0 {
		t.Fatalf("expected ImportEntries 0 on lock error, got %d", got)
	}
	if _, err := roStore.ExtractFromPipelineSummary("ws-ro", "", "t", []string{"Valid long enough summary text."}, nil); err == nil {
		t.Fatal("expected ExtractFromPipelineSummary lock error on read-only dir")
	}
	if err := os.Chmod(roStore.dir, 0o700); err != nil {
		t.Fatalf("restore roStore chmod: %v", err)
	}

	// saveWorkspaceLocked: MkdirAll fails when dir is under a regular file.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	badDirStore := &Store{dir: filepath.Join(blocker, "memory"), stamps: map[string]fileStamp{}}
	badDirStore.mu.Lock()
	err = badDirStore.saveWorkspaceLocked("ws", []Entry{})
	badDirStore.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "ensure memory dir") {
		t.Fatalf("expected ensure memory dir error, got %v", err)
	}

	// acquireFileLock: MkdirAll error, default zero args, and timeout error.
	if _, err := acquireFileLock(filepath.Join(blocker, "locks", "a.lock"), 0, 0); err == nil {
		t.Fatal("expected acquireFileLock MkdirAll error")
	}
	freshLock := filepath.Join(t.TempDir(), "held.lock")
	if err := os.WriteFile(freshLock, []byte("1234\n"), 0o600); err != nil {
		t.Fatalf("write fresh lock: %v", err)
	}
	if _, err := acquireFileLock(freshLock, 35*time.Millisecond, 10*time.Second); err == nil || !strings.Contains(err.Error(), "timeout acquiring lock") {
		t.Fatalf("expected lock timeout error, got %v", err)
	}
	// Calling with zero timeout/staleAfter succeeds on an unlocked path.
	unlock, err := acquireFileLock(filepath.Join(t.TempDir(), "ok.lock"), 0, 0)
	if err != nil {
		t.Fatalf("acquireFileLock defaults: %v", err)
	}
	unlock()
}

func TestValidationAndCRUDErrorPaths(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Invalid workspace IDs across all entrypoints.
	for _, badWS := range []string{"", "  ", ".", "..", "a/b", `a\b`, "foo..bar"} {
		if _, ok := store.Get(badWS, "id"); ok {
			t.Fatalf("Get(%q): expected false", badWS)
		}
		if got := store.List(badWS, ""); len(got) != 0 {
			t.Fatalf("List(%q): expected empty slice", badWS)
		}
		if got := store.Search(badWS, "query", ""); len(got) != 0 {
			t.Fatalf("Search(%q): expected empty slice", badWS)
		}
		if _, err := store.Create(badWS, Entry{Type: TypeADR, Title: "t", Content: "c"}); err == nil {
			t.Fatalf("Create(%q): expected error", badWS)
		}
		if _, err := store.Update(badWS, "id", Entry{Title: "t"}); err == nil {
			t.Fatalf("Update(%q): expected error", badWS)
		}
		if err := store.Delete(badWS, "id"); err == nil {
			t.Fatalf("Delete(%q): expected error", badWS)
		}
		if got := store.ImportEntries(badWS, []Entry{{Type: TypeADR, Title: "t", Content: "c"}}); got != 0 {
			t.Fatalf("ImportEntries(%q): expected 0", badWS)
		}
		if err := store.SyncToMarkdown(badWS, t.TempDir()); err == nil {
			t.Fatalf("SyncToMarkdown(%q): expected error", badWS)
		}
		if got := store.RenderRelevantPromptBlock(badWS, "q", 100); got != "" {
			t.Fatalf("RenderRelevantPromptBlock(%q): expected empty", badWS)
		}
		if _, err := store.ExtractFromPipelineSummary(badWS, "r", "t", []string{"long summary text"}, nil); err == nil {
			t.Fatalf("ExtractFromPipelineSummary(%q): expected error", badWS)
		}
	}

	wsID := "ws-valid"
	if _, ok := store.Get(wsID, "   "); ok {
		t.Fatal("expected Get with blank ID to return false")
	}
	if _, ok := store.Get(wsID, "nonexistent"); ok {
		t.Fatal("expected Get with missing ID to return false")
	}
	if _, err := store.Update(wsID, "  ", Entry{Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for blank Update ID, got %v", err)
	}
	if _, err := store.Update(wsID, "missing", Entry{Type: EntryType("nope")}); err == nil {
		t.Fatal("expected error for invalid patch type")
	}
	if _, err := store.Update(wsID, "missing", Entry{Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing Update ID, got %v", err)
	}
	if err := store.Delete(wsID, "  "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for blank Delete ID, got %v", err)
	}
	if err := store.SyncToMarkdown(wsID, "   "); err == nil {
		t.Fatal("expected error for blank workspacePath in SyncToMarkdown")
	}

	// SyncToMarkdown on empty workspace renders empty-state section.
	emptyWS := t.TempDir()
	if err := store.SyncToMarkdown(wsID, emptyWS); err != nil {
		t.Fatalf("SyncToMarkdown empty: %v", err)
	}
	rawMD, err := os.ReadFile(filepath.Join(emptyWS, ".agent", "memory.md"))
	if err != nil || !strings.Contains(string(rawMD), "Noch keine Einträge") {
		t.Fatalf("expected empty markdown note, err=%v md=%q", err, string(rawMD))
	}

	// Create with duplicate explicit ID reassigns a fresh ID instead of overwriting.
	e1, err := store.Create(wsID, Entry{
		ID:      "fixed-id",
		Type:    TypeADR,
		Title:   "First",
		Content: "Body 1",
		Source:  "",
	})
	if err != nil {
		t.Fatalf("Create e1: %v", err)
	}
	if e1.Source != "manual" {
		t.Fatalf("expected default source 'manual', got %q", e1.Source)
	}
	e2, err := store.Create(wsID, Entry{
		ID:      "fixed-id",
		Type:    TypeADR,
		Title:   "Second",
		Content: "Body 2",
	})
	if err != nil {
		t.Fatalf("Create e2: %v", err)
	}
	if e2.ID == e1.ID {
		t.Fatalf("expected colliding ID to be regenerated, both are %q", e1.ID)
	}

	// Update source field explicitly.
	upd, err := store.Update(wsID, e1.ID, Entry{Source: "review"})
	if err != nil || upd.Source != "review" {
		t.Fatalf("expected updated source 'review', got entry=%+v err=%v", upd, err)
	}

	// ImportEntries edge cases: empty slice, invalid type, ID collision, explicit timestamps/source, all-skipped batch.
	if got := store.ImportEntries(wsID, nil); got != 0 {
		t.Fatalf("expected 0 for empty import, got %d", got)
	}
	past := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	added := store.ImportEntries(wsID, []Entry{
		{Type: EntryType("invalid"), Title: "Skip Invalid", Content: "Content"},
		{ID: e1.ID, Type: TypeSnippet, Title: "Colliding ID Import", Content: "Snippet body", CreatedAt: past, UpdatedAt: past, Source: "migration"},
	})
	if added != 1 {
		t.Fatalf("expected 1 imported entry, got %d", added)
	}
	if got := store.ImportEntries(wsID, []Entry{{Type: TypeSnippet, Title: "Colliding ID Import", Content: "dup"}}); got != 0 {
		t.Fatalf("expected 0 when all entries skipped, got %d", got)
	}
	if got := store.Search(wsID, "   ", ""); len(got) != 3 {
		t.Fatalf("expected empty search query to fall back to List (3 entries), got %d", len(got))
	}
	allEntries := store.List(wsID, "")
	var imported Entry
	for _, item := range allEntries {
		if item.Title == "Colliding ID Import" {
			imported = item
		}
	}
	if imported.ID == e1.ID || imported.Source != "migration" || !imported.CreatedAt.Equal(past) || !imported.UpdatedAt.Equal(past) {
		t.Fatalf("unexpected imported entry: %+v", imported)
	}

	// normalizeEntryType with empty type and defaultIfEmpty=false fails.
	if _, err := normalizeEntryType("", false); err == nil {
		t.Fatal("expected error for empty type when defaultIfEmpty is false")
	}

	// cloneEntry with nil Tags returns non-nil empty slice.
	cloned := cloneEntry(Entry{ID: "x", Tags: nil})
	if cloned.Tags == nil || len(cloned.Tags) != 0 {
		t.Fatalf("expected non-nil empty tags from cloneEntry, got %#v", cloned.Tags)
	}
}

func TestSearchRankingAndTokenizeEdgeCases(t *testing.T) {
	// Tokenization edge cases.
	if got := tokenizeQuery("foo-bar_baz --trim__ a-xy"); !reflect.DeepEqual(got, []string{"foo-bar_baz", "foo", "bar", "baz", "trim", "a-xy", "xy"}) {
		t.Fatalf("unexpected hyphen/underscore tokens: %#v", got)
	}
	if got := tokenizeQuery("the and für mit"); !reflect.DeepEqual(got, []string{"the", "and", "für", "mit"}) {
		t.Fatalf("expected stop-word fallback to keep >=2-char tokens, got %#v", got)
	}
	if got := tokenizeQuery("a b c"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("expected 1-char fallback tokens, got %#v", got)
	}
	if got := tokenizeQuery("!!! ???"); len(got) != 0 {
		t.Fatalf("expected empty tokens for punctuation-only query, got %#v", got)
	}

	// Corpus stats edge cases: empty corpus and empty token list.
	emptyStats := buildCorpusStats(nil, []string{"foo"})
	if emptyStats.avgDocLen != 1 || emptyStats.docCount != 0 {
		t.Fatalf("unexpected empty corpus stats: %+v", emptyStats)
	}
	shortStats := buildCorpusStats([]Entry{{Title: "Hi", Content: "Ok"}}, nil)
	if shortStats.avgDocLen != 32 {
		t.Fatalf("expected avgDocLen floor 32, got %v", shortStats.avgDocLen)
	}

	// Partial tag match, partial type match, source match, short docLen floor, pinned boost vs zero score.
	e := Entry{
		Type:    TypeAPIContract,
		Title:   "A",
		Content: "B",
		Tags:    []string{"my-webhook-handler"},
		Source:  "pipeline:special-src",
		Pinned:  true,
	}
	stats := buildCorpusStats([]Entry{e}, []string{"webhook", "contract", "special"})
	sc := scoreEntryTFIDF(e, "webhook contract special", []string{"webhook", "contract", "special"}, stats)
	if sc <= 0 {
		t.Fatalf("expected positive TF-IDF score from partial tag/type/source matches, got %v", sc)
	}
	if zero := scoreEntryTFIDF(e, "nomatchxyz", []string{"nomatchxyz"}, stats); zero != 0 {
		t.Fatalf("expected pinned entry with no matches to score 0, got %v", zero)
	}

	// Tie-breaking via entryBefore (UpdatedAt, CreatedAt, ID).
	t1 := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	if !entryBefore(Entry{ID: "b", CreatedAt: t2, UpdatedAt: t1}, Entry{ID: "a", CreatedAt: t1, UpdatedAt: t1}) {
		t.Fatal("expected newer CreatedAt to sort first when UpdatedAt ties")
	}
	if !entryBefore(Entry{ID: "a", CreatedAt: t1, UpdatedAt: t1}, Entry{ID: "b", CreatedAt: t1, UpdatedAt: t1}) {
		t.Fatal("expected lexicographically smaller ID to sort first when timestamps tie")
	}

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-rank"
	_, _ = store.Create(wsID, Entry{Type: TypeInfra, Title: "Alpha", Content: "Identical needle term", Source: "src-one"})
	_, _ = store.Create(wsID, Entry{Type: TypeInfra, Title: "Alpha", Content: "Identical needle term", Source: "src-one"})
	if res := store.Search(wsID, "needle", ""); len(res) != 2 {
		t.Fatalf("expected 2 tied search matches, got %d", len(res))
	}
}

func TestRenderPromptBlockAndMarkdownPruningEdgeCases(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-prune"

	// Non-empty store with only unpinned entries and non-matching query returns empty string.
	_, _ = store.Create(wsID, Entry{
		Type:    TypeSnippet,
		Title:   "Go Context Cancel",
		Content: "Always defer cancel() after context.WithTimeout.",
		Tags:    []string{"go", "context"},
	})
	if got := store.RenderRelevantPromptBlock(wsID, "completely-unrelated-token", 0); got != "" {
		t.Fatalf("expected empty prompt block when query matches nothing and nothing is pinned, got %q", got)
	}

	// Empty query with default maxChars (<=0) includes unpinned entry.
	if got := store.RenderRelevantPromptBlock(wsID, "", 0); !strings.Contains(got, "Go Context Cancel") {
		t.Fatalf("expected unpinned entry included on empty query with default maxChars:\n%s", got)
	}

	// Add pinned entries with different relevance scores and a long unpinned entry for truncation.
	_, _ = store.Create(wsID, Entry{
		Type:    TypeADR,
		Title:   "Pinned Low Relevance",
		Content: "General repository convention.",
		Pinned:  true,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeGotcha,
		Title:   "Pinned Postgres Deadlock",
		Content: "Always lock postgres rows in deterministic ID order to avoid deadlock.",
		Tags:    []string{"postgres"},
		Pinned:  true,
	})
	_, _ = store.Create(wsID, Entry{
		Type:    TypeInfra,
		Title:   "Postgres Backup Rotation",
		Content: strings.Repeat("Postgres WAL archiving and point-in-time recovery checklist. ", 10),
		Tags:    []string{"postgres"},
	})
	_, _ = store.Create(wsID, Entry{Type: TypeAPIContract, Title: "API Contract", Content: "REST v2 contract.", Source: "spec"})
	_, _ = store.Create(wsID, Entry{Type: TypeConvention, Title: "Naming Rule", Content: "Use camelCase JSON."})

	// maxChars smaller than header returns truncated header.
	short := store.RenderRelevantPromptBlock(wsID, "postgres", 12)
	if utf8.RuneCountInString(short) != 12 {
		t.Fatalf("expected 12-rune truncated header, got %d (%q)", utf8.RuneCountInString(short), short)
	}

	// Pinned entries ordered by relevance score first, and long unpinned entry truncated with ellipsis.
	block := store.RenderRelevantPromptBlock(wsID, "postgres deadlock", 360)
	deadlockIdx := strings.Index(block, "Pinned Postgres Deadlock")
	lowIdx := strings.Index(block, "Pinned Low Relevance")
	if deadlockIdx < 0 || lowIdx < 0 || deadlockIdx > lowIdx {
		t.Fatalf("expected higher-scoring pinned entry first:\n%s", block)
	}
	if !strings.Contains(block, "...") {
		t.Fatalf("expected truncated excerpt with ellipsis:\n%s", block)
	}
	if runes := utf8.RuneCountInString(block); runes > 360 {
		t.Fatalf("expected block <= 360 runes, got %d", runes)
	}

	// Exact-budget fit exits appendCapped cleanly on remaining <= 0.
	full := store.RenderRelevantPromptBlock(wsID, "postgres", 10000)
	exactCap := utf8.RuneCountInString("## Langzeit-Speicher (Projekt-Wissen & ADRs)\n") +
		utf8.RuneCountInString(formatPromptEntryLine(store.List(wsID, "")[0]))
	exact := store.RenderRelevantPromptBlock(wsID, "", exactCap)
	if utf8.RuneCountInString(exact) != exactCap {
		t.Fatalf("expected exact fit %d runes, got %d:\n%s", exactCap, utf8.RuneCountInString(exact), exact)
	}
	if len(full) <= len(exact) {
		t.Fatal("expected uncapped block to be longer than exact-cap block")
	}

	// Full Markdown rendering covers all 6 sections + pinned + metadata branches.
	wsDir := t.TempDir()
	if err := store.SyncToMarkdown(wsID, wsDir); err != nil {
		t.Fatalf("SyncToMarkdown all types: %v", err)
	}
	rawMD, err := os.ReadFile(filepath.Join(wsDir, ".agent", "memory.md"))
	if err != nil {
		t.Fatalf("read memory.md: %v", err)
	}
	md := string(rawMD)
	for _, heading := range []string{
		"## Gepinnte Kern-Entscheidungen",
		"## API-Contracts",
		"## Konventionen",
		"## Infrastruktur & Betrieb",
		"## Code-Snippets",
	} {
		if !strings.Contains(md, heading) {
			t.Errorf("expected section %q in markdown:\n%s", heading, md)
		}
	}
}

func TestExtractionAndHelpersEdgeCases(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-extract"

	// No valid candidates -> returns empty slice.
	empty, err := store.ExtractFromPipelineSummary(wsID, "", "", []string{"short"}, [][2]string{{"q", "  "}})
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected 0 candidates, got len=%d err=%v", len(empty), err)
	}

	// Empty runID -> source "pipeline"; short body after layer tag falls back to full cleaned text;
	// Q&A with empty question gets "Klärung: " prefix; duplicate content fingerprint is skipped.
	created, err := store.ExtractFromPipelineSummary(
		wsID,
		"",
		"Short ticket",
		[]string{
			"[backend] ok",
			"[ops] Use Kubernetes helm chart deployment with Postgres readiness probes.",
			"[infra] Use Kubernetes helm chart deployment with Postgres readiness probes.",
		},
		[][2]string{
			{"", "Use command: go test -count=1 ./... as snippet."},
		},
	)
	if err != nil {
		t.Fatalf("ExtractFromPipelineSummary: %v", err)
	}
	if len(created) != 3 {
		t.Fatalf("expected 3 deduplicated entries, got %d: %+v", len(created), created)
	}
	if created[0].Source != "pipeline" {
		t.Fatalf("expected source 'pipeline', got %q", created[0].Source)
	}
	if !strings.HasPrefix(created[2].Title, "Klärung: ") || created[2].Type != TypeSnippet {
		t.Fatalf("expected Klärung snippet entry, got %+v", created[2])
	}

	// Deduplication by identical content even when title/type differ.
	dup, err := store.ExtractFromPipelineSummary(wsID, "r2", "Short ticket", []string{
		"Use Kubernetes helm chart deployment with Postgres readiness probes.",
	}, nil)
	if err != nil || len(dup) != 0 {
		t.Fatalf("expected 0 entries when content fingerprint matches existing entry, got len=%d err=%v", len(dup), err)
	}

	// splitLeadingLayerTag edge cases.
	for _, tc := range []struct {
		in, wantTag, wantRest string
	}{
		{"[ops] Configure ingress", "ops", "Configure ingress"},
		{"[] empty tag", "", "[] empty tag"},
		{"[   ] blank tag", "", "[   ] blank tag"},
		{"[onlytag]", "", "[onlytag]"},
		{"[" + strings.Repeat("x", 40) + "] too long", "", "[" + strings.Repeat("x", 40) + "] too long"},
	} {
		tag, rest := splitLeadingLayerTag(tc.in)
		if tag != tc.wantTag || rest != tc.wantRest {
			t.Errorf("splitLeadingLayerTag(%q) = (%q, %q), want (%q, %q)", tc.in, tag, rest, tc.wantTag, tc.wantRest)
		}
	}

	// firstClause edge cases.
	if got := firstClause("   ", 40); got != "" {
		t.Fatalf("expected empty clause, got %q", got)
	}
	if got := firstClause("First sentence done. Second sentence follows.", 40); got != "First sentence done" {
		t.Fatalf("unexpected clause split: %q", got)
	}
	if got := firstClause("Short. Trailing text without another separator here", 20); strings.HasSuffix(got, " ") {
		t.Fatalf("expected trimmed truncated clause, got %q", got)
	}

	// inferEntryType covers all 6 categories.
	cases := map[string]EntryType{
		"OpenAPI endpoint schema":           TypeAPIContract,
		"Watch out for deadlock gotcha":     TypeGotcha,
		"Deploy Kubernetes cluster ingress": TypeInfra,
		"Architecture decision ADR":         TypeADR,
		"Run command: make verify":          TypeSnippet,
		"Keep functions small and focused":  TypeConvention,
	}
	for input, want := range cases {
		if got := inferEntryType(input); got != want {
			t.Errorf("inferEntryType(%q) = %q, want %q", input, got, want)
		}
	}

	// truncateRunes edge cases.
	if got := truncateRunes("abcdef", 0); got != "" {
		t.Fatalf("expected empty string for max<=0, got %q", got)
	}
	if got := truncateRunes("abc", 10); got != "abc" {
		t.Fatalf("expected unchanged string, got %q", got)
	}
	if got := truncateRunes("äöüß€", 3); got != "äöü" {
		t.Fatalf("expected valid UTF-8 rune truncation, got %q", got)
	}
}

func TestConcurrentReadsWritesAcrossWorkspaces(t *testing.T) {
	dataDir := t.TempDir()
	s1, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("s1 NewStore: %v", err)
	}
	s2, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("s2 NewStore: %v", err)
	}

	var wg sync.WaitGroup
	workspaces := []string{"ws-one", "ws-two"}
	for _, ws := range workspaces {
		ws := ws
		for g := 0; g < 4; g++ {
			g := g
			wg.Add(1)
			go func() {
				defer wg.Done()
				active := s1
				if g%2 == 1 {
					active = s2
				}
				for i := 0; i < 10; i++ {
					entry, err := active.Create(ws, Entry{
						Type:    TypeConvention,
						Title:   fmt.Sprintf("Entry %s-%d-%d", ws, g, i),
						Content: fmt.Sprintf("Body content for search ranking %d", i),
						Tags:    []string{"concurrent", ws},
						Pinned:  i == 0,
					})
					if err != nil {
						t.Errorf("Create(%s): %v", ws, err)
						return
					}
					_, _ = s1.Get(ws, entry.ID)
					_ = s2.List(ws, "")
					_ = s1.Search(ws, "search ranking", "")
					_ = s2.RenderRelevantPromptBlock(ws, "ranking", 400)
					if i%2 == 0 {
						if _, err := active.Update(ws, entry.ID, Entry{Pinned: false, Source: "updated"}); err != nil && !errors.Is(err, ErrNotFound) {
							t.Errorf("Update(%s): %v", ws, err)
						}
					}
				}
			}()
		}
	}
	wg.Wait()

	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	for _, ws := range workspaces {
		if got := len(reloaded.List(ws, "")); got != 40 {
			t.Fatalf("workspace %s: expected 40 entries, got %d", ws, got)
		}
	}
}
