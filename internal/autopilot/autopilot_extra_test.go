package autopilot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func strPtr(s string) *string                  { return &s }
func boolPtr(b bool) *bool                     { return &b }
func intPtr(i int) *int                        { return &i }
func statusPtr(s GoalStatus) *GoalStatus       { return &s }
func prioPtr(p tasks.Priority) *tasks.Priority { return &p }
func slicePtr(s []string) *[]string            { return &s }
func timePtr(t time.Time) *time.Time           { return &t }

func waitForRunsSettled(t *testing.T, pipeEng *pipeline.Engine, wsID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		settled := true
		for _, r := range pipeEng.ListRuns(wsID) {
			if r == nil {
				continue
			}
			if r.Status == pipeline.RunRunning || r.Status == pipeline.RunAwaitingApproval {
				settled = false
				break
			}
		}
		if settled {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func writePersistedPipelineRuns(t *testing.T, dataDir, wsID string, runs []*pipeline.PipelineRun) {
	t.Helper()
	dir := filepath.Join(dataDir, "pipelines")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll pipelines: %v", err)
	}
	raw, err := json.Marshal(runs)
	if err != nil {
		t.Fatalf("Marshal persisted runs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, wsID+".json"), raw, 0o600); err != nil {
		t.Fatalf("WriteFile persisted runs: %v", err)
	}
}

func setupExtraTestEnv(t *testing.T, layers []config.LayerConfig, mp *mockProvider) (string, *Engine, config.Workspace, *config.Store, *tasks.Store, *pipeline.Engine, *bus.Bus) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	wsStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := wsStore.AddWorkspace("AutopilotExtraWS", wsDir, "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if len(layers) > 0 {
		for i := range layers {
			if layers[i].Path == "" {
				layers[i].Path = wsDir
			}
			if layers[i].Provider == "" {
				layers[i].Provider = "mock"
			}
		}
		if _, err := wsStore.SetLayers(ws.ID, layers); err != nil {
			t.Fatalf("SetLayers: %v", err)
		}
		ws, _ = wsStore.GetWorkspace(ws.ID)
	}

	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("telemetry.NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, wsStore)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	if mp == nil {
		mp = &mockProvider{}
	}
	reg.Register(mp)

	pipeEng := pipeline.NewEngine(evBus, reg, wsStore, tracker, guardian)
	pipeEng.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix, Created: true}, nil
	})
	pipeEng.SetWorktreeEnsurer(func(ctx context.Context, repoPath, worktreeBaseDir, branchPrefix, suffix string) (gitops.WorktreeResult, error) {
		return gitops.WorktreeResult{WorktreeRoot: repoPath, WorkDir: repoPath, Branch: branchPrefix + suffix}, nil
	})

	eng, err := NewEngine(dataDir, wsStore, taskStore, pipeEng, evBus)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	t.Cleanup(func() {
		eng.Stop()
		for _, r := range pipeEng.ListRuns(ws.ID) {
			if r != nil && (r.Status == pipeline.RunRunning || r.Status == pipeline.RunAwaitingApproval) {
				_, _ = pipeEng.Abort(ws.ID, r.ID)
			}
		}
		waitForRunsSettled(t, pipeEng, ws.ID)
	})
	return dataDir, eng, ws, wsStore, taskStore, pipeEng, evBus
}

func TestTypesJSONSerialization(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	started := now.Add(-10 * time.Minute)
	completed := now.Add(-1 * time.Minute)

	origGoal := Goal{
		ID:                    "goal-1234",
		WorkspaceID:           "ws-1",
		Title:                 "Serialize Everything",
		Description:           "Verify round-trip JSON encoding",
		Status:                GoalActive,
		Priority:              tasks.PriorityCritical,
		TargetLayers:          []string{"backend", "frontend"},
		AutoCreatePRs:         true,
		AutoPRDraft:           true,
		AutoMergeToDevelop:    true,
		AutoMergeTargetBranch: "develop",
		ProtectedBranches:     []string{"main", "release/*"},
		UseWorktrees:          true,
		EnableVerifier:        true,
		MaxVerifierFixLoops:   2,
		AutoPlan:              true,
		MaxRetriesPerTask:     3,
		MaxConcurrentRuns:     4,
		StopOnFailure:         true,
		TargetReleaseTag:      "v2.5.0",
		Progress: GoalProgress{
			TotalTasks:      4,
			CompletedTasks:  2,
			InProgressTasks: 1,
			ReviewTasks:     1,
			BacklogTasks:    0,
			Percent:         75,
		},
		CreatedAt:   now,
		UpdatedAt:   now,
		StartedAt:   &started,
		CompletedAt: &completed,
	}

	raw, err := json.Marshal(origGoal)
	if err != nil {
		t.Fatalf("Marshal Goal: %v", err)
	}
	var gotGoal Goal
	if err := json.Unmarshal(raw, &gotGoal); err != nil {
		t.Fatalf("Unmarshal Goal: %v", err)
	}
	if gotGoal.ID != origGoal.ID || gotGoal.Status != origGoal.Status || gotGoal.Progress.Percent != 75 ||
		gotGoal.StartedAt == nil || !gotGoal.StartedAt.Equal(started) ||
		gotGoal.CompletedAt == nil || !gotGoal.CompletedAt.Equal(completed) ||
		len(gotGoal.TargetLayers) != 2 || len(gotGoal.ProtectedBranches) != 2 {
		t.Fatalf("Goal round-trip mismatch: got %+v", gotGoal)
	}

	patch := GoalPatch{
		Title:              strPtr("Updated"),
		MaxConcurrentRuns:  intPtr(5),
		AutoMergeToDevelop: boolPtr(true),
		ProtectedBranches:  slicePtr([]string{"main"}),
		StartedAt:          &started,
	}
	rawPatch, err := json.Marshal(patch)
	if err != nil {
		t.Fatalf("Marshal GoalPatch: %v", err)
	}
	var gotPatch GoalPatch
	if err := json.Unmarshal(rawPatch, &gotPatch); err != nil {
		t.Fatalf("Unmarshal GoalPatch: %v", err)
	}
	if gotPatch.Title == nil || *gotPatch.Title != "Updated" || gotPatch.MaxConcurrentRuns == nil || *gotPatch.MaxConcurrentRuns != 5 || gotPatch.Description != nil {
		t.Fatalf("GoalPatch round-trip mismatch: %+v", gotPatch)
	}

	cfg := DefaultWorkspaceConfig()
	cfg.LastTickAt = &now
	cfg.LastAction = "tick"
	cfg.LastError = "err"
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal WorkspaceConfig: %v", err)
	}
	var gotCfg WorkspaceConfig
	if err := json.Unmarshal(rawCfg, &gotCfg); err != nil {
		t.Fatalf("Unmarshal WorkspaceConfig: %v", err)
	}
	if gotCfg.MaxConcurrentPipelines != 3 || gotCfg.LastTickAt == nil || !gotCfg.LastTickAt.Equal(now) {
		t.Fatalf("WorkspaceConfig round-trip mismatch: %+v", gotCfg)
	}

	draft := TicketDraft{
		Title:          "Draft",
		Description:    "Desc",
		Priority:       tasks.PriorityHigh,
		TargetLayer:    "backend",
		Tags:           []string{"autopilot"},
		DependsOnIndex: []int{0, 1},
	}
	rawDraft, err := json.Marshal(draft)
	if err != nil {
		t.Fatalf("Marshal TicketDraft: %v", err)
	}
	var gotDraft TicketDraft
	if err := json.Unmarshal(rawDraft, &gotDraft); err != nil {
		t.Fatalf("Unmarshal TicketDraft: %v", err)
	}
	if gotDraft.Title != draft.Title || len(gotDraft.DependsOnIndex) != 2 {
		t.Fatalf("TicketDraft round-trip mismatch: %+v", gotDraft)
	}

	tick := TickResult{
		WorkspaceID: "ws-1",
		Started:     []string{"t1"},
		RunIDs:      []string{"r1"},
		ActiveRuns:  1,
		QueuedTasks: 2,
		Message:     "1 Task(s) gestartet",
	}
	rawTick, err := json.Marshal(tick)
	if err != nil {
		t.Fatalf("Marshal TickResult: %v", err)
	}
	var gotTick TickResult
	if err := json.Unmarshal(rawTick, &gotTick); err != nil {
		t.Fatalf("Unmarshal TickResult: %v", err)
	}
	if gotTick.WorkspaceID != "ws-1" || gotTick.QueuedTasks != 2 || len(gotTick.RunIDs) != 1 {
		t.Fatalf("TickResult round-trip mismatch: %+v", gotTick)
	}
}

func TestStoreNewAndLoadAllEdgeCases(t *testing.T) {
	if _, err := NewStore(""); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for empty dataDir, got %v", err)
	}
	if _, err := NewStore("   "); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for whitespace dataDir, got %v", err)
	}

	// Regular file as dataDir causes MkdirAll to fail.
	tmpFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(tmpFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := NewStore(tmpFile); err == nil {
		t.Fatalf("expected error when dataDir is a file")
	}

	// Pre-populate autopilot dir with skipped entries and edge-case JSON files.
	dataDir := t.TempDir()
	apDir := filepath.Join(dataDir, "autopilot")
	if err := os.MkdirAll(filepath.Join(apDir, "subdir"), 0o700); err != nil {
		t.Fatalf("MkdirAll subdir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(apDir, "notes.txt"), []byte("ignore"), 0o600)
	_ = os.WriteFile(filepath.Join(apDir, ".json"), []byte("{}"), 0o600)
	_ = os.WriteFile(filepath.Join(apDir, "ws-empty.json"), []byte("   \n"), 0o600)
	_ = os.WriteFile(filepath.Join(apDir, "ws-null.json"), []byte(`{"config":{"maxConcurrentPipelines":0},"goals":null}`), 0o600)
	_ = os.WriteFile(filepath.Join(apDir, "ws-defaults.json"), []byte(`{"config":{"maxConcurrentPipelines":99,"maxVerifierFixLoops":-2},"goals":[{"id":"g1","workspaceId":"wrong","title":"Needs defaults"}]}`), 0o600)

	st, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore with edge-case files: %v", err)
	}
	if cfg := st.GetConfig("ws-empty"); cfg.MaxConcurrentPipelines != 3 {
		t.Fatalf("expected default config for ws-empty, got %+v", cfg)
	}
	if cfg := st.GetConfig("ws-null"); cfg.MaxConcurrentPipelines != 1 {
		t.Fatalf("expected clamped maxConcurrent=1 for ws-null, got %+v", cfg)
	}
	if goals := st.ListGoals("ws-null"); goals == nil || len(goals) != 0 {
		t.Fatalf("expected non-nil empty goals for ws-null, got %#v", goals)
	}
	if cfg := st.GetConfig("ws-defaults"); cfg.MaxConcurrentPipelines != 10 || cfg.MaxVerifierFixLoops != 0 {
		t.Fatalf("expected clamped config for ws-defaults, got %+v", cfg)
	}
	g, ok := st.GetGoal("ws-defaults", "g1")
	if !ok || g.WorkspaceID != "ws-defaults" || g.Status != GoalDraft || g.Priority != tasks.PriorityMedium {
		t.Fatalf("expected normalized goal defaults, ok=%v g=%+v", ok, g)
	}

	// Corrupt JSON causes NewStore to fail.
	badDir := t.TempDir()
	badAP := filepath.Join(badDir, "autopilot")
	_ = os.MkdirAll(badAP, 0o700)
	_ = os.WriteFile(filepath.Join(badAP, "broken.json"), []byte("{not-json"), 0o600)
	if _, err := NewStore(badDir); err == nil {
		t.Fatalf("expected error on corrupt JSON in NewStore")
	}
}

func TestStoreValidationPatchingCloningAndExternalReload(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// fileStamp.equal edge cases.
	t1 := time.Now().UTC()
	t2 := t1.Add(time.Second)
	if (fileStamp{exists: true}).equal(fileStamp{exists: false}) {
		t.Fatalf("expected different exists to be unequal")
	}
	if !(fileStamp{exists: false}).equal(fileStamp{exists: false}) {
		t.Fatalf("expected both missing to be equal")
	}
	if !(fileStamp{exists: true, size: 10, modTime: t1}).equal(fileStamp{exists: true, size: 10, modTime: t1}) {
		t.Fatalf("expected matching stamps to be equal")
	}
	if (fileStamp{exists: true, size: 10, modTime: t1}).equal(fileStamp{exists: true, size: 11, modTime: t1}) {
		t.Fatalf("expected different size to be unequal")
	}
	if (fileStamp{exists: true, size: 10, modTime: t1}).equal(fileStamp{exists: true, size: 10, modTime: t2}) {
		t.Fatalf("expected different modTime to be unequal")
	}

	// Invalid workspace IDs across methods.
	for _, badWS := range []string{"", " ", ".", "..", "a/b", `a\b`} {
		if _, err := st.SetConfig(badWS, DefaultWorkspaceConfig()); !errors.Is(err, ErrInvalidGoal) {
			t.Fatalf("SetConfig(%q) expected ErrInvalidGoal, got %v", badWS, err)
		}
		if _, err := st.CreateGoal(badWS, Goal{Title: "ok"}); !errors.Is(err, ErrInvalidGoal) {
			t.Fatalf("CreateGoal(%q) expected ErrInvalidGoal, got %v", badWS, err)
		}
		if _, err := st.UpdateGoal(badWS, "g1", GoalPatch{}); !errors.Is(err, ErrInvalidGoal) {
			t.Fatalf("UpdateGoal(%q) expected ErrInvalidGoal, got %v", badWS, err)
		}
		if err := st.DeleteGoal(badWS, "g1"); !errors.Is(err, ErrInvalidGoal) {
			t.Fatalf("DeleteGoal(%q) expected ErrInvalidGoal, got %v", badWS, err)
		}
		if cfg := st.GetConfig(badWS); cfg.MaxConcurrentPipelines != 3 {
			t.Fatalf("GetConfig(%q) expected default config, got %+v", badWS, cfg)
		}
	}

	// Unknown workspace lookups.
	if goals := st.ListGoals("nonexistent"); goals == nil || len(goals) != 0 {
		t.Fatalf("expected empty goals slice for unknown workspace, got %#v", goals)
	}
	if _, ok := st.GetGoal("nonexistent", "g1"); ok {
		t.Fatalf("expected GetGoal false for unknown workspace")
	}

	wsID := "ws-full"
	// SetConfig normalization and deep copy isolation.
	tickTime := time.Now().UTC().Truncate(time.Second)
	savedCfg, err := st.SetConfig(wsID, WorkspaceConfig{
		Enabled:                true,
		MaxConcurrentPipelines: 0, // clamped to 1
		MaxVerifierFixLoops:    -5,
		AutoMergeTargetBranch:  "  develop  ",
		ProtectedBranches:      []string{" main ", "", "main", "prod"},
		DefaultStartLayer:      " backend ",
		LastAction:             " did stuff ",
		LastError:              " minor ",
		LastTickAt:             &tickTime,
	})
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if savedCfg.MaxConcurrentPipelines != 1 || savedCfg.MaxVerifierFixLoops != 0 ||
		savedCfg.AutoMergeTargetBranch != "develop" || len(savedCfg.ProtectedBranches) != 2 ||
		savedCfg.DefaultStartLayer != "backend" || savedCfg.LastAction != "did stuff" || savedCfg.LastError != "minor" {
		t.Fatalf("unexpected normalized config: %+v", savedCfg)
	}
	savedCfg.ProtectedBranches[0] = "mutated"
	*savedCfg.LastTickAt = tickTime.Add(time.Hour)
	reReadCfg := st.GetConfig(wsID)
	if reReadCfg.ProtectedBranches[0] != "main" || !reReadCfg.LastTickAt.Equal(tickTime) {
		t.Fatalf("config clone isolation violated: %+v", reReadCfg)
	}

	// CreateGoal validation errors.
	if _, err := st.CreateGoal(wsID, Goal{Title: "   "}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for empty title, got %v", err)
	}
	if _, err := st.CreateGoal(wsID, Goal{Title: "bad status", Status: GoalStatus("bogus")}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for bad status, got %v", err)
	}
	if _, err := st.CreateGoal(wsID, Goal{Title: "bad prio", Priority: tasks.Priority("urgent")}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for bad priority, got %v", err)
	}

	// CreateGoal defaults, clamping, slice cleanup, and time pointer cloning.
	startAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	endAt := time.Now().UTC().Truncate(time.Second)
	g1, err := st.CreateGoal(wsID, Goal{
		Title:               "  First Goal  ",
		Description:         "  Desc  ",
		Status:              GoalStatus("  PLANNING "),
		Priority:            tasks.Priority("  LOW "),
		TargetLayers:        []string{"  ", " "},
		ProtectedBranches:   []string{" main ", "main", "release/*"},
		MaxConcurrentRuns:   99,
		MaxRetriesPerTask:   -3,
		MaxVerifierFixLoops: -4,
		StartedAt:           &startAt,
		CompletedAt:         &endAt,
	})
	if err != nil {
		t.Fatalf("CreateGoal g1: %v", err)
	}
	if g1.Title != "First Goal" || g1.Description != "Desc" || g1.Status != GoalPlanning || g1.Priority != tasks.PriorityLow ||
		g1.TargetLayers != nil || len(g1.ProtectedBranches) != 2 || g1.MaxConcurrentRuns != 10 ||
		g1.MaxRetriesPerTask != 0 || g1.MaxVerifierFixLoops != 0 {
		t.Fatalf("unexpected g1: %+v", g1)
	}
	g1.ProtectedBranches[0] = "mutated"
	*g1.StartedAt = startAt.Add(time.Hour)
	g1Check, ok := st.GetGoal(wsID, g1.ID)
	if !ok || g1Check.ProtectedBranches[0] != "main" || !g1Check.StartedAt.Equal(startAt) {
		t.Fatalf("goal clone isolation violated: %+v", g1Check)
	}
	if _, ok := st.GetGoal(wsID, "does-not-exist"); ok {
		t.Fatalf("expected false for missing goalID")
	}

	g2, err := st.CreateGoal(wsID, Goal{
		Title:             "Second Goal",
		Status:            GoalStatus("FAILED"),
		Priority:          tasks.PriorityCritical,
		MaxConcurrentRuns: -2,
	})
	if err != nil {
		t.Fatalf("CreateGoal g2: %v", err)
	}
	if g2.MaxConcurrentRuns != 0 || g2.Status != GoalFailed {
		t.Fatalf("unexpected g2: %+v", g2)
	}
	g3, err := st.CreateGoal(wsID, Goal{Title: "Third Goal", Priority: tasks.PriorityMedium})
	if err != nil {
		t.Fatalf("CreateGoal g3: %v", err)
	}

	// UpdateGoal errors.
	if _, err := st.UpdateGoal(wsID, "   ", GoalPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty goalID, got %v", err)
	}
	if _, err := st.UpdateGoal(wsID, "missing", GoalPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing goalID, got %v", err)
	}
	if _, err := st.UpdateGoal(wsID, g1.ID, GoalPatch{Title: strPtr("   ")}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for empty patch title, got %v", err)
	}
	if _, err := st.UpdateGoal(wsID, g1.ID, GoalPatch{Status: statusPtr("invalid")}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for invalid patch status, got %v", err)
	}
	if _, err := st.UpdateGoal(wsID, g1.ID, GoalPatch{Priority: prioPtr("invalid")}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for invalid patch priority, got %v", err)
	}

	// UpdateGoal patching EVERY field including clamping.
	newStart := startAt.Add(-time.Hour)
	newEnd := endAt.Add(time.Hour)
	patched, err := st.UpdateGoal(wsID, g1.ID, GoalPatch{
		Title:                 strPtr("  Patched Title  "),
		Description:           strPtr("  Patched Desc "),
		Status:                statusPtr(GoalActive),
		Priority:              prioPtr(tasks.PriorityHigh),
		TargetLayers:          slicePtr([]string{" backend ", "backend", "frontend"}),
		AutoCreatePRs:         boolPtr(true),
		AutoPRDraft:           boolPtr(true),
		AutoMergeToDevelop:    boolPtr(true),
		AutoMergeTargetBranch: strPtr(" integration "),
		ProtectedBranches:     slicePtr([]string{" main ", "prod"}),
		UseWorktrees:          boolPtr(true),
		EnableVerifier:        boolPtr(true),
		MaxVerifierFixLoops:   intPtr(-9),
		AutoPlan:              boolPtr(true),
		MaxRetriesPerTask:     intPtr(-1),
		MaxConcurrentRuns:     intPtr(50),
		StopOnFailure:         boolPtr(true),
		TargetReleaseTag:      strPtr(" v4.0.0 "),
		StartedAt:             timePtr(newStart),
		CompletedAt:           timePtr(newEnd),
	})
	if err != nil {
		t.Fatalf("UpdateGoal full patch: %v", err)
	}
	if patched.Title != "Patched Title" || patched.Description != "Patched Desc" ||
		patched.Status != GoalActive || patched.Priority != tasks.PriorityHigh ||
		len(patched.TargetLayers) != 2 || !patched.AutoCreatePRs || !patched.AutoPRDraft ||
		!patched.AutoMergeToDevelop || patched.AutoMergeTargetBranch != "integration" ||
		len(patched.ProtectedBranches) != 2 || !patched.UseWorktrees || !patched.EnableVerifier ||
		patched.MaxVerifierFixLoops != 0 || !patched.AutoPlan || patched.MaxRetriesPerTask != 0 ||
		patched.MaxConcurrentRuns != 10 || !patched.StopOnFailure || patched.TargetReleaseTag != "v4.0.0" ||
		!patched.StartedAt.Equal(newStart) || !patched.CompletedAt.Equal(newEnd) {
		t.Fatalf("full patch mismatch: %+v", patched)
	}
	if clamped, err := st.UpdateGoal(wsID, g1.ID, GoalPatch{MaxConcurrentRuns: intPtr(-5)}); err != nil || clamped.MaxConcurrentRuns != 0 {
		t.Fatalf("expected MaxConcurrentRuns clamped to 0, err=%v got=%+v", err, clamped)
	}

	// ListGoals sorting: critical (g2) -> high (g1) -> medium (g3).
	// Also add another medium goal with earlier/same timestamp to exercise CreatedAt/ID tie-breakers.
	g4, err := st.CreateGoal(wsID, Goal{Title: "Fourth Goal", Priority: tasks.PriorityMedium})
	if err != nil {
		t.Fatalf("CreateGoal g4: %v", err)
	}
	listed := st.ListGoals(wsID)
	if len(listed) != 4 || listed[0].ID != g2.ID || listed[1].ID != g1.ID {
		t.Fatalf("unexpected priority sort order: %+v", listed)
	}
	// g4 created after g3 (same priority), so g4 should precede g3.
	if listed[2].ID != g4.ID || listed[3].ID != g3.ID {
		t.Fatalf("expected g4 before g3 by CreatedAt desc, got %s then %s", listed[2].ID, listed[3].ID)
	}

	// DeleteGoal errors and success.
	if err := st.DeleteGoal(wsID, "   "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty delete goalID, got %v", err)
	}
	if err := st.DeleteGoal(wsID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing delete goalID, got %v", err)
	}
	if err := st.DeleteGoal(wsID, g4.ID); err != nil {
		t.Fatalf("DeleteGoal g4: %v", err)
	}

	// External disk modification & deletion refresh.
	wsFile := st.workspaceFilePath(wsID)
	extRec := workspaceRecord{
		Config: WorkspaceConfig{Enabled: false, MaxConcurrentPipelines: 7},
		Goals:  []Goal{{ID: "ext-1", Title: "External", Priority: tasks.PriorityLow, Status: GoalPaused}},
	}
	extBytes, _ := json.MarshalIndent(extRec, "", "  ")
	if err := os.WriteFile(wsFile, extBytes, 0o600); err != nil {
		t.Fatalf("WriteFile external: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(wsFile, future, future)
	if got := st.GetConfig(wsID); got.MaxConcurrentPipelines != 7 {
		t.Fatalf("expected external config reload, got %+v", got)
	}
	if gExt, ok := st.GetGoal(wsID, "ext-1"); !ok || gExt.Title != "External" {
		t.Fatalf("expected external goal reload, ok=%v g=%+v", ok, gExt)
	}

	// Corrupt file causes reload errors on mutating methods.
	if err := os.WriteFile(wsFile, []byte("{bad"), 0o600); err != nil {
		t.Fatalf("WriteFile corrupt: %v", err)
	}
	if _, err := st.SetConfig(wsID, DefaultWorkspaceConfig()); err == nil {
		t.Fatalf("expected SetConfig error on corrupt file")
	}
	if _, err := st.CreateGoal(wsID, Goal{Title: "x"}); err == nil {
		t.Fatalf("expected CreateGoal error on corrupt file")
	}
	if _, err := st.UpdateGoal(wsID, "ext-1", GoalPatch{}); err == nil {
		t.Fatalf("expected UpdateGoal error on corrupt file")
	}
	if err := st.DeleteGoal(wsID, "ext-1"); err == nil {
		t.Fatalf("expected DeleteGoal error on corrupt file")
	}

	// Deleting file resets record on reload.
	if err := os.Remove(wsFile); err != nil {
		t.Fatalf("Remove wsFile: %v", err)
	}
	if got := st.GetConfig(wsID); got.MaxConcurrentPipelines != 3 {
		t.Fatalf("expected default config after external delete, got %+v", got)
	}

	// Target path as directory triggers read error on reload and rename error on save.
	dirWS := "ws-isdir"
	if err := os.MkdirAll(st.workspaceFilePath(dirWS), 0o700); err != nil {
		t.Fatalf("MkdirAll dirWS: %v", err)
	}
	st.mu.Lock()
	if err := st.reloadWorkspaceLocked(dirWS); err == nil {
		st.mu.Unlock()
		t.Fatalf("expected reloadWorkspaceLocked error when target is directory")
	}
	if err := st.saveWorkspaceLocked(dirWS, nil); err == nil {
		st.mu.Unlock()
		t.Fatalf("expected saveWorkspaceLocked error when target is directory")
	}
	st.mu.Unlock()

	// Helper unit assertions.
	if priorityWeight(tasks.Priority("unknown")) != 0 {
		t.Fatalf("expected unknown priority weight 0")
	}
	if isValidGoalStatus("nope") || isValidPriority("nope") {
		t.Fatalf("expected invalid status/priority to return false")
	}
	if newGoalID() == newGoalID() {
		t.Fatalf("expected unique goal IDs")
	}
}

func TestDecomposerBranchesAndEdgeCases(t *testing.T) {
	// isOrchestratorHubLayer.
	for _, role := range []string{"orchestrator", "MASTER", " controller ", "Hub"} {
		if !isOrchestratorHubLayer(config.LayerConfig{Role: role}) {
			t.Fatalf("expected role %q to be orchestrator hub", role)
		}
	}
	if !isOrchestratorHubLayer(config.LayerConfig{Role: "backend", Access: "READ-ONLY"}) {
		t.Fatalf("expected read-only layer to be orchestrator hub")
	}
	if isOrchestratorHubLayer(config.LayerConfig{Role: "backend", Access: "read-write"}) {
		t.Fatalf("did not expect backend read-write layer to be hub")
	}

	// layerOrderRank.
	rankCases := map[string]int{
		"ui-lib": 0, "uilib": 0, "shared": 0, "contracts": 0, "sdk": 0,
		"backend": 1, "api": 1, "server": 1,
		"daemon": 2, "worker": 2, "service": 2, "agent": 2,
		"frontend": 3, "web": 3, "app": 3, "ui": 3, "client": 3,
		"infra": 4, "": 4,
	}
	for role, want := range rankCases {
		if got := layerOrderRank(role); got != want {
			t.Fatalf("layerOrderRank(%q) = %d, want %d", role, got, want)
		}
	}

	// Single actionable layer with empty priority and empty description + TargetLayers filter by Name.
	ws := config.Workspace{
		ID:   "ws-dec",
		Name: "DecWS",
		Layers: []config.LayerConfig{
			{ID: "hub", Name: "Hub", Role: "orchestrator"},
			{ID: "be", Name: "Backend API", Role: "backend"},
			{ID: "fe", Name: "Web UI", Role: "frontend"},
		},
	}
	singleDrafts := DecomposeInstant(ws, Goal{
		Title:        "Solo Layer",
		TargetLayers: []string{"  ", "web ui"},
	})
	if len(singleDrafts) != 3 || singleDrafts[0].TargetLayer != "fe" || singleDrafts[0].Priority != tasks.PriorityMedium {
		t.Fatalf("unexpected single-layer drafts: %+v", singleDrafts)
	}
	if !strings.Contains(singleDrafts[0].Description, "Solo Layer") || !strings.Contains(singleDrafts[0].Description, "Web UI") {
		t.Fatalf("expected title fallback & layer hint in description, got %q", singleDrafts[0].Description)
	}

	// Zero actionable layers (TargetLayers matches nothing).
	zeroDrafts := DecomposeInstant(ws, Goal{
		Title:        "No Layer Match",
		TargetLayers: []string{"missing-layer"},
	})
	if len(zeroDrafts) != 3 || zeroDrafts[0].TargetLayer != "" {
		t.Fatalf("expected 3 stages with empty TargetLayer, got %+v", zeroDrafts)
	}

	// Multi-layer with duplicate ranks, empty name fallback to ID, empty role tag, and unknown role (rank 4).
	multiWS := config.Workspace{
		ID:   "ws-parallel",
		Name: "Parallel",
		Layers: []config.LayerConfig{
			{ID: "infra-1", Name: "", Role: ""},
			{ID: "api-1", Name: "API 1", Role: "api"},
			{ID: "api-2", Name: "API 2", Role: "server"},
			{ID: "sdk-1", Name: "SDK", Role: "sdk"},
		},
	}
	multiDrafts := DecomposeInstant(multiWS, Goal{Title: "Parallel Build"})
	if len(multiDrafts) != 4 {
		t.Fatalf("expected 4 drafts, got %d", len(multiDrafts))
	}
	if multiDrafts[0].TargetLayer != "sdk-1" || len(multiDrafts[0].DependsOnIndex) != 0 {
		t.Fatalf("expected sdk-1 first with no deps, got %+v", multiDrafts[0])
	}
	if multiDrafts[1].TargetLayer != "api-1" || multiDrafts[2].TargetLayer != "api-2" {
		t.Fatalf("expected api-1 then api-2 (stable rank 1), got %+v %+v", multiDrafts[1], multiDrafts[2])
	}
	if len(multiDrafts[1].DependsOnIndex) != 1 || multiDrafts[1].DependsOnIndex[0] != 0 ||
		len(multiDrafts[2].DependsOnIndex) != 1 || multiDrafts[2].DependsOnIndex[0] != 0 {
		t.Fatalf("expected both rank-1 layers to depend on sdk-1 [0]")
	}
	if multiDrafts[3].TargetLayer != "infra-1" || multiDrafts[3].Title != "[infra-1] Parallel Build" ||
		len(multiDrafts[3].Tags) != 1 || multiDrafts[3].Tags[0] != "autopilot" ||
		len(multiDrafts[3].DependsOnIndex) != 2 || multiDrafts[3].DependsOnIndex[0] != 1 || multiDrafts[3].DependsOnIndex[1] != 2 {
		t.Fatalf("unexpected rank-4 draft: %+v", multiDrafts[3])
	}

	// MaterializeTickets edge cases.
	if _, err := MaterializeTickets(nil, "ws", "g", nil); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for nil taskStore, got %v", err)
	}
	ts, err := tasks.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	empty, err := MaterializeTickets(ts, "ws", "g", nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty materialized slice, err=%v len=%d", err, len(empty))
	}

	// Forward dependency backfill, self-dependency ignored, out-of-range ignored, empty priority defaulted.
	created, err := MaterializeTickets(ts, "ws", "g", []TicketDraft{
		{Title: "First", DependsOnIndex: []int{0, -1, 99, 1}},
		{Title: "Second", Priority: tasks.PriorityHigh, DependsOnIndex: []int{0}},
	})
	if err != nil {
		t.Fatalf("MaterializeTickets forward dep: %v", err)
	}
	if created[0].Priority != tasks.PriorityMedium {
		t.Fatalf("expected default medium priority, got %s", created[0].Priority)
	}
	if len(created[0].DependsOn) != 1 || created[0].DependsOn[0] != created[1].ID {
		t.Fatalf("expected forward dependency backfilled on task 0 -> %s, got %v", created[1].ID, created[0].DependsOn)
	}
	if len(created[1].DependsOn) != 1 || created[1].DependsOn[0] != created[0].ID {
		t.Fatalf("expected backward dependency on task 1 -> %s, got %v", created[0].ID, created[1].DependsOn)
	}

	// Error path when taskStore.Create fails (empty title).
	if _, err := MaterializeTickets(ts, "ws", "g", []TicketDraft{{Title: "   "}}); err == nil {
		t.Fatalf("expected error from MaterializeTickets on empty title")
	}

	// BuildAIDecomposePrompt single-repo + TargetReleaseTag + empty Description.
	promptSingle := BuildAIDecomposePrompt(config.Workspace{ID: "ws-s", Name: "Solo"}, Goal{
		Title:            "Ship v1",
		Priority:         tasks.PriorityHigh,
		TargetReleaseTag: "v1.0.0",
	})
	if !strings.Contains(promptSingle, "Single-Repo Workspace") || !strings.Contains(promptSingle, "v1.0.0") || strings.Contains(promptSingle, "**Beschreibung:**") {
		t.Fatalf("unexpected single-repo prompt:\n%s", promptSingle)
	}
}

func TestEngineLifecycleAndFacadeMethods(t *testing.T) {
	if _, err := NewEngine("", nil, nil, nil, nil); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal for empty dataDir, got %v", err)
	}

	_, eng, ws, _, taskStore, _, _ := setupExtraTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)

	// Start/Stop idempotency and tickInterval<=0 fallback.
	eng.tickInterval = 0
	eng.Start()
	eng.Start() // no-op
	eng.Stop()
	eng.Stop()  // no-op
	eng.Start() // no-op after Stop

	// NotifyWorkspace edge cases (empty, whitespace, full buffer non-blocking).
	eng.NotifyWorkspace("")
	eng.NotifyWorkspace("   ")
	for i := 0; i < 80; i++ {
		eng.NotifyWorkspace("ws-overflow")
	}

	// Drain buffer before testing background loop with short ticker.
	_, engLoop, wsLoop, _, _, _, _ := setupExtraTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	engLoop.tickInterval = 10 * time.Millisecond
	if _, err := engLoop.SetConfig(wsLoop.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 1}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	engLoop.Start()
	engLoop.NotifyWorkspace(wsLoop.ID)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if engLoop.GetConfig(wsLoop.ID).LastTickAt != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	engLoop.Stop()
	if engLoop.GetConfig(wsLoop.ID).LastTickAt == nil {
		t.Fatalf("expected background loop to execute TickWorkspace and set LastTickAt")
	}

	// tickAllWorkspaces with nil wsStore returns safely.
	bareEng, err := NewEngine(t.TempDir(), nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("NewEngine bare: %v", err)
	}
	bareEng.tickAllWorkspaces()
	if p := bareEng.ComputeGoalProgress("ws", "g"); p != (GoalProgress{}) {
		t.Fatalf("expected zero progress when taskStore is nil, got %+v", p)
	}
	if _, err := bareEng.DecomposeGoalInstant("ws", "g"); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal when wsStore/taskStore nil, got %v", err)
	}

	// Facade SetConfig invalid error & enabled path.
	if _, err := eng.SetConfig("../bad", DefaultWorkspaceConfig()); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal from SetConfig, got %v", err)
	}
	if cfg, err := eng.SetConfig(ws.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 2}); err != nil || !cfg.Enabled {
		t.Fatalf("expected enabled config, err=%v cfg=%+v", err, cfg)
	}

	// CreateGoal invalid error & active goal creation.
	if _, err := eng.CreateGoal(ws.ID, Goal{Title: ""}); !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal from CreateGoal, got %v", err)
	}
	g, err := eng.CreateGoal(ws.ID, Goal{Title: "Facade Goal", Status: GoalActive, Priority: tasks.PriorityHigh})
	if err != nil {
		t.Fatalf("CreateGoal active: %v", err)
	}

	// Add tasks across all statuses to exercise ComputeGoalProgress.
	for _, st := range []tasks.Status{tasks.StatusDone, tasks.StatusReview, tasks.StatusInProgress, tasks.StatusBacklog} {
		if _, err := taskStore.Create(ws.ID, tasks.Task{Title: string(st), GoalID: g.ID, Status: st}); err != nil {
			t.Fatalf("Create task %s: %v", st, err)
		}
	}

	list := eng.ListGoalsWithProgress(ws.ID)
	if len(list) != 1 || list[0].Progress.TotalTasks != 4 || list[0].Progress.CompletedTasks != 1 ||
		list[0].Progress.ReviewTasks != 1 || list[0].Progress.InProgressTasks != 1 ||
		list[0].Progress.BacklogTasks != 1 || list[0].Progress.Percent != 50 {
		t.Fatalf("unexpected ListGoalsWithProgress: %+v", list)
	}
	if _, ok := eng.GetGoalWithProgress(ws.ID, "missing"); ok {
		t.Fatalf("expected GetGoalWithProgress false for missing goal")
	}
	gotG, ok := eng.GetGoalWithProgress(ws.ID, g.ID)
	if !ok || gotG.Progress.Percent != 50 {
		t.Fatalf("unexpected GetGoalWithProgress: ok=%v g=%+v", ok, gotG)
	}

	// UpdateGoal errors and active notification path.
	if _, err := eng.UpdateGoal(ws.ID, "missing", GoalPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound from UpdateGoal, got %v", err)
	}
	if upd, err := eng.UpdateGoal(ws.ID, g.ID, GoalPatch{Title: strPtr("Facade Renamed"), Status: statusPtr(GoalActive)}); err != nil || upd.Title != "Facade Renamed" {
		t.Fatalf("UpdateGoal failed: err=%v g=%+v", err, upd)
	}

	// StartGoal & PauseGoal errors and StartedAt preservation.
	if _, err := eng.StartGoal(ws.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound from StartGoal, got %v", err)
	}
	if _, err := eng.PauseGoal(ws.ID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound from PauseGoal, got %v", err)
	}
	started1, err := eng.StartGoal(ws.ID, g.ID)
	if err != nil || started1.StartedAt == nil {
		t.Fatalf("StartGoal failed: err=%v g=%+v", err, started1)
	}
	origStart := *started1.StartedAt
	if _, err := eng.PauseGoal(ws.ID, g.ID); err != nil {
		t.Fatalf("PauseGoal failed: %v", err)
	}
	started2, err := eng.StartGoal(ws.ID, g.ID)
	if err != nil || started2.StartedAt == nil || !started2.StartedAt.Equal(origStart) {
		t.Fatalf("expected StartGoal to preserve existing StartedAt, orig=%v got=%+v", origStart, started2.StartedAt)
	}

	// DecomposeGoalInstant errors.
	if _, err := eng.DecomposeGoalInstant("no-such-ws", g.ID); err == nil {
		t.Fatalf("expected error for unknown workspace in DecomposeGoalInstant")
	}
	if _, err := eng.DecomposeGoalInstant(ws.ID, "no-such-goal"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown goal in DecomposeGoalInstant, got %v", err)
	}

	// DeleteGoal error and deleteTasks=false preserves tasks.
	if err := eng.DeleteGoal(ws.ID, "missing", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound from DeleteGoal, got %v", err)
	}
	if err := eng.DeleteGoal(ws.ID, g.ID, false); err != nil {
		t.Fatalf("DeleteGoal(deleteTasks=false): %v", err)
	}
	if rem := taskStore.ListByGoal(ws.ID, g.ID); len(rem) != 4 {
		t.Fatalf("expected 4 tasks preserved after DeleteGoal(false), got %d", len(rem))
	}
}

func TestEngineTickDispatchRunsAndBuildStartRequest(t *testing.T) {
	// 1. Uninitialized / unknown workspace / paused / nil pipeEngine.
	bare, _ := NewEngine(t.TempDir(), nil, nil, nil, nil)
	if res := bare.TickWorkspace(""); !strings.Contains(res.Message, "nicht vollständig") {
		t.Fatalf("unexpected empty wsID message: %+v", res)
	}

	dataDir, eng, ws, wsStore, taskStore, pipeEng, evBus := setupExtraTestEnv(t, []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Access: config.AccessReadOnly},
		{ID: "backend", Name: "Backend", Role: "backend"},
		{ID: "frontend", Name: "Frontend", Role: "frontend"},
	}, nil)

	if res := eng.TickWorkspace("unknown-ws"); !strings.Contains(res.Message, "nicht gefunden") {
		t.Fatalf("unexpected unknown ws message: %+v", res)
	}
	if res := eng.TickWorkspace(ws.ID); !strings.Contains(res.Message, "pausiert") {
		t.Fatalf("unexpected paused message: %+v", res)
	}

	// Nil pipeEngine with enabled config persists LastTickAt.
	noPipeEng, err := NewEngine(t.TempDir(), wsStore, taskStore, nil, evBus)
	if err != nil {
		t.Fatalf("NewEngine noPipe: %v", err)
	}
	_, _ = noPipeEng.SetConfig(ws.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 2})
	if res := noPipeEng.TickWorkspace(ws.ID); !strings.Contains(res.Message, "Pipeline-Engine nicht verfügbar") {
		t.Fatalf("unexpected nil pipeEngine message: %+v", res)
	}

	// 2. Persisted blocked & awaiting approval runs for activeRuns accounting + budget auto-resume.
	now := time.Now().UTC()
	doneTask, _ := taskStore.Create(ws.ID, tasks.Task{Title: "Done task", Status: tasks.StatusDone, PipelineRunID: "pipe-blocked-done"})
	_ = doneTask
	reviewTask, _ := taskStore.Create(ws.ID, tasks.Task{Title: "Review task", Status: tasks.StatusReview, PipelineRunID: "pipe-blocked-review"})
	_ = reviewTask

	writePersistedPipelineRuns(t, dataDir, ws.ID, []*pipeline.PipelineRun{
		{ID: "pipe-blocked-done", WorkspaceID: ws.ID, Status: pipeline.RunBlocked, BlockedReason: "waiting", UpdatedAt: now},
		{ID: "pipe-blocked-review", WorkspaceID: ws.ID, Status: pipeline.RunBlocked, BlockedReason: "waiting", UpdatedAt: now},
		{ID: "pipe-blocked-stale", WorkspaceID: ws.ID, Status: pipeline.RunBlocked, BlockedReason: "old block", UpdatedAt: now.Add(-45 * time.Minute)},
		{ID: "pipe-blocked-recent", WorkspaceID: ws.ID, Status: pipeline.RunBlocked, BlockedReason: "recent block", UpdatedAt: now.Add(-5 * time.Minute)},
		{ID: "pipe-blocked-zero", WorkspaceID: ws.ID, Status: pipeline.RunBlocked, BlockedReason: "zero updated"},
		{ID: "pipe-awaiting", WorkspaceID: ws.ID, Status: pipeline.RunAwaitingApproval, UpdatedAt: now},
		{
			ID:            "pipe-budget-resume",
			WorkspaceID:   ws.ID,
			Status:        pipeline.RunBlocked,
			BlockedLayer:  "backend",
			BlockedReason: "daily budget exceeded",
			LayerOrder:    []string{"backend"},
			Layers: map[string]*pipeline.LayerExecution{
				"backend": {LayerID: "backend", Provider: "mock", Status: pipeline.StateBlocked},
			},
			UpdatedAt: now.Add(-2 * time.Minute),
		},
	})
	if err := pipeEng.LoadPersistedRuns(); err != nil {
		t.Fatalf("LoadPersistedRuns: %v", err)
	}

	// Set MaxConcurrentPipelines=3 so capacity is reached by blocked-recent + blocked-zero + awaiting (+ resumed run).
	_, _ = eng.SetConfig(ws.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 3})
	resFull := eng.TickWorkspace(ws.ID)
	if resFull.ActiveRuns < 3 || !strings.Contains(resFull.Message, "Ausgelastet") {
		t.Fatalf("expected full capacity tick result, got %+v", resFull)
	}
	// Verify budget-blocked run was auto-resumed and event emitted.
	foundBudgetEvent := false
	for _, ev := range evBus.History(ws.ID, 50) {
		if ev.RunID == "pipe-budget-resume" && strings.Contains(ev.Message, "budget-blockierten Run") {
			foundBudgetEvent = true
			break
		}
	}
	if !foundBudgetEvent {
		t.Fatalf("expected budget-blocked auto-resume event")
	}
	waitForRunsSettled(t, pipeEng, ws.ID)

	// 3. Standalone task selection (priority, deps, self/empty/unknown dep) and active goal sorting.
	_, eng2, ws2, _, ts2, pipeEng2, _ := setupExtraTestEnv(t, []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Access: config.AccessReadOnly},
		{ID: "backend", Name: "Backend", Role: "backend"},
		{ID: "frontend", Name: "Frontend", Role: "frontend"},
	}, nil)

	// Standalone tasks when cfg.Enabled=false are NOT picked.
	tDepDone, _ := ts2.Create(ws2.ID, tasks.Task{Title: "Dep Done", Status: tasks.StatusDone})
	tDepOpen, _ := ts2.Create(ws2.ID, tasks.Task{Title: "Dep Open", Status: tasks.StatusInProgress, PipelineRunID: "pipe-open"})
	tBlocked, _ := ts2.Create(ws2.ID, tasks.Task{Title: "Standalone Blocked", Status: tasks.StatusBacklog, Priority: tasks.PriorityCritical, DependsOn: []string{tDepOpen.ID}})
	tReadyLow, _ := ts2.Create(ws2.ID, tasks.Task{Title: "Standalone Low", Status: tasks.StatusBacklog, Priority: tasks.PriorityLow})
	tReadyHigh, _ := ts2.Create(ws2.ID, tasks.Task{
		Title:     "Standalone High",
		Status:    tasks.StatusBacklog,
		Priority:  tasks.PriorityHigh,
		DependsOn: []string{"", "unknown-dep", tDepDone.ID},
	})
	tReadyHigh.DependsOn = append(tReadyHigh.DependsOn, tReadyHigh.ID)
	_, _ = ts2.Update(ws2.ID, tReadyHigh.ID, tasks.TaskPatch{DependsOn: &tReadyHigh.DependsOn})

	// Test pickNextTask directly for deterministic ordering and allowStandalone=false.
	if _, _, ok := eng2.pickNextTask(ws2.ID, nil, false); ok {
		t.Fatalf("expected no standalone task when allowStandalone=false")
	}
	picked, pickedGoal, ok := eng2.pickNextTask(ws2.ID, nil, true)
	if !ok || pickedGoal != nil || picked.ID != tReadyHigh.ID {
		t.Fatalf("expected standalone high task %s, ok=%v goal=%v got=%+v", tReadyHigh.ID, ok, pickedGoal, picked)
	}
	_ = tBlocked
	_ = tReadyLow

	// Tick with enabled config and goal having higher MaxConcurrentRuns.
	gLow, _ := eng2.CreateGoal(ws2.ID, Goal{Title: "Low Goal", Status: GoalActive, Priority: tasks.PriorityLow, MaxConcurrentRuns: 15})
	gHigh1, _ := eng2.CreateGoal(ws2.ID, Goal{Title: "High Goal 1", Status: GoalActive, Priority: tasks.PriorityHigh})
	gHigh2, _ := eng2.CreateGoal(ws2.ID, Goal{Title: "High Goal 2", Status: GoalActive, Priority: tasks.PriorityHigh})
	// No tasks yet -> all active goals remain active, message reports no ready tasks.
	_, _ = eng2.SetConfig(ws2.ID, WorkspaceConfig{Enabled: false, MaxConcurrentPipelines: 1})
	resEmpty := eng2.TickWorkspace(ws2.ID)
	if !strings.Contains(resEmpty.Message, "Keine startbereiten Tasks") {
		t.Fatalf("expected no ready tasks message, got %+v", resEmpty)
	}
	_ = gLow
	_ = gHigh1
	_ = gHigh2

	// Standalone dispatch via TickWorkspace.
	_, _ = eng2.SetConfig(ws2.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 2, DefaultStartLayer: "frontend"})
	resStart := eng2.TickWorkspace(ws2.ID)
	if len(resStart.Started) == 0 || !strings.Contains(resStart.Message, "gestartet") {
		t.Fatalf("expected standalone task started, got %+v", resStart)
	}
	waitForRunsSettled(t, pipeEng2, ws2.ID)

	// 4. buildStartRequest edge cases.
	_, err = eng2.buildStartRequest(config.Workspace{ID: "empty"}, tasks.Task{Title: "x"}, nil, DefaultWorkspaceConfig())
	if err == nil {
		t.Fatalf("expected buildStartRequest error when workspace has no layers")
	}
	// Invalid TargetLayer falls back to first non-orchestrator layer ("backend").
	reqFallback, err := eng2.buildStartRequest(ws2, tasks.Task{
		Title:       "Fallback Task",
		Description: "With description",
		TargetLayer: "nonexistent",
	}, &Goal{
		ID:             "g-sub",
		Title:          "Sub Goal",
		UseWorktrees:   true,
		AutoPlan:       true,
		EnableVerifier: true,
	}, WorkspaceConfig{
		AutoMergeTargetBranch: "develop",
		ProtectedBranches:     []string{"main"},
	})
	if err != nil {
		t.Fatalf("buildStartRequest fallback: %v", err)
	}
	if reqFallback.StartLayer != "backend" || reqFallback.AutoMergeTargetBranch != "develop" ||
		len(reqFallback.ProtectedBranches) != 1 || reqFallback.ProtectedBranches[0] != "main" ||
		!strings.Contains(reqFallback.Ticket, "With description") || !strings.Contains(reqFallback.Ticket, "Sub Goal") {
		t.Fatalf("unexpected buildStartRequest fallback: %+v", reqFallback)
	}
	// DefaultStartLayer used when TargetLayer empty.
	reqDefault, err := eng2.buildStartRequest(ws2, tasks.Task{Title: "Default Layer"}, nil, WorkspaceConfig{DefaultStartLayer: "frontend"})
	if err != nil || reqDefault.StartLayer != "frontend" {
		t.Fatalf("expected DefaultStartLayer=frontend, err=%v req=%+v", err, reqDefault)
	}
	// All layers are orchestrator hubs -> falls back to ws.Layers[0].ID.
	hubOnlyWS := config.Workspace{
		ID:     "hub-only",
		Layers: []config.LayerConfig{{ID: "only-hub", Role: "orchestrator"}},
	}
	reqHub, err := eng2.buildStartRequest(hubOnlyWS, tasks.Task{Title: "Hub"}, nil, DefaultWorkspaceConfig())
	if err != nil || reqHub.StartLayer != "only-hub" {
		t.Fatalf("expected fallback to ws.Layers[0].ID, err=%v req=%+v", err, reqHub)
	}

	// TickWorkspace when workspace has no layers records buildStartRequest error in cfg.LastError.
	_, engNoLayer, wsNoLayer, _, tsNoLayer, _, _ := setupExtraTestEnv(t, nil, nil)
	_, _ = tsNoLayer.Create(wsNoLayer.ID, tasks.Task{Title: "No layer task", Status: tasks.StatusBacklog})
	_, _ = engNoLayer.SetConfig(wsNoLayer.ID, WorkspaceConfig{Enabled: true, MaxConcurrentPipelines: 1})
	resNoLayer := engNoLayer.TickWorkspace(wsNoLayer.ID)
	if !strings.Contains(resNoLayer.Message, "keine konfigurierten Pipeline-Layer") {
		t.Fatalf("expected missing layers error in TickWorkspace, got %+v", resNoLayer)
	}
	if !strings.Contains(engNoLayer.GetConfig(wsNoLayer.ID).LastError, "keine konfigurierten Pipeline-Layer") {
		t.Fatalf("expected LastError persisted in config")
	}
}

func TestEngineReconcileAndHelpers(t *testing.T) {
	// isServerShutdownAbort.
	if isServerShutdownAbort(nil) {
		t.Fatalf("expected false for nil run")
	}
	for _, reason := range []string{
		"Server-Shutdown",
		"graceful shutdown requested",
		"Server wird beendet",
		"Prozess vor Neustart beendet",
		"Server-Neustart",
	} {
		if !isServerShutdownAbort(&pipeline.PipelineRun{AbortReason: reason}) {
			t.Fatalf("expected shutdown abort match for %q", reason)
		}
	}
	if !isServerShutdownAbort(&pipeline.PipelineRun{
		LayerOrder: []string{"backend"},
		Layers:     map[string]*pipeline.LayerExecution{"backend": {LastError: "graceful shutdown"}},
	}) {
		t.Fatalf("expected shutdown abort match via layer LastError")
	}
	if isServerShutdownAbort(&pipeline.PipelineRun{AbortReason: "user clicked stop"}) {
		t.Fatalf("expected false for manual abort reason")
	}

	// isChangesRequested.
	if isChangesRequested(nil) || isChangesRequested(&pipeline.PipelineRun{}) {
		t.Fatalf("expected false for nil run / synthesis")
	}
	if !isChangesRequested(&pipeline.PipelineRun{Synthesis: &pipeline.SynthesisReport{Verdict: "CHANGES_REQUESTED"}}) ||
		!isChangesRequested(&pipeline.PipelineRun{Synthesis: &pipeline.SynthesisReport{Verdict: "FAILED"}}) ||
		!isChangesRequested(&pipeline.PipelineRun{Synthesis: &pipeline.SynthesisReport{VerifierVerdict: "CHANGES_REQUESTED"}}) {
		t.Fatalf("expected true for changes-requested / failed verdicts")
	}
	if isChangesRequested(&pipeline.PipelineRun{Synthesis: &pipeline.SynthesisReport{Verdict: "PASS"}}) {
		t.Fatalf("expected false for PASS verdict")
	}

	// extractRunError.
	if got := extractRunError(nil); got != "pipeline failed" {
		t.Fatalf("unexpected nil run error: %q", got)
	}
	if got := extractRunError(&pipeline.PipelineRun{AbortReason: "  abort x  "}); got != "abort x" {
		t.Fatalf("unexpected abort reason: %q", got)
	}
	if got := extractRunError(&pipeline.PipelineRun{BlockedReason: "  blocked x  "}); got != "blocked x" {
		t.Fatalf("unexpected blocked reason: %q", got)
	}
	if got := extractRunError(&pipeline.PipelineRun{
		LayerOrder: []string{"nil-layer", "empty-layer", "be"},
		Layers: map[string]*pipeline.LayerExecution{
			"nil-layer":   nil,
			"empty-layer": {LastError: "   "},
			"be":          {LastError: " compile failed "},
		},
	}); got != "be: compile failed" {
		t.Fatalf("unexpected layer error: %q", got)
	}
	if got := extractRunError(&pipeline.PipelineRun{ID: "r-9", Status: pipeline.RunFailed}); got != "pipeline r-9 ended with status FAILED" {
		t.Fatalf("unexpected fallback error: %q", got)
	}

	// reconcileOrphanedInProgressTasks covering remaining branches.
	dir := t.TempDir()
	ts, err := tasks.NewStore(dir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	eng, err := NewEngine(dir, nil, ts, nil, nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	wsID := "ws-rec"

	_, _ = ts.Create(wsID, tasks.Task{Title: "Backlog skip", Status: tasks.StatusBacklog})
	tOrphanRecent, _ := ts.Create(wsID, tasks.Task{Title: "Orphan recent", Status: tasks.StatusInProgress})
	tOrphanErr, _ := ts.Create(wsID, tasks.Task{Title: "Orphan with err", Status: tasks.StatusInProgress, LastError: "manual abort"})
	tMissingRecent, _ := ts.Create(wsID, tasks.Task{Title: "Missing run recent", Status: tasks.StatusInProgress, PipelineRunID: "gone-recent"})
	tMissingOld, _ := ts.Create(wsID, tasks.Task{Title: "Missing run old", Status: tasks.StatusInProgress, PipelineRunID: "gone-old"})
	tDoneReview, _ := ts.Create(wsID, tasks.Task{Title: "Done to review", Status: tasks.StatusInProgress, PipelineRunID: "r-done-rev"})
	tFailRetryGoal, _ := ts.Create(wsID, tasks.Task{Title: "Fail retry goal", Status: tasks.StatusInProgress, GoalID: "g-retry", PipelineRunID: "r-fail-1", AutoRetryCount: 0})
	tFailExhaustGoal, _ := ts.Create(wsID, tasks.Task{Title: "Fail exhaust goal", Status: tasks.StatusInProgress, GoalID: "g-retry", PipelineRunID: "r-fail-2", AutoRetryCount: 2})
	tFailStandalone, _ := ts.Create(wsID, tasks.Task{Title: "Fail standalone", Status: tasks.StatusInProgress, PipelineRunID: "r-fail-3", AutoRetryCount: 0})

	runsByID := map[string]*pipeline.PipelineRun{
		"r-done-rev": {ID: "r-done-rev", Status: pipeline.RunDone, AutoMergeToDevelop: false},
		"r-fail-1":   {ID: "r-fail-1", Status: pipeline.RunFailed, AbortReason: "boom 1"},
		"r-fail-2":   {ID: "r-fail-2", Status: pipeline.RunFailed, AbortReason: "boom 2"},
		"r-fail-3":   {ID: "r-fail-3", Status: pipeline.RunFailed, AbortReason: "boom 3"},
	}
	goals := map[string]Goal{"g-retry": {ID: "g-retry", MaxRetriesPerTask: 2}}

	// Within grace period: missing-run-recent & orphan-recent stay untouched.
	healedNow := eng.reconcileOrphanedInProgressTasks(wsID, ts.List(wsID), runsByID, goals, time.Now().UTC())
	if healedNow != 3 { // done-rev, fail-1, fail-3
		t.Fatalf("expected 3 healed within grace period, got %d", healedNow)
	}
	if got, _ := ts.Get(wsID, tOrphanRecent.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("expected recent orphan to remain in_progress")
	}
	if got, _ := ts.Get(wsID, tMissingRecent.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("expected recent missing-run task to remain in_progress")
	}
	if got, _ := ts.Get(wsID, tOrphanErr.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("expected orphan with LastError to remain in_progress")
	}
	if got, _ := ts.Get(wsID, tDoneReview.ID); got.Status != tasks.StatusReview {
		t.Fatalf("expected r-done-rev to transition to review, got %s", got.Status)
	}
	if got, _ := ts.Get(wsID, tFailRetryGoal.ID); got.Status != tasks.StatusBacklog || got.AutoRetryCount != 1 {
		t.Fatalf("expected goal task retried to backlog with count=1, got %+v", got)
	}
	if got, _ := ts.Get(wsID, tFailExhaustGoal.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("expected exhausted goal task to stay in_progress, got %+v", got)
	}
	if got, _ := ts.Get(wsID, tFailStandalone.ID); got.Status != tasks.StatusBacklog || got.AutoRetryCount != 1 {
		t.Fatalf("expected standalone task retried with default maxRetries=1, got %+v", got)
	}

	// Past grace period: missing-run-old, missing-run-recent, and orphan-recent heal.
	healedLater := eng.reconcileOrphanedInProgressTasks(wsID, ts.List(wsID), runsByID, goals, time.Now().UTC().Add(5*time.Minute))
	if healedLater != 3 {
		t.Fatalf("expected 3 healed after grace period, got %d", healedLater)
	}
	if got, _ := ts.Get(wsID, tMissingOld.ID); got.Status != tasks.StatusBacklog || got.PipelineRunID != "" {
		t.Fatalf("expected tMissingOld healed to backlog with empty runId, got %+v", got)
	}
}

func TestOnPipelineUpdateAllBranches(t *testing.T) {
	// Nil engine / nil run / non-terminal / empty ws / nil taskStore guards.
	var nilEng *Engine
	nilEng.OnPipelineUpdate(&pipeline.PipelineRun{Status: pipeline.RunDone})

	bare, _ := NewEngine(t.TempDir(), nil, nil, nil, nil)
	bare.OnPipelineUpdate(nil)
	bare.OnPipelineUpdate(&pipeline.PipelineRun{ID: "r1", WorkspaceID: "ws", Status: pipeline.RunRunning})
	bare.OnPipelineUpdate(&pipeline.PipelineRun{ID: "r1", WorkspaceID: "", Status: pipeline.RunDone})
	bare.OnPipelineUpdate(&pipeline.PipelineRun{ID: "r1", WorkspaceID: "ws", Status: pipeline.RunDone})

	_, eng, ws, _, ts, _, evBus := setupExtraTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)

	// RunDone: already review stays review, unrelated task ignored.
	tRev, _ := ts.Create(ws.ID, tasks.Task{Title: "Already review", Status: tasks.StatusReview, PipelineRunID: "pipe-rev"})
	tOther, _ := ts.Create(ws.ID, tasks.Task{Title: "Other", Status: tasks.StatusInProgress, PipelineRunID: "pipe-other"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-rev", WorkspaceID: ws.ID, Status: pipeline.RunDone})
	if got, _ := ts.Get(ws.ID, tRev.ID); got.Status != tasks.StatusReview {
		t.Fatalf("expected review task unchanged")
	}
	if got, _ := ts.Get(ws.ID, tOther.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("expected unrelated task unchanged")
	}

	// RunAborted: server-shutdown requeues to backlog and emits event.
	tShutdown, _ := ts.Create(ws.ID, tasks.Task{Title: "Shutdown Task", Status: tasks.StatusInProgress, PipelineRunID: "pipe-sd"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-sd", WorkspaceID: ws.ID, Status: pipeline.RunAborted, AbortReason: "Server-Shutdown"})
	if got, _ := ts.Get(ws.ID, tShutdown.ID); got.Status != tasks.StatusBacklog || got.PipelineRunID != "" {
		t.Fatalf("expected shutdown abort requeued to backlog, got %+v", got)
	}
	// Manual abort with exact default phrase does not double-wrap.
	tManualExact, _ := ts.Create(ws.ID, tasks.Task{Title: "Manual Exact", Status: tasks.StatusInProgress, PipelineRunID: "pipe-man-exact"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-man-exact", WorkspaceID: ws.ID, Status: pipeline.RunAborted, AbortReason: "Pipeline manuell abgebrochen"})
	if got, _ := ts.Get(ws.ID, tManualExact.ID); got.LastError != "Pipeline manuell abgebrochen" {
		t.Fatalf("expected no double-wrapping of abort message, got %q", got.LastError)
	}

	// RunFailed: skips done & review tasks.
	tDone, _ := ts.Create(ws.ID, tasks.Task{Title: "Done fail", Status: tasks.StatusDone, PipelineRunID: "pipe-fail-done"})
	tReview, _ := ts.Create(ws.ID, tasks.Task{Title: "Review fail", Status: tasks.StatusReview, PipelineRunID: "pipe-fail-rev"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-fail-done", WorkspaceID: ws.ID, Status: pipeline.RunFailed, AbortReason: "ignore"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-fail-rev", WorkspaceID: ws.ID, Status: pipeline.RunFailed, AbortReason: "ignore"})
	if got, _ := ts.Get(ws.ID, tDone.ID); got.Status != tasks.StatusDone || got.LastError != "" {
		t.Fatalf("expected done task preserved on RunFailed, got %+v", got)
	}
	if got, _ := ts.Get(ws.ID, tReview.ID); got.Status != tasks.StatusReview || got.LastError != "" {
		t.Fatalf("expected review task preserved on RunFailed, got %+v", got)
	}

	// RunFailed: StopOnFailure pauses active goal and emits EventHandoff (deterministic: background loop not started).
	gStop, _ := eng.CreateGoal(ws.ID, Goal{Title: "Stop Goal", Status: GoalActive, StopOnFailure: true, MaxRetriesPerTask: 0})
	tStop, _ := ts.Create(ws.ID, tasks.Task{Title: "Stop Task", GoalID: gStop.ID, Status: tasks.StatusInProgress, PipelineRunID: "pipe-stop-goal"})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-stop-goal", WorkspaceID: ws.ID, Status: pipeline.RunFailed, AbortReason: "fatal stop"})
	gStopAfter, _ := eng.GetGoalWithProgress(ws.ID, gStop.ID)
	if gStopAfter.Status != GoalPaused {
		t.Fatalf("expected StopOnFailure goal paused, got %s", gStopAfter.Status)
	}
	if got, _ := ts.Get(ws.ID, tStop.ID); got.LastError != "fatal stop" {
		t.Fatalf("expected LastError set on exhausted task, got %q", got.LastError)
	}
	foundPauseEvent := false
	for _, ev := range evBus.History(ws.ID, 50) {
		if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Stop Goal") {
			foundPauseEvent = true
			break
		}
	}
	if !foundPauseEvent {
		t.Fatalf("expected EventHandoff when StopOnFailure pauses goal")
	}

	// RunFailed: workspace PauseOnFailure disables autopilot config when goal doesn't StopOnFailure.
	_, _ = eng.SetConfig(ws.ID, WorkspaceConfig{Enabled: true, PauseOnFailure: true, MaxConcurrentPipelines: 2})
	tPauseCfg, _ := ts.Create(ws.ID, tasks.Task{Title: "Pause Cfg Task", Status: tasks.StatusInProgress, PipelineRunID: "pipe-pause-cfg", AutoRetryCount: 1})
	eng.OnPipelineUpdate(&pipeline.PipelineRun{ID: "pipe-pause-cfg", WorkspaceID: ws.ID, Status: pipeline.RunFailed, AbortReason: "cfg fatal"})
	cfgAfter := eng.GetConfig(ws.ID)
	if cfgAfter.Enabled || cfgAfter.LastError != "cfg fatal" || !strings.Contains(cfgAfter.LastAction, "Pause Cfg Task") {
		t.Fatalf("expected workspace autopilot paused on failure, got %+v", cfgAfter)
	}
	if got, _ := ts.Get(ws.ID, tPauseCfg.ID); got.LastError != "cfg fatal" {
		t.Fatalf("expected LastError recorded on standalone exhausted task, got %q", got.LastError)
	}
}
