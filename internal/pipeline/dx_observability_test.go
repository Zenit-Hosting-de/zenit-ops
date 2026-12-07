package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// usageScriptedProvider emits explicit UsageHint records alongside scripted output lines.
type usageScriptedProvider struct {
	id      string
	mu      sync.Mutex
	calls   map[string]int
	reqs    map[string][]providers.RunRequest
	handler func(layerID string, callNum int, req providers.RunRequest) (string, *providers.UsageHint, error)
}

func (p *usageScriptedProvider) ID() string {
	if p.id != "" {
		return p.id
	}
	return "scripted"
}
func (p *usageScriptedProvider) Name() string   { return "Usage Scripted Mock" }
func (p *usageScriptedProvider) Binary() string { return p.ID() }
func (p *usageScriptedProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.ID(), Name: p.Name(), Found: true}
}
func (p *usageScriptedProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *usageScriptedProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventChat, Message: line}
}
func (p *usageScriptedProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	layerID := strings.TrimPrefix(req.AgentName, "pipeline:")
	p.mu.Lock()
	if p.calls == nil {
		p.calls = make(map[string]int)
	}
	if p.reqs == nil {
		p.reqs = make(map[string][]providers.RunRequest)
	}
	p.calls[layerID]++
	callNum := p.calls[layerID]
	p.reqs[layerID] = append(p.reqs[layerID], req)
	p.mu.Unlock()

	out, hint, err := p.handler(layerID, callNum, req)
	if out != "" {
		lines := strings.Split(out, "\n")
		for i, line := range lines {
			pl := providers.ParsedLine{EventType: bus.EventChat, Message: line}
			if i == len(lines)-1 && hint != nil {
				pl.Usage = hint
			}
			onLine(pl)
		}
	} else if hint != nil {
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "", Usage: hint})
	}
	return err
}

func newTestEngineWithProviders(t *testing.T, layers []config.LayerConfig, provs ...providers.AgentProvider) (*Engine, config.Workspace, *config.Store, *bus.Bus, string) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defaultProv := "scripted"
	if len(provs) > 0 {
		defaultProv = provs[0].ID()
	}
	ws, err := store.AddWorkspace("DXObservabilityApp", wsDir, "Core", defaultProv)
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, layers); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	ws, _ = store.GetWorkspace(ws.ID)

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	for _, p := range provs {
		reg.Register(p)
	}

	eng := NewEngine(evBus, reg, store, tracker, guardian)
	eng.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix, Created: true}, nil
	})
	t.Cleanup(func() {
		time.Sleep(60 * time.Millisecond)
		eng.FlushPersistence()
	})
	return eng, ws, store, evBus, dataDir
}

func initGitRepoForPipelineTest(t *testing.T, fileName, content string) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Zenit Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Zenit Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Zenit Test")
	runGit("config", "user.email", "test@zenit.local")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".zenit-graph/\nstate/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("commit", "-m", "initial commit")
	return dir
}

// 1. Per-layer token/cost accumulation, CurrentPhase, HookRuntimeSec, CostSummary, LiveSnapshot EventMetric filtering & ReadRunArtifacts
func TestPerLayerTokensCostPhaseCostSummaryAndLiveSnapshot(t *testing.T) {
	backendDir := t.TempDir()
	frontendDir := t.TempDir()

	prov := &usageScriptedProvider{
		id: "antigravity",
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, *providers.UsageHint, error) {
			if layerID == "backend" {
				return "STATUS: DONE\nSUMMARY: Backend API done", &providers.UsageHint{
					InputTokens:      1200,
					OutputTokens:     400,
					CacheReadTokens:  300,
					CacheWriteTokens: 100,
					CostUSD:          0.12,
				}, nil
			}
			return "STATUS: DONE\nSUMMARY: Frontend UI done", &providers.UsageHint{
				InputTokens:      800,
				OutputTokens:     250,
				CacheReadTokens:  50,
				CacheWriteTokens: 0,
				CostUSD:          0.03,
			}, nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:       "backend",
			Name:     "Backend",
			Role:     "backend",
			Path:     backendDir,
			Provider: "antigravity",
			Model:    ModelAntigravityNeon,
			Effort:   "high",
			PostHook: "echo backend-ok",
			Triggers: []string{"frontend"},
		},
		{
			ID:       "frontend",
			Name:     "Frontend",
			Role:     "frontend",
			Path:     frontendDir,
			Provider: "antigravity",
			Model:    ModelAntigravityHydrogen,
			Effort:   "high",
			PostHook: "echo frontend-ok",
		},
	}

	eng, ws, _, evBus, _ := newTestEngineWithProviders(t, layers, prov)
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		time.Sleep(15 * time.Millisecond)
		return "hook passed: " + command, nil
	})

	started, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Add observability metrics",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	waitForRunStatus(t, eng, ws.ID, started.ID, RunDone, 5*time.Second)

	// Verify GetWorkspaceRun + wrong workspace rejection
	if _, err := eng.GetWorkspaceRun("wrong-ws", started.ID); err == nil {
		t.Fatalf("expected error for mismatched workspaceID in GetWorkspaceRun")
	}
	final, err := eng.GetWorkspaceRun(ws.ID, started.ID)
	if err != nil {
		t.Fatalf("GetWorkspaceRun: %v", err)
	}

	be := final.Layers["backend"]
	fe := final.Layers["frontend"]
	if be.InputTokens != 1200 || be.OutputTokens != 400 || be.CacheTokens != 400 || be.TotalTokens != 2000 {
		t.Fatalf("unexpected backend tokens: in=%d out=%d cache=%d total=%d", be.InputTokens, be.OutputTokens, be.CacheTokens, be.TotalTokens)
	}
	if fe.InputTokens != 800 || fe.OutputTokens != 250 || fe.CacheTokens != 50 || fe.TotalTokens != 1100 {
		t.Fatalf("unexpected frontend tokens: in=%d out=%d cache=%d total=%d", fe.InputTokens, fe.OutputTokens, fe.CacheTokens, fe.TotalTokens)
	}
	if final.TotalTokens != 3100 {
		t.Fatalf("expected run.TotalTokens=3100, got %d", final.TotalTokens)
	}
	if be.CostUSD < 0.119 || be.CostUSD > 0.121 || fe.CostUSD < 0.029 || fe.CostUSD > 0.031 {
		t.Fatalf("unexpected layer costs: backend=%f frontend=%f", be.CostUSD, fe.CostUSD)
	}
	if final.RunCostUSD < 0.149 || final.RunCostUSD > 0.151 {
		t.Fatalf("expected run.RunCostUSD≈0.15, got %f", final.RunCostUSD)
	}
	if be.CurrentPhase != "done" || fe.CurrentPhase != "done" {
		t.Fatalf("expected CurrentPhase=done on both layers, got backend=%q frontend=%q", be.CurrentPhase, fe.CurrentPhase)
	}
	if be.HookRuntimeSec <= 0 || fe.HookRuntimeSec <= 0 {
		t.Fatalf("expected positive HookRuntimeSec, got backend=%f frontend=%f", be.HookRuntimeSec, fe.HookRuntimeSec)
	}
	if final.DurationSec <= 0 {
		t.Fatalf("expected positive run.DurationSec, got %f", final.DurationSec)
	}
	if final.CostSummary == nil {
		t.Fatalf("expected run.CostSummary to be populated")
	}
	if final.CostSummary.TotalLayers != 2 || final.CostSummary.NeonLayers != 1 || final.CostSummary.HydrogenLayers != 1 || final.CostSummary.EstimatedQuotaSavedPct <= 0 {
		t.Fatalf("unexpected CostSummary: %+v", final.CostSummary)
	}

	// Publish synthetic EventMetric heartbeats and verify GetLiveSnapshot filters them out
	evBus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "antigravity",
		AgentName:   "pipeline:backend",
		RunID:       started.ID,
		Type:        bus.EventMetric,
		Message:     "Live-Heartbeat (backend): 5s aktiv",
		Data:        map[string]any{"pipelineRunId": started.ID, "liveHeartbeat": true},
	})

	live, err := eng.GetLiveSnapshot(ws.ID, started.ID)
	if err != nil {
		t.Fatalf("GetLiveSnapshot: %v", err)
	}
	if live.TotalTokens != 3100 || live.DurationSec <= 0 || live.CostSummary == nil {
		t.Fatalf("expected live snapshot metrics populated, got tokens=%d dur=%f costSummary=%+v", live.TotalTokens, live.DurationSec, live.CostSummary)
	}
	if len(live.Layers) != 2 || live.Layers[0].TotalTokens != 2000 || live.Layers[0].CurrentPhase != "done" || live.Layers[0].HookRuntimeSec <= 0 {
		t.Fatalf("unexpected live layer snapshot: %+v", live.Layers)
	}
	for _, ev := range live.RecentEvents {
		if ev.Type == bus.EventMetric {
			t.Fatalf("expected EventMetric heartbeats to be filtered from RecentEvents, found: %+v", ev)
		}
	}
	if len(live.RecentEvents) == 0 {
		t.Fatalf("expected real non-metric pipeline events in RecentEvents")
	}

	// Verify ReadRunArtifacts returns persisted blackboard JSON files
	arts, err := eng.ReadRunArtifacts(ws.ID, started.ID)
	if err != nil {
		t.Fatalf("ReadRunArtifacts: %v", err)
	}
	if arts["plan"] == nil || arts["synthesis"] == nil {
		t.Fatalf("expected plan and synthesis in ReadRunArtifacts, got keys: %+v", arts)
	}
	layerArts, ok := arts["artifacts"].(map[string]any)
	if !ok || layerArts["backend"] == nil || layerArts["frontend"] == nil {
		t.Fatalf("expected backend and frontend layer artifacts, got: %+v", arts["artifacts"])
	}
}

// 2. SteuererHubView structure, parseWarning + EventBus warning, and queued mediation persistence across restarts
func TestSteuererHubViewParseWarningAndQueuedMediationPersistence(t *testing.T) {
	t.Run("ValidHubDispatchBuildsStructuredHubView", func(t *testing.T) {
		_, layers := makeSteuererHubTestLayers(t, "")
		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				if layerID == "steuerer" {
					return "```json\n" +
						"{\"rationale\": \"Nur Backend und Frontend benötigt\", \"tasks\": {" +
						"\"backend\": {\"subtaskPrompt\": \"API\", \"skip\": false}," +
						"\"frontend\": {\"subtaskPrompt\": \"UI\", \"skip\": false}," +
						"\"daemon\": {\"skip\": true, \"skipReason\": \"Kein Daemon-Bezug\"}," +
						"\"ui-lib\": {\"skip\": true, \"skipReason\": \"Keine neuen Komponenten\"}" +
						"}}\n```\nSTATUS: DONE\nSUMMARY: Plan verteilt.", nil
				}
				return "STATUS: DONE\nSUMMARY: ok", nil
			},
		}

		eng, ws := newTestEngine(t, layers, sp)
		run, err := eng.StartRun(ws, StartRequest{StartLayer: "steuerer", Ticket: "Feature X"})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

		if final.HubView == nil {
			t.Fatalf("expected HubView on orchestrator run")
		}
		if final.HubView.HubLayerID != "steuerer" {
			t.Fatalf("expected HubLayerID=steuerer, got %q", final.HubView.HubLayerID)
		}
		if final.HubView.ParseWarning != "" {
			t.Fatalf("expected empty ParseWarning on valid JSON dispatch, got %q", final.HubView.ParseWarning)
		}
		if final.HubView.PlanRationale != "Nur Backend und Frontend benötigt" {
			t.Fatalf("unexpected PlanRationale: %q", final.HubView.PlanRationale)
		}
		if len(final.HubView.Nodes) != 5 {
			t.Fatalf("expected 5 hub view nodes, got %d", len(final.HubView.Nodes))
		}
		foundSkipReason := false
		for _, n := range final.HubView.Nodes {
			if n.ID == "ui-lib" && n.Status == string(StateSkipped) && n.SkippedReason == "Keine neuen Komponenten" {
				foundSkipReason = true
			}
		}
		if !foundSkipReason {
			t.Fatalf("expected ui-lib node with SkippedReason, got nodes: %+v", final.HubView.Nodes)
		}
		hasDispatch := false
		hasDirect := false
		for _, edge := range final.HubView.Edges {
			if edge.From == "steuerer" && edge.To == "backend" && edge.Kind == "dispatch" && edge.Status == "done" {
				hasDispatch = true
			}
			if edge.From == "frontend" && edge.To == "ui-lib" && edge.Kind == "direct" {
				hasDirect = true
			}
		}
		if !hasDispatch {
			t.Fatalf("expected dispatch edge steuerer->backend(done), got edges: %+v", final.HubView.Edges)
		}
		if !hasDirect {
			t.Fatalf("expected direct spoke edge frontend->zenit-ui, got edges: %+v", final.HubView.Edges)
		}
	})

	t.Run("InvalidSteuererOutputSetsParseWarningAndEmitsEventBusWarning", func(t *testing.T) {
		_, layers := makeSteuererHubTestLayers(t, "")
		for i := range layers {
			layers[i].RequireApproval = false
		}
		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				if layerID == "steuerer" {
					// Malformed / missing JSON dispatch block!
					return "Ich habe das Ticket gelesen und verteile es einfach mal ohne JSON.\nSTATUS: DONE\nSUMMARY: Alles starten.", nil
				}
				return "STATUS: DONE\nSUMMARY: ok", nil
			},
		}

		eng, ws, _, evBus, _ := newTestEngineWithProviders(t, layers, sp)
		run, err := eng.StartRun(ws, StartRequest{StartLayer: "steuerer", Ticket: "Broken JSON test"})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

		if final.HubView == nil || strings.TrimSpace(final.HubView.ParseWarning) == "" {
			t.Fatalf("expected non-empty HubView.ParseWarning on invalid JSON output, got %+v", final.HubView)
		}

		hist := evBus.History(ws.ID, 200)
		foundWarnEvent := false
		for _, ev := range hist {
			if ev.RunID == run.ID && ev.Data != nil {
				if w, ok := ev.Data["parseWarning"].(string); ok && w != "" {
					foundWarnEvent = true
					break
				}
			}
		}
		if !foundWarnEvent {
			t.Fatalf("expected EventBus warning event with parseWarning metadata")
		}
	})

	t.Run("QueuedMediationsAndParseWarningPersistAcrossRestart", func(t *testing.T) {
		_, layers := makeSteuererHubTestLayers(t, "")
		sp := &scriptedProvider{handler: func(string, int, providers.RunRequest) (string, error) { return "STATUS: DONE", nil }}
		eng1, ws, _, _, dataDir := newTestEngineWithProviders(t, layers, sp)

		now := time.Now().UTC().Truncate(time.Second)
		runID := "pipe-hubq0001"
		persistedRun := &PipelineRun{
			ID:          runID,
			WorkspaceID: ws.ID,
			Ticket:      "Queued mediation persistence test",
			StartLayer:  "steuerer",
			Status:      RunAwaitingApproval,
			MaxHops:     6,
			CreatedAt:   now.Add(-2 * time.Minute),
			UpdatedAt:   now,
			LayerOrder:  []string{"steuerer", "backend", "frontend", "daemon", "zenit-ui"},
			Layers: map[string]*LayerExecution{
				"steuerer": {LayerID: "steuerer", LayerName: "Hub Orchestrator (Steuerer)", Role: "orchestrator", Access: config.AccessReadOnly, Status: StateDone},
				"backend":  {LayerID: "backend", LayerName: "Backend", Role: "backend", Status: StateDone},
				"frontend": {LayerID: "frontend", LayerName: "Frontend", Role: "frontend", Status: StateWaitingUpstream},
				"daemon":   {LayerID: "daemon", LayerName: "Service Daemon", Role: "daemon", Status: StateWaitingUpstream},
				"zenit-ui": {LayerID: "zenit-ui", LayerName: "zenit-ui", Role: "ui-lib", Status: StateAwaitingApproval},
			},
			PendingApproval: &ApprovalRequest{
				ID:          "ap-1",
				FromLayer:   "frontend",
				TargetLayer: "zenit-ui",
				Request:     "Add badge",
				CreatedAt:   now,
			},
			History: []TransitionRecord{},
		}

		eng1.mu.Lock()
		rt := eng1.buildRestoredRuntime(persistedRun)
		rt.hubParseWarning = "Steuerer lieferte Fallback-Warnung"
		rt.pendingUpstreamQueue["steuerer"] = []queuedUpstreamRequest{
			{
				Frame: resumeFrame{
					CallerLayerID: "daemon",
					TargetLayerID: "steuerer",
					Request:       "Brauche neuen /api/v1/heartbeat Contract",
				},
				Context: LayerInputContext{
					FromLayer:       "daemon",
					UpstreamRequest: "Brauche neuen /api/v1/heartbeat Contract",
				},
			},
		}
		eng1.runs[runID] = rt
		eng1.SaveWorkspaceRunsLocked(ws.ID)
		eng1.mu.Unlock()
		eng1.FlushPersistence()

		// Simulate daemon restart with a brand-new Engine reading the same dataDir
		eng2, _ := newPersistenceTestEngine(t, dataDir)
		if err := eng2.LoadPersistedRuns(); err != nil {
			t.Fatalf("LoadPersistedRuns: %v", err)
		}

		reloaded, err := eng2.GetWorkspaceRun(ws.ID, runID)
		if err != nil {
			t.Fatalf("GetWorkspaceRun after restart: %v", err)
		}
		if reloaded.HubView == nil {
			t.Fatalf("expected HubView after restart")
		}
		if reloaded.HubView.ParseWarning != "Steuerer lieferte Fallback-Warnung" {
			t.Fatalf("expected ParseWarning to survive restart, got %q", reloaded.HubView.ParseWarning)
		}
		if len(reloaded.HubView.QueuedMediations) != 1 {
			t.Fatalf("expected 1 queued mediation after restart, got %+v", reloaded.HubView.QueuedMediations)
		}
		qm := reloaded.HubView.QueuedMediations[0]
		if qm.FromLayerID != "daemon" || qm.TargetLayerID != "steuerer" || !strings.Contains(qm.Request, "heartbeat") {
			t.Fatalf("unexpected queued mediation after restart: %+v", qm)
		}

		hasQueuedEdge := false
		for _, edge := range reloaded.HubView.Edges {
			if edge.From == "daemon" && edge.To == "steuerer" && edge.Kind == "mediation" && edge.Status == "queued" {
				hasQueuedEdge = true
			}
		}
		if !hasQueuedEdge {
			t.Fatalf("expected queued mediation edge in HubView after restart, got %+v", reloaded.HubView.Edges)
		}

		live, err := eng2.GetLiveSnapshot(ws.ID, runID)
		if err != nil {
			t.Fatalf("GetLiveSnapshot after restart: %v", err)
		}
		if live.HubView == nil || len(live.HubView.QueuedMediations) != 1 {
			t.Fatalf("expected live snapshot HubView to include queued mediation, got %+v", live.HubView)
		}
	})
}

// 3. RetryHookOnly re-runs only postHook without invoking any LLM and advances on success
func TestRetryHookOnlyWithoutInvokingLLM(t *testing.T) {
	backendDir := t.TempDir()
	frontendDir := t.TempDir()

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: " + layerID + " fertig", nil
		},
	}

	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: backendDir, Provider: "scripted", PostHook: "go test ./...", Triggers: []string{"frontend"}},
		{ID: "frontend", Name: "Frontend", Path: frontendDir, Provider: "scripted"},
	}

	eng, ws := newTestEngine(t, layers, sp)

	var hookMu sync.Mutex
	hookShouldPass := false
	hookRuns := 0
	var lastHookDir string
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		hookMu.Lock()
		defer hookMu.Unlock()
		hookRuns++
		lastHookDir = layerDir
		if !hookShouldPass {
			return "FAIL: flaky test", errors.New("exit status 1")
		}
		return "PASS: all green", nil
	})

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "Hook-only retry test", AutoRetry: false})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	failed := waitForRunStatus(t, eng, ws.ID, run.ID, RunFailed, 5*time.Second)
	if failed.Layers["backend"].Status != StateFailedHook {
		t.Fatalf("expected backend FAILED_HOOK, got %s", failed.Layers["backend"].Status)
	}

	// RetryHookOnly while hook still fails -> must NOT invoke LLM (autoRetry=false)
	if _, err := eng.RetryHookOnly(ws.ID, run.ID, "backend"); err != nil {
		t.Fatalf("RetryHookOnly (fail): %v", err)
	}
	failedAgain := waitForRunStatus(t, eng, ws.ID, run.ID, RunFailed, 5*time.Second)
	if failedAgain.Layers["backend"].Status != StateFailedHook {
		t.Fatalf("expected backend to stay FAILED_HOOK, got %s", failedAgain.Layers["backend"].Status)
	}

	sp.mu.Lock()
	backendCallsAfterFail := sp.calls["backend"]
	sp.mu.Unlock()
	if backendCallsAfterFail != 1 {
		t.Fatalf("RetryHookOnly must NOT invoke LLM on failure, got %d backend LLM calls", backendCallsAfterFail)
	}

	// Now fix the hook and invoke RetryHookOnly -> succeeds and triggers frontend without re-running backend LLM!
	hookMu.Lock()
	hookShouldPass = true
	hookMu.Unlock()

	if _, err := eng.RetryHookOnly(ws.ID, run.ID, "backend"); err != nil {
		t.Fatalf("RetryHookOnly (pass): %v", err)
	}
	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["backend"].Status != StateDone || final.Layers["backend"].HookStatus != "PASSED" {
		t.Fatalf("expected backend DONE + HookStatus PASSED, got status=%s hook=%s", final.Layers["backend"].Status, final.Layers["backend"].HookStatus)
	}
	if final.Layers["frontend"].Status != StateDone {
		t.Fatalf("expected downstream frontend DONE after RetryHookOnly succeeded, got %s", final.Layers["frontend"].Status)
	}

	sp.mu.Lock()
	backendCallsFinal := sp.calls["backend"]
	frontendCallsFinal := sp.calls["frontend"]
	sp.mu.Unlock()
	if backendCallsFinal != 1 {
		t.Fatalf("expected backend LLM to be invoked exactly once (never during RetryHookOnly), got %d", backendCallsFinal)
	}
	if frontendCallsFinal != 1 {
		t.Fatalf("expected frontend LLM to be invoked once after hook passed, got %d", frontendCallsFinal)
	}

	hookMu.Lock()
	if hookRuns != 3 || filepath.Clean(lastHookDir) != filepath.Clean(backendDir) {
		t.Fatalf("unexpected hook runs=%d dir=%q", hookRuns, lastHookDir)
	}
	hookMu.Unlock()
}

// 4. RetryWithOptions: LayerOnly, AllFailed, and Provider/Model/Effort overrides without mutating workspace config
func TestRetryWithOptionsLayerOnlyAllFailedAndOverrides(t *testing.T) {
	t.Run("LayerOnlyDoesNotRetriggerDoneDownstream", func(t *testing.T) {
		backendDir := t.TempDir()
		frontendDir := t.TempDir()

		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				return fmt.Sprintf("STATUS: DONE\nSUMMARY: %s call #%d", layerID, callNum), nil
			},
		}
		layers := []config.LayerConfig{
			{ID: "backend", Name: "Backend", Path: backendDir, Provider: "scripted", PostHook: "go test ./...", Triggers: []string{"frontend"}},
			{ID: "frontend", Name: "Frontend", Path: frontendDir, Provider: "scripted"},
		}
		eng, ws := newTestEngine(t, layers, sp)
		hookCalls := 0
		var hookMu sync.Mutex
		eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
			hookMu.Lock()
			hookCalls++
			hookMu.Unlock()
			return "ok", nil
		})

		run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "LayerOnly test"})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

		if _, err := eng.RetryWithOptions(ws.ID, run.ID, RetryOptions{
			LayerID:   "backend",
			Note:      "Tighten error handling",
			LayerOnly: true,
		}); err != nil {
			t.Fatalf("RetryWithOptions(LayerOnly): %v", err)
		}
		final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
		if final.Layers["backend"].RetryCount != 1 || final.Layers["backend"].Status != StateDone {
			t.Fatalf("expected backend retried and DONE, got %+v", final.Layers["backend"])
		}

		sp.mu.Lock()
		beCalls := sp.calls["backend"]
		feCalls := sp.calls["frontend"]
		sp.mu.Unlock()
		if beCalls != 2 {
			t.Fatalf("expected backend called twice, got %d", beCalls)
		}
		if feCalls != 1 {
			t.Fatalf("LayerOnly retry must NOT re-trigger already-DONE downstream frontend (got %d calls)", feCalls)
		}
		hookMu.Lock()
		if hookCalls != 2 {
			t.Fatalf("expected backend postHook to run on LayerOnly retry too, got %d hook calls", hookCalls)
		}
		hookMu.Unlock()
	})

	t.Run("AllFailedRetriesBothFailedAndFailedHookLayers", func(t *testing.T) {
		rootDir := t.TempDir()
		svcADir := t.TempDir()
		svcBDir := t.TempDir()

		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				if layerID == "svcA" && callNum == 1 {
					return "STATUS: FAILED\nREASON: initial failure in svcA", nil
				}
				return "STATUS: DONE\nSUMMARY: " + layerID + " ok", nil
			},
		}
		layers := []config.LayerConfig{
			{ID: "root", Name: "Root", Path: rootDir, Provider: "scripted", Triggers: []string{"svcA", "svcB"}},
			{ID: "svcA", Name: "Service A", Path: svcADir, Provider: "scripted"},
			{ID: "svcB", Name: "Service B", Path: svcBDir, Provider: "scripted", PostHook: "npm test"},
		}
		eng, ws := newTestEngine(t, layers, sp)

		var hookMu sync.Mutex
		svcBHookAttempts := 0
		eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
			hookMu.Lock()
			defer hookMu.Unlock()
			svcBHookAttempts++
			if svcBHookAttempts == 1 {
				return "lint failed", errors.New("exit status 1")
			}
			return "lint ok", nil
		})

		run, err := eng.StartRun(ws, StartRequest{StartLayer: "root", Ticket: "AllFailed retry test"})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		// Wait until both svcA (FAILED) and svcB (FAILED_HOOK) settle and run becomes FAILED.
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			cur, _ := eng.GetRun(run.ID)
			if cur != nil && cur.Status == RunFailed && len(cur.ActiveLayers) == 0 &&
				cur.Layers["svcA"].Status == StateFailed && cur.Layers["svcB"].Status == StateFailedHook {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		mid, _ := eng.GetRun(run.ID)
		if mid.Layers["svcA"].Status != StateFailed || mid.Layers["svcB"].Status != StateFailedHook {
			t.Fatalf("expected svcA=FAILED and svcB=FAILED_HOOK, got svcA=%s svcB=%s", mid.Layers["svcA"].Status, mid.Layers["svcB"].Status)
		}

		if _, err := eng.RetryWithOptions(ws.ID, run.ID, RetryOptions{AllFailed: true}); err != nil {
			t.Fatalf("RetryWithOptions(AllFailed): %v", err)
		}
		final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
		if final.Layers["svcA"].Status != StateDone || final.Layers["svcB"].Status != StateDone {
			t.Fatalf("expected svcA and svcB DONE after AllFailed retry, got svcA=%s svcB=%s", final.Layers["svcA"].Status, final.Layers["svcB"].Status)
		}

		sp.mu.Lock()
		rootCalls := sp.calls["root"]
		aCalls := sp.calls["svcA"]
		bCalls := sp.calls["svcB"]
		sp.mu.Unlock()
		if rootCalls != 1 || aCalls != 2 || bCalls != 2 {
			t.Fatalf("expected calls root=1 svcA=2 svcB=2, got root=%d svcA=%d svcB=%d", rootCalls, aCalls, bCalls)
		}
	})

	t.Run("ProviderModelEffortOverridesDoNotMutateWorkspaceConfig", func(t *testing.T) {
		backendDir := t.TempDir()
		primary := &usageScriptedProvider{
			id: "scripted",
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, *providers.UsageHint, error) {
				return "STATUS: FAILED\nREASON: primary model stuck", nil, nil
			},
		}
		alt := &usageScriptedProvider{
			id: "alt-provider",
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, *providers.UsageHint, error) {
				return "STATUS: DONE\nSUMMARY: solved by override model", nil, nil
			},
		}

		layers := []config.LayerConfig{
			{ID: "backend", Name: "Backend", Path: backendDir, Provider: "scripted", Model: "base-model", Effort: "medium"},
		}
		eng, ws, store, _, _ := newTestEngineWithProviders(t, layers, primary, alt)

		run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "Override test"})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		waitForRunStatus(t, eng, ws.ID, run.ID, RunFailed, 5*time.Second)

		if _, err := eng.RetryWithOptions(ws.ID, run.ID, RetryOptions{
			LayerID:  "backend",
			Provider: "alt-provider",
			Model:    "override-pro-v2",
			Effort:   "xhigh",
		}); err != nil {
			t.Fatalf("RetryWithOptions(overrides): %v", err)
		}
		final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

		le := final.Layers["backend"]
		if le.Provider != "alt-provider" || le.Model != "override-pro-v2" || le.Effort != "xhigh" {
			t.Fatalf("expected retry override applied to LayerExecution, got provider=%q model=%q effort=%q", le.Provider, le.Model, le.Effort)
		}

		alt.mu.Lock()
		altReqs := append([]providers.RunRequest(nil), alt.reqs["backend"]...)
		alt.mu.Unlock()
		if len(altReqs) != 1 || altReqs[0].Model != "override-pro-v2" || altReqs[0].Effort != "xhigh" {
			t.Fatalf("expected alt-provider to receive overridden model/effort, got %+v", altReqs)
		}

		// Workspace config in Store must remain completely unchanged
		storedWS, ok := store.GetWorkspace(ws.ID)
		if !ok || len(storedWS.Layers) != 1 {
			t.Fatalf("workspace missing from store")
		}
		origCfg := storedWS.Layers[0]
		if origCfg.Provider != "scripted" || origCfg.Model != "base-model" || origCfg.Effort != "medium" {
			t.Fatalf("workspace layer config must NOT be mutated by retry override, got %+v", origCfg)
		}
	})
}

// 5. CloneRun and DeleteRun (including refusing to delete active RUNNING runs)
func TestCloneRunAndDeleteRun(t *testing.T) {
	backendDir := t.TempDir()
	blockGate := make(chan struct{})
	startedSlow := make(chan struct{}, 1)

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if strings.Contains(req.Prompt, "SLOW_RUN_MARKER") {
				select {
				case startedSlow <- struct{}{}:
				default:
				}
				select {
				case <-blockGate:
				case <-time.After(3 * time.Second):
				}
			}
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}

	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: backendDir, Provider: "scripted"},
	}
	eng, ws, _, _, dataDir := newTestEngineWithProviders(t, layers, sp)

	useWT := false
	orig, err := eng.StartRun(ws, StartRequest{
		StartLayer:    "backend",
		Ticket:        "Original ticket",
		AutoRetry:     true,
		UseWorktrees:  &useWT,
		StrictOutcome: true,
		MaxCostUSD:    5.0,
		TimeoutSec:    180,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForRunStatus(t, eng, ws.ID, orig.ID, RunDone, 5*time.Second)

	cloned, err := eng.CloneRun(ws, orig.ID, StartRequest{
		Ticket: "Cloned ticket override",
	})
	if err != nil {
		t.Fatalf("CloneRun: %v", err)
	}
	if cloned.ID == orig.ID {
		t.Fatalf("expected cloned run to have a fresh run ID")
	}
	if cloned.Ticket != "Cloned ticket override" {
		t.Fatalf("expected overridden ticket, got %q", cloned.Ticket)
	}
	if cloned.StartLayer != orig.StartLayer || !cloned.AutoRetry || !cloned.StrictOutcome || cloned.MaxCostUSD != 5.0 || cloned.TimeoutSec != 180 {
		t.Fatalf("expected cloned run to inherit source settings, got %+v", cloned)
	}
	waitForRunStatus(t, eng, ws.ID, cloned.ID, RunDone, 5*time.Second)

	// Start a slow RUNNING pipeline and verify DeleteRun refuses it while active
	slow, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "SLOW_RUN_MARKER active run",
	})
	if err != nil {
		t.Fatalf("StartRun(slow): %v", err)
	}
	select {
	case <-startedSlow:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for slow run to start")
	}

	if err := eng.DeleteRun(ws.ID, slow.ID); err == nil {
		t.Fatalf("expected DeleteRun to refuse deleting an active RUNNING run")
	}

	close(blockGate)
	waitForRunStatus(t, eng, ws.ID, slow.ID, RunDone, 5*time.Second)

	// Now that slow run is terminal (DONE), DeleteRun must succeed and clean up artifacts + persistence
	if err := eng.DeleteRun(ws.ID, slow.ID); err != nil {
		t.Fatalf("DeleteRun(terminal): %v", err)
	}
	if _, exists := eng.GetRun(slow.ID); exists {
		t.Fatalf("deleted run still exists in engine memory")
	}
	artDir := filepath.Join(dataDir, "pipelines", "runs", sanitizeFileToken(slow.ID))
	if _, statErr := os.Stat(artDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected blackboard artifact dir %s to be deleted", artDir)
	}
}

// 6. Parallel ReviewRunWithOptions, CreateLinkedPRs DryRun + live Back-Links, and MergeRunWorktrees
func TestReviewOptionsPRDryRunBacklinksAndMergeRunWorktrees(t *testing.T) {
	backendRepo := initGitRepoForPipelineTest(t, "server.go", "package main\nfunc main() {}\n")
	frontendRepo := initGitRepoForPipelineTest(t, "app.ts", "export const v = 1;\n")

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "backend" {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "api.go"), []byte("package main\nfunc Health() string { return \"ok\" }\n"), 0o644); err != nil {
					return "", err
				}
				return "STATUS: DONE\nSUMMARY: Health endpoint added", nil
			}
			if layerID == "frontend" {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "health.ts"), []byte("export const health = true;\n"), 0o644); err != nil {
					return "", err
				}
				return "STATUS: DONE\nSUMMARY: Health badge added", nil
			}
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:               "backend",
			Name:             "Backend",
			Role:             "backend",
			Path:             backendRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			AutoBranchPrefix: "feat/dx-",
			Triggers:         []string{"frontend"},
		},
		{
			ID:               "frontend",
			Name:             "Frontend",
			Role:             "frontend",
			Path:             frontendRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			AutoBranchPrefix: "feat/dx-",
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	useWT := true
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:   "backend",
		Ticket:       "Add health check across backend and frontend",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 10*time.Second)

	// A. ReviewRunWithOptions: statOnly=true omits full Diff body; layerFilter restricts to one layer
	statRev, err := eng.ReviewRunWithOptions(context.Background(), ws.ID, run.ID, true, "")
	if err != nil {
		t.Fatalf("ReviewRunWithOptions(statOnly): %v", err)
	}
	if statRev.ChangedRepos != 2 || len(statRev.Layers) != 2 {
		t.Fatalf("expected 2 changed repos in statOnly review, got changed=%d layers=%d", statRev.ChangedRepos, len(statRev.Layers))
	}
	for _, lr := range statRev.Layers {
		if lr.Diff != "" {
			t.Fatalf("expected empty Diff in statOnly mode for %s, got %q", lr.LayerID, lr.Diff)
		}
		if !lr.HasChanges || len(lr.ChangedFiles) == 0 {
			t.Fatalf("expected HasChanges and ChangedFiles in statOnly mode for %s", lr.LayerID)
		}
	}

	filteredRev, err := eng.ReviewRunWithOptions(context.Background(), ws.ID, run.ID, false, "backend")
	if err != nil {
		t.Fatalf("ReviewRunWithOptions(layerFilter): %v", err)
	}
	if len(filteredRev.Layers) != 1 || filteredRev.Layers[0].LayerID != "backend" {
		t.Fatalf("expected only backend in filtered review, got %+v", filteredRev.Layers)
	}

	// B. CreateLinkedPRs with DryRun: true must NEVER invoke prCreator or mutate PRURL
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		t.Fatalf("prCreator must NOT be called during DryRun")
		return gitops.PRResult{}, nil
	})
	dryRes, err := eng.CreateLinkedPRs(context.Background(), ws.ID, run.ID, CreatePRsRequest{
		TitlePrefix: "DX",
		Draft:       true,
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("CreateLinkedPRs(DryRun): %v", err)
	}
	if !dryRes.DryRun {
		t.Fatalf("expected DryRun=true on result")
	}
	if len(dryRes.Preview) != 2 {
		t.Fatalf("expected 2 PRPreviewItems, got %d (%+v)", len(dryRes.Preview), dryRes.Preview)
	}
	if !strings.HasPrefix(dryRes.Preview[0].Title, "DX [Backend]") || !dryRes.Preview[0].Draft {
		t.Fatalf("unexpected dry-run preview[0]: %+v", dryRes.Preview[0])
	}
	if !strings.Contains(dryRes.Preview[0].Body, "frontend") {
		t.Fatalf("expected cross-repo planned link preview in body, got:\n%s", dryRes.Preview[0].Body)
	}
	curAfterDry, _ := eng.GetRun(run.ID)
	if curAfterDry.Layers["backend"].PRURL != "" || curAfterDry.Layers["frontend"].PRURL != "" {
		t.Fatalf("DryRun must not persist PRURLs on run layers")
	}

	// C. CreateLinkedPRs live mode + best-effort non-fatal back-link pass
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		if strings.Contains(title, "[Backend]") {
			return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, URL: "https://github.com/zenit/backend/pull/101", Created: true}, nil
		}
		return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, URL: "https://github.com/zenit/frontend/pull/202", Created: true}, nil
	})
	var backlinkMu sync.Mutex
	var backlinkedURLs []string
	var backlinkBodies []string
	eng.SetPRBacklinker(func(ctx context.Context, workDir, prURL, commentBody string) error {
		backlinkMu.Lock()
		backlinkedURLs = append(backlinkedURLs, prURL)
		backlinkBodies = append(backlinkBodies, commentBody)
		backlinkMu.Unlock()
		// Return an error to prove the back-link pass is strictly non-fatal!
		return errors.New("simulated non-fatal comment error")
	})

	livePRRes, err := eng.CreateLinkedPRs(context.Background(), ws.ID, run.ID, CreatePRsRequest{DryRun: false})
	if err != nil {
		t.Fatalf("CreateLinkedPRs(live): %v", err)
	}
	if livePRRes.DryRun || len(livePRRes.Results) != 2 {
		t.Fatalf("unexpected live PR result: %+v", livePRRes)
	}
	backlinkMu.Lock()
	if len(backlinkedURLs) != 1 || backlinkedURLs[0] != "https://github.com/zenit/backend/pull/101" {
		t.Fatalf("expected back-link comment on upstream backend PR, got %+v", backlinkedURLs)
	}
	if !strings.Contains(backlinkBodies[0], "https://github.com/zenit/frontend/pull/202") {
		t.Fatalf("expected back-link comment to reference downstream frontend PR, got:\n%s", backlinkBodies[0])
	}
	backlinkMu.Unlock()

	// D. MergeRunWorktrees merges both changed layer branches into their main repos and cleans up worktrees
	mergeResults, err := eng.MergeRunWorktrees(context.Background(), ws, run.ID, "no-ff", true)
	if err != nil {
		t.Fatalf("MergeRunWorktrees: %v", err)
	}
	if len(mergeResults) != 2 {
		t.Fatalf("expected 2 merge layer results, got %d", len(mergeResults))
	}
	for _, mr := range mergeResults {
		if !mr.Merged || mr.Error != "" || mr.CommitSHA == "" || !mr.WorktreeDeleted || !mr.BranchDeleted {
			t.Fatalf("expected clean merge + worktree/branch cleanup for %s, got %+v", mr.LayerID, mr)
		}
	}
	if _, err := os.Stat(filepath.Join(backendRepo, "api.go")); err != nil {
		t.Fatalf("expected api.go merged into backendRepo main branch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(frontendRepo, "health.ts")); err != nil {
		t.Fatalf("expected health.ts merged into frontendRepo main branch: %v", err)
	}
}
