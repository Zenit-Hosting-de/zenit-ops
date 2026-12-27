package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func boolPtr(v bool) *bool { return &v }

func timePtr(v time.Time) *time.Time { return &v }

func TestStoreNewStoreValidationAndDirectoryFiltering(t *testing.T) {
	if _, err := NewStore(""); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty dataDir, got %v", err)
	}
	if _, err := NewStore("   \t  "); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for whitespace dataDir, got %v", err)
	}

	// Regular file as dataDir causes MkdirAll to fail.
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocking file: %v", err)
	}
	if _, err := NewStore(blockingFile); err == nil {
		t.Fatal("expected error when dataDir is a regular file")
	}

	// Ignore subdirectories, non-.json files, and ".json" with empty workspace ID.
	dataDir := t.TempDir()
	tasksDir := filepath.Join(dataDir, "tasks")
	if err := os.MkdirAll(filepath.Join(tasksDir, "subdir.json"), 0o700); err != nil {
		t.Fatalf("mkdir subdir.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tasksDir, "notes.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatalf("write notes.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tasksDir, ".json"), []byte("{bad"), 0o600); err != nil {
		t.Fatalf("write .json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tasksDir, "ws-empty.json"), []byte("   \n\t "), 0o600); err != nil {
		t.Fatalf("write ws-empty.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tasksDir, "ws-null.json"), []byte("null"), 0o600); err != nil {
		t.Fatalf("write ws-null.json: %v", err)
	}
	legacyDefaults := `[{"id":"task-def1","workspaceId":"wrong-ws","title":"Needs defaults"}]`
	if err := os.WriteFile(filepath.Join(tasksDir, "ws-defaults.json"), []byte(legacyDefaults), 0o600); err != nil {
		t.Fatalf("write ws-defaults.json: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if got := store.List("ws-empty"); len(got) != 0 {
		t.Fatalf("expected empty list for whitespace JSON, got %+v", got)
	}
	if got := store.List("ws-null"); len(got) != 0 {
		t.Fatalf("expected empty list for null JSON, got %+v", got)
	}
	gotDef, ok := store.Get("ws-defaults", "task-def1")
	if !ok {
		t.Fatal("expected normalized legacy task")
	}
	if gotDef.WorkspaceID != "ws-defaults" || gotDef.Status != StatusBacklog || gotDef.Priority != PriorityMedium || gotDef.Category != CategoryTask || gotDef.Tags == nil || len(gotDef.Tags) != 0 {
		t.Fatalf("unexpected normalized defaults: %+v", gotDef)
	}
}

func TestStoreMalformedJSONAndExternalDeleteRecovery(t *testing.T) {
	// 1. NewStore fails cleanly on malformed JSON on disk.
	badDir := t.TempDir()
	badTasksDir := filepath.Join(badDir, "tasks")
	if err := os.MkdirAll(badTasksDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badTasksDir, "ws-corrupt.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := NewStore(badDir); err == nil || !strings.Contains(err.Error(), "parse task file") {
		t.Fatalf("expected parse task file error, got %v", err)
	}

	// 2. Runtime corruption preserves in-memory cache on reads and blocks destructive writes.
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	created, err := store.Create("ws-rec", Task{Title: "Stable task", Priority: PriorityHigh})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	wsFile := filepath.Join(dataDir, "tasks", "ws-rec.json")
	corruptPayload := []byte("[{\"id\":\"broken\"")
	if err := os.WriteFile(wsFile, corruptPayload, 0o600); err != nil {
		t.Fatalf("corrupt file: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(wsFile, future, future); err != nil {
		t.Fatalf("chtimes corrupt file: %v", err)
	}

	// Reads keep serving the last valid snapshot instead of panicking or wiping state.
	cached, ok := store.Get("ws-rec", created.ID)
	if !ok || cached.Title != "Stable task" {
		t.Fatalf("expected cached task to survive corrupt refresh, got ok=%v task=%+v", ok, cached)
	}
	if list := store.List("ws-rec"); len(list) != 1 {
		t.Fatalf("expected 1 cached task during corrupt file state, got %d", len(list))
	}

	// Write methods refuse to overwrite malformed JSON.
	if _, err := store.Create("ws-rec", Task{Title: "Blocked"}); err == nil {
		t.Fatal("expected Create to fail on malformed JSON")
	}
	if _, err := store.Update("ws-rec", created.ID, TaskPatch{Title: strPtr("Blocked")}); err == nil {
		t.Fatal("expected Update to fail on malformed JSON")
	}
	if err := store.Delete("ws-rec", created.ID); err == nil {
		t.Fatal("expected Delete to fail on malformed JSON")
	}
	if _, err := store.UpdateByPipelineRun("ws-rec", "pipe-1", string(StatusDone), nil); err == nil {
		t.Fatal("expected UpdateByPipelineRun to fail on malformed JSON")
	}
	if _, err := store.UpdateByJobID("ws-rec", "job-1", string(StatusDone)); err == nil {
		t.Fatal("expected UpdateByJobID to fail on malformed JSON")
	}
	if _, err := store.DeleteByGoal("ws-rec", "goal-1"); err == nil {
		t.Fatal("expected DeleteByGoal to fail on malformed JSON")
	}

	// Recovery: valid JSON restored on disk is picked up on next read and write.
	recoveredRaw, err := json.Marshal([]Task{
		{ID: "task-rec2", Title: "Recovered task", Status: StatusReview, Priority: PriorityCritical},
	})
	if err != nil {
		t.Fatalf("marshal recovered: %v", err)
	}
	if err := os.WriteFile(wsFile, recoveredRaw, 0o600); err != nil {
		t.Fatalf("write recovered file: %v", err)
	}
	later := future.Add(2 * time.Second)
	if err := os.Chtimes(wsFile, later, later); err != nil {
		t.Fatalf("chtimes recovered file: %v", err)
	}
	rec, ok := store.Get("ws-rec", "task-rec2")
	if !ok || rec.Title != "Recovered task" || rec.Category != CategoryTask {
		t.Fatalf("expected recovered task after valid JSON rewrite, got ok=%v task=%+v", ok, rec)
	}

	// External file removal resets the workspace cache to empty.
	if err := os.Remove(wsFile); err != nil {
		t.Fatalf("remove ws file: %v", err)
	}
	if list := store.List("ws-rec"); len(list) != 0 {
		t.Fatalf("expected empty list after external file removal, got %+v", list)
	}
	// Repeating List hits the !exists == !exists stamp fast path.
	if list := store.List("ws-rec"); len(list) != 0 {
		t.Fatalf("expected empty list on repeat call, got %+v", list)
	}
}

func TestStoreStateTransitionsAndFullPatchValidation(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Create validation edge cases.
	if _, err := store.Create("ws-val", Task{Title: "Neg retry", AutoRetryCount: -1}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for negative autoRetryCount, got %v", err)
	}
	for _, badWS := range []string{"", "   ", ".", "..", "a/b", `a\b`} {
		if _, err := store.Create(badWS, Task{Title: "Bad WS"}); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask for workspace %q, got %v", badWS, err)
		}
		if _, err := store.Update(badWS, "task-1", TaskPatch{}); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask on Update for workspace %q, got %v", badWS, err)
		}
		if err := store.Delete(badWS, "task-1"); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask on Delete for workspace %q, got %v", badWS, err)
		}
		if _, err := store.UpdateByPipelineRun(badWS, "pipe-1", "", nil); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask on UpdateByPipelineRun for workspace %q, got %v", badWS, err)
		}
		if _, err := store.UpdateByJobID(badWS, "job-1", ""); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask on UpdateByJobID for workspace %q, got %v", badWS, err)
		}
		if _, err := store.DeleteByGoal(badWS, "goal-1"); !errors.Is(err, ErrInvalidTask) {
			t.Fatalf("expected ErrInvalidTask on DeleteByGoal for workspace %q, got %v", badWS, err)
		}
	}
	// Refresh with invalid workspace ID is a safe no-op.
	if got := store.List("../escape"); len(got) != 0 {
		t.Fatalf("expected empty list for invalid workspace ID, got %+v", got)
	}
	if _, ok := store.Get("../escape", "task-1"); ok {
		t.Fatal("expected not found for invalid workspace ID")
	}

	// Create with mixed-case status/priority/triageStatus, whitespace slices, and non-UTC timestamp.
	cet := time.FixedZone("CET", 3600)
	triageTS := time.Date(2026, 12, 27, 13, 0, 0, 0, cet)
	created, err := store.Create("ws-val", Task{
		Title:               "  Lifecycle task  ",
		Status:              Status("  IN_PROGRESS "),
		Priority:            Priority("  HIGH "),
		TriageStatus:        "  PENDING ",
		TriageUpdatedAt:     &triageTS,
		Tags:                []string{"  ", ""},
		PRURLs:              []string{" ", "https://github.com/org/repo/pull/1"},
		DependsOn:           []string{"", "  "},
		TriageAffectedFiles: []string{"  "},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.Status != StatusInProgress || created.Priority != PriorityHigh || created.TriageStatus != TriageStatusPending {
		t.Fatalf("expected normalized enums, got %+v", created)
	}
	if created.TriageUpdatedAt == nil || created.TriageUpdatedAt.Location() != time.UTC || !created.TriageUpdatedAt.Equal(triageTS) {
		t.Fatalf("expected UTC triageUpdatedAt, got %v", created.TriageUpdatedAt)
	}
	if created.Tags == nil || len(created.Tags) != 0 {
		t.Fatalf("expected non-nil empty Tags, got %#v", created.Tags)
	}
	if raw, err := json.Marshal(created); err != nil || !strings.Contains(string(raw), `"tags":[]`) {
		t.Fatalf("expected Tags to serialize as [], got err=%v json=%s", err, raw)
	}
	if created.DependsOn != nil || created.TriageAffectedFiles != nil {
		t.Fatalf("expected nil for whitespace-only optional slices, got deps=%#v files=%#v", created.DependsOn, created.TriageAffectedFiles)
	}

	// Deep-copy protection on PRURLs and DependsOn.
	created.PRURLs[0] = "https://mutated.example/pr/999"
	fetched, ok := store.Get("ws-val", created.ID)
	if !ok || fetched.PRURLs[0] != "https://github.com/org/repo/pull/1" {
		t.Fatalf("expected deep copy protection for PRURLs, got %#v", fetched.PRURLs)
	}

	// Full status transitions including reopen and direct jump.
	for _, nextStatus := range []Status{StatusReview, StatusDone, StatusBacklog, StatusDone, StatusInProgress} {
		upd, err := store.Update("ws-val", created.ID, TaskPatch{Status: statusPtr(nextStatus)})
		if err != nil {
			t.Fatalf("transition to %s failed: %v", nextStatus, err)
		}
		if upd.Status != nextStatus {
			t.Fatalf("expected status %s, got %s", nextStatus, upd.Status)
		}
	}

	// Update validation errors.
	if _, err := store.Update("ws-val", "   ", TaskPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for blank taskID, got %v", err)
	}
	if err := store.Delete("ws-val", "   "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting blank taskID, got %v", err)
	}
	if _, err := store.Update("ws-val", created.ID, TaskPatch{Priority: prioPtr("urgent")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid priority patch, got %v", err)
	}
	if _, err := store.Update("ws-val", created.ID, TaskPatch{TriageStatus: strPtr("bogus")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid triageStatus patch, got %v", err)
	}
	if _, err := store.Update("ws-val", created.ID, TaskPatch{GitHubIssue: intPtr(-1)}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for negative githubIssue patch, got %v", err)
	}
	if _, err := store.Update("ws-val", created.ID, TaskPatch{AutoRetryCount: intPtr(-2)}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for negative autoRetryCount patch, got %v", err)
	}

	// Patch all remaining optional fields, then clear TriageUpdatedAt with zero time.
	patched, err := store.Update("ws-val", created.ID, TaskPatch{
		Category:      strPtr("Security Fix"),
		Source:        strPtr("  Webhook "),
		AutoTriage:    boolPtr(true),
		TriageError:   strPtr("  transient timeout "),
		TargetLayer:   strPtr("  api "),
		Tags:          slicePtr([]string{" alpha ", "alpha", "beta"}),
		JobID:         strPtr(" job-42 "),
		SubagentRunID: strPtr(" sub-7 "),
		Branch:        strPtr(" fix/lifecycle "),
		WorktreePath:  strPtr(" /tmp/wt "),
		ForgeIssueURL: strPtr(" https://forge.example/issues/7 "),
		ForgeProvider: strPtr(" gitlab "),
		GoalID:        strPtr(" goal-x "),
		DependsOn:     slicePtr([]string{" task-dep1 ", "task-dep1", ""}),
	})
	if err != nil {
		t.Fatalf("full patch failed: %v", err)
	}
	if patched.Category != "security-fix" || patched.Source != "webhook" || !patched.AutoTriage ||
		patched.TriageError != "transient timeout" || patched.TargetLayer != "api" ||
		len(patched.Tags) != 2 || patched.JobID != "job-42" || patched.SubagentRunID != "sub-7" ||
		patched.Branch != "fix/lifecycle" || patched.WorktreePath != "/tmp/wt" ||
		patched.ForgeIssueURL != "https://forge.example/issues/7" || patched.ForgeProvider != "gitlab" ||
		patched.GoalID != "goal-x" || len(patched.DependsOn) != 1 || patched.DependsOn[0] != "task-dep1" {
		t.Fatalf("unexpected patched task: %+v", patched)
	}

	cleared, err := store.Update("ws-val", created.ID, TaskPatch{TriageUpdatedAt: timePtr(time.Time{})})
	if err != nil {
		t.Fatalf("clear TriageUpdatedAt failed: %v", err)
	}
	if cleared.TriageUpdatedAt != nil {
		t.Fatalf("expected TriageUpdatedAt to be cleared to nil, got %v", cleared.TriageUpdatedAt)
	}

	// Verify deep copy on DependsOn.
	cleared.DependsOn[0] = "mutated-dep"
	again, _ := store.Get("ws-val", created.ID)
	if again.DependsOn[0] != "task-dep1" {
		t.Fatalf("expected deep copy protection for DependsOn, got %#v", again.DependsOn)
	}
}

func TestStoreFilteringTieBreaksAndWorkspaceIsolation(t *testing.T) {
	dataDir := t.TempDir()
	tasksDir := filepath.Join(dataDir, "tasks")
	if err := os.MkdirAll(tasksDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	sameTime := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	wsATasks := []Task{
		{ID: "task-b", Title: "B", Status: StatusBacklog, Priority: PriorityHigh, GoalID: "g1", PipelineRunID: "p1", JobID: "j1", CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "task-a", Title: "A", Status: StatusBacklog, Priority: PriorityHigh, GoalID: "g1", PipelineRunID: "p1", JobID: "j1", CreatedAt: sameTime, UpdatedAt: sameTime, DependsOn: []string{"task-a", "  ", "task-done"}},
		{ID: "task-done", Title: "Done dep", Status: StatusDone, Priority: PriorityLow, GoalID: "g1", CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "task-blocked", Title: "Blocked", Status: StatusBacklog, Priority: PriorityCritical, GoalID: "g1", DependsOn: []string{"task-done", "task-inprog"}, CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "task-inprog", Title: "In prog", Status: StatusInProgress, Priority: PriorityCritical, GoalID: "g2", CreatedAt: sameTime, UpdatedAt: sameTime},
		{ID: "task-unknown-prio", Title: "Unknown prio", Status: StatusBacklog, Priority: Priority("custom"), CreatedAt: sameTime, UpdatedAt: sameTime},
	}
	rawA, _ := json.Marshal(wsATasks)
	if err := os.WriteFile(filepath.Join(tasksDir, "ws-a.json"), rawA, 0o600); err != nil {
		t.Fatalf("write ws-a: %v", err)
	}

	wsBTasks := []Task{
		{ID: "task-inprog", Title: "WS-B task", Status: StatusBacklog, Priority: PriorityMedium, GoalID: "g1", PipelineRunID: "p1", JobID: "j1", CreatedAt: sameTime, UpdatedAt: sameTime},
	}
	rawB, _ := json.Marshal(wsBTasks)
	if err := os.WriteFile(filepath.Join(tasksDir, "ws-b.json"), rawB, 0o600); err != nil {
		t.Fatalf("write ws-b: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// List tie-break by ID ascending and unknown priority sorted last.
	listA := store.List("ws-a")
	if listA[0].ID != "task-blocked" || listA[1].ID != "task-inprog" || listA[2].ID != "task-a" || listA[3].ID != "task-b" || listA[len(listA)-1].ID != "task-unknown-prio" {
		t.Fatalf("unexpected List ordering: %+v", listA)
	}

	// ListByGoal edge cases + CreatedAt/ID tie-break.
	if got := store.ListByGoal("", "g1"); len(got) != 0 {
		t.Fatalf("expected empty for blank wsID, got %+v", got)
	}
	if got := store.ListByGoal("ws-a", "  "); len(got) != 0 {
		t.Fatalf("expected empty for blank goalID, got %+v", got)
	}
	goalA := store.ListByGoal("ws-a", "g1")
	if len(goalA) != 4 || goalA[0].ID != "task-blocked" || goalA[1].ID != "task-a" || goalA[2].ID != "task-b" || goalA[3].ID != "task-done" {
		t.Fatalf("unexpected ListByGoal ordering: %+v", goalA)
	}

	// FindNextReady edge cases: blank wsID, self/blank/done deps, blocked multi-dep, ID tie-break.
	if _, ok := store.FindNextReady("  ", "g1"); ok {
		t.Fatal("expected false for blank wsID")
	}
	if _, ok := store.FindNextReady("ws-a", "g2"); ok {
		t.Fatal("expected false when only task in goal is in_progress")
	}
	nextA, ok := store.FindNextReady("ws-a", "g1")
	if !ok || nextA.ID != "task-a" {
		t.Fatalf("expected task-a (self/blank/done deps satisfied, beats task-b by ID), got ok=%v id=%s", ok, nextA.ID)
	}

	// Helper no-op cases and workspace isolation.
	if got, err := store.UpdateByPipelineRun("ws-a", "  ", string(StatusDone), nil); err != nil || len(got) != 0 {
		t.Fatalf("expected empty no-op for blank runID, got len=%d err=%v", len(got), err)
	}
	if got, err := store.UpdateByPipelineRun("ws-a", "missing-run", string(StatusDone), nil); err != nil || len(got) != 0 {
		t.Fatalf("expected empty no-op for unmatched runID, got len=%d err=%v", len(got), err)
	}
	// Empty status preserves existing status while still merging PR URLs.
	updPipe, err := store.UpdateByPipelineRun("ws-a", "p1", "", []string{"https://github.com/org/repo/pull/99"})
	if err != nil || len(updPipe) != 2 {
		t.Fatalf("expected 2 updated tasks for p1, got len=%d err=%v", len(updPipe), err)
	}
	for _, item := range updPipe {
		if item.Status != StatusBacklog || len(item.PRURLs) != 1 || item.PRURLs[0] != "https://github.com/org/repo/pull/99" {
			t.Fatalf("unexpected pipeline update result: %+v", item)
		}
	}

	if got, err := store.UpdateByJobID("ws-a", "  ", string(StatusDone)); err != nil || len(got) != 0 {
		t.Fatalf("expected empty no-op for blank jobID, got len=%d err=%v", len(got), err)
	}
	if got, err := store.UpdateByJobID("ws-a", "missing-job", string(StatusDone)); err != nil || len(got) != 0 {
		t.Fatalf("expected empty no-op for unmatched jobID, got len=%d err=%v", len(got), err)
	}
	updJob, err := store.UpdateByJobID("ws-a", "j1", "")
	if err != nil || len(updJob) != 2 {
		t.Fatalf("expected 2 updated tasks for j1 with empty status, got len=%d err=%v", len(updJob), err)
	}

	if del, err := store.DeleteByGoal("ws-a", "  "); err != nil || del != 0 {
		t.Fatalf("expected 0 for blank goalID, got %d err=%v", del, err)
	}
	if del, err := store.DeleteByGoal("ws-a", "nonexistent"); err != nil || del != 0 {
		t.Fatalf("expected 0 for unmatched goalID, got %d err=%v", del, err)
	}

	// Deleting a task ID that only exists in ws-b must fail in ws-a and leave ws-b untouched.
	if err := store.Delete("ws-b", "task-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-workspace delete, got %v", err)
	}
	if del, err := store.DeleteByGoal("ws-a", "g1"); err != nil || del != 4 {
		t.Fatalf("expected 4 deleted in ws-a, got %d err=%v", del, err)
	}
	wsBItem, ok := store.Get("ws-b", "task-inprog")
	if !ok || wsBItem.Status != StatusBacklog || len(wsBItem.PRURLs) != 0 || wsBItem.GoalID != "g1" {
		t.Fatalf("ws-b must remain isolated from ws-a mutations, got ok=%v task=%+v", ok, wsBItem)
	}
}

func TestStoreAcquireFileLockEdgeCases(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "test.lock")

	// Default timeout/staleAfter (<=0) succeeds cleanly.
	unlock, err := acquireFileLock(lockPath, 0, 0)
	if err != nil {
		t.Fatalf("acquireFileLock defaults failed: %v", err)
	}
	unlock()

	// Contention backoff succeeds when lock is released before timeout.
	unlockHeld, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock held failed: %v", err)
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		unlockHeld()
	}()
	unlockAfter, err := acquireFileLock(lockPath, 500*time.Millisecond, time.Minute)
	if err != nil {
		t.Fatalf("expected lock acquisition after release, got %v", err)
	}
	unlockAfter()

	// Timeout when a fresh lock remains held past deadline.
	unlockBlock, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock block failed: %v", err)
	}
	defer unlockBlock()
	if _, err := acquireFileLock(lockPath, 30*time.Millisecond, time.Minute); err == nil || !strings.Contains(err.Error(), "timeout acquiring lock") {
		t.Fatalf("expected lock timeout error, got %v", err)
	}

	// Non-directory parent causes ensure lock dir failure.
	parentFile := filepath.Join(dir, "parent-file")
	if err := os.WriteFile(parentFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	if _, err := acquireFileLock(filepath.Join(parentFile, "child.lock"), 20*time.Millisecond, time.Minute); err == nil {
		t.Fatal("expected error when lock parent is a file")
	}
}

func TestStoreConcurrentMixedCRUDAndHelpers(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	const workers = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*4)

	for i := 0; i < workers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			wsID := "ws-concurrent"
			goalID := fmt.Sprintf("goal-%d", i%2)
			runID := fmt.Sprintf("run-%d", i)
			jobID := fmt.Sprintf("job-%d", i)

			task, err := store.Create(wsID, Task{
				Title:         fmt.Sprintf("Mixed op %d", i),
				Priority:      PriorityMedium,
				GoalID:        goalID,
				PipelineRunID: runID,
				JobID:         jobID,
			})
			if err != nil {
				errCh <- fmt.Errorf("create %d: %w", i, err)
				return
			}
			_, _ = store.Get(wsID, task.ID)
			_ = store.List(wsID)
			_ = store.ListByGoal(wsID, goalID)
			_, _ = store.FindNextReady(wsID, goalID)

			if _, err := store.UpdateByPipelineRun(wsID, runID, string(StatusInProgress), []string{fmt.Sprintf("https://github.com/org/repo/pull/%d", i)}); err != nil {
				errCh <- fmt.Errorf("UpdateByPipelineRun %d: %w", i, err)
				return
			}
			if _, err := store.UpdateByJobID(wsID, jobID, string(StatusReview)); err != nil {
				errCh <- fmt.Errorf("UpdateByJobID %d: %w", i, err)
				return
			}
			if i%2 == 0 {
				if err := store.Delete(wsID, task.ID); err != nil {
					errCh <- fmt.Errorf("delete %d: %w", i, err)
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	remaining := store.List("ws-concurrent")
	if len(remaining) != workers/2 {
		t.Fatalf("expected %d remaining tasks, got %d", workers/2, len(remaining))
	}
	for _, task := range remaining {
		if task.Status != StatusReview || len(task.PRURLs) != 1 {
			t.Fatalf("unexpected final state on task %+v", task)
		}
	}

	// DeleteByGoal removes the remaining odd-worker tasks belonging to goal-1.
	deleted, err := store.DeleteByGoal("ws-concurrent", "goal-1")
	if err != nil {
		t.Fatalf("DeleteByGoal: %v", err)
	}
	if deleted != workers/2 {
		t.Fatalf("expected %d deleted tasks for goal-1, got %d", workers/2, deleted)
	}
	if got := store.List("ws-concurrent"); len(got) != 0 {
		t.Fatalf("expected 0 remaining tasks, got %d", len(got))
	}
}

func TestNormalizeCategoryEdgeCases(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", CategoryTask},
		{"   ", CategoryTask},
		{"!!!---___///", CategoryTask},
		{"API/Backend_Error 500", "api-backend-error-500"},
		{"---Leading_And_Trailing---", "leading-and-trailing"},
		{strings.Repeat("a", 50), strings.Repeat("a", 32)},
		{strings.Repeat("a", 31) + " bbbb", strings.Repeat("a", 31)},
	}
	for _, tc := range cases {
		if got := NormalizeCategory(tc.in); got != tc.want {
			t.Errorf("NormalizeCategory(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTriageAssistEdgeCasesAndGraphFallback(t *testing.T) {
	// Empty workspace layers, whitespace/empty inputs, default titles, and priority heuristics.
	emptyWS := config.Workspace{ID: "ws-empty"}

	cases := []struct {
		name     string
		input    string
		hint     string
		wantCat  string
		wantPrio Priority
		wantTit  string
	}{
		{"empty default task", "   \n  ", "", CategoryTask, PriorityMedium, "Neue Aufgabe"},
		{"empty bug hint", "", "bug", CategoryBug, PriorityHigh, "Neuer Bug-Report"},
		{"empty incident hint", "", "incident", CategoryIncident, PriorityCritical, "Neuer Incident"},
		{"empty feature hint", "", "feature", CategoryFeature, PriorityMedium, "Neues Feature"},
		{"empty chore hint", "", "chore", CategoryChore, PriorityLow, "Neue Wartungsaufgabe"},
		{"support category", "Onboarding Frage für Kunden", "", CategorySupport, PriorityMedium, "Onboarding Frage für Kunden"},
		{"critical keyword on task", "Security vulnerability notice", "", CategoryTask, PriorityCritical, "Security vulnerability notice"},
		{"high keyword on feature", "Urgent feature request", "", CategoryFeature, PriorityHigh, "Urgent feature request"},
		{"low keyword on task", "Minor typo in label", "", CategoryTask, PriorityLow, "Minor typo in label"},
		{"whitespace hint falls back", "Broken login flow", "   ", CategoryBug, PriorityHigh, "Broken login flow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := BuildTaskAssistDraft(emptyWS, tc.input, tc.hint)
			if d.Category != tc.wantCat || d.Priority != tc.wantPrio || d.Title != tc.wantTit {
				t.Fatalf("got cat=%q prio=%q title=%q; want cat=%q prio=%q title=%q",
					d.Category, d.Priority, d.Title, tc.wantCat, tc.wantPrio, tc.wantTit)
			}
			if d.TargetLayer != "" {
				t.Fatalf("expected empty targetLayer without layers, got %q", d.TargetLayer)
			}
		})
	}

	// Title extraction strips markdown prefixes, skips blank lines, and truncates long UTF-8 lines.
	longTitle := "\n  ###  " + strings.Repeat("ä", 120) + "\nsecond line"
	longDraft := BuildTaskAssistDraft(emptyWS, longTitle, "")
	if len([]rune(longDraft.Title)) != 100 || !strings.HasSuffix(longDraft.Title, "...") {
		t.Fatalf("expected 100-rune truncated title ending in ..., got len=%d %q", len([]rune(longDraft.Title)), longDraft.Title)
	}

	// Short bug emits the reproducibility tip hint.
	shortBug := BuildTaskAssistDraft(emptyWS, "Login crash", "")
	foundTip := false
	for _, h := range shortBug.Hints {
		if strings.Contains(h, "Reproduktionsschritte") {
			foundTip = true
		}
	}
	if !foundTip {
		t.Fatalf("expected reproducibility tip hint for short bug, got %#v", shortBug.Hints)
	}

	// Layer matching: infra layer, orchestrator penalty, name match, and root-level CodeGraph fallback.
	repoDir := t.TempDir()
	handlerSrc := "package api\n\nimport \"net/http\"\n\nfunc Register() {\n\thttp.HandleFunc(\"/api/orders\", func(w http.ResponseWriter, r *http.Request) {})\n}\n"
	testSrc := "package api\n\nimport \"testing\"\n\nfunc TestRegister(t *testing.T) { Register() }\n"
	if err := os.WriteFile(filepath.Join(repoDir, "orders.go"), []byte(handlerSrc), 0o644); err != nil {
		t.Fatalf("write orders.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "orders_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatalf("write orders_test.go: %v", err)
	}
	if _, err := codegraph.LoadOrBuild(repoDir); err != nil {
		t.Fatalf("codegraph.LoadOrBuild: %v", err)
	}

	layeredWS := config.Workspace{
		ID:   "ws-layers",
		Path: repoDir,
		Layers: []config.LayerConfig{
			{ID: "steuerer", Name: "Hub", Role: "orchestrator", Path: "."},
			{ID: "infra", Name: "Cluster Ops", Role: "devops", Path: "deploy"},
			{ID: "backend", Name: "Order Service", Role: "backend", Path: "api"},
		},
	}

	infraDraft := BuildTaskAssistDraft(layeredWS, "Kubernetes Helm deployment timeout in Cluster Ops", "")
	if infraDraft.TargetLayer != "infra" {
		t.Fatalf("expected infra targetLayer, got %q", infraDraft.TargetLayer)
	}
	// Exercises domain tag extraction for database, security, performance, auth, api, ui, tests.
	taggedDraft := BuildTaskAssistDraft(layeredWS, "Steuerer backend SQL auth JWT timeout XSS unit test for UI component /api/orders orders.go", "")
	if taggedDraft.TargetLayer != "backend" {
		t.Fatalf("expected backend to beat orchestrator penalty, got %q", taggedDraft.TargetLayer)
	}
	for _, wantTag := range []string{"api", "ui", "auth", "database", "security", "performance", "tests"} {
		found := false
		for _, tag := range taggedDraft.Tags {
			if tag == wantTag {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected tag %q in %#v", wantTag, taggedDraft.Tags)
		}
	}
}

func TestTriagePromptsAndParserEdgeCases(t *testing.T) {
	// Empty input returns zero result.
	if res := ParseTriageOutput("   \n "); res.Summary != "" || res.RootCause != "" || res.FixPlan != "" || len(res.AffectedFiles) != 0 {
		t.Fatalf("expected empty TriageResult, got %+v", res)
	}

	// Multiple fenced blocks: invalid/empty last block skipped, valid earlier block returned.
	multiFenced := "```json\n{\"summary\":\"Valid summary\",\"rootCause\":\"Nil map\",\"fixPlan\":\"Init map\",\"affectedFiles\":[\"a/b.go\"]}\n```\n```JSON\n{}\n```\n```\nnot json\n```"
	resMulti := ParseTriageOutput(multiFenced)
	if resMulti.Summary != "Valid summary" || resMulti.RootCause != "Nil map" {
		t.Fatalf("expected valid earlier fenced block, got %+v", resMulti)
	}

	// Embedded JSON with escaped quotes, nested braces inside strings, stray braces, and last valid object winning.
	embedded := `stray "quote" } {"summary":"first"} ignored {bad} {"summary":"final \"quoted\" {brace}","rootCause":"rc","fixPlan":"fp","affectedFiles":["internal/tasks/store.go"]}`
	resEmb := ParseTriageOutput(embedded)
	if resEmb.Summary != `final "quoted" {brace}` || len(resEmb.AffectedFiles) != 1 || resEmb.AffectedFiles[0] != "internal/tasks/store.go" {
		t.Fatalf("unexpected embedded JSON parse result: %+v", resEmb)
	}

	// Plain-text fallback truncates beyond 1800 runes without breaking UTF-8.
	longPlain := strings.Repeat("ü", 1900)
	resLong := ParseTriageOutput(longPlain)
	if len([]rune(resLong.Summary)) != 1803 || !strings.HasSuffix(resLong.Summary, "...") {
		t.Fatalf("expected 1800-rune summary + ..., got len=%d", len([]rune(resLong.Summary)))
	}

	// BuildTriagePrompt with minimal workspace and full task tags/no role.
	triagePrompt := BuildTriagePrompt(config.Workspace{
		Layers: []config.LayerConfig{{ID: "core"}},
	}, Task{
		Title: "Minimal task",
		Tags:  []string{"ops", "triage"},
	}, nil)
	if !strings.Contains(triagePrompt, "Layer: core\n") || !strings.Contains(triagePrompt, "Tags: ops, triage\n") {
		t.Fatalf("unexpected minimal triage prompt:\n%s", triagePrompt)
	}

	// BuildFixTicketPrompt edge cases: GitHubIssue, Branch, ForgeIssueURL with/without provider, Tags, affectedFiles-only triage.
	fixFull := BuildFixTicketPrompt(Task{
		Title:               "Fix sync",
		Category:            CategoryBug,
		Priority:            PriorityHigh,
		GitHubIssue:         42,
		TargetLayer:         "backend",
		Branch:              "fix/sync",
		ForgeIssueURL:       "https://github.com/org/repo/issues/42",
		ForgeProvider:       "github",
		Tags:                []string{"sync"},
		TriageAffectedFiles: []string{"internal/tasks/store.go"},
	})
	for _, want := range []string{"[BUG] #42: Fix sync", "Branch: fix/sync", "Forge-Issue (github): https://github.com/org/repo/issues/42", "Tags: sync", "## KI-Triage-Befund", "### Betroffene Dateien"} {
		if !strings.Contains(fixFull, want) {
			t.Fatalf("expected fix prompt to contain %q, got:\n%s", want, fixFull)
		}
	}

	fixNoProvider := BuildFixTicketPrompt(Task{
		Title:         "No provider",
		ForgeIssueURL: "https://forge.example/issues/9",
		TriageSummary: "   ",
	})
	if !strings.Contains(fixNoProvider, "Forge-Issue: https://forge.example/issues/9") {
		t.Fatalf("expected forge URL without provider, got:\n%s", fixNoProvider)
	}
	if strings.Contains(fixNoProvider, "KI-Triage-Befund") {
		t.Fatalf("whitespace-only triage should not emit triage section:\n%s", fixNoProvider)
	}
}
