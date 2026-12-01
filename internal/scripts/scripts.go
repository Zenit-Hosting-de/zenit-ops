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
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	defaultRunTimeout = 2 * time.Minute
	maxOutputBytes    = 16 * 1024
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
		discoverNPMScripts(t, repoPath, "", add)

		// 3. Go module commands (and nested frontend/package.json for Go + Frontend repos)
		hasGoMod := fileExists(filepath.Join(repoPath, "go.mod"))
		if hasGoMod {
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

			frontendDir := filepath.Join(repoPath, "frontend")
			if fileExists(filepath.Join(frontendDir, "package.json")) {
				discoverNPMScripts(t, frontendDir, "frontend:", add)
			}
		}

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

		// 6. Python (pyproject.toml)
		if fileExists(filepath.Join(repoPath, "pyproject.toml")) {
			add(ProjectScript{
				ID:          scriptID(t.layerID, "python", "pytest"),
				LayerID:     t.layerID,
				LayerName:   t.layerName,
				RepoPath:    repoPath,
				Source:      "python",
				Name:        "pytest",
				Command:     "pytest",
				Description: "Python-Tests mit pytest ausführen",
			})
		}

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
// that verified script with a 2-minute timeout, capturing combined stdout/stderr
// truncated cleanly to the last 16KB.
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

	rawOut, runErr := cmd.CombinedOutput()
	output := truncateTailUTF8(strings.TrimSpace(string(rawOut)), maxOutputBytes)

	ok := runErr == nil
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			exitCode = 124
			if output == "" {
				output = "Skript-Zeitlimit (2 Minuten) überschritten."
			} else {
				output += "\n[Skript-Zeitlimit (2 Minuten) überschritten]"
			}
		} else {
			exitCode = 1
			if output == "" {
				output = runErr.Error()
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
		rawName := strings.TrimPrefix(s.Name, "frontend:")
		if !reSafeNPMScript.MatchString(rawName) {
			return nil, fmt.Errorf("unsafe npm script name: %q", rawName)
		}
		return exec.CommandContext(ctx, "npm", "run", rawName), nil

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
		return exec.CommandContext(ctx, "pytest"), nil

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

func discoverNPMScripts(t layerTarget, dir, namePrefix string, add func(ProjectScript)) {
	pkgPath := filepath.Join(dir, "package.json")
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return
	}
	var pkg packageJSON
	if err := json.Unmarshal(raw, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return
	}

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
			Command:     "npm run " + name,
			Description: clipDescription(pkg.Scripts[name]),
		})
	}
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

func truncateTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const prefix = "... (Ausgabe gekürzt, letzte ~16KB)\n"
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

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}
