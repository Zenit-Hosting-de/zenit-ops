package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func seedLegacyWorkspaceForMigration(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	files := map[string]string{
		".agents/AGENTS.md":       "# Workspace Agents\nSiehe .agents/rules/custom.md und .agentsignore.\n",
		".agents/rules/custom.md": "# Custom Rule\n",
		".agents/mcp.json":        `{"mcpServers":{"zenit-ops":{"command":"zenit-ops","args":["mcp"]}}}` + "\n",
		".agentsignore":           "node_modules/\n.claude/\nCLAUDE.md\nmy-temp/\n",
		"CLAUDE.md":               "# Private Claude Guide\nDO NOT MODIFY\n",
		".claude/rules/style.md":  "# Style Guide\n",
		".claude/settings.json":   `{"mcpServers":{"claude-mcp":{"command":"node","args":["mcp.js"]}}}` + "\n",
	}
	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return repo
}

func TestRun_MigrateAgent_DryRunAndRealAndJSON(t *testing.T) {
	repo := seedLegacyWorkspaceForMigration(t)
	dataDir := t.TempDir()

	// 1. --dry-run --json previews without creating .agent/
	var dryOut, dryErr bytes.Buffer
	handled, code := Run([]string{"migrate-agent", repo, "--dry-run", "--json"}, &dryOut, &dryErr, "1.9.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("migrate-agent --dry-run --json failed: handled=%v code=%d stderr=%q", handled, code, dryErr.String())
	}
	var dryRes config.AgentMigrationResult
	if err := json.Unmarshal(dryOut.Bytes(), &dryRes); err != nil {
		t.Fatalf("decode dry-run JSON: %v\n%s", err, dryOut.String())
	}
	if !dryRes.DryRun || !dryRes.Changed || dryRes.TargetDir != ".agent" {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if len(dryRes.Migrated) == 0 || len(dryRes.ClaudeImported) == 0 {
		t.Fatalf("expected migrated and claudeImported entries in dry-run, got: %+v", dryRes)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agent")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create .agent/")
	}

	// 2. Real migration with human-readable output
	var out, errBuf bytes.Buffer
	handled, code = Run([]string{"migrate-agent", repo}, &out, &errBuf, "1.9.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("migrate-agent failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	outStr := out.String()
	for _, want := range []string{"Zenit Ops Agent-Migration (.agent/)", "Migriert", ".agent/AGENTS.md", ".agentignore", "Aus .claude/"} {
		if !strings.Contains(outStr, want) {
			t.Errorf("migrate-agent output missing %q:\n%s", want, outStr)
		}
	}

	// Verify migrated files exist and refs were rewritten
	agentsRaw, err := os.ReadFile(filepath.Join(repo, ".agent", "AGENTS.md"))
	if err != nil {
		t.Fatalf("read .agent/AGENTS.md: %v", err)
	}
	if !strings.Contains(string(agentsRaw), ".agent/rules/custom.md") || strings.Contains(string(agentsRaw), ".agents/") {
		t.Fatalf("expected .agents/ refs rewritten in .agent/AGENTS.md, got:\n%s", string(agentsRaw))
	}
	ignoreRaw, err := os.ReadFile(filepath.Join(repo, ".agentignore"))
	if err != nil {
		t.Fatalf("read .agentignore: %v", err)
	}
	if !strings.Contains(string(ignoreRaw), "my-temp/") || strings.Contains(string(ignoreRaw), ".claude") {
		t.Fatalf("unexpected .agentignore:\n%s", string(ignoreRaw))
	}

	// Verify .claude/ & CLAUDE.md were NEVER modified or deleted
	claudeMD, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || string(claudeMD) != "# Private Claude Guide\nDO NOT MODIFY\n" {
		t.Fatalf("CLAUDE.md was altered: %q err=%v", string(claudeMD), err)
	}
	claudeSettings, err := os.ReadFile(filepath.Join(repo, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(claudeSettings), "claude-mcp") {
		t.Fatalf(".claude/settings.json was altered: %q err=%v", string(claudeSettings), err)
	}

	// Legacy .agents/ should be removed by default
	if _, err := os.Stat(filepath.Join(repo, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy .agents/ to be removed")
	}

	// 3. Second run with --json is idempotent (changed=false)
	var out2, errBuf2 bytes.Buffer
	handled, code = Run([]string{"migrate-agent", repo, "--json"}, &out2, &errBuf2, "1.9.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("second migrate-agent failed: handled=%v code=%d stderr=%q", handled, code, errBuf2.String())
	}
	var res2 config.AgentMigrationResult
	if err := json.Unmarshal(out2.Bytes(), &res2); err != nil {
		t.Fatalf("decode second JSON: %v", err)
	}
	if res2.Changed {
		t.Fatalf("expected Changed=false on already-migrated repo, got: %+v", res2)
	}
}

func TestRun_MigrateAgent_NoClaudeAndKeepLegacyAndErrors(t *testing.T) {
	repo := seedLegacyWorkspaceForMigration(t)
	dataDir := t.TempDir()

	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"migrate-agent", repo, "--no-claude", "--keep-legacy", "--json"}, &out, &errBuf, "1.9.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("migrate-agent --no-claude --keep-legacy failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var res config.AgentMigrationResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if len(res.ClaudeImported) != 0 {
		t.Fatalf("expected 0 claudeImported with --no-claude, got: %v", res.ClaudeImported)
	}
	if len(res.RemovedLegacy) != 0 {
		t.Fatalf("expected 0 removedLegacy with --keep-legacy, got: %v", res.RemovedLegacy)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents", "AGENTS.md")); err != nil {
		t.Fatalf("expected .agents/AGENTS.md kept with --keep-legacy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agent", "AGENTS.md")); err != nil {
		t.Fatalf("expected .agent/AGENTS.md created: %v", err)
	}

	// --help returns 0
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"migrate-agent", "--help"}, &helpOut, &helpErr, "1.9.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "--no-claude") || !strings.Contains(helpOut.String(), "--keep-legacy") {
		t.Fatalf("unexpected migrate-agent --help: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	// Unknown option returns 2
	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"migrate-agent", "--unknown-flag"}, &badOut, &badErr, "1.9.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}
