package repochats

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	maxExtractedQuestions = 8
	maxOptionsPerQuestion = 8
	minQuestionRunes      = 8

	questionSourceTool     = "tool"
	questionSourceMarkdown = "markdown"
)

// ExtractQuestionsFromToolData parses structured clarifying questions emitted by native CLI tools
// (such as Claude Code's AskUserQuestion or Antigravity's ask_question) from a ParsedLine.Data map.
func ExtractQuestionsFromToolData(data map[string]any) []ChatQuestion {
	if len(data) == 0 {
		return nil
	}

	rawItems := findRawQuestionsInMap(data, 0)
	if len(rawItems) == 0 {
		return nil
	}

	seen := make(map[string]bool, len(rawItems))
	out := make([]ChatQuestion, 0, min(len(rawItems), maxExtractedQuestions))

	for _, item := range rawItems {
		if len(out) >= maxExtractedQuestions {
			break
		}
		q, ok := parseToolQuestionItem(item)
		if !ok {
			continue
		}
		norm := normalizeQuestionKey(q.Question)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		q.ID = fmt.Sprintf("q-tool-%d", len(out)+1)
		q.Source = questionSourceTool
		if q.Options == nil {
			q.Options = []QuestionOption{}
		}
		out = append(out, q)
	}

	if len(out) == 0 {
		return nil
	}
	return out
}

func findRawQuestionsInMap(m map[string]any, depth int) []any {
	if len(m) == 0 || depth > 2 {
		return nil
	}
	if raw, ok := m["questions"]; ok && raw != nil {
		if list := toAnySlice(raw); len(list) > 0 {
			return list
		}
	}
	for _, nestedKey := range []string{"input", "arguments", "args", "toolInput", "tool_input", "params", "payload", "data"} {
		v, ok := m[nestedKey]
		if !ok || v == nil {
			continue
		}
		switch sub := v.(type) {
		case map[string]any:
			if list := findRawQuestionsInMap(sub, depth+1); len(list) > 0 {
				return list
			}
		case string:
			trimmed := strings.TrimSpace(sub)
			if strings.HasPrefix(trimmed, "{") {
				var decoded map[string]any
				if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
					if list := findRawQuestionsInMap(decoded, depth+1); len(list) > 0 {
						return list
					}
				}
			}
		}
	}
	return nil
}

func toAnySlice(v any) []any {
	switch s := v.(type) {
	case []any:
		return s
	case []map[string]any:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out
	case []ChatQuestion:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out
	case []string:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out
	default:
		return nil
	}
}

func parseToolQuestionItem(raw any) (ChatQuestion, bool) {
	if existing, ok := raw.(ChatQuestion); ok {
		qText := strings.TrimSpace(existing.Question)
		if qText == "" {
			return ChatQuestion{}, false
		}
		opts := make([]QuestionOption, 0, min(len(existing.Options), maxOptionsPerQuestion))
		seenOpt := make(map[string]bool)
		for _, o := range existing.Options {
			if len(opts) >= maxOptionsPerQuestion {
				break
			}
			lbl, rec := stripRecommendedMarker(cleanInlineMarkdown(o.Label))
			desc, descRec := stripRecommendedMarker(cleanInlineMarkdown(o.Description))
			lbl = strings.TrimSpace(lbl)
			if lbl == "" {
				continue
			}
			key := strings.ToLower(lbl)
			if seenOpt[key] {
				continue
			}
			seenOpt[key] = true
			opts = append(opts, QuestionOption{
				ID:          fmt.Sprintf("opt-%d", len(opts)+1),
				Label:       lbl,
				Description: strings.TrimSpace(desc),
				Recommended: o.Recommended || rec || descRec,
			})
		}
		existing.Question = qText
		existing.Header = strings.TrimSpace(existing.Header)
		existing.Options = opts
		return existing, true
	}

	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return ChatQuestion{}, false
	}

	qText := firstNonEmpty(
		stringFromAny(m["question"]),
		stringFromAny(m["text"]),
		stringFromAny(m["prompt"]),
	)
	if qText == "" {
		return ChatQuestion{}, false
	}
	header := firstNonEmpty(
		stringFromAny(m["header"]),
		stringFromAny(m["title"]),
		stringFromAny(m["topic"]),
		stringFromAny(m["category"]),
	)
	multi := boolFromAny(m["multiSelect"]) ||
		boolFromAny(m["is_multi_select"]) ||
		boolFromAny(m["multi_select"]) ||
		boolFromAny(m["isMultiSelect"])

	rawOpts := m["options"]
	if rawOpts == nil {
		rawOpts = m["choices"]
	}

	opts := parseToolOptions(rawOpts)
	return ChatQuestion{
		Header:      header,
		Question:    qText,
		MultiSelect: multi,
		Source:      questionSourceTool,
		Options:     opts,
	}, true
}

func parseToolOptions(raw any) []QuestionOption {
	if raw == nil {
		return []QuestionOption{}
	}
	if existing, ok := raw.([]QuestionOption); ok {
		out := make([]QuestionOption, 0, min(len(existing), maxOptionsPerQuestion))
		seen := make(map[string]bool)
		for _, o := range existing {
			if len(out) >= maxOptionsPerQuestion {
				break
			}
			lbl, rec := stripRecommendedMarker(cleanInlineMarkdown(o.Label))
			desc, descRec := stripRecommendedMarker(cleanInlineMarkdown(o.Description))
			lbl = strings.TrimSpace(lbl)
			if lbl == "" || seen[strings.ToLower(lbl)] {
				continue
			}
			seen[strings.ToLower(lbl)] = true
			out = append(out, QuestionOption{
				ID:          fmt.Sprintf("opt-%d", len(out)+1),
				Label:       lbl,
				Description: strings.TrimSpace(desc),
				Recommended: o.Recommended || rec || descRec,
			})
		}
		return out
	}

	items := toAnySlice(raw)
	if len(items) == 0 {
		return []QuestionOption{}
	}
	out := make([]QuestionOption, 0, min(len(items), maxOptionsPerQuestion))
	seen := make(map[string]bool)

	for _, item := range items {
		if len(out) >= maxOptionsPerQuestion {
			break
		}
		var label, desc string
		var recommended bool

		switch v := item.(type) {
		case string:
			lbl, rec := stripRecommendedMarker(cleanInlineMarkdown(v))
			label = strings.TrimSpace(lbl)
			recommended = rec
		case map[string]any:
			rawLabel := firstNonEmpty(
				stringFromAny(v["label"]),
				stringFromAny(v["text"]),
				stringFromAny(v["name"]),
				stringFromAny(v["value"]),
				stringFromAny(v["title"]),
			)
			rawDesc := firstNonEmpty(
				stringFromAny(v["description"]),
				stringFromAny(v["desc"]),
				stringFromAny(v["detail"]),
			)
			recommended = boolFromAny(v["recommended"]) ||
				boolFromAny(v["isRecommended"]) ||
				boolFromAny(v["is_recommended"])
			var recL, recD bool
			label, recL = stripRecommendedMarker(cleanInlineMarkdown(rawLabel))
			desc, recD = stripRecommendedMarker(cleanInlineMarkdown(rawDesc))
			recommended = recommended || recL || recD
		default:
			continue
		}

		label = strings.TrimSpace(label)
		desc = strings.TrimSpace(desc)
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, QuestionOption{
			ID:          fmt.Sprintf("opt-%d", len(out)+1),
			Label:       label,
			Description: desc,
			Recommended: recommended,
		})
	}
	return out
}

// FormatAnswersMessage converts structured question answers (or a RawMessage override)
// into a crisp, LLM-friendly natural-language reply preserving exact question context.
func FormatAnswersMessage(pending []ChatQuestion, req AnswerRequest) string {
	if raw := strings.TrimSpace(req.RawMessage); raw != "" {
		return raw
	}
	if len(req.Answers) == 0 {
		return ""
	}

	byID := make(map[string]ChatQuestion, len(pending))
	byNorm := make(map[string]ChatQuestion, len(pending))
	for _, q := range pending {
		if id := strings.TrimSpace(q.ID); id != "" {
			byID[id] = q
		}
		if norm := normalizeQuestionKey(q.Question); norm != "" {
			byNorm[norm] = q
		}
	}

	type formattedPair struct {
		question string
		answer   string
	}
	pairs := make([]formattedPair, 0, len(req.Answers))

	for _, ans := range req.Answers {
		ansText := combineAnswerInputText(ans)
		if ansText == "" {
			continue
		}
		qText := resolveAnsweredQuestionText(ans, byID, byNorm)
		pairs = append(pairs, formattedPair{
			question: qText,
			answer:   ansText,
		})
	}

	if len(pairs) == 0 {
		return ""
	}
	if len(pairs) == 1 {
		if pairs[0].question != "" {
			return fmt.Sprintf("Zu „%s“: %s", pairs[0].question, pairs[0].answer)
		}
		return pairs[0].answer
	}

	var sb strings.Builder
	for i, p := range pairs {
		if i > 0 {
			sb.WriteByte('\n')
		}
		if p.question != "" {
			fmt.Fprintf(&sb, "%d. %s → %s", i+1, p.question, p.answer)
		} else {
			fmt.Fprintf(&sb, "%d. %s", i+1, p.answer)
		}
	}
	return sb.String()
}

func combineAnswerInputText(ans QuestionAnswerInput) string {
	labels := make([]string, 0, len(ans.SelectedLabels))
	seen := make(map[string]bool, len(ans.SelectedLabels))
	for _, raw := range ans.SelectedLabels {
		lbl := strings.TrimSpace(raw)
		if lbl == "" {
			continue
		}
		key := strings.ToLower(lbl)
		if seen[key] {
			continue
		}
		seen[key] = true
		labels = append(labels, lbl)
	}
	selected := strings.Join(labels, ", ")
	custom := strings.TrimSpace(ans.CustomText)

	switch {
	case selected != "" && custom != "":
		return selected + " — " + custom
	case selected != "":
		return selected
	default:
		return custom
	}
}

func resolveAnsweredQuestionText(
	ans QuestionAnswerInput,
	byID map[string]ChatQuestion,
	byNorm map[string]ChatQuestion,
) string {
	if id := strings.TrimSpace(ans.QuestionID); id != "" {
		if q, ok := byID[id]; ok && strings.TrimSpace(q.Question) != "" {
			return strings.TrimSpace(q.Question)
		}
	}
	if norm := normalizeQuestionKey(ans.Question); norm != "" {
		if q, ok := byNorm[norm]; ok && strings.TrimSpace(q.Question) != "" {
			return strings.TrimSpace(q.Question)
		}
	}
	return strings.TrimSpace(ans.Question)
}

func normalizeQuestionKey(q string) string {
	cleaned := cleanInlineMarkdown(q)
	cleaned = strings.ToLower(strings.TrimSpace(cleaned))
	cleaned = strings.TrimRight(cleaned, "?!.:; ")
	cleaned = reMultiWhitespace.ReplaceAllString(cleaned, " ")
	return strings.TrimSpace(cleaned)
}

// mergeQuestions merges newly extracted questions into an existing slice, deduplicating by
// normalized question text, ensuring unique IDs, and reporting whether any change occurred.
func mergeQuestions(existing, incoming []ChatQuestion) ([]ChatQuestion, bool) {
	if len(incoming) == 0 {
		return existing, false
	}

	out := cloneQuestions(existing)
	if out == nil {
		out = make([]ChatQuestion, 0, min(len(incoming), maxExtractedQuestions))
	}

	indexByNorm := make(map[string]int, len(out))
	usedIDs := make(map[string]bool, len(out))
	for i, q := range out {
		if norm := normalizeQuestionKey(q.Question); norm != "" {
			indexByNorm[norm] = i
		}
		if q.ID != "" {
			usedIDs[q.ID] = true
		}
	}

	changed := false
	for _, inc := range incoming {
		norm := normalizeQuestionKey(inc.Question)
		if norm == "" {
			continue
		}
		if pos, exists := indexByNorm[norm]; exists {
			if len(inc.Options) > len(out[pos].Options) {
				cp := cloneQuestions([]ChatQuestion{inc})[0]
				cp.ID = out[pos].ID
				cp.Answered = out[pos].Answered
				cp.AnswerText = out[pos].AnswerText
				out[pos] = cp
				changed = true
			}
			continue
		}
		if len(out) >= maxExtractedQuestions {
			break
		}
		cp := cloneQuestions([]ChatQuestion{inc})[0]
		if cp.ID == "" || usedIDs[cp.ID] {
			prefix := "q-tool-"
			if cp.Source == questionSourceMarkdown {
				prefix = "q-md-"
			}
			for n := len(out) + 1; ; n++ {
				cand := fmt.Sprintf("%s%d", prefix, n)
				if !usedIDs[cand] {
					cp.ID = cand
					break
				}
			}
		}
		usedIDs[cp.ID] = true
		indexByNorm[norm] = len(out)
		out = append(out, cp)
		changed = true
	}

	return out, changed
}

func collectUnansweredQuestions(qs []ChatQuestion) []ChatQuestion {
	if len(qs) == 0 {
		return nil
	}
	var pending []ChatQuestion
	for _, q := range qs {
		if !q.Answered {
			pending = append(pending, q)
		}
	}
	return cloneQuestions(pending)
}
