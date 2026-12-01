package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Status describes the background daemon and OS autostart state.
type Status struct {
	OS               string `json:"os"`
	Running          bool   `json:"running"`
	PID              int    `json:"pid,omitempty"`
	LogPath          string `json:"logPath"`
	PIDPath          string `json:"pidPath"`
	AutostartEnabled bool   `json:"autostartEnabled"`
	AutostartMethod  string `json:"autostartMethod"`
	AutostartPath    string `json:"autostartPath"`
	Port             int    `json:"port"`
}

// PIDFilePath returns ~/.zenit-ops/zenit-ops.pid.
func PIDFilePath(dataDir string) string {
	return filepath.Join(dataDir, "zenit-ops.pid")
}

// LogFilePath returns ~/.zenit-ops/daemon.log.
func LogFilePath(dataDir string) string {
	return filepath.Join(dataDir, "daemon.log")
}

// WritePID writes the current process PID into dataDir/zenit-ops.pid.
func WritePID(dataDir string, pid int) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(PIDFilePath(dataDir), []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

// ClearPID removes the PID file if it matches pid (or unconditionally if pid <= 0).
func ClearPID(dataDir string, pid int) {
	p := PIDFilePath(dataDir)
	if pid > 0 {
		if existing, err := ReadPID(dataDir); err == nil && existing != pid {
			return
		}
	}
	_ = os.Remove(p)
}

// ReadPID reads the stored daemon PID from dataDir/zenit-ops.pid.
func ReadPID(dataDir string) (int, error) {
	raw, err := os.ReadFile(PIDFilePath(dataDir))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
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
	_ = WritePID(dataDir, pid)
	_ = cmd.Process.Release()
	return pid, logPath, nil
}

// StopBackground terminates a running background daemon tracked in zenit-ops.pid.
func StopBackground(dataDir string) (int, error) {
	pid, err := ReadPID(dataDir)
	if err != nil {
		return 0, errors.New("kein laufender Zenit Ops Daemon gefunden (keine PID-Datei)")
	}
	if !isProcessAlive(pid) {
		ClearPID(dataDir, pid)
		return pid, errors.New("Daemon-Prozess lief nicht mehr (verwaiste PID-Datei entfernt)")
	}
	if err := stopProcess(pid); err != nil {
		return pid, err
	}
	ClearPID(dataDir, pid)
	return pid, nil
}

// GetStatus inspects both daemon runtime and OS autostart state.
func GetStatus(dataDir string, port int) Status {
	pid, _ := ReadPID(dataDir)
	running := pid > 0 && isProcessAlive(pid)
	if !running {
		pid = 0
	}
	method, path, enabled := autostartInfo()
	return Status{
		OS:               runtime.GOOS,
		Running:          running,
		PID:              pid,
		LogPath:          LogFilePath(dataDir),
		PIDPath:          PIDFilePath(dataDir),
		AutostartEnabled: enabled,
		AutostartMethod:  method,
		AutostartPath:    path,
		Port:             port,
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
