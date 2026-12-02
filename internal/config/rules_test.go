package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPolicyInvariantsCommandBlockingAndRuleFileSync(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	if _, err := SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	// Verify DefaultPolicy is vendor-neutral
	def := DefaultPolicy()
	if def.ProtectClaudeFiles {
		t.Fatalf("expected DefaultPolicy().ProtectClaudeFiles=false")
	}
	if !def.EnforceSPOC {
		t.Fatalf("expected DefaultPolicy().EnforceSPOC=true")
	}
	for _, must := range []string{".env", ".env.*", ".access_token"} {
		if !slices.Contains(def.ProtectedPaths, must) {
			t.Fatalf("DefaultPolicy().ProtectedPaths missing %q: %v", must, def.ProtectedPaths)
		}
	}
	for _, forbidden := range []string{".claude/", "CLAUDE.md"} {
		if slices.Contains(def.ProtectedPaths, forbidden) {
			t.Fatalf("DefaultPolicy().ProtectedPaths must not contain %q: %v", forbidden, def.ProtectedPaths)
		}
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("PolicyApp", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Attempt to disable EnforceSPOC and drop .env/.access_token — NormalizePolicy MUST restore them
	// and MUST NOT force ProtectClaudeFiles=true or inject .claude/ / CLAUDE.md
	updated, err := store.SetPolicy(ws.ID, PolicyConfig{
		ProtectClaudeFiles:     false,
		EnforceSPOC:            false,
		ResponseLanguage:       "de",
		CommitStyle:            "conventional",
		RequireTestsBeforeDone: true,
		RequireHandoffUpdate:   true,
		AllowDirectPush:        false,
		ProtectedPaths:         []string{"secrets/"},
		BlockedCommands:        []string{"git push --force", "rm -rf /"},
		CustomRules: []RuleItem{
			{
				ID:          "r1",
				Title:       "Nur Zenit Tokens",
				Category:    "architecture",
				Severity:    "must",
				Enabled:     true,
				Instruction: "Keine Hex-Werte im CSS verwenden.",
			},
		},
	})
	if err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if !updated.EnforceSPOC {
		t.Fatalf("EnforceSPOC hard invariant must always remain true: %+v", updated)
	}
	if updated.ProtectClaudeFiles {
		t.Fatalf("NormalizePolicy must not force ProtectClaudeFiles=true: %+v", updated)
	}
	if !slices.Contains(updated.ProtectedPaths, ".env") || !slices.Contains(updated.ProtectedPaths, ".access_token") {
		t.Fatalf("NormalizePolicy must keep .env and .access_token protected: %v", updated.ProtectedPaths)
	}
	if slices.Contains(updated.ProtectedPaths, ".claude/") || slices.Contains(updated.ProtectedPaths, "CLAUDE.md") {
		t.Fatalf("NormalizePolicy must not inject .claude/ or CLAUDE.md: %v", updated.ProtectedPaths)
	}

	// Verify blocked command check
	if err := CheckCommandAllowed(updated, "git push --force origin main"); err == nil {
		t.Fatal("expected git push --force to be blocked")
	}
	if err := CheckCommandAllowed(updated, "go test -race ./..."); err != nil {
		t.Fatalf("expected go test to be allowed, got: %v", err)
	}

	// Verify policy synced to .agent/rules/10-zenit-ops-policies.md
	syncPath := filepath.Join(wsDir, AgentDirName, "rules", "10-zenit-ops-policies.md")
	raw, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatalf("expected synced policy rule file: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "Nur Zenit Tokens") ||
		!strings.Contains(content, "HARD INVARIANT (Geheimnis- & Pfad-Schutz)") ||
		!strings.Contains(content, ".env") {
		t.Fatalf("synced policy rule file missing expected content:\n%s", content)
	}
	if strings.Contains(content, "Claude-Schutz") {
		t.Fatalf("synced policy rule file must not contain legacy Claude-Schutz:\n%s", content)
	}

	// Verify custom rule file CRUD & protection of 00-single-point-of-contact.md
	if err := SaveRuleFile(wsDir, "20-api-style.md", "# API Style\nAlways return JSON."); err != nil {
		t.Fatalf("SaveRuleFile: %v", err)
	}
	files, err := ListRuleFiles(wsDir)
	if err != nil || len(files) < 3 {
		t.Fatalf("expected >= 3 rule files, got %d (%v)", len(files), err)
	}
	for _, f := range files {
		if !strings.HasPrefix(f.Path, ".agent/rules/") {
			t.Fatalf("expected rule path prefix .agent/rules/, got %q", f.Path)
		}
	}
	if err := DeleteRuleFile(wsDir, "00-single-point-of-contact.md"); err == nil {
		t.Fatal("expected core rule 00-single-point-of-contact.md to be protected from deletion")
	}
	if err := DeleteRuleFile(wsDir, "20-api-style.md"); err != nil {
		t.Fatalf("expected custom rule deletion to succeed: %v", err)
	}

	// Reject protected workspace path in SaveRuleFile
	if err := SaveRuleFile(filepath.Join(wsDir, ".git"), "30-bad.md", "nope"); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .git workspace path, got %v", err)
	}
}

func TestRuleFilesAutoMigrateFromLegacyAgentsDir(t *testing.T) {
	wsDir := t.TempDir()
	legacyRulesDir := filepath.Join(wsDir, ".agents", "rules")
	if err := os.MkdirAll(legacyRulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyRulesDir, "15-legacy.md"), []byte("# Legacy Rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := ListRuleFiles(wsDir)
	if err != nil {
		t.Fatalf("ListRuleFiles: %v", err)
	}
	if len(files) != 1 || files[0].Name != "15-legacy.md" || files[0].Path != ".agent/rules/15-legacy.md" {
		t.Fatalf("expected auto-migrated rule file, got %+v", files)
	}
	if pathExists(filepath.Join(wsDir, ".agents")) {
		t.Fatal("expected legacy .agents/ directory to be cleaned up")
	}
}
