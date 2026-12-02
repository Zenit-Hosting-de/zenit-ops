package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMemoryFilePath(t *testing.T) {
	if got := MemoryFilePath(""); got != "" {
		t.Fatalf("expected empty path for empty workspace, got %q", got)
	}
	want := filepath.Join("/tmp/demo-repo", AgentDirName, "memory.md")
	if got := MemoryFilePath("/tmp/demo-repo"); got != want {
		t.Fatalf("MemoryFilePath mismatch: got %q, want %q", got, want)
	}
}

func TestReadMemory_MissingFile(t *testing.T) {
	wsDir := t.TempDir()
	mem := ReadMemory("ws-1", wsDir)
	if mem.Exists {
		t.Fatalf("expected Exists=false for missing memory file")
	}
	if mem.WorkspaceID != "ws-1" {
		t.Fatalf("expected WorkspaceID=ws-1, got %q", mem.WorkspaceID)
	}
	if mem.Path != MemoryFilePath(wsDir) {
		t.Fatalf("unexpected Path: got %q, want %q", mem.Path, MemoryFilePath(wsDir))
	}
	if mem.Content != "" {
		t.Fatalf("expected empty content, got %q", mem.Content)
	}
}

func TestWriteAndReadMemory_AtomicAndPermissions(t *testing.T) {
	wsDir := t.TempDir()

	// Seed a .claude/ file alongside workspace to prove it is never altered or deleted
	claudeDir := filepath.Join(wsDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeFile := filepath.Join(wsDir, "CLAUDE.md")
	const claudeContent = "# Existing Claude Rules\nDo not modify.\n"
	if err := os.WriteFile(claudeFile, []byte(claudeContent), 0o644); err != nil {
		t.Fatal(err)
	}

	const initial = "# Projekt-Gedächtnis\n\n- Go 1.24 Backend\n"
	written, err := WriteMemory("ws-42", wsDir, initial)
	if err != nil {
		t.Fatalf("WriteMemory failed: %v", err)
	}
	if !written.Exists || written.Content != initial || written.WorkspaceID != "ws-42" {
		t.Fatalf("unexpected written memory: %+v", written)
	}

	// Verify file permissions are 0644 and no leftover .tmp files exist
	info, err := os.Stat(written.Path)
	if err != nil {
		t.Fatalf("stat memory file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("expected mode 0644, got %04o", perm)
	}

	entries, err := os.ReadDir(filepath.Dir(written.Path))
	if err != nil {
		t.Fatalf("readdir .agent: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file in .agent: %s", e.Name())
		}
	}

	// Overwrite atomically and read back
	const updated = "# Projekt-Gedächtnis\n\n- Angular 22 + zenit-ui\n"
	if _, err := WriteMemory("ws-42", wsDir, updated); err != nil {
		t.Fatalf("second WriteMemory failed: %v", err)
	}
	readBack := ReadMemory("ws-42", wsDir)
	if !readBack.Exists || readBack.Content != updated {
		t.Fatalf("ReadMemory mismatch: %+v", readBack)
	}

	// Verify CLAUDE.md is completely untouched
	gotClaude, err := os.ReadFile(claudeFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotClaude) != claudeContent {
		t.Fatalf("CLAUDE.md was altered!")
	}
}

func TestMemory_AutoMigratesFromLegacyAgentsDir(t *testing.T) {
	wsDir := t.TempDir()
	legacyDir := filepath.Join(wsDir, ".agents")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const legacyMem = "# Projekt-Gedächtnis\n\n- Migriert aus .agents/memory.md\n"
	if err := os.WriteFile(filepath.Join(legacyDir, "memory.md"), []byte(legacyMem), 0o644); err != nil {
		t.Fatal(err)
	}

	mem := ReadMemory("ws-mig", wsDir)
	if !mem.Exists {
		t.Fatal("expected ReadMemory to auto-migrate .agents/memory.md -> .agent/memory.md")
	}
	if !strings.Contains(mem.Content, ".agent/memory.md") {
		t.Fatalf("expected legacy ref rewritten in migrated memory, got:\n%s", mem.Content)
	}
	if !pathExists(filepath.Join(wsDir, ".agent", "memory.md")) {
		t.Fatal("expected .agent/memory.md to exist after auto-migration")
	}
	if pathExists(legacyDir) {
		t.Fatal("expected empty .agents/ directory to be cleaned up")
	}
}

func TestAppendMemoryEntry_InitAndAppend(t *testing.T) {
	wsDir := t.TempDir()
	today := time.Now().Format("2006-01-02")

	// Reject empty entry
	if _, err := AppendMemoryEntry("ws-1", wsDir, "Architektur", "   \n "); err == nil {
		t.Fatalf("expected error for empty memory entry")
	}

	// First append creates file with template header
	mem1, err := AppendMemoryEntry("ws-1", wsDir, "Architektur", "Nutze strikt zenit-ui Tokens ohne Hex-Literale.")
	if err != nil {
		t.Fatalf("first AppendMemoryEntry failed: %v", err)
	}
	if !mem1.Exists {
		t.Fatalf("expected Exists=true")
	}
	if !strings.Contains(mem1.Content, "# Projekt-Gedächtnis") {
		t.Fatalf("expected template header in initialized memory, got:\n%s", mem1.Content)
	}
	wantLine1 := fmt.Sprintf("- [%s] **[Architektur]** Nutze strikt zenit-ui Tokens ohne Hex-Literale.\n", today)
	if !strings.Contains(mem1.Content, wantLine1) {
		t.Fatalf("expected line %q in content:\n%s", wantLine1, mem1.Content)
	}

	// Second append with empty category defaults to Notiz and preserves existing lines
	mem2, err := AppendMemoryEntry("ws-1", wsDir, "", "Go Tests immer mit -race ausführen.")
	if err != nil {
		t.Fatalf("second AppendMemoryEntry failed: %v", err)
	}
	wantLine2 := fmt.Sprintf("- [%s] **[Notiz]** Go Tests immer mit -race ausführen.\n", today)
	if !strings.Contains(mem2.Content, wantLine1) || !strings.Contains(mem2.Content, wantLine2) {
		t.Fatalf("expected both lines in content:\n%s", mem2.Content)
	}
}

func TestMemory_ProtectedPaths(t *testing.T) {
	protectedPaths := []string{
		filepath.Join(t.TempDir(), ".git"),
		filepath.Join(t.TempDir(), ".git", "sub"),
		filepath.Join(t.TempDir(), ".env"),
		filepath.Join(t.TempDir(), ".access_token"),
	}
	for _, p := range protectedPaths {
		if _, err := WriteMemory("ws-p", p, "nope"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("WriteMemory(%q): expected ErrProtectedPath, got %v", p, err)
		}
		if _, err := AppendMemoryEntry("ws-p", p, "Test", "nope"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("AppendMemoryEntry(%q): expected ErrProtectedPath, got %v", p, err)
		}
		if mem := ReadMemory("ws-p", p); mem.Exists || mem.Content != "" {
			t.Fatalf("ReadMemory(%q): expected empty non-existing result, got %+v", p, mem)
		}
	}
}

func TestRenderMemoryPromptBlock(t *testing.T) {
	wsDir := t.TempDir()

	// Missing file -> empty string
	if got := RenderMemoryPromptBlock(wsDir); got != "" {
		t.Fatalf("expected empty prompt block when missing, got %q", got)
	}

	// Whitespace-only file -> empty string
	if _, err := WriteMemory("ws-1", wsDir, "   \n\t\n  "); err != nil {
		t.Fatal(err)
	}
	if got := RenderMemoryPromptBlock(wsDir); got != "" {
		t.Fatalf("expected empty prompt block for whitespace-only file, got %q", got)
	}

	// Normal short memory -> includes heading and full content
	const shortContent = "- Immer atomare Datei-Writes verwenden.\n- Keine Passwörter im Klartext."
	if _, err := WriteMemory("ws-1", wsDir, shortContent); err != nil {
		t.Fatal(err)
	}
	gotShort := RenderMemoryPromptBlock(wsDir)
	if !strings.HasPrefix(gotShort, "## Projekt-Gedächtnis (.agent/memory.md)\n") {
		t.Fatalf("expected memory heading prefix, got %q", gotShort)
	}
	if !strings.Contains(gotShort, shortContent) {
		t.Fatalf("expected full short content in rendered block, got %q", gotShort)
	}

	// Oversized multibyte UTF-8 memory -> capped at 2500 runes and valid UTF-8
	big := strings.Repeat("- Architektur-Notiz mit Umlauten äöüß und Gedankenstrich — wichtig!\n", 80)
	if _, err := WriteMemory("ws-1", wsDir, big); err != nil {
		t.Fatal(err)
	}
	gotBig := RenderMemoryPromptBlock(wsDir)
	if !utf8.ValidString(gotBig) {
		t.Fatalf("rendered memory prompt block is not valid UTF-8")
	}
	if runeCount := utf8.RuneCountInString(gotBig); runeCount > maxMemoryPromptChars {
		t.Fatalf("expected <= %d runes, got %d", maxMemoryPromptChars, runeCount)
	}
	if !strings.Contains(gotBig, "... (gekürzt)") {
		t.Fatalf("expected truncation marker in oversized memory block")
	}
}

func TestAppendMemoryEntry_Concurrent(t *testing.T) {
	wsDir := t.TempDir()
	const workers = 16

	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := AppendMemoryEntry("ws-race", wsDir, "Concurrency", fmt.Sprintf("Eintrag #%02d", idx))
			if err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent AppendMemoryEntry error: %v", err)
	}

	mem := ReadMemory("ws-race", wsDir)
	if !mem.Exists {
		t.Fatalf("expected memory file to exist after concurrent appends")
	}
	for i := 0; i < workers; i++ {
		needle := fmt.Sprintf("Eintrag #%02d", i)
		if !strings.Contains(mem.Content, needle) {
			t.Fatalf("missing concurrent entry %q in memory content", needle)
		}
	}
}
