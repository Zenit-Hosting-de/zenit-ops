package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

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
	st := discoverBinary(ctx, c.ID(), c.Name(), c.binary)
	st.Models = curatedClaudeModels()
	return st
}

func (c *ClaudeCodeAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	// Claude Code's `-p` (--print) is a boolean flag; passing `-p -` causes Claude Code
	// to treat `-` as the literal 1-character prompt string instead of reading stdin!
	// For large prompts, explicit stdin mode, or prompts starting with `-`, pass `-p`
	// WITHOUT a positional prompt argument and pipe the full prompt over cmd.Stdin.
	useStdin := shouldUseStdinPrompt(req) || strings.HasPrefix(strings.TrimSpace(req.Prompt), "-")
	args := []string{"-p"}
	if !useStdin {
		args = append(args, req.Prompt)
	}
	args = append(args,
		"--output-format", "stream-json",
		"--verbose",
	)
	if sessionID := strings.TrimSpace(req.SessionID); sessionID != "" {
		args = append(args, "--resume", sessionID)
	}
	if req.ReadOnly {
		args = append(args, "--permission-mode", "plan", "--disallowedTools", "Edit,Write,NotebookEdit,Bash")
	} else {
		args = append(args, "--dangerously-skip-permissions")
	}
	if len(req.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(req.AllowedTools, ","))
	}
	model := strings.TrimSpace(req.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" && !slugEncodesEffort(model) {
		claudeEffort := strings.ToLower(effort)
		if claudeEffort == "xhigh" {
			claudeEffort = "high"
		}
		args = append(args, "--effort", claudeEffort)
	}
	args = append(args, req.ExtraArgs...)
	cmd := exec.CommandContext(ctx, c.binary, args...)
	if useStdin {
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	return cmd, nil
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

	if sessionID := extractSessionIDFromMap(obj); sessionID != "" {
		obj["sessionId"] = sessionID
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
		if strings.EqualFold(sub, "init") {
			obj["initEvent"] = true
		}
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
		errMsg := extractErrorMessage(obj, trimmed)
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
	msgID, _ := msgObj["id"].(string)
	sessionID := extractSessionIDFromMap(obj)
	var usage *UsageHint
	if msgObj != nil {
		usage = extractUsageFromMap(msgObj, "stream-json")
		if usage != nil {
			if usage.Model == "" {
				usage.Model = model
			}
			// Assistant events carry per-turn usage; the final "result" event carries
			// the session aggregate (IsAggregate=true).
			usage.IsAggregate = false
		}
	}

	var texts []string
	var toolNames []string
	var questions []map[string]any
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
						if isQuestionToolName(name) {
							if qs := extractQuestionsFromToolMap(block); len(qs) > 0 {
								questions = append(questions, qs...)
							}
						}
					}
				}
			}
		}
	}

	if len(toolNames) > 0 && len(texts) == 0 {
		data := map[string]any{"tools": toolNames, "model": model}
		if msgID != "" {
			data["messageId"] = msgID
		}
		if sessionID != "" {
			data["sessionId"] = sessionID
		}
		if len(questions) > 0 {
			data["questions"] = questions
		}
		return ParsedLine{
			EventType: bus.EventToolCall,
			ToolName:  strings.Join(toolNames, ", "),
			Message:   "Tool call: " + strings.Join(toolNames, ", "),
			Raw:       raw,
			Usage:     usage,
			Data:      data,
		}
	}

	msg := strings.Join(texts, "\n")
	if msg == "" {
		msg = raw
	}
	data := map[string]any{"model": model}
	if msgID != "" {
		data["messageId"] = msgID
	}
	if sessionID != "" {
		data["sessionId"] = sessionID
	}
	if len(questions) > 0 {
		data["questions"] = questions
	}
	return ParsedLine{
		EventType: bus.EventChat,
		Message:   msg,
		Raw:       raw,
		Usage:     usage,
		Data:      data,
	}
}

func parseClaudeResult(obj map[string]any, raw string) ParsedLine {
	if sessionID := extractSessionIDFromMap(obj); sessionID != "" {
		obj["sessionId"] = sessionID
	}
	obj["resultEvent"] = true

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
	if usage != nil {
		usage.IsAggregate = true
	}

	rawResultText, _ := obj["result"].(string)
	if rawResultText != "" {
		obj["finalResponse"] = rawResultText
	}
	resultText := rawResultText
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

// Run executes Claude Code non-interactively and reconciles turn-level "assistant" usage
// with the session-aggregate "result" usage so callers never double-count tokens/cost.
// If the process exits before emitting a "result" event, accumulated turn usage is flushed
// once at run completion as an aggregate fallback.
func (c *ClaudeCodeAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	if onLine == nil {
		return runNonInteractive(ctx, c, req, nil)
	}

	turnByMsgID := make(map[string]UsageHint)
	var anonTurns []UsageHint
	var lastModel string
	var lastSessionID string
	sawTurnUsage := false
	sawAggregateUsage := false

	sumTurns := func() UsageHint {
		agg := UsageHint{
			Model:       lastModel,
			Source:      "stream-json-turns",
			IsAggregate: true,
		}
		for _, u := range turnByMsgID {
			agg.InputTokens += u.InputTokens
			agg.OutputTokens += u.OutputTokens
			agg.CacheReadTokens += u.CacheReadTokens
			agg.CacheWriteTokens += u.CacheWriteTokens
			agg.CostUSD += u.CostUSD
			if agg.Model == "" && u.Model != "" {
				agg.Model = u.Model
			}
		}
		for _, u := range anonTurns {
			agg.InputTokens += u.InputTokens
			agg.OutputTokens += u.OutputTokens
			agg.CacheReadTokens += u.CacheReadTokens
			agg.CacheWriteTokens += u.CacheWriteTokens
			agg.CostUSD += u.CostUSD
			if agg.Model == "" && u.Model != "" {
				agg.Model = u.Model
			}
		}
		return agg
	}

	wrappedOnLine := func(parsed ParsedLine) {
		if sid := ExtractSessionID(parsed); sid != "" {
			lastSessionID = sid
		}
		if parsed.Usage != nil {
			if parsed.Usage.Model != "" {
				lastModel = parsed.Usage.Model
			}
			if parsed.Usage.IsAggregate {
				sawAggregateUsage = true
				u := *parsed.Usage
				if u.Model == "" && lastModel != "" {
					u.Model = lastModel
				}
				if sawTurnUsage && u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadTokens == 0 && u.CacheWriteTokens == 0 {
					tSum := sumTurns()
					u.InputTokens = tSum.InputTokens
					u.OutputTokens = tSum.OutputTokens
					u.CacheReadTokens = tSum.CacheReadTokens
					u.CacheWriteTokens = tSum.CacheWriteTokens
				}
				parsed.Usage = &u
				onLine(parsed)
				return
			}
			// Buffer per-turn assistant usage instead of emitting it immediately alongside
			// the session-aggregate result event (which previously caused ~2x double-counting).
			if parsed.EventType == bus.EventChat || parsed.EventType == bus.EventToolCall {
				sawTurnUsage = true
				msgID, _ := parsed.Data["messageId"].(string)
				if msgID != "" {
					turnByMsgID[msgID] = *parsed.Usage
				} else {
					anonTurns = append(anonTurns, *parsed.Usage)
				}
				parsed.Usage = nil
				onLine(parsed)
				return
			}
		}
		onLine(parsed)
	}

	err := runNonInteractive(ctx, c, req, wrappedOnLine)

	// If the session terminated (e.g. crash/timeout/cancel) without a final aggregate "result"
	// line, flush the deduplicated turn totals once so telemetry still captures actual spend.
	if !sawAggregateUsage && sawTurnUsage {
		fallbackUsage := sumTurns()
		agentName := req.AgentName
		data := map[string]any{"turnFallback": true, "model": fallbackUsage.Model}
		if lastSessionID != "" {
			data["sessionId"] = lastSessionID
		}
		onLine(ParsedLine{
			EventType: bus.EventMetric,
			AgentName: agentName,
			Message:   fmt.Sprintf("Tokens (turn-fallback): %d in / %d out", fallbackUsage.InputTokens, fallbackUsage.OutputTokens),
			Usage:     &fallbackUsage,
			Data:      data,
		})
	}
	return err
}
