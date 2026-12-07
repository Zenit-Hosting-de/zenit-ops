package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }
func boolPtr(b bool) *bool    { return &b }

func TestCRUDAndValidation(t *testing.T) {
	dataDir := t.TempDir()
	eng, err := NewEngine(dataDir, nil, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	// List on empty engine must be non-nil []Task{}
	empty := eng.List("ws-1")
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}
	if raw, err := json.Marshal(empty); err != nil || string(raw) != "[]" {
		t.Fatalf("expected JSON [], got %s (err=%v)", string(raw), err)
	}

	// Validation errors
	if _, err := eng.Create("", Task{Name: "No WS", Kind: KindRepoAudit}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty workspaceID, got %v", err)
	}
	if _, err := eng.Create("ws-1", Task{Name: "   ", Kind: KindRepoAudit}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty name, got %v", err)
	}
	if _, err := eng.Create("ws-1", Task{Name: "Bad Kind", Kind: "unknown_kind"}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for bad kind, got %v", err)
	}

	// Create enabled task
	created, err := eng.Create("ws-1", Task{
		Name:            "  Graph Refresh  ",
		Kind:            KindGraphRefresh,
		IntervalMinutes: 30,
		Enabled:         true,
		LayerID:         "backend",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !strings.HasPrefix(created.ID, "sched-") {
		t.Fatalf("expected sched- prefix, got %q", created.ID)
	}
	if created.Name != "Graph Refresh" || created.WorkspaceID != "ws-1" || created.LayerID != "backend" {
		t.Fatalf("unexpected created task: %+v", created)
	}
	if created.NextRunAt == nil || !created.NextRunAt.After(created.CreatedAt) {
		t.Fatalf("expected NextRunAt after CreatedAt for enabled task, got %+v", created.NextRunAt)
	}

	// Create disabled task in second workspace
	disabled, err := eng.Create("ws-2", Task{
		Name:            "Nightly Prompt",
		Kind:            KindCustomPrompt,
		IntervalMinutes: 120,
		Enabled:         false,
		Prompt:          "Check docs",
		Provider:        "claude-code",
		Model:           "claude-sonnet-4-6",
		Effort:          "medium",
	})
	if err != nil {
		t.Fatalf("Create disabled task failed: %v", err)
	}
	if disabled.NextRunAt != nil {
		t.Fatalf("expected nil NextRunAt for disabled task, got %v", disabled.NextRunAt)
	}

	// Get & workspace scoping
	got, ok := eng.Get("ws-1", created.ID)
	if !ok || got.ID != created.ID {
		t.Fatalf("Get failed: ok=%v got=%+v", ok, got)
	}
	if _, ok := eng.Get("ws-2", created.ID); ok {
		t.Fatalf("expected Get with wrong workspaceID to return false")
	}
	if len(eng.List("ws-1")) != 1 || len(eng.List("ws-2")) != 1 || len(eng.List("")) != 2 {
		t.Fatalf("unexpected List counts: ws-1=%d ws-2=%d all=%d", len(eng.List("ws-1")), len(eng.List("ws-2")), len(eng.List("")))
	}

	// Update fields & toggle enabled
	updated, err := eng.Update("ws-2", disabled.ID, TaskPatch{
		Name:            strPtr("Morning Check"),
		IntervalMinutes: intPtr(45),
		Enabled:         boolPtr(true),
		LayerID:         strPtr("frontend"),
		Prompt:          strPtr("Audit UI accessibility"),
		Provider:        strPtr("codex"),
		Model:           strPtr("gpt-5.4"),
		Effort:          strPtr("high"),
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.Name != "Morning Check" || updated.IntervalMinutes != 45 || !updated.Enabled ||
		updated.LayerID != "frontend" || updated.Prompt != "Audit UI accessibility" ||
		updated.Provider != "codex" || updated.Model != "gpt-5.4" || updated.Effort != "high" {
		t.Fatalf("unexpected updated task: %+v", updated)
	}
	if updated.NextRunAt == nil {
		t.Fatalf("expected NextRunAt to be set when enabling task")
	}

	// Disabling clears NextRunAt
	updated, err = eng.Update("ws-2", disabled.ID, TaskPatch{Enabled: boolPtr(false)})
	if err != nil {
		t.Fatalf("Update disable failed: %v", err)
	}
	if updated.NextRunAt != nil {
		t.Fatalf("expected NextRunAt to be nil when disabled, got %v", updated.NextRunAt)
	}

	// Reject empty name patch
	if _, err := eng.Update("ws-2", disabled.ID, TaskPatch{Name: strPtr("   ")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty name patch, got %v", err)
	}
	if _, err := eng.Update("ws-2", "nonexistent", TaskPatch{Name: strPtr("X")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown task update, got %v", err)
	}

	// Delete
	if err := eng.Delete("ws-1", created.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := eng.Delete("ws-1", created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
	if len(eng.List("ws-1")) != 0 {
		t.Fatalf("expected 0 tasks in ws-1 after delete")
	}
}

func TestIntervalClamping(t *testing.T) {
	eng, err := NewEngine(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	cases := []struct {
		name string
		in   int
		want int
	}{
		{name: "zero defaults to 60", in: 0, want: 60},
		{name: "negative defaults to 60", in: -10, want: 60},
		{name: "below min clamps to 5", in: 1, want: 5},
		{name: "min boundary 5", in: 5, want: 5},
		{name: "normal value 90", in: 90, want: 90},
		{name: "max boundary 10080", in: 10080, want: 10080},
		{name: "above max clamps to 10080", in: 99999, want: 10080},
	}

	for _, tc := range cases {
		task, err := eng.Create("ws-clamp", Task{
			Name:            tc.name,
			Kind:            KindRepoAudit,
			IntervalMinutes: tc.in,
			Enabled:         true,
		})
		if err != nil {
			t.Fatalf("%s: Create failed: %v", tc.name, err)
		}
		if task.IntervalMinutes != tc.want {
			t.Errorf("%s: got interval %d, want %d", tc.name, task.IntervalMinutes, tc.want)
		}
	}

	// Verify clamping on Update as well
	all := eng.List("ws-clamp")
	upd, err := eng.Update("ws-clamp", all[0].ID, TaskPatch{IntervalMinutes: intPtr(2)})
	if err != nil {
		t.Fatalf("Update low interval failed: %v", err)
	}
	if upd.IntervalMinutes != MinIntervalMinutes {
		t.Fatalf("expected clamped interval %d, got %d", MinIntervalMinutes, upd.IntervalMinutes)
	}
	upd, err = eng.Update("ws-clamp", all[0].ID, TaskPatch{IntervalMinutes: intPtr(50000)})
	if err != nil {
		t.Fatalf("Update high interval failed: %v", err)
	}
	if upd.IntervalMinutes != MaxIntervalMinutes {
		t.Fatalf("expected clamped interval %d, got %d", MaxIntervalMinutes, upd.IntervalMinutes)
	}
}

func TestPersistenceReloadAndFilePermissions(t *testing.T) {
	dataDir := t.TempDir()
	eng, err := NewEngine(dataDir, nil, func(ctx context.Context, task Task) (string, error) {
		return "Graph rebuilt cleanly", nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	task, err := eng.Create("ws-persist", Task{
		Name:            "Hourly Graph",
		Kind:            KindGraphRefresh,
		IntervalMinutes: 60,
		Enabled:         true,
		LayerID:         "api",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	ran, err := eng.RunNow(context.Background(), "ws-persist", task.ID)
	if err != nil {
		t.Fatalf("RunNow failed: %v", err)
	}

	// Verify schedules.json exists with 0600 permissions and expected JSON fields
	schedPath := filepath.Join(dataDir, "schedules.json")
	info, err := os.Stat(schedPath)
	if err != nil {
		t.Fatalf("stat schedules.json failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected schedules.json perm 0600, got %o", perm)
	}
	raw, err := os.ReadFile(schedPath)
	if err != nil {
		t.Fatalf("read schedules.json failed: %v", err)
	}
	for _, key := range []string{`"workspaceId"`, `"intervalMinutes"`, `"layerId"`, `"lastRunAt"`, `"nextRunAt"`, `"lastStatus"`, `"lastSummary"`, `"runCount"`, `"durationSec"`, `"createdAt"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("expected JSON key %s in schedules.json", key)
		}
	}

	// Reload into a fresh Engine instance
	reloaded, err := NewEngine(dataDir, nil, nil)
	if err != nil {
		t.Fatalf("reload NewEngine failed: %v", err)
	}
	got, ok := reloaded.Get("ws-persist", task.ID)
	if !ok {
		t.Fatalf("expected reloaded task %s to exist", task.ID)
	}
	if got.Name != ran.Name || got.Kind != ran.Kind || got.RunCount != 1 ||
		got.LastStatus != StatusOK || got.LastSummary != "Graph rebuilt cleanly" ||
		len(got.History) != 1 || !got.History[0].OK {
		t.Fatalf("reloaded task mismatch:\ngot:  %+v\nwant: %+v", got, ran)
	}
	if got.LastRunAt == nil || got.NextRunAt == nil {
		t.Fatalf("expected LastRunAt and NextRunAt to be persisted")
	}
}

func TestRunNowSuccessErrorEventsAndOverlapGuard(t *testing.T) {
	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	eng, err := NewEngine(dataDir, eventBus, nil)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	task, err := eng.Create("ws-run", Task{
		Name:            "Quality Check",
		Kind:            KindQualityGate,
		IntervalMinutes: 15,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Missing executor error
	if _, err := eng.RunNow(context.Background(), "ws-run", task.ID); !errors.Is(err, ErrNoExecutor) {
		t.Fatalf("expected ErrNoExecutor when executor is nil, got %v", err)
	}

	// Success run
	eng.SetExecutor(func(ctx context.Context, tk Task) (string, error) {
		return "All 4 checks passed", nil
	})
	res, err := eng.RunNow(context.Background(), "ws-run", task.ID)
	if err != nil {
		t.Fatalf("RunNow success failed: %v", err)
	}
	if res.LastStatus != StatusOK || res.LastSummary != "All 4 checks passed" || res.RunCount != 1 {
		t.Fatalf("unexpected success task state: %+v", res)
	}
	if len(res.History) != 1 || !res.History[0].OK {
		t.Fatalf("unexpected history: %+v", res.History)
	}

	// Error run
	boom := errors.New("go test failed with exit code 1")
	eng.SetExecutor(func(ctx context.Context, tk Task) (string, error) {
		return "", boom
	})
	resErr, err := eng.RunNow(context.Background(), "ws-run", task.ID)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if resErr.LastStatus != StatusError || resErr.LastSummary != boom.Error() || resErr.RunCount != 2 {
		t.Fatalf("unexpected error task state: %+v", resErr)
	}
	if len(resErr.History) != 2 || resErr.History[1].OK {
		t.Fatalf("unexpected error history: %+v", resErr.History)
	}

	// Verify EventBus received EventTask then EventError
	evs := eventBus.History("ws-run", 10)
	if len(evs) != 2 {
		t.Fatalf("expected 2 bus events, got %d", len(evs))
	}
	if evs[0].Type != bus.EventTask || evs[1].Type != bus.EventError {
		t.Fatalf("expected [task, error] events, got [%s, %s]", evs[0].Type, evs[1].Type)
	}

	// Verify non-overlapping per-task execution guard
	started := make(chan struct{})
	release := make(chan struct{})
	eng.SetExecutor(func(ctx context.Context, tk Task) (string, error) {
		close(started)
		<-release
		return "done", nil
	})

	doneCh := make(chan error, 1)
	go func() {
		_, runErr := eng.RunNow(context.Background(), "ws-run", task.ID)
		doneCh <- runErr
	}()

	<-started

	// Live status should show running
	live, ok := eng.Get("ws-run", task.ID)
	if !ok || live.LastStatus != StatusRunning {
		t.Fatalf("expected live status %q while running, got %q", StatusRunning, live.LastStatus)
	}

	// Second concurrent RunNow must be rejected with ErrAlreadyRunning
	if _, err := eng.RunNow(context.Background(), "ws-run", task.ID); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("expected ErrAlreadyRunning, got %v", err)
	}

	close(release)
	if err := <-doneCh; err != nil {
		t.Fatalf("first RunNow failed: %v", err)
	}
}

func TestHistoryCappedAt15(t *testing.T) {
	dataDir := t.TempDir()
	var counter atomic.Int32
	eng, err := NewEngine(dataDir, nil, func(ctx context.Context, task Task) (string, error) {
		n := counter.Add(1)
		return fmt.Sprintf("run-%d", n), nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	task, err := eng.Create("ws-hist", Task{
		Name:            "Audit",
		Kind:            KindRepoAudit,
		IntervalMinutes: 10,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	const totalRuns = 20
	var last Task
	for i := 0; i < totalRuns; i++ {
		last, err = eng.RunNow(context.Background(), "ws-hist", task.ID)
		if err != nil {
			t.Fatalf("RunNow %d failed: %v", i+1, err)
		}
	}

	if last.RunCount != totalRuns {
		t.Fatalf("expected RunCount %d, got %d", totalRuns, last.RunCount)
	}
	if len(last.History) != MaxHistoryEntries {
		t.Fatalf("expected history length %d, got %d", MaxHistoryEntries, len(last.History))
	}
	if last.History[0].Summary != "run-6" || last.History[MaxHistoryEntries-1].Summary != "run-20" {
		t.Fatalf("unexpected history window: first=%q last=%q", last.History[0].Summary, last.History[MaxHistoryEntries-1].Summary)
	}

	// Verify cap survives persistence reload
	reloaded, err := NewEngine(dataDir, nil, nil)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	got, ok := reloaded.Get("ws-hist", task.ID)
	if !ok || len(got.History) != MaxHistoryEntries || got.History[0].Summary != "run-6" {
		t.Fatalf("reloaded history mismatch: %+v", got.History)
	}
}

func TestTickDueTaskScheduling(t *testing.T) {
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var executedIDs []string
	var execMu sync.Mutex

	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		execMu.Lock()
		executedIDs = append(executedIDs, task.ID)
		execMu.Unlock()
		return "tick-ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	eng.nowFn = func() time.Time { return baseTime }

	t10, err := eng.Create("ws-tick", Task{
		Name:            "Every 10m",
		Kind:            KindGraphRefresh,
		IntervalMinutes: 10,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create t10 failed: %v", err)
	}
	t30, err := eng.Create("ws-tick", Task{
		Name:            "Every 30m",
		Kind:            KindRepoAudit,
		IntervalMinutes: 30,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create t30 failed: %v", err)
	}
	_, err = eng.Create("ws-tick", Task{
		Name:            "Disabled",
		Kind:            KindQualityGate,
		IntervalMinutes: 5,
		Enabled:         false,
	})
	if err != nil {
		t.Fatalf("Create disabled failed: %v", err)
	}

	// Before any task is due
	if n := eng.Tick(context.Background(), baseTime.Add(9*time.Minute)); n != 0 {
		t.Fatalf("expected 0 due tasks at +9m, got %d", n)
	}

	// At +10m, only t10 is due
	if n := eng.Tick(context.Background(), baseTime.Add(10*time.Minute)); n != 1 {
		t.Fatalf("expected 1 due task at +10m, got %d", n)
	}
	eng.WaitIdle()
	got10, _ := eng.Get("ws-tick", t10.ID)
	if got10.RunCount != 1 || got10.NextRunAt == nil || !got10.NextRunAt.Equal(baseTime.Add(20*time.Minute)) {
		t.Fatalf("unexpected t10 after +10m tick: runCount=%d nextRunAt=%v", got10.RunCount, got10.NextRunAt)
	}

	// At +15m, nothing is due again
	if n := eng.Tick(context.Background(), baseTime.Add(15*time.Minute)); n != 0 {
		t.Fatalf("expected 0 due tasks at +15m, got %d", n)
	}

	// At +30m, both t10 (due at +20m) and t30 (due at +30m) are due
	if n := eng.Tick(context.Background(), baseTime.Add(30*time.Minute)); n != 2 {
		t.Fatalf("expected 2 due tasks at +30m, got %d", n)
	}
	eng.WaitIdle()
	got10, _ = eng.Get("ws-tick", t10.ID)
	got30, _ := eng.Get("ws-tick", t30.ID)
	if got10.RunCount != 2 || got30.RunCount != 1 {
		t.Fatalf("unexpected run counts after +30m: t10=%d t30=%d", got10.RunCount, got30.RunCount)
	}

	// Canceled context must not execute due tasks
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if n := eng.Tick(canceledCtx, baseTime.Add(2*time.Hour)); n != 0 {
		t.Fatalf("expected 0 tasks on canceled context, got %d", n)
	}
}

func TestStartStopsCleanlyOnCancel(t *testing.T) {
	var runs atomic.Int32
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		runs.Add(1)
		return "bg-ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	eng.tickInterval = 15 * time.Millisecond

	task, err := eng.Create("ws-bg", Task{
		Name:            "Fast BG",
		Kind:            KindRepoAudit,
		IntervalMinutes: 5,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	// Make task immediately due
	past := time.Now().UTC().Add(-1 * time.Minute)
	eng.mu.Lock()
	eng.tasks[0].NextRunAt = &past
	eng.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	eng.Start(ctx)
	// Second Start call while active must be a safe no-op
	eng.Start(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() == 0 {
		cancel()
		t.Fatalf("expected background Start ticker to execute due task %s", task.ID)
	}

	cancel()
	eng.mu.RLock()
	done := eng.stopDone
	eng.mu.RUnlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("Start loop did not stop cleanly after context cancel")
	}
}

func TestDefaultExecutorIntegration(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	// Seed a tiny Go file in repoDir for codegraph & audit
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Demo Repo", repoDir, "Test", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "pass-layer", Name: "Pass Layer", Path: repoDir, PostHook: "echo quality-ok"},
		{ID: "fail-layer", Name: "Fail Layer", Path: repoDir, PostHook: "echo boom && exit 1"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("telemetry.NewTracker: %v", err)
	}

	execFn := DefaultExecutor(cfgStore, nil, hStore, tracker)

	// 1. repo_audit
	summary, err := execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Audit",
		Kind:        KindRepoAudit,
	})
	if err != nil || !strings.Contains(summary, "AI-Readiness Audit") {
		t.Fatalf("repo_audit unexpected result: summary=%q err=%v", summary, err)
	}

	// 2. graph_refresh (layer mode)
	summary, err = execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Graph Refresh Layer",
		Kind:        KindGraphRefresh,
		LayerID:     "pass-layer",
	})
	if err != nil || !strings.Contains(summary, "Code-Graph") {
		t.Fatalf("graph_refresh layer unexpected result: summary=%q err=%v", summary, err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".zenit-graph", "graph.json")); err != nil {
		t.Fatalf("expected .zenit-graph/graph.json to be created: %v", err)
	}

	// 3. quality_gate passing layer
	summary, err = execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "QG Pass",
		Kind:        KindQualityGate,
		LayerID:     "pass-layer",
	})
	if err != nil || !strings.Contains(summary, "bestanden") {
		t.Fatalf("quality_gate pass unexpected result: summary=%q err=%v", summary, err)
	}

	// 4. quality_gate failing layer returns error
	summary, err = execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "QG Fail",
		Kind:        KindQualityGate,
		LayerID:     "fail-layer",
	})
	if err == nil || !strings.Contains(summary, "fehlgeschlagen") {
		t.Fatalf("quality_gate fail expected error, got summary=%q err=%v", summary, err)
	}

	// 5. safety_handoff healthy -> no handoff created
	summary, err = execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Safety Watch",
		Kind:        KindSafetyHandoff,
		Model:       "claude-sonnet-4-6",
	})
	if err != nil || !strings.Contains(summary, "kein Safety-Handoff nötig") {
		t.Fatalf("safety_handoff healthy unexpected result: summary=%q err=%v", summary, err)
	}
	if _, found := hStore.Latest(ws.ID); found {
		t.Fatalf("expected no handoff to be created while pressure is healthy")
	}

	// 6. safety_handoff under high token pressure (>=75% of 180k = 135k) -> creates context_threshold handoff
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "claude-code",
		Model:        "claude-sonnet-4-6",
		InputTokens:  120000,
		OutputTokens: 30000,
		TotalTokens:  150000,
	})
	summary, err = execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Safety Watch",
		Kind:        KindSafetyHandoff,
		Model:       "claude-sonnet-4-6",
	})
	if err != nil || !strings.Contains(summary, "Safety-Handoff") {
		t.Fatalf("safety_handoff triggered unexpected result: summary=%q err=%v", summary, err)
	}
	latest, found := hStore.Latest(ws.ID)
	if !found || latest.Trigger != handoff.TriggerContextThreshold {
		t.Fatalf("expected context_threshold handoff to be persisted, found=%v rec=%+v", found, latest)
	}

	// 7. custom_prompt error checks (nil runner)
	if _, err := execFn(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Custom",
		Kind:        KindCustomPrompt,
		Prompt:      "Check lint",
	}); err == nil {
		t.Fatalf("expected error when runner is nil")
	}
}

func TestConcurrentRaceSafety(t *testing.T) {
	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	eng, err := NewEngine(dataDir, eventBus, func(ctx context.Context, task Task) (string, error) {
		time.Sleep(2 * time.Millisecond)
		return "ok:" + task.ID, nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	var seedIDs []string
	for i := 0; i < 6; i++ {
		tk, err := eng.Create("ws-race", Task{
			Name:            fmt.Sprintf("Task-%d", i),
			Kind:            KindRepoAudit,
			IntervalMinutes: 5,
			Enabled:         true,
		})
		if err != nil {
			t.Fatalf("Create seed %d failed: %v", i, err)
		}
		seedIDs = append(seedIDs, tk.ID)
	}

	var wg sync.WaitGroup
	for g := 0; g < 12; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for step := 0; step < 10; step++ {
				id := seedIDs[(worker+step)%len(seedIDs)]
				switch (worker + step) % 5 {
				case 0:
					_ = eng.List("ws-race")
					_, _ = eng.Get("ws-race", id)
				case 1:
					_, _ = eng.RunNow(context.Background(), "ws-race", id)
				case 2:
					_ = eng.Tick(context.Background(), time.Now().UTC().Add(time.Hour))
				case 3:
					_, _ = eng.Update("ws-race", id, TaskPatch{
						IntervalMinutes: intPtr(5 + (step % 15)),
					})
				case 4:
					created, err := eng.Create("ws-race", Task{
						Name:            fmt.Sprintf("Temp-%d-%d", worker, step),
						Kind:            KindGraphRefresh,
						IntervalMinutes: 10,
						Enabled:         false,
					})
					if err == nil {
						_ = eng.Delete("ws-race", created.ID)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	eng.WaitIdle()

	// Ensure persistence remains valid JSON after heavy concurrent mutations
	reloaded, err := NewEngine(dataDir, nil, nil)
	if err != nil {
		t.Fatalf("reload after concurrent test failed: %v", err)
	}
	if len(reloaded.List("ws-race")) != len(seedIDs) {
		t.Fatalf("expected %d seed tasks remaining, got %d", len(seedIDs), len(reloaded.List("ws-race")))
	}
}

func TestCronParsingMatchingAndNext(t *testing.T) {
	// 1. Step expressions (*/15 * * * *)
	sched, err := ParseCron("*/15 * * * *")
	if err != nil {
		t.Fatalf("ParseCron */15: %v", err)
	}
	base := time.Date(2026, 6, 10, 14, 7, 30, 0, time.UTC)
	next, err := sched.Next(base)
	if err != nil {
		t.Fatalf("Next */15: %v", err)
	}
	want := time.Date(2026, 6, 10, 14, 15, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("Next(*/15) = %v, want %v", next, want)
	}

	// 2. Lists and ranges (5,30 9-17 * * 1-5 -> weekdays 09:05, 09:30, ..., 17:30)
	weekdaySched, err := ParseCron("5,30 9-17 * * 1-5")
	if err != nil {
		t.Fatalf("ParseCron weekday: %v", err)
	}
	// 2026-06-12 is Friday; at 17:30 next run must jump over Sat/Sun to Monday 2026-06-15 09:05
	friEvening := time.Date(2026, 6, 12, 17, 30, 0, 0, time.UTC)
	nextMon, err := weekdaySched.Next(friEvening)
	if err != nil {
		t.Fatalf("Next weekday: %v", err)
	}
	wantMon := time.Date(2026, 6, 15, 9, 5, 0, 0, time.UTC)
	if !nextMon.Equal(wantMon) {
		t.Fatalf("Next(weekday) = %v (%s), want %v (%s)", nextMon, nextMon.Weekday(), wantMon, wantMon.Weekday())
	}

	// 3. Sunday as 7 and @daily shortcut
	sun7, err := ParseCron("0 3 * * 7")
	if err != nil {
		t.Fatalf("ParseCron dow=7: %v", err)
	}
	if nextSun, err := sun7.Next(time.Date(2026, 6, 13, 3, 0, 0, 0, time.UTC)); err != nil || !nextSun.Equal(time.Date(2026, 6, 14, 3, 0, 0, 0, time.UTC)) {
		t.Fatal("expected dow=7 to match Sunday")
	}
	daily, err := ParseCron("@daily")
	if err != nil {
		t.Fatalf("ParseCron @daily: %v", err)
	}
	nextDaily, err := daily.Next(time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC))
	if err != nil || !nextDaily.Equal(time.Date(2026, 6, 11, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected @daily next: %v (err=%v)", nextDaily, err)
	}

	// 4. Leap day (0 0 29 2 *) resolves quickly without slow linear scan
	leap, err := ParseCron("0 0 29 2 *")
	if err != nil {
		t.Fatalf("ParseCron leap day: %v", err)
	}
	nextLeap, err := leap.Next(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || !nextLeap.Equal(time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected 2028-02-29 00:00 UTC, got %v (err=%v)", nextLeap, err)
	}

	// 5. Invalid cron expressions rejected
	for _, bad := range []string{"", "* * *", "60 * * * *", "* 24 * * *", "*/0 * * * *", "10-5 * * * *", "0 0 31 2 *"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("expected ParseCron(%q) to fail", bad)
		}
	}
}

func TestTickNonBlockingAsyncDispatchAndPerTaskGuard(t *testing.T) {
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	var slowRuns atomic.Int32
	var fastRuns atomic.Int32
	fastDone := make(chan struct{})

	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		if task.Name == "Slow Task" {
			slowRuns.Add(1)
			close(slowStarted)
			<-releaseSlow
			return "slow-done", nil
		}
		fastRuns.Add(1)
		close(fastDone)
		return "fast-done", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.nowFn = func() time.Time { return baseTime }

	slowTask, err := eng.Create("ws-async", Task{
		Name:            "Slow Task",
		Kind:            KindRepoAudit,
		IntervalMinutes: 10,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create slow: %v", err)
	}
	_, err = eng.Create("ws-async", Task{
		Name:            "Fast Task",
		Kind:            KindGraphRefresh,
		IntervalMinutes: 20,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create fast: %v", err)
	}

	// Tick at +10m: must return IMMEDIATELY without waiting for Slow Task to finish!
	t0 := time.Now()
	n := eng.Tick(context.Background(), baseTime.Add(10*time.Minute))
	elapsed := time.Since(t0)
	if n != 1 {
		t.Fatalf("expected 1 dispatched task, got %d", n)
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("Tick blocked instead of dispatching asynchronously (took %v)", elapsed)
	}

	select {
	case <-slowStarted:
	case <-time.After(time.Second):
		t.Fatal("slow task did not start in background")
	}

	// While Slow Task is still running:
	// - Re-ticking at +10m must NOT double-dispatch Slow Task
	if n2 := eng.Tick(context.Background(), baseTime.Add(10*time.Minute)); n2 != 0 {
		t.Fatalf("expected 0 dispatched while slow task is already running, got %d", n2)
	}
	// - Ticking at +20m MUST dispatch Fast Task independently without waiting for Slow Task!
	if n3 := eng.Tick(context.Background(), baseTime.Add(20*time.Minute)); n3 != 1 {
		t.Fatalf("expected Fast Task to dispatch while Slow Task is running, got %d", n3)
	}
	select {
	case <-fastDone:
	case <-time.After(time.Second):
		t.Fatal("fast task did not complete independently while slow task was blocked")
	}

	// Release Slow Task and wait for clean completion
	close(releaseSlow)
	eng.WaitIdle()

	if slowRuns.Load() != 1 || fastRuns.Load() != 1 {
		t.Fatalf("expected exactly 1 run each, got slow=%d fast=%d", slowRuns.Load(), fastRuns.Load())
	}
	gotSlow, _ := eng.Get("ws-async", slowTask.ID)
	if gotSlow.RunCount != 1 || gotSlow.LastStatus != StatusOK {
		t.Fatalf("unexpected final slow task state: %+v", gotSlow)
	}
}

func TestCronScheduleAndStartupMissedRunCoalesce(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Now().UTC().Truncate(time.Minute)

	// Seed schedules.json with two stale enabled tasks whose NextRunAt is 48 hours in the past
	staleTime := now.Add(-48 * time.Hour)
	seed := []Task{
		{
			ID:              "sched-stale-interval",
			WorkspaceID:     "ws-coalesce",
			Name:            "Stale Interval",
			Kind:            KindRepoAudit,
			IntervalMinutes: 30,
			Enabled:         true,
			NextRunAt:       &staleTime,
			CreatedAt:       staleTime.Add(-time.Hour),
		},
		{
			ID:              "sched-stale-cron",
			WorkspaceID:     "ws-coalesce",
			Name:            "Stale Cron",
			Kind:            KindGraphRefresh,
			IntervalMinutes: 60,
			CronExpr:        "*/15 * * * *",
			Enabled:         true,
			NextRunAt:       &staleTime,
			CreatedAt:       staleTime.Add(-time.Hour),
		},
	}
	raw, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "schedules.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	var ran atomic.Int32
	eng, err := NewEngine(dataDir, nil, func(ctx context.Context, task Task) (string, error) {
		ran.Add(1)
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// On startup, both stale NextRunAt timestamps must be coalesced into the future
	for _, id := range []string{"sched-stale-interval", "sched-stale-cron"} {
		tk, ok := eng.Get("ws-coalesce", id)
		if !ok || tk.NextRunAt == nil || !tk.NextRunAt.After(now) {
			t.Fatalf("expected startup coalesce to advance %s NextRunAt past %v, got %+v", id, now, tk.NextRunAt)
		}
		if tk.TimeoutMinutes != DefaultTimeoutMinutes {
			t.Fatalf("expected default TimeoutMinutes=%d on %s, got %d", DefaultTimeoutMinutes, id, tk.TimeoutMinutes)
		}
	}

	// Immediate Tick at now must NOT fire a stampede of missed runs
	if n := eng.Tick(context.Background(), now); n != 0 {
		t.Fatalf("expected 0 stampede runs after startup coalesce, got %d", n)
	}
	eng.WaitIdle()
	if ran.Load() != 0 {
		t.Fatalf("expected 0 executions after startup coalesce, got %d", ran.Load())
	}

	// Reject invalid CronExpr on Create and Update
	if _, err := eng.Create("ws-coalesce", Task{Name: "Bad Cron", Kind: KindRepoAudit, CronExpr: "not a cron", Enabled: true}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid cron on Create, got %v", err)
	}
	if _, err := eng.Update("ws-coalesce", "sched-stale-cron", TaskPatch{CronExpr: strPtr("99 * * * *")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid cron on Update, got %v", err)
	}
}

type mockScheduledProvider struct {
	mu      sync.Mutex
	id      string
	lastReq providers.RunRequest
	output  string
	runErr  error
}

func (m *mockScheduledProvider) ID() string     { return m.id }
func (m *mockScheduledProvider) Name() string   { return "MockScheduled" }
func (m *mockScheduledProvider) Binary() string { return "mock" }
func (m *mockScheduledProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: m.id, Name: m.Name(), Found: true}
}
func (m *mockScheduledProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return nil, errors.New("not implemented")
}
func (m *mockScheduledProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (m *mockScheduledProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	m.mu.Lock()
	m.lastReq = req
	out := m.output
	err := m.runErr
	m.mu.Unlock()
	if out != "" && onLine != nil {
		onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: out, Raw: out})
	}
	return err
}

func TestExecuteCustomPromptResolvesLayerWaitsJobAndUsesScheduledMode(t *testing.T) {
	dataDir := t.TempDir()
	parentDir := t.TempDir()
	rootRepo := filepath.Join(parentDir, "my-backend")
	layerRepo := filepath.Join(parentDir, "Zenit-Frontend")
	if err := os.MkdirAll(rootRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layerRepo, 0o755); err != nil {
		t.Fatal(err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("MultiRepo", rootRepo, "Test", "mock-sched")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	// Configure layer with lowercase sibling path "../zenit-frontend" so config.ResolveLayerPath resolves to Zenit-Frontend
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "fe", Name: "Frontend", Role: "frontend", Path: "../zenit-frontend"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, cfgStore)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	mockProv := &mockScheduledProvider{
		id:     "mock-sched",
		output: "Security audit passed with 0 critical findings.",
	}
	reg.Register(mockProv)

	wsRunner := runner.New(eventBus, reg, cfgStore, tracker, guardian, collector)
	execFn := DefaultExecutor(cfgStore, wsRunner, nil, tracker)

	// 1. Successful scheduled custom_prompt
	summary, err := execFn(context.Background(), Task{
		ID:             "sched-cp-1",
		WorkspaceID:    ws.ID,
		Name:           "Nightly UI Audit",
		Kind:           KindCustomPrompt,
		LayerID:        "fe",
		Prompt:         "Check UI accessibility",
		Provider:       "mock-sched",
		TimeoutMinutes: 5,
	})
	if err != nil {
		t.Fatalf("executeCustomPrompt failed: %v (summary=%q)", err, summary)
	}
	if !strings.Contains(summary, "abgeschlossen") || !strings.Contains(summary, "Security audit passed") {
		t.Fatalf("expected completion status + output snippet in summary, got %q", summary)
	}
	mockProv.mu.Lock()
	gotReq := mockProv.lastReq
	mockProv.mu.Unlock()
	if gotReq.Mode != "scheduled" {
		t.Fatalf("expected Mode=scheduled, got %q", gotReq.Mode)
	}
	if filepath.Clean(gotReq.WorkspacePath) != filepath.Clean(layerRepo) {
		t.Fatalf("expected resolved layer path %q, got %q", layerRepo, gotReq.WorkspacePath)
	}

	// 2. Failing scheduled custom_prompt reports failure instead of silently succeeding on enqueue
	mockProv.mu.Lock()
	mockProv.output = ""
	mockProv.runErr = errors.New("linter found 3 errors")
	mockProv.mu.Unlock()

	failSummary, err := execFn(context.Background(), Task{
		ID:          "sched-cp-2",
		WorkspaceID: ws.ID,
		Name:        "Failing Audit",
		Kind:        KindCustomPrompt,
		Prompt:      "Run audit",
		Provider:    "mock-sched",
	})
	if err == nil {
		t.Fatalf("expected error from failed custom_prompt job, got nil (summary=%q)", failSummary)
	}
	if !strings.Contains(failSummary, "fehlgeschlagen") {
		t.Fatalf("expected failure summary, got %q", failSummary)
	}
}

func TestKindPipelineAndKindScriptExecutors(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("ScriptApp", repoDir, "Test", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "app", Name: "App", Path: repoDir, PostHook: "echo scheduled-script-ok"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Verify DefaultExecutor supports KindScript out of the box
	defExec := DefaultExecutor(cfgStore, nil, nil, nil)
	discovered := scripts.DiscoverWorkspace(func() config.Workspace {
		w, _ := cfgStore.GetWorkspace(ws.ID)
		return w
	}())
	if len(discovered) == 0 {
		t.Fatal("expected discovered post-hook script")
	}

	sum, err := defExec(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Run PostHook",
		Kind:        KindScript,
		ScriptID:    discovered[0].ID,
	})
	if err != nil || !strings.Contains(sum, "scheduled-script-ok") {
		t.Fatalf("KindScript execution failed: summary=%q err=%v", sum, err)
	}

	// DefaultExecutor without PipelineStarter reports clear error for KindPipeline
	if _, err := defExec(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Nightly Pipeline",
		Kind:        KindPipeline,
		Prompt:      "Run nightly verification",
	}); err == nil {
		t.Fatal("expected error for KindPipeline when PipelineStarter is not configured")
	}

	// NewExecutorWithOptions wires KindPipeline cleanly
	var capturedTicket string
	optExec := NewExecutorWithOptions(ExecutorOptions{
		Store: cfgStore,
		PipelineStarter: func(ctx context.Context, w config.Workspace, task Task) (string, error) {
			capturedTicket = task.Prompt
			return "Pipeline pipe-42 gestartet", nil
		},
	})
	pipeSum, err := optExec(context.Background(), Task{
		WorkspaceID: ws.ID,
		Name:        "Nightly Pipeline",
		Kind:        KindPipeline,
		Prompt:      "Nightly full-stack audit",
	})
	if err != nil || pipeSum != "Pipeline pipe-42 gestartet" || capturedTicket != "Nightly full-stack audit" {
		t.Fatalf("KindPipeline unexpected result: summary=%q err=%v ticket=%q", pipeSum, err, capturedTicket)
	}
}

func TestMaxRetriesClampingAndBackoff(t *testing.T) {
	var attempts atomic.Int32
	var failUntil atomic.Int32

	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		n := attempts.Add(1)
		if n <= failUntil.Load() {
			return fmt.Sprintf("transient error on attempt %d", n), fmt.Errorf("boom-%d", n)
		}
		return fmt.Sprintf("succeeded on attempt %d", n), nil
	})
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}
	eng.retryBackoff = time.Millisecond

	// Clamping checks on Create and Update.
	tLow, err := eng.Create("ws-retry", Task{Name: "Low", Kind: KindRepoAudit, MaxRetries: -5, Enabled: true})
	if err != nil || tLow.MaxRetries != 0 {
		t.Fatalf("expected MaxRetries clamped to 0, got %d (err=%v)", tLow.MaxRetries, err)
	}
	tHigh, err := eng.Create("ws-retry", Task{Name: "High", Kind: KindRepoAudit, MaxRetries: 99, Enabled: true})
	if err != nil || tHigh.MaxRetries != 2 {
		t.Fatalf("expected MaxRetries clamped to 2, got %d (err=%v)", tHigh.MaxRetries, err)
	}
	tUpd, err := eng.Update("ws-retry", tLow.ID, TaskPatch{MaxRetries: intPtr(1)})
	if err != nil || tUpd.MaxRetries != 1 {
		t.Fatalf("expected updated MaxRetries=1, got %d (err=%v)", tUpd.MaxRetries, err)
	}

	// Case 1: MaxRetries=2, fails twice, succeeds on 3rd attempt.
	attempts.Store(0)
	failUntil.Store(2)
	ran, err := eng.RunNow(context.Background(), "ws-retry", tHigh.ID)
	if err != nil {
		t.Fatalf("expected task to succeed on 3rd attempt, got err=%v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}
	if ran.LastStatus != StatusOK || ran.RunCount != 1 || !strings.Contains(ran.LastSummary, "succeeded on attempt 3") {
		t.Fatalf("unexpected task result after retry recovery: %+v", ran)
	}

	// Case 2: MaxRetries=1, always fails -> 2 attempts total, StatusError.
	attempts.Store(0)
	failUntil.Store(10)
	ranFail, err := eng.RunNow(context.Background(), "ws-retry", tUpd.ID)
	if err == nil {
		t.Fatalf("expected error after exhausting retries")
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 initial + 1 retry), got %d", attempts.Load())
	}
	if ranFail.LastStatus != StatusError || ranFail.RunCount != 1 {
		t.Fatalf("unexpected task state after exhausted retries: %+v", ranFail)
	}

	// Case 3: MaxRetries=0 -> single attempt only.
	tZero, err := eng.Create("ws-retry", Task{Name: "Zero", Kind: KindRepoAudit, MaxRetries: 0, Enabled: true})
	if err != nil {
		t.Fatalf("Create Zero failed: %v", err)
	}
	attempts.Store(0)
	failUntil.Store(10)
	if _, err := eng.RunNow(context.Background(), "ws-retry", tZero.ID); err == nil {
		t.Fatalf("expected error for MaxRetries=0")
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected exactly 1 attempt for MaxRetries=0, got %d", attempts.Load())
	}
}

func TestLoadAndTickSkipEventTriggeredTasks(t *testing.T) {
	dataDir := t.TempDir()
	stale := time.Now().UTC().Add(-time.Hour)
	seed := []Task{
		{ID: "sched-ev-nil", WorkspaceID: "ws-ev", Name: "Rollback", Kind: KindRepoAudit, IntervalMinutes: 30, Enabled: true, TriggerEvent: TriggerDeployFailed},
		{ID: "sched-ev-stale", WorkspaceID: "ws-ev", Name: "Legacy", Kind: KindRepoAudit, IntervalMinutes: 30, Enabled: true, TriggerEvent: TriggerDeployFailed, NextRunAt: &stale},
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "schedules.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var ran atomic.Int32
	eng, err := NewEngine(dataDir, nil, func(ctx context.Context, task Task) (string, error) {
		ran.Add(1)
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	for _, id := range []string{"sched-ev-nil", "sched-ev-stale"} {
		if tk, _ := eng.Get("ws-ev", id); tk.NextRunAt != nil {
			t.Fatalf("expected nil NextRunAt for event task %s after load, got %v", id, tk.NextRunAt)
		}
	}
	if n := eng.Tick(context.Background(), time.Now().Add(48*time.Hour)); n != 0 {
		t.Fatalf("expected no timer dispatch for event tasks, got %d", n)
	}
	eng.WaitIdle()
	if ran.Load() != 0 {
		t.Fatalf("expected 0 executions, got %d", ran.Load())
	}
}

func TestPipelineCompletedNeverTriggersPipelineAutomation(t *testing.T) {
	var ran []string
	var mu sync.Mutex
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		ran = append(ran, task.Name)
		mu.Unlock()
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	loop := Task{Name: "Follow-up pipeline", Kind: KindPipeline, Prompt: "x", Enabled: true, TriggerEvent: TriggerPipelineCompleted}
	if _, err := eng.Create("ws-loop", loop); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("Create must reject a pipeline automation on pipeline.completed, got %v", err)
	}
	loop.TriggerEvent = ""
	created, err := eng.Create("ws-loop", loop)
	if err != nil {
		t.Fatalf("Create %s: %v", loop.Name, err)
	}
	ev := TriggerPipelineCompleted
	if _, err := eng.Update("ws-loop", created.ID, TaskPatch{TriggerEvent: &ev}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("Update must reject switching a pipeline automation to pipeline.completed, got %v", err)
	}
	if _, err := eng.Create("ws-loop", Task{Name: "Audit after pipeline", Kind: KindRepoAudit, Enabled: true, TriggerEvent: TriggerPipelineCompleted}); err != nil {
		t.Fatalf("Create audit: %v", err)
	}
	// A legacy task persisted before the validation existed is still never dispatched.
	eng.mu.Lock()
	for i := range eng.tasks {
		if eng.tasks[i].ID == created.ID {
			eng.tasks[i].TriggerEvent = TriggerPipelineCompleted
		}
	}
	eng.mu.Unlock()
	if n := eng.TriggerEvent(context.Background(), "ws-loop", TriggerPipelineCompleted); n != 1 {
		t.Fatalf("expected only the audit to be dispatched, got %d", n)
	}
	eng.WaitIdle()
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 1 || ran[0] != "Audit after pipeline" {
		t.Fatalf("pipeline automation on pipeline.completed would re-trigger itself forever, ran %v", ran)
	}
}

// A chain started by pipeline.completed (audit -> onSuccess pipeline) would loop like a direct trigger.
func TestPipelineCompletedChainCannotStartPipelineAutomation(t *testing.T) {
	var ran []string
	var mu sync.Mutex
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		ran = append(ran, task.Name)
		mu.Unlock()
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	pipe, err := eng.Create("ws-chain", Task{Name: "Follow-up pipeline", Kind: KindPipeline, Prompt: "x", Enabled: true})
	if err != nil {
		t.Fatalf("Create pipeline: %v", err)
	}
	audit, err := eng.Create("ws-chain", Task{Name: "Audit after pipeline", Kind: KindRepoAudit, Enabled: true, TriggerEvent: TriggerPipelineCompleted, OnSuccessTaskID: pipe.ID})
	if err != nil {
		t.Fatalf("Create audit: %v", err)
	}
	eng.TriggerEvent(context.Background(), "ws-chain", TriggerPipelineCompleted)
	eng.WaitIdle()
	mu.Lock()
	got := append([]string(nil), ran...)
	ran = nil
	mu.Unlock()
	if len(got) != 1 || got[0] != "Audit after pipeline" {
		t.Fatalf("pipeline.completed chain must not start the pipeline automation, ran %v", got)
	}

	// The same chain started by hand still runs the pipeline.
	if _, err := eng.RunNow(context.Background(), "ws-chain", audit.ID); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	eng.WaitIdle()
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 2 || ran[1] != "Follow-up pipeline" {
		t.Fatalf("manual chain must still reach the pipeline automation, ran %v", ran)
	}
}

func TestDeployAutomationIgnoresDeployEventOfItsOwnEnvironment(t *testing.T) {
	if got := deployTaskEnv(Task{Prompt: "Prod:dry-run | v1.2.3"}); got != "prod" {
		t.Fatalf("deployTaskEnv = %q, want prod", got)
	}
	if got := deployTaskEnv(Task{}); got != "dev" {
		t.Fatalf("deployTaskEnv default = %q, want dev", got)
	}
	e := &Engine{
		exec:        func(context.Context, Task) (string, error) { return "", nil },
		running:     map[string]bool{},
		cancelFuncs: map[string]runningCancel{},
		tasks: []Task{{
			ID: "d1", WorkspaceID: "ws", Enabled: true, Kind: KindDeploy,
			TriggerEvent: TriggerDeploySucceeded, Prompt: "prod",
		}},
	}
	if n := e.triggerEvent(context.Background(), "ws", TriggerDeploySucceeded, "prod"); n != 0 {
		t.Fatalf("prod deploy event re-triggered the prod deploy automation (%d dispatched)", n)
	}
}
