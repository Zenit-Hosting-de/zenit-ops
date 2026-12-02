package server

import (
	"context"
	"net/http"
	"os/exec"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

type stubServerProvider struct{}

func (s *stubServerProvider) ID() string     { return "stub-subagent" }
func (s *stubServerProvider) Name() string   { return "Stub" }
func (s *stubServerProvider) Binary() string { return "stub" }
func (s *stubServerProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: "stub-subagent", Name: "Stub", Found: true}
}
func (s *stubServerProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (s *stubServerProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (s *stubServerProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: HTTP subagent ok"})
	return nil
}

func TestSubagentOrchestrationAndPrePlanEndpoints(t *testing.T) {
	env := newIntegrationEnv(t, "secret-token")
	env.srv.deps.Registry.Register(&stubServerProvider{})

	repoDir := t.TempDir()
	if _, err := config.SetupHarness(repoDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	ws, err := env.store.AddWorkspace("SubagentHTTP", repoDir, "Core", "stub-subagent")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	_, err = env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", AgentProfile: "builder", Path: repoDir, Provider: "stub-subagent"},
	})
	if err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// 1. GET /api/workspaces/{id}/agents includes parsed frontmatter spec
	agentsRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/agents", nil, http.StatusOK)
	agentsResp := decodeJSON[struct {
		Agents []config.AgentFile `json:"agents"`
	}](t, agentsRaw)
	foundVerifier := false
	for _, a := range agentsResp.Agents {
		if a.Name == "verifier.md" && a.Spec != nil && a.Spec.Access == config.AccessReadOnly && a.Spec.Tier == config.TierVerifier {
			foundVerifier = true
		}
	}
	if !foundVerifier {
		t.Fatalf("expected verifier.md with parsed read-only Spec, got %+v", agentsResp.Agents)
	}

	// 2. POST /api/workspaces/{id}/pipeline/preplan -> returns Zero-LLM OrchestratorPlan
	preRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/preplan", map[string]any{
		"ticket": "Add health endpoint",
	}, http.StatusOK)
	preResp := decodeJSON[struct {
		Plan pipeline.OrchestratorPlan `json:"plan"`
	}](t, preRaw)
	if preResp.Plan.Mode != "zero-llm" || len(preResp.Plan.SelectedLayers) != 1 {
		t.Fatalf("unexpected preplan response: %+v", preResp.Plan)
	}

	// 3. POST /api/workspaces/{id}/subagents/spawn (wait=true)
	spawnRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/subagents/spawn", map[string]any{
		"subagent": "verifier",
		"prompt":   "Check repo",
		"wait":     true,
	}, http.StatusOK)
	spawnResp := decodeJSON[struct {
		Run runner.SubagentRun `json:"run"`
	}](t, spawnRaw)
	if spawnResp.Run.ID == "" || spawnResp.Run.Status != runner.JobCompleted || spawnResp.Run.Access != config.AccessReadOnly {
		t.Fatalf("unexpected spawn response: %+v", spawnResp.Run)
	}

	// 4. GET /api/workspaces/{id}/subagents/runs & GET /runs/{runId}
	listRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/subagents/runs", nil, http.StatusOK)
	listResp := decodeJSON[struct {
		Runs []runner.SubagentRun `json:"runs"`
	}](t, listRaw)
	if len(listResp.Runs) != 1 || listResp.Runs[0].ID != spawnResp.Run.ID {
		t.Fatalf("unexpected runs list: %+v", listResp.Runs)
	}

	getRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/subagents/runs/"+spawnResp.Run.ID, nil, http.StatusOK)
	getResp := decodeJSON[struct {
		Run runner.SubagentRun `json:"run"`
	}](t, getRaw)
	if getResp.Run.Summary != "HTTP subagent ok" {
		t.Fatalf("unexpected subagent run summary: %q", getResp.Run.Summary)
	}
}
