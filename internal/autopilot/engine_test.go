package autopilot

import (
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestOnPipelineUpdate_DoneOnlyAfterAutoMergeMerged(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	newTask := func(runID string) tasks.Task {
		t.Helper()
		task, err := taskStore.Create(ws.ID, tasks.Task{Title: runID, Status: tasks.StatusInProgress, PipelineRunID: runID})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		return task
	}
	update := func(runID, status, errMsg string) {
		eng.OnPipelineUpdate(&pipeline.PipelineRun{
			ID: runID, WorkspaceID: ws.ID, Status: pipeline.RunDone, AutoMergeToDevelop: true,
			Synthesis:       &pipeline.SynthesisReport{Verdict: "PASS"},
			AutoMergeStatus: status, AutoMergeError: errMsg,
		})
	}

	pending := newTask("pipe-am-pending")
	update("pipe-am-pending", "pending", "")
	if got, _ := taskStore.Get(ws.ID, pending.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("pending auto-merge must leave task unchanged, got %s", got.Status)
	}
	update("pipe-am-pending", "failed", "merge conflict in main.go")
	if got, _ := taskStore.Get(ws.ID, pending.ID); got.Status != tasks.StatusReview || got.LastError != "merge conflict in main.go" {
		t.Fatalf("failed auto-merge must move task to review with error, got %s / %q", got.Status, got.LastError)
	}

	for _, status := range []string{"merged", ""} {
		task := newTask("pipe-am-" + status + "x")
		update("pipe-am-"+status+"x", status, "")
		if got, _ := taskStore.Get(ws.ID, task.ID); got.Status != tasks.StatusDone {
			t.Fatalf("autoMergeStatus %q must mark task done, got %s", status, got.Status)
		}
	}
}

func TestReconcile_StalePendingAutoMergeMovesToReview(t *testing.T) {
	eng, ws, taskStore, _, _ := setupTestEnv(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend"},
	}, nil)
	task, err := taskStore.Create(ws.ID, tasks.Task{Title: "stale", Status: tasks.StatusInProgress, PipelineRunID: "pipe-stale"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	finished := time.Now().UTC()
	run := &pipeline.PipelineRun{
		ID: "pipe-stale", WorkspaceID: ws.ID, Status: pipeline.RunDone, AutoMergeToDevelop: true,
		Synthesis: &pipeline.SynthesisReport{Verdict: "PASS"}, AutoMergeStatus: "pending", FinishedAt: finished,
	}
	runs := map[string]*pipeline.PipelineRun{run.ID: run}

	eng.reconcileOrphanedInProgressTasks(ws.ID, taskStore.List(ws.ID), runs, map[string]Goal{}, finished.Add(time.Minute))
	if got, _ := taskStore.Get(ws.ID, task.ID); got.Status != tasks.StatusInProgress {
		t.Fatalf("fresh pending auto-merge must wait, got %s", got.Status)
	}
	eng.reconcileOrphanedInProgressTasks(ws.ID, taskStore.List(ws.ID), runs, map[string]Goal{}, finished.Add(staleAutoMergeAfter+time.Minute))
	if got, _ := taskStore.Get(ws.ID, task.ID); got.Status != tasks.StatusReview || got.LastError == "" {
		t.Fatalf("stale pending auto-merge must move to review with error, got %s / %q", got.Status, got.LastError)
	}
}
