package providers

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// --- 3. Codex CLI Adapter (codex) ---

type CodexAdapter struct {
	binary string
}

func NewCodexAdapter() *CodexAdapter {
	return &CodexAdapter{binary: "codex"}
}

func (c *CodexAdapter) ID() string     { return "codex" }
func (c *CodexAdapter) Name() string   { return "Codex CLI" }
func (c *CodexAdapter) Binary() string { return c.binary }

func (c *CodexAdapter) Discover(ctx context.Context) ProviderStatus {
	st := discoverBinary(ctx, c.ID(), c.Name(), c.binary)
	st.Models = curatedCodexModels()
	return st
}

func (c *CodexAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	var args []string
	if sessionID := strings.TrimSpace(req.SessionID); sessionID != "" {
		args = []string{"exec", "resume", sessionID, "--json"}
	} else {
		args = []string{"exec", "--json"}
	}
	if req.ReadOnly {
		args = append(args, "--sandbox", "read-only")
	} else {
		args = append(args, "--full-auto")
	}
	model := strings.TrimSpace(req.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" && !slugEncodesEffort(model) {
		args = append(args, "-c", "model_reasoning_effort="+strings.ToLower(effort))
	}
	// Place ExtraArgs before the positional prompt so CLI flags are parsed properly.
	args = append(args, req.ExtraArgs...)
	useStdin := shouldUseStdinPrompt(req)
	if useStdin {
		args = append(args, "-")
	} else {
		args = append(args, req.Prompt)
	}
	cmd := exec.CommandContext(ctx, c.binary, args...)
	if useStdin {
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	return cmd, nil
}

func (c *CodexAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return parseGenericOrJSONLine(line, isStderr, "codex")
}

func (c *CodexAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	return runNonInteractive(ctx, c, req, onLine)
}

// --- 4. Gemini CLI Adapter (gemini) ---

type GeminiCLIAdapter struct {
	binary string
}

func NewGeminiCLIAdapter() *GeminiCLIAdapter {
	return &GeminiCLIAdapter{binary: "gemini"}
}

func (g *GeminiCLIAdapter) ID() string     { return "gemini-cli" }
func (g *GeminiCLIAdapter) Name() string   { return "Gemini CLI" }
func (g *GeminiCLIAdapter) Binary() string { return g.binary }

func (g *GeminiCLIAdapter) Discover(ctx context.Context) ProviderStatus {
	st := discoverBinary(ctx, g.ID(), g.Name(), g.binary)
	st.Models = curatedGeminiCLIModels()
	return st
}

func (g *GeminiCLIAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	useStdin := shouldUseStdinPrompt(req)
	promptArg := req.Prompt
	if useStdin {
		// Gemini CLI reads piped stdin in headless mode when -p "" is passed.
		promptArg = ""
	}
	args := []string{"-p", promptArg, "--output-format", "stream-json"}
	if sessionID := strings.TrimSpace(req.SessionID); sessionID != "" {
		args = append(args, "--resume", sessionID)
	}
	if !req.ReadOnly {
		args = append(args, "--yolo")
	}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	if req.ReadOnly {
		for _, a := range req.ExtraArgs {
			lower := strings.ToLower(strings.TrimSpace(a))
			if lower == "--yolo" || lower == "-y" || strings.HasPrefix(lower, "--approval-mode=yolo") {
				continue
			}
			args = append(args, a)
		}
	} else {
		args = append(args, req.ExtraArgs...)
	}
	cmd := exec.CommandContext(ctx, g.binary, args...)
	if useStdin {
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	return cmd, nil
}

func (g *GeminiCLIAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return parseGenericOrJSONLine(line, isStderr, "gemini-cli")
}

func (g *GeminiCLIAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	return runNonInteractive(ctx, g, req, onLine)
}

// --- 5. Custom CLI Adapter ---

type CustomAdapter struct {
	cfg config.CustomProviderConfig
}

func NewCustomAdapter(cfg config.CustomProviderConfig) *CustomAdapter {
	if strings.TrimSpace(cfg.Label) == "" {
		cfg.Label = "Custom CLI"
	}
	return &CustomAdapter{cfg: cfg}
}

func (c *CustomAdapter) ID() string     { return "custom" }
func (c *CustomAdapter) Name() string   { return c.cfg.Label }
func (c *CustomAdapter) Binary() string { return c.cfg.Command }

func (c *CustomAdapter) Discover(ctx context.Context) ProviderStatus {
	st := discoverBinary(ctx, c.ID(), c.Name(), c.cfg.Command)
	st.Models = []ModelOption{}
	return st
}

func (c *CustomAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	if strings.TrimSpace(c.cfg.Command) == "" {
		return nil, errors.New("custom provider command is not configured")
	}
	modelVal := strings.TrimSpace(req.Model)
	effortVal := strings.TrimSpace(req.Effort)
	readonlyVal := "false"
	if req.ReadOnly {
		readonlyVal = "true"
	}

	var args []string
	promptReplaced := false
	useStdin := false

	expandArg := func(a string) {
		// Drop standalone empty {{model}} / {{effort}} placeholders along with a preceding flag.
		if a == "{{model}}" && modelVal == "" {
			if len(args) > 0 && strings.HasPrefix(args[len(args)-1], "-") {
				args = args[:len(args)-1]
			}
			return
		}
		if a == "{{effort}}" && effortVal == "" {
			if len(args) > 0 && strings.HasPrefix(args[len(args)-1], "-") {
				args = args[:len(args)-1]
			}
			return
		}

		replaced := strings.ReplaceAll(a, "{{model}}", modelVal)
		replaced = strings.ReplaceAll(replaced, "{{effort}}", effortVal)
		replaced = strings.ReplaceAll(replaced, "{{readonly}}", readonlyVal)

		if strings.Contains(replaced, "{{prompt}}") {
			promptReplaced = true
			if req.PromptViaStdin && replaced == "{{prompt}}" {
				useStdin = true
				return
			}
			replaced = strings.ReplaceAll(replaced, "{{prompt}}", req.Prompt)
		}
		args = append(args, replaced)
	}

	for _, a := range c.cfg.NonInteractiveFlags {
		expandArg(a)
	}
	for _, a := range c.cfg.Args {
		expandArg(a)
	}
	if !promptReplaced && req.Prompt != "" {
		if shouldUseStdinPrompt(req) {
			useStdin = true
		} else {
			args = append(args, req.Prompt)
		}
	}
	args = append(args, req.ExtraArgs...)
	cmd := exec.CommandContext(ctx, c.cfg.Command, args...)
	if useStdin {
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	return cmd, nil
}

func (c *CustomAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return parseGenericOrJSONLine(line, isStderr, "custom")
}

func (c *CustomAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	if len(c.cfg.Env) > 0 {
		if req.Env == nil {
			req.Env = make(map[string]string, len(c.cfg.Env))
		}
		for k, v := range c.cfg.Env {
			req.Env[k] = v
		}
	}
	return runNonInteractive(ctx, c, req, onLine)
}
