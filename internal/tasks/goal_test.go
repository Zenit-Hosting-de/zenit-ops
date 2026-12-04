package tasks

import (
	"testing"
	"time"
)

func TestGoalFieldsPatchAndHelpers(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	wsID := "ws-goal-1"
	t1, err := store.Create(wsID, Task{
		Title:       "UI-Lib Foundation",
		Priority:    PriorityHigh,
		GoalID:      "goal-1",
		ReleaseTag:  "v2.0.0",
		TargetLayer: "ui-lib",
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	t2, err := store.Create(wsID, Task{
		Title:       "Backend API",
		Priority:    PriorityCritical,
		GoalID:      "goal-1",
		DependsOn:   []string{t1.ID},
		TargetLayer: "backend",
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	t3, err := store.Create(wsID, Task{
		Title:    "Standalone Critical Task",
		Priority: PriorityCritical,
	})
	if err != nil {
		t.Fatalf("create t3: %v", err)
	}

	// ListByGoal returns only goal-1 tasks.
	goalTasks := store.ListByGoal(wsID, "goal-1")
	if len(goalTasks) != 2 {
		t.Fatalf("expected 2 tasks for goal-1, got %d", len(goalTasks))
	}

	// FindNextReady for goal-1: t2 is critical but depends on t1 (backlog), so t1 must be picked.
	next, ok := store.FindNextReady(wsID, "goal-1")
	if !ok || next.ID != t1.ID {
		t.Fatalf("expected t1 (%s) as next ready for goal-1, got ok=%v id=%s", t1.ID, ok, next.ID)
	}

	// FindNextReady without goal filter: t3 (critical, no deps) beats t1 (high).
	nextAny, ok := store.FindNextReady(wsID, "")
	if !ok || nextAny.ID != t3.ID {
		t.Fatalf("expected t3 (%s) as next ready overall, got ok=%v id=%s", t3.ID, ok, nextAny.ID)
	}

	// Update t1 with retry/error/release patch fields and move to review -> t2 becomes ready.
	retryCnt := 2
	lastErr := "hook failed"
	rev := StatusReview
	newTag := "v2.0.1"
	updated, err := store.Update(wsID, t1.ID, TaskPatch{
		Status:         &rev,
		AutoRetryCount: &retryCnt,
		LastError:      &lastErr,
		ReleaseTag:     &newTag,
	})
	if err != nil {
		t.Fatalf("update t1: %v", err)
	}
	if updated.AutoRetryCount != 2 || updated.LastError != "hook failed" || updated.ReleaseTag != "v2.0.1" {
		t.Fatalf("unexpected updated fields: %+v", updated)
	}

	next2, ok := store.FindNextReady(wsID, "goal-1")
	if !ok || next2.ID != t2.ID {
		t.Fatalf("expected t2 (%s) after t1 moved to review, got ok=%v id=%s", t2.ID, ok, next2.ID)
	}

	// Missing/deleted dependency is treated as satisfied.
	t4, err := store.Create(wsID, Task{
		Title:     "Ghost Dep Task",
		Priority:  PriorityLow,
		GoalID:    "goal-2",
		DependsOn: []string{"task-nonexistent"},
	})
	if err != nil {
		t.Fatalf("create t4: %v", err)
	}
	nextGhost, ok := store.FindNextReady(wsID, "goal-2")
	if !ok || nextGhost.ID != t4.ID {
		t.Fatalf("expected ghost-dep task %s to be ready, got ok=%v id=%s", t4.ID, ok, nextGhost.ID)
	}

	// DeleteByGoal removes only goal-1 tasks.
	deleted, err := store.DeleteByGoal(wsID, "goal-1")
	if err != nil {
		t.Fatalf("DeleteByGoal: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 deleted tasks, got %d", deleted)
	}
	if rem := store.ListByGoal(wsID, "goal-1"); len(rem) != 0 {
		t.Fatalf("expected 0 remaining tasks for goal-1, got %d", len(rem))
	}
	if _, exists := store.Get(wsID, t3.ID); !exists {
		t.Fatalf("expected standalone task t3 to remain")
	}
}
