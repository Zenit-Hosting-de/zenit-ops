package selfdev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
)

const (
	maxStepOutputBytes    = 24 * 1024
	maxLogTailBytes       = 8 * 1024
	browserAuditMinScore  = 80
	defaultHealthTimeout  = 15 * time.Second
	defaultHealthInterval = 300 * time.Millisecond
)

var defaultBrowserRoutes = []string{"/cockpit", "/chats", "/self-dev"}

type cmdSpec struct {
	Dir  string
	Name string
	Args []string
	Env  []string
}

type cmdResult struct {
	ExitCode int
	Output   string
}

type cmdRunnerFunc func(ctx context.Context, spec cmdSpec) (cmdResult, error)

// tailBuffer is a concurrency-safe writer retaining only the trailing maxBytes bytes.
type tailBuffer struct {
	mu        sync.Mutex
	maxBytes  int
	buf       []byte
	truncated bool
}

func newTailBuffer(maxBytes int) *tailBuffer {
	if maxBytes <= 0 {
		maxBytes = maxStepOutputBytes
	}
	return &tailBuffer{
		maxBytes: maxBytes,
		buf:      make([]byte, 0, min(maxBytes, 4096)),
	}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	n := len(p)
	if n >= b.maxBytes {
		b.buf = append(b.buf[:0], p[n-b.maxBytes:]...)
		b.truncated = true
		return n, nil
	}
	if len(b.buf)+n > b.maxBytes {
		overflow := len(b.buf) + n - b.maxBytes
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
		b.truncated = true
	}
	b.buf = append(b.buf, p...)
	return n, nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	data := b.buf
	if b.truncated {
		// Advance past any split leading UTF-8 rune after trimming the front.
		for len(data) > 0 && !utf8.RuneStart(data[0]) {
			data = data[1:]
		}
	}
	return strings.TrimSpace(string(data))
}

func truncateTailString(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := s[len(s)-maxBytes:]
	for len(cut) > 0 && !utf8.RuneStart(cut[0]) {
		cut = cut[1:]
	}
	return cut
}

// copyDirClean replaces dst cleanly with a recursive pure-Go copy of src.
func copyDirClean(src, dst string) error {
	srcClean := filepath.Clean(src)
	dstClean := filepath.Clean(dst)
	if !dirExists(srcClean) {
		return fmt.Errorf("source directory does not exist: %s", srcClean)
	}
	if srcClean == dstClean {
		return fmt.Errorf("source and destination directories must differ: %s", srcClean)
	}

	if err := os.RemoveAll(dstClean); err != nil {
		return fmt.Errorf("remove existing destination %s: %w", dstClean, err)
	}
	if err := os.MkdirAll(dstClean, 0o755); err != nil {
		return fmt.Errorf("create destination %s: %w", dstClean, err)
	}

	return filepath.WalkDir(srcClean, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcClean, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dstClean, rel)

		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}

		// Follow symlinks gracefully if they point to a regular file or directory.
		info, statErr := os.Stat(path)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// embedFrontendDist locates the Angular build output (flat dist/ first, legacy
// browser/ subdir fallback only if flat index.html is absent) and copies it
// cleanly into internal/webui/dist/ with a .gitkeep marker.
func embedFrontendDist(repoPath string) (string, error) {
	flatDir := filepath.Join(repoPath, "frontend", "dist", "zenit-ops")
	browserDir := filepath.Join(flatDir, "browser")

	var srcDir string
	switch {
	case fileExists(filepath.Join(flatDir, "index.html")):
		srcDir = flatDir
	case fileExists(filepath.Join(browserDir, "index.html")):
		srcDir = browserDir
	case dirExists(flatDir):
		srcDir = flatDir
	default:
		return "", fmt.Errorf("frontend build output not found under %s", flatDir)
	}

	dstDir := filepath.Join(repoPath, "internal", "webui", "dist")
	if err := copyDirClean(srcDir, dstDir); err != nil {
		return "", fmt.Errorf("embed frontend dist: %w", err)
	}

	gitkeep := filepath.Join(dstDir, ".gitkeep")
	if !fileExists(gitkeep) {
		if err := os.WriteFile(gitkeep, nil, 0o644); err != nil {
			return "", fmt.Errorf("create .gitkeep: %w", err)
		}
	}

	if !fileExists(filepath.Join(dstDir, "index.html")) {
		return "", fmt.Errorf("embedded frontend is missing %s", filepath.Join(dstDir, "index.html"))
	}
	return srcDir, nil
}

func execCommand(ctx context.Context, spec cmdSpec) (cmdResult, error) {
	if ctx.Err() != nil {
		return cmdResult{ExitCode: -1}, ctx.Err()
	}

	bin := spec.Name
	if !filepath.IsAbs(bin) && !strings.ContainsAny(bin, `/\`) {
		resolved, err := resolveCommandBinary(bin)
		if err != nil {
			return cmdResult{
				ExitCode: 127,
				Output:   fmt.Sprintf("Kommando %q nicht im PATH gefunden: %v", bin, err),
			}, err
		}
		bin = resolved
	}

	cmd := exec.Command(bin, spec.Args...)
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	cmd.Stdin = strings.NewReader("")
	env := os.Environ()
	env = append(env, "CI=true", "NO_COLOR=1", "NONINTERACTIVE=1")
	if len(spec.Env) > 0 {
		env = append(env, spec.Env...)
	}
	cmd.Env = env
	configureProcessGroup(cmd)

	outBuf := newTailBuffer(maxStepOutputBytes)
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf

	if err := cmd.Start(); err != nil {
		return cmdResult{ExitCode: -1, Output: err.Error()}, err
	}

	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = killProcessGroup(cmd)
		case <-doneCh:
		}
	}()

	waitErr := cmd.Wait()
	close(doneCh)

	output := outBuf.String()
	if ctx.Err() != nil {
		return cmdResult{ExitCode: -1, Output: output}, ctx.Err()
	}
	if waitErr != nil {
		exitCode := 1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		return cmdResult{ExitCode: exitCode, Output: output}, waitErr
	}
	return cmdResult{ExitCode: 0, Output: output}, nil
}

func (m *Manager) runCmd(ctx context.Context, spec cmdSpec) (cmdResult, error) {
	if m != nil && m.cmdRunner != nil {
		return m.cmdRunner(ctx, spec)
	}
	return execCommand(ctx, spec)
}

func (m *Manager) probeHealth(ctx context.Context, rawURL string) bool {
	if m != nil && m.healthProber != nil {
		return m.healthProber(ctx, rawURL)
	}
	ok, _ := devstack.ProbeHealthURL(ctx, rawURL)
	return ok
}

func (m *Manager) getHealthTimeout() time.Duration {
	if m != nil && m.healthTimeout > 0 {
		return m.healthTimeout
	}
	return defaultHealthTimeout
}

func (m *Manager) getHealthPollInterval() time.Duration {
	if m != nil && m.healthPollInterval > 0 {
		return m.healthPollInterval
	}
	return defaultHealthInterval
}

func supportsRaceDetector() bool {
	if strings.TrimSpace(os.Getenv("CGO_ENABLED")) == "0" {
		return false
	}
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return true
	default:
		return false
	}
}

func (m *Manager) executeStep(
	ctx context.Context,
	run *Run,
	stepID, name, phase string,
	iteration int,
	command string,
	fn func() (exitCode int, output string, skipped bool, err error),
) (StepResult, bool) {
	now := time.Now().UTC()
	step := StepResult{
		ID:        stepID,
		Name:      name,
		Phase:     phase,
		Iteration: iteration,
		Status:    StepStatusRunning,
		Command:   command,
		StartedAt: now,
	}

	var stepIdx int
	m.updateRun(run, func(r *Run) {
		r.Steps = append(r.Steps, step)
		stepIdx = len(r.Steps) - 1
	}, "step_started", fmt.Sprintf("Starte Schritt: %s", name))

	exitCode, output, skipped, err := fn()
	finished := time.Now().UTC()
	dur := math.Round(finished.Sub(now).Seconds()*100) / 100
	trimmedOut := truncateTailString(strings.TrimSpace(output), maxStepOutputBytes)

	status := StepStatusPassed
	passed := true
	switch {
	case ctx.Err() != nil:
		status = StepStatusFailed
		passed = false
		if exitCode == 0 {
			exitCode = -1
		}
		if trimmedOut == "" {
			trimmedOut = fmt.Sprintf("Abgebrochen: %v", ctx.Err())
		}
	case skipped:
		status = StepStatusSkipped
		passed = true
		exitCode = 0
	case err != nil || exitCode != 0:
		status = StepStatusFailed
		passed = false
		if exitCode == 0 {
			exitCode = 1
		}
		if trimmedOut == "" && err != nil {
			trimmedOut = err.Error()
		}
	}

	var finalStep StepResult
	m.updateRun(run, func(r *Run) {
		if stepIdx >= 0 && stepIdx < len(r.Steps) {
			r.Steps[stepIdx].Status = status
			r.Steps[stepIdx].ExitCode = exitCode
			r.Steps[stepIdx].Output = trimmedOut
			r.Steps[stepIdx].DurationSec = dur
			r.Steps[stepIdx].FinishedAt = &finished
			finalStep = r.Steps[stepIdx]
		}
		if trimmedOut != "" {
			r.LogTail = truncateTailString(trimmedOut, maxLogTailBytes)
		}
	}, "step_finished", fmt.Sprintf("%s: %s (%.2fs)", name, status, dur))

	return finalStep, passed
}

func (m *Manager) runVerifyPipeline(
	ctx context.Context,
	run *Run,
	repoPath string,
	opts VerifyOptions,
	iteration int,
) (bool, string) {
	stepID := func(base string) string {
		if iteration > 0 {
			return fmt.Sprintf("%s-iter-%d", base, iteration)
		}
		return base
	}

	// Step 1: Pure-Go CSS & zenit-ui Token Audit
	st, ok := m.executeStep(ctx, run, stepID("css-audit"), "CSS & zenit-ui Token Audit", "verify", iteration, "selfdev.RunCSSAudit", func() (int, string, bool, error) {
		res, err := RunCSSAudit(repoPath)
		if err != nil {
			return 1, err.Error(), false, err
		}
		out := FormatCSSAuditOutput(res)
		if !res.Passed {
			return 1, out, false, errors.New(res.Summary)
		}
		return 0, out, false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	if opts.CSSOnly {
		return true, "CSS & zenit-ui Token-Audit bestanden"
	}

	frontendDir := filepath.Join(repoPath, "frontend")

	// Step 2: Angular Typecheck (ngc)
	st, ok = m.executeStep(ctx, run, stepID("ngc-typecheck"), "Angular Typecheck (ngc)", "verify", iteration, "npx ngc -p tsconfig.app.json --noEmit", func() (int, string, bool, error) {
		if !dirExists(filepath.Join(frontendDir, "node_modules")) {
			msg := "frontend/node_modules fehlt — bitte zuerst 'cd frontend && npm ci' ausführen."
			return 1, msg, false, errors.New(msg)
		}
		res, err := m.runCmd(ctx, cmdSpec{
			Dir:  frontendDir,
			Name: "npx",
			Args: []string{"ngc", "-p", "tsconfig.app.json", "--noEmit"},
		})
		return res.ExitCode, res.Output, false, err
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 3: Angular Production Build & Embed into internal/webui/dist
	st, ok = m.executeStep(ctx, run, stepID("angular-build-embed"), "Angular Production Build & Embed", "verify", iteration, "npm run build && embed internal/webui/dist", func() (int, string, bool, error) {
		res, err := m.runCmd(ctx, cmdSpec{
			Dir:  frontendDir,
			Name: "npm",
			Args: []string{"run", "build"},
		})
		if err != nil || res.ExitCode != 0 {
			return res.ExitCode, res.Output, false, err
		}
		srcDir, embedErr := embedFrontendDist(repoPath)
		if embedErr != nil {
			combined := strings.TrimSpace(res.Output + "\n" + embedErr.Error())
			return 1, combined, false, embedErr
		}
		embedNote := fmt.Sprintf("Frontend eingebettet: %s -> internal/webui/dist", filepath.ToSlash(srcDir))
		if res.Output != "" {
			return 0, res.Output + "\n" + embedNote, false, nil
		}
		return 0, embedNote, false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 4: Go Vet
	st, ok = m.executeStep(ctx, run, stepID("go-vet"), "Go Vet", "verify", iteration, "go vet ./...", func() (int, string, bool, error) {
		res, err := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: "go",
			Args: []string{"vet", "./..."},
		})
		return res.ExitCode, res.Output, false, err
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 5: Go Tests
	if opts.SkipTests {
		m.executeStep(ctx, run, stepID("go-test"), "Go Tests", "verify", iteration, "go test (übersprungen)", func() (int, string, bool, error) {
			return 0, "Übersprungen (--skip-tests)", true, nil
		})
	} else {
		useRace := !opts.Fast && supportsRaceDetector()
		testName := "Go Tests (-race)"
		testArgs := []string{"test", "-count=1", "-race", "./..."}
		testCmdStr := "go test -count=1 -race ./..."
		if !useRace {
			testName = "Go Tests (fast)"
			testArgs = []string{"test", "-count=1", "./..."}
			testCmdStr = "go test -count=1 ./..."
		}
		st, ok = m.executeStep(ctx, run, stepID("go-test"), testName, "verify", iteration, testCmdStr, func() (int, string, bool, error) {
			res, err := m.runCmd(ctx, cmdSpec{
				Dir:  repoPath,
				Name: "go",
				Args: testArgs,
			})
			return res.ExitCode, res.Output, false, err
		})
		if !ok {
			return false, formatStepFailure(st)
		}
	}

	// Step 6: Single-Binary Build & Smoke-Check
	tmpBin := filepath.Join(os.TempDir(), fmt.Sprintf("zenit-ops-verify-%s%s", run.ID, exeSuffix()))
	defer func() {
		_ = os.Remove(tmpBin)
	}()

	buildCmdStr := fmt.Sprintf("go build -trimpath -ldflags \"-s -w\" -o %s ./cmd/zenit-ops && version && doctor --json", tmpBin)
	st, ok = m.executeStep(ctx, run, stepID("binary-build-smoke"), "Single-Binary Build & Smoke-Check", "verify", iteration, buildCmdStr, func() (int, string, bool, error) {
		buildRes, buildErr := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: "go",
			Args: []string{"build", "-trimpath", "-ldflags", "-s -w", "-o", tmpBin, "./cmd/zenit-ops"},
		})
		if buildErr != nil || buildRes.ExitCode != 0 {
			return buildRes.ExitCode, buildRes.Output, false, buildErr
		}

		var logLines []string
		if buildRes.Output != "" {
			logLines = append(logLines, buildRes.Output)
		}

		verRes, verErr := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: tmpBin,
			Args: []string{"version"},
		})
		if verErr != nil || verRes.ExitCode != 0 {
			logLines = append(logLines, "version check failed: "+verRes.Output)
			return maxExit(verRes.ExitCode), strings.Join(logLines, "\n"), false, verErr
		}
		if strings.TrimSpace(verRes.Output) == "" {
			msg := "'zenit-ops version' lieferte eine leere Ausgabe"
			logLines = append(logLines, msg)
			return 1, strings.Join(logLines, "\n"), false, errors.New(msg)
		}
		logLines = append(logLines, "version: "+firstLine(verRes.Output))

		smokeHome, err := os.MkdirTemp("", "zenit-selfdev-smoke-*")
		if err != nil {
			return 1, err.Error(), false, err
		}
		defer os.RemoveAll(smokeHome)

		docRes, docErr := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: tmpBin,
			Args: []string{"doctor", "--json"},
			Env:  []string{"ZENIT_OPS_HOME=" + smokeHome},
		})
		if docErr != nil || docRes.ExitCode != 0 {
			logLines = append(logLines, "doctor --json failed: "+docRes.Output)
			return maxExit(docRes.ExitCode), strings.Join(logLines, "\n"), false, docErr
		}
		if !strings.Contains(docRes.Output, "{") {
			msg := "'zenit-ops doctor --json' lieferte kein gültiges JSON"
			logLines = append(logLines, msg)
			return 1, strings.Join(logLines, "\n"), false, errors.New(msg)
		}
		logLines = append(logLines, "doctor --json: OK")
		return 0, strings.Join(logLines, "\n"), false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 7: Live Browser-QA Audit (optional)
	if opts.WithBrowser {
		st, ok = m.executeStep(ctx, run, stepID("browser-qa"), "Live Browser-QA Audit", "browser", iteration, "browser.AuditPage", func() (int, string, bool, error) {
			return m.runBrowserQAStep(ctx, run, tmpBin, opts)
		})
		if !ok {
			return false, formatStepFailure(st)
		}
	}

	return true, "Alle Verifikations-Gates bestanden"
}

func (m *Manager) runBrowserQAStep(ctx context.Context, run *Run, ephemeralBin string, opts VerifyOptions) (int, string, bool, error) {
	if m.browserAuditor == nil && browser.FindBrowserBinary() == "" {
		return 0, "Kein Chrome/Chromium-Binary gefunden — Browser-QA übersprungen (ZENIT_BROWSER_BIN setzen für Live-Browser-Audit).", true, nil
	}

	routes := cleanRoutes(opts.Routes)
	if len(routes) == 0 {
		routes = append([]string(nil), defaultBrowserRoutes...)
	}

	baseURL := strings.TrimSpace(opts.BrowserURL)
	if baseURL == "" {
		if m.browserAuditor != nil && !fileExists(ephemeralBin) {
			// When browserAuditor is mocked in unit tests without a real compiled binary,
			// use an ephemeral loopback URL placeholder.
			baseURL = "http://127.0.0.1:13339"
		} else {
			ephemeralURL, cleanup, err := m.startEphemeralServer(ctx, ephemeralBin)
			if err != nil {
				return 1, fmt.Sprintf("Ephemeral-Server für Browser-QA konnte nicht gestartet werden: %v", err), false, err
			}
			defer cleanup()
			baseURL = ephemeralURL
		}
	}

	var auditor func(context.Context, string) (browser.PageAuditReport, error)
	var tempBrowser *browser.Manager
	switch {
	case m.browserAuditor != nil:
		auditor = m.browserAuditor
	case m.browser != nil:
		auditor = m.browser.AuditPage
	default:
		tempBrowser = browser.NewManager("")
		defer tempBrowser.Close()
		auditor = tempBrowser.AuditPage
	}

	summaries := make([]BrowserSummary, 0, len(routes))
	var lines []string
	allPassed := true

	for _, route := range routes {
		if ctx.Err() != nil {
			return -1, strings.Join(lines, "\n"), false, ctx.Err()
		}
		targetURL := joinBaseAndRoute(baseURL, route)
		auditCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		report, err := auditor(auditCtx, targetURL)
		cancel()

		if err != nil {
			allPassed = false
			bs := BrowserSummary{
				Route:   route,
				URL:     targetURL,
				Passed:  false,
				Score:   0,
				Grade:   "F",
				Summary: fmt.Sprintf("Audit fehlgeschlagen: %v", err),
			}
			summaries = append(summaries, bs)
			lines = append(lines, fmt.Sprintf("[FAIL] %s (%s): %v", route, targetURL, err))
			continue
		}

		passed := report.Metrics.ConsoleErrors == 0 &&
			report.Metrics.NetworkErrors == 0 &&
			report.OverallScore >= browserAuditMinScore

		bs := BrowserSummary{
			Route:         route,
			URL:           targetURL,
			Passed:        passed,
			Score:         report.OverallScore,
			Grade:         report.Grade,
			ConsoleErrors: report.Metrics.ConsoleErrors,
			NetworkErrors: report.Metrics.NetworkErrors,
			Summary:       report.Summary,
		}
		summaries = append(summaries, bs)

		tag := "PASS"
		if !passed {
			tag = "FAIL"
			allPassed = false
		}
		lines = append(lines, fmt.Sprintf("[%s] %s — Score %d/100 (%s), ConsoleErrors=%d, NetworkErrors=%d — %s",
			tag, route, bs.Score, bs.Grade, bs.ConsoleErrors, bs.NetworkErrors, bs.Summary))
		if !passed {
			for _, f := range report.Findings {
				if f.Severity == "critical" || f.Severity == "warning" {
					lines = append(lines, fmt.Sprintf("       • [%s] %s: %s", f.Severity, f.Title, f.Detail))
				}
			}
		}
	}

	m.updateRun(run, func(r *Run) {
		r.BrowserResults = append([]BrowserSummary(nil), summaries...)
	}, "browser_qa", fmt.Sprintf("Browser-QA abgeschlossen (%d Routen)", len(summaries)))

	out := strings.Join(lines, "\n")
	if !allPassed {
		return 1, out, false, errors.New("Live Browser-QA Audit hat eine oder mehrere Routen nicht bestanden")
	}
	return 0, out, false, nil
}

// startEphemeralServer launches binPath on a free loopback port with an isolated ZENIT_OPS_HOME
// and waits until GET /api/health responds with HTTP 2xx/3xx (or timeout/early exit).
func (m *Manager) startEphemeralServer(ctx context.Context, binPath string) (string, func(), error) {
	port, err := pickFreeLoopbackPort()
	if err != nil {
		return "", nil, fmt.Errorf("pick free loopback port: %w", err)
	}
	ephemeralHome, err := os.MkdirTemp("", "zenit-selfdev-ephemeral-*")
	if err != nil {
		return "", nil, fmt.Errorf("create ephemeral home: %w", err)
	}

	cmd := exec.Command(binPath, "--headless", "--host", "127.0.0.1", "--port", strconv.Itoa(port))
	cmd.Stdin = nil
	outBuf := newTailBuffer(8 * 1024)
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf
	cmd.Env = append(os.Environ(), "ZENIT_OPS_HOME="+ephemeralHome)
	configureProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(ephemeralHome)
		return "", nil, fmt.Errorf("start ephemeral binary: %w", err)
	}

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	var stopOnce sync.Once
	cleanup := func() {
		stopOnce.Do(func() {
			_ = killProcessGroup(cmd)
			select {
			case <-exitCh:
			case <-time.After(3 * time.Second):
			}
			_ = os.RemoveAll(ephemeralHome)
		})
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	healthURL := baseURL + "/api/health"
	deadline := time.Now().Add(m.getHealthTimeout())
	pollInterval := m.getHealthPollInterval()

	for {
		select {
		case waitErr := <-exitCh:
			cleanup()
			return "", nil, fmt.Errorf("ephemeral server exited prematurely (%v): %s", waitErr, outBuf.String())
		case <-ctx.Done():
			cleanup()
			return "", nil, ctx.Err()
		default:
		}

		probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		healthy := m.probeHealth(probeCtx, healthURL)
		cancel()
		if healthy {
			return baseURL, cleanup, nil
		}

		if time.Now().After(deadline) {
			cleanup()
			return "", nil, fmt.Errorf("ephemeral server did not become healthy on %s within %s: %s",
				healthURL, m.getHealthTimeout(), outBuf.String())
		}

		timer := time.NewTimer(pollInterval)
		select {
		case <-timer.C:
		case waitErr := <-exitCh:
			timer.Stop()
			cleanup()
			return "", nil, fmt.Errorf("ephemeral server exited prematurely (%v): %s", waitErr, outBuf.String())
		case <-ctx.Done():
			timer.Stop()
			cleanup()
			return "", nil, ctx.Err()
		}
	}
}

func (m *Manager) waitForHealthURL(ctx context.Context, healthURL string) bool {
	deadline := time.Now().Add(m.getHealthTimeout())
	pollInterval := m.getHealthPollInterval()

	for {
		if ctx.Err() != nil {
			return false
		}
		probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		ok := m.probeHealth(probeCtx, healthURL)
		cancel()
		if ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return false
		}
	}
}

func pickFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		return 0, errors.New("unable to resolve free loopback port")
	}
	return addr.Port, nil
}

func cleanRoutes(routes []string) []string {
	out := make([]string, 0, len(routes))
	seen := make(map[string]bool, len(routes))
	for _, r := range routes {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
			trimmed = "/" + trimmed
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func joinBaseAndRoute(baseURL, route string) string {
	r := strings.TrimSpace(route)
	if strings.HasPrefix(r, "http://") || strings.HasPrefix(r, "https://") {
		return r
	}
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if r == "" {
		return b
	}
	if !strings.HasPrefix(r, "/") {
		r = "/" + r
	}
	return b + r
}

func formatStepFailure(st StepResult) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Schritt '%s' (%s) fehlgeschlagen (Exit-Code %d)", st.Name, st.Phase, st.ExitCode))
	if st.Command != "" {
		sb.WriteString(fmt.Sprintf("\nBefehl: %s", st.Command))
	}
	if strings.TrimSpace(st.Output) != "" {
		sb.WriteString("\nAusgabe:\n")
		sb.WriteString(st.Output)
	}
	return sb.String()
}

func maxExit(code int) int {
	if code == 0 {
		return 1
	}
	return code
}

// publishSelfDevEvent publishes a live event onto the central EventBus when configured.
func (m *Manager) publishSelfDevEvent(run Run, kind, message string, extra map[string]any) {
	if m == nil || m.bus == nil {
		return
	}
	data := map[string]any{
		"selfDev": true,
		"kind":    kind,
		"runId":   run.ID,
		"runKind": run.Kind,
		"status":  run.Status,
		"run":     run,
	}
	for k, v := range extra {
		data[k] = v
	}
	evType := bus.EventTask
	if kind == "agent_delta" {
		evType = bus.EventChat
	} else if kind == "agent_tool" {
		evType = bus.EventToolCall
	} else if run.Status == StatusFailed {
		evType = bus.EventError
	}
	m.bus.Publish(bus.Event{
		WorkspaceID: run.WorkspaceID,
		Provider:    run.Provider,
		AgentName:   "self-dev",
		RunID:       run.ID,
		Type:        evType,
		Message:     message,
		Data:        data,
	})
}
