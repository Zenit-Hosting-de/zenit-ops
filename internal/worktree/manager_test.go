package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	runTestGit(t, dir, "init", "-b", "main")
	runTestGit(t, dir, "config", "user.name", "Zenit Test")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "commit.gpgsign", "false")

	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("# Zenit Ops\ninitial line\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runTestGit(t, dir, "add", "README.md")
	runTestGit(t, dir, "commit", "-m", "initial commit")

	return dir
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\noutput: %s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}

func TestCreateAndList(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()
	wsID := "ws/alpha 1"

	// Initial list should have only main worktree and non-nil slice.
	initial, err := List(ctx, dataDir, wsID, repo)
	if err != nil {
		t.Fatalf("List initial failed: %v", err)
	}
	if initial.Worktrees == nil {
		t.Fatalf("expected non-nil Worktrees slice")
	}
	if len(initial.Worktrees) != 1 {
		t.Fatalf("expected 1 worktree, got %d", len(initial.Worktrees))
	}
	if !initial.Worktrees[0].IsMain {
		t.Errorf("expected first worktree to have IsMain=true")
	}
	if initial.Worktrees[0].IsManaged {
		t.Errorf("expected main worktree to have IsManaged=false")
	}
	if initial.Worktrees[0].Branch != "main" {
		t.Errorf("expected main branch, got %q", initial.Worktrees[0].Branch)
	}
	if initial.Worktrees[0].LastCommitMsg != "initial commit" {
		t.Errorf("expected LastCommitMsg 'initial commit', got %q", initial.Worktrees[0].LastCommitMsg)
	}

	// Create managed worktree with default branch and baseRef.
	created, err := Create(ctx, dataDir, wsID, repo, CreateRequest{
		Name: "Feature Auth",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.Branch != "agent/feature-auth" {
		t.Errorf("expected default branch 'agent/feature-auth', got %q", created.Branch)
	}
	if !created.IsManaged {
		t.Errorf("expected created worktree to have IsManaged=true")
	}
	if created.IsMain {
		t.Errorf("expected created worktree to have IsMain=false")
	}
	expectedPath := gitops.CanonicalizePath(filepath.Join(dataDir, "worktrees", sanitizeID(wsID), "feature-auth"))
	if gitops.CanonicalizePath(created.Path) != expectedPath {
		t.Errorf("expected path %q, got %q", expectedPath, created.Path)
	}

	// Creating with the same slug again must fail (existing target dir).
	if _, err := Create(ctx, dataDir, wsID, repo, CreateRequest{
		Name:   "feature-auth",
		Branch: "agent/other-branch",
	}); err == nil {
		t.Fatalf("expected error when target worktree directory already exists")
	}

	// Make changes inside the created worktree (1 modified tracked + 1 untracked).
	if err := os.WriteFile(filepath.Join(created.Path, "README.md"), []byte("# Zenit Ops\nchanged in sandbox\n"), 0o644); err != nil {
		t.Fatalf("modify README.md in worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(created.Path, "notes.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatalf("write untracked file: %v", err)
	}

	listed, err := List(ctx, dataDir, wsID, repo)
	if err != nil {
		t.Fatalf("List after create failed: %v", err)
	}
	if len(listed.Worktrees) != 2 {
		t.Fatalf("expected 2 worktrees, got %d", len(listed.Worktrees))
	}
	if listed.Managed != 1 {
		t.Errorf("expected Managed=1, got %d", listed.Managed)
	}
	if listed.Dirty != 1 {
		t.Errorf("expected Dirty=1, got %d", listed.Dirty)
	}

	var mainWT, managedWT *WorktreeInfo
	for i := range listed.Worktrees {
		wt := &listed.Worktrees[i]
		if wt.IsMain {
			mainWT = wt
		} else if wt.IsManaged {
			managedWT = wt
		}
	}
	if mainWT == nil || managedWT == nil {
		t.Fatalf("expected both main and managed worktrees in list: %+v", listed.Worktrees)
	}
	if mainWT.DirtyCount != 0 || mainWT.Untracked != 0 {
		t.Errorf("expected main worktree to remain clean, got DirtyCount=%d Untracked=%d", mainWT.DirtyCount, mainWT.Untracked)
	}
	if managedWT.DirtyCount != 2 || managedWT.Untracked != 1 {
		t.Errorf("expected managed worktree DirtyCount=2 Untracked=1, got DirtyCount=%d Untracked=%d", managedWT.DirtyCount, managedWT.Untracked)
	}
	if managedWT.Branch != "agent/feature-auth" {
		t.Errorf("expected Branch 'agent/feature-auth', got %q", managedWT.Branch)
	}
}

func TestCreateExistingBranch(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Create an existing branch without checking it out in main.
	runTestGit(t, repo, "branch", "feature/preexisting")

	wt, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name:     "preexisting-wt",
		Branch:   "feature/preexisting",
		Existing: true,
	})
	if err != nil {
		t.Fatalf("Create with Existing=true failed: %v", err)
	}
	if wt.Branch != "feature/preexisting" {
		t.Errorf("expected branch 'feature/preexisting', got %q", wt.Branch)
	}
	if !wt.IsManaged {
		t.Errorf("expected IsManaged=true")
	}
}

func TestDiffAndTruncation(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	wt, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name: "diff-check",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Modify tracked file and add untracked file.
	updatedContent := "# Zenit Ops\n" + strings.Repeat("added diff line for testing\n", 40)
	if err := os.WriteFile(filepath.Join(wt.Path, "README.md"), []byte(updatedContent), 0o644); err != nil {
		t.Fatalf("modify README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "extra.txt"), []byte("new file\n"), 0o644); err != nil {
		t.Fatalf("write extra.txt: %v", err)
	}

	fullDiff, err := Diff(ctx, wt.Path, 0)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if fullDiff.Branch != "agent/diff-check" {
		t.Errorf("expected branch 'agent/diff-check', got %q", fullDiff.Branch)
	}
	if fullDiff.Truncated {
		t.Errorf("expected Truncated=false for default 64KiB limit")
	}
	if !strings.Contains(fullDiff.Diff, "added diff line for testing") {
		t.Errorf("expected diff content to contain added lines, got %q", fullDiff.Diff)
	}
	if !strings.Contains(fullDiff.Stat, "README.md") {
		t.Errorf("expected diff stat to mention README.md, got %q", fullDiff.Stat)
	}
	if len(fullDiff.ChangedFiles) != 2 {
		t.Fatalf("expected 2 changed files, got %v", fullDiff.ChangedFiles)
	}

	foundReadme, foundExtra := false, false
	for _, f := range fullDiff.ChangedFiles {
		if f == "README.md" {
			foundReadme = true
		}
		if f == "extra.txt" {
			foundExtra = true
		}
	}
	if !foundReadme || !foundExtra {
		t.Errorf("expected README.md and extra.txt in ChangedFiles, got %v", fullDiff.ChangedFiles)
	}

	// Verify truncation when maxBytes is small.
	smallDiff, err := Diff(ctx, wt.Path, 80)
	if err != nil {
		t.Fatalf("Diff with small maxBytes failed: %v", err)
	}
	if !smallDiff.Truncated {
		t.Errorf("expected Truncated=true when diff exceeds maxBytes")
	}
	if len(smallDiff.Diff) > 80 {
		t.Errorf("expected len(Diff) <= 80, got %d", len(smallDiff.Diff))
	}

	// Non-git directory must fail.
	nonGit := t.TempDir()
	if _, err := Diff(ctx, nonGit, 1024); err == nil {
		t.Errorf("expected Diff on non-git directory to fail")
	}
}

func TestMergeIntoMainAndSafetyGuards(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	wt, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name: "merge-feature",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Commit a new file inside the worktree.
	featureFile := filepath.Join(wt.Path, "feature.go")
	if err := os.WriteFile(featureFile, []byte("package feature\n"), 0o644); err != nil {
		t.Fatalf("write feature.go: %v", err)
	}
	runTestGit(t, wt.Path, "add", "feature.go")
	runTestGit(t, wt.Path, "commit", "-m", "add feature.go")

	// 1. Dirty main (tracked edit) must be rejected cleanly with German error.
	readmePath := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readmePath, []byte("# Zenit Ops\nuncommitted\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	dirtyRes, dirtyErr := MergeIntoMain(ctx, repo, wt.Branch)
	if dirtyErr == nil {
		t.Fatalf("expected MergeIntoMain to reject dirty main worktree")
	}
	if dirtyRes.Merged {
		t.Errorf("expected Merged=false when main is dirty")
	}
	if !strings.Contains(dirtyErr.Error(), "uncommittete") {
		t.Errorf("expected German dirty-main error message, got %q", dirtyErr.Error())
	}
	runTestGit(t, repo, "checkout", "--", "README.md")

	// Untracked files (Zenit's own .zenit-graph/ cache in the user's checkout) must not block the merge.
	if err := os.MkdirAll(filepath.Join(repo, ".zenit-graph"), 0o755); err != nil {
		t.Fatalf("mkdir .zenit-graph: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".zenit-graph", "graph.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write graph.json: %v", err)
	}

	// 2. Merging main into itself must be rejected.
	if _, err := MergeIntoMain(ctx, repo, "main"); err == nil {
		t.Fatalf("expected error when merging main into itself")
	}

	// 3. Clean main should merge successfully and bring feature.go into main.
	mergeRes, err := MergeIntoMain(ctx, repo, wt.Branch)
	if err != nil {
		t.Fatalf("MergeIntoMain failed: %v", err)
	}
	if !mergeRes.Merged {
		t.Errorf("expected Merged=true")
	}
	if mergeRes.SourceBranch != wt.Branch || mergeRes.TargetBranch != "main" {
		t.Errorf("unexpected branches in MergeResult: %+v", mergeRes)
	}
	if mergeRes.CommitSHA == "" {
		t.Errorf("expected non-empty CommitSHA")
	}
	if _, err := os.Stat(filepath.Join(repo, "feature.go")); err != nil {
		t.Fatalf("expected feature.go to appear in main after merge: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(repo, ".zenit-graph")); err != nil {
		t.Fatalf("remove .zenit-graph: %v", err)
	}

	// 4. Conflicting merge must automatically abort and leave main clean.
	conflictWT, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{
		Name: "conflict-branch",
	})
	if err != nil {
		t.Fatalf("Create conflict worktree failed: %v", err)
	}
	// Commit conflicting edit in conflictWT.
	if err := os.WriteFile(filepath.Join(conflictWT.Path, "README.md"), []byte("conflict from agent branch\n"), 0o644); err != nil {
		t.Fatalf("write README.md in conflictWT: %v", err)
	}
	runTestGit(t, conflictWT.Path, "add", "README.md")
	runTestGit(t, conflictWT.Path, "commit", "-m", "agent edit README")

	// Commit different edit on same line in main.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("conflict from main branch\n"), 0o644); err != nil {
		t.Fatalf("write README.md in main: %v", err)
	}
	runTestGit(t, repo, "add", "README.md")
	runTestGit(t, repo, "commit", "-m", "main edit README")

	conflictRes, conflictErr := MergeIntoMain(ctx, repo, conflictWT.Branch)
	if conflictErr == nil {
		t.Fatalf("expected merge conflict error")
	}
	if conflictRes.Merged {
		t.Errorf("expected Merged=false on conflict")
	}
	if !strings.Contains(conflictErr.Error(), "Merge-Konflikt") || !strings.Contains(conflictErr.Error(), "abgebrochen") {
		t.Errorf("expected German conflict auto-abort error, got %q", conflictErr.Error())
	}

	// Verify main repo has NO MERGE_HEAD and is completely clean!
	if _, _, mhErr := runGit(ctx, repo, "rev-parse", "-q", "--verify", "MERGE_HEAD"); mhErr == nil {
		t.Fatalf("main repo left in half-merged state: MERGE_HEAD still exists")
	}
	statusAfter := strings.TrimSpace(runTestGit(t, repo, "status", "--porcelain"))
	if statusAfter != "" {
		t.Fatalf("expected clean main repo after aborted merge conflict, got status: %q", statusAfter)
	}
}

func TestRemoveAndPrune(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// Refusing to remove the main worktree (even with force=true).
	if err := Remove(ctx, repo, repo, true); err == nil {
		t.Fatalf("expected Remove to refuse removing main worktree")
	}

	// Create two worktrees: one for Remove, one for Prune.
	wtRemove, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{Name: "to-remove"})
	if err != nil {
		t.Fatalf("Create to-remove failed: %v", err)
	}
	wtPrune, err := Create(ctx, dataDir, "ws1", repo, CreateRequest{Name: "to-prune"})
	if err != nil {
		t.Fatalf("Create to-prune failed: %v", err)
	}

	// Dirty worktree refuses non-force remove, succeeds with force=true.
	if err := os.WriteFile(filepath.Join(wtRemove.Path, "untracked.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatalf("write untracked.txt: %v", err)
	}
	if err := Remove(ctx, repo, wtRemove.Path, false); err == nil {
		t.Fatalf("expected Remove(force=false) to fail on dirty worktree")
	}
	if err := Remove(ctx, repo, wtRemove.Path, true); err != nil {
		t.Fatalf("Remove(force=true) failed: %v", err)
	}
	if _, err := os.Stat(wtRemove.Path); !os.IsNotExist(err) {
		t.Fatalf("expected removed worktree directory to not exist")
	}

	// Manually delete wtPrune directory to simulate stale worktree, then Prune.
	if err := os.RemoveAll(wtPrune.Path); err != nil {
		t.Fatalf("RemoveAll wtPrune: %v", err)
	}

	listBeforePrune, err := List(ctx, dataDir, "ws1", repo)
	if err != nil {
		t.Fatalf("List before prune failed: %v", err)
	}
	foundPrunable := false
	for _, wt := range listBeforePrune.Worktrees {
		if gitops.CanonicalizePath(wt.Path) == gitops.CanonicalizePath(wtPrune.Path) && wt.Prunable {
			foundPrunable = true
		}
	}
	if !foundPrunable {
		t.Errorf("expected deleted worktree to be marked Prunable=true in List: %+v", listBeforePrune.Worktrees)
	}

	pruneOut, err := Prune(ctx, repo)
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}
	if !strings.Contains(pruneOut, "Removing worktrees/") {
		t.Errorf("expected verbose prune output mentioning removed worktree, got %q", pruneOut)
	}

	listAfterPrune, err := List(ctx, dataDir, "ws1", repo)
	if err != nil {
		t.Fatalf("List after prune failed: %v", err)
	}
	if len(listAfterPrune.Worktrees) != 1 || !listAfterPrune.Worktrees[0].IsMain {
		t.Errorf("expected only main worktree remaining after Remove+Prune, got %+v", listAfterPrune.Worktrees)
	}
}

func TestSecurityValidationAndProtectedClaudePaths(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	badCreates := []struct {
		desc string
		req  CreateRequest
	}{
		{"empty name", CreateRequest{Name: ""}},
		{"path traversal in name", CreateRequest{Name: "../escape"}},
		{"dotdot in name", CreateRequest{Name: "foo..bar"}},
		{"leading dash in name", CreateRequest{Name: "--orphan"}},
		{"shell metachar in name", CreateRequest{Name: "foo;rm -rf /"}},
		{"subshell in name", CreateRequest{Name: "$(whoami)"}},
		{"git dir in name", CreateRequest{Name: ".git"}},
		{"env file in name", CreateRequest{Name: ".env"}},
		{"leading dash in branch", CreateRequest{Name: "ok", Branch: "-b"}},
		{"dotdot in branch", CreateRequest{Name: "ok", Branch: "agent/a..b"}},
		{"shell meta in branch", CreateRequest{Name: "ok", Branch: "agent/foo|bar"}},
		{"git in branch", CreateRequest{Name: "ok", Branch: "agent/.git/config"}},
		{"leading dash in baseRef", CreateRequest{Name: "ok", BaseRef: "--exec=evil"}},
		{"dotdot in baseRef", CreateRequest{Name: "ok", BaseRef: "HEAD..main"}},
		{"shell meta in baseRef", CreateRequest{Name: "ok", BaseRef: "HEAD;id"}},
	}

	for _, tc := range badCreates {
		t.Run("Create_"+tc.desc, func(t *testing.T) {
			if _, err := Create(ctx, dataDir, "ws1", repo, tc.req); err == nil {
				t.Errorf("expected Create(%s) to fail, but succeeded", tc.desc)
			}
		})
	}

	// Protected paths rejected across all entrypoints.
	gitDir := filepath.Join(repo, ".git")
	envFile := filepath.Join(repo, ".env")

	if _, err := List(ctx, gitDir, "ws1", repo); err == nil {
		t.Errorf("expected List with protected dataDir to fail")
	}
	if _, err := Diff(ctx, gitDir, 1024); err == nil {
		t.Errorf("expected Diff on .git path to fail")
	}
	if err := Remove(ctx, repo, gitDir, true); err == nil {
		t.Errorf("expected Remove on .git path to fail")
	}
	if err := Remove(ctx, repo, envFile, true); err == nil {
		t.Errorf("expected Remove on .env path to fail")
	}
	if err := Remove(ctx, repo, "--force", true); err == nil {
		t.Errorf("expected Remove with flag-like wtPath to fail")
	}
	if _, err := MergeIntoMain(ctx, repo, "--no-commit"); err == nil {
		t.Errorf("expected MergeIntoMain with leading dash branch to fail")
	}
	if _, err := MergeIntoMain(ctx, repo, "agent/foo;touch pwned"); err == nil {
		t.Errorf("expected MergeIntoMain with shell metachar branch to fail")
	}
}

func TestMergeIntoMainWithoutGitIdentity(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	runTestGit(t, repo, "config", "--unset", "user.name")
	runTestGit(t, repo, "config", "--unset", "user.email")
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("XDG_CONFIG_HOME", emptyHome)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(emptyHome, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	for _, strategy := range []string{"no-ff", "squash"} {
		wt, err := Create(ctx, t.TempDir(), "ws1", repo, CreateRequest{Name: "noident-" + strategy})
		if err != nil {
			t.Fatalf("Create failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wt.Path, strategy+".go"), []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, wt.Path, "add", ".")
		runTestGit(t, wt.Path, "-c", "user.name=Setup", "-c", "user.email=setup@local", "commit", "-m", "feature")

		res, err := MergeIntoMain(ctx, repo, wt.Branch, MergeOptions{Strategy: strategy})
		if err != nil || !res.Merged {
			t.Fatalf("%s merge without git identity failed: %v (%+v)", strategy, err, res)
		}
		if _, err := os.Stat(filepath.Join(repo, strategy+".go")); err != nil {
			t.Fatalf("%s merge did not bring the file into main: %v", strategy, err)
		}
	}
}
