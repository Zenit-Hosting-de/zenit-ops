package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPIDLifecycleAndLinuxAutostart(t *testing.T) {
	dataDir := t.TempDir()
	if err := WritePID(dataDir, os.Getpid()); err != nil {
		t.Fatalf("WritePID: %v", err)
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

	// 1. Foreground PID via WriteForegroundPID / WritePID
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

	// 3. Subsequent WritePID for the same PID (as called during headless startup) preserves background mode
	if err := WritePID(dataDir, pid); err != nil {
		t.Fatalf("WritePID: %v", err)
	}
	stBG2 := GetStatus(dataDir, 4444)
	if !stBG2.BackgroundRunning || stBG2.Mode != ModeBackground {
		t.Fatalf("WritePID overwrote background mode: %+v", stBG2)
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
