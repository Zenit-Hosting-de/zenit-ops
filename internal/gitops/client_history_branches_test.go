package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func hbGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return hbGitWithEnv(t, dir, nil, args...)
}

func hbGitWithEnv(t *testing.T, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
		"GIT_AUTHOR_NAME=Zenit Tester",
		"GIT_AUTHOR_EMAIL=tester@zenit.local",
		"GIT_COMMITTER_NAME=Zenit Tester",
		"GIT_COMMITTER_EMAIL=tester@zenit.local",
	)
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func hbInitTestRepo(t *testing.T) string {
	t.Helper()
	// Keep the machine's git config (e.g. url.insteadOf rewrites) out of the tests.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	dir := t.TempDir()
	hbGit(t, dir, "init", "-b", "main")
	hbGit(t, dir, "config", "user.name", "Zenit Tester")
	hbGit(t, dir, "config", "user.email", "tester@zenit.local")
	hbGit(t, dir, "config", "commit.gpgsign", "false")
	return dir
}

func hbWriteFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestHBCommitLogEmptyAndFilters(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	// Unborn repo must return empty non-nil slice with nil error.
	emptyLog, err := CommitLog(ctx, dir, "", "", "", "", 0, 0)
	if err != nil {
		t.Fatalf("CommitLog on unborn repo failed: %v", err)
	}
	if emptyLog == nil || len(emptyLog) != 0 {
		t.Fatalf("expected empty non-nil slice on unborn repo, got %#v", emptyLog)
	}

	// Commit 1 (Alice)
	hbWriteFile(t, dir, "README.md", "# Zenit Ops\n")
	hbGit(t, dir, "add", "README.md")
	hbGitWithEnv(t, dir, []string{
		"GIT_AUTHOR_NAME=Alice Admin",
		"GIT_AUTHOR_EMAIL=alice@zenit.local",
	}, "commit", "-m", "init: bootstrap repository\n\nDetailed body line 1.\nDetailed body line 2.")

	// Commit 2 (Bob)
	hbWriteFile(t, dir, "app.go", "package main\nfunc main() {}\n")
	hbGit(t, dir, "add", "app.go")
	hbGitWithEnv(t, dir, []string{
		"GIT_AUTHOR_NAME=Bob Builder",
		"GIT_AUTHOR_EMAIL=bob@zenit.local",
	}, "commit", "-m", "feat: add AuthService login handler")
	hbGit(t, dir, "tag", "v0.1.0")

	// Commit 3 on feature branch
	hbGit(t, dir, "checkout", "-b", "feat/metrics")
	hbWriteFile(t, dir, "metrics.go", "package main\nfunc Metric() int { return 1 }\n")
	hbGit(t, dir, "add", "metrics.go")
	hbGit(t, dir, "commit", "-m", "feat: export prometheus metrics")
	hbGit(t, dir, "checkout", "main")

	// Main has 2 commits
	mainLog, err := CommitLog(ctx, dir, "", "main", "", "", 50, 0)
	if err != nil {
		t.Fatalf("CommitLog(main) failed: %v", err)
	}
	if len(mainLog) != 2 {
		t.Fatalf("expected 2 commits on main, got %d", len(mainLog))
	}
	if mainLog[0].Subject != "feat: add AuthService login handler" || mainLog[0].Author != "Bob Builder" || mainLog[0].Email != "bob@zenit.local" {
		t.Fatalf("unexpected head commit metadata: %+v", mainLog[0])
	}
	if len(mainLog[0].Parents) != 1 || mainLog[0].Hash == "" || mainLog[0].Short == "" || mainLog[0].Date == "" || mainLog[0].RelativeDate == "" {
		t.Fatalf("incomplete commit fields: %+v", mainLog[0])
	}
	if len(mainLog[0].Refs) == 0 {
		t.Fatalf("expected refs (HEAD -> main, tag: v0.1.0), got empty refs")
	}
	if !strings.Contains(mainLog[1].Body, "Detailed body line 1.") || !strings.Contains(mainLog[1].Body, "Detailed body line 2.") {
		t.Fatalf("expected multiline body preserved, got %q", mainLog[1].Body)
	}

	// Branch filter sees feature branch commit
	featLog, err := CommitLog(ctx, dir, "", "feat/metrics", "", "", 50, 0)
	if err != nil {
		t.Fatalf("CommitLog(feat/metrics) failed: %v", err)
	}
	if len(featLog) != 3 || featLog[0].Subject != "feat: export prometheus metrics" {
		t.Fatalf("unexpected feature branch log: %+v", featLog)
	}

	// Pagination (limit & skip)
	page, err := CommitLog(ctx, dir, "", "feat/metrics", "", "", 1, 1)
	if err != nil {
		t.Fatalf("CommitLog pagination failed: %v", err)
	}
	if len(page) != 1 || page[0].Hash != mainLog[0].Hash {
		t.Fatalf("expected 2nd commit via skip=1 limit=1, got %+v", page)
	}

	// Case-insensitive query search
	searched, err := CommitLog(ctx, dir, "authservice", "main", "", "", 10, 0)
	if err != nil {
		t.Fatalf("CommitLog query failed: %v", err)
	}
	if len(searched) != 1 || searched[0].Hash != mainLog[0].Hash {
		t.Fatalf("expected query match for authservice, got %+v", searched)
	}

	// Author filter
	byAlice, err := CommitLog(ctx, dir, "", "main", "Alice", "", 10, 0)
	if err != nil {
		t.Fatalf("CommitLog author filter failed: %v", err)
	}
	if len(byAlice) != 1 || byAlice[0].Author != "Alice Admin" {
		t.Fatalf("expected Alice commit only, got %+v", byAlice)
	}

	// File path filter
	byFile, err := CommitLog(ctx, dir, "", "main", "", "app.go", 10, 0)
	if err != nil {
		t.Fatalf("CommitLog file filter failed: %v", err)
	}
	if len(byFile) != 1 || byFile[0].Hash != mainLog[0].Hash {
		t.Fatalf("expected only commit touching app.go, got %+v", byFile)
	}
}

func TestHBCommitDetailsAndUTF8Truncation(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	hbWriteFile(t, dir, "old_name.txt", "line1\nline2\nline3\n")
	hbWriteFile(t, dir, "keep.txt", "alpha\nbeta\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "initial commit")
	rootSHA := hbGit(t, dir, "rev-parse", "HEAD")

	// Root commit details
	rootDetail, err := CommitDetails(ctx, dir, rootSHA)
	if err != nil {
		t.Fatalf("CommitDetails(root) failed: %v", err)
	}
	if rootDetail.Commit.Hash != rootSHA {
		t.Fatalf("expected hash %s, got %s", rootSHA, rootDetail.Commit.Hash)
	}
	if len(rootDetail.Files) != 2 {
		t.Fatalf("expected 2 added files in root commit, got %+v", rootDetail.Files)
	}
	if !strings.Contains(rootDetail.Diff, "+alpha") {
		t.Fatalf("expected unified diff to contain +alpha, got:\n%s", rootDetail.Diff)
	}

	// Rename + modify commit
	hbGit(t, dir, "mv", "old_name.txt", "new_name.txt")
	hbWriteFile(t, dir, "keep.txt", "alpha\nbeta-updated\ngamma\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "rename and update")
	secondSHA := hbGit(t, dir, "rev-parse", "HEAD")

	secondDetail, err := CommitDetails(ctx, dir, secondSHA)
	if err != nil {
		t.Fatalf("CommitDetails(second) failed: %v", err)
	}
	foundRename := false
	foundModify := false
	for _, f := range secondDetail.Files {
		if f.Status == "R" && f.OldPath == "old_name.txt" && f.Path == "new_name.txt" {
			foundRename = true
		}
		if f.Status == "M" && f.Path == "keep.txt" && f.Additions == 2 && f.Deletions == 1 {
			foundModify = true
		}
	}
	if !foundRename {
		t.Fatalf("expected rename entry old_name.txt -> new_name.txt, got %+v", secondDetail.Files)
	}
	if !foundModify {
		t.Fatalf("expected modify entry keep.txt (+2/-1), got %+v", secondDetail.Files)
	}
	if !strings.Contains(secondDetail.Diff, "+beta-updated") {
		t.Fatalf("expected diff to contain +beta-updated, got:\n%s", secondDetail.Diff)
	}

	// UTF-8 safe truncation check
	multibyte := strings.Repeat("äöü🚀€", 200)
	truncated := hbTruncateUTF8(multibyte, 64, "\n... [truncated]")
	if len(truncated) > 64 {
		t.Fatalf("expected len <= 64, got %d", len(truncated))
	}
	if !utf8.ValidString(truncated) {
		t.Fatalf("truncated output is not valid UTF-8")
	}
}

func TestHBCherryPickRevertAndReset(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	hbWriteFile(t, dir, "base.txt", "base\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "base commit")
	baseSHA := hbGit(t, dir, "rev-parse", "HEAD")

	// Create commit on side branch
	hbGit(t, dir, "checkout", "-b", "side")
	hbWriteFile(t, dir, "feature.txt", "hello cherry-pick\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "side feature")
	sideSHA := hbGit(t, dir, "rev-parse", "HEAD")

	// Cherry-pick onto main
	hbGit(t, dir, "checkout", "main")
	cpRes, err := CherryPick(ctx, dir, sideSHA)
	if err != nil || !cpRes.Success {
		t.Fatalf("CherryPick failed: res=%+v err=%v", cpRes, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "feature.txt")); err != nil {
		t.Fatalf("expected feature.txt after cherry-pick: %v", err)
	}
	pickedSHA := hbGit(t, dir, "rev-parse", "HEAD")

	// Revert the cherry-picked commit
	revRes, err := RevertCommit(ctx, dir, pickedSHA)
	if err != nil || !revRes.Success {
		t.Fatalf("RevertCommit failed: res=%+v err=%v", revRes, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "feature.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected feature.txt to be removed after revert")
	}

	// Reset soft to pickedSHA (feature.txt removal stays staged)
	softRes, err := ResetTo(ctx, dir, pickedSHA, "soft")
	if err != nil || !softRes.Success {
		t.Fatalf("ResetTo(soft) failed: res=%+v err=%v", softRes, err)
	}
	if cur := hbGit(t, dir, "rev-parse", "HEAD"); cur != pickedSHA {
		t.Fatalf("expected HEAD=%s after soft reset, got %s", pickedSHA, cur)
	}

	// Reset mixed to baseSHA
	mixedRes, err := ResetTo(ctx, dir, baseSHA, "mixed")
	if err != nil || !mixedRes.Success {
		t.Fatalf("ResetTo(mixed) failed: res=%+v err=%v", mixedRes, err)
	}
	if cur := hbGit(t, dir, "rev-parse", "HEAD"); cur != baseSHA {
		t.Fatalf("expected HEAD=%s after mixed reset, got %s", baseSHA, cur)
	}

	// Dirty file then hard reset to baseSHA
	hbWriteFile(t, dir, "base.txt", "dirty modification\n")
	hardRes, err := ResetTo(ctx, dir, baseSHA, "hard")
	if err != nil || !hardRes.Success {
		t.Fatalf("ResetTo(hard) failed: res=%+v err=%v", hardRes, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "base.txt"))
	if string(data) != "base\n" {
		t.Fatalf("expected base.txt restored after hard reset, got %q", string(data))
	}
}

func TestHBBranchesListRenameDeleteMergeRebaseAndConflictControl(t *testing.T) {
	ctx := context.Background()
	bareDir := t.TempDir()
	hbGit(t, bareDir, "init", "--bare", "-b", "main")

	dir := hbInitTestRepo(t)
	hbWriteFile(t, dir, "shared.txt", "v1\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "initial")

	if res, err := AddRemote(ctx, dir, "origin", bareDir); err != nil || !res.Success {
		t.Fatalf("AddRemote failed: %+v %v", res, err)
	}
	hbGit(t, dir, "push", "-u", "origin", "main")
	hbGit(t, dir, "remote", "set-head", "origin", "main")

	// Create local feature branch ahead of origin/main
	hbGit(t, dir, "checkout", "-b", "feat/old")
	hbWriteFile(t, dir, "extra.txt", "extra\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "feat work")
	hbGit(t, dir, "checkout", "main")

	// ListAllBranches should include main (current), feat/old, origin/main, and ignore origin/HEAD
	branches, err := ListAllBranches(ctx, dir)
	if err != nil {
		t.Fatalf("ListAllBranches failed: %v", err)
	}
	var sawMain, sawFeat, sawRemoteMain bool
	for _, b := range branches {
		if strings.HasSuffix(b.FullRef, "/HEAD") {
			t.Fatalf("symbolic HEAD ref leaked into ListAllBranches: %+v", b)
		}
		if b.Name == "main" && !b.Remote && b.Current && b.Upstream == "origin/main" {
			sawMain = true
		}
		if b.Name == "feat/old" && !b.Remote && !b.Current {
			sawFeat = true
		}
		if b.Name == "origin/main" && b.Remote && !b.Current {
			sawRemoteMain = true
		}
	}
	if !sawMain || !sawFeat || !sawRemoteMain {
		t.Fatalf("missing expected branches (main=%v feat=%v origin/main=%v) in %+v", sawMain, sawFeat, sawRemoteMain, branches)
	}

	// RenameBranch
	if res, err := RenameBranch(ctx, dir, "feat/old", "feat/new"); err != nil || !res.Success {
		t.Fatalf("RenameBranch failed: %+v %v", res, err)
	}

	// Safe DeleteBranch should fail on unmerged feat/new
	if res, err := DeleteBranch(ctx, dir, "feat/new", false); err == nil || res.Success {
		t.Fatalf("expected safe DeleteBranch on unmerged branch to fail, got res=%+v", res)
	}

	// MergeBranch (--no-ff) creates 2-parent merge commit
	if res, err := MergeBranch(ctx, dir, "feat/new", true, false); err != nil || !res.Success {
		t.Fatalf("MergeBranch(--no-ff) failed: %+v %v", res, err)
	}
	logAfterMerge, err := CommitLog(ctx, dir, "", "main", "", "", 1, 0)
	if err != nil || len(logAfterMerge) != 1 || len(logAfterMerge[0].Parents) != 2 {
		t.Fatalf("expected 2-parent merge commit, got %+v err=%v", logAfterMerge, err)
	}

	// Now safe DeleteBranch succeeds on merged feat/new
	if res, err := DeleteBranch(ctx, dir, "feat/new", false); err != nil || !res.Success {
		t.Fatalf("DeleteBranch(safe) on merged branch failed: %+v %v", res, err)
	}

	// Squash merge test
	hbGit(t, dir, "checkout", "-b", "feat/squash")
	hbWriteFile(t, dir, "squashed.txt", "squashed\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "squash commit 1")
	hbGit(t, dir, "checkout", "main")
	if res, err := MergeBranch(ctx, dir, "feat/squash", false, true); err != nil || !res.Success {
		t.Fatalf("MergeBranch(--squash) failed: %+v %v", res, err)
	}
	hbGit(t, dir, "commit", "-m", "squashed feat/squash")
	if res, err := DeleteBranch(ctx, dir, "feat/squash", true); err != nil || !res.Success {
		t.Fatalf("DeleteBranch(force) failed: %+v %v", res, err)
	}

	// Clean RebaseBranch test
	hbGit(t, dir, "checkout", "-b", "feat/rebase-clean")
	hbWriteFile(t, dir, "rebase_only.txt", "from rebase branch\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "rebase branch change")
	hbGit(t, dir, "checkout", "main")
	hbWriteFile(t, dir, "main_only.txt", "from main\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "main advance")
	hbGit(t, dir, "checkout", "feat/rebase-clean")
	if res, err := RebaseBranch(ctx, dir, "main"); err != nil || !res.Success {
		t.Fatalf("RebaseBranch clean failed: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main_only.txt")); err != nil {
		t.Fatalf("expected main_only.txt after rebase onto main: %v", err)
	}

	// Conflict -> Abort (rebase) and Conflict -> Resolve -> Continue (merge)
	hbGit(t, dir, "checkout", "main")
	hbGit(t, dir, "checkout", "-b", "feat/conflict")
	hbWriteFile(t, dir, "shared.txt", "conflict-from-feature\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "feature edit shared.txt")

	hbGit(t, dir, "checkout", "main")
	hbWriteFile(t, dir, "shared.txt", "conflict-from-main\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "main edit shared.txt")

	// Rebase conflict -> abort
	hbGit(t, dir, "checkout", "feat/conflict")
	if res, err := RebaseBranch(ctx, dir, "main"); err == nil || res.Success {
		t.Fatalf("expected RebaseBranch conflict error, got res=%+v", res)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "rebase", "abort"); err != nil || !res.Success {
		t.Fatalf("ContinueOrAbortOp(rebase, abort) failed: %+v %v", res, err)
	}

	// Merge conflict -> abort, then conflict again -> resolve -> continue non-interactively
	hbGit(t, dir, "checkout", "main")
	if res, err := MergeBranch(ctx, dir, "feat/conflict", false, false); err == nil || res.Success {
		t.Fatalf("expected MergeBranch conflict error, got res=%+v", res)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "merge", "abort"); err != nil || !res.Success {
		t.Fatalf("ContinueOrAbortOp(merge, abort) failed: %+v %v", res, err)
	}

	if res, err := MergeBranch(ctx, dir, "feat/conflict", false, false); err == nil || res.Success {
		t.Fatalf("expected second MergeBranch conflict error, got res=%+v", res)
	}
	hbWriteFile(t, dir, "shared.txt", "resolved-content\n")
	hbGit(t, dir, "add", "shared.txt")
	if res, err := ContinueOrAbortOp(ctx, dir, "merge", "continue"); err != nil || !res.Success {
		t.Fatalf("ContinueOrAbortOp(merge, continue) failed: %+v %v", res, err)
	}
}

func TestHBStashLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	hbWriteFile(t, dir, "notes.txt", "original\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "init notes")

	// Empty stash list
	stashes, err := ListStashes(ctx, dir)
	if err != nil || stashes == nil || len(stashes) != 0 {
		t.Fatalf("expected empty non-nil stash list, got %#v err=%v", stashes, err)
	}

	// Modify tracked file + add untracked file and create stash
	hbWriteFile(t, dir, "notes.txt", "stashed-change\n")
	hbWriteFile(t, dir, "untracked.txt", "temp file\n")
	res, err := CreateStash(ctx, dir, "save wip work", true, false)
	if err != nil || !res.Success {
		t.Fatalf("CreateStash failed: %+v %v", res, err)
	}

	// Verify working tree clean and untracked file stashed
	if _, err := os.Stat(filepath.Join(dir, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked.txt to be included in stash")
	}

	// ListStashes
	stashes, err = ListStashes(ctx, dir)
	if err != nil {
		t.Fatalf("ListStashes failed: %v", err)
	}
	if len(stashes) != 1 || stashes[0].Ref != "stash@{0}" || stashes[0].Index != 0 || stashes[0].Branch != "main" || !strings.Contains(stashes[0].Message, "save wip work") || stashes[0].Date == "" {
		t.Fatalf("unexpected stash entry: %+v", stashes)
	}

	// StashDiff
	diff, err := StashDiff(ctx, dir, "stash@{0}")
	if err != nil {
		t.Fatalf("StashDiff failed: %v", err)
	}
	if !strings.Contains(diff, "+stashed-change") {
		t.Fatalf("expected stash diff to contain +stashed-change, got:\n%s", diff)
	}

	// ApplyStash (keep in stack)
	if res, err := ApplyStash(ctx, dir, "stash@{0}", false); err != nil || !res.Success {
		t.Fatalf("ApplyStash(apply) failed: %+v %v", res, err)
	}
	if stashes, _ = ListStashes(ctx, dir); len(stashes) != 1 {
		t.Fatalf("expected stash to remain after apply, got %+v", stashes)
	}

	// Reset and ApplyStash(pop)
	hbGit(t, dir, "checkout", "--", "notes.txt")
	_ = os.Remove(filepath.Join(dir, "untracked.txt"))
	if res, err := ApplyStash(ctx, dir, "stash@{0}", true); err != nil || !res.Success {
		t.Fatalf("ApplyStash(pop) failed: %+v %v", res, err)
	}
	if stashes, _ = ListStashes(ctx, dir); len(stashes) != 0 {
		t.Fatalf("expected empty stash list after pop, got %+v", stashes)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "notes.txt")); string(data) != "stashed-change\n" {
		t.Fatalf("expected restored notes.txt after pop, got %q", string(data))
	}

	// CreateStash with keepIndex + DropStash
	hbGit(t, dir, "add", "notes.txt")
	hbWriteFile(t, dir, "notes.txt", "unstaged-after-index\n")
	if res, err := CreateStash(ctx, dir, "drop me", false, true); err != nil || !res.Success {
		t.Fatalf("CreateStash(keepIndex) failed: %+v %v", res, err)
	}
	if res, err := DropStash(ctx, dir, "stash@{0}"); err != nil || !res.Success {
		t.Fatalf("DropStash failed: %+v %v", res, err)
	}
	if stashes, _ = ListStashes(ctx, dir); len(stashes) != 0 {
		t.Fatalf("expected empty stash list after drop, got %+v", stashes)
	}
}

func TestHBRemotesCRUD(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	remotes, err := ListRemotes(ctx, dir)
	if err != nil || remotes == nil || len(remotes) != 0 {
		t.Fatalf("expected empty non-nil remotes, got %#v err=%v", remotes, err)
	}

	if res, err := AddRemote(ctx, dir, "origin", "https://github.com/acme-org/demo.git"); err != nil || !res.Success {
		t.Fatalf("AddRemote(origin) failed: %+v %v", res, err)
	}
	if res, err := AddRemote(ctx, dir, "upstream", "git@github.com:acme-org/upstream.git"); err != nil || !res.Success {
		t.Fatalf("AddRemote(upstream) failed: %+v %v", res, err)
	}

	remotes, err = ListRemotes(ctx, dir)
	if err != nil {
		t.Fatalf("ListRemotes failed: %v", err)
	}
	if len(remotes) != 2 {
		t.Fatalf("expected 2 remotes, got %+v", remotes)
	}
	byName := map[string]RemoteEntry{}
	for _, r := range remotes {
		byName[r.Name] = r
	}
	if byName["origin"].FetchURL != "https://github.com/acme-org/demo.git" || byName["origin"].PushURL != "https://github.com/acme-org/demo.git" {
		t.Fatalf("unexpected origin remote: %+v", byName["origin"])
	}
	if byName["upstream"].FetchURL != "git@github.com:acme-org/upstream.git" {
		t.Fatalf("unexpected upstream remote: %+v", byName["upstream"])
	}

	if res, err := SetRemoteURL(ctx, dir, "origin", "https://github.com/acme-org/demo-v2.git"); err != nil || !res.Success {
		t.Fatalf("SetRemoteURL failed: %+v %v", res, err)
	}
	remotes, err = ListRemotes(ctx, dir)
	if err != nil {
		t.Fatalf("ListRemotes after set-url failed: %v", err)
	}
	for _, r := range remotes {
		if r.Name == "origin" && r.FetchURL != "https://github.com/acme-org/demo-v2.git" {
			t.Fatalf("expected updated origin URL, got %+v", r)
		}
	}

	if res, err := RemoveRemote(ctx, dir, "upstream"); err != nil || !res.Success {
		t.Fatalf("RemoveRemote failed: %+v %v", res, err)
	}
	remotes, err = ListRemotes(ctx, dir)
	if err != nil || len(remotes) != 1 || remotes[0].Name != "origin" {
		t.Fatalf("expected only origin after removing upstream, got %+v err=%v", remotes, err)
	}
}

func TestHBSubmodulesAndDeleteTag(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)
	hbWriteFile(t, dir, "README.md", "ok\n")
	hbGit(t, dir, "add", "-A")
	hbGit(t, dir, "commit", "-m", "init")

	// ListSubmodules and UpdateSubmodules on repo with no submodules
	subs, err := ListSubmodules(ctx, dir)
	if err != nil || subs == nil || len(subs) != 0 {
		t.Fatalf("expected empty non-nil submodules, got %#v err=%v", subs, err)
	}
	if res, err := UpdateSubmodules(ctx, dir); err != nil || !res.Success {
		t.Fatalf("UpdateSubmodules failed: %+v %v", res, err)
	}

	// Submodule line parser coverage for all 4 status prefixes
	cases := []struct {
		line       string
		wantStatus string
		wantPath   string
		wantDesc   string
	}{
		{" 0123456789abcdef0123456789abcdef01234567 libs/ui (v1.2.3)", "clean", "libs/ui", "v1.2.3"},
		{"-0123456789abcdef0123456789abcdef01234567 libs/core", "uninitialized", "libs/core", ""},
		{"+0123456789abcdef0123456789abcdef01234567 libs/sdk (heads/main)", "modified", "libs/sdk", "heads/main"},
		{"U0123456789abcdef0123456789abcdef01234567 libs/conflict", "conflict", "libs/conflict", ""},
	}
	for _, tc := range cases {
		got, ok := hbParseSubmoduleLine(tc.line)
		if !ok || got.Status != tc.wantStatus || got.Path != tc.wantPath || got.Desc != tc.wantDesc {
			t.Fatalf("hbParseSubmoduleLine(%q) = (%+v, %v), want status=%s path=%s desc=%s",
				tc.line, got, ok, tc.wantStatus, tc.wantPath, tc.wantDesc)
		}
	}

	// Tag create + DeleteTag
	hbGit(t, dir, "tag", "v1.0.0")
	tags, err := ListTags(ctx, dir)
	if err != nil || len(tags) != 1 || tags[0] != "v1.0.0" {
		t.Fatalf("expected tag v1.0.0, got %+v err=%v", tags, err)
	}
	if res, err := DeleteTag(ctx, dir, "v1.0.0"); err != nil || !res.Success {
		t.Fatalf("DeleteTag failed: %+v %v", res, err)
	}
	tags, err = ListTags(ctx, dir)
	if err != nil || len(tags) != 0 {
		t.Fatalf("expected 0 tags after delete, got %+v err=%v", tags, err)
	}
}

func TestHBInputValidationSecurityGuards(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	// CommitLog injection guards
	if _, err := CommitLog(ctx, dir, "--exec=id", "", "", "", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject leading '-' query")
	}
	if _, err := CommitLog(ctx, dir, "", "--all", "", "", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject leading '-' branch")
	}
	if _, err := CommitLog(ctx, dir, "", "", "--grep=x", "", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject leading '-' author")
	}
	if _, err := CommitLog(ctx, dir, "", "", "", "-p", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject leading '-' filePath")
	}
	if _, err := CommitLog(ctx, dir, "", "", "", "../etc/passwd", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject path traversal filePath")
	}
	if _, err := CommitLog(ctx, dir, "", "", "", ":(top)secret", 10, 0); err == nil {
		t.Fatal("expected CommitLog to reject pathspec magic filePath")
	}

	// SHA validation guards
	for _, badSHA := range []string{"", "--help", "-p", "abc", "not-hex!", "HEAD;id"} {
		if _, err := CommitDetails(ctx, dir, badSHA); err == nil {
			t.Fatalf("CommitDetails accepted invalid sha %q", badSHA)
		}
		if _, err := CherryPick(ctx, dir, badSHA); err == nil {
			t.Fatalf("CherryPick accepted invalid sha %q", badSHA)
		}
		if _, err := RevertCommit(ctx, dir, badSHA); err == nil {
			t.Fatalf("RevertCommit accepted invalid sha %q", badSHA)
		}
	}

	// ResetTo guards
	if _, err := ResetTo(ctx, dir, "--hard", "soft"); err == nil {
		t.Fatal("ResetTo accepted leading '-' target")
	}
	if _, err := ResetTo(ctx, dir, "HEAD", "invalid"); err == nil {
		t.Fatal("ResetTo accepted invalid mode")
	}

	// Branch / merge / rebase / tag guards
	for _, badBranch := range []string{"", "-D", "--force", "a..b", "bad name", "foo@{0}", "feat.lock"} {
		if _, err := DeleteBranch(ctx, dir, badBranch, false); err == nil {
			t.Fatalf("DeleteBranch accepted invalid branch %q", badBranch)
		}
		if _, err := RenameBranch(ctx, dir, "main", badBranch); err == nil {
			t.Fatalf("RenameBranch accepted invalid newName %q", badBranch)
		}
		if _, err := MergeBranch(ctx, dir, badBranch, false, false); err == nil {
			t.Fatalf("MergeBranch accepted invalid source %q", badBranch)
		}
		if _, err := RebaseBranch(ctx, dir, badBranch); err == nil {
			t.Fatalf("RebaseBranch accepted invalid onto %q", badBranch)
		}
		if _, err := DeleteTag(ctx, dir, badBranch); err == nil {
			t.Fatalf("DeleteTag accepted invalid tag %q", badBranch)
		}
	}
	if _, err := MergeBranch(ctx, dir, "main", true, true); err == nil {
		t.Fatal("MergeBranch accepted combined noFF + squash")
	}

	// ContinueOrAbortOp guards
	if _, err := ContinueOrAbortOp(ctx, dir, "status", "abort"); err == nil {
		t.Fatal("ContinueOrAbortOp accepted invalid op")
	}
	if _, err := ContinueOrAbortOp(ctx, dir, "merge", "skip"); err == nil {
		t.Fatal("ContinueOrAbortOp accepted skip for merge")
	}
	if _, err := ContinueOrAbortOp(ctx, dir, "rebase", "invalid"); err == nil {
		t.Fatal("ContinueOrAbortOp accepted invalid action")
	}

	// Stash ref guards
	for _, badRef := range []string{"", "-p", "HEAD", "stash@{abc}", "stash@{0};rm", "stash@{-1}"} {
		if _, err := StashDiff(ctx, dir, badRef); err == nil {
			t.Fatalf("StashDiff accepted invalid ref %q", badRef)
		}
		if _, err := ApplyStash(ctx, dir, badRef, false); err == nil {
			t.Fatalf("ApplyStash accepted invalid ref %q", badRef)
		}
		if _, err := DropStash(ctx, dir, badRef); err == nil {
			t.Fatalf("DropStash accepted invalid ref %q", badRef)
		}
	}

	// Remote name & URL guards
	for _, badName := range []string{"", "-origin", "foo/bar", "a..b", "bad name"} {
		if _, err := AddRemote(ctx, dir, badName, "https://github.com/a/b.git"); err == nil {
			t.Fatalf("AddRemote accepted invalid name %q", badName)
		}
		if _, err := SetRemoteURL(ctx, dir, badName, "https://github.com/a/b.git"); err == nil {
			t.Fatalf("SetRemoteURL accepted invalid name %q", badName)
		}
		if _, err := RemoveRemote(ctx, dir, badName); err == nil {
			t.Fatalf("RemoveRemote accepted invalid name %q", badName)
		}
	}
	for _, badURL := range []string{"", "--upload-pack=sh", "ext::sh -c id", "fd::1", "javascript:alert(1)", "https://github.com/a/b\n--evil"} {
		if _, err := AddRemote(ctx, dir, "origin", badURL); err == nil {
			t.Fatalf("AddRemote accepted invalid URL %q", badURL)
		}
		if _, err := SetRemoteURL(ctx, dir, "origin", badURL); err == nil {
			t.Fatalf("SetRemoteURL accepted invalid URL %q", badURL)
		}
	}
}
