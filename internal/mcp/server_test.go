package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestCatalogAndBuildInfo(t *testing.T) {
	catalog := Catalog()
	if len(catalog) != 96 {
		t.Fatalf("expected 96 tools in catalog, got %d", len(catalog))
	}

	expectedTools := map[string]string{
		"zenit_graph_query":            "Code-Graph",
		"zenit_graph_path":             "Code-Graph",
		"zenit_graph_explain":          "Code-Graph",
		"zenit_graph_report":           "Code-Graph",
		"zenit_graph_impact":           "Code-Graph",
		"zenit_graph_diff_impact":      "Code-Graph",
		"zenit_graph_context_pack":     "Code-Graph",
		"zenit_graph_analytics":        "Code-Graph",
		"zenit_graph_symbol":           "Code-Graph",
		"zenit_graph_hotspots":         "Code-Graph",
		"zenit_graph_subgraph":         "Code-Graph",
		"zenit_graph_arch_check":       "Code-Graph",
		"zenit_graph_communities":      "Code-Graph",
		"zenit_graph_history":          "Code-Graph",
		"zenit_graph_export":           "Code-Graph",
		"zenit_graph_gql":              "Code-Graph",
		"zenit_graph_contracts":        "Code-Graph",
		"zenit_graph_plan":             "Code-Graph",
		"zenit_graph_alerts":           "Code-Graph",
		"zenit_graph_callchain":        "Code-Graph",
		"zenit_graph_similar":          "Code-Graph",
		"zenit_graph_git_diff":         "Code-Graph",
		"zenit_graph_refactor_preview": "Code-Graph",
		"zenit_graph_benchmark":        "Code-Graph",
		"zenit_graph_brief":            "Code-Graph",
		"zenit_graph_api_connections":  "Code-Graph",
		"zenit_graph_federated":        "Code-Graph",
		"zenit_memory_search":          "Langzeit-Speicher",
		"zenit_memory_save":            "Langzeit-Speicher",
		"zenit_handoff_latest":         "Handoff",
		"zenit_tasks_list":             "Task-Board",
		"zenit_task_update":            "Task-Board",
		"zenit_browser_navigate":       "Browser & QA",
		"zenit_browser_dom":            "Browser & QA",
		"zenit_browser_click":          "Browser & QA",
		"zenit_browser_type":           "Browser & QA",
		"zenit_browser_eval":           "Browser & QA",
		"zenit_browser_screenshot":     "Browser & QA",
		"zenit_browser_console":        "Browser & QA",
		"zenit_browser_test":           "Browser & QA",
		"zenit_env_analyze":            "KI-Umgebung",
		"zenit_env_status":             "KI-Umgebung",
		"zenit_migrate_agent":          "KI-Umgebung",
		"zenit_service_list":           "DevStack",
		"zenit_service_logs":           "DevStack",
		"zenit_worktree_list":          "Git-Worktrees",
		"zenit_worktree_create":        "Git-Worktrees",
		"zenit_worktree_manage":        "Git-Worktrees",
		"zenit_env_check":              "Secret-Hygiene",
		"zenit_api_routes":             "API-Studio",
		"zenit_api_request":            "API-Studio",
		"zenit_browser_audit":          "Browser-QA",
		"zenit_agents_list":            "Orchestrierung",
		"zenit_subagent_spawn":         "Orchestrierung",
		"zenit_subagent_status":        "Orchestrierung",
		"zenit_subagent_result":        "Orchestrierung",
		"zenit_subagent_cancel":        "Orchestrierung",
		"zenit_pipeline_start":         "Orchestrierung",
		"zenit_pipeline_status":        "Orchestrierung",
		"zenit_pipeline_approve":       "Orchestrierung",
		"zenit_pipeline_respond":       "Orchestrierung",
		"zenit_pipeline_retry":         "Orchestrierung",
		"zenit_pipeline_create_prs":    "Orchestrierung",
		"zenit_pipeline_artifacts":     "Orchestrierung",
		"zenit_subagents_manage":       "Orchestrierung",
		"zenit_forge_instances":        "GitHub & GitLab",
		"zenit_forge_issues":           "GitHub & GitLab",
		"zenit_forge_prs":              "GitHub & GitLab",
		"zenit_forge_pipelines":        "GitHub & GitLab",
		"zenit_forge_releases":         "GitHub & GitLab",
		"zenit_forge_repos":            "GitHub & GitLab",
		"zenit_forge_git_sync":         "GitHub & GitLab",
		"zenit_forge_changelog":        "GitHub & GitLab",
		"zenit_forge_release_publish":  "GitHub & GitLab",
		"zenit_release_plan":           "GitHub & GitLab",
		"zenit_git_clone":              "Git-Client",
		"zenit_git_changes":            "Git-Client",
		"zenit_git_history":            "Git-Client",
		"zenit_git_branch_stash":       "Git-Client",
		"zenit_quality_run":            "Qualität & Review",
		"zenit_diff_review":            "Qualität & Review",
		"zenit_code_search":            "Code-Suche",
		"zenit_global_search":          "Code-Suche",
		"zenit_goal_create":            "Autopilot",
		"zenit_goal_status":            "Autopilot",
		"zenit_autopilot_control":      "Autopilot",
		"zenit_env_list":               "Environments",
		"zenit_env_knowledge":          "Environments",
		"zenit_env_db_query":           "Environments",
		"zenit_env_context":            "Environments",
		"zenit_k8s_nodes":              "Kubernetes",
		"zenit_k8s_exec":               "Kubernetes",
		"zenit_k8s_create_namespace":   "Kubernetes",
		"zenit_self_status":            "Self-Improvement",
		"zenit_self_verify":            "Self-Improvement",
		"zenit_self_promote":           "Self-Improvement",
	}
	seen := make(map[string]bool, len(catalog))
	for _, item := range catalog {
		wantCat, ok := expectedTools[item.Name]
		if !ok {
			t.Errorf("unexpected tool in catalog: %s", item.Name)
			continue
		}
		seen[item.Name] = true
		if item.Category != wantCat {
			t.Errorf("tool %s: expected category %q, got %q", item.Name, wantCat, item.Category)
		}
		if strings.TrimSpace(item.Description) == "" {
			t.Errorf("tool %s: expected non-empty description", item.Name)
		}
	}
	for name := range expectedTools {
		if !seen[name] {
			t.Errorf("missing expected tool in catalog: %s", name)
		}
	}

	// Verify Catalog returns a copy
	catalog[0].Name = "mutated"
	if Catalog()[0].Name == "mutated" {
		t.Fatal("Catalog() should return a fresh slice copy")
	}

	// BuildInfo with default binary & workspace path
	info := BuildInfo("", "/srv/projects/my app")
	if info.Command != "zenit-ops" {
		t.Fatalf("expected default command zenit-ops, got %q", info.Command)
	}
	if len(info.Args) != 3 || info.Args[0] != "mcp" || info.Args[1] != "--workspace" || info.Args[2] != "/srv/projects/my app" {
		t.Fatalf("unexpected args: %#v", info.Args)
	}
	if len(info.Tools) != 96 {
		t.Fatalf("expected 96 tools in Info, got %d", len(info.Tools))
	}

	requiredKeys := []string{"antigravity", "claude-code", "codex", "gemini-cli", "cursor"}
	for _, key := range requiredKeys {
		snippet, ok := info.Snippets[key]
		if !ok || strings.TrimSpace(snippet) == "" {
			t.Fatalf("missing or empty snippet for %q", key)
		}
	}

	// JSON snippets must be valid JSON matching mcpServers.zenit-ops
	for _, jsonKey := range []string{"antigravity", "gemini-cli", "cursor"} {
		var parsed struct {
			MCPServers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(info.Snippets[jsonKey]), &parsed); err != nil {
			t.Fatalf("snippet %q is not valid JSON: %v\n%s", jsonKey, err, info.Snippets[jsonKey])
		}
		entry, ok := parsed.MCPServers["zenit-ops"]
		if !ok {
			t.Fatalf("snippet %q missing mcpServers.zenit-ops", jsonKey)
		}
		if entry.Command != "zenit-ops" || len(entry.Args) != 3 || entry.Args[2] != "/srv/projects/my app" {
			t.Fatalf("snippet %q unexpected entry: %#v", jsonKey, entry)
		}
	}

	// Claude Code snippet must contain CLI command and JSON config
	claudeSnippet := info.Snippets["claude-code"]
	if !strings.Contains(claudeSnippet, `claude mcp add zenit-ops -- zenit-ops mcp --workspace "/srv/projects/my app"`) {
		t.Fatalf("claude-code snippet missing quoted CLI command:\n%s", claudeSnippet)
	}
	if !strings.Contains(claudeSnippet, `"mcpServers"`) {
		t.Fatalf("claude-code snippet missing JSON config:\n%s", claudeSnippet)
	}

	// Codex snippet must be valid TOML section
	codexSnippet := info.Snippets["codex"]
	if !strings.Contains(codexSnippet, "[mcp_servers.zenit-ops]") ||
		!strings.Contains(codexSnippet, `command = "zenit-ops"`) ||
		!strings.Contains(codexSnippet, `args = ["mcp", "--workspace", "/srv/projects/my app"]`) {
		t.Fatalf("unexpected codex TOML snippet:\n%s", codexSnippet)
	}

	// BuildInfo without workspacePath
	noWS := BuildInfo("/usr/local/bin/zenit-ops", "")
	if noWS.Command != "/usr/local/bin/zenit-ops" {
		t.Fatalf("expected custom command, got %q", noWS.Command)
	}
	if len(noWS.Args) != 1 || noWS.Args[0] != "mcp" {
		t.Fatalf("expected args [mcp] when workspacePath is empty, got %#v", noWS.Args)
	}
}

func TestNewServerWorkspaceResolution(t *testing.T) {
	dataDir := t.TempDir()
	registeredRepo := t.TempDir()
	unregisteredRepo := filepath.Join(t.TempDir(), "SampleRepo")
	if err := os.MkdirAll(unregisteredRepo, 0o755); err != nil {
		t.Fatalf("mkdir unregisteredRepo: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Registered", registeredRepo, "Test", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	srvRegistered, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: registeredRepo,
		Version:       "0.10.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer registered: %v", err)
	}
	if srvRegistered.WorkspaceID() != ws.ID {
		t.Fatalf("expected resolved workspaceID %q, got %q", ws.ID, srvRegistered.WorkspaceID())
	}

	srvFallback, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: unregisteredRepo,
	})
	if err != nil {
		t.Fatalf("NewServer fallback: %v", err)
	}
	if srvFallback.WorkspaceID() != "local-SampleRepo" {
		t.Fatalf("expected fallback workspaceID local-SampleRepo, got %q", srvFallback.WorkspaceID())
	}

	// Protected .git path must be rejected
	gitDir := filepath.Join(t.TempDir(), ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if _, err := NewServer(Options{DataDir: dataDir, WorkspacePath: gitDir}); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .git workspace, got %v", err)
	}
}

func TestServeStdioEndToEnd(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	// Register workspace in config so NewServer resolves ws.ID automatically
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Demo App", repoDir, "Default", "antigravity")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Seed handoff store
	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	seededHandoff, err := hStore.Create(handoff.CreateInput{
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Title:         "MCP Migration Checkpoint",
		Trigger:       handoff.TriggerManual,
		Branch:        "feat/native-mcp",
		Summary:       "Code-Graph und Auth-Service sind fertig verdrahtet.",
		ChangedFiles:  []string{"internal/auth/service.go", "internal/db/store.go"},
		NextSteps:     []string{"Integrationstests ausführen"},
	})
	if err != nil {
		t.Fatalf("handoff.Create: %v", err)
	}

	// Seed Kanban tasks store
	tStore, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	taskA, err := tStore.Create(ws.ID, tasks.Task{
		Title:       "Implement JWT refresh flow",
		Description: "Add rotating refresh tokens in auth service",
		Status:      tasks.StatusBacklog,
		Priority:    tasks.PriorityMedium,
		Tags:        []string{"auth", "security"},
	})
	if err != nil {
		t.Fatalf("tasks.Create taskA: %v", err)
	}
	_, err = tStore.Create(ws.ID, tasks.Task{
		Title:    "Document API routes",
		Status:   tasks.StatusDone,
		Priority: tasks.PriorityLow,
	})
	if err != nil {
		t.Fatalf("tasks.Create taskB: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "0.10.0",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	outScanner := bufio.NewScanner(outReader)
	outScanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	sendRaw := func(payload string) {
		t.Helper()
		if _, err := io.WriteString(inWriter, payload+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}
	sendReq := func(req map[string]any) {
		t.Helper()
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		sendRaw(string(raw))
	}
	readResp := func() map[string]any {
		t.Helper()
		if !outScanner.Scan() {
			t.Fatalf("expected response line, scanner ended (err=%v)", outScanner.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(outScanner.Bytes(), &resp); err != nil {
			t.Fatalf("invalid JSON response %q: %v", outScanner.Text(), err)
		}
		if resp["jsonrpc"] != "2.0" {
			t.Fatalf("expected jsonrpc 2.0, got %#v", resp["jsonrpc"])
		}
		return resp
	}
	callTool := func(id int, name string, args map[string]any) (text string, isError bool) {
		t.Helper()
		params := map[string]any{"name": name}
		if args != nil {
			params["arguments"] = args
		}
		sendReq(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  params,
		})
		resp := readResp()
		if resp["error"] != nil {
			t.Fatalf("tool %s returned unexpected JSON-RPC error: %#v", name, resp["error"])
		}
		result, ok := resp["result"].(map[string]any)
		if !ok {
			t.Fatalf("tool %s missing result object: %#v", name, resp)
		}
		isErr, ok := result["isError"].(bool)
		if !ok {
			t.Fatalf("tool %s missing boolean isError field: %#v", name, result)
		}
		content, ok := result["content"].([]any)
		if !ok || len(content) == 0 {
			t.Fatalf("tool %s missing content array: %#v", name, result)
		}
		first, ok := content[0].(map[string]any)
		if !ok || first["type"] != "text" {
			t.Fatalf("tool %s invalid first content item: %#v", name, content[0])
		}
		txt, _ := first["text"].(string)
		return txt, isErr
	}

	// 1. initialize
	sendReq(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"clientInfo":      map[string]any{"name": "test-client", "version": "1.0.0"},
		},
	})
	initResp := readResp()
	initRes := initResp["result"].(map[string]any)
	if initRes["protocolVersion"] != "2024-11-05" {
		t.Fatalf("unexpected protocolVersion: %#v", initRes["protocolVersion"])
	}
	serverInfoMap := initRes["serverInfo"].(map[string]any)
	if serverInfoMap["name"] != "zenit-ops" || serverInfoMap["version"] != "0.10.0" {
		t.Fatalf("unexpected serverInfo: %#v", serverInfoMap)
	}
	caps := initRes["capabilities"].(map[string]any)
	if _, ok := caps["tools"].(map[string]any); !ok {
		t.Fatalf("expected capabilities.tools object, got %#v", caps["tools"])
	}

	// 2. notifications/initialized (must NOT produce a response) + 3. ping
	sendReq(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	sendReq(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "ping",
	})
	pingResp := readResp()
	if pingResp["id"] != float64(2) {
		t.Fatalf("expected ping response id=2 (proving notifications/initialized emitted nothing), got %#v", pingResp["id"])
	}
	if _, ok := pingResp["result"].(map[string]any); !ok {
		t.Fatalf("expected empty object result for ping, got %#v", pingResp["result"])
	}

	// 4. tools/list
	sendReq(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/list",
	})
	listResp := readResp()
	listRes := listResp["result"].(map[string]any)
	toolsSlice := listRes["tools"].([]any)
	if len(toolsSlice) != 96 {
		t.Fatalf("expected 96 tools from tools/list, got %d", len(toolsSlice))
	}
	listedNames := make(map[string]bool, len(toolsSlice))
	for _, rawTool := range toolsSlice {
		toolObj := rawTool.(map[string]any)
		name, _ := toolObj["name"].(string)
		listedNames[name] = true
		schema, ok := toolObj["inputSchema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Fatalf("tool %v has invalid inputSchema: %#v", toolObj["name"], toolObj["inputSchema"])
		}
		if _, ok := schema["properties"].(map[string]any); !ok {
			t.Fatalf("tool %v missing properties object in inputSchema", toolObj["name"])
		}
	}
	for _, wantTool := range []string{
		"zenit_browser_navigate",
		"zenit_browser_dom",
		"zenit_browser_click",
		"zenit_browser_type",
		"zenit_browser_eval",
		"zenit_browser_screenshot",
		"zenit_browser_console",
		"zenit_browser_test",
		"zenit_env_analyze",
		"zenit_env_status",
		"zenit_migrate_agent",
		"zenit_service_list",
		"zenit_service_logs",
		"zenit_worktree_list",
		"zenit_worktree_create",
		"zenit_env_check",
		"zenit_api_routes",
		"zenit_api_request",
		"zenit_browser_audit",
		"zenit_graph_impact",
		"zenit_graph_diff_impact",
		"zenit_graph_context_pack",
		"zenit_graph_analytics",
		"zenit_graph_symbol",
		"zenit_graph_hotspots",
		"zenit_graph_subgraph",
		"zenit_graph_arch_check",
		"zenit_graph_communities",
		"zenit_graph_history",
		"zenit_graph_export",
		"zenit_graph_gql",
		"zenit_graph_contracts",
		"zenit_graph_plan",
		"zenit_graph_alerts",
		"zenit_graph_callchain",
		"zenit_graph_similar",
		"zenit_graph_git_diff",
		"zenit_graph_refactor_preview",
		"zenit_graph_benchmark",
		"zenit_graph_brief",
		"zenit_self_status",
		"zenit_self_verify",
		"zenit_self_promote",
	} {
		if !listedNames[wantTool] {
			t.Fatalf("tools/list missing expected tool %q", wantTool)
		}
	}

	// 5. zenit_graph_query
	qText, isErr := callTool(4, "zenit_graph_query", map[string]any{"query": "Authenticate"})
	if isErr {
		t.Fatalf("zenit_graph_query unexpected error: %s", qText)
	}
	if !strings.Contains(qText, "internal/auth/service.go") {
		t.Fatalf("zenit_graph_query expected internal/auth/service.go in output, got:\n%s", qText)
	}

	// 6. zenit_graph_path
	pathText, isErr := callTool(5, "zenit_graph_path", map[string]any{
		"from": "cmd/app/main.go",
		"to":   "internal/db/store.go",
	})
	if isErr {
		t.Fatalf("zenit_graph_path unexpected error: %s", pathText)
	}
	if !strings.Contains(pathText, "cmd/app/main.go") || !strings.Contains(pathText, "internal/db/store.go") {
		t.Fatalf("zenit_graph_path expected dependency chain, got:\n%s", pathText)
	}

	// 7. zenit_graph_explain
	expText, isErr := callTool(6, "zenit_graph_explain", map[string]any{"node": "internal/auth/service.go"})
	if isErr {
		t.Fatalf("zenit_graph_explain unexpected error: %s", expText)
	}
	if !strings.Contains(expText, "Eingehende Kanten") || !strings.Contains(expText, "Ausgehende Kanten") || !strings.Contains(expText, "pkg:internal/db") {
		t.Fatalf("zenit_graph_explain missing expected edge context:\n%s", expText)
	}

	// 8. zenit_graph_report
	repText, isErr := callTool(7, "zenit_graph_report", map[string]any{})
	if isErr {
		t.Fatalf("zenit_graph_report unexpected error: %s", repText)
	}
	if !strings.Contains(repText, "God Nodes") || !strings.Contains(repText, "Subsysteme") || !strings.Contains(repText, "Dateien:") {
		t.Fatalf("zenit_graph_report missing expected sections:\n%s", repText)
	}

	// 9. zenit_memory_save + verify .agent/memory.md synced
	saveText, isErr := callTool(8, "zenit_memory_save", map[string]any{
		"type":    "adr",
		"title":   "Use stdlib MCP stdio server",
		"content": "Zero external dependencies keep the single binary small and deterministic.",
		"tags":    []string{"mcp", "architecture"},
		"pinned":  true,
	})
	if isErr {
		t.Fatalf("zenit_memory_save unexpected error: %s", saveText)
	}
	if !strings.Contains(saveText, "Use stdlib MCP stdio server") || !strings.Contains(saveText, ".agent/memory.md") {
		t.Fatalf("zenit_memory_save unexpected response:\n%s", saveText)
	}

	memMDPath := filepath.Join(repoDir, ".agent", "memory.md")
	memMDRaw, err := os.ReadFile(memMDPath)
	if err != nil {
		t.Fatalf("expected .agent/memory.md to exist after save: %v", err)
	}
	if !strings.Contains(string(memMDRaw), "Use stdlib MCP stdio server") {
		t.Fatalf(".agent/memory.md missing saved entry:\n%s", string(memMDRaw))
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".claude")); !os.IsNotExist(err) {
		t.Fatalf(".claude directory must NEVER be created")
	}

	// 10. zenit_memory_search
	searchText, isErr := callTool(9, "zenit_memory_search", map[string]any{
		"query": "stdlib MCP",
		"type":  "adr",
	})
	if isErr {
		t.Fatalf("zenit_memory_search unexpected error: %s", searchText)
	}
	if !strings.Contains(searchText, "Use stdlib MCP stdio server") || !strings.Contains(searchText, "[PINNED]") {
		t.Fatalf("zenit_memory_search expected saved ADR, got:\n%s", searchText)
	}

	// 11. zenit_handoff_latest
	handoffText, isErr := callTool(10, "zenit_handoff_latest", nil)
	if isErr {
		t.Fatalf("zenit_handoff_latest unexpected error: %s", handoffText)
	}
	if !strings.Contains(handoffText, seededHandoff.Title) || !strings.Contains(handoffText, "feat/native-mcp") {
		t.Fatalf("zenit_handoff_latest expected seeded handoff markdown, got:\n%s", handoffText)
	}

	// 12. zenit_tasks_list (filtered)
	tasksText, isErr := callTool(11, "zenit_tasks_list", map[string]any{"status": "backlog"})
	if isErr {
		t.Fatalf("zenit_tasks_list unexpected error: %s", tasksText)
	}
	if !strings.Contains(tasksText, taskA.ID) || !strings.Contains(tasksText, taskA.Title) {
		t.Fatalf("zenit_tasks_list missing taskA:\n%s", tasksText)
	}
	if strings.Contains(tasksText, "Document API routes") {
		t.Fatalf("zenit_tasks_list status=backlog should exclude done tasks:\n%s", tasksText)
	}

	// 13. zenit_task_update
	updText, isErr := callTool(12, "zenit_task_update", map[string]any{
		"taskId":   taskA.ID,
		"status":   "in_progress",
		"priority": "high",
	})
	if isErr {
		t.Fatalf("zenit_task_update unexpected error: %s", updText)
	}
	if !strings.Contains(updText, "in_progress") || !strings.Contains(updText, "high") {
		t.Fatalf("zenit_task_update unexpected response:\n%s", updText)
	}

	// Verify persisted update via zenit_tasks_list & fresh store reload
	inProgText, isErr := callTool(13, "zenit_tasks_list", map[string]any{"status": "in_progress"})
	if isErr || !strings.Contains(inProgText, taskA.ID) {
		t.Fatalf("expected updated task in in_progress list, isErr=%v text=%s", isErr, inProgText)
	}
	reloadedTasks, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload tasks store: %v", err)
	}
	gotTask, ok := reloadedTasks.Get(ws.ID, taskA.ID)
	if !ok || gotTask.Status != tasks.StatusInProgress || gotTask.Priority != tasks.PriorityHigh {
		t.Fatalf("task update not persisted on disk: ok=%v task=%+v", ok, gotTask)
	}

	// 13b. zenit_env_analyze over stdio
	analyzeText, isErr := callTool(130, "zenit_env_analyze", map[string]any{
		"projectHint":    "Go Backend Service mit PostgreSQL",
		"selectedStacks": []string{"go", "postgres"},
	})
	if isErr {
		t.Fatalf("zenit_env_analyze unexpected error: %s", analyzeText)
	}
	var analyzeRes envAnalyzeResponse
	if err := json.Unmarshal([]byte(analyzeText), &analyzeRes); err != nil {
		t.Fatalf("unmarshal zenit_env_analyze result: %v\n%s", err, analyzeText)
	}
	if analyzeRes.ProjectType == "" || len(analyzeRes.Languages) == 0 || len(analyzeRes.Databases) == 0 {
		t.Fatalf("unexpected zenit_env_analyze profile: %+v", analyzeRes)
	}
	if len(analyzeRes.RecommendedMCPs) == 0 || len(analyzeRes.RecommendedMCPIDs) == 0 {
		t.Fatalf("expected recommended MCPs from zenit_env_analyze: %+v", analyzeRes)
	}
	if !strings.Contains(analyzeText, "zenit-ops") || !strings.Contains(analyzeText, "postgres") {
		t.Fatalf("expected zenit-ops and postgres recommendations, got:\n%s", analyzeText)
	}
	if len(analyzeRes.RecommendedRules) == 0 || len(analyzeRes.RecommendedAgents) == 0 {
		t.Fatalf("expected recommended rules and subagents, got: %+v", analyzeRes)
	}
	if !analyzeRes.ClaudeProtected {
		t.Fatalf("expected claudeProtected=true in zenit_env_analyze")
	}

	// 13c. zenit_env_status over stdio
	statusText, isErr := callTool(131, "zenit_env_status", nil)
	if isErr {
		t.Fatalf("zenit_env_status unexpected error: %s", statusText)
	}
	var statusRes envStatusResponse
	if err := json.Unmarshal([]byte(statusText), &statusRes); err != nil {
		t.Fatalf("unmarshal zenit_env_status result: %v\n%s", err, statusText)
	}
	if statusRes.ReadinessGrade == "" || len(statusRes.MCPClients) < 7 {
		t.Fatalf("unexpected zenit_env_status response: %+v", statusRes)
	}
	if !statusRes.Agents.HasMemory {
		t.Fatalf("expected hasMemoryMd=true after zenit_memory_save, got: %+v", statusRes.Agents)
	}
	if len(statusRes.Recommendations) == 0 {
		t.Fatalf("expected actionable recommendations in zenit_env_status, got none")
	}
	if !statusRes.ClaudeProtected {
		t.Fatalf("expected claudeProtected=true in zenit_env_status")
	}

	// 14. Tool validation errors return isError: true
	errText, isErr := callTool(14, "zenit_graph_query", map[string]any{})
	if !isErr || !strings.Contains(errText, "query") {
		t.Fatalf("expected isError=true for missing query, got isErr=%v text=%s", isErr, errText)
	}
	errText, isErr = callTool(15, "nonexistent_tool", map[string]any{})
	if !isErr || !strings.Contains(errText, "Unbekanntes Tool") {
		t.Fatalf("expected isError=true for unknown tool, got isErr=%v text=%s", isErr, errText)
	}
	errText, isErr = callTool(16, "zenit_browser_navigate", map[string]any{})
	if !isErr || !strings.Contains(errText, "url") {
		t.Fatalf("expected isError=true for missing url, got isErr=%v text=%s", isErr, errText)
	}
	errText, isErr = callTool(17, "zenit_browser_test", map[string]any{"url": "http://127.0.0.1:9999", "preset": "unknown"})
	if !isErr || !strings.Contains(errText, "Preset") {
		t.Fatalf("expected isError=true for unknown browser test preset, got isErr=%v text=%s", isErr, errText)
	}

	// 15. Unknown JSON-RPC method -> -32601
	sendReq(map[string]any{
		"jsonrpc": "2.0",
		"id":      "req-unknown",
		"method":  "resources/does_not_exist",
	})
	unknownResp := readResp()
	if unknownResp["id"] != "req-unknown" {
		t.Fatalf("expected string id req-unknown, got %#v", unknownResp["id"])
	}
	rpcErr, ok := unknownResp["error"].(map[string]any)
	if !ok || rpcErr["code"] != float64(errCodeMethodNotFound) {
		t.Fatalf("expected -32601 error, got %#v", unknownResp["error"])
	}

	// 16. Malformed JSON -> -32700
	sendRaw("{not valid json")
	parseResp := readResp()
	parseErr, ok := parseResp["error"].(map[string]any)
	if !ok || parseErr["code"] != float64(errCodeParseError) {
		t.Fatalf("expected -32700 parse error, got %#v", parseResp["error"])
	}

	// Close input pipe -> clean EOF exit
	_ = inWriter.Close()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ServeStdio returned error on EOF: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeStdio did not exit after closing stdin pipe")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close() returned error: %v", err)
	}
}

func TestServeStdioBrowserToolsEndToEnd(t *testing.T) {
	if browser.FindBrowserBinary() == "" {
		t.Skip("no Chrome/Chromium/Edge binary available for live browser MCP stdio test")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>Zenit Browser MCP Test</title>
  <style>
    body { font-family: sans-serif; margin: 16px; }
    .spacer { height: 1200px; }
  </style>
</head>
<body>
  <h1>Zenit QA Playground</h1>
  <h2>Interactive Form</h2>
  <input id="username" name="username" type="text" placeholder="Enter username" aria-label="Username" />
  <button id="greet-btn" type="button">Greet</button>
  <button id="err-btn" type="button">Trigger Error</button>
  <p id="greeting">Waiting...</p>
  <div class="spacer"></div>
  <script>
    document.getElementById('greet-btn').addEventListener('click', function () {
      const name = document.getElementById('username').value;
      document.getElementById('greeting').textContent = 'Hello, ' + name;
      console.log('greeted:' + name);
    });
    document.getElementById('err-btn').addEventListener('click', function () {
      console.error('simulated console error');
      fetch('/missing-404').catch(function () {});
    });
  </script>
</body>
</html>`)
	})
	mux.HandleFunc("/clean", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Clean Responsive Page</title>
  <style>
    body { margin: 0; padding: 16px; max-width: 100%; box-sizing: border-box; font-family: sans-serif; }
  </style>
</head>
<body>
  <h1>Clean Page Heading</h1>
  <button id="ok-btn" type="button">Continue</button>
</body>
</html>`)
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/missing-404", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	dataDir := t.TempDir()
	repoDir := t.TempDir()
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "0.11.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	// Browser must remain lazily unstarted until the first browser tool call.
	if srv.browser.Status().Running {
		t.Fatal("expected browser to be lazily launched, not running on NewServer")
	}

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	outScanner := bufio.NewScanner(outReader)
	outScanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	var lastContent []any
	callTool := func(id int, name string, args map[string]any) (string, bool) {
		t.Helper()
		params := map[string]any{"name": name}
		if args != nil {
			params["arguments"] = args
		}
		rawReq, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  params,
		})
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		if _, err := io.WriteString(inWriter, string(rawReq)+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
		if !outScanner.Scan() {
			t.Fatalf("tool %s: scanner ended unexpectedly (err=%v)", name, outScanner.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(outScanner.Bytes(), &resp); err != nil {
			t.Fatalf("tool %s: invalid JSON response %q: %v", name, outScanner.Text(), err)
		}
		if resp["error"] != nil {
			t.Fatalf("tool %s: unexpected JSON-RPC error: %#v", name, resp["error"])
		}
		result := resp["result"].(map[string]any)
		isErr := result["isError"].(bool)
		content := result["content"].([]any)
		lastContent = content
		first := content[0].(map[string]any)
		txt, _ := first["text"].(string)
		return txt, isErr
	}

	// 1. zenit_browser_navigate (with viewport)
	navText, isErr := callTool(1, "zenit_browser_navigate", map[string]any{
		"url":            ts.URL + "/",
		"viewportWidth":  1280,
		"viewportHeight": 800,
	})
	if isErr {
		t.Fatalf("zenit_browser_navigate failed: %s", navText)
	}
	var navRes browser.NavigateResult
	if err := json.Unmarshal([]byte(navText), &navRes); err != nil {
		t.Fatalf("unmarshal navigate result: %v\n%s", err, navText)
	}
	if navRes.Title != "Zenit Browser MCP Test" || navRes.Status != http.StatusOK || navRes.ConsoleErrors != 0 || navRes.NetworkErrors != 0 {
		t.Fatalf("unexpected navigate result: %+v", navRes)
	}
	if !srv.browser.Status().Running {
		t.Fatal("expected browser to be running after zenit_browser_navigate")
	}

	// 2. zenit_browser_dom
	domText, isErr := callTool(2, "zenit_browser_dom", map[string]any{"maxChars": 1500})
	if isErr {
		t.Fatalf("zenit_browser_dom failed: %s", domText)
	}
	var snap browser.DOMSnapshot
	if err := json.Unmarshal([]byte(domText), &snap); err != nil {
		t.Fatalf("unmarshal dom snapshot: %v\n%s", err, domText)
	}
	if snap.Title != "Zenit Browser MCP Test" || len(snap.Headings) < 2 || snap.Headings[0] != "Zenit QA Playground" {
		t.Fatalf("unexpected dom headings/title: %+v", snap)
	}
	foundInput := false
	foundButton := false
	for _, el := range snap.Elements {
		if el.Selector == "#username" && el.Placeholder == "Enter username" && el.AriaLabel == "Username" {
			foundInput = true
		}
		if el.Selector == "#greet-btn" && el.Text == "Greet" {
			foundButton = true
		}
	}
	if !foundInput || !foundButton {
		t.Fatalf("expected #username and #greet-btn in DOM elements, got: %+v", snap.Elements)
	}
	if !strings.Contains(snap.TextPreview, "Zenit QA Playground") {
		t.Fatalf("expected textPreview to contain heading, got: %q", snap.TextPreview)
	}

	// 3. zenit_browser_type (default clear=true, then clear=false append)
	typeText, isErr := callTool(3, "zenit_browser_type", map[string]any{
		"selector": "#username",
		"text":     "Ada",
	})
	if isErr || !strings.Contains(typeText, "Ada") {
		t.Fatalf("zenit_browser_type initial failed: isErr=%v text=%s", isErr, typeText)
	}
	typeAppendText, isErr := callTool(4, "zenit_browser_type", map[string]any{
		"selector": "#username",
		"text":     " Lovelace",
		"clear":    false,
	})
	if isErr || !strings.Contains(typeAppendText, "Lovelace") {
		t.Fatalf("zenit_browser_type append failed: isErr=%v text=%s", isErr, typeAppendText)
	}

	// 4. zenit_browser_click
	clickText, isErr := callTool(5, "zenit_browser_click", map[string]any{
		"selector": "#greet-btn",
	})
	if isErr {
		t.Fatalf("zenit_browser_click failed: %s", clickText)
	}
	if !strings.Contains(clickText, "button#greet-btn") || !strings.Contains(clickText, "Greet") {
		t.Fatalf("unexpected click response: %s", clickText)
	}

	// 5. zenit_browser_eval
	evalText, isErr := callTool(6, "zenit_browser_eval", map[string]any{
		"expression": `({ greeting: document.getElementById('greeting').textContent, width: window.innerWidth })`,
	})
	if isErr {
		t.Fatalf("zenit_browser_eval failed: %s", evalText)
	}
	var evalRes struct {
		Greeting string `json:"greeting"`
		Width    int    `json:"width"`
	}
	if err := json.Unmarshal([]byte(evalText), &evalRes); err != nil {
		t.Fatalf("unmarshal eval result: %v\n%s", err, evalText)
	}
	if evalRes.Greeting != "Hello, Ada Lovelace" || evalRes.Width != 1280 {
		t.Fatalf("unexpected eval result: %+v", evalRes)
	}

	// 6. zenit_browser_screenshot
	shotText, isErr := callTool(7, "zenit_browser_screenshot", map[string]any{
		"fullPage": true,
	})
	if isErr {
		t.Fatalf("zenit_browser_screenshot failed: %s", shotText)
	}
	if strings.Contains(shotText, "data:image/png;base64,") {
		t.Fatalf("zenit_browser_screenshot should not dump base64 PNG data when saved to disk: %s", shotText)
	}
	var shotRes struct {
		Path     string `json:"path"`
		Bytes    int    `json:"bytes"`
		URL      string `json:"url"`
		FullPage bool   `json:"fullPage"`
	}
	if err := json.Unmarshal([]byte(shotText), &shotRes); err != nil {
		t.Fatalf("unmarshal screenshot result: %v\n%s", err, shotText)
	}
	if shotRes.Path == "" || shotRes.Bytes <= 0 || !shotRes.FullPage || !strings.HasPrefix(shotRes.URL, ts.URL) {
		t.Fatalf("unexpected screenshot result: %+v", shotRes)
	}
	pngData, err := os.ReadFile(shotRes.Path)
	if err != nil {
		t.Fatalf("read saved screenshot %q: %v", shotRes.Path, err)
	}
	if len(pngData) != shotRes.Bytes || !bytes.HasPrefix(pngData, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("saved screenshot %q is not a valid PNG (len=%d, reported=%d)", shotRes.Path, len(pngData), shotRes.Bytes)
	}
	if len(lastContent) < 2 {
		t.Fatalf("expected MCP image content block alongside text metadata, got %d content items", len(lastContent))
	}
	imgBlock, ok := lastContent[1].(map[string]any)
	if !ok || imgBlock["type"] != "image" || imgBlock["mimeType"] != "image/png" {
		t.Fatalf("expected image/png content block, got %#v", lastContent[1])
	}
	imgB64, _ := imgBlock["data"].(string)
	if decodedPNG, decErr := base64.StdEncoding.DecodeString(imgB64); decErr != nil || !bytes.Equal(decodedPNG, pngData) {
		t.Fatalf("MCP image content block base64 does not match saved PNG (err=%v, len=%d vs %d)", decErr, len(decodedPNG), len(pngData))
	}

	// 7. Trigger console error + 404 network error, then inspect via zenit_browser_console
	_, isErr = callTool(8, "zenit_browser_click", map[string]any{"selector": "#err-btn"})
	if isErr {
		t.Fatal("failed clicking #err-btn")
	}
	// Wait briefly for the async fetch("/missing-404") response event to arrive via CDP.
	_, _ = callTool(9, "zenit_browser_eval", map[string]any{
		"expression": `new Promise(r => setTimeout(() => r(true), 250))`,
	})
	consoleText, isErr := callTool(10, "zenit_browser_console", nil)
	if isErr {
		t.Fatalf("zenit_browser_console failed: %s", consoleText)
	}
	var consoleRes struct {
		ConsoleCount      int                    `json:"consoleCount"`
		ConsoleErrorCount int                    `json:"consoleErrorCount"`
		NetworkErrorCount int                    `json:"networkErrorCount"`
		ConsoleLogs       []browser.ConsoleEntry `json:"consoleLogs"`
		NetworkErrors     []browser.NetworkError `json:"networkErrors"`
	}
	if err := json.Unmarshal([]byte(consoleText), &consoleRes); err != nil {
		t.Fatalf("unmarshal console result: %v\n%s", err, consoleText)
	}
	if consoleRes.ConsoleErrorCount < 1 || consoleRes.NetworkErrorCount < 1 {
		t.Fatalf("expected >=1 console error and >=1 network error, got: %+v", consoleRes)
	}
	if !strings.Contains(consoleText, "greeted:Ada Lovelace") || !strings.Contains(consoleText, "simulated console error") {
		t.Fatalf("console output missing expected messages:\n%s", consoleText)
	}
	if !strings.Contains(consoleText, "/missing-404") {
		t.Fatalf("console output missing 404 network error:\n%s", consoleText)
	}

	// 8a. zenit_browser_test with named preset ("smoke")
	smokeText, isErr := callTool(11, "zenit_browser_test", map[string]any{
		"url":    ts.URL + "/clean",
		"preset": "smoke",
	})
	if isErr {
		t.Fatalf("zenit_browser_test smoke preset failed: %s", smokeText)
	}
	if strings.Contains(smokeText, "data:image/png;base64,") {
		t.Fatalf("zenit_browser_test should not dump base64 screenshots into text response")
	}
	var smokeReport browserTestReport
	if err := json.Unmarshal([]byte(smokeText), &smokeReport); err != nil {
		t.Fatalf("unmarshal smoke test report: %v\n%s", err, smokeText)
	}
	if !smokeReport.Passed || smokeReport.TotalSteps == 0 || smokeReport.FailedSteps != 0 {
		t.Fatalf("expected smoke test to pass, got: %+v", smokeReport)
	}
	if len(smokeReport.SavedScreenshots) == 0 || smokeReport.FinalScreenshotPath == "" {
		t.Fatalf("expected saved screenshot path in smoke test report, got: %+v", smokeReport)
	}
	if _, err := os.Stat(smokeReport.FinalScreenshotPath); err != nil {
		t.Fatalf("expected final screenshot file to exist at %q: %v", smokeReport.FinalScreenshotPath, err)
	}

	// 8b. zenit_browser_test with custom steps
	customText, isErr := callTool(12, "zenit_browser_test", map[string]any{
		"url":  ts.URL + "/",
		"name": "Custom Greeting Flow",
		"steps": []map[string]any{
			{"action": "navigate", "target": ts.URL + "/"},
			{"action": "type", "target": "#username", "value": "Grace"},
			{"action": "click", "target": "#greet-btn"},
			{"action": "assert_text", "target": "#greeting", "value": "Hello, Grace"},
			{"action": "assert_no_console_errors"},
			{"action": "assert_no_network_errors"},
			{"action": "screenshot"},
		},
	})
	if isErr {
		t.Fatalf("zenit_browser_test custom steps failed: %s", customText)
	}
	var customReport browserTestReport
	if err := json.Unmarshal([]byte(customText), &customReport); err != nil {
		t.Fatalf("unmarshal custom test report: %v\n%s", err, customText)
	}
	if !customReport.Passed || customReport.ScenarioName != "Custom Greeting Flow" || customReport.PassedSteps != 7 || customReport.FailedSteps != 0 {
		t.Fatalf("unexpected custom test report: %+v", customReport)
	}

	// Close stdin -> ServeStdio must exit cleanly AND defer-close headless Chrome!
	_ = inWriter.Close()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ServeStdio returned error on EOF: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ServeStdio did not exit after closing stdin pipe")
	}
	if srv.browser.Status().Running {
		t.Fatal("expected headless browser to be closed automatically when ServeStdio exited")
	}
}

func TestServeStdioContextCancel(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	inReader, inWriter := io.Pipe()
	defer func() { _ = inWriter.Close() }()
	var outBuf strings.Builder

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.ServeStdio(ctx, inReader, &outBuf)
	}()

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeStdio did not stop after context cancellation")
	}
}

func createSampleGoRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/demoapp\n\ngo 1.24.0\n",
		"cmd/app/main.go": `package main

import (
	"fmt"
	"example.com/demoapp/internal/auth"
)

func main() {
	svc := auth.NewService()
	fmt.Println(svc.Authenticate("alice"))
}
`,
		"internal/auth/service.go": `package auth

import "example.com/demoapp/internal/db"

type Service struct {
	store *db.Store
}

func NewService() *Service {
	return &Service{store: db.NewStore()}
}

func (s *Service) Authenticate(user string) bool {
	return s.store.FindUser(user)
}
`,
		"internal/db/store.go": `package db

type Store struct{}

func NewStore() *Store {
	return &Store{}
}

func (s *Store) FindUser(user string) bool {
	return user != ""
}
`,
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
	return root
}

func TestServeStdioEnvToolsEndToEnd(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	fixtureFiles := map[string]string{
		"frontend/package.json": `{
  "name": "zenit-web",
  "dependencies": {
    "@angular/core": "^22.0.0",
    "@acme/ui-kit": "^1.2.0"
  },
  "devDependencies": {
    "typescript": "^5.8.0"
  }
}`,
		"backend/go.mod":                "module example.com/zenit-api\n\ngo 1.24.0\n\nrequire github.com/jackc/pgx/v5 v5.7.0\n",
		".agent/AGENTS.md":              "# Agents\n",
		".agent/CONTRACTS.md":           "# Contracts\n",
		".agent/HANDOFF.md":             "# Handoff\n",
		".agent/memory.md":              "# Memory\n",
		".agent/mcp.json":               `{"mcpServers":{"zenit-ops":{"command":"zenit-ops","args":["mcp"]}}}` + "\n",
		".agent/rules/angular-zenit.md": "# Angular Zenit UI\n",
		".agent/rules/go-backend.md":    "# Go Backend\n",
		".agent/agents/frontend-dev.md": "# Frontend Dev\n",
		".agent/agents/backend-dev.md":  "# Backend Dev\n",
		".agent/agents/qa-browser.md":   "# QA Browser\n",
		".claude/settings.json":         `{"keep":"strictly-untouched"}` + "\n",
		"CLAUDE.md":                     "# Protected\n",
	}
	for rel, content := range fixtureFiles {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "0.12.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	scanner := bufio.NewScanner(outReader)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	callTool := func(id int, name string, args map[string]any) (string, bool) {
		t.Helper()
		params := map[string]any{"name": name}
		if args != nil {
			params["arguments"] = args
		}
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  params,
		})
		if _, err := io.WriteString(inWriter, string(raw)+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
		if !scanner.Scan() {
			t.Fatalf("scanner ended: %v", scanner.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal resp: %v", err)
		}
		res := resp["result"].(map[string]any)
		content := res["content"].([]any)
		first := content[0].(map[string]any)
		return first["text"].(string), res["isError"].(bool)
	}

	analyzeText, isErr := callTool(1, "zenit_env_analyze", map[string]any{
		"projectHint": "Angular Frontend mit Go API",
	})
	if isErr {
		t.Fatalf("zenit_env_analyze failed: %s", analyzeText)
	}
	var analyzeRes envAnalyzeResponse
	if err := json.Unmarshal([]byte(analyzeText), &analyzeRes); err != nil {
		t.Fatalf("unmarshal analyze: %v\n%s", err, analyzeText)
	}
	if !strings.Contains(analyzeRes.ProjectType, "Angular") || !strings.Contains(analyzeRes.ProjectType, "Go") {
		t.Fatalf("expected Angular+Go projectType, got %q", analyzeRes.ProjectType)
	}
	if analyzeRes.DevServerURL == "" {
		t.Fatalf("expected detected devServerUrl, got empty")
	}
	hasAngularCLI := false
	hasZenitOps := false
	for _, m := range analyzeRes.RecommendedMCPs {
		if m.ID == "angular-cli" && m.Reason != "" {
			hasAngularCLI = true
		}
		if m.ID == "zenit-ops" && m.Reason != "" {
			hasZenitOps = true
		}
	}
	if !hasAngularCLI || !hasZenitOps {
		t.Fatalf("expected zenit-ops and angular-cli with reasons, got: %+v", analyzeRes.RecommendedMCPs)
	}

	statusText, isErr := callTool(2, "zenit_env_status", map[string]any{})
	if isErr {
		t.Fatalf("zenit_env_status failed: %s", statusText)
	}
	var statusRes envStatusResponse
	if err := json.Unmarshal([]byte(statusText), &statusRes); err != nil {
		t.Fatalf("unmarshal status: %v\n%s", err, statusText)
	}
	if statusRes.Agents.RulesCount != 2 || statusRes.Agents.AgentsCount != 3 {
		t.Fatalf("expected 2 rules and 3 agents, got: %+v", statusRes.Agents)
	}
	if !statusRes.Agents.HasAgentsMD || !statusRes.Agents.HasContracts || !statusRes.Agents.HasHandoff || !statusRes.Agents.HasMemory || !statusRes.Agents.HasMCPConfig {
		t.Fatalf("expected all core .agent files detected, got: %+v", statusRes.Agents)
	}
	if statusRes.ConfiguredClients != 1 {
		t.Fatalf("expected exactly 1 configured MCP client (.agent/mcp.json), got %d (%+v)", statusRes.ConfiguredClients, statusRes.MCPClients)
	}
	agentsExists := false
	cursorExists := true
	for _, c := range statusRes.MCPClients {
		if c.ID == "agents" {
			agentsExists = c.Exists
		}
		if c.ID == "cursor" {
			cursorExists = c.Exists
		}
	}
	if !agentsExists || cursorExists {
		t.Fatalf("expected agents.exists=true and cursor.exists=false, got: %+v", statusRes.MCPClients)
	}

	// Verify .claude/ and CLAUDE.md remain completely untouched
	claudeSettings, err := os.ReadFile(filepath.Join(repoDir, ".claude", "settings.json"))
	if err != nil || string(claudeSettings) != "{\"keep\":\"strictly-untouched\"}\n" {
		t.Fatalf(".claude/settings.json was modified: %q (err=%v)", string(claudeSettings), err)
	}
	claudeMD, err := os.ReadFile(filepath.Join(repoDir, "CLAUDE.md"))
	if err != nil || string(claudeMD) != "# Protected\n" {
		t.Fatalf("CLAUDE.md was modified: %q (err=%v)", string(claudeMD), err)
	}

	_ = inWriter.Close()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ServeStdio returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeStdio did not exit cleanly")
	}
}

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func TestCallLocalTool_DevStackWorktreeAndEnvCheck(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	// Add .gitignore, .env.example, and local .env with a real-looking secret value.
	rawSecret := "sk-supersecret1234567890abcdef"
	files := map[string]string{
		".gitignore":   ".env\n.env.local\n",
		".env.example": "APP_ENV=development\nOPENAI_API_KEY=\nMISSING_REQUIRED_VAR=\n",
		".env":         "APP_ENV=development\nOPENAI_API_KEY=" + rawSecret + "\n",
		"CLAUDE.md":    "# Keep Untouched\n",
	}
	for rel, content := range files {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	// Initialize Git repo for worktree tools
	runTestGit(t, repoDir, "init")
	runTestGit(t, repoDir, "config", "user.name", "Zenit Test")
	runTestGit(t, repoDir, "config", "user.email", "test@example.com")
	runTestGit(t, repoDir, "add", "go.mod", "cmd/app/main.go", "internal/auth/service.go", "internal/db/store.go", ".gitignore", ".env.example")
	runTestGit(t, repoDir, "commit", "-m", "feat: initial commit")

	opts := Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.2.0-test",
	}

	// 1. zenit_env_check via CallLocalTool -> 100% masked VaultReport
	envRes := CallLocalTool(context.Background(), opts, "zenit_env_check", nil)
	if !envRes.OK || envRes.Error != "" {
		t.Fatalf("zenit_env_check failed: %+v", envRes)
	}
	envJSON, err := json.Marshal(envRes.Output)
	if err != nil {
		t.Fatalf("marshal envRes.Output: %v", err)
	}
	if strings.Contains(string(envJSON), rawSecret) {
		t.Fatalf("zenit_env_check leaked raw secret value in output:\n%s", string(envJSON))
	}
	envMap, ok := envRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected parsed JSON object from CallLocalTool(zenit_env_check), got %T", envRes.Output)
	}
	if envMap["claudeProtected"] != true {
		t.Fatalf("expected claudeProtected=true, got %#v", envMap["claudeProtected"])
	}
	if envMap["gitIgnoreSafe"] != true {
		t.Fatalf("expected gitIgnoreSafe=true, got %#v", envMap["gitIgnoreSafe"])
	}
	if missingCount, _ := envMap["missingCount"].(float64); missingCount < 1 {
		t.Fatalf("expected at least 1 missing var (MISSING_REQUIRED_VAR), got %#v", envMap["missingCount"])
	}

	// 2. zenit_service_list via CallLocalTool -> discovers cmd/app/main.go Go service
	svcRes := CallLocalTool(context.Background(), opts, "zenit_service_list", map[string]any{"checkHealth": false})
	if !svcRes.OK || svcRes.Error != "" {
		t.Fatalf("zenit_service_list failed: %+v", svcRes)
	}
	svcMap, ok := svcRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected parsed JSON object from zenit_service_list, got %T", svcRes.Output)
	}
	services, ok := svcMap["services"].([]any)
	if !ok || len(services) == 0 {
		t.Fatalf("expected discovered services for Go repo, got %#v", svcMap["services"])
	}
	ports, ok := svcMap["ports"].([]any)
	if !ok {
		t.Fatalf("expected non-nil ports array, got %#v", svcMap["ports"])
	}
	if len(ports) == 0 {
		t.Fatalf("expected at least 1 port entry for discovered Go service")
	}

	// 3. zenit_service_logs via CallLocalTool with live httptest healthUrl
	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer healthSrv.Close()

	firstSvc := services[0].(map[string]any)["spec"].(map[string]any)
	firstSvcID := firstSvc["id"].(string)

	logsRes := CallLocalTool(context.Background(), opts, "zenit_service_logs", map[string]any{
		"serviceId": firstSvcID,
		"healthUrl": healthSrv.URL,
	})
	if !logsRes.OK || logsRes.Error != "" {
		t.Fatalf("zenit_service_logs failed: %+v", logsRes)
	}
	logsMap := logsRes.Output.(map[string]any)
	if logsMap["healthOk"] != true || logsMap["httpStatus"] != float64(http.StatusOK) {
		t.Fatalf("expected healthy HTTP 200 probe, got %#v", logsMap)
	}

	// 4. zenit_worktree_list via CallLocalTool
	wtListRes := CallLocalTool(context.Background(), opts, "zenit_worktree_list", nil)
	if !wtListRes.OK || wtListRes.Error != "" {
		t.Fatalf("zenit_worktree_list failed: %+v", wtListRes)
	}
	wtListMap := wtListRes.Output.(map[string]any)
	wts := wtListMap["worktrees"].([]any)
	if len(wts) != 1 {
		t.Fatalf("expected 1 main worktree initially, got %d", len(wts))
	}

	// 5. zenit_worktree_create via CallLocalTool + verify .claude rejection
	wtCreateRes := CallLocalTool(context.Background(), opts, "zenit_worktree_create", map[string]any{
		"name":   "agent-qa",
		"branch": "feat/agent-qa",
	})
	if !wtCreateRes.OK || wtCreateRes.Error != "" {
		t.Fatalf("zenit_worktree_create failed: %+v", wtCreateRes)
	}
	wtCreated := wtCreateRes.Output.(map[string]any)
	if wtCreated["branch"] != "feat/agent-qa" || wtCreated["isManaged"] != true {
		t.Fatalf("unexpected created worktree: %#v", wtCreated)
	}

	// Verify list now shows 2 worktrees (1 managed)
	wtListAfter := CallLocalTool(context.Background(), opts, "zenit_worktree_list", nil)
	if !wtListAfter.OK {
		t.Fatalf("zenit_worktree_list after create failed: %+v", wtListAfter)
	}
	wtListAfterMap := wtListAfter.Output.(map[string]any)
	if len(wtListAfterMap["worktrees"].([]any)) != 2 || wtListAfterMap["managedCount"] != float64(1) {
		t.Fatalf("expected 2 worktrees (1 managed), got %#v", wtListAfterMap)
	}

	// Protected .git worktree name must be rejected
	protectedRes := CallLocalTool(context.Background(), opts, "zenit_worktree_create", map[string]any{
		"name": ".git",
	})
	if protectedRes.OK || protectedRes.Error == "" {
		t.Fatalf("expected error for protected .git worktree name, got %+v", protectedRes)
	}

	// Unknown tool returns OK=false and clean Error
	unknownRes := CallLocalTool(context.Background(), opts, "zenit_does_not_exist", nil)
	if unknownRes.OK || !strings.Contains(unknownRes.Error, "Unbekanntes Tool") {
		t.Fatalf("expected unknown tool error, got %+v", unknownRes)
	}
}

func TestProbeWorkspaceConfigsAndStdioServer(t *testing.T) {
	repoDir := createSampleGoRepo(t)
	testBin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	// 1. ProbeWorkspaceConfigs without .agent/mcp.json -> auto-includes native zenit-ops and performs real JSON-RPC 2.0 handshake returning 49 tools
	results, plan := ProbeWorkspaceConfigs(context.Background(), repoDir, testBin, nil, false)
	if len(plan) != 0 {
		t.Fatalf("native-only probe must not require confirmation, got plan %+v", plan)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 default probe result (zenit-ops), got %d: %+v", len(results), results)
	}
	native := results[0]
	if !native.OK {
		t.Fatalf("expected native zenit-ops probe OK=true, got error=%q (%+v)", native.Error, native)
	}
	if native.ID != "zenit-ops" || native.ServerName != "zenit-ops" {
		t.Fatalf("unexpected server identity: %+v", native)
	}
	if native.ProtocolVersion != protocolVersion {
		t.Fatalf("expected protocolVersion %q, got %q", protocolVersion, native.ProtocolVersion)
	}
	if native.ToolCount != 96 || len(native.Tools) != 96 {
		t.Fatalf("expected 96 tools from live JSON-RPC handshake, got toolCount=%d len=%d", native.ToolCount, len(native.Tools))
	}

	// 2. Write .agent/mcp.json with zenit-ops + a broken server + an HTTP server, and test filterIDs
	if err := os.MkdirAll(filepath.Join(repoDir, ".agent"), 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	mcpJSON := `{
  "mcpServers": {
    "zenit-ops": {
      "command": "zenit-ops",
      "args": ["mcp", "--workspace", "` + filepath.ToSlash(repoDir) + `"]
    },
    "missing-bin": {
      "command": "/nonexistent/zenit-missing-mcp-binary",
      "args": []
    },
    "remote-http": {
      "type": "http",
      "url": "https://example.invalid/mcp"
    }
  }
}`
	if err := os.WriteFile(filepath.Join(repoDir, ".agent", "mcp.json"), []byte(mcpJSON), 0o644); err != nil {
		t.Fatalf("write .agent/mcp.json: %v", err)
	}

	// Unconfirmed: repository-defined commands are only previewed, never spawned.
	preview, plan := ProbeWorkspaceConfigs(context.Background(), repoDir, testBin, nil, false)
	if preview != nil || len(plan) != 2 || plan[0].ID != "zenit-ops" || plan[1].ID != "missing-bin" ||
		plan[1].Command != "/nonexistent/zenit-missing-mcp-binary" || !strings.HasSuffix(plan[1].Source, filepath.Join(".agent", "mcp.json")) {
		t.Fatalf("expected preview of 2 repo commands and no results, got results=%+v plan=%+v", preview, plan)
	}

	allRes, _ := ProbeWorkspaceConfigs(context.Background(), repoDir, testBin, nil, true)
	if len(allRes) != 3 {
		t.Fatalf("expected 3 probe results, got %d: %+v", len(allRes), allRes)
	}
	byID := make(map[string]ProbeResult, len(allRes))
	for _, r := range allRes {
		byID[r.ID] = r
	}
	if !byID["zenit-ops"].OK || byID["zenit-ops"].ToolCount != 96 {
		t.Fatalf("expected zenit-ops OK with 96 tools, got %+v", byID["zenit-ops"])
	}
	if byID["missing-bin"].OK || byID["missing-bin"].Error == "" || byID["missing-bin"].Tools == nil {
		t.Fatalf("expected missing-bin failure with non-nil Tools slice, got %+v", byID["missing-bin"])
	}
	if byID["remote-http"].OK || byID["remote-http"].Error == "" {
		t.Fatalf("expected remote-http non-stdio message, got %+v", byID["remote-http"])
	}

	// 2b. Verify graceful fallback when only legacy .agents/mcp.json exists
	legacyRepo := createSampleGoRepo(t)
	if err := os.MkdirAll(filepath.Join(legacyRepo, ".agents"), 0o755); err != nil {
		t.Fatalf("mkdir .agents: %v", err)
	}
	legacyMCP := `{"mcpServers":{"remote-http":{"type":"http","url":"https://legacy.invalid/mcp"}}}`
	if err := os.WriteFile(filepath.Join(legacyRepo, ".agents", "mcp.json"), []byte(legacyMCP), 0o644); err != nil {
		t.Fatalf("write legacy .agents/mcp.json: %v", err)
	}
	legacyRes, _ := ProbeWorkspaceConfigs(context.Background(), legacyRepo, testBin, nil, false)
	if len(legacyRes) != 2 {
		t.Fatalf("expected 2 probe results from legacy .agents/mcp.json fallback (zenit-ops + remote-http), got %d: %+v", len(legacyRes), legacyRes)
	}

	// Filter to zenit-ops only
	filtered, _ := ProbeWorkspaceConfigs(context.Background(), repoDir, testBin, []string{"zenit-ops"}, true)
	if len(filtered) != 1 || filtered[0].ID != "zenit-ops" || !filtered[0].OK {
		t.Fatalf("expected filtered single OK zenit-ops result, got %+v", filtered)
	}

	// Non-matching filter returns non-nil empty slice
	empty, _ := ProbeWorkspaceConfigs(context.Background(), repoDir, testBin, []string{"does-not-exist"}, false)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice for unmatched filter, got %#v", empty)
	}

	// 3. ProbeStdioServer against a real external subprocess (sh script implementing JSON-RPC 2.0)
	if shPath, lookErr := exec.LookPath("sh"); lookErr == nil {
		mockScript := `
read line1
printf '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"mock-mcp","version":"0.1.0"}}}\n'
read line2
read line3
printf '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"mock_ping"},{"name":"mock_echo"}]}}\n'
`
		subRes := ProbeStdioServer(context.Background(), ProbeTarget{
			ID:      "mock-sh",
			Name:    "Mock Shell MCP",
			Command: shPath,
			Args:    []string{"-c", mockScript},
			Env:     map[string]string{"MOCK_SECRET": "super-secret-value-999"},
			WorkDir: repoDir,
		})
		if !subRes.OK {
			t.Fatalf("expected mock subprocess probe OK=true, got %+v", subRes)
		}
		if subRes.ServerName != "mock-mcp" || subRes.ServerVersion != "0.1.0" || subRes.ToolCount != 2 {
			t.Fatalf("unexpected mock subprocess probe result: %+v", subRes)
		}

		// Verify timeout terminates hanging subprocess cleanly without blocking
		shortCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		hangRes := ProbeStdioServer(shortCtx, ProbeTarget{
			ID:      "hang-sh",
			Name:    "Hanging MCP",
			Command: shPath,
			Args:    []string{"-c", "sleep 30"},
		})
		if hangRes.OK || hangRes.Error == "" {
			t.Fatalf("expected timeout failure for hanging subprocess, got %+v", hangRes)
		}
	}
}

func TestCallLocalTool_APIStudioAndBrowserAudit(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	fixtureFiles := map[string]string{
		"go.mod": "module example.com/apistudiofixture\n\ngo 1.24.0\n",
		"internal/http/routes.go": `package httpapi

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("POST /api/users", handleCreateUser)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {}
func handleCreateUser(w http.ResponseWriter, r *http.Request) {}
`,
		"web/routes.js": `const express = require('express');
const router = express.Router();
router.get('/api/users', listUsers);
router.delete('/api/users/:id', deleteUser);
module.exports = router;
`,
	}
	for rel, content := range fixtureFiles {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	opts := Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.3.0-test",
	}

	// 1. zenit_api_routes (unfiltered)
	routesRes := CallLocalTool(context.Background(), opts, "zenit_api_routes", nil)
	if !routesRes.OK || routesRes.Error != "" {
		t.Fatalf("zenit_api_routes failed: %+v", routesRes)
	}
	routesMap, ok := routesRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_api_routes, got %T", routesRes.Output)
	}
	if hint, _ := routesMap["baseUrlHint"].(string); !strings.HasPrefix(hint, "http://") {
		t.Fatalf("expected http:// baseUrlHint, got %#v", routesMap["baseUrlHint"])
	}
	totalCount, _ := routesMap["totalCount"].(float64)
	routesSlice, _ := routesMap["routes"].([]any)
	if int(totalCount) != 4 || len(routesSlice) != 4 {
		t.Fatalf("expected 4 discovered routes, got totalCount=%v len=%d (%#v)", totalCount, len(routesSlice), routesSlice)
	}

	// 2. zenit_api_routes filtered by method + path substring
	filteredRes := CallLocalTool(context.Background(), opts, "zenit_api_routes", map[string]any{
		"method": "post",
		"filter": "/users",
	})
	if !filteredRes.OK || filteredRes.Error != "" {
		t.Fatalf("zenit_api_routes filtered failed: %+v", filteredRes)
	}
	filteredMap := filteredRes.Output.(map[string]any)
	filteredRoutes := filteredMap["routes"].([]any)
	if filteredMap["totalCount"] != float64(1) || len(filteredRoutes) != 1 {
		t.Fatalf("expected 1 POST /users route, got %#v", filteredMap)
	}
	onlyRoute := filteredRoutes[0].(map[string]any)
	if onlyRoute["method"] != "POST" || onlyRoute["path"] != "/api/users" {
		t.Fatalf("unexpected filtered route: %#v", onlyRoute)
	}

	// 3. zenit_api_request against local httptest.NewServer on 127.0.0.1 with headers, body & assertions
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/users" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Zenit-Test") != "v1.3" {
			http.Error(w, "missing header", http.StatusBadRequest)
			return
		}
		bodyBytes, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Trace-Id", "trace-130")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true,"service":"zenit-api","echo":`+string(bodyBytes)+`}`)
	}))
	defer apiSrv.Close()

	reqRes := CallLocalTool(context.Background(), opts, "zenit_api_request", map[string]any{
		"method": "POST",
		"url":    apiSrv.URL + "/api/users",
		"headers": map[string]string{
			"X-Zenit-Test": "v1.3",
		},
		"body": `{"name":"Ada"}`,
		"assertions": []map[string]any{
			{"type": "status_eq", "expected": "201"},
			{"type": "json_field_eq", "target": "service", "expected": "zenit-api"},
			{"type": "json_field_eq", "target": "echo.name", "expected": "Ada"},
			{"type": "header_exists", "target": "X-Trace-Id"},
			{"type": "body_contains", "expected": "zenit-api"},
		},
	})
	if !reqRes.OK || reqRes.Error != "" {
		t.Fatalf("zenit_api_request failed: %+v", reqRes)
	}
	reqMap, ok := reqRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_api_request, got %T", reqRes.Output)
	}
	if reqMap["statusCode"] != float64(http.StatusCreated) {
		t.Fatalf("expected statusCode 201, got %#v", reqMap["statusCode"])
	}
	if reqMap["allPassed"] != true {
		t.Fatalf("expected allPassed=true, got %#v (assertions=%#v)", reqMap["allPassed"], reqMap["assertions"])
	}
	if preview, _ := reqMap["bodyPreview"].(string); !strings.Contains(preview, "zenit-api") {
		t.Fatalf("expected bodyPreview to contain zenit-api, got %q", preview)
	}
	if assertions, _ := reqMap["assertions"].([]any); len(assertions) != 5 {
		t.Fatalf("expected 5 assertion results, got %d", len(assertions))
	}

	// 4. zenit_api_request MUST block external non-loopback URLs (strict localOnly SSRF protection)
	ssrfRes := CallLocalTool(context.Background(), opts, "zenit_api_request", map[string]any{
		"method": "GET",
		"url":    "https://example.com/api/health",
	})
	if ssrfRes.OK || ssrfRes.Error == "" {
		t.Fatalf("expected external URL to be blocked by localOnly SSRF policy, got %+v", ssrfRes)
	}
	if !strings.Contains(strings.ToLower(ssrfRes.Error), "localonly") && !strings.Contains(strings.ToLower(ssrfRes.Error), "blocked") {
		t.Fatalf("expected localOnly SSRF error message, got %q", ssrfRes.Error)
	}

	// Missing url must fail cleanly
	missingURLRes := CallLocalTool(context.Background(), opts, "zenit_api_request", map[string]any{
		"method": "GET",
	})
	if missingURLRes.OK || !strings.Contains(missingURLRes.Error, "url") {
		t.Fatalf("expected missing url error, got %+v", missingURLRes)
	}

	// 5. zenit_browser_audit (live audit against httptest.NewServer when Chrome is available)
	noPageAudit := CallLocalTool(context.Background(), opts, "zenit_browser_audit", map[string]any{})
	if noPageAudit.OK || noPageAudit.Error == "" {
		t.Fatalf("expected error when calling zenit_browser_audit with no url and no loaded page, got %+v", noPageAudit)
	}

	if browser.FindBrowserBinary() != "" {
		auditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html>
<html>
<head><meta charset="utf-8"><title>Audit Test Page</title></head>
<body>
  <main>
    <h1>Audit Test</h1>
    <img id="hero-img" src="data:image/gif;base64,R0lGODlhAQABAAAAACw=">
  </main>
</body>
</html>`)
		}))
		defer auditSrv.Close()

		auditCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		auditRes := CallLocalTool(auditCtx, opts, "zenit_browser_audit", map[string]any{
			"url": auditSrv.URL,
		})
		if !auditRes.OK || auditRes.Error != "" {
			t.Fatalf("zenit_browser_audit failed: %+v", auditRes)
		}
		auditMap, ok := auditRes.Output.(map[string]any)
		if !ok {
			t.Fatalf("expected JSON object from zenit_browser_audit, got %T", auditRes.Output)
		}
		grade, _ := auditMap["grade"].(string)
		if grade == "" {
			t.Fatalf("expected non-empty grade in PageAuditReport, got %#v", auditMap)
		}
		if _, ok := auditMap["metrics"].(map[string]any); !ok {
			t.Fatalf("expected metrics object in PageAuditReport, got %#v", auditMap["metrics"])
		}
		findings, _ := auditMap["findings"].([]any)
		if len(findings) == 0 {
			t.Fatalf("expected at least 1 finding (missing alt / lang) in PageAuditReport, got none")
		}
		foundHeroSelector := false
		for _, raw := range findings {
			f, _ := raw.(map[string]any)
			if sel, _ := f["selector"].(string); sel == "#hero-img" {
				foundHeroSelector = true
				break
			}
		}
		if !foundHeroSelector {
			t.Fatalf("expected finding with CSS selector #hero-img, got %#v", findings)
		}
	}
}

func TestCallLocalTool_GraphV2Tools(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv2fixture\n\ngo 1.24.0\n")
	writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	return "user:" + id
}
`)
	writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2fixture/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	return s.store.FindUser(userID) != ""
}
`)
	writeFile("internal/auth/service_test.go", `package auth

import (
	"testing"
	"example.com/graphv2fixture/internal/db"
)

func TestAuthenticate(t *testing.T) {
	svc := NewService(db.NewStore())
	if !svc.Authenticate("42") {
		t.Fatal("expected auth success")
	}
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv2fixture/internal/auth"
)

func Register(mux *http.ServeMux, svc *auth.Service) {
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		_ = svc.Authenticate("1")
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv2fixture/internal/api"
	"example.com/graphv2fixture/internal/auth"
	"example.com/graphv2fixture/internal/db"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux, auth.NewService(db.NewStore()))
}
`)
	writeFile("internal/unused/orphan.go", `package unused

func UnusedHelper() string {
	return "orphan"
}
`)

	hasGit := false
	if _, err := exec.LookPath("git"); err == nil {
		hasGit = true
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=Zenit Tester",
				"GIT_AUTHOR_EMAIL=tester@zenit.local",
				"GIT_COMMITTER_NAME=Zenit Tester",
				"GIT_COMMITTER_EMAIL=tester@zenit.local",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
			}
		}

		runGit("init")
		runGit("add", ".")
		runGit("commit", "-m", "initial commit")

		// Two co-change commits modifying db/store.go and auth/service.go together
		writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// v2 lookup
	return "user:" + id
}
`)
		writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2fixture/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	// v2 auth check
	return s.store.FindUser(userID) != ""
}
`)
		runGit("add", "internal/db/store.go", "internal/auth/service.go")
		runGit("commit", "-m", "update auth and store v2")

		writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// v3 lookup
	return "user:" + id
}
`)
		writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2fixture/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	// v3 auth check
	return s.store.FindUser(userID) != ""
}
`)
		runGit("add", "internal/db/store.go", "internal/auth/service.go")
		runGit("commit", "-m", "update auth and store v3")
	}

	opts := Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.4.0-test",
	}

	// 1. zenit_graph_impact
	impactRes := CallLocalTool(context.Background(), opts, "zenit_graph_impact", map[string]any{
		"targets": []string{"internal/db/store.go"},
		"maxHops": 3,
	})
	if !impactRes.OK || impactRes.Error != "" {
		t.Fatalf("zenit_graph_impact failed: %+v", impactRes)
	}
	impactMap, ok := impactRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_impact, got %T", impactRes.Output)
	}
	if level, _ := impactMap["riskLevel"].(string); level == "" {
		t.Fatalf("expected non-empty riskLevel, got %#v", impactMap)
	}
	if seeds, _ := impactMap["resolvedSeeds"].([]any); len(seeds) != 1 {
		t.Fatalf("expected 1 resolvedSeed, got %#v", impactMap["resolvedSeeds"])
	}
	if affected, _ := impactMap["affectedNodes"].([]any); len(affected) == 0 {
		t.Fatalf("expected downstream affectedNodes for internal/db/store.go, got none: %#v", impactMap)
	}
	if cmds, _ := impactMap["recommendedCommands"].([]any); len(cmds) == 0 {
		t.Fatalf("expected recommendedCommands for Go impact, got none: %#v", impactMap)
	}

	// Missing targets must error cleanly
	badImpact := CallLocalTool(context.Background(), opts, "zenit_graph_impact", map[string]any{})
	if badImpact.OK || !strings.Contains(badImpact.Error, "targets") {
		t.Fatalf("expected validation error for missing targets, got %+v", badImpact)
	}

	// 2. zenit_graph_diff_impact (modify internal/db/store.go without committing)
	if hasGit {
		writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// uncommitted live diff
	return "user:" + id
}
`)
		diffRes := CallLocalTool(context.Background(), opts, "zenit_graph_diff_impact", map[string]any{
			"maxHops": 3,
		})
		if !diffRes.OK || diffRes.Error != "" {
			t.Fatalf("zenit_graph_diff_impact failed: %+v", diffRes)
		}
		diffMap, ok := diffRes.Output.(map[string]any)
		if !ok {
			t.Fatalf("expected JSON object from zenit_graph_diff_impact, got %T", diffRes.Output)
		}
		if seeds, _ := diffMap["resolvedSeeds"].([]any); len(seeds) == 0 {
			t.Fatalf("expected resolvedSeeds from uncommitted git diff, got %#v", diffMap)
		}
		if affected, _ := diffMap["affectedNodes"].([]any); len(affected) == 0 {
			t.Fatalf("expected affectedNodes from uncommitted git diff, got %#v", diffMap)
		}
	}

	// 3. zenit_graph_context_pack
	packRes := CallLocalTool(context.Background(), opts, "zenit_graph_context_pack", map[string]any{
		"task":            "Fix Authenticate user lookup",
		"focusFiles":      []string{"internal/auth/service.go"},
		"maxTokens":       2500,
		"maxFiles":        5,
		"includeSnippets": true,
		"includeTests":    true,
	})
	if !packRes.OK || packRes.Error != "" {
		t.Fatalf("zenit_graph_context_pack failed: %+v", packRes)
	}
	packMap, ok := packRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_context_pack, got %T", packRes.Output)
	}
	if files, _ := packMap["files"].([]any); len(files) == 0 {
		t.Fatalf("expected packed files, got %#v", packMap)
	}
	if md, _ := packMap["promptMarkdown"].(string); !strings.Contains(md, "internal/auth/service.go") {
		t.Fatalf("expected promptMarkdown containing internal/auth/service.go, got:\n%s", md)
	}
	if budget, _ := packMap["tokenBudget"].(float64); int(budget) != 2500 {
		t.Fatalf("expected tokenBudget 2500, got %v", budget)
	}

	// Missing task must error cleanly
	badPack := CallLocalTool(context.Background(), opts, "zenit_graph_context_pack", map[string]any{})
	if badPack.OK || !strings.Contains(badPack.Error, "task") {
		t.Fatalf("expected validation error for missing task, got %+v", badPack)
	}

	// 4. zenit_graph_analytics (without orphans and with orphans)
	anNoOrphans := CallLocalTool(context.Background(), opts, "zenit_graph_analytics", map[string]any{})
	if !anNoOrphans.OK || anNoOrphans.Error != "" {
		t.Fatalf("zenit_graph_analytics failed: %+v", anNoOrphans)
	}
	anMap, ok := anNoOrphans.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_analytics, got %T", anNoOrphans.Output)
	}
	if grade, _ := anMap["healthGrade"].(string); grade == "" {
		t.Fatalf("expected non-empty healthGrade, got %#v", anMap)
	}
	if _, hasOrphans := anMap["orphans"]; hasOrphans {
		t.Fatalf("expected orphans to be omitted when includeOrphans=false, got %#v", anMap["orphans"])
	}
	if topPR, _ := anMap["topPageRank"].([]any); len(topPR) == 0 {
		t.Fatalf("expected non-empty topPageRank, got %#v", anMap)
	}
	if subs, _ := anMap["subsystems"].([]any); len(subs) == 0 {
		t.Fatalf("expected non-empty subsystems, got %#v", anMap)
	}

	anWithOrphans := CallLocalTool(context.Background(), opts, "zenit_graph_analytics", map[string]any{
		"includeOrphans": true,
	})
	if !anWithOrphans.OK || anWithOrphans.Error != "" {
		t.Fatalf("zenit_graph_analytics(includeOrphans=true) failed: %+v", anWithOrphans)
	}
	anOrphMap := anWithOrphans.Output.(map[string]any)
	orphansSlice, ok := anOrphMap["orphans"].([]any)
	if !ok {
		t.Fatalf("expected orphans array when includeOrphans=true, got %#v", anOrphMap["orphans"])
	}
	foundUnused := false
	for _, raw := range orphansSlice {
		o, _ := raw.(map[string]any)
		if f, _ := o["file"].(string); strings.Contains(f, "internal/unused/orphan.go") {
			foundUnused = true
			break
		}
	}
	if !foundUnused {
		t.Fatalf("expected internal/unused/orphan.go in orphans, got %#v", orphansSlice)
	}

	// 5. zenit_graph_symbol
	symRes := CallLocalTool(context.Background(), opts, "zenit_graph_symbol", map[string]any{
		"symbol": "Authenticate",
	})
	if !symRes.OK || symRes.Error != "" {
		t.Fatalf("zenit_graph_symbol failed: %+v", symRes)
	}
	symMap, ok := symRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_symbol, got %T", symRes.Output)
	}
	if symMap["found"] != true {
		t.Fatalf("expected symbol Authenticate to be found, got %#v", symMap)
	}
	if matches, _ := symMap["matches"].([]any); len(matches) == 0 {
		t.Fatalf("expected non-empty matches for Authenticate, got %#v", symMap)
	}
	if owners, _ := symMap["ownerNodes"].([]any); len(owners) == 0 {
		t.Fatalf("expected non-empty ownerNodes for Authenticate, got %#v", symMap)
	}

	// Missing symbol must error cleanly
	badSym := CallLocalTool(context.Background(), opts, "zenit_graph_symbol", map[string]any{})
	if badSym.OK || !strings.Contains(badSym.Error, "symbol") {
		t.Fatalf("expected validation error for missing symbol, got %+v", badSym)
	}

	// 6. zenit_graph_hotspots
	hotRes := CallLocalTool(context.Background(), opts, "zenit_graph_hotspots", map[string]any{
		"limit": 5,
	})
	if !hotRes.OK || hotRes.Error != "" {
		t.Fatalf("zenit_graph_hotspots failed: %+v", hotRes)
	}
	hotMap, ok := hotRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_hotspots, got %T", hotRes.Output)
	}
	if _, ok := hotMap["hotspots"].([]any); !ok {
		t.Fatalf("expected hotspots array, got %#v", hotMap)
	}
	if _, ok := hotMap["coChanges"].([]any); !ok {
		t.Fatalf("expected coChanges array, got %#v", hotMap)
	}
	if hasGit {
		if commits, _ := hotMap["totalCommitsAnalyzed"].(float64); int(commits) < 3 {
			t.Fatalf("expected totalCommitsAnalyzed >= 3, got %v", commits)
		}
		if hs, _ := hotMap["hotspots"].([]any); len(hs) == 0 {
			t.Fatalf("expected git churn hotspots for repeatedly committed files, got %#v", hotMap)
		}
		if cc, _ := hotMap["coChanges"].([]any); len(cc) == 0 {
			t.Fatalf("expected co-change pairs for co-committed auth/db files, got %#v", hotMap)
		}
	}
}

func TestCallLocalTool_GraphV3Tools(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv3fixture\n\ngo 1.24.0\n")
	writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	return "user:" + id
}
`)
	writeFile("internal/auth/service.go", `package auth

import "example.com/graphv3fixture/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	return s.store.FindUser(userID) != ""
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv3fixture/internal/auth"
)

func Register(mux *http.ServeMux, svc *auth.Service) {
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		_ = svc.Authenticate("1")
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv3fixture/internal/api"
	"example.com/graphv3fixture/internal/auth"
	"example.com/graphv3fixture/internal/db"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux, auth.NewService(db.NewStore()))
}
`)

	opts := Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.5.0-test",
	}

	// 1. zenit_graph_subgraph
	subRes := CallLocalTool(context.Background(), opts, "zenit_graph_subgraph", map[string]any{
		"seeds":     []string{"internal/auth/service.go"},
		"direction": "both",
		"maxHops":   2,
		"maxNodes":  25,
	})
	if !subRes.OK || subRes.Error != "" {
		t.Fatalf("zenit_graph_subgraph failed: %+v", subRes)
	}
	subMap, ok := subRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_subgraph, got %T", subRes.Output)
	}
	if nodes, _ := subMap["nodes"].([]any); len(nodes) < 2 {
		t.Fatalf("expected >= 2 nodes in subgraph, got %#v", subMap["nodes"])
	}
	if edges, _ := subMap["edges"].([]any); len(edges) == 0 {
		t.Fatalf("expected non-empty edges in subgraph, got %#v", subMap["edges"])
	}
	if _, ok := subMap["entryPoints"].([]any); !ok {
		t.Fatalf("expected entryPoints array in subgraph, got %#v", subMap["entryPoints"])
	}
	if _, ok := subMap["leafNodes"].([]any); !ok {
		t.Fatalf("expected leafNodes array in subgraph, got %#v", subMap["leafNodes"])
	}
	if mermaid, _ := subMap["mermaid"].(string); !strings.Contains(mermaid, "flowchart LR") {
		t.Fatalf("expected Mermaid flowchart in subgraph, got:\n%s", mermaid)
	}
	if summary, _ := subMap["summary"].(string); strings.TrimSpace(summary) == "" {
		t.Fatalf("expected non-empty summary in subgraph")
	}

	// Subgraph validation errors
	badSubMissing := CallLocalTool(context.Background(), opts, "zenit_graph_subgraph", map[string]any{})
	if badSubMissing.OK || !strings.Contains(badSubMissing.Error, "seeds") {
		t.Fatalf("expected error for missing seeds, got %+v", badSubMissing)
	}
	badSubDir := CallLocalTool(context.Background(), opts, "zenit_graph_subgraph", map[string]any{
		"seeds":     []string{"internal/auth/service.go"},
		"direction": "sideways",
	})
	if badSubDir.OK || !strings.Contains(badSubDir.Error, "direction") {
		t.Fatalf("expected error for invalid direction, got %+v", badSubDir)
	}

	// 2. zenit_graph_arch_check (default without rules, with includeRules=true, and with custom forbidden edge)
	archRes := CallLocalTool(context.Background(), opts, "zenit_graph_arch_check", map[string]any{})
	if !archRes.OK || archRes.Error != "" {
		t.Fatalf("zenit_graph_arch_check failed: %+v", archRes)
	}
	archMap, ok := archRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_arch_check, got %T", archRes.Output)
	}
	if grade, _ := archMap["grade"].(string); grade == "" {
		t.Fatalf("expected non-empty grade in arch_check, got %#v", archMap)
	}
	if archMap["passed"] != true {
		t.Fatalf("expected clean fixture to pass smart defaults, got %#v", archMap)
	}
	if _, hasRules := archMap["rules"]; hasRules {
		t.Fatalf("expected rules to be omitted when includeRules=false, got %#v", archMap["rules"])
	}

	archWithRules := CallLocalTool(context.Background(), opts, "zenit_graph_arch_check", map[string]any{
		"includeRules": true,
	})
	if !archWithRules.OK || archWithRules.Error != "" {
		t.Fatalf("zenit_graph_arch_check(includeRules=true) failed: %+v", archWithRules)
	}
	archRulesMap := archWithRules.Output.(map[string]any)
	if rulesSlice, _ := archRulesMap["rules"].([]any); len(rulesSlice) == 0 {
		t.Fatalf("expected rules array when includeRules=true, got %#v", archRulesMap["rules"])
	}

	// Add custom rule forbidding auth -> db and confirm critical violation is detected
	writeFile(".agent/arch-rules.json", `{
  "version": "1",
  "rules": [
    {
      "id": "no-auth-to-db",
      "name": "Auth darf nicht direkt auf DB zugreifen",
      "kind": "forbid_edge",
      "severity": "critical",
      "fromPattern": "internal/auth/**",
      "toPattern": "internal/db/**",
      "enabled": true
    }
  ]
}`)
	archFailRes := CallLocalTool(context.Background(), opts, "zenit_graph_arch_check", map[string]any{
		"includeRules": true,
	})
	if !archFailRes.OK || archFailRes.Error != "" {
		t.Fatalf("zenit_graph_arch_check with custom rule failed: %+v", archFailRes)
	}
	archFailMap := archFailRes.Output.(map[string]any)
	if archFailMap["passed"] != false {
		t.Fatalf("expected passed=false on forbidden edge violation, got %#v", archFailMap)
	}
	if viols, _ := archFailMap["violations"].([]any); len(viols) == 0 {
		t.Fatalf("expected violations for forbidden auth->db edge, got %#v", archFailMap)
	}

	// 3. zenit_graph_communities
	commRes := CallLocalTool(context.Background(), opts, "zenit_graph_communities", map[string]any{})
	if !commRes.OK || commRes.Error != "" {
		t.Fatalf("zenit_graph_communities failed: %+v", commRes)
	}
	commMap, ok := commRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_communities, got %T", commRes.Output)
	}
	if _, ok := commMap["modularity"].(float64); !ok {
		t.Fatalf("expected numeric modularity Q, got %#v", commMap["modularity"])
	}
	if comms, _ := commMap["communities"].([]any); len(comms) == 0 {
		t.Fatalf("expected non-empty communities, got %#v", commMap)
	}
	if _, ok := commMap["bridgeNodes"].([]any); !ok {
		t.Fatalf("expected bridgeNodes array, got %#v", commMap["bridgeNodes"])
	}
	if _, ok := commMap["misplacedFiles"].([]any); !ok {
		t.Fatalf("expected misplacedFiles array, got %#v", commMap["misplacedFiles"])
	}
	if summary, _ := commMap["summary"].(string); strings.TrimSpace(summary) == "" {
		t.Fatalf("expected non-empty summary in CommunityReport")
	}

	// 4. zenit_graph_history
	histRes := CallLocalTool(context.Background(), opts, "zenit_graph_history", map[string]any{
		"limit": 10,
	})
	if !histRes.OK || histRes.Error != "" {
		t.Fatalf("zenit_graph_history failed: %+v", histRes)
	}
	histMap, ok := histRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_history, got %T", histRes.Output)
	}
	if pts, _ := histMap["points"].([]any); len(pts) == 0 {
		t.Fatalf("expected at least 1 recorded checkpoint in history, got %#v", histMap)
	}
	if _, ok := histMap["latest"].(map[string]any); !ok {
		t.Fatalf("expected latest checkpoint object, got %#v", histMap["latest"])
	}
	if _, ok := histMap["delta"].(map[string]any); !ok {
		t.Fatalf("expected delta object, got %#v", histMap["delta"])
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".zenit-graph", "history.jsonl")); err != nil {
		t.Fatalf("expected .zenit-graph/history.jsonl to be written: %v", err)
	}

	badHist := CallLocalTool(context.Background(), opts, "zenit_graph_history", map[string]any{
		"limit": -1,
	})
	if badHist.OK || !strings.Contains(badHist.Error, "limit") {
		t.Fatalf("expected error for negative limit, got %+v", badHist)
	}

	// 5. zenit_graph_export (mermaid, dot, markdown)
	for _, tc := range []struct {
		format      string
		clusterBy   string
		wantContain string
	}{
		{format: "mermaid", clusterBy: "subsystem", wantContain: "flowchart LR"},
		{format: "dot", clusterBy: "community", wantContain: "digraph ZenitCodeGraph"},
		{format: "markdown", clusterBy: "none", wantContain: "# Architecture Digest"},
	} {
		expRes := CallLocalTool(context.Background(), opts, "zenit_graph_export", map[string]any{
			"format":    tc.format,
			"maxHops":   2,
			"maxNodes":  30,
			"clusterBy": tc.clusterBy,
		})
		if !expRes.OK || expRes.Error != "" {
			t.Fatalf("zenit_graph_export(%s) failed: %+v", tc.format, expRes)
		}
		expMap, ok := expRes.Output.(map[string]any)
		if !ok {
			t.Fatalf("expected JSON object from zenit_graph_export(%s), got %T", tc.format, expRes.Output)
		}
		if gotFmt, _ := expMap["format"].(string); gotFmt != tc.format {
			t.Fatalf("expected format %q, got %q", tc.format, gotFmt)
		}
		if content, _ := expMap["content"].(string); !strings.Contains(content, tc.wantContain) {
			t.Fatalf("export(%s) content missing %q:\n%s", tc.format, tc.wantContain, content)
		}
	}

	badExpFmt := CallLocalTool(context.Background(), opts, "zenit_graph_export", map[string]any{
		"format": "svg",
	})
	if badExpFmt.OK || !strings.Contains(badExpFmt.Error, "Format") {
		t.Fatalf("expected error for invalid export format, got %+v", badExpFmt)
	}
}

func TestCallLocalTool_GraphV4Tools(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv4fixture\n\ngo 1.24.0\n")
	writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) ListUsers() []string {
	return []string{"alice", "bob"}
}
`)
	writeFile("internal/auth/service.go", `package auth

import "example.com/graphv4fixture/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	return len(s.store.ListUsers()) > 0 && userID != ""
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv4fixture/internal/auth"
)

func Register(mux *http.ServeMux, svc *auth.Service) {
	mux.HandleFunc("GET /api/users", func(w http.ResponseWriter, r *http.Request) {
		_ = svc.Authenticate("1")
	})
	mux.HandleFunc("GET /api/admin/orphan", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv4fixture/internal/api"
	"example.com/graphv4fixture/internal/auth"
	"example.com/graphv4fixture/internal/db"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux, auth.NewService(db.NewStore()))
}
`)
	writeFile("frontend/src/api.ts", `export async function loadUsers() {
  return fetch('/api/users');
}

export async function loadMissing() {
  return fetch('/api/nonexistent-endpoint');
}
`)

	opts := Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.6.0-test",
	}

	// 1. zenit_graph_gql (empty query returns presets + top nodes; structured query filters)
	gqlEmptyRes := CallLocalTool(context.Background(), opts, "zenit_graph_gql", map[string]any{})
	if !gqlEmptyRes.OK || gqlEmptyRes.Error != "" {
		t.Fatalf("zenit_graph_gql(empty) failed: %+v", gqlEmptyRes)
	}
	gqlEmptyMap, ok := gqlEmptyRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_gql, got %T", gqlEmptyRes.Output)
	}
	if presets, _ := gqlEmptyMap["presets"].([]any); len(presets) != 8 {
		t.Fatalf("expected 8 GQL presets, got %d (%#v)", len(presets), gqlEmptyMap["presets"])
	}
	if resObj, _ := gqlEmptyMap["result"].(map[string]any); resObj == nil {
		t.Fatalf("expected result object in zenit_graph_gql response, got %#v", gqlEmptyMap)
	}

	gqlRes := CallLocalTool(context.Background(), opts, "zenit_graph_gql", map[string]any{
		"query": "kind:file sort:pagerank limit:10",
	})
	if !gqlRes.OK || gqlRes.Error != "" {
		t.Fatalf("zenit_graph_gql(query) failed: %+v", gqlRes)
	}
	gqlMap := gqlRes.Output.(map[string]any)
	gqlResult := gqlMap["result"].(map[string]any)
	if nodes, _ := gqlResult["nodes"].([]any); len(nodes) == 0 {
		t.Fatalf("expected matching file nodes from zenit_graph_gql, got %#v", gqlResult)
	}
	if _, ok := gqlResult["durationUs"].(float64); !ok {
		t.Fatalf("expected numeric durationUs in GQL result, got %#v", gqlResult["durationUs"])
	}

	// 2. zenit_graph_contracts
	contractsRes := CallLocalTool(context.Background(), opts, "zenit_graph_contracts", map[string]any{})
	if !contractsRes.OK || contractsRes.Error != "" {
		t.Fatalf("zenit_graph_contracts failed: %+v", contractsRes)
	}
	contractsMap, ok := contractsRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_contracts, got %T", contractsRes.Output)
	}
	if matched, _ := contractsMap["matchedCount"].(float64); int(matched) < 1 {
		t.Fatalf("expected at least 1 matched contract (/api/users), got %#v", contractsMap)
	}
	if broken, _ := contractsMap["brokenCallCount"].(float64); int(broken) < 1 {
		t.Fatalf("expected at least 1 broken frontend call (/api/nonexistent-endpoint), got %#v", contractsMap)
	}
	if unused, _ := contractsMap["unusedRouteCount"].(float64); int(unused) < 1 {
		t.Fatalf("expected at least 1 unused backend route (/api/admin/orphan), got %#v", contractsMap)
	}
	if grade, _ := contractsMap["healthGrade"].(string); grade == "" {
		t.Fatalf("expected non-empty healthGrade, got %#v", contractsMap)
	}
	if _, ok := contractsMap["coveragePercent"].(float64); !ok {
		t.Fatalf("expected numeric coveragePercent, got %#v", contractsMap["coveragePercent"])
	}

	// 3. zenit_graph_plan
	planRes := CallLocalTool(context.Background(), opts, "zenit_graph_plan", map[string]any{
		"task":       "Extend user authentication endpoint and frontend API client",
		"focusFiles": []string{"internal/auth/service.go"},
		"maxSteps":   8,
	})
	if !planRes.OK || planRes.Error != "" {
		t.Fatalf("zenit_graph_plan failed: %+v", planRes)
	}
	planMap, ok := planRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_plan, got %T", planRes.Output)
	}
	if steps, _ := planMap["steps"].([]any); len(steps) == 0 {
		t.Fatalf("expected non-empty ordered steps in task plan, got %#v", planMap)
	}
	if md, _ := planMap["planMarkdown"].(string); !strings.Contains(md, "# Ausführungsplan") {
		t.Fatalf("expected PlanMarkdown with '# Ausführungsplan', got:\n%s", md)
	}
	if _, ok := planMap["affectedTests"].([]any); !ok {
		t.Fatalf("expected affectedTests array, got %#v", planMap["affectedTests"])
	}
	if _, ok := planMap["coChangeChecklist"].([]any); !ok {
		t.Fatalf("expected coChangeChecklist array, got %#v", planMap["coChangeChecklist"])
	}

	badPlan := CallLocalTool(context.Background(), opts, "zenit_graph_plan", map[string]any{})
	if badPlan.OK || !strings.Contains(badPlan.Error, "task") {
		t.Fatalf("expected validation error for missing task, got %+v", badPlan)
	}

	// 4. zenit_graph_alerts (default + refresh=true)
	alertsRes := CallLocalTool(context.Background(), opts, "zenit_graph_alerts", map[string]any{
		"refresh": true,
	})
	if !alertsRes.OK || alertsRes.Error != "" {
		t.Fatalf("zenit_graph_alerts failed: %+v", alertsRes)
	}
	alertsMap, ok := alertsRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_alerts, got %T", alertsRes.Output)
	}
	if _, ok := alertsMap["alerts"].([]any); !ok {
		t.Fatalf("expected alerts array, got %#v", alertsMap["alerts"])
	}
	if _, ok := alertsMap["untestedHotspots"].([]any); !ok {
		t.Fatalf("expected untestedHotspots array, got %#v", alertsMap["untestedHotspots"])
	}
	if _, ok := alertsMap["healthScore"].(float64); !ok {
		t.Fatalf("expected numeric healthScore, got %#v", alertsMap["healthScore"])
	}
	if _, ok := alertsMap["guardCompliance"].(float64); !ok {
		t.Fatalf("expected numeric guardCompliance, got %#v", alertsMap["guardCompliance"])
	}
	if _, ok := alertsMap["contractCoverage"].(float64); !ok {
		t.Fatalf("expected numeric contractCoverage, got %#v", alertsMap["contractCoverage"])
	}
	if summary, _ := alertsMap["summary"].(string); strings.TrimSpace(summary) == "" {
		t.Fatalf("expected non-empty summary in BackgroundIntelReport")
	}

	// 5. zenit_graph_callchain
	chainRes := CallLocalTool(context.Background(), opts, "zenit_graph_callchain", map[string]any{
		"from":     "cmd/app/main.go",
		"to":       "internal/db/store.go",
		"maxPaths": 3,
		"maxHops":  6,
	})
	if !chainRes.OK || chainRes.Error != "" {
		t.Fatalf("zenit_graph_callchain failed: %+v", chainRes)
	}
	chainMap, ok := chainRes.Output.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object from zenit_graph_callchain, got %T", chainRes.Output)
	}
	if chainMap["found"] != true {
		t.Fatalf("expected callchain found=true between cmd/app/main.go and internal/db/store.go, got %#v", chainMap)
	}
	if paths, _ := chainMap["paths"].([]any); len(paths) == 0 {
		t.Fatalf("expected non-empty paths in callchain report, got %#v", chainMap)
	}
	if mermaid, _ := chainMap["mermaid"].(string); !strings.Contains(mermaid, "flowchart LR") {
		t.Fatalf("expected Mermaid flowchart in callchain report, got:\n%s", mermaid)
	}

	badChain := CallLocalTool(context.Background(), opts, "zenit_graph_callchain", map[string]any{
		"from": "cmd/app/main.go",
	})
	if badChain.OK || !strings.Contains(badChain.Error, "to") {
		t.Fatalf("expected validation error for missing 'to', got %+v", badChain)
	}
}

func TestServeStdio_GraphV5ToolsJSONRPC(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary required for Graph Engine v5 MCP test")
	}

	dataDir := t.TempDir()
	repoDir := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Zenit Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Zenit Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	writeFile("go.mod", "module example.com/graphv5mcp\n\ngo 1.24.0\n")
	writeFile("internal/billing/invoice.go", `package billing

import "strings"

type InvoiceRecord struct {
	CustomerID string
	Currency   string
	AmountCents int64
	Reference  string
}

func FormatInvoiceReference(rec InvoiceRecord) string {
	customer := strings.TrimSpace(strings.ToUpper(rec.CustomerID))
	currency := strings.TrimSpace(strings.ToUpper(rec.Currency))
	reference := strings.TrimSpace(rec.Reference)
	if customer == "" {
		customer = "UNKNOWN"
	}
	if currency == "" {
		currency = "EUR"
	}
	if reference == "" {
		reference = "INV-DEFAULT"
	}
	return customer + "-" + currency + "-" + reference
}

func CalculateInvoiceTotal(items []int64, taxPercent int64) int64 {
	var subtotal int64
	for _, item := range items {
		if item > 0 {
			subtotal += item
		}
	}
	tax := (subtotal * taxPercent) / 100
	return subtotal + tax
}
`)
	// Near-duplicate file (>= 20 non-empty lines, high token & shingle overlap)
	writeFile("internal/billing/receipt.go", `package billing

import "strings"

type ReceiptRecord struct {
	CustomerID  string
	Currency    string
	AmountCents int64
	Reference   string
}

func FormatReceiptReference(rec ReceiptRecord) string {
	customer := strings.TrimSpace(strings.ToUpper(rec.CustomerID))
	currency := strings.TrimSpace(strings.ToUpper(rec.Currency))
	reference := strings.TrimSpace(rec.Reference)
	if customer == "" {
		customer = "UNKNOWN"
	}
	if currency == "" {
		currency = "EUR"
	}
	if reference == "" {
		reference = "RCP-DEFAULT"
	}
	return customer + "-" + currency + "-" + reference
}

func CalculateReceiptTotal(items []int64, taxPercent int64) int64 {
	var subtotal int64
	for _, item := range items {
		if item > 0 {
			subtotal += item
		}
	}
	tax := (subtotal * taxPercent) / 100
	return subtotal + tax
}
`)
	writeFile("internal/billing/invoice_test.go", `package billing

import "testing"

func TestFormatInvoiceReference(t *testing.T) {
	got := FormatInvoiceReference(InvoiceRecord{CustomerID: "acme", Currency: "eur", Reference: "001"})
	if got != "ACME-EUR-001" {
		t.Fatalf("unexpected ref: %s", got)
	}
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv5mcp/internal/billing"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/invoices", func(w http.ResponseWriter, r *http.Request) {
		_ = billing.FormatInvoiceReference(billing.InvoiceRecord{CustomerID: "c1"})
		w.WriteHeader(http.StatusOK)
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv5mcp/internal/api"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux)
}
`)

	runGit("init")
	runGit("add", ".")
	runGit("commit", "-m", "initial billing architecture")

	// Second commit adding a new symbol & route so HEAD~1 architectural diff has concrete deltas.
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv5mcp/internal/billing"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/invoices", func(w http.ResponseWriter, r *http.Request) {
		_ = billing.FormatInvoiceReference(billing.InvoiceRecord{CustomerID: "c1"})
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/invoices/recalculate", handleRecalculate)
}

func handleRecalculate(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = billing.CalculateInvoiceTotal([]int64{100, 200}, 19)
	}
	w.WriteHeader(http.StatusAccepted)
}
`)
	runGit("add", "internal/api/routes.go")
	runGit("commit", "-m", "add recalculate endpoint")

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.7.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	outScanner := bufio.NewScanner(outReader)
	outScanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	callToolJSON := func(id int, name string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		params := map[string]any{"name": name}
		if args != nil {
			params["arguments"] = args
		}
		raw, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  params,
		})
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		if _, err := io.WriteString(inWriter, string(raw)+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
		if !outScanner.Scan() {
			t.Fatalf("expected response for %s, scanner ended (err=%v)", name, outScanner.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(outScanner.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response for %s: %v", name, err)
		}
		if resp["error"] != nil {
			t.Fatalf("tool %s returned JSON-RPC error: %#v", name, resp["error"])
		}
		result := resp["result"].(map[string]any)
		isErr := result["isError"].(bool)
		content := result["content"].([]any)
		text := content[0].(map[string]any)["text"].(string)
		if isErr {
			return nil, text, true
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			t.Fatalf("tool %s returned non-JSON text: %v\n%s", name, err, text)
		}
		return parsed, text, false
	}

	// 1a. zenit_graph_similar (file mode)
	simMap, simRaw, isErr := callToolJSON(1, "zenit_graph_similar", map[string]any{
		"file":  "internal/billing/invoice.go",
		"limit": 5,
	})
	if isErr {
		t.Fatalf("zenit_graph_similar(file) failed: %s", simRaw)
	}
	if target, _ := simMap["targetFile"].(string); target != "internal/billing/invoice.go" {
		t.Fatalf("expected targetFile internal/billing/invoice.go, got %#v", simMap["targetFile"])
	}
	matches, _ := simMap["matches"].([]any)
	if len(matches) == 0 {
		t.Fatalf("expected similar matches for invoice.go, got %#v", simMap)
	}
	firstMatch := matches[0].(map[string]any)
	if firstMatch["file"] != "internal/billing/receipt.go" {
		t.Fatalf("expected top similar file internal/billing/receipt.go, got %#v", firstMatch)
	}

	// 1b. zenit_graph_similar (duplicates mode)
	dupMap, dupRaw, isErr := callToolJSON(2, "zenit_graph_similar", map[string]any{
		"duplicates":     true,
		"min_similarity": 0.40,
		"limit":          10,
	})
	if isErr {
		t.Fatalf("zenit_graph_similar(duplicates) failed: %s", dupRaw)
	}
	pairs, _ := dupMap["pairs"].([]any)
	if len(pairs) == 0 {
		t.Fatalf("expected near-duplicate pair between invoice.go and receipt.go, got %#v", dupMap)
	}
	if dupCount, _ := dupMap["duplicateCount"].(float64); int(dupCount) < 1 {
		t.Fatalf("expected duplicateCount >= 1, got %#v", dupMap["duplicateCount"])
	}

	// 1c. zenit_graph_similar validation error
	_, simErrText, isErr := callToolJSON(3, "zenit_graph_similar", map[string]any{
		"min_similarity": 1.5,
	})
	if !isErr || !strings.Contains(simErrText, "min_similarity") {
		t.Fatalf("expected validation error for min_similarity=1.5, got isErr=%v text=%q", isErr, simErrText)
	}

	// 2. zenit_graph_git_diff
	diffMap, diffRaw, isErr := callToolJSON(4, "zenit_graph_git_diff", map[string]any{
		"base_ref": "HEAD~1",
	})
	if isErr {
		t.Fatalf("zenit_graph_git_diff failed: %s", diffRaw)
	}
	if diffMap["baseRef"] != "HEAD~1" {
		t.Fatalf("expected baseRef HEAD~1, got %#v", diffMap["baseRef"])
	}
	if changed, _ := diffMap["changedFiles"].(float64); int(changed) < 1 {
		t.Fatalf("expected changedFiles >= 1, got %#v", diffMap)
	}
	if addedSyms, _ := diffMap["addedSymbols"].(float64); int(addedSyms) < 1 {
		t.Fatalf("expected addedSymbols >= 1, got %#v", diffMap)
	}
	if newRoutes, _ := diffMap["newRoutes"].([]any); len(newRoutes) == 0 {
		t.Fatalf("expected newRoutes to include POST /api/invoices/recalculate, got %#v", diffMap)
	}
	if _, ok := diffMap["riskScore"].(float64); !ok {
		t.Fatalf("expected numeric riskScore, got %#v", diffMap["riskScore"])
	}

	// 3a. zenit_graph_refactor_preview
	refMap, refRaw, isErr := callToolJSON(5, "zenit_graph_refactor_preview", map[string]any{
		"symbol":   "FormatInvoiceReference",
		"new_name": "BuildInvoiceCode",
	})
	if isErr {
		t.Fatalf("zenit_graph_refactor_preview failed: %s", refRaw)
	}
	if refMap["symbol"] != "FormatInvoiceReference" || refMap["newName"] != "BuildInvoiceCode" {
		t.Fatalf("unexpected symbol/newName in refactor preview: %#v", refMap)
	}
	if totalRefs, _ := refMap["totalReferences"].(float64); int(totalRefs) < 3 {
		t.Fatalf("expected >= 3 references across invoice.go, invoice_test.go, routes.go; got %#v", refMap)
	}
	if occs, _ := refMap["occurrences"].([]any); len(occs) < 3 {
		t.Fatalf("expected occurrences array with >= 3 items, got %#v", refMap["occurrences"])
	}
	if refMap["nameConflict"] != false {
		t.Fatalf("expected nameConflict=false for BuildInvoiceCode, got %#v", refMap["nameConflict"])
	}

	// 3b. zenit_graph_refactor_preview missing symbol -> error
	_, refErrText, isErr := callToolJSON(6, "zenit_graph_refactor_preview", map[string]any{})
	if !isErr || !strings.Contains(refErrText, "symbol") {
		t.Fatalf("expected validation error for missing symbol, got isErr=%v text=%q", isErr, refErrText)
	}

	// 4. zenit_graph_benchmark
	benchMap, benchRaw, isErr := callToolJSON(7, "zenit_graph_benchmark", map[string]any{})
	if isErr {
		t.Fatalf("zenit_graph_benchmark failed: %s", benchRaw)
	}
	grade, _ := benchMap["grade"].(string)
	if grade != "S" && grade != "A" && grade != "B" && grade != "C" {
		t.Fatalf("expected grade S/A/B/C, got %#v", benchMap["grade"])
	}
	for _, field := range []string{
		"totalFiles", "totalNodes", "totalEdges",
		"coldBuildMs", "warmBuildMs", "speedupFactor", "cacheHitRate",
		"indexBuildUs", "bm25SearchUs", "gqlQueryUs", "impactBFSUs", "contextPackUs",
		"similarityMs", "memoryAllocKB",
	} {
		if _, ok := benchMap[field].(float64); !ok {
			t.Fatalf("expected numeric field %q in benchmark report, got %#v", field, benchMap[field])
		}
	}
	if summary, _ := benchMap["summary"].(string); strings.TrimSpace(summary) == "" {
		t.Fatalf("expected non-empty summary in benchmark report")
	}

	// 5a. zenit_graph_brief (default read-only mode)
	briefMap, briefRaw, isErr := callToolJSON(8, "zenit_graph_brief", map[string]any{
		"max_tokens": 650,
	})
	if isErr {
		t.Fatalf("zenit_graph_brief failed: %s", briefRaw)
	}
	if md, _ := briefMap["briefMarkdown"].(string); !strings.Contains(md, "# Code Knowledge Graph") || !strings.Contains(md, "Architektur-Gesundheit") {
		t.Fatalf("unexpected briefMarkdown: %q", md)
	}
	if grade, _ := briefMap["healthGrade"].(string); grade == "" {
		t.Fatalf("expected non-empty healthGrade, got %#v", briefMap)
	}
	if estTokens, _ := briefMap["estimatedTokens"].(float64); int(estTokens) <= 0 {
		t.Fatalf("expected positive estimatedTokens, got %#v", briefMap["estimatedTokens"])
	}
	if written, _ := briefMap["writtenPath"].(string); written != "" {
		t.Fatalf("expected empty writtenPath when write_file=false, got %q", written)
	}
	briefFile := filepath.Join(repoDir, ".zenit-graph", "agent-brief.md")
	if _, err := os.Stat(briefFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist when write_file=false", briefFile)
	}

	// 5b. zenit_graph_brief with write_file=true
	briefWriteMap, briefWriteRaw, isErr := callToolJSON(9, "zenit_graph_brief", map[string]any{
		"max_tokens": 800,
		"write_file": true,
	})
	if isErr {
		t.Fatalf("zenit_graph_brief(write_file=true) failed: %s", briefWriteRaw)
	}
	if written, _ := briefWriteMap["writtenPath"].(string); written != briefFile {
		t.Fatalf("expected writtenPath=%q, got %q", briefFile, written)
	}
	diskBrief, err := os.ReadFile(briefFile)
	if err != nil {
		t.Fatalf("expected %s to exist after write_file=true: %v", briefFile, err)
	}
	if string(diskBrief) != briefWriteMap["briefMarkdown"].(string) {
		t.Fatalf("written agent-brief.md does not match briefMarkdown")
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".claude")); !os.IsNotExist(err) {
		t.Fatalf(".claude directory must NEVER be created")
	}

	// 5c. zenit_graph_brief validation error for negative max_tokens
	_, briefErrText, isErr := callToolJSON(10, "zenit_graph_brief", map[string]any{
		"max_tokens": -10,
	})
	if !isErr || !strings.Contains(briefErrText, "max_tokens") {
		t.Fatalf("expected validation error for negative max_tokens, got isErr=%v text=%q", isErr, briefErrText)
	}

	_ = inWriter.Close()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ServeStdio returned error on EOF: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeStdio did not exit after closing stdin pipe")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close() returned error: %v", err)
	}
}

func TestMigrateAgentToolJSONRPC(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	// Seed legacy .agents/, .agentsignore, CLAUDE.md, and .claude/settings.json
	seedFiles := map[string]string{
		".agents/AGENTS.md":       "# Legacy Agents\nSee .agents/rules/custom.md and .agentsignore\n",
		".agents/rules/custom.md": "# Custom Rule\n",
		".agentsignore":           "node_modules/\n.claude/\nCLAUDE.md\ncustom-cache/\n",
		"CLAUDE.md":               "# Existing Claude Instructions\nKeep read-only.\n",
		".claude/settings.json":   `{"mcpServers":{"claude-custom":{"command":"node","args":["server.js"]}}}` + "\n",
	}
	for rel, content := range seedFiles {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.9.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.ServeStdio(ctx, inReader, outWriter)
		_ = outWriter.Close()
	}()

	scanner := bufio.NewScanner(outReader)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	callMigrate := func(id int, args map[string]any) (config.AgentMigrationResult, bool, string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "zenit_migrate_agent",
				"arguments": args,
			},
		})
		if _, err := io.WriteString(inWriter, string(raw)+"\n"); err != nil {
			t.Fatalf("write request: %v", err)
		}
		if !scanner.Scan() {
			t.Fatalf("scanner ended: %v", scanner.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal resp: %v", err)
		}
		res := resp["result"].(map[string]any)
		content := res["content"].([]any)
		text := content[0].(map[string]any)["text"].(string)
		isErr := res["isError"].(bool)
		var mig config.AgentMigrationResult
		if !isErr {
			if err := json.Unmarshal([]byte(text), &mig); err != nil {
				t.Fatalf("unmarshal AgentMigrationResult: %v\n%s", err, text)
			}
		}
		return mig, isErr, text
	}

	// 1. Dry-run must preview changes without creating .agent/
	dryRes, isErr, rawText := callMigrate(1, map[string]any{
		"dry_run": true,
	})
	if isErr {
		t.Fatalf("zenit_migrate_agent dry_run failed: %s", rawText)
	}
	if !dryRes.DryRun || !dryRes.Changed || len(dryRes.Migrated) == 0 || len(dryRes.ClaudeImported) == 0 {
		t.Fatalf("unexpected dry_run result: %+v", dryRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agent")); !os.IsNotExist(err) {
		t.Fatalf("dry_run must not create .agent/")
	}

	// 2. Real migration with defaults (include_claude=true, remove_empty_legacy=true)
	realRes, isErr, rawText := callMigrate(2, map[string]any{})
	if isErr {
		t.Fatalf("zenit_migrate_agent failed: %s", rawText)
	}
	if realRes.DryRun || !realRes.Changed || realRes.TargetDir != ".agent" {
		t.Fatalf("unexpected migration result: %+v", realRes)
	}
	if len(realRes.Migrated) < 3 || len(realRes.ClaudeImported) < 2 {
		t.Fatalf("expected migrated & claudeImported entries, got: %+v", realRes)
	}

	// Verify .agent/AGENTS.md has rewritten refs and .agentignore dropped .claude/ boilerplate
	agentsRaw, err := os.ReadFile(filepath.Join(repoDir, ".agent", "AGENTS.md"))
	if err != nil {
		t.Fatalf("read .agent/AGENTS.md: %v", err)
	}
	if !strings.Contains(string(agentsRaw), ".agent/rules/custom.md") || strings.Contains(string(agentsRaw), ".agents/") {
		t.Fatalf("expected rewritten .agent/ refs in .agent/AGENTS.md, got:\n%s", string(agentsRaw))
	}
	ignoreRaw, err := os.ReadFile(filepath.Join(repoDir, ".agentignore"))
	if err != nil {
		t.Fatalf("read .agentignore: %v", err)
	}
	if !strings.Contains(string(ignoreRaw), "custom-cache/") || strings.Contains(string(ignoreRaw), ".claude") {
		t.Fatalf("unexpected .agentignore content:\n%s", string(ignoreRaw))
	}

	// Verify CLAUDE.md and .claude/settings.json were NEVER modified or deleted
	gotClaudeMD, err := os.ReadFile(filepath.Join(repoDir, "CLAUDE.md"))
	if err != nil || string(gotClaudeMD) != seedFiles["CLAUDE.md"] {
		t.Fatalf("CLAUDE.md must remain untouched: got %q err=%v", string(gotClaudeMD), err)
	}
	gotClaudeSettings, err := os.ReadFile(filepath.Join(repoDir, ".claude", "settings.json"))
	if err != nil || string(gotClaudeSettings) != seedFiles[".claude/settings.json"] {
		t.Fatalf(".claude/settings.json must remain untouched: got %q err=%v", string(gotClaudeSettings), err)
	}

	// Verify legacy .agents/ was cleaned up
	if _, err := os.Stat(filepath.Join(repoDir, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("expected empty legacy .agents/ to be removed")
	}

	// 3. Second call is idempotent (changed=false)
	res3, isErr, rawText := callMigrate(3, map[string]any{})
	if isErr {
		t.Fatalf("second zenit_migrate_agent failed: %s", rawText)
	}
	if res3.Changed {
		t.Fatalf("expected idempotent second migration with Changed=false, got: %+v", res3)
	}

	_ = inWriter.Close()
	select {
	case err := <-serveErrCh:
		if err != nil {
			t.Fatalf("ServeStdio returned error on EOF: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeStdio did not exit after closing stdin pipe")
	}
}

func TestServeStdioSurvivesOversizedLine(t *testing.T) {
	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: t.TempDir(), Version: "test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	huge := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("a", maxScanToken+10) + `"}}`
	in := strings.NewReader(huge + "\n" + `{"jsonrpc":"2.0","id":2,"method":"ping"}` + "\n")
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), in, &out); err != nil {
		t.Fatalf("ServeStdio must keep serving after an oversized line, got %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"code":-32600`) || !strings.Contains(lines[1], `"id":2`) {
		t.Fatalf("want invalid-request error then ping reply, got %q", out.String())
	}
}
