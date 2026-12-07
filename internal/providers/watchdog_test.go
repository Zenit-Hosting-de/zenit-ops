package providers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIdleWatchdog_ActiveAgentSurvivesPastIdleLimit(t *testing.T) {
	wd := NewIdleWatchdog(context.Background(), 180*time.Millisecond, "")
	defer wd.Stop()

	// Keep touching every 50ms for 450ms (> 2.5x idleLimit) — must NOT time out.
	deadline := time.Now().Add(450 * time.Millisecond)
	for time.Now().Before(deadline) {
		if wd.Context().Err() != nil {
			t.Fatalf("active agent should not time out while emitting activity (timedOut=%v)", wd.TimedOut())
		}
		wd.Touch()
		time.Sleep(50 * time.Millisecond)
	}
	if wd.TimedOut() {
		t.Fatalf("expected TimedOut=false for active agent")
	}
}

func TestIdleWatchdog_StuckAgentTimesOut(t *testing.T) {
	wd := NewIdleWatchdog(context.Background(), 150*time.Millisecond, "")
	defer wd.Stop()

	select {
	case <-wd.Context().Done():
		if !wd.TimedOut() {
			t.Fatalf("expected TimedOut=true when agent goes silent")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected stuck agent to be cancelled by idle watchdog")
	}
}

func TestIdleWatchdog_ParentCancelIsNotTimeout(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	wd := NewIdleWatchdog(parent, 5*time.Second, "")
	defer wd.Stop()

	cancel()
	select {
	case <-wd.Context().Done():
		if wd.TimedOut() {
			t.Fatalf("parent cancellation should not report TimedOut=true")
		}
	case <-time.After(time.Second):
		t.Fatalf("expected derived context to cancel promptly on parent cancel")
	}
}

func TestLatestWorkDirActivity_DetectsFileWrite(t *testing.T) {
	dir := t.TempDir()
	since := time.Now().Add(-2 * time.Second)
	target := filepath.Join(dir, "main.go")
	if err := os.WriteFile(target, []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	newest, ok := latestWorkDirActivity(dir, since)
	if !ok || !newest.After(since) {
		t.Fatalf("expected file activity newer than %v, got newest=%v ok=%v", since, newest, ok)
	}
}

func TestLatestWorkDirActivity_GitWorktreeFilePointer(t *testing.T) {
	oldTime := time.Now().Add(-1 * time.Hour)
	since := time.Now().Add(-5 * time.Minute)
	freshTime := time.Now().Add(-10 * time.Second)

	for _, useRelative := range []bool{false, true} {
		name := "absolute-gitdir"
		if useRelative {
			name = "relative-gitdir"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			gitWorktreeMeta := filepath.Join(root, "main-repo", ".git", "worktrees", "feat-1")
			if err := os.MkdirAll(filepath.Join(gitWorktreeMeta, "logs"), 0o755); err != nil {
				t.Fatalf("mkdir git worktree meta: %v", err)
			}
			wtDir := filepath.Join(root, "wt-feat-1")
			if err := os.MkdirAll(wtDir, 0o755); err != nil {
				t.Fatalf("mkdir worktree dir: %v", err)
			}

			// Create an old file in the worktree so worktree files themselves do NOT trigger activity.
			oldFile := filepath.Join(wtDir, "README.md")
			if err := os.WriteFile(oldFile, []byte("old"), 0o644); err != nil {
				t.Fatalf("write README: %v", err)
			}
			_ = os.Chtimes(oldFile, oldTime, oldTime)

			gitdirVal := gitWorktreeMeta
			if useRelative {
				rel, err := filepath.Rel(wtDir, gitWorktreeMeta)
				if err != nil {
					t.Fatalf("filepath.Rel: %v", err)
				}
				gitdirVal = rel
			}
			dotGitFile := filepath.Join(wtDir, ".git")
			if err := os.WriteFile(dotGitFile, []byte("gitdir: "+gitdirVal+"\n"), 0o644); err != nil {
				t.Fatalf("write .git file: %v", err)
			}
			_ = os.Chtimes(dotGitFile, oldTime, oldTime)

			// Seed git metadata files with old timestamps first -> should report no activity.
			indexPath := filepath.Join(gitWorktreeMeta, "index")
			headLogPath := filepath.Join(gitWorktreeMeta, "logs", "HEAD")
			if err := os.WriteFile(indexPath, []byte("idx"), 0o644); err != nil {
				t.Fatalf("write index: %v", err)
			}
			if err := os.WriteFile(headLogPath, []byte("log"), 0o644); err != nil {
				t.Fatalf("write logs/HEAD: %v", err)
			}
			_ = os.Chtimes(indexPath, oldTime, oldTime)
			_ = os.Chtimes(headLogPath, oldTime, oldTime)

			if _, ok := latestWorkDirActivity(wtDir, since); ok {
				t.Fatalf("expected no activity when both worktree files and gitdir metadata are old")
			}

			// Update worktree's external gitdir index -> watchdog must follow gitdir pointer!
			_ = os.Chtimes(indexPath, freshTime, freshTime)
			newest, ok := latestWorkDirActivity(wtDir, since)
			if !ok || !newest.After(since) {
				t.Fatalf("expected activity detected via worktree gitdir index, got newest=%v ok=%v", newest, ok)
			}
		})
	}
}

func TestLatestWorkDirActivity_DoesNotStarveLateDirsPast2000Entries(t *testing.T) {
	dir := t.TempDir()
	oldTime := time.Now().Add(-1 * time.Hour)
	since := time.Now().Add(-5 * time.Minute)
	freshTime := time.Now().Add(-5 * time.Second)

	// Populate aaa_bulk with 2,500 old files (would have exceeded the old 2,000-entry WalkDir abort).
	bulkDir := filepath.Join(dir, "aaa_bulk")
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		t.Fatalf("mkdir aaa_bulk: %v", err)
	}
	for i := 0; i < 2500; i++ {
		p := filepath.Join(bulkDir, fmt.Sprintf("f_%04d.txt", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatalf("write bulk file %d: %v", i, err)
		}
		_ = os.Chtimes(p, oldTime, oldTime)
	}

	// Put a brand-new file inside skipped directories (node_modules, .zenit-graph) -> must be ignored.
	for _, skipped := range []string{"node_modules", ".zenit-graph", "dist", "target"} {
		skipDir := filepath.Join(dir, skipped)
		if err := os.MkdirAll(skipDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", skipped, err)
		}
		p := filepath.Join(skipDir, "fresh.js")
		if err := os.WriteFile(p, []byte("ignored"), 0o644); err != nil {
			t.Fatalf("write %s/fresh.js: %v", skipped, err)
		}
		_ = os.Chtimes(p, freshTime, freshTime)
	}

	if _, ok := latestWorkDirActivity(dir, since); ok {
		t.Fatalf("expected skipped build/vendor dirs not to trigger activity")
	}

	// Now write a recently modified source file in alphabetically-late zzz_src -> MUST be detected!
	lateDir := filepath.Join(dir, "zzz_src")
	if err := os.MkdirAll(lateDir, 0o755); err != nil {
		t.Fatalf("mkdir zzz_src: %v", err)
	}
	target := filepath.Join(lateDir, "handler.go")
	if err := os.WriteFile(target, []byte("package zzz\n"), 0o644); err != nil {
		t.Fatalf("write handler.go: %v", err)
	}
	_ = os.Chtimes(target, freshTime, freshTime)

	newest, ok := latestWorkDirActivity(dir, since)
	if !ok || !newest.After(since) {
		t.Fatalf("expected zzz_src/handler.go modification to be detected past 2500 early files, got newest=%v ok=%v", newest, ok)
	}
}

func TestLatestWorkDirActivity_IgnoresFutureMtime(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "future.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(100 * 365 * 24 * time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	if newest, ok := latestWorkDirActivity(dir, time.Now().Add(-time.Hour)); ok || newest.After(time.Now()) {
		t.Fatalf("future mtime must not count as activity (it would disable the idle timeout): newest=%v ok=%v", newest, ok)
	}

	// A file server whose clock runs a minute ahead stamps every fresh write "in the future".
	skewed := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, skewed, skewed); err != nil {
		t.Fatal(err)
	}
	if _, ok := latestWorkDirActivity(dir, time.Now().Add(-time.Hour)); !ok {
		t.Fatal("a write with a slightly skewed future mtime must still count as activity")
	}
}
