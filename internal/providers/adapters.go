package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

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
	st := discoverBinary(ctx, a.ID(), a.Name(), a.binary)
	curated := curatedAntigravityModels()
	if st.Found && st.ResolvedPath != "" {
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(probeCtx, st.ResolvedPath, "models")
		cmd.Stdin = nil
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err == nil && stdout.Len() > 0 {
			discovered := ParseAgyModelsOutput(stdout.String())
			st.Models = MergeModels(curated, discovered)
			return st
		}
	}
	st.Models = curated
	return st
}

func hasOutputFormatFlag(args []string) bool {
	return hasCLIFlag(args, "--output-format", "-output-format")
}

func hasCLIFlag(args []string, names ...string) bool {
	for _, arg := range args {
		trimmed := strings.TrimSpace(arg)
		for _, name := range names {
			if trimmed == name || strings.HasPrefix(trimmed, name+"=") {
				return true
			}
		}
	}
	return false
}

func (a *AntigravityAdapter) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	useStdin := req.Prompt != "" && (req.PromptViaStdin || len(req.Prompt) > antigravityArgvLimit())
	var args []string
	if !useStdin {
		// NEVER pass `-p -`: agy treats `-` as the literal prompt string and ignores stdin.
		// If the prompt starts with `-`, use `--prompt=<value>` so CLI flag parsing cannot
		// confuse a leading dash (e.g. YAML frontmatter `---`) with another option flag.
		if strings.HasPrefix(req.Prompt, "-") {
			args = append(args, "--prompt="+req.Prompt)
		} else {
			args = append(args, "-p", req.Prompt)
		}
	}
	if !hasOutputFormatFlag(req.ExtraArgs) {
		args = append(args, "--output-format", "stream-json")
	}
	// Run headless Antigravity sessions in Turbo / autonomous mode
	// (`--dangerously-skip-permissions`) unless the caller specifies `--sandbox`
	// or opts out via `ZENIT_AGY_NO_TURBO=1`.
	// Do NOT pass `--mode auto` automatically: many accounts emit a stderr warning
	// ("--mode auto is not available for this account") while
	// `--dangerously-skip-permissions` already sets permission_mode=always-proceed.
	noTurbo := strings.EqualFold(strings.TrimSpace(req.Env["ZENIT_AGY_NO_TURBO"]), "1") ||
		strings.EqualFold(strings.TrimSpace(req.Env["ZENIT_AGY_NO_TURBO"]), "true")
	extraArgs := req.ExtraArgs
	if req.ReadOnly {
		extraArgs = nil
		for _, a := range req.ExtraArgs {
			if hasCLIFlag([]string{a}, "--dangerously-skip-permissions", "-dangerously-skip-permissions") {
				continue
			}
			extraArgs = append(extraArgs, a)
		}
		if !hasCLIFlag(extraArgs, "--sandbox", "-sandbox") {
			args = append(args, "--sandbox")
		}
	} else if !noTurbo && !hasCLIFlag(req.ExtraArgs, "--sandbox", "-sandbox") {
		if !hasCLIFlag(req.ExtraArgs, "--dangerously-skip-permissions") {
			args = append(args, "--dangerously-skip-permissions")
		}
	}
	model := strings.TrimSpace(req.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" && !slugEncodesEffort(model) {
		args = append(args, "--effort", effort)
	}
	if sessionID := strings.TrimSpace(req.SessionID); sessionID != "" {
		args = append(args, "--conversation", sessionID)
	}
	args = append(args, extraArgs...)
	cmd := exec.CommandContext(ctx, a.binary, args...)
	if useStdin {
		// Per Antigravity CLI headless docs: omit `-p` when piping the prompt on stdin.
		cmd.Stdin = strings.NewReader(req.Prompt)
	}
	return cmd, nil
}

func (a *AntigravityAdapter) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return parseAntigravityStreamLine(line, isStderr)
}

// Run executes Antigravity CLI non-interactively and reconciles per-step stream-json usage
// with the cumulative terminal "result" event so callers never double-count tokens.
func (a *AntigravityAdapter) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	if onLine == nil {
		return runNonInteractive(ctx, a, req, nil)
	}

	stepByIndex := make(map[int64]UsageHint)
	var anonSteps []UsageHint
	var lastModel string
	var lastSessionID string
	var lastStepStatusSig string
	sawStepUsage := false
	sawAggregateUsage := false

	// Coalesce streaming text_delta token fragments into complete newline-delimited lines
	// so line-oriented consumers (pipeline SUMMARY:, STATUS:, JSON plan parsers) never see
	// words or JSON keys split across artificial newlines.
	var deltaBuf strings.Builder
	var deltaMeta ParsedLine
	flushDelta := func() {
		if deltaBuf.Len() == 0 {
			return
		}
		rem := strings.TrimSuffix(deltaBuf.String(), "\r")
		deltaBuf.Reset()
		emit := deltaMeta
		emit.EventType = bus.EventStdout
		emit.Message = rem
		emit.Usage = nil
		onLine(emit)
	}
	emitDeltaChunk := func(parsed ParsedLine) {
		if parsed.Message == "" {
			return
		}
		deltaMeta = parsed
		deltaBuf.WriteString(parsed.Message)
		s := deltaBuf.String()
		for {
			idx := strings.IndexByte(s, '\n')
			if idx < 0 {
				break
			}
			lineText := strings.TrimSuffix(s[:idx], "\r")
			emit := deltaMeta
			emit.EventType = bus.EventStdout
			emit.Message = lineText
			emit.Usage = nil
			onLine(emit)
			s = s[idx+1:]
		}
		deltaBuf.Reset()
		deltaBuf.WriteString(s)
	}

	sumSteps := func() UsageHint {
		agg := UsageHint{
			Model:       lastModel,
			Source:      "antigravity-stream-json-steps",
			IsAggregate: true,
		}
		for _, u := range stepByIndex {
			agg.InputTokens += u.InputTokens
			agg.OutputTokens += u.OutputTokens
			agg.CacheReadTokens += u.CacheReadTokens
			agg.CacheWriteTokens += u.CacheWriteTokens
			agg.CostUSD += u.CostUSD
			if agg.Model == "" && u.Model != "" {
				agg.Model = u.Model
			}
		}
		for _, u := range anonSteps {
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
		if parsed.Data != nil {
			if m, ok := parsed.Data["model"].(string); ok && strings.TrimSpace(m) != "" {
				lastModel = strings.TrimSpace(m)
			}
		}
		isDelta := parsed.EventType == bus.EventStdout && parsed.Data != nil && parsed.Data["delta"] == true
		isStepStatus := parsed.Data != nil && parsed.Data["stepStatus"] == true
		if isStepStatus && parsed.Message != "" {
			sig := fmt.Sprintf("%v|%v|%v|%s", parsed.Data["stepIndex"], parsed.Data["stepType"], parsed.Data["state"], parsed.Message)
			if sig == lastStepStatusSig {
				parsed.Message = ""
			} else {
				lastStepStatusSig = sig
			}
		} else if parsed.Message != "" {
			lastStepStatusSig = ""
		}

		if parsed.Usage != nil {
			if parsed.Usage.Model != "" {
				lastModel = parsed.Usage.Model
			}
			if parsed.Usage.IsAggregate {
				flushDelta()
				sawAggregateUsage = true
				u := *parsed.Usage
				if u.Model == "" && lastModel != "" {
					u.Model = lastModel
				}
				if sawStepUsage && u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadTokens == 0 && u.CacheWriteTokens == 0 {
					sSum := sumSteps()
					u.InputTokens = sSum.InputTokens
					u.OutputTokens = sSum.OutputTokens
					u.CacheReadTokens = sSum.CacheReadTokens
					u.CacheWriteTokens = sSum.CacheWriteTokens
				}
				parsed.Usage = &u
				onLine(parsed)
				return
			}
			// Buffer per-step stream-json usage instead of emitting alongside cumulative result usage,
			// while attaching a cumulative liveUsage snapshot in Data so live UI/API consumers can
			// display running token progress without double-counting in Telemetry Tracker.
			if parsed.Data != nil && parsed.Data["stepType"] != nil {
				sawStepUsage = true
				if rawIdx, hasIdx := parsed.Data["stepIndex"]; hasIdx {
					stepByIndex[int64FromAny(rawIdx)] = *parsed.Usage
				} else {
					anonSteps = append(anonSteps, *parsed.Usage)
				}
				liveAgg := sumSteps()
				liveTotal := liveAgg.InputTokens + liveAgg.OutputTokens + liveAgg.CacheReadTokens + liveAgg.CacheWriteTokens
				if liveTotal > 0 || liveAgg.CostUSD > 0 {
					parsed.Data["liveUsage"] = map[string]any{
						"inputTokens":      liveAgg.InputTokens,
						"outputTokens":     liveAgg.OutputTokens,
						"cacheReadTokens":  liveAgg.CacheReadTokens,
						"cacheWriteTokens": liveAgg.CacheWriteTokens,
						"totalTokens":      liveTotal,
						"costUsd":          liveAgg.CostUSD,
						"model":            liveAgg.Model,
					}
				}
				parsed.Usage = nil
				if isDelta {
					emitDeltaChunk(parsed)
					return
				}
				flushDelta()
				onLine(parsed)
				return
			}
		}
		if isDelta {
			emitDeltaChunk(parsed)
			return
		}
		flushDelta()
		onLine(parsed)
	}

	err := runNonInteractive(ctx, a, req, wrappedOnLine)
	flushDelta()

	if !sawAggregateUsage && sawStepUsage {
		fallbackUsage := sumSteps()
		data := map[string]any{"stepFallback": true, "model": fallbackUsage.Model}
		if lastSessionID != "" {
			data["sessionId"] = lastSessionID
		}
		onLine(ParsedLine{
			EventType: bus.EventMetric,
			AgentName: req.AgentName,
			Message:   fmt.Sprintf("Tokens (step-fallback): %d in / %d out", fallbackUsage.InputTokens, fallbackUsage.OutputTokens),
			Usage:     &fallbackUsage,
			Data:      data,
		})
	}
	return err
}

// parseAntigravityStreamLine parses official Antigravity CLI `--output-format stream-json`
// NDJSON lines (init, step_update, result), single-envelope `--output-format json` results,
// and falls back cleanly for generic JSON or plain-text stdout.
func parseAntigravityStreamLine(line string, isStderr bool) ParsedLine {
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

	if evName, hasEvent := obj["event"].(string); hasEvent && strings.TrimSpace(evName) != "" {
		switch strings.TrimSpace(evName) {
		case "init":
			convID := extractSessionIDFromMap(obj)
			if convID != "" {
				obj["sessionId"] = convID
			}
			obj["initEvent"] = true
			if initObj, ok := obj["init"].(map[string]any); ok {
				if m, ok := initObj["model"].(string); ok && strings.TrimSpace(m) != "" {
					obj["model"] = strings.TrimSpace(m)
				}
			}
			// Emit as bus.EventTask with empty Message so callers capture Data["sessionId"]
			// without spamming chat text.
			return ParsedLine{
				EventType: bus.EventTask,
				Message:   "",
				Raw:       line,
				Data:      obj,
			}

		case "step_update":
			stepObj, _ := obj["step_update"].(map[string]any)
			if stepObj == nil {
				stepObj = obj
			}
			convID := extractSessionIDFromMap(stepObj)
			if convID == "" {
				convID = extractSessionIDFromMap(obj)
			}
			if convID != "" {
				obj["sessionId"] = convID
			}
			stepType, _ := stepObj["step_type"].(string)
			state, _ := stepObj["state"].(string)
			if stepType != "" {
				obj["stepType"] = stepType
			}
			if state != "" {
				obj["state"] = state
			}
			var stepIdx int64
			rawIdx, hasIdx := stepObj["step_index"]
			if hasIdx {
				stepIdx = int64FromAny(rawIdx)
				obj["stepIndex"] = stepIdx
			}

			usage := extractUsageFromMap(stepObj, "antigravity-stream-json")
			if usage != nil {
				usage.IsAggregate = false
			}

			switch stepType {
			case "agent_response":
				textDelta, _ := stepObj["text_delta"].(string)
				obj["delta"] = true
				return ParsedLine{
					EventType: bus.EventStdout,
					Message:   textDelta,
					Raw:       line,
					Usage:     usage,
					Data:      obj,
				}

			case "tool":
				toolInfo, _ := stepObj["tool_info"].(map[string]any)
				toolName, _ := stepObj["tool_name"].(string)
				toolName = strings.TrimSpace(toolName)
				if toolName == "" && toolInfo != nil {
					if n, ok := toolInfo["name"].(string); ok {
						toolName = strings.TrimSpace(n)
					}
				}
				if toolName != "" {
					obj["toolName"] = toolName
				}
				if toolInfo != nil {
					obj["toolInfo"] = toolInfo
					if errMsg := extractErrorMessage(toolInfo, ""); errMsg != "" {
						obj["toolError"] = errMsg
					}
				}
				if isQuestionToolName(toolName) {
					var qs []map[string]any
					if toolInfo != nil {
						qs = extractQuestionsFromToolMap(toolInfo)
					}
					if len(qs) == 0 {
						qs = extractQuestionsFromToolMap(stepObj)
					}
					if len(qs) > 0 {
						obj["questions"] = qs
					}
				}
				msg := formatAntigravityToolMessage(toolName, toolInfo)
				return ParsedLine{
					EventType: bus.EventToolCall,
					ToolName:  toolName,
					Message:   msg,
					Raw:       line,
					Usage:     usage,
					Data:      obj,
				}

			default:
				if subInfo, ok := stepObj["subagent_info"].(map[string]any); ok && len(subInfo) > 0 {
					obj["subagentInfo"] = subInfo
					msg := formatAntigravitySubagentMessage(subInfo)
					obj["toolName"] = "subagent"
					return ParsedLine{
						EventType: bus.EventToolCall,
						ToolName:  "subagent",
						Message:   msg,
						Raw:       line,
						Usage:     usage,
						Data:      obj,
					}
				}
				if textDelta, ok := stepObj["text_delta"].(string); ok && textDelta != "" {
					obj["delta"] = true
					return ParsedLine{
						EventType: bus.EventStdout,
						Message:   textDelta,
						Raw:       line,
						Usage:     usage,
						Data:      obj,
					}
				}
				toolInfo, _ := stepObj["tool_info"].(map[string]any)
				toolName, _ := stepObj["tool_name"].(string)
				toolName = strings.TrimSpace(toolName)
				if toolName == "" && toolInfo != nil {
					if n, ok := toolInfo["name"].(string); ok {
						toolName = strings.TrimSpace(n)
					}
				}
				cleanStepType := strings.TrimSpace(stepType)
				// Internal lifecycle steps (user_input, checkpoint) stay silent in chat text
				// while preserving sessionId and optional per-step usage.
				if toolName == "" && toolInfo == nil && (cleanStepType == "" || cleanStepType == "user_input" || cleanStepType == "checkpoint") {
					return ParsedLine{
						EventType: bus.EventTask,
						Message:   "",
						Raw:       line,
						Usage:     usage,
						Data:      obj,
					}
				}
				displayName := toolName
				if displayName == "" {
					displayName = cleanStepType
				}
				msg := formatAntigravityStepStatusMessage(stepIdx, hasIdx, displayName, state, toolInfo)
				obj["stepStatus"] = true
				if toolInfo != nil {
					obj["toolInfo"] = toolInfo
					if errMsg := extractErrorMessage(toolInfo, ""); errMsg != "" {
						obj["toolError"] = errMsg
					}
				}
				if toolName != "" || toolInfo != nil || isAntigravityToolStepType(cleanStepType) {
					obj["toolName"] = displayName
					return ParsedLine{
						EventType: bus.EventToolCall,
						ToolName:  displayName,
						Message:   msg,
						Raw:       line,
						Usage:     usage,
						Data:      obj,
					}
				}
				return ParsedLine{
					EventType: bus.EventTask,
					Message:   msg,
					Raw:       line,
					Usage:     usage,
					Data:      obj,
				}
			}

		case "result":
			resObj, _ := obj["result"].(map[string]any)
			if resObj == nil {
				resObj = obj
			}
			return parseAntigravityResultObject(obj, resObj, line, false)
		}
	}

	// Single-envelope `--output-format json` object (no `"event"` wrapper).
	if _, hasStatus := obj["status"].(string); hasStatus {
		if _, hasConv := obj["conversation_id"].(string); hasConv {
			return parseAntigravityResultObject(obj, obj, line, true)
		}
	}

	return parseGenericOrJSONLine(line, isStderr, "antigravity")
}

func parseAntigravityResultObject(outer, resObj map[string]any, raw string, emitResponseAsMessage bool) ParsedLine {
	convID := extractSessionIDFromMap(resObj)
	if convID == "" {
		convID = extractSessionIDFromMap(outer)
	}
	if convID != "" {
		outer["sessionId"] = convID
	}
	status, _ := resObj["status"].(string)
	status = strings.TrimSpace(status)
	if status != "" {
		outer["status"] = status
	}
	outer["resultEvent"] = true

	usage := extractUsageFromMap(resObj, "antigravity-stream-json")
	if usage == nil && resObj != nil {
		usage = extractUsageFromMap(outer, "antigravity-stream-json")
	}
	if usage != nil {
		usage.IsAggregate = true
	}

	response, _ := resObj["response"].(string)
	errMsg := extractErrorMessage(resObj, "")
	isError := strings.EqualFold(status, "ERROR") ||
		(status != "" && !strings.EqualFold(status, "SUCCESS") && errMsg != "")
	if isError {
		if errMsg == "" {
			errMsg = fmt.Sprintf("Antigravity run failed (%s)", status)
		}
		outer["error"] = errMsg
		return ParsedLine{
			EventType: bus.EventStderr,
			Message:   errMsg,
			Raw:       raw,
			Usage:     usage,
			Data:      outer,
		}
	}

	outer["finalResponse"] = response
	msg := ""
	if emitResponseAsMessage {
		msg = response
	}
	return ParsedLine{
		EventType: bus.EventHandoff,
		Message:   msg,
		Raw:       raw,
		Usage:     usage,
		Data:      outer,
	}
}

func formatAntigravityToolMessage(toolName string, toolInfo map[string]any) string {
	name := strings.TrimSpace(toolName)
	if name == "" {
		name = "tool"
	}
	var paramSummary string
	if toolInfo != nil {
		if params, ok := toolInfo["parameters"].(map[string]any); ok {
			paramSummary = formatToolParamsSummary(params)
		}
	}
	if paramSummary != "" {
		return fmt.Sprintf("Tool call: %s (%s)", name, paramSummary)
	}
	return "Tool call: " + name
}

func isAntigravityToolStepType(stepType string) bool {
	switch strings.ToLower(strings.TrimSpace(stepType)) {
	case "", "user_input", "checkpoint", "agent_response", "thinking", "reasoning", "planning", "planner_response", "status", "heartbeat":
		return false
	default:
		return true
	}
}

func formatAntigravityStepStatusMessage(stepIndex int64, hasStepIndex bool, name, state string, toolInfo map[string]any) string {
	label := strings.TrimSpace(name)
	if label == "" {
		label = "step"
	}
	var b strings.Builder
	if hasStepIndex {
		fmt.Fprintf(&b, "[step %d] ", stepIndex)
	}
	b.WriteString(label)
	if st := strings.TrimSpace(state); st != "" {
		fmt.Fprintf(&b, " (%s)", st)
	}
	if toolInfo != nil {
		if params, ok := toolInfo["parameters"].(map[string]any); ok {
			if summary := formatToolParamsSummary(params); summary != "" {
				fmt.Fprintf(&b, ": %s", summary)
			}
		}
	}
	return b.String()
}

func formatAntigravitySubagentMessage(subInfo map[string]any) string {
	if list, ok := subInfo["subagents"].([]any); ok && len(list) > 0 {
		var labels []string
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["role"].(string)
			tName, _ := m["type_name"].(string)
			role = strings.TrimSpace(role)
			tName = strings.TrimSpace(tName)
			switch {
			case role != "" && tName != "":
				labels = append(labels, fmt.Sprintf("%s (%s)", role, tName))
			case role != "":
				labels = append(labels, role)
			case tName != "":
				labels = append(labels, tName)
			}
		}
		if len(labels) > 0 {
			return "Subagent: " + strings.Join(labels, ", ")
		}
	}
	return "Tool call: subagent"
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
	case "user":
		// Tool results echo whole file contents; forward only their size, keeping the session id.
		var data map[string]any
		if sid, _ := obj["sessionId"].(string); sid != "" {
			data = map[string]any{"sessionId": sid}
		}
		return ParsedLine{
			EventType: bus.EventStdout,
			Message:   fmt.Sprintf("Tool-Ergebnis (%d Bytes)", len(line)),
			Raw:       line,
			Data:      data,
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

// --- Session ID Extraction & Shared JSON/Text Line Parser ---

// ExtractSessionID returns the normalized provider session, conversation, or thread ID
// captured on a ParsedLine, or an empty string if none is present.
func ExtractSessionID(line ParsedLine) string {
	return extractSessionIDFromMap(line.Data)
}

func extractSessionIDFromMap(obj map[string]any) string {
	if len(obj) == 0 {
		return ""
	}
	idKeys := []string{
		"sessionId",
		"session_id",
		"conversation_id",
		"conversationId",
		"thread_id",
		"threadId",
	}
	for _, key := range idKeys {
		if s, ok := obj[key].(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	for _, nestedKey := range []string{"step_update", "result", "init", "session", "thread", "message"} {
		sub, ok := obj[nestedKey].(map[string]any)
		if !ok || len(sub) == 0 {
			continue
		}
		for _, key := range idKeys {
			if s, ok := sub[key].(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
		if nestedKey == "thread" || nestedKey == "session" {
			if s, ok := sub["id"].(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

// --- Structured Interactive Question Extraction ---

// isQuestionToolName reports whether a CLI tool name corresponds to a known
// interactive user-question tool across supported providers (Claude Code
// AskUserQuestion, Antigravity ask_question, Gemini CLI ask_user, Codex
// request_user_input), case-insensitively and ignoring optional namespace prefixes.
func isQuestionToolName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	if idx := strings.LastIndexAny(n, ":./"); idx >= 0 {
		n = n[idx+1:]
	}
	switch n {
	case "askuserquestion", "ask_question", "ask_user", "request_user_input":
		return true
	default:
		return false
	}
}

// ExtractQuestionsFromParsedLine returns the normalized structured interactive
// questions attached to a ParsedLine via Data["questions"], or nil if none exist.
func ExtractQuestionsFromParsedLine(line ParsedLine) []map[string]any {
	if len(line.Data) == 0 {
		return nil
	}
	raw, ok := line.Data["questions"]
	if !ok || raw == nil {
		return nil
	}
	return extractStructuredQuestionsFromInput(raw)
}

// extractStructuredQuestionsFromInput normalizes interactive question tool inputs
// (a {"questions": [...]} container, a single {"question": ..., "options": ...}
// object, a slice of question objects, or a JSON-encoded string of any of those)
// into a uniform []map[string]any slice.
func extractStructuredQuestionsFromInput(input any) []map[string]any {
	return extractStructuredQuestionsDepth(input, 0)
}

func extractStructuredQuestionsDepth(input any, depth int) []map[string]any {
	if input == nil || depth > 4 {
		return nil
	}
	switch v := input.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
			return nil
		}
		var decoded any
		if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
			return nil
		}
		return extractStructuredQuestionsDepth(decoded, depth+1)

	case []map[string]any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if q := normalizeQuestionEntry(item); q != nil {
				out = append(out, q)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out

	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if q := normalizeQuestionEntry(m); q != nil {
					out = append(out, q)
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out

	case map[string]any:
		if rawList, ok := v["questions"]; ok && rawList != nil {
			if qs := extractStructuredQuestionsDepth(rawList, depth+1); len(qs) > 0 {
				return qs
			}
		}
		if q := normalizeQuestionEntry(v); q != nil {
			return []map[string]any{q}
		}
		return nil

	default:
		return nil
	}
}

func normalizeQuestionEntry(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	questionStr := firstTrimmedString(m, "question", "prompt")
	if questionStr == "" {
		return nil
	}
	headerStr := firstTrimmedString(m, "header", "title")

	multiBool := false
	foundMulti := false
	for _, key := range []string{"multiSelect", "is_multi_select", "isMultiSelect", "multi_select", "multiple"} {
		if raw, exists := m[key]; exists && raw != nil {
			if b, ok := boolValFromAny(raw); ok {
				multiBool = b
				foundMulti = true
				break
			}
		}
	}
	if !foundMulti {
		if qType := strings.ToLower(firstTrimmedString(m, "type")); qType == "multi_select" || qType == "multiselect" || qType == "checkbox" {
			multiBool = true
		}
	}

	rawOpts := m["options"]
	if rawOpts == nil {
		rawOpts = m["choices"]
	}
	options := normalizeQuestionOptions(rawOpts)

	return map[string]any{
		"header":      headerStr,
		"question":    questionStr,
		"multiSelect": multiBool,
		"options":     options,
	}
}

func normalizeQuestionOptions(raw any) []map[string]any {
	options := make([]map[string]any, 0)
	if raw == nil {
		return options
	}
	switch list := raw.(type) {
	case []string:
		for _, s := range list {
			if label := strings.TrimSpace(s); label != "" {
				options = append(options, map[string]any{
					"label":       label,
					"description": "",
				})
			}
		}
	case []map[string]any:
		for _, optMap := range list {
			if opt := normalizeSingleOptionMap(optMap); opt != nil {
				options = append(options, opt)
			}
		}
	case []any:
		for _, item := range list {
			switch opt := item.(type) {
			case string:
				if label := strings.TrimSpace(opt); label != "" {
					options = append(options, map[string]any{
						"label":       label,
						"description": "",
					})
				}
			case map[string]any:
				if norm := normalizeSingleOptionMap(opt); norm != nil {
					options = append(options, norm)
				}
			}
		}
	}
	return options
}

func normalizeSingleOptionMap(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	label := firstTrimmedString(m, "label", "title", "name", "text", "value")
	if label == "" {
		return nil
	}
	desc := firstTrimmedString(m, "description", "desc", "detail", "subtitle")
	return map[string]any{
		"label":       label,
		"description": desc,
	}
}

func firstTrimmedString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func boolValFromAny(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		switch strings.ToLower(strings.TrimSpace(b)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func isToolResultEventType(t string) bool {
	lower := strings.ToLower(strings.TrimSpace(t))
	return strings.Contains(lower, "result") || strings.Contains(lower, "output")
}

func isToolResultEvent(obj map[string]any, topType string) bool {
	if isToolResultEventType(topType) {
		return true
	}
	if item, ok := obj["item"].(map[string]any); ok {
		if iType, ok := item["type"].(string); ok && isToolResultEventType(iType) {
			return true
		}
	}
	return false
}

func extractQuestionsFromToolMap(obj map[string]any) []map[string]any {
	if len(obj) == 0 {
		return nil
	}
	for _, key := range []string{"parameters", "input", "arguments", "args"} {
		if v, ok := obj[key]; ok && v != nil {
			if qs := extractStructuredQuestionsFromInput(v); len(qs) > 0 {
				return qs
			}
		}
	}
	for _, nestedKey := range []string{"tool_info", "tool_call", "functionCall", "function", "item"} {
		if sub, ok := obj[nestedKey].(map[string]any); ok && len(sub) > 0 {
			for _, key := range []string{"parameters", "input", "arguments", "args"} {
				if v, ok := sub[key]; ok && v != nil {
					if qs := extractStructuredQuestionsFromInput(v); len(qs) > 0 {
						return qs
					}
				}
			}
		}
	}
	return extractStructuredQuestionsFromInput(obj)
}

func formatToolParamsSummary(params map[string]any) string {
	if len(params) == 0 {
		return ""
	}
	priorityKeys := []string{
		"CommandLine", "command", "cmd",
		"TargetFile", "AbsolutePath", "file_path", "path", "DirectoryPath", "SearchPath", "Cwd",
		"Query", "query", "Pattern", "pattern", "Url", "url",
	}
	seen := make(map[string]bool, len(params))
	orderedKeys := make([]string, 0, len(params))
	for _, k := range priorityKeys {
		if _, ok := params[k]; ok {
			orderedKeys = append(orderedKeys, k)
			seen[k] = true
		}
	}
	var rest []string
	for k := range params {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	orderedKeys = append(orderedKeys, rest...)

	parts := make([]string, 0, min(len(orderedKeys), 3))
	for _, k := range orderedKeys {
		if len(parts) >= 3 {
			break
		}
		v := formatToolParamValue(params[k])
		if v == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}
	return truncateStringRunes(strings.Join(parts, ", "), 180)
}

func formatToolParamValue(v any) string {
	if v == nil {
		return ""
	}
	var s string
	switch val := v.(type) {
	case string:
		s = val
	case bool:
		if val {
			return "true"
		}
		return "false"
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return ""
		}
		s = string(b)
	}
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	return truncateStringRunes(s, 80)
}

func truncateStringRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func extractErrorMessage(obj map[string]any, fallback string) string {
	if obj == nil {
		return fallback
	}
	switch e := obj["error"].(type) {
	case string:
		if s := strings.TrimSpace(e); s != "" {
			return s
		}
	case map[string]any:
		errType, _ := e["type"].(string)
		msg := ""
		for _, k := range []string{"message", "error", "detail", "reason"} {
			if s, ok := e[k].(string); ok && strings.TrimSpace(s) != "" {
				msg = strings.TrimSpace(s)
				break
			}
		}
		errType = strings.TrimSpace(errType)
		if msg != "" && errType != "" {
			return fmt.Sprintf("%s: %s", errType, msg)
		}
		if msg != "" {
			return msg
		}
		if errType != "" {
			return errType
		}
	}
	if s, ok := obj["message"].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return fallback
}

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
			if sessionID := extractSessionIDFromMap(obj); sessionID != "" {
				obj["sessionId"] = sessionID
			}
			usage := extractUsageFromMap(obj, source+"-json")
			evType := bus.EventStdout
			msg := ""

			t, _ := obj["type"].(string)
			toolName := extractToolNameFromMap(obj)
			if toolName != "" {
				obj["toolName"] = toolName
			}

			// Lifecycle/init events (Codex thread.started/turn.started, Gemini init) capture
			// sessionId silently without emitting raw JSON as chat/stdout text.
			if t == "thread.started" || t == "turn.started" || t == "init" {
				if t == "thread.started" || t == "init" {
					obj["initEvent"] = true
				}
				return ParsedLine{
					EventType: bus.EventTask,
					Message:   "",
					Raw:       line,
					Usage:     usage,
					Data:      obj,
				}
			}

			switch {
			case strings.Contains(t, "tool") || toolName != "":
				evType = bus.EventToolCall
			case t == "message" || t == "assistant" || t == "response" || t == "item.completed":
				evType = bus.EventChat
			case t == "error" || t == "turn.failed":
				evType = bus.EventError
			case t == "turn.completed" || t == "result":
				evType = bus.EventHandoff
				obj["resultEvent"] = true
				if usage != nil {
					usage.IsAggregate = true
				}
				if resStr, ok := obj["result"].(string); ok && resStr != "" {
					obj["finalResponse"] = resStr
				} else if respStr, ok := obj["response"].(string); ok && respStr != "" {
					obj["finalResponse"] = respStr
				}
				if status, _ := obj["status"].(string); strings.EqualFold(strings.TrimSpace(status), "error") || obj["error"] != nil {
					evType = bus.EventError
				}
			}

			if evType == bus.EventToolCall && isQuestionToolName(toolName) && !isToolResultEvent(obj, t) {
				if qs := extractQuestionsFromToolMap(obj); len(qs) > 0 {
					obj["questions"] = qs
				} else {
					delete(obj, "questions")
				}
			}

			isDelta, _ := obj["delta"].(bool)
			for _, key := range []string{"text", "content", "message", "delta", "result", "response", "error"} {
				if s, ok := obj[key].(string); ok {
					if strings.TrimSpace(s) != "" || (isDelta && s != "") {
						msg = s
						break
					}
				}
			}
			if msg == "" && (t == "error" || t == "turn.failed" || obj["error"] != nil) {
				msg = extractErrorMessage(obj, "")
			}
			if msg == "" {
				if item, ok := obj["item"].(map[string]any); ok {
					if s, ok := item["text"].(string); ok && strings.TrimSpace(s) != "" {
						msg = s
					} else if cmd, ok := item["command"].(string); ok && strings.TrimSpace(cmd) != "" {
						msg = "Tool call: " + cmd
					}
				}
			}
			if msg == "" && toolName != "" {
				if params, ok := obj["parameters"].(map[string]any); ok {
					if summary := formatToolParamsSummary(params); summary != "" {
						msg = fmt.Sprintf("Tool call: %s (%s)", toolName, summary)
					}
				}
				if msg == "" {
					msg = "Tool call: " + toolName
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
				ToolName:  toolName,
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

func extractToolNameFromMap(obj map[string]any) string {
	for _, key := range []string{"tool_name", "toolName", "tool"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	t, _ := obj["type"].(string)
	tLower := strings.ToLower(strings.TrimSpace(t))
	if strings.Contains(tLower, "tool") || tLower == "function_call" {
		if s, ok := obj["name"].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		for _, nestedKey := range []string{"tool_call", "function"} {
			if sub, ok := obj[nestedKey].(map[string]any); ok {
				for _, key := range []string{"name", "tool_name", "toolName", "tool"} {
					if s, ok := sub[key].(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
		}
	}
	if fc, ok := obj["functionCall"].(map[string]any); ok {
		if s, ok := fc["name"].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	if item, ok := obj["item"].(map[string]any); ok {
		iType, _ := item["type"].(string)
		iTypeLower := strings.ToLower(strings.TrimSpace(iType))
		if iType == "command_execution" || strings.Contains(iTypeLower, "tool") || strings.Contains(iTypeLower, "mcp") || iTypeLower == "function_call" {
			for _, key := range []string{"name", "tool_name", "toolName", "tool"} {
				if s, ok := item[key].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
			if iType == "command_execution" {
				return "command_execution"
			}
		}
	}
	return ""
}

func extractUsageFromMap(obj map[string]any, source string) *UsageHint {
	if obj == nil {
		return nil
	}
	// Check nested "usage", "usageMetadata", or "stats"
	candidates := []map[string]any{obj}
	var statsObj map[string]any
	for _, key := range []string{"usage", "usageMetadata", "stats"} {
		if sub, ok := obj[key].(map[string]any); ok {
			candidates = append(candidates, sub)
			if key == "stats" {
				statsObj = sub
			}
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
		} else if v := int64FromAny(m["prompt"]); v > 0 {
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
		} else if v := int64FromAny(m["candidates"]); v > 0 {
			u.OutputTokens = v
			found = true
		}

		if v := int64FromAny(m["cache_read_input_tokens"]); v > 0 {
			u.CacheReadTokens = v
			found = true
		} else if v := int64FromAny(m["cache_read_tokens"]); v > 0 {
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

	// Parse Gemini CLI nested stats.models.<model>.tokens breakdown when present.
	// Sum across models deterministically without double-counting top-level stats totals.
	if statsObj != nil {
		if modelsMap, ok := statsObj["models"].(map[string]any); ok && len(modelsMap) > 0 {
			modelNames := make([]string, 0, len(modelsMap))
			for k := range modelsMap {
				modelNames = append(modelNames, k)
			}
			sort.Strings(modelNames)

			var sumIn, sumOut, sumCacheRead, sumCacheWrite int64
			var primaryModel string
			var primaryTokens int64
			foundNested := false

			for _, modelName := range modelNames {
				entry, ok := modelsMap[modelName].(map[string]any)
				if !ok {
					continue
				}
				tokMap, ok := entry["tokens"].(map[string]any)
				if !ok {
					tokMap = entry
				}
				var mIn, mOut, mCacheRead, mCacheWrite int64
				for _, k := range []string{"input_tokens", "prompt_tokens", "promptTokenCount", "input", "prompt"} {
					if v := int64FromAny(tokMap[k]); v > 0 {
						mIn = v
						break
					}
				}
				for _, k := range []string{"output_tokens", "completion_tokens", "candidatesTokenCount", "output", "candidates"} {
					if v := int64FromAny(tokMap[k]); v > 0 {
						mOut = v
						break
					}
				}
				for _, k := range []string{"cache_read_input_tokens", "cache_read_tokens", "cached_input_tokens", "cachedContentTokenCount", "cached"} {
					if v := int64FromAny(tokMap[k]); v > 0 {
						mCacheRead = v
						break
					}
				}
				if v := int64FromAny(tokMap["cache_creation_input_tokens"]); v > 0 {
					mCacheWrite = v
				}
				mTotal := mIn + mOut + mCacheRead + mCacheWrite
				if mTotal > 0 {
					foundNested = true
					sumIn += mIn
					sumOut += mOut
					sumCacheRead += mCacheRead
					sumCacheWrite += mCacheWrite
					if mTotal > primaryTokens {
						primaryTokens = mTotal
						primaryModel = modelName
					}
				}
			}

			if foundNested {
				found = true
				if u.InputTokens == 0 && sumIn > 0 {
					u.InputTokens = sumIn
				}
				if u.OutputTokens == 0 && sumOut > 0 {
					u.OutputTokens = sumOut
				}
				if u.CacheReadTokens == 0 && sumCacheRead > 0 {
					u.CacheReadTokens = sumCacheRead
				}
				if u.CacheWriteTokens == 0 && sumCacheWrite > 0 {
					u.CacheWriteTokens = sumCacheWrite
				}
				if u.Model == "" && primaryModel != "" {
					u.Model = primaryModel
				}
			}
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

// --- Model Catalog, Effort Detection & Live Discovery Helpers ---

var (
	ansiEscapeRegex = regexp.MustCompile("\x1b(?:\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\))")
	modelSlugRegex  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,}$`)
)

var knownModelPrefixes = []string{
	"gemini",
	"claude",
	"gpt",
	"o1",
	"o3",
	"o4",
	"neon",
	"hydrogen",
	"carbon",
	"antigravity",
	"orchestrator",
	"codex",
	"llama",
	"qwen",
	"deepseek",
	"mistral",
}

var headerStopWords = map[string]bool{
	"model":       true,
	"models":      true,
	"id":          true,
	"name":        true,
	"slug":        true,
	"tier":        true,
	"provider":    true,
	"status":      true,
	"description": true,
	"alias":       true,
	"aliases":     true,
	"available":   true,
	"usage":       true,
	"note":        true,
	"notes":       true,
	"tip":         true,
	"hint":        true,
	"warning":     true,
	"error":       true,
	"run":         true,
	"use":         true,
	"see":         true,
	"for":         true,
	"total":       true,
	"showing":     true,
	"flags":       true,
	"options":     true,
	"commands":    true,
	"examples":    true,
}

var validModelTiers = map[string]bool{
	"planner":      true,
	"fast":         true,
	"deep":         true,
	"orchestrator": true,
	"standard":     true,
}

// slugEncodesEffort reports whether a model slug already encodes a fixed reasoning
// effort suffix (-low, -medium, -high, -xhigh) or is a fixed-effort orchestrator slug.
func slugEncodesEffort(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	if strings.Contains(m, "orchestrator") {
		return true
	}
	for _, suffix := range []string{"-low", "-medium", "-high", "-xhigh"} {
		if strings.HasSuffix(m, suffix) {
			return true
		}
	}
	return false
}

// ParseAgyModelsOutput robustly extracts model options from `agy models` CLI stdout.
// It handles ANSI escape codes, table/list formatting, headers, separators, and duplicates.
func ParseAgyModelsOutput(raw string) []ModelOption {
	if strings.TrimSpace(raw) == "" {
		return []ModelOption{}
	}
	cleaned := stripANSI(raw)
	lines := strings.Split(cleaned, "\n")

	seen := make(map[string]bool)
	out := make([]ModelOption, 0)

	for _, rawLine := range lines {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" || isSeparatorLine(line) || isHeaderOrProseLine(line) {
			continue
		}

		slug, desc, explicitTier := extractModelFromLine(line)
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true

		tier := explicitTier
		if tier == "" {
			tier = inferModelTier(slug)
		}
		out = append(out, ModelOption{
			ID:             slug,
			Label:          formatModelLabel(slug),
			Tier:           tier,
			Description:    desc,
			SupportsEffort: !slugEncodesEffort(slug),
			Discovered:     true,
		})
	}
	return out
}

// MergeModels combines curated default models with live-discovered models without duplicates.
// Matching IDs preserve curated metadata (Label, Tier, Description, SupportsEffort) while
// setting Discovered=true. Newly discovered models are appended in discovery order.
func MergeModels(curated, discovered []ModelOption) []ModelOption {
	discoveredByID := make(map[string]ModelOption, len(discovered))
	discoveredOrder := make([]string, 0, len(discovered))
	for _, d := range discovered {
		id := strings.TrimSpace(d.ID)
		if id == "" {
			continue
		}
		if _, exists := discoveredByID[id]; !exists {
			d.ID = id
			d.Discovered = true
			discoveredByID[id] = d
			discoveredOrder = append(discoveredOrder, id)
		}
	}

	out := make([]ModelOption, 0, len(curated)+len(discoveredOrder))
	seen := make(map[string]bool, len(curated)+len(discoveredOrder))

	for _, c := range curated {
		id := strings.TrimSpace(c.ID)
		if id == "" || seen[id] {
			continue
		}
		c.ID = id
		if _, found := discoveredByID[id]; found {
			c.Discovered = true
		}
		seen[id] = true
		out = append(out, c)
	}

	for _, id := range discoveredOrder {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, discoveredByID[id])
	}

	return out
}

func stripANSI(s string) string {
	return ansiEscapeRegex.ReplaceAllString(s, "")
}

func isSeparatorLine(line string) bool {
	hasSepChar := false
	for _, r := range line {
		switch r {
		case '-', '=', '_', '+', '|', '─', '═', '┼', '├', '┤', '┬', '┴', '┌', '┐', '└', '┘', '│', '┃', '━', ' ':
			if r != ' ' {
				hasSepChar = true
			}
		case '\t':
		default:
			return false
		}
	}
	return hasSepChar
}

func isHeaderOrProseLine(line string) bool {
	trimmed := strings.TrimSpace(strings.TrimLeft(line, "|│"))
	if trimmed == "" {
		return true
	}
	// Reject CLI flag lines like "--model ..." or "-p ..." while allowing "- <slug>" list bullets.
	if strings.HasPrefix(trimmed, "--") || (len(trimmed) >= 2 && trimmed[0] == '-' && trimmed[1] != ' ' && trimmed[1] != '\t') {
		return true
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return true
	}
	first := strings.ToLower(strings.Trim(fields[0], ":|│"))
	if headerStopWords[first] {
		return true
	}
	return false
}

func extractModelFromLine(line string) (slug, desc, explicitTier string) {
	normalized := strings.NewReplacer("|", " ", "│", " ").Replace(line)
	tokens := strings.Fields(normalized)
	if len(tokens) == 0 {
		return "", "", ""
	}

	slugIdx := -1
	for i, rawTok := range tokens {
		tok := strings.Trim(rawTok, "\"'`()[],;:")
		if isModelSlug(tok) {
			slug = tok
			slugIdx = i
			break
		}
	}
	if slugIdx == -1 {
		return "", "", ""
	}

	rest := tokens[slugIdx+1:]
	descTokens := make([]string, 0, len(rest))
	for i, tok := range rest {
		trimmedTok := strings.Trim(tok, "()[]")
		lower := strings.ToLower(trimmedTok)
		if len(descTokens) == 0 {
			switch lower {
			case "default", "active", "current", "*", "-", "—", "–", ":", "->", "→":
				continue
			}
			isSoleToken := i == len(rest)-1
			isLowerOrBracketed := trimmedTok == lower || tok != trimmedTok
			if explicitTier == "" && validModelTiers[lower] && (isLowerOrBracketed || isSoleToken) {
				explicitTier = lower
				continue
			}
		}
		descTokens = append(descTokens, tok)
	}
	desc = strings.TrimSpace(strings.Join(descTokens, " "))
	return slug, desc, explicitTier
}

func isModelSlug(tok string) bool {
	if !modelSlugRegex.MatchString(tok) {
		return false
	}
	last := tok[len(tok)-1]
	if last == '-' || last == '.' || last == '_' {
		return false
	}
	hasLetter := false
	for i := 0; i < len(tok); i++ {
		if tok[i] >= 'a' && tok[i] <= 'z' {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return false
	}
	if strings.Contains(tok, "-") {
		return true
	}
	for _, prefix := range knownModelPrefixes {
		if tok == prefix ||
			strings.HasPrefix(tok, prefix+".") ||
			strings.HasPrefix(tok, prefix+"_") ||
			(len(tok) > len(prefix) && strings.HasPrefix(tok, prefix) && tok[len(prefix)] >= '0' && tok[len(prefix)] <= '9') {
			return true
		}
	}
	return false
}

func inferModelTier(slug string) string {
	m := strings.ToLower(slug)
	switch {
	case strings.Contains(m, "orchestrator"):
		return "orchestrator"
	case strings.Contains(m, "hydrogen"), strings.Contains(m, "flash"), strings.Contains(m, "mini"), strings.Contains(m, "haiku"):
		return "fast"
	case strings.Contains(m, "carbon"), strings.Contains(m, "xhigh"), strings.Contains(m, "opus"):
		return "deep"
	case strings.Contains(m, "neon"), strings.Contains(m, "pro"):
		return "planner"
	default:
		return "standard"
	}
}

func formatModelLabel(slug string) string {
	effortSuffix := ""
	base := slug
	for _, suffix := range []string{"-xhigh", "-high", "-medium", "-low"} {
		if strings.HasSuffix(strings.ToLower(base), suffix) {
			effortSuffix = strings.TrimPrefix(suffix, "-")
			base = base[:len(base)-len(suffix)]
			break
		}
	}

	parts := strings.Split(base, "-")
	titled := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		if strings.EqualFold(p, "gpt") {
			titled = append(titled, "GPT")
			continue
		}
		titled = append(titled, strings.ToUpper(p[:1])+p[1:])
	}
	label := strings.Join(titled, " ")
	if label == "" {
		label = slug
	}
	if effortSuffix != "" {
		label += " (" + effortSuffix + ")"
	}
	return label
}

func curatedAntigravityModels() []ModelOption {
	return []ModelOption{
		{
			ID:             "gemini-4-neon",
			Label:          "Gemini 4 Neon",
			Tier:           "planner",
			Description:    "Architektur, Planung, API-Contracts & komplexe Backend-Aufgaben",
			SupportsEffort: true,
		},
		{
			ID:             "gemini-4-neon-xhigh",
			Label:          "Gemini 4 Neon (xhigh)",
			Tier:           "deep",
			Description:    "Maximale Reasoning-Tiefe für schwierige Bugs & Reviews",
			SupportsEffort: false,
		},
		{
			ID:             "gemini-4-hydrogen",
			Label:          "Gemini 4 Hydrogen",
			Tier:           "fast",
			Description:    "Schnelle Ausführung & Implementation (~4x sparsamer im Quota)",
			SupportsEffort: true,
		},
		{
			ID:             "gemini-4-hydrogen-high",
			Label:          "Gemini 4 Hydrogen (high)",
			Tier:           "fast",
			Description:    "Schnelle Ausführung mit erhöhtem Reasoning für UI & Worker",
			SupportsEffort: false,
		},
		{
			ID:             "gemini-4-carbon",
			Label:          "Gemini 4 Carbon",
			Tier:           "deep",
			Description:    "Schwergewicht für tiefes System- & Codebase-Reasoning",
			SupportsEffort: true,
		},
	}
}

func curatedClaudeModels() []ModelOption {
	return []ModelOption{
		{
			ID:             "claude-sonnet-4-6",
			Label:          "Claude Sonnet 4.6",
			Tier:           "standard",
			Description:    "Ausgewogenes Standard-Modell für Code, Tests & Reviews",
			SupportsEffort: true,
		},
		{
			ID:             "claude-opus-4-6",
			Label:          "Claude Opus 4.6",
			Tier:           "deep",
			Description:    "Maximale Reasoning-Tiefe für Architektur & komplexe Probleme",
			SupportsEffort: true,
		},
		{
			ID:             "claude-haiku-4-5",
			Label:          "Claude Haiku 4.5",
			Tier:           "fast",
			Description:    "Schnelle & günstige Ausführung für Routine-Aufgaben",
			SupportsEffort: false,
		},
	}
}

func curatedCodexModels() []ModelOption {
	return []ModelOption{
		{
			ID:             "gpt-5.4",
			Label:          "GPT-5.4",
			Tier:           "planner",
			Description:    "Planung, Architektur & anspruchsvolle Code-Aufgaben",
			SupportsEffort: true,
		},
		{
			ID:             "gpt-5.3-codex",
			Label:          "GPT-5.3 Codex",
			Tier:           "standard",
			Description:    "Spezialisiertes Coding-Modell für Implementation & Refactoring",
			SupportsEffort: true,
		},
		{
			ID:             "o4-mini",
			Label:          "o4-mini",
			Tier:           "fast",
			Description:    "Schnelles Reasoning-Modell für fokussierte Tasks",
			SupportsEffort: true,
		},
	}
}

func curatedGeminiCLIModels() []ModelOption {
	return []ModelOption{
		{
			ID:             "gemini-2.5-pro",
			Label:          "Gemini 2.5 Pro",
			Tier:           "planner",
			Description:    "Starkes Reasoning für Planung, Reviews & komplexe Aufgaben",
			SupportsEffort: false,
		},
		{
			ID:             "gemini-2.5-flash",
			Label:          "Gemini 2.5 Flash",
			Tier:           "fast",
			Description:    "Schnelle Ausführung für Iteration & Worker-Aufgaben",
			SupportsEffort: false,
		},
	}
}

func curatedModelsForProvider(id string) []ModelOption {
	switch id {
	case "antigravity":
		return curatedAntigravityModels()
	case "claude-code":
		return curatedClaudeModels()
	case "codex":
		return curatedCodexModels()
	case "gemini-cli":
		return curatedGeminiCLIModels()
	default:
		return []ModelOption{}
	}
}
