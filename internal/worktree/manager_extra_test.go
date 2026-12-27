package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func initUnbornRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runTestGit(t, dir, "init", "-b", "main")
	runTestGit(t, dir, "config", "user.name", "Zenit Test")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "commit.gpgsign", "false")
	return dir
}

func makeSymlink(t *testing.T, target, link string) string {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return link
}

func TestList_EdgeCasesAndErrors(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	base := t.TempDir()

	// Empty dataDir leaves linked worktrees unmanaged.
	wt, err := Create(ctx, base, "ws-list", repo, CreateRequest{Name: "linked"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	listNoData, err := List(ctx, "", "ws-list", repo)
	if err != nil {
		t.Fatalf("List with empty dataDir failed: %v", err)
	}
	if listNoData.Managed != 0 {
		t.Errorf("expected Managed=0 when dataDir is empty, got %d", listNoData.Managed)
	}
	foundLinked := false
	for _, item := range listNoData.Worktrees {
		if canonicalPath(item.Path) == canonicalPath(wt.Path) {
			foundLinked = true
			if item.IsManaged || item.IsMain {
				t.Errorf("expected linked worktree with IsManaged=false IsMain=false, got %+v", item)
			}
		}
	}
	if !foundLinked {
		t.Errorf("expected to find linked worktree %s in list", wt.Path)
	}

	// .zenit-ops dataDir is explicitly allowed and marks worktree as managed.
	zenitDataDir := filepath.Join(t.TempDir(), ".zenit-ops")
	wtZenit, err := Create(ctx, zenitDataDir, "ws-zenit", repo, CreateRequest{Name: "zenit-wt"})
	if err != nil {
		t.Fatalf("Create under .zenit-ops failed: %v", err)
	}
	if !wtZenit.IsManaged {
		t.Errorf("expected worktree under .zenit-ops to have IsManaged=true")
	}
	listZenit, err := List(ctx, zenitDataDir, "ws-zenit", repo)
	if err != nil {
		t.Fatalf("List under .zenit-ops failed: %v", err)
	}
	if listZenit.Managed != 1 {
		t.Errorf("expected Managed=1 under .zenit-ops, got %d", listZenit.Managed)
	}

	// Protected wsID and protected parent of .zenit-ops are rejected.
	if _, err := List(ctx, base, ".env", repo); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for protected wsID, got %v", err)
	}
	if _, err := List(ctx, base, "id_rsa", repo); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for id_rsa wsID, got %v", err)
	}
	if _, err := List(ctx, filepath.Join(t.TempDir(), ".ssh", ".zenit-ops"), "ws1", repo); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for .ssh/.zenit-ops dataDir, got %v", err)
	}

	// Invalid repoPath errors.
	if _, err := List(ctx, base, "ws1", ""); err == nil {
		t.Errorf("expected error for empty repoPath")
	}
	if _, err := List(ctx, base, "ws1", t.TempDir()); err == nil {
		t.Errorf("expected error for non-git repoPath")
	}

	// Cancelled context triggers git worktree list error.
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := List(cancelledCtx, base, "ws1", repo); err == nil {
		t.Errorf("expected error for cancelled context")
	}
}

func TestCreate_ErrorPaths(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Empty / protected dataDir and wsID.
	if _, err := Create(ctx, "   ", "ws1", repo, CreateRequest{Name: "a"}); err == nil {
		t.Errorf("expected error for empty dataDir")
	}
	if _, err := Create(ctx, filepath.Join(repo, ".git"), "ws1", repo, CreateRequest{Name: "a"}); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for .git dataDir, got %v", err)
	}
	if _, err := Create(ctx, dataDir, ".git", repo, CreateRequest{Name: "a"}); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for .git wsID, got %v", err)
	}

	// Invalid repoPath.
	if _, err := Create(ctx, dataDir, "ws1", t.TempDir(), CreateRequest{Name: "a"}); err == nil {
		t.Errorf("expected error for non-git repoPath")
	}

	// os.Stat error other than ErrNotExist: worktrees path is a regular file (ENOTDIR).
	fileDataDir := t.TempDir()
	worktreesFile := filepath.Join(fileDataDir, "worktrees")
	if err := os.WriteFile(worktreesFile, []byte("not a dir"), 0o644); err != nil {
		t.Fatalf("write worktrees file: %v", err)
	}
	if _, err := Create(ctx, fileDataDir, "ws1", repo, CreateRequest{Name: "stat-fail"}); err == nil {
		t.Errorf("expected error when worktrees path is a regular file")
	}

	// os.MkdirAll failure on read-only dataDir (skipped if running as root).
	if os.Geteuid() != 0 {
		roDir := t.TempDir()
		if err := os.Chmod(roDir, 0o555); err != nil {
			t.Fatalf("chmod read-only dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		if _, err := Create(ctx, roDir, "ws1", repo, CreateRequest{Name: "mkdir-fail"}); err == nil {
			t.Errorf("expected error when dataDir is read-only")
		}
	}

	// git worktree add failure with Existing=true for a nonexistent branch.
	if _, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name:     "missing-branch",
		Branch:   "does/not-exist",
		Existing: true,
	}); err == nil {
		t.Errorf("expected error when Existing=true branch does not exist")
	}

	// git worktree add failure with nonexistent BaseRef.
	if _, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name:    "bad-baseref",
		BaseRef: "refs/heads/no-such-base",
	}); err == nil {
		t.Errorf("expected error when BaseRef does not exist")
	}

	// Duplicate branch name fails.
	if _, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name:   "dup-branch-wt",
		Branch: "main",
	}); err == nil {
		t.Errorf("expected error when creating already checked-out branch")
	}
}

func TestDiffAgainst_EdgeCasesAndErrors(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Empty path, nonexistent path, regular file path.
	if _, err := DiffAgainst(ctx, "   ", "", 1024); err == nil {
		t.Errorf("expected error for empty wtPath")
	}
	if _, err := DiffAgainst(ctx, filepath.Join(t.TempDir(), "missing"), "", 1024); err == nil {
		t.Errorf("expected error for nonexistent wtPath")
	}
	tmpFile := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(tmpFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("write tmp file: %v", err)
	}
	if _, err := DiffAgainst(ctx, tmpFile, "", 1024); err == nil {
		t.Errorf("expected error when wtPath is a regular file")
	}

	// Symlink pointing to .git is rejected via canonical protected-path check.
	symGit := makeSymlink(t, filepath.Join(repo, ".git"), filepath.Join(t.TempDir(), "alias-dir"))
	if _, err := DiffAgainst(ctx, symGit, "", 1024); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git, got %v", err)
	}

	// Corrupt .git directory passes os.Stat(".git") but fails WorkingStatus.IsGitRepo.
	corruptDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(corruptDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir corrupt .git: %v", err)
	}
	if _, err := DiffAgainst(ctx, corruptDir, "", 1024); err == nil {
		t.Errorf("expected error for corrupt .git directory")
	}

	// Invalid explicit baseRef.
	if _, err := DiffAgainst(ctx, repo, "--bad-ref", 1024); err == nil {
		t.Errorf("expected error for invalid baseRef")
	}

	// Valid explicit baseRef that does not exist falls back to HEAD diff.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main dirty\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "empty.txt"), nil, 0o644); err != nil {
		t.Fatalf("write empty.txt: %v", err)
	}
	fallbackDiff, err := DiffAgainst(ctx, repo, "no-such-base", 0)
	if err != nil {
		t.Fatalf("DiffAgainst with nonexistent baseRef failed: %v", err)
	}
	if fallbackDiff.BaseBranch != "" {
		t.Errorf("expected empty BaseBranch when merge-base fails, got %q", fallbackDiff.BaseBranch)
	}
	if !strings.Contains(fallbackDiff.Diff, "main dirty") {
		t.Errorf("expected fallback diff to include uncommitted change, got %q", fallbackDiff.Diff)
	}
	if !strings.Contains(fallbackDiff.Stat, "empty.txt | (untracked)") {
		t.Errorf("expected empty untracked file in stat, got %q", fallbackDiff.Stat)
	}
	runTestGit(t, repo, "checkout", "--", "README.md")
	_ = os.Remove(filepath.Join(repo, "empty.txt"))

	// Unborn repository (no commits yet) falls back to diff without HEAD.
	unborn := initUnbornRepo(t)
	if err := os.WriteFile(filepath.Join(unborn, "draft.txt"), []byte("line 1\n"), 0o644); err != nil {
		t.Fatalf("write draft.txt: %v", err)
	}
	runTestGit(t, unborn, "add", "draft.txt")
	if err := os.WriteFile(filepath.Join(unborn, "draft.txt"), []byte("line 1\nline 2\n"), 0o644); err != nil {
		t.Fatalf("update draft.txt: %v", err)
	}
	unbornDiff, err := Diff(ctx, unborn, 0)
	if err != nil {
		t.Fatalf("Diff on unborn repo failed: %v", err)
	}
	if !strings.Contains(unbornDiff.Diff, "line 2") {
		t.Errorf("expected unborn repo diff to contain unstaged edit, got %q", unbornDiff.Diff)
	}

	// Explicit valid baseRef against HEAD~1 on a linked worktree.
	wt, err := Create(ctx, dataDir, "ws-diff-ref", repo, CreateRequest{Name: "explicit-base"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "added.go"), []byte("package added\n"), 0o644); err != nil {
		t.Fatalf("write added.go: %v", err)
	}
	runTestGit(t, wt.Path, "add", "added.go")
	runTestGit(t, wt.Path, "commit", "-m", "add added.go")
	explicitDiff, err := DiffAgainst(ctx, wt.Path, "main", 4096)
	if err != nil {
		t.Fatalf("DiffAgainst(main) failed: %v", err)
	}
	if explicitDiff.BaseBranch != "main" || explicitDiff.CommitCount != 1 {
		t.Errorf("unexpected explicit diff metadata: BaseBranch=%q CommitCount=%d", explicitDiff.BaseBranch, explicitDiff.CommitCount)
	}

	// Diff truncation skips untracked preview when tracked diff already exceeds maxBytes.
	largeTracked := strings.Repeat("übersicht äöü line\n", 40)
	if err := os.WriteFile(filepath.Join(wt.Path, "README.md"), []byte(largeTracked), 0o644); err != nil {
		t.Fatalf("write large README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "later.txt"), []byte("should not preview\n"), 0o644); err != nil {
		t.Fatalf("write later.txt: %v", err)
	}
	truncDiff, err := Diff(ctx, wt.Path, 50)
	if err != nil {
		t.Fatalf("Diff truncated failed: %v", err)
	}
	if !truncDiff.Truncated || len(truncDiff.Diff) > 50 || !utf8.ValidString(truncDiff.Diff) {
		t.Errorf("unexpected truncated diff: truncated=%v len=%d validUTF8=%v", truncDiff.Truncated, len(truncDiff.Diff), utf8.ValidString(truncDiff.Diff))
	}
	if strings.Contains(truncDiff.Diff, "should not preview") {
		t.Errorf("expected untracked preview to be skipped when maxBytes already exceeded")
	}
}

func TestRemoveLockUnlock_EdgeCasesAndErrors(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()
	nonGit := t.TempDir()

	symRoot := makeSymlink(t, repo, filepath.Join(t.TempDir(), "root-link"))
	symGit := makeSymlink(t, filepath.Join(repo, ".git"), filepath.Join(t.TempDir(), "git-link"))

	// Remove validation errors.
	if err := Remove(ctx, repo, "  ", false); err == nil {
		t.Errorf("expected error for empty wtPath in Remove")
	}
	if err := Remove(ctx, nonGit, filepath.Join(dataDir, "x"), false); err == nil {
		t.Errorf("expected error for non-git repoPath in Remove")
	}
	if err := Remove(ctx, repo, symGit, true); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git in Remove, got %v", err)
	}
	if err := Remove(ctx, repo, symRoot, true); err == nil {
		t.Errorf("expected error refusing to remove main worktree via symlink")
	}
	if err := Remove(ctx, repo, filepath.Join(dataDir, "nonexistent-wt"), false); err == nil {
		t.Errorf("expected error removing nonexistent worktree")
	}

	// LockWorktree validation errors.
	if err := LockWorktree(ctx, repo, "", "reason"); err == nil {
		t.Errorf("expected error for empty wtPath in LockWorktree")
	}
	if err := LockWorktree(ctx, repo, "--flag", "reason"); err == nil {
		t.Errorf("expected error for leading dash wtPath in LockWorktree")
	}
	if err := LockWorktree(ctx, repo, filepath.Join(repo, ".env"), "reason"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for protected wtPath in LockWorktree, got %v", err)
	}
	if err := LockWorktree(ctx, nonGit, filepath.Join(dataDir, "x"), "reason"); err == nil {
		t.Errorf("expected error for non-git repoPath in LockWorktree")
	}
	if err := LockWorktree(ctx, repo, symGit, "reason"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git in LockWorktree, got %v", err)
	}
	if err := LockWorktree(ctx, repo, symRoot, "reason"); err == nil {
		t.Errorf("expected error refusing to lock main worktree via symlink")
	}

	// UnlockWorktree validation errors.
	if err := UnlockWorktree(ctx, repo, ""); err == nil {
		t.Errorf("expected error for empty wtPath in UnlockWorktree")
	}
	if err := UnlockWorktree(ctx, repo, "--flag"); err == nil {
		t.Errorf("expected error for leading dash wtPath in UnlockWorktree")
	}
	if err := UnlockWorktree(ctx, repo, filepath.Join(repo, ".env")); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for protected wtPath in UnlockWorktree, got %v", err)
	}
	if err := UnlockWorktree(ctx, nonGit, filepath.Join(dataDir, "x")); err == nil {
		t.Errorf("expected error for non-git repoPath in UnlockWorktree")
	}
	if err := UnlockWorktree(ctx, repo, symGit); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git in UnlockWorktree, got %v", err)
	}
	if err := UnlockWorktree(ctx, repo, repo); err == nil {
		t.Errorf("expected error refusing to unlock main worktree")
	}
	if err := UnlockWorktree(ctx, repo, symRoot); err == nil {
		t.Errorf("expected error refusing to unlock main worktree via symlink")
	}

	// Lock/unlock real worktree edge cases: NUL reason, newline reason, double lock, unlock when unlocked.
	wt, err := Create(ctx, dataDir, "ws-lock", repo, CreateRequest{Name: "lock-edge"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := LockWorktree(ctx, repo, wt.Path, "bad\x00reason"); err == nil {
		t.Errorf("expected error for NUL byte in lock reason")
	}
	if err := UnlockWorktree(ctx, repo, wt.Path); err == nil {
		t.Errorf("expected error unlocking already-unlocked worktree")
	}
	if err := LockWorktree(ctx, repo, wt.Path, "line1\r\nline2\nline3"); err != nil {
		t.Fatalf("LockWorktree with CRLF reason failed: %v", err)
	}
	if err := LockWorktree(ctx, repo, wt.Path, "second lock"); err == nil {
		t.Errorf("expected error locking already-locked worktree")
	}
	// Locked missing worktree must NOT be pruned by Prune.
	if err := os.RemoveAll(wt.Path); err != nil {
		t.Fatalf("RemoveAll locked wt: %v", err)
	}
	if _, err := Prune(ctx, repo); err != nil {
		t.Fatalf("Prune with locked missing wt failed: %v", err)
	}
	listedAfterPrune, err := List(ctx, dataDir, "ws-lock", repo)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	stillPresent := false
	for _, item := range listedAfterPrune.Worktrees {
		if canonicalPath(item.Path) == canonicalPath(wt.Path) && item.Locked {
			stillPresent = true
		}
	}
	if !stillPresent {
		t.Errorf("expected locked missing worktree to survive Prune, got %+v", listedAfterPrune.Worktrees)
	}
	if err := UnlockWorktree(ctx, repo, wt.Path); err != nil {
		t.Fatalf("UnlockWorktree on locked missing wt failed: %v", err)
	}
	if err := LockWorktree(ctx, repo, wt.Path, ""); err != nil {
		t.Fatalf("LockWorktree with empty reason failed: %v", err)
	}
	if err := UnlockWorktree(ctx, repo, wt.Path); err != nil {
		t.Fatalf("UnlockWorktree failed: %v", err)
	}
	if pruneOut, err := Prune(ctx, repo); err != nil || !strings.Contains(pruneOut, "Removing worktrees/") {
		t.Errorf("expected Prune to remove unlocked missing worktree, out=%q err=%v", pruneOut, err)
	}

	// Clean Prune (nothing stale) succeeds with empty output.
	if pruneOut, err := Prune(ctx, repo); err != nil || pruneOut != "" {
		t.Errorf("expected empty output from clean Prune, out=%q err=%v", pruneOut, err)
	}
	// Prune errors.
	if _, err := Prune(ctx, nonGit); err == nil {
		t.Errorf("expected Prune error on non-git dir")
	}
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Prune(cancelledCtx, repo); err == nil {
		t.Errorf("expected Prune error on cancelled context")
	}

	// Remove with DeleteBranch=true on unmerged branch: force=false returns partial error; force=true deletes both.
	wtUnmerged, err := Create(ctx, dataDir, "ws-rem", repo, CreateRequest{Name: "unmerged"})
	if err != nil {
		t.Fatalf("Create unmerged failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtUnmerged.Path, "u.txt"), []byte("u\n"), 0o644); err != nil {
		t.Fatalf("write u.txt: %v", err)
	}
	runTestGit(t, wtUnmerged.Path, "add", "u.txt")
	runTestGit(t, wtUnmerged.Path, "commit", "-m", "unmerged commit")
	err = Remove(ctx, repo, wtUnmerged.Path, false, RemoveOptions{DeleteBranch: true})
	if err == nil || !strings.Contains(err.Error(), "Branch") {
		t.Errorf("expected partial failure removing unmerged branch with force=false, got %v", err)
	}
	if _, statErr := os.Stat(wtUnmerged.Path); !os.IsNotExist(statErr) {
		t.Errorf("expected worktree directory to be removed even when branch deletion fails")
	}

	// Remove detached worktree with DeleteBranch=true succeeds cleanly without failing.
	detachedDir := filepath.Join(t.TempDir(), "detached-wt")
	runTestGit(t, repo, "worktree", "add", "--detach", detachedDir, "HEAD")
	if err := Remove(ctx, repo, detachedDir, false, RemoveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("Remove detached worktree failed: %v", err)
	}

	// Remove unmerged branch with force=true succeeds and deletes branch.
	wtForce, err := Create(ctx, dataDir, "ws-rem", repo, CreateRequest{Name: "force-unmerged"})
	if err != nil {
		t.Fatalf("Create force-unmerged failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtForce.Path, "f.txt"), []byte("f\n"), 0o644); err != nil {
		t.Fatalf("write f.txt: %v", err)
	}
	runTestGit(t, wtForce.Path, "add", "f.txt")
	runTestGit(t, wtForce.Path, "commit", "-m", "force unmerged")
	if err := Remove(ctx, repo, wtForce.Path, true, RemoveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("Remove(force=true, DeleteBranch=true) failed: %v", err)
	}
	if _, _, brErr := runGit(ctx, repo, "rev-parse", "--verify", "refs/heads/"+wtForce.Branch); brErr == nil {
		t.Errorf("expected branch %q to be deleted with force=true", wtForce.Branch)
	}
}

func TestMergeIntoMain_EdgeCasesAndCleanupFailures(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Invalid strategy, invalid repo, missing branch, invalid branch name.
	if _, err := MergeIntoMain(ctx, repo, "feat/x", MergeOptions{Strategy: "rebase"}); err == nil {
		t.Errorf("expected error for unsupported strategy")
	}
	if _, err := MergeIntoMain(ctx, t.TempDir(), "feat/x"); err == nil {
		t.Errorf("expected error for non-git repo")
	}
	if _, err := MergeIntoMain(ctx, repo, "feat/missing"); err == nil {
		t.Errorf("expected error for nonexistent source branch")
	}
	if _, err := MergeIntoMain(ctx, repo, "feat~1"); err == nil {
		t.Errorf("expected error for invalid branch name")
	}

	// Unborn repo fails target branch detection.
	unborn := initUnbornRepo(t)
	if _, err := MergeIntoMain(ctx, unborn, "feat/x"); err == nil {
		t.Errorf("expected error on unborn repo")
	}

	// Detached HEAD in main repo is rejected.
	detachedRepo := initTestRepo(t)
	runTestGit(t, detachedRepo, "branch", "side")
	runTestGit(t, detachedRepo, "checkout", "--detach", "HEAD")
	if _, err := MergeIntoMain(ctx, detachedRepo, "side"); err == nil || !strings.Contains(err.Error(), "Detached-HEAD") {
		t.Errorf("expected Detached-HEAD error, got %v", err)
	}

	// Squash with default commit message on a branch without a linked worktree.
	runTestGit(t, repo, "checkout", "-b", "branch-no-wt")
	if err := os.WriteFile(filepath.Join(repo, "nowt.txt"), []byte("no worktree\n"), 0o644); err != nil {
		t.Fatalf("write nowt.txt: %v", err)
	}
	runTestGit(t, repo, "add", "nowt.txt")
	runTestGit(t, repo, "commit", "-m", "commit on branch-no-wt")
	runTestGit(t, repo, "checkout", "main")
	resNoWT, err := MergeIntoMain(ctx, repo, "branch-no-wt", MergeOptions{
		Strategy:         "SQUASH",
		DeleteAfterMerge: true,
		DeleteBranch:     true,
	})
	if err != nil {
		t.Fatalf("squash merge without worktree failed: %v", err)
	}
	if !resNoWT.Merged || resNoWT.WorktreeDeleted || !resNoWT.BranchDeleted {
		t.Errorf("unexpected result for branch-no-wt: %+v", resNoWT)
	}
	lastMsg := strings.TrimSpace(runTestGit(t, repo, "log", "-1", "--pretty=%s"))
	if lastMsg != "Squash merge worktree branch branch-no-wt" {
		t.Errorf("unexpected default squash commit message: %q", lastMsg)
	}

	// Squash merge of an already-merged branch (no staged diff) hits cleanupSquashMsg else branch.
	runTestGit(t, repo, "branch", "already-merged")
	resEmptySquash, err := MergeIntoMain(ctx, repo, "already-merged", MergeOptions{Strategy: "squash"})
	if err != nil || !resEmptySquash.Merged {
		t.Fatalf("empty squash merge failed: res=%+v err=%v", resEmptySquash, err)
	}

	// DeleteBranch=true with DeleteAfterMerge=false fails because branch is still checked out in worktree.
	wtKeep, err := Create(ctx, dataDir, "ws-merge-err", repo, CreateRequest{Name: "keep-wt"})
	if err != nil {
		t.Fatalf("Create keep-wt failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtKeep.Path, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatalf("write keep.txt: %v", err)
	}
	runTestGit(t, wtKeep.Path, "add", "keep.txt")
	runTestGit(t, wtKeep.Path, "commit", "-m", "add keep.txt")
	resDelBrFail, err := MergeIntoMain(ctx, repo, wtKeep.Branch, MergeOptions{
		Strategy:         "merge",
		DeleteAfterMerge: false,
		DeleteBranch:     true,
	})
	if err == nil || !resDelBrFail.Merged || resDelBrFail.BranchDeleted {
		t.Errorf("expected merged=true with branch deletion error, got res=%+v err=%v", resDelBrFail, err)
	}

	// DeleteAfterMerge=true fails when source worktree is locked.
	wtLocked, err := Create(ctx, dataDir, "ws-merge-err", repo, CreateRequest{Name: "locked-wt"})
	if err != nil {
		t.Fatalf("Create locked-wt failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtLocked.Path, "locked.txt"), []byte("locked\n"), 0o644); err != nil {
		t.Fatalf("write locked.txt: %v", err)
	}
	runTestGit(t, wtLocked.Path, "add", "locked.txt")
	runTestGit(t, wtLocked.Path, "commit", "-m", "add locked.txt")
	if err := LockWorktree(ctx, repo, wtLocked.Path, "hold open"); err != nil {
		t.Fatalf("LockWorktree failed: %v", err)
	}
	resDelWTFail, err := MergeIntoMain(ctx, repo, wtLocked.Branch, MergeOptions{
		Strategy:         "ff",
		DeleteAfterMerge: true,
	})
	if err == nil || !resDelWTFail.Merged || resDelWTFail.WorktreeDeleted {
		t.Errorf("expected merged=true with worktree removal error, got res=%+v err=%v", resDelWTFail, err)
	}
	_ = UnlockWorktree(ctx, repo, wtLocked.Path)

	// Missing source worktree directory on disk is skipped cleanly during cleanliness check.
	wtMissingDir, err := Create(ctx, dataDir, "ws-merge-err", repo, CreateRequest{Name: "missing-dir"})
	if err != nil {
		t.Fatalf("Create missing-dir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtMissingDir.Path, "m.txt"), []byte("m\n"), 0o644); err != nil {
		t.Fatalf("write m.txt: %v", err)
	}
	runTestGit(t, wtMissingDir.Path, "add", "m.txt")
	runTestGit(t, wtMissingDir.Path, "commit", "-m", "add m.txt")
	if err := os.RemoveAll(wtMissingDir.Path); err != nil {
		t.Fatalf("RemoveAll missing-dir: %v", err)
	}
	resMissingWT, err := MergeIntoMain(ctx, repo, wtMissingDir.Branch, MergeOptions{Strategy: "no-ff"})
	if err != nil || !resMissingWT.Merged {
		t.Errorf("expected merge to succeed when source worktree dir is absent, res=%+v err=%v", resMissingWT, err)
	}
}

func TestHelpers_ValidationParsingAndPaths(t *testing.T) {
	ctx := context.Background()

	// combineOutput.
	if got := combineOutput("  ", "  "); got != "" {
		t.Errorf("combineOutput(empty) = %q", got)
	}
	if got := combineOutput(" out ", ""); got != "out" {
		t.Errorf("combineOutput(stdout) = %q", got)
	}
	if got := combineOutput("", " err "); got != "err" {
		t.Errorf("combineOutput(stderr) = %q", got)
	}
	if got := combineOutput("out", "err"); got != "out\nerr" {
		t.Errorf("combineOutput(both) = %q", got)
	}

	// splitNonEmptyLines.
	if got := splitNonEmptyLines("\r\n\n"); got != nil {
		t.Errorf("expected nil for newline-only input, got %v", got)
	}
	if got := splitNonEmptyLines("\r\n  \n\n"); len(got) != 0 {
		t.Errorf("expected empty slice for whitespace-only lines, got %v", got)
	}
	gotLines := splitNonEmptyLines("a\r\n   \r\nb\n")
	if len(gotLines) != 2 || gotLines[0] != "a" || gotLines[1] != "b" {
		t.Errorf("unexpected splitNonEmptyLines result: %v", gotLines)
	}

	// parseWorktreePorcelain.
	rawPorcelain := strings.Join([]string{
		"orphan line ignored",
		"worktree ",
		"HEAD deadbeef",
		"",
		"worktree /repo/main",
		"HEAD 1111111",
		"branch refs/heads/main",
		"",
		"worktree /repo/wt1",
		"HEAD 2222222",
		"detached",
		"locked reason here",
		"prunable gitdir file points to non-existent location",
	}, "\r\n")
	parsed := parseWorktreePorcelain(rawPorcelain)
	if len(parsed) != 2 {
		t.Fatalf("expected 2 parsed worktrees, got %d: %+v", len(parsed), parsed)
	}
	if parsed[0].Path != "/repo/main" || parsed[0].Branch != "main" || parsed[0].HeadSHA != "1111111" {
		t.Errorf("unexpected parsed[0]: %+v", parsed[0])
	}
	if parsed[1].Path != "/repo/wt1" || !parsed[1].IsDetached || !parsed[1].Locked || !parsed[1].Prunable {
		t.Errorf("unexpected parsed[1]: %+v", parsed[1])
	}

	// sanitizeID.
	for in, want := range map[string]string{
		"":         "global",
		"   ":      "global",
		"id_rsa":   "global",
		"ws/1 a":   "ws_1_a",
		"---ws-42": "ws-42",
	} {
		if got := sanitizeID(in); got != want {
			t.Errorf("sanitizeID(%q) = %q, want %q", in, got, want)
		}
	}

	// sanitizeSlug valid edge cases and rejections.
	longSlug, err := sanitizeSlug(strings.Repeat("ab", 50))
	if err != nil || len(longSlug) != maxSlugLength {
		t.Errorf("expected truncated slug len=%d, got len=%d err=%v", maxSlugLength, len(longSlug), err)
	}
	collapsed, err := sanitizeSlug("My___Feature   Name---")
	if err != nil || collapsed != "my-feature-name" {
		t.Errorf("expected 'my-feature-name', got %q err=%v", collapsed, err)
	}
	for _, bad := range []string{"", "   ", ".hidden", "-dash", "a/b", `a\b`, "a..b", "a~1", "a^1", "feat@1", "___", "id_rsa"} {
		if _, err := sanitizeSlug(bad); err == nil {
			t.Errorf("expected sanitizeSlug(%q) to fail", bad)
		}
	}

	// normalizeMergeStrategy.
	for in, want := range map[string]string{
		"":        "no-ff",
		"no-ff":   "no-ff",
		"MERGE":   "no-ff",
		"squash":  "squash",
		"ff":      "ff-only",
		"ff-only": "ff-only",
	} {
		got, err := normalizeMergeStrategy(in)
		if err != nil || got != want {
			t.Errorf("normalizeMergeStrategy(%q) = (%q, %v), want %q", in, got, err, want)
		}
	}
	if _, err := normalizeMergeStrategy("octopus"); err == nil {
		t.Errorf("expected normalizeMergeStrategy(octopus) to fail")
	}

	// validateGitRef / validateBranchName / hasRefShellMeta / hasShellMeta.
	for _, badRef := range []string{
		"",
		"   ",
		".env",
		"/leading",
		".leading",
		"trailing/",
		"trailing.",
		"branch.lock",
		"branch.LOCK",
		"a//b",
		"a/.b",
		"a@{0}",
		"a\nb",
		"a\x7fb",
		"has space",
		"feat@1",
		"a/.git/b",
	} {
		if _, err := validateGitRef(badRef, "Git-Ref"); err == nil {
			t.Errorf("expected validateGitRef(%q) to fail", badRef)
		}
	}
	if !hasRefShellMeta("a\x01b") || !hasRefShellMeta("a:b") || hasRefShellMeta("feature/ok-1") {
		t.Errorf("unexpected hasRefShellMeta results")
	}
	if !hasShellMeta("a~1") || !hasShellMeta("a^1") || hasShellMeta("ok-1") {
		t.Errorf("unexpected hasShellMeta results")
	}

	// isProtectedDataDir and isProtectedPath.
	for p, want := range map[string]bool{
		"":                     false,
		".zenit-ops":           false,
		"/tmp/data/.zenit-ops": false,
		"/tmp/.ssh/.zenit-ops": true,
		"/tmp/data/.git":       true,
		"/tmp/data/normal":     false,
	} {
		if got := isProtectedDataDir(p); got != want {
			t.Errorf("isProtectedDataDir(%q) = %v, want %v", p, got, want)
		}
	}
	for p, want := range map[string]bool{
		"":                                      false,
		"/home/u/.zenit-ops/worktrees":          false,
		"/home/u/.zenit-ops/worktrees/":         false,
		"/home/u/.zenit-ops/worktrees/ws1/slug": false,
		"/home/u/.zenit-ops/worktrees/ws1/.git": true,
		"/home/u/.zenit-ops/worktrees/ws1/.env": true,
		"/home/u/.git/.zenit-ops/worktrees":     true,
		"/home/u/.git/.zenit-ops/worktrees/ws1": true,
	} {
		if got := isProtectedPath(p); got != want {
			t.Errorf("isProtectedPath(%q) = %v, want %v", p, got, want)
		}
	}

	// canonicalPath with nonexistent nested path and isSubpath boundaries.
	tmp := t.TempDir()
	nested := filepath.Join(tmp, "does", "not", "exist")
	canonNested := canonicalPath(nested)
	if !isSubpath(tmp, canonNested) {
		t.Errorf("expected %q to be subpath of %q", canonNested, tmp)
	}
	if isSubpath(tmp, tmp) {
		t.Errorf("expected directory not to be subpath of itself")
	}
	if isSubpath(filepath.Join(tmp, "a"), filepath.Join(tmp, "b")) {
		t.Errorf("expected sibling not to be subpath")
	}

	// detectWorktreeBaseBranch and isMainWorktreePath.
	if got := detectWorktreeBaseBranch(ctx, tmp, "main"); got != "" {
		t.Errorf("expected empty base branch for non-git dir, got %q", got)
	}
	repo := initTestRepo(t)
	if got := detectWorktreeBaseBranch(ctx, repo, "main"); got != "" {
		t.Errorf("expected empty base branch for main worktree, got %q", got)
	}
	if !isMainWorktreePath(ctx, repo, canonicalPath(repo)) {
		t.Errorf("expected repo root to be recognized as main worktree")
	}
	if isMainWorktreePath(ctx, repo, canonicalPath(tmp)) {
		t.Errorf("expected unrelated temp dir not to be recognized as main worktree")
	}
	// Detached main worktree returns empty base branch for linked worktrees.
	wt, err := Create(ctx, t.TempDir(), "ws-base", repo, CreateRequest{Name: "from-main"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	runTestGit(t, repo, "checkout", "--detach", "HEAD")
	if got := detectWorktreeBaseBranch(ctx, wt.Path, wt.Branch); got != "" {
		t.Errorf("expected empty base branch when main is detached, got %q", got)
	}

	// cleanupSquashMsg removes an existing SQUASH_MSG file.
	squashMsgPath := filepath.Join(repo, ".git", "SQUASH_MSG")
	if err := os.WriteFile(squashMsgPath, []byte("squashed"), 0o644); err != nil {
		t.Fatalf("write SQUASH_MSG: %v", err)
	}
	cleanupSquashMsg(ctx, repo)
	if _, err := os.Stat(squashMsgPath); !os.IsNotExist(err) {
		t.Errorf("expected SQUASH_MSG to be removed, stat err=%v", err)
	}

	// resolveRepoRoot error paths.
	if _, err := resolveRepoRoot(ctx, ""); err == nil {
		t.Errorf("expected error for empty repoPath")
	}
	if _, err := resolveRepoRoot(ctx, "-bad"); err == nil {
		t.Errorf("expected error for leading dash repoPath")
	}
	if _, err := resolveRepoRoot(ctx, filepath.Join(repo, ".git")); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for .git, got %v", err)
	}
	if _, err := resolveRepoRoot(ctx, filepath.Join(tmp, "missing-repo")); err == nil {
		t.Errorf("expected error for missing repoPath")
	}
	regularFile := filepath.Join(tmp, "plain.txt")
	if err := os.WriteFile(regularFile, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write plain.txt: %v", err)
	}
	if _, err := resolveRepoRoot(ctx, regularFile); err == nil {
		t.Errorf("expected error for regular file repoPath")
	}
	symGit := makeSymlink(t, filepath.Join(repo, ".git"), filepath.Join(tmp, "sym-git"))
	if _, err := resolveRepoRoot(ctx, symGit); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git, got %v", err)
	}

	// truncateUTF8 preserves valid UTF-8.
	s := truncateUTF8("hello äöü world", 8)
	if !utf8.ValidString(s) || len(s) > 8 {
		t.Errorf("truncateUTF8 produced invalid or oversized output: %q (len=%d)", s, len(s))
	}
}

func TestConcurrentWorktreeLookups(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	wtClean, err := Create(ctx, dataDir, "ws-conc", repo, CreateRequest{Name: "clean-wt"})
	if err != nil {
		t.Fatalf("Create clean-wt failed: %v", err)
	}
	wtDirty, err := Create(ctx, dataDir, "ws-conc", repo, CreateRequest{Name: "dirty-wt"})
	if err != nil {
		t.Fatalf("Create dirty-wt failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtDirty.Path, "README.md"), []byte("concurrent dirty edit\n"), 0o644); err != nil {
		t.Fatalf("modify README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtDirty.Path, "new.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatalf("write new.txt: %v", err)
	}
	if err := LockWorktree(ctx, repo, wtClean.Path, "concurrent lock"); err != nil {
		t.Fatalf("LockWorktree failed: %v", err)
	}

	const workers = 10
	const iterations = 4
	errCh := make(chan error, workers*iterations*4)
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				listed, listErr := List(ctx, dataDir, "ws-conc", repo)
				if listErr != nil {
					errCh <- listErr
					return
				}
				if len(listed.Worktrees) != 3 || listed.Managed != 2 || listed.Dirty != 1 {
					errCh <- errors.New("unexpected worktree counts during concurrent List")
					return
				}

				if (id+j)%2 == 0 {
					diff, diffErr := Diff(ctx, wtDirty.Path, 2048)
					if diffErr != nil {
						errCh <- diffErr
						return
					}
					if diff.BaseBranch != "main" || len(diff.ChangedFiles) < 2 {
						errCh <- errors.New("unexpected Diff result during concurrent lookup")
						return
					}
				} else {
					if !isMainWorktreePath(ctx, repo, canonicalPath(repo)) {
						errCh <- errors.New("expected main worktree during concurrent lookup")
						return
					}
					if got := detectWorktreeBaseBranch(ctx, wtClean.Path, wtClean.Branch); got != "main" {
						errCh <- errors.New("expected base branch 'main' during concurrent lookup")
						return
					}
				}
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent lookup error: %v", err)
	}
}
