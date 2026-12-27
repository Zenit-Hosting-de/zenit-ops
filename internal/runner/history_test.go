package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func newTestRunnerDeps(t *testing.T, dataDir string) (*Runner, *config.Store, *bus.Bus, *telemetry.Tracker) {
	t.Helper()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	r := New(evBus, reg, store, tracker, guardian, collector)
	rWeak := weak.Make(r)
	t.Cleanup(func() {
		rr := rWeak.Value()
		if rr == nil {
			return
		}
		for _, ws := range store.ListWorkspaces() {
			rr.StopWorkspace(ws.ID, true)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rr.WaitIdle(ctx)
	})
	return r, store, evBus, tracker
}

func TestRecordJobHistoryAndJobHistory(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	// Empty history returns a non-nil empty slice
	empty := r.JobHistory("ws-empty", 0)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	hugePrompt := strings.Repeat("a", 1800) + "TAIL_MARKER"

	r.RecordJobHistory(Job{
		ID:            "job-1",
		WorkspaceID:   "ws-alpha",
		Provider:      "claude-code",
		Model:         "claude-sonnet-4-6",
		Effort:        "medium",
		Mode:          "chat",
		AgentName:     "master",
		LayerID:       "backend",
		Prompt:        "short prompt",
		TaskSummary:   "First task",
		ContextTokens: 420,
		Status:        JobCompleted,
		CreatedAt:     base,
		StartedAt:     base.Add(time.Second),
		FinishedAt:    base.Add(5 * time.Second),
	})

	r.RecordJobHistory(Job{
		ID:            "job-2",
		WorkspaceID:   "ws-alpha",
		Provider:      "antigravity",
		Model:         "gemini-4-neon",
		Effort:        "high",
		Mode:          "round",
		AgentName:     "master->verifier",
		LayerID:       "frontend",
		Prompt:        hugePrompt,
		TaskSummary:   "Preserve this summary",
		ContextTokens: 1337,
		Status:        JobFailed,
		CreatedAt:     base.Add(time.Minute),
		StartedAt:     base.Add(time.Minute + time.Second),
		FinishedAt:    base.Add(time.Minute + 9*time.Second),
		Error:         "exit status 1",
	})

	r.RecordJobHistory(Job{
		ID:          "job-3",
		WorkspaceID: "ws-alpha",
		Provider:    "codex",
		Mode:        "verifier",
		AgentName:   "verifier",
		Prompt:      "third prompt",
		TaskSummary: "Third task",
		Status:      JobCanceled,
		CreatedAt:   base.Add(2 * time.Minute),
		StartedAt:   base.Add(2*time.Minute + time.Second),
		FinishedAt:  base.Add(2*time.Minute + 3*time.Second),
		Error:       "stopped by user",
	})

	// Newest-first ordering & limit handling
	all := r.JobHistory("ws-alpha", 0)
	if len(all) != 3 {
		t.Fatalf("expected 3 jobs, got %d", len(all))
	}
	if all[0].ID != "job-3" || all[1].ID != "job-2" || all[2].ID != "job-1" {
		t.Fatalf("expected newest-first [job-3 job-2 job-1], got [%s %s %s]", all[0].ID, all[1].ID, all[2].ID)
	}

	limited := r.JobHistory("ws-alpha", 2)
	if len(limited) != 2 || limited[0].ID != "job-3" || limited[1].ID != "job-2" {
		t.Fatalf("expected limit 2 to return [job-3 job-2], got %+v", limited)
	}

	// Verify prompt truncation & preserved metadata on job-2
	j2 := all[1]
	if len([]rune(j2.Prompt)) > maxStoredPromptRunes {
		t.Fatalf("expected truncated prompt <= %d runes, got %d", maxStoredPromptRunes, len([]rune(j2.Prompt)))
	}
	if strings.Contains(j2.Prompt, "TAIL_MARKER") {
		t.Fatalf("expected oversized prompt tail to be stripped")
	}
	if j2.TaskSummary != "Preserve this summary" ||
		j2.Model != "gemini-4-neon" ||
		j2.Effort != "high" ||
		j2.Mode != "round" ||
		j2.AgentName != "master->verifier" ||
		j2.LayerID != "frontend" ||
		j2.Status != JobFailed ||
		j2.Error != "exit status 1" ||
		j2.ContextTokens != 1337 ||
		!j2.StartedAt.Equal(base.Add(time.Minute+time.Second)) ||
		!j2.FinishedAt.Equal(base.Add(time.Minute+9*time.Second)) {
		t.Fatalf("expected job metadata preserved after truncation, got %+v", j2)
	}

	// Short prompt untouched
	if all[2].Prompt != "short prompt" {
		t.Fatalf("expected short prompt untouched, got %q", all[2].Prompt)
	}

	// Verify persisted file path & permissions (0600)
	histPath := filepath.Join(dataDir, "jobs", "ws-alpha.json")
	info, err := os.Stat(histPath)
	if err != nil {
		t.Fatalf("expected persisted history file %s: %v", histPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file mode 0600, got %o", perm)
	}

	// Reload persistence across a brand-new Runner instance
	r2, _, _, _ := newTestRunnerDeps(t, dataDir)
	reloaded := r2.JobHistory("ws-alpha", 10)
	if len(reloaded) != 3 {
		t.Fatalf("expected 3 reloaded jobs on fresh Runner, got %d", len(reloaded))
	}
	if reloaded[0].ID != "job-3" || reloaded[1].ID != "job-2" || reloaded[2].ID != "job-1" {
		t.Fatalf("unexpected reloaded order: [%s %s %s]", reloaded[0].ID, reloaded[1].ID, reloaded[2].ID)
	}
	if reloaded[1].TaskSummary != "Preserve this summary" {
		t.Fatalf("expected reloaded TaskSummary preserved, got %q", reloaded[1].TaskSummary)
	}
}

func TestRecordJobHistoryCapAndDefaultLimit(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	const total = 75
	for i := 1; i <= total; i++ {
		r.RecordJobHistory(Job{
			ID:          fmt.Sprintf("job-%02d", i),
			WorkspaceID: "ws-cap",
			Status:      JobCompleted,
			TaskSummary: fmt.Sprintf("Task %d", i),
			FinishedAt:  time.Now().UTC(),
		})
	}

	// Default limit (0 -> 30)
	def := r.JobHistory("ws-cap", 0)
	if len(def) != defaultJobHistoryLimit {
		t.Fatalf("expected default limit %d, got %d", defaultJobHistoryLimit, len(def))
	}
	if def[0].ID != "job-75" || def[29].ID != "job-46" {
		t.Fatalf("unexpected default slice bounds: first=%s last=%s", def[0].ID, def[29].ID)
	}

	// Cap at 60 items (jobs 75 down to 16)
	capped := r.JobHistory("ws-cap", 100)
	if len(capped) != maxJobHistoryPerWorkspace {
		t.Fatalf("expected cap %d, got %d", maxJobHistoryPerWorkspace, len(capped))
	}
	if capped[0].ID != "job-75" || capped[59].ID != "job-16" {
		t.Fatalf("unexpected capped bounds: first=%s last=%s", capped[0].ID, capped[59].ID)
	}

	// Fresh Runner sees the exact same 60-item cap and preserves history on next write
	r2, _, _, _ := newTestRunnerDeps(t, dataDir)
	r2.RecordJobHistory(Job{
		ID:          "job-76",
		WorkspaceID: "ws-cap",
		Status:      JobCompleted,
		TaskSummary: "Task 76",
		FinishedAt:  time.Now().UTC(),
	})
	afterReloadWrite := r2.JobHistory("ws-cap", 100)
	if len(afterReloadWrite) != maxJobHistoryPerWorkspace {
		t.Fatalf("expected %d after reload+write, got %d", maxJobHistoryPerWorkspace, len(afterReloadWrite))
	}
	if afterReloadWrite[0].ID != "job-76" || afterReloadWrite[59].ID != "job-17" {
		t.Fatalf("unexpected bounds after reload+write: first=%s last=%s", afterReloadWrite[0].ID, afterReloadWrite[59].ID)
	}
}

func TestRecordJobHistoryConcurrentRace(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	var wg sync.WaitGroup
	const workers = 8
	const perWorker = 12
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				r.RecordJobHistory(Job{
					ID:          fmt.Sprintf("w%d-j%d", worker, i),
					WorkspaceID: "ws-race",
					Mode:        "chat",
					Status:      JobCompleted,
					Prompt:      strings.Repeat("x", 1300),
					TaskSummary: fmt.Sprintf("worker %d job %d", worker, i),
					FinishedAt:  time.Now().UTC(),
				})
				_ = r.JobHistory("ws-race", 10)
			}
		}(w)
	}
	wg.Wait()

	got := r.JobHistory("ws-race", 100)
	if len(got) != maxJobHistoryPerWorkspace {
		t.Fatalf("expected %d capped jobs after concurrent writes, got %d", maxJobHistoryPerWorkspace, len(got))
	}
}

func initTestGitRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	run("init", "-b", "feat/safety-check")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial")
	// Leave an untracked/modified file for gitops.Status to pick up
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test updated\n"), 0o644); err != nil {
		t.Fatalf("modify README.md: %v", err)
	}
}

func TestMaybeAutoHandoffThresholdAndCooldown(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	initTestGitRepo(t, repoDir)

	r, store, evBus, tracker := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("AutoRepo", repoDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Without handoff store attached, MaybeAutoHandoff is a safe no-op
	if rec, ok := r.MaybeAutoHandoff(ws, "claude-sonnet-4-6"); ok || rec != nil {
		t.Fatalf("expected nil/false when handoff store not attached, got %+v, %v", rec, ok)
	}

	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	r.SetHandoffStore(hStore)

	// Subscribe to bus to verify EventHandoff notifications
	evCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	// claude-sonnet-4-6 practical context window is 180,000 tokens.
	// 140,000 tokens = ~77.8% (< 80%): must NOT trigger auto-handoff.
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "claude-code",
		Model:        "claude-sonnet-4-6",
		JobID:        "job-below",
		InputTokens:  120_000,
		OutputTokens: 20_000,
		TotalTokens:  140_000,
		Source:       "stream-json",
	})

	if rec, ok := r.MaybeAutoHandoff(ws, "claude-sonnet-4-6"); ok || rec != nil {
		t.Fatalf("expected no auto-handoff below 80%%, got %+v", rec)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".agent", "HANDOFF.md")); !os.IsNotExist(err) {
		t.Fatalf("expected .agent/HANDOFF.md not to exist below 80%%")
	}

	// Add 10,000 more tokens -> 150,000 / 180,000 = 83.3% (>= 80%): MUST trigger!
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "claude-code",
		Model:        "claude-sonnet-4-6",
		JobID:        "job-critical",
		InputTokens:  8_000,
		OutputTokens: 2_000,
		TotalTokens:  10_000,
		Source:       "stream-json",
	})

	rec, triggered := r.MaybeAutoHandoff(ws, "claude-sonnet-4-6")
	if !triggered || rec == nil {
		t.Fatalf("expected auto-handoff to trigger at >= 80%%")
	}
	if rec.Trigger != handoff.TriggerContextThreshold {
		t.Fatalf("expected trigger %q, got %q", handoff.TriggerContextThreshold, rec.Trigger)
	}
	if !strings.HasPrefix(rec.Title, "Auto-Sicherheits-Handoff (83% Kontext)") {
		t.Fatalf("unexpected auto-handoff title: %q", rec.Title)
	}
	if rec.Branch != "feat/safety-check" {
		t.Fatalf("expected git branch feat/safety-check, got %q", rec.Branch)
	}
	if len(rec.ChangedFiles) == 0 || !strings.Contains(rec.ChangedFiles[0], "README.md") {
		t.Fatalf("expected changed files to include README.md, got %+v", rec.ChangedFiles)
	}
	if rec.SavedTokensEstimate <= 0 {
		t.Fatalf("expected positive SavedTokensEstimate, got %d", rec.SavedTokensEstimate)
	}

	// Verify .agent/HANDOFF.md was synced
	repoHandoffBytes, err := os.ReadFile(filepath.Join(repoDir, ".agent", "HANDOFF.md"))
	if err != nil {
		t.Fatalf("expected .agent/HANDOFF.md to be created: %v", err)
	}
	if !strings.Contains(string(repoHandoffBytes), rec.Title) {
		t.Fatalf("expected .agent/HANDOFF.md to contain handoff title %q", rec.Title)
	}

	// Verify EventHandoff was published on the bus
	select {
	case ev := <-evCh:
		if ev.Type != bus.EventHandoff {
			t.Fatalf("expected EventHandoff, got %s", ev.Type)
		}
		if ev.WorkspaceID != ws.ID {
			t.Fatalf("expected event workspace %q, got %q", ws.ID, ev.WorkspaceID)
		}
		if ev.Data["handoffId"] != rec.ID {
			t.Fatalf("expected event handoffId %q, got %v", rec.ID, ev.Data["handoffId"])
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for EventHandoff on bus")
	}

	// Immediate second call MUST respect the 10-minute cooldown even if more tokens arrive
	tracker.Record(telemetry.UsageRecord{
		Timestamp:   time.Now().UTC(),
		WorkspaceID: ws.ID,
		Provider:    "claude-code",
		Model:       "claude-sonnet-4-6",
		JobID:       "job-after-cooldown",
		InputTokens: 170_000,
		TotalTokens: 170_000,
		Source:      "stream-json",
	})

	if rec2, ok2 := r.MaybeAutoHandoff(ws, "claude-sonnet-4-6"); ok2 || rec2 != nil {
		t.Fatalf("expected 10-minute cooldown to suppress second auto-handoff, got %+v", rec2)
	}

	list, err := hStore.List(ws.ID)
	if err != nil {
		t.Fatalf("hStore.List: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected exactly 1 persisted handoff after cooldown check, got %d", len(list))
	}
}
