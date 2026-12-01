package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestCatalogAndBuildInfo(t *testing.T) {
	catalog := Catalog()
	if len(catalog) != 9 {
		t.Fatalf("expected 9 tools in catalog, got %d", len(catalog))
	}

	expectedTools := map[string]string{
		"zenit_graph_query":    "Code-Graph",
		"zenit_graph_path":     "Code-Graph",
		"zenit_graph_explain":  "Code-Graph",
		"zenit_graph_report":   "Code-Graph",
		"zenit_memory_search":  "Langzeit-Speicher",
		"zenit_memory_save":    "Langzeit-Speicher",
		"zenit_handoff_latest": "Handoff",
		"zenit_tasks_list":     "Task-Board",
		"zenit_task_update":    "Task-Board",
	}
	for _, item := range catalog {
		wantCat, ok := expectedTools[item.Name]
		if !ok {
			t.Errorf("unexpected tool in catalog: %s", item.Name)
			continue
		}
		if item.Category != wantCat {
			t.Errorf("tool %s: expected category %q, got %q", item.Name, wantCat, item.Category)
		}
		if strings.TrimSpace(item.Description) == "" {
			t.Errorf("tool %s: expected non-empty description", item.Name)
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
	if len(info.Tools) != 9 {
		t.Fatalf("expected 9 tools in Info, got %d", len(info.Tools))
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

	// Protected .claude path must be rejected
	claudeDir := filepath.Join(t.TempDir(), ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	if _, err := NewServer(Options{DataDir: dataDir, WorkspacePath: claudeDir}); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .claude workspace, got %v", err)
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
	if len(toolsSlice) != 9 {
		t.Fatalf("expected 9 tools from tools/list, got %d", len(toolsSlice))
	}
	for _, rawTool := range toolsSlice {
		toolObj := rawTool.(map[string]any)
		schema, ok := toolObj["inputSchema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Fatalf("tool %v has invalid inputSchema: %#v", toolObj["name"], toolObj["inputSchema"])
		}
		if _, ok := schema["properties"].(map[string]any); !ok {
			t.Fatalf("tool %v missing properties object in inputSchema", toolObj["name"])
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

	// 9. zenit_memory_save + verify .agents/memory.md synced & .claude untouched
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
	if !strings.Contains(saveText, "Use stdlib MCP stdio server") || !strings.Contains(saveText, ".agents/memory.md") {
		t.Fatalf("zenit_memory_save unexpected response:\n%s", saveText)
	}

	memMDPath := filepath.Join(repoDir, ".agents", "memory.md")
	memMDRaw, err := os.ReadFile(memMDPath)
	if err != nil {
		t.Fatalf("expected .agents/memory.md to exist after save: %v", err)
	}
	if !strings.Contains(string(memMDRaw), "Use stdlib MCP stdio server") {
		t.Fatalf(".agents/memory.md missing saved entry:\n%s", string(memMDRaw))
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

	// 14. Tool validation errors return isError: true
	errText, isErr := callTool(14, "zenit_graph_query", map[string]any{})
	if !isErr || !strings.Contains(errText, "query") {
		t.Fatalf("expected isError=true for missing query, got isErr=%v text=%s", isErr, errText)
	}
	errText, isErr = callTool(15, "nonexistent_tool", map[string]any{})
	if !isErr || !strings.Contains(errText, "Unbekanntes Tool") {
		t.Fatalf("expected isError=true for unknown tool, got isErr=%v text=%s", isErr, errText)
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
