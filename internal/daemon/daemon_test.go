package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPIDLifecycleAndLinuxAutostart(t *testing.T) {
	dataDir := t.TempDir()
	if err := WriteForegroundPID(dataDir, os.Getpid(), "127.0.0.1", 3333); err != nil {
		t.Fatalf("WriteForegroundPID: %v", err)
	}
	pid, err := ReadPID(dataDir)
	if err != nil || pid != os.Getpid() {
		t.Fatalf("ReadPID got %d, err %v", pid, err)
	}

	st := GetStatus(dataDir, 3333)
	if !st.Running || st.PID != os.Getpid() {
		t.Fatalf("expected running status for current PID, got %+v", st)
	}

	ClearPID(dataDir, os.Getpid())
	if _, err := ReadPID(dataDir); err == nil {
		t.Fatal("expected PID file to be removed")
	}

	// Test autostart install & uninstall isolated via XDG_CONFIG_HOME
	tmpCfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpCfg)

	unitPath, err := InstallAutostart("/usr/local/bin/zenit-ops", "0.0.0.0", 3333)
	if err != nil {
		t.Fatalf("InstallAutostart: %v", err)
	}
	raw, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("expected autostart file at %s: %v", unitPath, err)
	}
	if !strings.Contains(string(raw), "--headless") || !strings.Contains(string(raw), "3333") {
		t.Fatalf("unexpected autostart unit content:\n%s", string(raw))
	}

	st2 := GetStatus(dataDir, 3333)
	if !st2.AutostartEnabled || !strings.HasPrefix(st2.AutostartPath, filepath.Clean(tmpCfg)) {
		t.Fatalf("expected AutostartEnabled=true, got %+v", st2)
	}

	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart: %v", err)
	}
	st3 := GetStatus(dataDir, 3333)
	if st3.AutostartEnabled {
		t.Fatal("expected AutostartEnabled=false after uninstall")
	}
}

func TestDaemonModeDistinctionBetweenBackgroundAndForeground(t *testing.T) {
	dataDir := t.TempDir()
	pid := os.Getpid()

	// 1. Foreground PID via WriteForegroundPID
	if err := WriteForegroundPID(dataDir, pid, "127.0.0.1", 3333); err != nil {
		t.Fatalf("WriteForegroundPID: %v", err)
	}
	stFG := GetStatus(dataDir, 3333)
	if !stFG.Running || stFG.BackgroundRunning || stFG.Mode != ModeForeground {
		t.Fatalf("expected foreground mode (Running=true, BackgroundRunning=false), got %+v", stFG)
	}

	// 2. Background daemon PID via WriteDaemonPID
	if err := WriteDaemonPID(dataDir, pid, "0.0.0.0", 4444); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}
	stBG := GetStatus(dataDir, 0)
	if !stBG.Running || !stBG.BackgroundRunning || stBG.Mode != ModeBackground || stBG.Port != 4444 || stBG.StartedAt == "" {
		t.Fatalf("expected background mode with port 4444, got %+v", stBG)
	}

	// 4. ClearPID cleans up both PID and daemon.json metadata
	ClearPID(dataDir, pid)
	if _, err := ReadMetadata(dataDir); err == nil {
		t.Fatalf("expected daemon.json metadata to be removed by ClearPID")
	}
}

func TestStopBackgroundWaitsForTermination(t *testing.T) {
	dataDir := t.TempDir()

	// Spawn a real subprocess that traps SIGTERM, sleeps briefly (200ms), then exits cleanly.
	cmd := exec.Command("sh", "-c", `trap 'sleep 0.2; exit 0' TERM; while true; do sleep 0.05; done`)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	// Reap the child asynchronously so it does not remain a zombie (which still answers kill(pid, 0)).
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()
	defer func() {
		_ = cmd.Process.Kill()
	}()

	// Give shell a brief moment to install the trap
	time.Sleep(100 * time.Millisecond)

	if err := WriteDaemonPID(dataDir, cmd.Process.Pid, "127.0.0.1", 3333); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}

	start := time.Now()
	stoppedPID, err := StopBackground(dataDir)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("StopBackground returned error: %v", err)
	}
	if stoppedPID != cmd.Process.Pid {
		t.Errorf("stoppedPID = %d, want %d", stoppedPID, cmd.Process.Pid)
	}
	if elapsed < 100*time.Millisecond {
		t.Errorf("StopBackground returned too fast (%v); expected wait for graceful exit", elapsed)
	}
	if _, err := ReadPID(dataDir); err == nil {
		t.Errorf("expected PID file removed after StopBackground")
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Errorf("child process did not exit cleanly")
	}
}

func TestReadDaemonLogs(t *testing.T) {
	dataDir := t.TempDir()

	// Missing log returns empty string without error.
	got, err := ReadDaemonLogs(dataDir, 50)
	if err != nil || got != "" {
		t.Fatalf("ReadDaemonLogs(missing) = (%q, %v), want (\"\", nil)", got, err)
	}

	// Write 10 lines and request tail 3.
	var sb strings.Builder
	for i := 1; i <= 10; i++ {
		sb.WriteString("line-")
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString("\n")
	}
	if err := os.WriteFile(LogFilePath(dataDir), []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	tail3, err := ReadDaemonLogs(dataDir, 3)
	if err != nil {
		t.Fatalf("ReadDaemonLogs(tail 3): %v", err)
	}
	want := "line-8\nline-9\nline-10\n"
	if tail3 != want {
		t.Errorf("ReadDaemonLogs(tail 3) = %q, want %q", tail3, want)
	}

	// Requesting tail larger than total lines returns full log.
	all, err := ReadDaemonLogs(dataDir, 0)
	if err != nil {
		t.Fatalf("ReadDaemonLogs(default): %v", err)
	}
	if all != sb.String() {
		t.Errorf("ReadDaemonLogs(default) mismatch:\ngot:  %q\nwant: %q", all, sb.String())
	}
}

func TestStopBackgroundDoesNotKillReusedPID(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	dataDir := t.TempDir()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
	}()
	pid := cmd.Process.Pid
	// Stale PID file: the recorded daemon executable no longer matches the process behind the PID.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: pid, Mode: ModeBackground, Exe: "/opt/zenit/zenit-ops"}); err != nil {
		t.Fatal(err)
	}

	if _, err := StopBackground(dataDir); err == nil {
		t.Fatalf("expected StopBackground to refuse an unrelated process")
	}
	select {
	case <-exited:
		t.Fatalf("unrelated process %d was killed", pid)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := ReadPID(dataDir); err == nil {
		t.Errorf("expected stale PID file to be removed")
	}
}

func TestHelperDaemonSleep(t *testing.T) {
	if os.Getenv("ZENIT_DAEMON_TEST_HELPER") != "1" {
		t.Skip("helper process for daemon stop tests")
	}
	time.Sleep(30 * time.Second)
}

// startHelperDaemon runs this test binary under name as a stand-in daemon; exited closes when it is reaped.
func startHelperDaemon(t *testing.T, name string) (string, int, <-chan struct{}) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(bin, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-test.run=^TestHelperDaemonSleep$")
	cmd.Env = append(os.Environ(), "ZENIT_DAEMON_TEST_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})
	return bin, cmd.Process.Pid, exited
}

func TestStopBackgroundStopsRealDaemonAfterRenames(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("relies on /proc/<pid>/exe following renames")
	}
	t.Run("binary moved aside and deleted by rollback", func(t *testing.T) {
		dataDir := t.TempDir()
		bin, pid, exited := startHelperDaemon(t, "zenit-ops")
		if err := WriteDaemonPID(dataDir, pid, "127.0.0.1", 3333); err != nil {
			t.Fatal(err)
		}
		// restoreBackupBinary renames the running target to .failed and removes it.
		if err := os.Rename(bin, bin+".failed"); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(bin + ".failed")
		if _, err := StopBackground(dataDir); err != nil {
			t.Fatalf("StopBackground: %v", err)
		}
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Fatalf("daemon %d still running", pid)
		}
	})
	t.Run("legacy metadata without exe and renamed release asset", func(t *testing.T) {
		dataDir := t.TempDir()
		_, pid, exited := startHelperDaemon(t, "zenit-ops_linux_amd64")
		if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeMetadata(dataDir, Metadata{PID: pid, Mode: ModeBackground}); err != nil {
			t.Fatal(err)
		}
		if _, err := StopBackground(dataDir); err != nil {
			t.Fatalf("StopBackground: %v", err)
		}
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Fatalf("daemon %d still running", pid)
		}
	})
}
