package pipeline

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

const defaultHookIdleTimeout = 10 * time.Minute

type hookResolution struct {
	Dir     string
	Command string
	Skip    bool
	Healed  bool
	Reason  string
}

type minimalPackageJSON struct {
	Scripts map[string]string `json:"scripts"`
}

// resolveAutoHealedHook inspects execDir before running a postHook command so misconfigured
// defaults (e.g. "npm test" on a Go repo or a package.json without a test script) auto-heal
// cleanly instead of crashing the pipeline with cryptic exit codes like npm ENOENT (254).
func resolveAutoHealedHook(execDir, rawCommand string) hookResolution {
	cmd := strings.TrimSpace(rawCommand)
	dir := strings.TrimSpace(execDir)
	res := hookResolution{
		Dir:     dir,
		Command: cmd,
	}
	if cmd == "" || dir == "" {
		return res
	}

	lower := strings.ToLower(cmd)
	isNPM := strings.HasPrefix(lower, "npm ") || strings.HasPrefix(lower, "pnpm ") || strings.HasPrefix(lower, "yarn ") || strings.HasPrefix(lower, "npx ")
	isGo := strings.HasPrefix(lower, "go ")

	if isNPM {
		return autoHealNPMHook(dir, cmd, lower)
	}
	if isGo {
		return autoHealGoHook(dir, cmd)
	}
	return res
}

func autoHealNPMHook(dir, cmd, lower string) hookResolution {
	pkgPath := filepath.Join(dir, "package.json")
	if fileExistsRegular(pkgPath) {
		return validatePackageJSONScript(dir, cmd, lower, pkgPath, false)
	}

	// 1. No package.json at root: check if this is actually a Go repo (common wizard fallback bug)
	if fileExistsRegular(filepath.Join(dir, "go.mod")) {
		return hookResolution{
			Dir:     dir,
			Command: "go test ./...",
			Healed:  true,
			Reason:  fmt.Sprintf("Auto-Heal: kein package.json, aber go.mod erkannt → führe 'go test ./...' statt %q aus", cmd),
		}
	}

	// 2. Check common frontend subdirectories for package.json
	for _, sub := range []string{"frontend", "web", "app", "client", "ui"} {
		subDir := filepath.Join(dir, sub)
		subPkg := filepath.Join(subDir, "package.json")
		if fileExistsRegular(subPkg) {
			resolved := validatePackageJSONScript(subDir, cmd, lower, subPkg, true)
			if resolved.Reason == "" {
				resolved.Reason = fmt.Sprintf("Auto-Heal: package.json in Unterordner '%s/' gefunden → führe %q dort aus", sub, resolved.Command)
			}
			resolved.Healed = true
			return resolved
		}
	}

	// 3. Check Rust / Python fallback manifests
	if fileExistsRegular(filepath.Join(dir, "Cargo.toml")) {
		return hookResolution{
			Dir:     dir,
			Command: "cargo test",
			Healed:  true,
			Reason:  fmt.Sprintf("Auto-Heal: Cargo.toml statt package.json erkannt → führe 'cargo test' statt %q aus", cmd),
		}
	}
	if fileExistsRegular(filepath.Join(dir, "pyproject.toml")) || fileExistsRegular(filepath.Join(dir, "pytest.ini")) {
		return hookResolution{
			Dir:     dir,
			Command: "pytest",
			Healed:  true,
			Reason:  fmt.Sprintf("Auto-Heal: Python-Projekt statt package.json erkannt → führe 'pytest' statt %q aus", cmd),
		}
	}

	// 4. No manifest at all: skip gracefully instead of failing with npm exit 254 (ENOENT)
	return hookResolution{
		Dir:     dir,
		Command: cmd,
		Skip:    true,
		Healed:  true,
		Reason:  fmt.Sprintf("Auto-Heal: postHook %q übersprungen (kein package.json in %s gefunden — kein exit 254 Absturz)", cmd, filepath.Base(dir)),
	}
}

func validatePackageJSONScript(dir, cmd, lower, pkgPath string, fromSubdir bool) hookResolution {
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return hookResolution{Dir: dir, Command: cmd, Healed: fromSubdir}
	}
	var pkg minimalPackageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return hookResolution{Dir: dir, Command: cmd, Healed: fromSubdir}
	}

	// Detect default "npm test" when package.json has no real test script
	if lower == "npm test" || lower == "npm run test" {
		testScript := strings.TrimSpace(pkg.Scripts["test"])
		isStub := testScript == "" || strings.Contains(strings.ToLower(testScript), "no test specified")
		if isStub {
			if strings.TrimSpace(pkg.Scripts["build"]) != "" {
				return hookResolution{
					Dir:     dir,
					Command: "npm run build",
					Healed:  true,
					Reason:  "Auto-Heal: package.json hat kein echtes test-Skript → weiche auf 'npm run build' aus",
				}
			}
			return hookResolution{
				Dir:     dir,
				Command: cmd,
				Skip:    true,
				Healed:  true,
				Reason:  "Auto-Heal: package.json definiert weder test- noch build-Skript — postHook übersprungen",
			}
		}
	}

	// Detect "npm run <script>" where <script> is missing (e.g. build:lib vs build)
	if strings.HasPrefix(lower, "npm run ") {
		fields := strings.Fields(cmd)
		if len(fields) >= 3 {
			scriptName := fields[2]
			if strings.TrimSpace(pkg.Scripts[scriptName]) == "" {
				if scriptName == "build:lib" && strings.TrimSpace(pkg.Scripts["build"]) != "" {
					return hookResolution{
						Dir:     dir,
						Command: "npm run build",
						Healed:  true,
						Reason:  "Auto-Heal: Skript 'build:lib' fehlt in package.json → nutze 'npm run build'",
					}
				}
				return hookResolution{
					Dir:     dir,
					Command: cmd,
					Skip:    true,
					Healed:  true,
					Reason:  fmt.Sprintf("Auto-Heal: Skript %q existiert nicht in package.json — postHook übersprungen", scriptName),
				}
			}
		}
	}

	return hookResolution{Dir: dir, Command: cmd, Healed: fromSubdir}
}

func autoHealGoHook(dir, cmd string) hookResolution {
	if fileExistsRegular(filepath.Join(dir, "go.mod")) {
		return hookResolution{Dir: dir, Command: cmd}
	}
	for _, sub := range []string{"backend", "server", "api", "daemon"} {
		subDir := filepath.Join(dir, sub)
		if fileExistsRegular(filepath.Join(subDir, "go.mod")) {
			return hookResolution{
				Dir:     subDir,
				Command: cmd,
				Healed:  true,
				Reason:  fmt.Sprintf("Auto-Heal: go.mod in Unterordner '%s/' gefunden → führe %q dort aus", sub, cmd),
			}
		}
	}
	if fileExistsRegular(filepath.Join(dir, "package.json")) {
		return validatePackageJSONScript(dir, "npm run build", "npm run build", filepath.Join(dir, "package.json"), true)
	}
	return hookResolution{
		Dir:     dir,
		Command: cmd,
		Skip:    true,
		Healed:  true,
		Reason:  fmt.Sprintf("Auto-Heal: postHook %q übersprungen (kein go.mod gefunden)", cmd),
	}
}

func fileExistsRegular(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// runStreamingHook executes a postHook command with CI=true (preventing interactive watch-mode hangs),
// streams stdout/stderr live via onLine, and enforces an inactivity/stall watchdog.
func runStreamingHook(ctx context.Context, layerDir, command string, onLine func(line string, isStderr bool)) (string, error) {
	wd := providers.NewIdleWatchdog(ctx, defaultHookIdleTimeout, layerDir)
	defer wd.Stop()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(wd.Context(), "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(wd.Context(), "sh", "-c", command)
	}
	if layerDir != "" {
		cmd.Dir = layerDir
	}
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(), "CI=true", "FORCE_COLOR=0", "NG_CLI_ANALYTICS=false")
	configureHookProcessGroup(cmd)
	cmd.Cancel = func() error {
		return killHookProcessGroup(cmd)
	}
	cmd.WaitDelay = 2 * time.Second

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return defaultHookRunner(wd.Context(), layerDir, command)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return defaultHookRunner(wd.Context(), layerDir, command)
	}

	if err := cmd.Start(); err != nil {
		return err.Error(), err
	}

	var bufMu sync.Mutex
	var outBuf strings.Builder
	readStream := func(r io.Reader, isStderr bool) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			line := sc.Text()
			wd.Touch()
			bufMu.Lock()
			outBuf.WriteString(line)
			outBuf.WriteByte('\n')
			bufMu.Unlock()
			if onLine != nil && strings.TrimSpace(line) != "" {
				onLine(line, isStderr)
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		readStream(stdoutPipe, false)
	}()
	go func() {
		defer wg.Done()
		readStream(stderrPipe, true)
	}()

	wg.Wait()
	waitErr := cmd.Wait()
	if wd.TimedOut() {
		return outBuf.String(), fmt.Errorf("postHook Inaktivitäts-Timeout (%v ohne Output)", defaultHookIdleTimeout)
	}
	return outBuf.String(), waitErr
}

// isTransientProviderError detects temporary network, rate-limit, or upstream API outages
// that can be auto-healed via short backoff + automatic retry without false positives from
// normal code or test output mentioning numbers like "429".
func isTransientProviderError(err error, output string) bool {
	if err == nil {
		return false
	}

	transientErrorNeedles := []string{
		"http 429",
		"http/1.1 429",
		"http/2 429",
		"http 429",
		"status code 429",
		"error 429",
		"error: 429",
		"429 too many requests",
		`"status":429`,
		`"status": 429`,
		`"code":429`,
		`"code": 429`,
		"rate limit exceeded",
		"rate_limit_error",
		"rate_limit_exceeded",
		"too many requests",
		"api overloaded",
		"overloaded_error",
		"529 overloaded",
		"overloaded, please try again",
		"502 bad gateway",
		"503 service unavailable",
		"504 gateway timeout",
		"econnreset",
		"connection reset by peer",
		"unexpected eof",
		"broken pipe",
		"temporary failure in name resolution",
		"service unavailable",
		"resource_exhausted",
		"try again later",
	}

	errLower := strings.ToLower(strings.TrimSpace(err.Error()))
	for _, needle := range transientErrorNeedles {
		if strings.Contains(errLower, needle) {
			return true
		}
	}
	// Bare "overloaded" in the provider error itself (e.g. "provider overloaded")
	if strings.Contains(errLower, "overloaded") {
		return true
	}

	if strings.TrimSpace(output) == "" {
		return false
	}

	// Inspect the trailing non-empty error/output lines while skipping obvious code/test output lines.
	rawLines := strings.Split(output, "\n")
	checked := 0
	for i := len(rawLines) - 1; i >= 0 && checked < 30; i-- {
		line := strings.ToLower(strings.TrimSpace(rawLines[i]))
		if line == "" {
			continue
		}
		checked++
		if looksLikeCodeOrTestOutputLine(line) {
			continue
		}
		for _, needle := range transientErrorNeedles {
			if strings.Contains(line, needle) {
				return true
			}
		}
	}
	return false
}

func looksLikeCodeOrTestOutputLine(lowerLine string) bool {
	if strings.HasPrefix(lowerLine, "fail:") || strings.HasPrefix(lowerLine, "pass:") ||
		strings.HasPrefix(lowerLine, "fail\t") || strings.HasPrefix(lowerLine, "ok\t") ||
		strings.HasPrefix(lowerLine, "+") || strings.HasPrefix(lowerLine, "-") || strings.HasPrefix(lowerLine, "//") {
		return true
	}
	for _, marker := range []string{
		"--- fail:",
		"--- pass:",
		"=== run ",
		"func test",
		"assert.",
		"expect(",
		"t.error",
		"t.fatal",
		"http.statustoomanyrequests",
		"return http ",
		"diff --git ",
		"@@ -",
		"expected 429",
		"expected status 429",
		"want 429",
		"got 429",
	} {
		if strings.Contains(lowerLine, marker) {
			return true
		}
	}
	return false
}
