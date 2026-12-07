package autopilot

import (
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestReconcileOrphanedAndShutdownAbortedTasks(t *testing.T) {
	dir := t.TempDir()
	taskStore, err := tasks.NewStore(dir)
	if err != nil {
		t.Fatalf("tasks.NewStore: %v", err)
	}
	eng, err := NewEngine(dir, nil, taskStore, nil, nil)
	if err != nil {
		t.Fatalf("autopilot.NewEngine: %v", err)
	}

	wsID := "ws-heal"

	// 1. Orphaned task (in_progress, empty pipelineRunId, old UpdatedAt)
	orphan, err := taskStore.Create(wsID, tasks.Task{
		Title:  "Orphaned frontend task",
		Status: tasks.StatusInProgress,
	})
	if err != nil {
		t.Fatalf("create orphan: %v", err)
	}

	// 2. Shutdown-aborted task (in_progress, linked to RunAborted with server-shutdown reason)
	shutdownTask, err := taskStore.Create(wsID, tasks.Task{
		Title:         "Shutdown aborted task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-shutdown-1",
	})
	if err != nil {
		t.Fatalf("create shutdownTask: %v", err)
	}

	// 3. Manually aborted task (must STAY in_progress and NOT be auto-requeued!)
	manualTask, err := taskStore.Create(wsID, tasks.Task{
		Title:         "Manually aborted task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-manual-1",
	})
	if err != nil {
		t.Fatalf("create manualTask: %v", err)
	}

	// 4. Missed RunDone task (should heal to StatusDone when AutoMergeToDevelop=true)
	doneTask, err := taskStore.Create(wsID, tasks.Task{
		Title:         "Missed done task",
		Status:        tasks.StatusInProgress,
		PipelineRunID: "pipe-done-1",
	})
	if err != nil {
		t.Fatalf("create doneTask: %v", err)
	}

	runsByID := map[string]*pipeline.PipelineRun{
		"pipe-shutdown-1": {
			ID:          "pipe-shutdown-1",
			Status:      pipeline.RunAborted,
			AbortReason: "Pipeline durch Server-Shutdown abgebrochen",
		},
		"pipe-manual-1": {
			ID:          "pipe-manual-1",
			Status:      pipeline.RunAborted,
			AbortReason: "Benutzer hat abgebrochen",
		},
		"pipe-done-1": {
			ID:                 "pipe-done-1",
			Status:             pipeline.RunDone,
			AutoMergeToDevelop: true,
		},
	}

	// Simulate 5 minutes passing so orphan grace period (2m) has elapsed.
	futureNow := time.Now().UTC().Add(5 * time.Minute)
	healed := eng.reconcileOrphanedInProgressTasks(wsID, taskStore.List(wsID), runsByID, map[string]Goal{}, futureNow)
	if healed != 3 {
		t.Fatalf("expected 3 healed tasks (orphan, shutdown, done), got %d", healed)
	}

	gotOrphan, _ := taskStore.Get(wsID, orphan.ID)
	if gotOrphan.Status != tasks.StatusBacklog {
		t.Fatalf("expected orphan healed to backlog, got %s", gotOrphan.Status)
	}

	gotShutdown, _ := taskStore.Get(wsID, shutdownTask.ID)
	if gotShutdown.Status != tasks.StatusBacklog || gotShutdown.PipelineRunID != "" {
		t.Fatalf("expected shutdownTask healed to backlog with empty runId, got status=%s runId=%q", gotShutdown.Status, gotShutdown.PipelineRunID)
	}

	gotManual, _ := taskStore.Get(wsID, manualTask.ID)
	if gotManual.Status != tasks.StatusInProgress {
		t.Fatalf("expected manually aborted task to remain in_progress, got %s", gotManual.Status)
	}

	gotDone, _ := taskStore.Get(wsID, doneTask.ID)
	if gotDone.Status != tasks.StatusDone {
		t.Fatalf("expected doneTask healed to done, got %s", gotDone.Status)
	}
}
