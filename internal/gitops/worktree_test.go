package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestEnsureWorktreePinsDetachedBaseToSHA(t *testing.T) {
	repoDir := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	run(repoDir, "init")
	_ = os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n"), 0o644)
	run(repoDir, "add", "-A")
	run(repoDir, "commit", "-m", "initial")
	run(repoDir, "checkout", "--detach", "HEAD")

	wt, err := EnsureWorktree(context.Background(), repoDir, t.TempDir(), "feat/agent-", "detached-1")
	if err != nil {
		t.Fatalf("EnsureWorktree: %v", err)
	}
	if len(wt.BaseBranch) != 40 {
		t.Fatalf("expected BaseBranch to be a full SHA, got %q", wt.BaseBranch)
	}

	_ = os.WriteFile(filepath.Join(wt.WorkDir, "feature.go"), []byte("package main\n"), 0o644)
	run(wt.WorkDir, "add", "-A")
	run(wt.WorkDir, "commit", "-m", "feature")

	review := InspectReviewDiff(context.Background(), wt.WorkDir, wt.BaseBranch)
	if !review.HasChanges || review.CommitCount != 1 {
		t.Fatalf("expected 1 commit against pinned base, got hasChanges=%v commits=%d", review.HasChanges, review.CommitCount)
	}
}
