package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type mockSubagentProvider struct {
	id       string
	mu       sync.Mutex
	requests []providers.RunRequest
	runFn    func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error
}

func (m *mockSubagentProvider) ID() string     { return m.id }
func (m *mockSubagentProvider) Name() string   { return "MockSubagent" }
func (m *mockSubagentProvider) Binary() string { return "mock" }
func (m *mockSubagentProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: m.id, Name: "MockSubagent", Found: true}
}
func (m *mockSubagentProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (m *mockSubagentProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (m *mockSubagentProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	m.mu.Lock()
	m.requests = append(m.requests, req)
	m.mu.Unlock()
	if m.runFn != nil {
		return m.runFn(ctx, req, onLine)
	}
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: subagent completed"})
	return nil
}

func TestRunnerParallelExecutionAcrossDistinctWorkdirs(t *testing.T) {
	dataDir := t.TempDir()
	repoA := t.TempDir()
	repoB := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("MultiRepo", repoA, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	mock := &mockBlockingProvider{
		id:        "mock",
		startedCh: make(chan string, 4),
		releaseCh: make(chan struct{}),
	}
	reg.Register(mock)

	r := New(evBus, reg, store, tracker, guardian, collector)

	wsA := ws
	wsA.Path = repoA
	wsB := ws
	wsB.Path = repoB

	if _, err := r.Enqueue(wsA, "mock", "round", "Work A", "agent:a"); err != nil {
		t.Fatalf("Enqueue A: %v", err)
	}
	if _, err := r.Enqueue(wsB, "mock", "round", "Work B", "agent:b"); err != nil {
		t.Fatalf("Enqueue B: %v", err)
	}

	// Both distinct workdirs MUST start concurrently!
	for i := 0; i < 2; i++ {
		select {
		case <-mock.startedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("expected both workdirs to start in parallel (only %d started)", i)
		}
	}

	st := r.State(ws.ID)
	if st.Status != StatusRunning || len(st.ActiveJobs) != 2 {
		t.Fatalf("expected 2 parallel active jobs, got status=%s active=%d", st.Status, len(st.ActiveJobs))
	}
	if mock.maxConc.Load() != 2 {
		t.Fatalf("expected maxConc=2 across distinct directories, got %d", mock.maxConc.Load())
	}

	close(mock.releaseCh)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && r.State(ws.ID).Status != StatusIdle {
		time.Sleep(15 * time.Millisecond)
	}
	if r.State(ws.ID).Status != StatusIdle {
		t.Fatalf("expected workspace IDLE after release, got %s", r.State(ws.ID).Status)
	}
}

func TestSpawnSubagentPersonaReadOnlyAndTimeout(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Initialize git repo for read-only enforcement verification
	gitInit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = wsDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	gitInit("init")
	gitInit("config", "user.email", "test@zenit.local")
	gitInit("config", "user.name", "Zenit Test")
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package app\n"), 0o644)
	gitInit("add", "app.go")
	gitInit("commit", "-m", "init")

	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("SubagentRepo", wsDir, "Core", "mock")

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{EventType: bus.EventToolCall, ToolName: "zenit_graph_diff_impact", Message: "Checking diff"})
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: All checks passed"})
			return nil
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, guardian, collector)

	// 1. Spawn read-only verifier subagent synchronously (Wait: true)
	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:     "verifier",
		Prompt:       "Prüfe Build und Tests",
		ParentRunID:  "pipe-root",
		ParentSpanID: "span-master",
		Wait:         true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent: %v", err)
	}
	if run.Status != JobCompleted || run.SubagentID != "verifier" || run.Access != config.AccessReadOnly {
		t.Fatalf("unexpected subagent run: %+v", run)
	}
	if run.Summary != "All checks passed" {
		t.Fatalf("expected parsed summary, got %q", run.Summary)
	}
	prov.mu.Lock()
	lastReq := prov.requests[len(prov.requests)-1]
	prov.mu.Unlock()
	if !lastReq.ReadOnly {
		t.Fatal("expected verifier subagent to pass ReadOnly=true to provider")
	}
	if !strings.Contains(lastReq.Prompt, "[Subagent-Persona: verifier") {
		t.Fatalf("expected verifier persona injected into prompt, got:\n%s", lastReq.Prompt)
	}

	// Verify trace span propagation on EventBus
	events := evBus.History(ws.ID, 50)
	foundTrace := false
	for _, ev := range events {
		if ev.RunID == "pipe-root" && ev.ParentSpanID == "span-master" && ev.Subagent == "verifier" && ev.SpanID != "" {
			foundTrace = true
			break
		}
	}
	if !foundTrace {
		t.Fatalf("expected hierarchical trace fields (RunID/SpanID/ParentSpanID/Subagent) in EventBus events")
	}

	// 2. Read-only violation should fail the subagent job!
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package app\n// mutated\n"), 0o644)
		return nil
	}
	badRun, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent: "verifier",
		Prompt:   "Attempt illegal write",
		Wait:     true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent badRun: %v", err)
	}
	if badRun.Status != JobFailed || !strings.Contains(badRun.Error, "Read-Only-Verletzung") {
		t.Fatalf("expected Read-Only violation failure, got status=%s err=%q", badRun.Status, badRun.Error)
	}

	// 3. Stuck/idle timeout enforcement (no output -> cancelled)
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		<-ctx.Done()
		return ctx.Err()
	}
	timeoutRun, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:   "builder",
		Prompt:     "Stuck silent task",
		TimeoutSec: 1,
		Wait:       true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent timeout: %v", err)
	}
	if timeoutRun.Status != JobFailed || !strings.Contains(timeoutRun.Error, "Timeout") {
		t.Fatalf("expected Timeout failure, got status=%s err=%q", timeoutRun.Status, timeoutRun.Error)
	}

	// 4. Active agent emitting output survives past idle TimeoutSec (1s) without false timeout
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		for i := 0; i < 6; i++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
				onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: "working..."})
			}
		}
		return nil
	}
	activeRun, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:   "builder",
		Prompt:     "Active long task",
		TimeoutSec: 1,
		Wait:       true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent activeRun: %v", err)
	}
	if activeRun.Status != JobCompleted {
		t.Fatalf("active subagent should survive past 1s idle timeout while emitting output, got status=%s err=%q", activeRun.Status, activeRun.Error)
	}
}

func TestSpawnSubagentWorktreeCleanupAndPrune(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	gitInit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = wsDir
		cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	gitInit("init")
	gitInit("config", "user.email", "test@zenit.local")
	gitInit("config", "user.name", "Zenit Test")
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package app\n"), 0o644)
	gitInit("add", "app.go")
	gitInit("commit", "-m", "init")

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("WorktreeCleanupRepo", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	prov := &mockSubagentProvider{id: "mock"}
	reg.Register(prov)
	r := New(evBus, reg, store, tracker, guardian, collector)

	// 1. Clean completed worktree subagent -> automatically cleaned up on completion
	runClean, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Inspect code without modifying files",
		UseWorktree: true,
		Wait:        true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent clean: %v", err)
	}
	if !runClean.WorktreeCleaned {
		t.Fatalf("expected clean completed subagent worktree to be automatically cleaned, got %+v", runClean)
	}
	cleanBase := filepath.Join(dataDir, "worktrees", "subagents", runClean.ID)
	if _, err := os.Stat(cleanBase); !os.IsNotExist(err) {
		t.Fatalf("expected cleaned worktree base dir %s to be removed, stat err=%v", cleanBase, err)
	}

	// 2. Dirty subagent with KeepWorktree=true -> preserved until CleanupSubagentWorktree is called
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		_ = os.WriteFile(filepath.Join(req.WorkspacePath, "feature.go"), []byte("package app\nfunc Feature() {}\n"), 0o644)
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: added feature.go"})
		return nil
	}
	runKept, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:     "builder",
		Prompt:       "Create feature.go",
		UseWorktree:  true,
		KeepWorktree: true,
		Wait:         true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent kept: %v", err)
	}
	if !runKept.UsingWorktree || runKept.WorktreeRoot == "" || runKept.WorktreeCleaned {
		t.Fatalf("expected kept dirty worktree to remain preserved, got %+v", runKept)
	}
	if _, err := os.Stat(runKept.WorktreeRoot); err != nil {
		t.Fatalf("expected kept worktree dir %s to exist: %v", runKept.WorktreeRoot, err)
	}
	if err := r.CleanupSubagentWorktree(ws.ID, runKept.ID); err != nil {
		t.Fatalf("CleanupSubagentWorktree: %v", err)
	}
	keptBase := filepath.Join(dataDir, "worktrees", "subagents", runKept.ID)
	if _, err := os.Stat(keptBase); !os.IsNotExist(err) {
		t.Fatalf("expected explicitly cleaned worktree dir %s to be removed, stat err=%v", keptBase, err)
	}

	// 3. Stale orphaned worktree directory on disk -> pruned by PruneSubagentWorktrees
	staleDir := filepath.Join(dataDir, "worktrees", "subagents", "sub-orphaned99")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(staleDir, oldTime, oldTime)

	pruned := r.PruneSubagentWorktrees(24 * time.Hour)
	if pruned < 1 {
		t.Fatalf("expected PruneSubagentWorktrees to prune >= 1 stale directory, got %d", pruned)
	}
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected stale dir %s to be removed, stat err=%v", staleDir, err)
	}
}
