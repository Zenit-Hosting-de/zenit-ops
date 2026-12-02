package server

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

type graphV2Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func createGraphV2GitFixtureRepo(t *testing.T, name string) graphV2Fixture {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (Graph v2 - " + name + ")\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.4.0\",\n  \"fixture\": \"" + name + "\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-graphv2-" + name + "\n\ngo 1.22\n",
		"internal/orders/service.go": `package orders

type Order struct {
	ID    string
	Total int
}

func CalculateOrderTotal(base int, tax int) int {
	return base + tax
}
`,
		"internal/orders/service_test.go": `package orders

import "testing"

func TestCalculateOrderTotal(t *testing.T) {
	if got := CalculateOrderTotal(10, 2); got != 12 {
		t.Fatalf("got %d, want 12", got)
	}
}
`,
		"internal/api/handlers.go": `package api

import (
	"encoding/json"
	"net/http"

	"example.com/zenit-graphv2-` + name + `/internal/orders"
)

func HandleGetOrders(w http.ResponseWriter, r *http.Request) {
	total := orders.CalculateOrderTotal(100, 19)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"total": total})
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/orders", HandleGetOrders)
}
`,
		"web/orders-client.ts": `import { formatCurrency } from './currency';

export async function fetchOrders(): Promise<string> {
	const resp = await fetch('/api/v1/orders');
	const data = await resp.json();
	return formatCurrency(data.total);
}
`,
		"web/currency.ts": `import { fetchOrders } from './orders-client';

export function formatCurrency(cents: number): string {
	return (cents / 100).toFixed(2) + ' EUR';
}

export function prefetchOrders(): Promise<string> {
	return fetchOrders();
}
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	writeFixtureFiles(t, repoDir, files)

	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "config", "user.email", "graphv2@zenit.local")
	runGitCmd(t, repoDir, "config", "user.name", "Zenit Graph V2 Test")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "feat: initial graph v2 fixture")

	// Add a second commit touching service.go + handlers.go together so git intel has churn & co-change history.
	updatedService := files["internal/orders/service.go"] + "\n// v2 churn marker\n"
	updatedHandler := files["internal/api/handlers.go"] + "\n// v2 co-change marker\n"
	writeFixtureFiles(t, repoDir, map[string]string{
		"internal/orders/service.go": updatedService,
		"internal/api/handlers.go":   updatedHandler,
	})
	runGitCmd(t, repoDir, "add", "internal/orders/service.go", "internal/api/handlers.go")
	runGitCmd(t, repoDir, "commit", "-m", "refactor: update orders service and handler")

	return graphV2Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func writeFixtureFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

func (f graphV2Fixture) assertClaudeUntouched(t *testing.T) {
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

func addGraphV2Workspace(t *testing.T, env *integrationEnv, name, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            repoDir,
		"group":           "GraphV2",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestGraphV2AnalyticsImpactAndPackerHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "graphv2-token")
	fix := createGraphV2GitFixtureRepo(t, "analytics")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV2Workspace(t, env, "graphv2-core", fix.repoDir)
	t.Cleanup(func() {
		waitForWorkspaceLaneIdle(t, env.wsRunner, ws.ID)
	})

	// 1. GET /api/workspaces/{id}/graph/analytics
	rawAnalytics := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/analytics", nil, http.StatusOK)
	analytics := decodeJSON[codegraph.GraphAnalytics](t, rawAnalytics)
	if analytics.HealthScore < 0 || analytics.HealthScore > 100 {
		t.Fatalf("healthScore out of range: %d", analytics.HealthScore)
	}
	if analytics.HealthGrade == "" {
		t.Fatalf("expected non-empty healthGrade")
	}
	if len(analytics.Subsystems) == 0 {
		t.Fatalf("expected non-empty subsystems in analytics")
	}
	if len(analytics.TopPageRank) == 0 {
		t.Fatalf("expected non-empty topPageRank in analytics")
	}
	if analytics.CycleCount == 0 || len(analytics.Cycles) == 0 {
		t.Fatalf("expected circular TS dependency (orders-client.ts <-> currency.ts) to be detected, got cycles=%+v", analytics.Cycles)
	}

	// Unknown workspace & unknown layer errors
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/analytics", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/analytics?layer=nonexistent", nil, http.StatusNotFound)

	// 2. POST /api/workspaces/{id}/graph/impact (explicit target)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/impact", map[string]any{
		"targets":    []string{},
		"useGitDiff": false,
	}, http.StatusBadRequest)

	rawImpact := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/impact", map[string]any{
		"targets": []string{"internal/orders/service.go"},
		"maxHops": 3,
	}, http.StatusOK)
	impact := decodeJSON[codegraph.ImpactReport](t, rawImpact)
	if len(impact.ResolvedSeeds) == 0 {
		t.Fatalf("expected resolvedSeeds for internal/orders/service.go, got %+v", impact)
	}
	if impact.RiskLevel == "" || impact.Summary == "" {
		t.Fatalf("expected populated riskLevel and summary, got %+v", impact)
	}
	if len(impact.AffectedNodes) == 0 {
		t.Fatalf("expected downstream affectedNodes from service.go, got %+v", impact)
	}
	if len(impact.RecommendedCmds) == 0 {
		t.Fatalf("expected recommendedCommands for Go impact, got %+v", impact)
	}

	// 3. POST /api/workspaces/{id}/graph/impact (useGitDiff: true)
	modifiedPath := filepath.Join(fix.repoDir, "internal", "orders", "service.go")
	origServiceBytes, err := os.ReadFile(modifiedPath)
	if err != nil {
		t.Fatalf("read service.go: %v", err)
	}
	if err := os.WriteFile(modifiedPath, append(origServiceBytes, []byte("\n// uncommitted diff change\n")...), 0o644); err != nil {
		t.Fatalf("modify service.go: %v", err)
	}

	rawDiffImpact := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/impact", map[string]any{
		"useGitDiff": true,
		"maxHops":    3,
	}, http.StatusOK)
	diffImpact := decodeJSON[codegraph.ImpactReport](t, rawDiffImpact)
	if len(diffImpact.Targets) == 0 || len(diffImpact.ResolvedSeeds) == 0 {
		t.Fatalf("expected git diff impact to detect modified service.go, got %+v", diffImpact)
	}
	foundServiceTarget := false
	for _, tgt := range diffImpact.Targets {
		if tgt == "internal/orders/service.go" {
			foundServiceTarget = true
			break
		}
	}
	if !foundServiceTarget {
		t.Fatalf("expected internal/orders/service.go in diff targets, got %v", diffImpact.Targets)
	}

	// 4. POST /api/workspaces/{id}/graph/context-pack
	rawPack := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/context-pack", map[string]any{
		"task":            "Refactor CalculateOrderTotal and GET /api/v1/orders handler",
		"focusFiles":      []string{"internal/orders/service.go"},
		"maxTokens":       2500,
		"maxFiles":        6,
		"includeSnippets": true,
		"includeTests":    true,
	}, http.StatusOK)
	pack := decodeJSON[codegraph.ContextPackResult](t, rawPack)
	if pack.TokenBudget != 2500 {
		t.Fatalf("expected tokenBudget=2500, got %d", pack.TokenBudget)
	}
	if pack.EstimatedTokens <= 0 || pack.EstimatedTokens > pack.TokenBudget {
		t.Fatalf("expected 0 < estimatedTokens <= %d, got %d", pack.TokenBudget, pack.EstimatedTokens)
	}
	if len(pack.Files) == 0 {
		t.Fatalf("expected packed files, got none")
	}
	if pack.PromptMarkdown == "" {
		t.Fatalf("expected non-empty promptMarkdown")
	}
	if strings.Contains(pack.PromptMarkdown, ".env") || strings.Contains(pack.PromptMarkdown, ".git/") {
		t.Fatalf("context pack must never leak protected secret/system files:\n%s", pack.PromptMarkdown)
	}

	// 5. GET /api/workspaces/{id}/graph/symbol?q=...
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/symbol", nil, http.StatusBadRequest)

	rawSym := env.doJSON(
		t,
		http.MethodGet,
		"/api/workspaces/"+ws.ID+"/graph/symbol?q="+url.QueryEscape("CalculateOrderTotal"),
		nil,
		http.StatusOK,
	)
	symRes := decodeJSON[codegraph.SymbolLookupResult](t, rawSym)
	if !symRes.Found {
		t.Fatalf("expected symbol CalculateOrderTotal to be found, got %+v", symRes)
	}
	if len(symRes.Matches) == 0 || len(symRes.OwnerNodes) == 0 {
		t.Fatalf("expected non-empty matches and ownerNodes, got %+v", symRes)
	}

	// 6. POST /api/workspaces/{id}/graph/ai-refactor
	rawRefactor := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/ai-refactor", map[string]any{
		"focus":    "Zyklen in web/ auflösen und Order-Service sauber entkoppeln",
		"provider": "antigravity",
	}, http.StatusAccepted)
	refactorResp := decodeJSON[struct {
		Job     runner.Job                   `json:"job"`
		Runtime runner.WorkspaceRuntimeState `json:"runtime"`
	}](t, rawRefactor)
	if refactorResp.Job.ID == "" {
		t.Fatalf("expected non-empty enqueued job ID")
	}
	if refactorResp.Job.AgentName != "graph-architect" {
		t.Fatalf("expected job.agentName=graph-architect, got %q", refactorResp.Job.AgentName)
	}
	if refactorResp.Runtime.WorkspaceID != ws.ID {
		t.Fatalf("expected runtime.workspaceId=%q, got %q", ws.ID, refactorResp.Runtime.WorkspaceID)
	}
	for _, needle := range []string{
		"Tarjan SCC",
		"orders-client.ts",
		"zenit_graph_analytics",
		"zenit_graph_diff_impact",
		".git/",
		".env",
		".agent/",
		"Zyklen in web/ auflösen",
	} {
		if !strings.Contains(refactorResp.Job.Prompt, needle) {
			t.Fatalf("ai-refactor prompt missing expected snippet %q:\n%s", needle, refactorResp.Job.Prompt)
		}
	}

	waitForWorkspaceLaneIdle(t, env.wsRunner, ws.ID)
}

func TestGraphV2WatcherAndFederatedHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "graphv2-token")

	// Create a multi-layer workspace with separate backend (Go) and frontend (TS) layer repos.
	rootDir := t.TempDir()
	backendDir := filepath.Join(rootDir, "backend")
	frontendDir := filepath.Join(rootDir, "frontend")

	backendClaudeMD := "# Protected Backend CLAUDE.md\n"
	backendClaudeSettings := `{"protected":"backend"}` + "\n"
	frontendClaudeMD := "# Protected Frontend CLAUDE.md\n"
	frontendClaudeSettings := `{"protected":"frontend"}` + "\n"

	writeFixtureFiles(t, backendDir, map[string]string{
		"go.mod": "module example.com/zenit-fed-backend\n\ngo 1.22\n",
		"main.go": `package main

import (
	"encoding/json"
	"net/http"
)

func handleInvoices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"invoices": []string{}})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/invoices", handleInvoices)
	_ = http.ListenAndServe(":8080", mux)
}
`,
		"CLAUDE.md":             backendClaudeMD,
		".claude/settings.json": backendClaudeSettings,
	})

	writeFixtureFiles(t, frontendDir, map[string]string{
		"package.json": `{"name":"@zenit/fed-frontend","version":"1.0.0"}`,
		"src/invoices.service.ts": `export async function loadInvoices(): Promise<unknown> {
	const res = await fetch('/api/v1/invoices');
	return res.json();
}
`,
		"CLAUDE.md":             frontendClaudeMD,
		".claude/settings.json": frontendClaudeSettings,
	})

	defer func() {
		if raw, err := os.ReadFile(filepath.Join(backendDir, "CLAUDE.md")); err != nil || string(raw) != backendClaudeMD {
			t.Fatalf("backend CLAUDE.md was altered or unreadable: err=%v", err)
		}
		if raw, err := os.ReadFile(filepath.Join(backendDir, ".claude", "settings.json")); err != nil || string(raw) != backendClaudeSettings {
			t.Fatalf("backend .claude/settings.json was altered or unreadable: err=%v", err)
		}
		if raw, err := os.ReadFile(filepath.Join(frontendDir, "CLAUDE.md")); err != nil || string(raw) != frontendClaudeMD {
			t.Fatalf("frontend CLAUDE.md was altered or unreadable: err=%v", err)
		}
		if raw, err := os.ReadFile(filepath.Join(frontendDir, ".claude", "settings.json")); err != nil || string(raw) != frontendClaudeSettings {
			t.Fatalf("frontend .claude/settings.json was altered or unreadable: err=%v", err)
		}
	}()

	ws := addGraphV2Workspace(t, env, "graphv2-federated", backendDir)

	// Attach backend + frontend layers to workspace via REST API.
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/layers", map[string]any{
		"layers": []config.LayerConfig{
			{ID: "backend", Name: "Go API", Role: "backend", Path: backendDir},
			{ID: "frontend", Name: "Web Client", Role: "frontend", Path: frontendDir},
		},
	}, http.StatusOK)

	// 1. GET /api/graph/watcher/status
	rawStatus := env.doJSON(t, http.MethodGet, "/api/graph/watcher/status", nil, http.StatusOK)
	status := decodeJSON[codegraph.WatcherStatus](t, rawStatus)
	if !status.Enabled {
		t.Fatalf("expected watcher enabled by default, got %+v", status)
	}

	// 2. POST /api/graph/watcher/toggle (disable then re-enable)
	rawDisabled := env.doJSON(t, http.MethodPost, "/api/graph/watcher/toggle", map[string]any{
		"enabled": false,
	}, http.StatusOK)
	disabledStatus := decodeJSON[codegraph.WatcherStatus](t, rawDisabled)
	if disabledStatus.Enabled {
		t.Fatalf("expected watcher enabled=false after toggle, got %+v", disabledStatus)
	}

	rawEnabled := env.doJSON(t, http.MethodPost, "/api/graph/watcher/toggle", map[string]any{
		"enabled": true,
	}, http.StatusOK)
	enabledStatus := decodeJSON[codegraph.WatcherStatus](t, rawEnabled)
	if !enabledStatus.Enabled {
		t.Fatalf("expected watcher enabled=true after re-toggle, got %+v", enabledStatus)
	}

	// 3. POST /api/workspaces/{id}/graph/watcher/sync
	rawSync := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/watcher/sync", nil, http.StatusOK)
	syncResp := decodeJSON[struct {
		Status codegraph.WatcherStatus    `json:"status"`
		Graph  codegraph.CodeGraphSummary `json:"graph"`
	}](t, rawSync)
	if syncResp.Graph.NodeCount == 0 {
		t.Fatalf("expected synced graph to have nodes, got %+v", syncResp.Graph)
	}
	if syncResp.Status.LastRebuildAt == nil {
		t.Fatalf("expected watcher status lastRebuildAt to be populated after sync, got %+v", syncResp.Status)
	}

	// 4. GET /api/workspaces/{id}/graph/federated
	rawFed := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/federated", nil, http.StatusOK)
	fed := decodeJSON[codegraph.FederatedGraphSummary](t, rawFed)
	if fed.WorkspaceID != ws.ID {
		t.Fatalf("expected workspaceId=%q, got %q", ws.ID, fed.WorkspaceID)
	}
	if fed.LayerCount != 2 || len(fed.Layers) != 2 {
		t.Fatalf("expected 2 layers in federated graph, got layerCount=%d len=%d", fed.LayerCount, len(fed.Layers))
	}
	if fed.TotalNodes == 0 || fed.Unified == nil || fed.Unified.NodeCount == 0 {
		t.Fatalf("expected populated unified federated graph, got %+v", fed)
	}
	if len(fed.CrossLayerLinks) == 0 {
		t.Fatalf("expected cross-layer API link frontend -> backend (/api/v1/invoices), got none")
	}
	foundInvoiceLink := false
	for _, link := range fed.CrossLayerLinks {
		if link.FromLayer == "frontend" && link.ToLayer == "backend" && strings.Contains(link.Route, "/api/v1/invoices") {
			foundInvoiceLink = true
			break
		}
	}
	if !foundInvoiceLink {
		t.Fatalf("expected cross-layer link for /api/v1/invoices from frontend to backend, got %+v", fed.CrossLayerLinks)
	}

	// Verify layer-scoped lookup works via ?layer=frontend as well
	rawFrontSym := env.doJSON(
		t,
		http.MethodGet,
		"/api/workspaces/"+ws.ID+"/graph/symbol?layer=frontend&q=loadInvoices",
		nil,
		http.StatusOK,
	)
	frontSym := decodeJSON[codegraph.SymbolLookupResult](t, rawFrontSym)
	if !frontSym.Found {
		t.Fatalf("expected loadInvoices symbol in frontend layer, got %+v", frontSym)
	}
}

func TestGraphV2ProtectedPathRejected(t *testing.T) {
	env := newIntegrationEnv(t, "graphv2-guard")
	fix := createGraphV2GitFixtureRepo(t, "protected")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV2Workspace(t, env, "graphv2-protected", fix.repoDir)

	// Verify .agent/ layer works cleanly (vendor-neutral standard is NOT blocked).
	agentDir := filepath.Join(fix.repoDir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "notes.md"), []byte("# Agent Notes\n"), 0o644); err != nil {
		t.Fatalf("write .agent/notes.md: %v", err)
	}
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/layers", map[string]any{
		"layers": []config.LayerConfig{
			{ID: "agentdir", Name: "Agent Dir", Role: "other", Path: agentDir},
		},
	}, http.StatusOK)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/analytics?layer=agentdir", nil, http.StatusOK)

	// Protected .git/hooks layer path must be rejected with 403 Forbidden (both on PUT /layers and on all v2 endpoints).
	protectedDir := filepath.Join(fix.repoDir, ".git", "hooks")
	if err := os.MkdirAll(protectedDir, 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	injectProtectedLayerForTest(t, env, ws.ID, config.LayerConfig{
		ID:   "secret",
		Name: "Protected Git Hooks",
		Role: "other",
		Path: protectedDir,
	})

	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/analytics?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/impact", map[string]any{
		"layer": "secret",
		"files": []string{"pre-commit"},
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/context-pack", map[string]any{
		"layer": "secret",
		"task":  "Inspect hooks",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/symbol?layer=secret&q=main", nil, http.StatusForbidden)
}

