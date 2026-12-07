package runner

import (
	"context"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// mockBlockingProvider simulates a long-running agent to verify mutex locking & kill-switch.
type mockBlockingProvider struct {
	id        string
	running   atomic.Int32
	maxConc   atomic.Int32
	startedCh chan string
	releaseCh chan struct{}
}

func (m *mockBlockingProvider) ID() string     { return m.id }
func (m *mockBlockingProvider) Name() string   { return "Mock" }
func (m *mockBlockingProvider) Binary() string { return "mock" }
func (m *mockBlockingProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: m.id, Name: "Mock", Found: true}
}
func (m *mockBlockingProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (m *mockBlockingProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (m *mockBlockingProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	cur := m.running.Add(1)
	defer m.running.Add(-1)
	for {
		old := m.maxConc.Load()
		if cur <= old || m.maxConc.CompareAndSwap(old, cur) {
			break
		}
	}
	if m.startedCh != nil {
		m.startedCh <- req.Prompt
	}
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "running mock"})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.releaseCh:
		return nil
	}
}

func TestRunnerMutexLockQueueAndKillSwitch(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("TestRepo", wsDir, "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	evBus := bus.New(dataDir + "/logs")
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	mock := &mockBlockingProvider{
		id:        "mock",
		startedCh: make(chan string, 5),
		releaseCh: make(chan struct{}),
	}
	reg.Register(mock)

	r := New(evBus, reg, store, tracker, guardian, collector)

	// Submit 3 jobs concurrently for the same workspace
	job1, err := r.Enqueue(ws, "mock", "chat", "Job 1", "master")
	if err != nil {
		t.Fatalf("Enqueue 1: %v", err)
	}
	job2, err := r.Enqueue(ws, "mock", "chat", "Job 2", "master")
	if err != nil {
		t.Fatalf("Enqueue 2: %v", err)
	}
	job3, err := r.Enqueue(ws, "mock", "chat", "Job 3", "master")
	if err != nil {
		t.Fatalf("Enqueue 3: %v", err)
	}

	// Wait for Job 1 to start
	select {
	case <-mock.startedCh:
	case <-time.After(time.Second):
		t.Fatal("Job 1 did not start")
	}

	// Verify strictly 1 active process and 2 queued jobs
	st := r.State(ws.ID)
	if st.Status != StatusRunning || st.ActiveJob == nil || st.ActiveJob.ID != job1.ID {
		t.Fatalf("expected job1 running, got %+v", st)
	}
	if len(st.Queue) != 2 {
		t.Fatalf("expected 2 queued jobs, got %d", len(st.Queue))
	}

	// Cancel Job 2 from the queue
	if !r.CancelQueuedJob(ws.ID, job2.ID) {
		t.Fatal("expected CancelQueuedJob to remove job2")
	}
	stAfterCancel := r.State(ws.ID)
	if len(stAfterCancel.Queue) != 1 || stAfterCancel.Queue[0].ID != job3.ID {
		t.Fatalf("expected only job3 remaining in queue, got %+v", stAfterCancel.Queue)
	}

	// Stop active job via Kill-Switch (without clearing queue -> job3 should start)
	stopped, _ := r.StopWorkspace(ws.ID, false)
	if !stopped {
		t.Fatal("expected StopWorkspace to stop active job1")
	}

	// Job 3 should start next
	select {
	case <-mock.startedCh:
	case <-time.After(time.Second):
		t.Fatal("Job 3 did not start after Job 1 was killed")
	}

	// Release Job 3 so it completes cleanly
	close(mock.releaseCh)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if r.State(ws.ID).Status == StatusIdle {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r.State(ws.ID).Status != StatusIdle {
		t.Fatalf("expected workspace to return to IDLE, got %s", r.State(ws.ID).Status)
	}
	if mock.maxConc.Load() != 1 {
		t.Fatalf("mutex lock violated: max concurrent processes = %d (want 1)", mock.maxConc.Load())
	}
}

func TestRunnerQueuedJobNotDoubleCountedByBudgetAdmission(t *testing.T) {
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("BudgetRepo", t.TempDir(), "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if err := store.SetBudget("mock", config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	// 94.5% used: one admission estimate (1%) still fits below the 95% pause, a second one would not.
	tracker.Record(telemetry.UsageRecord{WorkspaceID: ws.ID, Provider: "mock", CostUSD: 94.5})
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	mock := &mockBlockingProvider{id: "mock", startedCh: make(chan string, 1), releaseCh: make(chan struct{})}
	reg.Register(mock)
	r := New(bus.New(dataDir+"/logs"), reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	job, err := r.Enqueue(ws, "mock", "chat", "Job 1", "master")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	select {
	case <-mock.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("admitted job was refused when dequeued: %+v", r.State(ws.ID))
	}
	close(mock.releaseCh)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = r.WaitJob(ctx, job.ID)
}
