package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/snapshot"
)

type v13Fixture struct {
	repoDir               string
	claudeMDContent       string
	claudeSettingsContent string
}

func createV13FixtureRepo(t *testing.T, name string) v13Fixture {
	t.Helper()

	repoDir := t.TempDir()
	claudeMDContent := "# Protected CLAUDE.md (v1.3.0 - " + name + ")\nZenit Ops MUST NEVER modify this file.\n"
	claudeSettingsContent := "{\n  \"protected\": true,\n  \"version\": \"1.3.0\",\n  \"fixture\": \"" + name + "\"\n}\n"

	files := map[string]string{
		"go.mod": "module example.com/zenit-v13-" + name + "\n\ngo 1.22\n",
		"main.go": `package main

import (
	"encoding/json"
	"net/http"
)

func handleListOrders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
}

func handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/orders", handleListOrders)
	mux.HandleFunc("POST /api/v1/orders", handleCreateOrder)
	_ = http.ListenAndServe(":8080", mux)
}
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

	return v13Fixture{
		repoDir:               repoDir,
		claudeMDContent:       claudeMDContent,
		claudeSettingsContent: claudeSettingsContent,
	}
}

func (f v13Fixture) assertClaudeUntouched(t *testing.T) {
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

func addV13Workspace(t *testing.T, env *integrationEnv, name, repoDir string) config.Workspace {
	t.Helper()

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            repoDir,
		"group":           "Testing",
		"defaultProvider": "claude",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestV13APIStudioHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v13-token")
	fix := createV13FixtureRepo(t, "apistudio")
	defer fix.assertClaudeUntouched(t)

	ws := addV13Workspace(t, env, "v13-apistudio", fix.repoDir)

	// 1. GET /api-studio/state discovers Go net/http routes
	rawState := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/api-studio/state", nil, http.StatusOK)
	state := decodeJSON[apistudio.StudioState](t, rawState)
	if state.WorkspaceID != ws.ID {
		t.Fatalf("expected workspaceId %q, got %q", ws.ID, state.WorkspaceID)
	}
	foundGetOrders := false
	foundPostOrders := false
	for _, rt := range state.Routes {
		if rt.Method == "GET" && rt.Path == "/api/v1/orders" {
			foundGetOrders = true
		}
		if rt.Method == "POST" && rt.Path == "/api/v1/orders" {
			foundPostOrders = true
		}
	}
	if !foundGetOrders || !foundPostOrders {
		t.Fatalf("expected discovered GET and POST /api/v1/orders routes, got %+v", state.Routes)
	}

	// 2. POST /api-studio/execute against httptest.NewServer with passing assertions
	apiTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/orders" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Orders-Version", "v1.3")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","service":"orders","meta":{"count":42}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(apiTarget.Close)

	rawExec := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
		"name":   "List Orders Health",
		"method": "GET",
		"url":    apiTarget.URL + "/api/v1/orders",
		"assertions": []map[string]any{
			{"type": "status_eq", "expected": "200"},
			{"type": "json_field_eq", "target": "service", "expected": "orders"},
			{"type": "json_field_eq", "target": "meta.count", "expected": "42"},
		},
	}, http.StatusOK)
	execResp := decodeJSON[apistudio.ExecuteResponse](t, rawExec)
	if execResp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d (err=%q)", execResp.StatusCode, execResp.Error)
	}
	if !execResp.IsJSON {
		t.Fatalf("expected isJson=true, got false")
	}
	if !execResp.AllPassed {
		t.Fatalf("expected allPassed=true, got false; assertions=%+v", execResp.Assertions)
	}
	if len(execResp.Assertions) != 3 {
		t.Fatalf("expected 3 assertion results, got %d", len(execResp.Assertions))
	}

	// Verify execution was appended to history by default
	rawStateAfterExec := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/api-studio/state", nil, http.StatusOK)
	stateAfterExec := decodeJSON[apistudio.StudioState](t, rawStateAfterExec)
	if len(stateAfterExec.History) == 0 {
		t.Fatalf("expected execution to be appended to history by default")
	}

	// 3. POST /api-studio/saved redacts Authorization header
	secretAuth := "Bearer super-secret-jwt-v13-98765"
	rawSave := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/saved", map[string]any{
		"name":   "Authenticated Orders Request",
		"group":  "Orders",
		"method": "GET",
		"url":    apiTarget.URL + "/api/v1/orders",
		"headers": map[string]string{
			"Authorization": secretAuth,
			"Accept":        "application/json",
		},
		"assertions": []map[string]any{
			{"type": "status_eq", "expected": "200"},
		},
	}, http.StatusCreated)
	if strings.Contains(string(rawSave), secretAuth) {
		t.Fatalf("POST /api-studio/saved leaked raw Authorization header: %s", string(rawSave))
	}
	savedWrap := decodeJSON[struct {
		Request apistudio.SavedRequest `json:"request"`
	}](t, rawSave)
	savedID := savedWrap.Request.ID
	if savedID == "" {
		t.Fatalf("expected non-empty saved request ID")
	}
	if got := savedWrap.Request.Headers["Authorization"]; got != "[REDACTED]" {
		t.Fatalf("expected Authorization header redacted to [REDACTED], got %q", got)
	}
	if got := savedWrap.Request.Headers["Accept"]; got != "application/json" {
		t.Fatalf("expected Accept header preserved, got %q", got)
	}

	// 4. DELETE /api-studio/saved/{id} removes the saved request
	rawDel := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/api-studio/saved/"+savedID, nil, http.StatusOK)
	delResp := decodeJSON[struct {
		Deleted string `json:"deleted"`
	}](t, rawDel)
	if delResp.Deleted != savedID {
		t.Fatalf("expected deleted=%q, got %q", savedID, delResp.Deleted)
	}

	// Deleting again returns 404
	env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/api-studio/saved/"+savedID, nil, http.StatusNotFound)

	// Confirm saved list is now empty
	rawStateAfterDel := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/api-studio/state", nil, http.StatusOK)
	stateAfterDel := decodeJSON[apistudio.StudioState](t, rawStateAfterDel)
	if len(stateAfterDel.Saved) != 0 {
		t.Fatalf("expected 0 saved requests after delete, got %d", len(stateAfterDel.Saved))
	}

	// 5. AI Debug validation & prompt builder sanity check
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/ai-debug", map[string]any{}, http.StatusBadRequest)
	prompt := buildAPIStudioDebugPrompt(
		ws,
		"POST",
		"http://127.0.0.1:8080/api/v1/orders",
		500,
		`{"error":"nil pointer"}`,
		"main.go",
		19,
		"Null-Check fehlt",
	)
	for _, needle := range []string{"main.go:19", ".zenit-graph/GRAPH_REPORT.md", "zenit_api_request", ".git/", ".env", ".agent/"} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("AI debug prompt missing expected snippet %q:\n%s", needle, prompt)
		}
	}
}

func TestV13SnapshotExportImportHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "v13-token")
	fix1 := createV13FixtureRepo(t, "snap-src")
	fix2 := createV13FixtureRepo(t, "snap-dst")
	defer fix1.assertClaudeUntouched(t)
	defer fix2.assertClaudeUntouched(t)

	ws1 := addV13Workspace(t, env, "v13-snap-source", fix1.repoDir)
	ws2 := addV13Workspace(t, env, "v13-snap-target", fix2.repoDir)

	// Seed ws1 with policy, pinned memory, custom service (with secret env), and saved API request (with secret header)
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws1.ID+"/policies", map[string]any{
		"protectClaudeFiles":     true,
		"enforceSpoc":            true,
		"responseLanguage":       "de",
		"commitStyle":            "conventional",
		"requireTestsBeforeDone": true,
		"requireHandoffUpdate":   true,
	}, http.StatusOK)

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws1.ID+"/ltm", map[string]any{
		"type":    string(memory.TypeADR),
		"title":   "Use PostgreSQL for Orders",
		"content": "All persistent order state is stored in PostgreSQL 16.",
		"tags":    []string{"database", "orders"},
		"pinned":  true,
		"source":  "architect",
	}, http.StatusCreated)

	envSecretVal := "ultra-secret-db-password-v13"
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws1.ID+"/services", map[string]any{
		"name":      "Orders Worker",
		"category":  "worker",
		"command":   `sh -c "echo worker_ready"`,
		"port":      8091,
		"healthUrl": "http://127.0.0.1:8091/health",
		"env": map[string]string{
			"DB_PASSWORD": envSecretVal,
		},
	}, http.StatusCreated)

	authSecretVal := "Bearer snapshot-secret-token-v13"
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws1.ID+"/api-studio/saved", map[string]any{
		"name":   "Orders Status Check",
		"group":  "Health",
		"method": "GET",
		"url":    "http://127.0.0.1:8080/api/v1/orders",
		"headers": map[string]string{
			"Authorization": authSecretVal,
		},
	}, http.StatusCreated)

	// 1. GET /snapshot/export from ws1
	rawExport := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws1.ID+"/snapshot/export", nil, http.StatusOK)
	if strings.Contains(string(rawExport), envSecretVal) {
		t.Fatalf("GET /snapshot/export leaked service env secret!")
	}
	if strings.Contains(string(rawExport), authSecretVal) {
		t.Fatalf("GET /snapshot/export leaked Authorization header secret!")
	}

	bundle := decodeJSON[snapshot.WorkspaceBundle](t, rawExport)
	if bundle.SchemaVersion != snapshot.BundleSchemaVersion {
		t.Fatalf("expected schemaVersion %q, got %q", snapshot.BundleSchemaVersion, bundle.SchemaVersion)
	}
	if len(bundle.PinnedMemory) != 1 || bundle.PinnedMemory[0].Title != "Use PostgreSQL for Orders" {
		t.Fatalf("expected 1 pinned memory entry in export, got %+v", bundle.PinnedMemory)
	}
	if len(bundle.CustomServices) != 1 || bundle.CustomServices[0].Name != "Orders Worker" {
		t.Fatalf("expected 1 custom service in export, got %+v", bundle.CustomServices)
	}
	if len(bundle.CustomServices[0].Env) != 0 {
		t.Fatalf("expected custom service env stripped in export, got %+v", bundle.CustomServices[0].Env)
	}
	if len(bundle.SavedRequests) != 1 || bundle.SavedRequests[0].Headers["Authorization"] != "[REDACTED]" {
		t.Fatalf("expected 1 saved request with redacted Authorization header, got %+v", bundle.SavedRequests)
	}

	// 2. POST /snapshot/import into ws2 with dryRun: true
	importReq := snapshot.ImportRequest{
		Bundle:            bundle,
		ImportPolicy:      true,
		ImportMemory:      true,
		ImportServices:    true,
		ImportAPIRequests: true,
		DryRun:            true,
	}
	rawDry := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws2.ID+"/snapshot/import", importReq, http.StatusOK)
	dryRes := decodeJSON[snapshot.ImportResult](t, rawDry)
	if !dryRes.DryRun {
		t.Fatalf("expected dryRun=true, got false")
	}
	if dryRes.MemoryImported != 1 || dryRes.ServicesAdded != 1 || dryRes.RequestsAdded != 1 {
		t.Fatalf("unexpected dry-run counts: %+v", dryRes)
	}

	// Verify ws2 was NOT mutated by dryRun
	ws2LTM := decodeJSON[struct {
		Entries []memory.Entry `json:"entries"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/ltm", nil, http.StatusOK))
	if len(ws2LTM.Entries) != 0 {
		t.Fatalf("dryRun unexpectedly wrote memory entries to ws2: %+v", ws2LTM.Entries)
	}
	ws2Studio := decodeJSON[apistudio.StudioState](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/api-studio/state", nil, http.StatusOK))
	if len(ws2Studio.Saved) != 0 {
		t.Fatalf("dryRun unexpectedly wrote saved API requests to ws2: %+v", ws2Studio.Saved)
	}

	// 3. POST /snapshot/import into ws2 with dryRun: false
	importReq.DryRun = false
	rawApply := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws2.ID+"/snapshot/import", importReq, http.StatusOK)
	applyRes := decodeJSON[snapshot.ImportResult](t, rawApply)
	if applyRes.DryRun {
		t.Fatalf("expected dryRun=false, got true")
	}
	if !applyRes.PolicyUpdated || applyRes.MemoryImported != 1 || applyRes.ServicesAdded != 1 || applyRes.RequestsAdded != 1 {
		t.Fatalf("unexpected apply import result: %+v", applyRes)
	}

	// Verify ws2 now has the imported items
	ws2LTMAfter := decodeJSON[struct {
		Entries []memory.Entry `json:"entries"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/ltm", nil, http.StatusOK))
	if len(ws2LTMAfter.Entries) != 1 || ws2LTMAfter.Entries[0].Title != "Use PostgreSQL for Orders" {
		t.Fatalf("expected imported memory entry in ws2, got %+v", ws2LTMAfter.Entries)
	}
	ws2Services := decodeJSON[devstack.WorkspaceServicesSnapshot](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/services", nil, http.StatusOK))
	foundWorker := false
	for _, svc := range ws2Services.Services {
		if svc.Spec.Name == "Orders Worker" {
			foundWorker = true
			break
		}
	}
	if !foundWorker {
		t.Fatalf("expected imported custom service 'Orders Worker' in ws2, got %+v", ws2Services.Services)
	}
	ws2StudioAfter := decodeJSON[apistudio.StudioState](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/api-studio/state", nil, http.StatusOK))
	if len(ws2StudioAfter.Saved) != 1 || ws2StudioAfter.Saved[0].Name != "Orders Status Check" {
		t.Fatalf("expected imported saved request in ws2, got %+v", ws2StudioAfter.Saved)
	}

	// 4. Re-import into ws2 verifies idempotency (memory deduplicated, services & requests upserted with zero duplicates)
	rawRepeat := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws2.ID+"/snapshot/import", importReq, http.StatusOK)
	repeatRes := decodeJSON[snapshot.ImportResult](t, rawRepeat)
	if repeatRes.MemoryImported != 0 || repeatRes.MemorySkipped < 1 {
		t.Fatalf("expected idempotent memory re-import (0 imported, >=1 skipped), got %+v", repeatRes)
	}

	ws2LTMRepeat := decodeJSON[struct {
		Entries []memory.Entry `json:"entries"`
	}](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/ltm", nil, http.StatusOK))
	if len(ws2LTMRepeat.Entries) != 1 {
		t.Fatalf("expected exactly 1 memory entry after re-import (no duplicates), got %d", len(ws2LTMRepeat.Entries))
	}
	ws2ServicesRepeat := decodeJSON[devstack.WorkspaceServicesSnapshot](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/services", nil, http.StatusOK))
	workerCount := 0
	for _, svc := range ws2ServicesRepeat.Services {
		if svc.Spec.Name == "Orders Worker" {
			workerCount++
		}
	}
	if workerCount != 1 {
		t.Fatalf("expected exactly 1 'Orders Worker' service after re-import (no duplicates), got %d", workerCount)
	}
	ws2StudioRepeat := decodeJSON[apistudio.StudioState](t, env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws2.ID+"/api-studio/state", nil, http.StatusOK))
	if len(ws2StudioRepeat.Saved) != 1 {
		t.Fatalf("expected exactly 1 saved request after re-import (no duplicates), got %d", len(ws2StudioRepeat.Saved))
	}

	// 5. Invalid schemaVersion returns 400 Bad Request
	badReq := importReq
	badReq.Bundle.SchemaVersion = "invalid-schema/v99"
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws2.ID+"/snapshot/import", badReq, http.StatusBadRequest)
}

func TestV13BrowserAuditHandler(t *testing.T) {
	env := newIntegrationEnv(t, "v13-token")
	fix := createV13FixtureRepo(t, "browser-audit")
	defer fix.assertClaudeUntouched(t)

	ws := addV13Workspace(t, env, "v13-browser-audit", fix.repoDir)

	pageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!DOCTYPE html>
<html lang="de">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Zenit Ops v1.3 Audit Fixture</title>
</head>
<body>
  <main>
    <h1>Zenit Ops Audit Test</h1>
    <p>Live Browser Audit End-to-End Testseite.</p>
  </main>
</body>
</html>`))
	}))
	t.Cleanup(pageSrv.Close)

	if browser.FindBrowserBinary() == "" {
		env.doJSON(t, http.MethodPost, "/api/browser/audit", map[string]any{
			"url": pageSrv.URL + "/",
		}, http.StatusServiceUnavailable)
	} else {
		rawAudit := env.doJSON(t, http.MethodPost, "/api/browser/audit", map[string]any{
			"url": pageSrv.URL + "/",
		}, http.StatusOK)
		report := decodeJSON[browser.PageAuditReport](t, rawAudit)
		if report.OverallScore <= 0 {
			t.Fatalf("expected OverallScore > 0, got %d (report=%+v)", report.OverallScore, report)
		}
		if report.Grade == "" {
			t.Fatalf("expected non-empty Grade, got empty (report=%+v)", report)
		}
		if report.Title != "Zenit Ops v1.3 Audit Fixture" {
			t.Fatalf("expected title %q, got %q", "Zenit Ops v1.3 Audit Fixture", report.Title)
		}
	}

	// Negative check: browser audit-fix rejects empty payload with 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/browser/audit-fix", map[string]any{}, http.StatusBadRequest)
}
