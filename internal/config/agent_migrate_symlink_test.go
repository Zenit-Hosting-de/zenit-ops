package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func dirIsEmpty(t *testing.T, dir string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries) == 0
}

func TestMigrateAgentDir_RefusesSymlinkedAgentDir(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".agents", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".agents", "rules", "a.md"), []byte("# a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(ws, ".agent"))

	_, _ = MigrateAgentDir(ws, DefaultAgentMigrationOptions())
	if !dirIsEmpty(t, outside) {
		t.Fatalf("migration wrote through the .agent symlink into %s", outside)
	}
}

func TestMigrateAgentDir_RefusesSymlinkedLegacyDir(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(ws, ".agents"))

	_, _ = MigrateAgentDir(ws, DefaultAgentMigrationOptions())
	if _, err := os.Stat(filepath.Join(ws, ".agent", "secret.md")); err == nil {
		t.Fatal("content of symlinked .agents/ directory was copied")
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.md")); err != nil {
		t.Fatal("file behind symlinked .agents/ was removed")
	}
}

func TestMigrateAgentDir_SkipsSymlinkedLegacyEntries(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".agents", "ok.md"), []byte("# ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(ws, ".agents", "leak.md"))

	if _, err := MigrateAgentDir(ws, DefaultAgentMigrationOptions()); err != nil {
		t.Fatalf("MigrateAgentDir: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(ws, ".agent", "leak.md")); err == nil {
		t.Fatalf("symlinked legacy entry was copied: %q", raw)
	}
	if raw, err := os.ReadFile(filepath.Join(ws, ".agent", "ok.md")); err != nil || !strings.Contains(string(raw), "# ok") {
		t.Fatalf("regular legacy file not migrated: %v %q", err, raw)
	}
}

func TestMigrateAgentDir_SkipsSymlinkedDestination(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, ".agents", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".agents", "rules", "a.md"), []byte("# a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(ws, ".agent", "rules"))

	_, _ = MigrateAgentDir(ws, DefaultAgentMigrationOptions())
	if !dirIsEmpty(t, outside) {
		t.Fatalf("migration wrote through symlinked .agent/rules into %s", outside)
	}
}

func TestImportClaude_ConfinesSymlinks(t *testing.T) {
	ws, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "agents", "x.md"), []byte("TOPSECRET-AGENT"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(ws, "CLAUDE.md"))
	symlinkOrSkip(t, outside, filepath.Join(ws, ".claude"))

	_, _ = MigrateAgentDir(ws, DefaultAgentMigrationOptions())
	_ = filepath.WalkDir(filepath.Join(ws, ".agent"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "TOPSECRET") {
				t.Fatalf("secret leaked into %s", p)
			}
		}
		return nil
	})
}

func TestImportClaude_InRepoSymlinkStillImported(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("Use tabs."), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, "AGENTS.md", filepath.Join(ws, "CLAUDE.md"))

	if _, err := MigrateAgentDir(ws, DefaultAgentMigrationOptions()); err != nil {
		t.Fatalf("MigrateAgentDir: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(ws, ".agent", "rules", "05-imported-instructions.md"))
	if err != nil || !strings.Contains(string(raw), "Use tabs.") {
		t.Fatalf("in-repo CLAUDE.md symlink not imported: %v %q", err, raw)
	}
}
