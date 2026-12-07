package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestContractDiffDetectsAPIChanges(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	run("init")
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "api", "servers.go"), []byte("package api\ntype ServerDTO struct { ID string }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "internal", "helper.go"), []byte("package internal\nfunc A() {}\n"), 0o644)
	run("add", "-A")
	run("commit", "-m", "init")

	// 1. Modify only internal file -> no contract change
	_ = os.WriteFile(filepath.Join(dir, "internal", "helper.go"), []byte("package internal\nfunc A() { _ = 1 }\n"), 0o644)
	resNoAPI := ContractDiff(context.Background(), dir, "CONTRACTS.md", []string{"api/"})
	if resNoAPI.HasContractChange {
		t.Fatalf("expected no contract change for internal helper edit, got %+v", resNoAPI)
	}

	// 2. Modify API DTO file -> contract change detected with unified diff!
	_ = os.WriteFile(filepath.Join(dir, "api", "servers.go"), []byte("package api\ntype ServerDTO struct { ID string; Status string }\n"), 0o644)
	resAPI := ContractDiff(context.Background(), dir, "CONTRACTS.md", []string{"api/"})
	if !resAPI.HasContractChange || len(resAPI.ChangedFiles) != 1 || resAPI.ChangedFiles[0] != "api/servers.go" {
		t.Fatalf("expected api/servers.go contract change, got %+v", resAPI)
	}
	if !strings.Contains(resAPI.DiffExcerpt, "Status string") {
		t.Fatalf("expected unified diff excerpt to contain new field, got:\n%s", resAPI.DiffExcerpt)
	}
}

func TestEnsureWorktreeAndReviewDiff(t *testing.T) {
	repoDir := t.TempDir()
	wtBase := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	run(repoDir, "init")
	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	run(repoDir, "add", "-A")
	run(repoDir, "commit", "-m", "initial")

	// Simulate user editing a local file in their main working tree (must stay untouched!)
	_ = os.WriteFile(filepath.Join(repoDir, "local_wip.txt"), []byte("user editor work\n"), 0o644)

	wt, err := EnsureWorktree(context.Background(), repoDir, wtBase, "feat/agent-", "pipe-1-daemon")
	if err != nil {
		t.Fatalf("EnsureWorktree failed: %v", err)
	}
	if wt.Branch != "feat/agent-pipe-1-daemon" {
		t.Fatalf("unexpected worktree branch: %s", wt.Branch)
	}
	if _, err := os.Stat(filepath.Join(wt.WorkDir, "local_wip.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected user local_wip.txt NOT to leak into isolated worktree")
	}

	// Agent edits inside isolated worktree
	_ = os.WriteFile(filepath.Join(wt.WorkDir, "main.go"), []byte("package main\nfunc main() { println(\"daemon ok\") }\n"), 0o644)

	review := InspectReviewDiff(context.Background(), wt.WorkDir, wt.BaseBranch)
	if !review.HasChanges || len(review.ChangedFiles) != 1 || review.ChangedFiles[0].Path != "main.go" {
		t.Fatalf("expected main.go change in review diff, got %+v", review)
	}
	if !strings.Contains(review.Diff, "daemon ok") {
		t.Fatalf("expected diff to contain agent edit, got:\n%s", review.Diff)
	}

	// Verify user's main repo main.go is still completely untouched
	origBytes, _ := os.ReadFile(filepath.Join(repoDir, "main.go"))
	if strings.Contains(string(origBytes), "daemon ok") {
		t.Fatalf("agent edit leaked into user's primary working tree!")
	}

	// Verify reuse works on retry
	wt2, err := EnsureWorktree(context.Background(), repoDir, wtBase, "feat/agent-", "pipe-1-daemon")
	if err != nil || !wt2.Reused {
		t.Fatalf("expected worktree reuse on second call, got wt=%+v err=%v", wt2, err)
	}

	// Verify clean removal
	if err := RemoveWorktree(context.Background(), repoDir, wt.WorktreeRoot); err != nil {
		t.Fatalf("RemoveWorktree failed: %v", err)
	}
	if _, err := os.Stat(wt.WorktreeRoot); !os.IsNotExist(err) {
		t.Fatalf("expected worktree directory to be removed")
	}
}

func TestEnsureWorktreeLinksIgnoredNodeModules(t *testing.T) {
	for pattern, wantLink := range map[string]bool{
		"node_modules\n": true,
		// Git sees the link as a file; a directory-only pattern would leave "?? node_modules" for `git add -A`.
		"node_modules/\n": false,
	} {
		repoDir := chgTestInitRepo(t, false)
		chgTestWriteFile(t, repoDir, ".gitignore", pattern)
		chgTestWriteFile(t, repoDir, "node_modules/dep/index.js", "x\n")
		chgTestRunGit(t, repoDir, "add", "-A")
		chgTestRunGit(t, repoDir, "commit", "-m", "init")

		wt, err := EnsureWorktree(context.Background(), repoDir, t.TempDir(), "feat/agent-", "deps")
		if err != nil {
			t.Fatalf("EnsureWorktree failed: %v", err)
		}
		info, lErr := os.Lstat(filepath.Join(wt.WorktreeRoot, "node_modules"))
		if linked := lErr == nil && info.Mode()&os.ModeSymlink != 0; linked != wantLink {
			t.Fatalf(".gitignore %q: node_modules linked=%v, want %v", pattern, linked, wantLink)
		}
		if status := chgTestRunGit(t, wt.WorktreeRoot, "status", "--porcelain"); strings.TrimSpace(status) != "" {
			t.Fatalf(".gitignore %q: worktree must stay clean, got %q", pattern, status)
		}
		if err := RemoveWorktree(context.Background(), repoDir, wt.WorktreeRoot); err != nil {
			t.Fatalf("RemoveWorktree failed: %v", err)
		}
		if _, err := os.Stat(wt.WorktreeRoot); !os.IsNotExist(err) {
			t.Fatalf("expected worktree directory to be removed")
		}
	}
}
