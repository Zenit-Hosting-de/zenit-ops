package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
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

	// Ensure persistence remains valid JSON after heavy concurrent mutations
	reloaded, err := NewEngine(dataDir, nil, nil)
	if err != nil {
		t.Fatalf("reload after concurrent test failed: %v", err)
	}
	if len(reloaded.List("ws-race")) != len(seedIDs) {
		t.Fatalf("expected %d seed tasks remaining, got %d", len(seedIDs), len(reloaded.List("ws-race")))
	}
}
