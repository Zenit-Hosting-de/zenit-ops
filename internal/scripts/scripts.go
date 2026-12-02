package scripts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	defaultRunTimeout = 2 * time.Minute
	maxOutputBytes    = 16 * 1024
	maxCaptureBytes   = 256 * 1024
	maxDescBytes      = 140
)

// ErrScriptNotFound is returned when RunByID is called with an unknown or non-discovered script ID.
var ErrScriptNotFound = errors.New("script not found")

// ProjectScript describes a safely auto-discovered executable project script.
type ProjectScript struct {
	ID          string `json:"id"`
	LayerID     string `json:"layerId"`
	LayerName   string `json:"layerName"`
	RepoPath    string `json:"repoPath"`
	Source      string `json:"source"` // "npm", "make", "go", "cargo", "python", "docker", "hook"
	Name        string `json:"name"`
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
}

// RunResult holds the captured outcome of running a discovered ProjectScript.
type RunResult struct {
	ScriptID    string  `json:"scriptId"`
	Name        string  `json:"name"`
	Command     string  `json:"command"`
	RepoPath    string  `json:"repoPath"`
	OK          bool    `json:"ok"`
	ExitCode    int     `json:"exitCode"`
	DurationSec float64 `json:"durationSec"`
	Output      string  `json:"output"`
}

type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
}

type layerTarget struct {
	layerID   string
	layerName string
	repoPath  string
	postHook  string
}

var (
	reMakeTarget    = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9_.-]*)\s*:(?:[^=]|$)`)
	reSafeNPMScript = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/-]*$`)
	reSafeEnvKey    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

var npmScriptPriority = map[string]int{
	"dev":       1,
	"start":     2,
	"build":     3,
	"test":      4,
	"lint":      5,
	"check":     6,
	"typecheck": 7,
	"format":    8,
}

// DiscoverWorkspace scans the workspace root or its configured layers and returns a
// deterministic list of safely executable project scripts with stable IDs (<layerId>:<source>:<name>).
func DiscoverWorkspace(ws config.Workspace) []ProjectScript {
	targets := resolveTargets(ws)
	out := make([]ProjectScript, 0, 12)
	seenID := make(map[string]bool)

	add := func(s ProjectScript) {
		if s.ID == "" || seenID[s.ID] {
			return
		}
		seenID[s.ID] = true
		out = append(out, s)
	}

	for _, t := range targets {
		repoPath := filepath.Clean(t.repoPath)
		if !dirExists(repoPath) {
			continue
		}

		// 1. Layer Post-Hook
		if hook := strings.TrimSpace(t.postHook); hook != "" {
			add(ProjectScript{
				ID:          scriptID(t.layerID, "hook", "post-hook"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "hook",
				Name:        "post-hook",
				Command:     hook,
				Description: "Konfigurierter Layer Post-Hook",
			})
		}

		// 2. Root package.json scripts
		discoverNPMScripts(t, repoPath, repoPath, "", add)

		// 3. Go module commands
		if fileExists(filepath.Join(repoPath, "go.mod")) {
			add(ProjectScript{
				ID:          scriptID(t.layerID, "go", "test"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "go",
				Name:        "test",
				Command:     "go test -race ./...",
				Description: "Go-Tests mit Race-Detector ausführen",
			})
			add(ProjectScript{
				ID:          scriptID(t.layerID, "go", "vet"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "go",
				Name:        "vet",
				Command:     "go vet ./...",
				Description: "Statische Go-Code-Prüfung (go vet)",
			})
			add(ProjectScript{
				ID:          scriptID(t.layerID, "go", "build"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "go",
				Name:        "build",
				Command:     "go build ./...",
				Description: "Alle Go-Pakete kompilieren",
			})
		}

		// 3b. Nested frontend/, web/, and apps/* package.json scripts (independent of go.mod)
		discoverNestedNPMScripts(t, repoPath, add)

		// 4. Makefile targets
		discoverMakeTargets(t, repoPath, add)

		// 5. Rust / Cargo
		if fileExists(filepath.Join(repoPath, "Cargo.toml")) {
			add(ProjectScript{
				ID:          scriptID(t.layerID, "cargo", "test"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "cargo",
				Name:        "test",
				Command:     "cargo test",
				Description: "Rust-Testsuite ausführen",
			})
			add(ProjectScript{
				ID:          scriptID(t.layerID, "cargo", "check"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "cargo",
				Name:        "check",
				Command:     "cargo check",
				Description: "Rust-Compiler-Check ausführen",
			})
		}

		// 6. Python (pytest + ruff with .venv / uv / poetry detection)
		discoverPythonScripts(t, repoPath, add)

		// 7. Docker Compose
		if hasComposeFile(repoPath) {
			add(ProjectScript{
				ID:          scriptID(t.layerID, "docker", "ps"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "docker",
				Name:        "ps",
				Command:     "docker compose ps",
				Description: "Laufende Docker-Compose-Container anzeigen",
			})
		}
	}

	return out
}

// RunByID looks up scriptID among the scripts discovered for ws and executes ONLY
// that verified script with a 2-minute timeout, process-group cleanup, safe .env loading,
// and bounded output capture truncated cleanly to the last 16KB.
func RunByID(ctx context.Context, ws config.Workspace, scriptID string) (RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id := strings.TrimSpace(scriptID)
	if id == "" {
		return RunResult{}, fmt.Errorf("%w: empty scriptId", ErrScriptNotFound)
	}

	var target ProjectScript
	found := false
	for _, s := range DiscoverWorkspace(ws) {
		if s.ID == id {
			target = s
			found = true
			break
		}
	}
	if !found {
		return RunResult{}, fmt.Errorf("%w: %s", ErrScriptNotFound, id)
	}

	// Enforce workspace blocked command policy if configured.
	if ws.Policy != nil {
		if err := config.CheckCommandAllowed(*ws.Policy, target.Command); err != nil {
			return RunResult{
				ScriptID: target.ID,
				Name:     target.Name,
				Command:  target.Command,
				RepoPath: target.RepoPath,
				OK:       false,
				ExitCode: 126,
				Output:   err.Error(),
			}, err
		}
	}

	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, defaultRunTimeout)
	defer cancel()

	cmd, err := buildCommand(runCtx, target)
	if err != nil {
		return RunResult{}, err
	}
	cmd.Dir = target.RepoPath
	cmd.Env = buildScriptEnv(target.RepoPath, ws.Path)
	configureProcGroup(cmd)
	cmd.Cancel = func() error {
		return killProcGroup(cmd)
	}
	cmd.WaitDelay = 2 * time.Second

	outBuf := newBoundedTailBuffer(maxCaptureBytes)
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf

	runErr := cmd.Run()
	rawOut, wasTruncated := outBuf.StringAndTruncated()
	output := truncateTailUTF8(strings.TrimSpace(rawOut), maxOutputBytes, wasTruncated)

	ok := runErr == nil
	exitCode := 0
	if runErr != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			exitCode = 124
			if output == "" {
				output = "Skript-Zeitlimit überschritten."
			} else {
				output += "\n[Skript-Zeitlimit überschritten]"
			}
		} else {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
				if output == "" {
					output = runErr.Error()
				}
			}
		}
	}

	return RunResult{
		ScriptID:    target.ID,
		Name:        target.Name,
		Command:     target.Command,
		RepoPath:    target.RepoPath,
		OK:          ok,
		ExitCode:    exitCode,
		DurationSec: roundSec(time.Since(start)),
		Output:      output,
	}, nil
}

func buildCommand(ctx context.Context, s ProjectScript) (*exec.Cmd, error) {
	switch s.Source {
	case "npm":
		parts := strings.Fields(s.Command)
		if len(parts) != 3 || parts[1] != "run" {
			return nil, fmt.Errorf("invalid package script command: %q", s.Command)
		}
		switch parts[0] {
		case "npm", "pnpm", "yarn", "bun":
		default:
			return nil, fmt.Errorf("unsupported package manager: %q", parts[0])
		}
		if !reSafeNPMScript.MatchString(parts[2]) {
			return nil, fmt.Errorf("unsafe npm script name: %q", parts[2])
		}
		return exec.CommandContext(ctx, parts[0], "run", parts[2]), nil

	case "make":
		if !reSafeNPMScript.MatchString(s.Name) || strings.HasPrefix(s.Name, "_") || strings.HasPrefix(s.Name, ".") {
			return nil, fmt.Errorf("unsafe make target: %q", s.Name)
		}
		return exec.CommandContext(ctx, "make", s.Name), nil

	case "go":
		parts := strings.Fields(s.Command)
		if len(parts) < 2 || parts[0] != "go" {
			return nil, fmt.Errorf("invalid go command: %q", s.Command)
		}
		return exec.CommandContext(ctx, parts[0], parts[1:]...), nil

	case "cargo":
		parts := strings.Fields(s.Command)
		if len(parts) < 2 || parts[0] != "cargo" {
			return nil, fmt.Errorf("invalid cargo command: %q", s.Command)
		}
		return exec.CommandContext(ctx, parts[0], parts[1:]...), nil

	case "python":
		parts := strings.Fields(s.Command)
		if !isAllowedPythonCommand(parts) {
			return nil, fmt.Errorf("invalid python command: %q", s.Command)
		}
		return exec.CommandContext(ctx, parts[0], parts[1:]...), nil

	case "docker":
		return exec.CommandContext(ctx, "docker", "compose", "ps"), nil

	case "hook":
		if runtime.GOOS == "windows" {
			return exec.CommandContext(ctx, "cmd", "/C", s.Command), nil
		}
		return exec.CommandContext(ctx, "sh", "-c", s.Command), nil

	default:
		return nil, fmt.Errorf("unsupported script source: %q", s.Source)
	}
}

func isAllowedPythonCommand(parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	if len(parts) == 1 {
		return isAllowedPythonBin(parts[0], "pytest")
	}
	if len(parts) == 3 && parts[1] == "check" && parts[2] == "." {
		return isAllowedPythonBin(parts[0], "ruff")
	}
	if (parts[0] == "uv" || parts[0] == "poetry") && len(parts) >= 3 && parts[1] == "run" {
		if len(parts) == 3 && parts[2] == "pytest" {
			return true
		}
		if len(parts) == 5 && parts[2] == "ruff" && parts[3] == "check" && parts[4] == "." {
			return true
		}
	}
	return false
}

func isAllowedPythonBin(bin, tool string) bool {
	norm := filepath.ToSlash(strings.TrimSpace(bin))
	switch norm {
	case tool,
		".venv/bin/" + tool,
		"venv/bin/" + tool,
		".venv/Scripts/" + tool + ".exe",
		"venv/Scripts/" + tool + ".exe":
		return true
	default:
		return false
	}
}

func detectNodePackageManager(dir, rootRepoPath string) string {
	checkDirs := []string{dir}
	if rootRepoPath != "" && filepath.Clean(rootRepoPath) != filepath.Clean(dir) {
		checkDirs = append(checkDirs, rootRepoPath)
	}
	for _, d := range checkDirs {
		if fileExists(filepath.Join(d, "bun.lock")) || fileExists(filepath.Join(d, "bun.lockb")) {
			return "bun"
		}
		if fileExists(filepath.Join(d, "pnpm-lock.yaml")) {
			return "pnpm"
		}
		if fileExists(filepath.Join(d, "yarn.lock")) {
			return "yarn"
		}
		if fileExists(filepath.Join(d, "package-lock.json")) {
			return "npm"
		}
	}
	return "npm"
}

func discoverNestedNPMScripts(t layerTarget, repoPath string, add func(ProjectScript)) {
	for _, sub := range []string{"frontend", "web"} {
		subDir := filepath.Join(repoPath, sub)
		if fileExists(filepath.Join(subDir, "package.json")) {
			discoverNPMScripts(t, subDir, repoPath, sub+":", add)
		}
	}

	appsDir := filepath.Join(repoPath, "apps")
	entries, err := os.ReadDir(appsDir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, ".") || n == "node_modules" {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		appDir := filepath.Join(appsDir, name)
		if fileExists(filepath.Join(appDir, "package.json")) {
			discoverNPMScripts(t, appDir, repoPath, "apps/"+name+":", add)
		}
	}
}

func discoverNPMScripts(t layerTarget, dir, rootRepoPath, namePrefix string, add func(ProjectScript)) {
	pkgPath := filepath.Join(dir, "package.json")
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return
	}
	var pkg packageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return
	}

	pm := detectNodePackageManager(dir, rootRepoPath)

	names := make([]string, 0, len(pkg.Scripts))
	for name, body := range pkg.Scripts {
		n := strings.TrimSpace(name)
		b := strings.TrimSpace(body)
		if n == "" || b == "" {
			continue
		}
		if !reSafeNPMScript.MatchString(n) {
			continue
		}
		if strings.Contains(strings.ToLower(b), "no test specified") {
			continue
		}
		names = append(names, n)
	}

	sort.Slice(names, func(i, j int) bool {
		pi := npmScriptPriority[names[i]]
		pj := npmScriptPriority[names[j]]
		if pi != pj {
			if pi == 0 {
				return false
			}
			if pj == 0 {
				return true
			}
			return pi < pj
		}
		return names[i] < names[j]
	})

	for _, name := range names {
		displayName := namePrefix + name
		add(ProjectScript{
			ID:          scriptID(t.layerID, "npm", displayName),
			LayerID:     t.layerID,
			LayerName:   t.layerName,
			RepoPath:    dir,
			Source:      "npm",
			Name:        displayName,
			Command:     pm + " run " + name,
			Description: clipDescription(pkg.Scripts[name]),
		})
	}
}

func discoverPythonScripts(t layerTarget, repoPath string, add func(ProjectScript)) {
	pyprojectRaw, pyprojectErr := os.ReadFile(filepath.Join(repoPath, "pyproject.toml"))
	pyprojectLower := strings.ToLower(string(pyprojectRaw))

	hasPyProject := pyprojectErr == nil
	hasRequirements := fileExists(filepath.Join(repoPath, "requirements.txt"))
	hasPytestIni := fileExists(filepath.Join(repoPath, "pytest.ini"))
	hasSetupPy := fileExists(filepath.Join(repoPath, "setup.py"))
	venvPytest := findPythonVenvTool(repoPath, "pytest")
	venvRuff := findPythonVenvTool(repoPath, "ruff")

	if hasPyProject || hasRequirements || hasPytestIni || hasSetupPy || venvPytest != "" {
		pytestCmd := formatPythonToolCommand(repoPath, pyprojectLower, "pytest", venvPytest, "")
		add(ProjectScript{
			ID:          scriptID(t.layerID, "python", "pytest"),
			LayerID:     t.layerID,
			LayerName:   t.layerName,
			RepoPath:    repoPath,
			Source:      "python",
			Name:        "pytest",
			Command:     pytestCmd,
			Description: "Python-Tests mit pytest ausführen",
		})
	}

	hasRuff := venvRuff != "" ||
		fileExists(filepath.Join(repoPath, "ruff.toml")) ||
		fileExists(filepath.Join(repoPath, ".ruff.toml")) ||
		strings.Contains(pyprojectLower, "[tool.ruff") ||
		strings.Contains(pyprojectLower, `"ruff"`) ||
		strings.Contains(pyprojectLower, `'ruff'`)
	if hasRuff {
		ruffCmd := formatPythonToolCommand(repoPath, pyprojectLower, "ruff", venvRuff, "check .")
		add(ProjectScript{
			ID:          scriptID(t.layerID, "python", "ruff"),
			LayerID:     t.layerID,
			LayerName:   t.layerName,
			RepoPath:    repoPath,
			Source:      "python",
			Name:        "ruff",
			Command:     ruffCmd,
			Description: "Python-Linting mit Ruff ausführen",
		})
	}
}

func findPythonVenvTool(repoPath, tool string) string {
	binSubdir := "bin"
	ext := ""
	if runtime.GOOS == "windows" {
		binSubdir = "Scripts"
		ext = ".exe"
	}
	for _, vd := range []string{".venv", "venv"} {
		rel := filepath.Join(vd, binSubdir, tool+ext)
		if fileExists(filepath.Join(repoPath, rel)) {
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

func formatPythonToolCommand(repoPath, pyprojectLower, tool, venvBin, extraArgs string) string {
	suffix := ""
	if extraArgs != "" {
		suffix = " " + extraArgs
	}
	if venvBin != "" {
		return venvBin + suffix
	}
	if fileExists(filepath.Join(repoPath, "uv.lock")) || strings.Contains(pyprojectLower, "[tool.uv]") {
		return "uv run " + tool + suffix
	}
	if fileExists(filepath.Join(repoPath, "poetry.lock")) || strings.Contains(pyprojectLower, "[tool.poetry]") {
		return "poetry run " + tool + suffix
	}
	return tool + suffix
}

func discoverMakeTargets(t layerTarget, repoPath string, add func(ProjectScript)) {
	makePath := ""
	for _, candidate := range []string{"Makefile", "makefile", "GNUmakefile"} {
		p := filepath.Join(repoPath, candidate)
		if fileExists(p) {
			makePath = p
			break
		}
	}
	if makePath == "" {
		return
	}

	f, err := os.Open(makePath)
	if err != nil {
		return
	}
	defer f.Close()

	seenTarget := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		m := reMakeTarget.FindStringSubmatch(line)
		if len(m) != 2 {
			continue
		}
		target := m[1]
		if target == "" || strings.HasPrefix(target, "_") || strings.HasPrefix(target, ".") || target == "PHONY" {
			continue
		}
		if seenTarget[target] {
			continue
		}
		seenTarget[target] = true

		desc := ""
		if idx := strings.Index(line, "##"); idx >= 0 {
			desc = clipDescription(line[idx+2:])
		}
		add(ProjectScript{
			ID:          scriptID(t.layerID, "make", target),
			LayerID:     t.layerID,
			LayerName:   t.layerName,
			RepoPath:    repoPath,
			Source:      "make",
			Name:        target,
			Command:     "make " + target,
			Description: desc,
		})
	}
}

func resolveTargets(ws config.Workspace) []layerTarget {
	if len(ws.Layers) == 0 {
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = filepath.Base(ws.Path)
		}
		if name == "" || name == "." || name == "/" {
			name = "Workspace"
		}
		return []layerTarget{
			{
				layerID:   "root",
				layerName: name,
				repoPath:  ws.Path,
			},
		}
	}

	targets := make([]layerTarget, 0, len(ws.Layers))
	for _, l := range ws.Layers {
		id := strings.TrimSpace(l.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = id
		}
		targets = append(targets, layerTarget{
			layerID:   id,
			layerName: name,
			repoPath:  resolveLayerPath(ws.Path, l.Path),
			postHook:  l.PostHook,
		})
	}
	return targets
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

func scriptID(layerID, source, name string) string {
	return fmt.Sprintf("%s:%s:%s", layerID, source, name)
}

func hasComposeFile(dir string) bool {
	for _, name := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if fileExists(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func clipDescription(s string) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if len(s) <= maxDescBytes {
		return s
	}
	end := maxDescBytes - 3
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "..."
}

func truncateTailUTF8(s string, maxBytes int, forcePrefix bool) string {
	if maxBytes <= 0 || (!forcePrefix && len(s) <= maxBytes) {
		return s
	}
	const prefix = "... (Ausgabe gekürzt, letzte ~16KB)\n"
	keep := maxBytes - len(prefix)
	if keep <= 0 {
		keep = maxBytes
	}
	if len(s) <= keep {
		return prefix + s
	}
	start := len(s) - keep
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return prefix + s[start:]
}

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}

// boundedTailBuffer keeps at most capBytes of the trailing bytes written to it,
// ensuring constant memory usage even if a runaway script floods stdout/stderr.
type boundedTailBuffer struct {
	mu        sync.Mutex
	buf       []byte
	capBytes  int
	truncated bool
}

func newBoundedTailBuffer(capBytes int) *boundedTailBuffer {
	if capBytes <= 0 {
		capBytes = maxCaptureBytes
	}
	return &boundedTailBuffer{capBytes: capBytes}
}

func (b *boundedTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	origLen := len(p)
	if origLen == 0 {
		return 0, nil
	}
	if origLen >= b.capBytes {
		b.buf = append(b.buf[:0], p[origLen-b.capBytes:]...)
		b.truncated = true
		return origLen, nil
	}

	total := len(b.buf) + origLen
	if total > b.capBytes {
		excess := total - b.capBytes
		copy(b.buf, b.buf[excess:])
		b.buf = b.buf[:len(b.buf)-excess]
		b.truncated = true
	}
	b.buf = append(b.buf, p...)
	return origLen, nil
}

func (b *boundedTailBuffer) StringAndTruncated() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf), b.truncated
}

// buildScriptEnv loads os.Environ() and overlays .env and .env.local from wsPath (fallback)
// and repoPath (higher precedence), deduplicating keys cleanly.
func buildScriptEnv(repoPath, wsPath string) []string {
	merged := make(map[string]string, 64)
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			merged[entry[:idx]] = entry[idx+1:]
		}
	}

	cleanAbs := func(p string) string {
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
		if abs, err := filepath.Abs(p); err == nil {
			return filepath.Clean(abs)
		}
		return filepath.Clean(p)
	}

	absRepo := cleanAbs(repoPath)
	absWS := cleanAbs(wsPath)

	loadDir := func(dir string) {
		if dir == "" || config.IsProtectedPath(dir) {
			return
		}
		for _, fname := range []string{".env", ".env.local"} {
			for _, kv := range parseScriptDotEnv(filepath.Join(dir, fname)) {
				merged[kv.key] = kv.val
			}
		}
	}

	if absWS != "" && absWS != absRepo {
		loadDir(absWS)
	}
	loadDir(absRepo)

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+merged[k])
	}
	return out
}

type envKV struct {
	key string
	val string
}

func parseScriptDotEnv(path string) []envKV {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(content, "\n")
	var out []envKV

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		}
		eqIdx := strings.IndexByte(trimmed, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eqIdx])
		if !reSafeEnvKey.MatchString(key) {
			continue
		}
		valRaw := strings.TrimLeft(trimmed[eqIdx+1:], " \t")
		var val string
		if len(valRaw) > 0 && (valRaw[0] == '"' || valRaw[0] == '\'') {
			quote := valRaw[0]
			var sb strings.Builder
			sb.WriteString(valRaw[1:])
			for {
				s := sb.String()
				if pos := findScriptClosingQuote(s, quote); pos >= 0 {
					val = s[:pos]
					if quote == '"' {
						val = unescapeScriptDoubleQuoted(val)
					}
					break
				}
				if i+1 >= len(lines) {
					val = s
					if quote == '"' {
						val = unescapeScriptDoubleQuoted(val)
					}
					break
				}
				i++
				sb.WriteByte('\n')
				sb.WriteString(lines[i])
			}
		} else {
			val = strings.TrimSpace(valRaw)
			for j := 0; j < len(val); j++ {
				if val[j] == '#' && j > 0 && (val[j-1] == ' ' || val[j-1] == '\t') {
					val = strings.TrimSpace(val[:j])
					break
				}
			}
		}
		if strings.ContainsRune(val, 0) {
			continue
		}
		out = append(out, envKV{key: key, val: val})
	}
	return out
}

func findScriptClosingQuote(s string, quote byte) int {
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '"' {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
		}
		if ch == quote {
			return i
		}
	}
	return -1
}

func unescapeScriptDoubleQuoted(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '"', '\\':
				sb.WriteByte(s[i])
			default:
				sb.WriteByte('\\')
				sb.WriteByte(s[i])
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}
