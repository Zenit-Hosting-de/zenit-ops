package selfdev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func writeExecScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatalf("write script %s: %v", p, err)
	}
	return p
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func makeFakeHealthyHealthServer(t *testing.T) (*httptest.Server, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse httptest url %q: %v", srv.URL, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse httptest port %q: %v", u.Port(), err)
	}
	return srv, port
}

func TestTailBufferAndTruncateHelpers(t *testing.T) {
	// Default maxBytes when <= 0
	defBuf := newTailBuffer(0)
	if defBuf.maxBytes != maxStepOutputBytes {
		t.Fatalf("newTailBuffer(0).maxBytes = %d, want %d", defBuf.maxBytes, maxStepOutputBytes)
	}

	// Small buffer: normal append, overflow shift, and write >= maxBytes with split UTF-8 rune.
	tb := newTailBuffer(8)
	_, _ = tb.Write([]byte("abcd"))
	if got := tb.String(); got != "abcd" {
		t.Fatalf("tb.String() = %q, want abcd", got)
	}
	_, _ = tb.Write([]byte("efghij")) // overflow shift -> "cdefghij"
	if got := tb.String(); got != "cdefghij" {
		t.Fatalf("tb.String() overflow = %q, want cdefghij", got)
	}
	// "xx" + 2-byte "ä" + 4-byte "🙂" + "z" => len=9, cut keeps last 8 bytes starting mid-rune.
	_, _ = tb.Write([]byte("xxä🙂z"))
	if got := tb.String(); !strings.HasSuffix(got, "z") || strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("tb.String() split UTF-8 = %q", got)
	}

	// truncateTailString
	if got := truncateTailString("hello", 0); got != "hello" {
		t.Fatalf("truncateTailString max<=0 = %q", got)
	}
	if got := truncateTailString("hello", 10); got != "hello" {
		t.Fatalf("truncateTailString short = %q", got)
	}
	if got := truncateTailString("aäb€c", 5); !strings.HasSuffix(got, "c") || strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("truncateTailString UTF-8 = %q", got)
	}

	// truncateFailureDiagnostic
	if got := truncateFailureDiagnostic("  ok  ", 0); got != "ok" {
		t.Fatalf("truncateFailureDiagnostic max<=0 = %q", got)
	}
	if got := truncateFailureDiagnostic("short", 100); got != "short" {
		t.Fatalf("truncateFailureDiagnostic short = %q", got)
	}
	longDiag := strings.Repeat("ä", 200) + "\nERROR_TAIL"
	trunc := truncateFailureDiagnostic(longDiag, 120)
	if !strings.Contains(trunc, "[gekürzt]") || !strings.Contains(trunc, "ERROR_TAIL") {
		t.Fatalf("truncateFailureDiagnostic long = %q", trunc)
	}
	tiny := truncateFailureDiagnostic("abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz", 20)
	if len(tiny) > 20 {
		t.Fatalf("truncateFailureDiagnostic tiny len=%d > 20 (%q)", len(tiny), tiny)
	}

	// cleanRoutes & joinBaseAndRoute
	routes := cleanRoutes([]string{"", "  ", "chats", "/chats", "/cockpit", "http://127.0.0.1:9999/a", "https://example.com/b", "/cockpit"})
	wantRoutes := []string{"/chats", "/cockpit", "http://127.0.0.1:9999/a", "https://example.com/b"}
	if strings.Join(routes, ",") != strings.Join(wantRoutes, ",") {
		t.Fatalf("cleanRoutes = %v, want %v", routes, wantRoutes)
	}
	if got := joinBaseAndRoute("http://127.0.0.1:9999/", ""); got != "http://127.0.0.1:9999" {
		t.Fatalf("joinBaseAndRoute empty = %q", got)
	}
	if got := joinBaseAndRoute("http://127.0.0.1:9999/", "self-dev"); got != "http://127.0.0.1:9999/self-dev" {
		t.Fatalf("joinBaseAndRoute bare = %q", got)
	}
	if got := joinBaseAndRoute("http://127.0.0.1:9999", "https://example.com/x"); got != "https://example.com/x" {
		t.Fatalf("joinBaseAndRoute absolute = %q", got)
	}

	// formatStepFailure & maxExit & firstLine
	if got := formatStepFailure(StepResult{Name: "S", Phase: "verify", ExitCode: 3}); !strings.Contains(got, "Exit-Code 3") || strings.Contains(got, "Befehl:") {
		t.Fatalf("formatStepFailure minimal = %q", got)
	}
	if got := formatStepFailure(StepResult{Name: "S", Phase: "verify", ExitCode: 2, Command: "go vet", Output: "bad"}); !strings.Contains(got, "Befehl: go vet") || !strings.Contains(got, "bad") {
		t.Fatalf("formatStepFailure full = %q", got)
	}
	if maxExit(0) != 1 || maxExit(4) != 4 || maxExit(-1) != -1 {
		t.Fatalf("unexpected maxExit results")
	}
	if firstLine("  line1\r\nline2  ") != "line1" || firstLine("single") != "single" {
		t.Fatalf("unexpected firstLine results")
	}

	// stringAny, boolAny, isUnknownFlagErr
	if stringAny("  hi ") != "hi" || stringAny(42) != "" {
		t.Fatal("unexpected stringAny result")
	}
	if !boolAny(true) || boolAny(false) || boolAny("true") {
		t.Fatal("unexpected boolAny result")
	}
	if !isUnknownFlagErr(errors.New("flag provided but not defined: -x"), "") || !isUnknownFlagErr(nil, "unknown option") || isUnknownFlagErr(errors.New("boom"), "nope") {
		t.Fatal("unexpected isUnknownFlagErr result")
	}
}

func TestCopyDirCleanCopyFileAndEmbedErrors(t *testing.T) {
	// Missing src and identical src/dst
	missing := filepath.Join(t.TempDir(), "missing")
	dst := filepath.Join(t.TempDir(), "dst")
	if err := copyDirClean(missing, dst); err == nil {
		t.Fatal("expected copyDirClean error for missing src")
	}
	existing := t.TempDir()
	if err := copyDirClean(existing, existing); err == nil {
		t.Fatal("expected copyDirClean error when src == dst")
	}

	// copyDirClean follows symlinks to regular file and directory
	if runtime.GOOS != "windows" {
		src := t.TempDir()
		extDir := t.TempDir()
		mustWriteFile(t, filepath.Join(extDir, "ext.txt"), "ext-data")
		extFile := filepath.Join(extDir, "single.txt")
		mustWriteFile(t, extFile, "single-data")
		if err := os.Symlink(extFile, filepath.Join(src, "link-file.txt")); err != nil {
			t.Fatalf("symlink file: %v", err)
		}
		if err := os.Symlink(extDir, filepath.Join(src, "link-dir")); err != nil {
			t.Fatalf("symlink dir: %v", err)
		}
		if err := copyDirClean(src, dst); err != nil {
			t.Fatalf("copyDirClean symlinks failed: %v", err)
		}
		if b, err := os.ReadFile(filepath.Join(dst, "link-file.txt")); err != nil || string(b) != "single-data" {
			t.Fatalf("copied symlink file = (%q, %v)", string(b), err)
		}
		if !dirExists(filepath.Join(dst, "link-dir")) {
			t.Fatal("expected symlink dir created as directory in dst")
		}
	}

	// copyFile mode==0 default, missing src, blocker parent
	srcFile := filepath.Join(t.TempDir(), "a.txt")
	mustWriteFile(t, srcFile, "payload")
	outFile := filepath.Join(t.TempDir(), "nested", "b.txt")
	if err := copyFile(srcFile, outFile, 0); err != nil {
		t.Fatalf("copyFile mode 0 failed: %v", err)
	}
	if b, err := os.ReadFile(outFile); err != nil || string(b) != "payload" {
		t.Fatalf("copyFile content = (%q, %v)", string(b), err)
	}
	if err := copyFile(filepath.Join(t.TempDir(), "nope"), outFile, 0o644); err == nil {
		t.Fatal("expected copyFile error for missing src")
	}
	blocker := filepath.Join(t.TempDir(), "blocker")
	mustWriteFile(t, blocker, "x")
	if err := copyFile(srcFile, filepath.Join(blocker, "out.txt"), 0o644); err == nil {
		t.Fatal("expected copyFile error when parent is a file")
	}

	// embedFrontendDist errors: no dist dir, missing index.html, existing .gitkeep preserved
	repoEmpty := createFakeZenitRepo(t)
	if _, err := embedFrontendDist(repoEmpty); err == nil {
		t.Fatal("expected embedFrontendDist error without build output")
	}
	repoNoIdx := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(repoNoIdx, "frontend", "dist", "zenit-ops", "browser", "app.js"), "ok")
	if _, err := embedFrontendDist(repoNoIdx); err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Fatalf("expected missing index.html error, got %v", err)
	}
	repoKeep := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(repoKeep, "frontend", "dist", "zenit-ops", "browser", "index.html"), "<html></html>")
	mustWriteFile(t, filepath.Join(repoKeep, "frontend", "dist", "zenit-ops", "browser", ".gitkeep"), "keep")
	if _, err := embedFrontendDist(repoKeep); err != nil {
		t.Fatalf("embedFrontendDist with existing .gitkeep failed: %v", err)
	}
}

func TestExecCommandAndRuntimeHelpers(t *testing.T) {
	// Pre-canceled context
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := execCommand(canceledCtx, cmdSpec{Name: "sh", Args: []string{"-c", "echo hi"}})
	if err == nil || res.ExitCode != -1 {
		t.Fatalf("execCommand canceled = (%+v, %v)", res, err)
	}

	// Command not found in PATH
	res, err = execCommand(context.Background(), cmdSpec{Name: "definitely-nonexistent-zenit-cmd-xyz"})
	if err == nil || res.ExitCode != 127 || !strings.Contains(res.Output, "nicht im PATH") {
		t.Fatalf("execCommand missing cmd = (%+v, %v)", res, err)
	}

	// Start failure with absolute nonexistent binary
	res, err = execCommand(context.Background(), cmdSpec{Name: filepath.Join(t.TempDir(), "no-such-bin")})
	if err == nil || res.ExitCode != -1 {
		t.Fatalf("execCommand start fail = (%+v, %v)", res, err)
	}

	if runtime.GOOS != "windows" {
		// Successful command with Dir and Env
		dir := t.TempDir()
		res, err = execCommand(context.Background(), cmdSpec{
			Dir:  dir,
			Name: "sh",
			Args: []string{"-c", "echo $ZENIT_TEST_VAL"},
			Env:  []string{"ZENIT_TEST_VAL=hello-selfdev"},
		})
		if err != nil || res.ExitCode != 0 || res.Output != "hello-selfdev" {
			t.Fatalf("execCommand success = (%+v, %v)", res, err)
		}

		// Non-zero exit code
		res, err = execCommand(context.Background(), cmdSpec{
			Name: "sh",
			Args: []string{"-c", "echo err-out >&2; exit 7"},
		})
		if err == nil || res.ExitCode != 7 || !strings.Contains(res.Output, "err-out") {
			t.Fatalf("execCommand exit 7 = (%+v, %v)", res, err)
		}

		// Context cancel kills running process group
		runCtx, runCancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer runCancel()
		res, err = execCommand(runCtx, cmdSpec{
			Name: "sh",
			Args: []string{"-c", "sleep 10"},
		})
		if err == nil || res.ExitCode != -1 {
			t.Fatalf("execCommand timeout cancel = (%+v, %v)", res, err)
		}
	}

	// Manager nil/default helpers & runCmd/probeHealth fallbacks
	var nilMgr *Manager
	if nilMgr.getHealthTimeout() != defaultHealthTimeout || nilMgr.getHealthPollInterval() != defaultHealthInterval {
		t.Fatal("expected default health timeout/poll interval on nil Manager")
	}
	mgr := NewManager(ManagerOptions{DataDir: t.TempDir(), Port: 49999})
	mgr.healthTimeout = 2 * time.Second
	mgr.healthPollInterval = 50 * time.Millisecond
	if mgr.getHealthTimeout() != 2*time.Second || mgr.getHealthPollInterval() != 50*time.Millisecond {
		t.Fatal("expected custom health timeout/poll interval")
	}
	if runtime.GOOS != "windows" {
		out, err := mgr.runCmd(context.Background(), cmdSpec{Name: "sh", Args: []string{"-c", "echo via-runCmd"}})
		if err != nil || out.Output != "via-runCmd" {
			t.Fatalf("mgr.runCmd fallback = (%+v, %v)", out, err)
		}
	}

	srv, _ := makeFakeHealthyHealthServer(t)
	if !mgr.probeHealth(context.Background(), srv.URL) {
		t.Fatal("expected probeHealth fallback to succeed against httptest server")
	}

	// supportsRaceDetector with CGO_ENABLED=0
	t.Setenv("CGO_ENABLED", "0")
	if supportsRaceDetector() {
		t.Fatal("expected supportsRaceDetector()=false when CGO_ENABLED=0")
	}

	// resolveCommandBinary
	if _, err := resolveCommandBinary("   "); err == nil {
		t.Fatal("expected error for blank command name")
	}
	if _, err := resolveCommandBinary("nonexistent-zenit-binary-abc"); err == nil {
		t.Fatal("expected error for missing command")
	}
	if _, err := resolveCommandBinary("go"); err != nil {
		t.Fatalf("expected resolveCommandBinary(\"go\") to succeed, got %v", err)
	}
}

func TestVerifyPipelineEdgeBranches(t *testing.T) {
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-verify-edge", Name: "Zenit Ops"}

	newMgr := func(repo string) *Manager {
		mgr := NewManager(ManagerOptions{DataDir: dataDir, Port: 49998, DisableSelfRestart: true})
		mgr.cmdRunner = makePassingMockRunner(repo, nil)
		return mgr
	}

	// 1. Missing frontend/src triggers CSS audit error path
	repoNoSrc := createFakeZenitRepo(t)
	_ = os.RemoveAll(filepath.Join(repoNoSrc, "frontend", "src"))
	ws.Path = repoNoSrc
	run, err := newMgr(repoNoSrc).RunVerifySync(context.Background(), ws, VerifyOptions{})
	if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "frontend source files not found") {
		t.Fatalf("expected missing frontend/src failure, err=%v run=%+v", err, run)
	}

	// 2. Missing frontend/node_modules fails ngc-typecheck
	repoNoMods := createFakeZenitRepo(t)
	_ = os.RemoveAll(filepath.Join(repoNoMods, "frontend", "node_modules"))
	ws.Path = repoNoMods
	run, err = newMgr(repoNoMods).RunVerifySync(context.Background(), ws, VerifyOptions{})
	if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "node_modules") {
		t.Fatalf("expected missing node_modules failure, err=%v run=%+v", err, run)
	}

	// 3. npm run build fails
	repo := createFakeZenitRepo(t)
	ws.Path = repo
	m := newMgr(repo)
	m.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "npm" {
			return cmdResult{ExitCode: 2, Output: "ng build failed"}, errors.New("exit 2")
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	run, _ = m.RunVerifySync(context.Background(), ws, VerifyOptions{})
	if run.Status != StatusFailed || !strings.Contains(run.Error, "ng build failed") {
		t.Fatalf("expected npm build fail, run=%+v", run)
	}

	// 4. npm run build succeeds without creating dist -> embed error
	m.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "npm" {
			return cmdResult{ExitCode: 0, Output: "done without dist"}, nil
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	run, _ = m.RunVerifySync(context.Background(), ws, VerifyOptions{})
	if run.Status != StatusFailed || !strings.Contains(run.Error, "frontend build output not found") {
		t.Fatalf("expected embed error, run=%+v", run)
	}

	// 5. Fast + SkipTests + empty npm build output
	var sawGoTest bool
	m.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "npm" {
			distDir := filepath.Join(repo, "frontend", "dist", "zenit-ops", "browser")
			_ = os.MkdirAll(distDir, 0o755)
			_ = os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html></html>"), 0o644)
			return cmdResult{ExitCode: 0, Output: ""}, nil
		}
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "test" {
			sawGoTest = true
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	run, _ = m.RunVerifySync(context.Background(), ws, VerifyOptions{SkipTests: true})
	if run.Status != StatusPassed || sawGoTest || run.Steps[4].Status != StepStatusSkipped {
		t.Fatalf("expected SkipTests pass with skipped step, sawGoTest=%v run=%+v", sawGoTest, run)
	}

	// 6. Fast mode runs go test without -race
	var gotTestArgs []string
	m.cmdRunner = makePassingMockRunner(repo, func(spec cmdSpec) {
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "test" {
			gotTestArgs = append([]string(nil), spec.Args...)
		}
	})
	run, _ = m.RunVerifySync(context.Background(), ws, VerifyOptions{Fast: true})
	if run.Status != StatusPassed || strings.Contains(strings.Join(gotTestArgs, " "), "-race") {
		t.Fatalf("expected fast go test without -race, status=%s args=%v", run.Status, gotTestArgs)
	}

	// 7. go test failure short-circuits before binary build
	m.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "test" {
			return cmdResult{ExitCode: 1, Output: "FAIL pkg"}, errors.New("test failed")
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	run, _ = m.RunVerifySync(context.Background(), ws, VerifyOptions{})
	if run.Status != StatusFailed || len(run.Steps) != 5 {
		t.Fatalf("expected go-test short-circuit at step 5, status=%s steps=%d", run.Status, len(run.Steps))
	}

	// 8. binary-build-smoke failure cases
	smokeCases := []struct {
		name    string
		wrap    cmdRunnerFunc
		wantSub string
	}{
		{
			name: "build_fail",
			wrap: func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
				if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
					return cmdResult{ExitCode: 2, Output: "linker error"}, errors.New("build fail")
				}
				return makePassingMockRunner(repo, nil)(ctx, spec)
			},
			wantSub: "linker error",
		},
		{
			name: "version_fail",
			wrap: func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
				if len(spec.Args) > 0 && spec.Args[0] == "version" {
					return cmdResult{ExitCode: 0, Output: "bad ver"}, errors.New("ver err")
				}
				return makePassingMockRunner(repo, nil)(ctx, spec)
			},
			wantSub: "version check failed",
		},
		{
			name: "version_empty",
			wrap: func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
				if len(spec.Args) > 0 && spec.Args[0] == "version" {
					return cmdResult{ExitCode: 0, Output: "   "}, nil
				}
				return makePassingMockRunner(repo, nil)(ctx, spec)
			},
			wantSub: "leere Ausgabe",
		},
		{
			name: "doctor_fail",
			wrap: func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
				if len(spec.Args) > 0 && spec.Args[0] == "doctor" {
					return cmdResult{ExitCode: 0, Output: "boom"}, errors.New("doc err")
				}
				return makePassingMockRunner(repo, nil)(ctx, spec)
			},
			wantSub: "doctor --json failed",
		},
		{
			name: "doctor_non_json",
			wrap: func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
				if len(spec.Args) > 0 && spec.Args[0] == "doctor" {
					return cmdResult{ExitCode: 0, Output: "not json"}, nil
				}
				return makePassingMockRunner(repo, nil)(ctx, spec)
			},
			wantSub: "kein gültiges JSON",
		},
	}
	for _, tc := range smokeCases {
		t.Run(tc.name, func(t *testing.T) {
			m.cmdRunner = tc.wrap
			r, err := m.RunVerifySync(context.Background(), ws, VerifyOptions{SkipTests: true})
			if err != nil || r.Status != StatusFailed || !strings.Contains(r.Error, tc.wantSub) {
				t.Fatalf("%s: err=%v status=%s error=%q want=%q", tc.name, err, r.Status, r.Error, tc.wantSub)
			}
		})
	}

	// 9. executeStep edge cases: err with exitCode==0 & empty output, canceled ctx with exitCode==0 & empty output
	dummyRun := &Run{ID: "sd-step", WorkspaceID: ws.ID, Kind: KindVerify}
	st, ok := m.executeStep(context.Background(), dummyRun, "s1", "S1", "verify", 0, "cmd", func() (int, string, bool, error) {
		return 0, "", false, errors.New("bare error")
	})
	if ok || st.ExitCode != 1 || st.Output != "bare error" || st.Status != StepStatusFailed {
		t.Fatalf("executeStep bare error = (%v, %+v)", ok, st)
	}
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	st, ok = m.executeStep(cCtx, dummyRun, "s2", "S2", "verify", 0, "cmd", func() (int, string, bool, error) {
		return 0, "", false, nil
	})
	if ok || st.ExitCode != -1 || !strings.Contains(st.Output, "Abgebrochen:") || st.Status != StepStatusFailed {
		t.Fatalf("executeStep canceled = (%v, %+v)", ok, st)
	}
}

func TestBrowserQAAndEphemeralServer(t *testing.T) {
	mgr := NewManager(ManagerOptions{DataDir: t.TempDir(), Port: 49997})
	mgr.healthTimeout = 150 * time.Millisecond
	mgr.healthPollInterval = 15 * time.Millisecond
	run := &Run{ID: "sd-bqa", WorkspaceID: "ws-bqa", Kind: KindVerify}

	// 1. Placeholder URL when BrowserURL empty, mocked auditor, missing binary;
	// mixed pass, audit error, low score with critical/warning/info findings.
	var seenURLs []string
	mgr.browserAuditor = func(ctx context.Context, targetURL string) (browser.PageAuditReport, error) {
		seenURLs = append(seenURLs, targetURL)
		switch {
		case strings.HasSuffix(targetURL, "/ok"):
			return browser.PageAuditReport{OverallScore: 95, Grade: "A", Summary: "ok"}, nil
		case strings.HasSuffix(targetURL, "/err"):
			return browser.PageAuditReport{}, errors.New("cdp crashed")
		default:
			return browser.PageAuditReport{
				OverallScore: 60,
				Grade:        "D",
				Metrics:      browser.AuditMetrics{ConsoleErrors: 1, NetworkErrors: 2},
				Summary:      "poor",
				Findings: []browser.AuditFinding{
					{Severity: "critical", Title: "JS crash", Detail: "TypeError"},
					{Severity: "warning", Title: "Slow", Detail: "LCP"},
					{Severity: "info", Title: "Note", Detail: "ignored"},
				},
			}, nil
		}
	}
	code, out, skipped, err := mgr.runBrowserQAStep(context.Background(), run, filepath.Join(t.TempDir(), "missing-bin"), VerifyOptions{
		Routes: []string{"/ok", "/err", "/bad"},
	})
	if err == nil || code != 1 || skipped {
		t.Fatalf("expected failed browser QA, code=%d skipped=%v err=%v", code, skipped, err)
	}
	if len(seenURLs) != 3 || !strings.HasPrefix(seenURLs[0], "http://127.0.0.1:13339") {
		t.Fatalf("expected placeholder ephemeral URLs, got %v", seenURLs)
	}
	if !strings.Contains(out, "[PASS] /ok") || !strings.Contains(out, "cdp crashed") ||
		!strings.Contains(out, "JS crash") || !strings.Contains(out, "Slow") || strings.Contains(out, "ignored") {
		t.Fatalf("unexpected browser QA output:\n%s", out)
	}

	// 2. Canceled context inside route loop
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	code, _, _, err = mgr.runBrowserQAStep(cCtx, run, filepath.Join(t.TempDir(), "missing-bin"), VerifyOptions{
		BrowserURL: "http://127.0.0.1:4200",
	})
	if code != -1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled browser QA, code=%d err=%v", code, err)
	}

	// 3. startEphemeralServer tests (using fake shell script binaries; zero real daemon touched)
	if _, _, err := mgr.startEphemeralServer(context.Background(), filepath.Join(t.TempDir(), "no-bin")); err == nil {
		t.Fatal("expected startEphemeralServer error for missing binary")
	}

	if runtime.GOOS != "windows" {
		scriptDir := t.TempDir()
		sleepBin := writeExecScript(t, scriptDir, "fake-sleep", "#!/bin/sh\nsleep 10\n")
		exitBin := writeExecScript(t, scriptDir, "fake-exit", "#!/bin/sh\necho exited-early\nexit 3\n")

		// Healthy immediately + double cleanup idempotency
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }
		baseURL, cleanup, err := mgr.startEphemeralServer(context.Background(), sleepBin)
		if err != nil || !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
			t.Fatalf("startEphemeralServer healthy = (%q, %v)", baseURL, err)
		}
		cleanup()
		cleanup()

		// Browser QA with real ephemeralBin path (existing fake script)
		mgr.browserAuditor = func(ctx context.Context, targetURL string) (browser.PageAuditReport, error) {
			return browser.PageAuditReport{OverallScore: 98, Grade: "A", Summary: "ok"}, nil
		}
		code, _, _, err = mgr.runBrowserQAStep(context.Background(), run, sleepBin, VerifyOptions{Routes: []string{"/cockpit"}})
		if err != nil || code != 0 {
			t.Fatalf("runBrowserQAStep with ephemeralBin failed: code=%d err=%v", code, err)
		}

		// Premature exit
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }
		if _, _, err := mgr.startEphemeralServer(context.Background(), exitBin); err == nil || !strings.Contains(err.Error(), "prematurely") {
			t.Fatalf("expected premature exit error, got %v", err)
		}

		// Health timeout
		if _, _, err := mgr.startEphemeralServer(context.Background(), sleepBin); err == nil || !strings.Contains(err.Error(), "did not become healthy") {
			t.Fatalf("expected health timeout error, got %v", err)
		}

		// Context canceled while waiting on poll timer
		pollCtx, pollCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer pollCancel()
		mgr.healthTimeout = 5 * time.Second
		if _, _, err := mgr.startEphemeralServer(pollCtx, sleepBin); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded during ephemeral start, got %v", err)
		}

		// Browser QA failure when ephemeral server cannot start
		code, out, _, err = mgr.runBrowserQAStep(context.Background(), run, exitBin, VerifyOptions{})
		if err == nil || code != 1 || !strings.Contains(out, "Ephemeral-Server") {
			t.Fatalf("expected ephemeral server failure in browser QA, code=%d out=%q err=%v", code, out, err)
		}
	}

	// 4. waitForHealthURL branches
	mgr.healthTimeout = 80 * time.Millisecond
	mgr.healthPollInterval = 15 * time.Millisecond
	if mgr.waitForHealthURL(cCtx, "http://127.0.0.1:49997/api/health") {
		t.Fatal("expected waitForHealthURL false for canceled ctx")
	}
	var calls atomic.Int32
	mgr.healthProber = func(ctx context.Context, rawURL string) bool {
		return calls.Add(1) >= 2
	}
	if !mgr.waitForHealthURL(context.Background(), "http://127.0.0.1:49997/api/health") {
		t.Fatal("expected waitForHealthURL true on 2nd poll")
	}
	mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }
	if mgr.waitForHealthURL(context.Background(), "http://127.0.0.1:49997/api/health") {
		t.Fatal("expected waitForHealthURL false on timeout")
	}
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer waitCancel()
	mgr.healthTimeout = 5 * time.Second
	mgr.healthPollInterval = 200 * time.Millisecond
	if mgr.waitForHealthURL(waitCtx, "http://127.0.0.1:49997/api/health") {
		t.Fatal("expected waitForHealthURL false on ctx cancel during timer wait")
	}

	// 5. pickFreeLoopbackPort
	port, err := pickFreeLoopbackPort()
	if err != nil || port <= 0 || port > 65535 {
		t.Fatalf("pickFreeLoopbackPort = (%d, %v)", port, err)
	}
}

func TestDetectAndPathResolutionHelpers(t *testing.T) {
	// IsZenitOpsRepo missing go.mod and go.mod without module line
	noGoMod := createFakeZenitRepo(t)
	_ = os.Remove(filepath.Join(noGoMod, "go.mod"))
	if IsZenitOpsRepo(noGoMod) {
		t.Fatal("expected false without go.mod")
	}
	emptyGoMod := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(emptyGoMod, "go.mod"), "go 1.24\n")
	if IsZenitOpsRepo(emptyGoMod) {
		t.Fatal("expected false with go.mod lacking module line")
	}

	// ResolveTargetBinary explicit valid, dir, and fallback with isolated HOME/PATH
	fakeHome := t.TempDir()
	emptyBin := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("PATH", emptyBin)

	validExplicit := filepath.Join(t.TempDir(), binaryName())
	mustWriteFile(t, validExplicit+".prev", "prev")
	target, backup, hasBackup := ResolveTargetBinary(validExplicit)
	if target != validExplicit || backup != validExplicit+".prev" || !hasBackup {
		t.Fatalf("ResolveTargetBinary explicit = (%q, %q, %v)", target, backup, hasBackup)
	}
	if dirTarget, _, _ := ResolveTargetBinary(t.TempDir()); dirTarget != "" {
		t.Fatalf("expected dir rejected, got %q", dirTarget)
	}
	fbTarget, fbBackup, fbHas := ResolveTargetBinary("")
	wantFB := filepath.Join(fakeHome, ".local", "bin", binaryName())
	if fbTarget != wantFB || fbBackup != wantFB+".prev" || fbHas {
		t.Fatalf("ResolveTargetBinary fallback = (%q, %q, %v), want %q", fbTarget, fbBackup, fbHas, wantFB)
	}

	// validateExplicitTarget & expandUserHome
	if p, err := validateExplicitTarget("   "); err != nil || p != "" {
		t.Fatalf("validateExplicitTarget blank = (%q, %v)", p, err)
	}
	if p, err := validateExplicitTarget("~/my-bin/zenit-ops"); err != nil || p != filepath.Join(fakeHome, "my-bin", "zenit-ops") {
		t.Fatalf("validateExplicitTarget ~/ = (%q, %v)", p, err)
	}
	if expandUserHome("~") != fakeHome || expandUserHome("/abs") != "/abs" {
		t.Fatal("unexpected expandUserHome result")
	}

	// isProtectedTargetPath via symlink
	if runtime.GOOS != "windows" {
		protDir := filepath.Join(t.TempDir(), ".zenit-ops")
		protFile := filepath.Join(protDir, "config.json")
		mustWriteFile(t, protFile, "{}")
		linkFile := filepath.Join(t.TempDir(), "link-to-config")
		if err := os.Symlink(protFile, linkFile); err == nil && !isProtectedTargetPath(linkFile) {
			t.Fatal("expected symlink to protected file to be rejected")
		}
		linkDir := filepath.Join(t.TempDir(), "link-to-prot-dir")
		if err := os.Symlink(protDir, linkDir); err == nil && !isProtectedTargetPath(filepath.Join(linkDir, "future-bin")) {
			t.Fatal("expected path inside symlinked protected dir to be rejected")
		}
		if resolved := resolvePathBestEffort(linkFile); resolved == "" {
			t.Fatal("expected non-empty resolvePathBestEffort")
		}
	}

	// looksLikeZenitOpsBinary & isEphemeralExecutable
	if !looksLikeZenitOpsBinary("/usr/local/bin/zenit-ops") || !looksLikeZenitOpsBinary("/opt/bin/ZENIT-OPS.EXE") || looksLikeZenitOpsBinary("/bin/other") {
		t.Fatal("unexpected looksLikeZenitOpsBinary result")
	}
	if !isEphemeralExecutable("") || !isEphemeralExecutable("/a/pkg.test") || !isEphemeralExecutable("/a/pkg.test.exe") ||
		!isEphemeralExecutable("/cache/go-build123/exe/zenit-ops") || !isEphemeralExecutable("/tmp/zenit-ops") ||
		!isEphemeralExecutable(filepath.Join(os.TempDir(), "zenit-ops")) || isEphemeralExecutable("/opt/zenit/bin/zenit-ops") {
		t.Fatal("unexpected isEphemeralExecutable result")
	}

	// inspectHarnessFiles
	if miss := inspectHarnessFiles(""); len(miss) != len(requiredHarnessFiles) {
		t.Fatalf("inspectHarnessFiles empty len=%d, want %d", len(miss), len(requiredHarnessFiles))
	}
	fullRepo := createFakeZenitRepo(t)
	for _, rel := range requiredHarnessFiles {
		mustWriteFile(t, filepath.Join(fullRepo, filepath.FromSlash(rel)), "ok")
	}
	if miss := inspectHarnessFiles(fullRepo); len(miss) != 0 {
		t.Fatalf("expected 0 missing harness files, got %v", miss)
	}

	// inspectGitState without git in PATH
	if b, c, d, ch := inspectGitState(context.Background(), fullRepo); b != "" || c != "" || d || len(ch) != 0 {
		t.Fatalf("inspectGitState without git = (%q, %q, %v, %v)", b, c, d, ch)
	}
	// inspectToolchain without go/node/npm in PATH
	tc := inspectToolchain(context.Background(), fullRepo)
	if tc.GoFound || tc.NodeFound || tc.NpmFound || !tc.HasNodeModules {
		t.Fatalf("inspectToolchain empty PATH = %+v", tc)
	}
}

func TestDetectGitDevStackAndProdStatus(t *testing.T) {
	repo := createFakeZenitRepo(t)
	for _, rel := range requiredHarnessFiles {
		mustWriteFile(t, filepath.Join(repo, filepath.FromSlash(rel)), "ok")
	}

	// Spin up httptest servers for fake backend, frontend, and prod health (NEVER touching 3333/3334/4200!)
	beSrv, bePort := makeFakeHealthyHealthServer(t)
	feSrv, fePort := makeFakeHealthyHealthServer(t)
	_, prodPort := makeFakeHealthyHealthServer(t)
	closedPort, err := pickFreeLoopbackPort()
	if err != nil {
		t.Fatalf("pickFreeLoopbackPort: %v", err)
	}

	servicesJSON := fmt.Sprintf(`{
  "mode": "override",
  "services": [
    {
      "id": "zenit-dev-backend",
      "name": "Fake BE",
      "category": "backend",
      "command": "echo be",
      "workingDir": ".",
      "port": %d,
      "healthUrl": %q
    },
    {
      "id": "zenit-dev-frontend",
      "name": "Fake FE",
      "category": "frontend",
      "command": "echo fe",
      "workingDir": "frontend",
      "port": %d,
      "healthUrl": %q
    }
  ]
}`, bePort, beSrv.URL, fePort, feSrv.URL)
	mustWriteFile(t, filepath.Join(repo, ".agent", "services.json"), servicesJSON)

	// Initialize git repo with commit, rename, modification, and untracked file
	if _, err := exec.LookPath("git"); err == nil {
		runGit(t, repo, "init", "-b", "main")
		mustWriteFile(t, filepath.Join(repo, "old.txt"), "one\n")
		mustWriteFile(t, filepath.Join(repo, "mod.txt"), "v1\n")
		runGit(t, repo, "add", ".")
		runGit(t, repo, "commit", "-m", "init")
		runGit(t, repo, "mv", "old.txt", "new.txt")
		mustWriteFile(t, filepath.Join(repo, "mod.txt"), "v2\n")
		mustWriteFile(t, filepath.Join(repo, "untracked.txt"), "u\n")

		branch, commit, dirty, changed := inspectGitState(context.Background(), repo)
		if branch != "main" || commit == "" || !dirty || len(changed) < 3 {
			t.Fatalf("inspectGitState = (branch=%q, commit=%q, dirty=%v, changed=%v)", branch, commit, dirty, changed)
		}
		foundRenamed := false
		for _, f := range changed {
			if f == "new.txt" {
				foundRenamed = true
			}
		}
		if !foundRenamed {
			t.Fatalf("expected renamed file new.txt in %v", changed)
		}
	}

	dataDir := t.TempDir()
	devMgr := devstack.NewManager(dataDir, nil)
	ws := config.Workspace{ID: "ws-detect", Name: "Zenit Ops", Path: repo}

	ds := inspectDevStack(context.Background(), devMgr, &ws)
	if !ds.BackendRunning || !ds.BackendHealthy || !ds.FrontendRunning || !ds.FrontendHealthy {
		t.Fatalf("expected fake devstack running & healthy, got %+v", ds)
	}

	psHealthy := inspectProdStatus(context.Background(), dataDir, prodPort)
	if !psHealthy.Running || !psHealthy.Healthy || psHealthy.Mode != "external" || psHealthy.Port != prodPort {
		t.Fatalf("inspectProdStatus healthy = %+v", psHealthy)
	}
	psClosed := inspectProdStatus(context.Background(), dataDir, closedPort)
	if psClosed.Running || psClosed.Healthy {
		t.Fatalf("inspectProdStatus closed = %+v", psClosed)
	}

	// Detect with nil ctx, RepoPath empty (falls back to Workspace.Path), Version empty ("dev")
	st := Detect(nil, DetectOptions{
		Workspace:    &ws,
		ProdPort:     prodPort,
		DataDir:      dataDir,
		DevStack:     devMgr,
		TargetBinary: filepath.Join(t.TempDir(), binaryName()),
	})
	if !st.IsZenitOpsRepo || !st.HarnessReady || st.CurrentVersion != "dev" || !st.Prod.Healthy || !st.DevStack.BackendHealthy {
		t.Fatalf("unexpected Detect status: %+v", st)
	}
}

func TestManagerLifecyclePersistenceAndEvents(t *testing.T) {
	// Defaults on NewManager
	defMgr := NewManager(ManagerOptions{})
	if defMgr.port != defaultProdPort || defMgr.version != "dev" {
		t.Fatalf("NewManager defaults = (port=%d, ver=%q)", defMgr.port, defMgr.version)
	}
	// Empty dataDir persistence / load
	if err := defMgr.persistWorkspaceLocked("ws-mem"); err != nil {
		t.Fatalf("persistWorkspaceLocked empty dataDir = %v", err)
	}
	if runs := defMgr.ListRuns("  "); len(runs) != 0 {
		t.Fatalf("expected empty runs for blank wsID, got %v", runs)
	}
	if _, ok := defMgr.GetRun("local", "  "); ok {
		t.Fatal("expected GetRun false for blank runID")
	}
	if _, ok := defMgr.GetRun("local", "missing"); ok {
		t.Fatal("expected GetRun false for missing runID")
	}
	if _, ok := defMgr.CancelRun("local", "x"); ok {
		t.Fatal("expected CancelRun false when no active run")
	}

	// normalizeWorkspaceID & sanitizeFileID
	if normalizeWorkspaceID("  ") != defaultLocalWSID || normalizeWorkspaceID(" ws1 ") != "ws1" {
		t.Fatal("unexpected normalizeWorkspaceID")
	}
	if sanitizeFileID(" ") != defaultLocalWSID || sanitizeFileID("///") != defaultLocalWSID || sanitizeFileID("ws/1:a") != "ws_1_a" {
		t.Fatal("unexpected sanitizeFileID")
	}

	// publishSelfDevEvent on nil manager and all event types
	var nilMgr *Manager
	nilMgr.publishSelfDevEvent(Run{ID: "x"}, "step_started", "m", nil)
	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	mgr := NewManager(ManagerOptions{DataDir: dataDir, Port: 49996, Bus: eventBus, DisableSelfRestart: true})
	mgr.publishSelfDevEvent(Run{ID: "r1", WorkspaceID: "ws-ev", Status: StatusRunning}, "agent_delta", "d", map[string]any{"k": "v"})
	mgr.publishSelfDevEvent(Run{ID: "r1", WorkspaceID: "ws-ev", Status: StatusRunning}, "agent_tool", "t", nil)
	mgr.publishSelfDevEvent(Run{ID: "r1", WorkspaceID: "ws-ev", Status: StatusFailed}, "run_finished", "f", nil)
	evs := eventBus.History("ws-ev", 20)
	if len(evs) != 3 {
		t.Fatalf("expected 3 bus events, got %d", len(evs))
	}

	// StartVerify / RunVerifySync non-repo & nil ctx
	nonWS := config.Workspace{ID: "ws-non", Path: t.TempDir()}
	if _, err := mgr.StartVerify(nonWS, VerifyOptions{}); !errors.Is(err, ErrNotZenitOpsRepo) {
		t.Fatalf("StartVerify non-repo = %v", err)
	}
	if _, err := mgr.RunVerifySync(nil, nonWS, VerifyOptions{}); !errors.Is(err, ErrNotZenitOpsRepo) {
		t.Fatalf("RunVerifySync nil ctx non-repo = %v", err)
	}

	repo := createFakeZenitRepo(t)
	ws := config.Workspace{ID: "ws-life", Path: repo}
	mgr.cmdRunner = makePassingMockRunner(repo, nil)
	mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }
	mgr.daemonCtrl = &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground}
	mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }

	// Pre-canceled sync verify, promote, and rollback
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := mgr.RunVerifySync(cCtx, ws, VerifyOptions{CSSOnly: true}); err != nil || r.Status != StatusCanceled {
		t.Fatalf("RunVerifySync canceled = (%+v, %v)", r, err)
	}
	targetBin := filepath.Join(t.TempDir(), binaryName())
	mustWriteFile(t, targetBin, "v1")
	mustWriteFile(t, targetBin+".prev", "v0")
	if r, err := mgr.RunPromoteSync(cCtx, ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true}); err != nil || r.Status != StatusCanceled {
		t.Fatalf("RunPromoteSync canceled = (%+v, %v)", r, err)
	}
	if r, err := mgr.Rollback(cCtx, ws, RollbackOptions{TargetBinary: targetBin}); err != nil || r.Status != StatusCanceled {
		t.Fatalf("Rollback canceled = (%+v, %v)", r, err)
	}
	// Rollback with nil ctx (valid backup, NoRestart)
	mustWriteFile(t, targetBin+".prev", "v0")
	if r, err := mgr.Rollback(nil, ws, RollbackOptions{TargetBinary: targetBin, NoRestart: true}); err != nil || r.Status != StatusPassed {
		t.Fatalf("Rollback nil ctx = (%+v, %v)", r, err)
	}
	// RunPromoteSync with nil ctx
	if r, err := mgr.RunPromoteSync(nil, ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true, NoRestart: true}); err != nil || r.Status != StatusPassed {
		t.Fatalf("RunPromoteSync nil ctx = (%+v, %v)", r, err)
	}

	// Active run: GetRun active, CancelRun mismatch, attachRunHistory ActiveRun, conflict in sync methods
	started := make(chan struct{})
	mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "npx" {
			close(started)
			<-ctx.Done()
			return cmdResult{ExitCode: -1}, ctx.Err()
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	active, err := mgr.StartVerify(ws, VerifyOptions{})
	if err != nil {
		t.Fatalf("StartVerify active failed: %v", err)
	}
	<-started
	if got, ok := mgr.GetRun(ws.ID, active.ID); !ok || got.ID != active.ID {
		t.Fatalf("expected active GetRun hit, ok=%v got=%+v", ok, got)
	}
	if _, ok := mgr.CancelRun(ws.ID, "wrong-id"); ok {
		t.Fatal("expected CancelRun false for mismatched runID")
	}
	var st Status
	mgr.attachRunHistory(ws.ID, &st)
	if st.ActiveRun == nil || st.ActiveRun.ID != active.ID {
		t.Fatalf("expected attachRunHistory to populate ActiveRun, got %+v", st.ActiveRun)
	}
	if _, err := mgr.RunVerifySync(context.Background(), ws, VerifyOptions{}); !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive on RunVerifySync, got %v", err)
	}
	if _, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin}); !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive on RunPromoteSync, got %v", err)
	}
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin}); !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive on Rollback, got %v", err)
	}
	if _, ok := mgr.CancelRun(ws.ID, ""); !ok {
		t.Fatal("expected CancelRun with empty runID to cancel active run")
	}
	mgr.Wait()

	// finalizeRun: empty summary default + canceled flag keeps StatusPassed but overrides StatusFailed
	rPass := &Run{ID: "r-pass", WorkspaceID: ws.ID, Kind: KindVerify, StartedAt: time.Now().UTC()}
	mgr.activeRuns[ws.ID] = &activeRunEntry{run: rPass, canceled: true}
	finPass := mgr.finalizeRun(rPass, StatusPassed, "", "")
	if finPass.Status != StatusPassed || finPass.Summary != "" {
		t.Fatalf("finalizeRun pass with cancel flag = %+v", finPass)
	}
	foundFinishMsg := false
	for _, ev := range eventBus.History(ws.ID, 50) {
		if strings.Contains(ev.Message, "beendet (PASSED)") {
			foundFinishMsg = true
			break
		}
	}
	if !foundFinishMsg {
		t.Fatal("expected finalizeRun default event message containing 'beendet (PASSED)'")
	}
	rFail := &Run{ID: "r-fail", WorkspaceID: ws.ID, Kind: KindVerify, StartedAt: time.Now().UTC()}
	mgr.activeRuns[ws.ID] = &activeRunEntry{run: rFail, canceled: true}
	finFail := mgr.finalizeRun(rFail, StatusFailed, "failed", "err")
	if finFail.Status != StatusCanceled {
		t.Fatalf("finalizeRun fail with cancel flag = %+v", finFail)
	}

	// upsertRunLocked caps at maxPersistedRuns
	mgr.mu.Lock()
	mgr.runs["ws-cap"] = []Run{}
	mgr.loaded["ws-cap"] = true
	for i := 0; i < maxPersistedRuns+5; i++ {
		mgr.upsertRunLocked("ws-cap", Run{ID: fmt.Sprintf("r-%d", i), WorkspaceID: "ws-cap"})
	}
	if len(mgr.runs["ws-cap"]) != maxPersistedRuns {
		mgr.mu.Unlock()
		t.Fatalf("expected capped at %d runs, got %d", maxPersistedRuns, len(mgr.runs["ws-cap"]))
	}
	mgr.mu.Unlock()

	// ensureLoadedLocked: corrupt JSON & >maxPersistedRuns with nil slices
	mustWriteFile(t, mgr.runsFilePath("ws-corrupt"), "{not valid json")
	if got := mgr.ListRuns("ws-corrupt"); len(got) != 0 {
		t.Fatalf("expected empty runs for corrupt JSON, got %+v", got)
	}
	big := make([]Run, maxPersistedRuns+4)
	for i := range big {
		big[i] = Run{ID: fmt.Sprintf("b-%d", i), WorkspaceID: "ws-big", Status: StatusPassed}
	}
	rawBig, _ := json.Marshal(big)
	mustWriteFile(t, mgr.runsFilePath("ws-big"), string(rawBig))
	gotBig := mgr.ListRuns("ws-big")
	if len(gotBig) != maxPersistedRuns || gotBig[0].Steps == nil || gotBig[0].BrowserResults == nil {
		t.Fatalf("expected normalized & truncated loaded runs, len=%d", len(gotBig))
	}
}

func TestPromoteExtraVerifyAndGitVersion(t *testing.T) {
	repo := createFakeZenitRepo(t)
	if _, err := exec.LookPath("git"); err == nil {
		runGit(t, repo, "init", "-b", "main")
		runGit(t, repo, "add", ".")
		runGit(t, repo, "commit", "-m", "init")
		runGit(t, repo, "tag", "v2.3.4")
		if got := deriveBuildVersion(context.Background(), repo); got != "v2.3.4" {
			t.Fatalf("deriveBuildVersion(tag) = %q, want v2.3.4", got)
		}
	}

	// atomicBackupAndSwap and restoreBackupBinary when target does not exist
	dir := t.TempDir()
	newBin := filepath.Join(dir, "zenit.new")
	target := filepath.Join(dir, "zenit")
	backup := target + ".prev"
	mustWriteFile(t, newBin, "v1")
	hadBackup, err := atomicBackupAndSwap(newBin, target, backup)
	if err != nil || hadBackup {
		t.Fatalf("atomicBackupAndSwap fresh = (%v, %v)", hadBackup, err)
	}
	_ = os.Remove(target)
	mustWriteFile(t, backup, "v0")
	if err := restoreBackupBinary(target, backup); err != nil {
		t.Fatalf("restoreBackupBinary without target = %v", err)
	}

	// runPromotePipeline with SkipVerify=false passing and real startEphemeralServer path
	if runtime.GOOS != "windows" {
		dataDir := t.TempDir()
		mgr := NewManager(ManagerOptions{DataDir: dataDir, Port: 49995, DisableSelfRestart: true})
		mgr.healthTimeout = 100 * time.Millisecond
		mgr.healthPollInterval = 15 * time.Millisecond
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }
		mgr.daemonCtrl = &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground}
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
				for i := 0; i < len(spec.Args)-1; i++ {
					if spec.Args[i] == "-o" {
						_ = os.WriteFile(spec.Args[i+1], []byte("#!/bin/sh\nsleep 10\n"), 0o755)
					}
				}
				return cmdResult{ExitCode: 0, Output: "built cleanly"}, nil
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}

		ws := config.Workspace{ID: "ws-prom-eph", Path: repo}
		freshTarget := filepath.Join(t.TempDir(), binaryName())
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: freshTarget,
			Port:         49995,
			SkipVerify:   false,
			SkipTests:    true,
		})
		if err != nil || run.Status != StatusPassed || !run.HealthOK {
			t.Fatalf("promote with verify + ephemeral server failed: err=%v run=%+v", err, run)
		}

		// Real ephemeral server fails healthcheck -> promote stops before swap
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }
		runFail, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: freshTarget,
			Port:         49995,
			SkipVerify:   true,
		})
		if err != nil || runFail.Status != StatusFailed || !strings.Contains(runFail.Error, "Ephemeral-Healthcheck fehlgeschlagen") {
			t.Fatalf("expected real ephemeral healthcheck failure, err=%v run=%+v", err, runFail)
		}
	}
}

func TestAutoLoopExtraBranches(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-al-extra", Path: repo}

	// prepareAutoLoop validation errors & defaults
	mNoReg := NewManager(ManagerOptions{DataDir: dataDir, Port: 49994})
	if _, _, _, err := mNoReg.prepareAutoLoop(ws, AutoLoopOptions{}); err == nil {
		t.Fatal("expected error for empty task")
	}
	if _, _, _, err := mNoReg.prepareAutoLoop(config.Workspace{Path: t.TempDir()}, AutoLoopOptions{Task: "t"}); !errors.Is(err, ErrNotZenitOpsRepo) {
		t.Fatalf("expected ErrNotZenitOpsRepo, got %v", err)
	}
	if _, _, _, err := mNoReg.prepareAutoLoop(ws, AutoLoopOptions{Task: "t"}); err == nil || !strings.Contains(err.Error(), "registry") {
		t.Fatalf("expected missing registry error, got %v", err)
	}

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Port:               49994,
		Registry:           reg,
		Tracker:            tracker,
		Guardian:           guardian,
		Bus:                bus.New(filepath.Join(dataDir, "logs")),
		DisableSelfRestart: true,
	})
	mgr.cmdRunner = makePassingMockRunner(repo, nil)
	mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }

	// Default "claude-code" fallback & explicit unknown provider
	if provID, _, _, err := mgr.prepareAutoLoop(ws, AutoLoopOptions{Task: "t"}); err != nil || provID != "claude-code" {
		t.Fatalf("expected default claude-code fallback, got provID=%q err=%v", provID, err)
	}
	if _, _, _, err := mgr.prepareAutoLoop(ws, AutoLoopOptions{Task: "t", Provider: "no-such-provider"}); err == nil || !strings.Contains(err.Error(), "no-such-provider") {
		t.Fatalf("expected unknown provider error, got %v", err)
	}

	// Register antigravity mock + test MaxIterations clamping
	var mu sync.Mutex
	var calls int
	reg.Register(&mockAgentProvider{
		id: "antigravity",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			calls++
			c := calls
			mu.Unlock()
			if c == 1 && len(req.ExtraArgs) > 0 {
				onLine(providers.ParsedLine{EventType: bus.EventStderr, Message: "unknown flag: --output-format"})
				return errors.New("exit 2")
			}
			// Exercise EventStderr, EventError, EventHandoff, non-delta stdout, delta throttling (>6), aggregate usage
			onLine(providers.ParsedLine{EventType: bus.EventStderr, Message: "warn line"})
			onLine(providers.ParsedLine{EventType: bus.EventStderr, Message: "result err", Data: map[string]any{"resultEvent": true, "error": "soft err"}})
			onLine(providers.ParsedLine{EventType: bus.EventError, Message: "ev err"})
			onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: "line one", Data: map[string]any{"model": "test-model"}, Usage: &providers.UsageHint{InputTokens: 5, OutputTokens: 2}})
			for i := 0; i < 8; i++ {
				onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: fmt.Sprintf("d%d", i), Data: map[string]any{"delta": true}})
			}
			onLine(providers.ParsedLine{EventType: bus.EventHandoff, Message: "", Data: map[string]any{"finalResponse": "ignored-after-stream"}, Usage: &providers.UsageHint{IsAggregate: true}})
			return nil
		},
	})
	_, _, maxIter, err := mgr.prepareAutoLoop(ws, AutoLoopOptions{Task: "t", Provider: "antigravity", MaxIterations: 99})
	if err != nil || maxIter != maxAutoLoopMaxIter {
		t.Fatalf("prepareAutoLoop maxIter = (%d, %v), want %d", maxIter, err, maxAutoLoopMaxIter)
	}
	_, _, maxIter, err = mgr.prepareAutoLoop(ws, AutoLoopOptions{Task: "t", Provider: "antigravity", MaxIterations: 0})
	if err != nil || maxIter != defaultAutoLoopMaxIter {
		t.Fatalf("prepareAutoLoop default maxIter = (%d, %v), want %d", maxIter, err, defaultAutoLoopMaxIter)
	}

	// RunAutoLoopSync with nil ctx + AutoPromote success (using inProcessRestarter so no real daemon touched)
	mgr.inProcessRestarter = func(ctx context.Context, targetBinary string, port int) error { return nil }
	// Use valid explicit target indirectly via PATH? AutoPromote leaves TargetBinary empty, so avoid modifying real ~/.local/bin!
	// Instead run with AutoPromote: false to test antigravity unknown-flag retry, throttling, usage merge, and nil ctx.
	run, err := mgr.RunAutoLoopSync(nil, ws, AutoLoopOptions{Task: "improve", Provider: "antigravity", MaxIterations: 1})
	if err != nil || run.Status != StatusReadyToPromote {
		t.Fatalf("RunAutoLoopSync antigravity retry = (%+v, %v)", run, err)
	}
	mu.Lock()
	if calls != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 antigravity calls (initial + fallback retry), got %d", calls)
	}
	mu.Unlock()

	// Fallback usage estimation + streamErrMsg with empty finalText + agent error
	reg.Register(&mockAgentProvider{
		id: "mock-stream-err",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{EventType: bus.EventStderr, Message: "fatal", Data: map[string]any{"resultEvent": true}})
			return nil
		},
	})
	runErr, err := mgr.RunAutoLoopSync(context.Background(), ws, AutoLoopOptions{Task: "t", Provider: "mock-stream-err", MaxIterations: 1})
	if err != nil || runErr.Status != StatusFailed || !strings.Contains(runErr.Error, "fatal") {
		t.Fatalf("expected streamErrMsg failure, err=%v run=%+v", err, runErr)
	}

	// Fallback estimate usage (finalText != "", no usage hints) + max iterations exhausted
	badCSS := filepath.Join(repo, "frontend", "src", "app", "bad.css")
	mustWriteFile(t, badCSS, ".x { color: #123456; }\n")
	reg.Register(&mockAgentProvider{
		id: "mock-no-fix",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{EventType: bus.EventHandoff, Data: map[string]any{"finalResponse": "did nothing"}})
			return nil
		},
	})
	runExhaust, err := mgr.RunAutoLoopSync(context.Background(), ws, AutoLoopOptions{Task: "fix", Provider: "mock-no-fix", MaxIterations: 2})
	if err != nil || runExhaust.Status != StatusFailed || !strings.Contains(runExhaust.Summary, "2/2") {
		t.Fatalf("expected exhausted auto-loop failure, err=%v run=%+v", err, runExhaust)
	}
	_ = os.Remove(badCSS)

	// StartAutoLoop async + canceled context
	blockStarted := make(chan struct{})
	reg.Register(&mockAgentProvider{
		id: "mock-block",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			close(blockStarted)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	asyncRun, err := mgr.StartAutoLoop(ws, AutoLoopOptions{Task: "block", Provider: "mock-block", MaxIterations: 2})
	if err != nil {
		t.Fatalf("StartAutoLoop failed: %v", err)
	}
	<-blockStarted
	if _, err := mgr.StartAutoLoop(ws, AutoLoopOptions{Task: "block2", Provider: "mock-block"}); !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive, got %v", err)
	}
	mgr.CancelRun(ws.ID, asyncRun.ID)
	mgr.Wait()
	if got, ok := mgr.GetRun(ws.ID, asyncRun.ID); !ok || got.Status != StatusCanceled {
		t.Fatalf("expected canceled async auto-loop, ok=%v got=%+v", ok, got)
	}

	// Guardian budget exceeded blocks prepareAutoLoop & mid-run check
	if err := store.SetBudget("mock-budget", config.BudgetLimit{
		DailyTokenLimit:  100,
		WeeklyTokenLimit: 1000,
		AutoPauseAt95:    true,
	}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	reg.Register(&mockAgentProvider{
		id: "mock-budget",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			return nil
		},
	})
	tracker.Record(telemetry.UsageRecord{WorkspaceID: ws.ID, Provider: "mock-budget", TotalTokens: 150, CostUSD: 0.01})
	if _, _, _, err := mgr.prepareAutoLoop(ws, AutoLoopOptions{Task: "t", Provider: "mock-budget"}); err == nil {
		t.Fatal("expected guardian AllowRun block in prepareAutoLoop")
	}

	// Mid-run guardian stop in runAutoLoop (iter > 1)
	if err := store.SetBudget("mock-mid", config.BudgetLimit{
		DailyTokenLimit:  100,
		WeeklyTokenLimit: 1000,
		AutoPauseAt95:    true,
	}); err != nil {
		t.Fatalf("SetBudget mock-mid: %v", err)
	}
	mustWriteFile(t, badCSS, ".x { color: #abcdef; }\n")
	reg.Register(&mockAgentProvider{
		id: "mock-mid",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			tracker.Record(telemetry.UsageRecord{WorkspaceID: ws.ID, Provider: "mock-mid", TotalTokens: 150, CostUSD: 0.01})
			return nil
		},
	})
	midRun, err := mgr.RunAutoLoopSync(context.Background(), ws, AutoLoopOptions{Task: "t", Provider: "mock-mid", MaxIterations: 2})
	if err != nil || midRun.Status != StatusFailed || !strings.Contains(midRun.Summary, "Budget-Limit") {
		t.Fatalf("expected mid-run budget stop, err=%v run=%+v", err, midRun)
	}
	_ = os.Remove(badCSS)

	// Canceled ctx before iteration 1 in runAutoLoop
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	status, _, _ := mgr.runAutoLoop(cCtx, ws, &Run{ID: "sd-c", WorkspaceID: ws.ID}, "mock-mid", &mockAgentProvider{id: "mock-mid"}, 2, AutoLoopOptions{Task: "t"})
	if status != StatusCanceled {
		t.Fatalf("expected StatusCanceled from canceled runAutoLoop, got %s", status)
	}
}

func TestCSSAuditExtraRulesAndFormatting(t *testing.T) {
	if _, err := RunCSSAudit("   "); err == nil {
		t.Fatal("expected error for empty repo path")
	}
	if _, err := RunCSSAudit(t.TempDir()); err == nil {
		t.Fatal("expected error when frontend/src missing")
	}

	repo := createFakeZenitRepo(t)
	// Ignored extension and skipped dirs
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", "ignored.js"), "const c = '#fff';\n")
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", "node_modules", "pkg", "x.css"), ".a { color: #fff; }\n")
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", ".git", "x.css"), ".a { color: #fff; }\n")

	cleanRes, err := RunCSSAudit(repo)
	if err != nil || !cleanRes.Passed {
		t.Fatalf("expected clean audit ignoring js/node_modules/.git, err=%v res=%+v", err, cleanRes)
	}
	if got := FormatCSSAuditOutput(cleanRes); got != cleanRes.Summary {
		t.Fatalf("FormatCSSAuditOutput clean = %q, want summary only", got)
	}

	// All remaining violation rules + long multi-byte line (>180 runes) + >80 violations truncation
	var lines []string
	lines = append(lines,
		".a { color: hsl(10, 20%, 30%); }",
		".b { background: linear-gradient(var(--bg), var(--surface)); }",
		".c { backdrop-filter: blur(4px); }",
		".d { text-shadow: none; }",
		"import { MatButton } from '@angular/material/button';",
		".e { color: #123; content: '"+strings.Repeat("ä", 200)+"'; }",
	)
	for i := 0; i < 80; i++ {
		lines = append(lines, ".x { color: #aaa; }")
	}
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", "all-rules.scss"), strings.Join(lines, "\n")+"\n")

	res, err := RunCSSAudit(repo)
	if err != nil || res.Passed || len(res.Violations) != 86 {
		t.Fatalf("expected 86 violations, err=%v count=%d", err, len(res.Violations))
	}
	wantRules := []string{
		"forbidden-hsl-color",
		"forbidden-gradient",
		"forbidden-backdrop-filter",
		"forbidden-text-shadow",
		"forbidden-angular-material",
		"forbidden-hex-color",
	}
	for i, want := range wantRules {
		if res.Violations[i].Rule != want {
			t.Errorf("violation %d rule = %q, want %q", i, res.Violations[i].Rule, want)
		}
	}
	if !strings.HasSuffix(res.Violations[5].Snippet, "…") {
		t.Fatalf("expected truncated snippet with ellipsis, got %q", res.Violations[5].Snippet)
	}
	if classifyForbiddenCSSRule("unexpected") != "forbidden-css" {
		t.Fatal("expected default classifyForbiddenCSSRule fallback")
	}
	formatted := FormatCSSAuditOutput(res)
	if !strings.Contains(formatted, "weitere Verstöße ausgeblendet") {
		t.Fatalf("expected >80 truncation message in FormatCSSAuditOutput:\n%s", formatted)
	}
}
