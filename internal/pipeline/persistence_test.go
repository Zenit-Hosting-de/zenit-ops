package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func newPersistenceTestEngine(t *testing.T, dataDir string) (*Engine, *config.Store) {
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
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	eng := NewEngine(evBus, reg, store, tracker, guardian)
	t.Cleanup(eng.FlushPersistence)
	return eng, store
}

func TestPipelinePersistenceSaveAndReloadAcrossRestart(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	eng1, store1 := newPersistenceTestEngine(t, dataDir)
	ws, err := store1.AddWorkspace("BillingPortal", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	_, err = store1.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend API", Path: wsDir, Provider: "claude-code", Triggers: []string{"frontend"}},
		{ID: "frontend", Name: "Frontend UI", Path: wsDir, Provider: "codex"},
	})
	if err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	ws, _ = store1.GetWorkspace(ws.ID)

	now := time.Now().UTC().Truncate(time.Second)

	// 1. Completed run with History, PR URLs, and HumanAnswers
	doneRun := &PipelineRun{
		ID:          "pipe-done0001",
		WorkspaceID: ws.ID,
		Ticket:      "Add invoice PDF export",
		StartLayer:  "backend",
		Status:      RunDone,
		MaxHops:     2,
		CreatedAt:   now.Add(-10 * time.Minute),
		UpdatedAt:   now.Add(-5 * time.Minute),
		FinishedAt:  now.Add(-5 * time.Minute),
		LayerOrder:  []string{"backend", "frontend"},
		Layers: map[string]*LayerExecution{
			"backend": {
				LayerID:         "backend",
				LayerName:       "Backend API",
				Status:          StateDone,
				Provider:        "claude-code",
				Branch:          "feat/invoice-pdf",
				Summary:         "Implemented PDF endpoint",
				PRURL:           "https://github.com/Zenit-Hosting-de/backend/pull/42",
				ContractChanged: true,
				ChangedAPIFiles: []string{"CONTRACTS.md"},
			},
			"frontend": {
				LayerID:   "frontend",
				LayerName: "Frontend UI",
				Status:    StateDone,
				Provider:  "codex",
				Branch:    "feat/invoice-pdf-ui",
				Summary:   "Added download button",
				PRURL:     "https://github.com/Zenit-Hosting-de/frontend/pull/99",
			},
		},
		HumanAnswers: []HumanAnswerRecord{
			{
				Timestamp: now.Add(-8 * time.Minute),
				LayerID:   "backend",
				Question:  "Include VAT breakdown on page 1?",
				Answer:    "Yes, include net, VAT 19%, and gross totals.",
			},
		},
		History: []TransitionRecord{
			{Timestamp: now.Add(-10 * time.Minute), LayerID: "backend", State: StateRunning, Message: "Started backend"},
			{Timestamp: now.Add(-7 * time.Minute), LayerID: "backend", State: StateDone, Message: "Backend done"},
			{Timestamp: now.Add(-5 * time.Minute), LayerID: "frontend", State: StateDone, Message: "Frontend done"},
		},
	}

	// 2. Stale RUNNING run simulating an unexpected crash/restart
	staleRun := &PipelineRun{
		ID:           "pipe-crash002",
		WorkspaceID:  ws.ID,
		Ticket:       "Migrate auth middleware",
		StartLayer:   "backend",
		Status:       RunRunning,
		ActiveLayers: []string{"backend"},
		MaxHops:      2,
		CreatedAt:    now.Add(-2 * time.Minute),
		UpdatedAt:    now.Add(-1 * time.Minute),
		LayerOrder:   []string{"backend", "frontend"},
		Layers: map[string]*LayerExecution{
			"backend": {
				LayerID:   "backend",
				LayerName: "Backend API",
				Status:    StateRunning,
				Provider:  "claude-code",
				StartedAt: now.Add(-2 * time.Minute),
			},
			"frontend": {
				LayerID:   "frontend",
				LayerName: "Frontend UI",
				Status:    StateIdle,
				Provider:  "codex",
			},
		},
		History: []TransitionRecord{
			{Timestamp: now.Add(-2 * time.Minute), LayerID: "backend", State: StateRunning, Message: "Running before crash"},
		},
	}

	eng1.mu.Lock()
	eng1.runs[doneRun.ID] = eng1.buildRestoredRuntime(doneRun)
	eng1.runs[staleRun.ID] = eng1.buildRestoredRuntime(staleRun)
	eng1.SaveWorkspaceRunsLocked(ws.ID)
	eng1.mu.Unlock()
	eng1.FlushPersistence()

	// Verify file location and 0600 permissions
	persistedPath := filepath.Join(dataDir, "pipelines", ws.ID+".json")
	st, err := os.Stat(persistedPath)
	if err != nil {
		t.Fatalf("expected persisted file %s: %v", persistedPath, err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	// Simulate daemon restart: brand-new Engine reading the same dataDir
	eng2, _ := newPersistenceTestEngine(t, dataDir)
	if err := eng2.LoadPersistedRuns(); err != nil {
		t.Fatalf("LoadPersistedRuns: %v", err)
	}

	runs := eng2.ListRuns(ws.ID)
	if len(runs) != 2 {
		t.Fatalf("expected 2 restored runs, got %d", len(runs))
	}
	// Newest first
	if runs[0].ID != staleRun.ID || runs[1].ID != doneRun.ID {
		t.Fatalf("unexpected run ordering: %s, %s", runs[0].ID, runs[1].ID)
	}

	// Verify DONE run survived with full History, PR URLs, and HumanAnswers
	gotDone, ok := eng2.GetRun(doneRun.ID)
	if !ok {
		t.Fatalf("done run missing after reload")
	}
	if gotDone.Status != RunDone {
		t.Fatalf("expected DONE status, got %s", gotDone.Status)
	}
	if gotDone.Layers["backend"].PRURL != "https://github.com/Zenit-Hosting-de/backend/pull/42" {
		t.Fatalf("backend PRURL lost: %q", gotDone.Layers["backend"].PRURL)
	}
	if gotDone.Layers["frontend"].PRURL != "https://github.com/Zenit-Hosting-de/frontend/pull/99" {
		t.Fatalf("frontend PRURL lost: %q", gotDone.Layers["frontend"].PRURL)
	}
	if len(gotDone.HumanAnswers) != 1 || gotDone.HumanAnswers[0].Answer != "Yes, include net, VAT 19%, and gross totals." {
		t.Fatalf("HumanAnswers lost: %+v", gotDone.HumanAnswers)
	}
	if len(gotDone.History) != 3 {
		t.Fatalf("expected 3 history records, got %d", len(gotDone.History))
	}

	// Verify stale RUNNING run became ABORTED with crash note and no ghost active layers
	gotStale, ok := eng2.GetRun(staleRun.ID)
	if !ok {
		t.Fatalf("stale run missing after reload")
	}
	if gotStale.Status != RunAborted {
		t.Fatalf("expected stale RUNNING run to become ABORTED, got %s", gotStale.Status)
	}
	if gotStale.AbortReason != pipelineCrashAbortNote {
		t.Fatalf("expected AbortReason %q, got %q", pipelineCrashAbortNote, gotStale.AbortReason)
	}
	if len(gotStale.ActiveLayers) != 0 {
		t.Fatalf("expected no activeLayers after crash recovery, got %v", gotStale.ActiveLayers)
	}
	if gotStale.Layers["backend"].Status != StateAborted {
		t.Fatalf("expected in-flight backend layer to be ABORTED, got %s", gotStale.Layers["backend"].Status)
	}
	if gotStale.Layers["frontend"].Status != StateIdle {
		t.Fatalf("expected idle frontend layer to stay IDLE, got %s", gotStale.Layers["frontend"].Status)
	}
	lastHist := gotStale.History[len(gotStale.History)-1]
	if lastHist.State != StateAborted || lastHist.Message != pipelineCrashAbortNote {
		t.Fatalf("expected crash abort note in history, got: %+v", lastHist)
	}

	// Verify healed state was also persisted back to disk (third restart stays ABORTED cleanly)
	eng3, _ := newPersistenceTestEngine(t, dataDir)
	if err := eng3.LoadPersistedRuns(); err != nil {
		t.Fatalf("LoadPersistedRuns (eng3): %v", err)
	}
	gotStale3, ok := eng3.GetRun(staleRun.ID)
	if !ok || gotStale3.Status != RunAborted || len(gotStale3.History) != len(gotStale.History) {
		t.Fatalf("healed run should remain stable on subsequent reload: %+v", gotStale3)
	}
}

func TestPipelinePersistenceRetentionLimitAndConcurrency(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	eng, store := newPersistenceTestEngine(t, dataDir)
	ws, err := store.AddWorkspace("RetentionTest", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	base := time.Now().UTC().Add(-2 * time.Hour)
	eng.mu.Lock()
	for i := 0; i < 65; i++ {
		id := fmt.Sprintf("pipe-%03d", i)
		run := &PipelineRun{
			ID:          id,
			WorkspaceID: ws.ID,
			Ticket:      fmt.Sprintf("Ticket #%d", i),
			StartLayer:  "main",
			Status:      RunDone,
			CreatedAt:   base.Add(time.Duration(i) * time.Minute),
			UpdatedAt:   base.Add(time.Duration(i) * time.Minute),
			LayerOrder:  []string{"main"},
			Layers: map[string]*LayerExecution{
				"main": {LayerID: "main", Status: StateDone},
			},
			History: []TransitionRecord{},
		}
		eng.runs[id] = eng.buildRestoredRuntime(run)
	}
	eng.mu.Unlock()

	// Concurrent PersistWorkspaceRuns calls must be race-free
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			eng.PersistWorkspaceRuns(ws.ID)
		}()
	}
	wg.Wait()

	eng2, _ := newPersistenceTestEngine(t, dataDir)
	if err := eng2.LoadPersistedRuns(); err != nil {
		t.Fatalf("LoadPersistedRuns: %v", err)
	}
	restored := eng2.ListRuns(ws.ID)
	if len(restored) != maxPersistedRunsPerWorkspace {
		t.Fatalf("expected %d retained runs, got %d", maxPersistedRunsPerWorkspace, len(restored))
	}
	if restored[0].ID != "pipe-064" {
		t.Fatalf("expected newest run pipe-064 first, got %s", restored[0].ID)
	}
	if restored[len(restored)-1].ID != "pipe-015" {
		t.Fatalf("expected oldest retained run pipe-015 last, got %s", restored[len(restored)-1].ID)
	}
}

// Snapshots are written outside e.mu; concurrent transitions (and RLock persists) must still leave
// the newest state on disk, never an older snapshot that finished writing later.
func TestPipelinePersistenceConcurrentTransitionsKeepLatestState(t *testing.T) {
	dataDir := t.TempDir()
	eng, store := newPersistenceTestEngine(t, dataDir)
	ws, err := store.AddWorkspace("Hammer", t.TempDir(), "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	now := time.Now().UTC()
	eng.mu.Lock()
	eng.runs["pipe-hammer"] = eng.buildRestoredRuntime(&PipelineRun{
		ID: "pipe-hammer", WorkspaceID: ws.ID, Status: RunRunning, StartLayer: "main",
		CreatedAt: now, UpdatedAt: now, LayerOrder: []string{"main"},
		Layers: map[string]*LayerExecution{"main": {LayerID: "main", Status: StateRunning}},
	})
	eng.mu.Unlock()

	const workers, steps = 8, 40
	counter := 0
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < steps; i++ {
				eng.mu.Lock()
				counter++
				rt := eng.runs["pipe-hammer"]
				rt.run.Ticket = fmt.Sprintf("step-%d", counter)
				rt.run.History = append(rt.run.History, TransitionRecord{Timestamp: time.Now().UTC(), LayerID: "main", State: StateRunning})
				eng.persistRunLocked(rt)
				eng.mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < steps/4; i++ {
				eng.PersistWorkspaceRuns(ws.ID)
			}
		}()
	}
	wg.Wait()
	eng.FlushPersistence()

	raw, err := os.ReadFile(filepath.Join(dataDir, "pipelines", ws.ID+".json"))
	if err != nil {
		t.Fatalf("read persisted runs: %v", err)
	}
	runs, _, err := decodePersistedRuns(raw)
	if err != nil || len(runs) != 1 {
		t.Fatalf("decode persisted runs: %v (%d runs)", err, len(runs))
	}
	want := fmt.Sprintf("step-%d", workers*steps)
	if runs[0].Ticket != want || len(runs[0].History) != workers*steps {
		t.Fatalf("persisted ticket=%q history=%d, want %q / %d", runs[0].Ticket, len(runs[0].History), want, workers*steps)
	}
}

func TestRunsPersisterRetriesFailedWriteAlertsOnceAndFlushIsBounded(t *testing.T) {
	oldBase, oldMax, oldFlush := persistRetryBase, persistRetryMax, persistFlushTimeout
	persistRetryBase, persistRetryMax, persistFlushTimeout = time.Millisecond, 5*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { persistRetryBase, persistRetryMax, persistFlushTimeout = oldBase, oldMax, oldFlush })

	root := t.TempDir()
	dir := filepath.Join(root, "pipelines")
	// A regular file where the directory should be makes every write fail.
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	alerts := 0
	p := &runsPersister{alert: func(string, error) { mu.Lock(); alerts++; mu.Unlock() }}
	path := filepath.Join(dir, "ws.json")
	p.submit(path, persistJob{seq: p.nextSeq(), dir: dir, raw: []byte(`{"v":1}`)})

	start := time.Now()
	p.flush()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("flush must give up on a failing disk, took %v", d)
	}
	p.mu.Lock()
	_, stillPending := p.pending[path]
	failures := p.failures
	p.mu.Unlock()
	if !stillPending && failures == 0 {
		t.Fatal("failed snapshot must stay pending for retry")
	}
	mu.Lock()
	gotAlerts := alerts
	mu.Unlock()
	if gotAlerts != 1 {
		t.Fatalf("want exactly one alert per failure streak, got %d", gotAlerts)
	}

	// Disk recovers: the newest snapshot is written by the retry loop.
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	p.submit(path, persistJob{seq: p.nextSeq(), dir: dir, raw: []byte(`{"v":2}`)})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil && string(raw) == `{"v":2}` {
			p.flush()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("snapshot was not written after the disk recovered")
}

func TestHealStaleRunKeepsRunParkedAtApprovalGate(t *testing.T) {
	mk := func(status RunStatus) *PipelineRun {
		return &PipelineRun{
			ID: "r", Status: status, StartLayer: "be", LayerOrder: []string{"be", "fe"},
			Layers: map[string]*LayerExecution{
				"be": {LayerID: "be", Status: StateAwaitingApproval},
				"fe": {LayerID: "fe", Status: StateWaitingUpstream},
			},
			PendingApprovals: map[string]*PendingApproval{"be": {TargetLayer: "be", FromLayer: "fe"}},
		}
	}
	parked := mk(RunAwaitingApproval)
	if healStaleRunningRun(parked) {
		t.Fatal("a run parked at an approval gate must not be healed")
	}
	if len(parked.PendingApprovals) != 1 || parked.Layers["fe"].Status != StateWaitingUpstream {
		t.Fatalf("parked run must keep its approvals and waiting layer, got %+v", parked)
	}
	running := mk(RunRunning)
	if !healStaleRunningRun(running) || running.Status != RunAborted {
		t.Fatalf("a RUNNING run must still heal to ABORTED, got %s", running.Status)
	}
}

func TestResumeAfterRestartFinishesRunWhoseLayersAreDone(t *testing.T) {
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunDone)

	// Simulate a restart during synthesis: the layer is DONE, the run was healed to ABORTED.
	eng.mu.Lock()
	rt := eng.runs[run.ID]
	rt.run.Status = RunAborted
	rt.run.AbortReason = pipelineCrashAbortNote
	rt.run.Synthesis = nil
	rt.cancel()
	eng.mu.Unlock()

	if _, err := eng.ResumeRun(ws, run.ID); err != nil {
		t.Fatalf("ResumeRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.Synthesis == nil || final.AbortReason != "" {
		t.Fatalf("resumed run must synthesize and clear the abort reason, got synthesis=%v reason=%q", final.Synthesis, final.AbortReason)
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.calls["backend"] != 1 {
		t.Fatalf("DONE layer must not run again, got %d calls", sp.calls["backend"])
	}
}
