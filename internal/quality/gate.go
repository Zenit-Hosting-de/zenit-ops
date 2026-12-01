package quality

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	defaultCheckTimeout = 3 * time.Minute
	maxConcurrentRepos  = 4
	maxOutputBytes      = 12 * 1024
)

// PlannedCheck describes a single build, lint, test, or hook command detected for a repo.
type PlannedCheck struct {
	Name    string `json:"name"`
	Command string `json:"command"`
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

// DetectChecks inspects repoPath (and an optional layer postHook) to determine the repository
// technology stack and the deduplicated list of quality commands to execute.
func DetectChecks(repoPath, postHook string) (string, []PlannedCheck) {
	checks := make([]PlannedCheck, 0, 6)
	seen := make(map[string]bool)
	addCheck := func(name, command string) {
		cmd := strings.TrimSpace(command)
		if cmd == "" {
			return
		}
		key := normalizeCommandKey(cmd)
		if seen[key] {
			return
		}
		seen[key] = true
		checks = append(checks, PlannedCheck{
			Name:    name,
			Command: cmd,
		})
	}

	if hook := strings.TrimSpace(postHook); hook != "" {
		addCheck("Layer Post-Hook", hook)
	}

	stacks := make([]string, 0, 3)
	addStack := func(s string) {
		for _, existing := range stacks {
			if existing == s {
				return
			}
		}
		stacks = append(stacks, s)
	}

	hasGoMod := fileExists(filepath.Join(repoPath, "go.mod"))
	if hasGoMod {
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
		detectNPMChecks(filepath.Join(repoPath, "package.json"), "", namePrefix, isAngular, addCheck)
	}

	// Nested frontend/package.json in Go + Frontend full-stack repos
	frontendDir := filepath.Join(repoPath, "frontend")
	frontendPkg := filepath.Join(frontendDir, "package.json")
	if hasGoMod && fileExists(frontendPkg) {
		isAngular := fileExists(filepath.Join(frontendDir, "angular.json"))
		stackLabel := "Node/TS"
		if isAngular {
			stackLabel = "Angular"
		}
		addStack(stackLabel)
		detectNPMChecks(frontendPkg, "frontend", "Frontend", isAngular, addCheck)
	}

	if fileExists(filepath.Join(repoPath, "Cargo.toml")) {
		addStack("Rust")
		addCheck("Cargo Test", "cargo test")
	}

	if fileExists(filepath.Join(repoPath, "pyproject.toml")) || fileExists(filepath.Join(repoPath, "pytest.ini")) {
		addStack("Python")
		addCheck("Pytest", "pytest")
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

func detectNPMChecks(pkgPath, subdir, namePrefix string, isAngular bool, addCheck func(name, command string)) {
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return
	}
	var pkg packageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return
	}

	wrap := func(cmd string) string {
		if subdir == "" {
			return cmd
		}
		return fmt.Sprintf("cd %s && %s", subdir, cmd)
	}

	if strings.TrimSpace(pkg.Scripts["build"]) != "" {
		addCheck(namePrefix+" Build", wrap("npm run build"))
	}
	if strings.TrimSpace(pkg.Scripts["lint"]) != "" {
		addCheck(namePrefix+" Lint", wrap("npm run lint"))
	}
	if testScript := strings.TrimSpace(pkg.Scripts["test"]); testScript != "" {
		lower := strings.ToLower(testScript)
		if !strings.Contains(lower, "no test specified") {
			if isAngular || strings.Contains(lower, "ng test") {
				addCheck(namePrefix+" Test", wrap("npm test -- --watch=false"))
			} else {
				addCheck(namePrefix+" Test", wrap("npm run test"))
			}
		}
	}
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
// layer if layerFilter is specified), running distinct repositories in parallel (up to 4) while
// executing checks within the same repository sequentially. The latest report is persisted
// atomically to <dataDir>/quality/<workspaceID>.json.
func RunWorkspace(ctx context.Context, dataDir string, ws config.Workspace, layerFilter string) (*Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	targets, err := resolveTargets(ws, layerFilter)
	if err != nil {
		return nil, err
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
				stack, planned := DetectChecks(g.repoPath, t.postHook)
				for _, pc := range planned {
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

	rep := &Report{
		ID:            newID("qrep"),
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		Passed:        failedCount == 0,
		TotalChecks:   len(allChecks),
		PassedChecks:  passedCount,
		FailedChecks:  failedCount,
		DurationSec:   roundSec(time.Since(start)),
		CreatedAt:     time.Now().UTC(),
		Checks:        allChecks,
	}

	if strings.TrimSpace(dataDir) != "" && strings.TrimSpace(ws.ID) != "" {
		if err := saveReport(dataDir, rep); err != nil {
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

func runSingleCheck(ctx context.Context, target layerTarget, stack string, pc PlannedCheck) CheckResult {
	start := time.Now()
	checkCtx, cancel := context.WithTimeout(ctx, defaultCheckTimeout)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(checkCtx, "cmd", "/C", pc.Command)
	} else {
		cmd = exec.CommandContext(checkCtx, "sh", "-c", pc.Command)
	}
	cmd.Dir = target.repoPath

	rawOut, err := cmd.CombinedOutput()
	out := truncateTailUTF8(strings.TrimSpace(string(rawOut)), maxOutputBytes)

	passed := err == nil
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else if errors.Is(checkCtx.Err(), context.DeadlineExceeded) {
			exitCode = 124
			if out == "" {
				out = "Quality-Check Zeitlimit überschritten (Timeout)."
			} else {
				out += "\n[Quality-Check Zeitlimit überschritten]"
			}
		} else {
			exitCode = 1
			if out == "" {
				out = err.Error()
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

func saveReport(dataDir string, rep *Report) error {
	targetPath, ok := reportPath(dataDir, rep.WorkspaceID)
	if !ok {
		return errors.New("invalid dataDir or workspaceID")
	}
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".quality-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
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

func resolveLayerPath(wsPath, layerPath string) string {
	p := strings.TrimSpace(layerPath)
	if p == "" {
		return wsPath
	}
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(wsPath, p))
}

func truncateTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const prefix = "... (Ausgabe gekürzt, letzte ~12KB)\n"
	keep := maxBytes - len(prefix)
	if keep <= 0 {
		keep = maxBytes
	}
	start := len(s) - keep
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return prefix + s[start:]
}

func normalizeCommandKey(cmd string) string {
	return strings.Join(strings.Fields(cmd), " ")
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
