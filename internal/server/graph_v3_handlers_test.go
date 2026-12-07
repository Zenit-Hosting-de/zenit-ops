package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type graphV3Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func createGraphV3FixtureRepo(t *testing.T, name string) graphV3Fixture {
	t.Helper()

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (Graph v3 - " + name + ")\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.5.0\",\n  \"fixture\": \"" + name + "\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-graphv3-" + name + "\n\ngo 1.22\n",
		"internal/orders/repo.go": `package orders

type OrderRecord struct {
	ID    string
	Cents int
}

func LoadOrderRecord(id string) OrderRecord {
	return OrderRecord{ID: id, Cents: 2500}
}
`,
		"internal/orders/service.go": `package orders

func CalculateOrderTotal(id string, tax int) int {
	rec := LoadOrderRecord(id)
	return rec.Cents + tax
}
`,
		"internal/orders/service_test.go": `package orders

import "testing"

func TestCalculateOrderTotal(t *testing.T) {
	if got := CalculateOrderTotal("ord-1", 100); got != 2600 {
		t.Fatalf("got %d, want 2600", got)
	}
}
`,
		"internal/api/handlers.go": `package api

import (
	"encoding/json"
	"net/http"

	"example.com/zenit-graphv3-` + name + `/internal/orders"
)

func HandleGetOrder(w http.ResponseWriter, r *http.Request) {
	total := orders.CalculateOrderTotal("ord-1", 190)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"total": total})
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/orders", HandleGetOrder)
}
`,
		"web/format.ts": `export function formatDecimal(value: number): string {
	return value.toFixed(2);
}
`,
		"web/currency.ts": `import { formatDecimal } from './format';

export function formatEUR(cents: number): string {
	return formatDecimal(cents / 100) + ' EUR';
}
`,
		"web/orders-client.ts": `import { formatEUR } from './currency';
import { formatDecimal } from './format';

export async function fetchOrderSummary(): Promise<string> {
	const resp = await fetch('/api/v1/orders');
	const data = await resp.json();
	return formatEUR(data.total) + ' (' + formatDecimal(data.total) + ')';
}
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	writeFixtureFiles(t, repoDir, files)

	return graphV3Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func (f graphV3Fixture) assertClaudeUntouched(t *testing.T) {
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

func addGraphV3Workspace(t *testing.T, env *integrationEnv, name, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            repoDir,
		"group":           "GraphV3",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestGraphV3EndpointsEndToEnd(t *testing.T) {
	env := newIntegrationEnv(t, "graphv3-token")
	fix := createGraphV3FixtureRepo(t, "e2e")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV3Workspace(t, env, "graphv3-core", fix.repoDir)

	// 1. GET /api/workspaces/{id}/graph/communities
	rawComm := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/communities", nil, http.StatusOK)
	commReport := decodeJSON[codegraph.CommunityReport](t, rawComm)
	if commReport.CommunityCount == 0 || len(commReport.Communities) == 0 {
		t.Fatalf("expected detected communities, got %+v", commReport)
	}
	if commReport.Modularity < -0.5 || commReport.Modularity > 1.0 {
		t.Fatalf("modularity out of valid range [-0.5, 1.0]: %v", commReport.Modularity)
	}
	if commReport.Summary == "" {
		t.Fatalf("expected non-empty community summary")
	}

	// Unknown workspace & unknown layer errors
	env.doJSON(t, http.MethodGet, "/api/workspaces/missing-ws/graph/communities", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/communities?layer=nonexistent", nil, http.StatusNotFound)

	// 2. GET /api/workspaces/{id}/graph/arch-guard (smart defaults)
	rawGuard := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/arch-guard", nil, http.StatusOK)
	guardDefault := decodeJSON[codegraph.ArchGuardReport](t, rawGuard)
	if guardDefault.Source != "smart_defaults" {
		t.Fatalf("expected source=smart_defaults initially, got %q", guardDefault.Source)
	}
	if len(guardDefault.Rules) == 0 || guardDefault.TotalRules == 0 {
		t.Fatalf("expected smart default arch rules, got %+v", guardDefault)
	}
	if guardDefault.ComplianceScore < 0 || guardDefault.ComplianceScore > 100 {
		t.Fatalf("complianceScore out of range: %d", guardDefault.ComplianceScore)
	}

	// 3. PUT /api/workspaces/{id}/graph/arch-guard/rules
	// Invalid rule must return 400 Bad Request
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/graph/arch-guard/rules", map[string]any{
		"rules": []codegraph.ArchRule{
			{
				ID:       "bad-rule",
				Name:     "Invalid kind",
				Kind:     "not_a_valid_kind",
				Severity: "critical",
				Enabled:  true,
			},
		},
	}, http.StatusBadRequest)

	// Save custom forbid_edge rule (internal/api/** -> internal/orders/**) and verify detection
	rawSavedGuard := env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/graph/arch-guard/rules", map[string]any{
		"rules": []codegraph.ArchRule{
			{
				ID:          "forbid-api-to-orders",
				Name:        "No direct API to Orders dependency",
				Description: "API handlers must go through a facade",
				Kind:        "forbid_edge",
				Severity:    "critical",
				FromPattern: "internal/api/**",
				ToPattern:   "internal/orders/**",
				Enabled:     true,
			},
		},
	}, http.StatusOK)
	savedGuard := decodeJSON[codegraph.ArchGuardReport](t, rawSavedGuard)
	if savedGuard.Source != "project_file" {
		t.Fatalf("expected source=project_file after saving rules, got %q", savedGuard.Source)
	}
	if savedGuard.Passed {
		t.Fatalf("expected arch guard to fail due to forbidden internal/api -> internal/orders edge, got %+v", savedGuard)
	}
	if savedGuard.CriticalCount == 0 || len(savedGuard.Violations) == 0 {
		t.Fatalf("expected critical violation for forbid-api-to-orders, got %+v", savedGuard)
	}
	foundForbidViolation := false
	for _, v := range savedGuard.Violations {
		if v.RuleID == "forbid-api-to-orders" && strings.Contains(v.From, "internal/api") {
			foundForbidViolation = true
			break
		}
	}
	if !foundForbidViolation {
		t.Fatalf("expected violation for rule forbid-api-to-orders, got %+v", savedGuard.Violations)
	}

	// Verify .agent/arch-rules.json was persisted on disk and subsequent GET reads project_file
	rulesFilePath := filepath.Join(fix.repoDir, ".agent", "arch-rules.json")
	if _, err := os.Stat(rulesFilePath); err != nil {
		t.Fatalf("expected %s to exist on disk: %v", rulesFilePath, err)
	}
	rawGuardReload := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/arch-guard", nil, http.StatusOK)
	guardReload := decodeJSON[codegraph.ArchGuardReport](t, rawGuardReload)
	if guardReload.Source != "project_file" || len(guardReload.Violations) == 0 {
		t.Fatalf("expected reloaded GET /arch-guard to use project_file with violations, got %+v", guardReload)
	}

	// 4. GET /api/workspaces/{id}/graph/history only reads; POST records a checkpoint.
	histFilePath := filepath.Join(fix.repoDir, ".zenit-graph", "history.jsonl")
	if empty := decodeJSON[codegraph.GraphHistoryReport](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/history", nil, http.StatusOK)); len(empty.Points) != 0 {
		t.Fatalf("GET history must not record a checkpoint, got %+v", empty)
	}
	rawHist := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/history?limit=15", nil, http.StatusOK)
	hist := decodeJSON[codegraph.GraphHistoryReport](t, rawHist)
	if len(hist.Points) < 1 {
		t.Fatalf("expected at least 1 history checkpoint, got %+v", hist)
	}
	if hist.Latest == nil {
		t.Fatalf("expected latest history point to be non-nil, got %+v", hist)
	}
	if hist.Latest.NodeCount == 0 || hist.Latest.FileCount == 0 {
		t.Fatalf("expected populated latest checkpoint counts, got %+v", hist.Latest)
	}
	if _, err := os.Stat(histFilePath); err != nil {
		t.Fatalf("expected %s to exist on disk: %v", histFilePath, err)
	}

	// 5. POST /api/workspaces/{id}/graph/subgraph
	// Empty seeds must return 400 Bad Request
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/subgraph", map[string]any{
		"seeds": []string{},
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/subgraph", map[string]any{
		"seeds": []string{"   "},
	}, http.StatusBadRequest)

	rawSub := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/subgraph", map[string]any{
		"seeds":     []string{"internal/api/handlers.go"},
		"direction": "both",
		"maxHops":   2,
		"maxNodes":  25,
	}, http.StatusOK)
	sub := decodeJSON[codegraph.SubgraphResult](t, rawSub)
	if len(sub.Seeds) == 0 {
		t.Fatalf("expected resolved seed node, got %+v", sub)
	}
	if len(sub.Nodes) < 2 {
		t.Fatalf("expected >= 2 subgraph nodes around handlers.go, got %+v", sub.Nodes)
	}
	if len(sub.Edges) == 0 {
		t.Fatalf("expected >= 1 subgraph edge, got none")
	}
	if !strings.HasPrefix(sub.Mermaid, "flowchart LR") {
		t.Fatalf("expected valid Mermaid flowchart diagram, got:\n%s", sub.Mermaid)
	}
	if sub.Summary == "" {
		t.Fatalf("expected non-empty subgraph summary")
	}

	// 6. POST /api/workspaces/{id}/graph/export (mermaid, dot, markdown)
	rawMermaid := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/export", map[string]any{
		"format":    "mermaid",
		"clusterBy": "subsystem",
		"maxNodes":  40,
	}, http.StatusOK)
	mermaidExp := decodeJSON[codegraph.ExportResult](t, rawMermaid)
	if mermaidExp.Format != "mermaid" || mermaidExp.NodeCount == 0 {
		t.Fatalf("unexpected mermaid export result: %+v", mermaidExp)
	}
	if !strings.HasPrefix(mermaidExp.Content, "flowchart LR") {
		t.Fatalf("expected Mermaid flowchart content, got:\n%s", mermaidExp.Content)
	}

	rawDOT := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/export", map[string]any{
		"format":    "dot",
		"clusterBy": "community",
		"maxNodes":  40,
	}, http.StatusOK)
	dotExp := decodeJSON[codegraph.ExportResult](t, rawDOT)
	if dotExp.Format != "dot" || dotExp.NodeCount == 0 {
		t.Fatalf("unexpected dot export result: %+v", dotExp)
	}
	if !strings.HasPrefix(dotExp.Content, "digraph ZenitCodeGraph") {
		t.Fatalf("expected Graphviz DOT content, got:\n%s", dotExp.Content)
	}

	rawMD := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/export", map[string]any{
		"format":   "markdown",
		"maxNodes": 40,
	}, http.StatusOK)
	mdExp := decodeJSON[codegraph.ExportResult](t, rawMD)
	if mdExp.Format != "markdown" || mdExp.NodeCount == 0 {
		t.Fatalf("unexpected markdown export result: %+v", mdExp)
	}
	if !strings.Contains(mdExp.Content, "# Architecture Digest") {
		t.Fatalf("expected Markdown Architecture Digest content, got:\n%s", mdExp.Content)
	}
	for _, content := range []string{mermaidExp.Content, dotExp.Content, mdExp.Content, sub.Mermaid} {
		if strings.Contains(content, ".env") || strings.Contains(content, ".git/") {
			t.Fatalf("graph export leaked protected secret/system file:\n%s", content)
		}
	}
}

// injectProtectedLayerForTest verifies that PUT /api/workspaces/{id}/layers rejects the protected layer
// with 403 Forbidden, then injects the layer directly into config.json and reloads the store so
// downstream handlers can also be verified for defense-in-depth 403 rejection.
func injectProtectedLayerForTest(t *testing.T, env *integrationEnv, wsID string, protectedLayer config.LayerConfig) {
	t.Helper()

	env.doJSON(t, http.MethodPut, "/api/workspaces/"+wsID+"/layers", map[string]any{
		"layers": []config.LayerConfig{protectedLayer},
	}, http.StatusForbidden)

	cfgPath := filepath.Join(env.dataDir, "config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	var cfg config.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse config.json: %v", err)
	}
	found := false
	for i := range cfg.Workspaces {
		if cfg.Workspaces[i].ID == wsID {
			cfg.Workspaces[i].Layers = append(cfg.Workspaces[i].Layers, protectedLayer)
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("workspace %q not found in config.json", wsID)
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal config.json: %v", err)
	}
	if err := os.WriteFile(cfgPath, out, 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
	reloaded, err := config.NewStore(env.dataDir)
	if err != nil {
		t.Fatalf("reload config.Store: %v", err)
	}
	env.store = reloaded
	env.srv.deps.Store = reloaded
}

func TestGraphV3ProtectedPathRejected(t *testing.T) {
	env := newIntegrationEnv(t, "graphv3-guard")
	fix := createGraphV3FixtureRepo(t, "protected")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV3Workspace(t, env, "graphv3-protected", fix.repoDir)

	// Verify .agent/ layer works cleanly (vendor-neutral standard is NOT blocked).
	agentDir := filepath.Join(fix.repoDir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "README.md"), []byte("# Agent\n"), 0o644); err != nil {
		t.Fatalf("write .agent/README.md: %v", err)
	}
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/layers", map[string]any{
		"layers": []config.LayerConfig{
			{ID: "agentdir", Name: "Agent Dir", Role: "other", Path: agentDir},
		},
	}, http.StatusOK)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/communities?layer=agentdir", nil, http.StatusOK)

	// Attach a protected .git/hooks layer to ensure both PUT /layers and every v3 endpoint return 403 Forbidden.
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

	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/communities?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/arch-guard?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/graph/arch-guard/rules", map[string]any{
		"layer": "secret",
		"rules": []codegraph.ArchRule{
			{ID: "r1", Name: "R1", Kind: "max_cycles", Severity: "critical", Threshold: 0, Enabled: true},
		},
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/history?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/subgraph", map[string]any{
		"layer": "secret",
		"seeds": []string{"pre-commit"},
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/export", map[string]any{
		"layer":  "secret",
		"format": "mermaid",
	}, http.StatusForbidden)
}
