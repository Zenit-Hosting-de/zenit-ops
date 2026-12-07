package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type graphV4Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func createGraphV4FixtureRepo(t *testing.T, name string) graphV4Fixture {
	t.Helper()

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (Graph v4 - " + name + ")\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.6.0\",\n  \"fixture\": \"" + name + "\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-graphv4-" + name + "\n\ngo 1.22\n",
		"internal/billing/types.go": `package billing

type Invoice struct {
	ID         string ` + "`json:\"id\"`" + `
	AmountCent int    ` + "`json:\"amountCent\"`" + `
	TaxCent    int    ` + "`json:\"taxCent\"`" + `
}
`,
		"internal/billing/repo.go": `package billing

func LoadInvoice(id string) Invoice {
	return Invoice{ID: id, AmountCent: 4900, TaxCent: 931}
}
`,
		"internal/billing/service.go": `package billing

func ComputeInvoiceTotal(id string) int {
	inv := LoadInvoice(id)
	return inv.AmountCent + inv.TaxCent
}
`,
		"internal/billing/service_test.go": `package billing

import "testing"

func TestComputeInvoiceTotal(t *testing.T) {
	if got := ComputeInvoiceTotal("inv-1"); got != 5831 {
		t.Fatalf("got %d, want 5831", got)
	}
}
`,
		"internal/api/routes.go": `package api

import (
	"encoding/json"
	"net/http"

	"example.com/zenit-graphv4-` + name + `/internal/billing"
)

func HandleListInvoices(w http.ResponseWriter, r *http.Request) {
	total := billing.ComputeInvoiceTotal("inv-1")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"total": total})
}

func HandleDeleteLegacyInvoice(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/invoices", HandleListInvoices)
	mux.HandleFunc("DELETE /api/v1/invoices/legacy", HandleDeleteLegacyInvoice)
}
`,
		"frontend/src/app/invoices.service.ts": `export class InvoicesService {
	constructor(private readonly http: any) {}

	loadInvoices() {
		return this.http.get('/api/v1/invoices');
	}

	triggerBrokenEndpoint(payload: unknown) {
		return this.http.post('/api/does-not-exist', payload);
	}
}
`,
		"frontend/src/app/invoices.component.ts": `import { InvoicesService } from './invoices.service';

export class InvoicesComponent {
	constructor(private readonly invoices: InvoicesService) {}

	ngOnInit() {
		return this.invoices.loadInvoices();
	}
}
`,
		"CLAUDE.md":             claudeMDContent,
		".claude/settings.json": claudeSettingsContent,
	}

	writeFixtureFiles(t, repoDir, files)

	return graphV4Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func (f graphV4Fixture) assertClaudeUntouched(t *testing.T) {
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

func addGraphV4Workspace(t *testing.T, env *integrationEnv, name, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            repoDir,
		"group":           "GraphV4",
		"defaultProvider": "antigravity",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestGraphV4EndpointsEndToEnd(t *testing.T) {
	env := newIntegrationEnv(t, "graphv4-token")
	fix := createGraphV4FixtureRepo(t, "e2e")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV4Workspace(t, env, "graphv4-core", fix.repoDir)

	// 1. POST /api/workspaces/{id}/graph/gql
	type gqlHTTPResponse struct {
		Result  codegraph.GQLResult   `json:"result"`
		Presets []codegraph.GQLPreset `json:"presets"`
	}
	rawGQL := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/gql", map[string]any{
		"query": "kind:file sort:pagerank limit:15",
	}, http.StatusOK)
	gqlResp := decodeJSON[gqlHTTPResponse](t, rawGQL)
	if len(gqlResp.Presets) != 8 {
		t.Fatalf("expected 8 GQL presets, got %d", len(gqlResp.Presets))
	}
	if gqlResp.Result.Error != "" {
		t.Fatalf("unexpected GQL error: %s", gqlResp.Result.Error)
	}
	if len(gqlResp.Result.Nodes) == 0 {
		t.Fatalf("expected GQL result.nodes to be non-empty, got %+v", gqlResp.Result)
	}
	if gqlResp.Result.DurationUs < 0 {
		t.Fatalf("expected durationUs >= 0, got %d", gqlResp.Result.DurationUs)
	}
	for _, n := range gqlResp.Result.Nodes {
		if strings.Contains(n.File, ".env") || strings.Contains(n.File, ".git/") {
			t.Fatalf("GQL leaked protected secret/system node: %+v", n)
		}
	}

	// Unknown workspace & unknown layer errors
	env.doJSON(t, http.MethodPost, "/api/workspaces/missing-ws/graph/gql", map[string]any{
		"query": "kind:file",
	}, http.StatusNotFound)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/gql", map[string]any{
		"query": "kind:file",
		"layer": "nonexistent",
	}, http.StatusNotFound)

	// 2. GET /api/workspaces/{id}/graph/contracts
	rawContracts := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/contracts", nil, http.StatusOK)
	contracts := decodeJSON[codegraph.ContractDriftReport](t, rawContracts)
	if contracts.MatchedCount < 1 {
		t.Fatalf("expected matchedCount >= 1 for /api/v1/invoices, got %+v", contracts)
	}
	if contracts.BrokenCallCount < 1 {
		t.Fatalf("expected brokenCallCount >= 1 for /api/does-not-exist, got %+v", contracts)
	}
	foundBroken := false
	for _, bc := range contracts.BrokenCalls {
		if strings.Contains(bc.Route, "/api/does-not-exist") {
			foundBroken = true
			break
		}
	}
	if !foundBroken {
		t.Fatalf("expected broken call for /api/does-not-exist, got %+v", contracts.BrokenCalls)
	}
	if contracts.Summary == "" {
		t.Fatalf("expected non-empty contract drift summary")
	}

	// 3. POST /api/workspaces/{id}/graph/plan
	// Empty / whitespace task must return 400 Bad Request
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/plan", map[string]any{
		"task": "",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/plan", map[string]any{
		"task": "   ",
	}, http.StatusBadRequest)

	rawPlan := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/plan", map[string]any{
		"task":       "Add discount field to invoice API and Angular invoices service",
		"focusFiles": []string{"internal/billing/service.go", "internal/api/routes.go"},
		"maxSteps":   8,
	}, http.StatusOK)
	plan := decodeJSON[codegraph.TaskExecutionPlan](t, rawPlan)
	if len(plan.Steps) == 0 {
		t.Fatalf("expected ordered task plan steps, got %+v", plan)
	}
	for i, step := range plan.Steps {
		if step.Order != i+1 {
			t.Fatalf("expected step[%d].Order == %d, got %d", i, i+1, step.Order)
		}
		if strings.Contains(step.File, ".env") || strings.Contains(step.File, ".git/") {
			t.Fatalf("task plan leaked protected secret/system file: %+v", step)
		}
	}
	if strings.TrimSpace(plan.PlanMarkdown) == "" {
		t.Fatalf("expected non-empty planMarkdown")
	}
	if strings.Contains(plan.PlanMarkdown, ".env") || strings.Contains(plan.PlanMarkdown, ".git/") {
		t.Fatalf("planMarkdown leaked protected secret/system path:\n%s", plan.PlanMarkdown)
	}

	// 4. POST /api/workspaces/{id}/graph/callchain
	// Missing from or to must return 400 Bad Request
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/callchain", map[string]any{
		"from": "",
		"to":   "internal/billing/service.go",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/callchain", map[string]any{
		"from": "internal/api/routes.go",
		"to":   "   ",
	}, http.StatusBadRequest)

	rawChain := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/callchain", map[string]any{
		"from":     "internal/api/routes.go",
		"to":       "internal/billing/service.go",
		"maxPaths": 3,
		"maxHops":  5,
	}, http.StatusOK)
	chain := decodeJSON[codegraph.CallChainReport](t, rawChain)
	if !chain.Found {
		t.Fatalf("expected call chain to be found, got %+v", chain)
	}
	if len(chain.Paths) == 0 || chain.PathCount == 0 {
		t.Fatalf("expected non-empty call chain paths, got %+v", chain)
	}
	if !strings.HasPrefix(chain.Mermaid, "flowchart LR") {
		t.Fatalf("expected Mermaid flowchart LR diagram, got:\n%s", chain.Mermaid)
	}

	// 5. GET /api/workspaces/{id}/graph/intel (initial sweep -> cache hit -> refresh=true increment -> proactive alerts)
	rawIntel1 := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/intel", nil, http.StatusOK)
	intel1 := decodeJSON[codegraph.BackgroundIntelReport](t, rawIntel1)
	if intel1.TotalSweeps != 1 {
		t.Fatalf("expected initial intel totalSweeps == 1, got %d", intel1.TotalSweeps)
	}
	if len(intel1.Alerts) == 0 {
		t.Fatalf("expected proactive alerts (e.g. broken API contract drift), got none: %+v", intel1)
	}
	foundDriftAlert := false
	for _, a := range intel1.Alerts {
		if a.Category == "contract_drift" {
			foundDriftAlert = true
			break
		}
	}
	if !foundDriftAlert {
		t.Fatalf("expected contract_drift proactive alert, got %+v", intel1.Alerts)
	}

	// Second call without refresh must hit cache (totalSweeps remains 1)
	rawIntelCached := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/intel?refresh=false", nil, http.StatusOK)
	intelCached := decodeJSON[codegraph.BackgroundIntelReport](t, rawIntelCached)
	if intelCached.TotalSweeps != intel1.TotalSweeps {
		t.Fatalf("expected cached intel totalSweeps == %d, got %d", intel1.TotalSweeps, intelCached.TotalSweeps)
	}

	// Call with ?refresh=true must trigger a fresh sweep and increment totalSweeps
	// GET never forces a sweep, even with the legacy ?refresh=true.
	rawIntelGet := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/intel?refresh=true", nil, http.StatusOK)
	if got := decodeJSON[codegraph.BackgroundIntelReport](t, rawIntelGet).TotalSweeps; got != intel1.TotalSweeps {
		t.Fatalf("GET ?refresh=true must not sweep, totalSweeps %d -> %d", intel1.TotalSweeps, got)
	}
	rawIntelRefresh := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/intel", map[string]any{}, http.StatusOK)
	intelRefresh := decodeJSON[codegraph.BackgroundIntelReport](t, rawIntelRefresh)
	if intelRefresh.TotalSweeps != intel1.TotalSweeps+1 {
		t.Fatalf("expected refreshed intel totalSweeps == %d, got %d", intel1.TotalSweeps+1, intelRefresh.TotalSweeps)
	}
	if len(intelRefresh.Alerts) == 0 {
		t.Fatalf("expected proactive alerts after refresh, got none")
	}
	if intelRefresh.Summary == "" {
		t.Fatalf("expected non-empty background intel summary")
	}

	// Verify digest persisted under .zenit-graph/intel_digest.json (never touching .claude/)
	digestPath := filepath.Join(fix.repoDir, ".zenit-graph", "intel_digest.json")
	if _, err := os.Stat(digestPath); err != nil {
		t.Fatalf("expected %s to exist on disk: %v", digestPath, err)
	}
}

func TestGraphV4ProtectedPathRejected(t *testing.T) {
	env := newIntegrationEnv(t, "graphv4-guard")
	fix := createGraphV4FixtureRepo(t, "protected")
	defer fix.assertClaudeUntouched(t)

	ws := addGraphV4Workspace(t, env, "graphv4-protected", fix.repoDir)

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
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/contracts?layer=agentdir", nil, http.StatusOK)

	// Attach a protected .git/hooks layer to ensure both PUT /layers and every v4 endpoint return 403 Forbidden.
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

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/gql", map[string]any{
		"layer": "secret",
		"query": "kind:file",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/graph/contracts?layer=secret", nil, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/plan", map[string]any{
		"layer": "secret",
		"task":  "Inspect hooks",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/callchain", map[string]any{
		"layer": "secret",
		"from":  "pre-commit",
		"to":    "pre-commit",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/graph/intel?layer=secret", map[string]any{}, http.StatusForbidden)
}
