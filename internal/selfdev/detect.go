package selfdev

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
)

const (
	zenitOpsModulePath     = "github.com/Zenit-Hosting-de/zenit-ops"
	defaultDevBackendPort  = 3334
	defaultDevFrontendPort = 4200
	defaultProdPort        = 3333
	defaultDevBackendURL   = "http://127.0.0.1:3334/api/health"
	defaultDevFrontendURL  = "http://127.0.0.1:4200"
)

var requiredHarnessFiles = []string{
	".agent/AGENTS.md",
	".agent/quality.json",
	".agent/services.json",
	".agent/browser-scenarios.json",
	".agent/mcp.json",
	".agent/rules/01-zenit-ui-tokens.md",
	".agent/rules/02-self-improvement-loop.md",
	".agent/agents/self-improver.md",
}

// IsZenitOpsRepo returns true when repoPath is a valid Zenit Ops source checkout:
// go.mod declares module github.com/Zenit-Hosting-de/zenit-ops AND cmd/zenit-ops/main.go
// + frontend/package.json both exist.
func IsZenitOpsRepo(repoPath string) bool {
	root := strings.TrimSpace(repoPath)
	if root == "" || !dirExists(root) {
		return false
	}
	if !fileExists(filepath.Join(root, "cmd", "zenit-ops", "main.go")) {
		return false
	}
	if !fileExists(filepath.Join(root, "frontend", "package.json")) {
		return false
	}

	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(strings.TrimSpace(scanner.Text()))
		if len(fields) >= 2 && fields[0] == "module" {
			return fields[1] == zenitOpsModulePath
		}
	}
	return false
}

// ResolveTargetBinary determines the install target path, its .prev backup path,
// and whether a .prev backup currently exists on disk.
// Resolution order:
//  1. explicit path (validated against config.IsProtectedPath)
//  2. exec.LookPath("zenit-ops") (ignoring ephemeral temp/go-build paths)
//  3. os.Executable() (ignoring ephemeral temp/go-build/test binaries)
//  4. fallback ~/.local/bin/zenit-ops (or zenit-ops.exe on Windows)
func ResolveTargetBinary(explicit string) (target, backup string, hasBackup bool) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		resolved, err := validateExplicitTarget(trimmed)
		if err != nil {
			return "", "", false
		}
		backup = resolved + ".prev"
		return resolved, backup, fileExists(backup)
	}

	if looked, err := exec.LookPath(binaryName()); err == nil && strings.TrimSpace(looked) != "" {
		cand := resolvePathBestEffort(looked)
		if !isEphemeralExecutable(cand) && !isProtectedTargetPath(cand) {
			backup = cand + ".prev"
			return cand, backup, fileExists(backup)
		}
	}

	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		cand := resolvePathBestEffort(exe)
		if looksLikeZenitOpsBinary(cand) && !isEphemeralExecutable(cand) && !isProtectedTargetPath(cand) {
			backup = cand + ".prev"
			return cand, backup, fileExists(backup)
		}
	}

	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		home = "."
	}
	fallback := filepath.Join(home, ".local", "bin", binaryName())
	if abs, absErr := filepath.Abs(fallback); absErr == nil {
		fallback = abs
	}
	backup = fallback + ".prev"
	return fallback, backup, fileExists(backup)
}

func validateExplicitTarget(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	expanded := expandUserHome(trimmed)
	absPath, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("invalid target binary path: %w", err)
	}
	if isProtectedTargetPath(absPath) {
		return "", config.ErrProtectedPath
	}
	if info, statErr := os.Stat(absPath); statErr == nil && info.IsDir() {
		return "", fmt.Errorf("target binary path %q is a directory", absPath)
	}
	return absPath, nil
}

func isProtectedTargetPath(path string) bool {
	if config.IsProtectedPath(path) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil && config.IsProtectedPath(resolved) {
		return true
	}
	if parentResolved, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		if config.IsProtectedPath(filepath.Join(parentResolved, filepath.Base(path))) {
			return true
		}
	}
	return false
}

func binaryName() string {
	return "zenit-ops" + exeSuffix()
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func expandUserHome(p string) string {
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) || p == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			rest := strings.TrimPrefix(p, "~")
			rest = strings.TrimLeft(rest, `/\`)
			if rest == "" {
				return home
			}
			return filepath.Join(home, rest)
		}
	}
	return p
}

func resolvePathBestEffort(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil && resolved != "" {
		p = resolved
	}
	if abs, err := filepath.Abs(p); err == nil && abs != "" {
		return abs
	}
	return filepath.Clean(p)
}

func looksLikeZenitOpsBinary(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return base == "zenit-ops" || base == "zenit-ops.exe"
}

func isEphemeralExecutable(path string) bool {
	if strings.TrimSpace(path) == "" {
		return true
	}
	slash := strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
	base := strings.ToLower(filepath.Base(slash))
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe") {
		return true
	}
	if strings.Contains(slash, "/go-build") || strings.Contains(slash, "/tmp/") || strings.HasPrefix(slash, "/tmp/") {
		return true
	}
	if tmpDir := strings.TrimSpace(os.TempDir()); tmpDir != "" {
		tmpSlash := strings.ToLower(filepath.ToSlash(filepath.Clean(tmpDir)))
		if tmpSlash != "" && tmpSlash != "/" && (slash == tmpSlash || strings.HasPrefix(slash, tmpSlash+"/")) {
			return true
		}
	}
	return false
}

// Detect inspects the repository, .agent/ harness, local toolchain, isolated dev stack,
// and production daemon status concurrently with bounded timeouts.
func Detect(ctx context.Context, opts DetectOptions) Status {
	if ctx == nil {
		ctx = context.Background()
	}

	repoPath := strings.TrimSpace(opts.RepoPath)
	if repoPath == "" && opts.Workspace != nil {
		repoPath = strings.TrimSpace(opts.Workspace.Path)
	}
	if repoPath != "" {
		if abs, err := filepath.Abs(expandUserHome(repoPath)); err == nil {
			repoPath = abs
		}
	}

	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}

	prodPort := opts.ProdPort
	if prodPort <= 0 {
		prodPort = defaultProdPort
	}

	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		if def, err := config.DefaultDataDir(); err == nil {
			dataDir = def
		}
	}

	runningExe, _ := os.Executable()
	targetBin, backupBin, hasBackup := ResolveTargetBinary(opts.TargetBinary)

	isRepo := IsZenitOpsRepo(repoPath)
	missingHarness := inspectHarnessFiles(repoPath)

	st := Status{
		IsZenitOpsRepo:      isRepo,
		RepoPath:            repoPath,
		CurrentVersion:      ver,
		ChangedFiles:        []string{},
		TargetBinary:        targetBin,
		BackupBinary:        backupBin,
		HasBackup:           hasBackup,
		RunningExecutable:   runningExe,
		HarnessReady:        isRepo && len(missingHarness) == 0,
		MissingHarnessFiles: missingHarness,
		RecentRuns:          []Run{},
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	// 1. Git state
	if repoPath != "" && dirExists(repoPath) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			branch, commit, dirty, changed := inspectGitState(gitCtx, repoPath)
			mu.Lock()
			st.GitBranch = branch
			st.GitCommit = commit
			st.GitDirty = dirty
			st.ChangedFiles = changed
			mu.Unlock()
		}()
	}

	// 2. Local toolchain (go, node, npm, node_modules, chrome)
	wg.Add(1)
	go func() {
		defer wg.Done()
		tcCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		tc := inspectToolchain(tcCtx, repoPath)
		mu.Lock()
		st.Toolchain = tc
		mu.Unlock()
	}()

	// 3. Isolated DevStack (:3334 + :4200)
	wg.Add(1)
	go func() {
		defer wg.Done()
		dsCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ds := inspectDevStack(dsCtx, opts.DevStack, opts.Workspace)
		mu.Lock()
		st.DevStack = ds
		mu.Unlock()
	}()

	// 4. Production daemon (:3333 or configured ProdPort)
	wg.Add(1)
	go func() {
		defer wg.Done()
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ps := inspectProdStatus(pCtx, dataDir, prodPort)
		mu.Lock()
		st.Prod = ps
		mu.Unlock()
	}()

	wg.Wait()
	return st
}

func inspectHarnessFiles(repoPath string) []string {
	missing := make([]string, 0)
	if strings.TrimSpace(repoPath) == "" {
		return append(missing, requiredHarnessFiles...)
	}
	for _, rel := range requiredHarnessFiles {
		full := filepath.Join(repoPath, filepath.FromSlash(rel))
		if !fileExists(full) {
			missing = append(missing, rel)
		}
	}
	return missing
}

func inspectGitState(ctx context.Context, repoPath string) (branch, commit string, dirty bool, changed []string) {
	changed = []string{}
	if _, err := exec.LookPath("git"); err != nil {
		return "", "", false, changed
	}

	if out, err := runQuickCommand(ctx, repoPath, "git", "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		branch = firstLine(out)
	}
	if out, err := runQuickCommand(ctx, repoPath, "git", "rev-parse", "--short", "HEAD"); err == nil {
		commit = firstLine(out)
	}
	if out, err := runQuickCommand(ctx, repoPath, "git", "status", "--porcelain"); err == nil {
		lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
		for _, raw := range lines {
			if len(raw) < 3 {
				continue
			}
			file := strings.TrimSpace(raw[3:])
			if file == "" {
				continue
			}
			// Handle rename entries ("old -> new").
			if idx := strings.Index(file, " -> "); idx >= 0 {
				file = strings.TrimSpace(file[idx+4:])
			}
			file = strings.Trim(file, `"`)
			changed = append(changed, file)
			if len(changed) >= 200 {
				break
			}
		}
		dirty = len(changed) > 0
	}
	return branch, commit, dirty, changed
}

func inspectToolchain(ctx context.Context, repoPath string) ToolchainStatus {
	tc := ToolchainStatus{}
	if repoPath != "" {
		tc.HasNodeModules = dirExists(filepath.Join(repoPath, "frontend", "node_modules"))
	}

	chromePath := browser.FindBrowserBinary()
	tc.ChromePath = chromePath
	tc.HasChrome = chromePath != ""

	var wg sync.WaitGroup
	var mu sync.Mutex

	probeTool := func(name string, args []string, assign func(found bool, ver string)) {
		defer wg.Done()
		bin, err := resolveCommandBinary(name)
		if err != nil {
			mu.Lock()
			assign(false, "")
			mu.Unlock()
			return
		}
		out, _ := runQuickCommand(ctx, "", bin, args...)
		mu.Lock()
		assign(true, firstLine(out))
		mu.Unlock()
	}

	wg.Add(3)
	go probeTool("go", []string{"version"}, func(found bool, ver string) {
		tc.GoFound = found
		tc.GoVersion = ver
	})
	go probeTool("node", []string{"--version"}, func(found bool, ver string) {
		tc.NodeFound = found
		tc.NodeVersion = ver
	})
	go probeTool("npm", []string{"--version"}, func(found bool, ver string) {
		tc.NpmFound = found
		tc.NpmVersion = ver
	})
	wg.Wait()

	return tc
}

func inspectDevStack(ctx context.Context, mgr *devstack.Manager, ws *config.Workspace) DevStackStatus {
	st := DevStackStatus{
		BackendURL:  defaultDevBackendURL,
		FrontendURL: defaultDevFrontendURL,
	}

	backendPort := defaultDevBackendPort
	frontendPort := defaultDevFrontendPort

	if mgr != nil && ws != nil {
		snap := mgr.Snapshot(*ws)
		for _, svc := range snap.Services {
			isBackend := svc.Spec.ID == "zenit-dev-backend" || svc.Spec.Port == defaultDevBackendPort
			isFrontend := svc.Spec.ID == "zenit-dev-frontend" || svc.Spec.Port == defaultDevFrontendPort
			running := svc.Status == "running" || svc.Status == "healthy" || svc.Status == "starting"
			if isBackend {
				if svc.Spec.Port > 0 {
					backendPort = svc.Spec.Port
				}
				if u := strings.TrimSpace(svc.Spec.HealthURL); u != "" {
					st.BackendURL = u
				}
				st.BackendRunning = running || svc.PortInUse
				st.BackendHealthy = svc.HealthOK || svc.Status == "healthy"
			}
			if isFrontend {
				if svc.Spec.Port > 0 {
					frontendPort = svc.Spec.Port
				}
				if u := strings.TrimSpace(svc.Spec.HealthURL); u != "" {
					st.FrontendURL = u
				}
				st.FrontendRunning = running || svc.PortInUse
				st.FrontendHealthy = svc.HealthOK || svc.Status == "healthy"
			}
		}
	}

	// Probe live ports and health URLs directly so externally started dev stacks
	// (e.g. ./scripts/self-dev.sh) are also accurately reflected.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if !st.BackendRunning {
			st.BackendRunning = devstack.ProbePort(backendPort, 250*time.Millisecond)
		}
		if st.BackendRunning && !st.BackendHealthy {
			probeCtx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
			ok, _ := devstack.ProbeHealthURL(probeCtx, st.BackendURL)
			cancel()
			st.BackendHealthy = ok
		}
	}()
	go func() {
		defer wg.Done()
		if !st.FrontendRunning {
			st.FrontendRunning = devstack.ProbePort(frontendPort, 250*time.Millisecond)
		}
		if st.FrontendRunning && !st.FrontendHealthy {
			probeCtx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
			ok, _ := devstack.ProbeHealthURL(probeCtx, st.FrontendURL)
			cancel()
			st.FrontendHealthy = ok
		}
	}()
	wg.Wait()

	return st
}

func inspectProdStatus(ctx context.Context, dataDir string, port int) ProdStatus {
	ds := daemon.GetStatus(dataDir, port)
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/api/health", port)
	probeCtx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	healthy, _ := devstack.ProbeHealthURL(probeCtx, healthURL)
	cancel()

	mode := strings.TrimSpace(ds.Mode)
	running := ds.Running || healthy
	if running && mode == "" {
		mode = "external"
	}

	return ProdStatus{
		Running: running,
		Healthy: healthy,
		Port:    port,
		PID:     ds.PID,
		Mode:    mode,
	}
}

func runQuickCommand(ctx context.Context, dir, binary string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = nil
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func resolveCommandBinary(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("empty command name")
	}
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(trimmed)
		if lower == "npm" || lower == "npx" {
			if p, err := exec.LookPath(trimmed + ".cmd"); err == nil {
				return p, nil
			}
		}
	}
	return exec.LookPath(trimmed)
}

func firstLine(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n")
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}
