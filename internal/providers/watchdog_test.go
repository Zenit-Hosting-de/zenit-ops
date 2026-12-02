package providers

import (
	"context"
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
