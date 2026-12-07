//go:build !windows

package scripts

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// A script that exits 0 but leaves a background child holding stdout must report OK
// from its exit code, and the leftover child must not outlive the run.
func TestRunByID_ExitZeroWithLingeringChildIsOKAndChildIsKilled(t *testing.T) {
	dir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-linger",
		Name: "Linger",
		Path: dir,
		Layers: []config.LayerConfig{
			{ID: "app", Name: "App", Path: dir, PostHook: "sleep 30 & echo $! > child.pid; echo done"},
		},
	}
	res, err := RunByID(context.Background(), ws, "app:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID: %v", err)
	}
	if !res.OK || res.ExitCode != 0 {
		t.Fatalf("exit-0 script must be OK, got %+v", res)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("background child %d survived the script", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A script that starts a server detached from its output (the usual "start in background"
// script) must leave it running.
func TestRunByID_DetachedBackgroundChildSurvives(t *testing.T) {
	dir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-detached",
		Name: "Detached",
		Path: dir,
		Layers: []config.LayerConfig{
			{ID: "app", Name: "App", Path: dir, PostHook: "sleep 30 >/dev/null 2>&1 & echo $! > child.pid; echo started"},
		},
	}
	res, err := RunByID(context.Background(), ws, "app:hook:post-hook")
	if err != nil || !res.OK {
		t.Fatalf("RunByID: %+v %v", res, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("detached background child %d was killed with the script", pid)
	}
}

func TestDiscoverWorkspace_DeviceSymlinksAreNotReadUnbounded(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"package.json", "pyproject.toml", "Makefile", ".env"} {
		if err := os.Symlink("/dev/zero", filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = DiscoverWorkspace(config.Workspace{ID: "ws-zero", Path: dir})
		_ = buildScriptEnv(dir, dir)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("discovery did not finish on /dev/zero symlinks")
	}
}
