package repochats

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// BuildResumeCommand builds a clean, copy-paste-ready shell command that switches into repoPath
// and starts or resumes the interactive CLI chat session for providerID.
func BuildResumeCommand(providerID, repoPath, sessionID, model, effort string) string {
	return buildResumeCommandWithBinary(providerID, "", repoPath, sessionID, model, effort)
}

func buildResumeCommandWithBinary(providerID, customBinary, repoPath, sessionID, model, effort string) string {
	_ = effort // Interactive resume commands stay flag-minimal for cross-version CLI compatibility.
	cliCmd := buildInteractiveCLICommand(providerID, customBinary, sessionID, model)
	rp := strings.TrimSpace(repoPath)
	if rp == "" {
		return cliCmd
	}
	return fmt.Sprintf("cd %s && %s", shellSingleQuote(rp), cliCmd)
}

func buildInteractiveCLICommand(providerID, customBinary, sessionID, model string) string {
	prov := strings.ToLower(strings.TrimSpace(providerID))
	sid := strings.TrimSpace(sessionID)
	mod := strings.TrimSpace(model)

	var parts []string
	switch prov {
	case "claude-code", "claude":
		parts = append(parts, "claude")
		if sid != "" {
			parts = append(parts, "--resume", shellArg(sid))
		}
		if mod != "" {
			parts = append(parts, "--model", shellArg(mod))
		}
	case "antigravity", "agy":
		parts = append(parts, "agy")
		if sid != "" {
			parts = append(parts, "--conversation", shellArg(sid))
		}
		if mod != "" {
			parts = append(parts, "--model", shellArg(mod))
		}
	case "codex":
		parts = append(parts, "codex")
		if sid != "" {
			parts = append(parts, "resume", shellArg(sid))
		}
		if mod != "" {
			parts = append(parts, "--model", shellArg(mod))
		}
	case "gemini-cli", "gemini":
		parts = append(parts, "gemini")
		if sid != "" {
			parts = append(parts, "--resume", shellArg(sid))
		}
		if mod != "" {
			parts = append(parts, "--model", shellArg(mod))
		}
	default:
		bin := strings.TrimSpace(customBinary)
		if bin == "" {
			bin = strings.TrimSpace(providerID)
		}
		if bin == "" || strings.EqualFold(bin, "custom") {
			bin = "custom"
		}
		parts = append(parts, shellArg(bin))
	}
	return strings.Join(parts, " ")
}

func (m *Manager) buildResumeCommand(providerID, repoPath, sessionID, model, effort string) string {
	customBin := ""
	if m != nil && m.registry != nil {
		if p, ok := m.registry.Get(strings.TrimSpace(providerID)); ok && p != nil {
			customBin = strings.TrimSpace(p.Binary())
		}
	}
	return buildResumeCommandWithBinary(providerID, customBin, repoPath, sessionID, model, effort)
}

// SetTerminalLauncher overrides the OS terminal launcher callback (primarily for unit tests).
func (m *Manager) SetTerminalLauncher(fn func(repoPath, title, command string) (terminal string, err error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.terminalLauncher = fn
}

func (m *Manager) getTerminalLauncher() func(repoPath, title, command string) (string, error) {
	m.mu.Lock()
	fn := m.terminalLauncher
	m.mu.Unlock()
	if fn != nil {
		return fn
	}
	return defaultLaunchTerminal
}

// OpenInTerminal opens (or prepares a copy-paste fallback for) an interactive native terminal
// window in the target layer's repository directory, resuming its native provider session if known.
func (m *Manager) OpenInTerminal(ws config.Workspace, layerID, providerOverride, modelOverride string) (TerminalLaunchResult, error) {
	m.mu.Lock()
	m.ensureWorkspaceChatsLocked(ws)
	targetID := strings.TrimSpace(layerID)
	if targetID == "" && len(ws.Layers) == 0 {
		targetID = "main"
	}
	wsSessions := m.sessions[ws.ID]
	sess, ok := wsSessions[targetID]
	if !ok || sess == nil {
		m.mu.Unlock()
		return TerminalLaunchResult{}, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", targetID)
	}
	snap := cloneSession(sess)
	m.mu.Unlock()

	effProvider := strings.TrimSpace(providerOverride)
	if effProvider == "" {
		effProvider = firstNonEmpty(snap.Provider, ws.DefaultProvider, "claude-code")
	}

	effSessionID := strings.TrimSpace(snap.ProviderSessionID)
	if providerOverride != "" && !strings.EqualFold(effProvider, snap.Provider) {
		// Never pass a session ID from one provider (e.g. Claude) to a different provider CLI.
		effSessionID = ""
	}

	effModel := strings.TrimSpace(modelOverride)
	if effModel == "" && strings.EqualFold(effProvider, snap.Provider) {
		effModel = strings.TrimSpace(snap.Model)
	}

	cmdStr := m.buildResumeCommand(effProvider, snap.RepoPath, effSessionID, effModel, snap.Effort)
	res := TerminalLaunchResult{
		LayerID:           snap.LayerID,
		RepoName:          snap.RepoName,
		RepoPath:          snap.RepoPath,
		Provider:          effProvider,
		ProviderSessionID: effSessionID,
		Command:           cmdStr,
	}

	title := fmt.Sprintf("Zenit Ops · %s (%s)", snap.RepoName, effProvider)
	launcher := m.getTerminalLauncher()
	termName, launchErr := launcher(snap.RepoPath, title, cmdStr)
	if launchErr != nil {
		res.Launched = false
		res.Error = launchErr.Error()
		return res, nil
	}

	res.Launched = true
	res.Terminal = termName
	return res, nil
}

// OpenMultipleInTerminals launches (or prepares commands for) interactive terminals across
// multiple selected repository layers. If layerIDs is empty, all non-read-only layers (or all
// layers when only read-only/single layers exist) are targeted in workspace layer order.
func (m *Manager) OpenMultipleInTerminals(ws config.Workspace, layerIDs []string, providerOverride, modelOverride string) ([]TerminalLaunchResult, error) {
	m.mu.Lock()
	ordered := m.ensureWorkspaceChatsLocked(ws)
	targets, err := resolveTargetLayerIDsLocked(ordered, m.sessions[ws.ID], layerIDs)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}

	results := make([]TerminalLaunchResult, 0, len(targets))
	for _, lid := range targets {
		res, openErr := m.OpenInTerminal(ws, lid, providerOverride, modelOverride)
		if openErr != nil {
			return nil, openErr
		}
		results = append(results, res)
	}
	return results, nil
}

func defaultLaunchTerminal(repoPath, title, command string) (string, error) {
	return launchTerminalForOS(runtime.GOOS, repoPath, title, command)
}

func launchTerminalForOS(goos, repoPath, title, command string) (string, error) {
	switch goos {
	case "darwin":
		script := fmt.Sprintf(
			"tell application \"Terminal\"\nactivate\ndo script \"%s\"\nend tell",
			escapeAppleScriptString(command),
		)
		cmd := exec.Command("osascript", "-e", script)
		if err := startDetachedTerminal(cmd, repoPath); err != nil {
			return "", fmt.Errorf("Terminal.app konnte nicht gestartet werden (%v). Kopiere den Befehl und starte ihn direkt im Terminal.", err)
		}
		return "Terminal.app", nil

	case "windows":
		winCmd := stripLeadingUnixCD(command)
		if wtPath, err := exec.LookPath("wt.exe"); err == nil {
			args := []string{}
			if strings.TrimSpace(repoPath) != "" {
				args = append(args, "-d", repoPath)
			}
			if strings.TrimSpace(title) != "" {
				args = append(args, "--title", title)
			}
			args = append(args, "cmd", "/K", winCmd)
			if err := startDetachedTerminal(exec.Command(wtPath, args...), repoPath); err == nil {
				return "wt.exe", nil
			}
		}
		if cmdPath, err := exec.LookPath("cmd.exe"); err == nil {
			args := []string{"/c", "start", title}
			if strings.TrimSpace(repoPath) != "" {
				args = append(args, "/D", repoPath)
			}
			args = append(args, "cmd", "/K", winCmd)
			if err := startDetachedTerminal(exec.Command(cmdPath, args...), repoPath); err == nil {
				return "cmd.exe", nil
			}
		}
		return "", errors.New("Kein Windows-Terminal (wt.exe oder cmd.exe) gefunden. Kopiere den Befehl und starte ihn direkt in deinem Terminal.")

	default: // linux and other unix desktops
		if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
			return "", errors.New("Kein lokales Desktop-Display erkannt (Headless/SSH-Umgebung). Kopiere den Befehl und starte ihn direkt in deinem Terminal.")
		}

		shellWrapper := command + `; exec "${SHELL:-sh}"`
		type candidate struct {
			name string
			args func(bin string) []string
		}
		candidates := []candidate{
			{
				name: "ghostty",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "--title="+title)
					}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--working-directory="+repoPath)
					}
					a = append(a, "-e", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "kitty",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "--title", title)
					}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--directory", repoPath)
					}
					a = append(a, "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "alacritty",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "--title", title)
					}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--working-directory", repoPath)
					}
					a = append(a, "-e", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "wezterm",
				args: func(_ string) []string {
					a := []string{"start"}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--cwd", repoPath)
					}
					a = append(a, "--", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "konsole",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--workdir", repoPath)
					}
					a = append(a, "-e", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "gnome-terminal",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "--title="+title)
					}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--working-directory="+repoPath)
					}
					a = append(a, "--", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "xfce4-terminal",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "--title="+title)
					}
					if strings.TrimSpace(repoPath) != "" {
						a = append(a, "--working-directory="+repoPath)
					}
					a = append(a, "-x", "sh", "-lc", shellWrapper)
					return a
				},
			},
			{
				name: "x-terminal-emulator",
				args: func(_ string) []string {
					return []string{"-e", "sh", "-lc", shellWrapper}
				},
			},
			{
				name: "xterm",
				args: func(_ string) []string {
					var a []string
					if strings.TrimSpace(title) != "" {
						a = append(a, "-T", title)
					}
					a = append(a, "-e", "sh", "-lc", shellWrapper)
					return a
				},
			},
		}

		for _, c := range candidates {
			binPath, err := exec.LookPath(c.name)
			if err != nil {
				continue
			}
			cmd := exec.Command(binPath, c.args(binPath)...)
			if err := startDetachedTerminal(cmd, repoPath); err == nil {
				return c.name, nil
			}
		}

		return "", errors.New("Kein unterstützter Terminal-Emulator gefunden (ghostty, kitty, alacritty, wezterm, konsole, gnome-terminal, xfce4-terminal, x-terminal-emulator, xterm). Kopiere den Befehl und starte ihn direkt in deinem Terminal.")
	}
}

func startDetachedTerminal(cmd *exec.Cmd, repoPath string) error {
	if rp := strings.TrimSpace(repoPath); rp != "" {
		if info, err := os.Stat(rp); err == nil && info.IsDir() {
			cmd.Dir = rp
		}
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shellArg(s string) string {
	if s == "" {
		return "''"
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.' || r == ':' || r == '/' || r == '@' || r == '+':
		default:
			return shellSingleQuote(s)
		}
	}
	return s
}

func escapeAppleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func stripLeadingUnixCD(command string) string {
	const sep = " && "
	if strings.HasPrefix(command, "cd ") {
		if idx := strings.Index(command, sep); idx >= 0 {
			return strings.TrimSpace(command[idx+len(sep):])
		}
	}
	return command
}
