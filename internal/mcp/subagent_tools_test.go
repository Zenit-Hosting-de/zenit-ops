package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type mcpMockProvider struct{}

func (m *mcpMockProvider) ID() string     { return "mock" }
func (m *mcpMockProvider) Name() string   { return "MCPMock" }
func (m *mcpMockProvider) Binary() string { return "mock" }
func (m *mcpMockProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: "mock", Name: "MCPMock", Found: true}
}
func (m *mcpMockProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (m *mcpMockProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (m *mcpMockProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: Delegated task succeeded"})
	return nil
}

func TestMCPSubagentOrchestrationTools(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("MCPOrch", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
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

	// Disable probing real port 3333 during local test
	srv.SetDaemonURL("http://127.0.0.1:1")
	t.Setenv("ZENIT_OPS_SPOC", "")

	// 1. zenit_agents_list returns parsed frontmatter specs
	listRes := srv.dispatchTool(context.Background(), "zenit_agents_list", json.RawMessage(`{}`))
	if listRes.IsError || len(listRes.Content) == 0 {
		t.Fatalf("zenit_agents_list failed: %+v", listRes)
	}
	if !strings.Contains(listRes.Content[0].Text, `"id": "verifier"`) || !strings.Contains(listRes.Content[0].Text, `"access": "read-only"`) {
		t.Fatalf("expected parsed verifier frontmatter in zenit_agents_list:\n%s", listRes.Content[0].Text)
	}

	// Attach local runner with mock provider for offline subagent spawn test
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&mcpMockProvider{})
	localRunner := runner.New(evBus, reg, store, tracker, guardian, collector)
	srv.SetLocalRunner(localRunner)

	// 2. zenit_subagent_spawn (wait: true)
	spawnRes := srv.dispatchTool(context.Background(), "zenit_subagent_spawn", json.RawMessage(`{
		"subagent": "verifier",
		"prompt": "Verify build and tests",
		"provider": "mock",
		"wait": true
	}`))
	if spawnRes.IsError {
		t.Fatalf("zenit_subagent_spawn error: %+v", spawnRes)
	}
	var spawnPayload struct {
		Run runner.SubagentRun `json:"run"`
	}
	if err := json.Unmarshal([]byte(spawnRes.Content[0].Text), &spawnPayload); err != nil {
		t.Fatalf("decode spawn response: %v (%s)", err, spawnRes.Content[0].Text)
	}
	if spawnPayload.Run.ID == "" || spawnPayload.Run.Status != runner.JobCompleted {
		t.Fatalf("unexpected subagent run: %+v", spawnPayload.Run)
	}

	// 3. zenit_subagent_result
	resultArgs, _ := json.Marshal(map[string]string{"runId": spawnPayload.Run.ID})
	resOut := srv.dispatchTool(context.Background(), "zenit_subagent_result", resultArgs)
	if resOut.IsError || !strings.Contains(resOut.Content[0].Text, "Delegated task succeeded") {
		t.Fatalf("unexpected zenit_subagent_result: %+v", resOut)
	}

	// 4. zenit_subagent_status (all runs)
	statusOut := srv.dispatchTool(context.Background(), "zenit_subagent_status", json.RawMessage(`{}`))
	if statusOut.IsError || !strings.Contains(statusOut.Content[0].Text, spawnPayload.Run.ID) {
		t.Fatalf("unexpected zenit_subagent_status: %+v", statusOut)
	}

	// 5. zenit_pipeline_start via mock daemon HTTP server
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case strings.HasSuffix(r.URL.Path, "/pipeline/start"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"run":{"id":"pipe-123","status":"RUNNING","autoPlan":true,"enableVerifier":true}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	srv.SetDaemonURL(ts.URL)
	pipeRes := srv.dispatchTool(context.Background(), "zenit_pipeline_start", json.RawMessage(`{
		"ticket": "Implement feature X",
		"autoPlan": true,
		"enableVerifier": true
	}`))
	if pipeRes.IsError || !strings.Contains(pipeRes.Content[0].Text, "pipe-123") {
		t.Fatalf("unexpected zenit_pipeline_start: %+v", pipeRes)
	}
	for _, extra := range []string{`"autoMergeToDevelop": true`, `"autoMergeTargetBranch": "main"`, `"protectedBranches": ["none"]`} {
		if res := srv.dispatchTool(context.Background(), "zenit_pipeline_start", json.RawMessage(`{"ticket": "x", `+extra+`}`)); !res.IsError {
			t.Fatalf("zenit_pipeline_start with %s must be refused over MCP: %+v", extra, res)
		}
	}
}

func TestMCPPipelineControlPlaneTools(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   "ws-ctrl",
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	var seenApprove, seenRespond, seenRetry, seenPRs, seenArtifacts bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/ws-ctrl/pipeline/pipe-9/approve":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["approved"] == false && body["layerId"] == "backend" {
				seenApprove = true
			}
			_, _ = w.Write([]byte(`{"run":{"id":"pipe-9","status":"RUNNING"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/ws-ctrl/pipeline/pipe-9/respond":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["answer"] == "Use PostgreSQL" && body["layerId"] == "backend" {
				seenRespond = true
			}
			_, _ = w.Write([]byte(`{"run":{"id":"pipe-9","status":"RUNNING"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/ws-ctrl/pipeline/pipe-9/retry":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["allFailed"] == true && body["note"] == "Fix lint" {
				seenRetry = true
			}
			_, _ = w.Write([]byte(`{"run":{"id":"pipe-9","status":"RUNNING"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/ws-ctrl/pipeline/pipe-9/prs":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["titlePrefix"] == "feat:" && body["draft"] == true && body["dryRun"] == true {
				seenPRs = true
			}
			_, _ = w.Write([]byte(`{"runId":"pipe-9","dryRun":true,"results":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/workspaces/ws-ctrl/pipeline/pipe-9/artifacts":
			seenArtifacts = true
			_, _ = w.Write([]byte(`{"runId":"pipe-9","artifacts":{"synthesis.json":{"verdict":"PASS"}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	srv.SetDaemonURL(ts.URL)

	ctx := context.Background()

	// Approving an approval gate is a human decision: refused over MCP (default and explicit true).
	for _, args := range []string{`{"workspaceId":"ws-ctrl","runId":"pipe-9","layerId":"backend"}`, `{"workspaceId":"ws-ctrl","runId":"pipe-9","layerId":"backend","approved":true}`} {
		if res := srv.dispatchTool(ctx, "zenit_pipeline_approve", json.RawMessage(args)); !res.IsError || seenApprove {
			t.Fatalf("zenit_pipeline_approve %s must be refused over MCP: seen=%v res=%+v", args, seenApprove, res)
		}
	}
	res := srv.dispatchTool(ctx, "zenit_pipeline_approve", json.RawMessage(`{"workspaceId":"ws-ctrl","runId":"pipe-9","layerId":"backend","approved":false}`))
	if res.IsError || !seenApprove {
		t.Fatalf("zenit_pipeline_approve reject failed: seen=%v res=%+v", seenApprove, res)
	}

	res = srv.dispatchTool(ctx, "zenit_pipeline_respond", json.RawMessage(`{"workspaceId":"ws-ctrl","runId":"pipe-9","layerId":"backend","answer":"Use PostgreSQL"}`))
	if res.IsError || !seenRespond {
		t.Fatalf("zenit_pipeline_respond failed: seen=%v res=%+v", seenRespond, res)
	}

	res = srv.dispatchTool(ctx, "zenit_pipeline_retry", json.RawMessage(`{"workspaceId":"ws-ctrl","runId":"pipe-9","allFailed":true,"note":"Fix lint"}`))
	if res.IsError || !seenRetry {
		t.Fatalf("zenit_pipeline_retry failed: seen=%v res=%+v", seenRetry, res)
	}

	res = srv.dispatchTool(ctx, "zenit_pipeline_create_prs", json.RawMessage(`{"workspaceId":"ws-ctrl","runId":"pipe-9","titlePrefix":"feat:","draft":true,"dryRun":true}`))
	if res.IsError || !seenPRs {
		t.Fatalf("zenit_pipeline_create_prs failed: seen=%v res=%+v", seenPRs, res)
	}

	res = srv.dispatchTool(ctx, "zenit_pipeline_artifacts", json.RawMessage(`{"workspaceId":"ws-ctrl","runId":"pipe-9"}`))
	if res.IsError || !seenArtifacts || !strings.Contains(res.Content[0].Text, "synthesis.json") {
		t.Fatalf("zenit_pipeline_artifacts failed: seen=%v res=%+v", seenArtifacts, res)
	}
}

func TestMCPSubagentSpawnCannotLoosenPersonaAccess(t *testing.T) {
	wsDir := t.TempDir()
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: wsDir, Version: "test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	srv.SetDaemonURL("http://127.0.0.1:1")
	// Stop before the local runner: the nesting gate answers once the access gate is passed.
	t.Setenv("ZENIT_OPS_SPOC", "1")

	for _, tc := range []struct{ args, wantErr string }{
		{`{"subagent":"verifier","prompt":"x","access":"workspace-write"}`, "lockert"},
		{`{"subagent":"verifier","prompt":"x","access":"worktree-write"}`, "lockert"},
		{`{"subagent":"builder","prompt":"x","access":"workspace-write"}`, "lockert"},
		{`{"subagent":"builder","prompt":"x","access":"rw"}`, "lockert"},
		{`{"subagent":"verifier","prompt":"x","access":"read-only"}`, "Verschachtelte"},
		{`{"subagent":"builder","prompt":"x","access":"worktree-write"}`, "Verschachtelte"},
		{`{"subagent":"builder","prompt":"x"}`, "Verschachtelte"},
	} {
		res := srv.dispatchTool(context.Background(), "zenit_subagent_spawn", json.RawMessage(tc.args))
		if !res.IsError || !strings.Contains(res.Content[0].Text, tc.wantErr) {
			t.Errorf("spawn %s: want error containing %q, got %+v", tc.args, tc.wantErr, res)
		}
	}
}
