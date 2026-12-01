package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicyInvariantsCommandBlockingAndRuleFileSync(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	if _, err := SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("PolicyApp", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Attempt to disable protected invariants — NormalizePolicy MUST force them back to true
	updated, err := store.SetPolicy(ws.ID, PolicyConfig{
		ProtectClaudeFiles:     false,
		EnforceSPOC:            false,
		ResponseLanguage:       "de",
		CommitStyle:            "conventional",
		RequireTestsBeforeDone: true,
		RequireHandoffUpdate:   true,
		AllowDirectPush:        false,
		ProtectedPaths:         []string{".env", "secrets/"},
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
	if !updated.ProtectClaudeFiles || !updated.EnforceSPOC {
		t.Fatalf("hard security invariants must always remain true: %+v", updated)
	}

	// Verify blocked command check
	if err := CheckCommandAllowed(updated, "git push --force origin main"); err == nil {
		t.Fatal("expected git push --force to be blocked")
	}
	if err := CheckCommandAllowed(updated, "go test -race ./..."); err != nil {
		t.Fatalf("expected go test to be allowed, got: %v", err)
	}

	// Verify policy synced to .agents/rules/10-zenit-ops-policies.md
	syncPath := filepath.Join(wsDir, ".agents", "rules", "10-zenit-ops-policies.md")
	raw, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatalf("expected synced policy rule file: %v", err)
	}
	if !strings.Contains(string(raw), "Nur Zenit Tokens") || !strings.Contains(string(raw), ".claude/") {
		t.Fatalf("synced policy rule file missing expected content:\n%s", string(raw))
	}

	// Verify custom rule file CRUD & protection of 00-single-point-of-contact.md
	if err := SaveRuleFile(wsDir, "20-api-style.md", "# API Style\nAlways return JSON."); err != nil {
		t.Fatalf("SaveRuleFile: %v", err)
	}
	files, err := ListRuleFiles(wsDir)
	if err != nil || len(files) < 3 {
		t.Fatalf("expected >= 3 rule files, got %d (%v)", len(files), err)
	}
	if err := DeleteRuleFile(wsDir, "00-single-point-of-contact.md"); err == nil {
		t.Fatal("expected core rule 00-single-point-of-contact.md to be protected from deletion")
	}
	if err := DeleteRuleFile(wsDir, "20-api-style.md"); err != nil {
		t.Fatalf("expected custom rule deletion to succeed: %v", err)
	}
}
