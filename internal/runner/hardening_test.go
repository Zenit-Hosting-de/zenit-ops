package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func initHardeningGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v (%s)", args, dir, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@zenit.local")
	runGit("config", "user.name", "Zenit Test")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial commit")
}

func runGitInDir(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v (%s)", args, dir, err, string(out))
	}
	return string(out)
}

func TestEnqueuePruningKeepsRecentJobs(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("PruneRepo", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&mockSubagentProvider{id: "mock"})

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	// Seed 260 completed jobs directly into r.jobs to trigger the >250 pruning path.
	r.mu.Lock()
	for i := 0; i < 260; i++ {
		id := fmt.Sprintf("old-job-%03d", i)
		done := make(chan struct{})
		close(done)
		r.jobs[id] = &jobTrackerEntry{
			job: Job{
				ID:          id,
				WorkspaceID: ws.ID,
				Status:      JobCompleted,
				CreatedAt:   time.Now().Add(-time.Duration(i+1) * time.Second),
			},
			done: done,
		}
	}
	r.mu.Unlock()

	job, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		Provider:  "mock",
		Mode:      "chat",
		Prompt:    "Trigger prune",
		AgentName: "master",
	})
	if err != nil {
		t.Fatalf("EnqueueWithOptions: %v", err)
	}

	// Wait for the enqueued job to complete.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.GetJob(job.ID); ok && j.Status == JobCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	r.mu.Lock()
	remaining := len(r.jobs)
	r.mu.Unlock()

	// Previously, `break` inside `select` didn't exit the `for`, wiping almost all finished jobs.
	// With labeled `break pruneLoop`, we expect ~200 jobs retained (between 195 and 205).
	if remaining < 190 || remaining > 205 {
		t.Fatalf("expected ~200 jobs retained after pruning, got %d", remaining)
	}
}

func TestEnqueueResolvesLayerPathAndPreservesNarrowedWorktree(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	apiDir := filepath.Join(wsDir, "services", "api")
	worktreeDir := t.TempDir()
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("LayerResolveRepo", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}
	ws.Layers = []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "api", Path: "services/api"},
	}

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	var mu sync.Mutex
	var seenPaths []string
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			seenPaths = append(seenPaths, req.WorkspacePath)
			mu.Unlock()
			return nil
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	// 1. ws.Path == workspace root + LayerID == "backend" -> must resolve to services/api!
	job1, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		Provider:  "mock",
		Mode:      "chat",
		Prompt:    "Run in backend layer",
		AgentName: "master",
		LayerID:   "backend",
	})
	if err != nil {
		t.Fatalf("Enqueue layer job: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.GetJob(job1.ID); ok && j.Status == JobCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 2. ws.Path already narrowed (e.g. a dedicated worktree) + LayerID == "backend" -> preserve worktreeDir!
	wsNarrowed := ws
	wsNarrowed.Path = worktreeDir
	job2, err := r.EnqueueWithOptions(wsNarrowed, EnqueueOptions{
		Provider:  "mock",
		Mode:      "chat",
		Prompt:    "Run in worktree",
		AgentName: "master",
		LayerID:   "backend",
	})
	if err != nil {
		t.Fatalf("Enqueue narrowed job: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.GetJob(job2.ID); ok && j.Status == JobCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenPaths) != 2 {
		t.Fatalf("expected 2 runs, got %d (%v)", len(seenPaths), seenPaths)
	}
	if filepath.Clean(seenPaths[0]) != filepath.Clean(apiDir) {
		t.Fatalf("expected first job WorkspacePath=%q, got %q", apiDir, seenPaths[0])
	}
	if filepath.Clean(seenPaths[1]) != filepath.Clean(worktreeDir) {
		t.Fatalf("expected narrowed worktree WorkspacePath=%q to be preserved, got %q", worktreeDir, seenPaths[1])
	}
}

func TestLegacyMemoryFallbackWhenMemoryStoreEmpty(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	agentDir := filepath.Join(wsDir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const marker = "LEGACY_MEMORY_MARKER_42"
	if err := os.WriteFile(filepath.Join(agentDir, "memory.md"), []byte("# Memory\n- "+marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("MemFallbackRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	prov := &mockSubagentProvider{id: "mock"}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	// Attach a non-nil, empty memory.Store!
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	r.SetMemoryStore(memStore)

	// 1. PreviewContext must fall back to .agent/memory.md
	preview := r.PreviewContext(ws, "round", "Check memory", "", ContextOptions{})
	if preview.MemoryTokens <= 0 {
		t.Fatalf("expected fallback MemoryTokens > 0 when memStore is empty, got %d", preview.MemoryTokens)
	}
	memSec := sectionByID(t, preview.Sections, "memory")
	if !strings.Contains(memSec.Preview, marker) {
		t.Fatalf("expected PreviewContext memory preview to contain %q, got %q", marker, memSec.Preview)
	}

	// 2. EnqueueWithOptions must also fall back to .agent/memory.md
	job, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		Provider:  "mock",
		Mode:      "round",
		Prompt:    "Do work",
		AgentName: "master",
	})
	if err != nil {
		t.Fatalf("EnqueueWithOptions: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.GetJob(job.ID); ok && j.Status == JobCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	prov.mu.Lock()
	defer prov.mu.Unlock()
	if len(prov.requests) == 0 {
		t.Fatal("expected provider to be invoked")
	}
	if !strings.Contains(prov.requests[0].Prompt, marker) {
		t.Fatalf("expected enqueued prompt to include fallback .agent/memory.md (%q), got:\n%s", marker, prov.requests[0].Prompt)
	}
}

func TestSpawnSubagentWorktreeWriteAutoEnableAndFailExplicitlyWithoutGit(t *testing.T) {
	// 1. Real git repo: builder (AccessWorktreeWrite) with UseWorktree=false MUST auto-enable worktree.
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	initHardeningGitRepo(t, wsDir)
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("WTAutoRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	var ranPath string
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			ranPath = req.WorkspacePath
			return nil
		},
	}
	reg.Register(prov)
	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Inspect and build",
		UseWorktree: false, // explicitly false, but builder is AccessWorktreeWrite!
		Wait:        true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent in git repo: %v", err)
	}
	if run.Branch == "" || !run.WorktreeCleaned {
		t.Fatalf("expected worktree-write subagent to auto-enable and clean empty worktree, got %+v", run)
	}
	if ranPath == "" || filepath.Clean(ranPath) == filepath.Clean(wsDir) {
		t.Fatalf("expected worktree-write subagent to run inside worktree, not main repo %q (ranPath=%q)", wsDir, ranPath)
	}

	// 2. Non-git dir: worktree creation MUST fail explicitly and NEVER run provider against main repo.
	nonGitDir := t.TempDir()
	if _, err := config.SetupHarness(nonGitDir); err != nil {
		t.Fatalf("SetupHarness nonGitDir: %v", err)
	}
	wsNonGit, _ := store.AddWorkspace("NonGitRepo", nonGitDir, "Core", "mock")
	var providerCalled atomic.Bool
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		providerCalled.Store(true)
		return nil
	}

	_, err = r.SpawnSubagent(context.Background(), wsNonGit, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Try writing without git",
		UseWorktree: false,
		Wait:        true,
	})
	if err == nil {
		t.Fatal("expected explicit error when worktree creation fails for AccessWorktreeWrite subagent")
	}
	if providerCalled.Load() {
		t.Fatal("provider MUST NOT run on main repo when worktree creation fails for AccessWorktreeWrite")
	}
}

func TestSpawnSubagentCrossLayerPersonaLoading(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	layerDir := filepath.Join(wsDir, "packages", "web")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Define custom persona ONLY in workspace root .agent/agents/ (not inside packages/web!).
	agentsDir := filepath.Join(wsDir, ".agent", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	personaDoc := `---
name: ui-specialist
title: UI Specialist
tier: standard
access: read-only
---
Always verify ARIA labels and responsive breakpoints (MARKER_CROSS_LAYER_PERSONA).
`
	if err := os.WriteFile(filepath.Join(agentsDir, "ui-specialist.md"), []byte(personaDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("CrossLayerRepo", wsDir, "Core", "mock")
	ws.Layers = []config.LayerConfig{
		{ID: "web", Name: "Web", Role: "ui", Path: "packages/web"},
	}

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	prov := &mockSubagentProvider{id: "mock"}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent: "ui-specialist",
		LayerID:  "web",
		Prompt:   "Review layout components",
		Wait:     true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent cross-layer: %v", err)
	}
	if run.Status != JobCompleted {
		t.Fatalf("expected JobCompleted, got %s (err=%q)", run.Status, run.Error)
	}
	prov.mu.Lock()
	defer prov.mu.Unlock()
	if len(prov.requests) == 0 {
		t.Fatal("expected provider request")
	}
	if !strings.Contains(prov.requests[0].Prompt, "MARKER_CROSS_LAYER_PERSONA") {
		t.Fatalf("expected root persona instructions injected for sibling layer run, got:\n%s", prov.requests[0].Prompt)
	}
	if filepath.Clean(prov.requests[0].WorkspacePath) != filepath.Clean(layerDir) {
		t.Fatalf("expected layer path %q, got %q", layerDir, prov.requests[0].WorkspacePath)
	}
}

func TestSpawnSubagentAtomicConcurrencySlotsAndLimits(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("ConcRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	releaseCh := make(chan struct{})
	var running atomic.Int32
	var maxObserved atomic.Int32
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			cur := running.Add(1)
			defer running.Add(-1)
			for {
				old := maxObserved.Load()
				if cur <= old || maxObserved.CompareAndSwap(old, cur) {
					break
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-releaseCh:
				return nil
			}
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	// Default must be 12; clamping to 1..32 must work.
	if got := r.MaxParallelSubagents(); got != 12 {
		t.Fatalf("default MaxParallelSubagents = %d, want 12", got)
	}
	r.SetMaxParallelSubagents(99)
	if got := r.MaxParallelSubagents(); got != 32 {
		t.Fatalf("clamped MaxParallelSubagents = %d, want 32", got)
	}
	r.SetMaxParallelSubagents(2)
	if got := r.MaxParallelSubagents(); got != 2 {
		t.Fatalf("configured MaxParallelSubagents = %d, want 2", got)
	}

	const attempts = 6
	var wg sync.WaitGroup
	var succeeded atomic.Int32
	var rejected atomic.Int32
	startGate := make(chan struct{})

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			_, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
				Subagent: "verifier",
				Access:   config.AccessReadOnly,
				Prompt:   fmt.Sprintf("concurrent task %d", idx),
				Wait:     false,
			})
			if err != nil {
				rejected.Add(1)
			} else {
				succeeded.Add(1)
			}
		}(i)
	}
	close(startGate)
	wg.Wait()

	if succeeded.Load() != 2 || rejected.Load() != attempts-2 {
		t.Fatalf("expected exactly 2 succeeded and %d rejected, got succeeded=%d rejected=%d",
			attempts-2, succeeded.Load(), rejected.Load())
	}

	close(releaseCh)
	// Wait for active runs to finish
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runs := r.ListSubagentRuns(ws.ID)
		allDone := true
		for _, run := range runs {
			if run.Status == JobQueued || run.Status == JobRunning {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if maxObserved.Load() > 2 {
		t.Fatalf("concurrency cap violated: maxObserved=%d > 2", maxObserved.Load())
	}
}

func TestSpawnSubagentCommittedDiffRetentionReviewDiffAndMerge(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	initHardeningGitRepo(t, wsDir)
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	runGitInDir(t, wsDir, "add", "-A")
	runGitInDir(t, wsDir, "commit", "-m", "chore: setup agent harness")

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("CommittedSubagentRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	// 1. Subagent writes and commits a clean feature inside its worktree.
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			featPath := filepath.Join(req.WorkspacePath, "committed_feature.go")
			if err := os.WriteFile(featPath, []byte("package main\nfunc CommittedFeature() string { return \"ok\" }\n"), 0o644); err != nil {
				return err
			}
			runGitInDir(t, req.WorkspacePath, "add", "committed_feature.go")
			runGitInDir(t, req.WorkspacePath, "commit", "-m", "feat: add committed feature")
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "SUMMARY: committed_feature.go committed"})
			return nil
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Implement and commit CommittedFeature",
		UseWorktree: true,
		Wait:        true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent committed: %v", err)
	}
	if run.Status != JobCompleted {
		t.Fatalf("expected JobCompleted, got %s (err=%q)", run.Status, run.Error)
	}
	if run.WorktreeCleaned {
		t.Fatalf("worktree with committed changes MUST NOT be auto-deleted on completion! run=%+v", run)
	}
	if len(run.ChangedFiles) == 0 || run.ChangedFiles[0] != "committed_feature.go" {
		t.Fatalf("expected ChangedFiles to contain committed_feature.go, got %v", run.ChangedFiles)
	}
	if run.ReviewSafe == nil || !*run.ReviewSafe {
		t.Fatalf("expected ReviewSafe=true for clean committed feature, got %v findings=%+v", run.ReviewSafe, run.ReviewFindings)
	}

	// Verify DiffSubagentWorktree returns the committed diff!
	diffRes, err := r.DiffSubagentWorktree(ws.ID, run.ID)
	if err != nil {
		t.Fatalf("DiffSubagentWorktree: %v", err)
	}
	if !diffRes.HasChanges || diffRes.CommitCount < 1 {
		t.Fatalf("expected HasChanges=true and CommitCount>=1, got %+v", diffRes)
	}
	if !strings.Contains(diffRes.Diff, "CommittedFeature") {
		t.Fatalf("expected diff to contain CommittedFeature, got:\n%s", diffRes.Diff)
	}

	// Verify MergeSubagentWorktree merges the subagent branch back into main repo!
	mergeRes, err := r.MergeSubagentWorktree(context.Background(), ws, run.ID, "squash")
	if err != nil {
		t.Fatalf("MergeSubagentWorktree(squash): %v", err)
	}
	if !mergeRes.Merged || mergeRes.CommitSHA == "" {
		t.Fatalf("expected merged=true with CommitSHA, got %+v", mergeRes)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "committed_feature.go")); err != nil {
		t.Fatalf("expected committed_feature.go in main repo after merge: %v", err)
	}
	if err := r.CleanupSubagentWorktree(ws.ID, run.ID); err != nil {
		t.Fatalf("CleanupSubagentWorktree: %v", err)
	}

	// 2. Subagent commits a leaked secret -> committed diff MUST be caught by static reviewer!
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		secPath := filepath.Join(req.WorkspacePath, ".env")
		if err := os.WriteFile(secPath, []byte("OPENAI_API_KEY=sk-proj-1234567890abcdefghijklmnopqrstuvwxyz\n"), 0o644); err != nil {
			return err
		}
		runGitInDir(t, req.WorkspacePath, "add", "-f", ".env")
		runGitInDir(t, req.WorkspacePath, "commit", "-m", "chore: accidentally commit .env")
		return nil
	}
	secRun, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Commit secret file",
		UseWorktree: true,
		Wait:        true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent secret: %v", err)
	}
	if secRun.WorktreeCleaned {
		t.Fatal("worktree with committed .env must be retained for review")
	}
	if secRun.ReviewSafe == nil || *secRun.ReviewSafe || len(secRun.ReviewFindings) == 0 {
		t.Fatalf("expected ReviewSafe=false and findings for committed .env secret, got safe=%v findings=%+v", secRun.ReviewSafe, secRun.ReviewFindings)
	}
	_ = r.CleanupSubagentWorktree(ws.ID, secRun.ID)

	// 3. Uncommitted changes in worktree -> MergeSubagentWorktree auto-commits and merges cleanly!
	prov.runFn = func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		return os.WriteFile(filepath.Join(req.WorkspacePath, "uncommitted.go"), []byte("package main\nfunc Uncommitted() {}\n"), 0o644)
	}
	uncommRun, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:    "builder",
		Prompt:      "Write uncommitted file",
		UseWorktree: true,
		Wait:        true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent uncommitted: %v", err)
	}
	mergeRes2, err := r.MergeSubagentWorktree(context.Background(), ws, uncommRun.ID, "merge")
	if err != nil {
		t.Fatalf("MergeSubagentWorktree(merge): %v", err)
	}
	if !mergeRes2.Merged || !mergeRes2.AutoCommit {
		t.Fatalf("expected Merged=true and AutoCommit=true, got %+v", mergeRes2)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "uncommitted.go")); err != nil {
		t.Fatalf("expected uncommitted.go in main repo after auto-commit merge: %v", err)
	}
	_ = r.CleanupSubagentWorktree(ws.ID, uncommRun.ID)
}

func TestSpawnSubagentCancelRaceFreeAndImmediateCleanup(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	initHardeningGitRepo(t, wsDir)
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("CancelRaceRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	started := make(chan struct{})
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent:     "builder",
		Prompt:       "Long running task",
		UseWorktree:  true,
		KeepWorktree: true,
		Wait:         false,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent: %v", err)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("subagent did not start")
	}

	// Cancel and immediately attempt cleanup — must synchronize cleanly with completion goroutine.
	if _, err := r.CancelSubagentRun(ws.ID, run.ID); err != nil {
		t.Fatalf("CancelSubagentRun: %v", err)
	}
	if err := r.CleanupSubagentWorktree(ws.ID, run.ID); err != nil {
		t.Fatalf("CleanupSubagentWorktree immediately after cancel: %v", err)
	}

	got, ok := r.GetSubagentRun(ws.ID, run.ID)
	if !ok {
		t.Fatal("expected subagent run to remain inspectable")
	}
	if got.Status != JobCanceled {
		t.Fatalf("expected JobCanceled, got %s", got.Status)
	}
}

func TestAutoHandoffReadOnlyProtectionAndModelResolution(t *testing.T) {
	// 1. Model resolution for gemini-cli and custom providers.
	if got := resolveAutoHandoffModel(config.Workspace{DefaultProvider: "gemini-cli"}, ""); got != "gemini-2.5-pro" {
		t.Fatalf("resolveAutoHandoffModel(gemini-cli) = %q, want gemini-2.5-pro", got)
	}
	if got := resolveAutoHandoffModel(config.Workspace{DefaultProvider: "custom"}, ""); got != "custom" {
		t.Fatalf("resolveAutoHandoffModel(custom) = %q, want custom", got)
	}

	// 2. Read-only subagent must NEVER write .agent/HANDOFF.md even when token pressure >= 80%.
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	initHardeningGitRepo(t, wsDir)
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}
	handoffFile := filepath.Join(wsDir, ".agent", "HANDOFF.md")
	_ = os.Remove(handoffFile)

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("ROHandoffRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	prov := &mockSubagentProvider{id: "mock"}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())
	r.SetHandoffStore(hStore)

	// Record enough tokens to exceed 80% of context window (>120k tokens for custom 150k window).
	tracker.Record(telemetry.UsageRecord{
		WorkspaceID:  ws.ID,
		Provider:     "mock",
		Model:        "custom",
		InputTokens:  140_000,
		OutputTokens: 20_000,
		CostUSD:      0.10,
	})

	run, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Subagent: "verifier", // read-only!
		Prompt:   "Verify code without writing anything",
		Wait:     true,
	})
	if err != nil {
		t.Fatalf("SpawnSubagent verifier: %v", err)
	}
	if run.Status != JobCompleted {
		t.Fatalf("expected verifier to succeed without Read-Only violation from HANDOFF.md, got status=%s err=%q", run.Status, run.Error)
	}
	if _, err := os.Stat(handoffFile); !os.IsNotExist(err) {
		t.Fatalf("read-only subagent MUST NOT create %s, stat err=%v", handoffFile, err)
	}
}

func TestJobHistoryLifecycleCallbacksAndUTF8OutputTruncation(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("HistCallbackRepo", wsDir, "Core", "mock")
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, _ := telemetry.NewTracker(dataDir)
	guardian := telemetry.NewGuardian(tracker, store)
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			// Emit > 20KB of multi-byte UTF-8 text to test rune-safe truncation.
			chunk := strings.Repeat("ÄÖÜ🚀Prüfung-", 200)
			for i := 0; i < 10; i++ {
				onLine(providers.ParsedLine{EventType: bus.EventChat, Message: chunk})
			}
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		},
	}
	reg.Register(prov)

	r := New(evBus, reg, store, tracker, guardian, telemetry.NewMetricsCollector())

	var cbMu sync.Mutex
	cbStatuses := make(map[string]string)
	var failedSummary string
	r.SetJobLifecycleCallback(func(wsID, jobID, status, summary string) {
		cbMu.Lock()
		cbStatuses[jobID] = status
		if status == string(JobFailed) {
			failedSummary = summary
		}
		cbMu.Unlock()
	})

	// 1. Enqueue active job + 2 queued jobs; cancel one queued job explicitly, cancel the other via StopWorkspace(clearQueue=true).
	job1, err := r.Enqueue(ws, "mock", "chat", "Active job", "master")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job1 did not start")
	}

	job2, err := r.Enqueue(ws, "mock", "chat", "Queued job A", "master")
	if err != nil {
		t.Fatal(err)
	}
	job3, err := r.Enqueue(ws, "mock", "chat", "Queued job B", "master")
	if err != nil {
		t.Fatal(err)
	}

	if !r.CancelQueuedJob(ws.ID, job2.ID) {
		t.Fatal("expected CancelQueuedJob to succeed for job2")
	}
	stopped, cleared := r.StopWorkspace(ws.ID, true)
	if !stopped || cleared != 1 {
		t.Fatalf("expected stopped=true cleared=1, got stopped=%v cleared=%d", stopped, cleared)
	}
	close(release)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && r.State(ws.ID).Status != StatusIdle {
		time.Sleep(15 * time.Millisecond)
	}

	// Verify UTF-8 validity of truncated output on job1
	j1, ok := r.GetJob(job1.ID)
	if !ok {
		t.Fatal("job1 missing")
	}
	if !utf8.ValidString(j1.Output) {
		t.Fatal("job1 truncated output is not valid UTF-8")
	}

	// 2. Trigger budget block and verify history + lifecycle callback are recorded.
	if err := store.SetBudget("mock", config.BudgetLimit{
		DailyCostUSD:  0.01,
		AutoPauseAt95: true,
	}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	tracker.Record(telemetry.UsageRecord{
		WorkspaceID: ws.ID,
		Provider:    "mock",
		CostUSD:     1.00,
	})
	if _, err := r.Enqueue(ws, "mock", "chat", "Over budget job", "master"); err == nil {
		t.Fatal("expected budget block error")
	}

	// Inspect recorded history entries
	hist := r.JobHistory(ws.ID, 20)
	foundJob2 := false
	foundJob3 := false
	foundBudget := false
	for _, entry := range hist {
		if entry.ID == job2.ID && entry.Status == JobCanceled {
			foundJob2 = true
		}
		if entry.ID == job3.ID && entry.Status == JobCanceled {
			foundJob3 = true
		}
		if entry.Status == JobFailed && strings.Contains(strings.ToLower(entry.Error), "budget") {
			foundBudget = true
		}
	}
	if !foundJob2 || !foundJob3 || !foundBudget {
		t.Fatalf("expected history entries for canceled queued jobs & budget block, got foundJob2=%v foundJob3=%v foundBudget=%v hist=%+v",
			foundJob2, foundJob3, foundBudget, hist)
	}

	cbMu.Lock()
	defer cbMu.Unlock()
	if cbStatuses[job2.ID] != string(JobCanceled) {
		t.Errorf("expected lifecycle callback canceled for job2, got %q", cbStatuses[job2.ID])
	}
	if cbStatuses[job3.ID] != string(JobCanceled) {
		t.Errorf("expected lifecycle callback canceled for job3, got %q", cbStatuses[job3.ID])
	}
	if !strings.Contains(strings.ToLower(failedSummary), "budget") {
		t.Errorf("expected lifecycle callback failure summary mentioning budget, got %q", failedSummary)
	}
}
