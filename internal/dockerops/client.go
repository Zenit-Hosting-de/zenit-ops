package dockerops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	statusTimeout        = 4 * time.Second
	defaultListTimeout   = 10 * time.Second
	defaultLogsTimeout   = 15 * time.Second
	defaultActionTimeout = 30 * time.Second

	defaultLogTail = 120
	minLogTail     = 10
	maxLogTail     = 500

	maxCmdOutputBytes = 2 << 20 // 2 MiB

	dockerVersionFormat = "{{.Client.Version}}|{{.Server.Version}}"
	dockerPSFormat      = "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Ports}}\t{{.Label \"com.docker.compose.project\"}}\t{{.Label \"com.docker.compose.service\"}}"
)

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
	buf := &limitedBuffer{limit: maxCmdOutputBytes}
	cmd.Stdout = buf
	cmd.Stderr = buf
	err := cmd.Run()
	out := buf.String()
	if err != nil {
		if len(args) > 0 {
			sub := strings.TrimSpace(args[0])
			if sub != "" && !strings.Contains(sub, "=") && !isSensitiveInspectValue(sub) {
				return out, fmt.Errorf("%s %s: %w", name, sub, err)
			}
			return out, fmt.Errorf("%s [REDACTED]: %w", name, err)
		}
		return out, fmt.Errorf("%s: %w", name, err)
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
