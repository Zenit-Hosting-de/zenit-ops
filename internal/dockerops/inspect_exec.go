package dockerops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

const (
	maxExecArgs = 64

	dockerStatsFormat = "{{.ID}}\t{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.NetIO}}\t{{.BlockIO}}\t{{.PIDs}}"
)

var (
	reInspectURICreds        = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)
	reInspectSecretVal       = regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{10,}|glpat-[A-Za-z0-9_-]{20,}|(?:sk|rk)_live_[A-Za-z0-9]{16,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|xox[baprs]-[A-Za-z0-9-]{10,}|-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----|(?i:\bbearer\s+\S+))`)
	reInspectSecretHeader    = regexp.MustCompile(`(?i)\b(?:authorization|proxy-authorization|x-api-key|api-key|cookie|set-cookie)\s*:\s*\S+`)
	reInspectCmdSecretAssign = regexp.MustCompile(`(?i)\b[A-Z0-9_]*(?:TOKEN|SECRET|KEY|PASS|PWD|AUTH|CREDENTIAL|DSN|DATABASE_URL|CONNECTION_STRING|SESSION_SECRET|SESSION_TOKEN|HMAC|BEARER|PRIVATE|COOKIE|JWT|CERT|WEBHOOK)[A-Z0-9_]*\s*=\s*\S+`)
	reDestructiveRM          = regexp.MustCompile(`\brm\s+(?:--?[a-z-]+\s+)*(?:-(?:[a-z]*r[a-z]*f[a-z]*|[a-z]*f[a-z]*r[a-z]*)|(?:-[a-z]*r[a-z]*|--recursive)\s+(?:-[a-z]*f[a-z]*|--force)|(?:-[a-z]*f[a-z]*|--force)\s+(?:-[a-z]*r[a-z]*|--recursive))(?:\s+--?[a-z-]*)*\s+['"]?(?:/+\*|/+(?:$|[\s;|&'")]))`)
)

var inspectSecretKeyTokens = []string{
	"TOKEN", "SECRET", "KEY", "PASS", "PWD", "AUTH",
	"CREDENTIAL", "DSN", "DATABASE_URL", "CONNECTION_STRING",
	"SESSION_SECRET", "SESSION_TOKEN", "HMAC", "BEARER",
	"PRIVATE", "COOKIE", "JWT", "CERT", "WEBHOOK",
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
	cmdParts = redactInspectCommand(cmdParts)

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

func isSensitiveInspectKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range inspectSecretKeyTokens {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	return false
}

func isSensitiveInspectValue(val string) bool {
	if val == "" {
		return false
	}
	return reInspectURICreds.MatchString(val) || reInspectSecretVal.MatchString(val) || reInspectSecretHeader.MatchString(val)
}

func isSensitiveInspectEnv(key, val string) bool {
	return isSensitiveInspectKey(key) || isSensitiveInspectValue(val)
}

func redactInspectCommand(parts []string) []string {
	if len(parts) == 0 {
		return parts
	}
	redacted := make([]string, len(parts))
	redactNext := false
	for i, arg := range parts {
		if redactNext {
			redacted[i] = "[REDACTED]"
			redactNext = false
			continue
		}

		trimmedLower := strings.ToLower(strings.TrimSpace(arg))
		endsWithBearer := trimmedLower == "bearer" || strings.HasSuffix(trimmedLower, " bearer")

		if eqIdx := strings.IndexByte(arg, '='); eqIdx > 0 {
			key := arg[:eqIdx]
			val := arg[eqIdx+1:]
			if !strings.ContainsAny(key, " \t\n") {
				normKey := strings.ReplaceAll(strings.TrimLeft(key, "-"), "-", "_")
				if isSensitiveInspectEnv(normKey, val) {
					redacted[i] = key + "=[REDACTED]"
					continue
				}
			} else if isSensitiveInspectValue(arg) || reInspectCmdSecretAssign.MatchString(arg) {
				redacted[i] = "[REDACTED]"
				redactNext = endsWithBearer
				continue
			}
		}

		if isSensitiveInspectValue(arg) || reInspectCmdSecretAssign.MatchString(arg) {
			redacted[i] = "[REDACTED]"
			redactNext = endsWithBearer
			continue
		}

		redacted[i] = arg
		if endsWithBearer {
			redactNext = true
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 2 && !strings.ContainsRune(arg, '=') {
			normFlag := strings.ReplaceAll(strings.TrimLeft(arg, "-"), "-", "_")
			if isSensitiveInspectKey(normFlag) {
				redactNext = true
			}
		}
	}
	return redacted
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
			if a == "--" {
				break
			}
			if a == "--interactive" || (len(a) >= 2 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a[1:], 'i')) {
				return nil, errors.New("Interaktive Shell-Flags (-i/--interactive) sind bei non-interactive exec nicht erlaubt.")
			}
		}
	}

	joined := strings.ToLower(strings.Join(cleaned, " "))
	if strings.Contains(joined, ":(){") || reDestructiveRM.MatchString(joined) {
		return nil, errors.New("Destruktiver Befehl wurde aus Sicherheitsgründen blockiert.")
	}

	return cleaned, nil
}
