package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/server"
)

func captureOutput(t *testing.T, fn func()) (stdout, stderr string) {
	t.Helper()

	origOut := os.Stdout
	origErr := os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		t.Fatalf("stderr pipe: %v", err)
	}

	os.Stdout = outW
	os.Stderr = errW
	defer func() {
		os.Stdout = origOut
		os.Stderr = origErr
	}()

	fn()

	_ = outW.Close()
	_ = errW.Close()

	var outBuf, errBuf bytes.Buffer
	_, _ = io.Copy(&outBuf, outR)
	_, _ = io.Copy(&errBuf, errR)
	_ = outR.Close()
	_ = errR.Close()
	return outBuf.String(), errBuf.String()
}

func TestPrintStartupBanner(t *testing.T) {
	t.Run("env_token_and_no_providers", func(t *testing.T) {
		auth := server.NewAuthenticatorWithToken("tok-env-1234")
		out, _ := captureOutput(t, func() {
			printStartupBanner("http://127.0.0.1:3333", "http://192.168.1.10:3333", auth, nil)
		})
		for _, want := range []string{
			"Zenit Ops v" + version,
			"http://127.0.0.1:3333",
			"http://192.168.1.10:3333",
			"tok-env-1234",
			"ZENIT_OPS_TOKEN",
			"keine CLI-Agenten im PATH gefunden",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("banner missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("file_token_and_discovered_providers", func(t *testing.T) {
		auth, err := server.NewAuthenticator(t.TempDir())
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		discovered := []providers.ProviderStatus{
			{ID: "codex", Name: "Codex CLI", Binary: "codex", Found: true},
			{ID: "missing", Name: "Missing CLI", Binary: "missing-cli", Found: false},
		}
		out, _ := captureOutput(t, func() {
			printStartupBanner("http://127.0.0.1:4444", "http://10.0.0.5:4444", auth, discovered)
		})
		for _, want := range []string{
			"http://127.0.0.1:4444",
			"http://10.0.0.5:4444",
			auth.Token(),
			"Token-Datei:",
			auth.TokenPath(),
			"Codex CLI (codex)",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("banner missing %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "Missing CLI") {
			t.Errorf("banner should omit unavailable provider:\n%s", out)
		}
	})
}

func TestDispatchMainSubcommand(t *testing.T) {
	dataDir := t.TempDir()
	cases := []struct {
		name        string
		args        []string
		wantHandled bool
		wantCode    int
	}{
		{name: "empty", args: nil, wantHandled: false, wantCode: 0},
		{name: "unknown", args: []string{"status"}, wantHandled: false, wantCode: 0},
		{name: "daemon_without_action", args: []string{"daemon"}, wantHandled: false, wantCode: 0},
		{name: "daemon_status_delegated", args: []string{"daemon", "status"}, wantHandled: false, wantCode: 0},
		{name: "daemon_logs_delegated", args: []string{"daemon", "logs"}, wantHandled: false, wantCode: 0},
		{name: "daemon_start_help", args: []string{"daemon", "start", "--help"}, wantHandled: true, wantCode: 0},
		{name: "daemon_stop_help", args: []string{"daemon", "stop", "--help"}, wantHandled: true, wantCode: 0},
		{name: "daemon_restart_help", args: []string{"daemon", "restart", "--help"}, wantHandled: true, wantCode: 0},
		{name: "daemon_start_bad_flag", args: []string{"daemon", "start", "--unknown-flag"}, wantHandled: true, wantCode: 2},
		{name: "daemon_stop_extra_arg", args: []string{"daemon", "stop", "extra"}, wantHandled: true, wantCode: 2},
		{name: "open_help", args: []string{"open", "--help"}, wantHandled: true, wantCode: 0},
		{name: "open_bad_flag", args: []string{"open", "--unknown-flag"}, wantHandled: true, wantCode: 2},
		{name: "open_extra_arg", args: []string{"open", "extra"}, wantHandled: true, wantCode: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var handled bool
			var code int
			captureOutput(t, func() {
				handled, code = dispatchMainSubcommand(tc.args, dataDir)
			})
			if handled != tc.wantHandled || code != tc.wantCode {
				t.Errorf("dispatchMainSubcommand(%v) = (%v, %d), want (%v, %d)",
					tc.args, handled, code, tc.wantHandled, tc.wantCode)
			}
		})
	}
}

func TestRunDaemonLifecycleCommand(t *testing.T) {
	t.Run("unknown_action_returns_2", func(t *testing.T) {
		var code int
		captureOutput(t, func() {
			code = runDaemonLifecycleCommand("bogus", nil, t.TempDir())
		})
		if code != 2 {
			t.Errorf("code = %d, want 2", code)
		}
	})

	t.Run("loads_metadata_defaults_for_flags", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := daemon.WriteForegroundPID(dataDir, os.Getpid(), "127.0.0.1", 4567); err != nil {
			t.Fatalf("WriteForegroundPID: %v", err)
		}
		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("start", []string{"--help"}, dataDir)
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if !strings.Contains(stderr, "127.0.0.1") || !strings.Contains(stderr, "4567") {
			t.Errorf("expected metadata defaults in help output, got:\n%s", stderr)
		}
	})

	t.Run("stop_when_not_running_returns_1", func(t *testing.T) {
		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("stop", nil, t.TempDir())
		})
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr, "Stoppen fehlgeschlagen") {
			t.Errorf("expected stop failure message on stderr, got: %q", stderr)
		}
	})

	t.Run("restart_rejects_unexpected_arg", func(t *testing.T) {
		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("restart", []string{"extra"}, t.TempDir())
		})
		if code != 2 {
			t.Errorf("code = %d, want 2", code)
		}
		if !strings.Contains(stderr, "extra") {
			t.Errorf("expected unexpected arg in stderr, got: %q", stderr)
		}
	})
}

func TestRunOpenCommand(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Setenv("DISPLAY", "")
		t.Setenv("WAYLAND_DISPLAY", "")
	}

	t.Run("healthy_explicit_url", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"ok","name":"zenit-ops"}`)
		}))
		defer ts.Close()

		var code int
		stdout, stderr := captureOutput(t, func() {
			code = runOpenCommand([]string{"--url", ts.URL}, t.TempDir())
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if !strings.Contains(stdout, ts.URL) {
			t.Errorf("expected target URL in stdout, got: %q", stdout)
		}
		if strings.Contains(stderr, "antwortet derzeit nicht") {
			t.Errorf("did not expect unreachable warning for healthy server, got: %q", stderr)
		}
	})

	t.Run("unreachable_port_flag_warns_and_exits_0", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		u, err := url.Parse(ts.URL)
		if err != nil {
			t.Fatalf("parse server url: %v", err)
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil {
			t.Fatalf("parse port: %v", err)
		}
		ts.Close()

		var code int
		stdout, stderr := captureOutput(t, func() {
			code = runOpenCommand([]string{"--port", strconv.Itoa(port)}, t.TempDir())
		})
		if code != 0 {
			t.Fatalf("code = %d, want 0", code)
		}
		if !strings.Contains(stderr, "antwortet derzeit nicht") {
			t.Errorf("expected unreachable warning on stderr, got: %q", stderr)
		}
		if !strings.Contains(stdout, "http://127.0.0.1:"+strconv.Itoa(port)) {
			t.Errorf("expected port URL in stdout, got: %q", stdout)
		}
	})
}
