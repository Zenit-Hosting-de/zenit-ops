package doctor

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

const (
	CategoryToolchain  = "toolchain"
	CategoryAICLI      = "ai-cli"
	CategoryDaemon     = "daemon"
	CategoryWorkspaces = "workspaces"
	CategoryForge      = "forge"

	StatusPass = "pass"
	StatusWarn = "warn"
	StatusFail = "fail"

	defaultCheckTimeout = 2 * time.Second
	defaultDaemonPort   = 3333
)

// Check represents a single system health diagnostic item.
type Check struct {
	ID       string `json:"id"`
	Category string `json:"category"` // "toolchain" | "ai-cli" | "daemon" | "workspaces" | "forge"
	Name     string `json:"name"`
	Status   string `json:"status"` // "pass" | "warn" | "fail"
	Detail   string `json:"detail"`
	FixHint  string `json:"fixHint,omitempty"`
	Version  string `json:"version,omitempty"`
}

// Summary aggregates pass/warn/fail counts across all checks.
type Summary struct {
	Pass int `json:"pass"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
}

// Report is the complete structured result returned by Run.
type Report struct {
	OK        bool      `json:"ok"`
	CheckedAt time.Time `json:"checkedAt"`
	Summary   Summary   `json:"summary"`
	Checks    []Check   `json:"checks"`
}

// Options allows callers and tests to customize doctor diagnostics.
type Options struct {
	DataDir      string
	Store        *config.Store
	Port         int
	LookPath     func(file string) (string, error)
	RunCmd       func(ctx context.Context, name string, args ...string) (string, error)
	CheckHTTP    func(ctx context.Context, url string) error
	CheckTimeout time.Duration
}

// Run executes all system health checks (toolchain, AI CLIs, Forge CLI, daemon, workspaces)
// using fast per-check timeouts and parallel execution.
func Run(ctx context.Context, dataDir string, store *config.Store) Report {
	return RunWithOptions(ctx, Options{
		DataDir: dataDir,
		Store:   store,
	})
}

// RunWithOptions executes system health checks with customizable lookup, command execution, and HTTP probing.
func RunWithOptions(ctx context.Context, opts Options) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := opts.CheckTimeout
	if timeout <= 0 {
		timeout = defaultCheckTimeout
	}

	lookPath := opts.LookPath
	customLookPath := lookPath != nil
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	customRunCmd := opts.RunCmd != nil
	runCmd := opts.RunCmd
	if runCmd == nil {
		runCmd = defaultRunCmd
	}

	checkHTTP := opts.CheckHTTP
	if checkHTTP == nil {
		checkHTTP = defaultCheckHTTP
	}

	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		if def, err := config.DefaultDataDir(); err == nil {
			dataDir = def
		}
	}

	// Pre-allocate slots per section so concurrent execution preserves deterministic check order.
	toolchainChecks := make([]Check, 6)
	aiChecks := make([]Check, 4)
	var forgeCheck Check
	var daemonChecks []Check
	var wsChecks []Check

	var wg sync.WaitGroup

	// 1. Toolchain checks (git, go, node, npm, docker, chrome/chromium)
	type binarySpec struct {
		slot        int
		id          string
		name        string
		binary      string
		versionArgs []string
		required    bool
		fixHint     string
	}
	toolchainSpecs := []binarySpec{
		{
			slot:        0,
			id:          "toolchain-git",
			name:        "Git",
			binary:      "git",
			versionArgs: []string{"--version"},
			required:    true,
			fixHint:     "Git installieren (z.B. `sudo apt install git`, `brew install git` oder `winget install Git.Git`) — erforderlich für Git-Status, Worktrees & Hooks.",
		},
		{
			slot:        1,
			id:          "toolchain-go",
			name:        "Go",
			binary:      "go",
			versionArgs: []string{"version"},
			fixHint:     "Go installieren (https://go.dev/dl/) für Go-Builds, Tests und Quality-Gates.",
		},
		{
			slot:        2,
			id:          "toolchain-node",
			name:        "Node.js",
			binary:      "node",
			versionArgs: []string{"--version"},
			fixHint:     "Node.js (LTS) installieren (https://nodejs.org/) für Frontend-Builds und MCP-Server.",
		},
		{
			slot:        3,
			id:          "toolchain-npm",
			name:        "npm",
			binary:      "npm",
			versionArgs: []string{"--version"},
			fixHint:     "npm wird zusammen mit Node.js installiert — erforderlich für Frontend-Paketverwaltung.",
		},
		{
			slot:        4,
			id:          "toolchain-docker",
			name:        "Docker",
			binary:      "docker",
			versionArgs: []string{"--version"},
			fixHint:     "Docker installieren (https://docs.docker.com/get-docker/), um Container & Compose-Stacks in Zenit Ops zu verwalten.",
		},
	}

	for _, spec := range toolchainSpecs {
		spec := spec
		wg.Add(1)
		go func() {
			defer wg.Done()
			toolchainChecks[spec.slot] = runBinaryCheck(
				ctx, timeout, CategoryToolchain, spec.id, spec.name, spec.binary,
				spec.versionArgs, spec.required, spec.fixHint,
				lookPath, runCmd, customRunCmd,
			)
		}()
	}

	// Chrome / Chromium optional browser check
	wg.Add(1)
	go func() {
		defer wg.Done()
		toolchainChecks[5] = runBrowserCheck(ctx, timeout, lookPath, runCmd, customLookPath, customRunCmd)
	}()

	// 2. AI CLI checks (claude, codex, gemini, agy)
	type aiSpec struct {
		slot    int
		id      string
		name    string
		binary  string
		fixHint string
	}
	aiSpecs := []aiSpec{
		{slot: 0, id: "ai-claude", name: "Claude Code CLI", binary: "claude", fixHint: "Claude Code installieren (`npm install -g @anthropic-ai/claude-code`) für Claude-Agenten."},
		{slot: 1, id: "ai-codex", name: "OpenAI Codex CLI", binary: "codex", fixHint: "OpenAI Codex CLI installieren (`npm install -g @openai/codex`) für Codex-Agenten."},
		{slot: 2, id: "ai-gemini", name: "Gemini CLI", binary: "gemini", fixHint: "Gemini CLI installieren (`npm install -g @google/gemini-cli`) für Gemini-Agenten."},
		{slot: 3, id: "ai-agy", name: "Antigravity CLI", binary: "agy", fixHint: "Antigravity CLI (`agy`) installieren für Antigravity-Agenten."},
	}
	for _, spec := range aiSpecs {
		spec := spec
		wg.Add(1)
		go func() {
			defer wg.Done()
			aiChecks[spec.slot] = runBinaryCheck(
				ctx, timeout, CategoryAICLI, spec.id, spec.name, spec.binary,
				[]string{"--version"}, false, spec.fixHint,
				lookPath, runCmd, customRunCmd,
			)
		}()
	}

	// 3. Forge CLI check (gh + auth status)
	wg.Add(1)
	go func() {
		defer wg.Done()
		forgeCheck = runForgeGHCheck(ctx, timeout, lookPath, runCmd, customRunCmd)
	}()

	// 4. Daemon status & reachability check
	wg.Add(1)
	go func() {
		defer wg.Done()
		daemonChecks = runDaemonChecks(ctx, timeout, dataDir, opts.Port, checkHTTP)
	}()

	// 5. Registered workspace & layer path checks
	if opts.Store != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wsChecks = runWorkspaceChecks(opts.Store)
		}()
	}

	wg.Wait()

	// Evaluate AI CLI aggregate rule: pass if at least 1 found, fail if none found.
	foundAICount := 0
	for _, c := range aiChecks {
		if c.Status == StatusPass {
			foundAICount++
		}
	}

	checks := make([]Check, 0, len(toolchainChecks)+len(aiChecks)+1+1+len(daemonChecks)+len(wsChecks))
	checks = append(checks, toolchainChecks...)
	if foundAICount == 0 {
		checks = append(checks, Check{
			ID:       "ai-cli-availability",
			Category: CategoryAICLI,
			Name:     "AI-CLI Verfügbarkeit",
			Status:   StatusFail,
			Detail:   "Keine AI-CLI (claude, codex, gemini, agy) im PATH gefunden",
			FixHint:  "Keine AI-CLI (agy, claude, codex, gemini) im PATH gefunden — installiere mindestens eine Coding-Agent-CLI oder konfiguriere eine Custom-CLI in den Zenit Ops Einstellungen.",
		})
	}
	checks = append(checks, aiChecks...)
	checks = append(checks, forgeCheck)
	checks = append(checks, daemonChecks...)
	checks = append(checks, wsChecks...)

	var summary Summary
	for _, c := range checks {
		switch c.Status {
		case StatusPass:
			summary.Pass++
		case StatusWarn:
			summary.Warn++
		case StatusFail:
			summary.Fail++
		}
	}

	return Report{
		OK:        summary.Fail == 0,
		CheckedAt: time.Now().UTC(),
		Summary:   summary,
		Checks:    checks,
	}
}

func runBinaryCheck(
	ctx context.Context,
	timeout time.Duration,
	category, id, name, binary string,
	versionArgs []string,
	required bool,
	fixHint string,
	lookPath func(string) (string, error),
	runCmd func(context.Context, string, ...string) (string, error),
	customRunCmd bool,
) Check {
	path, err := lookPath(binary)
	if err != nil || strings.TrimSpace(path) == "" {
		status := StatusWarn
		if required {
			status = StatusFail
		}
		return Check{
			ID:       id,
			Category: category,
			Name:     name,
			Status:   status,
			Detail:   fmt.Sprintf("%s nicht im PATH gefunden", binary),
			FixHint:  fixHint,
		}
	}

	version := ""
	if len(versionArgs) > 0 && canExecuteBinary(path, customRunCmd) {
		cmdCtx, cancel := context.WithTimeout(ctx, timeout)
		out, cmdErr := runCmd(cmdCtx, path, versionArgs...)
		cancel()
		if cmdErr == nil {
			version = firstNonEmptyLine(out)
		}
	}

	return Check{
		ID:       id,
		Category: category,
		Name:     name,
		Status:   StatusPass,
		Detail:   path,
		Version:  version,
	}
}

func runBrowserCheck(
	ctx context.Context,
	timeout time.Duration,
	lookPath func(string) (string, error),
	runCmd func(context.Context, string, ...string) (string, error),
	customLookPath bool,
	customRunCmd bool,
) Check {
	candidates := []string{"google-chrome", "chromium", "chromium-browser", "chrome", "microsoft-edge", "msedge", "brave-browser"}
	foundPath := ""
	for _, bin := range candidates {
		if p, err := lookPath(bin); err == nil && strings.TrimSpace(p) != "" {
			foundPath = p
			break
		}
	}

	if foundPath == "" && !customLookPath {
		for _, abs := range platformBrowserPaths() {
			if info, err := os.Stat(abs); err == nil && !info.IsDir() {
				foundPath = abs
				break
			}
		}
	}

	if foundPath == "" {
		return Check{
			ID:       "toolchain-chrome",
			Category: CategoryToolchain,
			Name:     "Chrome / Chromium",
			Status:   StatusWarn,
			Detail:   "Kein Chromium-kompatibler Browser im PATH gefunden (optional)",
			FixHint:  "Chrome oder Chromium installieren für Headless-Browser-QA, Lighthouse-Audits und Desktop-App-Modus.",
		}
	}

	version := ""
	if canExecuteBinary(foundPath, customRunCmd) {
		cmdCtx, cancel := context.WithTimeout(ctx, timeout)
		out, err := runCmd(cmdCtx, foundPath, "--version")
		cancel()
		if err == nil {
			version = firstNonEmptyLine(out)
		}
	}

	return Check{
		ID:       "toolchain-chrome",
		Category: CategoryToolchain,
		Name:     "Chrome / Chromium",
		Status:   StatusPass,
		Detail:   foundPath,
		Version:  version,
	}
}

func platformBrowserPaths() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "windows":
		return []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		}
	default:
		return nil
	}
}

func runForgeGHCheck(
	ctx context.Context,
	timeout time.Duration,
	lookPath func(string) (string, error),
	runCmd func(context.Context, string, ...string) (string, error),
	customRunCmd bool,
) Check {
	path, err := lookPath("gh")
	if err != nil || strings.TrimSpace(path) == "" {
		return Check{
			ID:       "forge-gh",
			Category: CategoryForge,
			Name:     "GitHub CLI (gh)",
			Status:   StatusWarn,
			Detail:   "gh nicht im PATH gefunden",
			FixHint:  "GitHub CLI (`gh`) installieren (https://cli.github.com/) und mit `gh auth login` anmelden für PRs, Issues & CI-Status.",
		}
	}

	version := ""
	if canExecuteBinary(path, customRunCmd) {
		vCtx, vCancel := context.WithTimeout(ctx, timeout)
		if out, vErr := runCmd(vCtx, path, "--version"); vErr == nil {
			version = firstNonEmptyLine(out)
		}
		vCancel()

		authCtx, authCancel := context.WithTimeout(ctx, timeout)
		_, authErr := runCmd(authCtx, path, "auth", "status")
		authCancel()
		if authErr != nil {
			return Check{
				ID:       "forge-gh",
				Category: CategoryForge,
				Name:     "GitHub CLI (gh)",
				Status:   StatusWarn,
				Detail:   fmt.Sprintf("%s (nicht angemeldet)", path),
				FixHint:  "Mit `gh auth login` bei GitHub anmelden für PRs, Issues & CI-Status.",
				Version:  version,
			}
		}
		return Check{
			ID:       "forge-gh",
			Category: CategoryForge,
			Name:     "GitHub CLI (gh)",
			Status:   StatusPass,
			Detail:   fmt.Sprintf("%s (authentifiziert)", path),
			Version:  version,
		}
	}

	return Check{
		ID:       "forge-gh",
		Category: CategoryForge,
		Name:     "GitHub CLI (gh)",
		Status:   StatusPass,
		Detail:   path,
		Version:  version,
	}
}

func runDaemonChecks(
	ctx context.Context,
	timeout time.Duration,
	dataDir string,
	portOverride int,
	checkHTTP func(ctx context.Context, url string) error,
) []Check {
	meta, metaErr := daemon.ReadMetadata(dataDir)
	port := portOverride
	if port <= 0 && metaErr == nil && meta.Port > 0 {
		port = meta.Port
	}
	if port <= 0 {
		port = defaultDaemonPort
	}

	host := "127.0.0.1"
	if metaErr == nil {
		if h := strings.TrimSpace(meta.Host); h != "" && h != "0.0.0.0" && h != "::" && h != "[::]" {
			host = h
		}
	}
	baseURL := fmt.Sprintf("http://%s:%d", host, port)
	st := daemon.GetStatus(dataDir, port)

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	httpErr := checkHTTP(probeCtx, baseURL+"/api/health")
	cancel()
	reachable := httpErr == nil

	var daemonCheck Check
	switch {
	case st.Running && reachable:
		daemonCheck = Check{
			ID:       "daemon-status",
			Category: CategoryDaemon,
			Name:     "Zenit Ops Daemon",
			Status:   StatusPass,
			Detail:   fmt.Sprintf("läuft (PID %d, Modus: %s, URL: %s — erreichbar)", st.PID, st.Mode, baseURL),
		}
	case st.Running && !reachable:
		daemonCheck = Check{
			ID:       "daemon-status",
			Category: CategoryDaemon,
			Name:     "Zenit Ops Daemon",
			Status:   StatusWarn,
			Detail:   fmt.Sprintf("Prozess läuft (PID %d, Modus: %s), aber %s ist nicht erreichbar (%v)", st.PID, st.Mode, baseURL, httpErr),
			FixHint:  "Prüfe die Daemon-Logs mit `zenit-ops daemon logs` oder starte neu mit `zenit-ops daemon restart`.",
		}
	case !st.Running && reachable:
		daemonCheck = Check{
			ID:       "daemon-status",
			Category: CategoryDaemon,
			Name:     "Zenit Ops Daemon",
			Status:   StatusPass,
			Detail:   fmt.Sprintf("erreichbar unter %s", baseURL),
		}
	default:
		detail := fmt.Sprintf("gestoppt (erwartete URL: %s)", baseURL)
		if metaErr == nil && meta.PID > 0 {
			detail = fmt.Sprintf("gestoppt (verwaiste PID %d, erwartete URL: %s)", meta.PID, baseURL)
		}
		daemonCheck = Check{
			ID:       "daemon-status",
			Category: CategoryDaemon,
			Name:     "Zenit Ops Daemon",
			Status:   StatusWarn,
			Detail:   detail,
			FixHint:  "Starte den Hintergrund-Daemon mit `zenit-ops daemon start` (oder `zenit-ops --daemon`).",
		}
	}

	dataDirCheck := Check{
		ID:       "daemon-datadir",
		Category: CategoryDaemon,
		Name:     "Datenverzeichnis",
		Status:   StatusPass,
		Detail:   dataDir,
	}
	if info, err := os.Stat(dataDir); err != nil || !info.IsDir() {
		dataDirCheck.Status = StatusWarn
		dataDirCheck.Detail = fmt.Sprintf("%s (noch nicht angelegt — wird beim Start erstellt)", dataDir)
	}

	return []Check{daemonCheck, dataDirCheck}
}

func runWorkspaceChecks(store *config.Store) []Check {
	workspaces := store.ListWorkspaces()
	if len(workspaces) == 0 {
		return []Check{
			{
				ID:       "workspaces-registered",
				Category: CategoryWorkspaces,
				Name:     "Workspaces",
				Status:   StatusWarn,
				Detail:   "Keine Workspaces registriert",
				FixHint:  "Registriere ein Repository mit `zenit-ops quickstart` oder über die Web-UI.",
			},
		}
	}

	checks := make([]Check, 0, len(workspaces))
	for _, ws := range workspaces {
		wsMissing := !isExistingDir(ws.Path)
		var layerIssues []Check

		for _, layer := range ws.Layers {
			exact := resolveExactLayerPath(ws.Path, layer.Path)
			if isExistingDir(exact) {
				continue
			}
			layerName := strings.TrimSpace(layer.Name)
			if layerName == "" {
				layerName = layer.ID
			}
			healed := config.ResolveLayerPath(ws.Path, layer.Path, layer.Role)
			if healed != exact && isExistingDir(healed) {
				layerIssues = append(layerIssues, Check{
					ID:       fmt.Sprintf("workspace-%s-layer-%s", ws.ID, layer.ID),
					Category: CategoryWorkspaces,
					Name:     fmt.Sprintf("Layer: %s / %s", ws.Name, layerName),
					Status:   StatusWarn,
					Detail:   fmt.Sprintf("Pfad %s fehlt (alternativ gefunden: %s)", exact, healed),
					FixHint:  fmt.Sprintf("Aktualisiere den Layer-Pfad für %q auf %q in den Pipeline-Einstellungen.", layer.ID, healed),
				})
				continue
			}
			layerIssues = append(layerIssues, Check{
				ID:       fmt.Sprintf("workspace-%s-layer-%s", ws.ID, layer.ID),
				Category: CategoryWorkspaces,
				Name:     fmt.Sprintf("Layer: %s / %s", ws.Name, layerName),
				Status:   StatusFail,
				Detail:   fmt.Sprintf("Layer-Pfad existiert nicht: %s", exact),
				FixHint:  fmt.Sprintf("Prüfe, ob das Repository unter %q vorhanden ist, oder korrigiere den Pfad für Layer %q.", exact, layer.ID),
			})
		}

		if wsMissing {
			checks = append(checks, Check{
				ID:       "workspace-" + ws.ID,
				Category: CategoryWorkspaces,
				Name:     "Workspace: " + ws.Name,
				Status:   StatusFail,
				Detail:   fmt.Sprintf("Workspace-Pfad existiert nicht: %s", ws.Path),
				FixHint:  fmt.Sprintf("Prüfe, ob das Verzeichnis %q verschoben wurde, oder aktualisiere den Workspace in Zenit Ops.", ws.Path),
			})
		} else if len(layerIssues) == 0 {
			detail := ws.Path
			if len(ws.Layers) > 0 {
				detail = fmt.Sprintf("%s (%d Layer OK)", ws.Path, len(ws.Layers))
			}
			checks = append(checks, Check{
				ID:       "workspace-" + ws.ID,
				Category: CategoryWorkspaces,
				Name:     "Workspace: " + ws.Name,
				Status:   StatusPass,
				Detail:   detail,
			})
		}

		checks = append(checks, layerIssues...)
	}
	return checks
}

func resolveExactLayerPath(wsPath, rawLayerPath string) string {
	p := strings.TrimSpace(rawLayerPath)
	if p == "" || p == "." {
		return filepath.Clean(wsPath)
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	if !filepath.IsAbs(p) && strings.TrimSpace(wsPath) != "" {
		p = filepath.Join(wsPath, p)
	}
	return filepath.Clean(p)
}

func isExistingDir(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func canExecuteBinary(path string, customRunCmd bool) bool {
	if customRunCmd {
		return true
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func defaultRunCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func defaultCheckHTTP(ctx context.Context, targetURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: defaultCheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func firstNonEmptyLine(raw string) string {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			if len(trimmed) > 120 {
				return trimmed[:120]
			}
			return trimmed
		}
	}
	return ""
}
