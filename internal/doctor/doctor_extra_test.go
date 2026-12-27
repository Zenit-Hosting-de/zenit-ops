package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

func exitedPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatalf("spawn exited helper process: %v", err)
	}
	if cmd.Process == nil || cmd.Process.Pid <= 0 {
		t.Fatal("expected valid PID from exited helper process")
	}
	return cmd.Process.Pid
}

func TestRunWithOptionsNilContextDefaultDataDirAndJSONContract(t *testing.T) {
	missingHome := filepath.Join(t.TempDir(), "zenit-missing-home")
	t.Setenv("ZENIT_OPS_HOME", missingHome)

	storeDir := t.TempDir()
	store, err := config.NewStore(storeDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}

	var probedURL string
	// Passing nil context exercises the nil-ctx fallback without contacting port 3333.
	var nilCtx context.Context
	rep := RunWithOptions(nilCtx, Options{
		Store: store,
		LookPath: func(bin string) (string, error) {
			switch bin {
			case "git":
				return "   ", nil // whitespace path must be treated as missing
			case "go":
				return "/usr/bin/go", nil
			case "chromium":
				return "/usr/bin/chromium", nil
			case "codex":
				return "/usr/local/bin/codex", nil
			default:
				return "", errors.New("not found")
			}
		},
		RunCmd: func(ctx context.Context, name string, args ...string) (string, error) {
			if name == "/usr/bin/go" {
				return "", errors.New("version failed")
			}
			return "\r\n  " + filepath.Base(name) + " v2.0.0  \r\nextra line\n", nil
		},
		CheckHTTP: func(ctx context.Context, targetURL string) error {
			probedURL = targetURL
			return errors.New("offline")
		},
	})

	if rep.OK {
		t.Fatalf("expected OK=false when git is blank/missing, got %+v", rep)
	}
	if probedURL != "http://127.0.0.1:3333/api/health" {
		t.Fatalf("expected default daemon probe URL http://127.0.0.1:3333/api/health, got %q", probedURL)
	}

	if chk := findCheck(t, rep, "toolchain-git"); chk.Status != StatusFail {
		t.Fatalf("expected whitespace git path to fail, got %+v", chk)
	}
	if chk := findCheck(t, rep, "toolchain-go"); chk.Status != StatusPass || chk.Version != "" {
		t.Fatalf("expected go pass with empty version on cmd error, got %+v", chk)
	}
	if chk := findCheck(t, rep, "toolchain-chrome"); chk.Status != StatusPass || chk.Detail != "/usr/bin/chromium" || chk.Version != "chromium v2.0.0" {
		t.Fatalf("expected chromium fallback pass with trimmed first line, got %+v", chk)
	}
	if chk := findCheck(t, rep, "forge-gh"); chk.Status != StatusWarn || !strings.Contains(chk.Detail, "gh nicht im PATH") {
		t.Fatalf("expected missing gh warn, got %+v", chk)
	}
	if chk := findCheck(t, rep, "daemon-datadir"); chk.Status != StatusWarn || !strings.Contains(chk.Detail, missingHome) {
		t.Fatalf("expected missing ZENIT_OPS_HOME datadir warn, got %+v", chk)
	}
	if chk := findCheck(t, rep, "workspaces-registered"); chk.Status != StatusWarn || !strings.Contains(chk.Detail, "Keine Workspaces") {
		t.Fatalf("expected empty workspace list warn, got %+v", chk)
	}
	for _, c := range rep.Checks {
		if c.ID == "ai-cli-availability" {
			t.Fatalf("did not expect ai-cli-availability failure when codex is present: %+v", c)
		}
	}

	if rep.Summary.Pass+rep.Summary.Warn+rep.Summary.Fail != len(rep.Checks) {
		t.Fatalf("summary %+v does not match len(checks)=%d", rep.Summary, len(rep.Checks))
	}

	// Verify JSON serialization contract and omitempty fields.
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("json.Marshal(Report): %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("json.Unmarshal raw map: %v", err)
	}
	for _, key := range []string{"ok", "checkedAt", "summary", "checks"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("expected top-level JSON key %q in %s", key, string(raw))
		}
	}
	rawChecks, ok := payload["checks"].([]any)
	if !ok || len(rawChecks) != len(rep.Checks) {
		t.Fatalf("unexpected checks array in JSON: %T len=%d", payload["checks"], len(rawChecks))
	}
	for _, item := range rawChecks {
		obj, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("expected object check entry, got %T", item)
		}
		if obj["id"] == "toolchain-go" {
			if _, has := obj["version"]; has {
				t.Fatalf("expected empty version to be omitted for toolchain-go: %+v", obj)
			}
			if _, has := obj["fixHint"]; has {
				t.Fatalf("expected empty fixHint to be omitted for toolchain-go: %+v", obj)
			}
		}
		if obj["id"] == "toolchain-git" {
			if _, has := obj["fixHint"]; !has {
				t.Fatalf("expected fixHint to be serialized for failed toolchain-git: %+v", obj)
			}
		}
	}

	var decoded Report
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Report): %v", err)
	}
	if decoded.OK != rep.OK || decoded.Summary != rep.Summary || len(decoded.Checks) != len(rep.Checks) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", decoded, rep)
	}
}

func TestRunWithOptionsTimeoutAndBrowserPlatformFallback(t *testing.T) {
	dataDir := t.TempDir()
	var cmdTimedOut, httpTimedOut atomic.Bool

	rep := RunWithOptions(context.Background(), Options{
		DataDir:      dataDir,
		Port:         45100,
		CheckTimeout: 30 * time.Millisecond,
		LookPath: func(bin string) (string, error) {
			if bin == "git" || bin == "claude" || bin == "gh" || bin == "chromium" {
				return "/usr/bin/" + bin, nil
			}
			return "", errors.New("not found")
		},
		RunCmd: func(ctx context.Context, name string, args ...string) (string, error) {
			<-ctx.Done()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				cmdTimedOut.Store(true)
			}
			return "", ctx.Err()
		},
		CheckHTTP: func(ctx context.Context, targetURL string) error {
			<-ctx.Done()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				httpTimedOut.Store(true)
			}
			return ctx.Err()
		},
	})

	if !cmdTimedOut.Load() {
		t.Fatal("expected RunCmd context to hit DeadlineExceeded")
	}
	if !httpTimedOut.Load() {
		t.Fatal("expected CheckHTTP context to hit DeadlineExceeded")
	}
	if chk := findCheck(t, rep, "toolchain-git"); chk.Status != StatusPass || chk.Version != "" {
		t.Fatalf("expected timed-out git version probe to keep pass with empty version, got %+v", chk)
	}
	if chk := findCheck(t, rep, "toolchain-chrome"); chk.Status != StatusPass || chk.Version != "" {
		t.Fatalf("expected timed-out browser version probe to keep pass with empty version, got %+v", chk)
	}
	if chk := findCheck(t, rep, "forge-gh"); chk.Status != StatusWarn || chk.Version != "" {
		t.Fatalf("expected timed-out gh check to warn with empty version, got %+v", chk)
	}
	if chk := findCheck(t, rep, "daemon-status"); chk.Status != StatusWarn {
		t.Fatalf("expected timed-out daemon probe to warn, got %+v", chk)
	}

	// Empty PATH with customLookPath=false exercises platformBrowserPaths fallback.
	t.Setenv("PATH", t.TempDir())
	browserChk := runBrowserCheck(context.Background(), 50*time.Millisecond, exec.LookPath, defaultRunCmd, false, false)
	if runtime.GOOS == "linux" && browserChk.Status != StatusWarn {
		t.Fatalf("expected warn on linux with empty PATH, got %+v", browserChk)
	}
	if got := platformBrowserPaths(); runtime.GOOS == "linux" && got != nil {
		t.Fatalf("expected nil platformBrowserPaths on linux, got %v", got)
	}
}

func TestDaemonStatusAndHostPortEdgeCases(t *testing.T) {
	deadPID := exitedPID(t)

	t.Run("running_but_unreachable_normalizes_wildcard_host", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), "0.0.0.0", 45123); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}
		var gotURL string
		checks := runDaemonChecks(context.Background(), 100*time.Millisecond, dataDir, 0, func(ctx context.Context, url string) error {
			gotURL = url
			return errors.New("connection reset")
		})
		if gotURL != "http://127.0.0.1:45123/api/health" {
			t.Fatalf("expected normalized wildcard host URL, got %q", gotURL)
		}
		if checks[0].Status != StatusWarn || !strings.Contains(checks[0].Detail, strconv.Itoa(os.Getpid())) || !strings.Contains(checks[0].Detail, "connection reset") {
			t.Fatalf("unexpected daemon check: %+v", checks[0])
		}
		if checks[1].Status != StatusPass {
			t.Fatalf("expected datadir pass, got %+v", checks[1])
		}
	})

	t.Run("not_running_but_reachable_normalizes_ipv6_wildcard", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := daemon.WriteDaemonPID(dataDir, deadPID, "::", 45124); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}
		checks := runDaemonChecks(context.Background(), 100*time.Millisecond, dataDir, 0, func(ctx context.Context, url string) error {
			if url != "http://127.0.0.1:45124/api/health" {
				t.Fatalf("unexpected probe URL: %s", url)
			}
			return nil
		})
		if checks[0].Status != StatusPass || checks[0].Detail != "erreichbar unter http://127.0.0.1:45124" {
			t.Fatalf("unexpected daemon check: %+v", checks[0])
		}
	})

	t.Run("stale_pid_unreachable_and_bracketed_ipv6", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := daemon.WriteDaemonPID(dataDir, deadPID, "[::]", 45125); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}
		checks := runDaemonChecks(context.Background(), 100*time.Millisecond, dataDir, 0, func(ctx context.Context, url string) error {
			if url != "http://127.0.0.1:45125/api/health" {
				t.Fatalf("unexpected probe URL: %s", url)
			}
			return errors.New("refused")
		})
		want := "verwaiste PID " + strconv.Itoa(deadPID)
		if checks[0].Status != StatusWarn || !strings.Contains(checks[0].Detail, want) {
			t.Fatalf("expected stale PID warning containing %q, got %+v", want, checks[0])
		}
	})

	t.Run("custom_host_and_port_override", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := daemon.WriteDaemonPID(dataDir, deadPID, "localhost", 45126); err != nil {
			t.Fatalf("WriteDaemonPID: %v", err)
		}
		var gotURL string
		checks := runDaemonChecks(context.Background(), 100*time.Millisecond, dataDir, 45127, func(ctx context.Context, url string) error {
			gotURL = url
			return nil
		})
		if gotURL != "http://localhost:45127/api/health" {
			t.Fatalf("expected custom host with override port, got %q", gotURL)
		}
		if checks[0].Status != StatusPass || checks[0].Detail != "erreichbar unter http://localhost:45127" {
			t.Fatalf("unexpected daemon check: %+v", checks[0])
		}
	})

	t.Run("datadir_is_regular_file_warns", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		checks := runDaemonChecks(context.Background(), 100*time.Millisecond, filePath, 45128, func(ctx context.Context, url string) error {
			return errors.New("offline")
		})
		if checks[1].Status != StatusWarn || !strings.Contains(checks[1].Detail, "noch nicht angelegt") {
			t.Fatalf("expected non-dir datadir warn, got %+v", checks[1])
		}
	})
}

func TestForgeGHAndBinaryNonExecutablePaths(t *testing.T) {
	dir := t.TempDir()
	dirLook := func(bin string) (string, error) {
		return dir, nil
	}

	ghChk := runForgeGHCheck(context.Background(), 100*time.Millisecond, dirLook, defaultRunCmd, false)
	if ghChk.Status != StatusPass || ghChk.Detail != dir || ghChk.Version != "" {
		t.Fatalf("expected non-executable gh directory to return plain pass, got %+v", ghChk)
	}

	binChk := runBinaryCheck(context.Background(), 100*time.Millisecond, CategoryToolchain, "t-dir", "DirBin", "dirbin", []string{"--version"}, false, "hint", dirLook, defaultRunCmd, false)
	if binChk.Status != StatusPass || binChk.Version != "" {
		t.Fatalf("expected non-executable binary to skip version command, got %+v", binChk)
	}

	browserChk := runBrowserCheck(context.Background(), 100*time.Millisecond, dirLook, defaultRunCmd, true, false)
	if browserChk.Status != StatusPass || browserChk.Version != "" {
		t.Fatalf("expected non-executable browser to skip version command, got %+v", browserChk)
	}

	ghAuthOnly := runForgeGHCheck(context.Background(), 100*time.Millisecond,
		func(string) (string, error) { return "/usr/bin/gh", nil },
		func(ctx context.Context, name string, args ...string) (string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "", errors.New("boom")
			}
			return "ok", nil
		},
		true,
	)
	if ghAuthOnly.Status != StatusPass || ghAuthOnly.Version != "" || !strings.Contains(ghAuthOnly.Detail, "authentifiziert") {
		t.Fatalf("expected authenticated gh pass even when --version fails, got %+v", ghAuthOnly)
	}
}

func TestWorkspaceChecksMissingHealedAndEmptyLayerName(t *testing.T) {
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}

	wsValidDir := t.TempDir()
	wsValid, err := store.AddWorkspace("ValidNoLayers", wsValidDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace valid: %v", err)
	}

	wsMissingDir := filepath.Join(t.TempDir(), "gone-ws")
	if err := os.MkdirAll(wsMissingDir, 0o755); err != nil {
		t.Fatalf("mkdir wsMissingDir: %v", err)
	}
	wsMissing, err := store.AddWorkspace("MissingWS", wsMissingDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace missing: %v", err)
	}
	if err := os.RemoveAll(wsMissingDir); err != nil {
		t.Fatalf("remove wsMissingDir: %v", err)
	}

	wsHealedDir := t.TempDir()
	origSub := filepath.Join(wsHealedDir, "app-frontend")
	actualSub := filepath.Join(wsHealedDir, "App-Frontend")
	if err := os.MkdirAll(origSub, 0o755); err != nil {
		t.Fatalf("mkdir app-frontend: %v", err)
	}
	wsHealed, err := store.AddWorkspace("HealedWS", wsHealedDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace healed: %v", err)
	}
	if _, err := store.SetLayers(wsHealed.ID, []config.LayerConfig{
		{ID: "fe", Name: "", Role: "frontend", Path: "app-frontend"},
		{ID: "api", Name: "   ", Role: "backend", Path: "does-not-exist"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	// Rename after SetLayers so config retains the old path and doctor triggers auto-heal detection.
	if err := os.Rename(origSub, actualSub); err != nil {
		t.Fatalf("rename app-frontend -> App-Frontend: %v", err)
	}

	// Simulate an older config.json on disk where layer.name is omitted/empty.
	rawCfg, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	var cfgMap map[string]any
	if err := json.Unmarshal(rawCfg, &cfgMap); err != nil {
		t.Fatalf("unmarshal config.json: %v", err)
	}
	for _, item := range cfgMap["workspaces"].([]any) {
		wsMap := item.(map[string]any)
		if wsMap["id"] != wsHealed.ID {
			continue
		}
		for _, li := range wsMap["layers"].([]any) {
			lm := li.(map[string]any)
			lm["name"] = "   "
		}
	}
	patched, err := json.Marshal(cfgMap)
	if err != nil {
		t.Fatalf("marshal patched config.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), patched, 0o600); err != nil {
		t.Fatalf("write patched config.json: %v", err)
	}
	reloadedStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload config.NewStore: %v", err)
	}

	checks := runWorkspaceChecks(reloadedStore)
	rep := Report{Checks: checks}

	validChk := findCheck(t, rep, "workspace-"+wsValid.ID)
	if validChk.Status != StatusPass || validChk.Detail != wsValidDir {
		t.Fatalf("expected valid workspace without layers to report bare path, got %+v", validChk)
	}

	missingChk := findCheck(t, rep, "workspace-"+wsMissing.ID)
	if missingChk.Status != StatusFail || !strings.Contains(missingChk.Detail, wsMissingDir) || missingChk.FixHint == "" {
		t.Fatalf("expected missing workspace fail, got %+v", missingChk)
	}

	healedChk := findCheck(t, rep, "workspace-"+wsHealed.ID+"-layer-fe")
	if healedChk.Status != StatusWarn || !strings.Contains(healedChk.Name, "/ fe") || !strings.Contains(healedChk.Detail, "alternativ gefunden:") || !strings.Contains(healedChk.Detail, actualSub) {
		t.Fatalf("expected healed layer warning with ID fallback name, got %+v", healedChk)
	}

	apiChk := findCheck(t, rep, "workspace-"+wsHealed.ID+"-layer-api")
	if apiChk.Status != StatusFail || !strings.Contains(apiChk.Name, "/ api") {
		t.Fatalf("expected missing layer fail with ID fallback name, got %+v", apiChk)
	}
}

func TestDoctorHelpersEdgeCases(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	wsBase := filepath.Join(t.TempDir(), "ws")

	pathCases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: filepath.Clean(wsBase)},
		{name: "dot", raw: ".", want: filepath.Clean(wsBase)},
		{name: "tilde_only", raw: "~", want: filepath.Clean(homeDir)},
		{name: "tilde_slash", raw: "~/proj/sub", want: filepath.Join(homeDir, "proj", "sub")},
		{name: "tilde_backslash", raw: `~\win\sub`, want: filepath.Join(homeDir, `win\sub`)},
		{name: "relative", raw: "apps/web", want: filepath.Join(wsBase, "apps", "web")},
		{name: "absolute_unclean", raw: filepath.Join(wsBase, "a", "..", "b"), want: filepath.Join(wsBase, "b")},
	}
	for _, tc := range pathCases {
		t.Run("resolve_"+tc.name, func(t *testing.T) {
			if got := resolveExactLayerPath(wsBase, tc.raw); got != tc.want {
				t.Fatalf("resolveExactLayerPath(%q, %q) = %q, want %q", wsBase, tc.raw, got, tc.want)
			}
		})
	}

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "file.txt")
	if err := os.WriteFile(tmpFile, []byte("ok"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if isExistingDir("") || isExistingDir("   ") || isExistingDir(tmpFile) || isExistingDir(filepath.Join(tmpDir, "missing")) {
		t.Fatal("expected isExistingDir to return false for blank, file, and missing paths")
	}
	if !isExistingDir(tmpDir) {
		t.Fatal("expected isExistingDir to return true for existing directory")
	}

	if !canExecuteBinary(filepath.Join(tmpDir, "missing"), true) {
		t.Fatal("expected canExecuteBinary=true when customRunCmd=true")
	}
	if !canExecuteBinary(tmpFile, false) {
		t.Fatal("expected canExecuteBinary=true for regular file")
	}
	if canExecuteBinary(tmpDir, false) || canExecuteBinary(filepath.Join(tmpDir, "missing"), false) {
		t.Fatal("expected canExecuteBinary=false for directory and missing path")
	}

	longLine := strings.Repeat("a", 150)
	if got := firstNonEmptyLine("\r\n   \n\thello\r\nsecond"); got != "hello" {
		t.Fatalf("firstNonEmptyLine multiline = %q, want %q", got, "hello")
	}
	if got := firstNonEmptyLine("  \r\n\t  "); got != "" {
		t.Fatalf("firstNonEmptyLine blank = %q, want empty", got)
	}
	if got := firstNonEmptyLine(longLine); len(got) != 120 {
		t.Fatalf("firstNonEmptyLine truncation len = %d, want 120", len(got))
	}

	out, err := defaultRunCmd(context.Background(), "sh", "-c", "echo doctor-ok")
	if err != nil || strings.TrimSpace(out) != "doctor-ok" {
		t.Fatalf("defaultRunCmd success = (%q, %v)", out, err)
	}
	shortCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := defaultRunCmd(shortCtx, "sh", "-c", "exec sleep 2"); err == nil {
		t.Fatal("expected defaultRunCmd to fail on deadline exceeded")
	}

	if err := defaultCheckHTTP(context.Background(), "://invalid-url"); err == nil {
		t.Fatal("expected defaultCheckHTTP to reject invalid URL")
	}

	statusSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	if err := defaultCheckHTTP(context.Background(), statusSrv.URL+"/ok"); err != nil {
		statusSrv.Close()
		t.Fatalf("expected 200 OK to succeed, got %v", err)
	}
	if err := defaultCheckHTTP(context.Background(), statusSrv.URL+"/fail"); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		statusSrv.Close()
		t.Fatalf("expected HTTP 503 error, got %v", err)
	}
	closedURL := statusSrv.URL + "/ok"
	statusSrv.Close()
	if err := defaultCheckHTTP(context.Background(), closedURL); err == nil {
		t.Fatal("expected closed server request to fail")
	}
}
