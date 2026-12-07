package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func TestKeptSubagentWorktreeSurvivesRestartAndOrphanSweep(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	initHardeningGitRepo(t, wsDir)
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatal(err)
	}
	runGitInDir(t, wsDir, "add", "-A")
	runGitInDir(t, wsDir, "commit", "-m", "chore: harness")

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("KeepRepo", wsDir, "Core", "mock")
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&mockSubagentProvider{id: "mock", runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if err := os.WriteFile(filepath.Join(req.WorkspacePath, "kept.go"), []byte("package main\n"), 0o644); err != nil {
			return err
		}
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: done"})
		return nil
	}})
	newRunner := func() *Runner {
		return New(bus.New(filepath.Join(dataDir, "logs")), reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())
	}

	run, err := newRunner().SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent: "builder", Prompt: "write kept.go", UseWorktree: true, KeepWorktree: true, Wait: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !run.UsingWorktree || run.WorktreeRoot == "" {
		t.Fatalf("expected a kept worktree, got %+v", run)
	}

	// Simulate a daemon restart: a fresh runner over the same data dir, then an aggressive orphan sweep.
	restarted := newRunner()
	time.Sleep(5 * time.Millisecond)
	restarted.PruneSubagentWorktrees(time.Millisecond)

	if _, err := os.Stat(run.WorktreeRoot); err != nil {
		t.Fatalf("kept worktree was removed after restart: %v", err)
	}
	got, ok := restarted.GetSubagentRun(ws.ID, run.ID)
	if !ok || !got.KeepWorktree || got.Branch != run.Branch {
		t.Fatalf("kept run must be tracked again after restart, got ok=%v %+v", ok, got)
	}

	// Explicit cleanup still works and drops the persisted record.
	if err := restarted.CleanupSubagentWorktree(ws.ID, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := newRunner().GetSubagentRun(ws.ID, run.ID); ok {
		t.Fatal("cleaned-up run must not be restored again")
	}
}
