package pipeline

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func initExtraGitRepo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"LC_ALL=C",
			"LANGUAGE=C",
			"GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s failed: %v (%s)", args, dir, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init")
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit("add", "-A")
	runGit("commit", "-m", "init")
	return runGit("rev-parse", "--abbrev-ref", "HEAD")
}

func waitForLayerStatus(t *testing.T, eng *Engine, runID, layerID string, want LayerState) *PipelineRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := eng.GetRun(runID); ok {
			if le, exists := run.Layers[layerID]; exists && le.Status == want {
				return run
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	run, _ := eng.GetRun(runID)
	t.Fatalf("timed out waiting for run %s layer %s status %s (current: %+v)", runID, layerID, want, run)
	return nil
}

func waitForActiveZero(t *testing.T, eng *Engine, runID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		eng.mu.RLock()
		rt := eng.runs[runID]
		active := 0
		if rt != nil {
			active = rt.activeCount
		}
		eng.mu.RUnlock()
		if active == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run %s activeCount == 0", runID)
}

func seedControlRun(eng *Engine, ws config.Workspace, runID string, status RunStatus, layers []config.LayerConfig) *runRuntime {
	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	layerMap := make(map[string]config.LayerConfig, len(layers))
	execMap := make(map[string]*LayerExecution, len(layers))
	order := make([]string, 0, len(layers))
	for _, l := range layers {
		layerMap[l.ID] = l
		order = append(order, l.ID)
		dir := l.Path
		if dir == "" {
			dir = ws.Path
		}
		execMap[l.ID] = &LayerExecution{
			LayerID:   l.ID,
			LayerName: l.Name,
			Role:      l.Role,
			Provider:  l.Provider,
			RepoPath:  dir,
			WorkDir:   dir,
			Status:    StateIdle,
			DependsOn: append([]string(nil), l.DependsOn...),
		}
	}
	rt := &runRuntime{
		run: &PipelineRun{
			ID:          runID,
			WorkspaceID: ws.ID,
			Ticket:      "control-ticket",
			StartLayer:  order[0],
			Status:      status,
			MaxHops:     2,
			CreatedAt:   now.Add(-5 * time.Second),
			UpdatedAt:   now,
			LayerOrder:  order,
			Layers:      execMap,
		},
		workspace:      ws,
		layerConfigs:   layerMap,
		visitCount:     make(map[string]int),
		pendingContext: make(map[string]layerInputContext),
		pendingInputs:  make(map[string][]UpstreamArtifact),
		ctx:            ctx,
		cancel:         cancel,
	}
	eng.mu.Lock()
	eng.runs[runID] = rt
	eng.mu.Unlock()
	return rt
}

// 1. engine_controls.go: ApproveLayer edge/error/reject/canceled-ctx branches.
func TestEngineControlsExtraApproveLayerBranches(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: approved layer ok", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "caller", Name: "Caller", Path: t.TempDir(), Provider: "scripted"},
		{ID: "target", Name: "Target", Path: t.TempDir(), Provider: "scripted", RequireApproval: true},
	}
	eng, ws := newTestEngine(t, layers, sp)

	var callbackCount atomic.Int32
	eng.SetRunLifecycleCallback(func(run *PipelineRun) {
		callbackCount.Add(1)
	})

	if _, err := eng.ApproveLayer(ws.ID, "missing-run", "", true, ""); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-ap-1", RunAwaitingApproval, layers)
	if _, err := eng.ApproveLayer("other-ws", rt.run.ID, "", true, ""); err == nil {
		t.Fatal("expected error for wrong workspace")
	}
	if _, err := eng.ApproveLayer(ws.ID, rt.run.ID, "", true, ""); err == nil {
		t.Fatal("expected error when no pending approval exists")
	}

	// Singular PendingApproval matched by explicit targetLayerID, then rejected with default reason.
	eng.mu.Lock()
	rt.run.PendingApproval = &ApprovalRequest{ID: "a1", FromLayer: "caller", TargetLayer: "target", Request: "need target"}
	rt.run.PendingApprovals = nil
	rt.run.Layers["caller"].Status = StateWaitingUpstream
	rt.run.Layers["target"].Status = StateAwaitingApproval
	eng.mu.Unlock()

	rejected, err := eng.ApproveLayer(ws.ID, rt.run.ID, "target", false, "   ")
	if err != nil {
		t.Fatalf("ApproveLayer reject default note: %v", err)
	}
	if rejected.Status != RunAborted || !strings.Contains(rejected.AbortReason, "wurde abgelehnt") {
		t.Fatalf("unexpected rejected run: %+v", rejected)
	}
	if rejected.Layers["target"].Status != StateAborted || rejected.Layers["caller"].Status != StateAborted {
		t.Fatalf("expected both layers aborted, got target=%s caller=%s", rejected.Layers["target"].Status, rejected.Layers["caller"].Status)
	}
	if callbackCount.Load() != 1 {
		t.Fatalf("expected lifecycle callback invoked once, got %d", callbackCount.Load())
	}

	// Reject with explicit custom note.
	rt2 := seedControlRun(eng, ws, "pipe-ap-2", RunAwaitingApproval, layers)
	eng.mu.Lock()
	rt2.run.PendingApproval = nil
	rt2.run.PendingApprovals = map[string]*PendingApproval{
		"target": {ID: "a2", FromLayer: "caller", TargetLayer: "target", Request: "need target"},
	}
	eng.mu.Unlock()

	rejected2, err := eng.ApproveLayer(ws.ID, rt2.run.ID, "", false, "budget freeze")
	if err != nil {
		t.Fatalf("ApproveLayer reject custom note: %v", err)
	}
	if rejected2.AbortReason != "budget freeze" {
		t.Fatalf("expected custom AbortReason, got %q", rejected2.AbortReason)
	}

	// Approve when PendingApproval is nil (pickPrimaryApproval) and rt.ctx is already canceled.
	rt3 := seedControlRun(eng, ws, "pipe-ap-3", RunAwaitingApproval, layers)
	eng.mu.Lock()
	rt3.cancel()
	rt3.pendingContext = map[string]layerInputContext{}
	rt3.run.PendingApproval = nil
	rt3.run.PendingApprovals = map[string]*PendingApproval{
		"target": {ID: "a3", FromLayer: "caller", TargetLayer: "target", Request: "go", TargetBranch: "feat/x"},
	}
	rt3.run.Layers["target"].Status = StateAwaitingApproval
	eng.mu.Unlock()

	approved, err := eng.ApproveLayer(ws.ID, rt3.run.ID, "", true, "ship it")
	if err != nil {
		t.Fatalf("ApproveLayer approve with canceled ctx: %v", err)
	}
	if approved.Status != RunRunning {
		t.Fatalf("expected RunRunning, got %s", approved.Status)
	}
	waitForStatus(t, eng, rt3.run.ID, RunDone)
}

// 2. engine_controls.go: RespondBlocked resolution, fallbacks, errors, and canceled ctx.
func TestEngineControlsExtraRespondBlockedBranches(t *testing.T) {
	var mu sync.Mutex
	var gotPrompts []string
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			gotPrompts = append(gotPrompts, req.Prompt)
			mu.Unlock()
			return "STATUS: DONE\nSUMMARY: unblocked", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted"},
		{ID: "frontend", Name: "Frontend", Path: t.TempDir(), Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)

	if _, err := eng.RespondBlocked(ws.ID, "r", "backend", "   "); err == nil {
		t.Fatal("expected error for empty answer")
	}
	if _, err := eng.RespondBlocked(ws.ID, "missing", "backend", "yes"); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-blk-1", RunBlocked, layers)
	if _, err := eng.RespondBlocked("wrong-ws", rt.run.ID, "backend", "yes"); err == nil {
		t.Fatal("expected error for wrong workspace")
	}
	if _, err := eng.RespondBlocked(ws.ID, rt.run.ID, "", "yes"); err == nil {
		t.Fatal("expected error when no blocked layer exists")
	}
	if _, err := eng.RespondBlocked(ws.ID, rt.run.ID, "backend", "yes"); err == nil {
		t.Fatal("expected error when layer is not blocked")
	}

	// Case A: BlockedLayer empty, BlockedLayers populated, question falls back to BlockedLayers[id], ctx canceled, pendingContext nil.
	eng.mu.Lock()
	rt.cancel()
	rt.pendingContext = nil
	rt.run.BlockedLayer = ""
	rt.run.BlockedReason = "global reason"
	rt.run.BlockedLayers = map[string]string{"frontend": "map question"}
	rt.run.Layers["frontend"].Status = StateBlocked
	rt.run.Layers["frontend"].LastError = ""
	eng.mu.Unlock()

	if _, err := eng.RespondBlocked(ws.ID, rt.run.ID, "", "use option A"); err != nil {
		t.Fatalf("RespondBlocked via BlockedLayers: %v", err)
	}
	done := waitForStatus(t, eng, rt.run.ID, RunDone)
	if len(done.HumanAnswers) != 1 || done.HumanAnswers[0].Question != "map question" {
		t.Fatalf("expected question from BlockedLayers, got %+v", done.HumanAnswers)
	}

	// Case B: Empty BlockedLayer and BlockedLayers; scans LayerOrder, falls back to BlockedReason.
	rt2 := seedControlRun(eng, ws, "pipe-blk-2", RunBlocked, layers)
	eng.mu.Lock()
	rt2.run.BlockedLayer = ""
	rt2.run.BlockedLayers = nil
	rt2.run.BlockedReason = "fallback global question"
	rt2.run.Layers["backend"].Status = StateBlocked
	rt2.run.Layers["backend"].LastError = ""
	eng.mu.Unlock()

	if _, err := eng.RespondBlocked(ws.ID, rt2.run.ID, "", "use option B"); err != nil {
		t.Fatalf("RespondBlocked via LayerOrder scan: %v", err)
	}
	done2 := waitForStatus(t, eng, rt2.run.ID, RunDone)
	if len(done2.HumanAnswers) != 1 || done2.HumanAnswers[0].Question != "fallback global question" {
		t.Fatalf("expected question from BlockedReason, got %+v", done2.HumanAnswers)
	}

	// Case C: Explicit empty layerID resolves via BlockedLayer.
	rt3 := seedControlRun(eng, ws, "pipe-blk-3", RunBlocked, layers)
	eng.mu.Lock()
	rt3.run.BlockedLayer = "frontend"
	rt3.run.Layers["frontend"].Status = StateBlocked
	rt3.run.Layers["frontend"].LastError = "direct err"
	eng.mu.Unlock()

	if _, err := eng.RespondBlocked(ws.ID, rt3.run.ID, "", "answer C"); err != nil {
		t.Fatalf("RespondBlocked via BlockedLayer: %v", err)
	}
	waitForStatus(t, eng, rt3.run.ID, RunDone)
}

// 3. engine_controls.go: RetryWithOptions edge/error/refresh/BlockedLayers branches.
func TestEngineControlsExtraRetryWithOptionsBranches(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: retried ok", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted"},
		{ID: "frontend", Name: "Frontend", Path: t.TempDir(), Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)

	if _, err := eng.RetryWithOptions(ws.ID, "missing", RetryOptions{}); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-ret-1", RunFailed, layers)
	eng.mu.Lock()
	rt.layerConfigs = nil // trigger store refresh initialization
	rt.run.Layers["backend"].Status = StateRunning
	rt.run.Layers["frontend"] = nil
	eng.mu.Unlock()

	if _, err := eng.RetryWithOptions("wrong-ws", rt.run.ID, RetryOptions{}); err == nil {
		t.Fatal("expected error for wrong workspace")
	}
	if _, err := eng.RetryWithOptions(ws.ID, rt.run.ID, RetryOptions{AllFailed: true}); err == nil {
		t.Fatal("expected error when AllFailed finds no failed layers")
	}
	if _, err := eng.RetryWithOptions(ws.ID, rt.run.ID, RetryOptions{LayerID: "nonexistent"}); err == nil {
		t.Fatal("expected error for unknown layer ID")
	}

	eng.mu.Lock()
	rt.run.Layers["frontend"] = &LayerExecution{LayerID: "frontend", LayerName: "Frontend", Provider: "scripted", WorkDir: layers[1].Path, Status: StateDone}
	rt.run.Layers["backend"].Status = StateDone
	rt.run.StartLayer = ""
	eng.mu.Unlock()

	if _, err := eng.RetryWithOptions(ws.ID, rt.run.ID, RetryOptions{}); err == nil {
		t.Fatal("expected error when no retryable layer and StartLayer is empty")
	}

	// Empty LayerID falls back to StartLayer; clears BlockedLayers, reads priorReason from BlockedLayers, initializes nil maps.
	eng.mu.Lock()
	rt.run.StartLayer = "backend"
	rt.run.BlockedLayers = map[string]string{"backend": "blocked prior reason"}
	rt.pendingContext = nil
	rt.layerOverrides = nil
	rt.cancel()
	eng.mu.Unlock()

	snap, err := eng.RetryWithOptions(ws.ID, rt.run.ID, RetryOptions{Note: "continue now"})
	if err != nil {
		t.Fatalf("RetryWithOptions fallback StartLayer: %v", err)
	}
	if snap.BlockedLayers != nil {
		t.Fatalf("expected BlockedLayers cleared, got %+v", snap.BlockedLayers)
	}
	waitForStatus(t, eng, rt.run.ID, RunDone)
}

// 4. engine_controls.go: RetryHookOnly error/fallback/auto-recovery branches.
func TestEngineControlsExtraRetryHookOnlyBranches(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted", PostHook: "echo ok"},
		{ID: "frontend", Name: "Frontend", Path: t.TempDir(), Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "hook passed", nil
	})

	if _, err := eng.RetryHookOnly(ws.ID, "missing", "backend"); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-rh-1", RunFailed, layers)
	eng.mu.Lock()
	rt.layerConfigs = nil // trigger rebuild from store
	rt.run.Layers["backend"].Status = StateDone
	rt.run.Layers["frontend"].Status = StateIdle
	eng.mu.Unlock()

	if _, err := eng.RetryHookOnly("other-ws", rt.run.ID, "backend"); err == nil {
		t.Fatal("expected error for wrong workspace")
	}
	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, ""); err == nil {
		t.Fatal("expected error when no failed layer exists")
	}
	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, "unknown"); err == nil {
		t.Fatal("expected error for unknown layer")
	}
	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, "backend"); err == nil {
		t.Fatal("expected error for non-failed status")
	}

	eng.mu.Lock()
	rt.run.Layers["backend"].Status = StateRunning
	eng.mu.Unlock()
	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, "backend"); err == nil {
		t.Fatal("expected error for active layer")
	}

	// Missing layerConfig fallback -> no postHook configured.
	eng.mu.Lock()
	rt.run.LayerOrder = append(rt.run.LayerOrder, "orphan")
	rt.run.Layers["orphan"] = &LayerExecution{LayerID: "orphan", LayerName: "Orphan", Status: StateFailedHook, Provider: "scripted"}
	eng.mu.Unlock()
	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, "orphan"); err == nil || !strings.Contains(err.Error(), "no postHook") {
		t.Fatalf("expected no postHook error for orphan layer, got %v", err)
	}

	// Auto-select StateFailedHook when layerID is empty, with canceled ctx, empty WorkDir/RepoPath/Summary, zero StartedAt.
	eng.mu.Lock()
	rt.run.Layers["orphan"].Status = StateDone
	rt.run.Layers["backend"].Status = StateFailedHook
	rt.run.Layers["backend"].WorkDir = ""
	rt.run.Layers["backend"].RepoPath = ""
	rt.run.Layers["backend"].Summary = ""
	rt.run.Layers["backend"].StartedAt = time.Time{}
	rt.ctx = nil
	eng.mu.Unlock()

	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, ""); err != nil {
		t.Fatalf("RetryHookOnly auto-select FAILED_HOOK: %v", err)
	}
	done := waitForStatus(t, eng, rt.run.ID, RunDone)
	if done.Layers["backend"].HookStatus != "PASSED" {
		t.Fatalf("expected HookStatus PASSED, got %q", done.Layers["backend"].HookStatus)
	}

	// Auto-select StateFailed fallback + RepoPath fallback + panic recovery inside goroutine.
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		panic("boom hook panic")
	})
	eng.mu.Lock()
	rt.run.Status = RunFailed
	rt.run.Layers["backend"].Status = StateFailed
	rt.run.Layers["backend"].WorkDir = ""
	rt.run.Layers["backend"].RepoPath = layers[0].Path
	eng.mu.Unlock()

	if _, err := eng.RetryHookOnly(ws.ID, rt.run.ID, ""); err != nil {
		t.Fatalf("RetryHookOnly auto-select FAILED: %v", err)
	}
	failed := waitForLayerStatus(t, eng, rt.run.ID, "backend", StateFailed)
	if !strings.Contains(failed.Layers["backend"].LastError, "boom hook panic") {
		t.Fatalf("expected panic recovered into LastError, got %q", failed.Layers["backend"].LastError)
	}
}

// 5. engine_controls.go: SkipFailedHook error/fallback branches.
func TestEngineControlsExtraSkipFailedHookBranches(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted", PostHook: "go test ./..."},
	}
	eng, ws := newTestEngine(t, layers, sp)

	if _, err := eng.SkipFailedHook(ws.ID, "missing", "backend"); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-sfh-1", RunFailed, layers)
	eng.mu.Lock()
	rt.layerConfigs = nil // rebuild from store
	rt.run.Layers["backend"].Status = StateFailed
	eng.mu.Unlock()

	if _, err := eng.SkipFailedHook("other-ws", rt.run.ID, "backend"); err == nil {
		t.Fatal("expected error for wrong workspace")
	}
	if _, err := eng.SkipFailedHook(ws.ID, rt.run.ID, ""); err == nil {
		t.Fatal("expected error when no FAILED_HOOK layer exists")
	}
	if _, err := eng.SkipFailedHook(ws.ID, rt.run.ID, "missing-layer"); err == nil {
		t.Fatal("expected error for unknown layer")
	}
	if _, err := eng.SkipFailedHook(ws.ID, rt.run.ID, "backend"); err == nil {
		t.Fatal("expected error when layer is FAILED instead of FAILED_HOOK")
	}

	// Orphan layer missing from layerConfigs + empty layerID auto-select + nil ctx + empty WorkDir/Summary.
	eng.mu.Lock()
	rt.run.Layers["backend"].Status = StateDone
	rt.run.LayerOrder = append(rt.run.LayerOrder, "orphan")
	rt.run.Layers["orphan"] = &LayerExecution{
		LayerID:   "orphan",
		LayerName: "Orphan",
		Provider:  "scripted",
		Status:    StateFailedHook,
	}
	rt.ctx = nil
	eng.mu.Unlock()

	if _, err := eng.SkipFailedHook(ws.ID, rt.run.ID, ""); err != nil {
		t.Fatalf("SkipFailedHook orphan auto-select: %v", err)
	}
	done := waitForStatus(t, eng, rt.run.ID, RunDone)
	if done.Layers["orphan"].HookStatus != "SKIPPED" {
		t.Fatalf("expected orphan HookStatus SKIPPED, got %q", done.Layers["orphan"].HookStatus)
	}
}

// 6. engine_controls.go: Abort (previously 0%) and AbortAllActive nil guards.
func TestEngineControlsExtraAbortAndAbortAllActive(t *testing.T) {
	var nilEng *Engine
	if got := nilEng.AbortAllActive(); got != 0 {
		t.Fatalf("nil AbortAllActive() = %d, want 0", got)
	}

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "l-plan", Name: "Plan", Provider: "scripted"},
		{ID: "l-run", Name: "Run", Provider: "scripted"},
		{ID: "l-queue", Name: "Queue", Provider: "scripted"},
		{ID: "l-hook", Name: "Hook", Provider: "scripted"},
		{ID: "l-wait", Name: "Wait", Provider: "scripted"},
		{ID: "l-app", Name: "Approve", Provider: "scripted"},
		{ID: "l-done", Name: "Done", Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)

	var callbackCount atomic.Int32
	eng.SetRunLifecycleCallback(func(run *PipelineRun) {
		callbackCount.Add(1)
	})

	if _, err := eng.Abort(ws.ID, "missing"); err == nil {
		t.Fatal("expected error for missing run")
	}

	rt := seedControlRun(eng, ws, "pipe-abort-1", RunRunning, layers)
	eng.mu.Lock()
	rt.run.Layers["l-plan"].Status = StatePlanning
	rt.run.Layers["l-run"].Status = StateRunning
	rt.run.Layers["l-queue"].Status = StateQueued
	rt.run.Layers["l-hook"].Status = StateHookRunning
	rt.run.Layers["l-wait"].Status = StateWaitingUpstream
	rt.run.Layers["l-app"].Status = StateAwaitingApproval
	rt.run.Layers["l-done"].Status = StateDone
	rt.run.PendingApproval = &ApprovalRequest{ID: "p1", TargetLayer: "l-app"}
	rt.run.PendingApprovals = map[string]*PendingApproval{"l-app": rt.run.PendingApproval}
	eng.mu.Unlock()

	if _, err := eng.Abort("other-ws", rt.run.ID); err == nil {
		t.Fatal("expected error for wrong workspace")
	}

	aborted, err := eng.Abort(ws.ID, rt.run.ID)
	if err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if aborted.Status != RunAborted || aborted.PendingApproval != nil || aborted.PendingApprovals != nil {
		t.Fatalf("unexpected aborted run: %+v", aborted)
	}
	if rt.ctx.Err() == nil {
		t.Fatal("expected rt.ctx canceled")
	}
	for _, id := range []string{"l-plan", "l-run", "l-queue", "l-hook", "l-wait", "l-app"} {
		if aborted.Layers[id].Status != StateAborted {
			t.Fatalf("expected layer %s ABORTED, got %s", id, aborted.Layers[id].Status)
		}
	}
	if aborted.Layers["l-done"].Status != StateDone {
		t.Fatalf("expected completed layer preserved as DONE, got %s", aborted.Layers["l-done"].Status)
	}
	if callbackCount.Load() != 1 {
		t.Fatalf("expected lifecycle callback called once, got %d", callbackCount.Load())
	}

	// AbortAllActive skips nil runRuntime and nil run entries cleanly.
	rtActive := seedControlRun(eng, ws, "pipe-abort-all", RunRunning, []config.LayerConfig{{ID: "only", Name: "Only", Provider: "scripted"}})
	eng.mu.Lock()
	eng.runs["nil-rt"] = nil
	eng.runs["nil-run"] = &runRuntime{}
	rtActive.run.Layers["only"].Status = StateRunning
	eng.mu.Unlock()

	if got := eng.AbortAllActive(); got != 1 {
		t.Fatalf("AbortAllActive() = %d, want 1", got)
	}
}

// 7. engine_state.go: numeric helpers, usage clamping, cloning, and nil guards.
func TestEngineControlsExtraStateHelpers(t *testing.T) {
	m := map[string]any{
		"nilVal":  nil,
		"i64":     int64(42),
		"i":       7,
		"f64":     float64(9.8),
		"badType": "nope",
	}
	if got := int64FromMap(m, "missing"); got != 0 {
		t.Fatalf("int64FromMap missing = %d", got)
	}
	if got := int64FromMap(m, "nilVal"); got != 0 {
		t.Fatalf("int64FromMap nil = %d", got)
	}
	if got := int64FromMap(m, "i64"); got != 42 {
		t.Fatalf("int64FromMap int64 = %d", got)
	}
	if got := int64FromMap(m, "i"); got != 7 {
		t.Fatalf("int64FromMap int = %d", got)
	}
	if got := int64FromMap(m, "f64"); got != 9 {
		t.Fatalf("int64FromMap float64 = %d", got)
	}
	if got := int64FromMap(m, "badType"); got != 0 {
		t.Fatalf("int64FromMap badType = %d", got)
	}

	if got := float64FromMap(m, "missing"); got != 0 {
		t.Fatalf("float64FromMap missing = %f", got)
	}
	if got := float64FromMap(m, "nilVal"); got != 0 {
		t.Fatalf("float64FromMap nil = %f", got)
	}
	if got := float64FromMap(m, "f64"); got != 9.8 {
		t.Fatalf("float64FromMap float64 = %f", got)
	}
	if got := float64FromMap(m, "i64"); got != 42 {
		t.Fatalf("float64FromMap int64 = %f", got)
	}
	if got := float64FromMap(m, "i"); got != 7 {
		t.Fatalf("float64FromMap int = %f", got)
	}
	if got := float64FromMap(m, "badType"); got != 0 {
		t.Fatalf("float64FromMap badType = %f", got)
	}

	if maxInt64(10, 3) != 10 || maxInt64(2, 5) != 5 {
		t.Fatal("maxInt64 mismatch")
	}

	// Nil guards.
	subtractLayerUsageLocked(nil, nil, 1, 1, 1, 1, 1)
	accumulateLayerUsageLocked(nil, nil, telemetry.UsageRecord{InputTokens: 1})
	if computeRunTotalTokensLocked(nil) != 0 {
		t.Fatal("expected 0 tokens for nil run")
	}
	refreshRunDerivedFieldsLocked(nil)
	if snapshotRunLocked(nil) != nil {
		t.Fatal("expected nil snapshot for nil rt")
	}

	le := &LayerExecution{LayerID: "a"}
	rt := &runRuntime{
		run: &PipelineRun{
			ID:         "r-state",
			CreatedAt:  time.Now().UTC(),
			FinishedAt: time.Now().UTC().Add(-10 * time.Second), // negative wallSec clamp
			Layers: map[string]*LayerExecution{
				"a":   le,
				"nil": nil,
			},
		},
		runCostUSD: 0.25,
	}
	accumulateLayerUsageLocked(rt, le, telemetry.UsageRecord{
		InputTokens:      10,
		OutputTokens:     5,
		CacheReadTokens:  3,
		CacheWriteTokens: 2,
		TotalTokens:      0, // derived sum = 20
		CostUSD:          0.5,
	})
	if le.TotalTokens != 20 || rt.run.TotalTokens != 20 {
		t.Fatalf("expected derived total tokens 20, got le=%d run=%d", le.TotalTokens, rt.run.TotalTokens)
	}

	subtractLayerUsageLocked(rt, le, 100, 100, 100, 100, 5.0)
	if le.CostUSD != 0 || rt.runCostUSD != 0 || le.TotalTokens != 0 {
		t.Fatalf("expected clamped zeros after subtract, got le=%+v runCost=%f", le, rt.runCostUSD)
	}
	if d := computeRunDurationSec(rt.run, time.Now().UTC()); d != 0 {
		t.Fatalf("expected negative wallSec clamped to 0, got %f", d)
	}

	// cloneLayerInputContext & clonePendingUpstreamQueue & cloneRun deep-copy paths.
	lic := LayerInputContext{
		FromLayer:    "b",
		PriorAnswers: []HumanAnswerRecord{{LayerID: "a", Answer: "yes"}},
		Artifacts: []UpstreamArtifact{
			{FromLayer: "b", Summary: "s", ChangedAPIFiles: []string{"api.go"}},
		},
	}
	licCopy := cloneLayerInputContext(lic)
	licCopy.PriorAnswers[0].Answer = "mutated"
	licCopy.Artifacts[0].ChangedAPIFiles[0] = "mutated.go"
	if lic.PriorAnswers[0].Answer != "yes" || lic.Artifacts[0].ChangedAPIFiles[0] != "api.go" {
		t.Fatal("cloneLayerInputContext mutated original")
	}

	if got := clonePendingUpstreamQueue(map[string][]queuedUpstreamRequest{"empty": {}}); got != nil {
		t.Fatalf("expected nil when queue map only contains empty slices, got %+v", got)
	}

	src := &PipelineRun{
		ID:         "r-clone",
		LayerOrder: []string{"a"},
		Layers: map[string]*LayerExecution{
			"a": {LayerID: "a", LiveChangedFiles: []string{"x.go"}},
		},
		ResumeStack: []resumeFrame{{CallerLayerID: "a", TargetLayerID: "b", Request: "req"}},
		VisitCount:  map[string]int{"a": 2},
		PendingInputs: map[string][]UpstreamArtifact{
			"a": {{FromLayer: "b", Summary: "s"}},
		},
		PendingUpstreamQueue: map[string][]queuedUpstreamRequest{
			"empty": {},
			"b":     {{Frame: resumeFrame{CallerLayerID: "a", TargetLayerID: "b"}, Context: lic}},
		},
		ExpectedParents:  map[string][]string{"a": {"b"}},
		CompletedParents: map[string][]string{"a": {"b"}},
	}
	cp := cloneRun(src)
	cp.Layers["a"].LiveChangedFiles[0] = "changed.go"
	cp.ResumeStack[0].Request = "changed"
	cp.VisitCount["a"] = 99
	cp.PendingInputs["a"][0].Summary = "changed"
	cp.PendingUpstreamQueue["b"][0].Frame.Request = "changed"
	cp.ExpectedParents["a"][0] = "changed"
	cp.CompletedParents["a"][0] = "changed"
	if src.Layers["a"].LiveChangedFiles[0] != "x.go" ||
		src.ResumeStack[0].Request != "req" ||
		src.VisitCount["a"] != 2 ||
		src.PendingInputs["a"][0].Summary != "s" ||
		src.ExpectedParents["a"][0] != "b" ||
		src.CompletedParents["a"][0] != "b" {
		t.Fatal("cloneRun did not deep-copy slices/maps")
	}
}

// 8. engine_routing.go: handleNeedsUpstream, dequeueNextUpstreamLocked, isWaitingOnPendingResumeLocked.
func TestEngineControlsExtraRoutingNeedsUpstreamAndQueue(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "caller", Name: "Caller", Path: t.TempDir(), Provider: "scripted", CanRequest: []string{"hub"}, MaxHops: 1},
		{ID: "hub", Name: "Hub", Path: t.TempDir(), Provider: "scripted", RequireApproval: true, AutoBranchPrefix: "feat/hub-"},
	}
	eng, ws := newTestEngine(t, layers, sp)

	// Queue initialization when target is busy + empty Request fallback to Summary.
	rt := seedControlRun(eng, ws, "pipe-nu-1", RunRunning, layers)
	eng.mu.Lock()
	rt.run.MaxHops = 5
	rt.run.Layers["hub"].Status = StateRunning
	rt.pendingUpstreamQueue = nil
	eng.mu.Unlock()

	eng.handleNeedsUpstream(rt, layers[0], layers[0].Path, SessionOutcome{
		Status:      OutcomeNeedsUpstream,
		TargetLayer: "hub",
		Summary:     "summary fallback request",
	})
	eng.mu.RLock()
	q := rt.pendingUpstreamQueue["hub"]
	eng.mu.RUnlock()
	if len(q) != 1 || q[0].Frame.Request != "summary fallback request" {
		t.Fatalf("expected queued summary fallback request, got %+v", q)
	}

	// callerCfg.MaxHops < rt.run.MaxHops triggers abort at HopCount == 1.
	eng.handleNeedsUpstream(rt, layers[0], layers[0].Path, SessionOutcome{
		Status:      OutcomeNeedsUpstream,
		TargetLayer: "hub",
		Request:     "second hop",
	})
	if rt.run.Status != RunAborted {
		t.Fatalf("expected RunAborted from caller MaxHops cap, got %s", rt.run.Status)
	}

	// limit <= 0 defaults to 2 and allows hop 1.
	rt2 := seedControlRun(eng, ws, "pipe-nu-2", RunRunning, []config.LayerConfig{
		{ID: "caller", Name: "Caller", Path: layers[0].Path, Provider: "scripted", CanRequest: []string{"hub"}, MaxHops: 0},
		{ID: "hub", Name: "Hub", Path: layers[1].Path, Provider: "scripted", RequireApproval: true, AutoBranchPrefix: "feat/hub-"},
	})
	eng.mu.Lock()
	rt2.run.MaxHops = 0
	eng.mu.Unlock()
	eng.handleNeedsUpstream(rt2, rt2.layerConfigs["caller"], layers[0].Path, SessionOutcome{
		Status:      OutcomeNeedsUpstream,
		TargetLayer: "hub",
		Request:     "default limit",
	})
	if rt2.run.HopCount != 1 || rt2.run.Status != RunAwaitingApproval {
		t.Fatalf("expected HopCount=1 and AWAITING_APPROVAL, got hop=%d status=%s", rt2.run.HopCount, rt2.run.Status)
	}

	// dequeueNextUpstreamLocked guards & FIFO pop > 1 & RequireApproval branch.
	rt3 := seedControlRun(eng, ws, "pipe-dq-1", RunDone, layers)
	eng.mu.Lock()
	launch, ap, _ := eng.dequeueNextUpstreamLocked(rt3, "hub")
	eng.mu.Unlock()
	if launch || ap != nil {
		t.Fatal("expected dequeue no-op when run is not RUNNING")
	}

	rt4 := seedControlRun(eng, ws, "pipe-dq-2", RunRunning, layers)
	eng.mu.Lock()
	rt4.run.PendingApprovals = nil
	rt4.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"hub": {
			{Frame: resumeFrame{CallerLayerID: "caller", TargetLayerID: "hub", Request: "req-1"}},
			{Frame: resumeFrame{CallerLayerID: "caller", TargetLayerID: "hub", Request: "req-2"}},
		},
	}
	launch, ap, callerID := eng.dequeueNextUpstreamLocked(rt4, "hub")
	rem := len(rt4.pendingUpstreamQueue["hub"])
	waitingTrue := isWaitingOnPendingResumeLocked(rt4, "caller")
	waitingFalse := isWaitingOnPendingResumeLocked(rt4, "hub")
	eng.mu.Unlock()

	if launch || ap == nil || callerID != "caller" || rem != 1 || !strings.HasPrefix(ap.TargetBranch, "feat/hub-") {
		t.Fatalf("unexpected dequeue result: launch=%v ap=%+v caller=%s rem=%d", launch, ap, callerID, rem)
	}
	if !waitingTrue || waitingFalse {
		t.Fatalf("isWaitingOnPendingResumeLocked mismatch: caller=%v hub=%v", waitingTrue, waitingFalse)
	}
}

// 9. engine_routing.go: handleDone non-custom hook paths, diff gate failure, contract concat, Cases A/B/C.
func TestEngineControlsExtraRoutingHandleDoneAndHooks(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}

	// 9a. Non-custom hook auto-heal skip ("npm test" in empty dir).
	emptyDir := t.TempDir()
	layersSkip := []config.LayerConfig{{ID: "web", Name: "Web", Path: emptyDir, Provider: "scripted", PostHook: "npm test"}}
	engSkip, wsSkip := newTestEngine(t, layersSkip, sp)
	rtSkip := seedControlRun(engSkip, wsSkip, "pipe-hd-skip", RunRunning, layersSkip)
	engSkip.handleDone(rtSkip, layersSkip[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", defaultHookRunner, false)
	if rtSkip.run.Layers["web"].Status != StateDone || rtSkip.run.Layers["web"].HookStatus != "SKIPPED" {
		t.Fatalf("expected auto-healed skipped hook, got %+v", rtSkip.run.Layers["web"])
	}

	// 9b. Non-custom hook blocked by workspace policy.
	layersBlk := []config.LayerConfig{{ID: "web", Name: "Web", Path: emptyDir, Provider: "scripted", PostHook: "echo forbidden"}}
	engBlk, wsBlk := newTestEngine(t, layersBlk, sp)
	if _, err := engBlk.store.SetPolicy(wsBlk.ID, config.PolicyConfig{BlockedCommands: []string{"echo forbidden"}}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	rtBlk := seedControlRun(engBlk, wsBlk, "pipe-hd-blk", RunRunning, layersBlk)
	engBlk.handleDone(rtBlk, layersBlk[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", defaultHookRunner, false)
	if rtBlk.run.Layers["web"].Status != StateFailedHook {
		t.Fatalf("expected FAILED_HOOK for blocked command, got %s", rtBlk.run.Layers["web"].Status)
	}

	// 9c. Non-custom streaming hook stdout + stderr.
	layersStr := []config.LayerConfig{{ID: "web", Name: "Web", Path: emptyDir, Provider: "scripted", PostHook: "printf 'out1\\n'; printf 'err1\\n' >&2"}}
	engStr, wsStr := newTestEngine(t, layersStr, sp)
	rtStr := seedControlRun(engStr, wsStr, "pipe-hd-stream", RunRunning, layersStr)
	engStr.handleDone(rtStr, layersStr[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", defaultHookRunner, false)
	if rtStr.run.Layers["web"].HookStatus != "PASSED" {
		t.Fatalf("expected PASSED streaming hook, got %+v", rtStr.run.Layers["web"])
	}

	// 9d. Hook returns context.Canceled -> StateAborted.
	layersCan := []config.LayerConfig{{ID: "web", Name: "Web", Path: emptyDir, Provider: "scripted", PostHook: "go test ./..."}}
	engCan, wsCan := newTestEngine(t, layersCan, sp)
	engCan.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "", context.Canceled
	})
	rtCan := seedControlRun(engCan, wsCan, "pipe-hd-cancel", RunRunning, layersCan)
	engCan.handleDone(rtCan, layersCan[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", engCan.hookRunner, false)
	if rtCan.run.Layers["web"].Status != StateAborted || rtCan.run.Status != RunAborted {
		t.Fatalf("expected ABORTED on hook cancel, got run=%s layer=%s", rtCan.run.Status, rtCan.run.Layers["web"].Status)
	}

	// 9e. Hook error with empty output falls back to hookErr.Error().
	engCan.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "", errors.New("hook crashed hard")
	})
	rtErr := seedControlRun(engCan, wsCan, "pipe-hd-err", RunRunning, layersCan)
	engCan.handleDone(rtErr, layersCan[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", engCan.hookRunner, false)
	if !strings.Contains(rtErr.run.Layers["web"].HookOutput, "hook crashed hard") {
		t.Fatalf("expected hookErr fallback in HookOutput, got %q", rtErr.run.Layers["web"].HookOutput)
	}

	// 9f. Static Diff-Review Gate failure (critical protection finding on modified .env).
	gateDir := t.TempDir()
	initExtraGitRepo(t, gateDir, map[string]string{".env": "APP_MODE=dev\n"})
	if err := os.WriteFile(filepath.Join(gateDir, ".env"), []byte("APP_MODE=prod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layersGate := []config.LayerConfig{{ID: "api", Name: "API", Path: gateDir, Provider: "scripted"}}
	engGate, wsGate := newTestEngine(t, layersGate, sp)
	rtGate := seedControlRun(engGate, wsGate, "pipe-hd-gate", RunRunning, layersGate)
	engGate.handleDone(rtGate, layersGate[0], gateDir, "", SessionOutcome{Status: OutcomeDone, Summary: "edited env"}, "", "", nil, false)
	if rtGate.run.Layers["api"].Status != StateFailed || !strings.Contains(rtGate.run.Layers["api"].LastError, "Diff-Review Gate") {
		t.Fatalf("expected Diff-Review Gate failure, got %+v", rtGate.run.Layers["api"])
	}

	// 9g. Concatenation of outcome.ContractDiff and gitops.ContractDiff excerpt.
	apiDir := t.TempDir()
	initExtraGitRepo(t, apiDir, map[string]string{"api/spec.go": "package api\nvar V = 1\n"})
	if err := os.WriteFile(filepath.Join(apiDir, "api/spec.go"), []byte("package api\nvar V = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layersCat := []config.LayerConfig{{ID: "api", Name: "API", Path: apiDir, Provider: "scripted", WatchPatterns: []string{"api/"}}}
	engCat, wsCat := newTestEngine(t, layersCat, sp)
	rtCat := seedControlRun(engCat, wsCat, "pipe-hd-cat", RunRunning, layersCat)
	engCat.handleDone(rtCat, layersCat[0], apiDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok", ContractDiff: "custom contract line"}, "", "", nil, false)
	if !strings.Contains(rtCat.run.Layers["api"].ContractSnippet, "custom contract line") || !strings.Contains(rtCat.run.Layers["api"].ContractSnippet, "api/spec.go") {
		t.Fatalf("expected combined ContractSnippet, got %q", rtCat.run.Layers["api"].ContractSnippet)
	}

	// 9h. Case A (resumeIdx >= 0) with queuedApproval != nil.
	layersRes := []config.LayerConfig{
		{ID: "caller", Name: "Caller", Path: emptyDir, Provider: "scripted"},
		{ID: "hub", Name: "Hub", Path: emptyDir, Provider: "scripted", RequireApproval: true},
	}
	engRes, wsRes := newTestEngine(t, layersRes, sp)
	rtRes := seedControlRun(engRes, wsRes, "pipe-hd-resq", RunRunning, layersRes)
	engRes.mu.Lock()
	rtRes.resumeStack = []resumeFrame{{CallerLayerID: "caller", TargetLayerID: "hub", Request: "first"}}
	rtRes.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"hub": {{Frame: resumeFrame{CallerLayerID: "caller", TargetLayerID: "hub", Request: "second"}}},
	}
	rtRes.run.Layers["caller"].Status = StateWaitingUpstream
	rtRes.run.Layers["hub"].Status = StateRunning
	engRes.mu.Unlock()
	engRes.handleDone(rtRes, layersRes[1], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "done"}, "", "caller", nil, false)
	waitForLayerStatus(t, engRes, rtRes.run.ID, "caller", StateDone)
	waitForActiveZero(t, engRes, rtRes.run.ID)

	// 9i. Case B (TriggerOnlyOnContractChange) with active child, waiting sibling, ready Fan-In, hubParseWarn, queuedApproval & relaunchSelf.
	layersB := []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Access: "read-only", Path: emptyDir, Provider: "scripted", TriggerOnlyOnContractChange: true, RequireApproval: true, Triggers: []string{"active", "wait", "ready"}},
		{ID: "active", Name: "Active", Path: emptyDir, Provider: "scripted"},
		{ID: "wait", Name: "Wait", Path: emptyDir, Provider: "scripted", DependsOn: []string{"hub", "other"}},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted"},
		{ID: "ready", Name: "Ready", Path: emptyDir, Provider: "scripted", DependsOn: []string{"hub", "other"}},
	}
	engB, wsB := newTestEngine(t, layersB, sp)
	rtB := seedControlRun(engB, wsB, "pipe-hd-b1", RunRunning, layersB)
	engB.mu.Lock()
	rtB.expectedParents = map[string][]string{"wait": {"hub", "other"}, "ready": {"hub", "other"}}
	rtB.completedParents = map[string]map[string]bool{"ready": {"other": true}}
	rtB.pendingInputs["ready"] = []UpstreamArtifact{{FromLayer: "other", Summary: "from other"}}
	rtB.run.Layers["active"].Status = StateRunning
	rtB.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"hub": {{Frame: resumeFrame{CallerLayerID: "active", TargetLayerID: "hub", Request: "queued"}}},
	}
	engB.mu.Unlock()
	engB.handleDone(rtB, layersB[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "no json here", "", nil, false)
	waitForLayerStatus(t, engB, rtB.run.ID, "ready", StateDone)
	waitForActiveZero(t, engB, rtB.run.ID)

	// 9j. Case B with relaunchSelf == true both with readyAfterSkip non-empty and empty.
	layersBR := []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Access: "read-only", Path: emptyDir, Provider: "scripted", TriggerOnlyOnContractChange: true, Triggers: []string{"ready"}},
		{ID: "ready", Name: "Ready", Path: emptyDir, Provider: "scripted", DependsOn: []string{"hub", "other"}},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted"},
	}
	engBR, wsBR := newTestEngine(t, layersBR, sp)
	// non-empty readyAfterSkip + relaunchSelf
	rtBR1 := seedControlRun(engBR, wsBR, "pipe-hd-br1", RunRunning, layersBR)
	engBR.mu.Lock()
	rtBR1.expectedParents = map[string][]string{"ready": {"hub", "other"}}
	rtBR1.completedParents = map[string]map[string]bool{"ready": {"other": true}}
	rtBR1.pendingInputs["ready"] = []UpstreamArtifact{{FromLayer: "other", Summary: "art"}}
	rtBR1.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"hub": {{Frame: resumeFrame{CallerLayerID: "other", TargetLayerID: "hub", Request: "relaunch-1"}}},
	}
	engBR.mu.Unlock()
	engBR.handleDone(rtBR1, layersBR[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", nil, false)
	waitForActiveZero(t, engBR, rtBR1.run.ID)

	// empty readyAfterSkip + relaunchSelf
	rtBR2 := seedControlRun(engBR, wsBR, "pipe-hd-br2", RunRunning, layersBR)
	engBR.mu.Lock()
	rtBR2.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"hub": {{Frame: resumeFrame{CallerLayerID: "other", TargetLayerID: "hub", Request: "relaunch-2"}}},
	}
	engBR.mu.Unlock()
	engBR.handleDone(rtBR2, layersBR[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", nil, false)
	waitForActiveZero(t, engBR, rtBR2.run.ID)

	// 9k. Case C: skipped child, active child, approval child with AutoBranchPrefix + Ticket fallback, queuedApproval, waitingFanIn, and relaunchSelf with nextTriggers > 0.
	layersC := []config.LayerConfig{
		{ID: "parent", Name: "Parent", Path: emptyDir, Provider: "scripted", Triggers: []string{"skipped", "active", "protected", "wait", "normal"}},
		{ID: "skipped", Name: "Skipped", Path: emptyDir, Provider: "scripted"},
		{ID: "active", Name: "Active", Path: emptyDir, Provider: "scripted"},
		{ID: "protected", Name: "Protected", Path: emptyDir, Provider: "scripted", RequireApproval: true, AutoBranchPrefix: "feat/prot-"},
		{ID: "wait", Name: "Wait", Path: emptyDir, Provider: "scripted", DependsOn: []string{"parent", "other"}},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted"},
		{ID: "normal", Name: "Normal", Path: emptyDir, Provider: "scripted"},
	}
	engC, wsC := newTestEngine(t, layersC, sp)
	rtC := seedControlRun(engC, wsC, "pipe-hd-c1", RunRunning, layersC)
	engC.mu.Lock()
	rtC.expectedParents = map[string][]string{"wait": {"parent", "other"}}
	rtC.run.Layers["skipped"].Status = StateSkipped
	rtC.run.Layers["active"].Status = StateRunning
	rtC.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"parent": {{Frame: resumeFrame{CallerLayerID: "other", TargetLayerID: "parent", Request: "relaunch-parent"}}},
	}
	engC.mu.Unlock()
	engC.handleDone(rtC, layersC[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: ""}, "", "", nil, false)
	if rtC.run.PendingApprovals["protected"] == nil || rtC.run.PendingApprovals["protected"].Request != "control-ticket" {
		t.Fatalf("expected protected approval using ticket fallback, got %+v", rtC.run.PendingApprovals)
	}
	waitForLayerStatus(t, engC, rtC.run.ID, "normal", StateDone)
	waitForActiveZero(t, engC, rtC.run.ID)

	// Case C with len(nextTriggers)==0 & fanOutApprovals>0, plus waitingFanIn>0, plus queuedApproval!=nil.
	layersC2 := []config.LayerConfig{
		{ID: "parent", Name: "Parent", Path: emptyDir, Provider: "scripted", RequireApproval: true, Triggers: []string{"wait"}},
		{ID: "wait", Name: "Wait", Path: emptyDir, Provider: "scripted", DependsOn: []string{"parent", "other"}},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted"},
	}
	engC2, wsC2 := newTestEngine(t, layersC2, sp)
	rtC2 := seedControlRun(engC2, wsC2, "pipe-hd-c2", RunRunning, layersC2)
	engC2.mu.Lock()
	rtC2.expectedParents = map[string][]string{"wait": {"parent", "other"}}
	rtC2.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"parent": {{Frame: resumeFrame{CallerLayerID: "other", TargetLayerID: "parent", Request: "q-parent"}}},
	}
	engC2.mu.Unlock()
	engC2.handleDone(rtC2, layersC2[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", nil, false)
	if rtC2.run.Layers["wait"].Status != StateWaitingUpstream || rtC2.run.Layers["parent"].Status != StateAwaitingApproval {
		t.Fatalf("expected wait=WAITING_UPSTREAM parent=AWAITING_APPROVAL, got wait=%s parent=%s", rtC2.run.Layers["wait"].Status, rtC2.run.Layers["parent"].Status)
	}

	// Case C with relaunchSelf == true and len(nextTriggers) == 0.
	layersC3 := []config.LayerConfig{
		{ID: "parent", Name: "Parent", Path: emptyDir, Provider: "scripted"},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted"},
	}
	engC3, wsC3 := newTestEngine(t, layersC3, sp)
	rtC3 := seedControlRun(engC3, wsC3, "pipe-hd-c3", RunRunning, layersC3)
	engC3.mu.Lock()
	rtC3.pendingUpstreamQueue = map[string][]queuedUpstreamRequest{
		"parent": {{Frame: resumeFrame{CallerLayerID: "other", TargetLayerID: "parent", Request: "relaunch-leaf"}}},
	}
	engC3.mu.Unlock()
	engC3.handleDone(rtC3, layersC3[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", nil, false)
	waitForActiveZero(t, engC3, rtC3.run.ID)
}

// 10. engine_routing.go: applyHubDispatchPlanLocked + DAG helper functions.
func TestEngineControlsExtraRoutingHelpersAndHubPlan(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"ghost", "a", "b"}},
		{ID: "a", Name: "A", Path: t.TempDir(), Provider: "scripted"},
		{ID: "b", Name: "B", Path: t.TempDir(), Provider: "scripted"},
		{ID: "join", Name: "Join", Path: t.TempDir(), Provider: "scripted"},
		{ID: "done-child", Name: "DoneChild", Path: t.TempDir(), Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)
	rt := seedControlRun(eng, ws, "pipe-help-1", RunRunning, layers)

	eng.mu.Lock()
	// markParentCompletedLocked with nil map
	rt.completedParents = nil
	markParentCompletedLocked(rt, "join", "a")
	if !rt.completedParents["join"]["a"] {
		t.Fatal("expected markParentCompletedLocked to initialize map")
	}

	// allParentsCompletedLocked with empty expected
	if !allParentsCompletedLocked(rt, "a") {
		t.Fatal("expected true when expectedParents is empty")
	}

	// unsatisfiedParentsLocked skipping parent present in doneSet
	rt.expectedParents = map[string][]string{"join": {"a", "b"}}
	if missing := unsatisfiedParentsLocked(rt, "join"); len(missing) != 1 || missing[0] != "b" {
		t.Fatalf("expected [b] unsatisfied, got %v", missing)
	}

	// downstreamChildrenLocked ignores unknown layer "ghost" and reads le.DependsOn
	rt.run.Layers["join"].DependsOn = []string{"hub"}
	kids := downstreamChildrenLocked(rt, "hub")
	if containsStr(kids, "ghost") || !containsStr(kids, "join") {
		t.Fatalf("unexpected downstreamChildrenLocked: %v", kids)
	}

	// ensurePendingContextFromInputsLocked: nil map, empty inputs, populate from last, preserve existing FromLayer.
	rt.pendingContext = nil
	ensurePendingContextFromInputsLocked(rt, "join") // empty inputs no-op
	if rt.pendingContext["join"].FromLayer != "" {
		t.Fatal("expected empty context when inputs empty")
	}
	rt.pendingInputs["join"] = []UpstreamArtifact{
		{FromLayer: "a", Summary: "first"},
		{FromLayer: "b", Summary: "second", ContractSummary: "cs"},
	}
	ensurePendingContextFromInputsLocked(rt, "join")
	if rt.pendingContext["join"].FromLayer != "b" || rt.pendingContext["join"].UpstreamResult != "second" {
		t.Fatalf("expected context from last input b, got %+v", rt.pendingContext["join"])
	}
	rt.pendingInputs["join"] = append(rt.pendingInputs["join"], UpstreamArtifact{FromLayer: "c", Summary: "third"})
	ensurePendingContextFromInputsLocked(rt, "join")
	if rt.pendingContext["join"].FromLayer != "b" {
		t.Fatalf("expected existing FromLayer preserved, got %+v", rt.pendingContext["join"])
	}

	// propagateSkippedLayerLocked ignores non-idle/non-waiting child and wakes waiting Fan-In child with pendingInputs.
	rt.run.Layers["done-child"].Status = StateDone
	rt.run.Layers["done-child"].DependsOn = []string{"b"}
	rt.run.Layers["join"].Status = StateWaitingUpstream
	rt.run.Layers["join"].DependsOn = []string{"a", "b"}
	rt.pendingContext = make(map[string]layerInputContext)
	rt.completedParents = map[string]map[string]bool{"join": {"a": true}}
	rt.pendingInputs["join"] = []UpstreamArtifact{{FromLayer: "a", Summary: "from a"}}
	woken := eng.propagateSkippedLayerLocked(rt, "b")
	if len(woken) != 1 || woken[0] != "join" || rt.run.Layers["join"].Status != StateQueued {
		t.Fatalf("expected join woken on skip propagation, got woken=%v status=%s", woken, rt.run.Layers["join"].Status)
	}

	// applyHubDispatchPlanLocked with nil rt.run.Plan, missing layer in Layers, Subagent fill, DependsOn fill.
	rt.run.Plan = nil
	rt.run.Layers["a"].Status = StateIdle
	rt.run.Layers["a"].AgentProfile = ""
	delete(rt.run.Layers, "b")
	planJSON := `{"tasks":{"a":{"subagent":"backend-dev","subtaskPrompt":"do a","dependsOn":["hub"],"skip":false},"b":{"subtaskPrompt":"missing layer"},"hub":{"skip":true}}}`
	plan, warn := eng.applyHubDispatchPlanLocked(rt, "hub", planJSON)
	eng.mu.Unlock()

	if warn != "" || plan == nil {
		t.Fatalf("expected valid hub plan, got warn=%q plan=%+v", warn, plan)
	}
	if rt.run.Layers["a"].AgentProfile != "backend-dev" || !containsStr(rt.run.Layers["a"].DependsOn, "hub") {
		t.Fatalf("expected Subagent & DependsOn applied to layer a, got %+v", rt.run.Layers["a"])
	}
}

// 11. engine_lifecycle.go: CloneRun, CanResumeBudgetBlocked, ResumeRun, DeleteRun control/error branches.
func TestEngineControlsExtraLifecycleControls(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: lifecycle ok", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: t.TempDir(), Provider: "scripted"},
		{ID: "frontend", Name: "Frontend", Path: t.TempDir(), Provider: "scripted", DependsOn: []string{"backend"}},
	}
	eng, ws := newTestEngine(t, layers, sp)

	if err := eng.DeleteRun(ws.ID, "missing-run"); err == nil {
		t.Fatal("expected DeleteRun error for missing run")
	}

	if _, err := eng.CloneRun(ws, "missing-src", StartRequest{}); err == nil {
		t.Fatal("expected CloneRun error for missing source run")
	}

	srcRT := seedControlRun(eng, ws, "pipe-lc-src", RunDone, layers)
	useWT := true
	emptyWS := config.Workspace{ID: ws.ID}
	cloned, err := eng.CloneRun(emptyWS, srcRT.run.ID, StartRequest{
		StartLayer:            "backend",
		Ticket:                "cloned ticket",
		UseWorktrees:          &useWT,
		AutoRetry:             true,
		AutoPlan:              true,
		EnableVerifier:        true,
		VerifierAgent:         "verifier",
		StrictOutcome:         true,
		MaxCostUSD:            1.5,
		TimeoutSec:            120,
		AutoCreatePRs:         true,
		AutoPRDraft:           true,
		AutoMergeToDevelop:    true,
		AutoMergeTargetBranch: "develop",
		ProtectedBranches:     []string{"main"},
		MaxVerifierFixLoops:   2,
	})
	if err != nil {
		t.Fatalf("CloneRun with overrides and store fallback: %v", err)
	}
	waitForStatus(t, eng, cloned.ID, RunDone)

	// CanResumeBudgetBlocked checks.
	if eng.CanResumeBudgetBlocked("") {
		t.Fatal("expected false for empty runID")
	}
	if eng.CanResumeBudgetBlocked("missing") {
		t.Fatal("expected false for missing run")
	}
	blkRT := seedControlRun(eng, ws, "pipe-lc-bud", RunDone, layers)
	if eng.CanResumeBudgetBlocked(blkRT.run.ID) {
		t.Fatal("expected false for non-blocked run")
	}
	eng.mu.Lock()
	blkRT.run.Status = RunBlocked
	blkRT.run.BlockedReason = "waiting for human input"
	eng.mu.Unlock()
	if eng.CanResumeBudgetBlocked(blkRT.run.ID) {
		t.Fatal("expected false for non-budget blocked reason")
	}
	eng.mu.Lock()
	blkRT.run.BlockedReason = "Daily budget limit exceeded"
	blkRT.run.BlockedLayer = ""
	blkRT.run.Layers["backend"].Status = StateBlocked
	blkRT.run.Layers["backend"].Provider = ""
	blkRT.run.Layers["frontend"].Status = StateIdle
	eng.mu.Unlock()
	if eng.CanResumeBudgetBlocked(blkRT.run.ID) {
		t.Fatal("expected false when provider is empty")
	}
	eng.mu.Lock()
	blkRT.run.BlockedLayer = "backend"
	blkRT.run.Layers["backend"].Provider = "scripted"
	eng.mu.Unlock()
	if !eng.CanResumeBudgetBlocked(blkRT.run.ID) {
		t.Fatal("expected true when budget allows scripted provider")
	}
	eng.mu.Lock()
	blkRT.run.BlockedLayer = ""
	blkRT.run.Layers["backend"].Status = StateBlocked
	blkRT.run.Layers["backend"].Provider = "scripted"
	eng.mu.Unlock()
	if !eng.CanResumeBudgetBlocked(blkRT.run.ID) {
		t.Fatal("expected true via layer scan fallback")
	}

	// ResumeRun error guards and store fallback.
	if _, err := eng.ResumeRun(ws, ""); err == nil {
		t.Fatal("expected error for empty runID")
	}
	if _, err := eng.ResumeRun(ws, "missing"); err == nil {
		t.Fatal("expected error for missing run")
	}
	runRT := seedControlRun(eng, ws, "pipe-lc-res", RunRunning, layers)
	if _, err := eng.ResumeRun(ws, runRT.run.ID); err == nil {
		t.Fatal("expected error for already running run")
	}
	eng.mu.Lock()
	runRT.run.Status = RunAwaitingApproval
	eng.mu.Unlock()
	if _, err := eng.ResumeRun(ws, runRT.run.ID); err == nil {
		t.Fatal("expected error for AWAITING_APPROVAL status")
	}
	eng.mu.Lock()
	runRT.run.Status = RunFailed
	runRT.layerConfigs = nil
	runRT.expectedParents = nil
	runRT.completedParents = nil
	runRT.run.Layers["backend"].Status = StateFailed
	runRT.run.Layers["frontend"].Status = StateSkipped
	eng.mu.Unlock()
	if _, err := eng.ResumeRun(emptyWS, runRT.run.ID); err != nil {
		t.Fatalf("ResumeRun with empty ws fallback: %v", err)
	}
	waitForStatus(t, eng, runRT.run.ID, RunDone)
}

// 12. engine.go: setter methods, nil guards, pruning, repo lock cleanup, and primary pickers.
func TestEngineControlsExtraEngineHelpersAndPruning(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{{ID: "a", Name: "A", Path: t.TempDir(), Provider: "scripted"}}
	eng, ws := newTestEngine(t, layers, sp)

	eng.SetSSHStore(nil)
	eng.SetMemoryStore(nil)
	eng.SetForgeService(nil)
	eng.notifyRunLifecycle(nil)
	if got := eng.addRunCost(nil, 0); got != 0 {
		t.Fatalf("addRunCost(nil, 0) = %f, want 0", got)
	}

	// acquireRepoLock empty key returns no-op unlock.
	unlock := eng.acquireRepoLock("")
	unlock()

	// cleanupRunRepoLocksLocked with nil rt and with worktree entry.
	eng.mu.Lock()
	eng.cleanupRunRepoLocksLocked(nil)
	eng.repoLocks[filepath.Clean("exec:"+layers[0].Path)] = &sync.Mutex{}
	rtLock := seedControlRunNoLock(eng, ws, "pipe-lock-1", RunDone, layers)
	rtLock.run.Layers["a"].UsingWorktree = true
	rtLock.run.Layers["a"].WorkDir = layers[0].Path
	eng.cleanupRunRepoLocksLocked(rtLock)
	_, stillExists := eng.repoLocks[filepath.Clean("exec:"+layers[0].Path)]
	eng.mu.Unlock()
	if stillExists {
		t.Fatal("expected worktree repo lock removed")
	}

	// pickPrimaryApproval & pickPrimaryBlocked fallback sorting & nil guards.
	syncPendingApprovalLocked(nil)
	syncBlockedLayerLocked(nil)
	if got := pickPrimaryApproval([]string{"x"}, map[string]*PendingApproval{"z": {TargetLayer: "z"}, "b": {TargetLayer: "b"}}); got == nil || got.TargetLayer != "b" {
		t.Fatalf("expected sorted fallback approval 'b', got %+v", got)
	}
	if got := pickPrimaryApproval([]string{"x"}, map[string]*PendingApproval{"n": nil}); got != nil {
		t.Fatalf("expected nil when approval map only has nil values, got %+v", got)
	}
	if id, reason := pickPrimaryBlocked([]string{"x"}, map[string]string{"z": "rz", "b": "rb"}); id != "b" || reason != "rb" {
		t.Fatalf("expected sorted fallback blocked ('b', 'rb'), got (%q, %q)", id, reason)
	}

	// pruneInMemoryRunsLocked handles nil entries, active entries, zero timestamps, and tie-breaking.
	eng.mu.Lock()
	eng.runs["nil-entry"] = nil
	activeRT := seedControlRunNoLock(eng, ws, "pipe-active", RunRunning, layers)
	activeRT.activeCount = 1
	sameTS := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < maxInMemoryRuns+5; i++ {
		id := "pipe-prune-" + string(rune('a'+(i%26))) + "-" + time.Duration(i).String()
		rt := seedControlRunNoLock(eng, ws, id, RunDone, layers)
		if i == 0 {
			rt.run.FinishedAt = time.Time{}
			rt.run.UpdatedAt = time.Time{}
			rt.run.CreatedAt = time.Time{}
		} else {
			rt.run.FinishedAt = sameTS
		}
	}
	eng.pruneInMemoryRunsLocked()
	remaining := len(eng.runs)
	eng.mu.Unlock()
	if remaining > maxInMemoryRuns {
		t.Fatalf("expected runs pruned to <= %d, got %d", maxInMemoryRuns, remaining)
	}
}

func seedControlRunNoLock(eng *Engine, ws config.Workspace, runID string, status RunStatus, layers []config.LayerConfig) *runRuntime {
	now := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	layerMap := make(map[string]config.LayerConfig, len(layers))
	execMap := make(map[string]*LayerExecution, len(layers))
	order := make([]string, 0, len(layers))
	for _, l := range layers {
		layerMap[l.ID] = l
		order = append(order, l.ID)
		execMap[l.ID] = &LayerExecution{
			LayerID:   l.ID,
			LayerName: l.Name,
			Role:      l.Role,
			Provider:  l.Provider,
			RepoPath:  l.Path,
			WorkDir:   l.Path,
			Status:    StateIdle,
		}
	}
	rt := &runRuntime{
		run: &PipelineRun{
			ID:          runID,
			WorkspaceID: ws.ID,
			Ticket:      "t",
			StartLayer:  order[0],
			Status:      status,
			MaxHops:     2,
			CreatedAt:   now,
			UpdatedAt:   now,
			LayerOrder:  order,
			Layers:      execMap,
		},
		workspace:      ws,
		layerConfigs:   layerMap,
		visitCount:     make(map[string]int),
		pendingContext: make(map[string]layerInputContext),
		pendingInputs:  make(map[string][]UpstreamArtifact),
		ctx:            ctx,
		cancel:         cancel,
	}
	eng.runs[runID] = rt
	return rt
}

// 13. engine_routing.go + engine_lifecycle.go: autoRetry hook failure, Case B plan+skip wakeup, approval-only Case C, StartRun/ResumeRun errors.
func TestEngineControlsExtraRoutingAutoRetryAndStartErrors(t *testing.T) {
	emptyDir := t.TempDir()
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}

	// 13a. handleDone autoRetry == true on hook failure triggers retry (1/1).
	layersAR := []config.LayerConfig{{ID: "web", Name: "Web", Path: emptyDir, Provider: "scripted", PostHook: "test-cmd"}}
	engAR, wsAR := newTestEngine(t, layersAR, sp)
	var hookCalls atomic.Int32
	engAR.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		if hookCalls.Add(1) == 1 {
			return "first hook failure", errors.New("exit 1")
		}
		return "second hook pass", nil
	})
	rtAR := seedControlRun(engAR, wsAR, "pipe-ar-1", RunRunning, layersAR)
	engAR.handleDone(rtAR, layersAR[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", engAR.hookRunner, true)
	doneAR := waitForStatus(t, engAR, rtAR.run.ID, RunDone)
	if doneAR.Layers["web"].RetryCount != 1 || doneAR.Layers["web"].HookStatus != "PASSED" {
		t.Fatalf("expected auto-retry=1 and PASSED, got %+v", doneAR.Layers["web"])
	}

	// 13b. Case B with valid updatedHubPlan and propagateSkippedLayerLocked waking downstream Fan-In join.
	layersBP := []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Access: "read-only", Path: emptyDir, Provider: "scripted", TriggerOnlyOnContractChange: true, Triggers: []string{"mid"}},
		{ID: "mid", Name: "Mid", Path: emptyDir, Provider: "scripted", Triggers: []string{"join"}},
		{ID: "other", Name: "Other", Path: emptyDir, Provider: "scripted", Triggers: []string{"join"}},
		{ID: "join", Name: "Join", Path: emptyDir, Provider: "scripted", DependsOn: []string{"mid", "other"}},
	}
	engBP, wsBP := newTestEngine(t, layersBP, sp)
	rtBP := seedControlRun(engBP, wsBP, "pipe-bp-1", RunRunning, layersBP)
	engBP.mu.Lock()
	rtBP.expectedParents = map[string][]string{"join": {"mid", "other"}}
	rtBP.completedParents = map[string]map[string]bool{"join": {"other": true}}
	rtBP.pendingInputs["join"] = []UpstreamArtifact{{FromLayer: "other", Summary: "from other"}}
	engBP.mu.Unlock()
	validPlan := `{"tasks":{"mid":{"subtaskPrompt":"run mid"},"join":{"dependsOn":["mid","other"]}}}`
	engBP.handleDone(rtBP, layersBP[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, validPlan, "", nil, false)
	waitForLayerStatus(t, engBP, rtBP.run.ID, "join", StateDone)
	waitForActiveZero(t, engBP, rtBP.run.ID)

	// 13c. Case C with len(nextTriggers) == 0 && len(fanOutApprovals) > 0 (no waitingFanIn).
	layersFA := []config.LayerConfig{
		{ID: "parent", Name: "Parent", Path: emptyDir, Provider: "scripted", Triggers: []string{"prot"}},
		{ID: "prot", Name: "Protected", Path: emptyDir, Provider: "scripted", RequireApproval: true},
	}
	engFA, wsFA := newTestEngine(t, layersFA, sp)
	rtFA := seedControlRun(engFA, wsFA, "pipe-fa-1", RunRunning, layersFA)
	engFA.handleDone(rtFA, layersFA[0], emptyDir, "", SessionOutcome{Status: OutcomeDone, Summary: "ok"}, "", "", nil, false)
	if rtFA.run.Layers["prot"].Status != StateAwaitingApproval {
		t.Fatalf("expected prot AWAITING_APPROVAL, got %s", rtFA.run.Layers["prot"].Status)
	}

	// 13d. StartRun validation errors, empty StartLayer, provider fallbacks, orchestrator AccessReadOnly.
	if _, err := engFA.StartRun(wsFA, StartRequest{Ticket: "   "}); err == nil {
		t.Fatal("expected error for empty ticket")
	}
	if _, err := engFA.StartRun(config.Workspace{ID: wsFA.ID}, StartRequest{Ticket: "t"}); err == nil {
		t.Fatal("expected error for empty layers")
	}
	if _, err := engFA.StartRun(wsFA, StartRequest{StartLayer: "missing", Ticket: "t"}); err == nil {
		t.Fatal("expected error for unknown start layer")
	}
	wsDef := config.Workspace{
		ID:              wsFA.ID,
		Path:            emptyDir,
		DefaultProvider: "",
		Layers: []config.LayerConfig{
			{ID: "orch", Name: "Orch", Role: "orchestrator", Path: emptyDir, Provider: ""},
		},
	}
	started, err := engFA.StartRun(wsDef, StartRequest{Ticket: "default start layer"})
	if err != nil {
		t.Fatalf("StartRun with defaults: %v", err)
	}
	if started.StartLayer != "orch" || started.Layers["orch"].Access != config.AccessReadOnly {
		t.Fatalf("expected StartLayer=orch and Access=read-only, got %+v", started)
	}
	waitForActiveZero(t, engFA, started.ID)

	// 13e. ResumeRun returns error when no resumable frontier layer exists.
	rtNF := seedControlRun(engFA, wsFA, "pipe-nf-1", RunFailed, layersFA)
	engFA.mu.Lock()
	rtNF.run.Layers["parent"].Status = StateDone
	rtNF.run.Layers["prot"].Status = StateSkipped
	rtNF.ctx = nil
	engFA.mu.Unlock()
	if _, err := engFA.ResumeRun(wsFA, rtNF.run.ID); err == nil {
		t.Fatal("expected error when no resumable frontier exists")
	}
}
