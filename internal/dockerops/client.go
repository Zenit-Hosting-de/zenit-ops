package dockerops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	statusTimeout         = 4 * time.Second
	defaultListTimeout    = 10 * time.Second
	defaultLogsTimeout    = 15 * time.Second
	defaultActionTimeout  = 30 * time.Second
	defaultComposeTimeout = 60 * time.Second

	defaultLogTail = 120
	minLogTail     = 10
	maxLogTail     = 500

	maxComposeFileBytes = 2 << 20 // 2 MiB

	dockerVersionFormat = "{{.Client.Version}}|{{.Server.Version}}"
	dockerPSFormat      = "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Ports}}\t{{.Label \"com.docker.compose.project\"}}\t{{.Label \"com.docker.compose.service\"}}"
)

var composeFileNames = []string{
	"docker-compose.yml",
	"docker-compose.yaml",
	"compose.yml",
	"compose.yaml",
}

var composeFileNameSet = map[string]bool{
	"docker-compose.yml":  true,
	"docker-compose.yaml": true,
	"compose.yml":         true,
	"compose.yaml":        true,
}

var ignoredScanDirs = map[string]bool{
	".claude":      true,
	".git":         true,
	".idea":        true,
	".vscode":      true,
	".next":        true,
	".nuxt":        true,
	".venv":        true,
	".zenit-ops":   true,
	"node_modules": true,
	"vendor":       true,
	"venv":         true,
	"__pycache__":  true,
	"dist":         true,
	"build":        true,
	"target":       true,
}

// CmdRunner executes an external CLI command and returns its combined output.
type CmdRunner func(ctx context.Context, dir, name string, args ...string) (string, error)

// Client wraps the local docker and docker compose CLIs with an injectable command runner.
type Client struct {
	runner CmdRunner
}

// NewClient creates a Docker CLI client using the real local process runner.
func NewClient() *Client {
	return &Client{runner: defaultCmdRunner}
}

// NewClientWithRunner creates a Docker CLI client using a custom command runner (for tests).
func NewClientWithRunner(r CmdRunner) *Client {
	if r == nil {
		r = defaultCmdRunner
	}
	return &Client{runner: r}
}

func defaultCmdRunner(ctx context.Context, dir, name string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return out, nil
}

func (c *Client) run(ctx context.Context, dir, name string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	r := defaultCmdRunner
	if c != nil && c.runner != nil {
		r = c.runner
	}
	return r(ctx, dir, name, args...)
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// Status probes local Docker CLI/daemon availability and Compose v2 support with a short 4s timeout.
// It degrades gracefully when Docker is unavailable or not installed.
func (c *Client) Status(ctx context.Context) DockerStatus {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()

	out, err := c.run(probeCtx, "", "docker", "version", "--format", dockerVersionFormat)
	if err != nil {
		return DockerStatus{
			Available: false,
			Message:   "Docker Daemon nicht erreichbar oder nicht installiert.",
		}
	}

	clientVer, serverVer := parseDockerVersionOutput(out)
	if serverVer == "" {
		return DockerStatus{
			Available:     false,
			ClientVersion: clientVer,
			Message:       "Docker Daemon nicht erreichbar oder nicht installiert.",
		}
	}

	st := DockerStatus{
		Available:     true,
		ClientVersion: clientVer,
		ServerVersion: serverVer,
		Message:       "Docker Daemon erreichbar.",
	}

	if _, composeErr := c.run(probeCtx, "", "docker", "compose", "version"); composeErr == nil {
		st.ComposeV2 = true
	} else {
		st.Message = "Docker Daemon erreichbar (Docker Compose v2 nicht verfügbar)."
	}

	return st
}

func parseDockerVersionOutput(raw string) (clientVer, serverVer string) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		line = strings.Trim(line, "'\"")
		if idx := strings.IndexByte(line, '|'); idx >= 0 {
			cVer := cleanDockerField(line[:idx])
			sVer := cleanDockerField(line[idx+1:])
			return cVer, sVer
		}
	}
	return "", ""
}

func cleanDockerField(s string) string {
	s = strings.TrimSpace(s)
	if s == "<no value>" {
		return ""
	}
	return s
}

// ListContainers lists local Docker containers (all containers when all is true).
// Always returns a non-nil slice.
func (c *Client) ListContainers(ctx context.Context, all bool) ([]ContainerInfo, error) {
	runCtx, cancel := withTimeout(ctx, defaultListTimeout)
	defer cancel()

	args := []string{"ps"}
	if all {
		args = append(args, "-a")
	}
	args = append(args, "--format", dockerPSFormat)

	out, err := c.run(runCtx, "", "docker", args...)
	containers := []ContainerInfo{}
	if err != nil {
		return containers, err
	}

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 5 {
			continue
		}
		get := func(i int) string {
			if i >= len(parts) {
				return ""
			}
			return cleanDockerField(parts[i])
		}
		id := get(0)
		name := strings.TrimPrefix(get(1), "/")
		if id == "" && name == "" {
			continue
		}
		containers = append(containers, ContainerInfo{
			ID:      id,
			Name:    name,
			Image:   get(2),
			State:   strings.ToLower(get(3)),
			Status:  get(4),
			Ports:   get(5),
			Project: get(6),
			Service: get(7),
		})
	}

	return containers, nil
}

// Overview aggregates Docker daemon status, all containers, and discovered workspace Compose stacks.
func (c *Client) Overview(ctx context.Context, ws config.Workspace) Overview {
	status := c.Status(ctx)
	stacks := c.DiscoverComposeStacks(ws)
	containers := []ContainerInfo{}

	if status.Available {
		list, err := c.ListContainers(ctx, true)
		if err == nil {
			containers = list
			status.TotalCount = len(containers)
			for _, ct := range containers {
				if strings.EqualFold(ct.State, "running") {
					status.RunningCount++
				}
			}
		} else {
			status.Message = "Docker Daemon erreichbar, aber Container-Liste konnte nicht geladen werden."
		}
	}

	// Match running containers by compose project label onto discovered stacks.
	runningByProject := make(map[string]int)
	for _, ct := range containers {
		if !strings.EqualFold(ct.State, "running") {
			continue
		}
		if proj := normalizeComposeProject(ct.Project); proj != "" {
			runningByProject[proj]++
		}
	}

	wsRootClean := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRootClean = filepath.Clean(abs)
		}
	}

	for i := range stacks {
		candidates := []string{
			stacks[i].Name,
			filepath.Base(stacks[i].WorkingDir),
		}
		if stacks[i].LayerName != "" {
			candidates = append(candidates, stacks[i].LayerName)
		}
		if wsRootClean != "" && filepath.Clean(stacks[i].WorkingDir) == wsRootClean && ws.Name != "" {
			candidates = append(candidates, ws.Name)
		}
		for _, cand := range candidates {
			if norm := normalizeComposeProject(cand); norm != "" {
				if cnt := runningByProject[norm]; cnt > 0 {
					stacks[i].RunningHint = cnt
					break
				}
			}
		}
	}

	return Overview{
		Status:     status,
		Containers: containers,
		Stacks:     stacks,
	}
}

func normalizeComposeProject(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(name))
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			b.WriteByte(ch)
		}
	}
	return strings.TrimLeft(b.String(), "_-")
}

// ContainerLogs fetches the trailing log lines of a container after validating containerID.
func (c *Client) ContainerLogs(ctx context.Context, containerID string, tail int) (string, error) {
	if err := validateContainerID(containerID); err != nil {
		return "", err
	}
	if tail <= 0 {
		tail = defaultLogTail
	} else if tail < minLogTail {
		tail = minLogTail
	} else if tail > maxLogTail {
		tail = maxLogTail
	}

	runCtx, cancel := withTimeout(ctx, defaultLogsTimeout)
	defer cancel()

	return c.run(runCtx, "", "docker", "logs", "--tail", strconv.Itoa(tail), containerID)
}

// ContainerAction executes start, stop, or restart on a validated container ID.
func (c *Client) ContainerAction(ctx context.Context, containerID, action string) (ActionResult, error) {
	normAction := strings.ToLower(strings.TrimSpace(action))
	switch normAction {
	case "start", "stop", "restart":
	default:
		msg := fmt.Sprintf("Ungültige Container-Aktion %q (erlaubt: start, stop, restart).", action)
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  containerID,
			Message: msg,
		}, errors.New(msg)
	}

	if err := validateContainerID(containerID); err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  containerID,
			Message: err.Error(),
		}, err
	}

	runCtx, cancel := withTimeout(ctx, defaultActionTimeout)
	defer cancel()

	out, err := c.run(runCtx, "", "docker", normAction, containerID)
	trimmedOut := strings.TrimSpace(out)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  containerID,
			Output:  trimmedOut,
			Message: fmt.Sprintf("Container-Aktion %q für %s fehlgeschlagen.", normAction, containerID),
		}, err
	}

	var msg string
	switch normAction {
	case "start":
		msg = fmt.Sprintf("Container %s wurde gestartet.", containerID)
	case "stop":
		msg = fmt.Sprintf("Container %s wurde gestoppt.", containerID)
	case "restart":
		msg = fmt.Sprintf("Container %s wurde neu gestartet.", containerID)
	}

	return ActionResult{
		OK:      true,
		Action:  normAction,
		Target:  containerID,
		Output:  trimmedOut,
		Message: msg,
	}, nil
}

func validateContainerID(id string) error {
	if id == "" {
		return errors.New("Container-ID darf nicht leer sein.")
	}
	if len(id) > 128 {
		return errors.New("Container-ID ist zu lang.")
	}
	if strings.HasPrefix(id, "-") {
		return fmt.Errorf("Ungültige Container-ID %q: darf nicht mit '-' beginnen.", id)
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		valid := (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_'
		if !valid {
			return fmt.Errorf("Ungültige Container-ID %q: nur Buchstaben, Ziffern, '-' und '_' erlaubt.", id)
		}
	}
	return nil
}

// DiscoverComposeStacks scans the workspace root, configured layers, and their depth-1 subdirectories
// for Docker Compose files while never touching .claude/.
func (c *Client) DiscoverComposeStacks(ws config.Workspace) []ComposeStack {
	stacks := []ComposeStack{}
	seenFiles := make(map[string]bool)

	type scanRoot struct {
		dir       string
		layerName string
		isWSRoot  bool
	}

	var roots []scanRoot
	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
		}
	}

	// Scan workspace root itself (depth 0) first, then layers (depth 0 + 1) so layer subdirs
	// inside the workspace keep their LayerName, then workspace root depth-1 subdirs.
	scanDir := func(dir, layerName string, isWSRoot bool) {
		if dir == "" || hasClaudeSegment(dir) {
			return
		}
		for _, fname := range composeFileNames {
			candidate := filepath.Join(dir, fname)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			absFile, err := filepath.Abs(candidate)
			if err != nil {
				continue
			}
			absFile = filepath.Clean(absFile)
			dedupKey := absFile
			if realPath, err := filepath.EvalSymlinks(absFile); err == nil {
				dedupKey = realPath
			}
			if seenFiles[dedupKey] {
				continue
			}
			seenFiles[dedupKey] = true

			projName, services := parseComposeFile(absFile)
			stackName := projName
			if stackName == "" {
				if isWSRoot && strings.TrimSpace(ws.Name) != "" {
					stackName = strings.TrimSpace(ws.Name)
				} else if layerName != "" && filepath.Clean(dir) == resolveLayerRoot(wsRoot, layerName, ws.Layers) {
					stackName = layerName
				} else {
					stackName = filepath.Base(dir)
				}
			}

			stacks = append(stacks, ComposeStack{
				ID:         deterministicStackID(absFile),
				Name:       stackName,
				FilePath:   absFile,
				WorkingDir: dir,
				LayerName:  layerName,
				Services:   services,
			})
		}
	}

	scanDepthOneSubdirs := func(baseDir, layerName string) {
		if baseDir == "" || hasClaudeSegment(baseDir) {
			return
		}
		entries, err := os.ReadDir(baseDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if shouldSkipScanDir(name) {
				continue
			}
			scanDir(filepath.Join(baseDir, name), layerName, false)
		}
	}

	if wsRoot != "" {
		scanDir(wsRoot, "", true)
	}

	for _, layer := range ws.Layers {
		layerPath := resolveLayerPath(wsRoot, layer.Path)
		if layerPath == "" {
			continue
		}
		lName := strings.TrimSpace(layer.Name)
		if lName == "" {
			lName = strings.TrimSpace(layer.ID)
		}
		roots = append(roots, scanRoot{dir: layerPath, layerName: lName})
	}

	for _, r := range roots {
		scanDir(r.dir, r.layerName, false)
		scanDepthOneSubdirs(r.dir, r.layerName)
	}

	if wsRoot != "" {
		scanDepthOneSubdirs(wsRoot, "")
	}

	sort.Slice(stacks, func(i, j int) bool {
		return stacks[i].FilePath < stacks[j].FilePath
	})

	return stacks
}

func resolveLayerPath(wsRoot, rawPath string) string {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return ""
	}
	if !filepath.IsAbs(rawPath) && wsRoot != "" {
		rawPath = filepath.Join(wsRoot, rawPath)
	}
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return ""
	}
	return filepath.Clean(abs)
}

func resolveLayerRoot(wsRoot, layerName string, layers []config.LayerConfig) string {
	for _, layer := range layers {
		name := strings.TrimSpace(layer.Name)
		if name == "" {
			name = strings.TrimSpace(layer.ID)
		}
		if name == layerName {
			return resolveLayerPath(wsRoot, layer.Path)
		}
	}
	return ""
}

func shouldSkipScanDir(name string) bool {
	if name == "" || name == ".claude" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	return ignoredScanDirs[name]
}

func hasClaudeSegment(p string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(p))
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".claude" {
			return true
		}
	}
	return false
}

func deterministicStackID(absFilePath string) string {
	sum := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(absFilePath))))
	return fmt.Sprintf("stack-%x", sum[:6])
}

// parseComposeFile performs a lightweight, pure-Go line parse of a Docker Compose YAML file
// to extract an optional top-level `name:` and the keys under top-level `services:`.
func parseComposeFile(filePath string) (projectName string, services []string) {
	services = []string{}

	f, err := os.Open(filePath)
	if err != nil {
		return "", services
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxComposeFileBytes))
	if err != nil {
		return "", services
	}

	seen := make(map[string]bool)
	inServices := false
	serviceIndent := -1

	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}

		indent := countLeadingSpaces(line)
		if indent == 0 {
			inServices = false
			serviceIndent = -1

			key, rest, ok := splitYAMLMappingLine(trimmed)
			if !ok {
				continue
			}
			switch key {
			case "name":
				if val := parseYAMLScalarValue(rest); val != "" {
					projectName = val
				}
			case "services":
				val := stripYAMLInlineComment(rest)
				if val == "" {
					inServices = true
					serviceIndent = -1
				}
			}
			continue
		}

		if !inServices {
			continue
		}

		// Ignore YAML sequence items when looking for service mapping keys.
		if strings.HasPrefix(trimmed, "-") {
			continue
		}

		if serviceIndent == -1 {
			if key, _, ok := splitYAMLMappingLine(trimmed); ok && key != "" && key != "<<" {
				serviceIndent = indent
				if !seen[key] {
					seen[key] = true
					services = append(services, key)
				}
			}
			continue
		}

		if indent == serviceIndent {
			if key, _, ok := splitYAMLMappingLine(trimmed); ok && key != "" && key != "<<" {
				if !seen[key] {
					seen[key] = true
					services = append(services, key)
				}
			}
		} else if indent < serviceIndent {
			inServices = false
			serviceIndent = -1
		}
	}

	return projectName, services
}

func countLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func splitYAMLMappingLine(trimmed string) (key, rest string, ok bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return "", "", false
	}

	// Quoted key: "foo": or 'foo':
	if trimmed[0] == '"' || trimmed[0] == '\'' {
		quote := trimmed[0]
		end := -1
		for i := 1; i < len(trimmed); i++ {
			if trimmed[i] == '\\' && quote == '"' && i+1 < len(trimmed) {
				i++
				continue
			}
			if trimmed[i] == quote {
				end = i
				break
			}
		}
		if end < 0 {
			return "", "", false
		}
		after := strings.TrimLeft(trimmed[end+1:], " \t")
		if !strings.HasPrefix(after, ":") {
			return "", "", false
		}
		colonRest := after[1:]
		if colonRest != "" && colonRest[0] != ' ' && colonRest[0] != '\t' {
			return "", "", false
		}
		return strings.TrimSpace(trimmed[1:end]), strings.TrimSpace(colonRest), true
	}

	// Unquoted key: find ':' followed by EOL or whitespace.
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == '#' {
			return "", "", false
		}
		if trimmed[i] == ':' {
			if i == len(trimmed)-1 || trimmed[i+1] == ' ' || trimmed[i+1] == '\t' {
				k := strings.TrimSpace(trimmed[:i])
				if k == "" {
					return "", "", false
				}
				return k, strings.TrimSpace(trimmed[i+1:]), true
			}
		}
	}
	return "", "", false
}

func stripYAMLInlineComment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '#' && !inSingle && !inDouble {
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return s
}

func parseYAMLScalarValue(rest string) string {
	val := stripYAMLInlineComment(rest)
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
	}
	return strings.TrimSpace(val)
}

// ComposeAction executes a validated Docker Compose action (up, down, restart, ps) against a
// compose file verified to reside strictly inside the workspace root or one of its layers.
func (c *Client) ComposeAction(ctx context.Context, ws config.Workspace, filePath, action string) (ActionResult, error) {
	normAction := strings.ToLower(strings.TrimSpace(action))
	switch normAction {
	case "up", "down", "restart", "ps":
	default:
		msg := fmt.Sprintf("Ungültige Compose-Aktion %q (erlaubt: up, down, restart, ps).", action)
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  filePath,
			Message: msg,
		}, errors.New(msg)
	}

	validatedPath, err := validateWorkspaceComposeFile(ws, filePath)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  filePath,
			Message: err.Error(),
		}, err
	}

	args := []string{"compose", "-f", validatedPath}
	timeout := defaultComposeTimeout
	switch normAction {
	case "up":
		args = append(args, "up", "-d")
	case "down":
		args = append(args, "down")
	case "restart":
		args = append(args, "restart")
	case "ps":
		args = append(args, "ps")
		timeout = defaultLogsTimeout
	}

	runCtx, cancel := withTimeout(ctx, timeout)
	defer cancel()

	out, err := c.run(runCtx, filepath.Dir(validatedPath), "docker", args...)
	trimmedOut := strings.TrimSpace(out)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  validatedPath,
			Output:  trimmedOut,
			Message: fmt.Sprintf("Compose-Aktion %q fehlgeschlagen.", normAction),
		}, err
	}

	var msg string
	switch normAction {
	case "up":
		msg = "Compose-Stack wurde gestartet."
	case "down":
		msg = "Compose-Stack wurde gestoppt und entfernt."
	case "restart":
		msg = "Compose-Stack wurde neu gestartet."
	case "ps":
		msg = "Compose-Stack-Status abgerufen."
	}

	return ActionResult{
		OK:      true,
		Action:  normAction,
		Target:  validatedPath,
		Output:  trimmedOut,
		Message: msg,
	}, nil
}

func validateWorkspaceComposeFile(ws config.Workspace, rawFilePath string) (string, error) {
	rawFilePath = strings.TrimSpace(rawFilePath)
	if rawFilePath == "" {
		return "", errors.New("Compose-Dateipfad darf nicht leer sein.")
	}

	roots := collectWorkspaceRoots(ws)
	if len(roots) == 0 {
		return "", errors.New("Kein gültiger Workspace-Pfad konfiguriert.")
	}

	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
		}
	}

	target := rawFilePath
	if !filepath.IsAbs(target) {
		if wsRoot == "" {
			return "", errors.New("Relativer Compose-Pfad ohne Workspace-Root nicht erlaubt.")
		}
		target = filepath.Join(wsRoot, target)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("Ungültiger Compose-Dateipfad: %w", err)
	}
	absTarget = filepath.Clean(absTarget)

	if hasClaudeSegment(absTarget) {
		return "", errors.New("Zugriff auf .claude-Verzeichnis ist nicht erlaubt.")
	}

	if !composeFileNameSet[filepath.Base(absTarget)] {
		return "", fmt.Errorf("Datei %q ist keine gültige Docker-Compose-Datei.", filepath.Base(absTarget))
	}

	// Lexical containment check before touching the filesystem.
	if !isWithinAnyRoot(absTarget, roots) {
		return "", errors.New("Compose-Dateipfad liegt außerhalb des erlaubten Workspace-Bereichs.")
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		return "", fmt.Errorf("Compose-Datei nicht gefunden: %w", err)
	}
	if info.IsDir() {
		return "", errors.New("Compose-Pfad verweist auf ein Verzeichnis.")
	}

	// Symlink-resolved containment check to prevent symlink escape attacks.
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("Compose-Dateipfad konnte nicht aufgelöst werden: %w", err)
	}
	if hasClaudeSegment(realTarget) {
		return "", errors.New("Zugriff auf .claude-Verzeichnis ist nicht erlaubt.")
	}

	realRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			realRoots = append(realRoots, filepath.Clean(rr))
		} else {
			realRoots = append(realRoots, r)
		}
	}
	if !isWithinAnyRoot(realTarget, realRoots) {
		return "", errors.New("Aufgelöster Compose-Dateipfad liegt außerhalb des erlaubten Workspace-Bereichs.")
	}

	return absTarget, nil
}

func collectWorkspaceRoots(ws config.Workspace) []string {
	var roots []string
	seen := make(map[string]bool)
	addRoot := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}

	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
			addRoot(wsRoot)
		}
	}
	for _, layer := range ws.Layers {
		if lp := resolveLayerPath(wsRoot, layer.Path); lp != "" {
			addRoot(lp)
		}
	}
	return roots
}

func isWithinAnyRoot(target string, roots []string) bool {
	for _, root := range roots {
		if isStrictlyWithinDir(target, root) {
			return true
		}
	}
	return false
}

func isStrictlyWithinDir(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
