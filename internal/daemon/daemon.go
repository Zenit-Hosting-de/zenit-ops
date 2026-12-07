package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// ModeBackground marks a process started as a detached background daemon (--headless).
	ModeBackground = "background"
	// ModeForeground marks an interactive foreground process.
	ModeForeground = "foreground"

	defaultLogTailLines = 200
	maxLogTailLines     = 5000
	maxLogReadBytes     = 2 * 1024 * 1024
)

var (
	stopWaitTimeout  = 5 * time.Second
	stopPollInterval = 50 * time.Millisecond
)

// Metadata persists runtime process identity & mode in dataDir/daemon.json so status
// checks can distinguish a real background daemon from a foreground session.
type Metadata struct {
	PID       int    `json:"pid"`
	Mode      string `json:"mode"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
	Exe       string `json:"exe,omitempty"`
}

// Status describes the background daemon and OS autostart state.
type Status struct {
	OS                string `json:"os"`
	Running           bool   `json:"running"`
	BackgroundRunning bool   `json:"backgroundRunning"`
	Mode              string `json:"mode,omitempty"`
	PID               int    `json:"pid,omitempty"`
	StartedAt         string `json:"startedAt,omitempty"`
	LogPath           string `json:"logPath"`
	PIDPath           string `json:"pidPath"`
	AutostartEnabled  bool   `json:"autostartEnabled"`
	AutostartMethod   string `json:"autostartMethod"`
	AutostartPath     string `json:"autostartPath"`
	Port              int    `json:"port"`
}

// PIDFilePath returns ~/.zenit-ops/zenit-ops.pid.
func PIDFilePath(dataDir string) string {
	return filepath.Join(dataDir, "zenit-ops.pid")
}

// MetaFilePath returns ~/.zenit-ops/daemon.json.
func MetaFilePath(dataDir string) string {
	return filepath.Join(dataDir, "daemon.json")
}

// LogFilePath returns ~/.zenit-ops/daemon.log.
func LogFilePath(dataDir string) string {
	return filepath.Join(dataDir, "daemon.log")
}

// WriteDaemonPID writes PID and background daemon metadata (ModeBackground) into dataDir.
func WriteDaemonPID(dataDir string, pid int, host string, port int) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		return err
	}
	return writeMetadata(dataDir, Metadata{
		PID:       pid,
		Mode:      ModeBackground,
		Host:      strings.TrimSpace(host),
		Port:      port,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Exe:       processExe(pid),
	})
}

// WriteForegroundPID writes PID and foreground process metadata (ModeForeground) into dataDir.
func WriteForegroundPID(dataDir string, pid int, host string, port int) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		return err
	}
	return writeMetadata(dataDir, Metadata{
		PID:       pid,
		Mode:      ModeForeground,
		Host:      strings.TrimSpace(host),
		Port:      port,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Exe:       processExe(pid),
	})
}

// ReadMetadata loads the daemon metadata JSON from dataDir/daemon.json.
func ReadMetadata(dataDir string) (Metadata, error) {
	raw, err := os.ReadFile(MetaFilePath(dataDir))
	if err != nil {
		return Metadata{}, err
	}
	var meta Metadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Metadata{}, err
	}
	return meta, nil
}

func writeMetadata(dataDir string, meta Metadata) error {
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(MetaFilePath(dataDir), raw, 0o600)
}

// ClearPID removes the PID and metadata files if they match pid (or unconditionally if pid <= 0).
func ClearPID(dataDir string, pid int) {
	p := PIDFilePath(dataDir)
	m := MetaFilePath(dataDir)
	if pid > 0 {
		if existing, err := ReadPID(dataDir); err == nil && existing != pid {
			return
		} else if err != nil {
			if meta, metaErr := ReadMetadata(dataDir); metaErr == nil && meta.PID > 0 && meta.PID != pid {
				return
			}
		}
	}
	_ = os.Remove(p)
	_ = os.Remove(m)
}

// ReadPID reads the stored daemon PID from dataDir/zenit-ops.pid.
func ReadPID(dataDir string) (int, error) {
	raw, err := os.ReadFile(PIDFilePath(dataDir))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}

// ReadDaemonLogs reads up to the last tailLines lines from dataDir/daemon.log.
// Returns an empty string and nil error when daemon.log does not exist yet.
func ReadDaemonLogs(dataDir string, tailLines int) (string, error) {
	if tailLines <= 0 {
		tailLines = defaultLogTailLines
	}
	if tailLines > maxLogTailLines {
		tailLines = maxLogTailLines
	}

	f, err := os.Open(LogFilePath(dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	if size == 0 {
		return "", nil
	}

	truncated := false
	if size > maxLogReadBytes {
		if _, err := f.Seek(size-maxLogReadBytes, io.SeekStart); err != nil {
			return "", err
		}
		truncated = true
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxLogReadBytes))
	if err != nil {
		return "", err
	}

	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if truncated {
		if nl := strings.IndexByte(content, '\n'); nl >= 0 {
			content = content[nl+1:]
		}
	}

	hasTrailingNewline := strings.HasSuffix(content, "\n")
	trimmed := strings.TrimSuffix(content, "\n")
	if trimmed == "" {
		return "", nil
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > tailLines {
		lines = lines[len(lines)-tailLines:]
	}
	out := strings.Join(lines, "\n")
	if hasTrailingNewline {
		out += "\n"
	}
	return out, nil
}

// StartBackground launches exePath as a detached background process (--headless) logging to daemon.log.
func StartBackground(dataDir, exePath, host string, port int) (int, string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return 0, "", err
	}
	if existingPID, err := ReadPID(dataDir); err == nil && isProcessAlive(existingPID) {
		return existingPID, LogFilePath(dataDir), fmt.Errorf("Zenit Ops Daemon läuft bereits (PID %d)", existingPID)
	}
	if exePath == "" {
		exe, err := os.Executable()
		if err != nil {
			return 0, "", err
		}
		exePath = exe
	}

	logPath := LogFilePath(dataDir)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, "", fmt.Errorf("open daemon log: %w", err)
	}
	defer logFile.Close()

	args := []string{
		"--headless",
		"--host", host,
		"--port", strconv.Itoa(port),
	}
	cmd := exec.Command(exePath, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	detachCommand(cmd)

	if err := cmd.Start(); err != nil {
		return 0, "", fmt.Errorf("start background daemon: %w", err)
	}
	pid := cmd.Process.Pid
	_ = WriteDaemonPID(dataDir, pid, host, port)
	_ = cmd.Process.Release()
	return pid, logPath, nil
}

// StopBackground terminates a running background daemon tracked in zenit-ops.pid,
// waiting up to 5 seconds for process termination before removing the PID file.
func StopBackground(dataDir string) (int, error) {
	pid, err := ReadPID(dataDir)
	if err != nil {
		if meta, metaErr := ReadMetadata(dataDir); metaErr == nil && meta.PID > 0 {
			pid = meta.PID
		} else {
			return 0, errors.New("kein laufender Zenit Ops Daemon gefunden (keine PID-Datei)")
		}
	}
	if !isProcessAlive(pid) {
		ClearPID(dataDir, pid)
		return pid, errors.New("Daemon-Prozess lief nicht mehr (verwaiste PID-Datei entfernt)")
	}
	if !isDaemonProcess(dataDir, pid) {
		ClearPID(dataDir, pid)
		return pid, fmt.Errorf("PID %d gehört nicht (mehr) zum Zenit Ops Daemon — nicht beendet, verwaiste PID-Datei entfernt", pid)
	}
	if err := stopProcess(pid); err != nil {
		return pid, err
	}
	deadline := time.Now().Add(stopWaitTimeout)
	for isProcessAlive(pid) {
		if time.Now().After(deadline) {
			_ = forceKillProcess(pid)
			killDeadline := time.Now().Add(2 * time.Second)
			for isProcessAlive(pid) {
				if time.Now().After(killDeadline) {
					return pid, fmt.Errorf("Daemon-Prozess (PID %d) wurde nach %s nicht beendet", pid, stopWaitTimeout)
				}
				time.Sleep(stopPollInterval)
			}
			break
		}
		time.Sleep(stopPollInterval)
	}
	ClearPID(dataDir, pid)
	return pid, nil
}

// isDaemonProcess reports whether pid still runs the executable recorded for it, so a stale
// PID file whose PID was reused by an unrelated process is never killed.
func isDaemonProcess(dataDir string, pid int) bool {
	exe := processExe(pid)
	if exe == "" {
		return false
	}
	if meta, err := ReadMetadata(dataDir); err == nil && meta.PID == pid && strings.TrimSpace(meta.Exe) != "" {
		return exeBaseName(exe) == exeBaseName(meta.Exe)
	}
	// Metadata from before Exe was recorded: accept renamed release assets like zenit-ops_linux_amd64.
	return strings.HasPrefix(exeBaseName(exe), "zenit-ops")
}

// exeBaseName normalizes an executable path for comparison. Self-update and rollback rename the
// running binary aside (.old/.prev/.failed) before replacing it, so /proc/<pid>/exe can show that name.
func exeBaseName(p string) string {
	b := strings.ToLower(filepath.Base(strings.TrimSpace(p)))
	for _, suffix := range []string{".failed", ".prev", ".old"} {
		b = strings.TrimSuffix(b, suffix)
	}
	return strings.TrimSuffix(b, ".exe")
}

// GetStatus inspects both daemon runtime (distinguishing background daemon vs foreground process)
// and OS autostart state.
func GetStatus(dataDir string, port int) Status {
	meta, metaErr := ReadMetadata(dataDir)
	pid, pidErr := ReadPID(dataDir)
	if pidErr != nil && metaErr == nil && meta.PID > 0 {
		pid = meta.PID
	}

	running := pid > 0 && isProcessAlive(pid)
	var mode string
	var startedAt string
	backgroundRunning := false

	if !running {
		pid = 0
	} else {
		if metaErr == nil && meta.PID == pid {
			mode = strings.TrimSpace(meta.Mode)
			startedAt = meta.StartedAt
			if port <= 0 && meta.Port > 0 {
				port = meta.Port
			}
		}
		if mode != ModeBackground && mode != ModeForeground {
			mode = ModeForeground
		}
		backgroundRunning = mode == ModeBackground
	}

	method, path, enabled := autostartInfo()
	return Status{
		OS:                runtime.GOOS,
		Running:           running,
		BackgroundRunning: backgroundRunning,
		Mode:              mode,
		PID:               pid,
		StartedAt:         startedAt,
		LogPath:           LogFilePath(dataDir),
		PIDPath:           PIDFilePath(dataDir),
		AutostartEnabled:  enabled,
		AutostartMethod:   method,
		AutostartPath:     path,
		Port:              port,
	}
}

// InstallAutostart configures Zenit Ops to start automatically in the background on user login.
func InstallAutostart(exePath, host string, port int) (string, error) {
	if exePath == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exePath = exe
	}
	if strings.TrimSpace(host) == "" {
		host = "0.0.0.0"
	}
	if port <= 0 {
		port = 3333
	}

	switch runtime.GOOS {
	case "windows":
		path := windowsAutostartPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		// Hidden VBScript starts zenit-ops.exe in background without flashing a console window
		escapedExe := strings.ReplaceAll(exePath, `"`, `""`)
		vbs := fmt.Sprintf(
			"Set WshShell = CreateObject(\"WScript.Shell\")\r\n"+
				"WshShell.Run \"\"\"%s\"\" --headless --host %s --port %d\", 0, False\r\n",
			escapedExe, host, port,
		)
		if err := os.WriteFile(path, []byte(vbs), 0o644); err != nil {
			return "", err
		}
		return path, nil

	case "darwin":
		path := macAutostartPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		home, _ := os.UserHomeDir()
		logPath := filepath.Join(home, ".zenit-ops", "daemon.log")
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>de.zenithosting.zenit-ops</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>--headless</string>
    <string>--host</string>
    <string>%s</string>
    <string>--port</string>
    <string>%d</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, exePath, host, port, logPath, logPath)
		if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
			return "", err
		}
		_ = exec.Command("launchctl", "unload", path).Run()
		_ = exec.Command("launchctl", "load", path).Run()
		return path, nil

	default: // linux
		unitPath := linuxSystemdPath()
		if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
			return "", err
		}
		unit := fmt.Sprintf(`[Unit]
Description=Zenit Ops DevOps & AI Workstation Daemon
After=network.target

[Service]
Type=simple
ExecStart="%s" --headless --host %s --port %d
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
`, exePath, host, port)
		if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
			return "", err
		}
		if _, err := exec.LookPath("systemctl"); err == nil {
			_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
			_ = exec.Command("systemctl", "--user", "enable", "zenit-ops.service").Run()
		}
		return unitPath, nil
	}
}

// UninstallAutostart removes the OS login autostart configuration.
func UninstallAutostart() error {
	switch runtime.GOOS {
	case "windows":
		err := os.Remove(windowsAutostartPath())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err

	case "darwin":
		p := macAutostartPath()
		_ = exec.Command("launchctl", "unload", p).Run()
		err := os.Remove(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err

	default: // linux
		if _, err := exec.LookPath("systemctl"); err == nil {
			_ = exec.Command("systemctl", "--user", "disable", "zenit-ops.service").Run()
		}
		err := os.Remove(linuxSystemdPath())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if _, err2 := exec.LookPath("systemctl"); err2 == nil {
			_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		}
		return err
	}
}

func autostartInfo() (method, path string, enabled bool) {
	switch runtime.GOOS {
	case "windows":
		p := windowsAutostartPath()
		_, err := os.Stat(p)
		return "Windows Startup (versteckter Hintergrund-Start)", p, err == nil
	case "darwin":
		p := macAutostartPath()
		_, err := os.Stat(p)
		return "macOS LaunchAgent", p, err == nil
	default:
		p := linuxSystemdPath()
		_, err := os.Stat(p)
		return "systemd User-Service", p, err == nil
	}
}

func windowsAutostartPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, _ := os.UserHomeDir()
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "ZenitOps.vbs")
}

func macAutostartPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", "de.zenithosting.zenit-ops.plist")
}

func linuxSystemdPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "systemd", "user", "zenit-ops.service")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "systemd", "user", "zenit-ops.service")
}
