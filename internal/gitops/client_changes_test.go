package gitops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func chgTestRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(context.Background(), dir, args...)
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\noutput: %s", args, dir, err, out)
	}
	return out
}

func chgTestInitRepo(t *testing.T, withCommit bool) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := runGit(context.Background(), dir, "init", "-b", "main"); err != nil {
		chgTestRunGit(t, dir, "init")
		chgTestRunGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	}
	chgTestRunGit(t, dir, "config", "user.name", "Test User")
	chgTestRunGit(t, dir, "config", "user.email", "test@example.com")
	if withCommit {
		chgTestWriteFile(t, dir, "README.md", "# test\n")
		chgTestRunGit(t, dir, "add", "-A")
		chgTestRunGit(t, dir, "commit", "-m", "initial commit")
	}
	return dir
}

func chgTestWriteFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func chgTestReadFile(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestWorkingStatus_NonGitRepo(t *testing.T) {
	dir := t.TempDir()
	st := WorkingStatus(context.Background(), dir)
	if st.IsGitRepo {
		t.Fatalf("expected IsGitRepo=false for plain dir")
	}
	if st.Staged == nil || st.Unstaged == nil || st.Untracked == nil || st.Conflicted == nil || st.Files == nil {
		t.Fatalf("expected all WorkingTreeStatus slices to be non-nil")
	}
}

func TestWorkingStatus_FullCategorizationAndUpstream(t *testing.T) {
	ctx := context.Background()

	// Create bare remote and clone into local workspace so upstream tracking works cleanly.
	bareDir := t.TempDir()
	if _, err := runGit(ctx, bareDir, "init", "--bare", "-b", "main"); err != nil {
		chgTestRunGit(t, bareDir, "init", "--bare")
		chgTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	}

	seedDir := chgTestInitRepo(t, true)
	chgTestWriteFile(t, seedDir, "keep.txt", "line1\n")
	chgTestWriteFile(t, seedDir, "rename_me.txt", "rename content\n")
	chgTestWriteFile(t, seedDir, "both.txt", "v1\n")
	chgTestRunGit(t, seedDir, "add", "-A")
	chgTestRunGit(t, seedDir, "commit", "-m", "seed files")
	chgTestRunGit(t, seedDir, "remote", "add", "origin", bareDir)
	chgTestRunGit(t, seedDir, "push", "-u", "origin", "main")

	// Add one more commit on seedDir (ahead 1) and one commit on remote from another clone (behind 1).
	otherDir := filepath.Join(t.TempDir(), "other")
	chgTestRunGit(t, filepath.Dir(otherDir), "clone", "-b", "main", bareDir, otherDir)
	chgTestRunGit(t, otherDir, "config", "user.name", "Other User")
	chgTestRunGit(t, otherDir, "config", "user.email", "other@example.com")
	chgTestWriteFile(t, otherDir, "remote_only.txt", "from remote\n")
	chgTestRunGit(t, otherDir, "add", "-A")
	chgTestRunGit(t, otherDir, "commit", "-m", "remote commit")
	chgTestRunGit(t, otherDir, "push", "origin", "main")

	chgTestWriteFile(t, seedDir, "local_only.txt", "from local\n")
	chgTestRunGit(t, seedDir, "add", "-A")
	chgTestRunGit(t, seedDir, "commit", "-m", "local ahead commit")
	chgTestRunGit(t, seedDir, "fetch", "origin")

	// Clean check before dirtying working tree.
	cleanSt := WorkingStatus(ctx, seedDir)
	if !cleanSt.IsGitRepo || !cleanSt.Clean {
		t.Fatalf("expected clean git repo, got %+v", cleanSt)
	}
	if cleanSt.Branch != "main" {
		t.Fatalf("expected branch main, got %q", cleanSt.Branch)
	}
	if cleanSt.HeadSHA == "" {
		t.Fatalf("expected non-empty HeadSHA")
	}
	if cleanSt.Upstream != "origin/main" {
		t.Fatalf("expected upstream origin/main, got %q", cleanSt.Upstream)
	}
	if cleanSt.Ahead != 1 || cleanSt.Behind != 1 {
		t.Fatalf("expected Ahead=1 Behind=1, got Ahead=%d Behind=%d", cleanSt.Ahead, cleanSt.Behind)
	}
	if cleanSt.LastCommitSubj != "local ahead commit" {
		t.Fatalf("expected LastCommitSubj='local ahead commit', got %q", cleanSt.LastCommitSubj)
	}

	// Now create staged, unstaged, MM (both), rename, and untracked changes.
	chgTestWriteFile(t, seedDir, "staged_new.txt", "new\n")
	chgTestRunGit(t, seedDir, "add", "staged_new.txt")

	chgTestRunGit(t, seedDir, "mv", "rename_me.txt", "renamed_file.txt")

	chgTestWriteFile(t, seedDir, "keep.txt", "line1\nmodified unstaged\n")

	chgTestWriteFile(t, seedDir, "both.txt", "v2 staged\n")
	chgTestRunGit(t, seedDir, "add", "both.txt")
	chgTestWriteFile(t, seedDir, "both.txt", "v3 unstaged\n")

	chgTestWriteFile(t, seedDir, "sub dir/untracked file.txt", "hello\n")

	st := WorkingStatus(ctx, seedDir)
	if st.Clean {
		t.Fatalf("expected dirty repo")
	}
	if len(st.Staged) != 3 {
		t.Fatalf("expected 3 staged files (staged_new, renamed_file, both), got %d: %+v", len(st.Staged), st.Staged)
	}
	if len(st.Unstaged) != 2 {
		t.Fatalf("expected 2 unstaged files (keep, both), got %d: %+v", len(st.Unstaged), st.Unstaged)
	}
	if len(st.Untracked) != 1 || st.Untracked[0].Path != "sub dir/untracked file.txt" {
		t.Fatalf("expected 1 untracked file 'sub dir/untracked file.txt', got %+v", st.Untracked)
	}
	if len(st.Conflicted) != 0 {
		t.Fatalf("expected 0 conflicted files, got %+v", st.Conflicted)
	}

	var foundRename bool
	for _, fc := range st.Staged {
		if fc.Path == "renamed_file.txt" {
			foundRename = true
			if fc.OldPath != "rename_me.txt" || fc.IndexStatus != "R" {
				t.Fatalf("unexpected rename metadata: %+v", fc)
			}
		}
	}
	if !foundRename {
		t.Fatalf("did not find renamed_file.txt in Staged: %+v", st.Staged)
	}
}

func TestWorkingStatus_PorcelainParserUnit(t *testing.T) {
	raw := strings.Join([]string{
		"## main...origin/main [ahead 1]",
		`R  "old -> a.txt" -> "new \"quoted\" b.txt"`,
		`?? "caf\303\251.txt"`,
		"DD conflict_dd.txt",
		"AU conflict_au.txt",
		"UD conflict_ud.txt",
		"UA conflict_ua.txt",
		"DU conflict_du.txt",
		"AA conflict_aa.txt",
		"UU conflict_uu.txt",
	}, "\n") + "\n"

	st := WorkingTreeStatus{
		Staged:     []FileChange{},
		Unstaged:   []FileChange{},
		Untracked:  []FileChange{},
		Conflicted: []FileChange{},
		Files:      []FileChange{},
	}
	branch := chgParsePorcelainStatus(raw, &st)
	if branch != "main" {
		t.Fatalf("expected header branch 'main', got %q", branch)
	}
	if len(st.Staged) != 1 {
		t.Fatalf("expected 1 staged entry, got %+v", st.Staged)
	}
	if st.Staged[0].OldPath != "old -> a.txt" || st.Staged[0].Path != `new "quoted" b.txt` {
		t.Fatalf("unexpected quoted rename parse: %+v", st.Staged[0])
	}
	if len(st.Untracked) != 1 || st.Untracked[0].Path != "café.txt" {
		t.Fatalf("expected UTF-8 unquoted 'café.txt', got %+v", st.Untracked)
	}
	if len(st.Conflicted) != 7 {
		t.Fatalf("expected all 7 conflicted XY codes to be categorized as Conflicted, got %d", len(st.Conflicted))
	}
}

func TestWorkingStatus_InProgressOps(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		marker string
		isDir  bool
		want   string
	}{
		{marker: "MERGE_HEAD", want: "merge"},
		{marker: "rebase-merge", isDir: true, want: "rebase"},
		{marker: "rebase-apply", isDir: true, want: "rebase"},
		{marker: "CHERRY_PICK_HEAD", want: "cherry-pick"},
		{marker: "REVERT_HEAD", want: "revert"},
	}

	for _, tc := range cases {
		t.Run(tc.marker, func(t *testing.T) {
			repo := chgTestInitRepo(t, true)
			target := filepath.Join(repo, ".git", tc.marker)
			if tc.isDir {
				if err := os.MkdirAll(target, 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(target, []byte("deadbeef\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			st := WorkingStatus(ctx, repo)
			if st.InProgressOp != tc.want {
				t.Fatalf("marker %s: expected InProgressOp=%q, got %q", tc.marker, tc.want, st.InProgressOp)
			}
		})
	}
}

func TestStageAndUnstageFiles_NormalAndUnbornHead(t *testing.T) {
	ctx := context.Background()

	// 1. Unborn HEAD repository
	unborn := chgTestInitRepo(t, false)
	chgTestWriteFile(t, unborn, "a.txt", "alpha\n")
	chgTestWriteFile(t, unborn, "b.txt", "beta\n")

	// Path validation checks
	for _, bad := range []string{"", "../outside.txt", "-flag", ".git/config", "/etc/passwd"} {
		if _, err := StageFiles(ctx, unborn, []string{bad}, false); err == nil {
			t.Fatalf("StageFiles should reject bad path %q", bad)
		}
		if _, err := UnstageFiles(ctx, unborn, []string{bad}, false); err == nil {
			t.Fatalf("UnstageFiles should reject bad path %q", bad)
		}
	}

	// Stage single file on unborn HEAD
	if res, err := StageFiles(ctx, unborn, []string{"a.txt"}, false); err != nil || !res.Success {
		t.Fatalf("StageFiles a.txt failed: %v (%+v)", err, res)
	}
	st := WorkingStatus(ctx, unborn)
	if len(st.Staged) != 1 || st.Staged[0].Path != "a.txt" || len(st.Untracked) != 1 {
		t.Fatalf("unexpected status after staging a.txt on unborn HEAD: %+v", st)
	}

	// Unstage single file on unborn HEAD (uses git rm --cached fallback)
	if res, err := UnstageFiles(ctx, unborn, []string{"a.txt"}, false); err != nil || !res.Success {
		t.Fatalf("UnstageFiles a.txt on unborn HEAD failed: %v (%+v)", err, res)
	}
	st = WorkingStatus(ctx, unborn)
	if len(st.Staged) != 0 || len(st.Untracked) != 2 {
		t.Fatalf("expected 0 staged and 2 untracked after unstaging on unborn HEAD, got %+v", st)
	}
	// Ensure working tree file was preserved.
	if got := chgTestReadFile(t, unborn, "a.txt"); got != "alpha\n" {
		t.Fatalf("expected a.txt to remain intact on disk, got %q", got)
	}

	// Stage all & unstage all on unborn HEAD
	if res, err := StageFiles(ctx, unborn, nil, true); err != nil || !res.Success {
		t.Fatalf("StageFiles all failed: %v", err)
	}
	if len(WorkingStatus(ctx, unborn).Staged) != 2 {
		t.Fatalf("expected 2 staged files")
	}
	if res, err := UnstageFiles(ctx, unborn, nil, true); err != nil || !res.Success {
		t.Fatalf("UnstageFiles all on unborn HEAD failed: %v", err)
	}
	if len(WorkingStatus(ctx, unborn).Staged) != 0 {
		t.Fatalf("expected 0 staged files after unstage all on unborn HEAD")
	}

	// 2. Normal repository with HEAD commit
	repo := chgTestInitRepo(t, true)
	chgTestWriteFile(t, repo, "README.md", "# modified\n")
	chgTestWriteFile(t, repo, "new.txt", "hello\n")

	if res, err := StageFiles(ctx, repo, nil, true); err != nil || !res.Success {
		t.Fatalf("StageFiles all failed: %v", err)
	}
	if len(WorkingStatus(ctx, repo).Staged) != 2 {
		t.Fatalf("expected 2 staged files")
	}
	if res, err := UnstageFiles(ctx, repo, []string{"README.md"}, false); err != nil || !res.Success {
		t.Fatalf("UnstageFiles README.md failed: %v", err)
	}
	st = WorkingStatus(ctx, repo)
	if len(st.Staged) != 1 || st.Staged[0].Path != "new.txt" || len(st.Unstaged) != 1 {
		t.Fatalf("unexpected status after unstaging README.md: %+v", st)
	}
	if res, err := UnstageFiles(ctx, repo, nil, true); err != nil || !res.Success {
		t.Fatalf("UnstageFiles all failed: %v", err)
	}
	st = WorkingStatus(ctx, repo)
	if len(st.Staged) != 0 || len(st.Unstaged) != 1 || len(st.Untracked) != 1 {
		t.Fatalf("unexpected status after unstage all: %+v", st)
	}
}

func TestDiscardFiles_TrackedUntrackedAndValidation(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// Path validation must reject traversal, .git, flags, and absolute paths.
	for _, bad := range []string{"../escape.txt", ".git", ".git/HEAD", "-f", "/tmp/evil"} {
		if _, err := DiscardFiles(ctx, repo, []string{bad}, true); err == nil {
			t.Fatalf("DiscardFiles should reject bad path %q", bad)
		}
	}

	// Modify tracked file and create untracked file.
	chgTestWriteFile(t, repo, "README.md", "dirty content\n")
	chgTestWriteFile(t, repo, "scratch.txt", "temp\n")

	// Discard specific tracked file.
	if res, err := DiscardFiles(ctx, repo, []string{"README.md"}, false); err != nil || !res.Success {
		t.Fatalf("DiscardFiles tracked failed: %v (%+v)", err, res)
	}
	if got := chgTestReadFile(t, repo, "README.md"); got != "# test\n" {
		t.Fatalf("expected README.md restored, got %q", got)
	}

	// Discard specific untracked file explicitly.
	if res, err := DiscardFiles(ctx, repo, []string{"scratch.txt"}, false); err != nil || !res.Success {
		t.Fatalf("DiscardFiles explicit untracked failed: %v (%+v)", err, res)
	}
	if _, err := os.Stat(filepath.Join(repo, "scratch.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected scratch.txt to be removed")
	}

	// Discard all without includeUntracked preserves untracked files.
	chgTestWriteFile(t, repo, "README.md", "dirty again\n")
	chgTestWriteFile(t, repo, "keep_untracked.txt", "keep\n")
	if res, err := DiscardFiles(ctx, repo, nil, false); err != nil || !res.Success {
		t.Fatalf("DiscardFiles all (tracked only) failed: %v", err)
	}
	if got := chgTestReadFile(t, repo, "README.md"); got != "# test\n" {
		t.Fatalf("expected README.md restored")
	}
	if _, err := os.Stat(filepath.Join(repo, "keep_untracked.txt")); err != nil {
		t.Fatalf("expected untracked file to be preserved when includeUntracked=false")
	}

	// Discard all with includeUntracked cleans untracked files via git clean -fd.
	if res, err := DiscardFiles(ctx, repo, nil, true); err != nil || !res.Success {
		t.Fatalf("DiscardFiles all (includeUntracked=true) failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "keep_untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked file to be removed when includeUntracked=true")
	}
	if !WorkingStatus(ctx, repo).Clean {
		t.Fatalf("expected clean working tree after full discard")
	}
}

func TestFileDiff_StagedUnstagedUntrackedBinaryAndTruncated(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// Path validation checks
	for _, bad := range []string{"../secret", "-p", ".git/config"} {
		if _, err := FileDiff(ctx, repo, bad, false); err == nil {
			t.Fatalf("FileDiff should reject bad path %q", bad)
		}
	}

	// Unstaged tracked diff
	chgTestWriteFile(t, repo, "README.md", "# test\nunstaged line\n")
	diff, err := FileDiff(ctx, repo, "README.md", false)
	if err != nil {
		t.Fatalf("FileDiff unstaged failed: %v", err)
	}
	if !strings.Contains(diff, "+unstaged line") {
		t.Fatalf("expected '+unstaged line' in diff, got:\n%s", diff)
	}

	// Staged tracked diff
	if _, err := StageFiles(ctx, repo, []string{"README.md"}, false); err != nil {
		t.Fatal(err)
	}
	stagedDiff, err := FileDiff(ctx, repo, "README.md", true)
	if err != nil {
		t.Fatalf("FileDiff staged failed: %v", err)
	}
	if !strings.Contains(stagedDiff, "+unstaged line") {
		t.Fatalf("expected '+unstaged line' in staged diff, got:\n%s", stagedDiff)
	}

	// Untracked text file synthesized diff
	chgTestWriteFile(t, repo, "notes.txt", "line one\nline two\n")
	untrackedDiff, err := FileDiff(ctx, repo, "notes.txt", false)
	if err != nil {
		t.Fatalf("FileDiff untracked failed: %v", err)
	}
	if !strings.Contains(untrackedDiff, "--- /dev/null") ||
		!strings.Contains(untrackedDiff, "+++ b/notes.txt") ||
		!strings.Contains(untrackedDiff, "+line one\n+line two\n") {
		t.Fatalf("unexpected synthesized untracked diff:\n%s", untrackedDiff)
	}

	// Untracked binary file detection (NUL byte)
	if err := os.WriteFile(filepath.Join(repo, "blob.bin"), []byte{0x89, 0x50, 0x4e, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	binDiff, err := FileDiff(ctx, repo, "blob.bin", false)
	if err != nil {
		t.Fatalf("FileDiff binary failed: %v", err)
	}
	if !strings.Contains(binDiff, "Binary files /dev/null and b/blob.bin differ") {
		t.Fatalf("expected binary marker in diff, got:\n%s", binDiff)
	}

	// Untracked large file capped at 64KB
	largeContent := strings.Repeat("a", chgMaxUntrackedDiffBytes+4096)
	chgTestWriteFile(t, repo, "large.txt", largeContent)
	largeDiff, err := FileDiff(ctx, repo, "large.txt", false)
	if err != nil {
		t.Fatalf("FileDiff large failed: %v", err)
	}
	if !strings.Contains(largeDiff, "truncated at 64KB") {
		t.Fatalf("expected truncation notice in large untracked diff")
	}
}

func TestCommit_CreateWithBodyStageAllAndAmend(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// Empty message must fail
	if res, err := Commit(ctx, repo, CommitRequest{Message: "   "}); err == nil || res.OK {
		t.Fatalf("expected Commit to reject empty message")
	}

	// Commit with StageAll and Body
	chgTestWriteFile(t, repo, "feature.txt", "hello world\n")
	res, err := Commit(ctx, repo, CommitRequest{
		Message:  "feat: add feature",
		Body:     "Detailed commit body line.",
		StageAll: true,
	})
	if err != nil || !res.OK {
		t.Fatalf("Commit failed: %v (%+v)", err, res)
	}
	if res.SHA == "" || res.Short == "" || res.Subject != "feat: add feature" {
		t.Fatalf("unexpected CommitResult: %+v", res)
	}
	bodyOut := chgTestRunGit(t, repo, "log", "-1", "--pretty=%B")
	if !strings.Contains(bodyOut, "Detailed commit body line.") {
		t.Fatalf("expected commit body to be recorded, got %q", bodyOut)
	}

	// Amend commit
	chgTestWriteFile(t, repo, "feature.txt", "hello amended world\n")
	amendRes, err := Commit(ctx, repo, CommitRequest{
		Message:  "feat: add feature (amended)",
		Amend:    true,
		StageAll: true,
	})
	if err != nil || !amendRes.OK {
		t.Fatalf("Amend commit failed: %v (%+v)", err, amendRes)
	}
	if amendRes.SHA == res.SHA {
		t.Fatalf("expected new SHA after amend")
	}
	if amendRes.Subject != "feat: add feature (amended)" {
		t.Fatalf("unexpected amended subject: %q", amendRes.Subject)
	}
	countOut := strings.TrimSpace(chgTestRunGit(t, repo, "rev-list", "--count", "HEAD"))
	if countOut != "2" {
		t.Fatalf("expected commit count to remain 2 after amend, got %s", countOut)
	}
}

func TestResolveConflict_MergeOursTheirsAndMarkResolved(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// Base commit with 3 files
	chgTestWriteFile(t, repo, "ours.txt", "base\n")
	chgTestWriteFile(t, repo, "theirs.txt", "base\n")
	chgTestWriteFile(t, repo, "manual.txt", "base\n")
	chgTestRunGit(t, repo, "add", "-A")
	chgTestRunGit(t, repo, "commit", "-m", "base files")

	// Branch 'feature' modifies all 3 files
	chgTestRunGit(t, repo, "checkout", "-b", "feature")
	chgTestWriteFile(t, repo, "ours.txt", "feature version\n")
	chgTestWriteFile(t, repo, "theirs.txt", "feature version\n")
	chgTestWriteFile(t, repo, "manual.txt", "feature version\n")
	chgTestRunGit(t, repo, "add", "-A")
	chgTestRunGit(t, repo, "commit", "-m", "feature changes")

	// Branch 'main' modifies all 3 files differently
	chgTestRunGit(t, repo, "checkout", "main")
	chgTestWriteFile(t, repo, "ours.txt", "main version\n")
	chgTestWriteFile(t, repo, "theirs.txt", "main version\n")
	chgTestWriteFile(t, repo, "manual.txt", "main version\n")
	chgTestRunGit(t, repo, "add", "-A")
	chgTestRunGit(t, repo, "commit", "-m", "main changes")

	// Trigger merge conflict (expect non-zero exit)
	if _, err := runGit(ctx, repo, "merge", "feature"); err == nil {
		t.Fatalf("expected merge conflict error")
	}

	st := WorkingStatus(ctx, repo)
	if st.InProgressOp != "merge" {
		t.Fatalf("expected InProgressOp='merge', got %q", st.InProgressOp)
	}
	if len(st.Conflicted) != 3 {
		t.Fatalf("expected 3 conflicted files, got %d: %+v", len(st.Conflicted), st.Conflicted)
	}

	// Invalid strategy rejected
	if _, err := ResolveConflict(ctx, repo, "ours.txt", "invalid"); err == nil {
		t.Fatalf("expected error for invalid strategy")
	}

	// Resolve ours.txt with "ours"
	if res, err := ResolveConflict(ctx, repo, "ours.txt", "ours"); err != nil || !res.Success {
		t.Fatalf("ResolveConflict ours failed: %v (%+v)", err, res)
	}
	if got := chgTestReadFile(t, repo, "ours.txt"); got != "main version\n" {
		t.Fatalf("expected main version for ours.txt, got %q", got)
	}

	// Resolve theirs.txt with "theirs"
	if res, err := ResolveConflict(ctx, repo, "theirs.txt", "theirs"); err != nil || !res.Success {
		t.Fatalf("ResolveConflict theirs failed: %v (%+v)", err, res)
	}
	if got := chgTestReadFile(t, repo, "theirs.txt"); got != "feature version\n" {
		t.Fatalf("expected feature version for theirs.txt, got %q", got)
	}

	// Resolve manual.txt with manual edit + "mark_resolved"
	chgTestWriteFile(t, repo, "manual.txt", "combined version\n")
	if res, err := ResolveConflict(ctx, repo, "manual.txt", "mark_resolved"); err != nil || !res.Success {
		t.Fatalf("ResolveConflict mark_resolved failed: %v (%+v)", err, res)
	}

	stAfter := WorkingStatus(ctx, repo)
	if len(stAfter.Conflicted) != 0 {
		t.Fatalf("expected 0 conflicted files after resolving all, got %+v", stAfter.Conflicted)
	}
	if len(stAfter.Staged) < 2 {
		t.Fatalf("expected resolved files to be staged, got %+v", stAfter.Staged)
	}
}

func TestInitRepository_OptionsValidationAndCIIdentity(t *testing.T) {
	ctx := context.Background()

	// Isolate git global/system config to verify local fallback identity works in CI.
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	parent := t.TempDir()

	// Validation checks
	for _, badFolder := range []string{"", ".", "..", "../evil", "a/b", `a\b`, "-dash"} {
		if _, err := InitRepository(ctx, InitRepoRequest{
			ParentDir:  parent,
			FolderName: badFolder,
		}); err == nil {
			t.Fatalf("InitRepository should reject FolderName %q", badFolder)
		}
	}
	if _, err := InitRepository(ctx, InitRepoRequest{
		ParentDir:     parent,
		FolderName:    "bad-ignore",
		GitignoreKind: "rust-unknown",
	}); err == nil {
		t.Fatalf("InitRepository should reject unsupported GitignoreKind")
	}

	// Full initialization with README, Go .gitignore, custom branch, origin remote, and initial commit.
	res, err := InitRepository(ctx, InitRepoRequest{
		ParentDir:     parent,
		FolderName:    "my-service",
		DefaultBranch: "develop",
		CreateReadme:  true,
		GitignoreKind: "go",
		InitialCommit: true,
		RemoteURL:     "https://example.com/org/my-service.git",
	})
	if err != nil || !res.OK {
		t.Fatalf("InitRepository failed: %v (%+v)", err, res)
	}
	expectedPath := filepath.Join(parent, "my-service")
	if res.RepoPath != expectedPath || res.Branch != "develop" {
		t.Fatalf("unexpected InitRepoResult: %+v", res)
	}

	st := WorkingStatus(ctx, res.RepoPath)
	if !st.IsGitRepo || !st.Clean || st.Branch != "develop" || st.HeadSHA == "" {
		t.Fatalf("unexpected WorkingStatus on initialized repo: %+v", st)
	}
	if st.LastCommitSubj != "Initial commit" {
		t.Fatalf("expected Initial commit, got %q", st.LastCommitSubj)
	}
	if got := chgTestReadFile(t, res.RepoPath, "README.md"); got != "# my-service\n" {
		t.Fatalf("unexpected README.md content: %q", got)
	}
	if gi := chgTestReadFile(t, res.RepoPath, ".gitignore"); !strings.Contains(gi, "*.test") {
		t.Fatalf("unexpected go .gitignore content: %q", gi)
	}
	remoteOut := strings.TrimSpace(chgTestRunGit(t, res.RepoPath, "remote", "get-url", "origin"))
	if remoteOut != "https://example.com/org/my-service.git" {
		t.Fatalf("expected origin remote URL, got %q", remoteOut)
	}

	// Duplicate folder must fail
	if _, err := InitRepository(ctx, InitRepoRequest{
		ParentDir:  parent,
		FolderName: "my-service",
	}); err == nil {
		t.Fatalf("InitRepository should fail when target directory already exists")
	}

	// Tilde (~) expansion + default branch "main" + InitialCommit without README/.gitignore
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	tildeRes, err := InitRepository(ctx, InitRepoRequest{
		ParentDir:     "~/projects",
		FolderName:    "empty-init",
		InitialCommit: true,
	})
	if err != nil || !tildeRes.OK {
		t.Fatalf("InitRepository with ~ failed: %v (%+v)", err, tildeRes)
	}
	if tildeRes.RepoPath != filepath.Join(fakeHome, "projects", "empty-init") {
		t.Fatalf("unexpected ~-expanded RepoPath: %q", tildeRes.RepoPath)
	}
	if tildeRes.Branch != "main" {
		t.Fatalf("expected default branch 'main', got %q", tildeRes.Branch)
	}
	if st2 := WorkingStatus(ctx, tildeRes.RepoPath); !st2.IsGitRepo || !st2.Clean || st2.HeadSHA == "" {
		t.Fatalf("unexpected WorkingStatus for empty initial commit repo: %+v", st2)
	}
}

func TestFileDiff_UntrackedSymlinkOutsideRepoNotRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics require POSIX permissions on Windows")
	}

	ctx := context.Background()
	repo := chgTestInitRepo(t, true)
	outsideDir := t.TempDir()
	secretContent := "TOP_SECRET_OUTSIDE_REPO_CONTENT\n"
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte(secretContent), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}

	linkPath := filepath.Join(repo, "leak.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	diff, err := FileDiff(ctx, repo, "leak.txt", false)
	if err != nil {
		t.Fatalf("FileDiff untracked symlink returned error: %v", err)
	}
	if diff != "" || strings.Contains(diff, "TOP_SECRET") {
		t.Fatalf("expected empty diff for untracked symlink, got:\n%s", diff)
	}

	synth, err := chgSynthesizeUntrackedDiff(repo, "leak.txt", linkPath)
	if err != nil {
		t.Fatalf("chgSynthesizeUntrackedDiff symlink returned error: %v", err)
	}
	if synth != "" || strings.Contains(synth, "TOP_SECRET") {
		t.Fatalf("expected empty synthesized diff for untracked symlink, got:\n%s", synth)
	}

	// Ensure os.OpenInRoot also rejects escaping relative paths even for regular files.
	relEscape, err := filepath.Rel(repo, outsideFile)
	if err != nil {
		t.Fatalf("filepath.Rel: %v", err)
	}
	if out, err := chgSynthesizeUntrackedDiff(repo, filepath.ToSlash(relEscape), outsideFile); err == nil || strings.Contains(out, "TOP_SECRET") {
		t.Fatalf("expected os.OpenInRoot error for escaping path %q, got out=%q err=%v", relEscape, out, err)
	}

	// Symlinked directory escaping repo root must also fail cleanly.
	escapeDirLink := filepath.Join(repo, "escape-dir")
	if err := os.Symlink(outsideDir, escapeDirLink); err != nil {
		t.Fatalf("create escape dir symlink: %v", err)
	}
	if out, err := FileDiff(ctx, repo, "escape-dir/secret.txt", false); err == nil || strings.Contains(out, "TOP_SECRET") {
		t.Fatalf("expected FileDiff error for symlinked dir escape, got out=%q err=%v", out, err)
	}
}

func TestInitRepository_RejectsProtectedAndSymlinkedPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics require POSIX permissions on Windows")
	}

	ctx := context.Background()
	base := t.TempDir()
	sshDir := filepath.Join(base, ".ssh")
	zenitDir := filepath.Join(base, ".zenit-ops")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(zenitDir, 0o700); err != nil {
		t.Fatal(err)
	}

	parentLink := filepath.Join(base, "harmless-parent")
	if err := os.Symlink(zenitDir, parentLink); err != nil {
		t.Fatal(err)
	}
	targetLink := filepath.Join(base, "harmless-target")
	if err := os.Symlink(sshDir, targetLink); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		parent string
		folder string
	}{
		{name: "lexical protected parent", parent: sshDir, folder: "new-repo"},
		{name: "lexical protected target", parent: base, folder: ".zenit-ops"},
		{name: "symlinked protected parent", parent: parentLink, folder: "new-repo"},
		{name: "symlinked protected parent with missing child", parent: filepath.Join(parentLink, "nested"), folder: "new-repo"},
		{name: "symlinked protected target", parent: base, folder: "harmless-target"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := InitRepository(ctx, InitRepoRequest{
				ParentDir:  tc.parent,
				FolderName: tc.folder,
			})
			if !errors.Is(err, config.ErrProtectedPath) {
				t.Fatalf("InitRepository(%q, %q) err = %v (res=%+v), want ErrProtectedPath", tc.parent, tc.folder, err, res)
			}
			if res.OK {
				t.Fatalf("expected OK=false for protected path %q/%q", tc.parent, tc.folder)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(zenitDir, "new-repo")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo created in .zenit-ops, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(zenitDir, "nested")); !os.IsNotExist(err) {
		t.Fatalf("expected no nested dir created in .zenit-ops, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(sshDir, "new-repo")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo created in .ssh, stat err=%v", err)
	}
}
