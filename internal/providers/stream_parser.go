package providers

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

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
