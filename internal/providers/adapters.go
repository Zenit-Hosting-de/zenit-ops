package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// --- 1. Antigravity Adapter (agy) ---

type AntigravityAdapter struct {
	binary string
}

func NewAntigravityAdapter() *AntigravityAdapter {
	return &AntigravityAdapter{binary: "agy"}
}

func (a *AntigravityAdapter) ID() string     { return "antigravity" }
func (a *AntigravityAdapter) Name() string   { return "Antigravity" }
func (a *AntigravityAdapter) Binary() string { return a.binary }

func (a *AntigravityAdapter) Discover(ctx context.Context) ProviderStatus {
	return discoverBinary(ctx, a.ID(), a.Name(), a.binary)
}

func (a *AntigravityAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	args := []string{"run", "--non-interactive", "--prompt", req.Prompt}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	args = append(args, req.ExtraArgs...)
	return exec.CommandContext(ctx, a.binary, args...), nil
}

func (a *AntigravityAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return parseGenericOrJSONLine(line, isStderr, "antigravity")
}

func (a *AntigravityAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	return runNonInteractive(ctx, a, req, onLine)
}

// --- 2. Claude Code Adapter (claude --output-format stream-json) ---

type ClaudeCodeAdapter struct {
	binary string
}

func NewClaudeCodeAdapter() *ClaudeCodeAdapter {
	return &ClaudeCodeAdapter{binary: "claude"}
}

func (c *ClaudeCodeAdapter) ID() string     { return "claude-code" }
func (c *ClaudeCodeAdapter) Name() string   { return "Claude Code" }
func (c *ClaudeCodeAdapter) Binary() string { return c.binary }

func (c *ClaudeCodeAdapter) Discover(ctx context.Context) ProviderStatus {
	return discoverBinary(ctx, c.ID(), c.Name(), c.binary)
}

func (c *ClaudeCodeAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	args := []string{
		"-p", req.Prompt,
		"--output-format", "stream-json",
		"--verbose",
		"--dangerously-skip-permissions",
	}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	args = append(args, req.ExtraArgs...)
	return exec.CommandContext(ctx, c.binary, args...), nil
}

// ParseStreamLine parses Claude Code's `--output-format stream-json` NDJSON events.
func (c *ClaudeCodeAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	trimmed := strings.TrimSpace(line)
	if isStderr {
		return ParsedLine{
			EventType: bus.EventStderr,
			Message:   trimmed,
			Raw:       line,
		}
	}
	if !strings.HasPrefix(trimmed, "{") {
		return ParsedLine{
			EventType: bus.EventStdout,
			Message:   line,
			Raw:       line,
		}
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return ParsedLine{
			EventType: bus.EventStdout,
			Message:   line,
			Raw:       line,
		}
	}

	msgType, _ := obj["type"].(string)
	switch msgType {
	case "assistant":
		return parseClaudeAssistant(obj, line)
	case "result":
		return parseClaudeResult(obj, line)
	case "system":
		sub, _ := obj["subtype"].(string)
		model, _ := obj["model"].(string)
		msg := fmt.Sprintf("Claude session %s", sub)
		if model != "" {
			msg += fmt.Sprintf(" (%s)", model)
		}
		return ParsedLine{
			EventType: bus.EventTask,
			Message:   msg,
			Raw:       line,
			Data:      obj,
		}
	case "error":
		errMsg, _ := obj["error"].(string)
		if errMsg == "" {
			errMsg = trimmed
		}
		return ParsedLine{
			EventType: bus.EventError,
			Message:   errMsg,
			Raw:       line,
			Data:      obj,
		}
	default:
		// Check for embedded usage or text
		if u := extractUsageFromMap(obj, "stream-json"); u != nil {
			return ParsedLine{
				EventType: bus.EventMetric,
				Message:   fmt.Sprintf("Tokens: %d in / %d out", u.InputTokens, u.OutputTokens),
				Raw:       line,
				Usage:     u,
				Data:      obj,
			}
		}
		return ParsedLine{
			EventType: bus.EventStdout,
			Message:   trimmed,
			Raw:       line,
			Data:      obj,
		}
	}
}

func parseClaudeAssistant(obj map[string]any, raw string) ParsedLine {
	msgObj, _ := obj["message"].(map[string]any)
	model, _ := msgObj["model"].(string)
	var usage *UsageHint
	if msgObj != nil {
		usage = extractUsageFromMap(msgObj, "stream-json")
		if usage != nil && usage.Model == "" {
			usage.Model = model
		}
	}

	var texts []string
	var toolNames []string
	if msgObj != nil {
		if content, ok := msgObj["content"].([]any); ok {
			for _, item := range content {
				block, ok := item.(map[string]any)
				if !ok {
					continue
				}
				bType, _ := block["type"].(string)
				switch bType {
				case "text":
					if t, ok := block["text"].(string); ok && strings.TrimSpace(t) != "" {
						texts = append(texts, t)
					}
				case "tool_use":
					if name, ok := block["name"].(string); ok {
						toolNames = append(toolNames, name)
					}
				}
			}
		}
	}

	if len(toolNames) > 0 && len(texts) == 0 {
		return ParsedLine{
			EventType: bus.EventToolCall,
			ToolName:  strings.Join(toolNames, ", "),
			Message:   "Tool call: " + strings.Join(toolNames, ", "),
			Raw:       raw,
			Usage:     usage,
			Data:      map[string]any{"tools": toolNames, "model": model},
		}
	}

	msg := strings.Join(texts, "\n")
	if msg == "" {
		msg = raw
	}
	return ParsedLine{
		EventType: bus.EventChat,
		Message:   msg,
		Raw:       raw,
		Usage:     usage,
		Data:      map[string]any{"model": model},
	}
}

func parseClaudeResult(obj map[string]any, raw string) ParsedLine {
	usage := extractUsageFromMap(obj, "stream-json")
	if cost := floatFromAny(obj["total_cost_usd"]); cost > 0 {
		if usage == nil {
			usage = &UsageHint{Source: "stream-json"}
		}
		usage.CostUSD = cost
	} else if cost := floatFromAny(obj["cost_usd"]); cost > 0 {
		if usage == nil {
			usage = &UsageHint{Source: "stream-json"}
		}
		usage.CostUSD = cost
	}

	resultText, _ := obj["result"].(string)
	isErr, _ := obj["is_error"].(bool)
	evType := bus.EventHandoff
	if isErr {
		evType = bus.EventError
	}
	if resultText == "" && usage != nil {
		resultText = fmt.Sprintf("Run completed (%d in / %d out tokens, $%.4f)", usage.InputTokens, usage.OutputTokens, usage.CostUSD)
	}
	return ParsedLine{
		EventType: evType,
		Message:   resultText,
		Raw:       raw,
		Usage:     usage,
		Data:      obj,
	}
}

func (c *ClaudeCodeAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	return runNonInteractive(ctx, c, req, onLine)
}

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
	return discoverBinary(ctx, c.ID(), c.Name(), c.binary)
}

func (c *CodexAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	args := []string{"exec", "--json", "--full-auto"}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	args = append(args, req.Prompt)
	args = append(args, req.ExtraArgs...)
	return exec.CommandContext(ctx, c.binary, args...), nil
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
	return discoverBinary(ctx, g.ID(), g.Name(), g.binary)
}

func (g *GeminiCLIAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	args := []string{"-p", req.Prompt, "--output-format", "stream-json", "--yolo"}
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}
	args = append(args, req.ExtraArgs...)
	return exec.CommandContext(ctx, g.binary, args...), nil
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
	return discoverBinary(ctx, c.ID(), c.Name(), c.cfg.Command)
}

func (c *CustomAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	if strings.TrimSpace(c.cfg.Command) == "" {
		return nil, errors.New("custom provider command is not configured")
	}
	var args []string
	args = append(args, c.cfg.NonInteractiveFlags...)
	promptReplaced := false
	for _, a := range c.cfg.Args {
		if strings.Contains(a, "{{prompt}}") {
			args = append(args, strings.ReplaceAll(a, "{{prompt}}", req.Prompt))
			promptReplaced = true
		} else {
			args = append(args, a)
		}
	}
	if !promptReplaced && req.Prompt != "" {
		args = append(args, req.Prompt)
	}
	args = append(args, req.ExtraArgs...)
	cmd := exec.CommandContext(ctx, c.cfg.Command, args...)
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

// --- Shared JSON/text line parser for Codex, Gemini, Antigravity & Custom ---

func parseGenericOrJSONLine(line string, isStderr bool, source string) ParsedLine {
	trimmed := strings.TrimSpace(line)
	if isStderr {
		return ParsedLine{
			EventType: bus.EventStderr,
			Message:   trimmed,
			Raw:       line,
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
			usage := extractUsageFromMap(obj, source+"-json")
			evType := bus.EventStdout
			msg := ""

			t, _ := obj["type"].(string)
			switch {
			case strings.Contains(t, "tool"):
				evType = bus.EventToolCall
			case t == "message" || t == "assistant" || t == "response" || t == "item.completed":
				evType = bus.EventChat
			case t == "error":
				evType = bus.EventError
			case t == "turn.completed" || t == "result":
				evType = bus.EventHandoff
			}

			for _, key := range []string{"text", "content", "message", "delta", "result", "error"} {
				if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
					msg = s
					break
				}
			}
			if msg == "" {
				if item, ok := obj["item"].(map[string]any); ok {
					if s, ok := item["text"].(string); ok && strings.TrimSpace(s) != "" {
						msg = s
					}
				}
			}
			if msg == "" && usage != nil {
				evType = bus.EventMetric
				msg = fmt.Sprintf("Usage: %d in / %d out (cache: %d)", usage.InputTokens, usage.OutputTokens, usage.CacheReadTokens+usage.CacheWriteTokens)
			}
			if msg == "" {
				msg = trimmed
			}
			return ParsedLine{
				EventType: evType,
				Message:   msg,
				Raw:       line,
				Usage:     usage,
				Data:      obj,
			}
		}
	}
	return ParsedLine{
		EventType: bus.EventStdout,
		Message:   line,
		Raw:       line,
	}
}

func extractUsageFromMap(obj map[string]any, source string) *UsageHint {
	if obj == nil {
		return nil
	}
	// Check nested "usage", "usageMetadata", or "stats"
	candidates := []map[string]any{obj}
	for _, key := range []string{"usage", "usageMetadata", "stats"} {
		if sub, ok := obj[key].(map[string]any); ok {
			candidates = append(candidates, sub)
			if tokSub, ok := sub["tokens"].(map[string]any); ok {
				candidates = append(candidates, tokSub)
			}
		}
	}

	var u UsageHint
	found := false
	for _, m := range candidates {
		if v := int64FromAny(m["input_tokens"]); v > 0 {
			u.InputTokens = v
			found = true
		} else if v := int64FromAny(m["prompt_tokens"]); v > 0 {
			u.InputTokens = v
			found = true
		} else if v := int64FromAny(m["promptTokenCount"]); v > 0 {
			u.InputTokens = v
			found = true
		} else if v := int64FromAny(m["input"]); v > 0 {
			u.InputTokens = v
			found = true
		}

		if v := int64FromAny(m["output_tokens"]); v > 0 {
			u.OutputTokens = v
			found = true
		} else if v := int64FromAny(m["completion_tokens"]); v > 0 {
			u.OutputTokens = v
			found = true
		} else if v := int64FromAny(m["candidatesTokenCount"]); v > 0 {
			u.OutputTokens = v
			found = true
		} else if v := int64FromAny(m["output"]); v > 0 {
			u.OutputTokens = v
			found = true
		}

		if v := int64FromAny(m["cache_read_input_tokens"]); v > 0 {
			u.CacheReadTokens = v
			found = true
		} else if v := int64FromAny(m["cached_input_tokens"]); v > 0 {
			u.CacheReadTokens = v
			found = true
		} else if v := int64FromAny(m["cachedContentTokenCount"]); v > 0 {
			u.CacheReadTokens = v
			found = true
		} else if v := int64FromAny(m["cached"]); v > 0 {
			u.CacheReadTokens = v
			found = true
		}

		if v := int64FromAny(m["cache_creation_input_tokens"]); v > 0 {
			u.CacheWriteTokens = v
			found = true
		}

		if c := floatFromAny(m["total_cost_usd"]); c > 0 {
			u.CostUSD = c
			found = true
		} else if c := floatFromAny(m["cost_usd"]); c > 0 {
			u.CostUSD = c
			found = true
		}

		if model, ok := m["model"].(string); ok && model != "" && u.Model == "" {
			u.Model = model
		}
	}

	if !found {
		return nil
	}
	u.Source = source
	return &u
}

func int64FromAny(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}

func floatFromAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}
