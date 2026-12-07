//go:build !windows

package quality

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

// A check that exits 0 but leaves a background child holding stdout must pass on its
// exit code, and the leftover child must not outlive the check.
func TestRunWorkspace_ExitZeroWithLingeringChildPassesAndChildIsKilled(t *testing.T) {
	repo := t.TempDir()
	pidFile := filepath.Join(repo, "child.pid")
	ws := config.Workspace{
		ID:   "ws-linger",
		Name: "Linger",
		Path: repo,
		Layers: []config.LayerConfig{
			{ID: "app", Name: "App", Path: repo, PostHook: "sleep 30 & echo $! > child.pid; echo done"},
		},
	}
	rep, err := RunWorkspace(context.Background(), "", ws, "")
	if err != nil {
		t.Fatalf("RunWorkspace: %v", err)
	}
	if len(rep.Checks) != 1 || !rep.Checks[0].Passed || rep.Checks[0].ExitCode != 0 {
		t.Fatalf("exit-0 check must pass, got %+v", rep.Checks)
	}

	raw, err := os.ReadFile(pidFile)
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
			t.Fatalf("background child %d survived the check", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDetectChecks_DeviceSymlinksAreNotReadUnbounded(t *testing.T) {
	repo := t.TempDir()
	for _, rel := range []string{"package.json", "pyproject.toml", filepath.Join(".agent", "quality.json")} {
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/zero", p); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = DetectChecks(repo, "")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("DetectChecks did not finish on /dev/zero symlinks")
	}
}
