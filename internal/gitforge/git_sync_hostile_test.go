package gitforge

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSyncPull_RejectsOptionLikeBranchFromRepo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as upload-pack")
	}
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	_, cloneA, _ := syncTestInitBareAndClones(t)

	marker := filepath.Join(t.TempDir(), "pwned")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	evil := "--upload-pack=" + script
	syncTestRunGit(t, cloneA, "update-ref", "refs/heads/"+evil, "HEAD")
	syncTestRunGit(t, cloneA, "symbolic-ref", "HEAD", "refs/heads/"+evil)

	res, err := svc.Pull(ctx, cloneA, GitPullRequest{})
	if err == nil || res.OK {
		t.Fatalf("expected Pull to reject option-like branch, got res=%+v", res)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatalf("upload-pack script was executed via branch name")
	}
}

func TestSyncSwitchBranch_NonBranchNameNeverTreatedAsPath(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	_, cloneA, _ := syncTestInitBareAndClones(t)
	syncTestWriteFile(t, cloneA, "README.md", "local edits\n")

	res, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "README.md"})
	if err == nil || res.OK {
		t.Fatalf("expected SwitchBranch to fail for non-branch name, got res=%+v", res)
	}
	b, _ := os.ReadFile(filepath.Join(cloneA, "README.md"))
	if string(b) != "local edits\n" {
		t.Fatalf("SwitchBranch discarded local changes to README.md: %q", string(b))
	}

	// Remote-only branch is still checked out as a tracking branch.
	syncTestRunGit(t, cloneA, "checkout", "--", "README.md")
	syncTestRunGit(t, cloneA, "push", "origin", "HEAD:refs/heads/feat/remote-only")
	syncTestRunGit(t, cloneA, "fetch", "origin")
	res, err = svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "feat/remote-only"})
	if err != nil || !res.OK || res.Branch != "feat/remote-only" {
		t.Fatalf("SwitchBranch remote-only failed: res=%+v err=%v", res, err)
	}
	res, err = svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "main"})
	if err != nil || !res.OK || res.Branch != "main" {
		t.Fatalf("SwitchBranch back to main failed: res=%+v err=%v", res, err)
	}
}

func TestBuildReleaseChangelog_IgnoresOptionLikeTags(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "app"), "")
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	relPipeTestCommitFile(t, repoDir, "a.go", "package a\n", "feat: a", base)
	relPipeTestTag(t, repoDir, "v1.0.0", "v1.0.0", base.Add(time.Minute))
	relPipeTestCommitFile(t, repoDir, "b.go", "package a\n", "fix: b", base.Add(2*time.Minute))
	relPipeTestRunGit(t, repoDir, nil, "update-ref", "refs/tags/--x", "HEAD")

	res, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
	if err != nil {
		t.Fatalf("BuildReleaseChangelog: %v", err)
	}
	if res.LatestTag != "v1.0.0" {
		t.Fatalf("expected LatestTag v1.0.0, got %q", res.LatestTag)
	}
	if len(res.Commits) != 1 || !strings.HasPrefix(res.Commits[0].Subject, "fix: b") {
		t.Fatalf("expected one commit since v1.0.0, got %+v", res.Commits)
	}
}
