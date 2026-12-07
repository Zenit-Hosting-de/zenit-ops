package selfdev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func createFakeZenitRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module github.com/Zenit-Hosting-de/zenit-ops\n\ngo 1.24\n")
	mustWriteFile(t, filepath.Join(root, "cmd", "zenit-ops", "main.go"), "package main\nfunc main() {}\n")
	mustWriteFile(t, filepath.Join(root, "frontend", "package.json"), `{"name":"zenit-ops"}`)
	mustWriteFile(t, filepath.Join(root, "frontend", "src", "styles.css"), ":root { color: var(--text); background: var(--bg); }\n")
	mustWriteFile(t, filepath.Join(root, "frontend", "src", "app", "app.component.ts"), "export class AppComponent {}\n")
	if err := os.MkdirAll(filepath.Join(root, "frontend", "node_modules"), 0o755); err != nil {
		t.Fatalf("mkdir node_modules: %v", err)
	}
	return root
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func makePassingMockRunner(repoPath string, hook func(cmdSpec)) cmdRunnerFunc {
	return func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if ctx.Err() != nil {
			return cmdResult{ExitCode: -1}, ctx.Err()
		}
		if hook != nil {
			hook(spec)
		}
		// Simulate `npm run build` producing Angular dist output.
		if spec.Name == "npm" && len(spec.Args) >= 2 && spec.Args[0] == "run" && spec.Args[1] == "build" {
			distDir := filepath.Join(repoPath, "frontend", "dist", "zenit-ops", "browser")
			_ = os.MkdirAll(distDir, 0o755)
			_ = os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<!doctype html><html><body>Zenit Ops</body></html>"), 0o644)
			return cmdResult{ExitCode: 0, Output: "Application bundle generation complete."}, nil
		}
		// Simulate `go build -o <out>` writing a fake executable file.
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
			for i := 0; i < len(spec.Args)-1; i++ {
				if spec.Args[i] == "-o" {
					outPath := spec.Args[i+1]
					_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
					_ = os.WriteFile(outPath, []byte("fake-new-binary-v2"), 0o755)
				}
			}
			return cmdResult{ExitCode: 0, Output: "build ok"}, nil
		}
		if len(spec.Args) > 0 && spec.Args[0] == "version" {
			return cmdResult{ExitCode: 0, Output: "zenit-ops 1.19.0-test"}, nil
		}
		if len(spec.Args) >= 2 && spec.Args[0] == "doctor" && spec.Args[1] == "--json" {
			return cmdResult{ExitCode: 0, Output: `{"ok":true}`}, nil
		}
		return cmdResult{ExitCode: 0, Output: "ok"}, nil
	}
}

type fakeDaemonCtrl struct {
	mu           sync.Mutex
	running      bool
	bgRunning    bool
	mode         string
	port         int
	pid          int
	stopCalls    int
	startCalls   int
	startedExes  []string
	startedHosts []string
	failStartErr error
}

func (f *fakeDaemonCtrl) GetStatus(dataDir string, port int) daemon.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return daemon.Status{
		Running:           f.running,
		BackgroundRunning: f.bgRunning,
		Mode:              f.mode,
		PID:               f.pid,
		Port:              port,
	}
}

func (f *fakeDaemonCtrl) Stop(dataDir string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	f.running = false
	f.bgRunning = false
	return f.pid, nil
}

func (f *fakeDaemonCtrl) Start(dataDir, exePath, host string, port int) (int, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	f.startedExes = append(f.startedExes, exePath)
	f.startedHosts = append(f.startedHosts, host)
	if f.failStartErr != nil {
		return 0, "", f.failStartErr
	}
	f.running = true
	f.bgRunning = true
	f.mode = daemon.ModeBackground
	f.port = port
	f.pid = 4242 + f.startCalls
	return f.pid, filepath.Join(dataDir, "daemon.log"), nil
}

type mockAgentProvider struct {
	id    string
	runFn func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error
}

func (p *mockAgentProvider) ID() string     { return p.id }
func (p *mockAgentProvider) Name() string   { return "Mock Provider" }
func (p *mockAgentProvider) Binary() string { return "mock-cli" }
func (p *mockAgentProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.Name(), Binary: p.Binary(), Found: true}
}
func (p *mockAgentProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return nil, errors.New("not used in mock")
}
func (p *mockAgentProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (p *mockAgentProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	return p.runFn(ctx, req, onLine)
}

func TestIsZenitOpsRepo(t *testing.T) {
	validRepo := createFakeZenitRepo(t)
	if !IsZenitOpsRepo(validRepo) {
		t.Fatalf("expected fake zenit-ops repo %s to be recognized", validRepo)
	}

	// Wrong module name
	wrongMod := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(wrongMod, "go.mod"), "module github.com/example/other\n\ngo 1.24\n")
	if IsZenitOpsRepo(wrongMod) {
		t.Fatalf("expected repo with wrong go.mod module to fail IsZenitOpsRepo")
	}

	// Missing cmd/zenit-ops/main.go
	noMain := createFakeZenitRepo(t)
	_ = os.Remove(filepath.Join(noMain, "cmd", "zenit-ops", "main.go"))
	if IsZenitOpsRepo(noMain) {
		t.Fatalf("expected repo missing cmd/zenit-ops/main.go to fail IsZenitOpsRepo")
	}

	// Missing frontend/package.json
	noPkg := createFakeZenitRepo(t)
	_ = os.Remove(filepath.Join(noPkg, "frontend", "package.json"))
	if IsZenitOpsRepo(noPkg) {
		t.Fatalf("expected repo missing frontend/package.json to fail IsZenitOpsRepo")
	}

	// Empty & non-existent paths
	if IsZenitOpsRepo("") || IsZenitOpsRepo(filepath.Join(t.TempDir(), "does-not-exist")) {
		t.Fatalf("expected empty/missing path to return false")
	}

	// Verify actual current Zenit Ops checkout is detected and passes CSS audit.
	actualRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err == nil && IsZenitOpsRepo(actualRoot) {
		res, auditErr := RunCSSAudit(actualRoot)
		if auditErr != nil {
			t.Fatalf("RunCSSAudit on actual repo failed: %v", auditErr)
		}
		if !res.Passed {
			t.Fatalf("expected actual repo to pass CSS audit, got:\n%s", FormatCSSAuditOutput(res))
		}
	}
}

func TestRunCSSAudit(t *testing.T) {
	repo := createFakeZenitRepo(t)

	// 1. Clean semantic tokens pass.
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", "clean.component.css"),
		".card {\n  background: var(--surface);\n  color: var(--text);\n  border: 1px solid var(--border);\n}\n")
	res, err := RunCSSAudit(repo)
	if err != nil {
		t.Fatalf("RunCSSAudit clean failed: %v", err)
	}
	if !res.Passed {
		t.Fatalf("expected clean repo to pass, got violations: %+v", res.Violations)
	}
	if res.FilesScanned != 3 {
		t.Fatalf("expected 3 scanned files (styles.css + app.component.ts + clean.component.css), got %d", res.FilesScanned)
	}

	// 2. Violations with exact line numbers & rules.
	mustWriteFile(t, filepath.Join(repo, "frontend", "src", "app", "bad.component.ts"), strings.Join([]string{
		"const ok = 'var(--accent)';",
		"const hex = '#ff00aa';",
		"const rgb = 'rgba(0, 0, 0, 0.5)';",
		"const imp = 'color: var(--text) !important;';",
		"const deep = '::ng-deep .foo {}';",
		"const undef = 'background: var(--surface-1);';",
		"const undefFallback = 'border-color: var(--border-subtle, var(--border));';",
	}, "\n")+"\n")

	res, err = RunCSSAudit(repo)
	if err != nil {
		t.Fatalf("RunCSSAudit bad failed: %v", err)
	}
	if res.Passed {
		t.Fatalf("expected violations to fail CSS audit")
	}

	wantLines := map[int]string{
		2: "forbidden-hex-color",
		3: "forbidden-rgb-color",
		4: "forbidden-important",
		5: "forbidden-ng-deep",
		6: "undefined-token",
		7: "undefined-token",
	}
	if len(res.Violations) != len(wantLines) {
		t.Fatalf("expected %d violations, got %d: %+v", len(wantLines), len(res.Violations), res.Violations)
	}
	for _, v := range res.Violations {
		if v.File != "frontend/src/app/bad.component.ts" {
			t.Errorf("unexpected file %q", v.File)
		}
		expectedRule, ok := wantLines[v.Line]
		if !ok {
			t.Errorf("unexpected violation on line %d: %+v", v.Line, v)
			continue
		}
		if v.Rule != expectedRule {
			t.Errorf("line %d: expected rule %q, got %q (match=%q)", v.Line, expectedRule, v.Rule, v.Match)
		}
	}

	formatted := FormatCSSAuditOutput(res)
	if !strings.Contains(formatted, "frontend/src/app/bad.component.ts:2: [forbidden-hex-color]") ||
		!strings.Contains(formatted, "frontend/src/app/bad.component.ts:6: [undefined-token]") {
		t.Fatalf("formatted CSS audit output missing expected file:line entries:\n%s", formatted)
	}
}

func TestCopyDirCleanAndEmbedFrontendDist(t *testing.T) {
	// Case A: Angular browser/ subdir output + cleans stale files + writes .gitkeep.
	repoA := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(repoA, "internal", "webui", "dist", "stale.txt"), "old")
	mustWriteFile(t, filepath.Join(repoA, "frontend", "dist", "zenit-ops", "browser", "index.html"), "<html>browser</html>")
	mustWriteFile(t, filepath.Join(repoA, "frontend", "dist", "zenit-ops", "browser", "assets", "app.js"), "console.log(1);")

	srcA, err := embedFrontendDist(repoA)
	if err != nil {
		t.Fatalf("embedFrontendDist browser/ failed: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(srcA), "frontend/dist/zenit-ops/browser") {
		t.Fatalf("expected browser subdir source, got %s", srcA)
	}
	if fileExists(filepath.Join(repoA, "internal", "webui", "dist", "stale.txt")) {
		t.Fatalf("expected stale.txt to be cleaned by copyDirClean")
	}
	if !fileExists(filepath.Join(repoA, "internal", "webui", "dist", ".gitkeep")) {
		t.Fatalf("expected .gitkeep to be created")
	}
	raw, err := os.ReadFile(filepath.Join(repoA, "internal", "webui", "dist", "assets", "app.js"))
	if err != nil || string(raw) != "console.log(1);" {
		t.Fatalf("expected nested asset copied intact, err=%v raw=%q", err, string(raw))
	}

	// Case B: Flat frontend/dist/zenit-ops/ output.
	repoB := createFakeZenitRepo(t)
	mustWriteFile(t, filepath.Join(repoB, "frontend", "dist", "zenit-ops", "index.html"), "<html>flat</html>")
	srcB, err := embedFrontendDist(repoB)
	if err != nil {
		t.Fatalf("embedFrontendDist flat failed: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(srcB), "frontend/dist/zenit-ops") {
		t.Fatalf("expected flat dist source, got %s", srcB)
	}
	if !fileExists(filepath.Join(repoB, "internal", "webui", "dist", "index.html")) ||
		!fileExists(filepath.Join(repoB, "internal", "webui", "dist", ".gitkeep")) {
		t.Fatalf("expected flat dist index.html and .gitkeep")
	}
}

func TestVerifyPipelinePassFailCSSOnlyConflictCancelAndBrowser(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	ws := config.Workspace{ID: "ws-verify", Name: "Zenit Ops", Path: repo}

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Bus:                eventBus,
		DisableSelfRestart: true,
	})
	mgr.cmdRunner = makePassingMockRunner(repo, nil)

	// 1. Full verify pass + Browser QA
	var auditedURLs []string
	mgr.browserAuditor = func(ctx context.Context, targetURL string) (browser.PageAuditReport, error) {
		auditedURLs = append(auditedURLs, targetURL)
		return browser.PageAuditReport{
			URL:          targetURL,
			OverallScore: 96,
			Grade:        "A",
			Metrics:      browser.AuditMetrics{ConsoleErrors: 0, NetworkErrors: 0},
			Summary:      "Note A (96/100)",
		}, nil
	}

	run, err := mgr.RunVerifySync(context.Background(), ws, VerifyOptions{
		WithBrowser: true,
		BrowserURL:  "http://127.0.0.1:4200",
	})
	if err != nil {
		t.Fatalf("RunVerifySync pass failed: %v", err)
	}
	if run.Status != StatusPassed {
		t.Fatalf("expected PASSED, got %s (err=%s)", run.Status, run.Error)
	}
	if len(run.Steps) != 7 {
		t.Fatalf("expected 7 steps (6 verify + 1 browser-qa), got %d", len(run.Steps))
	}
	if len(run.BrowserResults) != 3 || len(auditedURLs) != 3 {
		t.Fatalf("expected 3 browser route audits, got results=%d urls=%v", len(run.BrowserResults), auditedURLs)
	}

	// Verify live EventBus events were emitted with selfDev=true.
	evs := eventBus.History(ws.ID, 50)
	foundSelfDevEv := false
	for _, ev := range evs {
		if b, ok := ev.Data["selfDev"].(bool); ok && b {
			foundSelfDevEv = true
			break
		}
	}
	if !foundSelfDevEv {
		t.Fatalf("expected selfDev events published to bus")
	}

	// 2. CSS-only mode executes only 1 step.
	cssRun, err := mgr.RunVerifySync(context.Background(), ws, VerifyOptions{CSSOnly: true})
	if err != nil {
		t.Fatalf("RunVerifySync cssOnly failed: %v", err)
	}
	if cssRun.Status != StatusPassed || len(cssRun.Steps) != 1 || cssRun.Steps[0].ID != "css-audit" {
		t.Fatalf("expected 1 passed css-audit step, got status=%s steps=%+v", cssRun.Status, cssRun.Steps)
	}

	// 3. Failure short-circuit (go vet fails -> go-test never runs).
	mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "vet" {
			return cmdResult{ExitCode: 2, Output: "internal/foo.go:12: unreachable code"}, errors.New("exit status 2")
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	failRun, err := mgr.RunVerifySync(context.Background(), ws, VerifyOptions{})
	if err != nil {
		t.Fatalf("RunVerifySync failure returned unexpected error: %v", err)
	}
	if failRun.Status != StatusFailed {
		t.Fatalf("expected FAILED status, got %s", failRun.Status)
	}
	if len(failRun.Steps) != 4 {
		t.Fatalf("expected pipeline to short-circuit at step 4 (go-vet), got %d steps", len(failRun.Steps))
	}
	if !strings.Contains(failRun.Steps[3].Output, "unreachable code") || failRun.Steps[3].ExitCode != 2 {
		t.Fatalf("expected captured go vet failure output & exit code 2, got %+v", failRun.Steps[3])
	}

	// 4. Single-active-run conflict protection & cancellation.
	startedCh := make(chan struct{})
	mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "npx" {
			close(startedCh)
			<-ctx.Done()
			return cmdResult{ExitCode: -1, Output: "canceled"}, ctx.Err()
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}

	asyncRun, err := mgr.StartVerify(ws, VerifyOptions{})
	if err != nil {
		t.Fatalf("StartVerify failed: %v", err)
	}
	<-startedCh

	// Second concurrent start must be rejected with ErrRunAlreadyActive.
	if _, conflictErr := mgr.StartVerify(ws, VerifyOptions{}); !errors.Is(conflictErr, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive for overlapping start, got %v", conflictErr)
	}

	// Cancel active run and wait cleanly.
	canceledSnap, ok := mgr.CancelRun(ws.ID, asyncRun.ID)
	if !ok || canceledSnap.Status != StatusCanceled {
		t.Fatalf("expected CancelRun to cancel active run, ok=%v status=%s", ok, canceledSnap.Status)
	}
	mgr.Wait()

	storedCanceled, ok := mgr.GetRun(ws.ID, asyncRun.ID)
	if !ok || storedCanceled.Status != StatusCanceled {
		t.Fatalf("expected persisted run status CANCELED, got ok=%v status=%s", ok, storedCanceled.Status)
	}
}

func TestPromoteAutoRollbackAndExplicitRollback(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-promote", Name: "Zenit Ops", Path: repo}

	// Protected path must be rejected immediately.
	protectedTarget := filepath.Join(t.TempDir(), ".zenit-ops", "config.json")
	if resolved, _, _ := ResolveTargetBinary(protectedTarget); resolved != "" {
		t.Fatalf("expected ResolveTargetBinary to reject protected path, got %q", resolved)
	}

	binDir := t.TempDir()
	targetBin := filepath.Join(binDir, binaryName())
	backupBin := targetBin + ".prev"
	mustWriteFile(t, targetBin, "old-good-v1")

	fakeDaemon := &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground, pid: 1001, port: 3333}
	var healthy atomic.Bool
	healthy.Store(true)

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
	})
	mgr.cmdRunner = makePassingMockRunner(repo, nil)
	mgr.daemonCtrl = fakeDaemon
	mgr.healthTimeout = 150 * time.Millisecond
	mgr.healthPollInterval = 20 * time.Millisecond
	mgr.healthProber = func(ctx context.Context, rawURL string) bool {
		return healthy.Load()
	}
	mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error {
		if !fileExists(binPath) {
			return errors.New("missing candidate binary")
		}
		return nil
	}

	// Protected target rejected in RunPromoteSync.
	if _, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: protectedTarget}); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath, got %v", err)
	}

	// 1. Successful promote: backs up old-good-v1 -> .prev and swaps fake-new-binary-v2 -> target.
	run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
		TargetBinary: targetBin,
		Port:         3333,
		SkipVerify:   true,
	})
	if err != nil {
		t.Fatalf("RunPromoteSync failed: %v", err)
	}
	if run.Status != StatusPassed || !run.HealthOK || run.RolledBack {
		t.Fatalf("expected healthy promote pass, got status=%s health=%v rolledBack=%v err=%s", run.Status, run.HealthOK, run.RolledBack, run.Error)
	}
	gotTarget, _ := os.ReadFile(targetBin)
	gotBackup, _ := os.ReadFile(backupBin)
	if string(gotTarget) != "fake-new-binary-v2" {
		t.Fatalf("expected new binary at target, got %q", string(gotTarget))
	}
	if string(gotBackup) != "old-good-v1" {
		t.Fatalf("expected old binary preserved in .prev, got %q", string(gotBackup))
	}

	// 2. Failed healthcheck triggers automatic rollback!
	mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
			for i := 0; i < len(spec.Args)-1; i++ {
				if spec.Args[i] == "-o" {
					_ = os.WriteFile(spec.Args[i+1], []byte("broken-v3"), 0o755)
				}
			}
			return cmdResult{ExitCode: 0, Output: "built v3"}, nil
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	var probeCalls atomic.Int32
	mgr.healthProber = func(ctx context.Context, rawURL string) bool {
		// Fail during initial post-promote restart (first 12 probes), then succeed after rollback!
		return probeCalls.Add(1) > 12
	}

	rbRun, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
		TargetBinary: targetBin,
		Port:         3333,
		SkipVerify:   true,
	})
	if err != nil {
		t.Fatalf("RunPromoteSync auto-rollback returned unexpected error: %v", err)
	}
	if rbRun.Status != StatusFailed || !rbRun.RolledBack {
		t.Fatalf("expected FAILED + RolledBack=true, got status=%s rolledBack=%v err=%s", rbRun.Status, rbRun.RolledBack, rbRun.Error)
	}
	restoredBytes, _ := os.ReadFile(targetBin)
	if string(restoredBytes) != "fake-new-binary-v2" {
		t.Fatalf("expected automatic rollback to restore fake-new-binary-v2, got %q", string(restoredBytes))
	}

	// 3. Explicit Rollback restores .prev over target & verifies health.
	mustWriteFile(t, targetBin, "broken-manual-v4")
	mustWriteFile(t, backupBin, "known-good-v1")
	mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }

	explicitRB, err := mgr.Rollback(context.Background(), ws, RollbackOptions{
		TargetBinary: targetBin,
		Port:         3333,
	})
	if err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}
	if explicitRB.Kind != KindRollback || explicitRB.Status != StatusPassed || !explicitRB.RolledBack || !explicitRB.HealthOK {
		t.Fatalf("expected passed Rollback run, got %+v", explicitRB)
	}
	afterRB, _ := os.ReadFile(targetBin)
	if string(afterRB) != "known-good-v1" {
		t.Fatalf("expected known-good-v1 restored after Rollback, got %q", string(afterRB))
	}
	if fileExists(targetBin + ".failed") {
		t.Fatalf("expected temporary .failed file to be cleaned up")
	}
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin}); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("expected ErrBackupNotFound when .prev no longer exists, got %v", err)
	}
}

func TestAutoLoopSelfFixWithSessionResume(t *testing.T) {
	repo := createFakeZenitRepo(t)
	badCSSPath := filepath.Join(repo, "frontend", "src", "app", "widget.css")
	mustWriteFile(t, badCSSPath, ".widget {\n  color: #ff0000;\n}\n")

	dataDir := t.TempDir()
	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	reg := providers.NewRegistry(config.CustomProviderConfig{})

	var (
		mu              sync.Mutex
		calls           int
		seenSessions    []string
		seenPrompts     []string
		sawFinalRaceCmd bool
	)

	reg.Register(&mockAgentProvider{
		id: "mock-ai",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			calls++
			callNum := calls
			seenSessions = append(seenSessions, req.SessionID)
			seenPrompts = append(seenPrompts, req.Prompt)
			mu.Unlock()

			onLine(providers.ParsedLine{
				EventType: bus.EventToolCall,
				ToolName:  "edit_file",
				Message:   "Bearbeite widget.css",
				Data:      map[string]any{"sessionId": "sess-selfdev-42"},
			})

			if callNum == 1 {
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "Initiale Implementierung erstellt.",
					Data:      map[string]any{"delta": true, "sessionId": "sess-selfdev-42"},
					Usage:     &providers.UsageHint{InputTokens: 400, OutputTokens: 120, CostUSD: 0.01},
				})
				return nil
			}

			// Iteration 2: fix the CSS violation using zenit-ui semantic token!
			if err := os.WriteFile(badCSSPath, []byte(".widget {\n  color: var(--accent);\n}\n"), 0o644); err != nil {
				return err
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Hex-Farbe durch var(--accent) ersetzt.",
				Data:      map[string]any{"delta": true, "sessionId": "sess-selfdev-42"},
				Usage:     &providers.UsageHint{InputTokens: 300, OutputTokens: 80, CostUSD: 0.008},
			})
			return nil
		},
	})

	ws := config.Workspace{
		ID:              "ws-autoloop",
		Name:            "Zenit Ops",
		Path:            repo,
		DefaultProvider: "mock-ai",
	}

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Bus:                eventBus,
		Registry:           reg,
		Tracker:            tracker,
		DisableSelfRestart: true,
	})
	mgr.cmdRunner = makePassingMockRunner(repo, func(spec cmdSpec) {
		if spec.Name == "go" && len(spec.Args) >= 3 && spec.Args[0] == "test" && spec.Args[2] == "-race" {
			mu.Lock()
			sawFinalRaceCmd = true
			mu.Unlock()
		}
	})

	run, err := mgr.RunAutoLoopSync(context.Background(), ws, AutoLoopOptions{
		Task:          "Füge Widget-Styling mit zenit-ui Tokens hinzu",
		MaxIterations: 3,
		FastVerify:    true,
	})
	if err != nil {
		t.Fatalf("RunAutoLoopSync failed: %v", err)
	}
	if run.Status != StatusReadyToPromote {
		t.Fatalf("expected StatusReadyToPromote, got %s (err=%s, summary=%s)", run.Status, run.Error, run.Summary)
	}
	if run.Iteration != 2 {
		t.Fatalf("expected resolution in iteration 2, got %d", run.Iteration)
	}
	if run.SessionID != "sess-selfdev-42" {
		t.Fatalf("expected captured sessionId 'sess-selfdev-42', got %q", run.SessionID)
	}

	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected 2 provider calls, got %d", calls)
	}
	if seenSessions[0] != "" || seenSessions[1] != "sess-selfdev-42" {
		t.Fatalf("expected native session resume on iteration 2, got sessions=%v", seenSessions)
	}
	if !strings.Contains(seenPrompts[1], "#ff0000") || !strings.Contains(seenPrompts[1], "widget.css") {
		t.Fatalf("expected iteration 2 prompt to contain exact CSS violation diagnostic, got:\n%s", seenPrompts[1])
	}
	if supportsRaceDetector() && !sawFinalRaceCmd {
		t.Fatalf("expected final full -race go test verification after FastVerify pass")
	}

	// Verify telemetry usage was tracked.
	wsUsage := tracker.WorkspaceSummary(ws.ID, time.Now().UTC())
	if wsUsage.Runs < 2 || wsUsage.TotalTokens == 0 {
		t.Fatalf("expected telemetry records from auto-loop iterations, got %+v", wsUsage)
	}
}

func TestPersistenceReloadAcrossManagerRestartsAndJSONContracts(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-persist", Name: "Zenit Ops", Path: repo}

	mgr1 := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
	})
	mgr1.cmdRunner = makePassingMockRunner(repo, nil)

	run1, err := mgr1.RunVerifySync(context.Background(), ws, VerifyOptions{CSSOnly: true})
	if err != nil || run1.Status != StatusPassed {
		t.Fatalf("initial verify failed: err=%v status=%s", err, run1.Status)
	}

	// Simulate an interrupted stale RUNNING entry in persisted JSON and restart Manager.
	persistedPath := filepath.Join(dataDir, "selfdev", "ws-persist.json")
	raw, err := os.ReadFile(persistedPath)
	if err != nil {
		t.Fatalf("expected persisted runs file %s: %v", persistedPath, err)
	}
	var diskRuns []Run
	if err := json.Unmarshal(raw, &diskRuns); err != nil {
		t.Fatalf("unmarshal persisted runs: %v", err)
	}
	diskRuns = append(diskRuns, Run{
		ID:          "sd-stale",
		WorkspaceID: ws.ID,
		Kind:        KindVerify,
		Status:      StatusRunning,
		StartedAt:   time.Now().UTC().Add(-5 * time.Minute),
	})
	patched, _ := json.MarshalIndent(diskRuns, "", "  ")
	if err := os.WriteFile(persistedPath, patched, 0o600); err != nil {
		t.Fatalf("write patched runs: %v", err)
	}

	// Restart Manager with same DataDir.
	mgr2 := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
	})

	reloaded := mgr2.ListRuns(ws.ID)
	if len(reloaded) != 2 {
		t.Fatalf("expected 2 reloaded runs, got %d", len(reloaded))
	}
	got1, ok := mgr2.GetRun(ws.ID, run1.ID)
	if !ok || got1.Status != StatusPassed || len(got1.Steps) != 1 {
		t.Fatalf("expected run1 reloaded intact, got ok=%v run=%+v", ok, got1)
	}
	stale, ok := mgr2.GetRun(ws.ID, "sd-stale")
	if !ok || stale.Status != StatusFailed || stale.FinishedAt == nil {
		t.Fatalf("expected stale RUNNING run normalized to FAILED on restart, got ok=%v status=%s", ok, stale.Status)
	}

	// Validate Status JSON contract keys match frontend expectations exactly.
	status := mgr2.Detect(context.Background(), ws)
	rawStatus, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	var statusMap map[string]any
	if err := json.Unmarshal(rawStatus, &statusMap); err != nil {
		t.Fatalf("unmarshal status map: %v", err)
	}
	requiredKeys := []string{
		"isZenitOpsRepo", "repoPath", "currentVersion", "gitBranch", "gitCommit",
		"gitDirty", "changedFiles", "targetBinary", "backupBinary", "hasBackup",
		"runningExecutable", "harnessReady", "missingHarnessFiles",
		"toolchain", "devStack", "prod", "activeRun", "lastRun", "recentRuns",
	}
	for _, k := range requiredKeys {
		if _, exists := statusMap[k]; !exists {
			t.Errorf("Status JSON missing required key %q", k)
		}
	}
	if status.LastRun == nil || status.LastRun.ID != run1.ID {
		t.Fatalf("expected Detect LastRun=%s, got %+v", run1.ID, status.LastRun)
	}
}

func TestInProcessSelfRestartHookAndSafety(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-inproc", Name: "Zenit Ops", Path: repo}
	targetBin := filepath.Join(t.TempDir(), binaryName())
	mustWriteFile(t, targetBin, "old-v1")

	var hookCalled atomic.Bool
	var hookTarget string
	var hookPort int

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
		InProcessRestarter: func(ctx context.Context, target string, port int) error {
			hookCalled.Store(true)
			hookTarget = target
			hookPort = port
			return nil
		},
	})
	mgr.cmdRunner = makePassingMockRunner(repo, nil)
	mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }

	run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
		TargetBinary:         targetBin,
		Port:                 3333,
		SkipVerify:           true,
		InProcessSelfRestart: true,
	})
	if err != nil {
		t.Fatalf("RunPromoteSync in-process failed: %v", err)
	}
	if run.Status != StatusPassed || !run.HealthOK || !run.RestartScheduled {
		t.Fatalf("expected Passed + HealthOK + RestartScheduled, got %+v", run)
	}
	if !hookCalled.Load() || hookTarget != targetBin || hookPort != 3333 {
		t.Fatalf("expected InProcessRestarter called with (%s, 3333), got called=%v (%s, %d)",
			targetBin, hookCalled.Load(), hookTarget, hookPort)
	}
	_ = fmt.Sprintf("verified %s", run.ID)
}

func TestRollbackRestartKeepsRecordedDaemonHost(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-host", Name: "Zenit Ops", Path: repo}
	targetBin := filepath.Join(t.TempDir(), binaryName())
	mustWriteFile(t, targetBin, "broken")
	mustWriteFile(t, targetBin+".prev", "good")
	if err := daemon.WriteDaemonPID(dataDir, 1001, "192.168.10.5", 3333); err != nil {
		t.Fatal(err)
	}

	fakeDaemon := &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground, pid: 1001, port: 3333}
	mgr := NewManager(ManagerOptions{DataDir: dataDir, Version: "1.19.0", Port: 3333, DisableSelfRestart: true})
	mgr.daemonCtrl = fakeDaemon
	mgr.healthTimeout = 150 * time.Millisecond
	mgr.healthPollInterval = 20 * time.Millisecond
	var probed string
	mgr.healthProber = func(ctx context.Context, rawURL string) bool {
		probed = rawURL
		return true
	}

	run, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin, Port: 3333})
	if err != nil || run.Status != StatusPassed {
		t.Fatalf("Rollback: err=%v run=%+v", err, run)
	}
	if len(fakeDaemon.startedHosts) != 1 || fakeDaemon.startedHosts[0] != "192.168.10.5" {
		t.Fatalf("expected restart on recorded host, got %v", fakeDaemon.startedHosts)
	}
	if probed != "http://192.168.10.5:3333/api/health" {
		t.Fatalf("expected health probe on recorded host, got %q", probed)
	}
}
