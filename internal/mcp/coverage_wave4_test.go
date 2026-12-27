package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func wave4NewServer(t *testing.T, dataDir, wsDir, wsID string) *Server {
	t.Helper()
	if dataDir == "" {
		dataDir = t.TempDir()
	}
	if wsDir == "" {
		wsDir = t.TempDir()
	}
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   wsID,
		Version:       "wave4-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.SetDaemonURL("http://127.0.0.1:1")
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func wave4MustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return raw
}

func wave4AssertError(t *testing.T, res callToolResult, wantSubstr string) {
	t.Helper()
	if !res.IsError {
		text := ""
		if len(res.Content) > 0 {
			text = res.Content[0].Text
		}
		t.Fatalf("expected IsError=true containing %q, got success: %q", wantSubstr, text)
	}
	if wantSubstr != "" {
		got := ""
		if len(res.Content) > 0 {
			got = res.Content[0].Text
		}
		if !strings.Contains(strings.ToLower(got), strings.ToLower(wantSubstr)) {
			t.Fatalf("expected error containing %q, got %q", wantSubstr, got)
		}
	}
}

func wave4AssertOK(t *testing.T, res callToolResult, wantSubstr string) string {
	t.Helper()
	got := ""
	if len(res.Content) > 0 {
		got = res.Content[0].Text
	}
	if res.IsError {
		t.Fatalf("expected success containing %q, got error: %q", wantSubstr, got)
	}
	if wantSubstr != "" && !strings.Contains(got, wantSubstr) {
		t.Fatalf("expected output containing %q, got %q", wantSubstr, got)
	}
	return got
}

func wave4WriteFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func wave4TempFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "not-a-dir")
	wave4WriteFile(t, p, "blocker", 0o600)
	return p
}

func wave4ProtectedDir(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatalf("mkdir protected %s: %v", p, err)
	}
	return p
}

func wave4ClosedLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func wave4URLPort(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", rawURL, err)
	}
	_, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", u.Host, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("Atoi(%q): %v", portStr, err)
	}
	return port
}

func wave4RunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"LC_ALL=C",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func wave4InitGitRepo(t *testing.T, withCommit bool) string {
	t.Helper()
	dir := t.TempDir()
	wave4RunGit(t, dir, "init")
	wave4RunGit(t, dir, "checkout", "-B", "main")
	wave4RunGit(t, dir, "config", "user.name", "Wave4 Tester")
	wave4RunGit(t, dir, "config", "user.email", "wave4@example.com")
	wave4RunGit(t, dir, "config", "commit.gpgsign", "false")
	wave4RunGit(t, dir, "config", "tag.gpgsign", "false")
	if withCommit {
		wave4WriteFile(t, filepath.Join(dir, "README.md"), "# Wave4\n", 0o644)
		wave4RunGit(t, dir, "add", "README.md")
		wave4RunGit(t, dir, "commit", "-m", "feat: initial")
	}
	return dir
}

func wave4MinimalGoRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	wave4WriteFile(t, filepath.Join(dir, "go.mod"), "module example.com/wave4\n\ngo 1.24\n", 0o644)
	wave4WriteFile(t, filepath.Join(dir, "main.go"), "package main\n\nimport \"net/http\"\n\nfunc main() {\n\tmux := http.NewServeMux()\n\tmux.HandleFunc(\"GET /api/ping\", handlePing)\n\t_ = mux\n}\n\nfunc handlePing(w http.ResponseWriter, r *http.Request) {}\n", 0o644)
	wave4WriteFile(t, filepath.Join(dir, "client.ts"), "// TODO: wave4 cleanup\nexport function callPing() { return fetch('/api/ping'); }\nexport function callMiss() { return fetch('/api/missing'); }\n", 0o644)
	return dir
}

// --- 1. k8s_tools.go ---

func TestWave4_K8sToolsEndToEndAndGuards(t *testing.T) {
	dataDir := t.TempDir()
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	if err := cfgStore.SetK8sProtectedNamespaces([]string{"prod-locked"}); err != nil {
		t.Fatalf("SetK8sProtectedNamespaces: %v", err)
	}

	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	host, err := sshStore.Add(sshclient.Host{
		Name:    "test-cluster",
		Host:    "127.0.0.1",
		Port:    1,
		User:    "k8suser",
		KeyPath: filepath.Join(t.TempDir(), "no-such-key"),
	})
	if err != nil {
		t.Fatalf("sshStore.Add: %v", err)
	}

	binDir := t.TempDir()
	fakeKubectl := filepath.Join(binDir, "kubectl")
	script := `#!/bin/sh
mode="${FAKE_KUBECTL_MODE:-normal}"
case "$mode" in
  fail)
    echo "simulated kubectl failure" >&2
    exit 1
    ;;
  empty_out)
    exit 0
    ;;
esac
case "$*" in
  *"get nodes"*)
    if [ "$mode" = "empty" ]; then
      echo '{"items":[]}'
    else
      echo '{"items":[{"metadata":{"name":"node-1","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"conditions":[{"type":"Ready","status":"True"}],"addresses":[{"type":"InternalIP","address":"10.0.0.1"}],"nodeInfo":{"kubeletVersion":"v1.30.0","osImage":"Ubuntu 24.04"}}}]}'
    fi
    ;;
  *"create namespace"*)
    echo "namespace/$3 created"
    ;;
  *"label namespace"*)
    echo "namespace/$3 labeled"
    ;;
  *)
    echo "NAME READY STATUS"
    echo "api-1 1/1 Running"
    ;;
esac
`
	wave4WriteFile(t, fakeKubectl, script, 0o755)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	srv := wave4NewServer(t, dataDir, "", "ws-k8s")
	srv.SetSSHStore(sshStore)
	ctx := context.Background()

	// Unknown tool returns handled=false.
	if _, handled := srv.callK8sTool(ctx, "zenit_k8s_unknown", json.RawMessage(`{}`)); handled {
		t.Fatal("expected unknown k8s tool to return handled=false")
	}

	// Schema metadata check.
	if defs := k8sTools(); len(defs) != 3 {
		t.Fatalf("expected 3 k8s tools, got %d", len(defs))
	}

	// zenit_k8s_nodes: invalid args, empty, populated, fail, unknown sshHostId.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{bad`)), "Ungültige Parameter")
	t.Setenv("FAKE_KUBECTL_MODE", "empty")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{}`)), "Keine Kubernetes-Nodes gefunden")
	t.Setenv("FAKE_KUBECTL_MODE", "normal")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{"context":"dev-ctx"}`)), "node-1 [Ready]")
	t.Setenv("FAKE_KUBECTL_MODE", "fail")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{}`)), "simulated kubectl failure")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{"sshHostId":"missing-ssh"}`)), "not found")

	// zenit_k8s_nodes with valid SSH host exercises lookup closure & fails fast without real SSH.
	shortCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	wave4AssertError(t, srv.dispatchTool(shortCtx, "zenit_k8s_nodes", wave4MustJSON(t, map[string]any{"sshHostId": host.ID})), "")

	// zenit_k8s_exec: invalid args, missing command, protected namespace (config + extra), SSH host, ok, empty output, fail.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"   "}`)), "'command'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"get pods","sshHostId":"missing-ssh"}`)), "not found")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"delete pod x -n prod-locked"}`)), "protected")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"delete pod x -n custom-locked","protectedNamespaces":["custom-locked"]}`)), "protected")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", wave4MustJSON(t, map[string]any{"command": "delete pod x -n kube-system", "sshHostId": host.ID})), "protected")
	t.Setenv("FAKE_KUBECTL_MODE", "normal")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"get pods -n sandbox","namespace":"sandbox"}`)), "api-1 1/1 Running")
	t.Setenv("FAKE_KUBECTL_MODE", "empty_out")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"get pods -n sandbox"}`)), "(keine Ausgabe)")
	t.Setenv("FAKE_KUBECTL_MODE", "fail")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_exec", json.RawMessage(`{"command":"get pods -n sandbox"}`)), "simulated kubectl failure")

	// zenit_k8s_create_namespace: invalid args, empty name, unknown sshHostId, protected namespace, success with labels, fail.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{"name":"  "}`)), "'name'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{"name":"sandbox","sshHostId":"missing-ssh"}`)), "not found")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{"name":"prod-locked"}`)), "protected")
	t.Setenv("FAKE_KUBECTL_MODE", "normal")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{"name":"sandbox","labels":{"purpose":"testing"}}`)), "namespace/sandbox created")
	t.Setenv("FAKE_KUBECTL_MODE", "fail")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_create_namespace", json.RawMessage(`{"name":"sandbox"}`)), "simulated kubectl failure")

	// ensureSSHStore error path via corrupt dataDir file.
	srv.sshStore = nil
	srv.dataDir = wave4TempFile(t)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_k8s_nodes", json.RawMessage(`{"sshHostId":"any"}`)), "SSH-Store nicht verfügbar")
}

// --- 2. autopilot_tools.go ---

func TestWave4_AutopilotToolsErrorAndEdgePaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Wave4AP", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	srv := wave4NewServer(t, dataDir, wsDir, ws.ID)
	eng, err := autopilot.NewEngine(dataDir, cfgStore, srv.taskStore, nil, nil)
	if err != nil {
		t.Fatalf("autopilot.NewEngine: %v", err)
	}
	srv.SetAutopilotEngine(eng)
	ctx := context.Background()

	if _, handled := srv.callAutopilotTool(ctx, "zenit_autopilot_unknown", json.RawMessage(`{}`)); handled {
		t.Fatal("expected unknown autopilot tool to return handled=false")
	}

	// Argument validation errors.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{"title":"   "}`)), "'title'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_status", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{"action":"pause"}`)), "Ungültige Aktion")

	// Omitted workspaceId falls back to s.workspaceID; autoStart=false hits GetGoalWithProgress branch.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{"title":"Draft Goal","description":"No start"}`)), `"workspaceId"`)
	// Unknown workspace triggers decomposeWarning branch on autoDecompose=true.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{"workspaceId":"unregistered-ws","title":"Decompose Warn","autoDecompose":true}`)), "decomposeWarning")
	// Invalid workspaceId triggers CreateGoal error.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{"workspaceId":"../bad","title":"Bad WS"}`)), "konnte nicht erstellt werden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{"workspaceId":"../bad","action":"enable"}`)), "aktiviert werden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{"workspaceId":"../bad","action":"disable"}`)), "deaktiviert werden")

	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_goal_status", json.RawMessage(`{}`)), `"goalCount"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{"action":"tick"}`)), `"tick"`)

	// ensureAutopilotEngine error path when dataDir is a file.
	srv.SetAutopilotEngine(nil)
	srv.dataDir = wave4TempFile(t)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_create", json.RawMessage(`{"title":"Fail"}`)), "Autopilot-Engine")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_goal_status", json.RawMessage(`{}`)), "Autopilot-Engine")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_autopilot_control", json.RawMessage(`{"action":"enable"}`)), "Autopilot-Engine")
}

// --- 3. environment_tools.go ---

func TestWave4_EnvironmentToolsErrorAndEdgePaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	wsID := "ws-env-w4"

	envStore, err := environments.NewStore(dataDir)
	if err != nil {
		t.Fatalf("environments.NewStore: %v", err)
	}
	envTunnel, err := envStore.Create(wsID, environments.Environment{
		Name: "Tunnel Env",
		Slug: "tunnel-env",
		Kind: environments.KindStaging,
		Database: environments.DatabaseConfig{
			Enabled:    true,
			AccessMode: environments.DBAccessSSHTunnel,
			Host:       "127.0.0.1",
			Port:       5432,
			Database:   "app",
			Username:   "app",
			SSHHostID:  "missing-host",
		},
	})
	if err != nil {
		t.Fatalf("Create tunnel env: %v", err)
	}
	envK8sDB, err := envStore.Create(wsID, environments.Environment{
		Name: "K8s DB Env",
		Slug: "k8s-db-env",
		Kind: environments.KindQA,
		Database: environments.DatabaseConfig{
			Enabled:    true,
			AccessMode: environments.DBAccessSSHK8sExec,
			Database:   "app",
			Username:   "app",
			SSHHostID:  "missing-host",
		},
	})
	if err != nil {
		t.Fatalf("Create k8s db env: %v", err)
	}

	srv := wave4NewServer(t, dataDir, wsDir, wsID)
	ctx := context.Background()

	if _, handled := srv.callEnvironmentTool(ctx, "zenit_env_unknown", json.RawMessage(`{}`)); handled {
		t.Fatal("expected unknown env tool to return handled=false")
	}

	// Validation & not-found errors.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_list", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_env_list", json.RawMessage(`{"workspaceId":"ws-env-w4"}`)), "tunnel-env")

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{"action":"list"}`)), "'environmentId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{"environmentId":"tunnel-env","action":"delete"}`)), "Ungültige Aktion")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{"environmentId":"nope"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{"environmentId":"tunnel-env","action":"add","title":"OnlyTitle"}`)), "'title' und 'content'")

	// Default action="" -> list with empty slice.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_env_knowledge", wave4MustJSON(t, map[string]any{
		"environmentId": envTunnel.Slug,
	})), `"knowledge": []`)

	// Add with default source="" -> "agent" and category="architecture" -> memory.TypeInfra.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_env_knowledge", wave4MustJSON(t, map[string]any{
		"environmentId": envTunnel.ID,
		"action":        "add",
		"category":      "architecture",
		"title":         "API Gateway Topology",
		"content":       "Terminates TLS at edge",
		"syncToMemory":  true,
	})), "memoryEntryId")
	if got := srv.memStore.Search(wsID, "API Gateway Topology", string(memory.TypeInfra)); len(got) == 0 {
		t.Fatal("expected architecture knowledge to sync as TypeInfra memory entry")
	}

	// zenit_env_db_query validation & SSH access modes.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", json.RawMessage(`{"query":"SELECT 1"}`)), "'environmentId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", json.RawMessage(`{"environmentId":"tunnel-env"}`)), "'query'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", json.RawMessage(`{"environmentId":"missing","query":"SELECT 1"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", wave4MustJSON(t, map[string]any{
		"environmentId": envTunnel.Slug,
		"query":         "SELECT 1",
	})), "DB-Abfrage fehlgeschlagen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", wave4MustJSON(t, map[string]any{
		"environmentId": envK8sDB.Slug,
		"query":         "SELECT 1",
	})), "DB-Abfrage fehlgeschlagen")

	// zenit_env_context validation & not-found.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_context", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_context", json.RawMessage(`{}`)), "'environmentId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_context", json.RawMessage(`{"environmentId":"missing"}`)), "nicht gefunden")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_env_context", wave4MustJSON(t, map[string]any{
		"workspaceId":   wsID,
		"environmentId": envTunnel.Slug,
	})), "contextMarkdown")

	// ensureSSHStore and ensureEnvStore error paths with corrupt dataDir file.
	srv.SetSSHStore(nil)
	srv.dataDir = wave4TempFile(t)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", wave4MustJSON(t, map[string]any{
		"environmentId": envTunnel.Slug,
		"query":         "SELECT 1",
	})), "SSH-Store")

	srv.SetEnvironmentStore(nil)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_list", json.RawMessage(`{}`)), "Environments-Store")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_knowledge", json.RawMessage(`{"environmentId":"x"}`)), "Environments-Store")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_db_query", json.RawMessage(`{"environmentId":"x","query":"SELECT 1"}`)), "Environments-Store")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_env_context", json.RawMessage(`{"environmentId":"x"}`)), "Environments-Store")
}

// --- 4. selfdev_tools.go ---

func TestWave4_SelfDevToolsErrorAndEdgePaths(t *testing.T) {
	closedPort := wave4ClosedLoopbackPort(t)
	srv := wave4NewServer(t, "", "", "ws-selfdev-w4")
	ctx := context.Background()

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_status", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_status", json.RawMessage(`{"port":-1}`)), "Ungültiger Port")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_self_status", wave4MustJSON(t, map[string]any{"port": closedPort})), "isZenitOpsRepo")

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_verify", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_verify", json.RawMessage(`{"browserUrl":"http://"}`)), "Ungültige browserUrl")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_verify", json.RawMessage(`{"browserUrl":"ftp://example.com"}`)), "Ungültige browserUrl")

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", json.RawMessage(`{"port":-5}`)), "Ungültiger Port")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", json.RawMessage(`{"port":70000}`)), "Ungültiger Port")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", wave4MustJSON(t, map[string]any{
		"targetBinary": "bad\x00path",
		"port":         closedPort,
		"noRestart":    true,
	})), "Ungültiger targetBinary")

	// Non-zenit-ops repo fails fast inside RunPromoteSync when skipVerify=true & noRestart=true.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", wave4MustJSON(t, map[string]any{
		"targetBinary": filepath.Join(t.TempDir(), "zenit-ops"),
		"port":         closedPort,
		"skipVerify":   true,
		"noRestart":    true,
	})), "Self-Promote fehlgeschlagen")

	// Empty workspacePath triggers resolveSelfDevWorkspace error.
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_status", wave4MustJSON(t, map[string]any{"port": closedPort})), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_verify", json.RawMessage(`{"cssOnly":true}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_self_promote", wave4MustJSON(t, map[string]any{"port": closedPort, "noRestart": true})), "Kein Workspace-Pfad")

	if got, err := validateSelfDevTargetBinary("   "); err != nil || got != "" {
		t.Fatalf("validateSelfDevTargetBinary empty = (%q, %v), want (\"\", nil)", got, err)
	}
	if res := toolJSONResult(make(chan int), false); !res.IsError {
		t.Fatalf("expected toolJSONResult error on unmarshalable channel, got %+v", res)
	}
}

// --- 5. wave2_graph_tools.go ---

func TestWave4_Wave2GraphToolsEdgePaths(t *testing.T) {
	wsDir := wave4MinimalGoRepo(t)
	subDir := filepath.Join(wsDir, "sub")
	wave4WriteFile(t, filepath.Join(subDir, "go.mod"), "module example.com/sub\n\ngo 1.24\n", 0o644)
	wave4WriteFile(t, filepath.Join(subDir, "sub.go"), "package sub\nfunc SubFn() {}\n", 0o644)

	srv := wave4NewServer(t, "", wsDir, "ws-w2g")
	ctx := context.Background()

	if _, handled := srv.callWave2Tool(ctx, "zenit_wave2_unknown", json.RawMessage(`{}`)); handled {
		t.Fatal("expected unknown wave2 tool to return handled=false")
	}

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", wave4MustJSON(t, map[string]any{"path": t.TempDir()})), "außerhalb")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", wave4MustJSON(t, map[string]any{
		"path":      subDir,
		"federated": true, // ignored when explicit path is set
	})), `"mode": "single"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", json.RawMessage(`{"statusFilter":"matched","group":"/api/ping"}`)), `"mode": "single"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", json.RawMessage(`{"statusFilter":"unused_route","group":"/no-match"}`)), `"filteredEndpointCount": 0`)

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"maxDepth":-1}`)), "maxDepth")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"workspaceIds":["does-not-exist"]}`)), "nicht gefunden")
	// Unregistered s.workspaceID falls back to s.resolveWorkspaceConfig().
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"workspaceIds":["ws-w2g","  "]}`)), `"totalNodes"`)
	// All-empty workspaceIds falls back to active workspace.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"workspaceIds":["  "]}`)), `"layerCount"`)
	// allWorkspaces with empty dataDir falls back to active workspace config.
	origDataDir := srv.dataDir
	srv.dataDir = ""
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"allWorkspaces":true}`)), `"layerCount"`)
	// allWorkspaces with bad dataDir file fails opening config store.
	srv.dataDir = wave4TempFile(t)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"allWorkspaces":true}`)), "Config-Store")

	// Empty workspacePath errors.
	srv.dataDir = origDataDir
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", json.RawMessage(`{"federated":true}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_api_connections", json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_federated", json.RawMessage(`{"allWorkspaces":true}`)), "Keine Workspaces")
}

// --- 6. wave2_quality_search_tools.go ---

func TestWave4_Wave2QualitySearchToolsEdgePaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	backendDir := filepath.Join(wsDir, "backend")
	webDir := filepath.Join(wsDir, "web")
	wave4WriteFile(t, filepath.Join(backendDir, "svc.go"), "package backend\n// TODO: wave4BackendToken\nfunc Run() {}\n", 0o644)
	wave4WriteFile(t, filepath.Join(webDir, "ui.ts"), "// FIXME: Wave4UIToken\nexport const ui = true;\n", 0o644)
	protDir := filepath.Join(wsDir, ".ssh")
	if err := os.MkdirAll(protDir, 0o700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("MultiSearch", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "prot", Name: "Protected", Path: protDir},
	}); err == nil {
		t.Fatalf("expected SetLayers to reject protected path %s", protDir)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "", Path: "backend"},
		{ID: "dup", Name: "Duplicate", Path: backendDir},
		{ID: "empty", Name: "Empty", Path: ""},
		{ID: "web", Name: "Web UI", Path: "web"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	srv := wave4NewServer(t, dataDir, wsDir, ws.ID)
	ctx := context.Background()

	// zenit_quality_run & zenit_diff_review validation/scoping.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_quality_run", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_quality_run", wave4MustJSON(t, map[string]any{"path": t.TempDir()})), "außerhalb")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_quality_run", wave4MustJSON(t, map[string]any{"path": backendDir, "detectOnly": true})), `"detectOnly": true`)

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_diff_review", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_diff_review", wave4MustJSON(t, map[string]any{"path": t.TempDir()})), "außerhalb")

	// zenit_code_search validation, multi-layer filtering, and TODO filter modes.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"x","limit":-1}`)), "limit")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"x","contextLines":-1}`)), "contextLines")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", wave4MustJSON(t, map[string]any{"query": "x", "path": t.TempDir()})), "außerhalb")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"x","layerId":"missing-layer"}`)), "nicht gefunden")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", wave4MustJSON(t, map[string]any{"query": "Run", "path": backendDir})), `"count": 1`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"export","layerId":"Web UI"}`)), "ui.ts")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"[invalid","regex":true}`)), "Code-Suche fehlgeschlagen")

	// TODO filtering branches: regex (ci + cs), invalid regex, case-sensitive literal, pathGlob match & mismatch.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"query":"[bad","regex":true}`)), "Ungültiger Regex")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"query":"wave4backend.*","regex":true}`)), "svc.go")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"query":"Wave4UIToken","regex":true,"caseSensitive":true,"pathGlob":"*.ts"}`)), "ui.ts")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"query":"wave4uitoken","caseSensitive":true}`)), `"count": 0`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"query":"Wave4UIToken","caseSensitive":true}`)), "ui.ts")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"todos":true,"pathGlob":"*.py"}`)), `"count": 0`)

	// Empty & protected workspacePath guards.
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_quality_run", json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_diff_review", json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"x"}`)), "Kein Workspace-Pfad")

	srv.workspacePath = protDir
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_quality_run", json.RawMessage(`{}`)), "Geschützter Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_diff_review", json.RawMessage(`{}`)), "Geschützter Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_code_search", json.RawMessage(`{"query":"x"}`)), "Geschützter Pfad")
}

// --- 7. wave2_subagents_worktree_tools.go ---

func TestWave4_Wave2SubagentsManageEdgePaths(t *testing.T) {
	srv := wave4NewServer(t, "", "", "ws-w2sub")
	ctx := context.Background()

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"bogus"}`)), "Unbekannte Aktion")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{}`)), `"action": "list"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"catalog"}`)), `"templates"`)

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"install"}`)), "'templateId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"install","templateId":"no-such-tpl"}`)), "konnte nicht installiert")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"install","id":"security-auditor","overwrite":true}`)), "security-auditor")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"install","templateIds":["code-quality"],"overwrite":true}`)), `"count": 1`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"install","templateId":"recommended","overwrite":true}`)), `"installed"`)
	// Catalog marks installed templates.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"catalog"}`)), `"installed": true`)

	// Save with nested spec + all override fields.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{
		"action": "save",
		"spec": {"id": "base-id", "body": "base"},
		"id": "wave4-custom",
		"name": "wave4-custom",
		"title": "Wave4 Custom",
		"description": "Custom persona",
		"category": "quality",
		"icon": "shield",
		"tags": ["qa", "mcp"],
		"defaultPrompt": "Check everything",
		"tier": "reviewer",
		"access": "read-only",
		"worktree": true,
		"provider": "claude-code",
		"model": "sonnet",
		"effort": "high",
		"rules": ["01-zenit-ui-tokens.md"],
		"allowedMcpTools": ["zenit_code_search"],
		"maxTokens": 4096,
		"timeoutSec": 120,
		"escalateOnRetry": true,
		"body": "# Wave4 Custom\nFollow rules."
	}`)), "wave4-custom")

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"delete"}`)), "'id'")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"delete","ref":"wave4-custom"}`)), `"ok": true`)

	// Empty & protected workspacePath.
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"list"}`)), "Kein Workspace-Pfad")
	srv.workspacePath = wave4ProtectedDir(t, ".ssh")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagents_manage", json.RawMessage(`{"action":"list"}`)), "Geschützter Pfad")
}

func TestWave4_Wave2WorktreeManageEdgePaths(t *testing.T) {
	repoDir := wave4InitGitRepo(t, true)
	srv := wave4NewServer(t, "", repoDir, "ws-w2wt")
	ctx := context.Background()

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{}`)), "'action'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"explode"}`)), "Unbekannte Aktion")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"diff","maxBytes":-1}`)), "maxBytes")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"diff"}`)), "'worktreePath'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", wave4MustJSON(t, map[string]any{"action": "diff", "worktreePath": filepath.Join(repoDir, ".ssh")})), "Geschützter Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"diff","worktreePath":"missing-wt"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"merge"}`)), "'branch'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"merge","worktreePath":"missing-wt"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"merge","branch":"no-such-branch"}`)), "Worktree-Merge fehlgeschlagen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"remove","worktreePath":"missing-wt"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"lock","worktreePath":"missing-wt"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"unlock","worktreePath":"missing-wt"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", wave4MustJSON(t, map[string]any{"action": "lock", "worktreePath": repoDir})), "Haupt-Worktree")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", wave4MustJSON(t, map[string]any{"action": "unlock", "worktreePath": repoDir})), "Haupt-Worktree")

	// Create a real worktree and test lookup by branch/base + diff with baseRef + merge via worktreePath.
	wtRes := srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{"name":"wt-w4","branch":"agent/wt-w4"}`))
	wtText := wave4AssertOK(t, wtRes, `"path"`)
	var wtPayload struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(wtText), &wtPayload); err != nil {
		t.Fatalf("unmarshal worktree create: %v", err)
	}
	wave4WriteFile(t, filepath.Join(wtPayload.Path, "feature.txt"), "hello\n", 0o644)
	wave4RunGit(t, wtPayload.Path, "add", "feature.txt")
	wave4RunGit(t, wtPayload.Path, "commit", "-m", "feat: wave4")

	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{
		"action": "diff",
		"branch": "agent/wt-w4",
		"baseRef": "HEAD~1"
	}`)), "feature.txt")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_worktree_manage", wave4MustJSON(t, map[string]any{
		"action":           "merge",
		"worktreePath":     filepath.Base(wtPayload.Path),
		"deleteAfterMerge": true,
		"deleteBranch":     true,
	})), `"merged": true`)

	// Non-git directory triggers worktree.List / Prune errors.
	srv.workspacePath = t.TempDir()
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"diff","worktreePath":"any"}`)), "ermittelt werden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"prune"}`)), "Worktree-Prune fehlgeschlagen")

	// Empty & protected workspacePath.
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"prune"}`)), "Kein Workspace-Pfad")
	srv.workspacePath = wave4ProtectedDir(t, ".git")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_manage", json.RawMessage(`{"action":"prune"}`)), "Geschützter Pfad")
}

// --- 8. subagent_tools.go ---

func TestWave4_SubagentAndPipelineErrorPaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	wave4WriteFile(t, filepath.Join(dataDir, ".access_token"), "wave4-bearer-tok\n", 0o600)

	var (
		mu            sync.Mutex
		sawAuthHeader bool
		daemonMode    string
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		mu.Lock()
		mode := daemonMode
		if r.Header.Get("Authorization") == "Bearer wave4-bearer-tok" {
			sawAuthHeader = true
		}
		mu.Unlock()
		switch mode {
		case "400":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`bad req`))
		case "404":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`missing`))
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`server boom`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"mode":"daemon"}`))
		}
	}))
	defer ts.Close()

	srv := wave4NewServer(t, dataDir, wsDir, "ws-sub-w4")
	ctx := context.Background()

	// toolAgentsList empty workspacePath & normal empty dir.
	srv.workspacePath = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_agents_list", json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	srv.workspacePath = wsDir
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_agents_list", json.RawMessage(`{}`)), `"count": 0`)

	// Validation errors across all subagent & pipeline tools.
	for _, tc := range []struct {
		tool string
		args string
		want string
	}{
		{"zenit_subagent_spawn", `{bad`, "Ungültige Parameter"},
		{"zenit_subagent_spawn", `{"prompt":"p"}`, "'subagent'"},
		{"zenit_subagent_spawn", `{"subagent":"v"}`, "'prompt'"},
		{"zenit_subagent_status", `{bad`, "Ungültige Parameter"},
		{"zenit_subagent_result", `{bad`, "Ungültige Parameter"},
		{"zenit_subagent_result", `{}`, "'runId'"},
		{"zenit_subagent_cancel", `{bad`, "Ungültige Parameter"},
		{"zenit_subagent_cancel", `{}`, "'runId'"},
		{"zenit_pipeline_start", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_start", `{}`, "'ticket'"},
		{"zenit_pipeline_status", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_approve", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_approve", `{}`, "'runId'"},
		{"zenit_pipeline_respond", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_respond", `{"runId":"r1"}`, "'answer'"},
		{"zenit_pipeline_respond", `{"answer":"yes"}`, "'runId'"},
		{"zenit_pipeline_retry", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_retry", `{}`, "'runId'"},
		{"zenit_pipeline_create_prs", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_create_prs", `{}`, "'runId'"},
		{"zenit_pipeline_artifacts", `{bad`, "Ungültige Parameter"},
		{"zenit_pipeline_artifacts", `{}`, "'runId'"},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.args)), tc.want)
	}

	// Daemon unreachable: subagent status/result/cancel with no local runner, pipeline unreachable errors.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagent_status", json.RawMessage(`{}`)), "Kein aktiver")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_result", json.RawMessage(`{"runId":"sub-missing"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_cancel", json.RawMessage(`{"runId":"sub-missing"}`)), "nicht gefunden")
	for _, tc := range []struct {
		tool string
		args string
	}{
		{"zenit_pipeline_start", `{"ticket":"ship"}`},
		{"zenit_pipeline_status", `{}`},
		{"zenit_pipeline_approve", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_respond", `{"runId":"pipe-1","answer":"ok"}`},
		{"zenit_pipeline_retry", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_create_prs", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_artifacts", `{"runId":"pipe-1"}`},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.args)), "Kein laufender Zenit Ops Daemon")
	}

	// Empty workspaceId error in pipeline tools.
	srv.workspaceID = ""
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_pipeline_status", json.RawMessage(`{}`)), "Kein Workspace konfiguriert")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_pipeline_approve", json.RawMessage(`{"runId":"pipe-1"}`)), "Kein Workspace konfiguriert")
	srv.workspaceID = "ws-sub-w4"

	// ensureLocalRunner initializes cleanly and SpawnSubagent errors deterministically on unknown layer.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_spawn", json.RawMessage(`{"subagent":"verifier","layerId":"no-such-layer","prompt":"test"}`)), "Subagent-Start fehlgeschlagen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_status", json.RawMessage(`{"runId":"sub-missing"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_result", json.RawMessage(`{"runId":"sub-missing"}`)), "nicht gefunden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_cancel", json.RawMessage(`{"runId":"sub-missing"}`)), "")

	// Daemon reachable: 200 paths (with Bearer token), 400 reject, 404 fallback, and 500 errors.
	srv.SetDaemonURL(ts.URL)
	mu.Lock()
	daemonMode = "200"
	mu.Unlock()
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagent_spawn", json.RawMessage(`{"subagent":"verifier","prompt":"go"}`)), `"mode":"daemon"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagent_status", json.RawMessage(`{"runId":"sub-1"}`)), `"mode":"daemon"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagent_result", json.RawMessage(`{"runId":"sub-1"}`)), `"mode":"daemon"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_subagent_cancel", json.RawMessage(`{"runId":"sub-1"}`)), `"mode":"daemon"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_pipeline_approve", json.RawMessage(`{"runId":"pipe-1","approved":false,"reason":"wait"}`)), `"mode":"daemon"`)

	mu.Lock()
	if !sawAuthHeader {
		mu.Unlock()
		t.Fatal("expected readDaemonToken to send Bearer authorization header")
	}
	daemonMode = "400"
	mu.Unlock()
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_spawn", json.RawMessage(`{"subagent":"verifier","prompt":"go"}`)), "HTTP 400")

	mu.Lock()
	daemonMode = "404"
	mu.Unlock()
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_spawn", json.RawMessage(`{"subagent":"verifier","layerId":"no-such-layer","prompt":"go"}`)), "Subagent-Start fehlgeschlagen")

	mu.Lock()
	daemonMode = "500"
	mu.Unlock()
	for _, tc := range []struct {
		tool string
		args string
	}{
		{"zenit_pipeline_start", `{"ticket":"ship"}`},
		{"zenit_pipeline_status", `{}`},
		{"zenit_pipeline_approve", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_respond", `{"runId":"pipe-1","answer":"ok"}`},
		{"zenit_pipeline_retry", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_create_prs", `{"runId":"pipe-1"}`},
		{"zenit_pipeline_artifacts", `{"runId":"pipe-1"}`},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.args)), "HTTP 500")
	}

	// ensureLocalRunner error path when dataDir is a file.
	srv.SetDaemonURL("http://127.0.0.1:1")
	srv.SetLocalRunner(nil)
	srv.dataDir = wave4TempFile(t)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_subagent_spawn", json.RawMessage(`{"subagent":"verifier","prompt":"go"}`)), "weder über Daemon noch lokal")
	if tok := (&Server{dataDir: ""}).readDaemonToken(); tok != "" {
		t.Fatalf("expected empty token for empty dataDir, got %q", tok)
	}
}

func TestWave4_GlobalSearchAndDaemonResolution(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws1, err := cfgStore.AddWorkspace("Alpha", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace 1: %v", err)
	}
	if _, err := cfgStore.SetLayers(ws1.ID, []config.LayerConfig{
		{ID: "l1", Name: "CoreSvc", Role: "LayerRoleNeedle", Path: wsDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	if _, err := cfgStore.AddWorkspace("Alpha Two LayerRoleNeedle", t.TempDir(), "Core", "claude-code"); err != nil {
		t.Fatalf("AddWorkspace 2: %v", err)
	}

	srv := wave4NewServer(t, dataDir, wsDir, ws1.ID)
	ctx := context.Background()

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_global_search", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_global_search", json.RawMessage(`{}`)), "'query'")

	// Local fallback matches layer role and enforces limit=1 cap.
	out := wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_global_search", json.RawMessage(`{"q":"LayerRoleNeedle","limit":1}`)), `"totalCount": 1`)
	if !strings.Contains(out, `"mode": "local_fallback"`) {
		t.Fatalf("expected local_fallback mode, got %s", out)
	}

	// ZENIT_OPS_URL env var branch + limit capping to 100.
	var gotLimit string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		gotLimit = r.URL.Query().Get("limit")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mode":"daemon","results":[]}`))
	}))
	defer ts.Close()

	srv.SetDaemonURL("")
	t.Setenv("ZENIT_OPS_URL", ts.URL)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_global_search", json.RawMessage(`{"query":"test","limit":250}`)), `"mode":"daemon"`)
	if gotLimit != "100" {
		t.Fatalf("expected limit capped to 100, got %q", gotLimit)
	}
}

// --- 9. git_client_tools.go ---

func TestWave4_GitClientHelpersAndErrorPaths(t *testing.T) {
	// Pure helper edge cases.
	if got := firstNonEmptyString("", "  ", "mid", "last"); got != "mid" {
		t.Fatalf("firstNonEmptyString = %q, want mid", got)
	}
	if got := firstNonEmptyString("", "   "); got != "" {
		t.Fatalf("firstNonEmptyString all empty = %q", got)
	}
	if got := collectGitFileList([]string{" a.go ", "", "a.go", "b.go"}, "b.go"); len(got) != 2 {
		t.Fatalf("collectGitFileList dedupe failed: %v", got)
	}
	if got := inferCloneFolderName(""); got != "" {
		t.Fatalf("inferCloneFolderName empty = %q", got)
	}
	if got := inferCloneFolderName("git@github.com:org/myrepo.git"); got != "myrepo" {
		t.Fatalf("inferCloneFolderName scp = %q", got)
	}
	if got := inferCloneFolderName("https://github.com/org/myrepo.git/"); got != "myrepo" {
		t.Fatalf("inferCloneFolderName url = %q", got)
	}
	for _, bad := range []string{".", "..", "a/b", `a\b`, "a\x00b", ".ssh"} {
		if err := validateSafeFolderName(bad); err == nil {
			t.Errorf("validateSafeFolderName(%q) expected error", bad)
		}
	}
	if err := validateSafeFolderName(""); err != nil {
		t.Errorf("validateSafeFolderName empty unexpected err: %v", err)
	}

	srv := wave4NewServer(t, "", t.TempDir(), "ws-git-w4")
	for _, p := range []string{"", "/", ".", "C:", "C:/", "/etc/hosts", "/usr/bin", "/var/run/app", "c:/windows/system32", filepath.Join(t.TempDir(), ".gnupg"), filepath.Join(t.TempDir(), ".aws"), filepath.Join(t.TempDir(), ".kube"), filepath.Join(t.TempDir(), ".docker")} {
		if !srv.isProtectedGitTargetPath(p) {
			t.Errorf("expected isProtectedGitTargetPath(%q) = true", p)
		}
	}
	if got, err := srv.resolveSafeGitTargetDir("", "  "); err != nil || got != "" {
		t.Fatalf("resolveSafeGitTargetDir empty = (%q, %v)", got, err)
	}
	if _, err := srv.resolveSafeGitTargetDir("bad\x00dir"); err == nil {
		t.Fatal("expected error for NUL in targetDir")
	}

	// registerClonedWorkspace edge paths.
	if ws, msg := srv.registerClonedWorkspace("", "n"); ws != nil || msg == "" {
		t.Fatalf("expected error for empty repoPath")
	}
	noDataSrv := &Server{dataDir: ""}
	if ws, msg := noDataSrv.registerClonedWorkspace(t.TempDir(), ""); ws != nil || msg == "" {
		t.Fatalf("expected error for empty dataDir")
	}
	badDataSrv := &Server{dataDir: wave4TempFile(t)}
	if ws, msg := badDataSrv.registerClonedWorkspace(t.TempDir(), ""); ws != nil || msg == "" {
		t.Fatalf("expected error for file dataDir")
	}

	ctx := context.Background()

	// zenit_git_clone: url alias failing offline, init with addAsWorkspace, duplicate init failure.
	parentDir := t.TempDir()
	missingRepo := filepath.Join(t.TempDir(), "no-such-repo.git")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":    "clone",
		"url":       missingRepo,
		"targetDir": parentDir,
	})), "Git-Clone fehlgeschlagen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":     "clone",
		"cloneUrl":   "file://" + missingRepo,
		"targetDir":  parentDir,
		"folderName": "../bad",
	})), "Pfad-Traversal")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":     "clone",
		"cloneUrl":   "file://" + missingRepo,
		"targetDir":  parentDir,
		"folderName": ".ssh",
	})), "Geschützter Zielordnername")

	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":         "init",
		"targetDir":      parentDir,
		"folderName":     "wave4-init",
		"branch":         "trunk",
		"createReadme":   true,
		"gitignoreKind":  "go",
		"initialCommit":  true,
		"addAsWorkspace": true,
	})), `"workspaceId"`)
	// Duplicate folder init fails.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":     "init",
		"parentDir":  parentDir,
		"folderName": "wave4-init",
	})), "Git-Init fehlgeschlagen")
	// Empty dataDir triggers workspaceError on init with addAsWorkspace=true.
	noDataSrv.workspacePath = parentDir
	wave4AssertOK(t, noDataSrv.dispatchTool(ctx, "zenit_git_clone", wave4MustJSON(t, map[string]any{
		"action":         "init",
		"parentDir":      parentDir,
		"folderName":     "wave4-init-nodata",
		"addAsWorkspace": true,
	})), "workspaceError")

	// Empty workspacePath errors for changes/history/branch_stash.
	emptyWS := wave4NewServer(t, "", "", "ws-empty")
	emptyWS.workspacePath = ""
	wave4AssertError(t, emptyWS.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{}`)), "Repository-Pfad fehlt")
	wave4AssertError(t, emptyWS.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{}`)), "Repository-Pfad fehlt")
	wave4AssertError(t, emptyWS.dispatchTool(ctx, "zenit_git_branch_stash", json.RawMessage(`{}`)), "Repository-Pfad fehlt")

	// Non-git directory exercises gitops failure paths in changes, history, branch_stash.
	nonGitDir := t.TempDir()
	ngSrv := wave4NewServer(t, "", nonGitDir, "ws-nongit")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"diff","files":["a.txt"]}`)), "Datei-Diff")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"stage","files":["a.txt"]}`)), "Git-Stage fehlgeschlagen")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"unstage","files":["a.txt"]}`)), "Git-Unstage fehlgeschlagen")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"discard","all":true,"includeUntracked":true}`)), "Verwerfen")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"commit","message":"msg"}`)), "Git-Commit fehlgeschlagen")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_changes", json.RawMessage(`{"action":"resolve_conflict","files":["c.txt"],"strategy":"ours"}`)), "Konfliktlösung")

	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{}`)), "Commit-Log")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{"action":"show","sha":"HEAD"}`)), "Commit-Details")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{"action":"cherry_pick","sha":"HEAD"}`)), "Cherry-Pick")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{"action":"revert","sha":"HEAD"}`)), "Revert")
	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_history", json.RawMessage(`{"action":"reset","sha":"HEAD"}`)), "Git-Reset")

	wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_branch_stash", json.RawMessage(`{bad`)), "Ungültige Parameter")
	for _, tc := range []struct {
		args string
		want string
	}{
		{`{}`, "Branches"},
		{`{"action":"merge","branch":"x"}`, "Merge von Branch"},
		{`{"action":"rebase","branch":"x"}`, "Rebase auf"},
		{`{"action":"delete_branch","branch":"x"}`, "konnte nicht gelöscht"},
		{`{"action":"rename_branch","branch":"old","newName":"new"}`, "umbenannt"},
		{`{"action":"continue","op":"merge"}`, "fehlgeschlagen"},
		{`{"action":"abort","op":"rebase"}`, "fehlgeschlagen"},
		{`{"action":"stash_list"}`, "Stashes"},
		{`{"action":"stash_save","message":"wip"}`, "Stash konnte nicht erstellt"},
		{`{"action":"stash_diff"}`, "Stash-Diff"},
		{`{"action":"stash_apply"}`, "konnte nicht angewendet"},
		{`{"action":"stash_pop"}`, "per Pop"},
		{`{"action":"stash_drop"}`, "konnte nicht gelöscht"},
		{`{"action":"remotes"}`, "Remotes"},
		{`{"action":"remotes","remoteAction":"add","remoteName":"up","remoteUrl":"https://example.com/a.git"}`, "hinzugefügt"},
		{`{"action":"remotes","remoteAction":"set_url","remoteUrl":"https://example.com/a.git"}`, "'remoteName'"},
		{`{"action":"remotes","remoteAction":"set_url","remoteName":"up","remoteUrl":"https://example.com/a.git"}`, "aktualisiert"},
		{`{"action":"remotes","remoteAction":"remove","remoteName":"up"}`, "entfernt"},
		{`{"action":"submodules"}`, "Submodules"},
		{`{"action":"submodules","update":true}`, "Submodules konnten nicht aktualisiert"},
		{`{"action":"delete_tag","tagName":"v1"}`, "Tag"},
	} {
		wave4AssertError(t, ngSrv.dispatchTool(ctx, "zenit_git_branch_stash", json.RawMessage(tc.args)), tc.want)
	}
}

// --- 10. forge_tools.go & forge_sync_tools.go ---

func TestWave4_ForgeToolsValidationAndHTTPErrors(t *testing.T) {
	// flexibleString decoding.
	var fs flexibleString
	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{`null`, "", false},
		{`"101"`, "101", false},
		{`202`, "202", false},
		{`true`, "", true},
	} {
		fs = "preset"
		err := json.Unmarshal([]byte(tc.raw), &fs)
		if (err != nil) != tc.wantErr {
			t.Errorf("flexibleString(%s) err=%v wantErr=%v", tc.raw, err, tc.wantErr)
		}
		if err == nil && string(fs) != tc.want {
			t.Errorf("flexibleString(%s) = %q, want %q", tc.raw, fs, tc.want)
		}
	}

	// Path containment helper edge cases.
	if _, _, err := canonicalizePathForContainment("   ", ""); err == nil {
		t.Fatal("expected error for empty path")
	}
	if _, _, err := canonicalizePathForContainment("bad\x00path", ""); err == nil {
		t.Fatal("expected error for NUL byte path")
	}
	if isPathWithinAnyRoot("/tmp/ws2/file", []string{"/tmp/ws"}) {
		t.Fatal("sibling prefix must not match root")
	}
	if !isPathWithinAnyRoot("/tmp/ws", []string{"/tmp/ws"}) {
		t.Fatal("exact root must match")
	}
	emptySrv := &Server{}
	if _, err := emptySrv.resolveConfinedPath("foo"); err == nil {
		t.Fatal("expected error when allowedWorkspaceRoots is empty")
	}
	if got, err := emptySrv.resolveForgeRepoPath("", true); err != nil || got != "" {
		t.Fatalf("resolveForgeRepoPath empty allowEmpty=true got (%q, %v)", got, err)
	}
	protSrv := &Server{workspacePath: wave4ProtectedDir(t, ".ssh")}
	if got, err := protSrv.resolveForgeRepoPath("", true); err != nil || got != "" {
		t.Fatalf("resolveForgeRepoPath protected allowEmpty=true got (%q, %v)", got, err)
	}
	if _, err := protSrv.resolveForgeRepoPath("", false); err == nil {
		t.Fatal("expected error for protected workspacePath with allowEmpty=false")
	}

	// Mock GitLab server that returns 500 for every API call to hit error branches cleanly.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	}))
	defer ts.Close()

	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := gitforge.NewStore(dataDir)
	if err != nil {
		t.Fatalf("gitforge.NewStore: %v", err)
	}
	inst, err := store.Add(gitforge.InstanceConfig{
		Name:      "ErrGitLab",
		Provider:  gitforge.ProviderGitLab,
		BaseURL:   ts.URL,
		Token:     "glpat-wave4-err-token",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	srv := wave4NewServer(t, dataDir, wsDir, "ws-forge-w4")
	ctx := context.Background()

	if _, handled := srv.callForgeTool(ctx, "zenit_forge_unknown", json.RawMessage(`{}`)); handled {
		t.Fatal("expected unknown forge tool to return handled=false")
	}

	// Instances.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_instances", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_instances", json.RawMessage(`{"testInstanceId":"missing"}`)), "Verbindungstest")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_instances", wave4MustJSON(t, map[string]any{"path": t.TempDir()})), "außerhalb")

	base := map[string]any{"instanceId": inst.ID, "repo": "acme/demo"}
	callWith := func(extra map[string]any) json.RawMessage {
		m := make(map[string]any, len(base)+len(extra))
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return wave4MustJSON(t, m)
	}

	// Issues: invalid JSON, resolveClient error, validation, and 500 error branches.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", json.RawMessage(`{"instanceId":"missing","repo":"a/b"}`)), "aufgelöst")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "list"})), "Issues konnten nicht geladen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "create"})), "'title'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "create", "title": "Bug"})), "Issue konnte nicht erstellt")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "comment"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "comment", "number": 1})), "'body'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "comment", "number": 1, "body": "hi"})), "Issue-Kommentar")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "state"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "state", "number": 1, "state": "merged"})), "open")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "state", "number": 1, "state": "closed"})), "Issue-Status")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_issues", callWith(map[string]any{"action": "unknown"})), "Unbekannte Aktion")

	// PRs: invalid JSON, resolveClient error, validation, and 500 error branches.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", json.RawMessage(`{"instanceId":"missing","repo":"a/b"}`)), "aufgelöst")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "list"})), "Pull/Merge Requests")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "create"})), "'title'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "create", "title": "PR"})), "'sourceBranch'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "create", "title": "PR", "sourceBranch": "feat"})), "erstellt")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "merge"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "merge", "number": 1, "method": "magic"})), "Merge-Methode")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "merge", "number": 1, "method": "squash"})), "gemergt")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "comment"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "comment", "number": 1})), "'body'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "comment", "number": 1, "body": "lgtm"})), "PR/MR-Kommentar")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "detail"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "detail", "number": 1})), "geladen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "files"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "files", "number": 1})), "Dateien")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "comments"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "comments", "number": 1})), "Kommentare")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "review"})), "'number'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "review", "number": 1})), "Review")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_prs", callWith(map[string]any{"action": "bogus"})), "Unbekannte Aktion")

	// Pipelines (with numeric flexibleString IDs).
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", json.RawMessage(`{"instanceId":"missing","repo":"a/b"}`)), "aufgelöst")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "list"})), "Pipelines")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "logs"})), "'pipelineId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "logs", "pipelineId": 101})), "Pipeline-Logs")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "retry"})), "'pipelineId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "retry", "pipelineId": 101})), "neu gestartet")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "job_log"})), "'jobId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "job_log", "jobId": 202})), "Job-Log")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "cancel"})), "'pipelineId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "cancel", "pipelineId": 101})), "abgebrochen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_pipelines", callWith(map[string]any{"action": "bogus"})), "Unbekannte Aktion")

	// Releases & Repos.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", json.RawMessage(`{"instanceId":"missing","repo":"a/b"}`)), "aufgelöst")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", callWith(map[string]any{"action": "list"})), "Releases")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", callWith(map[string]any{"action": "create"})), "'tagName'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", callWith(map[string]any{"action": "create", "tagName": "v1.0.0"})), "erstellt")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_releases", callWith(map[string]any{"action": "bogus"})), "Unbekannte Aktion")

	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_repos", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_repos", json.RawMessage(`{}`)), "'instanceId'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_repos", json.RawMessage(`{"instanceId":"missing"}`)), "geladen")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_forge_repos", wave4MustJSON(t, map[string]any{"instanceId": inst.ID, "search": "demo"})), "Repositories")
}

func TestWave4_ForgeSyncToolsHelpersAndErrors(t *testing.T) {
	f := false
	if !boolOrDefault(nil, true) || boolOrDefault(&f, true) {
		t.Fatal("boolOrDefault returned unexpected value")
	}

	for _, tc := range []struct {
		old, next, want string
	}{
		{"v1.0.0", "invalid", "patch"},
		{"", "v2.0.0", "major"},
		{"", "v0.3.0", "minor"},
		{"", "v0.0.5", "patch"},
		{"v1.2.3", "v2.0.0-rc.1", "major"},
		{"v1.2.3", "v1.3.0+build.1", "minor"},
		{"v1.2.3", "v1.2.4", "patch"},
		{"v1.2.3", "v1.2.3", "none"},
	} {
		if got := inferSemVerBump(tc.old, tc.next); got != tc.want {
			t.Errorf("inferSemVerBump(%q, %q) = %q, want %q", tc.old, tc.next, got, tc.want)
		}
	}

	wsDir := t.TempDir()
	missingSub := filepath.Join(wsDir, "missing")
	srv := wave4NewServer(t, "", wsDir, "ws-fsync-w4")
	ctx := context.Background()

	// Non-git repo SyncStatus reports isGitRepo=false cleanly without error.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_forge_git_sync", json.RawMessage(`{}`)), `"isGitRepo": false`)

	// Invalid JSON args & missing-dir failure branches.
	for _, tc := range []struct {
		tool string
		args json.RawMessage
		want string
	}{
		{"zenit_forge_git_sync", json.RawMessage(`{bad`), "Ungültige Parameter"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"path": missingSub}), "Git-Sync-Status"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"action": "fetch", "path": missingSub}), "Git-Fetch"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"action": "pull", "path": missingSub}), "Git-Pull"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"action": "push", "path": missingSub}), "Git-Push"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"action": "switch_branch", "branch": "dev", "path": missingSub}), "Branch-Wechsel"},
		{"zenit_forge_git_sync", wave4MustJSON(t, map[string]any{"action": "tag", "tagName": "v1.0.0", "path": missingSub}), "Git-Tag"},
		{"zenit_forge_changelog", json.RawMessage(`{bad`), "Ungültige Parameter"},
		{"zenit_forge_changelog", wave4MustJSON(t, map[string]any{"path": missingSub}), "Release-Changelog"},
		{"zenit_forge_release_publish", json.RawMessage(`{bad`), "Ungültige Parameter"},
		{"zenit_forge_release_publish", wave4MustJSON(t, map[string]any{"tagName": "v1.0.0", "path": missingSub}), "veröffentlicht"},
		{"zenit_release_plan", json.RawMessage(`{bad`), "Ungültige Parameter"},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, tc.args), tc.want)
	}

	// Empty workspacePath errors.
	srv.workspacePath = ""
	for _, tc := range []struct {
		tool string
		args string
	}{
		{"zenit_forge_git_sync", `{}`},
		{"zenit_forge_changelog", `{}`},
		{"zenit_forge_release_publish", `{"tagName":"v1.0.0"}`},
		{"zenit_release_plan", `{}`},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.args)), "Repository-Pfad fehlt")
	}

	// Release plan on a non-git dir still falls back safely or returns cleanly.
	srv.workspacePath = t.TempDir()
	srv.workspaceID = ""
	res := srv.dispatchTool(ctx, "zenit_release_plan", json.RawMessage(`{}`))
	if len(res.Content) == 0 || res.Content[0].Text == "" {
		t.Fatalf("expected non-empty response from zenit_release_plan on non-git dir, got %+v", res)
	}
}

// --- 11. graph_v2..v5 tools ---

func TestWave4_GraphV2ToV5ValidationAndEdgePaths(t *testing.T) {
	wsDir := wave4MinimalGoRepo(t)
	srv := wave4NewServer(t, "", wsDir, "ws-graph-w4")
	ctx := context.Background()

	// Pure helper nil guards & non-git countAnalyzedGitCommits.
	if !graphHasPageRank(nil) {
		t.Fatal("expected graphHasPageRank(nil) = true")
	}
	ensureGraphPageRank(nil)
	srv.ensureGraphEnriched(wsDir, nil)
	if got := countAnalyzedGitCommits(wsDir, 10, codegraph.GitIntel{
		FileStats: map[string]codegraph.GitFileStat{"a.go": {Commits: 3}, "b.go": {Commits: 7}},
	}); got != 7 {
		t.Fatalf("countAnalyzedGitCommits = %d, want 7", got)
	}
	if _, err := srv.loadGraphForPath(""); err == nil {
		t.Fatal("expected error for empty rootPath")
	}
	if _, err := srv.loadGraphForPath(wave4ProtectedDir(t, ".ssh")); err == nil {
		t.Fatal("expected error for protected rootPath")
	}

	for _, tc := range []struct {
		tool string
		args string
		want string
	}{
		// Graph v2
		{"zenit_graph_impact", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_impact", `{"targets":["a"],"maxHops":-1}`, "maxHops"},
		{"zenit_graph_impact", `{"targets":["   "]}`, "'targets'"},
		{"zenit_graph_diff_impact", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_diff_impact", `{"maxHops":-1}`, "maxHops"},
		{"zenit_graph_context_pack", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_context_pack", `{}`, "'task'"},
		{"zenit_graph_context_pack", `{"task":"t","maxTokens":-1}`, "maxTokens"},
		{"zenit_graph_context_pack", `{"task":"t","maxFiles":-1}`, "maxFiles"},
		{"zenit_graph_analytics", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_symbol", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_symbol", `{"symbol":"  "}`, "'symbol'"},
		{"zenit_graph_hotspots", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_hotspots", `{"limit":-1}`, "limit"},
		// Graph v3
		{"zenit_graph_subgraph", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_subgraph", `{"seeds":[" "]}`, "'seeds'"},
		{"zenit_graph_subgraph", `{"seeds":["a"],"direction":"sideways"}`, "direction"},
		{"zenit_graph_subgraph", `{"seeds":["a"],"maxHops":-1}`, "maxHops"},
		{"zenit_graph_subgraph", `{"seeds":["a"],"maxNodes":-1}`, "maxNodes"},
		{"zenit_graph_arch_check", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_communities", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_history", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_history", `{"limit":-1}`, "limit"},
		{"zenit_graph_export", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_export", `{"format":"xml"}`, "Format"},
		{"zenit_graph_export", `{"clusterBy":"author"}`, "clusterBy"},
		{"zenit_graph_export", `{"maxHops":-1}`, "maxHops"},
		{"zenit_graph_export", `{"maxNodes":-1}`, "maxNodes"},
		// Graph v4
		{"zenit_graph_gql", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_contracts", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_plan", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_plan", `{}`, "'task'"},
		{"zenit_graph_plan", `{"task":"x","maxSteps":-1}`, "maxSteps"},
		{"zenit_graph_alerts", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_callchain", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_callchain", `{"from":"a"}`, "'from' und 'to'"},
		{"zenit_graph_callchain", `{"from":"a","to":"b","maxPaths":-1}`, "maxPaths"},
		{"zenit_graph_callchain", `{"from":"a","to":"b","maxHops":-1}`, "maxHops"},
		// Graph v5
		{"zenit_graph_similar", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_similar", `{"min_similarity":-0.1}`, "min_similarity"},
		{"zenit_graph_similar", `{"min_similarity":1.5}`, "min_similarity"},
		{"zenit_graph_similar", `{"limit":-1}`, "limit"},
		{"zenit_graph_git_diff", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_refactor_preview", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_refactor_preview", `{}`, "'symbol'"},
		{"zenit_graph_benchmark", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_brief", `{bad`, "Ungültige Parameter"},
		{"zenit_graph_brief", `{"max_tokens":-1}`, "max_tokens"},
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tc.tool, json.RawMessage(tc.args)), tc.want)
	}

	// Valid camelCase alias & extra branches on graph v4/v5.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_alerts", json.RawMessage(`{"refresh":true}`)), `"alerts"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_similar", json.RawMessage(`{"duplicates":true,"minSimilarity":0.9}`)), `"pairs"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_refactor_preview", json.RawMessage(`{"symbol":"handlePing","newName":"handlePong"}`)), `"occurrences"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_graph_brief", json.RawMessage(`{"maxTokens":300,"writeFile":true}`)), `"writtenPath"`)
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_graph_git_diff", json.RawMessage(`{"baseRef":"HEAD"}`)), "Git-Architektur-Diff")

	// Empty workspacePath errors on graph loaders.
	srv.workspacePath = ""
	for _, tool := range []string{
		"zenit_graph_alerts", "zenit_graph_benchmark", "zenit_graph_gql",
		"zenit_graph_contracts", "zenit_graph_communities", "zenit_graph_arch_check",
		"zenit_graph_history", "zenit_graph_export", "zenit_graph_analytics",
		"zenit_graph_hotspots", "zenit_graph_diff_impact", "zenit_graph_similar",
		"zenit_graph_git_diff", "zenit_graph_brief",
	} {
		wave4AssertError(t, srv.dispatchTool(ctx, tool, json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	}
}

// --- 12. devstack_tools.go, env_tools.go, v13_tools.go ---

func TestWave4_DevStackEnvAndV13EdgePaths(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	defer netguard.ClearSelfListenAddrs()

	tsOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/large" {
			_, _ = w.Write([]byte(strings.Repeat("A", maxMCPBodyPreviewBytes+256)))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`ok`))
	}))
	defer tsOK.Close()

	tsFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`err`))
	}))
	defer tsFail.Close()

	closedPort := wave4ClosedLoopbackPort(t)
	okPort := wave4URLPort(t, tsOK.URL)
	failPort := wave4URLPort(t, tsFail.URL)

	wsDir := t.TempDir()
	servicesJSON := fmt.Sprintf(`{
		"mode": "override",
		"services": [
			{"id": "ok-svc", "name": "OK Service", "command": "echo ok", "port": %d, "healthUrl": %q},
			{"id": "bad-svc", "name": "Bad Service", "command": "echo bad", "port": %d, "healthUrl": %q},
			{"id": "down-svc", "name": "Down Service", "command": "echo down", "port": %d},
			{"id": "noport-svc", "name": "NoPort Service", "command": "echo np"}
		]
	}`, okPort, tsOK.URL+"/health", failPort, tsFail.URL+"/health", closedPort)
	wave4WriteFile(t, filepath.Join(wsDir, ".agent", "services.json"), servicesJSON, 0o644)

	// Legacy .agents/ layout for env_tools.go inspectAgentsDirectory.
	legacyWS := t.TempDir()
	wave4WriteFile(t, filepath.Join(legacyWS, ".agents", "rules", "01.md"), "# rule\n", 0o644)
	if err := os.MkdirAll(filepath.Join(legacyWS, ".agents", "rules", "subdir"), 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	wave4WriteFile(t, filepath.Join(legacyWS, ".agents", "agents", "helper.md"), "# agent\n", 0o644)
	agStatus := inspectAgentsDirectory(legacyWS)
	if agStatus.RulesCount != 1 || agStatus.AgentsCount != 1 {
		t.Fatalf("unexpected legacy inspectAgentsDirectory: %+v", agStatus)
	}
	if got := listMarkdownFiles(wave4ProtectedDir(t, ".ssh")); len(got) != 0 {
		t.Fatalf("expected empty slice for protected dir, got %v", got)
	}
	if regularFileExists(wave4ProtectedDir(t, ".ssh")) || regularFileExists(legacyWS) {
		t.Fatal("expected regularFileExists=false for protected path and directory")
	}

	srv := wave4NewServer(t, "", wsDir, "ws-ds-w4")
	ctx := context.Background()

	// service_list with health checks enabled & disabled.
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_list", json.RawMessage(`{"checkHealth":true}`)), `"healthy"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_list", json.RawMessage(`{"checkHealth":false}`)), `"running"`)

	// service_logs branches.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"limit":-1}`)), "limit")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"serviceId":"unknown-svc"}`)), "Verfügbare Services")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"serviceId":"ok-svc","limit":999}`)), `"healthy"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"serviceId":"bad-svc"}`)), "HTTP 500")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"serviceId":"down-svc"}`)), `"stopped"`)
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_logs", json.RawMessage(`{"serviceId":"noport-svc"}`)), "kein fester Port")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_service_logs", wave4MustJSON(t, map[string]any{
		"healthUrl": fmt.Sprintf("http://127.0.0.1:%d/health", closedPort),
	})), `"unreachable"`)

	// fetchDaemonServiceLogs edge cases.
	if lines, _, ok := srv.fetchDaemonServiceLogs(ctx, "", 10); ok || lines != nil {
		t.Fatal("expected empty serviceID to return false")
	}
	var daemonRespMode string
	tsDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		switch daemonRespMode {
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		case "badjson":
			_, _ = w.Write([]byte(`{not-json`))
		case "nulllines":
			_, _ = w.Write([]byte(`{"serviceId":"s","lines":null}`))
		}
	}))
	defer tsDaemon.Close()
	srv.SetDaemonURL(tsDaemon.URL)
	daemonRespMode = "500"
	if _, _, ok := srv.fetchDaemonServiceLogs(ctx, "svc", 10); ok {
		t.Fatal("expected false on daemon 500")
	}
	daemonRespMode = "badjson"
	if _, _, ok := srv.fetchDaemonServiceLogs(ctx, "svc", 10); ok {
		t.Fatal("expected false on invalid daemon JSON")
	}
	daemonRespMode = "nulllines"
	if lines, _, ok := srv.fetchDaemonServiceLogs(ctx, "svc", 10); !ok || len(lines) != 0 {
		t.Fatalf("expected ok with empty lines, got ok=%v lines=%v", ok, lines)
	}
	srv.SetDaemonURL("http://127.0.0.1:1")

	// readTailLogLines & inferServiceLogLevel & isStrictLoopbackHost.
	logPath := filepath.Join(wsDir, "sample.log")
	wave4WriteFile(t, logPath, "line1\nline2\nWARN head\nERROR tail\n", 0o644)
	if got := readTailLogLines(filepath.Join(wsDir, "missing.log"), 10, 100); got != nil {
		t.Fatalf("expected nil for missing log, got %v", got)
	}
	if got := readTailLogLines(logPath, 2, 18); len(got) == 0 || len(got) > 2 {
		t.Fatalf("unexpected truncated tail lines: %v", got)
	}
	for in, want := range map[string]string{
		"PANIC boom":     "error",
		"fatal err":      "error",
		"Exception here": "error",
		"warning msg":    "warn",
		"all good":       "info",
	} {
		if got := inferServiceLogLevel(in); got != want {
			t.Errorf("inferServiceLogLevel(%q) = %q, want %q", in, got, want)
		}
	}
	if !isStrictLoopbackHost("::ffff:127.0.0.1") || !isStrictLoopbackHost("localhost.") || isStrictLoopbackHost("example.com") {
		t.Fatal("isStrictLoopbackHost returned unexpected result")
	}

	// worktree_create / worktree_list validation & non-git errors.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{}`)), "'name'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{"name":".ssh"}`)), "Geschützter Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{"name":"wt","branch":".git"}`)), "Geschützter Pfad")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_create", json.RawMessage(`{"name":"wt"}`)), "erstellt werden")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_list", json.RawMessage(`{bad`)), "Ungültige Parameter")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_worktree_list", json.RawMessage(`{}`)), "aufgelistet")

	// Invalid JSON & workspace guards for devstack/env/v13 tools.
	for _, tool := range []string{"zenit_service_list", "zenit_service_logs", "zenit_env_check", "zenit_env_analyze", "zenit_env_status", "zenit_migrate_agent", "zenit_api_routes", "zenit_api_request", "zenit_browser_audit"} {
		wave4AssertError(t, srv.dispatchTool(ctx, tool, json.RawMessage(`{bad`)), "Ungültige Parameter")
	}
	// v13 API request truncation & error paths.
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_api_request", json.RawMessage(`{}`)), "'url'")
	wave4AssertError(t, srv.dispatchTool(ctx, "zenit_api_request", wave4MustJSON(t, map[string]any{
		"url": fmt.Sprintf("http://127.0.0.1:%d/down", closedPort),
	})), "API-Request fehlgeschlagen")
	wave4AssertOK(t, srv.dispatchTool(ctx, "zenit_api_request", wave4MustJSON(t, map[string]any{
		"url": tsOK.URL + "/large",
	})), `"bodyTruncated": true`)

	// checkSelfSSRF default ports 80/443 and malformed URL.
	if err := srv.checkSelfSSRF("http://[::bad"); err != nil {
		t.Fatalf("expected nil for malformed URL in checkSelfSSRF, got %v", err)
	}
	srv.SetDaemonURL("http://127.0.0.1")
	if err := srv.checkSelfSSRF("http://localhost/api/health"); err == nil {
		t.Fatal("expected HTTP default port 80 self-SSRF block")
	}
	srv.SetDaemonURL("https://127.0.0.1")
	if err := srv.checkSelfSSRF("https://localhost/api/health"); err == nil {
		t.Fatal("expected HTTPS default port 443 self-SSRF block")
	}

	// Empty & protected workspacePath guards.
	srv.workspacePath = ""
	for _, tool := range []string{"zenit_service_list", "zenit_service_logs", "zenit_worktree_list", "zenit_worktree_create", "zenit_env_check", "zenit_env_analyze", "zenit_env_status", "zenit_migrate_agent", "zenit_api_routes"} {
		wave4AssertError(t, srv.dispatchTool(ctx, tool, json.RawMessage(`{}`)), "Kein Workspace-Pfad")
	}
	srv.workspacePath = wave4ProtectedDir(t, ".ssh")
	for _, tool := range []string{"zenit_service_list", "zenit_service_logs", "zenit_worktree_list", "zenit_worktree_create", "zenit_env_check", "zenit_env_analyze", "zenit_env_status", "zenit_migrate_agent", "zenit_api_routes"} {
		wave4AssertError(t, srv.dispatchTool(ctx, tool, json.RawMessage(`{}`)), "Geschützter Pfad")
	}
}

// --- 13. probe.go ---

func TestWave4_ProbeHelpersAndStdioEdgeCases(t *testing.T) {
	ctx := context.Background()

	// Empty command & missing binary (with secret redaction).
	resEmpty := ProbeStdioServer(nil, ProbeTarget{ID: "empty"})
	if resEmpty.OK || resEmpty.Error == "" {
		t.Fatalf("expected error for empty command, got %+v", resEmpty)
	}
	resMissing := ProbeStdioServer(ctx, ProbeTarget{
		ID:      "missing",
		Command: filepath.Join(t.TempDir(), "super-secret-bin"),
		Env:     map[string]string{"TOK": "super-secret-bin"},
		WorkDir: t.TempDir(),
	})
	if resMissing.OK || strings.Contains(resMissing.Error, "super-secret-bin") || !strings.Contains(resMissing.Error, "[REDACTED]") {
		t.Fatalf("expected sanitized start error, got %+v", resMissing)
	}

	// Fake script emitting stderr and exiting immediately -> EOF + stderr snippet.
	eofScript := filepath.Join(t.TempDir(), "eof.sh")
	wave4WriteFile(t, eofScript, "#!/bin/sh\necho 'fatal boom token123456' >&2\nexit 1\n", 0o755)
	resEOF := ProbeStdioServer(ctx, ProbeTarget{
		ID:      "eof",
		Command: eofScript,
		Env:     map[string]string{"SECRET": "token123456"},
	})
	if resEOF.OK || !strings.Contains(resEOF.Error, "stderr:") || strings.Contains(resEOF.Error, "token123456") {
		t.Fatalf("expected EOF error with sanitized stderr, got %+v", resEOF)
	}

	// runJSONRPCProbe handles banners, non-matching IDs, and RPC errors.
	var outBuf bytes.Buffer
	respLines := strings.Join([]string{
		"",
		"banner line",
		"{not-json",
		`{"jsonrpc":"2.0","id":99,"result":{}}`,
		`{"jsonrpc":"2.0","id":"1","error":{"code":-32000,"message":"init failed"}}`,
	}, "\n") + "\n"
	var pr ProbeResult
	if err := runJSONRPCProbe(ctx, &outBuf, strings.NewReader(respLines), &pr); err == nil || !strings.Contains(err.Error(), "init failed") {
		t.Fatalf("expected init RPC error, got %v", err)
	}

	// Helper unit checks.
	if got := extractWorkspaceArg([]string{"mcp", "-w", "/a"}); got != "/a" {
		t.Fatalf("extractWorkspaceArg(-w) = %q", got)
	}
	if got := extractWorkspaceArg([]string{"mcp", "--workspace=/b"}); got != "/b" {
		t.Fatalf("extractWorkspaceArg(=) = %q", got)
	}
	if got := extractFlagArg([]string{"--workspace-id", "w1"}, "--workspace-id"); got != "w1" {
		t.Fatalf("extractFlagArg(space) = %q", got)
	}
	if got := extractFlagArg([]string{"--workspace-id=w2"}, "--workspace-id"); got != "w2" {
		t.Fatalf("extractFlagArg(=) = %q", got)
	}
	if !matchesNumericRPCID(json.RawMessage(`"2"`), 2) || matchesNumericRPCID(json.RawMessage(`null`), 2) || matchesNumericRPCID(json.RawMessage(`"x"`), 2) {
		t.Fatal("matchesNumericRPCID returned unexpected result")
	}
	if !isGoTestBinary("mcp.test") || !isGoTestBinary("mcp.test.exe") || isGoTestBinary("zenit-ops") {
		t.Fatal("isGoTestBinary returned unexpected result")
	}
	if !shouldUseInProcessSelfProbe("zenit-ops", "mcp.test", nil) || !shouldUseInProcessSelfProbe("other", "mcp.test", []string{"mcp"}) || shouldUseInProcessSelfProbe("other", "bin", []string{"mcp"}) {
		t.Fatal("shouldUseInProcessSelfProbe returned unexpected result")
	}
	merged := mergeProcessEnv([]string{"FOO=old", "KEEP=1"}, map[string]string{"FOO": "new", " ": "skip", "BAR": "2"})
	joined := strings.Join(merged, "\n")
	if !strings.Contains(joined, "FOO=new") || strings.Contains(joined, "FOO=old") || !strings.Contains(joined, "BAR=2") {
		t.Fatalf("unexpected mergeProcessEnv: %v", merged)
	}
	if got := sanitizeProbeError("short abc long secret999", map[string]string{"A": "abc", "B": "secret999"}); !strings.Contains(got, "abc") || strings.Contains(got, "secret999") {
		t.Fatalf("unexpected sanitizeProbeError: %q", got)
	}
	lb := &limitedBuffer{limit: 5}
	_, _ = lb.Write([]byte("12345678"))
	if lb.String() != "12345" {
		t.Fatalf("limitedBuffer = %q, want 12345", lb.String())
	}

	// loadWorkspaceProbeTargets with legacy .agents/mcp.json using "servers" key and HTTP entry.
	legacyWS := t.TempDir()
	wave4WriteFile(t, filepath.Join(legacyWS, ".agents", "mcp.json"), `{
		"servers": {
			"remote-http": {"url": "https://mcp.example.com/sse"},
			"custom-stdio": {"command": "echo", "args": ["hi"]},
			"zenit-ops": {"command": "zenit-ops", "args": ["mcp"]}
		}
	}`, 0o644)
	targets, nonStdio := loadWorkspaceProbeTargets(legacyWS, "zenit-ops.test")
	if len(targets) != 2 || len(nonStdio) != 1 || nonStdio[0].ID != "remote-http" {
		t.Fatalf("unexpected probe targets=%+v nonStdio=%+v", targets, nonStdio)
	}

	// CallLocalTool edge cases.
	if r := CallLocalTool(nil, Options{}, "   ", nil); r.OK || r.Error == "" {
		t.Fatalf("expected error for empty tool name, got %+v", r)
	}
	if r := CallLocalTool(ctx, Options{DataDir: t.TempDir(), WorkspacePath: wave4ProtectedDir(t, ".ssh")}, "zenit_env_status", nil); r.OK || !strings.Contains(strings.ToLower(r.Error), "protected") {
		t.Fatalf("expected protected path error, got %+v", r)
	}
	if r := CallLocalTool(ctx, Options{DataDir: t.TempDir(), WorkspacePath: t.TempDir()}, "zenit_does_not_exist", nil); r.OK || r.Error == "" {
		t.Fatalf("expected error for unknown tool, got %+v", r)
	}
}

// --- 14. prompts_resources.go, server.go, helpers.go ---

func TestWave4_PromptsResourcesServerAndHelpers(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	wsID := "ws-res-w4"

	// Populate file-backed resources.
	wave4WriteFile(t, filepath.Join(wsDir, "AGENTS.md"), "# Agents Rule\n", 0o644)
	wave4WriteFile(t, filepath.Join(wsDir, "CONTRACTS.md"), "# Contracts Rule\n", 0o644)
	wave4WriteFile(t, filepath.Join(wsDir, ".zenit-graph", "agent-brief.md"), "# Cached Brief\n", 0o644)

	// Persist handoff with ResumePrompt only (no Markdown) to test switch branch.
	recs := []handoff.HandoffRecord{
		{ID: "h1", WorkspaceID: wsID, Title: "OnlyPrompt", Summary: "S", ResumePrompt: "Resume from checkpoint"},
	}
	rawH, _ := json.Marshal(recs)
	wave4WriteFile(t, filepath.Join(dataDir, "handoffs", wsID+".json"), string(rawH), 0o600)

	srv := wave4NewServer(t, dataDir, wsDir, wsID)
	ctx := context.Background()

	for uri, want := range map[string]string{
		resourceURIAgentsMD:   "# Agents Rule",
		resourceURIContracts:  "# Contracts Rule",
		resourceURIAgentBrief: "# Cached Brief",
		resourceURIHandoff:    "Resume from checkpoint",
	} {
		res, rpcErr := srv.readResource(ctx, uri)
		if rpcErr != nil || len(res.Contents) != 1 || !strings.Contains(res.Contents[0].Text, want) {
			t.Fatalf("readResource(%s) = (%+v, %v), want %q", uri, res, rpcErr, want)
		}
	}

	// server.go helpers & NewServer resolving workspacePath from config store via WorkspaceID.
	if got := shellQuoteArg(""); got != `""` {
		t.Fatalf("shellQuoteArg empty = %q", got)
	}
	if got := shellQuoteArg("simple"); got != "simple" {
		t.Fatalf("shellQuoteArg simple = %q", got)
	}
	if got := shellQuoteArg("has space"); got != `"has space"` {
		t.Fatalf("shellQuoteArg space = %q", got)
	}
	info := BuildInfo("", "")
	if info.Command != serverName || !strings.Contains(info.Snippets["codex"], "[mcp_servers.zenit-ops]") {
		t.Fatalf("unexpected BuildInfo: %+v", info)
	}
	var nilSrv *Server
	if err := nilSrv.Close(); err != nil {
		t.Fatalf("nil Server Close err: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	savedWS, err := cfgStore.AddWorkspace("ResolvedByID", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	resolvedSrv, err := NewServer(Options{DataDir: dataDir, WorkspaceID: savedWS.ID})
	if err != nil {
		t.Fatalf("NewServer by WorkspaceID: %v", err)
	}
	defer resolvedSrv.Close()
	if resolvedSrv.WorkspacePath() != filepath.Clean(wsDir) {
		t.Fatalf("expected resolved workspacePath %q, got %q", wsDir, resolvedSrv.WorkspacePath())
	}

	// helpers.go edge cases.
	if err := decodeToolArgs(json.RawMessage("null"), &struct{}{}); err != nil {
		t.Fatalf("decodeToolArgs(null): %v", err)
	}
	if !isMissingID(nil) || !isMissingID(json.RawMessage("null")) || isMissingID(json.RawMessage("1")) {
		t.Fatal("isMissingID unexpected result")
	}
	if string(normalizeID(nil)) != "null" || string(normalizeID(json.RawMessage(" 5 "))) != "5" {
		t.Fatal("normalizeID unexpected result")
	}
	if !isValidTaskStatus("review") || isValidTaskStatus("nope") {
		t.Fatal("isValidTaskStatus unexpected result")
	}
	if fallbackWorkspaceID(".") != "local-workspace" || fallbackWorkspaceID("---") != "local-workspace" || fallbackWorkspaceID("/a/My App") != "local-My-App" {
		t.Fatal("fallbackWorkspaceID unexpected result")
	}
	if expandHomePath("/abs/path") != "/abs/path" {
		t.Fatal("expandHomePath modified absolute path")
	}
	if expandHomePath("~") == "" || !strings.HasSuffix(expandHomePath("~/sub"), "sub") {
		t.Fatal("expandHomePath tilde failed")
	}
	if res := toolSuccessJSON(make(chan int)); !res.IsError {
		t.Fatalf("expected toolSuccessJSON error for unmarshalable value, got %+v", res)
	}
}
