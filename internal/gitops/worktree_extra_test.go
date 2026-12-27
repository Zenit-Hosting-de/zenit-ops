package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func wtExtraRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
		"GIT_AUTHOR_NAME=Worktree Extra Test",
		"GIT_AUTHOR_EMAIL=wt-extra@zenit.local",
		"GIT_COMMITTER_NAME=Worktree Extra Test",
		"GIT_COMMITTER_EMAIL=wt-extra@zenit.local",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return string(out)
}

func wtExtraInitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	wtExtraRunGit(t, dir, "init", "-b", "main")
	wtExtraRunGit(t, dir, "config", "user.name", "Worktree Extra Test")
	wtExtraRunGit(t, dir, "config", "user.email", "wt-extra@zenit.local")
	wtExtraRunGit(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, dir, "add", "README.md")
	wtExtraRunGit(t, dir, "commit", "-m", "initial")
	return dir
}

func TestGitOpsWorktreeExtraBranchSuffixSanitization(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: "session"},
		{name: "whitespace only", in: "   \t\n  ", want: "session"},
		{name: "punctuation only", in: "///...***---___!!!", want: "session"},
		{name: "unicode only", in: "ÄÖÜß日本語", want: "session"},
		{name: "uppercase and digits", in: "Task-42_APIv2", want: "task-42-apiv2"},
		{name: "leading and trailing separators", in: "---foo/bar---", want: "foo-bar"},
		{name: "collapse consecutive separators", in: "a   b___c..d/e@@f", want: "a-b-c-d-e-f"},
		{name: "unicode mixed with ascii", in: "café-über_2026", want: "caf-ber-2026"},
		{name: "exact 36 chars", in: strings.Repeat("a", 36), want: strings.Repeat("a", 36)},
		{name: "truncate above 36 chars", in: strings.Repeat("a", 40) + "z", want: strings.Repeat("a", 36)},
		{name: "trim trailing dash after 36 char cap", in: strings.Repeat("a", 35) + "-bbbb", want: strings.Repeat("a", 35)},
		{name: "mixed separator before cap", in: strings.Repeat("b", 34) + "  cc", want: strings.Repeat("b", 34) + "-c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeBranchSuffix(tc.in)
			if got != tc.want {
				t.Fatalf("sanitizeBranchSuffix(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if len(got) > 36 {
				t.Fatalf("sanitizeBranchSuffix(%q) exceeded 36 bytes: %q (%d)", tc.in, got, len(got))
			}
		})
	}

	// Verify EnsureWorktree defaults empty prefix, applies sanitized suffix, and preserves repo subdir.
	ctx := context.Background()
	repo := wtExtraInitRepo(t)
	subdir := filepath.Join(repo, "apps", "backend")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, repo, "add", "-A")
	wtExtraRunGit(t, repo, "commit", "-m", "add subdir")

	wtBase := t.TempDir()
	res, err := EnsureWorktree(ctx, subdir, wtBase, "  ", "  My Task / #99!  ")
	if err != nil {
		t.Fatalf("EnsureWorktree subdir failed: %v", err)
	}
	t.Cleanup(func() { _ = RemoveWorktree(ctx, repo, res.WorktreeRoot) })

	if res.Branch != "feat/agent-my-task-99" {
		t.Fatalf("Branch = %q, want feat/agent-my-task-99", res.Branch)
	}
	wantRoot := filepath.Join(wtBase, "my-task-99")
	if canonicalizePath(res.WorktreeRoot) != canonicalizePath(wantRoot) {
		t.Fatalf("WorktreeRoot = %q, want %q", res.WorktreeRoot, wantRoot)
	}
	wantWorkDir := filepath.Join(wantRoot, "apps", "backend")
	if canonicalizePath(res.WorkDir) != canonicalizePath(wantWorkDir) {
		t.Fatalf("WorkDir = %q, want %q", res.WorkDir, wantWorkDir)
	}
	if res.BaseBranch != "main" || res.Reused {
		t.Fatalf("unexpected BaseBranch=%q Reused=%v", res.BaseBranch, res.Reused)
	}

	// Repo root call sets WorkDir == WorktreeRoot.
	resRoot, err := EnsureWorktree(ctx, repo, wtBase, "feat/custom-", "///")
	if err != nil {
		t.Fatalf("EnsureWorktree root failed: %v", err)
	}
	t.Cleanup(func() { _ = RemoveWorktree(ctx, repo, resRoot.WorktreeRoot) })

	if resRoot.Branch != "feat/custom-session" {
		t.Fatalf("Branch = %q, want feat/custom-session", resRoot.Branch)
	}
	if resRoot.WorkDir != resRoot.WorktreeRoot {
		t.Fatalf("expected WorkDir == WorktreeRoot, got WorkDir=%q WorktreeRoot=%q", resRoot.WorkDir, resRoot.WorktreeRoot)
	}
}

func TestGitOpsWorktreeExtraSubpathContainment(t *testing.T) {
	base := t.TempDir()
	sep := string(filepath.Separator)

	cases := []struct {
		name   string
		base   string
		target string
		want   bool
	}{
		{name: "empty base", base: "", target: filepath.Join(base, "child"), want: false},
		{name: "empty target", base: base, target: "", want: false},
		{name: "same path", base: base, target: base, want: false},
		{name: "direct child", base: base, target: filepath.Join(base, "wt-1"), want: true},
		{name: "nested child", base: base, target: filepath.Join(base, "group", "wt-1"), want: true},
		{name: "dotdot hidden filename inside base", base: base, target: filepath.Join(base, "..hidden"), want: true},
		{name: "sibling with matching prefix", base: base, target: base + "-evil", want: false},
		{name: "sibling child with matching prefix", base: base, target: filepath.Join(base+"2", "wt-1"), want: false},
		{name: "parent directory", base: filepath.Join(base, "sub"), target: base, want: false},
		{name: "traversal escape", base: base, target: filepath.Join(base, "..", "outside"), want: false},
		{name: "traversal back to base", base: base, target: filepath.Join(base, "child", ".."), want: false},
		{name: "relative base and abs target", base: "relative/base", target: filepath.Join(base, "child"), want: false},
		{name: "abs base and relative target", base: base, target: "relative/child", want: false},
		{name: "root contains child", base: sep, target: filepath.Join(sep, "tmp"), want: true},
		{name: "root does not contain root", base: sep, target: sep, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isStrictSubpath(tc.base, tc.target); got != tc.want {
				t.Fatalf("isStrictSubpath(%q, %q) = %v, want %v", tc.base, tc.target, got, tc.want)
			}
		})
	}

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	repo := canonicalizePath(wtExtraInitRepo(t))
	repoWTBase := filepath.Join(repo, ".zenit-worktrees")
	regBase := canonicalizePath(t.TempDir())
	RegisterManagedWorktreeBase("")
	RegisterManagedWorktreeBase("   ")
	RegisterManagedWorktreeBase(regBase)
	t.Cleanup(func() { managedWorktreeBases.Delete(regBase) })

	defaultWTBase := canonicalizePath(filepath.Join(fakeHome, ".zenit-ops", "worktrees"))
	nestedRepoInManaged := filepath.Join(repoWTBase, "nested-main-repo")
	if err := os.MkdirAll(filepath.Join(nestedRepoInManaged, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedRepoInReg := filepath.Join(regBase, "nested-reg-repo")
	if err := os.MkdirAll(filepath.Join(nestedRepoInReg, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedRepoInHome := filepath.Join(defaultWTBase, "nested-home-repo")
	if err := os.MkdirAll(filepath.Join(nestedRepoInHome, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkedWTInReg := filepath.Join(regBase, "linked-wt")
	if err := os.MkdirAll(linkedWTInReg, 0o755); err != nil {
		t.Fatal(err)
	}
	// A linked worktree has a .git file (not directory), so it remains eligible for fallback cleanup.
	if err := os.WriteFile(filepath.Join(linkedWTInReg, ".git"), []byte("gitdir: /some/path\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fallbackCases := []struct {
		name   string
		target string
		want   bool
	}{
		{name: "empty target", target: "", want: false},
		{name: "root target", target: sep, want: false},
		{name: "repo root", target: repo, want: false},
		{name: "repo wt base itself", target: repoWTBase, want: false},
		{name: "repo wt sibling", target: filepath.Join(repo, ".zenit-worktrees-evil", "wt"), want: false},
		{name: "repo wt strict child", target: filepath.Join(repoWTBase, "wt-1"), want: true},
		{name: "registered base itself", target: regBase, want: false},
		{name: "registered base sibling", target: filepath.Join(regBase+"-other", "wt-1"), want: false},
		{name: "registered base strict child", target: filepath.Join(regBase, "wt-1"), want: true},
		{name: "registered base linked .git file", target: linkedWTInReg, want: true},
		{name: "default home wt base itself", target: defaultWTBase, want: false},
		{name: "default home wt sibling", target: filepath.Join(fakeHome, ".zenit-ops", "worktrees-old", "wt"), want: false},
		{name: "default home wt strict child", target: filepath.Join(defaultWTBase, "wt-1"), want: true},
		{name: "dotgit dir inside repo wt base", target: nestedRepoInManaged, want: false},
		{name: "dotgit dir inside registered base", target: nestedRepoInReg, want: false},
		{name: "dotgit dir inside home wt base", target: nestedRepoInHome, want: false},
		{name: "arbitrary outside dir", target: t.TempDir(), want: false},
	}
	for _, tc := range fallbackCases {
		t.Run("fallback/"+tc.name, func(t *testing.T) {
			if got := isManagedWorktreeFallbackTarget(repo, tc.target); got != tc.want {
				t.Fatalf("isManagedWorktreeFallbackTarget(%q, %q) = %v, want %v", repo, tc.target, got, tc.want)
			}
		})
	}
}

func TestGitOpsWorktreeExtraSymlinkAndProtectedPathRejection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics require POSIX permissions on Windows")
	}

	ctx := context.Background()
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	parentOfRepo := t.TempDir()
	repo := filepath.Join(parentOfRepo, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, repo, "init", "-b", "main")
	wtExtraRunGit(t, repo, "config", "user.name", "Worktree Extra Test")
	wtExtraRunGit(t, repo, "config", "user.email", "wt-extra@zenit.local")
	wtExtraRunGit(t, repo, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# main repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, repo, "add", "README.md")
	wtExtraRunGit(t, repo, "commit", "-m", "initial")

	// 1. EnsureWorktree rejects a symlinked wtRoot escaping worktreeBaseDir.
	wtBase := t.TempDir()
	outsideDir := t.TempDir()
	outsideSentinel := filepath.Join(outsideDir, "keep.txt")
	if err := os.WriteFile(outsideSentinel, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	escapedWT := filepath.Join(wtBase, "escape-wt")
	if err := os.Symlink(outsideDir, escapedWT); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureWorktree(ctx, repo, wtBase, "feat/agent-", "escape-wt"); err == nil || !strings.Contains(err.Error(), "outside worktreeBaseDir") {
		t.Fatalf("expected EnsureWorktree to reject symlink escape, got %v", err)
	}
	if _, err := os.Stat(outsideSentinel); err != nil {
		t.Fatalf("outside sentinel must remain intact: %v", err)
	}

	// 2. EnsureWorktree works when worktreeBaseDir itself is a valid symlink to a real directory.
	realBase := t.TempDir()
	linkBase := filepath.Join(t.TempDir(), "wt-link-base")
	if err := os.Symlink(realBase, linkBase); err != nil {
		t.Fatal(err)
	}
	resLink, err := EnsureWorktree(ctx, repo, linkBase, "feat/agent-", "via-symlink")
	if err != nil {
		t.Fatalf("EnsureWorktree via symlinked base dir failed: %v", err)
	}
	if !isStrictSubpath(canonicalizePath(realBase), canonicalizePath(resLink.WorktreeRoot)) {
		t.Fatalf("expected %q to stay inside %q", resLink.WorktreeRoot, realBase)
	}
	if err := RemoveWorktree(ctx, repo, resLink.WorktreeRoot); err != nil {
		t.Fatalf("RemoveWorktree via symlinked base dir failed: %v", err)
	}
	t.Cleanup(func() { managedWorktreeBases.Delete(canonicalizePath(realBase)) })

	// 3. RemoveWorktree refuses protected paths and symlinks resolving to protected/external paths.
	repoWTBase := filepath.Join(repo, ".zenit-worktrees")
	if err := os.MkdirAll(repoWTBase, 0o755); err != nil {
		t.Fatal(err)
	}
	regBase := t.TempDir()
	RegisterManagedWorktreeBase(regBase)
	t.Cleanup(func() { managedWorktreeBases.Delete(canonicalizePath(regBase)) })

	linkToOutsideRepo := filepath.Join(repoWTBase, "link-outside")
	if err := os.Symlink(outsideDir, linkToOutsideRepo); err != nil {
		t.Fatal(err)
	}
	linkToOutsideReg := filepath.Join(regBase, "link-outside")
	if err := os.Symlink(outsideDir, linkToOutsideReg); err != nil {
		t.Fatal(err)
	}
	linkToRepo := filepath.Join(repoWTBase, "link-repo")
	if err := os.Symlink(repo, linkToRepo); err != nil {
		t.Fatal(err)
	}
	linkToAncestor := filepath.Join(repoWTBase, "link-ancestor")
	if err := os.Symlink(parentOfRepo, linkToAncestor); err != nil {
		t.Fatal(err)
	}
	linkToHome := filepath.Join(repoWTBase, "link-home")
	if err := os.Symlink(fakeHome, linkToHome); err != nil {
		t.Fatal(err)
	}
	nestedGitRepo := filepath.Join(repoWTBase, "nested-git-repo")
	if err := os.MkdirAll(filepath.Join(nestedGitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedGitRepo, "data.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedGitInReg := filepath.Join(regBase, "nested-git-reg")
	if err := os.MkdirAll(filepath.Join(nestedGitInReg, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	protectedCases := []struct {
		name    string
		target  string
		wantSub string
	}{
		{name: "leading dash", target: "--force", wantSub: "cannot start with '-'"},
		{name: "root", target: string(filepath.Separator), wantSub: "unsafe worktree path"},
		{name: "dot", target: ".", wantSub: "main repository or its ancestor"},
		{name: "home dir", target: fakeHome, wantSub: "home directory"},
		{name: "symlink to home dir", target: linkToHome, wantSub: "home directory"},
		{name: "main repo", target: repo, wantSub: "main repository or its ancestor"},
		{name: "symlink to main repo", target: linkToRepo, wantSub: "main repository or its ancestor"},
		{name: "ancestor of main repo", target: parentOfRepo, wantSub: "main repository or its ancestor"},
		{name: "symlink to ancestor", target: linkToAncestor, wantSub: "main repository or its ancestor"},
		{name: "outside dir", target: outsideDir, wantSub: "outside managed worktree directories"},
		{name: "symlink escape inside repo wt base", target: linkToOutsideRepo, wantSub: "outside managed worktree directories"},
		{name: "symlink escape inside registered base", target: linkToOutsideReg, wantSub: "outside managed worktree directories"},
		{name: "nested git repo inside repo wt base", target: nestedGitRepo, wantSub: "outside managed worktree directories"},
		{name: "nested git repo inside registered base", target: nestedGitInReg, wantSub: "outside managed worktree directories"},
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	for _, tc := range protectedCases {
		t.Run(tc.name, func(t *testing.T) {
			err := RemoveWorktree(ctx, repo, tc.target)
			if err == nil {
				t.Fatalf("expected RemoveWorktree(%q) to fail", tc.target)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("RemoveWorktree(%q) error = %q, want substring %q", tc.target, err.Error(), tc.wantSub)
			}
		})
	}
	for _, preserved := range []string{outsideSentinel, filepath.Join(repo, "README.md"), filepath.Join(nestedGitRepo, "data.txt")} {
		if _, err := os.Stat(preserved); err != nil {
			t.Fatalf("protected path %q was harmed: %v", preserved, err)
		}
	}

	// Empty and whitespace worktree paths are safe no-ops.
	if err := RemoveWorktree(ctx, repo, ""); err != nil {
		t.Fatalf("RemoveWorktree empty = %v", err)
	}
	if err := RemoveWorktree(ctx, repo, "   "); err != nil {
		t.Fatalf("RemoveWorktree whitespace = %v", err)
	}

	// 4. Dependency symlink handling in EnsureWorktree & safe unlink on RemoveWorktree.
	depRepo := wtExtraInitRepo(t)
	if err := os.WriteFile(filepath.Join(depRepo, ".gitignore"), []byte("frontend/node_modules\nweb/node_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(depRepo, "frontend", "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depRepo, "frontend", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	feSentinel := filepath.Join(depRepo, "frontend", "node_modules", "dep.js")
	if err := os.WriteFile(feSentinel, []byte("module.exports = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Root node_modules is intentionally NOT gitignored, so it must NOT be linked.
	if err := os.MkdirAll(filepath.Join(depRepo, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	// web/node_modules exists in repo, but web/ parent is absent in worktree, so it must be skipped.
	if err := os.MkdirAll(filepath.Join(depRepo, "web", "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, depRepo, "add", ".gitignore", "frontend/package.json")
	wtExtraRunGit(t, depRepo, "commit", "-m", "add gitignore and frontend")

	// Empty / identical arguments to linkWorktreeDependencies are safe no-ops.
	linkWorktreeDependencies(ctx, "", depRepo)
	linkWorktreeDependencies(ctx, depRepo, "")
	linkWorktreeDependencies(ctx, depRepo, depRepo)

	depWT, err := EnsureWorktree(ctx, depRepo, wtBase, "feat/deps-", "links")
	if err != nil {
		t.Fatalf("EnsureWorktree depRepo failed: %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(depWT.WorktreeRoot, "frontend", "node_modules")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected gitignored frontend/node_modules symlink in worktree, fi=%v err=%v", fi, err)
	}
	if _, err := os.Lstat(filepath.Join(depWT.WorktreeRoot, "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("expected unignored root node_modules NOT to be symlinked, err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(depWT.WorktreeRoot, "web", "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("expected web/node_modules NOT to be symlinked without web/ parent, err=%v", err)
	}

	// Pre-existing non-symlink destination must not be replaced by linkWorktreeDependencies.
	if err := os.Remove(filepath.Join(depWT.WorktreeRoot, "frontend", "node_modules")); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(depWT.WorktreeRoot, "frontend", "node_modules")
	if err := os.WriteFile(marker, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkWorktreeDependencies(ctx, depRepo, depWT.WorktreeRoot)
	if fi, err := os.Lstat(marker); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("expected pre-existing destination not to be overwritten by symlink, fi=%v err=%v", fi, err)
	}
	_ = os.Remove(marker)
	linkWorktreeDependencies(ctx, depRepo, depWT.WorktreeRoot)

	if err := RemoveWorktree(ctx, depRepo, depWT.WorktreeRoot); err != nil {
		t.Fatalf("RemoveWorktree depWT failed: %v", err)
	}
	if _, err := os.Stat(feSentinel); err != nil {
		t.Fatalf("source frontend/node_modules sentinel must remain intact after RemoveWorktree: %v", err)
	}
}

func TestGitOpsWorktreeExtraCreationErrors(t *testing.T) {
	ctx := context.Background()
	repo := wtExtraInitRepo(t)
	wtBase := t.TempDir()

	// Invalid worktreeBaseDir values.
	for _, badBase := range []string{"", "   ", "-flag", "--base=/tmp/x"} {
		if _, err := EnsureWorktree(ctx, repo, badBase, "feat/", "ok"); err == nil {
			t.Fatalf("expected EnsureWorktree to reject worktreeBaseDir %q", badBase)
		}
	}

	// Invalid branchPrefix values (flag-like, whitespace, control chars).
	for _, badPrefix := range []string{"-x", "--branch", "feat/ a", "feat/\ta", "feat/\na", "feat/\x00a", "feat/\x7fa"} {
		if _, err := EnsureWorktree(ctx, repo, wtBase, badPrefix, "ok"); err == nil {
			t.Fatalf("expected EnsureWorktree to reject branchPrefix %q", badPrefix)
		}
	}

	// Invalid target branch names rejected by hbValidateBranchName.
	for _, badBranchPrefix := range []string{
		".hidden/",
		"/leading/",
		"feat/..bad/",
		"feat//double/",
		"feat/@{0}/",
		"feat/.dot/",
		"feat/tilde~/",
		"feat/caret^/",
		"feat/colon:/",
		"feat/qmark?/",
		"feat/star*/",
		"feat/bracket[/",
		`feat/slash\/`,
		strings.Repeat("a", 260),
	} {
		if _, err := EnsureWorktree(ctx, repo, wtBase, badBranchPrefix, "ok"); err == nil {
			t.Fatalf("expected EnsureWorktree to reject invalid branchPrefix %q", badBranchPrefix)
		}
	}

	// Non-git and non-existent repoPath.
	if _, err := EnsureWorktree(ctx, t.TempDir(), wtBase, "feat/", "ok"); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Fatalf("expected not a git repository error, got %v", err)
	}
	if _, err := EnsureWorktree(ctx, filepath.Join(t.TempDir(), "missing"), wtBase, "feat/", "ok"); err == nil {
		t.Fatalf("expected error for non-existent repoPath")
	}

	// worktreeBaseDir points to an existing regular file -> MkdirAll error.
	baseFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(baseFile, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureWorktree(ctx, repo, baseFile, "feat/", "ok"); err == nil || !strings.Contains(err.Error(), "create worktree base dir") {
		t.Fatalf("expected create worktree base dir error, got %v", err)
	}

	// Unborn repository (no commits yet) -> git worktree add -b fails.
	unborn := t.TempDir()
	wtExtraRunGit(t, unborn, "init", "-b", "main")
	if _, err := EnsureWorktree(ctx, unborn, wtBase, "feat/agent-", "unborn"); err == nil || !strings.Contains(err.Error(), "git worktree add -b") {
		t.Fatalf("expected git worktree add -b error on unborn repo, got %v", err)
	}

	// Branch already exists and is currently checked out in main repo -> git worktree add existing branch fails.
	wtExtraRunGit(t, repo, "checkout", "-b", "feat/agent-busy")
	if _, err := EnsureWorktree(ctx, repo, wtBase, "feat/agent-", "busy"); err == nil || !strings.Contains(err.Error(), "git worktree add existing branch") {
		t.Fatalf("expected git worktree add existing branch error, got %v", err)
	}
	wtExtraRunGit(t, repo, "checkout", "main")

	// Existing wtRoot belonging to a different repository is rejected without harming it.
	foreignRepo := wtExtraInitRepo(t)
	sharedBase := t.TempDir()
	foreignWT, err := EnsureWorktree(ctx, foreignRepo, sharedBase, "feat/foreign-", "collision")
	if err != nil {
		t.Fatalf("EnsureWorktree foreignRepo failed: %v", err)
	}
	t.Cleanup(func() { _ = RemoveWorktree(ctx, foreignRepo, foreignWT.WorktreeRoot) })
	if _, err := EnsureWorktree(ctx, repo, sharedBase, "feat/agent-", "collision"); err == nil || !strings.Contains(err.Error(), "different git repository") {
		t.Fatalf("expected foreign repo collision error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(foreignWT.WorktreeRoot, "README.md")); err != nil {
		t.Fatalf("foreign worktree was harmed: %v", err)
	}

	// Existing wtRoot is a regular file (cannot reuse or add worktree at that path).
	fileWTBase := t.TempDir()
	blockingFile := filepath.Join(fileWTBase, "file-wt")
	if err := os.WriteFile(blockingFile, []byte("blocker"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureWorktree(ctx, repo, fileWTBase, "feat/agent-", "file-wt"); err == nil {
		t.Fatalf("expected EnsureWorktree to fail when wtRoot is a regular file")
	}

	// Stale non-git directory at wtRoot is cleaned up and replaced with a valid worktree.
	staleWTBase := t.TempDir()
	staleDir := filepath.Join(staleWTBase, "stale-recover")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "junk.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered, err := EnsureWorktree(ctx, repo, staleWTBase, "feat/agent-", "stale-recover")
	if err != nil || recovered.Reused {
		t.Fatalf("expected stale non-git dir recovery with Reused=false, got res=%+v err=%v", recovered, err)
	}
	t.Cleanup(func() { _ = RemoveWorktree(ctx, repo, recovered.WorktreeRoot) })
	if _, err := os.Stat(filepath.Join(recovered.WorktreeRoot, "junk.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected stale junk.txt to be removed on recovery")
	}

	// Cancelled context returns an error.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := EnsureWorktree(cancelledCtx, repo, wtBase, "feat/agent-", "cancelled"); err == nil {
		t.Fatalf("expected EnsureWorktree to fail with cancelled context")
	}
}

func TestGitOpsWorktreeExtraCleanupErrors(t *testing.T) {
	ctx := context.Background()
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	nonGitRepo := t.TempDir()

	// 1. Outside managed base with invalid repoPath: refused and preserved.
	outsideDir := t.TempDir()
	keep := filepath.Join(outsideDir, "keep.txt")
	if err := os.WriteFile(keep, []byte("stay"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, nonGitRepo, outsideDir); err == nil || !strings.Contains(err.Error(), "outside managed worktree directories") {
		t.Fatalf("expected outside fallback refusal, got %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("expected outside keep.txt to remain: %v", err)
	}

	// 2. Non-existent path outside managed base returns an error.
	missingOutside := filepath.Join(t.TempDir(), "does-not-exist")
	if err := RemoveWorktree(ctx, nonGitRepo, missingOutside); err == nil || !strings.Contains(err.Error(), "outside managed worktree directories") {
		t.Fatalf("expected refusal for missing outside path, got %v", err)
	}

	// 3. Strictly inside registered managed base: orphan and already-missing paths succeed.
	regBase := t.TempDir()
	RegisterManagedWorktreeBase(regBase)
	t.Cleanup(func() { managedWorktreeBases.Delete(canonicalizePath(regBase)) })

	orphan := filepath.Join(regBase, "orphan-wt")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, nonGitRepo, orphan); err != nil {
		t.Fatalf("expected registered managed orphan removal to succeed, got %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("expected orphan dir to be removed")
	}
	if err := RemoveWorktree(ctx, nonGitRepo, filepath.Join(regBase, "already-gone")); err != nil {
		t.Fatalf("expected already-missing managed worktree cleanup to succeed, got %v", err)
	}

	// 4. Strictly inside ~/.zenit-ops/worktrees succeeds, while base itself and nested .git dir are refused.
	defaultWTBase := filepath.Join(fakeHome, ".zenit-ops", "worktrees")
	homeOrphan := filepath.Join(defaultWTBase, "orphan-home-wt")
	if err := os.MkdirAll(homeOrphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, nonGitRepo, homeOrphan); err != nil {
		t.Fatalf("expected ~/.zenit-ops/worktrees orphan cleanup to succeed, got %v", err)
	}
	if err := RemoveWorktree(ctx, nonGitRepo, defaultWTBase); err == nil || !strings.Contains(err.Error(), "outside managed worktree directories") {
		t.Fatalf("expected refusal when removing ~/.zenit-ops/worktrees base itself, got %v", err)
	}
	homeNestedRepo := filepath.Join(defaultWTBase, "nested-repo")
	if err := os.MkdirAll(filepath.Join(homeNestedRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, nonGitRepo, homeNestedRepo); err == nil || !strings.Contains(err.Error(), "outside managed worktree directories") {
		t.Fatalf("expected refusal for nested .git dir inside ~/.zenit-ops/worktrees, got %v", err)
	}

	// 5. Fallback os.RemoveAll failure is wrapped and returned.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		roParent := filepath.Join(regBase, "ro-parent")
		roWT := filepath.Join(roParent, "stuck-wt")
		if err := os.MkdirAll(roWT, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(roWT, "locked.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(roWT, 0o555); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(roParent, 0o555); err != nil {
			_ = os.Chmod(roWT, 0o755)
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(roParent, 0o755)
			_ = os.Chmod(roWT, 0o755)
		})
		if err := RemoveWorktree(ctx, nonGitRepo, roWT); err == nil || !strings.Contains(err.Error(), "remove managed worktree") {
			t.Fatalf("expected remove managed worktree error for read-only dir, got %v", err)
		}
	}
}

func TestGitOpsWorktreeExtraTrailingSlashGitignoreLinking(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics require POSIX permissions on Windows")
	}

	ctx := context.Background()
	repo := wtExtraInitRepo(t)
	wtBase := t.TempDir()

	// Directory-only patterns (with trailing '/') must link cleanly before directories exist
	// in the worktree and keep git status clean; contents-only patterns ('/*' / '/**') must not.
	gitignore := strings.Join([]string{
		"/node_modules/",
		"frontend/node_modules/",
		"web/node_modules/*",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(gitignore), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		filepath.Join(repo, "node_modules"),
		filepath.Join(repo, "frontend", "node_modules"),
		filepath.Join(repo, "web", "node_modules"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rootSentinel := filepath.Join(repo, "node_modules", "root.js")
	feSentinel := filepath.Join(repo, "frontend", "node_modules", "fe.js")
	if err := os.WriteFile(rootSentinel, []byte("module.exports = 'root';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(feSentinel, []byte("module.exports = 'fe';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "frontend", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "web", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtExtraRunGit(t, repo, "add", ".gitignore", "frontend/package.json", "web/package.json")
	wtExtraRunGit(t, repo, "commit", "-m", "add trailing-slash gitignore rules")

	// Seed info/exclude without a trailing newline to verify clean append + deduplication.
	excludePath := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("# local exclude"), 0o644); err != nil {
		t.Fatal(err)
	}

	wt, err := EnsureWorktree(ctx, repo, wtBase, "feat/slash-", "deps")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}
	t.Cleanup(func() { _ = RemoveWorktree(ctx, repo, wt.WorktreeRoot) })

	for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules")} {
		dst := filepath.Join(wt.WorktreeRoot, rel)
		fi, lErr := os.Lstat(dst)
		if lErr != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected %s to be symlinked for trailing-slash .gitignore rule, fi=%v err=%v", rel, fi, lErr)
		}
	}
	if _, err := os.Lstat(filepath.Join(wt.WorktreeRoot, "web", "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("expected web/node_modules (contents-only '/*' rule) NOT to be symlinked, err=%v", err)
	}

	// Worktree and main repo git status must both remain completely clean.
	wtStatus := Status(ctx, wt.WorktreeRoot)
	if !wtStatus.Clean {
		t.Fatalf("expected clean worktree status after linking trailing-slash node_modules, got changed=%+v", wtStatus.ChangedFiles)
	}
	repoStatus := Status(ctx, repo)
	if !repoStatus.Clean {
		t.Fatalf("expected clean main repo status, got changed=%+v", repoStatus.ChangedFiles)
	}

	// Re-running ensureGitInfoExclude must not duplicate entries and must preserve prior lines.
	if err := ensureGitInfoExclude(ctx, wt.WorktreeRoot, "/frontend/node_modules"); err != nil {
		t.Fatalf("ensureGitInfoExclude repeat failed: %v", err)
	}
	excludeRaw, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	excludeText := string(excludeRaw)
	if !strings.HasPrefix(excludeText, "# local exclude\n") {
		t.Fatalf("expected existing info/exclude line preserved with newline separator, got %q", excludeText)
	}
	if got := strings.Count(excludeText, "/frontend/node_modules"); got != 1 {
		t.Fatalf("expected /frontend/node_modules once in info/exclude, got %d:\n%s", got, excludeText)
	}
	if got := strings.Count(excludeText, "/node_modules"); got != 2 {
		// Expected exact entries: "/node_modules" and "/frontend/node_modules".
		t.Fatalf("expected /node_modules substring twice (root + frontend), got %d:\n%s", got, excludeText)
	}

	// Verify negated and /** directory patterns are rejected by isWorktreeDirIgnored.
	negRepo := wtExtraInitRepo(t)
	if err := os.WriteFile(filepath.Join(negRepo, ".gitignore"), []byte("node_modules/\n!node_modules/\nfrontend/node_modules/**\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isWorktreeDirIgnored(ctx, negRepo, "node_modules") {
		t.Fatal("expected negated node_modules/ rule not to be treated as ignored")
	}
	if isWorktreeDirIgnored(ctx, negRepo, "frontend/node_modules") {
		t.Fatal("expected contents-only frontend/node_modules/** rule not to be treated as ignored")
	}

	if err := RemoveWorktree(ctx, repo, wt.WorktreeRoot); err != nil {
		t.Fatalf("RemoveWorktree failed: %v", err)
	}
	for _, sentinel := range []string{rootSentinel, feSentinel} {
		if _, err := os.Stat(sentinel); err != nil {
			t.Fatalf("source sentinel %q must remain intact after RemoveWorktree: %v", sentinel, err)
		}
	}
}
