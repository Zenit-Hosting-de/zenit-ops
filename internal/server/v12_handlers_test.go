package server

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/dockerops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

type v12Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func createV12FixtureRepo(t *testing.T) v12Fixture {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (v1.2.0)\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.2.0\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-v12-fixture\n\ngo 1.22\n",
		"main.go": `package main

import "fmt"

func main() {
	fmt.Println("zenit-v12-fixture")
}
`,
		"package.json": `{
  "name": "zenit-v12-frontend",
  "version": "1.2.0",
  "scripts": {
    "start": "ng serve --port 4200",
    "build": "ng build"
  },
  "dependencies": {
    "@angular/core": "^19.0.0"
  }
}
`,
		".env.example": `# Fixture environment template
APP_PORT=8080
DATABASE_URL=postgres://localhost:5432/zenit_v12
OPENAI_API_KEY=
`,
		"docker-compose.yml": `services:
  postgres:
    image: postgres:16-alpine
    ports:
      - "5432:5432"
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	for rel, content := range files {
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "config", "user.name", "Zenit V12 Test")
	runGitCmd(t, repoDir, "config", "user.email", "v12@zenit.local")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "initial v1.2 fixture")

	return v12Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func (f v12Fixture) assertClaudeUntouched(t *testing.T) {
	t.Helper()

	gotMD, err := os.ReadFile(filepath.Join(f.repoDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if string(gotMD) != f.claudeMDContent {
		t.Fatalf("CLAUDE.md was modified!\ngot:  %q\nwant: %q", string(gotMD), f.claudeMDContent)
	}

	gotSettings, err := os.ReadFile(filepath.Join(f.repoDir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	if string(gotSettings) != f.claudeSettingsContent {
		t.Fatalf(".claude/settings.json was modified!\ngot:  %q\nwant: %q", string(gotSettings), f.claudeSettingsContent)
	}
}

func addV12Workspace(t *testing.T, env *integrationEnv, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            "v12-fixture",
		"path":            repoDir,
		"group":           "Testing",
		"defaultProvider": "claude",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestV12DevStackAndDockerHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v12-token")
	fix := createV12FixtureRepo(t)
	defer fix.assertClaudeUntouched(t)

	ws := addV12Workspace(t, env, fix.repoDir)

	// 1. List services (snapshot)
	rawSnap := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/services", nil, http.StatusOK)
	snap := decodeJSON[devstack.WorkspaceServicesSnapshot](t, rawSnap)
	if snap.WorkspaceID != ws.ID {
		t.Fatalf("expected workspaceId %q, got %q", ws.ID, snap.WorkspaceID)
	}

	// 2. Create custom service
	rawCreate := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/services", map[string]any{
		"name":     "Echo Boot Service",
		"category": "custom",
		"command":  `sh -c "echo boot_ok; sleep 30"`,
	}, http.StatusCreated)
	created := decodeJSON[struct {
		Service devstack.ServiceRuntime `json:"service"`
	}](t, rawCreate)
	svcID := created.Service.Spec.ID
	if svcID == "" {
		t.Fatalf("expected non-empty created service ID")
	}

	// 3. Start custom service
	rawStart := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/services/"+svcID+"/start", nil, http.StatusOK)
	started := decodeJSON[struct {
		Service devstack.ServiceRuntime `json:"service"`
	}](t, rawStart)
	if started.Service.PID == 0 {
		t.Fatalf("expected started service PID > 0, got runtime %+v", started.Service)
	}

	// 4. Fetch logs and wait briefly for "boot_ok"
	var foundBootOK bool
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rawLogs := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/services/"+svcID+"/logs?limit=200", nil, http.StatusOK)
		logsResp := decodeJSON[struct {
			ServiceID string             `json:"serviceId"`
			Lines     []devstack.LogLine `json:"lines"`
		}](t, rawLogs)
		for _, line := range logsResp.Lines {
			if strings.Contains(line.Text, "boot_ok") {
				foundBootOK = true
				break
			}
		}
		if foundBootOK {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !foundBootOK {
		t.Fatalf("expected 'boot_ok' in service logs for %s", svcID)
	}

	// 5. Stop custom service
	rawStop := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/services/"+svcID+"/stop", nil, http.StatusOK)
	stopped := decodeJSON[struct {
		Service devstack.ServiceRuntime `json:"service"`
	}](t, rawStop)
	if stopped.Service.Status != "stopped" {
		t.Fatalf("expected stopped status, got %q", stopped.Service.Status)
	}

	// 6. Delete custom service
	rawDel := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/services/"+svcID, nil, http.StatusOK)
	delResp := decodeJSON[struct {
		Deleted string `json:"deleted"`
	}](t, rawDel)
	if delResp.Deleted != svcID {
		t.Fatalf("expected deleted=%q, got %q", svcID, delResp.Deleted)
	}

	// 7. Docker Overview (must gracefully return 200 regardless of Docker daemon availability + discover docker-compose.yml)
	rawDocker := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/docker/overview", nil, http.StatusOK)
	overview := decodeJSON[dockerops.Overview](t, rawDocker)
	if len(overview.Stacks) == 0 {
		t.Fatalf("expected discovered docker-compose.yml stack, got 0 stacks")
	}
	foundCompose := false
	for _, st := range overview.Stacks {
		if strings.HasSuffix(filepath.ToSlash(st.FilePath), "docker-compose.yml") {
			foundCompose = true
			if len(st.Services) < 2 {
				t.Fatalf("expected postgres & redis services in docker-compose.yml, got %v", st.Services)
			}
		}
	}
	if !foundCompose {
		t.Fatalf("expected docker-compose.yml in stacks, got %+v", overview.Stacks)
	}

	// 8. Negative check: invalid Docker container action rejected with 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/abc123/rm", nil, http.StatusBadRequest)
}

func TestV12EnvVaultHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v12-token")
	fix := createV12FixtureRepo(t)
	defer fix.assertClaudeUntouched(t)

	ws := addV12Workspace(t, env, fix.repoDir)

	// 1. Initial report detects missing keys from .env.example
	rawReport := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/env/report", nil, http.StatusOK)
	report := decodeJSON[envvault.VaultReport](t, rawReport)
	if report.MissingCount == 0 {
		t.Fatalf("expected missingCount > 0 before sync, got report %+v", report)
	}
	if !report.ClaudeProtected {
		t.Fatalf("expected claudeProtected == true")
	}

	// 2. Sync missing keys safely into .env + ensure .gitignore
	rawSync := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/sync", map[string]any{
		"targetFile":      ".env",
		"ensureGitIgnore": true,
	}, http.StatusOK)
	syncRes := decodeJSON[envvault.SyncResult](t, rawSync)
	if len(syncRes.AddedKeys) == 0 {
		t.Fatalf("expected sync to add missing keys, got %+v", syncRes)
	}

	// 3. Set secret value — MUST NOT echo raw value back in response
	rawSecret := "sk-live-super-secret-value-9876543210"
	rawSet := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/set", map[string]any{
		"targetFile": ".env",
		"key":        "OPENAI_API_KEY",
		"value":      rawSecret,
	}, http.StatusOK)
	if strings.Contains(string(rawSet), rawSecret) {
		t.Fatalf("POST /env/set leaked raw secret in response: %s", string(rawSet))
	}
	setResp := decodeJSON[struct {
		Saved      bool   `json:"saved"`
		Key        string `json:"key"`
		TargetFile string `json:"targetFile"`
	}](t, rawSet)
	if !setResp.Saved || setResp.Key != "OPENAI_API_KEY" || setResp.TargetFile != ".env" {
		t.Fatalf("unexpected /env/set response: %+v", setResp)
	}

	// 4. Subsequent report must mark OPENAI_API_KEY present and strictly masked
	rawReport2 := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/env/report", nil, http.StatusOK)
	if strings.Contains(string(rawReport2), rawSecret) {
		t.Fatalf("GET /env/report leaked raw secret in response: %s", string(rawReport2))
	}
	report2 := decodeJSON[envvault.VaultReport](t, rawReport2)
	var openAI *envvault.EnvVarEntry
	for i := range report2.Variables {
		if report2.Variables[i].Key == "OPENAI_API_KEY" {
			openAI = &report2.Variables[i]
			break
		}
	}
	if openAI == nil {
		t.Fatalf("OPENAI_API_KEY missing from subsequent report")
	}
	if openAI.Status != "present" || !openAI.IsSecret || openAI.MaskedValue == "" || strings.Contains(openAI.MaskedValue, rawSecret) {
		t.Fatalf("unexpected OPENAI_API_KEY entry: %+v", *openAI)
	}

	// 5. Protected .claude/ path must return 403 Forbidden
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/set", map[string]any{
		"targetFile": ".claude/settings.json",
		"key":        "OPENAI_API_KEY",
		"value":      "nope",
	}, http.StatusForbidden)
}

func TestV12WorktreeHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v12-token")
	fix := createV12FixtureRepo(t)
	defer fix.assertClaudeUntouched(t)

	ws := addV12Workspace(t, env, fix.repoDir)

	// 1. List worktrees (main worktree present)
	rawList := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/worktrees", nil, http.StatusOK)
	listResp := decodeJSON[worktree.ListResponse](t, rawList)
	if len(listResp.Worktrees) < 1 || !listResp.Worktrees[0].IsMain {
		t.Fatalf("expected main worktree in list, got %+v", listResp)
	}

	// 2. Create isolated sandbox worktree
	rawCreate := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees", map[string]any{
		"name": "sandbox-v12",
	}, http.StatusCreated)
	created := decodeJSON[struct {
		Worktree worktree.WorktreeInfo `json:"worktree"`
	}](t, rawCreate)
	wt := created.Worktree
	if wt.Path == "" || !wt.IsManaged || wt.Branch != "agent/sandbox-v12" {
		t.Fatalf("unexpected created worktree: %+v", wt)
	}

	// 3. Edit a tracked file inside the sandbox and inspect diff via HTTP
	editedMain := filepath.Join(wt.Path, "main.go")
	if err := os.WriteFile(editedMain, []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"sandbox-diff-marker\")\n}\n"), 0o644); err != nil {
		t.Fatalf("write sandbox main.go: %v", err)
	}
	rawDiff := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/worktrees/diff?path="+url.QueryEscape(wt.Path), nil, http.StatusOK)
	diffResp := decodeJSON[worktree.DiffSummary](t, rawDiff)
	if !strings.Contains(diffResp.Diff, "sandbox-diff-marker") {
		t.Fatalf("expected sandbox-diff-marker in diff, got %+v", diffResp)
	}

	// 4. Security guard: diff and launch-agent must reject paths outside workspace's registered worktrees
	outsideDir := t.TempDir()
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/worktrees/diff?path="+url.QueryEscape(outsideDir), nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/launch-agent", map[string]any{
		"worktreePath": outsideDir,
		"branch":       "evil",
		"prompt":       "should be rejected",
	}, http.StatusForbidden)

	// 5. Remove sandbox worktree
	rawRemove := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/remove", map[string]any{
		"path":  wt.Path,
		"force": true,
	}, http.StatusOK)
	removeResp := decodeJSON[struct {
		Removed string `json:"removed"`
	}](t, rawRemove)
	if removeResp.Removed != wt.Path {
		t.Fatalf("expected removed=%q, got %q", wt.Path, removeResp.Removed)
	}

	// 6. Prune stale worktree metadata
	rawPrune := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/worktrees/prune", map[string]any{}, http.StatusOK)
	_ = decodeJSON[struct {
		Output string `json:"output"`
	}](t, rawPrune)

	// Confirm removed worktree is no longer listed
	rawListAfter := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/worktrees", nil, http.StatusOK)
	listAfter := decodeJSON[worktree.ListResponse](t, rawListAfter)
	for _, item := range listAfter.Worktrees {
		if item.Path == wt.Path {
			t.Fatalf("removed worktree %q still present in list", wt.Path)
		}
	}
}

func TestV12MCPProbeAndPlaygroundHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v12-token")
	fix := createV12FixtureRepo(t)
	defer fix.assertClaudeUntouched(t)

	ws := addV12Workspace(t, env, fix.repoDir)

	// 1. Live probe of zenit-ops MCP server
	rawProbe := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/mcp/probe", map[string]any{
		"serverIds": []string{"zenit-ops"},
	}, http.StatusOK)
	probeResp := decodeJSON[struct {
		Results []mcp.ProbeResult `json:"results"`
	}](t, rawProbe)
	if len(probeResp.Results) == 0 {
		t.Fatalf("expected at least 1 probe result for zenit-ops, got 0")
	}
	var zenitRes *mcp.ProbeResult
	for i := range probeResp.Results {
		if probeResp.Results[i].ID == "zenit-ops" {
			zenitRes = &probeResp.Results[i]
			break
		}
	}
	if zenitRes == nil {
		t.Fatalf("expected zenit-ops in probe results, got %+v", probeResp.Results)
	}
	if !zenitRes.OK {
		t.Fatalf("expected zenit-ops probe ok=true, got error=%q (%+v)", zenitRes.Error, *zenitRes)
	}
	if zenitRes.ToolCount != 27 {
		t.Fatalf("expected zenit-ops toolCount == 27, got %d (tools=%v)", zenitRes.ToolCount, zenitRes.Tools)
	}

	// 2. Direct MCP Playground tool call: zenit_env_check
	rawCall := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/mcp/call", map[string]any{
		"tool": "zenit_env_check",
		"args": map[string]any{},
	}, http.StatusOK)
	callResp := decodeJSON[mcp.ToolCallResult](t, rawCall)
	if !callResp.OK {
		t.Fatalf("expected zenit_env_check ok=true, got error=%q (%+v)", callResp.Error, callResp)
	}
	if callResp.Tool != "zenit_env_check" {
		t.Fatalf("expected tool=zenit_env_check, got %q", callResp.Tool)
	}
	if callResp.Output == nil {
		t.Fatalf("expected non-nil output from zenit_env_check")
	}

	// 3. Empty tool name rejected with 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/mcp/call", map[string]any{
		"tool": "",
	}, http.StatusBadRequest)
}
