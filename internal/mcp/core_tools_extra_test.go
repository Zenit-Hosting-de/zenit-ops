package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func newCoreToolsExtraTestServer(t *testing.T, wsPath string) *Server {
	t.Helper()
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	netguard.ClearSelfListenAddrs()
	t.Cleanup(netguard.ClearSelfListenAddrs)

	if wsPath == "" {
		wsPath = t.TempDir()
	}
	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: wsPath,
		WorkspaceID:   "ws-core-extra",
		Version:       "core-tools-extra-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func assertToolErrorContains(t *testing.T, res callToolResult, wantSubstr string) {
	t.Helper()
	if !res.IsError {
		text := ""
		if len(res.Content) > 0 {
			text = res.Content[0].Text
		}
		t.Fatalf("expected IsError=true containing %q, got success: %q", wantSubstr, text)
	}
	if len(res.Content) == 0 || !strings.Contains(strings.ToLower(res.Content[0].Text), strings.ToLower(wantSubstr)) {
		got := ""
		if len(res.Content) > 0 {
			got = res.Content[0].Text
		}
		t.Fatalf("expected error containing %q, got %q", wantSubstr, got)
	}
}

func assertToolSuccessContains(t *testing.T, res callToolResult, wantSubstr string) {
	t.Helper()
	if res.IsError {
		got := ""
		if len(res.Content) > 0 {
			got = res.Content[0].Text
		}
		t.Fatalf("expected success containing %q, got error: %q", wantSubstr, got)
	}
	if len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, wantSubstr) {
		got := ""
		if len(res.Content) > 0 {
			got = res.Content[0].Text
		}
		t.Fatalf("expected success containing %q, got %q", wantSubstr, got)
	}
}

func TestMCPCoreToolsExtra_InvalidJSONArgs(t *testing.T) {
	srv := newCoreToolsExtraTestServer(t, "")
	ctx := context.Background()

	cases := []struct {
		tool string
		raw  string
	}{
		{"zenit_graph_query", `{bad`},
		{"zenit_graph_query", `{"query":"foo","maxNodes":"ten"}`},
		{"zenit_graph_path", `{bad`},
		{"zenit_graph_path", `{"from":123,"to":"b"}`},
		{"zenit_graph_explain", `{bad`},
		{"zenit_graph_explain", `{"node":[]}`},
		{"zenit_graph_report", `{bad`},
		{"zenit_graph_report", `{"refresh":"yes"}`},
		{"zenit_memory_search", `{bad`},
		{"zenit_memory_search", `{"type":42}`},
		{"zenit_memory_save", `{bad`},
		{"zenit_memory_save", `{"type":"adr","title":"t","content":"c","tags":"not-a-slice"}`},
		{"zenit_tasks_list", `{bad`},
		{"zenit_tasks_list", `{"status":true}`},
		{"zenit_task_update", `{bad`},
		{"zenit_task_update", `{"taskId":"t1","priority":9}`},
		{"zenit_browser_navigate", `{bad`},
		{"zenit_browser_navigate", `{"url":"http://127.0.0.1:8080","viewportWidth":"wide"}`},
		{"zenit_browser_dom", `{bad`},
		{"zenit_browser_dom", `{"maxChars":"all"}`},
		{"zenit_browser_click", `{bad`},
		{"zenit_browser_click", `{"selector":false}`},
		{"zenit_browser_type", `{bad`},
		{"zenit_browser_type", `{"selector":"#q","text":"hi","clear":"yes"}`},
		{"zenit_browser_eval", `{bad`},
		{"zenit_browser_eval", `{"expression":{}}`},
		{"zenit_browser_screenshot", `{bad`},
		{"zenit_browser_screenshot", `{"fullPage":"true"}`},
		{"zenit_browser_console", `{bad`},
		{"zenit_browser_console", `[]`},
		{"zenit_browser_test", `{bad`},
		{"zenit_browser_test", `{"url":"http://127.0.0.1:8080","steps":"invalid"}`},
	}

	for _, tc := range cases {
		t.Run(tc.tool+"/"+tc.raw, func(t *testing.T) {
			res := srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.raw))
			assertToolErrorContains(t, res, "Ungültige Parameter für "+tc.tool)
		})
	}
}

func TestMCPCoreToolsExtra_GraphValidationAndWorkspaceGuards(t *testing.T) {
	ctx := context.Background()

	t.Run("argument validation", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		for _, raw := range []string{``, `null`, `{}`, `{"query":"   "}`} {
			assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_query", json.RawMessage(raw)), "'query'")
		}
		for _, raw := range []string{``, `null`, `{}`, `{"from":"a"}`, `{"to":"b"}`, `{"from":"  ","to":"b"}`, `{"from":"a","to":"   "}`} {
			assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_path", json.RawMessage(raw)), "'from'")
		}
		for _, raw := range []string{``, `null`, `{}`, `{"node":"   "}`} {
			assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_explain", json.RawMessage(raw)), "'node'")
		}
	})

	t.Run("missing workspace path", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		srv.workspacePath = ""

		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_query", json.RawMessage(`{"query":"main"}`)), "Kein Workspace-Pfad")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_path", json.RawMessage(`{"from":"a","to":"b"}`)), "Kein Workspace-Pfad")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_explain", json.RawMessage(`{"node":"main"}`)), "Kein Workspace-Pfad")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":false}`)), "Kein Workspace-Pfad")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":true}`)), "Kein Workspace-Pfad")
	})

	t.Run("protected workspace path", func(t *testing.T) {
		for _, protectedName := range []string{".ssh", ".git", ".zenit-ops"} {
			t.Run(protectedName, func(t *testing.T) {
				srv := newCoreToolsExtraTestServer(t, "")
				protectedDir := filepath.Join(t.TempDir(), protectedName)
				if err := os.MkdirAll(protectedDir, 0o700); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				srv.workspacePath = protectedDir

				assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_query", json.RawMessage(`{"query":"main"}`)), "Geschützter Pfad")
				assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_path", json.RawMessage(`{"from":"a","to":"b"}`)), "Geschützter Pfad")
				assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_explain", json.RawMessage(`{"node":"main"}`)), "Geschützter Pfad")
				assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":false}`)), "Geschützter Pfad")
				assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":true}`)), "Geschützter Pfad")
			})
		}
	})

	t.Run("valid minimal workspace edge paths", func(t *testing.T) {
		ws := t.TempDir()
		if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.com/mini\n\ngo 1.24\n"), 0o600); err != nil {
			t.Fatalf("WriteFile go.mod: %v", err)
		}
		if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\n\nfunc Hello() {}\n"), 0o600); err != nil {
			t.Fatalf("WriteFile main.go: %v", err)
		}
		srv := newCoreToolsExtraTestServer(t, ws)

		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_graph_query", json.RawMessage(`{"query":"nonexistent_symbol_xyz","maxNodes":0}`)), "Keine passenden Knoten")
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_graph_path", json.RawMessage(`{"from":"alpha_missing","to":"beta_missing"}`)), "Kein Abhängigkeitspfad")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_graph_explain", json.RawMessage(`{"node":"definitely_missing_node"}`)), "nicht gefunden")
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":false}`)), "# Code Knowledge Graph Report")
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_graph_report", json.RawMessage(`{"refresh":true}`)), "ws-core-extra")
	})
}

func TestMCPCoreToolsExtra_MemoryValidationAndPathProtection(t *testing.T) {
	ctx := context.Background()

	t.Run("argument validation", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_search", json.RawMessage(`{"type":"bogus"}`)), "Ungültiger Memory-Typ")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{}`)), "'type'")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"   ","title":"t","content":"c"}`)), "'type'")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"invalid","title":"t","content":"c"}`)), "Ungültiger Memory-Typ")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"adr","title":"  ","content":"c"}`)), "'title'")
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"adr","title":"t","content":"  "}`)), "'content'")
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_memory_search", json.RawMessage(`{}`)), "Keine Einträge")
	})

	t.Run("invalid workspace id error", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		srv.workspaceID = ""
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"adr","title":"Title","content":"Body"}`)), "konnte nicht gespeichert werden")
	})

	t.Run("protected workspace skips markdown sync", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		protectedDir := filepath.Join(t.TempDir(), ".ssh")
		if err := os.MkdirAll(protectedDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		srv.workspacePath = protectedDir

		res := srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"gotcha","title":"Guard","content":"Do not write here"}`))
		assertToolSuccessContains(t, res, "Langzeit-Speicher aktualisiert:")
		if strings.Contains(res.Content[0].Text, "Synchronisiert:") {
			t.Fatalf("expected no markdown sync for protected path, got: %s", res.Content[0].Text)
		}
		if _, err := os.Stat(config.MemoryFilePath(protectedDir)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected .agent/memory.md not to be created in protected dir, stat err=%v", err)
		}
	})

	t.Run("empty workspace skips sync and safe workspace syncs and searches", func(t *testing.T) {
		safeWS := t.TempDir()
		srv := newCoreToolsExtraTestServer(t, safeWS)
		srv.workspacePath = ""

		noSyncRes := srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"snippet","title":"NoSync","content":"No disk sync"}`))
		assertToolSuccessContains(t, noSyncRes, "Langzeit-Speicher aktualisiert:")
		if strings.Contains(noSyncRes.Content[0].Text, "Synchronisiert:") {
			t.Fatalf("expected no sync when workspacePath is empty, got: %s", noSyncRes.Content[0].Text)
		}

		srv.workspacePath = safeWS
		saveRes := srv.dispatchTool(ctx, "zenit_memory_save", json.RawMessage(`{"type":"  ADR  ","title":"Use Guards","content":"Protect sensitive paths","tags":["sec","mcp"],"pinned":true}`))
		assertToolSuccessContains(t, saveRes, "Synchronisiert:")
		if _, err := os.Stat(config.MemoryFilePath(safeWS)); err != nil {
			t.Fatalf("expected .agent/memory.md to exist: %v", err)
		}

		searchRes := srv.dispatchTool(ctx, "zenit_memory_search", json.RawMessage(`{"query":"Guards","type":"  ADR  "}`))
		assertToolSuccessContains(t, searchRes, "[ADR] [PINNED] Use Guards")
		assertToolSuccessContains(t, searchRes, "sec, mcp")
	})
}

func TestMCPCoreToolsExtra_HandoffLatestGuardsAndFallbacks(t *testing.T) {
	ctx := context.Background()

	t.Run("empty workspace without record", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		srv.workspacePath = ""
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_handoff_latest", nil), "Kein Session-Handoff")
	})

	t.Run("protected workspace is not read", func(t *testing.T) {
		srv := newCoreToolsExtraTestServer(t, "")
		protectedDir := filepath.Join(t.TempDir(), ".ssh")
		for _, sub := range []string{".agent", ".agents"} {
			dir := filepath.Join(protectedDir, sub)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "HANDOFF.md"), []byte("SECRET_DO_NOT_LEAK"), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}
		srv.workspacePath = protectedDir

		res := srv.dispatchTool(ctx, "zenit_handoff_latest", nil)
		assertToolSuccessContains(t, res, "Kein Session-Handoff")
		if strings.Contains(res.Content[0].Text, "SECRET_DO_NOT_LEAK") {
			t.Fatalf("protected HANDOFF.md leaked into tool output")
		}
	})

	t.Run("legacy fallback and primary precedence", func(t *testing.T) {
		ws := t.TempDir()
		srv := newCoreToolsExtraTestServer(t, ws)
		agentDir := filepath.Join(ws, ".agent")
		legacyDir := filepath.Join(ws, ".agents")
		if err := os.MkdirAll(agentDir, 0o700); err != nil {
			t.Fatalf("MkdirAll .agent: %v", err)
		}
		if err := os.MkdirAll(legacyDir, 0o700); err != nil {
			t.Fatalf("MkdirAll .agents: %v", err)
		}
		if err := os.WriteFile(filepath.Join(agentDir, "HANDOFF.md"), []byte("   \n  "), 0o600); err != nil {
			t.Fatalf("WriteFile empty .agent/HANDOFF.md: %v", err)
		}
		if err := os.WriteFile(filepath.Join(legacyDir, "HANDOFF.md"), []byte("legacy handoff body"), 0o600); err != nil {
			t.Fatalf("WriteFile .agents/HANDOFF.md: %v", err)
		}
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_handoff_latest", nil), "legacy handoff body")

		if err := os.WriteFile(filepath.Join(agentDir, "HANDOFF.md"), []byte("primary handoff body"), 0o600); err != nil {
			t.Fatalf("WriteFile .agent/HANDOFF.md: %v", err)
		}
		assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_handoff_latest", nil), "primary handoff body")

		if _, err := srv.handoffStore.Create(handoff.CreateInput{
			WorkspaceID: srv.workspaceID,
			Title:       "Store Handoff",
			Summary:     "Preferred over disk",
		}); err != nil {
			t.Fatalf("handoffStore.Create: %v", err)
		}
		res := srv.dispatchTool(ctx, "zenit_handoff_latest", nil)
		assertToolSuccessContains(t, res, "Store Handoff")
		if strings.Contains(res.Content[0].Text, "primary handoff body") {
			t.Fatalf("expected store handoff to take precedence over disk file")
		}
	})
}

func TestMCPCoreToolsExtra_TasksValidationAndLayers(t *testing.T) {
	ctx := context.Background()
	srv := newCoreToolsExtraTestServer(t, "")

	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_tasks_list", json.RawMessage(`{"status":"archived"}`)), "Ungültiger Task-Status")
	assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_tasks_list", json.RawMessage(`{}`)), "Keine Aufgaben im Task-Board")
	assertToolSuccessContains(t, srv.dispatchTool(ctx, "zenit_tasks_list", json.RawMessage(`{"status":"done"}`)), "Status `done`")

	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", json.RawMessage(`{}`)), "'taskId'")
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", json.RawMessage(`{"taskId":"   ","status":"done"}`)), "'taskId'")
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", json.RawMessage(`{"taskId":"t1"}`)), "Mindestens 'status' oder 'priority'")
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", json.RawMessage(`{"taskId":"t1","status":"   ","priority":"   "}`)), "Mindestens 'status' oder 'priority'")
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", json.RawMessage(`{"taskId":"missing","status":"done"}`)), "nicht aktualisiert werden")

	created, err := srv.taskStore.Create(srv.workspaceID, tasks.Task{
		Title:       "Harden guard",
		Description: "Add regression tests",
		Status:      tasks.StatusInProgress,
		Priority:    tasks.PriorityMedium,
		TargetLayer: "backend",
		Tags:        []string{"mcp", "qa"},
	})
	if err != nil {
		t.Fatalf("taskStore.Create: %v", err)
	}

	listRes := srv.dispatchTool(ctx, "zenit_tasks_list", json.RawMessage(`{"status":"  IN_PROGRESS  "}`))
	assertToolSuccessContains(t, listRes, created.ID)
	assertToolSuccessContains(t, listRes, "(Layer: `backend`)")
	assertToolSuccessContains(t, listRes, "Tags: mcp, qa")
	assertToolSuccessContains(t, listRes, "Add regression tests")

	badStatusRaw, _ := json.Marshal(map[string]any{"taskId": created.ID, "status": "blocked"})
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", badStatusRaw), "unsupported status")

	badPriorityRaw, _ := json.Marshal(map[string]any{"taskId": created.ID, "priority": "urgent"})
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", badPriorityRaw), "unsupported priority")

	updRaw, _ := json.Marshal(map[string]any{"taskId": created.ID, "status": "  REVIEW ", "priority": " HIGH "})
	updRes := srv.dispatchTool(ctx, "zenit_task_update", updRaw)
	assertToolSuccessContains(t, updRes, "`review`")
	assertToolSuccessContains(t, updRes, "`high`")

	origWSID := srv.workspaceID
	srv.workspaceID = "../bad"
	badWSRaw, _ := json.Marshal(map[string]any{"taskId": created.ID, "status": "done"})
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_task_update", badWSRaw), "invalid workspace id")
	srv.workspaceID = origWSID
}

func TestMCPCoreToolsExtra_NewServerProtectedPathGuards(t *testing.T) {
	base := t.TempDir()
	dataDir := t.TempDir()

	for _, rel := range []string{".ssh", ".git", ".zenit-ops", ".env"} {
		target := filepath.Join(base, rel)
		if _, err := NewServer(Options{DataDir: dataDir, WorkspacePath: target}); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("NewServer(%q): expected ErrProtectedPath, got %v", target, err)
		}
	}

	realProtected := filepath.Join(base, ".ssh")
	if err := os.MkdirAll(realProtected, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	linkPath := filepath.Join(base, "safe-link")
	if err := os.Symlink(realProtected, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := NewServer(Options{DataDir: dataDir, WorkspacePath: linkPath}); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("NewServer(symlink->.ssh): expected ErrProtectedPath, got %v", err)
	}
}

func TestMCPCoreToolsExtra_BrowserValidationAndSSRFGuards(t *testing.T) {
	srv := newCoreToolsExtraTestServer(t, "")
	netguard.RegisterSelfListenAddr("")
	t.Cleanup(func() { netguard.RegisterSelfListenAddr("") })
	ctx := context.Background()

	// zenit_browser_navigate validation and SSRF blocks.
	for _, raw := range []string{``, `null`, `{}`, `{"url":"   "}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_navigate", json.RawMessage(raw)), "'url'")
	}
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_navigate", json.RawMessage(`{"url":"http://127.0.0.1:8080","viewportWidth":-1}`)), "viewportWidth")
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_navigate", json.RawMessage(`{"url":"http://127.0.0.1:8080","viewportHeight":-1}`)), "viewportHeight")

	// Default fallback self-port (:3333) is blocked when no explicit self address is registered.
	netguard.ClearSelfListenAddrs()
	defer netguard.ClearSelfListenAddrs()
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_navigate", json.RawMessage(`{"url":"http://127.0.0.1:3333/api/health"}`)), "blockiert")

	// Explicit daemon URL and registered listen address replace the fallback port in netguard.
	srv.SetDaemonURL("http://127.0.0.1:4555")
	netguard.RegisterSelfListenAddr("127.0.0.1:4666")

	blockedURLs := []string{
		"http://127.0.0.1:4555/api/health",
		"http://localhost:4555/api/workspaces",
		"http://127.0.0.1:4666/api/health",
		"file:///etc/passwd",
		"ftp://example.com/resource",
		"http://",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
	}
	for _, target := range blockedURLs {
		raw, _ := json.Marshal(map[string]any{"url": target})
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_navigate", raw), "blockiert")
	}

	// zenit_browser_dom / click / type / eval argument guards.
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_dom", json.RawMessage(`{"maxChars":-10}`)), "maxChars")
	for _, raw := range []string{``, `{}`, `{"selector":"   "}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_click", json.RawMessage(raw)), "'selector'")
	}
	for _, raw := range []string{``, `{}`, `{"selector":"   ","text":"ok"}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_type", json.RawMessage(raw)), "'selector'")
	}
	for _, raw := range []string{`{"selector":"#email"}`, `{"selector":"#email","text":null}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_type", json.RawMessage(raw)), "'text'")
	}
	for _, raw := range []string{``, `{}`, `{"expression":"   "}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_eval", json.RawMessage(raw)), "'expression'")
	}

	// zenit_browser_console works with empty / null / {} without launching a browser.
	for _, raw := range []string{``, `null`, `{}`} {
		res := srv.dispatchTool(ctx, "zenit_browser_console", json.RawMessage(raw))
		if res.IsError {
			t.Fatalf("zenit_browser_console(%q) returned unexpected error: %v", raw, res.Content)
		}
		var payload struct {
			ConsoleCount      int `json:"consoleCount"`
			ConsoleErrorCount int `json:"consoleErrorCount"`
			NetworkErrorCount int `json:"networkErrorCount"`
		}
		if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
			t.Fatalf("unmarshal console payload: %v", err)
		}
		if payload.ConsoleCount != 0 || payload.ConsoleErrorCount != 0 || payload.NetworkErrorCount != 0 {
			t.Fatalf("expected zero counts, got %+v", payload)
		}
	}

	// zenit_browser_test validation, conflicts, unknown preset, and step SSRF guards.
	for _, raw := range []string{``, `{}`, `{"url":"   "}`} {
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_test", json.RawMessage(raw)), "'url'")
	}
	for _, target := range []string{
		"http://127.0.0.1:4666/api/health",
		"http://127.0.0.1:4555/api/health",
		"file:///etc/passwd",
		"http://169.254.169.254/latest/meta-data/",
	} {
		raw, _ := json.Marshal(map[string]any{"url": target})
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_test", raw), "blockiert")
	}

	conflictRaw, _ := json.Marshal(map[string]any{
		"url":    "http://127.0.0.1:4199",
		"preset": "smoke",
		"steps":  []map[string]any{{"action": "assert_text", "value": "ok"}},
	})
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_test", conflictRaw), "nicht beides")

	unknownPresetRaw, _ := json.Marshal(map[string]any{
		"url":    "http://127.0.0.1:4199",
		"preset": "does-not-exist",
	})
	assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_test", unknownPresetRaw), "Unbekanntes Browser-Test-Preset")

	for _, stepTarget := range []string{
		"http://127.0.0.1:4666/api/health",
		"http://127.0.0.1:4555/api/health",
		"//127.0.0.1:4666/api/health",
		"http://169.254.169.254/latest/meta-data/",
		"//169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
	} {
		raw, _ := json.Marshal(map[string]any{
			"url": "http://127.0.0.1:4199",
			"steps": []map[string]any{
				{"action": "NAVIGATE", "target": stepTarget},
			},
		})
		assertToolErrorContains(t, srv.dispatchTool(ctx, "zenit_browser_test", raw), "Schritt 1 blockiert")
	}
}

func TestMCPCoreToolsExtra_BrowserPureHelpers(t *testing.T) {
	// buildScreenshotToolResult with and without PNG bytes.
	noImg := buildScreenshotToolResult(map[string]any{"bytes": 0}, nil)
	if noImg.IsError || len(noImg.Content) != 1 || noImg.Content[0].Type != "text" {
		t.Fatalf("expected single text block without PNG bytes, got %+v", noImg)
	}
	png := []byte("fake-png-bytes")
	withImg := buildScreenshotToolResult(map[string]any{"bytes": len(png)}, png)
	if withImg.IsError || len(withImg.Content) != 2 {
		t.Fatalf("expected text + image blocks, got %+v", withImg)
	}
	if withImg.Content[1].Type != "image" || withImg.Content[1].MimeType != "image/png" || withImg.Content[1].Data != base64.StdEncoding.EncodeToString(png) {
		t.Fatalf("unexpected image block: %+v", withImg.Content[1])
	}

	// resolvePresetScenario aliases and invalid input.
	validPresets := map[string]string{
		"smoke":                     "smoke-zero-error",
		"  SMOKE-ZERO-ERROR  ":      "smoke-zero-error",
		"responsive":                "responsive-desktop-mobile",
		"responsive-desktop-mobile": "responsive-desktop-mobile",
		"ui":                        "interactive-ui-health",
		"interactive-ui-health":     "interactive-ui-health",
	}
	for input, wantID := range validPresets {
		sc, ok := resolvePresetScenario("http://127.0.0.1:4199", input)
		if !ok || sc.ID != wantID {
			t.Fatalf("resolvePresetScenario(%q) = (%q, %v), want (%q, true)", input, sc.ID, ok, wantID)
		}
	}
	if _, ok := resolvePresetScenario("http://127.0.0.1:4199", "unknown"); ok {
		t.Fatalf("expected unknown preset to return false")
	}
	if _, ok := resolvePresetScenario("http://127.0.0.1:4199", ""); ok {
		t.Fatalf("expected empty preset to return false")
	}

	// listScreenshotFiles and newScreenshotPaths.
	if got := listScreenshotFiles(""); len(got) != 0 {
		t.Fatalf("expected empty map for empty dir, got %+v", got)
	}
	missingDir := filepath.Join(t.TempDir(), "missing")
	if got := listScreenshotFiles(missingDir); len(got) != 0 {
		t.Fatalf("expected empty map for missing dir, got %+v", got)
	}
	if got := newScreenshotPaths("", nil); len(got) != 0 {
		t.Fatalf("expected empty slice for empty dir, got %+v", got)
	}
	if got := newScreenshotPaths(missingDir, nil); len(got) != 0 {
		t.Fatalf("expected empty slice for missing dir, got %+v", got)
	}

	shotDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(shotDir, "old.png"), []byte("old"), 0o600); err != nil {
		t.Fatalf("WriteFile old.png: %v", err)
	}
	before := listScreenshotFiles(shotDir)
	for _, f := range []string{"b.png", "a.PNG", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(shotDir, f), []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile %s: %v", f, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(shotDir, "subdir.png"), 0o700); err != nil {
		t.Fatalf("MkdirAll subdir.png: %v", err)
	}
	want := []string{
		filepath.Join(shotDir, "a.PNG"),
		filepath.Join(shotDir, "b.png"),
	}
	if got := newScreenshotPaths(shotDir, before); !reflect.DeepEqual(got, want) {
		t.Fatalf("newScreenshotPaths() = %v, want %v", got, want)
	}
}
