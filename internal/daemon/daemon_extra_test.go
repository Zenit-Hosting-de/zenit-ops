package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("unexpected leftover temp file in %s: %s", dir, entry.Name())
		}
	}
}

func TestWritePIDAndMetadataAtomicPermissions(t *testing.T) {
	dataDir := t.TempDir()
	pidPath := PIDFilePath(dataDir)
	metaPath := MetaFilePath(dataDir)

	// Pre-populate permissive files to verify atomic replacement enforces 0o600.
	if err := os.WriteFile(pidPath, []byte("123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(metaPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pid := os.Getpid()
	if err := WriteDaemonPID(dataDir, pid, " 127.0.0.1 ", 4567); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}
	meta, err := ReadMetadata(dataDir)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.PID != pid || meta.Mode != ModeBackground || meta.Host != "127.0.0.1" || meta.Port != 4567 {
		t.Fatalf("unexpected background metadata: %+v", meta)
	}
	if _, err := time.Parse(time.RFC3339, meta.StartedAt); err != nil {
		t.Errorf("invalid StartedAt %q: %v", meta.StartedAt, err)
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{pidPath, metaPath} {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatalf("Stat(%s): %v", p, err)
			}
			if got := info.Mode().Perm(); got != 0o600 {
				t.Errorf("%s mode = %04o, want 0600", p, got)
			}
		}
	}
	assertNoTempFiles(t, dataDir)

	// WriteForegroundPID overwrites with foreground mode and preserves 0o600 perms.
	if err := WriteForegroundPID(dataDir, pid, " 0.0.0.0 ", 3333); err != nil {
		t.Fatalf("WriteForegroundPID: %v", err)
	}
	metaFG, err := ReadMetadata(dataDir)
	if err != nil {
		t.Fatalf("ReadMetadata(fg): %v", err)
	}
	if metaFG.PID != pid || metaFG.Mode != ModeForeground || metaFG.Host != "0.0.0.0" || metaFG.Port != 3333 {
		t.Fatalf("unexpected foreground metadata: %+v", metaFG)
	}
	assertNoTempFiles(t, dataDir)

	// Error paths when dataDir is a regular file.
	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WritePID(notADir, pid); err == nil {
		t.Error("expected WritePID error when dataDir is a file")
	}
	if err := WriteDaemonPID(notADir, pid, "127.0.0.1", 3333); err == nil {
		t.Error("expected WriteDaemonPID error when dataDir is a file")
	}
	if err := WriteForegroundPID(notADir, pid, "127.0.0.1", 3333); err == nil {
		t.Error("expected WriteForegroundPID error when dataDir is a file")
	}
}

func TestReadPIDAndMetadataEdgeCases(t *testing.T) {
	dataDir := t.TempDir()

	if _, err := ReadPID(dataDir); err == nil {
		t.Error("expected ReadPID error on missing file")
	}
	if _, err := ReadMetadata(dataDir); err == nil {
		t.Error("expected ReadMetadata error on missing file")
	}

	if err := os.WriteFile(PIDFilePath(dataDir), []byte("  4242 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pid, err := ReadPID(dataDir)
	if err != nil || pid != 4242 {
		t.Errorf("ReadPID = (%d, %v), want (4242, nil)", pid, err)
	}

	if err := os.WriteFile(PIDFilePath(dataDir), []byte("not-a-pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPID(dataDir); err == nil {
		t.Error("expected ReadPID error on non-integer content")
	}

	if err := os.WriteFile(MetaFilePath(dataDir), []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMetadata(dataDir); err == nil {
		t.Error("expected ReadMetadata error on invalid JSON")
	}
}

func TestClearPIDEdgeCases(t *testing.T) {
	dataDir := t.TempDir()

	// Mismatched PID file must not be removed.
	if err := WriteDaemonPID(dataDir, 1111, "127.0.0.1", 3333); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 2222)
	if _, err := os.Stat(PIDFilePath(dataDir)); err != nil {
		t.Fatalf("expected PID file preserved on mismatch: %v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); err != nil {
		t.Fatalf("expected metadata preserved on mismatch: %v", err)
	}

	// pid <= 0 removes unconditionally.
	ClearPID(dataDir, 0)
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("expected PID file removed for pid=0, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("expected metadata removed for pid=0, err=%v", err)
	}

	// Missing PID file with mismatched metadata PID keeps metadata.
	if err := writeMetadata(dataDir, Metadata{PID: 3333, Mode: ModeBackground}); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 4444)
	if _, err := os.Stat(MetaFilePath(dataDir)); err != nil {
		t.Fatalf("expected metadata preserved on meta PID mismatch: %v", err)
	}

	// Matching metadata PID removes metadata even without PID file.
	ClearPID(dataDir, 3333)
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("expected metadata removed on meta PID match, err=%v", err)
	}

	// Corrupt PID file with matching metadata PID removes both files.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: 5555, Mode: ModeForeground}); err != nil {
		t.Fatal(err)
	}
	ClearPID(dataDir, 5555)
	if _, err := os.Stat(PIDFilePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("expected corrupt PID file removed, err=%v", err)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("expected metadata removed, err=%v", err)
	}
}

func TestReadDaemonLogsEdgeCases(t *testing.T) {
	dataDir := t.TempDir()
	logPath := LogFilePath(dataDir)

	// Empty file.
	if err := os.WriteFile(logPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDaemonLogs(dataDir, maxLogTailLines+100); err != nil || got != "" {
		t.Fatalf("ReadDaemonLogs(empty) = (%q, %v), want (\"\", nil)", got, err)
	}

	// Single newline trims to empty string.
	if err := os.WriteFile(logPath, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDaemonLogs(dataDir, 10); err != nil || got != "" {
		t.Fatalf("ReadDaemonLogs(newline) = (%q, %v), want (\"\", nil)", got, err)
	}

	// CRLF normalization without trailing newline.
	if err := os.WriteFile(logPath, []byte("a\r\nb\r\nc"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDaemonLogs(dataDir, 2)
	if err != nil || got != "b\nc" {
		t.Fatalf("ReadDaemonLogs(crlf) = (%q, %v), want (%q, nil)", got, err, "b\nc")
	}

	// Truncation when log exceeds maxLogReadBytes.
	var buf bytes.Buffer
	buf.Grow(maxLogReadBytes + 1024)
	chunk := bytes.Repeat([]byte("x"), 1023)
	chunk = append(chunk, '\n')
	for buf.Len() < maxLogReadBytes {
		buf.Write(chunk)
	}
	buf.WriteString("tail-a\ntail-b\n")
	if err := os.WriteFile(logPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = ReadDaemonLogs(dataDir, 2)
	if err != nil || got != "tail-a\ntail-b\n" {
		t.Fatalf("ReadDaemonLogs(truncated) = (%q, %v), want (%q, nil)", got, err, "tail-a\ntail-b\n")
	}

	// Non-ErrNotExist open error when daemon.log is a directory.
	dirLogData := t.TempDir()
	if err := os.Mkdir(LogFilePath(dirLogData), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDaemonLogs(dirLogData, 10); err == nil {
		t.Error("expected ReadDaemonLogs error when daemon.log is a directory")
	}
}

func TestGetStatusEdgeCases(t *testing.T) {
	dataDir := t.TempDir()
	pid := os.Getpid()

	// Empty dataDir -> not running.
	stEmpty := GetStatus(dataDir, 3333)
	if stEmpty.Running || stEmpty.BackgroundRunning || stEmpty.PID != 0 || stEmpty.Mode != "" {
		t.Fatalf("expected stopped status, got %+v", stEmpty)
	}

	// Metadata fallback when PID file is missing.
	if err := writeMetadata(dataDir, Metadata{PID: pid, Mode: ModeBackground, Port: 7777, StartedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	stMeta := GetStatus(dataDir, 0)
	if !stMeta.Running || !stMeta.BackgroundRunning || stMeta.PID != pid || stMeta.Port != 7777 {
		t.Fatalf("expected metadata fallback status, got %+v", stMeta)
	}

	// Invalid mode normalizes to ModeForeground.
	if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(dataDir, Metadata{PID: pid, Mode: "invalid"}); err != nil {
		t.Fatal(err)
	}
	stInvalid := GetStatus(dataDir, 3333)
	if !stInvalid.Running || stInvalid.BackgroundRunning || stInvalid.Mode != ModeForeground {
		t.Fatalf("expected invalid mode normalized to foreground, got %+v", stInvalid)
	}

	// Dead PID reports not running.
	deadPID := spawnAndReapPID(t)
	if err := WriteDaemonPID(dataDir, deadPID, "127.0.0.1", 3333); err != nil {
		t.Fatal(err)
	}
	stDead := GetStatus(dataDir, 3333)
	if stDead.Running || stDead.BackgroundRunning || stDead.PID != 0 {
		t.Fatalf("expected dead PID to report stopped, got %+v", stDead)
	}
}

func spawnAndReapPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit 0")
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "exit", "0")
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("spawn exited helper: %v", err)
	}
	return cmd.Process.Pid
}

func TestIsProcessAliveEdgeCases(t *testing.T) {
	if isProcessAlive(0) || isProcessAlive(-1) {
		t.Error("expected non-positive PIDs to report not alive")
	}
	if !isProcessAlive(os.Getpid()) {
		t.Error("expected current PID to report alive")
	}
	if isProcessAlive(spawnAndReapPID(t)) {
		t.Error("expected exited PID to report not alive")
	}
}

func TestStopBackgroundEdgeCasesAndForceKill(t *testing.T) {
	dataDir := t.TempDir()

	// No PID file and no metadata.
	if _, err := StopBackground(dataDir); err == nil {
		t.Error("expected error when no PID or metadata exists")
	}

	// Dead PID in metadata only (no PID file).
	deadPID := spawnAndReapPID(t)
	if err := writeMetadata(dataDir, Metadata{PID: deadPID, Mode: ModeBackground}); err != nil {
		t.Fatal(err)
	}
	gotPID, err := StopBackground(dataDir)
	if err == nil || gotPID != deadPID {
		t.Errorf("StopBackground(stale meta) = (%d, %v), want (%d, non-nil err)", gotPID, err, deadPID)
	}
	if _, err := os.Stat(MetaFilePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("expected stale metadata removed, err=%v", err)
	}

	// Process ignoring SIGTERM triggers forceKillProcess.
	if runtime.GOOS == "windows" {
		return
	}
	origTimeout, origInterval := stopWaitTimeout, stopPollInterval
	stopWaitTimeout = 150 * time.Millisecond
	stopPollInterval = 20 * time.Millisecond
	t.Cleanup(func() {
		stopWaitTimeout = origTimeout
		stopPollInterval = origInterval
	})

	cmd := exec.Command("sh", "-c", `trap '' TERM; while true; do sleep 0.05; done`)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start stubborn child: %v", err)
	}
	waitDone := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(waitDone)
	}()
	t.Cleanup(func() {
		select {
		case <-waitDone:
			return
		default:
		}
		_ = cmd.Process.Kill()
		select {
		case <-waitDone:
		case <-time.After(time.Second):
		}
	})
	time.Sleep(100 * time.Millisecond)

	if err := WriteDaemonPID(dataDir, cmd.Process.Pid, "127.0.0.1", 3333); err != nil {
		t.Fatal(err)
	}
	stoppedPID, err := StopBackground(dataDir)
	if err != nil {
		t.Fatalf("StopBackground(force kill): %v", err)
	}
	if stoppedPID != cmd.Process.Pid {
		t.Errorf("stoppedPID = %d, want %d", stoppedPID, cmd.Process.Pid)
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Error("stubborn child was not killed")
	}
}

func TestStartBackgroundLifecycleAndErrors(t *testing.T) {
	// dataDir is a file.
	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := StartBackground(notADir, "/bin/true", "127.0.0.1", 3333); err == nil {
		t.Error("expected error when dataDir is a file")
	}

	// Already running PID.
	dataDir := t.TempDir()
	if err := WriteDaemonPID(dataDir, os.Getpid(), "127.0.0.1", 3333); err != nil {
		t.Fatal(err)
	}
	existingPID, _, err := StartBackground(dataDir, "/bin/true", "127.0.0.1", 3333)
	if err == nil || existingPID != os.Getpid() {
		t.Errorf("StartBackground(already running) = (%d, %v), want (%d, non-nil err)", existingPID, err, os.Getpid())
	}
	ClearPID(dataDir, os.Getpid())

	// daemon.log is a directory.
	badLogDir := t.TempDir()
	if err := os.Mkdir(LogFilePath(badLogDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := StartBackground(badLogDir, "/bin/true", "127.0.0.1", 3333); err == nil {
		t.Error("expected error when daemon.log is a directory")
	}

	// Invalid executable path.
	if _, _, err := StartBackground(dataDir, filepath.Join(t.TempDir(), "does-not-exist"), "127.0.0.1", 3333); err == nil {
		t.Error("expected error when exePath does not exist")
	}

	if runtime.GOOS == "windows" {
		return
	}

	// Start a real detached script and stop it cleanly.
	script := filepath.Join(t.TempDir(), "fake-daemon.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho started \"$@\"\ntrap 'exit 0' TERM\nwhile true; do sleep 0.05; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid, logPath, err := StartBackground(dataDir, script, "127.0.0.1", 4321)
	if err != nil {
		t.Fatalf("StartBackground: %v", err)
	}
	waitDone := make(chan struct{})
	if proc, err := os.FindProcess(pid); err == nil {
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
		default:
			if isProcessAlive(pid) {
				_ = forceKillProcess(pid)
			}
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
	rawMeta, err := os.ReadFile(MetaFilePath(dataDir))
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	var meta Metadata
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatalf("unmarshal meta: %v", err)
	}
	if meta.PID != pid || meta.Mode != ModeBackground || meta.Host != "127.0.0.1" || meta.Port != 4321 {
		t.Errorf("unexpected metadata after StartBackground: %+v", meta)
	}
	for _, p := range []string{PIDFilePath(dataDir), MetaFilePath(dataDir)} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%s): %v", p, err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf("%s mode = %04o, want 0600", p, got)
		}
	}
	assertNoTempFiles(t, dataDir)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if logs, err := ReadDaemonLogs(dataDir, 20); err == nil && strings.Contains(logs, "--headless") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if _, err := StopBackground(dataDir); err != nil {
		t.Fatalf("StopBackground: %v", err)
	}
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Error("background script did not exit")
	}
	logs, err := ReadDaemonLogs(dataDir, 20)
	if err != nil {
		t.Fatalf("ReadDaemonLogs: %v", err)
	}
	if !strings.Contains(logs, "--headless") || !strings.Contains(logs, "4321") {
		t.Errorf("unexpected daemon log content: %q", logs)
	}
}

func TestAutostartHelpersAndPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())

	// Basic path helpers.
	if got := PIDFilePath("/tmp/z"); got != filepath.Join("/tmp/z", "zenit-ops.pid") {
		t.Errorf("PIDFilePath = %q", got)
	}
	if got := MetaFilePath("/tmp/z"); got != filepath.Join("/tmp/z", "daemon.json") {
		t.Errorf("MetaFilePath = %q", got)
	}
	if got := LogFilePath("/tmp/z"); got != filepath.Join("/tmp/z", "daemon.log") {
		t.Errorf("LogFilePath = %q", got)
	}

	// windowsAutostartPath with and without APPDATA.
	t.Setenv("APPDATA", "/custom/appdata")
	if got := windowsAutostartPath(); !strings.Contains(got, filepath.Join("/custom/appdata", "Microsoft", "Windows")) {
		t.Errorf("windowsAutostartPath(APPDATA) = %q", got)
	}
	t.Setenv("APPDATA", "")
	if got := windowsAutostartPath(); !strings.Contains(got, filepath.Join(home, "AppData", "Roaming")) {
		t.Errorf("windowsAutostartPath(fallback) = %q", got)
	}

	// macAutostartPath.
	if got := macAutostartPath(); got != filepath.Join(home, "Library", "LaunchAgents", "de.zenithosting.zenit-ops.plist") {
		t.Errorf("macAutostartPath = %q", got)
	}

	// linuxSystemdPath with and without XDG_CONFIG_HOME.
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got := linuxSystemdPath(); got != filepath.Join(xdg, "systemd", "user", "zenit-ops.service") {
		t.Errorf("linuxSystemdPath(XDG) = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := linuxSystemdPath(); got != filepath.Join(home, ".config", "systemd", "user", "zenit-ops.service") {
		t.Errorf("linuxSystemdPath(fallback) = %q", got)
	}

	// Re-set XDG_CONFIG_HOME to isolated dir for install/uninstall tests.
	t.Setenv("XDG_CONFIG_HOME", xdg)
	method, path, enabled := autostartInfo()
	if method == "" || path == "" || enabled {
		t.Fatalf("unexpected initial autostartInfo: method=%q path=%q enabled=%v", method, path, enabled)
	}
	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart(missing): %v", err)
	}

	if runtime.GOOS != "linux" {
		return
	}

	// Default exePath, host, and port.
	unitPath, err := InstallAutostart("", "", 0)
	if err != nil {
		t.Fatalf("InstallAutostart(defaults): %v", err)
	}
	raw, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	if !strings.Contains(string(raw), "--host 0.0.0.0 --port 3333") {
		t.Errorf("expected default host/port in unit:\n%s", string(raw))
	}
	info, err := os.Stat(unitPath)
	if err != nil {
		t.Fatalf("Stat(%s): %v", unitPath, err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("unit mode = %04o, want 0644", got)
	}
	assertNoTempFiles(t, filepath.Dir(unitPath))

	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart: %v", err)
	}

	// Error path when XDG_CONFIG_HOME is a regular file.
	badXDG := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(badXDG, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", badXDG)
	if _, err := InstallAutostart("/usr/local/bin/zenit-ops", "127.0.0.1", 3333); err == nil {
		t.Error("expected InstallAutostart error when XDG_CONFIG_HOME is a file")
	}
}
