package daemon

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWritePIDAtomicFileErrorsAndModeOverwrite(t *testing.T) {
	pid := os.Getpid()

	// Directory at PIDFilePath forces fsutil.WriteFileAtomic to fail on rename.
	pidDirCase := t.TempDir()
	if err := os.Mkdir(PIDFilePath(pidDirCase), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WritePID(pidDirCase, pid); err == nil {
		t.Error("expected WritePID error when PIDFilePath is a directory")
	}
	if err := WriteDaemonPID(pidDirCase, pid, "127.0.0.1", 4444); err == nil {
		t.Error("expected WriteDaemonPID error when PIDFilePath is a directory")
	}
	if err := WriteForegroundPID(pidDirCase, pid, "127.0.0.1", 4444); err == nil {
		t.Error("expected WriteForegroundPID error when PIDFilePath is a directory")
	}
	assertNoTempFiles(t, pidDirCase)

	// Directory at MetaFilePath forces writeMetadata to fail after PID file write.
	metaDirCase := t.TempDir()
	if err := os.Mkdir(MetaFilePath(metaDirCase), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WritePID(metaDirCase, pid); err == nil {
		t.Error("expected WritePID error when MetaFilePath is a directory")
	}
	if err := WriteDaemonPID(metaDirCase, pid, "127.0.0.1", 4444); err == nil {
		t.Error("expected WriteDaemonPID error when MetaFilePath is a directory")
	}
	if err := WriteForegroundPID(metaDirCase, pid, "127.0.0.1", 4444); err == nil {
		t.Error("expected WriteForegroundPID error when MetaFilePath is a directory")
	}
	assertNoTempFiles(t, metaDirCase)

	// WritePID overwrites ModeBackground metadata when PID differs.
	dataDir := t.TempDir()
	if err := WriteDaemonPID(dataDir, pid+1, "127.0.0.1", 4567); err != nil {
		t.Fatal(err)
	}
	if err := WritePID(dataDir, pid); err != nil {
		t.Fatalf("WritePID: %v", err)
	}
	meta, err := ReadMetadata(dataDir)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.PID != pid || meta.Mode != ModeForeground {
		t.Fatalf("expected WritePID with new PID to set foreground mode, got %+v", meta)
	}
}

func TestClearPIDAndReadPIDAdditionalBranches(t *testing.T) {
	dataDir := t.TempDir()

	// Missing PID and metadata is a safe no-op.
	ClearPID(dataDir, 1234)

	// Corrupt PID file and corrupt metadata are both removed when pid > 0.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("corrupt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(MetaFilePath(dataDir), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 1234)
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected corrupt PID file removed, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected corrupt metadata removed, err=%v", err)
	}

	// Missing PID file with metadata PID == 0 removes metadata.
	if err := writeMetadata(dataDir, Metadata{PID: 0, Mode: ModeBackground}); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 1234)
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected zero-PID metadata removed, err=%v", err)
	}

	// Matching PID file with mismatched metadata removes both files.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: 9999, Mode: ModeBackground}); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 1234)
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected PID file removed on PID match, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected metadata removed on PID match, err=%v", err)
	}

	// Negative pid removes unconditionally.
	if err := WriteDaemonPID(dataDir, 7777, "127.0.0.1", 4000); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, -1)
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected PID file removed for pid=-1, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected metadata removed for pid=-1, err=%v", err)
	}

	// Whitespace-only PID file returns an error.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("   \n\t"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPID(dataDir); err == nil {
		t.Error("expected ReadPID error on whitespace-only file")
	}
}

func TestReadDaemonLogsOpenErrorAndTruncatedNoNewline(t *testing.T) {
	// Non-ErrNotExist error from os.Open when daemon.log is unreadable.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		unreadableDir := t.TempDir()
		logPath := LogFilePath(unreadableDir)
		if err := os.WriteFile(logPath, []byte("restricted\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(logPath, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(logPath, 0o600)
		})
		if _, err := ReadDaemonLogs(unreadableDir, 10); err == nil {
			t.Error("expected ReadDaemonLogs error on unreadable log file")
		}
	}

	// Truncated log exceeding maxLogReadBytes with no newline in tail window.
	dataDir := t.TempDir()
	logPath := LogFilePath(dataDir)
	raw := bytes.Repeat([]byte("a"), maxLogReadBytes+64)
	if err := os.WriteFile(logPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDaemonLogs(dataDir, 10)
	if err != nil {
		t.Fatalf("ReadDaemonLogs(truncated no newline): %v", err)
	}
	if len(got) != maxLogReadBytes || strings.Contains(got, "\n") {
		t.Fatalf("ReadDaemonLogs(truncated no newline) len=%d hasNewline=%v, want len=%d hasNewline=false", len(got), strings.Contains(got, "\n"), maxLogReadBytes)
	}

	// Single line without trailing newline and negative tailLines.
	if err := os.WriteFile(logPath, []byte("only-one-line"), 0o600); err != nil {
		t.Fatal(err)
	}
	single, err := ReadDaemonLogs(dataDir, -5)
	if err != nil || single != "only-one-line" {
		t.Fatalf("ReadDaemonLogs(single, -5) = (%q, %v), want (%q, nil)", single, err, "only-one-line")
	}
}

func TestStartBackgroundDefaultExecutableAndStalePID(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("default test binary headless-exit assertion is unix-specific")
	}

	dataDir := t.TempDir()

	// Seed a stale (dead) PID so StartBackground proceeds past the alive check.
	deadPID := spawnAndReapPID(t)
	if err := WriteDaemonPID(dataDir, deadPID, "127.0.0.1", 0); err != nil {
		t.Fatal(err)
	}

	// Empty exePath resolves os.Executable() (the test binary), which rejects --headless
	// immediately and exits without binding any port or touching user state.
	pid, logPath, err := StartBackground(dataDir, "", "127.0.0.1", 0)
	if err != nil {
		t.Fatalf("StartBackground(default exe): %v", err)
	}

	waitDone := make(chan struct{})
	if proc, findErr := os.FindProcess(pid); findErr == nil {
		go func() {
			_, _ = proc.Wait()
			close(waitDone)
		}()
	} else {
		close(waitDone)
	}
	t.Cleanup(func() {
		select {
		case <-waitDone:
		case <-time.After(2 * time.Second):
			_ = forceKillProcess(pid)
			select {
			case <-waitDone:
			case <-time.After(time.Second):
			}
		}
		ClearPID(dataDir, pid)
	})

	if logPath != LogFilePath(dataDir) {
		t.Errorf("logPath = %q, want %q", logPath, LogFilePath(dataDir))
	}
	meta, err := ReadMetadata(dataDir)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.PID != pid || meta.Mode != ModeBackground || meta.Host != "127.0.0.1" || meta.Port != 0 {
		t.Errorf("unexpected metadata: %+v", meta)
	}

	select {
	case <-waitDone:
	case <-time.After(3 * time.Second):
		t.Fatal("default executable child did not exit promptly")
	}

	logs, err := ReadDaemonLogs(dataDir, 200)
	if err != nil {
		t.Fatalf("ReadDaemonLogs: %v", err)
	}
	if !strings.Contains(logs, "headless") && !strings.Contains(logs, "-test.") {
		t.Errorf("expected --headless invocation logged by child test binary, got %q", logs)
	}
}

func TestStopBackgroundKillTimeoutOnZombie(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("zombie /proc state check requires linux")
	}

	origTimeout, origInterval := stopWaitTimeout, stopPollInterval
	stopWaitTimeout = 40 * time.Millisecond
	stopPollInterval = 20 * time.Millisecond
	t.Cleanup(func() {
		stopWaitTimeout = origTimeout
		stopPollInterval = origInterval
	})

	// Spawn a short-lived child and intentionally defer Wait() so it stays a zombie
	// (kill(pid, 0), SIGTERM, and SIGKILL all succeed without clearing the PID entry).
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		_ = cmd.Wait()
	})

	statPath := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	isZombie := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(statPath)
		if err == nil {
			if idx := bytes.LastIndexByte(raw, ')'); idx >= 0 && idx+2 < len(raw) && raw[idx+2] == 'Z' {
				isZombie = true
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !isZombie {
		t.Skip("child did not enter zombie state within deadline")
	}
	if !isProcessAlive(pid) {
		t.Skip("zombie PID does not report alive in this environment")
	}

	dataDir := t.TempDir()
	if err := WriteDaemonPID(dataDir, pid, "127.0.0.1", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ClearPID(dataDir, pid)
	})

	stoppedPID, err := StopBackground(dataDir)
	if err == nil {
		t.Fatal("expected timeout error when zombie PID cannot be terminated before reaping")
	}
	if stoppedPID != pid {
		t.Errorf("stoppedPID = %d, want %d", stoppedPID, pid)
	}
	if !strings.Contains(err.Error(), "nicht beendet") || !strings.Contains(err.Error(), strconv.Itoa(pid)) {
		t.Errorf("unexpected timeout error: %v", err)
	}
	if _, statErr := os.Stat(PIDFilePath(dataDir)); statErr != nil {
		t.Errorf("expected PID file retained after kill timeout, err=%v", statErr)
	}
}

func TestStopBackgroundCorruptPIDFallbackToMetadata(t *testing.T) {
	dataDir := t.TempDir()
	deadPID := spawnAndReapPID(t)

	if err := os.WriteFile(PIDFilePath(dataDir), []byte("bad-pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: deadPID, Mode: ModeBackground}); err != nil {
		t.Fatal(err)
	}

	gotPID, err := StopBackground(dataDir)
	if err == nil || gotPID != deadPID {
		t.Fatalf("StopBackground = (%d, %v), want (%d, non-nil err)", gotPID, err, deadPID)
	}
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected corrupt PID file removed, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected stale metadata removed, err=%v", err)
	}
}

func TestGetStatusAdditionalBranches(t *testing.T) {
	dataDir := t.TempDir()
	pid := os.Getpid()

	// Matching live PID file with mismatched metadata ignores metadata fields.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: pid + 1, Mode: ModeBackground, Port: 8888, StartedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	stMismatch := GetStatus(dataDir, 5555)
	if !stMismatch.Running || stMismatch.BackgroundRunning || stMismatch.Mode != ModeForeground || stMismatch.StartedAt != "" || stMismatch.Port != 5555 {
		t.Fatalf("unexpected mismatch status: %+v", stMismatch)
	}

	// Corrupt PID file falls back to live metadata PID.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: pid, Mode: ModeBackground, Port: 6666, StartedAt: "2026-02-02T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	stFallback := GetStatus(dataDir, 0)
	if !stFallback.Running || !stFallback.BackgroundRunning || stFallback.PID != pid || stFallback.Port != 6666 || stFallback.StartedAt != "2026-02-02T00:00:00Z" {
		t.Fatalf("unexpected fallback status: %+v", stFallback)
	}

	// Caller-supplied positive port overrides metadata port.
	stOverride := GetStatus(dataDir, 7777)
	if stOverride.Port != 7777 || !stOverride.BackgroundRunning {
		t.Fatalf("unexpected override status: %+v", stOverride)
	}

	// Foreground metadata with port <= 0 inherits metadata port.
	if err := WriteForegroundPID(dataDir, pid, "127.0.0.1", 4999); err != nil {
		t.Fatal(err)
	}
	stFG := GetStatus(dataDir, 0)
	if !stFG.Running || stFG.BackgroundRunning || stFG.Mode != ModeForeground || stFG.Port != 4999 {
		t.Fatalf("unexpected foreground port-inherit status: %+v", stFG)
	}

	// Corrupt PID file and corrupt metadata report stopped.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("bad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(MetaFilePath(dataDir), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	stCorrupt := GetStatus(dataDir, 3333)
	if stCorrupt.Running || stCorrupt.BackgroundRunning || stCorrupt.PID != 0 || stCorrupt.Mode != "" {
		t.Fatalf("unexpected corrupt status: %+v", stCorrupt)
	}
}

func TestInstallAndUninstallAutostartWithFakeSystemctl(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd autostart test is linux-specific")
	}

	fakeBin := t.TempDir()
	xdg := t.TempDir()
	sysLog := filepath.Join(t.TempDir(), "systemctl.log")
	fakeSystemctl := filepath.Join(fakeBin, "systemctl")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$SYSTEMCTL_LOG\"\nexit 0\n"
	if err := os.WriteFile(fakeSystemctl, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("PATH", fakeBin)
	t.Setenv("SYSTEMCTL_LOG", sysLog)

	// Whitespace-only host and negative port normalize to 0.0.0.0:3333.
	unitPath, err := InstallAutostart("/opt/zenit-ops/zenit-ops", "   ", -5)
	if err != nil {
		t.Fatalf("InstallAutostart: %v", err)
	}
	rawUnit, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	if !strings.Contains(string(rawUnit), `ExecStart="/opt/zenit-ops/zenit-ops" --headless --host 0.0.0.0 --port 3333`) {
		t.Errorf("unexpected unit ExecStart:\n%s", string(rawUnit))
	}

	method, gotPath, enabled := autostartInfo()
	if method != "systemd User-Service" || gotPath != unitPath || !enabled {
		t.Fatalf("autostartInfo = (%q, %q, %v), want (systemd User-Service, %q, true)", method, gotPath, enabled, unitPath)
	}

	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart: %v", err)
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Errorf("expected unit file removed, err=%v", err)
	}

	// Uninstall when already missing disables unit and skips trailing daemon-reload.
	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart(missing): %v", err)
	}

	// Non-empty directory at unitPath triggers non-ErrNotExist removal error and still reloads.
	if err := os.MkdirAll(filepath.Join(unitPath, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := UninstallAutostart(); err == nil {
		t.Error("expected UninstallAutostart error when unitPath is a non-empty directory")
	}

	rawCalls, err := os.ReadFile(sysLog)
	if err != nil {
		t.Fatalf("read systemctl log: %v", err)
	}
	wantCalls := strings.Join([]string{
		"--user daemon-reload",
		"--user enable zenit-ops.service",
		"--user disable zenit-ops.service",
		"--user daemon-reload",
		"--user disable zenit-ops.service",
		"--user disable zenit-ops.service",
		"--user daemon-reload",
	}, "\n") + "\n"
	if string(rawCalls) != wantCalls {
		t.Errorf("systemctl calls mismatch:\ngot:\n%s\nwant:\n%s", string(rawCalls), wantCalls)
	}
}
