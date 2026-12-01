package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupHarnessPreservesClaudeFiles(t *testing.T) {
	wsDir := t.TempDir()

	// Create existing Claude files that MUST NEVER be touched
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
	if !res.ClaudeProtected {
		t.Fatal("expected ClaudeProtected=true")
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

	// Verify harness files created
	for _, f := range []string{"AGENTS.md", "CONTRACTS.md", "HANDOFF.md", ".gitignore", ".geminiignore", ".agentignore"} {
		if _, err := os.Stat(filepath.Join(wsDir, f)); err != nil {
			t.Fatalf("expected %s to exist: %v", f, err)
		}
	}

	// Verify .geminiignore and .agentignore exclude .claude/ and CLAUDE.md
	for _, ign := range []string{".geminiignore", ".agentignore"} {
		raw, _ := os.ReadFile(filepath.Join(wsDir, ign))
		if !strings.Contains(string(raw), ".claude/") || !strings.Contains(string(raw), "CLAUDE.md") {
			t.Fatalf("%s must exclude .claude/ and CLAUDE.md", ign)
		}
	}

	// Verify WriteDoc refuses CLAUDE.md
	if err := WriteDoc(wsDir, "CLAUDE.md", "evil"); err == nil {
		t.Fatal("expected WriteDoc to reject CLAUDE.md")
	}
}
