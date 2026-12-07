package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func TestDiff_BaseBranchPlusUncommittedAndUntrackedPreview(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	wt, err := Create(ctx, dataDir, "ws-diff", repo, CreateRequest{
		Name: "branch-diff",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// 1. Committed change on worktree branch.
	committedPath := filepath.Join(wt.Path, "committed.go")
	if err := os.WriteFile(committedPath, []byte("package main\n\nfunc CommittedFeature() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, wt.Path, "add", "committed.go")
	runTestGit(t, wt.Path, "commit", "-m", "feat: add committed file")

	// 2. Uncommitted modification to tracked file.
	if err := os.WriteFile(filepath.Join(wt.Path, "README.md"), []byte("# Zenit Ops\nuncommitted edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Untracked new file.
	if err := os.WriteFile(filepath.Join(wt.Path, "preview.txt"), []byte("hello untracked preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary, err := Diff(ctx, wt.Path, 0)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if summary.BaseBranch != "main" {
		t.Errorf("expected BaseBranch=main, got %q", summary.BaseBranch)
	}
	if summary.CommitCount != 1 {
		t.Errorf("expected CommitCount=1, got %d", summary.CommitCount)
	}
	for _, wantFile := range []string{"committed.go", "README.md", "preview.txt"} {
		found := false
		for _, got := range summary.ChangedFiles {
			if got == wantFile {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("ChangedFiles missing %q: %v", wantFile, summary.ChangedFiles)
		}
	}
	if !strings.Contains(summary.Diff, "CommittedFeature") {
		t.Errorf("expected Diff to include committed branch changes (<baseRef>...HEAD):\n%s", summary.Diff)
	}
	if !strings.Contains(summary.Diff, "uncommitted edit") {
		t.Errorf("expected Diff to include uncommitted changes:\n%s", summary.Diff)
	}
	if !strings.Contains(summary.Diff, "hello untracked preview") {
		t.Errorf("expected Diff to include untracked file preview:\n%s", summary.Diff)
	}
}

func TestMergeIntoMain_DirtySourceStrategiesAndCleanup(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// 1. Dirty source worktree rejection & ForceDirtySource override + squash strategy + cleanup.
	wtSquash, err := Create(ctx, dataDir, "ws-merge", repo, CreateRequest{
		Name: "squash-feat",
	})
	if err != nil {
		t.Fatalf("Create squash-feat failed: %v", err)
	}
	_ = os.WriteFile(filepath.Join(wtSquash.Path, "a.go"), []byte("package a\n"), 0o644)
	runTestGit(t, wtSquash.Path, "add", "a.go")
	runTestGit(t, wtSquash.Path, "commit", "-m", "commit 1")
	_ = os.WriteFile(filepath.Join(wtSquash.Path, "b.go"), []byte("package b\n"), 0o644)
	runTestGit(t, wtSquash.Path, "add", "b.go")
	runTestGit(t, wtSquash.Path, "commit", "-m", "commit 2")

	// Leave an uncommitted file in source worktree.
	_ = os.WriteFile(filepath.Join(wtSquash.Path, "scratch.tmp"), []byte("wip\n"), 0o644)

	if _, err := MergeIntoMain(ctx, repo, wtSquash.Branch, MergeOptions{Strategy: "squash"}); err == nil {
		t.Fatal("expected MergeIntoMain to reject dirty source worktree when ForceDirtySource=false")
	}

	beforeCount := strings.TrimSpace(runTestGit(t, repo, "rev-list", "--count", "HEAD"))
	squashRes, err := MergeIntoMain(ctx, repo, wtSquash.Branch, MergeOptions{
		Strategy:         "squash",
		ForceDirtySource: true,
		DeleteAfterMerge: true,
		DeleteBranch:     true,
		CommitMessage:    "feat: squashed a and b",
	})
	if err != nil {
		t.Fatalf("MergeIntoMain(squash) failed: %v", err)
	}
	if !squashRes.Merged || squashRes.Strategy != "squash" || !squashRes.WorktreeDeleted || !squashRes.BranchDeleted {
		t.Fatalf("unexpected squash result: %+v", squashRes)
	}
	afterCount := strings.TrimSpace(runTestGit(t, repo, "rev-list", "--count", "HEAD"))
	if beforeCount == afterCount {
		t.Fatalf("expected main commit count to advance by 1 after squash merge (before=%s after=%s)", beforeCount, afterCount)
	}
	if _, err := os.Stat(wtSquash.Path); !os.IsNotExist(err) {
		t.Fatalf("expected worktree directory to be removed after DeleteAfterMerge=true")
	}
	if _, _, brErr := runGit(ctx, repo, "rev-parse", "--verify", "refs/heads/"+wtSquash.Branch); brErr == nil {
		t.Fatalf("expected branch %q to be deleted after DeleteBranch=true", wtSquash.Branch)
	}
	msg := strings.TrimSpace(runTestGit(t, repo, "log", "-1", "--pretty=%s"))
	if msg != "feat: squashed a and b" {
		t.Fatalf("expected custom squash commit message, got %q", msg)
	}

	// 2. Squash conflict must reset cleanly leaving no dirty files or SQUASH_MSG.
	wtSquashConflict, err := Create(ctx, dataDir, "ws-merge", repo, CreateRequest{Name: "squash-conflict"})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wtSquashConflict.Path, "README.md"), []byte("branch conflict\n"), 0o644)
	runTestGit(t, wtSquashConflict.Path, "add", "README.md")
	runTestGit(t, wtSquashConflict.Path, "commit", "-m", "branch edit")

	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("main conflict\n"), 0o644)
	runTestGit(t, repo, "add", "README.md")
	runTestGit(t, repo, "commit", "-m", "main edit")

	if _, err := MergeIntoMain(ctx, repo, wtSquashConflict.Branch, MergeOptions{Strategy: "squash"}); err == nil {
		t.Fatal("expected squash merge conflict to fail")
	}
	if st := strings.TrimSpace(runTestGit(t, repo, "status", "--porcelain")); st != "" {
		t.Fatalf("expected clean main repo after aborted squash conflict, got %q", st)
	}

	// 3. Fast-forward only strategy: succeeds on linear history, fails on diverged history.
	wtFF, err := Create(ctx, dataDir, "ws-merge", repo, CreateRequest{Name: "ff-ok"})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wtFF.Path, "ff.txt"), []byte("ff\n"), 0o644)
	runTestGit(t, wtFF.Path, "add", "ff.txt")
	runTestGit(t, wtFF.Path, "commit", "-m", "linear commit")

	ffRes, err := MergeIntoMain(ctx, repo, wtFF.Branch, MergeOptions{
		Strategy:         "ff-only",
		DeleteAfterMerge: true,
		DeleteBranch:     true,
	})
	if err != nil || !ffRes.Merged || ffRes.Strategy != "ff-only" {
		t.Fatalf("ff-only merge failed: res=%+v err=%v", ffRes, err)
	}
	if _, err := MergeIntoMain(ctx, repo, wtSquashConflict.Branch, MergeOptions{Strategy: "ff-only"}); err == nil {
		t.Fatal("expected ff-only merge on diverged branch to fail")
	}
}

func TestRemoveDeleteBranchLockUnlockAndRefValidation(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Add a second commit so HEAD~1 is valid.
	_ = os.WriteFile(filepath.Join(repo, "second.txt"), []byte("2\n"), 0o644)
	runTestGit(t, repo, "add", "second.txt")
	runTestGit(t, repo, "commit", "-m", "second commit")

	// validateGitRef allows non-leading ~ and ^, while validateBranchName rejects them.
	for _, validRef := range []string{"HEAD~1", "main^", "HEAD~1^1", "origin/main~2"} {
		if _, err := validateGitRef(validRef, "Git-Ref"); err != nil {
			t.Fatalf("validateGitRef(%q) failed unexpectedly: %v", validRef, err)
		}
	}
	for _, badRef := range []string{"~1", "^main", "HEAD;id", "HEAD..main"} {
		if _, err := validateGitRef(badRef, "Git-Ref"); err == nil {
			t.Fatalf("validateGitRef(%q) should have failed", badRef)
		}
	}
	for _, badBranch := range []string{"feat~1", "feat^1"} {
		if _, err := validateBranchName(badBranch); err == nil {
			t.Fatalf("validateBranchName(%q) should have rejected ~ or ^", badBranch)
		}
	}

	// Create worktree using BaseRef="HEAD~1".
	wt, err := Create(ctx, dataDir, "ws-ops", repo, CreateRequest{
		Name:    "from-parent",
		BaseRef: "HEAD~1",
	})
	if err != nil {
		t.Fatalf("Create with BaseRef=HEAD~1 failed: %v", err)
	}

	// Lock & unlock worktree.
	if err := LockWorktree(ctx, repo, wt.Path, "agent running long task"); err != nil {
		t.Fatalf("LockWorktree failed: %v", err)
	}
	listedLocked, err := List(ctx, dataDir, "ws-ops", repo)
	if err != nil {
		t.Fatal(err)
	}
	foundLocked := false
	for _, item := range listedLocked.Worktrees {
		if gitops.CanonicalizePath(item.Path) == gitops.CanonicalizePath(wt.Path) && item.Locked {
			foundLocked = true
		}
	}
	if !foundLocked {
		t.Fatalf("expected worktree to be marked Locked=true: %+v", listedLocked.Worktrees)
	}
	// Refuses to lock main worktree.
	if err := LockWorktree(ctx, repo, repo, "nope"); err == nil {
		t.Fatal("expected LockWorktree on main worktree to fail")
	}

	if err := UnlockWorktree(ctx, repo, wt.Path); err != nil {
		t.Fatalf("UnlockWorktree failed: %v", err)
	}

	// Remove with DeleteBranch=true removes both worktree and branch.
	if err := Remove(ctx, repo, wt.Path, false, RemoveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("Remove(DeleteBranch=true) failed: %v", err)
	}
	if _, _, brErr := runGit(ctx, repo, "rev-parse", "--verify", "refs/heads/"+wt.Branch); brErr == nil {
		t.Fatalf("expected branch %q to be deleted by Remove(DeleteBranch=true)", wt.Branch)
	}
}
