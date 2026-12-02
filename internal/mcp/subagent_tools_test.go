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
}
