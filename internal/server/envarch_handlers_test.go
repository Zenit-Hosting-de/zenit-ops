package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

const (
	testClaudeMDSentinel       = "# Private Claude Instructions\nDO NOT TOUCH THIS FILE\n"
	testClaudeSettingsSentinel = "{\"protected\": true, \"owner\": \"user\"}\n"
)

func boolPtr(v bool) *bool { return &v }

func createAngularGoFixtureWorkspace(t *testing.T, env *integrationEnv) (config.Workspace, string) {
	t.Helper()

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(fakeHome, ".config"))

	wsDir := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/zenit-demo\n\ngo 1.24\n",
		"main.go": `package main

import (
	"fmt"
	"example.com/zenit-demo/internal/api"
)

func main() {
	fmt.Println(api.Health())
}
`,
		"internal/api/handler.go": `package api

// Health returns service status.
func Health() string {
	return "ok"
}
`,
		"frontend/package.json": `{
  "name": "zenit-demo-ui",
  "version": "1.0.0",
  "scripts": {
    "start": "ng serve",
    "build": "ng build",
    "test": "ng test"
  },
  "dependencies": {
    "@angular/core": "^22.0.0",
    "@angular/common": "^22.0.0",
    "rxjs": "^7.8.0"
  },
  "devDependencies": {
    "@angular/cli": "^22.0.0",
    "@playwright/test": "^1.50.0",
    "typescript": "^5.8.0"
  }
}
`,
		"frontend/angular.json": `{
  "$schema": "./node_modules/@angular/cli/lib/config/schema.json",
  "version": 1,
  "projects": {
    "zenit-demo-ui": {
      "projectType": "application",
      "root": "",
      "sourceRoot": "src"
    }
  }
}
`,
		"frontend/src/app/app.component.ts": `import { Component } from '@angular/core';

@Component({
  selector: 'app-root',
  standalone: true,
  template: '<h1>Demo</h1>',
})
export class AppComponent {}
`,
		"CLAUDE.md":             testClaudeMDSentinel,
		".claude/settings.json": testClaudeSettingsSentinel,
	}

	for rel, content := range files {
		full := filepath.Join(wsDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	ws, err := env.store.AddWorkspace("AngularGoDemo", wsDir, "test", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	return ws, fakeHome
}

func assertClaudeProtectedUntouched(t *testing.T, wsDir string) {
	t.Helper()

	claudeMD, err := os.ReadFile(filepath.Join(wsDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if string(claudeMD) != testClaudeMDSentinel {
		t.Fatalf("CLAUDE.md was modified! got=%q want=%q", string(claudeMD), testClaudeMDSentinel)
	}

	claudeSettings, err := os.ReadFile(filepath.Join(wsDir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	if string(claudeSettings) != testClaudeSettingsSentinel {
		t.Fatalf(".claude/settings.json was modified! got=%q want=%q", string(claudeSettings), testClaudeSettingsSentinel)
	}

	entries, err := os.ReadDir(filepath.Join(wsDir, ".claude"))
	if err != nil {
		t.Fatalf("readdir .claude: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("unexpected files inside .claude/: %v", entries)
	}
}

func invokeWorkspaceHandler(
	handler http.HandlerFunc,
	method string,
	target string,
	wsID string,
	body any,
) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	switch v := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(v))
	default:
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		reader = bytes.NewReader(b)
	}

	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	if wsID != "" {
		req.SetPathValue("id", wsID)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func waitForWorkspaceLaneIdle(t *testing.T, r *runner.Runner, wsID string) {
	t.Helper()
	r.StopWorkspace(wsID, true)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st := r.State(wsID)
		if st.ActiveJob == nil && len(st.Queue) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestEnvArchCatalogHandler(t *testing.T) {
	env := newIntegrationEnv(t, "envarch-token")
	t.Setenv("HOME", t.TempDir())

	rec := invokeWorkspaceHandler(env.srv.handleEnvArchCatalog, http.MethodGet, "/api/envarch/catalog", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var catalog envarch.CatalogResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	if len(catalog.Stacks) == 0 {
		t.Fatalf("expected non-empty stack catalog")
	}
	if len(catalog.MCPServers) == 0 {
		t.Fatalf("expected non-empty MCP server catalog")
	}

	hasAngular := false
	hasGo := false
	for _, st := range catalog.Stacks {
		switch st.ID {
		case "angular":
			hasAngular = true
		case "go":
			hasGo = true
		}
	}
	if !hasAngular || !hasGo {
		t.Fatalf("expected angular and go presets in catalog, got angular=%v go=%v", hasAngular, hasGo)
	}

	foundZenit := false
	for _, srv := range catalog.MCPServers {
		if srv.ID == "zenit-ops" {
			foundZenit = true
			if strings.TrimSpace(srv.Command) == "" {
				t.Fatalf("expected zenit-ops MCP server to have resolved executable command")
			}
		}
	}
	if !foundZenit {
		t.Fatalf("expected zenit-ops MCP server in catalog")
	}
}

func TestEnvArchAnalyzeHandler(t *testing.T) {
	env := newIntegrationEnv(t, "envarch-token")
	ws, _ := createAngularGoFixtureWorkspace(t, env)

	// 1. Empty body must be tolerated and still detect Angular + Go workspace.
	rec := invokeWorkspaceHandler(
		env.srv.handleEnvArchAnalyze,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/analyze",
		ws.ID,
		nil,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze empty body status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var res envarch.AnalyzeResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode analyze result: %v", err)
	}
	if res.Profile.WorkspaceID != ws.ID {
		t.Fatalf("workspaceId = %q, want %q", res.Profile.WorkspaceID, ws.ID)
	}
	if !res.Profile.HasFrontend || !res.Profile.HasBackend {
		t.Fatalf("expected fullstack Angular+Go detection (hasFrontend=%v hasBackend=%v, frameworks=%v, languages=%v)",
			res.Profile.HasFrontend, res.Profile.HasBackend, res.Profile.Frameworks, res.Profile.Languages)
	}
	if len(res.RecommendedMCPs) == 0 {
		t.Fatalf("expected recommended MCPs")
	}
	if len(res.AvailableClients) == 0 {
		t.Fatalf("expected available MCP client targets")
	}
	if len(res.PlannedFiles) == 0 {
		t.Fatalf("expected planned context files")
	}
	if strings.TrimSpace(res.ClaudeProtectedMsg) == "" {
		t.Fatalf("expected non-empty claudeProtectedMsg")
	}

	hasZenit := false
	hasAngularMCP := false
	for _, m := range res.RecommendedMCPs {
		if m.ID == "zenit-ops" {
			hasZenit = true
		}
		if m.ID == "angular-cli" {
			hasAngularMCP = true
		}
	}
	if !hasZenit || !hasAngularMCP {
		t.Fatalf("expected zenit-ops and angular-cli in recommendedMcps, got zenit=%v angular=%v", hasZenit, hasAngularMCP)
	}

	// 2. Explicit stack overrides & project hint.
	rec = invokeWorkspaceHandler(
		env.srv.handleEnvArchAnalyze,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/analyze",
		ws.ID,
		envarch.AnalyzeRequest{
			ProjectHint:    "Angular 22 + Go API + PostgreSQL",
			SelectedStacks: []string{"angular", "go", "postgres"},
			DevServerURL:   "http://127.0.0.1:4200",
		},
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze with hint status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var hinted envarch.AnalyzeResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hinted); err != nil {
		t.Fatalf("decode hinted analyze: %v", err)
	}
	if hinted.Profile.UserDescription != "Angular 22 + Go API + PostgreSQL" {
		t.Fatalf("userDescription = %q, want hint preserved", hinted.Profile.UserDescription)
	}

	// 3. Error cases: unknown workspace -> 404, invalid JSON -> 400.
	rec404 := invokeWorkspaceHandler(env.srv.handleEnvArchAnalyze, http.MethodPost, "/api/workspaces/missing/envarch/analyze", "missing", nil)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unknown workspace status = %d, want 404", rec404.Code)
	}
	rec400 := invokeWorkspaceHandler(env.srv.handleEnvArchAnalyze, http.MethodPost, "/api/workspaces/"+ws.ID+"/envarch/analyze", ws.ID, "{bad-json")
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", rec400.Code)
	}

	// Analyze must remain strictly read-only and never touch CLAUDE.md.
	if _, err := os.Stat(filepath.Join(ws.Path, ".agent", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("analyze should not create .agent/mcp.json")
	}
	assertClaudeProtectedUntouched(t, ws.Path)
}

func TestEnvArchMCPPreviewHandler(t *testing.T) {
	env := newIntegrationEnv(t, "envarch-token")
	ws, fakeHome := createAngularGoFixtureWorkspace(t, env)

	payload := map[string]any{
		"selectedMcpIds": []string{"zenit-ops", "angular-cli", "context7"},
		"targetClients":  []string{"agents", "cursor", "antigravity"},
		"selectedStacks": []string{"angular", "go"},
		"projectHint":    "Angular + Go Fullstack",
		"customMcps": []envarch.MCPServerSpec{
			{
				ID:        "custom-docs",
				Name:      "Custom Docs",
				Transport: "stdio",
				Command:   "node",
				Args:      []string{"./scripts/mcp-docs.js"},
			},
		},
	}

	rec := invokeWorkspaceHandler(
		env.srv.handleEnvArchMCPPreview,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/mcp-preview",
		ws.ID,
		payload,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("mcp-preview status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Files []envarch.PlannedFile   `json:"files"`
		MCPs  []envarch.MCPServerSpec `json:"mcps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode mcp-preview: %v", err)
	}
	if len(resp.Files) != 3 {
		t.Fatalf("expected 3 planned MCP files, got %d", len(resp.Files))
	}
	for _, f := range resp.Files {
		if strings.TrimSpace(f.Preview) == "" {
			t.Fatalf("expected non-empty preview for %s", f.Path)
		}
		if f.Category != "mcp" {
			t.Fatalf("expected category=mcp for %s, got %q", f.Path, f.Category)
		}
	}

	foundCustom := false
	for _, m := range resp.MCPs {
		if m.ID == "custom-docs" {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("expected custom-docs MCP in resolved mcps list")
	}

	// Strictly read-only: NONE of the previewed config files may exist on disk.
	mustNotExist := []string{
		filepath.Join(ws.Path, ".agent", "mcp.json"),
		filepath.Join(ws.Path, ".cursor", "mcp.json"),
		filepath.Join(fakeHome, ".gemini", "antigravity", "mcp_config.json"),
	}
	for _, p := range mustNotExist {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("mcp-preview must be read-only, but %s exists (err=%v)", p, err)
		}
	}

	// Protected system/secret path client target must be rejected with 403 Forbidden.
	rec403 := invokeWorkspaceHandler(
		env.srv.handleEnvArchMCPPreview,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/mcp-preview",
		ws.ID,
		map[string]any{"targetClients": []string{".git/config"}},
	)
	if rec403.Code != http.StatusForbidden {
		t.Fatalf("protected client target status = %d, want 403; body=%s", rec403.Code, rec403.Body.String())
	}

	// Unknown client target -> 400 Bad Request.
	rec400 := invokeWorkspaceHandler(
		env.srv.handleEnvArchMCPPreview,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/mcp-preview",
		ws.ID,
		map[string]any{"targetClients": []string{"nonexistent-client"}},
	)
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("unknown client target status = %d, want 400; body=%s", rec400.Code, rec400.Body.String())
	}

	// Unknown workspace -> 404 Not Found.
	rec404 := invokeWorkspaceHandler(env.srv.handleEnvArchMCPPreview, http.MethodPost, "/api/workspaces/missing/envarch/mcp-preview", "missing", nil)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unknown workspace status = %d, want 404", rec404.Code)
	}

	assertClaudeProtectedUntouched(t, ws.Path)
}

func TestEnvArchApplyHandler(t *testing.T) {
	env := newIntegrationEnv(t, "envarch-token")
	ws, fakeHome := createAngularGoFixtureWorkspace(t, env)

	// 1. Dry-run must NOT write files and must NOT publish a bus.EventTask.
	dryRec := invokeWorkspaceHandler(
		env.srv.handleEnvArchApply,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/apply",
		ws.ID,
		envarch.ApplyRequest{
			SelectedStacks: []string{"angular", "go"},
			SelectedMCPIDs: []string{"zenit-ops", "angular-cli"},
			TargetClients:  []string{"agents", "cursor", "antigravity"},
			BuildCodeGraph: boolPtr(true),
			SeedMemory:     boolPtr(true),
			DryRun:         true,
		},
	)
	if dryRec.Code != http.StatusOK {
		t.Fatalf("dry-run apply status = %d, want 200; body=%s", dryRec.Code, dryRec.Body.String())
	}
	var dryRes envarch.ApplyResult
	if err := json.Unmarshal(dryRec.Body.Bytes(), &dryRes); err != nil {
		t.Fatalf("decode dry-run apply: %v", err)
	}
	if !dryRes.DryRun {
		t.Fatalf("expected dryRun=true in response")
	}
	if _, err := os.Stat(filepath.Join(ws.Path, ".agent", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not write .agent/mcp.json")
	}
	if evs := env.srv.deps.Bus.History(ws.ID, 50); len(evs) != 0 {
		t.Fatalf("dry-run must not publish bus events, got %d", len(evs))
	}

	// 2. Real apply writes workspace + user MCP configs, rules/context, graph, memory, and emits bus.EventTask.
	rec := invokeWorkspaceHandler(
		env.srv.handleEnvArchApply,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/apply",
		ws.ID,
		envarch.ApplyRequest{
			ProjectHint:    "Angular 22 + Go Backend",
			SelectedStacks: []string{"angular", "go"},
			SelectedMCPIDs: []string{"zenit-ops", "angular-cli"},
			TargetClients:  []string{"agents", "cursor", "antigravity"},
			BuildCodeGraph: boolPtr(true),
			SeedMemory:     boolPtr(true),
			DryRun:         false,
		},
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var res envarch.ApplyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode apply result: %v", err)
	}
	if res.DryRun {
		t.Fatalf("expected dryRun=false")
	}
	if res.WorkspaceID != ws.ID {
		t.Fatalf("workspaceId = %q, want %q", res.WorkspaceID, ws.ID)
	}
	if res.CreatedCount == 0 {
		t.Fatalf("expected createdCount > 0")
	}
	if len(res.AppliedMCPs) < 2 {
		t.Fatalf("expected at least 2 applied MCPs, got %d", len(res.AppliedMCPs))
	}
	if res.ReadinessScore <= 0 || res.ReadinessGrade == "" {
		t.Fatalf("expected readiness score/grade populated, got score=%d grade=%q", res.ReadinessScore, res.ReadinessGrade)
	}

	// Verify written MCP config files exist and parse as valid JSON.
	writtenPaths := []string{
		filepath.Join(ws.Path, ".agent", "mcp.json"),
		filepath.Join(ws.Path, ".cursor", "mcp.json"),
		filepath.Join(fakeHome, ".gemini", "antigravity", "mcp_config.json"),
	}
	for _, p := range writtenPaths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("expected written MCP config %s: %v", p, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("written MCP config %s is not valid JSON: %v", p, err)
		}
	}

	// Verify bus.EventTask was published.
	events := env.srv.deps.Bus.History(ws.ID, 50)
	foundTaskEvent := false
	for _, ev := range events {
		if ev.Type == bus.EventTask && ev.AgentName == "env-architect" && ev.WorkspaceID == ws.ID {
			foundTaskEvent = true
			break
		}
	}
	if !foundTaskEvent {
		t.Fatalf("expected bus.EventTask from env-architect on EventBus, got %+v", events)
	}

	// Verify unknown workspace -> 404, invalid JSON -> 400, protected path target -> 403.
	if r404 := invokeWorkspaceHandler(env.srv.handleEnvArchApply, http.MethodPost, "/api/workspaces/missing/envarch/apply", "missing", nil); r404.Code != http.StatusNotFound {
		t.Fatalf("unknown workspace status = %d, want 404", r404.Code)
	}
	if r400 := invokeWorkspaceHandler(env.srv.handleEnvArchApply, http.MethodPost, "/api/workspaces/"+ws.ID+"/envarch/apply", ws.ID, "{invalid"); r400.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", r400.Code)
	}
	if r403 := invokeWorkspaceHandler(env.srv.handleEnvArchApply, http.MethodPost, "/api/workspaces/"+ws.ID+"/envarch/apply", ws.ID, envarch.ApplyRequest{TargetClients: []string{".env"}}); r403.Code != http.StatusForbidden {
		t.Fatalf("protected client target status = %d, want 403; body=%s", r403.Code, r403.Body.String())
	}

	assertClaudeProtectedUntouched(t, ws.Path)
}

func TestEnvArchAISetupHandler(t *testing.T) {
	env := newIntegrationEnv(t, "envarch-token")
	ws, _ := createAngularGoFixtureWorkspace(t, env)
	t.Cleanup(func() {
		waitForWorkspaceLaneIdle(t, env.wsRunner, ws.ID)
	})

	goal := "Richte vollständige Angular-22- und Go-Architekturregeln sowie Smoke-Tests ein."
	rec := invokeWorkspaceHandler(
		env.srv.handleEnvArchAISetup,
		http.MethodPost,
		"/api/workspaces/"+ws.ID+"/envarch/ai-setup",
		ws.ID,
		envarch.AISetupRequest{
			ApplyRequest: envarch.ApplyRequest{
				ProjectHint:    "Angular 22 + Go Backend",
				SelectedStacks: []string{"angular", "go"},
				SelectedMCPIDs: []string{"zenit-ops", "angular-cli"},
				TargetClients:  []string{"agents", "cursor"},
				BuildCodeGraph: boolPtr(true),
				SeedMemory:     boolPtr(true),
			},
			Goal:     goal,
			Provider: "antigravity",
		},
	)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ai-setup status = %d, want 202; body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Apply   envarch.ApplyResult          `json:"apply"`
		Job     runner.Job                   `json:"job"`
		Runtime runner.WorkspaceRuntimeState `json:"runtime"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode ai-setup response: %v", err)
	}

	// Deterministic baseline must have been applied before enqueueing the agent.
	if resp.Apply.WorkspaceID != ws.ID {
		t.Fatalf("apply.workspaceId = %q, want %q", resp.Apply.WorkspaceID, ws.ID)
	}
	if resp.Apply.CreatedCount == 0 {
		t.Fatalf("expected apply.createdCount > 0")
	}
	if _, err := os.Stat(filepath.Join(ws.Path, ".agent", "mcp.json")); err != nil {
		t.Fatalf("expected .agent/mcp.json created by ai-setup baseline: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.Path, ".cursor", "mcp.json")); err != nil {
		t.Fatalf("expected .cursor/mcp.json created by ai-setup baseline: %v", err)
	}

	// Verify job metadata and antigravity default model/effort.
	if resp.Job.ID == "" {
		t.Fatalf("expected enqueued job ID")
	}
	if resp.Job.Provider != "antigravity" {
		t.Fatalf("job.provider = %q, want antigravity", resp.Job.Provider)
	}
	if resp.Job.Model != "gemini-4-neon" {
		t.Fatalf("job.model = %q, want gemini-4-neon", resp.Job.Model)
	}
	if resp.Job.Effort != "high" {
		t.Fatalf("job.effort = %q, want high", resp.Job.Effort)
	}
	if resp.Job.Mode != "round" {
		t.Fatalf("job.mode = %q, want round", resp.Job.Mode)
	}
	if resp.Job.AgentName != "env-architect" {
		t.Fatalf("job.agentName = %q, want env-architect", resp.Job.AgentName)
	}
	if !strings.HasPrefix(resp.Job.TaskSummary, "KI-Umgebungs-Architekt: ") {
		t.Fatalf("job.taskSummary = %q, want prefix 'KI-Umgebungs-Architekt: '", resp.Job.TaskSummary)
	}
	if !strings.Contains(resp.Job.Prompt, goal) {
		t.Fatalf("expected job.prompt to include user goal %q", goal)
	}
	if resp.Runtime.WorkspaceID != ws.ID {
		t.Fatalf("runtime.workspaceId = %q, want %q", resp.Runtime.WorkspaceID, ws.ID)
	}

	waitForWorkspaceLaneIdle(t, env.wsRunner, ws.ID)

	// Verify default provider resolution fallback (req.Provider="" -> ws.DefaultProvider).
	wsCustom, err := env.store.UpdateWorkspace(ws.ID, ws.Name, ws.Group, "codex")
	if err != nil {
		t.Fatalf("UpdateWorkspace: %v", err)
	}
	recFallback := invokeWorkspaceHandler(
		env.srv.handleEnvArchAISetup,
		http.MethodPost,
		"/api/workspaces/"+wsCustom.ID+"/envarch/ai-setup",
		wsCustom.ID,
		envarch.AISetupRequest{
			ApplyRequest: envarch.ApplyRequest{
				TargetClients:  []string{"agents"},
				BuildCodeGraph: boolPtr(false),
				SeedMemory:     boolPtr(false),
			},
			Goal: "Kurzer Check",
		},
	)
	if recFallback.Code != http.StatusAccepted {
		t.Fatalf("ai-setup fallback status = %d, want 202; body=%s", recFallback.Code, recFallback.Body.String())
	}
	var respFallback struct {
		Job runner.Job `json:"job"`
	}
	if err := json.Unmarshal(recFallback.Body.Bytes(), &respFallback); err != nil {
		t.Fatalf("decode fallback response: %v", err)
	}
	if respFallback.Job.Provider != "codex" {
		t.Fatalf("fallback job.provider = %q, want codex", respFallback.Job.Provider)
	}
	if respFallback.Job.Model != "" {
		t.Fatalf("non-antigravity fallback should not force gemini-4-neon, got model=%q", respFallback.Job.Model)
	}

	waitForWorkspaceLaneIdle(t, env.wsRunner, ws.ID)

	// Error cases.
	if r404 := invokeWorkspaceHandler(env.srv.handleEnvArchAISetup, http.MethodPost, "/api/workspaces/missing/envarch/ai-setup", "missing", nil); r404.Code != http.StatusNotFound {
		t.Fatalf("unknown workspace status = %d, want 404", r404.Code)
	}
	if r400 := invokeWorkspaceHandler(env.srv.handleEnvArchAISetup, http.MethodPost, "/api/workspaces/"+ws.ID+"/envarch/ai-setup", ws.ID, "{bad"); r400.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", r400.Code)
	}

	assertClaudeProtectedUntouched(t, ws.Path)
}
