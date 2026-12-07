package pipeline

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/procgroup"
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
	return resolveAutoHealedHookWithBase(execDir, rawCommand, "")
}

func resolveAutoHealedHookWithBase(execDir, rawCommand, baseRef string) hookResolution {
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
		return autoHealNPMHook(dir, cmd, lower, baseRef)
	}
	if isGo {
		return autoHealGoHook(dir, cmd, baseRef)
	}
	return res
}

func autoHealNPMHook(dir, cmd, lower, baseRef string) hookResolution {
	pkgPath := filepath.Join(dir, "package.json")
	if fileExistsRegular(pkgPath) {
		return validatePackageJSONScript(dir, cmd, lower, pkgPath, false)
	}

	// 1. No package.json at root: check if this is actually a Go repo (common wizard fallback bug)
	if fileExistsRegular(filepath.Join(dir, "go.mod")) {
		return applyGoTestScoping(hookResolution{
			Dir:     dir,
			Command: "go test ./...",
			Healed:  true,
			Reason:  fmt.Sprintf("Auto-Heal: kein package.json, aber go.mod erkannt → führe 'go test ./...' statt %q aus", cmd),
		}, baseRef)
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

func autoHealGoHook(dir, cmd, baseRef string) hookResolution {
	if fileExistsRegular(filepath.Join(dir, "go.mod")) {
		return applyGoTestScoping(hookResolution{Dir: dir, Command: cmd}, baseRef)
	}
	for _, sub := range []string{"backend", "server", "api", "daemon"} {
		subDir := filepath.Join(dir, sub)
		if fileExistsRegular(filepath.Join(subDir, "go.mod")) {
			return applyGoTestScoping(hookResolution{
				Dir:     subDir,
				Command: cmd,
				Healed:  true,
				Reason:  fmt.Sprintf("Auto-Heal: go.mod in Unterordner '%s/' gefunden → führe %q dort aus", sub, cmd),
			}, baseRef)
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

const gitScopeTimeout = 5 * time.Second

func applyGoTestScoping(res hookResolution, baseRef string) hookResolution {
	if res.Skip || res.Dir == "" || res.Command == "" {
		return res
	}
	scopedCmd, pkgs, ok := scopeGoTestCommand(res.Dir, res.Command, baseRef)
	if !ok {
		return res
	}
	res.Command = scopedCmd
	res.Healed = true
	scopeReason := fmt.Sprintf("Auto-Scope: Go-Tests auf %d geänderte Pakete begrenzt (%s)", len(pkgs), strings.Join(pkgs, ", "))
	if len(pkgs) == 1 {
		scopeReason = fmt.Sprintf("Auto-Scope: Go-Tests auf 1 geändertes Paket begrenzt (%s)", pkgs[0])
	}
	if res.Reason != "" {
		res.Reason = res.Reason + " | " + scopeReason
	} else {
		res.Reason = scopeReason
	}
	return res
}

// scopeGoTestCommand rewrites a `go test ... ./...` command so that `./...` is replaced
// with the sorted list of Go packages that contain changed `.go` files in the git worktree
// (including committed changes since baseRef if provided).
// If go.mod/go.sum changed, no `.go` files changed, or git inspection fails, it keeps `./...`.
func scopeGoTestCommand(dir, cmd, baseRef string) (string, []string, bool) {
	fields := strings.Fields(cmd)
	if len(fields) < 3 || !strings.EqualFold(fields[0], "go") || !strings.EqualFold(fields[1], "test") {
		return cmd, nil, false
	}

	wildcardIdx := -1
	for i := 2; i < len(fields); i++ {
		if isShellOperator(fields[i]) {
			break
		}
		if fields[i] == "./..." {
			wildcardIdx = i
			break
		}
	}
	if wildcardIdx < 0 {
		return cmd, nil, false
	}

	pkgs, ok := changedGoPackages(dir, baseRef)
	if !ok || len(pkgs) == 0 {
		return cmd, nil, false
	}

	out := make([]string, 0, len(fields)-1+len(pkgs))
	out = append(out, fields[:wildcardIdx]...)
	out = append(out, pkgs...)
	out = append(out, fields[wildcardIdx+1:]...)
	return strings.Join(out, " "), pkgs, true
}

func isShellOperator(tok string) bool {
	return tok == "&&" || tok == "||" || tok == ";" || tok == "|"
}

func changedGoPackages(dir, baseRef string) ([]string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitScopeTimeout)
	defer cancel()

	topCmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "rev-parse", "--show-toplevel")
	topCmd.Dir = dir
	topOut, err := topCmd.Output()
	if err != nil {
		return nil, false
	}
	repoRoot := canonicalDir(strings.TrimSpace(string(topOut)))
	moduleDir := canonicalDir(dir)

	changedPaths := make(map[string]struct{})
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" {
			changedPaths[p] = struct{}{}
		}
	}

	// git status --porcelain -uall -z covers staged, unstaged, and untracked changes relative to HEAD.
	statusCmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "status", "--porcelain", "-uall", "-z")
	statusCmd.Dir = dir
	statusOut, statusErr := statusCmd.Output()
	if statusErr == nil {
		entries := bytes.Split(statusOut, []byte{0})
		for i := 0; i < len(entries); i++ {
			entry := entries[i]
			if len(entry) < 4 {
				continue
			}
			x, y := entry[0], entry[1]
			addPath(string(entry[3:]))
			if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
				i++
				if i < len(entries) && len(entries[i]) > 0 {
					addPath(string(entries[i]))
				}
			}
		}
	}

	// Also include files committed on the worktree branch since baseRef so agents that commit
	// before postHook runs still benefit from package-scoped `go test`.
	var commitDiffErr error
	cleanBase := strings.TrimSpace(baseRef)
	if cleanBase != "" && !strings.HasPrefix(cleanBase, "-") && !strings.ContainsAny(cleanBase, " \t\r\n\x00") {
		commitCmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "diff", "--name-only", "-z", cleanBase+"...HEAD", "--")
		commitCmd.Dir = dir
		var commitOut []byte
		commitOut, commitDiffErr = commitCmd.Output()
		if commitDiffErr == nil {
			for _, entry := range bytes.Split(commitOut, []byte{0}) {
				if len(entry) > 0 {
					addPath(string(entry))
				}
			}
		}
	}

	if statusErr != nil && (cleanBase == "" || commitDiffErr != nil) {
		return nil, false
	}
	if len(changedPaths) == 0 {
		return nil, false
	}

	pkgSet := make(map[string]struct{})
	for gitPath := range changedPaths {
		absPath := filepath.Join(repoRoot, filepath.FromSlash(gitPath))
		relPath, relErr := filepath.Rel(moduleDir, absPath)
		if relErr != nil || relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
			continue
		}
		base := filepath.Base(relPath)
		if base == "go.mod" || base == "go.sum" {
			return nil, false
		}
		if !strings.HasSuffix(base, ".go") {
			continue
		}
		pkgRelDir := filepath.Dir(relPath)
		pkgAbsDir := filepath.Join(moduleDir, pkgRelDir)
		if !dirHasGoFiles(pkgAbsDir) {
			continue
		}
		pkgSpec := "."
		if pkgRelDir != "." {
			pkgSpec = "./" + filepath.ToSlash(pkgRelDir)
		}
		pkgSet[pkgSpec] = struct{}{}
	}

	if len(pkgSet) == 0 {
		return nil, false
	}

	pkgs := make([]string, 0, len(pkgSet))
	for pkg := range pkgSet {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	return pkgs, true
}

func canonicalDir(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func dirHasGoFiles(absDir string) bool {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		if strings.HasSuffix(name, ".go") {
			return true
		}
	}
	return false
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
	// Windows: no separate process group; Stop kills the tree via taskkill /T.
	if runtime.GOOS != "windows" {
		procgroup.Configure(cmd)
	}
	cmd.Cancel = func() error {
		return procgroup.Stop(cmd)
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
	emit := func(line string, isStderr bool) {
		bufMu.Lock()
		outBuf.WriteString(line)
		outBuf.WriteByte('\n')
		bufMu.Unlock()
		if onLine != nil && strings.TrimSpace(line) != "" {
			onLine(line, isStderr)
		}
	}
	// Reads line by line and truncates over-long lines while still draining the pipe,
	// so a huge single-line output can never stall the hook until the idle timeout.
	readStream := func(r io.Reader, isStderr bool) {
		br := bufio.NewReaderSize(r, 64*1024)
		var line []byte
		truncated := false
		for {
			chunk, isPrefix, err := br.ReadLine()
			if len(chunk) > 0 {
				wd.Touch()
				if room := maxHookLineBytes - len(line); room >= len(chunk) {
					line = append(line, chunk...)
				} else {
					line = append(line, chunk[:max(room, 0)]...)
					truncated = true
				}
			}
			if err != nil {
				if len(line) > 0 {
					emit(hookLineString(line, truncated), isStderr)
				}
				return
			}
			if !isPrefix {
				emit(hookLineString(line, truncated), isStderr)
				line, truncated = line[:0], false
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

const maxHookLineBytes = 512 * 1024

func hookLineString(line []byte, truncated bool) string {
	if truncated {
		return string(line) + " …[Zeile gekürzt]"
	}
	return string(line)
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
