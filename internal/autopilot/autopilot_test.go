package autopilot

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type mockProvider struct {
	mu      sync.Mutex
	handler func(req providers.RunRequest) (string, error)
}

func (m *mockProvider) ID() string     { return "mock" }
func (m *mockProvider) Name() string   { return "Mock Provider" }
func (m *mockProvider) Binary() string { return "mock" }
func (m *mockProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: "mock", Name: "Mock Provider", Found: true}
}
func (m *mockProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (m *mockProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventChat, Message: line}
}
func (m *mockProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	m.mu.Lock()
	h := m.handler
	m.mu.Unlock()
	if h == nil {
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: `ZENIT_OUTCOME: {"status":"DONE","summary":"ok"}`})
		return nil
	}
	out, err := h(req)
	if out != "" {
		for _, line := range strings.Split(out, "\n") {
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: line})
		}
	}
	return err
}

func setupTestEnv(t *testing.T, layers []config.LayerConfig, mp *mockProvider) (*Engine, config.Workspace, *tasks.Store, *pipeline.Engine, *bus.Bus) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	wsStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := wsStore.AddWorkspace("AutopilotTestWS", wsDir, "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if len(layers) > 0 {
		for i := range layers {
			if layers[i].Path == "" {
				layers[i].Path = wsDir
			}
			if layers[i].Provider == "" {
				layers[i].Provider = "mock"
			}
		}
		if _, err := wsStore.SetLayers(ws.ID, layers); err != nil {
			t.Fatalf("SetLayers: %v", err)
		}
		ws, _ = wsStore.GetWorkspace(ws.ID)
	}

	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("telemetry.NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, wsStore)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	if mp == nil {
		mp = &mockProvider{}
	}
	reg.Register(mp)

	pipeEng := pipeline.NewEngine(evBus, reg, wsStore, tracker, guardian)
	t.Cleanup(pipeEng.FlushPersistence)
	pipeEng.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix, Created: true}, nil
	})
	pipeEng.SetWorktreeEnsurer(func(ctx context.Context, repoPath, worktreeBaseDir, branchPrefix, suffix string) (gitops.WorktreeResult, error) {
		return gitops.WorktreeResult{WorktreeRoot: repoPath, WorkDir: repoPath, Branch: branchPrefix + suffix}, nil
	})

	eng, err := NewEngine(dataDir, wsStore, taskStore, pipeEng, evBus)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	t.Cleanup(func() {
		eng.Stop()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			allSettled := true
			for _, r := range pipeEng.ListRuns(ws.ID) {
				if r == nil {
					continue
				}
				if r.Status != pipeline.RunDone && r.Status != pipeline.RunFailed && r.Status != pipeline.RunAborted {
					_, _ = pipeEng.Abort(ws.ID, r.ID)
					allSettled = false
					continue
				}
				if r.Status == pipeline.RunDone && r.AutoMergeToDevelop && r.UseWorktrees {
					hasAutoMergeHist := false
					for _, h := range r.History {
						if strings.Contains(h.Message, "Auto-Merge") {
							hasAutoMergeHist = true
							break
						}
					}
					if !hasAutoMergeHist {
						allSettled = false
					}
				}
			}
			if allSettled {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
	})
	return eng, ws, taskStore, pipeEng, evBus
}

func TestStoreCRUDAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	wsID := "ws-store-1"
	cfg := st.GetConfig(wsID)
	if cfg.Enabled || cfg.MaxConcurrentPipelines != 3 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	savedCfg, err := st.SetConfig(wsID, WorkspaceConfig{
		Enabled:                true,
		MaxConcurrentPipelines: 25, // clamped to 10
		AutoCreatePRs:          true,
		PauseOnFailure:         true,
	})
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if savedCfg.MaxConcurrentPipelines != 10 || !savedCfg.Enabled {
		t.Fatalf("expected clamped maxConcurrent=10 & enabled=true, got %+v", savedCfg)
	}

	g, err := st.CreateGoal(wsID, Goal{
		Title:             "OAuth2 Migration",
		Description:       "Migrate auth across all repos",
		Priority:          tasks.PriorityHigh,
		MaxRetriesPerTask: 2,
		TargetReleaseTag:  "v3.0.0",
	})
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	if g.ID == "" || g.Status != GoalDraft {
		t.Fatalf("unexpected created goal: %+v", g)
	}

	newStatus := GoalActive
	updated, err := st.UpdateGoal(wsID, g.ID, GoalPatch{Status: &newStatus})
	if err != nil || updated.Status != GoalActive {
		t.Fatalf("UpdateGoal failed: err=%v goal=%+v", err, updated)
	}

	// Reload in a fresh Store instance to verify atomic disk persistence.
	st2, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore reload: %v", err)
	}
	reloadedCfg := st2.GetConfig(wsID)
	if !reloadedCfg.Enabled || reloadedCfg.MaxConcurrentPipelines != 10 {
		t.Fatalf("reloaded config mismatch: %+v", reloadedCfg)
	}
	reloadedGoal, ok := st2.GetGoal(wsID, g.ID)
	if !ok || reloadedGoal.Title != "OAuth2 Migration" || reloadedGoal.Status != GoalActive {
		t.Fatalf("reloaded goal mismatch: ok=%v goal=%+v", ok, reloadedGoal)
	}

	if err := st2.DeleteGoal(wsID, g.ID); err != nil {
		t.Fatalf("DeleteGoal: %v", err)
	}
	if _, ok := st2.GetGoal(wsID, g.ID); ok {
		t.Fatalf("expected goal to be deleted")
	}
}

func TestDecomposeInstantAndMaterialize(t *testing.T) {
	ws := config.Workspace{
		ID:   "ws-multi",
		Name: "Zenit Platform",
		Layers: []config.LayerConfig{
			{ID: "steuerer", Name: "Steuerer", Role: "orchestrator", Access: config.AccessReadOnly},
			{ID: "frontend", Name: "Frontend", Role: "frontend"},
			{ID: "daemon", Name: "Daemon", Role: "daemon"},
			{ID: "backend", Name: "Backend", Role: "backend"},
			{ID: "ui-lib", Name: "UI Lib", Role: "ui-lib"},
		},
	}
	goal := Goal{
		ID:          "goal-abc",
		Title:       "Dark Mode & Billing",
		Description: "Add dark mode tokens and billing endpoints",
		Priority:    tasks.PriorityHigh,
	}

	drafts := DecomposeInstant(ws, goal)
	if len(drafts) != 4 {
		t.Fatalf("expected 4 drafts (excluding orchestrator), got %d", len(drafts))
	}
	wantOrder := []string{"ui-lib", "backend", "daemon", "frontend"}
	for i, want := range wantOrder {
		if drafts[i].TargetLayer != want {
			t.Fatalf("draft[%d] layer = %q, want %q", i, drafts[i].TargetLayer, want)
		}
	}
	if len(drafts[0].DependsOnIndex) != 0 {
		t.Fatalf("expected ui-lib to have no deps, got %v", drafts[0].DependsOnIndex)
	}
	if len(drafts[1].DependsOnIndex) != 1 || drafts[1].DependsOnIndex[0] != 0 {
		t.Fatalf("expected backend to depend on [0], got %v", drafts[1].DependsOnIndex)
	}
	if len(drafts[3].DependsOnIndex) != 1 || drafts[3].DependsOnIndex[0] != 2 {
		t.Fatalf("expected frontend to depend on [2], got %v", drafts[3].DependsOnIndex)
	}

	// Materialize into tasks.Store and verify real task IDs in DependsOn.
	ts, err := tasks.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	created, err := MaterializeTickets(ts, ws.ID, goal.ID, drafts)
	if err != nil {
		t.Fatalf("MaterializeTickets: %v", err)
	}
	if len(created) != 4 {
		t.Fatalf("expected 4 materialized tasks, got %d", len(created))
	}
	if len(created[1].DependsOn) != 1 || created[1].DependsOn[0] != created[0].ID {
		t.Fatalf("expected backend task to depend on ui-lib task ID %s, got %v", created[0].ID, created[1].DependsOn)
	}

	// Single-repo fallback produces 3 structured stages.
	singleWS := config.Workspace{ID: "ws-single", Name: "SingleRepo"}
	singleDrafts := DecomposeInstant(singleWS, goal)
	if len(singleDrafts) != 3 {
		t.Fatalf("expected 3 stages for single-repo, got %d", len(singleDrafts))
	}
	if len(singleDrafts[2].DependsOnIndex) != 1 || singleDrafts[2].DependsOnIndex[0] != 1 {
		t.Fatalf("expected stage 3 to depend on stage 2, got %v", singleDrafts[2].DependsOnIndex)
	}

	// AI Decompose Prompt contains key context.
	prompt := BuildAIDecomposePrompt(ws, goal)
	if !strings.Contains(prompt, "Dark Mode & Billing") || !strings.Contains(prompt, "dependsOnIndex") {
		t.Fatalf("unexpected AI decompose prompt:\n%s", prompt)
	}
}

func TestEngineTickLifecycleAndAutoRetry(t *testing.T) {
	gate := make(chan struct{})
	mp := &mockProvider{
		handler: func(req providers.RunRequest) (string, error) {
			<-gate
			return `ZENIT_OUTCOME: {"status":"DONE","summary":"implemented"}`, nil
		},
	}

	eng, ws, taskStore, _, evBus := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
		{ID: "frontend", Name: "Frontend", Role: "frontend"},
	}, mp)
	eng.Start()
	defer eng.Stop()

	goal, err := eng.CreateGoal(ws.ID, Goal{
		Title:             "Feature X",
		Description:       "Build Feature X end-to-end",
		Priority:          tasks.PriorityHigh,
		MaxRetriesPerTask: 1,
		StopOnFailure:     true,
		UseWorktrees:      true,
	})
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}

	createdTasks, err := eng.DecomposeGoalInstant(ws.ID, goal.ID)
	if err != nil {
		t.Fatalf("DecomposeGoalInstant: %v", err)
	}
	if len(createdTasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(createdTasks))
	}

	// Start goal -> active
	if _, err := eng.StartGoal(ws.ID, goal.ID); err != nil {
		t.Fatalf("StartGoal: %v", err)
	}

	// Tick workspace synchronously: should start only task 0 (backend) because task 1 depends on task 0.
	tickRes := eng.TickWorkspace(ws.ID)
	if len(tickRes.Started) != 1 || tickRes.Started[0] != createdTasks[0].ID {
		// It might already have been started by NotifyWorkspace in the background goroutine.
		t0, _ := taskStore.Get(ws.ID, createdTasks[0].ID)
		if t0.Status != tasks.StatusInProgress || t0.PipelineRunID == "" {
			t.Fatalf("expected task 0 to be started, tickRes=%+v task0=%+v", tickRes, t0)
		}
	}

	t0, _ := taskStore.Get(ws.ID, createdTasks[0].ID)
	runID := t0.PipelineRunID
	if runID == "" {
		t.Fatalf("expected task 0 to have PipelineRunID set")
	}

	// Release provider goroutine so run completes cleanly.
	close(gate)

	// Simulate OnPipelineUpdate failure #1 -> should auto-retry (AutoRetryCount 0 -> 1, status -> backlog).
	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          runID,
		WorkspaceID: ws.ID,
		Status:      pipeline.RunFailed,
		AbortReason: "transient error",
	})

	// Wait briefly for retry state (or check directly; note background loop might re-pick it, so pause goal first).
	t0AfterFail, _ := taskStore.Get(ws.ID, createdTasks[0].ID)
	if t0AfterFail.AutoRetryCount < 1 {
		t.Fatalf("expected AutoRetryCount >= 1 after first failure, got %+v", t0AfterFail)
	}

	// Pause goal and test exhausted retry -> StopOnFailure pauses active goal.
	_, _ = eng.StartGoal(ws.ID, goal.ID)
	retryOne := 1
	fakeRun := "pipe-exhausted"
	inProg := tasks.StatusInProgress
	_, _ = taskStore.Update(ws.ID, createdTasks[0].ID, tasks.TaskPatch{
		Status:         &inProg,
		PipelineRunID:  &fakeRun,
		AutoRetryCount: &retryOne,
	})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          fakeRun,
		WorkspaceID: ws.ID,
		Status:      pipeline.RunFailed,
		AbortReason: "fatal compile error",
	})
	gAfterExhaust, _ := eng.GetGoalWithProgress(ws.ID, goal.ID)
	if gAfterExhaust.Status != GoalPaused {
		t.Fatalf("expected goal to be paused on StopOnFailure after exhausted retries, got %s", gAfterExhaust.Status)
	}

	// Stop background ticker so synchronous completion check is deterministic.
	eng.Stop()

	// Mark both tasks done, re-activate goal, tick -> goal transitions to completed and emits handoff event.
	done := tasks.StatusDone
	for _, tk := range createdTasks {
		_, _ = taskStore.Update(ws.ID, tk.ID, tasks.TaskPatch{Status: &done})
	}
	_, _ = eng.StartGoal(ws.ID, goal.ID)
	eng.TickWorkspace(ws.ID)

	gFinal, _ := eng.GetGoalWithProgress(ws.ID, goal.ID)
	if gFinal.Status != GoalCompleted || gFinal.Progress.Percent != 100 || gFinal.CompletedAt == nil {
		t.Fatalf("expected goal completed at 100%%, got %+v", gFinal)
	}

	// Verify handoff event was published.
	foundHandoff := false
	for _, ev := range evBus.History(ws.ID, 50) {
		if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Feature X") {
			foundHandoff = true
			break
		}
	}
	if !foundHandoff {
		t.Fatalf("expected bus.EventHandoff for completed goal")
	}

	// DeleteGoal with deleteTasks=true removes both goal and its tasks.
	if err := eng.DeleteGoal(ws.ID, goal.ID, true); err != nil {
		t.Fatalf("DeleteGoal: %v", err)
	}
	if rem := taskStore.ListByGoal(ws.ID, goal.ID); len(rem) != 0 {
		t.Fatalf("expected 0 remaining tasks after DeleteGoal(deleteTasks=true), got %d", len(rem))
	}
	time.Sleep(10 * time.Millisecond)
}

func TestAutoMergeToDevelopPropagation(t *testing.T) {
	eng, ws, taskStore, pipeEng, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)

	// 1. WorkspaceConfig persistence & standalone StartRequest propagation.
	savedCfg, err := eng.SetConfig(ws.ID, WorkspaceConfig{
		Enabled:                true,
		MaxConcurrentPipelines: 2,
		UseWorktrees:           true,
		AutoMergeToDevelop:     true,
		AutoMergeTargetBranch:  "integration",
		ProtectedBranches:      []string{"main", "prod", "release/*"},
	})
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if !savedCfg.AutoMergeToDevelop || savedCfg.AutoMergeTargetBranch != "integration" || len(savedCfg.ProtectedBranches) != 3 {
		t.Fatalf("expected savedCfg auto-merge fields, got %+v", savedCfg)
	}

	standaloneTask, err := taskStore.Create(ws.ID, tasks.Task{
		Title:       "Standalone develop merge task",
		Priority:    tasks.PriorityHigh,
		TargetLayer: "backend",
	})
	if err != nil {
		t.Fatalf("Create standalone task: %v", err)
	}

	reqFromCfg, err := eng.buildStartRequest(ws, standaloneTask, nil, savedCfg)
	if err != nil {
		t.Fatalf("buildStartRequest(cfg): %v", err)
	}
	if !reqFromCfg.AutoMergeToDevelop || reqFromCfg.AutoMergeTargetBranch != "integration" || len(reqFromCfg.ProtectedBranches) != 3 {
		t.Fatalf("expected auto-merge fields from WorkspaceConfig, got %+v", reqFromCfg)
	}

	// 2. Goal creation, GoalPatch update, and Goal -> PipelineRun propagation.
	goal, err := eng.CreateGoal(ws.ID, Goal{
		Title:              "Auto-merge Goal",
		Priority:           tasks.PriorityCritical,
		UseWorktrees:       true,
		AutoMergeToDevelop: false,
	})
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	if goal.AutoMergeToDevelop {
		t.Fatalf("expected initial goal.AutoMergeToDevelop=false")
	}

	enableAutoMerge := true
	customTarget := "staging"
	customProtected := []string{"main", "staging"}
	patched, err := eng.UpdateGoal(ws.ID, goal.ID, GoalPatch{
		AutoMergeToDevelop:    &enableAutoMerge,
		AutoMergeTargetBranch: &customTarget,
		ProtectedBranches:     &customProtected,
	})
	if err != nil {
		t.Fatalf("UpdateGoal: %v", err)
	}
	if !patched.AutoMergeToDevelop || patched.AutoMergeTargetBranch != "staging" || len(patched.ProtectedBranches) != 2 {
		t.Fatalf("expected patched goal auto-merge fields, got %+v", patched)
	}

	goalTask, err := taskStore.Create(ws.ID, tasks.Task{
		Title:       "Goal task with auto-merge",
		GoalID:      goal.ID,
		Priority:    tasks.PriorityCritical,
		TargetLayer: "backend",
	})
	if err != nil {
		t.Fatalf("Create goal task: %v", err)
	}

	reqFromGoal, err := eng.buildStartRequest(ws, goalTask, &patched, WorkspaceConfig{AutoMergeToDevelop: false})
	if err != nil {
		t.Fatalf("buildStartRequest(goal): %v", err)
	}
	if !reqFromGoal.AutoMergeToDevelop || reqFromGoal.AutoMergeTargetBranch != "staging" || len(reqFromGoal.ProtectedBranches) != 2 {
		t.Fatalf("expected auto-merge fields from Goal override, got %+v", reqFromGoal)
	}

	// Start goal and tick workspace -> verify dispatched PipelineRun has AutoMerge fields propagated.
	if _, err := eng.StartGoal(ws.ID, goal.ID); err != nil {
		t.Fatalf("StartGoal: %v", err)
	}
	tick := eng.TickWorkspace(ws.ID)
	if len(tick.RunIDs) == 0 {
		t.Fatalf("expected TickWorkspace to start at least one run, got %+v", tick)
	}
	run, ok := pipeEng.GetRun(tick.RunIDs[0])
	if !ok {
		t.Fatalf("GetRun(%s) not found", tick.RunIDs[0])
	}
	if !run.AutoMergeToDevelop || run.AutoMergeTargetBranch != "staging" || len(run.ProtectedBranches) != 2 {
		t.Fatalf("expected dispatched PipelineRun auto-merge fields, got AutoMerge=%v Target=%q Protected=%v",
			run.AutoMergeToDevelop, run.AutoMergeTargetBranch, run.ProtectedBranches)
	}

	// Wait for the asynchronously dispatched pipeline run to finish so TempDir cleanup does not race with persistence.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cur, ok := pipeEng.GetRun(run.ID); ok && (cur.Status == pipeline.RunDone || cur.Status == pipeline.RunFailed || cur.Status == pipeline.RunAborted) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOnPipelineUpdate_RunAbortedNoAutoRetryAndPreservesDone(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)

	if _, err := eng.SetConfig(ws.ID, WorkspaceConfig{
		Enabled:                true,
		MaxConcurrentPipelines: 2,
	}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	goal, err := eng.CreateGoal(ws.ID, Goal{
		Title:             "Manual Abort Safety",
		Priority:          tasks.PriorityHigh,
		MaxRetriesPerTask: 3,
	})
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	if _, err := eng.StartGoal(ws.ID, goal.ID); err != nil {
		t.Fatalf("StartGoal: %v", err)
	}

	// 1. In-progress task aborted manually: must NOT auto-retry or return to backlog.
	abortedTask, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "Aborted task",
		GoalID:        goal.ID,
		Status:        tasks.StatusInProgress,
		Priority:      tasks.PriorityHigh,
		TargetLayer:   "backend",
		PipelineRunID: "pipe-manual-abort",
	})
	if err != nil {
		t.Fatalf("Create abortedTask: %v", err)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          "pipe-manual-abort",
		WorkspaceID: ws.ID,
		Status:      pipeline.RunAborted,
		AbortReason: "Pipeline durch Nutzer abgebrochen",
	})

	gotAborted, ok := taskStore.Get(ws.ID, abortedTask.ID)
	if !ok {
		t.Fatalf("abortedTask not found")
	}
	if gotAborted.Status == tasks.StatusBacklog {
		t.Fatalf("expected RunAborted NOT to reset task to backlog, got status=%s", gotAborted.Status)
	}
	if gotAborted.AutoRetryCount != 0 {
		t.Fatalf("expected AutoRetryCount=0 on RunAborted, got %d", gotAborted.AutoRetryCount)
	}
	if !strings.Contains(gotAborted.LastError, "Pipeline manuell abgebrochen") {
		t.Fatalf("expected LastError to mention manual abort, got %q", gotAborted.LastError)
	}

	// Subsequent TickWorkspace must NOT launch a new run for the aborted task.
	tickRes := eng.TickWorkspace(ws.ID)
	if len(tickRes.Started) != 0 || len(tickRes.RunIDs) != 0 {
		t.Fatalf("expected TickWorkspace not to re-start aborted task, got %+v", tickRes)
	}

	// 2. Task already marked done must NOT be overwritten on RunAborted.
	doneTask, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "Already done task",
		GoalID:        goal.ID,
		Status:        tasks.StatusDone,
		Priority:      tasks.PriorityMedium,
		TargetLayer:   "backend",
		PipelineRunID: "pipe-already-done",
	})
	if err != nil {
		t.Fatalf("Create doneTask: %v", err)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          "pipe-already-done",
		WorkspaceID: ws.ID,
		Status:      pipeline.RunAborted,
		AbortReason: "Task manuell als erledigt markiert",
	})

	gotDone, ok := taskStore.Get(ws.ID, doneTask.ID)
	if !ok {
		t.Fatalf("doneTask not found")
	}
	if gotDone.Status != tasks.StatusDone {
		t.Fatalf("expected done task to remain StatusDone on RunAborted, got %s", gotDone.Status)
	}
	if gotDone.LastError != "" {
		t.Fatalf("expected done task LastError to stay empty, got %q", gotDone.LastError)
	}

	// 3. Task already in review must NOT be overwritten on RunAborted.
	reviewTask, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "Already review task",
		GoalID:        goal.ID,
		Status:        tasks.StatusReview,
		Priority:      tasks.PriorityMedium,
		TargetLayer:   "backend",
		PipelineRunID: "pipe-already-review",
	})
	if err != nil {
		t.Fatalf("Create reviewTask: %v", err)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          "pipe-already-review",
		WorkspaceID: ws.ID,
		Status:      pipeline.RunAborted,
	})

	gotReview, ok := taskStore.Get(ws.ID, reviewTask.ID)
	if !ok {
		t.Fatalf("reviewTask not found")
	}
	if gotReview.Status != tasks.StatusReview {
		t.Fatalf("expected review task to remain StatusReview on RunAborted, got %s", gotReview.Status)
	}
}

func TestOnPipelineUpdate_RunDoneAutoMergeAndPreservesDone(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)

	tAutoMerge, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "AutoMerge PASS task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-automerge-pass",
	})
	if err != nil {
		t.Fatalf("Create tAutoMerge: %v", err)
	}
	tChangesReq, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "AutoMerge CHANGES_REQUESTED task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-automerge-changes",
	})
	if err != nil {
		t.Fatalf("Create tChangesReq: %v", err)
	}
	tStandard, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "Standard RunDone task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-standard-done",
	})
	if err != nil {
		t.Fatalf("Create tStandard: %v", err)
	}
	tAlreadyDone, err := taskStore.Create(ws.ID, tasks.Task{
		Title:         "Already done task on RunDone",
		Status:        tasks.StatusDone,
		PipelineRunID: "pipe-preserve-done",
	})
	if err != nil {
		t.Fatalf("Create tAlreadyDone: %v", err)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:                 "pipe-automerge-pass",
		WorkspaceID:        ws.ID,
		Status:             pipeline.RunDone,
		AutoMergeToDevelop: true,
		Synthesis:          &pipeline.SynthesisReport{Verdict: "PASS"},
	})
	if got, _ := taskStore.Get(ws.ID, tAutoMerge.ID); got.Status != tasks.StatusDone {
		t.Fatalf("expected AutoMergeToDevelop PASS task to become StatusDone, got %s", got.Status)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:                 "pipe-automerge-changes",
		WorkspaceID:        ws.ID,
		Status:             pipeline.RunDone,
		AutoMergeToDevelop: true,
		Synthesis:          &pipeline.SynthesisReport{Verdict: "CHANGES_REQUESTED"},
	})
	if got, _ := taskStore.Get(ws.ID, tChangesReq.ID); got.Status != tasks.StatusReview {
		t.Fatalf("expected AutoMergeToDevelop CHANGES_REQUESTED task to become StatusReview, got %s", got.Status)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:                 "pipe-standard-done",
		WorkspaceID:        ws.ID,
		Status:             pipeline.RunDone,
		AutoMergeToDevelop: false,
	})
	if got, _ := taskStore.Get(ws.ID, tStandard.ID); got.Status != tasks.StatusReview {
		t.Fatalf("expected non-AutoMerge RunDone task to become StatusReview, got %s", got.Status)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:                 "pipe-preserve-done",
		WorkspaceID:        ws.ID,
		Status:             pipeline.RunDone,
		AutoMergeToDevelop: false,
	})
	if got, _ := taskStore.Get(ws.ID, tAlreadyDone.ID); got.Status != tasks.StatusDone {
		t.Fatalf("expected already-done task to remain StatusDone on RunDone, got %s", got.Status)
	}
}

func TestOnPipelineUpdate_RunFailedRetriesExhaustedLeavesReadySet(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	if _, err := eng.SetConfig(ws.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 2}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	goal, err := eng.CreateGoal(ws.ID, Goal{Title: "Exhausted", Priority: tasks.PriorityHigh, MaxRetriesPerTask: 1})
	if err != nil {
		t.Fatalf("CreateGoal: %v", err)
	}
	if _, err := eng.StartGoal(ws.ID, goal.ID); err != nil {
		t.Fatalf("StartGoal: %v", err)
	}
	// The lifecycle hook sets the task back to backlog before OnPipelineUpdate runs.
	task, err := taskStore.Create(ws.ID, tasks.Task{
		Title:          "Always fails",
		GoalID:         goal.ID,
		Status:         tasks.StatusBacklog,
		Priority:       tasks.PriorityHigh,
		TargetLayer:    "backend",
		PipelineRunID:  "pipe-exhausted",
		AutoRetryCount: 1,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:          "pipe-exhausted",
		WorkspaceID: ws.ID,
		Status:      pipeline.RunFailed,
		AbortReason: "deterministic failure",
	})

	got, _ := taskStore.Get(ws.ID, task.ID)
	if got.Status == tasks.StatusBacklog {
		t.Fatalf("expected exhausted task to leave backlog, got %s", got.Status)
	}
	if got.LastError == "" {
		t.Fatalf("expected LastError to be set")
	}
	if res := eng.TickWorkspace(ws.ID); len(res.Started) != 0 {
		t.Fatalf("expected no new run for exhausted task, got %+v", res)
	}
}

func TestOnPipelineUpdate_RunDoneUnverifiedStaysInReview(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	task, err := taskStore.Create(ws.ID, tasks.Task{Title: "Unverified", Status: tasks.StatusInProgress, PipelineRunID: "pipe-unverified"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	eng.OnPipelineUpdate(&pipeline.PipelineRun{
		ID:                 "pipe-unverified",
		WorkspaceID:        ws.ID,
		Status:             pipeline.RunDone,
		AutoMergeToDevelop: true,
		Synthesis:          &pipeline.SynthesisReport{Verdict: "PASS", VerifierVerdict: pipeline.VerifierVerdictUnverified},
	})
	if got, _ := taskStore.Get(ws.ID, task.ID); got.Status != tasks.StatusReview {
		t.Fatalf("UNVERIFIED run skips auto-merge, task must stay in review, got %s", got.Status)
	}
}

func TestReconcileKeepsParkedTaskWhoseRunAgedOut(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	parked, err := taskStore.Create(ws.ID, tasks.Task{
		Title: "Exhausted", Status: tasks.StatusInProgress, PipelineRunID: "pipe-pruned",
		AutoRetryCount: 1, LastError: "deterministic failure",
	})
	if err != nil {
		t.Fatalf("Create parked: %v", err)
	}
	lost, err := taskStore.Create(ws.ID, tasks.Task{Title: "Lost run", Status: tasks.StatusInProgress, PipelineRunID: "pipe-lost"})
	if err != nil {
		t.Fatalf("Create lost: %v", err)
	}

	later := time.Now().UTC().Add(time.Hour)
	eng.reconcileOrphanedInProgressTasks(ws.ID, taskStore.List(ws.ID), map[string]*pipeline.PipelineRun{}, map[string]Goal{}, later)

	if got, _ := taskStore.Get(ws.ID, parked.ID); got.Status != tasks.StatusInProgress || got.PipelineRunID != "pipe-pruned" {
		t.Fatalf("parked task must not be requeued when its run is gone, got status=%s run=%q", got.Status, got.PipelineRunID)
	}
	if got, _ := taskStore.Get(ws.ID, lost.ID); got.Status != tasks.StatusBacklog {
		t.Fatalf("running task whose run vanished must be requeued, got %s", got.Status)
	}
}

func TestStoreUpdateConfigConcurrentFieldsNotLost(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsID = "ws-concurrent"
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = st.UpdateConfig(wsID, func(c *WorkspaceConfig) { c.AutoCreatePRs = true })
		}()
		go func() {
			defer wg.Done()
			_, _ = st.UpdateConfig(wsID, func(c *WorkspaceConfig) { c.MaxConcurrentPipelines = 7 })
		}()
	}
	wg.Wait()
	if got := st.GetConfig(wsID); !got.AutoCreatePRs || got.MaxConcurrentPipelines != 7 {
		t.Fatalf("concurrent partial updates lost a field: %+v", got)
	}

	// A tick that read the config before the user disabled Autopilot must not re-enable it.
	stale, _ := st.SetConfig(wsID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 7})
	if _, err := st.UpdateConfig(wsID, func(c *WorkspaceConfig) { c.Enabled = false }); err != nil {
		t.Fatal(err)
	}
	stale.LastAction = "tick"
	(&Engine{store: st}).saveTickStatus(wsID, stale)
	if got := st.GetConfig(wsID); got.Enabled || got.LastAction != "tick" {
		t.Fatalf("tick status write reverted user settings: %+v", got)
	}
}
