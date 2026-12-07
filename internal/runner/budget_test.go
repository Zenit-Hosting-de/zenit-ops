package runner

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func newBudgetTestRunner(t *testing.T, prov *mockSubagentProvider, limit config.BudgetLimit) (*Runner, config.Workspace, *telemetry.Guardian) {
	t.Helper()
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("BudgetRepo", t.TempDir(), "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetBudget("mock", limit); err != nil {
		t.Fatal(err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(prov)
	return New(bus.New(filepath.Join(dataDir, "logs")), reg, store, tracker, guardian, telemetry.NewMetricsCollector()), ws, guardian
}

func waitJobDone(t *testing.T, r *Runner, jobID string) Job {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	j, _, err := r.WaitJob(ctx, jobID)
	if err != nil {
		t.Fatalf("job %s did not finish: %v", jobID, err)
	}
	return j
}

func TestRunnerReservesOncePerJobAndReleasesOnEnd(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	prov := &mockSubagentProvider{id: "mock", runFn: func(ctx context.Context, _ providers.RunRequest, _ func(providers.ParsedLine)) error {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}}
	r, ws, g := newBudgetTestRunner(t, prov, config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true})

	j1, err := r.Enqueue(ws, "mock", "chat", "one", "master")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	j2, err := r.Enqueue(ws, "mock", "chat", "two", "master")
	if err != nil {
		t.Fatal(err)
	}
	if n := g.ActiveReservations("mock"); n != 2 {
		t.Fatalf("one running + one queued job must hold 2 reservations, got %d", n)
	}
	release <- struct{}{}
	waitJobDone(t, r, j1.ID)
	<-started
	// The queued job starting must not reserve a second time.
	if n := g.ActiveReservations("mock"); n != 1 {
		t.Fatalf("after job1 ended and job2 started want 1 reservation, got %d", n)
	}
	close(release)
	waitJobDone(t, r, j2.ID)
	if n := g.ActiveReservations("mock"); n != 0 {
		t.Fatalf("finished jobs must release their reservations, %d left", n)
	}
}

func TestRunnerStopsJobWhenMidRunHardStopIsReached(t *testing.T) {
	prov := &mockSubagentProvider{id: "mock", runFn: func(ctx context.Context, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
		onLine(providers.ParsedLine{EventType: bus.EventMetric, Usage: &providers.UsageHint{InputTokens: 10, CostUSD: 150}})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return nil
		}
	}}
	r, ws, g := newBudgetTestRunner(t, prov, config.BudgetLimit{DailyCostUSD: 100})

	job, err := r.Enqueue(ws, "mock", "chat", "spend", "master")
	if err != nil {
		t.Fatal(err)
	}
	j := waitJobDone(t, r, job.ID)
	if j.Status != JobFailed || !strings.Contains(j.Error, "Budget") {
		t.Fatalf("want job stopped with a budget reason, got %s %q", j.Status, j.Error)
	}
	if n := g.ActiveReservations("mock"); n != 0 {
		t.Fatalf("stopped job must release its reservation, %d left", n)
	}
	for _, ev := range r.bus.History(ws.ID, 200) {
		if ev.AgentName == "budget-guardian" && strings.Contains(ev.Message, "Budget") {
			return
		}
	}
	t.Fatal("no budget-guardian event reached the bus")
}
