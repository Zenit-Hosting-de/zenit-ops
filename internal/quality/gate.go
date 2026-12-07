package quality

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/procgroup"
)

const (
	defaultCheckTimeout = 3 * time.Minute
	minCheckTimeoutSec  = 10
	maxCheckTimeoutSec  = 600
	maxConcurrentRepos  = 8
	maxOutputBytes      = 12 * 1024
	maxHistoryEntries   = 20
)

var (
	checkTimeout = defaultCheckTimeout
	historyMu    sync.Mutex
)

// PlannedCheck describes a single build, lint, test, or hook command detected for a repo.
type PlannedCheck struct {
	Name       string `json:"name"`
	Command    string `json:"command"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
}

// CustomQualityConfig is loaded from <repoPath>/.agent/quality.json to merge or override
// auto-detected quality checks.
type CustomQualityConfig struct {
	Mode     string         `json:"mode,omitempty"`     // "merge" (default) or "override"
	Override bool           `json:"override,omitempty"` // shorthand for mode="override"
	Stack    string         `json:"stack,omitempty"`
	Checks   []PlannedCheck `json:"checks"`
}

// CheckResult holds the execution result of one quality gate check.
type CheckResult struct {
	ID          string  `json:"id"`
	LayerID     string  `json:"layerId"`
	LayerName   string  `json:"layerName"`
	RepoPath    string  `json:"repoPath"`
	Stack       string  `json:"stack"`
	Name        string  `json:"name"`
	Command     string  `json:"command"`
	Passed      bool    `json:"passed"`
	ExitCode    int     `json:"exitCode"`
	DurationSec float64 `json:"durationSec"`
	Output      string  `json:"output"`
}

// Report aggregates all quality gate checks executed for a workspace.
type Report struct {
	ID            string        `json:"id"`
	WorkspaceID   string        `json:"workspaceId"`
	WorkspaceName string        `json:"workspaceName"`
	Passed        bool          `json:"passed"`
	Canceled      bool          `json:"canceled,omitempty"`
	Error         string        `json:"error,omitempty"`
	TotalChecks   int           `json:"totalChecks"`
	PassedChecks  int           `json:"passedChecks"`
	FailedChecks  int           `json:"failedChecks"`
	DurationSec   float64       `json:"durationSec"`
	CreatedAt     time.Time     `json:"createdAt"`
	Checks        []CheckResult `json:"checks"`
}

type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
}

// DetectChecks inspects repoPath (and an optional layer postHook or .agent/quality.json)
// to determine the repository technology stack and the deduplicated list of quality commands to execute.
func DetectChecks(repoPath, postHook string) (string, []PlannedCheck) {
	checks := make([]PlannedCheck, 0, 6)
	seen := make(map[string]bool)
	addCheckWithTimeout := func(name, command string, timeoutSec int) {
		cmd := strings.TrimSpace(command)
		if cmd == "" {
			return
		}
		key := normalizeCommandKey(cmd)
		if seen[key] {
			return
		}
		seen[key] = true
		label := strings.TrimSpace(name)
		if label == "" {
			label = "Custom Check"
		}
		checks = append(checks, PlannedCheck{
			Name:       label,
			Command:    cmd,
			TimeoutSec: clampCheckTimeoutSec(timeoutSec),
		})
	}
	addCheck := func(name, command string) {
		addCheckWithTimeout(name, command, 0)
	}

	if hook := strings.TrimSpace(postHook); hook != "" {
		addCheck("Layer Post-Hook", hook)
	}

	customCfg, hasCustomCfg := loadCustomQualityConfig(repoPath)
	if hasCustomCfg && customCfg.isOverride() {
		for _, c := range customCfg.Checks {
			addCheckWithTimeout(c.Name, c.Command, c.TimeoutSec)
		}
		stack := strings.TrimSpace(customCfg.Stack)
		if stack == "" {
			if len(checks) > 0 {
				stack = "Custom"
			} else {
				stack = "Unknown"
			}
		}
		return stack, checks
	}

	stacks := make([]string, 0, 4)
	addStack := func(s string) {
		for _, existing := range stacks {
			if existing == s {
				return
			}
		}
		stacks = append(stacks, s)
	}

	if fileExists(filepath.Join(repoPath, "go.mod")) {
		addStack("Go")
		addCheck("Go Vet", "go vet ./...")
		addCheck("Go Test", "go test ./...")
	}

	// Root package.json (Node/TS or Angular)
	if fileExists(filepath.Join(repoPath, "package.json")) {
		isAngular := fileExists(filepath.Join(repoPath, "angular.json"))
		stackLabel := "Node/TS"
		namePrefix := "Node"
		if isAngular {
			stackLabel = "Angular"
			namePrefix = "Angular"
		}
		addStack(stackLabel)
		detectJSChecks(repoPath, repoPath, "", namePrefix, isAngular, addCheck)
	}

	// Scan nested frontend/, web/, and apps/* subdirectories even when go.mod is absent.
	for _, nested := range discoverNestedJSDirs(repoPath) {
		isAngular := fileExists(filepath.Join(nested.absDir, "angular.json"))
		stackLabel := "Node/TS"
		if isAngular {
			stackLabel = "Angular"
		}
		addStack(stackLabel)
		detectJSChecks(repoPath, nested.absDir, nested.relSlash, nested.namePrefix, isAngular, addCheck)
	}

	if fileExists(filepath.Join(repoPath, "Cargo.toml")) {
		addStack("Rust")
		addCheck("Cargo Test", "cargo test")
	}

	if detectPythonChecks(repoPath, addCheck) {
		addStack("Python")
	}

	// Merge custom checks from .agent/quality.json when present (mode != override).
	if hasCustomCfg {
		for _, c := range customCfg.Checks {
			addCheckWithTimeout(c.Name, c.Command, c.TimeoutSec)
		}
		if len(stacks) == 0 && strings.TrimSpace(customCfg.Stack) != "" {
			addStack(strings.TrimSpace(customCfg.Stack))
		}
	}

	stack := strings.Join(stacks, " + ")
	if stack == "" {
		if len(checks) > 0 {
			stack = "Custom"
		} else {
			stack = "Unknown"
		}
	}
	return stack, checks
}

func (c CustomQualityConfig) isOverride() bool {
	if c.Override {
		return true
	}
	mode := strings.ToLower(strings.TrimSpace(c.Mode))
	return mode == "override" || mode == "replace"
}

func loadCustomQualityConfig(repoPath string) (CustomQualityConfig, bool) {
	cfgPath := filepath.Join(repoPath, ".agent", "quality.json")
	raw, err := readRepoFile(cfgPath)
	if err != nil {
		return CustomQualityConfig{}, false
	}
	var cfg CustomQualityConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return CustomQualityConfig{}, false
	}
	return cfg, true
}

type nestedJSDir struct {
	absDir     string
	relSlash   string
	namePrefix string
}

func discoverNestedJSDirs(repoPath string) []nestedJSDir {
	out := make([]nestedJSDir, 0, 4)
	for _, fixed := range []struct {
		dir    string
		prefix string
	}{
		{dir: "frontend", prefix: "Frontend"},
		{dir: "web", prefix: "Web"},
	} {
		absDir := filepath.Join(repoPath, fixed.dir)
		if fileExists(filepath.Join(absDir, "package.json")) {
			out = append(out, nestedJSDir{
				absDir:     absDir,
				relSlash:   fixed.dir,
				namePrefix: fixed.prefix,
			})
		}
	}

	appsDir := filepath.Join(repoPath, "apps")
	if entries, err := os.ReadDir(appsDir); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			absDir := filepath.Join(appsDir, name)
			if fileExists(filepath.Join(absDir, "package.json")) {
				out = append(out, nestedJSDir{
					absDir:     absDir,
					relSlash:   "apps/" + name,
					namePrefix: "App (" + name + ")",
				})
			}
		}
	}
	return out
}

func detectJSPackageManager(repoPath, pkgDir string) string {
	dirsToCheck := []string{pkgDir}
	if filepath.Clean(pkgDir) != filepath.Clean(repoPath) {
		dirsToCheck = append(dirsToCheck, repoPath)
	}
	for _, dir := range dirsToCheck {
		switch {
		case fileExists(filepath.Join(dir, "pnpm-lock.yaml")):
			return "pnpm"
		case fileExists(filepath.Join(dir, "yarn.lock")):
			return "yarn"
		case fileExists(filepath.Join(dir, "bun.lockb")) || fileExists(filepath.Join(dir, "bun.lock")):
			return "bun"
		case fileExists(filepath.Join(dir, "package-lock.json")):
			return "npm"
		}
	}
	return "npm"
}

func detectJSChecks(repoPath, pkgDir, subdir, namePrefix string, isAngular bool, addCheck func(name, command string)) {
	pkgPath := filepath.Join(pkgDir, "package.json")
	raw, err := readRepoFile(pkgPath)
	if err != nil {
		return
	}
	var pkg packageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return
	}

	pm := detectJSPackageManager(repoPath, pkgDir)
	wrap := func(cmd string) string {
		if subdir == "" {
			return cmd
		}
		return fmt.Sprintf("cd %s && %s", subdir, cmd)
	}

	if strings.TrimSpace(pkg.Scripts["build"]) != "" {
		addCheck(namePrefix+" Build", wrap(pm+" run build"))
	}
	if strings.TrimSpace(pkg.Scripts["lint"]) != "" {
		addCheck(namePrefix+" Lint", wrap(pm+" run lint"))
	}
	if testScript := strings.TrimSpace(pkg.Scripts["test"]); testScript != "" {
		lower := strings.ToLower(testScript)
		if !strings.Contains(lower, "no test specified") {
			if isAngular || strings.Contains(lower, "ng test") {
				switch pm {
				case "yarn":
					addCheck(namePrefix+" Test", wrap("yarn test --watch=false"))
				case "bun":
					addCheck(namePrefix+" Test", wrap("bun run test -- --watch=false"))
				default:
					addCheck(namePrefix+" Test", wrap(pm+" test -- --watch=false"))
				}
			} else {
				addCheck(namePrefix+" Test", wrap(pm+" run test"))
			}
		}
	}
}

func detectPythonChecks(repoPath string, addCheck func(name, command string)) bool {
	pyprojectPath := filepath.Join(repoPath, "pyproject.toml")
	hasPyproject := fileExists(pyprojectPath)
	hasPytestIni := fileExists(filepath.Join(repoPath, "pytest.ini"))
	hasUVLock := fileExists(filepath.Join(repoPath, "uv.lock"))
	hasPoetryLock := fileExists(filepath.Join(repoPath, "poetry.lock"))
	hasRuffToml := fileExists(filepath.Join(repoPath, "ruff.toml")) || fileExists(filepath.Join(repoPath, ".ruff.toml"))

	venvPytest := findVenvBinary(repoPath, "pytest")
	venvRuff := findVenvBinary(repoPath, "ruff")

	if !hasPyproject && !hasPytestIni && !hasUVLock && !hasPoetryLock && !hasRuffToml && venvPytest == "" && venvRuff == "" {
		return false
	}

	pyprojectText := ""
	if hasPyproject {
		if raw, err := readRepoFile(pyprojectPath); err == nil {
			pyprojectText = strings.ToLower(string(raw))
		}
	}

	useUV := hasUVLock || strings.Contains(pyprojectText, "[tool.uv]")
	usePoetry := hasPoetryLock || strings.Contains(pyprojectText, "[tool.poetry]")
	hasRuffConfig := hasRuffToml || strings.Contains(pyprojectText, "[tool.ruff]") || venvRuff != ""

	if hasRuffConfig {
		switch {
		case venvRuff != "":
			addCheck("Ruff Lint", venvRuff+" check .")
		case useUV:
			addCheck("Ruff Lint", "uv run ruff check .")
		case usePoetry:
			addCheck("Ruff Lint", "poetry run ruff check .")
		default:
			addCheck("Ruff Lint", "ruff check .")
		}
	}

	if hasPyproject || hasPytestIni || hasUVLock || hasPoetryLock || venvPytest != "" {
		switch {
		case venvPytest != "":
			addCheck("Pytest", venvPytest)
		case useUV:
			addCheck("Pytest", "uv run pytest")
		case usePoetry:
			addCheck("Pytest", "poetry run pytest")
		default:
			addCheck("Pytest", "pytest")
		}
	}
	return true
}

func findVenvBinary(repoPath, tool string) string {
	candidates := []string{
		filepath.Join(".venv", "bin", tool),
		filepath.Join("venv", "bin", tool),
		filepath.Join(".venv", "Scripts", tool+".exe"),
		filepath.Join("venv", "Scripts", tool+".exe"),
	}
	for _, rel := range candidates {
		if fileExists(filepath.Join(repoPath, rel)) {
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

type layerTarget struct {
	layerID   string
	layerName string
	repoPath  string
	postHook  string
}

type repoGroup struct {
	repoPath string
	targets  []layerTarget
}

// RunWorkspace detects and runs quality checks across the workspace's target layers (or a single
// layer if layerFilter is specified), running distinct repositories in parallel (up to 8) while
// executing checks within the same repository sequentially. The latest report is persisted
// atomically to <dataDir>/quality/<workspaceID>.json and appended to rolling quality history.
func RunWorkspace(ctx context.Context, dataDir string, ws config.Workspace, layerFilter string) (*Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	targets, err := resolveTargets(ws, layerFilter)
	if err != nil {
		return nil, err
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return &Report{
			ID:            newID("qrep"),
			WorkspaceID:   ws.ID,
			WorkspaceName: ws.Name,
			Passed:        false,
			Canceled:      true,
			Error:         ctxErr.Error(),
			DurationSec:   roundSec(time.Since(start)),
			CreatedAt:     time.Now().UTC(),
			Checks:        []CheckResult{},
		}, ctxErr
	}

	// Group targets by distinct repository path while preserving layer ordering.
	groups := make([]repoGroup, 0, len(targets))
	groupIdxByRepo := make(map[string]int, len(targets))
	for _, t := range targets {
		cleanRepo := filepath.Clean(t.repoPath)
		if idx, ok := groupIdxByRepo[cleanRepo]; ok {
			groups[idx].targets = append(groups[idx].targets, t)
		} else {
			groupIdxByRepo[cleanRepo] = len(groups)
			groups = append(groups, repoGroup{
				repoPath: cleanRepo,
				targets:  []layerTarget{t},
			})
		}
	}

	groupResults := make([][]CheckResult, len(groups))
	sem := make(chan struct{}, maxConcurrentRepos)
	var wg sync.WaitGroup

	for i, grp := range groups {
		wg.Add(1)
		go func(idx int, g repoGroup) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			seenRepoCmd := make(map[string]bool)
			var results []CheckResult
			for _, t := range g.targets {
				if ctx.Err() != nil {
					break
				}
				stack, planned := DetectChecks(g.repoPath, t.postHook)
				for _, pc := range planned {
					if ctx.Err() != nil {
						break
					}
					key := normalizeCommandKey(pc.Command)
					if seenRepoCmd[key] {
						continue
					}
					seenRepoCmd[key] = true
					res := runSingleCheck(ctx, t, stack, pc)
					results = append(results, res)
				}
			}
			groupResults[idx] = results
		}(i, grp)
	}
	wg.Wait()

	allChecks := make([]CheckResult, 0)
	passedCount := 0
	failedCount := 0
	for _, gr := range groupResults {
		for _, c := range gr {
			allChecks = append(allChecks, c)
			if c.Passed {
				passedCount++
			} else {
				failedCount++
			}
		}
	}

	ctxErr := ctx.Err()
	rep := &Report{
		ID:            newID("qrep"),
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Passed:        failedCount == 0 && ctxErr == nil,
		Canceled:      ctxErr != nil,
		TotalChecks:   len(allChecks),
		PassedChecks:  passedCount,
		FailedChecks:  failedCount,
		DurationSec:   roundSec(time.Since(start)),
		CreatedAt:     time.Now().UTC(),
		Checks:        allChecks,
	}
	if ctxErr != nil {
		rep.Error = ctxErr.Error()
		return rep, ctxErr
	}

	if strings.TrimSpace(dataDir) != "" && strings.TrimSpace(ws.ID) != "" {
		if err := SaveReport(dataDir, rep); err != nil {
			return rep, fmt.Errorf("persist quality report: %w", err)
		}
	}
	return rep, nil
}

// LoadLatest loads the most recently persisted quality report for workspaceID.
func LoadLatest(dataDir, workspaceID string) (*Report, bool) {
	path, ok := reportPath(dataDir, workspaceID)
	if !ok {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, false
	}
	if rep.Checks == nil {
		rep.Checks = []CheckResult{}
	}
	return &rep, true
}

// LoadHistory loads the rolling quality report history (up to 20 compact summaries)
// persisted at <dataDir>/quality/<wsID>_history.json.
func LoadHistory(dataDir, wsID string) ([]Report, error) {
	path, ok := historyPath(dataDir, wsID)
	if !ok {
		return nil, errors.New("invalid dataDir or workspaceID")
	}

	historyMu.Lock()
	defer historyMu.Unlock()

	return loadHistoryLocked(path)
}

func loadHistoryLocked(path string) ([]Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Report{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []Report{}, nil
	}
	var history []Report
	if err := json.Unmarshal(raw, &history); err != nil {
		return nil, err
	}
	if history == nil {
		history = []Report{}
	}
	return history, nil
}

// BuildAutofixPrompt finds the requested failed check (or the first failed check if checkID is empty)
// and builds a focused German AI-Autofix prompt with repository, command, exit code, and output details.
func BuildAutofixPrompt(rep *Report, checkID string) (CheckResult, string, bool) {
	if rep == nil || len(rep.Checks) == 0 {
		return CheckResult{}, "", false
	}
	targetID := strings.TrimSpace(checkID)
	var failed CheckResult
	found := false
	for _, c := range rep.Checks {
		if c.Passed {
			continue
		}
		if targetID == "" || c.ID == targetID {
			failed = c
			found = true
			break
		}
	}
	if !found {
		return CheckResult{}, "", false
	}

	output := strings.TrimSpace(failed.Output)
	if output == "" {
		output = "(keine Ausgabe erfasst)"
	}

	prompt := fmt.Sprintf(`Quality-Gate Autofix: Fehlgeschlagenen Check beheben

Check-Details:
- Workspace: %s
- Layer: %s (%s)
- Repository: %s
- Stack: %s
- Check: %s
- Fehlgeschlagener Befehl: %s
- Exit-Code: %d

Compiler- / Test-Ausgabe:
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die genaue Root-Cause des Fehlers anhand der Ausgabe und des betroffenen Codes (keine Symptome kaschieren, keine Tests oder Checks deaktivieren).
2. Behebe die Ursache sauber, minimal-invasiv und konsistent zum bestehenden Code-Stil im Repository %s.
3. Führe exakt den fehlgeschlagenen Befehl (%s) im Repository erneut aus, um zu verifizieren, dass der Check mit Exit-Code 0 besteht.
4. Fasse Root-Cause, geänderte Dateien und das Verifizierungsergebnis kurz zusammen.`,
		fallbackString(rep.WorkspaceName, rep.WorkspaceID),
		fallbackString(failed.LayerName, failed.LayerID),
		failed.LayerID,
		failed.RepoPath,
		fallbackString(failed.Stack, "Unknown"),
		failed.Name,
		failed.Command,
		failed.ExitCode,
		output,
		failed.RepoPath,
		failed.Command,
	)

	return failed, prompt, true
}

func resolveTargets(ws config.Workspace, layerFilter string) ([]layerTarget, error) {
	filter := strings.TrimSpace(layerFilter)
	if len(ws.Layers) == 0 {
		if filter != "" && filter != "root" {
			return nil, fmt.Errorf("layer %q not found", filter)
		}
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = "Workspace"
		}
		return []layerTarget{
			{
				layerID:   "root",
				layerName: name,
				repoPath:  ws.Path,
			},
		}, nil
	}

	targets := make([]layerTarget, 0, len(ws.Layers))
	for _, l := range ws.Layers {
		if filter != "" && l.ID != filter {
			continue
		}
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = l.ID
		}
		targets = append(targets, layerTarget{
			layerID:   l.ID,
			layerName: name,
			repoPath:  resolveLayerPath(ws.Path, l.Path),
			postHook:  l.PostHook,
		})
	}
	if filter != "" && len(targets) == 0 {
		return nil, fmt.Errorf("layer %q not found", filter)
	}
	return targets, nil
}

func clampCheckTimeoutSec(sec int) int {
	if sec <= 0 {
		return 0
	}
	if sec < minCheckTimeoutSec {
		return minCheckTimeoutSec
	}
	if sec > maxCheckTimeoutSec {
		return maxCheckTimeoutSec
	}
	return sec
}

func resolveCheckTimeout(timeoutSec int) time.Duration {
	if clamped := clampCheckTimeoutSec(timeoutSec); clamped > 0 {
		return time.Duration(clamped) * time.Second
	}
	return checkTimeout
}

func runSingleCheck(ctx context.Context, target layerTarget, stack string, pc PlannedCheck) CheckResult {
	start := time.Now()
	checkCtx, cancel := context.WithTimeout(ctx, resolveCheckTimeout(pc.TimeoutSec))
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(checkCtx, "cmd", "/C", pc.Command)
	} else {
		cmd = exec.CommandContext(checkCtx, "sh", "-c", pc.Command)
	}
	cmd.Dir = target.repoPath
	cmd.Env = withEnvVar(os.Environ(), "CI", "true")
	procgroup.Configure(cmd)
	cmd.Cancel = func() error { return procgroup.Kill(cmd) }
	cmd.WaitDelay = 2 * time.Second

	outBuf := NewHeadTailBuffer(maxOutputBytes/3, maxOutputBytes*2/3-MarkerRoom)
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf
	err := cmd.Run()
	reapLeftoverGroup(cmd)
	// Exit 0 with a background child still holding stdout: the exit code decides the gate.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	out := strings.TrimSpace(outBuf.String())

	passed := err == nil
	exitCode := 0
	if err != nil {
		if errors.Is(checkCtx.Err(), context.DeadlineExceeded) {
			exitCode = 124
			if out == "" {
				out = "Quality-Check Zeitlimit überschritten (Timeout)."
			} else {
				out += "\n[Quality-Check Zeitlimit überschritten]"
			}
		} else if errors.Is(ctx.Err(), context.Canceled) {
			exitCode = 130
			if out == "" {
				out = "Quality-Check abgebrochen."
			} else {
				out += "\n[Quality-Check abgebrochen]"
			}
		} else {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
				if out == "" {
					out = err.Error()
				}
			}
		}
	}

	return CheckResult{
		ID:          newID("chk"),
		LayerID:     target.layerID,
		LayerName:   target.layerName,
		RepoPath:    target.repoPath,
		Stack:       stack,
		Name:        pc.Name,
		Command:     pc.Command,
		Passed:      passed,
		ExitCode:    exitCode,
		DurationSec: roundSec(time.Since(start)),
		Output:      out,
	}
}

// reapLeftoverGroup kills children a finished command left running in its process group.
// Unix only: the group id stays reserved while members live, whereas Windows taskkill by
// PID could hit an unrelated process that reused the exited leader's PID.
func reapLeftoverGroup(cmd *exec.Cmd) {
	if runtime.GOOS != "windows" {
		_ = procgroup.Kill(cmd)
	}
}

func withEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+val)
}

// SaveReport atomically persists rep as the latest report at <dataDir>/quality/<wsID>.json
// and appends a compact summary entry to rolling history at <dataDir>/quality/<wsID>_history.json
// (keeping the most recent 20 entries).
func SaveReport(dataDir string, rep *Report) error {
	if rep == nil {
		return errors.New("report is nil")
	}
	targetPath, ok := reportPath(dataDir, rep.WorkspaceID)
	if !ok {
		return errors.New("invalid dataDir or workspaceID")
	}
	histPath, ok := historyPath(dataDir, rep.WorkspaceID)
	if !ok {
		return errors.New("invalid dataDir or workspaceID")
	}

	historyMu.Lock()
	defer historyMu.Unlock()

	if err := writeAtomicJSON(targetPath, rep); err != nil {
		return err
	}

	history, err := loadHistoryLocked(histPath)
	if err != nil {
		// Recover cleanly if an existing history file is corrupted by starting fresh.
		history = []Report{}
	}
	history = append(history, compactReportSummary(rep))
	if len(history) > maxHistoryEntries {
		history = append([]Report(nil), history[len(history)-maxHistoryEntries:]...)
	}
	return writeAtomicJSON(histPath, history)
}

func compactReportSummary(rep *Report) Report {
	return Report{
		ID:            rep.ID,
		WorkspaceID:   rep.WorkspaceID,
		WorkspaceName: rep.WorkspaceName,
		Passed:        rep.Passed,
		Canceled:      rep.Canceled,
		Error:         rep.Error,
		TotalChecks:   rep.TotalChecks,
		PassedChecks:  rep.PassedChecks,
		FailedChecks:  rep.FailedChecks,
		DurationSec:   rep.DurationSec,
		CreatedAt:     rep.CreatedAt,
	}
}

func writeAtomicJSON(targetPath string, v any) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(targetPath, raw, 0o600)
}

func reportPath(dataDir, workspaceID string) (string, bool) {
	dd := strings.TrimSpace(dataDir)
	wsID := strings.TrimSpace(workspaceID)
	if dd == "" || wsID == "" {
		return "", false
	}
	if strings.Contains(wsID, "/") || strings.Contains(wsID, `\`) || strings.Contains(wsID, "..") {
		return "", false
	}
	return filepath.Join(dd, "quality", wsID+".json"), true
}

func historyPath(dataDir, workspaceID string) (string, bool) {
	dd := strings.TrimSpace(dataDir)
	wsID := strings.TrimSpace(workspaceID)
	if dd == "" || wsID == "" {
		return "", false
	}
	if strings.Contains(wsID, "/") || strings.Contains(wsID, `\`) || strings.Contains(wsID, "..") {
		return "", false
	}
	return filepath.Join(dd, "quality", wsID+"_history.json"), true
}

func resolveLayerPath(wsPath, layerPath string) string {
	p := strings.TrimSpace(layerPath)
	if p == "" {
		return wsPath
	}
	p = config.ExpandHome(p)
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(wsPath, p))
}

func normalizeCommandKey(cmd string) string {
	return strings.Join(strings.Fields(cmd), " ")
}

// maxRepoFileBytes caps how much of one repo-controlled config file is read.
const maxRepoFileBytes = 1 << 20

// readRepoFile reads at most maxRepoFileBytes of a regular file: a repo symlink to
// /dev/zero or a FIFO would otherwise exhaust daemon memory or block forever.
func readRepoFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxRepoFileBytes))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}

func fallbackString(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return val
	}
	return fallback
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
