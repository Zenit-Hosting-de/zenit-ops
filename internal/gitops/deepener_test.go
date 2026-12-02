package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustGit(t, dir, "init", "-b", "main")
	mustGit(t, dir, "config", "user.name", "GitOps Test")
	mustGit(t, dir, "config", "user.email", "test@zenit-hosting.de")
	mustGit(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Test Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "README.md")
	mustGit(t, dir, "commit", "-m", "initial commit")
	return dir
}

func TestSafeGitSubcmdRedaction(t *testing.T) {
	args := []string{
		"-c", "http.extraHeader=Authorization: Basic c2VjcmV0dG9rZW4=",
		"push",
		"https://oauth2:ghp_SuperSecretToken999@github.com/acme/repo.git",
		"remote.origin.url=https://user:glpat-SecretLabToken@git.example.com/org/repo.git",
		"refs/heads/main",
	}
	got := safeGitSubcmd(args, "SuperManualSecret")
	for _, leaked := range []string{"ghp_SuperSecretToken999", "glpat-SecretLabToken", "c2VjcmV0dG9rZW4="} {
		if strings.Contains(got, leaked) {
			t.Fatalf("safeGitSubcmd leaked secret %q in output: %q", leaked, got)
		}
	}
	if !strings.Contains(got, "https://github.com/acme/repo.git") {
		t.Fatalf("expected credential-stripped github URL in output, got: %q", got)
	}
	if !strings.Contains(got, "remote.origin.url=https://git.example.com/org/repo.git") {
		t.Fatalf("expected credential-stripped gitlab URL in output, got: %q", got)
	}
	if !strings.Contains(got, "http.extraHeader=***") {
		t.Fatalf("expected redacted extraHeader in output, got: %q", got)
	}

	// Verify RunGit error message redacts both URL credentials and RedactSecrets.
	dir := initTempGitRepo(t)
	_, err := RunGit(context.Background(), RunOptions{
		Dir:           dir,
		RedactSecrets: []string{"my-explicit-secret"},
	}, "ls-remote", "https://alice:topsecretpass@127.0.0.1:1/my-explicit-secret/repo.git")
	if err == nil {
		t.Fatal("expected ls-remote to unreachable port to fail")
	}
	msg := err.Error()
	for _, leaked := range []string{"topsecretpass", "my-explicit-secret"} {
		if strings.Contains(msg, leaked) {
			t.Fatalf("RunGit error leaked secret %q: %s", leaked, msg)
		}
	}
}

func TestApplyPatchToIndexAndDiscardPatch(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	// Create a file with enough unchanged context lines between top and bottom edits
	// so `git diff -U0` yields two clean independent hunks.
	origLines := []string{
		"line 01", "line 02", "line 03", "line 04", "line 05",
		"line 06", "line 07", "line 08", "line 09", "line 10",
		"line 11", "line 12", "line 13", "line 14", "line 15",
	}
	filePath := filepath.Join(dir, "multi.txt")
	if err := os.WriteFile(filePath, []byte(strings.Join(origLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "multi.txt")
	mustGit(t, dir, "commit", "-m", "add multi.txt")

	modLines := append([]string(nil), origLines...)
	modLines[1] = "line 02 MODIFIED HUNK ONE"
	modLines[13] = "line 14 MODIFIED HUNK TWO"
	if err := os.WriteFile(filePath, []byte(strings.Join(modLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	hunk1Patch := strings.Join([]string{
		"diff --git a/multi.txt b/multi.txt",
		"--- a/multi.txt",
		"+++ b/multi.txt",
		"@@ -2 +2 @@",
		"-line 02",
		"+line 02 MODIFIED HUNK ONE",
		"",
	}, "\n")
	hunk2Patch := strings.Join([]string{
		"diff --git a/multi.txt b/multi.txt",
		"--- a/multi.txt",
		"+++ b/multi.txt",
		"@@ -14 +14 @@",
		"-line 14",
		"+line 14 MODIFIED HUNK TWO",
		"",
	}, "\n")

	// 1. Stage ONLY hunk 1.
	if err := ApplyPatchToIndex(ctx, dir, hunk1Patch, false); err != nil {
		t.Fatalf("ApplyPatchToIndex(stage hunk1) failed: %v", err)
	}
	stagedDiff, err := FileDiff(ctx, dir, "multi.txt", true)
	if err != nil {
		t.Fatalf("FileDiff staged: %v", err)
	}
	unstagedDiff, err := FileDiff(ctx, dir, "multi.txt", false)
	if err != nil {
		t.Fatalf("FileDiff unstaged: %v", err)
	}
	if !strings.Contains(stagedDiff, "MODIFIED HUNK ONE") || strings.Contains(stagedDiff, "MODIFIED HUNK TWO") {
		t.Fatalf("unexpected staged diff:\n%s", stagedDiff)
	}
	if !strings.Contains(unstagedDiff, "MODIFIED HUNK TWO") || strings.Contains(unstagedDiff, "MODIFIED HUNK ONE") {
		t.Fatalf("unexpected unstaged diff:\n%s", unstagedDiff)
	}

	// 2. Unstage hunk 1.
	if err := ApplyPatchToIndex(ctx, dir, hunk1Patch, true); err != nil {
		t.Fatalf("ApplyPatchToIndex(unstage hunk1) failed: %v", err)
	}
	stagedAfterUnstage, err := FileDiff(ctx, dir, "multi.txt", true)
	if err != nil {
		t.Fatalf("FileDiff staged after unstage: %v", err)
	}
	if strings.TrimSpace(stagedAfterUnstage) != "" {
		t.Fatalf("expected empty staged diff after unstaging hunk1, got:\n%s", stagedAfterUnstage)
	}

	// 3. Discard ONLY hunk 2 from working tree.
	if err := DiscardPatch(ctx, dir, hunk2Patch); err != nil {
		t.Fatalf("DiscardPatch(hunk2) failed: %v", err)
	}
	afterDiscardBytes, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	afterDiscard := string(afterDiscardBytes)
	if !strings.Contains(afterDiscard, "MODIFIED HUNK ONE") {
		t.Fatalf("expected hunk 1 to remain after discarding hunk 2:\n%s", afterDiscard)
	}
	if strings.Contains(afterDiscard, "MODIFIED HUNK TWO") || !strings.Contains(afterDiscard, "line 14\n") {
		t.Fatalf("expected hunk 2 to be reverted:\n%s", afterDiscard)
	}
}

func TestConflictDetailsSaveAndRebaseSwapped(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	conflictFile := filepath.Join(dir, "shared.txt")
	if err := os.WriteFile(conflictFile, []byte("base content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "shared.txt")
	mustGit(t, dir, "commit", "-m", "base shared.txt")

	mustGit(t, dir, "checkout", "-b", "feature/conflict")
	if err := os.WriteFile(conflictFile, []byte("feature content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "shared.txt")
	mustGit(t, dir, "commit", "-m", "feature edit")

	mustGit(t, dir, "checkout", "main")
	if err := os.WriteFile(conflictFile, []byte("main content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "shared.txt")
	mustGit(t, dir, "commit", "-m", "main edit")

	// Trigger merge conflict.
	_, mergeErr := MergeBranch(ctx, dir, "feature/conflict", false, false)
	if mergeErr == nil {
		t.Fatal("expected merge conflict")
	}

	detail, err := GetConflictDetails(ctx, dir, "shared.txt")
	if err != nil {
		t.Fatalf("GetConflictDetails(merge) failed: %v", err)
	}
	if detail.InProgressOp != "merge" || detail.OursTheirsSwapped {
		t.Fatalf("expected merge op with OursTheirsSwapped=false, got op=%q swapped=%v", detail.InProgressOp, detail.OursTheirsSwapped)
	}
	if !detail.HasBase || strings.TrimSpace(detail.Base) != "base content" {
		t.Fatalf("unexpected base: has=%v val=%q", detail.HasBase, detail.Base)
	}
	if !detail.HasOurs || strings.TrimSpace(detail.Ours) != "main content" {
		t.Fatalf("unexpected ours: has=%v val=%q", detail.HasOurs, detail.Ours)
	}
	if !detail.HasTheirs || strings.TrimSpace(detail.Theirs) != "feature content" {
		t.Fatalf("unexpected theirs: has=%v val=%q", detail.HasTheirs, detail.Theirs)
	}
	if detail.ConflictType != "modify/modify" || !strings.Contains(detail.Working, "<<<<<<<") {
		t.Fatalf("unexpected conflict type %q or working content %q", detail.ConflictType, detail.Working)
	}

	// Save merged resolution and stage it.
	if err := SaveConflictResolution(ctx, dir, "shared.txt", "merged both cleanly\n", true); err != nil {
		t.Fatalf("SaveConflictResolution failed: %v", err)
	}
	st := WorkingStatus(ctx, dir)
	if len(st.Conflicted) != 0 {
		t.Fatalf("expected 0 conflicted files after SaveConflictResolution(stage=true), got %+v", st.Conflicted)
	}
	if _, err := ContinueOrAbortOp(ctx, dir, "merge", "abort"); err != nil {
		t.Fatalf("abort merge failed: %v", err)
	}

	// Now trigger rebase conflict on feature/conflict onto main and verify OursTheirsSwapped=true.
	mustGit(t, dir, "checkout", "feature/conflict")
	if _, rErr := RebaseBranch(ctx, dir, "main"); rErr == nil {
		t.Fatal("expected rebase conflict")
	}
	rebaseDetail, err := GetConflictDetails(ctx, dir, "shared.txt")
	if err != nil {
		t.Fatalf("GetConflictDetails(rebase) failed: %v", err)
	}
	if rebaseDetail.InProgressOp != "rebase" || !rebaseDetail.OursTheirsSwapped {
		t.Fatalf("expected rebase op with OursTheirsSwapped=true, got op=%q swapped=%v", rebaseDetail.InProgressOp, rebaseDetail.OursTheirsSwapped)
	}
	// During rebase, :2: (ours) is the upstream target (main), :3: (theirs) is our replayed commit (feature).
	if strings.TrimSpace(rebaseDetail.Ours) != "main content" || strings.TrimSpace(rebaseDetail.Theirs) != "feature content" {
		t.Fatalf("unexpected rebase ours/theirs: ours=%q theirs=%q", rebaseDetail.Ours, rebaseDetail.Theirs)
	}

	// Abort rebase cleanly.
	if _, err := ContinueOrAbortOp(ctx, dir, "rebase", "abort"); err != nil {
		t.Fatalf("abort rebase failed: %v", err)
	}
}

func TestResolveConflictDeleteModifyFallback(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	target := filepath.Join(dir, "legacy.txt")
	if err := os.WriteFile(target, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "legacy.txt")
	mustGit(t, dir, "commit", "-m", "add legacy.txt")

	// Branch deletes legacy.txt while main modifies it -> modify/delete conflict.
	mustGit(t, dir, "checkout", "-b", "drop-legacy")
	mustGit(t, dir, "rm", "legacy.txt")
	mustGit(t, dir, "commit", "-m", "delete legacy.txt")

	mustGit(t, dir, "checkout", "main")
	if err := os.WriteFile(target, []byte("v2 modified on main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "legacy.txt")
	mustGit(t, dir, "commit", "-m", "modify legacy.txt")

	if _, err := MergeBranch(ctx, dir, "drop-legacy", false, false); err == nil {
		t.Fatal("expected modify/delete conflict")
	}

	detail, err := GetConflictDetails(ctx, dir, "legacy.txt")
	if err != nil {
		t.Fatalf("GetConflictDetails failed: %v", err)
	}
	if detail.ConflictType != "modify/delete" || !detail.HasOurs || detail.HasTheirs {
		t.Fatalf("unexpected modify/delete detail: %+v", detail)
	}

	// Resolving with "theirs" (which deleted the file) must fall back to `git rm -f`.
	res, err := ResolveConflict(ctx, dir, "legacy.txt", "theirs")
	if err != nil || !res.Success {
		t.Fatalf("ResolveConflict(theirs) on modify/delete failed: res=%+v err=%v", res, err)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Fatalf("expected legacy.txt to be deleted after resolving modify/delete with theirs")
	}
	if st := WorkingStatus(ctx, dir); len(st.Conflicted) != 0 {
		t.Fatalf("expected no conflicts remaining, got %+v", st.Conflicted)
	}
	_, _ = ContinueOrAbortOp(ctx, dir, "merge", "abort")
}

func TestDiscardFilesNewlyStagedAndConflicted(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	// 1. Newly staged file (absent from HEAD), explicit path discard.
	newFile := filepath.Join(dir, "brand_new.txt")
	if err := os.WriteFile(newFile, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "brand_new.txt")

	if _, err := DiscardFiles(ctx, dir, []string{"brand_new.txt"}, false); err != nil {
		t.Fatalf("DiscardFiles(explicit newly staged) failed: %v", err)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatalf("expected brand_new.txt to be removed from disk")
	}
	if st := WorkingStatus(ctx, dir); !st.Clean {
		t.Fatalf("expected clean working tree after discarding newly staged file, got %+v", st.Files)
	}

	// 2. Newly staged file discarded via paths=nil (discard all).
	newFile2 := filepath.Join(dir, "brand_new_2.txt")
	if err := os.WriteFile(newFile2, []byte("hello 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "brand_new_2.txt")
	if _, err := DiscardFiles(ctx, dir, nil, false); err != nil {
		t.Fatalf("DiscardFiles(all newly staged) failed: %v", err)
	}
	if _, err := os.Stat(newFile2); !os.IsNotExist(err) {
		t.Fatalf("expected brand_new_2.txt to be removed from disk")
	}

	// 3. Conflicted file discarded cleanly restores HEAD content.
	cf := filepath.Join(dir, "conflict.txt")
	_ = os.WriteFile(cf, []byte("base\n"), 0o644)
	mustGit(t, dir, "add", "conflict.txt")
	mustGit(t, dir, "commit", "-m", "add conflict.txt")

	mustGit(t, dir, "checkout", "-b", "side")
	_ = os.WriteFile(cf, []byte("side\n"), 0o644)
	mustGit(t, dir, "add", "conflict.txt")
	mustGit(t, dir, "commit", "-m", "side edit")

	mustGit(t, dir, "checkout", "main")
	_ = os.WriteFile(cf, []byte("main\n"), 0o644)
	mustGit(t, dir, "add", "conflict.txt")
	mustGit(t, dir, "commit", "-m", "main edit")

	_, _ = MergeBranch(ctx, dir, "side", false, false)
	if _, err := DiscardFiles(ctx, dir, []string{"conflict.txt"}, false); err != nil {
		t.Fatalf("DiscardFiles(conflicted) failed: %v", err)
	}
	gotBytes, err := os.ReadFile(cf)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(gotBytes)) != "main" {
		t.Fatalf("expected conflict.txt restored to HEAD ('main'), got %q", string(gotBytes))
	}
	if st := WorkingStatus(ctx, dir); len(st.Conflicted) != 0 {
		t.Fatalf("expected 0 conflicted files after DiscardFiles, got %+v", st.Conflicted)
	}
	_, _ = ContinueOrAbortOp(ctx, dir, "merge", "abort")
}

func TestBlameFileAndFileAtCommit(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	p := filepath.Join(dir, "app.go")
	if err := os.WriteFile(p, []byte("package app\n\nfunc Hello() string { return \"v1\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "app.go")
	mustGit(t, dir, "commit", "-m", "initial app.go")
	sha1 := strings.TrimSpace(mustGit(t, dir, "rev-parse", "HEAD"))

	if err := os.WriteFile(p, []byte("package app\n\nfunc Hello() string { return \"v2\" }\nfunc Bye() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "add", "app.go")
	mustGit(t, dir, "commit", "-m", "update app.go")

	lines, err := BlameFile(ctx, dir, "app.go", 10)
	if err != nil {
		t.Fatalf("BlameFile failed: %v", err)
	}
	if len(lines) != 4 {
		t.Fatalf("expected 4 blame lines, got %d: %+v", len(lines), lines)
	}
	if lines[0].LineNumber != 1 || lines[0].Hash != sha1 || lines[0].Content != "package app" {
		t.Fatalf("unexpected blame line 1: %+v", lines[0])
	}
	if lines[3].LineNumber != 4 || lines[3].Hash == sha1 || lines[3].Summary != "update app.go" {
		t.Fatalf("unexpected blame line 4: %+v", lines[3])
	}

	// Verify maxLines cap.
	capped, err := BlameFile(ctx, dir, "app.go", 2)
	if err != nil || len(capped) != 2 {
		t.Fatalf("expected 2 capped blame lines, got %d err=%v", len(capped), err)
	}

	// FileAtCommit returns historical content.
	oldContent, err := FileAtCommit(ctx, dir, sha1, "app.go")
	if err != nil {
		t.Fatalf("FileAtCommit failed: %v", err)
	}
	if !strings.Contains(oldContent, `"v1"`) || strings.Contains(oldContent, `"v2"`) {
		t.Fatalf("unexpected FileAtCommit content:\n%s", oldContent)
	}

	// Reject traversal / flag injection.
	if _, err := BlameFile(ctx, dir, "../outside.txt", 10); err == nil {
		t.Fatal("expected BlameFile to reject traversal")
	}
	if _, err := FileAtCommit(ctx, dir, "--evil", "app.go"); err == nil {
		t.Fatal("expected FileAtCommit to reject flag-like sha")
	}
}

func TestCommitLogFollowRangesAndContinueSkipAndCommitDetails(t *testing.T) {
	ctx := context.Background()
	dir := initTempGitRepo(t)

	// 1. Rename tracking via --follow.
	_ = os.WriteFile(filepath.Join(dir, "old_name.txt"), []byte("line1\nline2\nline3\n"), 0o644)
	mustGit(t, dir, "add", "old_name.txt")
	mustGit(t, dir, "commit", "-m", "add old_name.txt")

	mustGit(t, dir, "mv", "old_name.txt", "new_name.txt")
	mustGit(t, dir, "commit", "-m", "rename to new_name.txt")

	followed, err := CommitLog(ctx, dir, "", "", "", "new_name.txt", 10, 0)
	if err != nil {
		t.Fatalf("CommitLog(--follow) failed: %v", err)
	}
	if len(followed) < 2 {
		t.Fatalf("expected at least 2 commits across rename via --follow, got %+v", followed)
	}

	// 2. Revision range support (main..HEAD and HEAD~1..HEAD) & flag rejection.
	mustGit(t, dir, "checkout", "-b", "feat/range")
	_ = os.WriteFile(filepath.Join(dir, "range1.txt"), []byte("r1\n"), 0o644)
	mustGit(t, dir, "add", "range1.txt")
	mustGit(t, dir, "commit", "-m", "range commit 1")

	_ = os.WriteFile(filepath.Join(dir, "range2.txt"), []byte("r2\n"), 0o644)
	mustGit(t, dir, "add", "range2.txt")
	mustGit(t, dir, "commit", "-m", "range commit 2")

	rangeEntries, err := CommitLog(ctx, dir, "", "main..HEAD", "", "", 10, 0)
	if err != nil {
		t.Fatalf("CommitLog(main..HEAD) failed: %v", err)
	}
	if len(rangeEntries) != 2 {
		t.Fatalf("expected 2 commits in main..HEAD, got %d: %+v", len(rangeEntries), rangeEntries)
	}
	tildeEntries, err := CommitLog(ctx, dir, "", "HEAD~1..HEAD", "", "", 10, 0)
	if err != nil || len(tildeEntries) != 1 || tildeEntries[0].Subject != "range commit 2" {
		t.Fatalf("CommitLog(HEAD~1..HEAD) = %+v, err=%v", tildeEntries, err)
	}
	for _, badRange := range []string{"--all", "main..--evil", "main;id", "HEAD@{0}..HEAD"} {
		if _, err := CommitLog(ctx, dir, "", badRange, "", "", 10, 0); err == nil {
			t.Fatalf("expected CommitLog to reject unsafe range %q", badRange)
		}
	}

	// 3. Binary file flag & merge commit -m --first-parent diff in CommitDetails.
	_ = os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{0x00, 0x01, 0x02, 0xff, 0x00, 0x42}, 0o644)
	mustGit(t, dir, "add", "blob.bin")
	mustGit(t, dir, "commit", "-m", "add binary blob")
	binSHA := strings.TrimSpace(mustGit(t, dir, "rev-parse", "HEAD"))

	binDetail, err := CommitDetails(ctx, dir, binSHA)
	if err != nil {
		t.Fatalf("CommitDetails(binary) failed: %v", err)
	}
	foundBin := false
	for _, f := range binDetail.Files {
		if f.Path == "blob.bin" {
			foundBin = true
			if !f.Binary {
				t.Fatalf("expected blob.bin to have Binary=true, got %+v", f)
			}
		}
	}
	if !foundBin {
		t.Fatalf("blob.bin missing from CommitDetails.Files: %+v", binDetail.Files)
	}

	mustGit(t, dir, "checkout", "main")
	mustGit(t, dir, "merge", "--no-ff", "feat/range", "-m", "merge feat/range")
	mergeSHA := strings.TrimSpace(mustGit(t, dir, "rev-parse", "HEAD"))
	mergeDetail, err := CommitDetails(ctx, dir, mergeSHA)
	if err != nil {
		t.Fatalf("CommitDetails(merge) failed: %v", err)
	}
	if len(mergeDetail.Commit.Parents) != 2 {
		t.Fatalf("expected 2 parents on merge commit, got %+v", mergeDetail.Commit.Parents)
	}
	if !strings.Contains(mergeDetail.Diff, "range1.txt") {
		t.Fatalf("expected merge commit diff (-m --first-parent) to include range1.txt:\n%s", mergeDetail.Diff)
	}

	// 4. ContinueOrAbortOp "skip" for both rebase and cherry-pick.
	_ = os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("base\n"), 0o644)
	mustGit(t, dir, "add", "skip.txt")
	mustGit(t, dir, "commit", "-m", "base skip.txt")

	mustGit(t, dir, "checkout", "-b", "skip-branch")
	_ = os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("branch change\n"), 0o644)
	mustGit(t, dir, "add", "skip.txt")
	mustGit(t, dir, "commit", "-m", "branch conflicting change")
	conflictSHA := strings.TrimSpace(mustGit(t, dir, "rev-parse", "HEAD"))

	mustGit(t, dir, "checkout", "main")
	_ = os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("main change\n"), 0o644)
	mustGit(t, dir, "add", "skip.txt")
	mustGit(t, dir, "commit", "-m", "main conflicting change")

	// Cherry-pick skip.
	if _, cpErr := CherryPick(ctx, dir, conflictSHA); cpErr == nil {
		t.Fatal("expected cherry-pick conflict")
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "cherry-pick", "skip"); err != nil || !res.Success {
		t.Fatalf("ContinueOrAbortOp(cherry-pick, skip) failed: res=%+v err=%v", res, err)
	}
	if st := WorkingStatus(ctx, dir); st.InProgressOp != "" {
		t.Fatalf("expected no in-progress op after cherry-pick skip, got %q", st.InProgressOp)
	}

	// Rebase skip.
	mustGit(t, dir, "checkout", "skip-branch")
	if _, rbErr := RebaseBranch(ctx, dir, "main"); rbErr == nil {
		t.Fatal("expected rebase conflict")
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "rebase", "skip"); err != nil || !res.Success {
		t.Fatalf("ContinueOrAbortOp(rebase, skip) failed: res=%+v err=%v", res, err)
	}
	if st := WorkingStatus(ctx, dir); st.InProgressOp != "" {
		t.Fatalf("expected no in-progress op after rebase skip, got %q", st.InProgressOp)
	}
}

func TestEnsureWorktreeRejectsForeignRepoAndCommitsSinceCapturesBody(t *testing.T) {
	ctx := context.Background()
	repoA := initTempGitRepo(t)
	repoB := initTempGitRepo(t)

	// Create a worktree belonging to repoB.
	wtPath := filepath.Join(t.TempDir(), "wt-shared")
	if _, err := EnsureWorktree(ctx, repoB, wtPath, "branch-b", "HEAD"); err != nil {
		t.Fatalf("EnsureWorktree(repoB) failed: %v", err)
	}

	// Attempting to reuse wtPath from repoA must fail because --git-common-dir does not match repoA.
	if _, err := EnsureWorktree(ctx, repoA, wtPath, "branch-a", "HEAD"); err == nil {
		t.Fatalf("expected EnsureWorktree(repoA) to reject existing worktree owned by repoB")
	}

	// CommitsSince captures multiline BREAKING CHANGE body cleanly.
	mustGit(t, repoA, "tag", "v1.0.0")
	_ = os.WriteFile(filepath.Join(repoA, "api.go"), []byte("package api\n"), 0o644)
	mustGit(t, repoA, "add", "api.go")
	mustGit(t, repoA, "commit", "-m", "feat(api): overhaul tokens", "-m", "Migrate clients to v2.\n\nBREAKING CHANGE: legacy auth header removed")

	commits, err := CommitsSince(ctx, repoA, "v1.0.0", 10)
	if err != nil {
		t.Fatalf("CommitsSince failed: %v", err)
	}
	if len(commits) != 1 {
		t.Fatalf("expected 1 commit since v1.0.0, got %d: %+v", len(commits), commits)
	}
	if commits[0].Subject != "feat(api): overhaul tokens" {
		t.Fatalf("unexpected subject: %q", commits[0].Subject)
	}
	if !strings.Contains(commits[0].Body, "BREAKING CHANGE: legacy auth header removed") {
		t.Fatalf("expected CommitInfo.Body to contain BREAKING CHANGE footer, got %q", commits[0].Body)
	}
}
