package main

import (
	"bytes"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/server"
)

func reserveEphemeralPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startSleepProcess(t *testing.T) *exec.Cmd {
	t.Helper()
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Skipf("sleep binary not available: %v", err)
	}
	cmd := exec.Command(sleepBin, "60")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep process: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
			return
		default:
			_ = cmd.Process.Kill()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return cmd
}

func cleanupSpawnedPID(t *testing.T, dataDir string, pid int) {
	t.Helper()
	if pid <= 0 {
		return
	}
	t.Cleanup(func() {
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Signal(syscall.SIGKILL)
			done := make(chan struct{})
			go func() {
				_, _ = proc.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
		daemon.ClearPID(dataDir, pid)
	})
}

func setupIsolatedMainEnv(t *testing.T, args []string, isolatePATH bool) (dataDir, xdgDir string) {
	t.Helper()
	homeDir := t.TempDir()
	dataDir = filepath.Join(homeDir, "data")
	xdgDir = filepath.Join(homeDir, "xdg")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	if err := os.MkdirAll(xdgDir, 0o700); err != nil {
		t.Fatalf("mkdir xdgDir: %v", err)
	}

	t.Setenv("ZENIT_OPS_HOME", dataDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("ZENIT_OPS_URL", "")
	t.Setenv("ZENIT_OPS_TOKEN", "")
	if runtime.GOOS == "linux" {
		t.Setenv("DISPLAY", "")
		t.Setenv("WAYLAND_DISPLAY", "")
	}
	if isolatePATH {
		t.Setenv("PATH", t.TempDir())
	}

	origArgs := os.Args
	origCommandLine := flag.CommandLine
	origUsage := flag.Usage
	origLogOut := log.Writer()
	t.Cleanup(func() {
		os.Args = origArgs
		flag.CommandLine = origCommandLine
		flag.Usage = origUsage
		log.SetOutput(origLogOut)
		signal.Reset(syscall.SIGINT, syscall.SIGTERM)
	})

	os.Args = args
	flag.CommandLine = flag.NewFlagSet(args[0], flag.ContinueOnError)
	return dataDir, xdgDir
}

func TestRunDaemonLifecycleCommandExtra(t *testing.T) {
	t.Run("empty_data_dir_resolves_default_from_env", func(t *testing.T) {
		dataDir := t.TempDir()
		t.Setenv("ZENIT_OPS_HOME", dataDir)
		port := reserveEphemeralPort(t)
		if err := daemon.WriteForegroundPID(dataDir, os.Getpid(), "127.0.0.1", port); err != nil {
			t.Fatalf("WriteForegroundPID: %v", err)
		}

		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("stop", []string{"--help"}, "")
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if !strings.Contains(stderr, strconv.Itoa(port)) {
			t.Errorf("expected metadata port %d in help output, got:\n%s", port, stderr)
		}
	})

	t.Run("stop_running_daemon_succeeds", func(t *testing.T) {
		dataDir := t.TempDir()
		proc := startSleepProcess(t)
		port := reserveEphemeralPort(t)
		if err := daemon.WriteDaemonPID(dataDir, proc.Process.Pid, "127.0.0.1", port); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}

		var code int
		stdout, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("stop", nil, dataDir)
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0 (stderr=%q)", code, stderr)
		}
		if !strings.Contains(stdout, strconv.Itoa(proc.Process.Pid)) || !strings.Contains(stdout, "gestoppt") {
			t.Errorf("unexpected stop output: %q", stdout)
		}
	})

	t.Run("start_when_already_running_returns_1", func(t *testing.T) {
		dataDir := t.TempDir()
		proc := startSleepProcess(t)
		port := reserveEphemeralPort(t)
		if err := daemon.WriteDaemonPID(dataDir, proc.Process.Pid, "127.0.0.1", port); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}

		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("start", []string{"--host", "127.0.0.1", "--port", strconv.Itoa(port)}, dataDir)
		})
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr, "Hintergrund-Start fehlgeschlagen") {
			t.Errorf("expected start failure on stderr, got: %q", stderr)
		}
	})

	t.Run("start_and_restart_ephemeral_ports", func(t *testing.T) {
		startDir := t.TempDir()
		startPort := reserveEphemeralPort(t)
		var startCode int
		startOut, startErr := captureOutput(t, func() {
			startCode = runDaemonLifecycleCommand("start", []string{"--host", "127.0.0.1", "--port", strconv.Itoa(startPort)}, startDir)
		})
		if pid, err := daemon.ReadPID(startDir); err == nil {
			cleanupSpawnedPID(t, startDir, pid)
		}
		if startCode != 0 {
			t.Fatalf("start code = %d, want 0 (stderr=%q)", startCode, startErr)
		}
		for _, want := range []string{"läuft jetzt im Hintergrund", "http://127.0.0.1:" + strconv.Itoa(startPort), "Log-Datei:"} {
			if !strings.Contains(startOut, want) {
				t.Errorf("start stdout missing %q:\n%s", want, startOut)
			}
		}

		restartDir := t.TempDir()
		oldProc := startSleepProcess(t)
		restartPort := reserveEphemeralPort(t)
		if err := daemon.WriteDaemonPID(restartDir, oldProc.Process.Pid, "127.0.0.1", restartPort); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}
		var restartCode int
		restartOut, restartErr := captureOutput(t, func() {
			restartCode = runDaemonLifecycleCommand("restart", []string{"--host", "127.0.0.1", "--port", strconv.Itoa(restartPort)}, restartDir)
		})
		if pid, err := daemon.ReadPID(restartDir); err == nil {
			cleanupSpawnedPID(t, restartDir, pid)
		}
		if restartCode != 0 {
			t.Fatalf("restart code = %d, want 0 (stderr=%q)", restartCode, restartErr)
		}
		for _, want := range []string{
			"PID " + strconv.Itoa(oldProc.Process.Pid),
			"gestoppt",
			"neu gestartet",
			"http://127.0.0.1:" + strconv.Itoa(restartPort),
		} {
			if !strings.Contains(restartOut, want) {
				t.Errorf("restart stdout missing %q:\n%s", want, restartOut)
			}
		}
	})
}

func TestRunOpenCommandDiscoveryExtra(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Setenv("DISPLAY", "")
		t.Setenv("WAYLAND_DISPLAY", "")
	}

	t.Run("discovers_url_from_env", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok","name":"zenit-ops"}`)
		}))
		defer ts.Close()
		t.Setenv("ZENIT_OPS_URL", ts.URL)

		var code int
		stdout, stderr := captureOutput(t, func() {
			code = runOpenCommand(nil, t.TempDir())
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if !strings.Contains(stdout, ts.URL) {
			t.Errorf("expected discovered URL %q in stdout, got: %q", ts.URL, stdout)
		}
		if strings.Contains(stderr, "antwortet derzeit nicht") {
			t.Errorf("unexpected unreachable warning: %q", stderr)
		}
	})

	t.Run("discovers_url_from_metadata_when_unreachable", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_URL", "")
		dataDir := t.TempDir()
		port := reserveEphemeralPort(t)
		if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), "127.0.0.1", port); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}

		var code int
		stdout, stderr := captureOutput(t, func() {
			code = runOpenCommand(nil, dataDir)
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		wantURL := "http://127.0.0.1:" + strconv.Itoa(port)
		if !strings.Contains(stdout, wantURL) {
			t.Errorf("expected metadata URL %q in stdout, got: %q", wantURL, stdout)
		}
		if !strings.Contains(stderr, "antwortet derzeit nicht") {
			t.Errorf("expected unreachable warning on stderr, got: %q", stderr)
		}
	})
}

func TestMainVersionAndUsage(t *testing.T) {
	setupIsolatedMainEnv(t, []string{"zenit-ops", "-version"}, true)

	stdout, stderr := captureOutput(t, func() {
		main()
		flag.Usage()
	})
	if !strings.Contains(stdout, "zenit-ops "+version) {
		t.Errorf("expected version output, got stdout=%q", stdout)
	}
	for _, want := range []string{"Zenit Ops v" + version, "Verwendung:", "self-verify", "Server- & Daemon-Flags:"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("usage missing %q:\n%s", want, stderr)
		}
	}
}

func TestMainDaemonStatusFlag(t *testing.T) {
	port := reserveEphemeralPort(t)
	setupIsolatedMainEnv(t, []string{"zenit-ops", "-daemon-status", "-port", strconv.Itoa(port)}, true)

	stdout, _ := captureOutput(t, func() {
		main()
	})
	for _, want := range []string{"Daemon läuft:", "Daemon-Log:", "Autostart aktiv:", "Autostart-Datei:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("daemon-status output missing %q:\n%s", want, stdout)
		}
	}
}

func TestMainInstallAndUninstallAutostartFlags(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("isolated systemd autostart test targets linux XDG_CONFIG_HOME")
	}
	port := reserveEphemeralPort(t)
	dataDir, xdgDir := setupIsolatedMainEnv(t, []string{"zenit-ops", "-install-autostart", "-host", "127.0.0.1", "-port", strconv.Itoa(port)}, true)
	unitPath := filepath.Join(xdgDir, "systemd", "user", "zenit-ops.service")

	installOut, _ := captureOutput(t, func() {
		main()
	})
	if !strings.Contains(installOut, "Autostart aktiviert") || !strings.Contains(installOut, unitPath) {
		t.Errorf("unexpected install output: %q", installOut)
	}
	unitBytes, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("expected systemd unit at %s: %v", unitPath, err)
	}
	if !strings.Contains(string(unitBytes), "--port "+strconv.Itoa(port)) {
		t.Errorf("unit missing port %d:\n%s", port, string(unitBytes))
	}

	os.Args = []string{"zenit-ops", "-uninstall-autostart"}
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	t.Setenv("ZENIT_OPS_HOME", dataDir)

	uninstallOut, _ := captureOutput(t, func() {
		main()
	})
	if !strings.Contains(uninstallOut, "Autostart entfernt") {
		t.Errorf("unexpected uninstall output: %q", uninstallOut)
	}
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Errorf("expected unit file to be removed, stat err = %v", err)
	}
}

func TestMainStopDaemonFlag(t *testing.T) {
	proc := startSleepProcess(t)
	port := reserveEphemeralPort(t)
	dataDir, _ := setupIsolatedMainEnv(t, []string{"zenit-ops", "-stop-daemon"}, false)
	if err := daemon.WriteDaemonPID(dataDir, proc.Process.Pid, "127.0.0.1", port); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}

	stdout, _ := captureOutput(t, func() {
		main()
	})
	if !strings.Contains(stdout, strconv.Itoa(proc.Process.Pid)) || !strings.Contains(stdout, "gestoppt") {
		t.Errorf("unexpected -stop-daemon output: %q", stdout)
	}
}

func TestMainServerStartupAndGracefulShutdown(t *testing.T) {
	port := reserveEphemeralPort(t)
	dataDir, _ := setupIsolatedMainEnv(t, []string{"zenit-ops", "-port", strconv.Itoa(port), "-host", "127.0.0.1"}, true)

	healthURL := "http://127.0.0.1:" + strconv.Itoa(port) + "/api/health"
	client := &http.Client{
		Timeout:   500 * time.Millisecond,
		Transport: &http.Transport{DisableKeepAlives: true},
	}

	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)

	probeErrCh := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		var lastErr error
		for time.Now().Before(deadline) {
			resp, err := client.Get(healthURL)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					probeErrCh <- nil
					_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
					return
				}
				lastErr = io.ErrUnexpectedEOF
			} else {
				lastErr = err
			}
			time.Sleep(50 * time.Millisecond)
		}
		probeErrCh <- lastErr
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()

	stdout, _ := captureOutput(t, func() {
		main()
	})

	if err := <-probeErrCh; err != nil {
		t.Fatalf("health check before shutdown failed: %v (logs:\n%s)", err, logBuf.String())
	}
	for _, want := range []string{
		"Zenit Ops v" + version,
		"http://127.0.0.1:" + strconv.Itoa(port),
		"LAN-Code:",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("startup banner missing %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(logBuf.String(), "Beende Server") {
		t.Errorf("expected graceful shutdown log, got:\n%s", logBuf.String())
	}
	if _, err := daemon.ReadPID(dataDir); err == nil {
		t.Errorf("expected PID file to be cleared after graceful shutdown")
	}
}

func TestMainServerPortInUseWithSelfPIDAndWorkspace(t *testing.T) {
	bindHost := "127.0.0.1"
	var ln net.Listener
	if lanIP := server.DetectLANIP(); lanIP != "" {
		if ip := net.ParseIP(lanIP); ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() {
			if candidate, err := net.Listen("tcp", net.JoinHostPort(lanIP, "0")); err == nil {
				bindHost = lanIP
				ln = candidate
			}
		}
	}
	if ln == nil {
		var err error
		ln, err = net.Listen("tcp", net.JoinHostPort(bindHost, "0"))
		if err != nil {
			t.Fatalf("listen busy port: %v", err)
		}
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	dataDir, _ := setupIsolatedMainEnv(t, []string{"zenit-ops", "-port", strconv.Itoa(port), "-host", bindHost, "-headless"}, true)
	if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), bindHost, port); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.AddWorkspace("demo", t.TempDir(), "", ""); err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)

	captureOutput(t, func() {
		main()
	})
	if !strings.Contains(logBuf.String(), "Server-Fehler:") {
		t.Errorf("expected server listen error log, got:\n%s", logBuf.String())
	}
}
