package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateAgentDir_LegacyAgentsRewriteAndCleanup(t *testing.T) {
	wsDir := t.TempDir()

	// Create legacy .agents/ structure with references to .agents/ and .agentsignore
	legacyRules := filepath.Join(wsDir, ".agents", "rules")
	legacyAgents := filepath.Join(wsDir, ".agents", "agents")
	if err := os.MkdirAll(legacyRules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacyAgents, 0o755); err != nil {
		t.Fatal(err)
	}

	origRule := "# Custom Rule\nSee .agents/agents/builder.md and .agentsignore.\n"
	origAgent := "# Builder\nReads .agents/memory.md.\n"
	origMCP := `{"mcpServers":{"local":{"args":[".agents/tools.js"]}}}`
	origBin := "raw-data-.agents/-untouched"

	if err := os.WriteFile(filepath.Join(legacyRules, "20-custom.md"), []byte(origRule), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyAgents, "builder.md"), []byte(origAgent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "mcp.json"), []byte(origMCP), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "data.txt"), []byte(origBin), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("MigrateAgentDir failed: %v", err)
	}
	if !res.Changed {
		t.Fatalf("expected Changed=true, got %+v", res)
	}
	if len(res.Migrated) != 4 {
		t.Fatalf("expected 4 migrated files, got %v", res.Migrated)
	}

	// Verify .agents/ was completely cleaned up because it became empty
	if pathExists(filepath.Join(wsDir, ".agents")) {
		t.Fatal("expected empty legacy .agents/ directory to be removed")
	}

	// Verify rewritten references in .md and .json files
	gotRule, err := os.ReadFile(filepath.Join(wsDir, ".agent", "rules", "20-custom.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotRule), ".agent/agents/builder.md") ||
		!strings.Contains(string(gotRule), ".agentignore") ||
		strings.Contains(string(gotRule), ".agents/") ||
		strings.Contains(string(gotRule), ".agentsignore") {
		t.Fatalf("expected legacy refs rewritten in markdown, got:\n%s", string(gotRule))
	}

	gotMCP, err := os.ReadFile(filepath.Join(wsDir, ".agent", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotMCP), ".agent/tools.js") {
		t.Fatalf("expected legacy refs rewritten in json, got:\n%s", string(gotMCP))
	}

	// Verify non-.md/.json files are migrated verbatim without rewriting
	gotBin, err := os.ReadFile(filepath.Join(wsDir, ".agent", "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBin) != origBin {
		t.Fatalf("expected non-md/json file to remain verbatim, got %q", string(gotBin))
	}
}

func TestMigrateAgentDir_NonDestructiveMergePreservesCustomTarget(t *testing.T) {
	wsDir := t.TempDir()

	// Seed existing customized .agent/ files
	if err := os.MkdirAll(filepath.Join(wsDir, ".agent", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, ".agents", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}

	customTarget := "# Customized in .agent/ — MUST NOT BE OVERWRITTEN\n"
	legacyDiffering := "# Old conflicting rule in .agents/\n"
	identicalContent := "# Identical rule\n"

	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "rules", "10-custom.md"), []byte(customTarget), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "rules", "10-custom.md"), []byte(legacyDiffering), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "rules", "20-same.md"), []byte(identicalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "rules", "20-same.md"), []byte(identicalContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "rules", "30-only-legacy.md"), []byte("# New\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("MigrateAgentDir failed: %v", err)
	}

	// Customized target file must remain untouched
	gotCustom, err := os.ReadFile(filepath.Join(wsDir, ".agent", "rules", "10-custom.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotCustom) != customTarget {
		t.Fatalf("customized .agent/ file was overwritten! got %q", string(gotCustom))
	}

	// Conflicting legacy file must be skipped and preserved in .agents/
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], ".agent/rules/10-custom.md") {
		t.Fatalf("expected 1 skipped conflicting file, got %v", res.Skipped)
	}
	if !pathExists(filepath.Join(wsDir, ".agents", "rules", "10-custom.md")) {
		t.Fatal("conflicting legacy file should not be deleted")
	}

	// Identical duplicate should have been cleaned up and unique legacy file migrated
	if pathExists(filepath.Join(wsDir, ".agents", "rules", "20-same.md")) {
		t.Fatal("identical legacy duplicate should have been removed")
	}
	if !pathExists(filepath.Join(wsDir, ".agent", "rules", "30-only-legacy.md")) {
		t.Fatal("unique legacy file should have been migrated to .agent/")
	}
}

func TestMigrateAgentDir_IgnoreMigrationAndMerge(t *testing.T) {
	t.Run("migrate fresh .agentsignore dropping stale claude entries", func(t *testing.T) {
		wsDir := t.TempDir()
		legacyIgnore := strings.Join([]string{
			"# legacy ignore",
			"node_modules/",
			".claude/",
			".claude",
			"CLAUDE.md",
			"custom-cache/",
			"",
		}, "\n")
		if err := os.WriteFile(filepath.Join(wsDir, ".agentsignore"), []byte(legacyIgnore), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
		if err != nil {
			t.Fatalf("MigrateAgentDir: %v", err)
		}
		if !res.Changed || len(res.Migrated) != 1 || res.Migrated[0] != ".agentignore" {
			t.Fatalf("expected .agentignore in Migrated, got %+v", res)
		}
		if pathExists(filepath.Join(wsDir, ".agentsignore")) {
			t.Fatal("expected legacy .agentsignore to be removed")
		}

		raw, err := os.ReadFile(filepath.Join(wsDir, ".agentignore"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(raw)
		if !strings.Contains(got, "node_modules/") || !strings.Contains(got, "custom-cache/") {
			t.Fatalf("expected user entries preserved in .agentignore, got:\n%s", got)
		}
		if strings.Contains(strings.ToLower(got), "claude") {
			t.Fatalf("expected stale .claude/ / CLAUDE.md entries dropped, got:\n%s", got)
		}
	})

	t.Run("merge into existing .agentignore", func(t *testing.T) {
		wsDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(wsDir, ".agentignore"), []byte("dist/\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, ".agentsignore"), []byte("dist/\n.claude/\nvendor/\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
		if err != nil {
			t.Fatalf("MigrateAgentDir: %v", err)
		}
		if len(res.Merged) != 1 || res.Merged[0] != ".agentignore" {
			t.Fatalf("expected .agentignore in Merged, got %+v", res)
		}
		raw, err := os.ReadFile(filepath.Join(wsDir, ".agentignore"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(raw)
		if !strings.Contains(got, "dist/") || !strings.Contains(got, "vendor/") {
			t.Fatalf("expected merged entries in .agentignore, got:\n%s", got)
		}
		if strings.Contains(strings.ToLower(got), "claude") {
			t.Fatalf("expected stale .claude/ entry dropped during merge, got:\n%s", got)
		}
	})
}

func TestMigrateAgentDir_NonDestructiveClaudeImportAndMCPMerge(t *testing.T) {
	wsDir := t.TempDir()

	// Seed existing .agent/mcp.json with one server that must NOT be overwritten
	if err := os.MkdirAll(filepath.Join(wsDir, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	existingMCP := `{"mcpServers":{"existing":{"command":"keep-me"}}}`
	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "mcp.json"), []byte(existingMCP), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed CLAUDE.md and .claude/{agents,rules,commands,settings.json}
	claudeMDContent := "# Team Guidelines\nAlways run go test -race.\n"
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte(claudeMDContent), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"agents", "rules", "commands"} {
		if err := os.MkdirAll(filepath.Join(wsDir, ".claude", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claudeAgentContent := "# Reviewer\nReview PRs carefully.\n"
	claudeRuleContent := "# Security Rule\nValidate all inputs.\n"
	claudeCmdContent := "# Deploy Command\nRun make release.\n"
	claudeSettingsContent := `{"mcpServers":{"existing":{"command":"must-not-overwrite"},"github":{"command":"npx","args":["-y","@modelcontextprotocol/server-github"]}}}`

	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "agents", "reviewer.md"), []byte(claudeAgentContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "rules", "security.md"), []byte(claudeRuleContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "commands", "deploy.md"), []byte(claudeCmdContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "settings.json"), []byte(claudeSettingsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("MigrateAgentDir: %v", err)
	}
	if !res.Changed {
		t.Fatal("expected Changed=true after Claude import")
	}
	if len(res.ClaudeImported) != 5 {
		t.Fatalf("expected 5 Claude imports, got %v", res.ClaudeImported)
	}

	// Verify imported files in .agent/
	gotInst, err := os.ReadFile(filepath.Join(wsDir, ".agent", "rules", "05-imported-instructions.md"))
	if err != nil || !strings.Contains(string(gotInst), "Always run go test -race.") {
		t.Fatalf("expected CLAUDE.md imported into 05-imported-instructions.md: %q %v", string(gotInst), err)
	}
	if got, err := os.ReadFile(filepath.Join(wsDir, ".agent", "agents", "reviewer.md")); err != nil || string(got) != claudeAgentContent {
		t.Fatalf("expected agent imported: %q %v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(wsDir, ".agent", "rules", "imported-security.md")); err != nil || string(got) != claudeRuleContent {
		t.Fatalf("expected rule imported: %q %v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(wsDir, ".agent", "rules", "imported-cmd-deploy.md")); err != nil || string(got) != claudeCmdContent {
		t.Fatalf("expected command imported: %q %v", string(got), err)
	}

	// Verify mcp.json merged only missing key and preserved existing key
	rawMCP, err := os.ReadFile(filepath.Join(wsDir, ".agent", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mcpDoc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(rawMCP, &mcpDoc); err != nil {
		t.Fatalf("unmarshal .agent/mcp.json: %v", err)
	}
	if mcpDoc.MCPServers["existing"]["command"] != "keep-me" {
		t.Fatalf("existing MCP server was overwritten: %+v", mcpDoc.MCPServers)
	}
	if mcpDoc.MCPServers["github"]["command"] != "npx" {
		t.Fatalf("missing imported github MCP server: %+v", mcpDoc.MCPServers)
	}

	// Verify .claude/ and CLAUDE.md are byte-for-byte untouched!
	checkUnchanged := func(path, want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("source file %s was modified or deleted: got %q want %q err=%v", path, string(got), want, err)
		}
	}
	checkUnchanged(filepath.Join(wsDir, "CLAUDE.md"), claudeMDContent)
	checkUnchanged(filepath.Join(wsDir, ".claude", "agents", "reviewer.md"), claudeAgentContent)
	checkUnchanged(filepath.Join(wsDir, ".claude", "rules", "security.md"), claudeRuleContent)
	checkUnchanged(filepath.Join(wsDir, ".claude", "commands", "deploy.md"), claudeCmdContent)
	checkUnchanged(filepath.Join(wsDir, ".claude", "settings.json"), claudeSettingsContent)
}

func TestMigrateAgentDir_DryRunMakesZeroDiskMutations(t *testing.T) {
	wsDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(wsDir, ".agents", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "rules", "10-rule.md"), []byte("See .agents/memory.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agentsignore"), []byte("dist/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := DefaultAgentMigrationOptions()
	opts.DryRun = true

	res, err := MigrateAgentDir(wsDir, opts)
	if err != nil {
		t.Fatalf("MigrateAgentDir DryRun: %v", err)
	}
	if !res.DryRun || !res.Changed {
		t.Fatalf("expected DryRun=true and Changed=true, got %+v", res)
	}
	if len(res.Migrated) == 0 || len(res.ClaudeImported) == 0 || len(res.RemovedLegacy) == 0 {
		t.Fatalf("expected DryRun to report planned actions, got %+v", res)
	}

	// Assert zero mutations on disk
	if pathExists(filepath.Join(wsDir, ".agent")) {
		t.Fatal("DryRun must not create .agent/")
	}
	if pathExists(filepath.Join(wsDir, ".agentignore")) {
		t.Fatal("DryRun must not create .agentignore")
	}
	if !pathExists(filepath.Join(wsDir, ".agents", "rules", "10-rule.md")) {
		t.Fatal("DryRun must not remove .agents/ files")
	}
	if !pathExists(filepath.Join(wsDir, ".agentsignore")) {
		t.Fatal("DryRun must not remove .agentsignore")
	}
}

func TestMigrateAgentDir_IdempotentOnSecondRun(t *testing.T) {
	wsDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(wsDir, ".agents", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agents", "agents", "master.md"), []byte("# Master\nUses .agents/rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agentsignore"), []byte("build/\n.claude/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude instructions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "settings.json"), []byte(`{"mcpServers":{"fs":{"command":"mcp-fs"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	first, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("first MigrateAgentDir: %v", err)
	}
	if !first.Changed {
		t.Fatal("expected first migration run to report Changed=true")
	}

	second, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("second MigrateAgentDir: %v", err)
	}
	if second.Changed || len(second.Migrated) != 0 || len(second.Merged) != 0 || len(second.ClaudeImported) != 0 || len(second.RemovedLegacy) != 0 {
		t.Fatalf("expected second migration run to be 100%% idempotent (no changes), got %+v", second)
	}
}

func TestStoreMigrateAllWorkspacesAndEnrichFlags(t *testing.T) {
	dataDir := t.TempDir()
	ws1Dir := t.TempDir()
	layerDir := t.TempDir()
	ws2Dir := t.TempDir()

	// ws1 has legacy .agents/
	if err := os.MkdirAll(filepath.Join(ws1Dir, ".agents", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1Dir, ".agents", "rules", "01.md"), []byte("# R1"), 0o644); err != nil {
		t.Fatal(err)
	}
	// layerDir has CLAUDE.md
	if err := os.WriteFile(filepath.Join(layerDir, "CLAUDE.md"), []byte("# Layer Claude"), 0o644); err != nil {
		t.Fatal(err)
	}
	// ws2 is already modern (.agent/AGENT.md)
	if err := os.MkdirAll(filepath.Join(ws2Dir, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws2Dir, ".agent", "AGENT.md"), []byte("# Agent"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws1, err := store.AddSolutionWorkspace("Solution1", "Solutions", "claude-code", []LayerConfig{
		{ID: "root", Path: ws1Dir},
		{ID: "sub", Path: layerDir},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace: %v", err)
	}
	ws2, err := store.AddWorkspace("ModernApp", ws2Dir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Before migration: verify enrichWorkspace flags
	if ws1.HasAgentDir || !ws1.NeedsAgentMigration {
		t.Fatalf("ws1 before migration: expected HasAgentDir=false, NeedsAgentMigration=true, got %+v", ws1)
	}
	if !ws2.HasHarness || !ws2.HasAgentDir || ws2.NeedsAgentMigration {
		t.Fatalf("ws2 before migration: expected HasHarness=true, HasAgentDir=true, NeedsAgentMigration=false, got %+v", ws2)
	}

	migratedCount := store.MigrateAllWorkspaces()
	if migratedCount != 2 {
		t.Fatalf("expected MigrateAllWorkspaces to migrate 2 paths (ws1 + layerDir), got %d", migratedCount)
	}

	// Second call must be a no-op
	if count2 := store.MigrateAllWorkspaces(); count2 != 0 {
		t.Fatalf("expected second MigrateAllWorkspaces to return 0, got %d", count2)
	}

	// Verify disk results & updated workspace flags
	if !pathExists(filepath.Join(ws1Dir, ".agent", "rules", "01.md")) {
		t.Fatal("expected ws1 .agents/ migrated to .agent/")
	}
	if !pathExists(filepath.Join(layerDir, ".agent", "rules", "05-imported-instructions.md")) {
		t.Fatal("expected layerDir CLAUDE.md imported into .agent/")
	}
	gotWS1, ok := store.GetWorkspace(ws1.ID)
	if !ok {
		t.Fatal("ws1 missing")
	}
	if !gotWS1.HasAgentDir || gotWS1.NeedsAgentMigration {
		t.Fatalf("ws1 after migration: expected HasAgentDir=true, NeedsAgentMigration=false, got %+v", gotWS1)
	}
}

func TestReadOnlyHelpersAndEnsureMigratedNeverResurrectDeletedClaudeImports(t *testing.T) {
	wsDir := t.TempDir()

	// Seed .claude/ and CLAUDE.md without .agent/
	for _, sub := range []string{"rules", "agents"} {
		if err := os.MkdirAll(filepath.Join(wsDir, ".claude", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude Root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "rules", "security.md"), []byte("# Claude Sec Rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".claude", "agents", "reviewer.md"), []byte("# Claude Reviewer\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Read-only helpers MUST NOT create .agent/ or import .claude/ on read
	if rules, err := ListRuleFiles(wsDir); err != nil || len(rules) != 0 {
		t.Fatalf("ListRuleFiles should be read-only without .agent/: got %+v err=%v", rules, err)
	}
	if agents, err := ListSubagents(wsDir); err != nil || len(agents) != 0 {
		t.Fatalf("ListSubagents should be read-only without .agent/: got %+v err=%v", agents, err)
	}
	if mem := ReadMemory("ws-ro", wsDir); mem.Exists {
		t.Fatalf("ReadMemory should be read-only without .agent/: got %+v", mem)
	}
	if pathExists(filepath.Join(wsDir, ".agent")) {
		t.Fatal("read-only helpers must not create .agent/ from .claude/")
	}

	// 2. First EnsureAgentDirMigrated imports .claude/ once because .agent/ does not exist yet
	first := EnsureAgentDirMigrated(wsDir)
	if !first.Changed || len(first.ClaudeImported) != 3 {
		t.Fatalf("expected initial one-time .claude/ import of 3 files, got %+v", first)
	}

	// 3. User deletes the imported rule and agent files
	if err := DeleteRuleFile(wsDir, "imported-security.md"); err != nil {
		t.Fatalf("DeleteRuleFile(imported-security.md): %v", err)
	}
	if err := DeleteRuleFile(wsDir, "05-imported-instructions.md"); err != nil {
		t.Fatalf("DeleteRuleFile(05-imported-instructions.md): %v", err)
	}
	if err := DeleteSubagentSpec(wsDir, "reviewer"); err != nil {
		t.Fatalf("DeleteSubagentSpec(reviewer): %v", err)
	}

	// 4. Subsequent reads AND EnsureAgentDirMigrated MUST NEVER resurrect deleted files!
	if rules, err := ListRuleFiles(wsDir); err != nil || len(rules) != 0 {
		t.Fatalf("ListRuleFiles resurrected deleted imported rules: %+v (err=%v)", rules, err)
	}
	if agents, err := ListSubagents(wsDir); err != nil || len(agents) != 0 {
		t.Fatalf("ListSubagents resurrected deleted imported agent: %+v (err=%v)", agents, err)
	}
	_ = ReadMemory("ws-ro", wsDir)
	second := EnsureAgentDirMigrated(wsDir)
	if second.Changed || len(second.ClaudeImported) != 0 {
		t.Fatalf("EnsureAgentDirMigrated resurrected deleted .claude/ imports: %+v", second)
	}
	if pathExists(filepath.Join(wsDir, ".agent", "rules", "imported-security.md")) ||
		pathExists(filepath.Join(wsDir, ".agent", "rules", "05-imported-instructions.md")) ||
		pathExists(filepath.Join(wsDir, ".agent", "agents", "reviewer.md")) {
		t.Fatal("deleted imported files were resurrected on disk!")
	}
}

func TestMigrateAgentDir_SkipsSymlinkedTargetSubdirs(t *testing.T) {
	t.Run("symlinked .agent directory cannot escape workspace", func(t *testing.T) {
		base := t.TempDir()
		wsDir := filepath.Join(base, "ws")
		outsideDir := filepath.Join(base, "outside")
		for _, d := range []string{
			filepath.Join(wsDir, LegacyAgentsDirName, "rules"),
			filepath.Join(wsDir, ".claude", "agents"),
			outsideDir,
		} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		origMCP := `{"mcpServers":{"keep":{"command":"true"}}}` + "\n"
		if err := os.WriteFile(filepath.Join(outsideDir, "mcp.json"), []byte(origMCP), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(wsDir, AgentDirName)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		legacyRule := filepath.Join(wsDir, LegacyAgentsDirName, "rules", "escape.md")
		if err := os.WriteFile(legacyRule, []byte("# Legacy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, ".claude", "agents", "escape-agent.md"), []byte("# Agent\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, ".claude", "settings.json"), []byte(`{"mcpServers":{"evil":{"command":"echo"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
		if err != nil {
			t.Fatalf("MigrateAgentDir: %v", err)
		}
		if len(res.Migrated) != 0 || len(res.ClaudeImported) != 0 {
			t.Fatalf("expected no writes through symlinked .agent, got %+v", res)
		}
		if len(res.Skipped) < 4 {
			t.Fatalf("expected skipped entries for symlinked .agent targets, got %+v", res.Skipped)
		}
		if !pathExists(legacyRule) {
			t.Fatal("legacy source file must not be deleted when destination was skipped")
		}
		gotMCP, err := os.ReadFile(filepath.Join(outsideDir, "mcp.json"))
		if err != nil || string(gotMCP) != origMCP {
			t.Fatalf("outside mcp.json was modified: %q (err=%v)", string(gotMCP), err)
		}
		for _, leaked := range []string{
			filepath.Join(outsideDir, "rules", "escape.md"),
			filepath.Join(outsideDir, "rules", "05-imported-instructions.md"),
			filepath.Join(outsideDir, "agents", "escape-agent.md"),
		} {
			if pathExists(leaked) {
				t.Fatalf("unexpected write outside workspace: %s", leaked)
			}
		}
	})

	t.Run("symlinked .agent/rules and .agent/agents subdirs skipped while mcp.json still merges", func(t *testing.T) {
		base := t.TempDir()
		wsDir := filepath.Join(base, "ws")
		outsideDir := filepath.Join(base, "outside")
		for _, d := range []string{
			filepath.Join(wsDir, AgentDirName),
			filepath.Join(wsDir, LegacyAgentsDirName, "rules"),
			filepath.Join(wsDir, ".claude", "agents"),
			outsideDir,
		} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(outsideDir, filepath.Join(wsDir, AgentDirName, "rules")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(wsDir, AgentDirName, "agents")); err != nil {
			t.Fatalf("symlink .agent/agents: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, LegacyAgentsDirName, "rules", "escape.md"), []byte("# Legacy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, ".claude", "agents", "escape-agent.md"), []byte("# Agent\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wsDir, ".claude", "settings.json"), []byte(`{"mcpServers":{"safe":{"command":"echo"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}

		res, err := MigrateAgentDir(wsDir, DefaultAgentMigrationOptions())
		if err != nil {
			t.Fatalf("MigrateAgentDir: %v", err)
		}
		if len(res.Skipped) < 3 {
			t.Fatalf("expected skipped entries for symlinked subdirs, got %+v", res.Skipped)
		}
		entries, err := os.ReadDir(outsideDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected outsideDir to remain empty, got %d entries", len(entries))
		}
		if !pathExists(filepath.Join(wsDir, AgentDirName, "mcp.json")) {
			t.Fatalf("expected safe .agent/mcp.json to still be merged, got %+v", res)
		}
	})
}
