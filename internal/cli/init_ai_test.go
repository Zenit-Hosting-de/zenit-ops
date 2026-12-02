package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createAngularGoFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	files := map[string]string{
		"frontend/package.json": `{
  "name": "zenit-portal-web",
  "scripts": {
    "start": "ng serve",
    "build": "ng build",
    "test": "ng test"
  },
  "dependencies": {
    "@angular/core": "^22.0.0",
    "@zenit-hosting/zenit-ui": "^1.4.0"
  },
  "devDependencies": {
    "typescript": "^5.8.0"
  }
}`,
		"backend/go.mod": "module example.com/zenit-portal\n\ngo 1.24.0\n\nrequire github.com/jackc/pgx/v5 v5.7.0\n",
		"backend/cmd/api/main.go": `package main

import "fmt"

func main() {
	fmt.Println("zenit-portal api")
}
`,
		"CLAUDE.md":             "# Private Claude Notes\nNEVER TOUCH THIS FILE\n",
		".claude/settings.json": `{"protected":true,"note":"untouched"}` + "\n",
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	return root
}

func assertClaudeUntouched(t *testing.T, repo string) {
	t.Helper()
	claudeMD, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || string(claudeMD) != "# Private Claude Notes\nNEVER TOUCH THIS FILE\n" {
		t.Fatalf("CLAUDE.md was modified: %q (err=%v)", string(claudeMD), err)
	}
	claudeSettings, err := os.ReadFile(filepath.Join(repo, ".claude", "settings.json"))
	if err != nil || string(claudeSettings) != "{\"protected\":true,\"note\":\"untouched\"}\n" {
		t.Fatalf(".claude/settings.json was modified: %q (err=%v)", string(claudeSettings), err)
	}
}

func TestRun_InitAI_AngularGoWithHookAndClaudeProtection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := createAngularGoFixture(t)
	dataDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"init-ai", repo, "--hook"}, &stdout, &stderr, "0.12.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("init-ai failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops AI-Umgebung initialisiert:",
		"Projekt-Typ:",
		"Angular",
		"Go",
		"Ausgewählte MCP-Server",
		"zenit-ops",
		"angular-cli",
		"Ziel-Clients:      agents, cursor",
		"AI-Readiness Score:",
		"100/100 (Note A)",
		"Agent-Layout:      .agent/",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("init-ai output missing %q:\n%s", want, out)
		}
	}

	// Verify generated artifacts exist
	for _, rel := range []string{
		".agent/AGENTS.md",
		".agent/CONTRACTS.md",
		".agent/HANDOFF.md",
		".agent/memory.md",
		".agent/mcp.json",
		".cursor/mcp.json",
		".agentignore",
		".zenit-graph/graph.json",
		".zenit-graph/GRAPH_REPORT.md",
		".zenit-graph/refresh-hook.sh",
		".git/hooks/post-commit",
	} {
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected %s to exist after init-ai: %v", rel, err)
		}
	}

	// Verify stack-tailored rules and subagents were scaffolded
	ruleEntries, err := os.ReadDir(filepath.Join(repo, ".agent", "rules"))
	if err != nil || len(ruleEntries) == 0 {
		t.Fatalf("expected rules in .agent/rules/, got err=%v count=%d", err, len(ruleEntries))
	}
	agentEntries, err := os.ReadDir(filepath.Join(repo, ".agent", "agents"))
	if err != nil || len(agentEntries) == 0 {
		t.Fatalf("expected subagents in .agent/agents/, got err=%v count=%d", err, len(agentEntries))
	}

	// Verify .agent/mcp.json and .cursor/mcp.json are valid JSON containing expected servers
	for _, mcpRel := range []string{".agent/mcp.json", ".cursor/mcp.json"} {
		raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(mcpRel)))
		if err != nil {
			t.Fatalf("read %s: %v", mcpRel, err)
		}
		var parsed struct {
			MCPServers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("invalid JSON in %s: %v\n%s", mcpRel, err, string(raw))
		}
		for _, wantServer := range []string{"zenit-ops", "angular-cli", "postgres"} {
			if _, ok := parsed.MCPServers[wantServer]; !ok {
				t.Fatalf("%s missing expected MCP server %q: %+v", mcpRel, wantServer, parsed.MCPServers)
			}
		}
	}

	assertClaudeUntouched(t, repo)
}

func TestRun_InitAI_DryRunWritesNothing(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	repo := createAngularGoFixture(t)
	dataDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	handled, code := Run(
		[]string{"init-ai", "--dry-run", "--clients", "agents,cursor,antigravity,codex", repo, "--hook"},
		&stdout, &stderr, "0.12.0", dataDir,
	)
	if !handled || code != 0 {
		t.Fatalf("init-ai --dry-run failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"Dry-Run Vorschau",
		"Geplante Kontext-Dateien",
		"Geplante MCP-Konfigurationen",
		"keine Dateien geschrieben",
		"Agent-Layout:      .agent/",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry-run output missing %q:\n%s", want, out)
		}
	}

	// Verify NOTHING was written in repo or HOME
	for _, untouched := range []string{
		filepath.Join(repo, ".agent"),
		filepath.Join(repo, ".cursor"),
		filepath.Join(repo, ".agentignore"),
		filepath.Join(repo, ".zenit-graph"),
		filepath.Join(repo, ".git", "hooks", "post-commit"),
		filepath.Join(homeDir, ".gemini"),
		filepath.Join(homeDir, ".codex"),
	} {
		if _, err := os.Stat(untouched); !os.IsNotExist(err) {
			t.Fatalf("dry-run must not create %s (stat err=%v)", untouched, err)
		}
	}

	assertClaudeUntouched(t, repo)
}

func TestRun_InitAI_StackHintClientsAndExplicitMCPs(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	repo := t.TempDir()
	dataDir := t.TempDir()

	// Empty repo configured via flags BEFORE and AFTER positional path
	var stdout, stderr bytes.Buffer
	handled, code := Run(
		[]string{
			"init-ai",
			"--stack", "angular,go,postgres",
			"--hint", "Mandantenfähiges Hosting-Portal mit Angular und Go API",
			"--dev-url=http://127.0.0.1:4201",
			repo,
			"--clients=agents,vscode,project_mcp,antigravity,gemini_cli,codex",
			"--mcps", "zenit-ops,context7",
		},
		&stdout, &stderr, "0.12.0", dataDir,
	)
	if !handled || code != 0 {
		t.Fatalf("init-ai custom flags failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"http://127.0.0.1:4201",
		"Ausgewählte MCP-Server (2):",
		"zenit-ops",
		"context7",
		"agents, vscode, project_mcp, antigravity, gemini_cli, codex",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("init-ai custom output missing %q:\n%s", want, out)
		}
	}

	// Verify every requested client config file was written
	expectedFiles := []string{
		filepath.Join(repo, ".agent", "mcp.json"),
		filepath.Join(repo, ".vscode", "mcp.json"),
		filepath.Join(repo, ".mcp.json"),
		filepath.Join(homeDir, ".gemini", "antigravity", "mcp_config.json"),
		filepath.Join(homeDir, ".gemini", "settings.json"),
		filepath.Join(homeDir, ".codex", "config.toml"),
	}
	for _, path := range expectedFiles {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected MCP client config %s to exist: %v", path, err)
		}
	}

	// Verify .vscode/mcp.json uses "servers" with type: "stdio" and ONLY the 2 explicit MCPs
	vscodeRaw, err := os.ReadFile(filepath.Join(repo, ".vscode", "mcp.json"))
	if err != nil {
		t.Fatalf("read .vscode/mcp.json: %v", err)
	}
	var vscodeCfg struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal(vscodeRaw, &vscodeCfg); err != nil {
		t.Fatalf("parse .vscode/mcp.json: %v\n%s", err, string(vscodeRaw))
	}
	if len(vscodeCfg.Servers) != 2 {
		t.Fatalf("expected exactly 2 servers in .vscode/mcp.json, got %d: %+v", len(vscodeCfg.Servers), vscodeCfg.Servers)
	}
	if vscodeCfg.Servers["zenit-ops"]["type"] != "stdio" || vscodeCfg.Servers["context7"]["type"] != "stdio" {
		t.Fatalf("expected type=stdio in .vscode/mcp.json: %+v", vscodeCfg.Servers)
	}

	// Verify Codex TOML contains Zenit Ops markers and explicit servers
	codexRaw, err := os.ReadFile(filepath.Join(homeDir, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read ~/.codex/config.toml: %v", err)
	}
	codexText := string(codexRaw)
	if !strings.Contains(codexText, "# BEGIN ZENIT-OPS MCP") || !strings.Contains(codexText, "[mcp_servers.zenit-ops]") || !strings.Contains(codexText, "[mcp_servers.context7]") {
		t.Fatalf("unexpected codex config.toml:\n%s", codexText)
	}

	// Verify .claude was never created
	if _, err := os.Stat(filepath.Join(repo, ".claude")); !os.IsNotExist(err) {
		t.Fatalf(".claude must never be created by init-ai")
	}
}

func TestRun_InitAI_ValidationAndHelp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	dataDir := t.TempDir()

	// --help returns 0
	var helpOut, helpErr bytes.Buffer
	handled, code := Run([]string{"init-ai", "--help"}, &helpOut, &helpErr, "0.12.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops init-ai") {
		t.Fatalf("init-ai --help failed: handled=%v code=%d out=%q err=%q", handled, code, helpOut.String(), helpErr.String())
	}

	// Main help documents init-ai and migrate-agent
	var mainHelpOut, mainHelpErr bytes.Buffer
	handled, code = Run([]string{"help"}, &mainHelpOut, &mainHelpErr, "0.12.0", dataDir)
	if !handled || code != 0 || !strings.Contains(mainHelpOut.String(), "zenit-ops init-ai") || !strings.Contains(mainHelpOut.String(), "zenit-ops migrate-agent") {
		t.Fatalf("help output missing init-ai/migrate-agent: handled=%v code=%d out=%q", handled, code, mainHelpOut.String())
	}

	// Protected Claude client target rejected with exit 2
	var claudeOut, claudeErr bytes.Buffer
	handled, code = Run([]string{"init-ai", repo, "--clients", "claude-code"}, &claudeOut, &claudeErr, "0.12.0", dataDir)
	if !handled || code != 2 || !strings.Contains(claudeErr.String(), "gesperrt") {
		t.Fatalf("expected exit 2 for protected claude client, got handled=%v code=%d stderr=%q", handled, code, claudeErr.String())
	}

	// Unknown client rejected with exit 2
	var badClientOut, badClientErr bytes.Buffer
	handled, code = Run([]string{"init-ai", repo, "--clients", "unknown_ide"}, &badClientOut, &badClientErr, "0.12.0", dataDir)
	if !handled || code != 2 || !strings.Contains(badClientErr.String(), "unbekannter MCP-Client") {
		t.Fatalf("expected exit 2 for unknown client, got handled=%v code=%d stderr=%q", handled, code, badClientErr.String())
	}

	// Unknown MCP server rejected with exit 2
	var badMCPOut, badMCPErr bytes.Buffer
	handled, code = Run([]string{"init-ai", repo, "--mcps", "nonexistent-mcp"}, &badMCPOut, &badMCPErr, "0.12.0", dataDir)
	if !handled || code != 2 || !strings.Contains(badMCPErr.String(), "unbekannter MCP-Server") {
		t.Fatalf("expected exit 2 for unknown MCP server, got handled=%v code=%d stderr=%q", handled, code, badMCPErr.String())
	}

	// Protected .git directory target rejected with exit 1
	gitDir := filepath.Join(t.TempDir(), ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	var protOut, protErr bytes.Buffer
	handled, code = Run([]string{"init-ai", gitDir}, &protOut, &protErr, "0.12.0", dataDir)
	if !handled || code != 1 || protErr.Len() == 0 {
		t.Fatalf("expected exit 1 for protected .git target dir, got handled=%v code=%d stderr=%q", handled, code, protErr.String())
	}
}
