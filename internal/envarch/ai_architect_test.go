package envarch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func boolPtr(v bool) *bool { return &v }

func setupFullstackTestWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	// Frontend: Angular + @zenit-hosting/zenit-ui
	frontendDir := filepath.Join(root, "frontend")
	if err := os.MkdirAll(filepath.Join(frontendDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir frontend: %v", err)
	}
	pkgJSON := `{
  "name": "acme-frontend",
  "scripts": {
    "start": "ng serve --port 4200",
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
}`
	if err := os.WriteFile(filepath.Join(frontendDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	tsFile := `export class DashboardComponent {
  title = 'Acme Dashboard';
  loadData(): string {
    return this.title;
  }
}
`
	if err := os.WriteFile(filepath.Join(frontendDir, "src", "dashboard.component.ts"), []byte(tsFile), 0o644); err != nil {
		t.Fatalf("write ts file: %v", err)
	}

	// Backend: Go + Gin + PostgreSQL
	goMod := `module github.com/acme/platform

go 1.24.0

require (
	github.com/gin-gonic/gin v1.10.0
	github.com/jackc/pgx/v5 v5.7.0
)
`
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	mainGo := `package main

import "fmt"

func main() {
	fmt.Println(Greet("Zenit"))
}

func Greet(name string) string {
	return "Hello " + name
}
`
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}

	// DevOps & GitHub signals
	if err := os.WriteFile(filepath.Join(root, "Dockerfile"), []byte("FROM golang:1.24-alpine\n"), 0o644); err != nil {
		t.Fatalf("write Dockerfile: %v", err)
	}
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	gitConfig := `[remote "origin"]
	url = https://github.com/acme/platform.git
`
	if err := os.WriteFile(filepath.Join(gitDir, "config"), []byte(gitConfig), 0o644); err != nil {
		t.Fatalf("write .git/config: %v", err)
	}

	return root
}

func seedProtectedClaudeFiles(t *testing.T, root string) (string, string, string, string) {
	t.Helper()
	claudeDir := filepath.Join(root, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	claudeSettingsPath := filepath.Join(claudeDir, "settings.json")
	claudeSettingsContent := `{"keep":"me-forever","protected":true}`
	if err := os.WriteFile(claudeSettingsPath, []byte(claudeSettingsContent), 0o644); err != nil {
		t.Fatalf("write .claude/settings.json: %v", err)
	}
	claudeMDPath := filepath.Join(root, "CLAUDE.md")
	claudeMDContent := "# Personal Claude Instructions — DO NOT MODIFY\n"
	if err := os.WriteFile(claudeMDPath, []byte(claudeMDContent), 0o644); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}
	return claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent
}

func assertProtectedClaudeIntact(t *testing.T, settingsPath, wantSettings, claudeMDPath, wantClaudeMD string) {
	t.Helper()
	gotSettings, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	if string(gotSettings) != wantSettings {
		t.Fatalf(".claude/settings.json modified: got %q, want %q", string(gotSettings), wantSettings)
	}
	gotClaudeMD, err := os.ReadFile(claudeMDPath)
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if string(gotClaudeMD) != wantClaudeMD {
		t.Fatalf("CLAUDE.md modified: got %q, want %q", string(gotClaudeMD), wantClaudeMD)
	}
}

func TestCatalog(t *testing.T) {
	wsDir := t.TempDir()
	resp := Catalog(wsDir, "/custom/bin/zenit-ops")

	if len(resp.Stacks) < 10 {
		t.Fatalf("expected at least 10 stack presets, got %d", len(resp.Stacks))
	}
	if len(resp.MCPServers) != 12 {
		t.Fatalf("expected 12 curated MCP servers, got %d", len(resp.MCPServers))
	}

	var foundZenit bool
	for _, spec := range resp.MCPServers {
		if spec.ID == "zenit-ops" {
			foundZenit = true
			if spec.Command != "/custom/bin/zenit-ops" {
				t.Fatalf("zenit-ops command = %q, want /custom/bin/zenit-ops", spec.Command)
			}
			if !slices.Contains(spec.Args, filepath.Clean(wsDir)) {
				t.Fatalf("zenit-ops args %v missing workspace path %q", spec.Args, wsDir)
			}
		}
	}
	if !foundZenit {
		t.Fatal("expected zenit-ops MCP server in Catalog response")
	}
}

func TestAnalyze(t *testing.T) {
	wsDir := setupFullstackTestWorkspace(t)
	userHome := t.TempDir()

	ws := config.Workspace{
		ID:   "ws-analyze-1",
		Name: "Acme Platform",
		Path: wsDir,
	}

	res := Analyze(ws, userHome, AnalyzeRequest{
		BinaryPath: "/opt/zenit-ops",
	})

	if !res.Profile.HasFrontend || !res.Profile.HasBackend {
		t.Fatalf("expected fullstack detection, got HasFrontend=%v HasBackend=%v", res.Profile.HasFrontend, res.Profile.HasBackend)
	}
	if !res.Profile.HasDocker || !res.Profile.HasGitHub {
		t.Fatalf("expected Docker & GitHub detection, got HasDocker=%v HasGitHub=%v", res.Profile.HasDocker, res.Profile.HasGitHub)
	}
	if res.ClaudeProtectedMsg != "Geschützt: .claude/ und CLAUDE.md werden niemals überschrieben oder gelöscht." {
		t.Fatalf("unexpected ClaudeProtectedMsg: %q", res.ClaudeProtectedMsg)
	}
	if len(res.StackPresets) < 10 {
		t.Fatalf("expected StackPresets populated, got %d", len(res.StackPresets))
	}
	if len(res.RecommendedMCPs) != 12 || res.RecommendedMCPs[0].ID != "zenit-ops" {
		t.Fatalf("expected 12 RecommendedMCPs with zenit-ops first, got len=%d", len(res.RecommendedMCPs))
	}

	selectedIDs := make(map[string]bool)
	for _, m := range res.RecommendedMCPs {
		if m.SelectedByDefault {
			selectedIDs[m.ID] = true
		}
	}
	for _, want := range []string{"zenit-ops", "angular-cli", "context7", "playwright", "postgres", "docker", "github"} {
		if !selectedIDs[want] {
			t.Errorf("expected MCP %q to be SelectedByDefault", want)
		}
	}

	if len(res.AvailableClients) != 7 {
		t.Fatalf("expected 7 AvailableClients, got %d", len(res.AvailableClients))
	}
	for _, c := range res.AvailableClients {
		if c.Scope == "user" && !strings.HasPrefix(c.ConfigPath, userHome) {
			t.Fatalf("user-scope client %s leaked outside test userHome: %s", c.ID, c.ConfigPath)
		}
	}

	// Verify planned files include context artifacts AND safe default MCP configs (agents, cursor)
	var hasAgentsMD, hasAgentsMCP, hasCursorMCP bool
	for _, pf := range res.PlannedFiles {
		if pf.Path == ".agents/AGENTS.md" {
			hasAgentsMD = true
		}
		if pf.Category == "mcp" && strings.HasSuffix(filepath.ToSlash(pf.Path), ".agents/mcp.json") {
			hasAgentsMCP = true
		}
		if pf.Category == "mcp" && strings.HasSuffix(filepath.ToSlash(pf.Path), ".cursor/mcp.json") {
			hasCursorMCP = true
		}
		if config.IsProtectedClaudePath(pf.Path) {
			t.Fatalf("Analyze planned a protected Claude path: %s", pf.Path)
		}
	}
	if !hasAgentsMD || !hasAgentsMCP || !hasCursorMCP {
		t.Fatalf("missing expected planned files: agentsMD=%v agentsMCP=%v cursorMCP=%v", hasAgentsMD, hasAgentsMCP, hasCursorMCP)
	}

	if !slices.Contains(res.RecommendedRules, "angular-frontend.md") {
		t.Errorf("expected angular-frontend.md in RecommendedRules, got %v", res.RecommendedRules)
	}
	if !slices.Contains(res.RecommendedRules, "go-engineering.md") {
		t.Errorf("expected go-engineering.md in RecommendedRules, got %v", res.RecommendedRules)
	}
	if len(res.RecommendedAgents) == 0 {
		t.Fatal("expected RecommendedAgents to be populated")
	}
	if len(res.RecommendedLayers) != 3 {
		t.Fatalf("expected 3 RecommendedLayers for fullstack repo, got %d", len(res.RecommendedLayers))
	}

	// Analyze must NEVER write files to disk
	for _, forbidden := range []string{
		filepath.Join(wsDir, ".agents"),
		filepath.Join(wsDir, ".cursor"),
		filepath.Join(wsDir, ".zenit-graph"),
	} {
		if _, err := os.Stat(forbidden); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Analyze must be read-only, but found %s", forbidden)
		}
	}
}

func TestSeedProjectMemory_IdempotentAndSyncsMarkdown(t *testing.T) {
	wsDir := t.TempDir()
	dataDir := t.TempDir()

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}

	// Guard checks
	if got := SeedProjectMemory(nil, ProjectProfile{WorkspaceID: "ws-1"}, nil); got != 0 {
		t.Fatalf("expected 0 when memStore is nil, got %d", got)
	}
	if got := SeedProjectMemory(memStore, ProjectProfile{WorkspaceID: ""}, nil); got != 0 {
		t.Fatalf("expected 0 when WorkspaceID is empty, got %d", got)
	}

	// Frontend + Backend profile -> seeds 3 pinned entries
	profile := ProjectProfile{
		WorkspaceID:   "ws-mem-1",
		WorkspaceName: "Acme Fullstack",
		RootPath:      wsDir,
		ProjectType:   "Angular 22 + Go Backend",
		Summary:       "Fullstack Workspace mit Angular und Go.",
		Languages:     []string{"TypeScript", "Go"},
		Frameworks:    []string{"Angular", "@zenit-hosting/zenit-ui", "Gin"},
		Databases:     []string{"PostgreSQL"},
		DevOps:        []string{"Docker"},
		HasFrontend:   true,
		HasBackend:    true,
		DevServerURL:  "http://127.0.0.1:4200",
		Layers: []LayerProfile{
			{
				LayerID:      "root",
				LayerName:    "Acme",
				PrimaryStack: "Angular 22 + Go",
				BuildCommand: "go build ./...",
				TestCommand:  "go test ./...",
			},
		},
	}
	mcps := []MCPServerSpec{
		{ID: "zenit-ops", Category: "core"},
		{ID: "angular-cli", Category: "frontend"},
		{ID: "postgres", Category: "database", RequiredEnv: []string{"DATABASE_URL"}},
	}

	seeded1 := SeedProjectMemory(memStore, profile, mcps)
	if seeded1 != 3 {
		t.Fatalf("first SeedProjectMemory = %d, want 3", seeded1)
	}

	entries := memStore.List("ws-mem-1", "")
	if len(entries) != 3 {
		t.Fatalf("expected 3 stored memory entries, got %d", len(entries))
	}

	byTitle := make(map[string]memory.Entry, len(entries))
	for _, e := range entries {
		if !e.Pinned {
			t.Errorf("expected seeded entry %q to be pinned", e.Title)
		}
		byTitle[e.Title] = e
	}

	adr, ok := byTitle["Stack- & Architektur-Profil: Angular 22 + Go Backend"]
	if !ok || adr.Type != memory.TypeADR {
		t.Fatalf("missing expected ADR entry, got titles: %v", byTitle)
	}
	for _, needle := range []string{"TypeScript", "Go", "Angular", "PostgreSQL", "Docker", "http://127.0.0.1:4200", "go build ./...", "go test ./..."} {
		if !strings.Contains(adr.Content, needle) {
			t.Errorf("ADR content missing %q:\n%s", needle, adr.Content)
		}
	}

	conv, ok := byTitle["Konfigurierte MCP-Server & Kontext-Regeln"]
	if !ok || conv.Type != memory.TypeConvention {
		t.Fatalf("missing expected convention entry")
	}
	for _, needle := range []string{"zenit-ops (core)", "angular-cli (frontend)", "postgres (database)", ".zenit-graph/GRAPH_REPORT.md"} {
		if !strings.Contains(conv.Content, needle) {
			t.Errorf("convention content missing %q:\n%s", needle, conv.Content)
		}
	}

	infra, ok := byTitle["Frontend Dev-Server & Browser-QA"]
	if !ok || infra.Type != memory.TypeInfra {
		t.Fatalf("missing expected infra entry")
	}
	for _, needle := range []string{"http://127.0.0.1:4200", "zenit_browser_navigate", "zenit_browser_console", "zenit_browser_test"} {
		if !strings.Contains(infra.Content, needle) {
			t.Errorf("infra content missing %q:\n%s", needle, infra.Content)
		}
	}

	// Verify .agents/memory.md was synced
	mdBytes, err := os.ReadFile(filepath.Join(wsDir, ".agents", "memory.md"))
	if err != nil {
		t.Fatalf("expected .agents/memory.md to be synced: %v", err)
	}
	mdContent := string(mdBytes)
	if !strings.Contains(mdContent, "Stack- & Architektur-Profil: Angular 22 + Go Backend") ||
		!strings.Contains(mdContent, "Frontend Dev-Server & Browser-QA") {
		t.Fatalf(".agents/memory.md missing seeded entries:\n%s", mdContent)
	}

	// Re-running must be 100% idempotent
	seeded2 := SeedProjectMemory(memStore, profile, mcps)
	if seeded2 != 0 {
		t.Fatalf("second SeedProjectMemory = %d, want 0 (idempotent)", seeded2)
	}
	if got := len(memStore.List("ws-mem-1", "")); got != 3 {
		t.Fatalf("expected still 3 memory entries after re-seed, got %d", got)
	}

	// Backend-only profile without frontend -> only 2 entries (no infra entry)
	backendOnly := ProjectProfile{
		WorkspaceID: "ws-backend-only",
		RootPath:    t.TempDir(),
		ProjectType: "Go Backend",
		Languages:   []string{"Go"},
		HasBackend:  true,
		HasFrontend: false,
	}
	if got := SeedProjectMemory(memStore, backendOnly, mcps); got != 2 {
		t.Fatalf("backend-only SeedProjectMemory = %d, want 2", got)
	}
}

func TestApply_DryRunWritesNothing(t *testing.T) {
	wsDir := setupFullstackTestWorkspace(t)
	userHome := t.TempDir()
	dataDir := t.TempDir()
	claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent := seedProtectedClaudeFiles(t, wsDir)

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Acme DryRun", wsDir, "Default", "antigravity")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}

	res, err := Apply(context.Background(), ws, userHome, ApplyRequest{
		TargetClients:     []string{"agents", "cursor"},
		ApplyPolicyPreset: true,
		DryRun:            true,
		BinaryPath:        "/opt/zenit-ops",
	}, memStore, cfgStore)
	if err != nil {
		t.Fatalf("Apply(DryRun): %v", err)
	}

	if !res.DryRun {
		t.Fatal("expected DryRun=true")
	}
	if res.CreatedCount == 0 {
		t.Fatal("expected CreatedCount > 0 in dry run preview")
	}
	if len(res.WrittenClients) != 0 {
		t.Fatalf("expected WrittenClients empty in dry run, got %v", res.WrittenClients)
	}
	if res.MemorySeededCount != 0 || res.GraphNodes != 0 {
		t.Fatalf("expected no memory seeding or graph build in dry run, got mem=%d nodes=%d", res.MemorySeededCount, res.GraphNodes)
	}
	if !strings.Contains(res.Message, "Dry-Run") {
		t.Fatalf("expected Dry-Run message, got %q", res.Message)
	}

	// Ensure nothing was created on disk or in stores
	for _, p := range []string{
		filepath.Join(wsDir, ".agents"),
		filepath.Join(wsDir, ".cursor"),
		filepath.Join(wsDir, ".agentsignore"),
		filepath.Join(wsDir, ".zenit-graph"),
	} {
		if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("dry-run must not create %s", p)
		}
	}
	if got := len(memStore.List(ws.ID, "")); got != 0 {
		t.Fatalf("dry-run must not seed memory, got %d entries", got)
	}
	pol, err := cfgStore.GetPolicy(ws.ID)
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}
	if len(pol.CustomRules) != 0 {
		t.Fatalf("dry-run must not apply policy preset, got %d custom rules", len(pol.CustomRules))
	}

	assertProtectedClaudeIntact(t, claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent)
}

func TestApply_RealRun_FullStack_Graph_Memory_Policy_And_Idempotency(t *testing.T) {
	wsDir := setupFullstackTestWorkspace(t)
	userHome := t.TempDir()
	dataDir := t.TempDir()
	claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent := seedProtectedClaudeFiles(t, wsDir)

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Acme Fullstack", wsDir, "Default", "antigravity")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}

	req := ApplyRequest{
		TargetClients:     []string{"agents", "cursor"},
		ApplyPolicyPreset: true,
		BinaryPath:        "/opt/zenit-ops",
	}

	// Run 1: full real provisioning
	res1, err := Apply(context.Background(), ws, userHome, req, memStore, cfgStore)
	if err != nil {
		t.Fatalf("Apply run 1: %v", err)
	}

	if res1.DryRun {
		t.Fatal("expected DryRun=false")
	}
	if res1.WorkspaceID != ws.ID {
		t.Fatalf("WorkspaceID = %q, want %q", res1.WorkspaceID, ws.ID)
	}
	if res1.CreatedCount == 0 {
		t.Fatal("expected CreatedCount > 0 on first run")
	}
	if !slices.Equal(res1.WrittenClients, []string{"agents", "cursor"}) {
		t.Fatalf("WrittenClients = %v, want [agents cursor]", res1.WrittenClients)
	}
	if res1.MemorySeededCount != 3 {
		t.Fatalf("MemorySeededCount = %d, want 3", res1.MemorySeededCount)
	}
	if res1.GraphNodes <= 0 {
		t.Fatalf("expected GraphNodes > 0, got %d", res1.GraphNodes)
	}
	if res1.ReadinessScore < 80 {
		t.Fatalf("expected ReadinessScore >= 80, got %d (grade %s)", res1.ReadinessScore, res1.ReadinessGrade)
	}
	if res1.ReadinessGrade == "" {
		t.Fatal("expected non-empty ReadinessGrade")
	}

	// Rich German summary message assertions
	for _, needle := range []string{"AI-Umgebung", "MCP-Server", "agents, cursor", "Code-Graph", "Memory: 3", "Readiness:"} {
		if !strings.Contains(res1.Message, needle) {
			t.Errorf("Apply Message missing %q: %q", needle, res1.Message)
		}
	}

	// Verify key files exist on disk
	for _, rel := range []string{
		".agents/AGENTS.md",
		".agents/CONTRACTS.md",
		".agents/HANDOFF.md",
		".agents/mcp.json",
		".agents/memory.md",
		".agents/rules/10-zenit-ops-policies.md",
		".agentsignore",
		".cursor/mcp.json",
		".zenit-graph/graph.json",
		".zenit-graph/GRAPH_REPORT.md",
	} {
		full := filepath.Join(wsDir, filepath.FromSlash(rel))
		info, statErr := os.Stat(full)
		if statErr != nil || info.IsDir() {
			t.Fatalf("expected provisioned file %s to exist: %v", rel, statErr)
		}
	}

	// Verify policy preset was saved in cfgStore
	pol, err := cfgStore.GetPolicy(ws.ID)
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}
	var hasZenitUIRule, hasGoRule bool
	for _, r := range pol.CustomRules {
		if r.ID == "preset-zenit-ui" {
			hasZenitUIRule = true
		}
		if r.ID == "preset-go-race" {
			hasGoRule = true
		}
	}
	if !hasZenitUIRule || !hasGoRule {
		t.Fatalf("expected preset-zenit-ui & preset-go-race rules applied, got %+v", pol.CustomRules)
	}

	assertProtectedClaudeIntact(t, claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent)

	// Customize .agents/AGENTS.md to verify non-destructive idempotency on Run 2
	agentsMDPath := filepath.Join(wsDir, ".agents", "AGENTS.md")
	origAgentsMD, err := os.ReadFile(agentsMDPath)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	customNote := "\n<!-- custom-team-note: keep-intact -->\n"
	if err := os.WriteFile(agentsMDPath, append(origAgentsMD, []byte(customNote)...), 0o644); err != nil {
		t.Fatalf("update AGENTS.md: %v", err)
	}

	// Run 2: idempotency check
	res2, err := Apply(context.Background(), ws, userHome, req, memStore, cfgStore)
	if err != nil {
		t.Fatalf("Apply run 2: %v", err)
	}
	if res2.CreatedCount != 0 {
		t.Fatalf("expected CreatedCount=0 on second run, got %d (files: %+v)", res2.CreatedCount, res2.Files)
	}
	if res2.SkippedCount == 0 {
		t.Fatal("expected SkippedCount > 0 on second run")
	}
	if res2.MemorySeededCount != 0 {
		t.Fatalf("expected MemorySeededCount=0 on second run, got %d", res2.MemorySeededCount)
	}
	if got := len(memStore.List(ws.ID, "")); got != 3 {
		t.Fatalf("expected still 3 memory entries after second run, got %d", got)
	}

	afterAgentsMD, err := os.ReadFile(agentsMDPath)
	if err != nil {
		t.Fatalf("read AGENTS.md after run 2: %v", err)
	}
	if !strings.Contains(string(afterAgentsMD), "custom-team-note: keep-intact") {
		t.Fatal("second Apply run overwrote existing .agents/AGENTS.md content")
	}

	assertProtectedClaudeIntact(t, claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent)
}

func TestApply_OptionsAndGuards(t *testing.T) {
	wsDir := setupFullstackTestWorkspace(t)
	userHome := t.TempDir()
	dataDir := t.TempDir()
	claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent := seedProtectedClaudeFiles(t, wsDir)

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}

	ws := config.Workspace{
		ID:   "ws-opts-1",
		Name: "Opts Workspace",
		Path: wsDir,
	}

	// 1. Canceled context fails fast
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Apply(canceledCtx, ws, userHome, ApplyRequest{}, memStore, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// 2. Protected Claude client target is rejected
	if _, err := Apply(context.Background(), ws, userHome, ApplyRequest{
		TargetClients:  []string{"claude"},
		BuildCodeGraph: boolPtr(false),
		SeedMemory:     boolPtr(false),
	}, memStore, nil); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected config.ErrProtectedPath for claude target, got %v", err)
	}

	// 3. Default client (agents only) + BuildCodeGraph=false + SeedMemory=false
	res, err := Apply(context.Background(), ws, userHome, ApplyRequest{
		BuildCodeGraph: boolPtr(false),
		SeedMemory:     boolPtr(false),
	}, memStore, nil)
	if err != nil {
		t.Fatalf("Apply with disabled graph/memory: %v", err)
	}
	if !slices.Equal(res.WrittenClients, []string{"agents"}) {
		t.Fatalf("expected default WrittenClients=[agents], got %v", res.WrittenClients)
	}
	if _, err := os.Stat(filepath.Join(wsDir, ".cursor", "mcp.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("default Apply must not create .cursor/mcp.json")
	}
	if _, err := os.Stat(filepath.Join(wsDir, ".zenit-graph", "graph.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("BuildCodeGraph=false must not create .zenit-graph/graph.json")
	}
	if res.ReadinessGrade == "" || res.ReadinessScore == 0 {
		t.Fatalf("expected AuditWorkspace fallback to populate readiness score/grade, got %d (%q)", res.ReadinessScore, res.ReadinessGrade)
	}
	if res.MemorySeededCount != 0 || len(memStore.List(ws.ID, "")) != 0 {
		t.Fatalf("SeedMemory=false must not create memory entries, got seeded=%d list=%d", res.MemorySeededCount, len(memStore.List(ws.ID, "")))
	}

	assertProtectedClaudeIntact(t, claudeSettingsPath, claudeSettingsContent, claudeMDPath, claudeMDContent)
}

func TestBuildArchitectPrompt(t *testing.T) {
	profile := ProjectProfile{
		WorkspaceID:     "ws-prompt-1",
		WorkspaceName:   "Zenit Billing",
		RootPath:        "/workspace/zenit-billing",
		ProjectType:     "Angular 22 + Go Backend",
		Summary:         "Angular Frontend mit zenit-ui und Go Backend.",
		UserDescription: "Monorepo für Rechnungsstellung und Kundenportal.",
		Languages:       []string{"TypeScript", "Go"},
		Frameworks:      []string{"Angular", "@zenit-hosting/zenit-ui", "Gin"},
		Databases:       []string{"PostgreSQL"},
		DevOps:          []string{"Docker"},
		HasFrontend:     true,
		HasBackend:      true,
		DevServerURL:    "http://127.0.0.1:4200",
		Layers: []LayerProfile{
			{
				LayerID:      "frontend",
				LayerName:    "Portal UI",
				Role:         "frontend",
				PrimaryStack: "Angular 22",
				BuildCommand: "npm run build",
				TestCommand:  "npm test",
			},
			{
				LayerID:      "backend",
				LayerName:    "Billing API",
				Role:         "backend",
				PrimaryStack: "Go",
				BuildCommand: "go build ./...",
				TestCommand:  "go test ./...",
			},
		},
	}

	applied := ApplyResult{
		WorkspaceID: "ws-prompt-1",
		AppliedMCPs: []MCPServerSpec{
			{ID: "zenit-ops", Category: "core"},
			{ID: "angular-cli", Category: "frontend"},
			{ID: "postgres", Category: "database"},
		},
		WrittenClients: []string{"agents", "cursor"},
		GraphNodes:     84,
		GraphEdges:     196,
		ReadinessScore: 90,
		ReadinessGrade: "A",
	}

	customGoal := "Dokumentiere besonders die Stripe-Webhook-Signaturprüfung und Mandanten-Isolation."
	prompt := BuildArchitectPrompt(profile, applied, customGoal)

	requiredSnippets := []string{
		"env-architect",
		"Zenit Billing",
		"Angular 22 + Go Backend",
		"TypeScript, Go",
		"Angular, @zenit-hosting/zenit-ui, Gin",
		"PostgreSQL",
		"http://127.0.0.1:4200",
		"`zenit-ops` (core)",
		"`angular-cli` (frontend)",
		"`postgres` (database)",
		".zenit-graph/GRAPH_REPORT.md",
		"zenit_graph_query",
		".agents/AGENTS.md",
		".agents/CONTRACTS.md",
		".agents/rules/project-domain.md",
		"zenit_memory_save",
		"zenit_browser_navigate",
		".claude/",
		"CLAUDE.md",
		"84 Knoten, 196 Kanten",
		"Readiness: 90/100, Note A",
		"Zusätzliches Ziel des Benutzers",
		customGoal,
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(prompt, snippet) {
			t.Errorf("BuildArchitectPrompt missing %q\nFull prompt:\n%s", snippet, prompt)
		}
	}

	// Empty goal should omit the custom goal section
	promptNoGoal := BuildArchitectPrompt(profile, applied, "   ")
	if strings.Contains(promptNoGoal, "Zusätzliches Ziel des Benutzers") {
		t.Fatalf("expected custom goal section omitted when goal is blank")
	}
}
