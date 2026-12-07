package envarch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func testSampleMCPs() []MCPServerSpec {
	return []MCPServerSpec{
		{
			ID:        "context7",
			Name:      "Context7 Docs",
			Category:  "docs",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@upstash/context7-mcp@latest"},
		},
		{
			ID:        "github",
			Name:      "GitHub MCP",
			Category:  "git",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@modelcontextprotocol/server-github"},
			Env: map[string]string{
				"GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_PERSONAL_ACCESS_TOKEN}",
			},
		},
		{
			ID:        "remote-docs",
			Name:      "Remote HTTP MCP",
			Category:  "docs",
			Transport: "http",
			URL:       "https://mcp.example.com/v1?mode=docs&format=json",
		},
	}
}

func TestMCPWriterAvailableClientTargets(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	targets := AvailableClientTargets(wsDir, homeDir)
	if len(targets) != 7 {
		t.Fatalf("expected 7 client targets, got %d", len(targets))
	}

	expected := []struct {
		id          string
		scope       string
		format      string
		safeDefault bool
		path        string
	}{
		{"agents", "workspace", "json", true, filepath.Join(wsDir, ".agent", "mcp.json")},
		{"cursor", "workspace", "json", true, filepath.Join(wsDir, ".cursor", "mcp.json")},
		{"vscode", "workspace", "json", false, filepath.Join(wsDir, ".vscode", "mcp.json")},
		{"project_mcp", "workspace", "json", false, filepath.Join(wsDir, ".mcp.json")},
		{"antigravity", "user", "json", false, filepath.Join(homeDir, ".gemini", "antigravity", "mcp_config.json")},
		{"gemini_cli", "user", "json", false, filepath.Join(homeDir, ".gemini", "settings.json")},
		{"codex", "user", "toml", false, filepath.Join(homeDir, ".codex", "config.toml")},
	}

	for i, exp := range expected {
		got := targets[i]
		if got.ID != exp.id {
			t.Errorf("target[%d].ID = %q, want %q", i, got.ID, exp.id)
		}
		if got.Scope != exp.scope {
			t.Errorf("target[%s].Scope = %q, want %q", got.ID, got.Scope, exp.scope)
		}
		if got.Format != exp.format {
			t.Errorf("target[%s].Format = %q, want %q", got.ID, got.Format, exp.format)
		}
		if got.SafeDefault != exp.safeDefault {
			t.Errorf("target[%s].SafeDefault = %v, want %v", got.ID, got.SafeDefault, exp.safeDefault)
		}
		if got.ConfigPath != exp.path {
			t.Errorf("target[%s].ConfigPath = %q, want %q", got.ID, got.ConfigPath, exp.path)
		}
		if got.Exists {
			t.Errorf("target[%s].Exists = true before file creation, want false", got.ID)
		}
	}

	// Create cursor and codex files and verify Exists reflects filesystem state.
	cursorPath := filepath.Join(wsDir, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cursorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cursorPath, []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte("model = \"o3\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	targetsAfter := AvailableClientTargets(wsDir, homeDir)
	for _, tgt := range targetsAfter {
		wantExists := tgt.ID == "cursor" || tgt.ID == "codex"
		if tgt.Exists != wantExists {
			t.Errorf("target[%s].Exists = %v, want %v", tgt.ID, tgt.Exists, wantExists)
		}
	}

	// Verify empty userHome resolves os.UserHomeDir() without touching disk.
	if realHome, err := os.UserHomeDir(); err == nil && realHome != "" {
		resolvedTargets := AvailableClientTargets(wsDir, "")
		for _, tgt := range resolvedTargets {
			if tgt.Scope == "user" && !strings.HasPrefix(tgt.ConfigPath, realHome) {
				t.Errorf("target[%s].ConfigPath = %q does not start with os.UserHomeDir() %q", tgt.ID, tgt.ConfigPath, realHome)
			}
		}
	}
}

func TestMCPWriterFreshJSONClients(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()
	mcps := testSampleMCPs()

	// Default target when targetClientIDs is empty should be ["agents"].
	defaultPlanned, err := PlanMCPConfigs(wsDir, homeDir, nil, mcps)
	if err != nil {
		t.Fatalf("PlanMCPConfigs(nil) failed: %v", err)
	}
	if len(defaultPlanned) != 1 || defaultPlanned[0].Path != filepath.Join(wsDir, ".agent", "mcp.json") {
		t.Fatalf("expected default target agents (.agent/mcp.json), got %+v", defaultPlanned)
	}

	jsonClients := []string{"agents", "cursor", "vscode", "project_mcp", "antigravity", "gemini_cli"}
	planned, written, err := WriteMCPConfigs(wsDir, homeDir, jsonClients, mcps, false)
	if err != nil {
		t.Fatalf("WriteMCPConfigs failed: %v", err)
	}
	if len(planned) != len(jsonClients) {
		t.Fatalf("expected %d planned files, got %d", len(jsonClients), len(planned))
	}
	if len(written) != len(jsonClients) {
		t.Fatalf("expected %d written clients, got %d", len(jsonClients), len(written))
	}

	for i, cid := range jsonClients {
		if written[i] != cid {
			t.Errorf("written[%d] = %q, want %q", i, written[i], cid)
		}
		pf := planned[i]
		if pf.Action != "create" {
			t.Errorf("client %s: Action = %q, want create", cid, pf.Action)
		}
		if pf.Category != "mcp" {
			t.Errorf("client %s: Category = %q, want mcp", cid, pf.Category)
		}
		if pf.Summary == "" {
			t.Errorf("client %s: empty Summary", cid)
		}

		diskRaw, err := os.ReadFile(pf.Path)
		if err != nil {
			t.Fatalf("read written file %s: %v", pf.Path, err)
		}
		if string(diskRaw) != pf.Preview {
			t.Errorf("client %s: disk contents differ from Preview", cid)
		}

		// Ensure URL query string '&' is not HTML-escaped to \u0026.
		if strings.Contains(string(diskRaw), `\u0026`) {
			t.Errorf("client %s: JSON unexpectedly HTML-escaped '&'", cid)
		}

		var parsed map[string]any
		if err := json.Unmarshal(diskRaw, &parsed); err != nil {
			t.Fatalf("client %s: invalid JSON: %v", cid, err)
		}

		expectedRootKey := "mcpServers"
		if cid == "vscode" {
			expectedRootKey = "servers"
		}
		serversObj, ok := parsed[expectedRootKey].(map[string]any)
		if !ok {
			t.Fatalf("client %s: missing or non-object root key %q in %s", cid, expectedRootKey, string(diskRaw))
		}
		if len(serversObj) != len(mcps) {
			t.Fatalf("client %s: expected %d servers, got %d", cid, len(mcps), len(serversObj))
		}

		c7, ok := serversObj["context7"].(map[string]any)
		if !ok {
			t.Fatalf("client %s: missing context7 server", cid)
		}
		if c7["command"] != "npx" {
			t.Errorf("client %s: context7 command = %v, want npx", cid, c7["command"])
		}
		if cid == "vscode" {
			if c7["type"] != "stdio" {
				t.Errorf("vscode context7 type = %v, want stdio", c7["type"])
			}
		} else {
			if _, hasType := c7["type"]; hasType {
				t.Errorf("client %s: unexpected type field on stdio server", cid)
			}
		}

		gh, ok := serversObj["github"].(map[string]any)
		if !ok {
			t.Fatalf("client %s: missing github server", cid)
		}
		envObj, ok := gh["env"].(map[string]any)
		if !ok || envObj["GITHUB_PERSONAL_ACCESS_TOKEN"] != "${GITHUB_PERSONAL_ACCESS_TOKEN}" {
			t.Errorf("client %s: unexpected github env: %#v", cid, gh["env"])
		}

		remote, ok := serversObj["remote-docs"].(map[string]any)
		if !ok {
			t.Fatalf("client %s: missing remote-docs server", cid)
		}
		if remote["type"] != "http" || remote["url"] != "https://mcp.example.com/v1?mode=docs&format=json" {
			t.Errorf("client %s: unexpected remote-docs entry: %#v", cid, remote)
		}
	}
}

func TestMCPWriterMergeGeminiSettingsPreservesAllKeys(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	settingsPath := filepath.Join(homeDir, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}

	originalSettings := `{
  "theme": "GitHub Dark",
  "model": "gemini-2.5-pro",
  "maxTokens": 8192,
  "ui": {
    "hideTips": true
  },
  "mcpServers": {
    "existing-sqlite": {
      "command": "uvx",
      "args": ["mcp-server-sqlite", "--db-path", "/tmp/app.db"]
    },
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "trust": true,
      "env": {
        "GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_super_secret_user_token",
        "CUSTOM_FLAG": "keep-me"
      }
    }
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(originalSettings), 0o600); err != nil {
		t.Fatal(err)
	}

	mcps := []MCPServerSpec{
		{
			ID:        "context7",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@upstash/context7-mcp@latest"},
		},
		{
			ID:        "github",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@modelcontextprotocol/server-github"},
			Env: map[string]string{
				"GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_PERSONAL_ACCESS_TOKEN}",
			},
		},
	}

	planned, written, err := WriteMCPConfigs(wsDir, homeDir, []string{"gemini_cli"}, mcps, false)
	if err != nil {
		t.Fatalf("WriteMCPConfigs(gemini_cli) failed: %v", err)
	}
	if len(planned) != 1 || planned[0].Action != "merge" {
		t.Fatalf("expected 1 merge planned file, got %+v", planned)
	}
	if len(written) != 1 || written[0] != "gemini_cli" {
		t.Fatalf("expected written=[gemini_cli], got %v", written)
	}

	// Verify one-time backup was created with original content.
	backupPath := settingsPath + ".zenit-bak"
	backupRaw, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("expected one-time backup at %s: %v", backupPath, err)
	}
	if string(backupRaw) != originalSettings {
		t.Errorf("backup content does not match original settings.json")
	}

	mergedRaw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	dec := json.NewDecoder(strings.NewReader(string(mergedRaw)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		t.Fatalf("merged settings.json invalid JSON: %v", err)
	}

	// All existing top-level keys must be preserved 100%.
	if root["theme"] != "GitHub Dark" {
		t.Errorf("theme = %v, want GitHub Dark", root["theme"])
	}
	if root["model"] != "gemini-2.5-pro" {
		t.Errorf("model = %v, want gemini-2.5-pro", root["model"])
	}
	if num, ok := root["maxTokens"].(json.Number); !ok || num.String() != "8192" {
		t.Errorf("maxTokens = %#v, want 8192", root["maxTokens"])
	}
	uiObj, ok := root["ui"].(map[string]any)
	if !ok || uiObj["hideTips"] != true {
		t.Errorf("ui = %#v, want {hideTips: true}", root["ui"])
	}

	servers, ok := root["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers missing or invalid")
	}

	// Third-party server preserved 100%.
	sqlite, ok := servers["existing-sqlite"].(map[string]any)
	if !ok || sqlite["command"] != "uvx" {
		t.Errorf("existing-sqlite was not preserved: %#v", sqlite)
	}

	// New server added.
	if _, ok := servers["context7"].(map[string]any); !ok {
		t.Errorf("context7 was not added to mcpServers")
	}

	// Existing user token and extra fields on github server preserved.
	gh, ok := servers["github"].(map[string]any)
	if !ok {
		t.Fatalf("github server missing")
	}
	if gh["trust"] != true {
		t.Errorf("github.trust = %v, want true", gh["trust"])
	}
	ghEnv, ok := gh["env"].(map[string]any)
	if !ok {
		t.Fatalf("github.env missing")
	}
	if ghEnv["GITHUB_PERSONAL_ACCESS_TOKEN"] != "ghp_super_secret_user_token" {
		t.Errorf("existing real user token was overwritten: %v", ghEnv["GITHUB_PERSONAL_ACCESS_TOKEN"])
	}
	if ghEnv["CUSTOM_FLAG"] != "keep-me" {
		t.Errorf("existing CUSTOM_FLAG was lost: %v", ghEnv["CUSTOM_FLAG"])
	}

	// Second write must NOT overwrite the one-time .zenit-bak backup.
	mcps2 := append(mcps, MCPServerSpec{
		ID:        "playwright",
		Transport: "stdio",
		Command:   "npx",
		Args:      []string{"-y", "@playwright/mcp@latest"},
	})
	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"gemini_cli"}, mcps2, false); err != nil {
		t.Fatalf("second WriteMCPConfigs failed: %v", err)
	}
	backupAfterSecond, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(backupAfterSecond) != originalSettings {
		t.Errorf("one-time backup was overwritten on second merge")
	}
}

func TestMCPWriterCodexTOMLMergeAndIdempotency(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o700); err != nil {
		t.Fatal(err)
	}

	originalTOML := `# User Codex configuration
model = "o3"
approval_policy = "on-request"

[mcp_servers.user-private]
command = "/usr/local/bin/my-mcp"
args = ["--stdio"]

[profiles.fast]
model = "o4-mini"
`
	if err := os.WriteFile(codexPath, []byte(originalTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	mcps := []MCPServerSpec{
		{
			ID:        "github",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@modelcontextprotocol/server-github"},
			Env: map[string]string{
				"GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_PERSONAL_ACCESS_TOKEN}",
			},
		},
		{
			ID:        "zenit.docs",
			Transport: "http",
			URL:       "https://docs.example.com/mcp",
		},
	}

	// First merge.
	planned1, written1, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex"}, mcps, false)
	if err != nil {
		t.Fatalf("first WriteMCPConfigs(codex) failed: %v", err)
	}
	if len(planned1) != 1 || planned1[0].Action != "merge" || len(written1) != 1 || written1[0] != "codex" {
		t.Fatalf("unexpected first codex result: planned=%+v written=%v", planned1, written1)
	}

	afterFirst, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	firstContent := string(afterFirst)

	// Verify user TOML lines remain untouched.
	for _, mustKeep := range []string{
		`# User Codex configuration`,
		`model = "o3"`,
		`approval_policy = "on-request"`,
		`[mcp_servers.user-private]`,
		`command = "/usr/local/bin/my-mcp"`,
		`[profiles.fast]`,
		`model = "o4-mini"`,
	} {
		if !strings.Contains(firstContent, mustKeep) {
			t.Errorf("user TOML line %q missing after merge:\n%s", mustKeep, firstContent)
		}
	}

	// Verify managed markers and generated blocks.
	if strings.Count(firstContent, codexMCPBeginMarker) != 1 || strings.Count(firstContent, codexMCPEndMarker) != 1 {
		t.Errorf("expected exactly 1 begin/end marker pair:\n%s", firstContent)
	}
	for _, mustHave := range []string{
		`[mcp_servers.github]`,
		`command = "npx"`,
		`args = ["-y", "@modelcontextprotocol/server-github"]`,
		`[mcp_servers.github.env]`,
		`GITHUB_PERSONAL_ACCESS_TOKEN = "${GITHUB_PERSONAL_ACCESS_TOKEN}"`,
		`[mcp_servers."zenit.docs"]`,
		`url = "https://docs.example.com/mcp"`,
	} {
		if !strings.Contains(firstContent, mustHave) {
			t.Errorf("expected managed TOML snippet %q missing:\n%s", mustHave, firstContent)
		}
	}

	// Second merge with identical MCPs must be 100% idempotent (byte-for-byte identical).
	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex"}, mcps, false); err != nil {
		t.Fatalf("second WriteMCPConfigs(codex) failed: %v", err)
	}
	afterSecond, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterSecond) != firstContent {
		t.Errorf("Codex TOML merge is not idempotent!\n--- FIRST ---\n%s\n--- SECOND ---\n%s", firstContent, string(afterSecond))
	}
	if strings.Count(string(afterSecond), `[mcp_servers.github]`) != 1 {
		t.Errorf("duplicate [mcp_servers.github] block detected:\n%s", string(afterSecond))
	}

	// User content placed AFTER the end marker must also survive an update!
	withTrailingUser := string(afterSecond) + "\n[notice]\nseen_intro = true\n"
	if err := os.WriteFile(codexPath, []byte(withTrailingUser), 0o600); err != nil {
		t.Fatal(err)
	}

	updatedMCPs := []MCPServerSpec{
		{
			ID:        "context7",
			Transport: "stdio",
			Command:   "npx",
			Args:      []string{"-y", "@upstash/context7-mcp@latest"},
		},
	}
	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex"}, updatedMCPs, false); err != nil {
		t.Fatalf("third WriteMCPConfigs(codex) failed: %v", err)
	}
	afterThird, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	thirdContent := string(afterThird)
	if !strings.Contains(thirdContent, "[mcp_servers.context7]") {
		t.Errorf("expected updated context7 block:\n%s", thirdContent)
	}
	if strings.Contains(thirdContent, "[mcp_servers.github]") {
		t.Errorf("old managed github block should have been replaced:\n%s", thirdContent)
	}
	if !strings.Contains(thirdContent, "[mcp_servers.user-private]") || !strings.Contains(thirdContent, "[notice]\nseen_intro = true") {
		t.Errorf("user TOML before/after markers was not preserved:\n%s", thirdContent)
	}

	// Verify one-time backup kept original pre-Zenit TOML.
	backupRaw, err := os.ReadFile(codexPath + ".zenit-bak")
	if err != nil {
		t.Fatalf("expected codex backup: %v", err)
	}
	if string(backupRaw) != originalTOML {
		t.Errorf("codex backup content mismatch")
	}

	// Malformed marker block should fail safely rather than corrupting user config.
	brokenTOML := "model = \"o3\"\n# BEGIN ZENIT-OPS MCP\n[mcp_servers.broken]\n"
	if err := os.WriteFile(codexPath, []byte(brokenTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	if pf, err := PlanMCPConfigs(wsDir, homeDir, []string{"codex"}, updatedMCPs); err != nil || len(pf) != 1 || pf[0].Action != "skip" || pf[0].Error == "" {
		t.Errorf("expected codex to be skipped with an error for a malformed marker block, got %+v %v", pf, err)
	}
}

func TestMCPWriterCodexTOMLNoDuplicateExternalTables(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o700); err != nil {
		t.Fatal(err)
	}

	existingTOML := `model = "o3"

[mcp_servers.github] # user-configured github server
command = "/usr/local/bin/custom-github-mcp"
args = ["--stdio"]

[mcp_servers."zenit.docs"]
url = "https://custom.internal/mcp"

[mcp_servers]
inline-srv = { command = "my-inline-mcp" }
`
	if err := os.WriteFile(codexPath, []byte(existingTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	mcps := []MCPServerSpec{
		{ID: "github", Transport: "stdio", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}},
		{ID: "zenit.docs", Transport: "http", URL: "https://docs.example.com/mcp"},
		{ID: "inline-srv", Transport: "stdio", Command: "npx", Args: []string{"-y", "inline-srv"}},
		{ID: "context7", Transport: "stdio", Command: "npx", Args: []string{"-y", "@upstash/context7-mcp"}},
	}

	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex"}, mcps, false); err != nil {
		t.Fatalf("first WriteMCPConfigs(codex) failed: %v", err)
	}
	raw1, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	got1 := string(raw1)

	// External sections must never be duplicated in the Zenit Ops managed block.
	if c := strings.Count(got1, "[mcp_servers.github]"); c != 1 {
		t.Errorf("expected exactly 1 [mcp_servers.github] header, got %d:\n%s", c, got1)
	}
	if c := strings.Count(got1, `[mcp_servers."zenit.docs"]`); c != 1 {
		t.Errorf("expected exactly 1 [mcp_servers.\"zenit.docs\"] header, got %d:\n%s", c, got1)
	}
	if strings.Contains(got1, "[mcp_servers.inline-srv]") {
		t.Errorf("did not expect duplicate [mcp_servers.inline-srv] when defined under [mcp_servers]:\n%s", got1)
	}
	// Non-conflicting server must still be written inside the managed block.
	if c := strings.Count(got1, "[mcp_servers.context7]"); c != 1 {
		t.Errorf("expected 1 [mcp_servers.context7] header, got %d:\n%s", c, got1)
	}
	// User's original custom command must remain intact.
	if !strings.Contains(got1, `command = "/usr/local/bin/custom-github-mcp"`) {
		t.Errorf("user custom github command was lost:\n%s", got1)
	}

	// Second run must be 100% idempotent.
	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex"}, mcps, false); err != nil {
		t.Fatalf("second WriteMCPConfigs(codex) failed: %v", err)
	}
	raw2, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw2) != got1 {
		t.Errorf("Codex merge with external conflicts not idempotent:\n--- 1 ---\n%s\n--- 2 ---\n%s", got1, string(raw2))
	}
}

func TestMCPWriterDryRunWritesZeroFiles(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	allClients := []string{"agents", "cursor", "vscode", "project_mcp", "antigravity", "gemini_cli", "codex"}
	planned, written, err := WriteMCPConfigs(wsDir, homeDir, allClients, testSampleMCPs(), true)
	if err != nil {
		t.Fatalf("WriteMCPConfigs(dryRun=true) failed: %v", err)
	}
	if len(planned) != len(allClients) {
		t.Fatalf("expected %d planned files, got %d", len(allClients), len(planned))
	}
	if written != nil {
		t.Fatalf("expected nil written clients in dryRun, got %v", written)
	}

	for _, pf := range planned {
		if pf.Preview == "" {
			t.Errorf("planned file %s has empty Preview", pf.Path)
		}
		if _, err := os.Stat(pf.Path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("dryRun created unexpected file at %s", pf.Path)
		}
	}

	wsEntries, err := os.ReadDir(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wsEntries) != 0 {
		t.Errorf("dryRun created unexpected workspace entries: %v", wsEntries)
	}
	homeEntries, err := os.ReadDir(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(homeEntries) != 0 {
		t.Errorf("dryRun created unexpected user home entries: %v", homeEntries)
	}
}

func TestMCPWriterClaudeProtectionAndValidation(t *testing.T) {
	wsDir := t.TempDir()
	homeDir := t.TempDir()

	// Seed protected Claude files inside workspace.
	claudeDir := filepath.Join(wsDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeSettingsPath := filepath.Join(claudeDir, "settings.json")
	claudeSettingsOrig := `{"permissions":{"allow":["Read"]}}`
	if err := os.WriteFile(claudeSettingsPath, []byte(claudeSettingsOrig), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeMDPath := filepath.Join(wsDir, "CLAUDE.md")
	claudeMDOrig := "# Strictly Protected Claude Instructions\nDo not modify.\n"
	if err := os.WriteFile(claudeMDPath, []byte(claudeMDOrig), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write all workspace targets including project_mcp (.mcp.json).
	wsClients := []string{"agents", "cursor", "vscode", "project_mcp"}
	_, written, err := WriteMCPConfigs(wsDir, homeDir, wsClients, testSampleMCPs(), false)
	if err != nil {
		t.Fatalf("WriteMCPConfigs for workspace clients failed: %v", err)
	}
	if len(written) != len(wsClients) {
		t.Fatalf("expected %d written clients, got %d", len(wsClients), len(written))
	}

	// Verify .claude/settings.json and CLAUDE.md are completely untouched.
	gotClaudeSettings, err := os.ReadFile(claudeSettingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotClaudeSettings) != claudeSettingsOrig {
		t.Errorf(".claude/settings.json was modified!")
	}
	gotClaudeMD, err := os.ReadFile(claudeMDPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotClaudeMD) != claudeMDOrig {
		t.Errorf("CLAUDE.md was modified!")
	}

	// Verify targeting any path inside .git/ is immediately refused with config.ErrProtectedPath.
	gitDir := filepath.Join(wsDir, ".git")
	if _, err := PlanMCPConfigs(gitDir, homeDir, []string{"agents"}, testSampleMCPs()); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected config.ErrProtectedPath when workspacePath is inside .git, got: %v", err)
	}
	if _, _, err := WriteMCPConfigs(gitDir, homeDir, []string{"project_mcp"}, testSampleMCPs(), false); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected config.ErrProtectedPath on WriteMCPConfigs inside .git, got: %v", err)
	}

	// Verify protected client IDs (claude & secret paths) are immediately refused with config.ErrProtectedPath.
	for _, badID := range []string{"claude", "claude_code", ".git/config", ".env"} {
		if _, err := PlanMCPConfigs(wsDir, homeDir, []string{badID}, testSampleMCPs()); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("client ID %q: expected config.ErrProtectedPath, got: %v", badID, err)
		}
	}

	// Verify unknown client ID and empty MCP ID return errors.
	if _, err := PlanMCPConfigs(wsDir, homeDir, []string{"nonexistent_client"}, testSampleMCPs()); err == nil {
		t.Errorf("expected error for unknown client target, got nil")
	}
	if _, err := PlanMCPConfigs(wsDir, homeDir, []string{"agents"}, []MCPServerSpec{{ID: "  ", Command: "npx"}}); err == nil {
		t.Errorf("expected error for empty MCP spec ID, got nil")
	}

	// Verify corrupt existing JSON file fails cleanly without overwriting.
	corruptPath := filepath.Join(wsDir, ".cursor", "mcp.json")
	corruptContent := `{not valid json`
	if err := os.WriteFile(corruptPath, []byte(corruptContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if pf, written, err := WriteMCPConfigs(wsDir, homeDir, []string{"cursor"}, testSampleMCPs(), false); err != nil || len(written) != 0 || len(pf) != 1 || pf[0].Error == "" {
		t.Errorf("expected cursor to be skipped with an error for corrupt JSON, got %+v %v %v", pf, written, err)
	}
	stillCorrupt, err := os.ReadFile(corruptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stillCorrupt) != corruptContent {
		t.Errorf("corrupt existing JSON file should not have been overwritten")
	}
}

func TestWriteMCPConfigsKeepsUserScopeDotfileSymlink(t *testing.T) {
	wsDir, homeDir, dotfiles := t.TempDir(), t.TempDir(), t.TempDir()
	real := filepath.Join(dotfiles, "gemini-settings.json")
	if err := os.WriteFile(real, []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(homeDir, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, _, err := WriteMCPConfigs(wsDir, homeDir, []string{"gemini_cli"}, testSampleMCPs(), false); err != nil {
		t.Fatalf("WriteMCPConfigs: %v", err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("dotfile symlink was replaced by a regular file: %v", err)
	}
	if raw, _ := os.ReadFile(real); !strings.Contains(string(raw), "mcpServers") || !strings.Contains(string(raw), "dark") {
		t.Fatalf("symlink target not updated: %s", raw)
	}
}

func TestMCPWriterCodexTOMLRootLevelMCPServers(t *testing.T) {
	mcps := []MCPServerSpec{
		{ID: "github", Transport: "stdio", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}},
		{ID: "context7", Transport: "stdio", Command: "npx", Args: []string{"-y", "@upstash/context7-mcp"}},
	}

	dotted := "model = \"o3\"\nmcp_servers.github.command = \"/usr/local/bin/gh-mcp\"\n\n[profiles.fast]\nmodel = \"o4-mini\"\n"
	got, err := mcpMergeCodexTOML(dotted, mcps)
	if err != nil {
		t.Fatalf("merge with root dotted mcp_servers keys: %v", err)
	}
	if strings.Contains(got, "[mcp_servers.github]") {
		t.Errorf("redefined github server already set via root dotted keys (invalid TOML):\n%s", got)
	}
	if !strings.Contains(got, "[mcp_servers.context7]") {
		t.Errorf("non-conflicting server missing:\n%s", got)
	}

	inline := "mcp_servers = { github = { command = \"/usr/local/bin/gh-mcp\" } }\n"
	if got, err := mcpMergeCodexTOML(inline, mcps); err == nil {
		t.Errorf("appending [mcp_servers.*] tables to an inline mcp_servers table yields invalid TOML, want error:\n%s", got)
	}
}

func TestMCPWriterJSONRejectsTrailingContent(t *testing.T) {
	for _, existing := range []string{
		"{\"theme\":\"dark\"}\n// keep: previous mcpServers block\n",
		"{\"theme\":\"dark\"}\n{\"mcpServers\":{\"mine\":{\"command\":\"x\"}}}\n",
	} {
		if got, err := mcpMergeJSONConfig([]byte(existing), "gemini_cli", testSampleMCPs()); err == nil {
			t.Errorf("content after the top-level JSON value was silently dropped:\n%s", got)
		}
	}
	if _, err := mcpMergeJSONConfig([]byte("{\"theme\":\"dark\"}\n\n"), "gemini_cli", testSampleMCPs()); err != nil {
		t.Errorf("trailing whitespace must still merge: %v", err)
	}
}

// An unmergeable client config is reported on that client only; the other clients are still written.
func TestWriteMCPConfigsSkipsUnmergeableClient(t *testing.T) {
	wsDir, homeDir := t.TempDir(), t.TempDir()
	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	geminiPath := filepath.Join(homeDir, ".gemini", "settings.json")
	inline := "mcp_servers = { github = { command = \"x\" } }\n"
	trailing := "{\"theme\":\"dark\"}\n// mine\n"
	for p, c := range map[string]string{codexPath: inline, geminiPath: trailing} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	planned, written, err := WriteMCPConfigs(wsDir, homeDir, []string{"codex", "gemini_cli", "cursor"}, testSampleMCPs(), false)
	if err != nil {
		t.Fatalf("WriteMCPConfigs: %v", err)
	}
	if len(written) != 1 || written[0] != "cursor" {
		t.Fatalf("written = %v, want [cursor]", written)
	}
	for _, pf := range planned {
		switch pf.Path {
		case codexPath:
			if pf.Action != "skip" || !strings.Contains(pf.Error, "[mcp_servers.<name>]") || !strings.Contains(pf.Error, codexPath) {
				t.Errorf("codex: %+v", pf)
			}
		case geminiPath:
			if pf.Action != "skip" || !strings.Contains(pf.Error, "Kommentare entfernen") {
				t.Errorf("gemini: %+v", pf)
			}
		}
	}
	if got, _ := os.ReadFile(codexPath); string(got) != inline {
		t.Errorf("codex config modified:\n%s", got)
	}
	if got, _ := os.ReadFile(geminiPath); string(got) != trailing {
		t.Errorf("gemini config modified:\n%s", got)
	}
}
