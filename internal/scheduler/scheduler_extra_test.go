package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func TestCronParsingEdgeCases(t *testing.T) {
	// Shortcuts with casing and surrounding whitespace.
	shortcuts := []struct {
		expr string
		at   time.Time
		want time.Time
	}{
		{"  @HOURLY  ", time.Date(2026, 5, 1, 10, 15, 0, 0, time.UTC), time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)},
		{"@midnight", time.Date(2026, 5, 1, 23, 59, 0, 0, time.UTC), time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)},
		{"@weekly", time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC), time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC)},
		{"@monthly", time.Date(2026, 5, 15, 8, 30, 0, 0, time.UTC), time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range shortcuts {
		sched, err := ParseCron(tc.expr)
		if err != nil {
			t.Fatalf("ParseCron(%q) failed: %v", tc.expr, err)
		}
		got, err := sched.Next(tc.at)
		if err != nil || !got.Equal(tc.want) {
			t.Fatalf("ParseCron(%q).Next(%v) = %v (err=%v), want %v", tc.expr, tc.at, got, err, tc.want)
		}
	}

	// Month names, DOW names, DOW=7 in ranges (5-7 and 7-3), and v/n step syntax.
	named, err := ParseCron("5/15 9 * feb-apr,DEC mon-fri")
	if err != nil {
		t.Fatalf("ParseCron named failed: %v", err)
	}
	if !named.Matches(time.Date(2026, 12, 7, 9, 20, 0, 0, time.UTC)) { // Monday in Dec at 09:20
		t.Fatal("expected named cron to match Monday 2026-12-07 09:20 UTC")
	}
	if named.Matches(time.Date(2026, 12, 7, 10, 20, 0, 0, time.UTC)) {
		t.Fatal("expected hour mismatch to return false")
	}
	if named.Matches(time.Date(2026, 5, 4, 9, 20, 0, 0, time.UTC)) {
		t.Fatal("expected month mismatch to return false")
	}
	if named.Matches(time.Date(2026, 12, 6, 9, 20, 0, 0, time.UTC)) { // Sunday
		t.Fatal("expected weekday mismatch to return false")
	}
	// Next from May should jump across months to December 2026.
	nextNamed, err := named.Next(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	wantNamed := time.Date(2026, 12, 1, 9, 5, 0, 0, time.UTC) // Tuesday Dec 1
	if err != nil || !nextNamed.Equal(wantNamed) {
		t.Fatalf("named.Next = %v (err=%v), want %v", nextNamed, err, wantNamed)
	}

	// DOW range ending with 7 (Fri=5, Sat=6, Sun=7->0).
	weekend, err := ParseCron("0 8 * * 5-7")
	if err != nil {
		t.Fatalf("ParseCron 5-7 failed: %v", err)
	}
	for _, day := range []time.Time{
		time.Date(2026, 6, 12, 8, 0, 0, 0, time.UTC), // Fri
		time.Date(2026, 6, 13, 8, 0, 0, 0, time.UTC), // Sat
		time.Date(2026, 6, 14, 8, 0, 0, 0, time.UTC), // Sun
	} {
		if !weekend.Matches(day) {
			t.Errorf("expected 5-7 to match %s (%s)", day, day.Weekday())
		}
	}
	if weekend.Matches(time.Date(2026, 6, 15, 8, 0, 0, 0, time.UTC)) {
		t.Error("expected 5-7 not to match Monday")
	}

	// DOW range starting with 7 (maps start to 0 -> Sun..Wed).
	sunStart, err := ParseCron("0 8 * * 7-3")
	if err != nil {
		t.Fatalf("ParseCron 7-3 failed: %v", err)
	}
	if !sunStart.Matches(time.Date(2026, 6, 14, 8, 0, 0, 0, time.UTC)) || // Sun
		!sunStart.Matches(time.Date(2026, 6, 17, 8, 0, 0, 0, time.UTC)) || // Wed
		sunStart.Matches(time.Date(2026, 6, 18, 8, 0, 0, 0, time.UTC)) { // Thu
		t.Fatal("unexpected matching behavior for 7-3 DOW range")
	}

	// Standard Vixie cron OR behavior when both DOM and DOW are restricted.
	vixie, err := ParseCron("0 12 15 * 1")
	if err != nil {
		t.Fatalf("ParseCron vixie failed: %v", err)
	}
	if !vixie.Matches(time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)) { // Mon 15th
		t.Fatal("expected match on 15th")
	}
	if !vixie.Matches(time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)) { // Wed 15th (DOM match only)
		t.Fatal("expected DOM-only match when both DOM and DOW restricted")
	}
	if !vixie.Matches(time.Date(2026, 7, 6, 12, 0, 0, 0, time.UTC)) { // Mon 6th (DOW match only)
		t.Fatal("expected DOW-only match when both DOM and DOW restricted")
	}
	if vixie.Matches(time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)) { // Tue 7th (neither)
		t.Fatal("expected no match when neither DOM nor DOW matches")
	}

	// Non-UTC input converts cleanly to UTC.
	plusTwo := time.FixedZone("UTC+2", 2*3600)
	hourly, _ := ParseCron("0 * * * *")
	inLocal := time.Date(2026, 6, 10, 14, 30, 0, 0, plusTwo) // 12:30 UTC
	nextUTC, err := hourly.Next(inLocal)
	wantUTC := time.Date(2026, 6, 10, 13, 0, 0, 0, time.UTC)
	if err != nil || !nextUTC.Equal(wantUTC) {
		t.Fatalf("Next(non-UTC) = %v (err=%v), want %v", nextUTC, err, wantUTC)
	}

	// Direct parseCronField empty field guard.
	if _, _, err := parseCronField("   ", 0, 59, nil, false); err == nil {
		t.Fatal("expected error for empty field in parseCronField")
	}

	// Exhaustive invalid expressions.
	invalid := []string{
		"",
		"   ",
		"* *",
		"0 0 * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * 32 * *",
		"* * * 0 *",
		"* * * 13 *",
		"* * * * 8",
		"1,,2 * * * *",
		",1 * * * *",
		"1, * * * *",
		"*/1/2 * * * *",
		"/5 * * * *",
		"*/ * * * *",
		"*/abc * * * *",
		"*/-2 * * * *",
		"*/0 * * * *",
		"1-2-3 * * * *",
		"-5 * * * *",
		"5- * * * *",
		"foo-5 * * * *",
		"5-bar * * * *",
		"60-65 * * * *",
		"10-5 * * * *",
		"0 0 * * fri-mon",
		"foo * * * *",
		"0 0 31 2 *",
		"0 0 31 4,6,9,11 *",
	}
	for _, expr := range invalid {
		if _, err := ParseCron(expr); err == nil {
			t.Errorf("expected ParseCron(%q) to fail", expr)
		}
	}
}

func TestEngineInitLoadAndBoundaryValidation(t *testing.T) {
	// Empty dataDir.
	if _, err := NewEngine("   ", nil, nil); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty dataDir, got %v", err)
	}

	// dataDir points to a regular file -> MkdirAll fails.
	fileDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEngine(fileDir, nil, nil); err == nil {
		t.Fatal("expected error when dataDir is a file")
	}

	// Empty schedules.json.
	emptyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(emptyDir, "schedules.json"), []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	eng, err := NewEngine(emptyDir, nil, nil)
	if err != nil {
		t.Fatalf("expected empty schedules.json to load cleanly, got %v", err)
	}
	if len(eng.List("")) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(eng.List("")))
	}

	// JSON null schedules.json.
	nullDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(nullDir, "schedules.json"), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	eng, err = NewEngine(nullDir, nil, nil)
	if err != nil {
		t.Fatalf("expected null schedules.json to load cleanly, got %v", err)
	}
	if len(eng.List("")) != 0 {
		t.Fatalf("expected 0 tasks for null JSON, got %d", len(eng.List("")))
	}

	// Corrupt JSON schedules.json.
	corruptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDir, "schedules.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEngine(corruptDir, nil, nil); err == nil {
		t.Fatal("expected error for corrupt schedules.json")
	}

	// Reload normalization: running status cleared, history trimmed to 15, missing NextRunAt set.
	normDir := t.TempDir()
	hist := make([]RunLog, MaxHistoryEntries+5)
	for i := range hist {
		hist[i] = RunLog{Summary: fmt.Sprintf("h-%d", i+1), OK: true}
	}
	seed := []Task{{
		ID:              "sched-norm",
		WorkspaceID:     "ws-norm",
		Name:            "Normalize Me",
		Kind:            KindRepoAudit,
		IntervalMinutes: 1,
		TimeoutMinutes:  999,
		MaxRetries:      50,
		Enabled:         true,
		LastStatus:      StatusRunning,
		NextRunAt:       nil,
		History:         hist,
	}}
	raw, _ := json.Marshal(seed)
	if err := os.WriteFile(filepath.Join(normDir, "schedules.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	eng, err = NewEngine(normDir, nil, nil)
	if err != nil {
		t.Fatalf("NewEngine normDir: %v", err)
	}
	got, ok := eng.Get("", "sched-norm")
	if !ok {
		t.Fatal("expected Get with empty workspaceID to locate task")
	}
	if got.LastStatus != "" {
		t.Fatalf("expected stale running status cleared, got %q", got.LastStatus)
	}
	if got.IntervalMinutes != MinIntervalMinutes || got.TimeoutMinutes != MaxTimeoutMinutes || got.MaxRetries != MaxMaxRetries {
		t.Fatalf("unexpected clamped fields: %+v", got)
	}
	if len(got.History) != MaxHistoryEntries || got.History[0].Summary != "h-6" {
		t.Fatalf("unexpected trimmed history: len=%d first=%q", len(got.History), got.History[0].Summary)
	}
	if got.NextRunAt == nil {
		t.Fatal("expected NextRunAt to be populated on reload")
	}

	// Empty/unknown ID boundary checks.
	if _, ok := eng.Get("ws-norm", ""); ok {
		t.Fatal("expected Get with empty ID to return false")
	}
	if _, err := eng.Update("ws-norm", "", TaskPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty Update ID, got %v", err)
	}
	if err := eng.Delete("ws-norm", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty Delete ID, got %v", err)
	}
	if _, err := eng.RunNow(nil, "ws-norm", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty RunNow ID, got %v", err)
	}
	if _, err := eng.RunNow(context.Background(), "ws-norm", "sched-missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing RunNow ID, got %v", err)
	}
	if n := eng.Tick(nil, time.Time{}); n != 0 {
		t.Fatalf("expected 0 from Tick with nil executor, got %d", n)
	}
}

func TestPauseResumeAndUpdatePatchFields(t *testing.T) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var runs atomic.Int32
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		runs.Add(1)
		return "ran", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.nowFn = func() time.Time { return base }

	task, err := eng.Create("ws-pr", Task{
		Name:            "Pausable",
		Kind:            KindScript,
		IntervalMinutes: 15,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	initialNext := *task.NextRunAt

	// Updating unrelated fields keeps existing NextRunAt.
	upd, err := eng.Update("ws-pr", task.ID, TaskPatch{
		Name:             strPtr("Pausable v2"),
		TimeoutMinutes:   intPtr(45),
		ScriptID:         strPtr("lint"),
		Subagent:         strPtr("code-quality"),
		OnSuccessTaskID:  strPtr("sched-next-ok"),
		OnFailureTaskID:  strPtr("sched-next-err"),
		NotifyWebhookURL: strPtr("http://127.0.0.1:9999/hook"),
		NotifyOn:         strPtr("SUCCESS"),
	})
	if err != nil {
		t.Fatalf("Update fields: %v", err)
	}
	if !upd.NextRunAt.Equal(initialNext) {
		t.Fatalf("expected NextRunAt unchanged (%v), got %v", initialNext, upd.NextRunAt)
	}
	if upd.TimeoutMinutes != 45 || upd.ScriptID != "lint" || upd.Subagent != "code-quality" ||
		upd.OnSuccessTaskID != "sched-next-ok" || upd.OnFailureTaskID != "sched-next-err" ||
		upd.NotifyWebhookURL != "http://127.0.0.1:9999/hook" || upd.NotifyOn != NotifyOnSuccess {
		t.Fatalf("unexpected patched fields: %+v", upd)
	}

	// Pause task -> clears NextRunAt, Tick must skip it.
	paused, err := eng.Update("ws-pr", task.ID, TaskPatch{Enabled: boolPtr(false)})
	if err != nil {
		t.Fatalf("pause failed: %v", err)
	}
	if paused.Enabled || paused.NextRunAt != nil {
		t.Fatalf("expected paused task with nil NextRunAt, got %+v", paused)
	}
	if n := eng.Tick(context.Background(), base.Add(2*time.Hour)); n != 0 {
		t.Fatalf("expected 0 dispatched while paused, got %d", n)
	}

	// Resume task -> recomputes NextRunAt, Tick dispatches when due.
	resumed, err := eng.Update("ws-pr", task.ID, TaskPatch{Enabled: boolPtr(true)})
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if !resumed.Enabled || resumed.NextRunAt == nil || !resumed.NextRunAt.Equal(base.Add(15*time.Minute)) {
		t.Fatalf("unexpected resumed state: %+v", resumed)
	}
	if n := eng.Tick(context.Background(), base.Add(15*time.Minute)); n != 1 {
		t.Fatalf("expected resumed task to dispatch, got %d", n)
	}
	eng.WaitIdle()
	if runs.Load() != 1 {
		t.Fatalf("expected 1 run after resume, got %d", runs.Load())
	}

	// Switch schedule -> event trigger (clears NextRunAt), pause/resume keeps NextRunAt nil.
	evTask, err := eng.Update("ws-pr", task.ID, TaskPatch{
		CronExpr:     strPtr("0 * * * *"),
		TriggerEvent: strPtr(TriggerDeploySucceeded),
	})
	if err != nil {
		t.Fatalf("switch to event trigger: %v", err)
	}
	if evTask.TriggerEvent != TriggerDeploySucceeded || evTask.NextRunAt != nil {
		t.Fatalf("expected event trigger with nil NextRunAt, got %+v", evTask)
	}
	if _, err := eng.Update("ws-pr", task.ID, TaskPatch{Enabled: boolPtr(false)}); err != nil {
		t.Fatalf("pause event task: %v", err)
	}
	if n := eng.TriggerEvent(context.Background(), "ws-pr", TriggerDeploySucceeded); n != 0 {
		t.Fatalf("expected paused event task not to fire, got %d", n)
	}
	resumedEv, err := eng.Update("ws-pr", task.ID, TaskPatch{Enabled: boolPtr(true)})
	if err != nil {
		t.Fatalf("resume event task: %v", err)
	}
	if resumedEv.NextRunAt != nil {
		t.Fatalf("expected resumed event task NextRunAt to stay nil, got %v", resumedEv.NextRunAt)
	}
	if n := eng.TriggerEvent(context.Background(), "ws-pr", TriggerDeploySucceeded); n != 1 {
		t.Fatalf("expected resumed event task to fire, got %d", n)
	}
	eng.WaitIdle()

	// Switch back from event trigger to interval schedule (clearing CronExpr).
	back, err := eng.Update("ws-pr", task.ID, TaskPatch{
		TriggerEvent: strPtr(""),
		CronExpr:     strPtr(""),
	})
	if err != nil {
		t.Fatalf("switch back to schedule: %v", err)
	}
	if back.TriggerEvent != "" || back.CronExpr != "" || back.NextRunAt == nil {
		t.Fatalf("expected restored interval schedule, got %+v", back)
	}
}

func TestEventTriggersAndBusIntegration(t *testing.T) {
	// Normalization and shouldNotify helpers.
	if got := normalizeTriggerEvent("  DEPLOY.SUCCEEDED "); got != TriggerDeploySucceeded {
		t.Fatalf("unexpected normalizeTriggerEvent: %q", got)
	}
	if got := normalizeTriggerEvent("deploy.failed"); got != TriggerDeployFailed {
		t.Fatalf("unexpected normalizeTriggerEvent: %q", got)
	}
	if got := normalizeTriggerEvent("pipeline.completed"); got != TriggerPipelineCompleted {
		t.Fatalf("unexpected normalizeTriggerEvent: %q", got)
	}
	if got := normalizeTriggerEvent("unknown"); got != TriggerSchedule {
		t.Fatalf("unexpected normalizeTriggerEvent fallback: %q", got)
	}
	if got := normalizeNotifyOn("  ERROR "); got != NotifyOnError {
		t.Fatalf("unexpected normalizeNotifyOn: %q", got)
	}
	if got := normalizeNotifyOn("unknown"); got != "" {
		t.Fatalf("unexpected normalizeNotifyOn fallback: %q", got)
	}
	if !shouldNotify("", false) || shouldNotify("", true) {
		t.Fatal("default NotifyOn should fire only on error")
	}
	if !shouldNotify(NotifyOnSuccess, true) || shouldNotify(NotifyOnSuccess, false) {
		t.Fatal("NotifyOnSuccess should fire only on ok")
	}
	if !shouldNotify(NotifyOnAlways, true) || !shouldNotify(NotifyOnAlways, false) {
		t.Fatal("NotifyOnAlways should always fire")
	}

	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	engNoExec, err := NewEngine(dataDir, eventBus, nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if n := engNoExec.TriggerEvent(nil, "", TriggerDeploySucceeded); n != 0 {
		t.Fatalf("expected 0 for empty wsID, got %d", n)
	}
	if n := engNoExec.TriggerEvent(nil, "ws-ev", "nope"); n != 0 {
		t.Fatalf("expected 0 for unknown event, got %d", n)
	}
	if n := engNoExec.TriggerEvent(nil, "ws-ev", TriggerDeploySucceeded); n != 0 {
		t.Fatalf("expected 0 for nil executor, got %d", n)
	}

	var mu sync.Mutex
	var fired []string
	eng, err := NewEngine(t.TempDir(), eventBus, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		fired = append(fired, task.Name)
		mu.Unlock()
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.tickInterval = 15 * time.Millisecond

	_, _ = eng.Create("ws-ev", Task{Name: "OnDeployOK", Kind: KindWebhook, Enabled: true, TriggerEvent: TriggerDeploySucceeded})
	_, _ = eng.Create("ws-ev", Task{Name: "OnDeployFail", Kind: KindWebhook, Enabled: true, TriggerEvent: TriggerDeployFailed})
	_, _ = eng.Create("ws-ev", Task{Name: "OnPipeDone", Kind: KindWebhook, Enabled: true, TriggerEvent: TriggerPipelineCompleted})
	_, _ = eng.Create("ws-ev", Task{Name: "PausedPipe", Kind: KindWebhook, Enabled: false, TriggerEvent: TriggerPipelineCompleted})
	_, _ = eng.Create("ws-other", Task{Name: "OtherWS", Kind: KindWebhook, Enabled: true, TriggerEvent: TriggerDeploySucceeded})

	// Ignored handleBusEvent cases.
	eng.handleBusEvent(context.Background(), bus.Event{WorkspaceID: "", Data: map[string]any{"event": TriggerDeploySucceeded}})
	eng.handleBusEvent(context.Background(), bus.Event{WorkspaceID: "ws-ev", Data: nil})
	eng.handleBusEvent(context.Background(), bus.Event{WorkspaceID: "ws-ev", Data: map[string]any{"event": "something.else"}})
	eng.handleBusEvent(context.Background(), bus.Event{WorkspaceID: "ws-ev", Provider: "pipeline", Data: map[string]any{"pipelineStatus": "RUNNING"}})
	eng.WaitIdle()
	mu.Lock()
	if len(fired) != 0 {
		mu.Unlock()
		t.Fatalf("expected no tasks fired for ignored events, got %v", fired)
	}
	mu.Unlock()

	// Real bus integration via Start(ctx).
	ctx, cancel := context.WithCancel(context.Background())
	eng.Start(ctx)
	defer func() {
		cancel()
		eng.mu.RLock()
		done := eng.stopDone
		eng.mu.RUnlock()
		<-done
	}()

	time.Sleep(50 * time.Millisecond)
	eventBus.Publish(bus.Event{
		WorkspaceID: "ws-ev",
		Type:        bus.EventTask,
		Data:        map[string]any{"event": "  DEPLOY.FAILED "},
	})
	eventBus.Publish(bus.Event{
		WorkspaceID: "ws-ev",
		Provider:    "pipeline",
		Type:        bus.EventTask,
		Data:        map[string]any{"pipelineStatus": "done"},
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(fired)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	eng.WaitIdle()

	mu.Lock()
	got := append([]string(nil), fired...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("expected 2 bus-triggered tasks, got %v", got)
	}

	// Verify TriggerEvent handles semaphore saturation + cancel cleanly.
	prevStatus := StatusOK
	eng.mu.Lock()
	for i := range eng.tasks {
		if eng.tasks[i].Name == "OnDeployOK" {
			eng.tasks[i].LastStatus = prevStatus
		}
	}
	eng.mu.Unlock()

	for i := 0; i < cap(eng.sem); i++ {
		eng.sem <- struct{}{}
	}
	evCtx, evCancel := context.WithCancel(context.Background())
	if n := eng.TriggerEvent(evCtx, "ws-ev", TriggerDeploySucceeded); n != 1 {
		t.Fatalf("expected 1 queued task, got %d", n)
	}
	evCancel()
	eng.WaitIdle()
	for i := 0; i < cap(eng.sem); i++ {
		<-eng.sem
	}
	for _, tk := range eng.List("ws-ev") {
		if tk.Name == "OnDeployOK" && tk.LastStatus != prevStatus {
			t.Fatalf("expected canceled queued event task status reverted to %q, got %q", prevStatus, tk.LastStatus)
		}
	}
}

func TestWorkflowChainingErrorsAndGuards(t *testing.T) {
	if cs := chainStateFromContext(nil); cs.depth != 0 || len(cs.visited) != 0 {
		t.Fatalf("unexpected default chainState: %+v", cs)
	}

	var mu sync.Mutex
	var executed []string
	failSet := map[string]bool{}
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		executed = append(executed, task.Name)
		shouldFail := failSet[task.Name]
		mu.Unlock()
		if shouldFail {
			return "", errors.New("chain failure")
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// 1. Self-chain ignored.
	self, _ := eng.Create("ws-c", Task{Name: "Self", Kind: KindWebhook, Enabled: true})
	_, _ = eng.Update("ws-c", self.ID, TaskPatch{OnSuccessTaskID: &self.ID})
	if _, err := eng.RunNow(context.Background(), "ws-c", self.ID); err != nil {
		t.Fatalf("RunNow self: %v", err)
	}
	eng.WaitIdle()
	mu.Lock()
	if len(executed) != 1 || executed[0] != "Self" {
		mu.Unlock()
		t.Fatalf("expected only [Self], got %v", executed)
	}
	executed = nil
	mu.Unlock()

	// 2. Depth guard: chain T0 -> T1 -> T2 -> T3 -> T4 -> T5 stops after depth=4 (T0..T4).
	chain := make([]Task, maxChainDepth+2)
	for i := len(chain) - 1; i >= 0; i-- {
		nextID := ""
		if i < len(chain)-1 {
			nextID = chain[i+1].ID
		}
		tk, err := eng.Create("ws-c", Task{
			Name:            fmt.Sprintf("T%d", i),
			Kind:            KindWebhook,
			Enabled:         true,
			OnSuccessTaskID: nextID,
		})
		if err != nil {
			t.Fatalf("Create T%d: %v", i, err)
		}
		chain[i] = tk
	}
	if _, err := eng.RunNow(context.Background(), "ws-c", chain[0].ID); err != nil {
		t.Fatalf("RunNow T0: %v", err)
	}
	eng.WaitIdle()
	mu.Lock()
	gotDepth := append([]string(nil), executed...)
	executed = nil
	mu.Unlock()
	if len(gotDepth) != maxChainDepth+1 || gotDepth[len(gotDepth)-1] != fmt.Sprintf("T%d", maxChainDepth) {
		t.Fatalf("expected chain stopped at depth %d (T0..T%d), got %v", maxChainDepth, maxChainDepth, gotDepth)
	}

	// 3. Missing, disabled, and cross-workspace downstream targets are skipped without errors.
	disabledTarget, _ := eng.Create("ws-c", Task{Name: "DisabledDown", Kind: KindWebhook, Enabled: false})
	otherWSTarget, _ := eng.Create("ws-other", Task{Name: "CrossWSDown", Kind: KindWebhook, Enabled: true})

	cases := []struct {
		name      string
		fail      bool
		onSuccess string
		onFailure string
	}{
		{"MissingSuccess", false, "sched-does-not-exist", ""},
		{"MissingFailure", true, "", "sched-does-not-exist"},
		{"DisabledTarget", false, disabledTarget.ID, ""},
		{"CrossWSTarget", false, otherWSTarget.ID, ""},
	}
	for _, tc := range cases {
		tk, _ := eng.Create("ws-c", Task{
			Name:            tc.name,
			Kind:            KindWebhook,
			Enabled:         true,
			OnSuccessTaskID: tc.onSuccess,
			OnFailureTaskID: tc.onFailure,
		})
		mu.Lock()
		failSet[tc.name] = tc.fail
		executed = nil
		mu.Unlock()
		_, _ = eng.RunNow(context.Background(), "ws-c", tk.ID)
		eng.WaitIdle()
		mu.Lock()
		if len(executed) != 1 || executed[0] != tc.name {
			mu.Unlock()
			t.Fatalf("%s: expected only [%s], got %v", tc.name, tc.name, executed)
		}
		mu.Unlock()
	}

	// 4. dispatchChainedTask with nil executor is a safe no-op.
	savedExec := eng.exec
	eng.SetExecutor(nil)
	eng.dispatchChainedTask("ws-c", chain[0].ID, chainState{depth: 1, visited: map[string]bool{}})
	eng.SetExecutor(savedExec)

	// 5. dispatchChainedTask semaphore-full cancel reverts LastStatus.
	target, _ := eng.Create("ws-c", Task{Name: "SemChain", Kind: KindWebhook, Enabled: true})
	eng.mu.Lock()
	for i := range eng.tasks {
		if eng.tasks[i].ID == target.ID {
			eng.tasks[i].LastStatus = StatusOK
		}
	}
	eng.mu.Unlock()
	for i := 0; i < cap(eng.sem); i++ {
		eng.sem <- struct{}{}
	}
	eng.dispatchChainedTask("ws-c", target.ID, chainState{depth: 1, visited: map[string]bool{}})
	if !eng.CancelRunning("ws-c", target.ID) {
		t.Fatal("expected CancelRunning true for queued chained task")
	}
	eng.WaitIdle()
	for i := 0; i < cap(eng.sem); i++ {
		<-eng.sem
	}
	gotTarget, _ := eng.Get("ws-c", target.ID)
	if gotTarget.LastStatus != StatusOK {
		t.Fatalf("expected reverted status %q, got %q", StatusOK, gotTarget.LastStatus)
	}
}

func TestExecuteReservedTaskEdgeCases(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var tickCount atomic.Int32
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		return "   ", nil // Empty summary defaults to "Abgeschlossen"
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	// Simulate clock jumping backward during execution to cover durSec < 0 clamping.
	// Call 1: Create, Call 2: start, Call 3: finished.
	eng.nowFn = func() time.Time {
		if tickCount.Add(1) == 3 {
			return base.Add(-5 * time.Second)
		}
		return base
	}

	// Empty summary + invalid cron mutated in memory falls back to interval NextRunAt.
	tk, _ := eng.Create("ws-edge", Task{Name: "EmptySum", Kind: KindRepoAudit, IntervalMinutes: 20, Enabled: true})
	eng.mu.Lock()
	eng.tasks[0].CronExpr = "bad cron expr"
	eng.mu.Unlock()
	ran, err := eng.RunNow(context.Background(), "ws-edge", tk.ID)
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if ran.LastSummary != "Abgeschlossen" || ran.History[0].DurationSec != 0 || ran.NextRunAt == nil {
		t.Fatalf("unexpected task result: %+v", ran)
	}

	// Task deleted while executing synthesizes completed snapshot without re-inserting.
	eng.nowFn = func() time.Time { return base }
	started := make(chan struct{})
	release := make(chan struct{})
	eng.SetExecutor(func(ctx context.Context, task Task) (string, error) {
		close(started)
		<-release
		return "deleted-ok", nil
	})
	delTask, _ := eng.Create("ws-edge", Task{Name: "DeleteMe", Kind: KindRepoAudit, Enabled: true})
	eng.mu.Lock()
	for i := range eng.tasks {
		if eng.tasks[i].ID == delTask.ID {
			eng.tasks[i].History = make([]RunLog, MaxHistoryEntries)
		}
	}
	eng.mu.Unlock()
	doneCh := make(chan Task, 1)
	go func() {
		res, _ := eng.RunNow(context.Background(), "ws-edge", delTask.ID)
		doneCh <- res
	}()
	<-started
	if err := eng.Delete("ws-edge", delTask.ID); err != nil {
		t.Fatalf("Delete while running: %v", err)
	}
	close(release)
	synth := <-doneCh
	if synth.LastStatus != StatusOK || synth.NextRunAt != nil || len(synth.History) != MaxHistoryEntries {
		t.Fatalf("unexpected synthesized task: %+v", synth)
	}
	if _, exists := eng.Get("ws-edge", delTask.ID); exists {
		t.Fatal("deleted task must not be re-inserted")
	}

	// Retry backoff canceled mid-wait exits immediately without retrying.
	var attempts atomic.Int32
	eng.retryBackoff = 5 * time.Second
	eng.SetExecutor(func(ctx context.Context, task Task) (string, error) {
		attempts.Add(1)
		return "", errors.New("transient")
	})
	retryTask, _ := eng.Create("ws-edge", Task{Name: "CancelBackoff", Kind: KindRepoAudit, MaxRetries: 2, Enabled: true})
	rCtx, rCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer rCancel()
	if _, err := eng.RunNow(rCtx, "ws-edge", retryTask.ID); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded during backoff, got %v", err)
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected 1 attempt before backoff timeout, got %d", attempts.Load())
	}

	// Event-driven task keeps NextRunAt nil after execution.
	eng.retryBackoff = time.Millisecond
	eng.SetExecutor(func(ctx context.Context, task Task) (string, error) { return "ev-ok", nil })
	evTask, _ := eng.Create("ws-edge", Task{Name: "EvRun", Kind: KindRepoAudit, Enabled: true, TriggerEvent: TriggerDeploySucceeded})
	ranEv, err := eng.RunNow(context.Background(), "ws-edge", evTask.ID)
	if err != nil || ranEv.NextRunAt != nil {
		t.Fatalf("expected event task NextRunAt nil after RunNow, got %v (err=%v)", ranEv.NextRunAt, err)
	}

	// refNow ahead of finished becomes effectiveTime.
	futureRef := base.Add(30 * time.Minute)
	futureRes, err := eng.executeReservedTask(context.Background(), nil, evTask, eng.exec, futureRef)
	if err != nil || !futureRes.LastRunAt.Equal(futureRef) {
		t.Fatalf("expected LastRunAt=%v, got %v (err=%v)", futureRef, futureRes.LastRunAt, err)
	}

	// Tick semaphore-full cancellation reverts LastStatus.
	past := base.Add(-time.Minute)
	dueTask, _ := eng.Create("ws-edge", Task{Name: "DueSem", Kind: KindRepoAudit, Enabled: true})
	eng.mu.Lock()
	for i := range eng.tasks {
		if eng.tasks[i].ID == dueTask.ID {
			eng.tasks[i].NextRunAt = &past
			eng.tasks[i].LastStatus = StatusOK
		}
	}
	eng.mu.Unlock()
	for i := 0; i < cap(eng.sem); i++ {
		eng.sem <- struct{}{}
	}
	tCtx, tCancel := context.WithCancel(context.Background())
	if n := eng.Tick(tCtx, base); n != 1 {
		t.Fatalf("expected 1 queued tick task, got %d", n)
	}
	tCancel()
	eng.WaitIdle()
	for i := 0; i < cap(eng.sem); i++ {
		<-eng.sem
	}
	gotDue, _ := eng.Get("ws-edge", dueTask.ID)
	if gotDue.LastStatus != StatusOK {
		t.Fatalf("expected Tick semaphore-cancel status reverted to %q, got %q", StatusOK, gotDue.LastStatus)
	}

	// Save failure returned from RunNow when directory is read-only.
	if os.Geteuid() != 0 {
		roDir := t.TempDir()
		roEng, err := NewEngine(roDir, nil, func(ctx context.Context, task Task) (string, error) {
			return "ok", nil
		})
		if err != nil {
			t.Fatalf("NewEngine roDir: %v", err)
		}
		roTask, err := roEng.Create("ws-ro", Task{Name: "ReadOnly", Kind: KindRepoAudit, Enabled: true})
		if err != nil {
			t.Fatalf("Create roTask: %v", err)
		}
		if err := os.Chmod(roDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
		if _, err := roEng.RunNow(context.Background(), "ws-ro", roTask.ID); err == nil {
			t.Fatal("expected save error when scheduler directory is read-only")
		}
	}
}

func TestWebhookNotificationsAndSSRFEdgeCases(t *testing.T) {
	var mu sync.Mutex
	var events []map[string]any
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		events = append(events, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	// Closed server for connection-refused path.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	var failNext atomic.Bool
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		if failNext.Load() {
			return "broken", errors.New("boom")
		}
		return "all good", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// NotifyOn=error (default) skips success, notifies on failure.
	tkErr, _ := eng.Create("ws-n", Task{Name: "OnErr", Kind: KindRepoAudit, Enabled: true, NotifyWebhookURL: hookSrv.URL})
	failNext.Store(false)
	_, _ = eng.RunNow(context.Background(), "ws-n", tkErr.ID)
	failNext.Store(true)
	_, _ = eng.RunNow(context.Background(), "ws-n", tkErr.ID)
	eng.WaitIdle()

	// NotifyOn=success notifies on success, skips failure.
	tkOK, _ := eng.Create("ws-n", Task{Name: "OnOK", Kind: KindRepoAudit, Enabled: true, NotifyWebhookURL: hookSrv.URL, NotifyOn: NotifyOnSuccess})
	failNext.Store(true)
	_, _ = eng.RunNow(context.Background(), "ws-n", tkOK.ID)
	failNext.Store(false)
	_, _ = eng.RunNow(context.Background(), "ws-n", tkOK.ID)
	eng.WaitIdle()

	mu.Lock()
	if len(events) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 webhook notifications, got %d (%+v)", len(events), events)
	}
	if events[0]["event"] != "automation.error" || events[0]["ok"] != false || events[0]["taskName"] != "OnErr" {
		mu.Unlock()
		t.Fatalf("unexpected error notification payload: %+v", events[0])
	}
	if events[1]["event"] != "automation.ok" || events[1]["ok"] != true || events[1]["taskName"] != "OnOK" {
		mu.Unlock()
		t.Fatalf("unexpected success notification payload: %+v", events[1])
	}
	mu.Unlock()

	// fireCompletionNotify edge cases: empty, invalid scheme, malformed, SSRF metadata, redirect to metadata, closed port.
	redirMeta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redirMeta.Close()

	for _, url := range []string{
		"",
		"   ",
		"ftp://example.com/hook",
		"file:///etc/passwd",
		"http://[::1",
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		redirMeta.URL,
		closedURL,
	} {
		eng.fireCompletionNotify(Task{ID: "t", Name: "n", Kind: KindWebhook, NotifyWebhookURL: url}, false, "err", 0.2)
	}
	eng.WaitIdle()

	// executeWebhook edge cases: empty body 200, non-2xx 500, closed port, redirect to metadata.
	emptyBodySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer emptyBodySrv.Close()
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("downstream exploded"))
	}))
	defer errSrv.Close()

	ws := config.Workspace{ID: "ws-w", Name: "web"}
	msg, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: emptyBodySrv.URL})
	if err != nil || msg != "Webhook ausgelöst (HTTP 200)." {
		t.Fatalf("expected empty-body HTTP 200 message, got msg=%q err=%v", msg, err)
	}
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: errSrv.URL}); err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "downstream exploded") {
		t.Fatalf("expected HTTP 500 body error, got %v", err)
	}
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: closedURL}); err == nil || !strings.Contains(err.Error(), "webhook request failed") {
		t.Fatalf("expected connection failure error, got %v", err)
	}
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: redirMeta.URL}); err == nil {
		t.Fatal("expected redirect to metadata IP to be blocked")
	}
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: "   "}); err == nil {
		t.Fatal("expected empty webhook URL error")
	}
}

func TestExecutorOptionsAndHelperEdgeCases(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	emptyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := cfgStore.AddWorkspace("Ops", repoDir, "Test", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "empty", Name: "", Path: emptyDir},
		{ID: "f1", Name: "F1", Path: t.TempDir(), PostHook: "exit 1"},
		{ID: "f2", Name: "F2", Path: t.TempDir(), PostHook: "exit 1"},
		{ID: "f3", Name: "F3", Path: t.TempDir(), PostHook: "exit 1"},
		{ID: "f4", Name: "F4", Path: t.TempDir(), PostHook: "exit 1"},
	}); err != nil {
		t.Fatal(err)
	}

	// Nil store, canceled ctx, unknown workspace, unsupported kind.
	nilStoreExec := NewExecutorWithOptions(ExecutorOptions{})
	if _, err := nilStoreExec(nil, Task{Kind: KindRepoAudit}); err == nil {
		t.Fatal("expected error when config store is nil")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := nilStoreExec(canceledCtx, Task{Kind: KindRepoAudit}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	var scriptErr error
	var scriptRes scripts.RunResult
	execFn := NewExecutorWithOptions(ExecutorOptions{
		Store:    cfgStore,
		Handoff:  hStore,
		Tracker:  tracker,
		SSHStore: sshStore,
		PipelineStarter: func(ctx context.Context, w config.Workspace, task Task) (string, error) {
			return "", errors.New("pipeline boom")
		},
		ScriptRunner: func(ctx context.Context, w config.Workspace, scriptID string) (scripts.RunResult, error) {
			return scriptRes, scriptErr
		},
	})

	if _, err := execFn(context.Background(), Task{WorkspaceID: "missing-ws", Kind: KindRepoAudit}); err == nil {
		t.Fatal("expected unknown workspace error")
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: "bogus"}); err == nil {
		t.Fatal("expected unsupported kind error")
	}
	// KindDeploy without DeployRunner vs with DeployRunner.
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindDeploy}); err == nil {
		t.Fatal("expected error when DeployRunner is nil")
	}
	deployExec := NewExecutorWithOptions(ExecutorOptions{
		Store: cfgStore,
		DeployRunner: func(ctx context.Context, w config.Workspace, task Task) (string, error) {
			return "deployed:" + task.Prompt, nil
		},
	})
	if sum, err := deployExec(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindDeploy, Prompt: "staging"}); err != nil || sum != "deployed:staging" {
		t.Fatalf("unexpected deploy result: sum=%q err=%v", sum, err)
	}

	// GraphRefresh workspace mode and missing layer.
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindGraphRefresh}); err != nil || sum == "" {
		t.Fatalf("workspace graph refresh failed: sum=%q err=%v", sum, err)
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindGraphRefresh, LayerID: "nope"}); err == nil {
		t.Fatal("expected missing layer error for graph refresh")
	}

	// RepoAudit layer mode and missing layer.
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindRepoAudit, LayerID: "empty"}); err != nil || !strings.Contains(sum, "empty") {
		t.Fatalf("layer repo audit failed: sum=%q err=%v", sum, err)
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindRepoAudit, LayerID: "nope"}); err == nil {
		t.Fatal("expected missing layer error for repo audit")
	}

	// QualityGate with 0 checks and with >3 failing checks.
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindQualityGate, LayerID: "empty"}); err != nil || !strings.Contains(sum, "keine Checks") {
		t.Fatalf("expected 0-checks summary, got sum=%q err=%v", sum, err)
	}
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindQualityGate}); err == nil || !strings.Contains(sum, "4/4") {
		t.Fatalf("expected failing workspace quality gate summary, got sum=%q err=%v", sum, err)
	}

	// SafetyHandoff: nil store, existing Latest + layer mode, missing layer.
	if _, err := executeSafetyHandoff(context.Background(), ws, Task{}, nil, nil); err == nil {
		t.Fatal("expected error for nil handoff store")
	}
	if _, err := hStore.Create(handoff.CreateInput{
		WorkspaceID: ws.ID,
		Title:       "Prev",
		Trigger:     handoff.TriggerManual,
	}); err != nil {
		t.Fatal(err)
	}
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC().Add(time.Millisecond),
		WorkspaceID:  ws.ID,
		Provider:     "antigravity",
		Model:        "gemini-4-neon",
		InputTokens:  1000000,
		OutputTokens: 200000,
		TotalTokens:  1200000,
	})
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindSafetyHandoff, LayerID: "nope", Provider: "antigravity"}); err == nil {
		t.Fatal("expected error for missing layer in safety handoff")
	}
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindSafetyHandoff, LayerID: "empty", Provider: "antigravity"}); err != nil || !strings.Contains(sum, "Safety-Handoff") {
		t.Fatalf("safety handoff with layer failed: sum=%q err=%v", sum, err)
	}

	// KindPipeline empty prompt & starter error.
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindPipeline, Prompt: "  "}); err == nil {
		t.Fatal("expected empty prompt error for pipeline")
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindPipeline, Prompt: "run"}); err == nil || !strings.Contains(err.Error(), "pipeline boom") {
		t.Fatalf("expected pipeline boom error, got %v", err)
	}

	// KindScript edge cases.
	if _, err := executeScript(context.Background(), ws, Task{ScriptID: "x"}, nil); err == nil {
		t.Fatal("expected nil script runner error")
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindScript}); err == nil {
		t.Fatal("expected empty scriptId error")
	}
	scriptErr = errors.New("script boom")
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindScript, Prompt: "fallback-id"}); err == nil || !strings.Contains(err.Error(), "script boom") {
		t.Fatalf("expected script boom, got %v", err)
	}
	scriptErr = nil
	scriptRes = scripts.RunResult{OK: true, DurationSec: 1.2}
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindScript, Prompt: "fallback-id"}); err != nil || !strings.Contains(sum, `"fallback-id"`) {
		t.Fatalf("expected OK empty-output script summary with fallback id, got sum=%q err=%v", sum, err)
	}
	scriptRes = scripts.RunResult{Name: "Lint", OK: false, ExitCode: 2, Output: "bad line", DurationSec: 0.5}
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindScript, ScriptID: "lint"}); err == nil || !strings.Contains(sum, "Exit 2") || !strings.Contains(sum, "bad line") {
		t.Fatalf("expected failed script summary with snippet, got sum=%q err=%v", sum, err)
	}
	scriptRes = scripts.RunResult{Name: "Lint", OK: false, ExitCode: 3, DurationSec: 0.5}
	if sum, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindScript, ScriptID: "lint"}); err == nil || !strings.Contains(sum, "Exit 3") {
		t.Fatalf("expected failed script summary without snippet, got sum=%q err=%v", sum, err)
	}

	// KindSSHCheck nil store, empty target, default command.
	if _, err := executeSSHCheck(context.Background(), nil, Task{Prompt: "host | uname"}); err == nil {
		t.Fatal("expected nil SSH store error")
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindSSHCheck, Prompt: "  | uname"}); err == nil || !strings.Contains(err.Error(), "Ziel-Host") {
		t.Fatalf("expected empty target error, got %v", err)
	}
	if _, err := execFn(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindSSHCheck, Prompt: "only-host"}); err == nil || !strings.Contains(err.Error(), "only-host") {
		t.Fatalf("expected host not found error, got %v", err)
	}

	// KindCustomPrompt edge cases with mock runner.
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	guardian := telemetry.NewGuardian(tracker, cfgStore)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	mockProv := &mockScheduledProvider{id: "mock-cp"}
	reg.Register(mockProv)
	wsRunner := runner.New(eventBus, reg, cfgStore, tracker, guardian, collector)
	cpExec := NewExecutorWithOptions(ExecutorOptions{Store: cfgStore, Runner: wsRunner})

	if _, err := cpExec(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindCustomPrompt, Prompt: "  "}); err == nil {
		t.Fatal("expected empty custom prompt error")
	}
	if _, err := cpExec(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindCustomPrompt, Prompt: "hi", LayerID: "nope"}); err == nil {
		t.Fatal("expected unknown layer error for custom prompt")
	}
	// Completed with empty output.
	mockProv.output = ""
	mockProv.runErr = nil
	if sum, err := cpExec(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindCustomPrompt, Prompt: "hi", Provider: "mock-cp"}); err != nil || !strings.Contains(sum, "abgeschlossen") {
		t.Fatalf("expected completed empty-output summary, got sum=%q err=%v", sum, err)
	}
	// Failed with empty error string -> falls back to status=...
	mockProv.runErr = context.Canceled
	if sum, err := cpExec(context.Background(), Task{WorkspaceID: ws.ID, Kind: KindCustomPrompt, Prompt: "hi", Provider: "mock-cp"}); err == nil || (!strings.Contains(sum, "abgebrochen") && !strings.Contains(sum, "fehlgeschlagen")) {
		t.Fatalf("expected canceled/failed summary, got sum=%q err=%v", sum, err)
	}

	// Helpers: resolveWorkspaceLayer, resolveModelForPressure, compactSnippet, cloneTask.
	singleWS := config.Workspace{Name: "", Path: "/tmp/single"}
	if p, lid, lname, err := resolveWorkspaceLayer(singleWS, ""); err != nil || p != "/tmp/single" || lid != "root" || lname != "Workspace" {
		t.Fatalf("unexpected root layer resolution: p=%q lid=%q lname=%q err=%v", p, lid, lname, err)
	}
	if _, _, _, err := resolveWorkspaceLayer(singleWS, "missing"); err == nil {
		t.Fatal("expected error for non-root layer on single-repo workspace")
	}

	modelCases := []struct {
		ws   config.Workspace
		task Task
		want string
	}{
		{config.Workspace{}, Task{Model: "custom-m"}, "custom-m"},
		{config.Workspace{DefaultProvider: "antigravity"}, Task{}, "gemini-4-neon"},
		{config.Workspace{DefaultProvider: "claude-code"}, Task{}, "claude-sonnet-4-6"},
		{config.Workspace{DefaultProvider: "codex"}, Task{}, "gpt-5.4"},
		{config.Workspace{DefaultProvider: "ollama"}, Task{}, "ollama"},
	}
	for _, mc := range modelCases {
		if got := resolveModelForPressure(mc.ws, mc.task); got != mc.want {
			t.Errorf("resolveModelForPressure(%+v, %+v) = %q, want %q", mc.ws, mc.task, got, mc.want)
		}
	}

	if got := compactSnippet("   ", 10); got != "" {
		t.Fatalf("expected empty snippet, got %q", got)
	}
	if got := compactSnippet("abc", 0); got != "" {
		t.Fatalf("expected empty snippet for maxRunes=0, got %q", got)
	}
	if got := compactSnippet("äöü  def,  ghi jkl", 10); got != "äöü def..." {
		t.Fatalf("unexpected truncated UTF-8 snippet: %q", got)
	}

	now := time.Now().UTC()
	orig := Task{LastRunAt: &now, NextRunAt: &now, History: []RunLog{{Summary: "one"}}}
	cp := cloneTask(orig)
	cp.History[0].Summary = "mutated"
	*cp.LastRunAt = now.Add(time.Hour)
	if orig.History[0].Summary != "one" || !orig.LastRunAt.Equal(now) {
		t.Fatal("cloneTask failed to isolate copied slices/pointers")
	}
}
