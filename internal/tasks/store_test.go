package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func strPtr(v string) *string       { return &v }
func statusPtr(v Status) *Status    { return &v }
func prioPtr(v Priority) *Priority  { return &v }
func intPtr(v int) *int             { return &v }
func slicePtr(v []string) *[]string { return &v }

func TestStoreCRUDAndDefaults(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	// Empty list should be non-nil empty slice
	initial := store.List("ws-1")
	if initial == nil || len(initial) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", initial)
	}

	// Reject empty title
	if _, err := store.Create("ws-1", Task{Title: "   "}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty title, got %v", err)
	}
	// Reject invalid status / priority / workspace ID
	if _, err := store.Create("ws-1", Task{Title: "Valid", Status: Status("unknown")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid status, got %v", err)
	}
	if _, err := store.Create("ws-1", Task{Title: "Valid", Priority: Priority("urgent")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid priority, got %v", err)
	}
	if _, err := store.Create("../escape", Task{Title: "Valid"}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for traversal workspace id, got %v", err)
	}
	if _, err := store.Create("ws-1", Task{Title: "Valid", GitHubIssue: -5}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for negative githubIssue, got %v", err)
	}

	// Create with defaults
	created, err := store.Create("ws-1", Task{
		Title:       "  Add JWT refresh rotation  ",
		Description: "  Rotate refresh tokens on every use.  ",
		TargetLayer: "backend",
		Tags:        []string{"auth", " security ", "auth", ""},
		GitHubIssue: 42,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected generated task ID")
	}
	if created.WorkspaceID != "ws-1" {
		t.Fatalf("expected workspaceId ws-1, got %q", created.WorkspaceID)
	}
	if created.Title != "Add JWT refresh rotation" {
		t.Fatalf("unexpected title: %q", created.Title)
	}
	if created.Status != StatusBacklog {
		t.Fatalf("expected default status backlog, got %q", created.Status)
	}
	if created.Priority != PriorityMedium {
		t.Fatalf("expected default priority medium, got %q", created.Priority)
	}
	if len(created.Tags) != 2 || created.Tags[0] != "auth" || created.Tags[1] != "security" {
		t.Fatalf("unexpected cleaned tags: %#v", created.Tags)
	}
	if created.GitHubIssue != 42 {
		t.Fatalf("expected githubIssue 42, got %d", created.GitHubIssue)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatal("expected CreatedAt and UpdatedAt to be populated")
	}

	// Verify exact JSON schema keys matching frontend ProjectTask
	rawJSON, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(rawJSON, &obj); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, key := range []string{"id", "workspaceId", "title", "description", "status", "priority", "targetLayer", "tags", "githubIssue", "createdAt", "updatedAt"} {
		if _, ok := obj[key]; !ok {
			t.Fatalf("expected JSON key %q in %s", key, string(rawJSON))
		}
	}

	// Get and verify deep copy protection
	got, ok := store.Get("ws-1", created.ID)
	if !ok {
		t.Fatalf("expected to find task %s", created.ID)
	}
	got.Tags[0] = "mutated"
	gotAgain, _ := store.Get("ws-1", created.ID)
	if gotAgain.Tags[0] != "auth" {
		t.Fatalf("expected deep copy protection, store was mutated: %#v", gotAgain.Tags)
	}

	// Delete
	if err := store.Delete("ws-1", "non-existent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting missing task, got %v", err)
	}
	if err := store.Delete("ws-1", created.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, ok := store.Get("ws-1", created.ID); ok {
		t.Fatal("expected deleted task to no longer exist")
	}
	if len(store.List("ws-1")) != 0 {
		t.Fatalf("expected 0 tasks after delete, got %d", len(store.List("ws-1")))
	}
}

func TestStorePersistenceAcrossReloadAndPermissions(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	t1, err := store.Create("ws-alpha", Task{
		Title:       "Migrate DB schema",
		Description: "Add composite index on sessions",
		Priority:    PriorityHigh,
		TargetLayer: "backend",
		Tags:        []string{"db"},
		GitHubIssue: 101,
	})
	if err != nil {
		t.Fatalf("Create ws-alpha failed: %v", err)
	}
	t2, err := store.Create("ws-beta", Task{
		Title:    "Polish dashboard charts",
		Priority: PriorityLow,
	})
	if err != nil {
		t.Fatalf("Create ws-beta failed: %v", err)
	}

	// Verify file path & 0600 permissions
	alphaFile := filepath.Join(dataDir, "tasks", "ws-alpha.json")
	info, err := os.Stat(alphaFile)
	if err != nil {
		t.Fatalf("expected task file %s to exist: %v", alphaFile, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file mode 0600, got %#o", perm)
	}

	// Reload from disk in a brand-new Store instance
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore failed: %v", err)
	}

	gotAlpha, ok := reloaded.Get("ws-alpha", t1.ID)
	if !ok {
		t.Fatalf("expected ws-alpha task %s after reload", t1.ID)
	}
	if gotAlpha.Title != "Migrate DB schema" || gotAlpha.GitHubIssue != 101 || gotAlpha.TargetLayer != "backend" {
		t.Fatalf("unexpected reloaded task: %+v", gotAlpha)
	}
	if _, ok := reloaded.Get("ws-alpha", t2.ID); ok {
		t.Fatal("ws-beta task should not appear in ws-alpha")
	}
	if _, ok := reloaded.Get("ws-beta", t2.ID); !ok {
		t.Fatalf("expected ws-beta task %s after reload", t2.ID)
	}
}

func TestStorePriorityAndUpdatedAtSorting(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	tLow, err := store.Create("ws-sort", Task{Title: "Low task", Priority: PriorityLow})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	tHighOlder, err := store.Create("ws-sort", Task{Title: "High older", Priority: PriorityHigh})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	tMed, err := store.Create("ws-sort", Task{Title: "Medium task", Priority: PriorityMedium})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	tCrit, err := store.Create("ws-sort", Task{Title: "Critical task", Priority: PriorityCritical})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	tHighNewer, err := store.Create("ws-sort", Task{Title: "High newer", Priority: PriorityHigh})
	if err != nil {
		t.Fatal(err)
	}

	list := store.List("ws-sort")
	wantOrder := []string{tCrit.ID, tHighNewer.ID, tHighOlder.ID, tMed.ID, tLow.ID}
	if len(list) != len(wantOrder) {
		t.Fatalf("expected %d tasks, got %d", len(wantOrder), len(list))
	}
	for i, wantID := range wantOrder {
		if list[i].ID != wantID {
			t.Fatalf("position %d: want %s (%s), got %s (%s)", i, wantID, list[i].Title, list[i].ID, list[i].Priority)
		}
	}

	// Updating tHighOlder should bump it ahead of tHighNewer
	time.Sleep(2 * time.Millisecond)
	if _, err := store.Update("ws-sort", tHighOlder.ID, TaskPatch{
		Description: strPtr("touched recently"),
	}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	listAfter := store.List("ws-sort")
	if listAfter[0].ID != tCrit.ID || listAfter[1].ID != tHighOlder.ID || listAfter[2].ID != tHighNewer.ID {
		t.Fatalf("expected updated high task ahead of older high task; got order: [%s, %s, %s]",
			listAfter[0].ID, listAfter[1].ID, listAfter[2].ID)
	}
}

func TestStoreStatusTransitionsAndPipelinePRLinking(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	task, err := store.Create("ws-flow", Task{
		Title:       "Implement Billing Webhook",
		Description: "Verify Stripe signatures and update subscription status.",
		Priority:    PriorityHigh,
		TargetLayer: "backend",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if task.Status != StatusBacklog {
		t.Fatalf("expected backlog, got %s", task.Status)
	}

	// backlog -> in_progress + link pipelineRunId
	task, err = store.Update("ws-flow", task.ID, TaskPatch{
		Status:        statusPtr(StatusInProgress),
		PipelineRunID: strPtr("pipe-abc12345"),
	})
	if err != nil {
		t.Fatalf("transition to in_progress failed: %v", err)
	}
	if task.Status != StatusInProgress || task.PipelineRunID != "pipe-abc12345" {
		t.Fatalf("unexpected state after launch link: %+v", task)
	}
	if task.Title != "Implement Billing Webhook" {
		t.Fatalf("patch must preserve unmodified fields, got title %q", task.Title)
	}

	// in_progress -> review + link prUrls (with dedup/trim)
	task, err = store.Update("ws-flow", task.ID, TaskPatch{
		Status: statusPtr(StatusReview),
		PRURLs: slicePtr([]string{
			" https://github.com/org/backend/pull/12 ",
			"https://github.com/org/frontend/pull/34",
			"https://github.com/org/backend/pull/12",
			"",
		}),
	})
	if err != nil {
		t.Fatalf("transition to review failed: %v", err)
	}
	if task.Status != StatusReview {
		t.Fatalf("expected review, got %s", task.Status)
	}
	if len(task.PRURLs) != 2 || task.PRURLs[0] != "https://github.com/org/backend/pull/12" || task.PRURLs[1] != "https://github.com/org/frontend/pull/34" {
		t.Fatalf("unexpected prUrls: %#v", task.PRURLs)
	}
	if task.PipelineRunID != "pipe-abc12345" {
		t.Fatalf("pipelineRunId should remain preserved, got %q", task.PipelineRunID)
	}

	// review -> done + update githubIssue & priority
	task, err = store.Update("ws-flow", task.ID, TaskPatch{
		Status:      statusPtr(StatusDone),
		Priority:    prioPtr(PriorityCritical),
		GitHubIssue: intPtr(88),
	})
	if err != nil {
		t.Fatalf("transition to done failed: %v", err)
	}
	if task.Status != StatusDone || task.Priority != PriorityCritical || task.GitHubIssue != 88 {
		t.Fatalf("unexpected final task: %+v", task)
	}

	// Validation errors on Update
	if _, err := store.Update("ws-flow", task.ID, TaskPatch{Title: strPtr("   ")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for empty title patch, got %v", err)
	}
	if _, err := store.Update("ws-flow", task.ID, TaskPatch{Status: statusPtr("invalid")}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid status patch, got %v", err)
	}
	if _, err := store.Update("ws-flow", "missing", TaskPatch{Status: statusPtr(StatusDone)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing task, got %v", err)
	}

	// Reload and confirm linked pipelineRunId and prUrls survived disk roundtrip
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	persisted, ok := reloaded.Get("ws-flow", task.ID)
	if !ok {
		t.Fatal("expected persisted task after reload")
	}
	if persisted.PipelineRunID != "pipe-abc12345" || len(persisted.PRURLs) != 2 || persisted.Status != StatusDone {
		t.Fatalf("linked fields did not persist properly: %+v", persisted)
	}
}

func TestStoreConcurrentAccessRace(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			wsID := fmt.Sprintf("ws-%d", i%3)
			created, err := store.Create(wsID, Task{
				Title:    fmt.Sprintf("Concurrent task %d", i),
				Priority: PriorityHigh,
				Tags:     []string{"race", fmt.Sprintf("w%d", i)},
			})
			if err != nil {
				t.Errorf("worker %d create failed: %v", i, err)
				return
			}
			_, _ = store.Get(wsID, created.ID)
			_ = store.List(wsID)

			if _, err := store.Update(wsID, created.ID, TaskPatch{
				Status:        statusPtr(StatusInProgress),
				PipelineRunID: strPtr(fmt.Sprintf("pipe-%d", i)),
				PRURLs:        slicePtr([]string{fmt.Sprintf("https://github.com/org/repo/pull/%d", i)}),
			}); err != nil {
				t.Errorf("worker %d update failed: %v", i, err)
				return
			}
			_ = store.List(wsID)
			if i%2 == 0 {
				if err := store.Delete(wsID, created.ID); err != nil {
					t.Errorf("worker %d delete failed: %v", i, err)
				}
			}
		}()
	}
	wg.Wait()

	totalRemaining := len(store.List("ws-0")) + len(store.List("ws-1")) + len(store.List("ws-2"))
	if totalRemaining != workers/2 {
		t.Fatalf("expected %d remaining tasks after concurrent operations, got %d", workers/2, totalRemaining)
	}
}

func TestStoreMultiProcessConcurrentWritesAndStaleLockRecovery(t *testing.T) {
	dataDir := t.TempDir()
	daemonStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("daemonStore NewStore: %v", err)
	}
	mcpStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("mcpStore NewStore: %v", err)
	}

	wsID := "ws-shared"

	// 1. Write via mcpStore -> daemonStore must immediately observe via mtime check
	createdByMCP, err := mcpStore.Create(wsID, Task{
		Title:    "Created by MCP process",
		Priority: PriorityHigh,
	})
	if err != nil {
		t.Fatalf("mcpStore.Create: %v", err)
	}
	gotOnDaemon, ok := daemonStore.Get(wsID, createdByMCP.ID)
	if !ok || gotOnDaemon.Title != "Created by MCP process" {
		t.Fatalf("daemonStore did not observe external write via mtime refresh: ok=%v got=%+v", ok, gotOnDaemon)
	}

	// 2. Concurrent multi-process writes from BOTH stores must never clobber each other
	const perStore = 15
	var wg sync.WaitGroup
	errCh := make(chan error, perStore*2)

	for i := 0; i < perStore; i++ {
		i := i
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := daemonStore.Create(wsID, Task{Title: fmt.Sprintf("Daemon task %d", i)}); err != nil {
				errCh <- fmt.Errorf("daemon create %d: %w", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := mcpStore.Create(wsID, Task{Title: fmt.Sprintf("MCP task %d", i)}); err != nil {
				errCh <- fmt.Errorf("mcp create %d: %w", i, err)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	wantTotal := 1 + perStore*2
	if got := len(daemonStore.List(wsID)); got != wantTotal {
		t.Fatalf("daemonStore lost updates: got %d tasks, want %d", got, wantTotal)
	}
	if got := len(mcpStore.List(wsID)); got != wantTotal {
		t.Fatalf("mcpStore lost updates: got %d tasks, want %d", got, wantTotal)
	}

	// 3. Stale lock (>10s old) must be automatically recovered instead of deadlocking
	lockPath := filepath.Join(dataDir, "tasks", wsID+".json.lock")
	if err := os.WriteFile(lockPath, []byte("999999 stale\n"), 0o600); err != nil {
		t.Fatalf("seed stale lock: %v", err)
	}
	staleTime := time.Now().Add(-30 * time.Second)
	if err := os.Chtimes(lockPath, staleTime, staleTime); err != nil {
		t.Fatalf("chtimes stale lock: %v", err)
	}

	if _, err := daemonStore.Create(wsID, Task{Title: "After stale lock recovery"}); err != nil {
		t.Fatalf("expected stale lock recovery to succeed, got: %v", err)
	}
	if got := len(mcpStore.List(wsID)); got != wantTotal+1 {
		t.Fatalf("expected %d tasks after stale recovery, got %d", wantTotal+1, got)
	}
}

func TestStoreExtendedFieldsAndPipelineJobUpdateHelpers(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-links"

	t1, err := store.Create(wsID, Task{
		Title:         "Security Audit Task",
		Status:        StatusInProgress,
		PipelineRunID: "pipe-900",
		JobID:         "job-101",
		SubagentRunID: "sub-202",
		Branch:        "feat/security-audit",
		WorktreePath:  "/tmp/wt-sec",
		ForgeIssueURL: "https://github.com/org/repo/issues/77",
		ForgeProvider: "github",
		PRURLs:        []string{"https://github.com/org/repo/pull/1"},
	})
	if err != nil {
		t.Fatalf("Create t1: %v", err)
	}
	t2, err := store.Create(wsID, Task{
		Title:         "Unrelated Task",
		Status:        StatusBacklog,
		PipelineRunID: "pipe-other",
		JobID:         "job-other",
	})
	if err != nil {
		t.Fatalf("Create t2: %v", err)
	}

	if t1.JobID != "job-101" || t1.SubagentRunID != "sub-202" || t1.Branch != "feat/security-audit" ||
		t1.WorktreePath != "/tmp/wt-sec" || t1.ForgeIssueURL != "https://github.com/org/repo/issues/77" || t1.ForgeProvider != "github" {
		t.Fatalf("extended fields not saved on Create: %+v", t1)
	}

	// UpdateByPipelineRun merges PR URLs and updates status on matching tasks only
	updatedPipe, err := store.UpdateByPipelineRun(wsID, "pipe-900", string(StatusReview), []string{
		"https://github.com/org/repo/pull/1",
		"https://github.com/org/repo/pull/2",
	})
	if err != nil {
		t.Fatalf("UpdateByPipelineRun: %v", err)
	}
	if len(updatedPipe) != 1 || updatedPipe[0].ID != t1.ID || updatedPipe[0].Status != StatusReview || len(updatedPipe[0].PRURLs) != 2 {
		t.Fatalf("unexpected UpdateByPipelineRun result: %+v", updatedPipe)
	}

	// UpdateByJobID updates linked task status
	updatedJob, err := store.UpdateByJobID(wsID, "job-101", string(StatusDone))
	if err != nil {
		t.Fatalf("UpdateByJobID: %v", err)
	}
	if len(updatedJob) != 1 || updatedJob[0].ID != t1.ID || updatedJob[0].Status != StatusDone {
		t.Fatalf("unexpected UpdateByJobID result: %+v", updatedJob)
	}

	// Unrelated task must remain untouched
	gotT2, ok := store.Get(wsID, t2.ID)
	if !ok || gotT2.Status != StatusBacklog {
		t.Fatalf("unrelated task was modified: %+v", gotT2)
	}

	// Invalid status rejected cleanly
	if _, err := store.UpdateByJobID(wsID, "job-101", "bogus"); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for bogus status, got %v", err)
	}
	if _, err := store.UpdateByPipelineRun(wsID, "pipe-900", "bogus", nil); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for bogus status, got %v", err)
	}
}
