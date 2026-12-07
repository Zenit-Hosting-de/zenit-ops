package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupHarnessCreatesAgentDirAndPreservesClaudeFiles(t *testing.T) {
	wsDir := t.TempDir()

	// Create existing Claude files that MUST NEVER be modified or deleted
	claudeDir := filepath.Join(wsDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeSettings := filepath.Join(claudeDir, "settings.json")
	origSettings := `{"protected": true}`
	if err := os.WriteFile(claudeSettings, []byte(origSettings), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeMD := filepath.Join(wsDir, "CLAUDE.md")
	origClaudeMD := "# Existing Claude Instructions - DO NOT TOUCH"
	if err := os.WriteFile(claudeMD, []byte(origClaudeMD), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := SetupHarness(wsDir)
	if err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	if res.AgentDir != AgentDirName {
		t.Fatalf("expected AgentDir=%q, got %q", AgentDirName, res.AgentDir)
	}

	// Verify Claude files are byte-for-byte identical
	gotSettings, err := os.ReadFile(claudeSettings)
	if err != nil || string(gotSettings) != origSettings {
		t.Fatalf(".claude/settings.json was modified or deleted: %q %v", string(gotSettings), err)
	}
	gotClaudeMD, err := os.ReadFile(claudeMD)
	if err != nil || string(gotClaudeMD) != origClaudeMD {
		t.Fatalf("CLAUDE.md was modified or deleted: %q %v", string(gotClaudeMD), err)
	}

	// Verify vendor-neutral .agent/ harness files created
	expectedFiles := []string{
		"AGENTS.md",
		"CONTRACTS.md",
		"HANDOFF.md",
		".gitignore",
		".agentignore",
		filepath.Join(".agent", "rules", "00-single-point-of-contact.md"),
		filepath.Join(".agent", "rules", "05-imported-instructions.md"),
		filepath.Join(".agent", "agents", "master.md"),
		filepath.Join(".agent", "agents", "builder.md"),
		filepath.Join(".agent", "agents", "verifier.md"),
	}
	for _, f := range expectedFiles {
		if _, err := os.Stat(filepath.Join(wsDir, f)); err != nil {
			t.Fatalf("expected %s to exist: %v", f, err)
		}
	}

	// Code-graph cache must not be committed by `git add -A`; an existing .gitignore gets it appended once.
	gi := filepath.Join(wsDir, ".gitignore")
	if raw, _ := os.ReadFile(gi); !strings.Contains(string(raw), "\n.zenit-graph/\n") {
		t.Fatalf(".gitignore must ignore .zenit-graph/, got:\n%s", raw)
	}
	if err := os.WriteFile(gi, []byte("node_modules/\nstate/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := SetupHarness(wsDir); err != nil {
			t.Fatal(err)
		}
	}
	if raw, _ := os.ReadFile(gi); strings.Count(string(raw), ".zenit-graph/") != 1 || !strings.HasPrefix(string(raw), "node_modules/\nstate/\n") {
		t.Fatalf("expected .zenit-graph/ appended exactly once, got:\n%s", raw)
	}

	// Verify .agentignore excludes security-sensitive defaults
	rawIgn, err := os.ReadFile(filepath.Join(wsDir, ".agentignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawIgn), ".env") || !strings.Contains(string(rawIgn), ".access_token") {
		t.Fatalf(".agentignore must exclude .env and .access_token, got:\n%s", string(rawIgn))
	}

	// Verify templates use .agent/ and generic security hygiene (no Claude-Schutz)
	agentsMD, err := ReadDoc(wsDir, "AGENTS.md")
	if err != nil {
		t.Fatalf("ReadDoc AGENTS.md: %v", err)
	}
	if !strings.Contains(agentsMD, ".agent/agents/master.md") || strings.Contains(agentsMD, "Claude-Schutz") {
		t.Fatalf("unexpected AGENTS.md content:\n%s", agentsMD)
	}

	// Verify WriteDoc rejects non-allowlisted & protected files
	for _, bad := range []string{"CLAUDE.md", ".env", ".access_token", ".git/config"} {
		if err := WriteDoc(wsDir, bad, "evil"); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("expected WriteDoc(%q) to return ErrProtectedPath, got %v", bad, err)
		}
	}
}

func TestIsProtectedPath(t *testing.T) {
	mustProtect := []string{
		".env",
		".env.local",
		".env.production",
		"config/.env",
		".access_token",
		"/tmp/repo/.access_token",
		".git",
		".git/config",
		"/tmp/repo/.git",
		"/tmp/repo/.git/HEAD",
		"id_rsa",
		"id_ed25519",
		"certs/server.pem",
		"secrets/private.key",
		".zenit-ops",
		"/home/user/.zenit-ops",
		"/home/user/.zenit-ops/forges.json",
		".ssh",
		"/home/user/.ssh",
		"/home/user/.ssh/authorized_keys",
		"forges.json",
		"config.json",
		"hosts.json",
		"ssh_keys.json",
		"ssh_groups.json",
		"ssh_key_passphrases.enc",
		"keys/.vault.key",
		"/tmp/data/forges.json",
		"/home/user/.aws/credentials",
		".kube/config",
		"/home/user/.gnupg/pubring.kbx",
		"/home/user/.config/gh/hosts.yml",
		".config/gcloud/credentials.db",
		"/home/user/.netrc",
		".git-credentials",
		"~/.aws/config",
		"/root/.kube/config",
		"/Users/me/.aws/credentials",
		"C:/Users/me/.kube/config",
		"//?/C:/Users/me/.aws/credentials",
		"infra/deploy/.git-credentials",
		"/srv/app/.netrc",
		"/home/user/.npmrc",
		".pypirc",
	}
	if home, err := os.UserHomeDir(); err == nil {
		mustProtect = append(mustProtect, filepath.Join(home, ".kube", "config"))
	}
	for _, p := range mustProtect {
		if !IsProtectedPath(p) {
			t.Errorf("expected IsProtectedPath(%q) = true", p)
		}
	}

	mustAllow := []string{
		".env.example",
		".env.sample",
		".env.template",
		".env.dist",
		".agent/memory.md",
		".agent/rules/00-single-point-of-contact.md",
		"AGENTS.md",
		"CONTRACTS.md",
		".gitignore",
		".github/workflows/ci.yml",
		"tsconfig.json",
		"package.json",
		// Same names inside a project are project files (IaC repos ship .kube/ and .aws/ config).
		"infra/.kube/values.yaml",
		"/home/user/code/infra/.aws/config",
		"/srv/repos/helm/.kube/kind.yaml",
		"tools/.config/gh/extensions.yml",
		"web/.npmrc",
	}
	for _, p := range mustAllow {
		if IsProtectedPath(p) {
			t.Errorf("expected IsProtectedPath(%q) = false", p)
		}
	}

	// Extra custom patterns
	if !IsProtectedPath("secrets/db.yaml", "secrets/") {
		t.Error("expected extra directory pattern to protect secrets/db.yaml")
	}
	if !IsProtectedPath("config/prod.toml", "prod.toml") {
		t.Error("expected extra file pattern to protect config/prod.toml")
	}
}

func TestIsProtectedPathSymlinkedHome(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	t.Setenv("HOME", link)
	t.Setenv("USERPROFILE", link)
	resolved, _ := filepath.EvalSymlinks(real)
	if !IsProtectedPath(filepath.Join(resolved, ".aws", "credentials")) {
		t.Fatal("expected .aws under the resolved home directory to be protected")
	}
}

func TestAddWorkspaceRejectsProtectedPaths(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	for _, seg := range []string{".zenit-ops", ".ssh", ".git"} {
		dir := filepath.Join(base, seg)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddWorkspace("Bad "+seg, dir, "Default", "claude-code"); !errors.Is(err, ErrProtectedPath) {
			t.Errorf("AddWorkspace(%q) expected ErrProtectedPath, got %v", dir, err)
		}
	}

	// Symlink pointing to .ssh must also be rejected
	sshDir := filepath.Join(base, ".ssh")
	linkPath := filepath.Join(base, "innocent-link")
	if err := os.Symlink(sshDir, linkPath); err == nil {
		if _, err := store.AddWorkspace("SymlinkSSH", linkPath, "Default", "claude-code"); !errors.Is(err, ErrProtectedPath) {
			t.Errorf("AddWorkspace(symlink -> .ssh) expected ErrProtectedPath, got %v", err)
		}
	}
}

func TestSubagentsAutoMigrateAndCRUD(t *testing.T) {
	wsDir := t.TempDir()

	// Seed legacy .agents/agents/ file to test automatic migration via ListSubagents
	legacyDir := filepath.Join(wsDir, ".agents", "agents")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "legacy.md"), []byte("# Legacy Agent\nReads .agents/memory.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	list, err := ListSubagents(wsDir)
	if err != nil {
		t.Fatalf("ListSubagents: %v", err)
	}
	if len(list) != 1 || list[0].Name != "legacy.md" || list[0].Path != ".agent/agents/legacy.md" {
		t.Fatalf("unexpected subagents after auto-migration: %+v", list)
	}
	if !strings.Contains(list[0].Content, ".agent/memory.md") {
		t.Fatalf("expected legacy ref rewritten in migrated subagent, got %q", list[0].Content)
	}

	if err := SaveSubagent(wsDir, "qa", "# QA Agent\n"); err != nil {
		t.Fatalf("SaveSubagent: %v", err)
	}
	if !pathExists(filepath.Join(wsDir, ".agent", "agents", "qa.md")) {
		t.Fatal("expected SaveSubagent to write .agent/agents/qa.md")
	}
}
