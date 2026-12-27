package handoff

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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestNewStoreValidationAndErrors(t *testing.T) {
	if _, err := NewStore(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NewStore(\"\") err = %v, want ErrInvalidInput", err)
	}
	if _, err := NewStore("   \t\n  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("NewStore(whitespace) err = %v, want ErrInvalidInput", err)
	}

	// Regular file in place of dataDir causes MkdirAll failure.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile blocker: %v", err)
	}
	if _, err := NewStore(blocker); err == nil {
		t.Fatalf("expected NewStore to fail when dataDir is a regular file")
	}

	// loadAll directly on a missing directory should fail cleanly.
	missingStore := &Store{
		dir:  filepath.Join(t.TempDir(), "does-not-exist"),
		byWS: make(map[string][]HandoffRecord),
	}
	if err := missingStore.loadAll(); err == nil {
		t.Fatalf("expected loadAll to fail on missing directory")
	}
}

func TestStoreLoadAllRecoveryNormalizationAndFiltering(t *testing.T) {
	dataDir := t.TempDir()
	handoffsDir := filepath.Join(dataDir, "handoffs")
	if err := os.MkdirAll(handoffsDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	// Ignored entries: subdirectory, non-.json file, bare ".json" filename.
	if err := os.MkdirAll(filepath.Join(handoffsDir, "subdir.json"), 0o700); err != nil {
		t.Fatalf("MkdirAll subdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(handoffsDir, "notes.txt"), []byte("ignore me"), 0o600); err != nil {
		t.Fatalf("WriteFile notes.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(handoffsDir, "ws-temp.1234.tmp"), []byte("partial"), 0o600); err != nil {
		t.Fatalf("WriteFile .tmp: %v", err)
	}
	if err := os.WriteFile(filepath.Join(handoffsDir, ".json"), []byte("[]"), 0o600); err != nil {
		t.Fatalf("WriteFile .json: %v", err)
	}

	// Workspace file containing JSON null -> normalized to empty slice.
	if err := os.WriteFile(filepath.Join(handoffsDir, "ws-null.json"), []byte("null"), 0o600); err != nil {
		t.Fatalf("WriteFile ws-null.json: %v", err)
	}

	// Workspace file with unsorted records, missing workspaceId, invalid/mixed triggers, and nil slices.
	tOld := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	rawRecords := fmt.Sprintf(`[
		{
			"id": "ho-old",
			"title": "Older record",
			"trigger": "UNKNOWN_TRIGGER",
			"summary": "old",
			"createdAt": %q
		},
		{
			"id": "ho-new",
			"workspaceId": "",
			"title": "Newer record",
			"trigger": "  Pipeline_Checkpoint  ",
			"summary": "new",
			"createdAt": %q
		}
	]`, tOld.Format(time.RFC3339), tNew.Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(handoffsDir, "ws-legacy.json"), []byte(rawRecords), 0o600); err != nil {
		t.Fatalf("WriteFile ws-legacy.json: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	nullList, err := store.List("ws-null")
	if err != nil {
		t.Fatalf("List(ws-null): %v", err)
	}
	if nullList == nil || len(nullList) != 0 {
		t.Fatalf("expected non-nil empty list for ws-null, got %#v", nullList)
	}

	legacyList, err := store.List("ws-legacy")
	if err != nil {
		t.Fatalf("List(ws-legacy): %v", err)
	}
	if len(legacyList) != 2 {
		t.Fatalf("expected 2 legacy records, got %d", len(legacyList))
	}
	if legacyList[0].ID != "ho-new" || legacyList[1].ID != "ho-old" {
		t.Fatalf("expected newest-first order [ho-new, ho-old], got [%s, %s]", legacyList[0].ID, legacyList[1].ID)
	}
	if legacyList[0].WorkspaceID != "ws-legacy" || legacyList[1].WorkspaceID != "ws-legacy" {
		t.Errorf("expected empty workspaceId backfilled from filename, got %q and %q", legacyList[0].WorkspaceID, legacyList[1].WorkspaceID)
	}
	if legacyList[0].Trigger != TriggerPipelineCheckpoint {
		t.Errorf("legacyList[0].Trigger = %q, want %q", legacyList[0].Trigger, TriggerPipelineCheckpoint)
	}
	if legacyList[1].Trigger != TriggerManual {
		t.Errorf("legacyList[1].Trigger = %q, want %q", legacyList[1].Trigger, TriggerManual)
	}
	for i, rec := range legacyList {
		if rec.ChangedFiles == nil || rec.OpenTasks == nil || rec.KeyDecisions == nil ||
			rec.GraphHighlights == nil || rec.NextSteps == nil {
			t.Errorf("legacyList[%d] has nil slice(s): %#v", i, rec)
		}
	}

	// Corrupt JSON must fail loudly instead of silently losing records.
	corruptDir := t.TempDir()
	corruptHandoffs := filepath.Join(corruptDir, "handoffs")
	if err := os.MkdirAll(corruptHandoffs, 0o700); err != nil {
		t.Fatalf("MkdirAll corrupt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(corruptHandoffs, "ws-bad.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("WriteFile corrupt: %v", err)
	}
	if _, err := NewStore(corruptDir); err == nil || !strings.Contains(err.Error(), "parse handoff file") {
		t.Fatalf("expected parse error for corrupt JSON, got %v", err)
	}

	// Broken symlink ending in .json triggers ReadFile error in loadAll.
	unreadableDir := t.TempDir()
	unreadableHandoffs := filepath.Join(unreadableDir, "handoffs")
	if err := os.MkdirAll(unreadableHandoffs, 0o700); err != nil {
		t.Fatalf("MkdirAll unreadable: %v", err)
	}
	brokenLink := filepath.Join(unreadableHandoffs, "ws-broken.json")
	if err := os.Symlink(filepath.Join(unreadableHandoffs, "missing-target.json"), brokenLink); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if _, err := NewStore(unreadableDir); err == nil || !strings.Contains(err.Error(), "read handoff file") {
		t.Fatalf("expected read error for broken symlink, got %v", err)
	}
}

func TestWorkspaceValidationScopingAndCloning(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	invalidIDs := []string{"", "   ", ".", "..", "a/b", `a\b`, "../escape", "/abs"}
	for _, id := range invalidIDs {
		if _, err := store.List(id); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("List(%q) err = %v, want ErrInvalidInput", id, err)
		}
		if _, err := store.Create(CreateInput{WorkspaceID: id, Title: "x"}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Create(%q) err = %v, want ErrInvalidInput", id, err)
		}
		if err := store.Delete(id, "ho-1"); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Delete(%q) err = %v, want ErrInvalidInput", id, err)
		}
	}

	// Empty/whitespace lookups return false or ErrNotFound.
	if _, ok := store.Get("", "ho-1"); ok {
		t.Errorf("Get with empty workspaceID should return false")
	}
	if _, ok := store.Get("ws-a", "   "); ok {
		t.Errorf("Get with empty id should return false")
	}
	if _, ok := store.Latest("   "); ok {
		t.Errorf("Latest with empty workspaceID should return false")
	}
	if err := store.Delete("ws-a", "   "); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete with empty id err = %v, want ErrNotFound", err)
	}

	// Workspace isolation and whitespace trimming.
	recA, err := store.Create(CreateInput{
		WorkspaceID:     "  ws-a  ",
		Title:           "WS A Handoff",
		ChangedFiles:    []string{" a.go ", "", "   ", "a.go", "b.go"},
		OpenTasks:       []string{"task-a"},
		KeyDecisions:    []string{"dec-a"},
		GraphHighlights: []string{"node-a"},
		NextSteps:       []string{"step-a"},
	})
	if err != nil {
		t.Fatalf("Create ws-a: %v", err)
	}
	if recA.WorkspaceID != "ws-a" {
		t.Fatalf("recA.WorkspaceID = %q, want ws-a", recA.WorkspaceID)
	}
	if len(recA.ChangedFiles) != 2 || recA.ChangedFiles[0] != "a.go" || recA.ChangedFiles[1] != "b.go" {
		t.Fatalf("unexpected cleaned ChangedFiles: %#v", recA.ChangedFiles)
	}

	recB, err := store.Create(CreateInput{
		WorkspaceID: "ws-b",
		Title:       "WS B Handoff",
		Summary:     "Isolated B",
	})
	if err != nil {
		t.Fatalf("Create ws-b: %v", err)
	}

	if _, ok := store.Get("ws-a", recB.ID); ok {
		t.Errorf("expected ws-a not to see ws-b record")
	}
	if _, ok := store.Get("ws-b", recA.ID); ok {
		t.Errorf("expected ws-b not to see ws-a record")
	}
	if err := store.Delete("ws-a", recB.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected deleting ws-b record from ws-a to return ErrNotFound, got %v", err)
	}

	// Mutating returned records from Create/Get/Latest/List must not affect stored state.
	recA.ChangedFiles[0] = "mutated-create"
	gotA, ok := store.Get("ws-a", recA.ID)
	if !ok {
		t.Fatalf("Get(ws-a, recA.ID) returned false")
	}
	gotA.OpenTasks[0] = "mutated-get"
	latestA, ok := store.Latest("ws-a")
	if !ok {
		t.Fatalf("Latest(ws-a) returned false")
	}
	latestA.KeyDecisions[0] = "mutated-latest"
	listA, err := store.List("ws-a")
	if err != nil {
		t.Fatalf("List(ws-a): %v", err)
	}
	listA[0].GraphHighlights[0] = "mutated-list"
	listA[0].NextSteps[0] = "mutated-step"

	verifyA, ok := store.Get("ws-a", recA.ID)
	if !ok {
		t.Fatalf("Get verifyA failed")
	}
	if verifyA.ChangedFiles[0] != "a.go" || verifyA.OpenTasks[0] != "task-a" ||
		verifyA.KeyDecisions[0] != "dec-a" || verifyA.GraphHighlights[0] != "node-a" ||
		verifyA.NextSteps[0] != "step-a" {
		t.Fatalf("store state was mutated through returned copy: %#v", verifyA)
	}

	// Deleting the only record leaves an empty JSON array on disk and Latest returns false.
	if err := store.Delete("ws-b", recB.ID); err != nil {
		t.Fatalf("Delete ws-b: %v", err)
	}
	if _, ok := store.Latest("ws-b"); ok {
		t.Errorf("expected Latest(ws-b) false after deleting last record")
	}
	rawB, err := os.ReadFile(filepath.Join(store.dir, "ws-b.json"))
	if err != nil {
		t.Fatalf("ReadFile ws-b.json: %v", err)
	}
	if strings.TrimSpace(string(rawB)) != "[]" {
		t.Errorf("expected empty JSON array for ws-b.json, got %q", string(rawB))
	}
}

func TestCreateDefaultsFallbackSummariesAndMarkdownEdgeCases(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	tests := []struct {
		name        string
		in          CreateInput
		wantTitle   string
		wantSummary string
		wantMD      []string
		wantNoMD    []string
	}{
		{
			name: "all empty defaults",
			in: CreateInput{
				WorkspaceID:       "ws-empty",
				Trigger:           "bogus",
				SyncToRepoHandoff: true, // empty RepoPath should be a no-op
				RepoPath:          "   ",
			},
			wantTitle:   "Session-Handoff (ws-empty)",
			wantSummary: "Kompakter Session-Kontext-Schnappschuss für einen sauberen Neustart.",
			wantMD: []string{
				"- **Workspace:** `ws-empty`",
				"- **Auslöser:** `manual`",
				"_Keine geänderten Dateien erfasst._",
				"_Keine besonderen Architektur-Entscheidungen vermerkt._",
				"_Keine Code-Graph-Hotspots vermerkt",
				"_Keine offenen Aufgaben erfasst._",
				"_Keine konkreten nächsten Schritte definiert._",
			},
			wantNoMD: []string{"- **Layer:**", "- **Branch:**", "### Letzte relevante Ereignisse"},
		},
		{
			name: "workspace name equals id with layer",
			in: CreateInput{
				WorkspaceID:   "ws-same",
				WorkspaceName: "ws-same",
				LayerID:       "api",
				RecentEvents:  []string{"ev-1", "ev-2", "ev-3", "ev-4", "ev-5", "ev-6", "ev-7", "ev-8", "ev-9", "ev-10"},
			},
			wantTitle:   "Session-Handoff (ws-same / api)",
			wantSummary: "ev-10",
			wantMD: []string{
				"- **Workspace:** `ws-same`",
				"- **Layer:** `api`",
				"### Letzte relevante Ereignisse",
				"- ev-8",
			},
			wantNoMD: []string{"- **Workspace:** ws-same (`ws-same`)", "- ev-9", "- ev-10"},
		},
		{
			name: "workspace name distinct without layer and combined fallback summary",
			in: CreateInput{
				WorkspaceID:   "ws-named",
				WorkspaceName: "Zenit Core",
				ChangedFiles:  []string{"a.go", "b.go"},
				OpenTasks:     []string{"t1"},
				NextSteps:     []string{"s1", "s2", "s3"},
			},
			wantTitle:   "Session-Handoff (Zenit Core)",
			wantSummary: "Kompakter Session-Stand erfasst (2 geänderte Datei(en), 1 offene Aufgabe(n), 3 geplante nächste Schritte).",
			wantMD: []string{
				"- **Workspace:** Zenit Core (`ws-named`)",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, err := store.Create(tc.in)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if rec.Title != tc.wantTitle {
				t.Errorf("Title = %q, want %q", rec.Title, tc.wantTitle)
			}
			if rec.Summary != tc.wantSummary {
				t.Errorf("Summary = %q, want %q", rec.Summary, tc.wantSummary)
			}
			for _, sub := range tc.wantMD {
				if !strings.Contains(rec.Markdown, sub) {
					t.Errorf("Markdown missing %q:\n%s", sub, rec.Markdown)
				}
			}
			for _, sub := range tc.wantNoMD {
				if strings.Contains(rec.Markdown, sub) {
					t.Errorf("Markdown unexpectedly contains %q:\n%s", sub, rec.Markdown)
				}
			}
		})
	}
}

func TestWriteRepoHandoffAndPersistenceErrors(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Protected repo paths must be rejected without persisting a handoff record.
	protectedRepo := filepath.Join(t.TempDir(), ".git")
	_, err = store.Create(CreateInput{
		WorkspaceID:       "ws-protected",
		RepoPath:          protectedRepo,
		SyncToRepoHandoff: true,
	})
	if !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath, got %v", err)
	}
	if list, _ := store.List("ws-protected"); len(list) != 0 {
		t.Fatalf("expected no record persisted when repo sync fails, got %d", len(list))
	}

	// .agent being a regular file causes MkdirAll error in writeRepoHandoff.
	fileAgentRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(fileAgentRepo, config.AgentDirName), []byte("file"), 0o644); err != nil {
		t.Fatalf("WriteFile .agent: %v", err)
	}
	_, err = store.Create(CreateInput{
		WorkspaceID:       "ws-agent-file",
		RepoPath:          fileAgentRepo,
		SyncToRepoHandoff: true,
	})
	if err == nil {
		t.Fatalf("expected error when .agent is a regular file")
	}

	// .agent/HANDOFF.md being a directory causes Rename error and cleans up temp file.
	dirTargetRepo := t.TempDir()
	agentDir := filepath.Join(dirTargetRepo, config.AgentDirName)
	handoffDir := filepath.Join(agentDir, "HANDOFF.md")
	if err := os.MkdirAll(handoffDir, 0o755); err != nil {
		t.Fatalf("MkdirAll HANDOFF.md: %v", err)
	}
	if err := writeRepoHandoff(dirTargetRepo, "# test"); err == nil {
		t.Fatalf("expected writeRepoHandoff to fail when HANDOFF.md is a directory")
	}
	entries, err := os.ReadDir(agentDir)
	if err != nil {
		t.Fatalf("ReadDir agentDir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file in agentDir: %s", entry.Name())
		}
	}

	// CreateTemp failure in writeRepoHandoff when agentDir is read-only (non-root only).
	if os.Geteuid() != 0 {
		roRepo := t.TempDir()
		roAgent := filepath.Join(roRepo, config.AgentDirName)
		if err := os.MkdirAll(roAgent, 0o555); err != nil {
			t.Fatalf("MkdirAll roAgent: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roAgent, 0o755) })
		if err := writeRepoHandoff(roRepo, "# ro"); err == nil {
			t.Fatalf("expected writeRepoHandoff to fail on read-only .agent dir")
		}
	}

	// saveWorkspaceLocked failure on Create (target json path is a directory) preserves in-memory state.
	targetAsDir := filepath.Join(store.dir, "ws-save-fail.json")
	if err := os.MkdirAll(targetAsDir, 0o700); err != nil {
		t.Fatalf("MkdirAll targetAsDir: %v", err)
	}
	if _, err := store.Create(CreateInput{WorkspaceID: "ws-save-fail", Title: "Will fail"}); err == nil {
		t.Fatalf("expected Create to fail when workspace json target is a directory")
	}
	if list, _ := store.List("ws-save-fail"); len(list) != 0 {
		t.Fatalf("expected in-memory store unchanged after Create save failure, got %d", len(list))
	}
	storeEntries, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatalf("ReadDir store.dir: %v", err)
	}
	for _, entry := range storeEntries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file in store.dir: %s", entry.Name())
		}
	}

	// saveWorkspaceLocked failure on Delete preserves record in memory.
	delRec, err := store.Create(CreateInput{WorkspaceID: "ws-del-fail", Title: "Keep me"})
	if err != nil {
		t.Fatalf("Create ws-del-fail: %v", err)
	}
	wsDelPath := filepath.Join(store.dir, "ws-del-fail.json")
	if err := os.Remove(wsDelPath); err != nil {
		t.Fatalf("Remove ws-del-fail.json: %v", err)
	}
	if err := os.MkdirAll(wsDelPath, 0o700); err != nil {
		t.Fatalf("MkdirAll ws-del-fail.json: %v", err)
	}
	if err := store.Delete("ws-del-fail", delRec.ID); err == nil {
		t.Fatalf("expected Delete to fail when workspace json target is a directory")
	}
	if _, ok := store.Get("ws-del-fail", delRec.ID); !ok {
		t.Fatalf("expected record to remain in memory after Delete save failure")
	}

	// saveWorkspaceLocked CreateTemp failure when store.dir is read-only (non-root only) and nil list normalization.
	roStoreDir := filepath.Join(t.TempDir(), "ro-handoffs")
	if err := os.MkdirAll(roStoreDir, 0o700); err != nil {
		t.Fatalf("MkdirAll roStoreDir: %v", err)
	}
	roStore := &Store{dir: roStoreDir, byWS: make(map[string][]HandoffRecord)}
	if err := roStore.saveWorkspaceLocked("ws-nil-list", nil); err != nil {
		t.Fatalf("saveWorkspaceLocked(nil): %v", err)
	}
	rawNil, err := os.ReadFile(filepath.Join(roStoreDir, "ws-nil-list.json"))
	if err != nil {
		t.Fatalf("ReadFile ws-nil-list.json: %v", err)
	}
	if strings.TrimSpace(string(rawNil)) != "[]" {
		t.Errorf("saveWorkspaceLocked(nil) wrote %q, want []", string(rawNil))
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(roStoreDir, 0o500); err != nil {
			t.Fatalf("Chmod roStoreDir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roStoreDir, 0o700) })
		if err := roStore.saveWorkspaceLocked("ws-fail", []HandoffRecord{}); err == nil {
			t.Fatalf("expected saveWorkspaceLocked to fail on read-only directory")
		}
	}
}

func TestBuildResumePromptEmptyAndTruncation(t *testing.T) {
	minimal := BuildResumePrompt(HandoffRecord{}, "")
	if !strings.Contains(minimal, "- `.agent/HANDOFF.md` (vollständiges Session-Handout)\n") {
		t.Errorf("expected prompt without ID line, got:\n%s", minimal)
	}
	for _, unexpected := range []string{
		"- Handoff:",
		"Workspace:",
		"Stand & Zusammenfassung:",
		"Geänderte Dateien:",
		"Wichtige Entscheidungen:",
		"Code-Graph Hotspots:",
		"Offene Aufgaben:",
		"Nächste Schritte:",
		"Zusätzlicher Auftrag:",
	} {
		if strings.Contains(minimal, unexpected) {
			t.Errorf("minimal prompt unexpectedly contained %q:\n%s", unexpected, minimal)
		}
	}

	makeItems := func(prefix string, n int) []string {
		out := make([]string, n)
		for i := 0; i < n; i++ {
			out[i] = fmt.Sprintf("%s-%02d", prefix, i+1)
		}
		return out
	}
	rec := HandoffRecord{
		ID:              "ho-trunc",
		WorkspaceID:     "ws-trunc",
		ChangedFiles:    makeItems("file", 18), // limit 15 -> +3
		KeyDecisions:    makeItems("dec", 10),  // limit 8  -> +2
		GraphHighlights: makeItems("graph", 9), // limit 8  -> +1
		OpenTasks:       makeItems("task", 12), // limit 10 -> +2
		NextSteps:       makeItems("step", 13), // limit 10 -> +3
	}
	prompt := BuildResumePrompt(rec, "  Nur Diff prüfen  ")
	for _, want := range []string{
		"- `file-15`",
		"- (+3 weitere in `.agent/HANDOFF.md`)",
		"- dec-08",
		"- (+2 weitere in `.agent/HANDOFF.md`)",
		"- graph-08",
		"- (+1 weitere in `.agent/HANDOFF.md`)",
		"- task-10",
		"10. step-10",
		"... (+3 weitere in `.agent/HANDOFF.md`)",
		"Nur Diff prüfen",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("truncated prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, omitted := range []string{"file-16", "dec-09", "graph-09", "task-11", "step-11"} {
		if strings.Contains(prompt, omitted) {
			t.Errorf("truncated prompt should omit %q:\n%s", omitted, prompt)
		}
	}
}

func TestHelpersPressureBoundariesAndClone(t *testing.T) {
	if got := formatTokenBudget(999); got != "999" {
		t.Errorf("formatTokenBudget(999) = %q, want 999", got)
	}
	if got := formatTokenBudget(1500); got != "1500" {
		t.Errorf("formatTokenBudget(1500) = %q, want 1500", got)
	}
	if got := formatTokenBudget(180000); got != "180k" {
		t.Errorf("formatTokenBudget(180000) = %q, want 180k", got)
	}

	if got := estimateTokens(""); got != 0 {
		t.Errorf("estimateTokens(\"\") = %d, want 0", got)
	}
	if got := estimateTokens("a"); got != 1 {
		t.Errorf("estimateTokens(\"a\") = %d, want 1", got)
	}
	if got := estimateTokens("abcde"); got != 2 {
		t.Errorf("estimateTokens(\"abcde\") = %d, want 2", got)
	}

	// Non-UTC timestamp is converted to UTC and copied so caller mutation does not affect result.
	loc := time.FixedZone("CET", 3600)
	orig := time.Date(2026, 12, 10, 12, 0, 0, 0, loc)
	p := EvaluatePressure("  ws-tz  ", "  gpt-4.5-preview  ", 104000, 4, &orig) // 65.0% of 160k
	orig = orig.Add(24 * time.Hour)
	if p.WorkspaceID != "ws-tz" || p.Model != "gpt-4.5-preview" {
		t.Errorf("unexpected trimmed fields: %+v", p)
	}
	if p.Level != LevelWarning || p.RecommendHandoff || p.PercentUsed != 65.0 {
		t.Errorf("unexpected 65%% pressure result: %+v", p)
	}
	if p.LastHandoffAt == nil || p.LastHandoffAt.Location() != time.UTC || !p.LastHandoffAt.Equal(time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("expected copied UTC timestamp 11:00Z, got %v", p.LastHandoffAt)
	}

	pCrit := EvaluatePressure("ws-crit", "gpt-4o", 80000, 2, nil) // exactly 80.0% of 100k
	if pCrit.Level != LevelCritical || !pCrit.RecommendHandoff || pCrit.PercentUsed != 80.0 {
		t.Errorf("unexpected 80%% pressure result: %+v", pCrit)
	}

	// cloneRecord on zero-value record returns non-nil empty slices.
	cp := cloneRecord(HandoffRecord{})
	if cp.ChangedFiles == nil || cp.OpenTasks == nil || cp.KeyDecisions == nil ||
		cp.GraphHighlights == nil || cp.NextSteps == nil {
		t.Errorf("cloneRecord returned nil slice(s): %#v", cp)
	}
}

func TestConcurrentMultiWorkspaceWritesAndRepoSync(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	const (
		numWS = 4
		perWS = 20
	)
	var wg sync.WaitGroup
	errCh := make(chan error, numWS*perWS*2)

	for w := 0; w < numWS; w++ {
		wsID := fmt.Sprintf("ws-conc-%d", w)
		for i := 0; i < perWS; i++ {
			wg.Add(1)
			go func(ws string, idx int) {
				defer wg.Done()
				rec, err := store.Create(CreateInput{
					WorkspaceID:       ws,
					RepoPath:          repoDir,
					Title:             fmt.Sprintf("%s #%d", ws, idx),
					Summary:           fmt.Sprintf("concurrent write %d", idx),
					ChangedFiles:      []string{fmt.Sprintf("pkg/%s/file_%d.go", ws, idx)},
					PreviousTokens:    100000,
					SyncToRepoHandoff: idx%5 == 0,
				})
				if err != nil {
					errCh <- err
					return
				}
				if _, ok := store.Get(ws, rec.ID); !ok {
					errCh <- fmt.Errorf("missing just-created record %s in %s", rec.ID, ws)
				}
				if _, err := store.List(ws); err != nil {
					errCh <- err
				}
				if idx == 3 {
					if err := store.Delete(ws, rec.ID); err != nil {
						errCh <- err
					}
				}
			}(wsID, i)
		}
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent multi-workspace error: %v", err)
	}

	// Reload from disk and verify exact counts and strict workspace scoping.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore reload: %v", err)
	}
	for w := 0; w < numWS; w++ {
		wsID := fmt.Sprintf("ws-conc-%d", w)
		list, err := reloaded.List(wsID)
		if err != nil {
			t.Fatalf("reloaded.List(%s): %v", wsID, err)
		}
		if len(list) != perWS-1 {
			t.Fatalf("workspace %s count = %d, want %d", wsID, len(list), perWS-1)
		}
		for _, rec := range list {
			if rec.WorkspaceID != wsID {
				t.Errorf("workspace leak: record %s has workspace %q, want %q", rec.ID, rec.WorkspaceID, wsID)
			}
		}
		raw, err := os.ReadFile(filepath.Join(dataDir, "handoffs", wsID+".json"))
		if err != nil {
			t.Fatalf("ReadFile %s.json: %v", wsID, err)
		}
		var parsed []HandoffRecord
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("Unmarshal %s.json failed: %v", wsID, err)
		}
		if len(parsed) != perWS-1 {
			t.Fatalf("disk %s.json len = %d, want %d", wsID, len(parsed), perWS-1)
		}
	}

	// Verify synced .agent/HANDOFF.md is non-empty and no .tmp files remain.
	agentDir := filepath.Join(repoDir, config.AgentDirName)
	content, err := os.ReadFile(filepath.Join(agentDir, "HANDOFF.md"))
	if err != nil {
		t.Fatalf("ReadFile HANDOFF.md: %v", err)
	}
	if !strings.HasPrefix(string(content), "# Session-Handoff: ") {
		t.Errorf("unexpected HANDOFF.md header: %q", string(content[:min(40, len(content))]))
	}
	entries, err := os.ReadDir(agentDir)
	if err != nil {
		t.Fatalf("ReadDir agentDir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file in .agent: %s", entry.Name())
		}
	}
}
