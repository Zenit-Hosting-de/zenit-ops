package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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
	if !noTurbo && !hasCLIFlag(req.ExtraArgs, "--sandbox", "-sandbox") {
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
	args = append(args, req.ExtraArgs...)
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
