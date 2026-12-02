package dockerops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	statusTimeout              = 4 * time.Second
	defaultListTimeout         = 10 * time.Second
	defaultLogsTimeout         = 15 * time.Second
	defaultActionTimeout       = 30 * time.Second
	defaultComposeTimeout      = 3 * time.Minute
	defaultComposeBuildTimeout = 5 * time.Minute

	defaultLogTail = 120
	minLogTail     = 10
	maxLogTail     = 500

	maxComposeFileBytes = 2 << 20 // 2 MiB
	maxCmdOutputBytes   = 2 << 20 // 2 MiB
	maxExecArgs         = 64

	dockerVersionFormat = "{{.Client.Version}}|{{.Server.Version}}"
	dockerPSFormat      = "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Ports}}\t{{.Label \"com.docker.compose.project\"}}\t{{.Label \"com.docker.compose.service\"}}"
	dockerStatsFormat   = "{{.ID}}\t{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.NetIO}}\t{{.BlockIO}}\t{{.PIDs}}"
)

var (
	reComposeFileVariant = regexp.MustCompile(`^(?:docker-compose|compose)(?:\.([A-Za-z0-9][A-Za-z0-9_.-]*))?\.ya?ml$`)
	reInspectURICreds    = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)
	reInspectSecretVal   = regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{10,}|glpat-[A-Za-z0-9_-]{20,}|(?:sk|rk)_live_[A-Za-z0-9]{16,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|xox[baprs]-[A-Za-z0-9-]{10,}|-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----)`)
)

var inspectSecretKeyTokens = []string{
	"TOKEN", "SECRET", "KEY", "PASS", "PWD", "AUTH",
	"CREDENTIAL", "DSN", "DATABASE_URL", "PRIVATE", "COOKIE", "JWT", "CERT", "WEBHOOK",
}

var ignoredScanDirs = map[string]bool{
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

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	origLen := len(p)
	if b.limit <= 0 {
		return origLen, nil
	}
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return origLen, nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return origLen, nil
	}
	_, _ = b.buf.Write(p)
	return origLen, nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.truncated {
		return b.buf.String()
	}
	return b.buf.String() + "\n... [output truncated at 2 MiB]"
}

func defaultCmdRunner(ctx context.Context, dir, name string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	buf := &limitedBuffer{limit: maxCmdOutputBytes}
	cmd.Stdout = buf
	cmd.Stderr = buf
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

// RemoveContainer removes a validated container (with -f when force is true).
func (c *Client) RemoveContainer(ctx context.Context, containerID string, force bool) (ActionResult, error) {
	if err := validateContainerID(containerID); err != nil {
		return ActionResult{
			OK:      false,
			Action:  "rm",
			Target:  containerID,
			Message: err.Error(),
		}, err
	}

	args := []string{"rm"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, containerID)

	runCtx, cancel := withTimeout(ctx, defaultActionTimeout)
	defer cancel()

	out, err := c.run(runCtx, "", "docker", args...)
	trimmedOut := strings.TrimSpace(out)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  "rm",
			Target:  containerID,
			Output:  trimmedOut,
			Message: fmt.Sprintf("Container %s konnte nicht entfernt werden.", containerID),
		}, err
	}

	return ActionResult{
		OK:      true,
		Action:  "rm",
		Target:  containerID,
		Output:  trimmedOut,
		Message: fmt.Sprintf("Container %s wurde entfernt.", containerID),
	}, nil
}

// InspectContainer returns structured metadata for a container with sensitive environment values redacted.
func (c *Client) InspectContainer(ctx context.Context, containerID string) (ContainerInspect, error) {
	if err := validateContainerID(containerID); err != nil {
		return ContainerInspect{}, err
	}

	runCtx, cancel := withTimeout(ctx, defaultListTimeout)
	defer cancel()

	out, err := c.run(runCtx, "", "docker", "inspect", containerID)
	if err != nil {
		return ContainerInspect{}, err
	}

	var rawList []struct {
		ID           string `json:"Id"`
		Name         string `json:"Name"`
		Created      string `json:"Created"`
		RestartCount int    `json:"RestartCount"`
		State        struct {
			Status    string `json:"Status"`
			StartedAt string `json:"StartedAt"`
			Health    *struct {
				Status string `json:"Status"`
			} `json:"Health"`
		} `json:"State"`
		Config struct {
			Image      string   `json:"Image"`
			Env        []string `json:"Env"`
			Entrypoint []string `json:"Entrypoint"`
			Cmd        []string `json:"Cmd"`
			WorkingDir string   `json:"WorkingDir"`
		} `json:"Config"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			Mode        string `json:"Mode"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		NetworkSettings struct {
			Ports map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
			Networks map[string]json.RawMessage `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal([]byte(out), &rawList); err != nil {
		return ContainerInspect{}, fmt.Errorf("docker inspect JSON parsen: %w", err)
	}
	if len(rawList) == 0 {
		return ContainerInspect{}, fmt.Errorf("Container %q nicht gefunden.", containerID)
	}
	item := rawList[0]

	envMap := make(map[string]string, len(item.Config.Env))
	for _, kv := range item.Config.Env {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			k := kv[:idx]
			v := kv[idx+1:]
			if isSensitiveInspectEnv(k, v) {
				envMap[k] = "[REDACTED]"
			} else {
				envMap[k] = v
			}
		}
	}

	mounts := make([]ContainerMount, 0, len(item.Mounts))
	for _, m := range item.Mounts {
		mounts = append(mounts, ContainerMount{
			Type:        m.Type,
			Source:      m.Source,
			Destination: m.Destination,
			Mode:        m.Mode,
			RW:          m.RW,
		})
	}

	ports := make([]ContainerPort, 0, len(item.NetworkSettings.Ports))
	portKeys := make([]string, 0, len(item.NetworkSettings.Ports))
	for k := range item.NetworkSettings.Ports {
		portKeys = append(portKeys, k)
	}
	sort.Strings(portKeys)
	for _, cPort := range portKeys {
		bindings := item.NetworkSettings.Ports[cPort]
		if len(bindings) == 0 {
			ports = append(ports, ContainerPort{ContainerPort: cPort})
			continue
		}
		for _, b := range bindings {
			ports = append(ports, ContainerPort{
				ContainerPort: cPort,
				HostIP:        b.HostIP,
				HostPort:      b.HostPort,
			})
		}
	}

	networks := make([]string, 0, len(item.NetworkSettings.Networks))
	for netName := range item.NetworkSettings.Networks {
		networks = append(networks, netName)
	}
	sort.Strings(networks)

	cmdParts := make([]string, 0, len(item.Config.Entrypoint)+len(item.Config.Cmd))
	cmdParts = append(cmdParts, item.Config.Entrypoint...)
	cmdParts = append(cmdParts, item.Config.Cmd...)

	health := ""
	if item.State.Health != nil {
		health = strings.ToLower(strings.TrimSpace(item.State.Health.Status))
	}

	id := item.ID
	if len(id) > 12 {
		id = id[:12]
	}

	return ContainerInspect{
		ID:           id,
		Name:         strings.TrimPrefix(item.Name, "/"),
		Image:        item.Config.Image,
		State:        strings.ToLower(strings.TrimSpace(item.State.Status)),
		Status:       item.State.Status,
		Health:       health,
		RestartCount: item.RestartCount,
		Created:      item.Created,
		StartedAt:    item.State.StartedAt,
		WorkingDir:   item.Config.WorkingDir,
		Command:      cmdParts,
		Env:          envMap,
		Mounts:       mounts,
		Ports:        ports,
		Networks:     networks,
	}, nil
}

func isSensitiveInspectEnv(key, val string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range inspectSecretKeyTokens {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	if val != "" && (reInspectURICreds.MatchString(val) || reInspectSecretVal.MatchString(val)) {
		return true
	}
	return false
}

// ContainerStats returns a point-in-time CPU/RAM/Net/Block I/O snapshot via `docker stats --no-stream`.
func (c *Client) ContainerStats(ctx context.Context, containerID string) (ContainerStatsInfo, error) {
	if err := validateContainerID(containerID); err != nil {
		return ContainerStatsInfo{}, err
	}

	runCtx, cancel := withTimeout(ctx, defaultListTimeout)
	defer cancel()

	out, err := c.run(runCtx, "", "docker", "stats", "--no-stream", "--format", dockerStatsFormat, containerID)
	if err != nil {
		return ContainerStatsInfo{}, err
	}

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 6 {
			continue
		}
		get := func(i int) string {
			if i >= len(parts) {
				return ""
			}
			return cleanDockerField(parts[i])
		}
		return ContainerStatsInfo{
			ID:       get(0),
			Name:     strings.TrimPrefix(get(1), "/"),
			CPUPerc:  get(2),
			MemUsage: get(3),
			MemPerc:  get(4),
			NetIO:    get(5),
			BlockIO:  get(6),
			PIDs:     get(7),
		}, nil
	}

	return ContainerStatsInfo{}, fmt.Errorf("Keine Container-Statistiken für %q erhalten.", containerID)
}

// ExecContainer runs a bounded, non-interactive command inside a validated container with safety checks.
func (c *Client) ExecContainer(ctx context.Context, containerID string, command []string) (ActionResult, error) {
	if err := validateContainerID(containerID); err != nil {
		return ActionResult{
			OK:      false,
			Action:  "exec",
			Target:  containerID,
			Message: err.Error(),
		}, err
	}

	cleanedCmd, err := validateExecCommand(command)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  "exec",
			Target:  containerID,
			Message: err.Error(),
		}, err
	}

	args := make([]string, 0, 2+len(cleanedCmd))
	args = append(args, "exec", containerID)
	args = append(args, cleanedCmd...)

	runCtx, cancel := withTimeout(ctx, defaultActionTimeout)
	defer cancel()

	out, err := c.run(runCtx, "", "docker", args...)
	trimmedOut := strings.TrimSpace(out)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  "exec",
			Target:  containerID,
			Output:  trimmedOut,
			Message: fmt.Sprintf("docker exec in Container %s fehlgeschlagen.", containerID),
		}, err
	}

	return ActionResult{
		OK:      true,
		Action:  "exec",
		Target:  containerID,
		Output:  trimmedOut,
		Message: fmt.Sprintf("Befehl erfolgreich in Container %s ausgeführt.", containerID),
	}, nil
}

func validateExecCommand(command []string) ([]string, error) {
	if len(command) == 0 {
		return nil, errors.New("Exec-Befehl darf nicht leer sein.")
	}
	if len(command) > maxExecArgs {
		return nil, fmt.Errorf("Exec-Befehl überschreitet das Maximum von %d Argumenten.", maxExecArgs)
	}
	cleaned := make([]string, len(command))
	for i, arg := range command {
		if strings.ContainsRune(arg, 0) {
			return nil, errors.New("Exec-Befehl darf keine NUL-Bytes enthalten.")
		}
		cleaned[i] = arg
	}
	exe := strings.TrimSpace(cleaned[0])
	if exe == "" {
		return nil, errors.New("Exec-Programmname darf nicht leer sein.")
	}
	if strings.HasPrefix(exe, "-") {
		return nil, fmt.Errorf("Ungültiger Exec-Programmname %q: darf nicht mit '-' beginnen.", exe)
	}
	cleaned[0] = exe

	base := strings.ToLower(path.Base(strings.ReplaceAll(exe, "\\", "/")))
	interactiveShells := map[string]bool{
		"sh": true, "bash": true, "zsh": true, "ash": true, "dash": true, "fish": true,
	}
	if interactiveShells[base] {
		if len(cleaned) == 1 {
			return nil, fmt.Errorf("Interaktive Shell %q ohne Befehlsargumente nicht erlaubt (non-interactive exec).", exe)
		}
		for _, a := range cleaned[1:] {
			if a == "-i" || a == "--interactive" {
				return nil, errors.New("Interaktive Shell-Flags (-i/--interactive) sind bei non-interactive exec nicht erlaubt.")
			}
		}
	}

	joined := strings.ToLower(strings.Join(cleaned, " "))
	if strings.Contains(joined, ":(){") || strings.Contains(joined, "rm -rf / ") || strings.HasSuffix(strings.TrimSpace(joined), "rm -rf /") || strings.Contains(joined, "rm -rf /*") {
		return nil, errors.New("Destruktiver Befehl wurde aus Sicherheitsgründen blockiert.")
	}

	return cleaned, nil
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
	if strings.HasPrefix(id, ".") {
		return fmt.Errorf("Ungültige Container-ID %q: darf nicht mit '.' beginnen.", id)
	}
	if strings.Contains(id, "..") {
		return fmt.Errorf("Ungültige Container-ID %q: darf kein '..' enthalten.", id)
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		valid := (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.'
		if !valid {
			return fmt.Errorf("Ungültige Container-ID %q: nur Buchstaben, Ziffern, '-', '_' und '.' erlaubt.", id)
		}
	}
	return nil
}

func isComposeFilename(name string) bool {
	if name == "" || strings.Contains(name, "..") {
		return false
	}
	return reComposeFileVariant.MatchString(name)
}

func composeFileVariant(name string) string {
	m := reComposeFileVariant.FindStringSubmatch(name)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// DiscoverComposeStacks scans the workspace root, configured layers, and their subdirectories
// up to depth 2 (e.g. deploy/, docker/, infra/ and nested env folders) for Docker Compose files
// including override/env variants (docker-compose.*.yml, compose.*.yml) while never touching protected paths.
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

	// Scan workspace root itself (depth 0) first, then layers (depth 0..2) so layer subdirs
	// inside the workspace keep their LayerName, then workspace root depth-1..2 subdirs.
	scanDir := func(dir, layerName string, isWSRoot bool) {
		if dir == "" || config.IsProtectedPath(dir) {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var composeFiles []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			fname := entry.Name()
			if isComposeFilename(fname) {
				composeFiles = append(composeFiles, fname)
			}
		}
		sort.Strings(composeFiles)

		for _, fname := range composeFiles {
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
				if variant := composeFileVariant(fname); variant != "" {
					stackName = fmt.Sprintf("%s (%s)", stackName, variant)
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

	var scanSubdirs func(baseDir, layerName string, depth int)
	scanSubdirs = func(baseDir, layerName string, depth int) {
		if depth <= 0 || baseDir == "" || config.IsProtectedPath(baseDir) {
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
			subDir := filepath.Join(baseDir, name)
			scanDir(subDir, layerName, false)
			if depth > 1 {
				scanSubdirs(subDir, layerName, depth-1)
			}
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
		scanSubdirs(r.dir, r.layerName, 2)
	}

	if wsRoot != "" {
		scanSubdirs(wsRoot, "", 2)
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
	if name == "" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	return ignoredScanDirs[name]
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

// ComposeAction executes a validated Docker Compose action (up, down, down_volumes, restart, ps, build, pull, logs)
// against a compose file verified to reside strictly inside the workspace root or one of its layers.
func (c *Client) ComposeAction(ctx context.Context, ws config.Workspace, filePath, action string) (ActionResult, error) {
	normAction := strings.ToLower(strings.TrimSpace(action))
	switch normAction {
	case "up", "down", "down_volumes", "restart", "ps", "build", "pull", "logs":
	default:
		msg := fmt.Sprintf("Ungültige Compose-Aktion %q (erlaubt: up, down, down_volumes, restart, ps, build, pull, logs).", action)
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
	case "down_volumes":
		args = append(args, "down", "-v")
	case "restart":
		args = append(args, "restart")
	case "ps":
		args = append(args, "ps")
		timeout = defaultLogsTimeout
	case "build":
		args = append(args, "build")
		timeout = defaultComposeBuildTimeout
	case "pull":
		args = append(args, "pull")
		timeout = defaultComposeBuildTimeout
	case "logs":
		args = append(args, "logs", "--tail", "200", "--no-color")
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
	case "down_volumes":
		msg = "Compose-Stack inkl. Volumes wurde gestoppt und entfernt."
	case "restart":
		msg = "Compose-Stack wurde neu gestartet."
	case "ps":
		msg = "Compose-Stack-Status abgerufen."
	case "build":
		msg = "Compose-Images wurden gebaut."
	case "pull":
		msg = "Compose-Images wurden aktualisiert."
	case "logs":
		msg = "Compose-Stack-Logs abgerufen."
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

	if config.IsProtectedPath(absTarget) {
		return "", config.ErrProtectedPath
	}

	if !isComposeFilename(filepath.Base(absTarget)) {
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
	if config.IsProtectedPath(realTarget) {
		return "", config.ErrProtectedPath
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
