package providers

import (
	"encoding/json"
	"strings"
)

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
