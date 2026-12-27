package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func seedLegacyAgentRepo(t *testing.T, dir string) (claudeMD string, claudeSettings string) {
	t.Helper()

	claudeMD = "# Team Claude Instructions\nAlways keep handlers small and tested.\n"
	claudeSettings = "{\n  \"mcpServers\": {\n    \"legacy-docs\": {\n      \"command\": \"npx\",\n      \"args\": [\"-y\", \"@example/docs-mcp\"]\n    }\n  }\n}\n"

	files := map[string]string{
		".agents/memory.md":           "# Project Memory\nSee .agents/rules/00-style.md and .agentsignore.\n",
		".agents/rules/00-style.md":   "# Style Rules\nKeep docs in .agents/ synchronized.\n",
		".agents/agents/reviewer.md":  "# Code Reviewer\nVerify changes thoroughly.\n",
		".agentsignore":               "node_modules/\ndist/\n.claude/\nCLAUDE.md\n",
		"CLAUDE.md":                   claudeMD,
		".claude/settings.json":       claudeSettings,
		".claude/agents/architect.md": "# Claude Architect\nDesign clean interfaces.\n",
		".claude/rules/security.md":   "# Security Rule\nNever commit secrets.\n",
	}

	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return claudeMD, claudeSettings
}

func assertClaudeOriginalsIntact(t *testing.T, dir, wantMD, wantSettings string) {
	t.Helper()

	gotMD, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("CLAUDE.md missing or unreadable: %v", err)
	}
	if string(gotMD) != wantMD {
		t.Fatalf("CLAUDE.md was altered!\ngot:  %q\nwant: %q", string(gotMD), wantMD)
	}
	gotSettings, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf(".claude/settings.json missing or unreadable: %v", err)
	}
	if string(gotSettings) != wantSettings {
		t.Fatalf(".claude/settings.json was altered!\ngot:  %q\nwant: %q", string(gotSettings), wantSettings)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "agents", "architect.md")); err != nil {
		t.Fatalf(".claude/agents/architect.md must remain intact: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "rules", "security.md")); err != nil {
		t.Fatalf(".claude/rules/security.md must remain intact: %v", err)
	}
}

func TestAgentMigrateHandlerDryRunRealImportAndIdempotency(t *testing.T) {
	env := newIntegrationEnv(t, "migrate-token")
	repoDir := t.TempDir()
	claudeMD, claudeSettings := seedLegacyAgentRepo(t, repoDir)
	defer assertClaudeOriginalsIntact(t, repoDir, claudeMD, claudeSettings)

	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            "legacy-agent-ws",
		"path":            repoDir,
		"group":           "Migration",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	ws := decodeJSON[config.Workspace](t, wsRaw)

	// 1. Unknown workspace -> 404 Not Found; invalid JSON -> 400 Bad Request.
	env.doJSON(t, http.MethodPost, "/api/workspaces/does-not-exist/agent/migrate", nil, http.StatusNotFound)

	badReq, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces/"+ws.ID+"/agent/migrate", bytes.NewBufferString("{invalid-json"))
	if err != nil {
		t.Fatalf("new bad request: %v", err)
	}
	badReq.Header.Set("Content-Type", "application/json")
	badResp, err := env.client.Do(badReq)
	if err != nil {
		t.Fatalf("do bad request: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", badResp.StatusCode)
	}

	// 2. Dry-run reports planned migrations & Claude imports without writing or deleting anything on disk.
	dryRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/agent/migrate", map[string]any{
		"dryRun": true,
	}, http.StatusOK)
	dryRes := decodeJSON[AgentMigrateResponse](t, dryRaw)

	if !dryRes.DryRun {
		t.Fatalf("expected dryRun=true")
	}
	if !dryRes.Changed {
		t.Fatalf("expected dry-run changed=true, got %+v", dryRes)
	}
	if dryRes.TargetDir != config.AgentDirName {
		t.Fatalf("expected targetDir=%q, got %q", config.AgentDirName, dryRes.TargetDir)
	}
	if len(dryRes.Migrated) < 4 {
		t.Fatalf("expected >=4 migrated items in dry-run (.agents/* + .agentignore), got %v", dryRes.Migrated)
	}
	if len(dryRes.ClaudeImported) < 4 {
		t.Fatalf("expected >=4 claudeImported items in dry-run, got %v", dryRes.ClaudeImported)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agent")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must NOT create .agent/ directory")
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agents", "memory.md")); err != nil {
		t.Fatalf("dry-run must NOT remove .agents/memory.md: %v", err)
	}
	if evs := env.srv.deps.Bus.History(ws.ID, 50); len(evs) != 0 {
		t.Fatalf("dry-run must NOT publish EventBus events, got %d", len(evs))
	}

	// 3. Real migration with EMPTY body (EOF) -> defaults includeClaude=true, removeEmptyLegacy=true!
	emptyReq, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces/"+ws.ID+"/agent/migrate", nil)
	if err != nil {
		t.Fatalf("new empty-body request: %v", err)
	}
	emptyResp, err := env.client.Do(emptyReq)
	if err != nil {
		t.Fatalf("do empty-body request: %v", err)
	}
	defer emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("empty-body migrate status = %d, want 200", emptyResp.StatusCode)
	}
	var migRes AgentMigrateResponse
	if err := json.NewDecoder(emptyResp.Body).Decode(&migRes); err != nil {
		t.Fatalf("decode migrate response: %v", err)
	}

	if migRes.DryRun {
		t.Fatalf("expected dryRun=false")
	}
	if !migRes.Changed {
		t.Fatalf("expected changed=true on real migration")
	}
	if len(migRes.Migrated) < 4 {
		t.Fatalf("expected >=4 migrated files, got %v", migRes.Migrated)
	}
	if len(migRes.ClaudeImported) < 4 {
		t.Fatalf("expected >=4 claudeImported items, got %v", migRes.ClaudeImported)
	}
	if len(migRes.RemovedLegacy) == 0 {
		t.Fatalf("expected legacy .agents/ paths cleaned up, got none")
	}

	// Verify .agent/ files exist and legacy refs were rewritten (.agents/ -> .agent/, .agentsignore -> .agentignore).
	memBytes, err := os.ReadFile(filepath.Join(repoDir, ".agent", "memory.md"))
	if err != nil {
		t.Fatalf("expected .agent/memory.md: %v", err)
	}
	if !strings.Contains(string(memBytes), ".agent/rules/00-style.md") || !strings.Contains(string(memBytes), ".agentignore") {
		t.Fatalf("expected rewritten refs in .agent/memory.md, got:\n%s", string(memBytes))
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agentignore")); err != nil {
		t.Fatalf("expected .agentignore created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("expected empty legacy .agents/ removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agentsignore")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy .agentsignore removed, got err=%v", err)
	}

	// Verify non-destructive .claude/ + CLAUDE.md imports landed in .agent/.
	importedMD, err := os.ReadFile(filepath.Join(repoDir, ".agent", "rules", "05-imported-instructions.md"))
	if err != nil {
		t.Fatalf("expected .agent/rules/05-imported-instructions.md: %v", err)
	}
	if !strings.Contains(string(importedMD), "Always keep handlers small and tested.") {
		t.Fatalf("unexpected imported CLAUDE.md content:\n%s", string(importedMD))
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agent", "agents", "architect.md")); err != nil {
		t.Fatalf("expected .agent/agents/architect.md imported from .claude/agents/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agent", "rules", "imported-security.md")); err != nil {
		t.Fatalf("expected .agent/rules/imported-security.md imported from .claude/rules/: %v", err)
	}
	mcpRaw, err := os.ReadFile(filepath.Join(repoDir, ".agent", "mcp.json"))
	if err != nil {
		t.Fatalf("expected .agent/mcp.json imported from .claude/settings.json: %v", err)
	}
	if !strings.Contains(string(mcpRaw), "legacy-docs") {
		t.Fatalf("expected legacy-docs MCP server in .agent/mcp.json, got:\n%s", string(mcpRaw))
	}

	// Verify EventBus task event published on real migration.
	events := env.srv.deps.Bus.History(ws.ID, 50)
	foundEvent := false
	for _, ev := range events {
		if ev.Type == bus.EventTask && ev.AgentName == "agent-migrate" {
			foundEvent = true
			break
		}
	}
	if !foundEvent {
		t.Fatalf("expected bus.EventTask from agent-migrate, got %+v", events)
	}

	// 4. Idempotency: calling migrate a second time produces changed=false and zero modifications.
	secondRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/agent/migrate", map[string]any{}, http.StatusOK)
	secondRes := decodeJSON[AgentMigrateResponse](t, secondRaw)
	if secondRes.Changed {
		t.Fatalf("expected idempotent second migration with changed=false, got %+v", secondRes)
	}
	if len(secondRes.Migrated) != 0 || len(secondRes.Merged) != 0 || len(secondRes.ClaudeImported) != 0 || len(secondRes.RemovedLegacy) != 0 {
		t.Fatalf("expected empty change slices on second migration, got %+v", secondRes)
	}
}

func TestAgentMigrateHandlerOptionsAndMultiRepoLayers(t *testing.T) {
	env := newIntegrationEnv(t, "migrate-options-token")

	// Case A: includeClaude=false & removeEmptyLegacy=false
	singleDir := t.TempDir()
	claudeMD, claudeSettings := seedLegacyAgentRepo(t, singleDir)
	defer assertClaudeOriginalsIntact(t, singleDir, claudeMD, claudeSettings)

	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            "opts-ws",
		"path":            singleDir,
		"group":           "Migration",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	ws := decodeJSON[config.Workspace](t, wsRaw)

	optRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/agent/migrate", map[string]any{
		"dryRun":            false,
		"includeClaude":     false,
		"removeEmptyLegacy": false,
	}, http.StatusOK)
	optRes := decodeJSON[AgentMigrateResponse](t, optRaw)

	if !optRes.Changed || len(optRes.Migrated) == 0 {
		t.Fatalf("expected .agents/ files migrated, got %+v", optRes)
	}
	if len(optRes.ClaudeImported) != 0 {
		t.Fatalf("expected claudeImported empty when includeClaude=false, got %v", optRes.ClaudeImported)
	}
	if len(optRes.RemovedLegacy) != 0 {
		t.Fatalf("expected removedLegacy empty when removeEmptyLegacy=false, got %v", optRes.RemovedLegacy)
	}
	if _, err := os.Stat(filepath.Join(singleDir, ".agents", "memory.md")); err != nil {
		t.Fatalf("legacy .agents/memory.md must remain when removeEmptyLegacy=false: %v", err)
	}
	if _, err := os.Stat(filepath.Join(singleDir, ".agent", "rules", "05-imported-instructions.md")); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md must not be imported when includeClaude=false")
	}

	// Case B: Multi-repo workspace migrates root + distinct layer repos and returns aggregated result + layers.
	rootDir := t.TempDir()
	layerDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootDir, ".agents"), 0o755); err != nil {
		t.Fatalf("mkdir root .agents: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, ".agents", "memory.md"), []byte("# Root Memory\n"), 0o644); err != nil {
		t.Fatalf("write root memory: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(layerDir, ".agents"), 0o755); err != nil {
		t.Fatalf("mkdir layer .agents: %v", err)
	}
	if err := os.WriteFile(filepath.Join(layerDir, ".agents", "memory.md"), []byte("# Frontend Memory\n"), 0o644); err != nil {
		t.Fatalf("write layer memory: %v", err)
	}

	multiWSRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            "multi-ws",
		"path":            rootDir,
		"group":           "Migration",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	multiWS := decodeJSON[config.Workspace](t, multiWSRaw)

	env.doJSON(t, http.MethodPut, "/api/workspaces/"+multiWS.ID+"/layers", map[string]any{
		"layers": []config.LayerConfig{
			{ID: "backend", Name: "Backend Root", Role: "backend", Path: rootDir},
			{ID: "frontend", Name: "Frontend Repo", Role: "frontend", Path: layerDir},
		},
	}, http.StatusOK)

	multiRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+multiWS.ID+"/agent/migrate", map[string]any{}, http.StatusOK)
	multiRes := decodeJSON[AgentMigrateResponse](t, multiRaw)
	if !multiRes.Changed {
		t.Fatalf("expected changed=true for multi-repo migration")
	}
	if len(multiRes.Layers) != 1 || multiRes.Layers[0].LayerID != "frontend" {
		t.Fatalf("expected 1 distinct extra layer result (frontend), got %+v", multiRes.Layers)
	}
	if _, err := os.Stat(filepath.Join(rootDir, ".agent", "memory.md")); err != nil {
		t.Fatalf("expected root .agent/memory.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(layerDir, ".agent", "memory.md")); err != nil {
		t.Fatalf("expected frontend layer .agent/memory.md: %v", err)
	}

	// Case C: Protected layer path (.git/hooks) returns 403 Forbidden.
	protectedDir := filepath.Join(rootDir, ".git", "hooks")
	if err := os.MkdirAll(protectedDir, 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	injectProtectedLayerForTest(t, env, multiWS.ID, config.LayerConfig{
		ID:   "protected-git",
		Name: "Protected Git",
		Role: "other",
		Path: protectedDir,
	})
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+multiWS.ID+"/agent/migrate", map[string]any{}, http.StatusForbidden)
}
