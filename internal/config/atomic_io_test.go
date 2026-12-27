package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func assertFileMode0644(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != 0o644 {
			t.Fatalf("file %s mode = %04o, want 0644", path, got)
		}
	}
	return info
}

func assertNoTempFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".tmp") {
			t.Errorf("leftover atomic temp file found: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

func assertAtomicOverwrite(t *testing.T, path string, rewrite func() error, wantContent string) {
	t.Helper()
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat before %s: %v", path, err)
	}
	if err := rewrite(); err != nil {
		t.Fatalf("rewrite %s: %v", path, err)
	}
	after := assertFileMode0644(t, path)
	if runtime.GOOS != "windows" && os.SameFile(before, after) {
		t.Fatalf("expected atomic rename to replace file %s (inode unchanged)", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != wantContent {
		t.Fatalf("content of %s = %q, want %q", path, string(got), wantContent)
	}
}

func TestHarnessAtomicWritesPermissionsAndNoTempFiles(t *testing.T) {
	wsDir := t.TempDir()

	res, err := SetupHarness(wsDir)
	if err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	expectedFiles := []string{
		"AGENTS.md",
		"CONTRACTS.md",
		"HANDOFF.md",
		AgentDirName + "/rules/00-single-point-of-contact.md",
		AgentDirName + "/agents/master.md",
		AgentDirName + "/agents/builder.md",
		AgentDirName + "/agents/verifier.md",
		".gitignore",
		AgentIgnoreFileName,
	}
	for _, rel := range expectedFiles {
		assertFileMode0644(t, filepath.Join(wsDir, filepath.FromSlash(rel)))
	}
	if len(res.Created) == 0 {
		t.Fatalf("expected created entries from SetupHarness, got %+v", res)
	}

	// Update .gitignore atomically via ensureIgnoreEntries (no trailing newline in input).
	gitignorePath := filepath.Join(wsDir, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("custom-entry"), 0o600); err != nil {
		t.Fatalf("seed .gitignore: %v", err)
	}
	beforeGI, err := os.Stat(gitignorePath)
	if err != nil {
		t.Fatalf("stat .gitignore: %v", err)
	}
	status, err := ensureIgnoreEntries(gitignorePath, []string{"state/", "logs/"})
	if err != nil {
		t.Fatalf("ensureIgnoreEntries: %v", err)
	}
	if status != "updated" {
		t.Fatalf("ensureIgnoreEntries status = %q, want updated", status)
	}
	afterGI := assertFileMode0644(t, gitignorePath)
	if runtime.GOOS != "windows" && os.SameFile(beforeGI, afterGI) {
		t.Fatalf("expected atomic rename to replace .gitignore")
	}
	giBytes, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if got := string(giBytes); got != "custom-entry\n\nstate/\nlogs/\n" {
		t.Fatalf("unexpected .gitignore content: %q", got)
	}

	// WriteDoc on root target.
	rootHandoff := filepath.Join(wsDir, "HANDOFF.md")
	assertAtomicOverwrite(t, rootHandoff, func() error {
		return WriteDoc(wsDir, "HANDOFF.md", "# Updated Root\n")
	}, "# Updated Root\n")

	// WriteDoc when .agent/HANDOFF.md and root HANDOFF.md both exist.
	agentHandoff := filepath.Join(wsDir, AgentDirName, "HANDOFF.md")
	if err := os.WriteFile(agentHandoff, []byte("# Old Agent\n"), 0o600); err != nil {
		t.Fatalf("seed .agent/HANDOFF.md: %v", err)
	}
	if err := os.Chmod(rootHandoff, 0o600); err != nil {
		t.Fatalf("chmod root HANDOFF.md: %v", err)
	}
	beforeAgent, err := os.Stat(agentHandoff)
	if err != nil {
		t.Fatalf("stat agent HANDOFF.md: %v", err)
	}
	beforeRoot, err := os.Stat(rootHandoff)
	if err != nil {
		t.Fatalf("stat root HANDOFF.md: %v", err)
	}
	if err := WriteDoc(wsDir, "HANDOFF.md", "# Updated Both\n"); err != nil {
		t.Fatalf("WriteDoc both: %v", err)
	}
	afterAgent := assertFileMode0644(t, agentHandoff)
	afterRoot := assertFileMode0644(t, rootHandoff)
	if runtime.GOOS != "windows" {
		if os.SameFile(beforeAgent, afterAgent) {
			t.Fatalf("expected atomic rename to replace .agent/HANDOFF.md")
		}
		if os.SameFile(beforeRoot, afterRoot) {
			t.Fatalf("expected atomic rename to replace root HANDOFF.md")
		}
	}
	for _, p := range []string{agentHandoff, rootHandoff} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if string(raw) != "# Updated Both\n" {
			t.Fatalf("content of %s = %q, want %q", p, string(raw), "# Updated Both\n")
		}
	}

	// SaveSubagent create and atomic overwrite.
	if err := SaveSubagent(wsDir, "reviewer", "# Reviewer v1\n"); err != nil {
		t.Fatalf("SaveSubagent create: %v", err)
	}
	subPath := filepath.Join(wsDir, AgentDirName, "agents", "reviewer.md")
	assertFileMode0644(t, subPath)
	assertAtomicOverwrite(t, subPath, func() error {
		return SaveSubagent(wsDir, "reviewer.md", "# Reviewer v2\n")
	}, "# Reviewer v2\n")

	assertNoTempFiles(t, wsDir)
}

func TestRulesAtomicWritesPermissionsAndNoTempFiles(t *testing.T) {
	wsDir := t.TempDir()

	// SyncPolicyRuleFile is a no-op before .agent/rules exists.
	if err := SyncPolicyRuleFile(wsDir, DefaultPolicy()); err != nil {
		t.Fatalf("SyncPolicyRuleFile without rules dir: %v", err)
	}
	if pathExists(filepath.Join(wsDir, AgentDirName, "rules", "10-zenit-ops-policies.md")) {
		t.Fatalf("expected SyncPolicyRuleFile to skip when .agent/rules does not exist")
	}

	// SaveRuleFile creates dir + file with 0644 and replaces inode on update.
	if err := SaveRuleFile(wsDir, "20-style", "# Style v1\n"); err != nil {
		t.Fatalf("SaveRuleFile create: %v", err)
	}
	rulePath := filepath.Join(wsDir, AgentDirName, "rules", "20-style.md")
	assertFileMode0644(t, rulePath)
	assertAtomicOverwrite(t, rulePath, func() error {
		return SaveRuleFile(wsDir, "20-style.md", "# Style v2\n")
	}, "# Style v2\n")

	// SyncPolicyRuleFile creates and updates 10-zenit-ops-policies.md atomically.
	pol := DefaultPolicy()
	if err := SyncPolicyRuleFile(wsDir, pol); err != nil {
		t.Fatalf("SyncPolicyRuleFile create: %v", err)
	}
	syncPath := filepath.Join(wsDir, AgentDirName, "rules", "10-zenit-ops-policies.md")
	assertFileMode0644(t, syncPath)

	if err := os.Chmod(syncPath, 0o600); err != nil {
		t.Fatalf("chmod %s: %v", syncPath, err)
	}
	beforeSync, err := os.Stat(syncPath)
	if err != nil {
		t.Fatalf("stat before sync: %v", err)
	}
	pol.ResponseLanguage = "en"
	if err := SyncPolicyRuleFile(wsDir, pol); err != nil {
		t.Fatalf("SyncPolicyRuleFile update: %v", err)
	}
	afterSync := assertFileMode0644(t, syncPath)
	if runtime.GOOS != "windows" && os.SameFile(beforeSync, afterSync) {
		t.Fatalf("expected atomic rename to replace %s", syncPath)
	}
	syncRaw, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatalf("read %s: %v", syncPath, err)
	}
	if !strings.Contains(string(syncRaw), "Englisch") {
		t.Fatalf("expected updated policy text in %s, got:\n%s", syncPath, string(syncRaw))
	}

	assertNoTempFiles(t, wsDir)
}

func TestAgentMigrateAtomicWritesPermissionsAndNoTempFiles(t *testing.T) {
	wsDir := t.TempDir()

	// Seed legacy .agents/ file, comment-only .agentsignore, CLAUDE.md, and .claude/ files.
	legacyRule := filepath.Join(wsDir, LegacyAgentsDirName, "rules", "01-legacy.md")
	if err := os.MkdirAll(filepath.Dir(legacyRule), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyRule, []byte("See .agents/rules/02.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyIgnore := filepath.Join(wsDir, LegacyAgentsIgnoreFileName)
	if err := os.WriteFile(legacyIgnore, []byte("# only comments\n.claude/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("Keep tests green.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeAgent := filepath.Join(wsDir, ".claude", "agents", "auditor.md")
	if err := os.MkdirAll(filepath.Dir(claudeAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeAgent, []byte("# Auditor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeRule := filepath.Join(wsDir, ".claude", "rules", "sec.md")
	if err := os.MkdirAll(filepath.Dir(claudeRule), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeRule, []byte("# Security\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeSettings := filepath.Join(wsDir, ".claude", "settings.json")
	if err := os.WriteFile(claudeSettings, []byte(`{"mcpServers":{"demo":{"command":"echo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := DefaultAgentMigrationOptions()
	opts.IncludeClaude = true
	res, err := MigrateAgentDir(wsDir, opts)
	if err != nil {
		t.Fatalf("MigrateAgentDir: %v", err)
	}
	if !res.Changed {
		t.Fatalf("expected migration changes, got %+v", res)
	}

	migratedFiles := []string{
		AgentDirName + "/rules/01-legacy.md",
		AgentIgnoreFileName,
		AgentDirName + "/rules/05-imported-instructions.md",
		AgentDirName + "/agents/auditor.md",
		AgentDirName + "/rules/imported-sec.md",
		AgentDirName + "/mcp.json",
	}
	for _, rel := range migratedFiles {
		assertFileMode0644(t, filepath.Join(wsDir, filepath.FromSlash(rel)))
	}

	gotLegacy, err := os.ReadFile(filepath.Join(wsDir, AgentDirName, "rules", "01-legacy.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotLegacy) != "See .agent/rules/02.md\n" {
		t.Fatalf("unexpected rewritten legacy rule: %q", string(gotLegacy))
	}

	gotIgnore, err := os.ReadFile(filepath.Join(wsDir, AgentIgnoreFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotIgnore) != "# Zenit Ops agent exclusions\nnode_modules/\ndist/\nbuild/\nstate/\nlogs/\n" {
		t.Fatalf("unexpected default .agentignore content: %q", string(gotIgnore))
	}

	assertNoTempFiles(t, wsDir)
}

func TestConfigAtomicIOProtectedPathGuards(t *testing.T) {
	baseDir := t.TempDir()

	for _, seg := range []string{".git", ".ssh", ".zenit-ops"} {
		protectedDir := filepath.Join(baseDir, seg)
		if err := os.MkdirAll(protectedDir, 0o755); err != nil {
			t.Fatal(err)
		}

		if _, err := SetupHarness(protectedDir); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SetupHarness(%s) err = %v, want ErrProtectedPath", seg, err)
		}
		if err := WriteDoc(protectedDir, "AGENTS.md", "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("WriteDoc(%s) err = %v, want ErrProtectedPath", seg, err)
		}
		if err := SaveSubagent(protectedDir, "agent.md", "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SaveSubagent(%s) err = %v, want ErrProtectedPath", seg, err)
		}
		if err := SyncPolicyRuleFile(protectedDir, DefaultPolicy()); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SyncPolicyRuleFile(%s) err = %v, want ErrProtectedPath", seg, err)
		}
		if err := SaveRuleFile(protectedDir, "rule.md", "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SaveRuleFile(%s) err = %v, want ErrProtectedPath", seg, err)
		}
		if _, err := MigrateAgentDir(protectedDir, DefaultAgentMigrationOptions()); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("MigrateAgentDir(%s) err = %v, want ErrProtectedPath", seg, err)
		}

		entries, err := os.ReadDir(protectedDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected protected dir %s to remain empty, got %d entries", seg, len(entries))
		}
	}

	wsDir := t.TempDir()
	for _, badDoc := range []string{".env", ".access_token", "config.json", "README.md", "../AGENTS.md"} {
		if err := WriteDoc(wsDir, badDoc, "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("WriteDoc(%q) err = %v, want ErrProtectedPath", badDoc, err)
		}
	}
	for _, badName := range []string{".env", ".env.local", ".env.production.md"} {
		if err := SaveSubagent(wsDir, badName, "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SaveSubagent(%q) err = %v, want ErrProtectedPath", badName, err)
		}
		if err := SaveRuleFile(wsDir, badName, "blocked"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SaveRuleFile(%q) err = %v, want ErrProtectedPath", badName, err)
		}
	}
	if pathExists(filepath.Join(wsDir, AgentDirName)) {
		t.Fatalf("expected no %s directory created for blocked writes", AgentDirName)
	}
	assertNoTempFiles(t, baseDir)
	assertNoTempFiles(t, wsDir)
}
