package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

// usageProvider extends scriptedProvider with Usage emission and ctx-aware blocking.
type usageProvider struct {
	mu      sync.Mutex
	calls   map[string]int
	handler func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error
}

func (u *usageProvider) ID() string     { return "scripted" }
func (u *usageProvider) Name() string   { return "Usage Scripted Mock" }
func (u *usageProvider) Binary() string { return "scripted" }
func (u *usageProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: "scripted", Name: "Usage Scripted Mock", Found: true}
}
func (u *usageProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (u *usageProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventChat, Message: line}
}
func (u *usageProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	layerID := strings.TrimPrefix(req.AgentName, "pipeline:")
	u.mu.Lock()
	if u.calls == nil {
		u.calls = make(map[string]int)
	}
	u.calls[layerID]++
	callNum := u.calls[layerID]
	u.mu.Unlock()
	return u.handler(ctx, layerID, callNum, req, onLine)
}

func initPipelineGitRepo(t *testing.T, dir string) string {
	t.Helper()
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s: %v (%s)", args, dir, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init")
	runGit("config", "user.email", "test@zenit.local")
	runGit("config", "user.name", "Zenit Test")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package app\nfunc Hello() string { return \"hi\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "app.go")
	runGit("commit", "-m", "initial commit")
	return runGit("rev-parse", "--abbrev-ref", "HEAD")
}

func runPipelineGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v (%s)", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

// 1. Fan-In deadlock fix: downstream layer declared via DependsOn wakes even when a parent's Triggers omits it.
func TestFanInWakesChildDeclaredOnlyViaDependsOn(t *testing.T) {
	rootDir := t.TempDir()
	var mu sync.Mutex
	counts := map[string]int{}

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			counts[layerID]++
			mu.Unlock()
			if layerID == "ui" {
				time.Sleep(50 * time.Millisecond)
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " ok", nil
		},
	}

	layers := []config.LayerConfig{
		{ID: "gateway", Name: "Gateway", Path: rootDir, Provider: "scripted", Triggers: []string{"api", "ui"}},
		{ID: "api", Name: "API", Path: rootDir, Provider: "scripted", Triggers: []string{"web"}},
		// Notice ui does NOT explicitly list "web" in Triggers — only web.DependsOn references "ui"!
		{ID: "ui", Name: "UI", Path: rootDir, Provider: "scripted"},
		{ID: "web", Name: "Web", Path: rootDir, Provider: "scripted", DependsOn: []string{"api", "ui"}},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "gateway",
		Ticket:     "Verify DependsOn-only fan-in wakeup",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	done := waitForStatus(t, eng, run.ID, RunDone)
	if done.Layers["web"].Status != StateDone {
		t.Fatalf("expected web to reach StateDone, got %s", done.Layers["web"].Status)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["web"] != 1 {
		t.Fatalf("expected web to execute exactly once, ran %d times", counts["web"])
	}
}

//  2. Diamond DAG with TriggerOnlyOnContractChange skip propagation:
//     (a) Partial skip: B skipped while A completes -> join wakes and runs!
//     (b) Full skip: both B1 and B2 skipped -> join is skipped and run finishes cleanly without deadlock!
func TestDiamondContractSkipPropagationNoDeadlock(t *testing.T) {
	t.Run("partial skip wakes diamond join", func(t *testing.T) {
		rootDir := t.TempDir()
		var mu sync.Mutex
		ran := map[string]int{}

		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				mu.Lock()
				ran[layerID]++
				mu.Unlock()
				if layerID == "c" {
					time.Sleep(40 * time.Millisecond)
				}
				return "STATUS: DONE\nSUMMARY: " + layerID + " done", nil
			},
		}

		// Diamond DAG:
		//   root -> [a, c]
		//   a (TriggerOnlyOnContractChange: true, no contract change!) -> skips b -> join
		//   c -> join
		//   join (DependsOn: [b, c]) MUST still wake after b is skipped and c finishes!
		layers := []config.LayerConfig{
			{ID: "root", Name: "Root", Path: rootDir, Provider: "scripted", Triggers: []string{"a", "c"}},
			{ID: "a", Name: "Upstream A", Path: rootDir, Provider: "scripted", TriggerOnlyOnContractChange: true, Triggers: []string{"b"}},
			{ID: "b", Name: "Skipped B", Path: rootDir, Provider: "scripted", Triggers: []string{"join"}},
			{ID: "c", Name: "Branch C", Path: rootDir, Provider: "scripted", Triggers: []string{"join"}},
			{ID: "join", Name: "Join", Path: rootDir, Provider: "scripted", DependsOn: []string{"b", "c"}},
		}

		eng, ws := newTestEngine(t, layers, sp)
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer: "root",
			Ticket:     "Diamond partial skip test",
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}

		done := waitForStatus(t, eng, run.ID, RunDone)
		if done.Layers["b"].Status != StateSkipped {
			t.Fatalf("expected b to be SKIPPED, got %s", done.Layers["b"].Status)
		}
		if done.Layers["join"].Status != StateDone {
			t.Fatalf("expected join to wake after b skipped and c completed, got %s", done.Layers["join"].Status)
		}
		mu.Lock()
		defer mu.Unlock()
		if ran["join"] != 1 || ran["b"] != 0 {
			t.Fatalf("expected join=1 b=0, got %+v", ran)
		}
	})

	t.Run("all parents skipped skips diamond join cleanly", func(t *testing.T) {
		rootDir := t.TempDir()
		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				return "STATUS: DONE\nSUMMARY: ok", nil
			},
		}

		// root -> [a1, a2]; both a1 and a2 have TriggerOnlyOnContractChange: true (no contract change)
		// -> b1 and b2 are skipped -> join (DependsOn: [b1, b2]) MUST also be skipped cleanly without hanging!
		layers := []config.LayerConfig{
			{ID: "root", Name: "Root", Path: rootDir, Provider: "scripted", Triggers: []string{"a1", "a2"}},
			{ID: "a1", Name: "A1", Path: rootDir, Provider: "scripted", TriggerOnlyOnContractChange: true, Triggers: []string{"b1"}},
			{ID: "a2", Name: "A2", Path: rootDir, Provider: "scripted", TriggerOnlyOnContractChange: true, Triggers: []string{"b2"}},
			{ID: "b1", Name: "B1", Path: rootDir, Provider: "scripted", Triggers: []string{"join"}},
			{ID: "b2", Name: "B2", Path: rootDir, Provider: "scripted", Triggers: []string{"join"}},
			{ID: "join", Name: "Join", Path: rootDir, Provider: "scripted", DependsOn: []string{"b1", "b2"}},
		}

		eng, ws := newTestEngine(t, layers, sp)
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer: "root",
			Ticket:     "Diamond all-parents skipped test",
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}

		done := waitForStatus(t, eng, run.ID, RunDone)
		for _, id := range []string{"b1", "b2", "join"} {
			if done.Layers[id].Status != StateSkipped {
				t.Fatalf("expected layer %s to be SKIPPED, got %s", id, done.Layers[id].Status)
			}
		}
	})
}

// 3. Mid-loop MaxHops abort in handleDone must NOT leak rt.activeCount when an earlier sibling was in the loop.
func TestMidLoopMaxHopsAbortDoesNotLeakActiveCount(t *testing.T) {
	rootDir := t.TempDir()
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: " + layerID, nil
		},
	}

	// b triggers [fresh, a], a triggers [b]; MaxHops=1 on start layer b.
	// When b runs a second time and tries to trigger [fresh, a], `fresh`/`a` trips MaxHops (>1)
	// verifying 3-pass validation avoids any mid-loop activeCount leak!
	layers := []config.LayerConfig{
		{ID: "b", Name: "B", Path: rootDir, Provider: "scripted", MaxHops: 1, Triggers: []string{"fresh", "a"}},
		{ID: "fresh", Name: "Fresh", Path: rootDir, Provider: "scripted", MaxHops: 1},
		{ID: "a", Name: "A", Path: rootDir, Provider: "scripted", MaxHops: 1, Triggers: []string{"b"}},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "b",
		Ticket:     "Test mid-loop MaxHops no activeCount leak",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	aborted := waitForStatus(t, eng, run.ID, RunAborted)
	if !strings.Contains(strings.ToLower(aborted.AbortReason), "maxhops") {
		t.Fatalf("expected AbortReason mentioning maxHops, got %q", aborted.AbortReason)
	}

	// Verify activeCount returned cleanly to 0 (no leak!).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		eng.mu.RLock()
		rt := eng.runs[run.ID]
		active := -1
		if rt != nil {
			active = rt.activeCount
		}
		eng.mu.RUnlock()
		if active == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	eng.mu.RLock()
	active := eng.runs[run.ID].activeCount
	eng.mu.RUnlock()
	if active != 0 {
		t.Fatalf("rt.activeCount leaked on mid-loop MaxHops abort: got %d, want 0", active)
	}
}

//  4. onWorkerExit deadlock detection: when activeCount drops to 0 and a layer remains in
//     StateWaitingUpstream with unsatisfied parents, fail fast instead of hanging in RunRunning forever.
func TestOnWorkerExitDetectsUnsatisfiedWaitingUpstreamDeadlock(t *testing.T) {
	rootDir := t.TempDir()
	layers := []config.LayerConfig{
		{ID: "a", Name: "A", Path: rootDir, Provider: "scripted", Triggers: []string{"join"}},
		{ID: "missing", Name: "Missing", Path: rootDir, Provider: "scripted"},
		{ID: "join", Name: "Join", Path: rootDir, Provider: "scripted", DependsOn: []string{"a", "missing"}},
	}

	eng, ws := newTestEngine(t, layers, &scriptedProvider{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deadRunID := "pipe-deadlock-check"
	deadRT := &runRuntime{
		run: &PipelineRun{
			ID:          deadRunID,
			WorkspaceID: ws.ID,
			Ticket:      "Deadlock detection test",
			StartLayer:  "a",
			Status:      RunRunning,
			LayerOrder:  []string{"a", "missing", "join"},
			Layers: map[string]*LayerExecution{
				"a":       {LayerID: "a", Status: StateDone},
				"missing": {LayerID: "missing", Status: StateIdle},
				"join":    {LayerID: "join", Status: StateWaitingUpstream},
			},
		},
		workspace:       ws,
		layerConfigs:    map[string]config.LayerConfig{"a": layers[0], "missing": layers[1], "join": layers[2]},
		pendingInputs:   map[string][]UpstreamArtifact{"join": {{FromLayer: "a", Summary: "done"}}},
		expectedParents: map[string][]string{"join": {"a", "missing"}},
		ctx:             ctx,
		cancel:          cancel,
		activeCount:     1, // drops to 0 inside onWorkerExit
	}
	eng.mu.Lock()
	eng.runs[deadRunID] = deadRT
	eng.mu.Unlock()

	eng.onWorkerExit(deadRT, "a")

	got, ok := eng.GetRun(deadRunID)
	if !ok {
		t.Fatal("deadlocked run missing")
	}
	if got.Status != RunFailed {
		t.Fatalf("expected deadlock detection to transition run to RunFailed, got %s", got.Status)
	}
	if got.Layers["join"].Status != StateFailed || !strings.Contains(got.Layers["join"].LastError, "Deadlock") {
		t.Fatalf("expected join layer to fail with deadlock message, got status=%s err=%q", got.Layers["join"].Status, got.Layers["join"].LastError)
	}
}

// 5. Abort during StatePlanning and AbortAllActive() cleanly abort and persist.
func TestAbortDuringPlanningAndAbortAllActive(t *testing.T) {
	wsDir := t.TempDir()
	planStarted := make(chan struct{})
	planCanceled := make(chan struct{})

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if req.Mode == "orchestrator" {
				close(planStarted)
				<-ctx.Done()
				close(planCanceled)
				return ctx.Err()
			}
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: wsDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = wsDir

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Abort during orchestrator planning",
		AutoPlan:   true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	select {
	case <-planStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("planner did not start")
	}

	snap, ok := eng.GetRun(run.ID)
	if !ok || snap.Layers["backend"].Status != StatePlanning {
		t.Fatalf("expected backend in StatePlanning during AutoPlan, got %+v", snap)
	}

	abortedCount := eng.AbortAllActive()
	if abortedCount != 1 {
		t.Fatalf("AbortAllActive() = %d, want 1", abortedCount)
	}

	select {
	case <-planCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("planner context was not canceled by AbortAllActive")
	}

	after := waitForStatus(t, eng, run.ID, RunAborted)
	if after.Layers["backend"].Status != StateAborted {
		t.Fatalf("expected backend layer StateAborted after aborting StatePlanning, got %s", after.Layers["backend"].Status)
	}
}

// 6. Process-group isolation kills background child processes holding pipes open when canceled.
func TestProcessGroupIsolationCancelsBackgroundChildProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell background sleep test is Unix-specific")
	}
	dir := t.TempDir()

	// Test runStreamingHook
	ctx1, cancel1 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel1()
	start1 := time.Now()
	_, err1 := runStreamingHook(ctx1, dir, "sleep 30 & wait", nil)
	elapsed1 := time.Since(start1)
	if err1 == nil {
		t.Fatal("expected runStreamingHook to fail on timeout")
	}
	if elapsed1 > 4*time.Second {
		t.Fatalf("runStreamingHook hung waiting on orphaned child process: elapsed=%v", elapsed1)
	}

	// Test defaultHookRunner
	ctx2, cancel2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel2()
	start2 := time.Now()
	_, err2 := defaultHookRunner(ctx2, dir, "sleep 30 & wait")
	elapsed2 := time.Since(start2)
	if err2 == nil {
		t.Fatal("expected defaultHookRunner to fail on timeout")
	}
	if elapsed2 > 4*time.Second {
		t.Fatalf("defaultHookRunner hung waiting on orphaned child process: elapsed=%v", elapsed2)
	}
}

//  7. Verifier CHANGES_REQUESTED enforces RunBlocked / StateNeedsReview, receives committed diffs & worktree info,
//     runs single-layer verifier in active worktree, and accumulates planner + layer + verifier costs.
func TestVerifierChangesRequestedBlocksRunReceivesDiffAndTracksCost(t *testing.T) {
	repoDir := t.TempDir()
	_ = initPipelineGitRepo(t, repoDir)
	if _, err := config.SetupHarness(repoDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	runPipelineGit(t, repoDir, "add", "-A")
	runPipelineGit(t, repoDir, "commit", "-m", "chore: harness")

	var mu sync.Mutex
	var layerWorkDir string
	var verifierPrompt string
	var verifierWorkDir string

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			switch req.Mode {
			case "orchestrator":
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   `{"rationale":"Plan backend","tasks":{"backend":{"subtaskPrompt":"Add widget.go"}}}`,
					Usage:     &providers.UsageHint{Model: "claude-sonnet-4-6", InputTokens: 500, OutputTokens: 200, CostUSD: 0.02},
				})
				return nil
			case "verifier":
				mu.Lock()
				verifierPrompt = req.Prompt
				verifierWorkDir = req.WorkspacePath
				mu.Unlock()
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "VERDICT: CHANGES_REQUESTED\nMissing nil-check in NewWidget()",
					Usage:     &providers.UsageHint{Model: "claude-sonnet-4-6", InputTokens: 800, OutputTokens: 150, CostUSD: 0.03},
				})
				return nil
			default:
				mu.Lock()
				layerWorkDir = req.WorkspacePath
				mu.Unlock()
				// Write and COMMIT a change inside the worktree so verifier inspects committed diff!
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "widget.go"), []byte("package app\nfunc NewWidget() string { return \"widget_v1\" }\n"), 0o644); err != nil {
					return err
				}
				runPipelineGit(t, req.WorkspacePath, "add", "widget.go")
				runPipelineGit(t, req.WorkspacePath, "commit", "-m", "feat: add widget")
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "STATUS: DONE\nSUMMARY: Added widget.go",
					Usage:     &providers.UsageHint{Model: "claude-sonnet-4-6", InputTokens: 1000, OutputTokens: 400, CostUSD: 0.05},
				})
				return nil
			}
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = repoDir

	var lifecycleStatuses []RunStatus
	var lcMu sync.Mutex
	eng.SetRunLifecycleCallback(func(r *PipelineRun) {
		lcMu.Lock()
		lifecycleStatuses = append(lifecycleStatuses, r.Status)
		lcMu.Unlock()
	})

	useWT := true
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:     "backend",
		Ticket:         "Implement NewWidget with verification",
		AutoPlan:       true,
		EnableVerifier: true,
		UseWorktrees:   &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	t.Cleanup(func() {
		_, _ = eng.CleanupWorktrees(context.Background(), ws.ID, run.ID)
	})

	if blocked.Layers["backend"].Status != StateNeedsReview {
		t.Fatalf("expected backend layer StateNeedsReview on CHANGES_REQUESTED, got %s", blocked.Layers["backend"].Status)
	}
	if !strings.Contains(blocked.BlockedReason, "Missing nil-check") {
		t.Fatalf("expected BlockedReason to contain verifier finding, got %q", blocked.BlockedReason)
	}
	if blocked.BlockedLayers["backend"] == "" {
		t.Fatalf("expected BlockedLayers[backend] to be populated, got %+v", blocked.BlockedLayers)
	}
	if blocked.Synthesis == nil || blocked.Synthesis.Verdict != "CHANGES_REQUESTED" {
		t.Fatalf("expected Synthesis.Verdict=CHANGES_REQUESTED, got %+v", blocked.Synthesis)
	}
	// Planner (0.02) + Layer (0.05) + Verifier (0.03) = 0.10
	if blocked.RunCostUSD < 0.095 || blocked.RunCostUSD > 0.105 {
		t.Fatalf("expected accumulated RunCostUSD ~0.10 (planner+layer+verifier), got %.4f", blocked.RunCostUSD)
	}

	mu.Lock()
	if layerWorkDir == "" || filepath.Clean(layerWorkDir) == filepath.Clean(repoDir) {
		t.Errorf("expected backend layer to run in an isolated worktree, got %q", layerWorkDir)
	}
	if filepath.Clean(verifierWorkDir) != filepath.Clean(layerWorkDir) {
		t.Errorf("expected single-layer verifier to run in active layer worktree %q, got %q", layerWorkDir, verifierWorkDir)
	}
	if !strings.Contains(verifierPrompt, "widget.go") || !strings.Contains(verifierPrompt, "NewWidget") {
		t.Errorf("expected verifier prompt to contain committed diff of widget.go, got:\n%s", verifierPrompt)
	}
	mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	foundBlockedCB := false
	for time.Now().Before(deadline) {
		lcMu.Lock()
		for _, st := range lifecycleStatuses {
			if st == RunBlocked {
				foundBlockedCB = true
				break
			}
		}
		lcMu.Unlock()
		if foundBlockedCB {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !foundBlockedCB {
		lcMu.Lock()
		got := append([]RunStatus(nil), lifecycleStatuses...)
		lcMu.Unlock()
		t.Errorf("expected lifecycle callback to receive RunBlocked, got %v", got)
	}
}

// 8. Mid-run MaxCostUSD enforcement stops pipeline when streaming cost exceeds budget.
func TestMidRunMaxCostUSDStopsPipeline(t *testing.T) {
	wsDir := t.TempDir()
	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "working...",
				Usage:     &providers.UsageHint{Model: "claude-sonnet-4-6", InputTokens: 5000, OutputTokens: 2000, CostUSD: 0.25},
			})
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
				return nil
			}
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: wsDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Exceed mid-run MaxCostUSD",
		MaxCostUSD: 0.10,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	if blocked.RunCostUSD < 0.20 {
		t.Fatalf("expected recorded RunCostUSD >= 0.20, got %.4f", blocked.RunCostUSD)
	}
	errLow := strings.ToLower(blocked.BlockedReason)
	if !strings.Contains(errLow, "budget") && !strings.Contains(errLow, "cost") && !strings.Contains(errLow, "kosten") {
		t.Fatalf("expected cost/budget BlockedReason, got %q", blocked.BlockedReason)
	}
}

// 9. Committed diff-gate catches secrets and protected files EVEN AFTER `git commit`!
func TestCommittedDiffGateCatchesCommittedSecret(t *testing.T) {
	repoDir := t.TempDir()
	baseBranch := initPipelineGitRepo(t, repoDir)
	runPipelineGit(t, repoDir, "checkout", "-b", "feat/secret-leak")

	// Write .env with a leaked OpenAI key AND commit it so working tree is 100% clean.
	if err := os.WriteFile(filepath.Join(repoDir, ".env"), []byte("OPENAI_API_KEY=sk-proj-1234567890abcdefghijklmnopqrstuvwxyz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, repoDir, "add", "-f", ".env")
	runPipelineGit(t, repoDir, "commit", "-m", "chore: commit .env")

	safe, findings := runLayerDiffGate(context.Background(), repoDir, "Backend", baseBranch)
	if safe || len(findings) == 0 {
		t.Fatalf("expected committed .env secret to fail runLayerDiffGate, got safe=%v findings=%+v", safe, findings)
	}
}

// 10. Persistence round-trip for PendingContext, RunCostUSD, PendingApprovals, BlockedLayers + parallel HITL non-overwrite.
func TestPersistenceRoundTripAndParallelFanOutApprovals(t *testing.T) {
	t.Run("persistence round-trip", func(t *testing.T) {
		dataDir := t.TempDir()
		wsDir := t.TempDir()

		eng1, store1 := newPersistenceTestEngine(t, dataDir)
		ws, err := store1.AddWorkspace("PersistHardening", wsDir, "Core", "scripted")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = store1.SetLayers(ws.ID, []config.LayerConfig{
			{ID: "api", Name: "API", Path: wsDir, Provider: "scripted"},
			{ID: "ui", Name: "UI", Path: wsDir, Provider: "scripted"},
		})
		ws, _ = store1.GetWorkspace(ws.ID)

		now := time.Now().UTC().Truncate(time.Second)
		run := &PipelineRun{
			ID:          "pipe-persist-hardening",
			WorkspaceID: ws.ID,
			Ticket:      "Round-trip persistence fields",
			StartLayer:  "api",
			Status:      RunAwaitingApproval,
			RunCostUSD:  1.425,
			CreatedAt:   now,
			UpdatedAt:   now,
			LayerOrder:  []string{"api", "ui"},
			Layers: map[string]*LayerExecution{
				"api": {LayerID: "api", Status: StateAwaitingApproval},
				"ui":  {LayerID: "ui", Status: StateBlocked},
			},
			PendingApprovals: map[string]*PendingApproval{
				"api": {ID: "apr-1", FromLayer: "root", TargetLayer: "api", Request: "Approve API", CreatedAt: now},
				"ui":  {ID: "apr-2", FromLayer: "root", TargetLayer: "ui", Request: "Approve UI", CreatedAt: now},
			},
			BlockedLayers: map[string]string{
				"api": "Need API key format",
				"ui":  "Need color token",
			},
			PendingContext: map[string]LayerInputContext{
				"api": {FromLayer: "root", ContractSummary: "GET /v2/items", UpstreamRequest: "Build items API"},
			},
		}
		eng1.mu.Lock()
		eng1.runs[run.ID] = eng1.buildRestoredRuntime(run)
		eng1.SaveWorkspaceRunsLocked(ws.ID)
		eng1.mu.Unlock()
		eng1.FlushPersistence()

		eng2, _ := newPersistenceTestEngine(t, dataDir)
		if err := eng2.LoadPersistedRuns(); err != nil {
			t.Fatalf("LoadPersistedRuns: %v", err)
		}
		got, ok := eng2.GetRun(run.ID)
		if !ok {
			t.Fatal("reloaded run missing")
		}
		if got.RunCostUSD != 1.425 {
			t.Errorf("RunCostUSD = %.4f, want 1.425", got.RunCostUSD)
		}
		if len(got.PendingApprovals) != 2 || got.PendingApprovals["api"] == nil || got.PendingApprovals["ui"] == nil {
			t.Errorf("PendingApprovals did not round-trip: %+v", got.PendingApprovals)
		}
		if len(got.BlockedLayers) != 2 || got.BlockedLayers["api"] != "Need API key format" || got.BlockedLayers["ui"] != "Need color token" {
			t.Errorf("BlockedLayers did not round-trip: %+v", got.BlockedLayers)
		}
		if ctxAPI, ok := got.PendingContext["api"]; !ok || ctxAPI.ContractSummary != "GET /v2/items" {
			t.Errorf("PendingContext did not round-trip: %+v", got.PendingContext)
		}
	})

	t.Run("parallel fan-out approvals do not overwrite each other", func(t *testing.T) {
		rootDir := t.TempDir()
		sp := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				switch layerID {
				case "api":
					if callNum == 1 {
						return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: core-a\nREQUEST: Add auth helper", nil
					}
					return "STATUS: DONE\nSUMMARY: api done", nil
				case "ui":
					if callNum == 1 {
						return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: core-b\nREQUEST: Add button token", nil
					}
					return "STATUS: DONE\nSUMMARY: ui done", nil
				default:
					return "STATUS: DONE\nSUMMARY: " + layerID + " done", nil
				}
			},
		}

		layers := []config.LayerConfig{
			{ID: "root", Name: "Root", Path: rootDir, Provider: "scripted", Triggers: []string{"api", "ui"}},
			{ID: "api", Name: "API", Path: rootDir, Provider: "scripted", CanRequest: []string{"core-a"}},
			{ID: "ui", Name: "UI", Path: rootDir, Provider: "scripted", CanRequest: []string{"core-b"}},
			{ID: "core-a", Name: "Core A", Path: rootDir, Provider: "scripted", RequireApproval: true},
			{ID: "core-b", Name: "Core B", Path: rootDir, Provider: "scripted", RequireApproval: true},
		}

		eng, ws := newTestEngine(t, layers, sp)
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer: "root",
			Ticket:     "Parallel fan-out approval test",
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}

		// Wait until BOTH parallel upstream approvals are simultaneously recorded!
		deadline := time.Now().Add(3 * time.Second)
		var waiting *PipelineRun
		for time.Now().Before(deadline) {
			if cur, ok := eng.GetRun(run.ID); ok && cur.Status == RunAwaitingApproval && len(cur.PendingApprovals) == 2 {
				waiting = cur
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if waiting == nil {
			cur, _ := eng.GetRun(run.ID)
			t.Fatalf("expected BOTH core-a and core-b in PendingApprovals simultaneously, got %+v", cur)
		}
		if waiting.PendingApprovals["core-a"] == nil || waiting.PendingApprovals["core-b"] == nil {
			t.Fatalf("expected core-a and core-b entries in PendingApprovals, got %+v", waiting.PendingApprovals)
		}

		// Approve each independently using ApproveLayer
		if _, err := eng.ApproveLayer(ws.ID, run.ID, "core-a", true, "LGTM core-a"); err != nil {
			t.Fatalf("ApproveLayer core-a: %v", err)
		}
		if _, err := eng.ApproveLayer(ws.ID, run.ID, "core-b", true, "LGTM core-b"); err != nil {
			t.Fatalf("ApproveLayer core-b: %v", err)
		}

		done := waitForStatus(t, eng, run.ID, RunDone)
		if done.Layers["api"].Status != StateDone || done.Layers["ui"].Status != StateDone {
			t.Fatalf("expected both api and ui StateDone after independent approvals, got api=%s ui=%s",
				done.Layers["api"].Status, done.Layers["ui"].Status)
		}
	})
}

// 11. RetryWithNote and SkipFailedHook refuse to launch duplicate concurrent workers on already-active layers.
func TestRetryWithNoteAndSkipFailedHookGuardActiveLayer(t *testing.T) {
	wsDir := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			calls.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE"})
				return nil
			}
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: wsDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Guard active layer from duplicate workers",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not start")
	}

	if _, err := eng.RetryWithNote(ws.ID, run.ID, "backend", "duplicate retry"); err == nil {
		t.Fatal("expected RetryWithNote to reject already-active layer")
	}
	if _, err := eng.SkipFailedHook(ws.ID, run.ID, "backend"); err == nil {
		t.Fatal("expected SkipFailedHook to reject already-active layer")
	}

	close(release)
	_ = waitForStatus(t, eng, run.ID, RunDone)
	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 provider call (no duplicate concurrent worker), got %d", calls.Load())
	}
}

// 12. Tightened isTransientProviderError, router EscalateOnRetry=false, UTF-8 outcome truncation, and bounded e.runs eviction.
func TestTransientFilterRouterEscalateFalseUTF8AndRunEviction(t *testing.T) {
	// (a) Tightened isTransientProviderError
	if isTransientProviderError(errors.New("exit status 1"), "FAIL: TestRateLimiter expected status 429 got 200") {
		t.Fatal("test stdout mentioning bare 429 MUST NOT trigger transient provider retry")
	}
	if !isTransientProviderError(errors.New("exit status 1"), "APIError: HTTP 429 Too Many Requests") {
		t.Fatal("real HTTP 429 API error must still be classified as transient")
	}
	if !isTransientProviderError(errors.New("overloaded_error"), "") {
		t.Fatal("overloaded_error must be classified as transient")
	}

	// (b) Router respects EscalateOnRetry == false when HasFrontmatter == true
	layer := config.LayerConfig{Role: "frontend"}
	specNoEsc := &config.SubagentSpec{
		ID:              "fast-builder",
		Tier:            config.TierBuilder,
		HasFrontmatter:  true,
		EscalateOnRetry: false,
	}
	m0, e0, _ := ResolveExecutionModelWithSpec(layer, specNoEsc, "claude-code", 0)
	m1, e1, _ := ResolveExecutionModelWithSpec(layer, specNoEsc, "claude-code", 2)
	if m0 != m1 || e0 != e1 {
		t.Fatalf("expected EscalateOnRetry=false to prevent escalation on retry: retry0=(%s,%s) retry2=(%s,%s)", m0, e0, m1, e1)
	}

	specEsc := &config.SubagentSpec{
		ID:              "escalating-builder",
		Tier:            config.TierBuilder,
		HasFrontmatter:  true,
		EscalateOnRetry: true,
	}
	me0, _, _ := ResolveExecutionModelWithSpec(layer, specEsc, "claude-code", 0)
	me1, _, _ := ResolveExecutionModelWithSpec(layer, specEsc, "claude-code", 2)
	if me0 == me1 {
		t.Fatalf("expected EscalateOnRetry=true to escalate on retry, stayed at %s", me0)
	}

	// (c) UTF-8 safe truncation in ParseOutcome
	longUTF8 := "STATUS: DONE\nSUMMARY: " + strings.Repeat("ÄÖÜ🚀", 250) + "\n" + strings.Repeat("日本語テスト🔥", 400)
	outcome := ParseOutcome(t.TempDir(), "backend", longUTF8)
	if !utf8.ValidString(outcome.Summary) {
		t.Fatal("ParseOutcome.Summary is not valid UTF-8")
	}
	if !utf8.ValidString(outcome.Reason) {
		t.Fatal("ParseOutcome.Reason is not valid UTF-8")
	}

	// (d) Bounded in-memory e.runs eviction (> 200 finished runs)
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted"},
	}, &scriptedProvider{})
	now := time.Now().UTC()
	eng.mu.Lock()
	for i := 0; i < 225; i++ {
		id := fmt.Sprintf("pipe-evict-%03d", i)
		eng.runs[id] = &runRuntime{
			run: &PipelineRun{
				ID:          id,
				WorkspaceID: ws.ID,
				Status:      RunDone,
				UpdatedAt:   now.Add(-time.Duration(i) * time.Minute),
			},
		}
	}
	// Also keep 1 active run — must NEVER be evicted!
	eng.runs["pipe-active-keep"] = &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-active-keep",
			WorkspaceID: ws.ID,
			Status:      RunRunning,
			UpdatedAt:   now.Add(-999 * time.Hour),
		},
	}
	eng.pruneInMemoryRunsLocked()
	total := len(eng.runs)
	_, activeKept := eng.runs["pipe-active-keep"]
	eng.mu.Unlock()

	if !activeKept {
		t.Fatal("active running pipeline was erroneously evicted")
	}
	if total > maxInMemoryRuns+1 {
		t.Fatalf("expected finished runs bounded to <= %d (+1 active), got %d", maxInMemoryRuns, total)
	}
}
