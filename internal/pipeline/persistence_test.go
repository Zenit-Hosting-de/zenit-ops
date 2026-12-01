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
	return NewEngine(evBus, reg, store, tracker, guardian), store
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
