package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestMCPPromptsProtocolListAndGet(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	dxStore := config.NewDXStore(dataDir)
	customTpl, err := dxStore.UpsertTemplate(config.SavedTemplate{
		Kind:        config.TemplateKindPrompt,
		Title:       "Custom Deploy Check",
		Description: "Prüft Deployment für Ziel-Umgebung",
		Category:    "DevOps",
		Prompt:      "Prüfe Deployment-Readiness für {{env}} im Service {{service}}.",
	})
	if err != nil {
		t.Fatalf("UpsertTemplate: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "1.15.0",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Exercise initialize, prompts/list, prompts/get (exact, placeholder + context, missing) over ServeStdio.
	var inBuf bytes.Buffer
	writeLine := func(v any) {
		raw, mErr := json.Marshal(v)
		if mErr != nil {
			t.Fatalf("marshal request: %v", mErr)
		}
		inBuf.Write(raw)
		inBuf.WriteByte('\n')
	}

	writeLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": protocolVersion},
	})
	writeLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "prompts/list",
	})
	writeLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "prompts/get",
		"params": map[string]any{
			"name": customTpl.ID,
			"arguments": map[string]string{
				"env":     "staging",
				"service": "zenit-api",
				"context": "Prüfe Migrations-Lock",
			},
		},
	})
	writeLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "prompts/get",
		"params": map[string]any{
			"name": "builtin-pipeline-steuerer-fullstack",
		},
	})
	writeLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "prompts/get",
		"params": map[string]any{
			"name": "does-not-exist",
		},
	})

	var outBuf bytes.Buffer
	if err := srv.ServeStdio(context.Background(), &inBuf, &outBuf); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}

	responsesByID := map[int]map[string]any{}
	scanner := bufio.NewScanner(&outBuf)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("decode stdio response %q: %v", line, err)
		}
		idNum := int(msg["id"].(float64))
		responsesByID[idNum] = msg
	}
	if len(responsesByID) != 5 {
		t.Fatalf("expected 5 JSON-RPC responses, got %d (%s)", len(responsesByID), outBuf.String())
	}

	// 1. initialize advertises capabilities.prompts: {}
	initRes := responsesByID[1]["result"].(map[string]any)
	caps := initRes["capabilities"].(map[string]any)
	if promptsCap, ok := caps["prompts"].(map[string]any); !ok || promptsCap == nil {
		t.Fatalf("expected capabilities.prompts JSON object, got %#v", caps)
	}

	// 2. prompts/list includes both user-saved and curated built-in templates.
	listRes := responsesByID[2]["result"].(map[string]any)
	promptsSlice := listRes["prompts"].([]any)
	foundCustom := false
	foundBuiltin := false
	for _, raw := range promptsSlice {
		p := raw.(map[string]any)
		name, _ := p["name"].(string)
		if name == customTpl.ID {
			foundCustom = true
			argsSlice, _ := p["arguments"].([]any)
			argNames := map[string]bool{}
			for _, rawArg := range argsSlice {
				argMap := rawArg.(map[string]any)
				argNames[argMap["name"].(string)] = true
			}
			if !argNames["env"] || !argNames["service"] || !argNames["context"] {
				t.Fatalf("expected env, service, context prompt arguments, got %#v", argsSlice)
			}
		}
		if name == "builtin-pipeline-steuerer-fullstack" {
			foundBuiltin = true
		}
	}
	if !foundCustom || !foundBuiltin {
		t.Fatalf("expected both custom (%v) and builtin (%v) prompts in prompts/list", foundCustom, foundBuiltin)
	}

	// 3. prompts/get substitutes placeholders and appends optional context.
	getCustom := responsesByID[3]["result"].(map[string]any)
	msgs := getCustom["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 prompt message, got %d", len(msgs))
	}
	msg0 := msgs[0].(map[string]any)
	if msg0["role"] != "user" {
		t.Fatalf("expected role=user, got %#v", msg0["role"])
	}
	content0 := msg0["content"].(map[string]any)
	text0 := content0["text"].(string)
	if content0["type"] != "text" ||
		!strings.Contains(text0, "staging") ||
		!strings.Contains(text0, "zenit-api") ||
		!strings.Contains(text0, "Prüfe Migrations-Lock") {
		t.Fatalf("unexpected rendered custom prompt text: %q", text0)
	}

	// 4. prompts/get on builtin Steuerer-Hub preset without arguments returns exact prompt text.
	getBuiltin := responsesByID[4]["result"].(map[string]any)
	bMsgs := getBuiltin["messages"].([]any)
	bText := bMsgs[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(bText, "Steuerer-Hub") {
		t.Fatalf("expected Steuerer-Hub prompt content, got %q", bText)
	}

	// 5. prompts/get for unknown name returns JSON-RPC -32602 invalid params error.
	errObj, ok := responsesByID[5]["error"].(map[string]any)
	if !ok || int(errObj["code"].(float64)) != errCodeInvalidParams {
		t.Fatalf("expected errCodeInvalidParams (-32602) for missing prompt, got %#v", responsesByID[5])
	}
}

func TestResolveDaemonBaseURLUsesDaemonMetadataPort(t *testing.T) {
	t.Setenv("ZENIT_OPS_URL", "")
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Spin up an httptest server on an ephemeral custom port (never 3333).
	var healthHits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/health":
			healthHits++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case strings.HasSuffix(r.URL.Path, "/pipeline/pipe-custom-99/live"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"run":{"id":"pipe-custom-99","status":"RUNNING"},"steuererHub":{"active":true}}`))
		case strings.HasSuffix(r.URL.Path, "/pipeline/runs"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"runs":[{"id":"pipe-custom-99","status":"RUNNING"}]}`))
		case r.URL.Path == "/api/search":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"query":       r.URL.Query().Get("q"),
				"workspaceId": r.URL.Query().Get("workspaceId"),
				"mode":        "daemon",
				"results":     []map[string]any{{"kind": "workspace", "title": "DaemonHit"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	parsedURL, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("parse httptest URL: %v", err)
	}
	host, portStr, err := net.SplitHostPort(parsedURL.Host)
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("Atoi port: %v", err)
	}

	// Write daemon.json with wildcard 0.0.0.0 host + custom port to verify host normalization too.
	if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), "0.0.0.0", port); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   "ws-meta",
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	resolved := srv.resolveDaemonBaseURL(context.Background())
	wantBase := "http://" + net.JoinHostPort("127.0.0.1", portStr)
	if host != "127.0.0.1" && host != "::1" {
		wantBase = ts.URL
	}
	if resolved != wantBase {
		t.Fatalf("expected resolveDaemonBaseURL=%q from daemon.json metadata, got %q", wantBase, resolved)
	}
	if healthHits == 0 {
		t.Fatal("expected /api/health probe against custom daemon metadata port")
	}

	// Verify zenit_pipeline_status (specific runId -> /live) uses the metadata-resolved daemon automatically.
	liveRes := srv.dispatchTool(context.Background(), "zenit_pipeline_status", json.RawMessage(`{"runId":"pipe-custom-99"}`))
	if liveRes.IsError || !strings.Contains(liveRes.Content[0].Text, "pipe-custom-99") || !strings.Contains(liveRes.Content[0].Text, "steuererHub") {
		t.Fatalf("unexpected zenit_pipeline_status live result: %+v", liveRes)
	}

	// Verify zenit_pipeline_status (omitted runId -> /pipeline/runs).
	listRes := srv.dispatchTool(context.Background(), "zenit_pipeline_status", json.RawMessage(`{}`))
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, `"runs"`) {
		t.Fatalf("unexpected zenit_pipeline_status list result: %+v", listRes)
	}

	// Verify zenit_global_search hits daemon /api/search when daemon is reachable.
	searchRes := srv.dispatchTool(context.Background(), "zenit_global_search", json.RawMessage(`{"query":"DaemonHit"}`))
	if searchRes.IsError || !strings.Contains(searchRes.Content[0].Text, `"mode":"daemon"`) || !strings.Contains(searchRes.Content[0].Text, `"workspaceId":"ws-meta"`) {
		t.Fatalf("unexpected zenit_global_search daemon result: %+v", searchRes)
	}
}

func TestGlobalSearchLocalFallbackWhenDaemonUnreachable(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Seed a local source file inside wsDir.
	if err := os.WriteFile(filepath.Join(wsDir, "billing.go"), []byte("package billing\nfunc ComputeInvoiceNeedle() {}\n"), 0o644); err != nil {
		t.Fatalf("write billing.go: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("InvoiceNeedleWorkspace", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	if _, err := memStore.Create(ws.ID, memory.Entry{
		Type:    memory.TypeADR,
		Title:   "InvoiceNeedle ADR",
		Content: "Use decimal math for InvoiceNeedle totals",
	}); err != nil {
		t.Fatalf("memStore.Create: %v", err)
	}

	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	if _, err := taskStore.Create(ws.ID, tasks.Task{
		Title:    "Fix InvoiceNeedle rounding",
		Status:   tasks.StatusBacklog,
		Priority: tasks.PriorityHigh,
	}); err != nil {
		t.Fatalf("taskStore.Create: %v", err)
	}

	dxStore := config.NewDXStore(dataDir)
	if _, err := dxStore.UpsertTemplate(config.SavedTemplate{
		Kind:   config.TemplateKindPrompt,
		Title:  "InvoiceNeedle Audit",
		Prompt: "Prüfe InvoiceNeedle Berechnungen.",
	}); err != nil {
		t.Fatalf("dxStore.UpsertTemplate: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   ws.ID,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Force daemon unreachable to trigger local workspace fallback.
	srv.SetDaemonURL("http://127.0.0.1:1")

	res := srv.dispatchTool(context.Background(), "zenit_global_search", json.RawMessage(`{"query":"InvoiceNeedle"}`))
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("zenit_global_search fallback failed: %+v", res)
	}

	var payload struct {
		Mode       string `json:"mode"`
		TotalCount int    `json:"totalCount"`
		Sections   struct {
			Workspaces []any `json:"workspaces"`
			Tasks      []any `json:"tasks"`
			Memory     []any `json:"memory"`
			Templates  []any `json:"templates"`
			Code       []any `json:"code"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("decode fallback JSON: %v (%s)", err, res.Content[0].Text)
	}
	if payload.Mode != "local_fallback" {
		t.Fatalf("expected mode=local_fallback, got %q", payload.Mode)
	}
	if len(payload.Sections.Workspaces) == 0 ||
		len(payload.Sections.Tasks) == 0 ||
		len(payload.Sections.Memory) == 0 ||
		len(payload.Sections.Templates) == 0 ||
		len(payload.Sections.Code) == 0 {
		t.Fatalf("expected hits across all 5 local fallback sections, got: %s", res.Content[0].Text)
	}
}
