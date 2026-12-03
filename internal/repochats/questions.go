package repochats

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxExtractedQuestions = 8
	maxOptionsPerQuestion = 8
	minQuestionRunes      = 8

	questionSourceTool     = "tool"
	questionSourceMarkdown = "markdown"
)

var (
	reURL              = regexp.MustCompile(`(?i)\b(?:https?|wss?)://\S+`)
	reMarkdownLink     = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	reDoubleBackticks  = regexp.MustCompile("``[^`]+``")
	reSingleBackticks  = regexp.MustCompile("`[^`]+`")
	reHeadingPrefix    = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	reNumberedItem     = regexp.MustCompile(`^(\d{1,2})[.)]\s+(.+)$`)
	reLetteredItem     = regexp.MustCompile(`^(?:\(([a-hA-H])\)|([a-hA-H])[.)])\s+(.+)$`)
	reOptionWordItem   = regexp.MustCompile(`(?i)^(?:option|variante|choice|ansatz)\s+([a-h0-9]{1,2})(?:\s*(\([^)]+\)|\[[^\]]+\]))?\s*[:\-–—]\s*(.+)$`)
	reBoldOptionItem   = regexp.MustCompile(`(?i)^\*\*(?:option|variante|choice|ansatz)\s+[a-h0-9]{1,2}\b[^*]*\*\*(?:\s*(?:\([^)]+\)|\[[^\]]+\]))?\s*[:\-–—]\s*.+$`)
	reBulletItem       = regexp.MustCompile(`^(?:[-*+•])\s+(?:\[[ xX]\]\s+)?(.+)$`)
	reHorizontalRule   = regexp.MustCompile(`^(?:[-*_]\s*){3,}$`)
	reBoldPrefixColon  = regexp.MustCompile(`^\*\*([^*]+?)\*\*\s*:\s*(.+)$`)
	reBoldColonInside  = regexp.MustCompile(`^\*\*([^*]+?):\*\*\s*(.+)$`)
	reBoldDashSep      = regexp.MustCompile(`^\*\*([^*]+?)\*\*(?:\s*(\([^)]+\)|\[[^\]]+\]))?\s*(?:—|–|\s-\s)\s*(.+)$`)
	reHeaderPrefixBold = regexp.MustCompile(`^(?:\*\*([^*?:]{2,36})\*\*\s*:|\*\*([^*?:]{2,36}):\*\*)\s+(.+)$`)
	reMultiWhitespace  = regexp.MustCompile(`\s+`)

	reRecPrefix = regexp.MustCompile(`(?i)^(?:\*{0,2}[\(\[]\s*(?:recommended|empfohlen)\s*[\)\]]\*{0,2})\s*[:\-–—]?\s*`)
	reRecSuffix = regexp.MustCompile(`(?i)(?:\s*[,:\-–—]?\s*\*{0,2}[\(\[]\s*(?:recommended|empfohlen)\s*[\)\]]\*{0,2}|\s*(?:—|–|-)\s*\*{0,2}(?:recommended|empfohlen)\*{0,2})\s*$`)

	reCodeLinePrefix = regexp.MustCompile(`(?i)^(?:const|let|var|func|function|return|select|insert|update|delete|where|if|for|while|switch|case|type|import|export|class|interface|struct)\b`)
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

type mdListKind int

const (
	listNone mdListKind = iota
	listNumbered
	listLettered
	listOption
	listBullet
)

type parsedMDLine struct {
	raw        string
	indent     int
	isBlank    bool
	isHeading  bool
	isTable    bool
	isRule     bool
	isCodeLine bool
	listKind   mdListKind
	listNum    int
	body       string
}

// ExtractQuestionsFromMarkdown deterministically extracts real clarifying questions and
// selectable answer options from German and English Markdown assistant replies without LLM calls.
func ExtractQuestionsFromMarkdown(content string) []ChatQuestion {
	if strings.TrimSpace(content) == "" {
		return nil
	}

	rawLines := stripFencedCodeBlocks(content)
	lines := make([]parsedMDLine, len(rawLines))
	for i, raw := range rawLines {
		lines[i] = parseMarkdownLine(raw)
	}

	var candidates []ChatQuestion
	seen := make(map[string]int) // normalized question -> index in candidates

	lastHeading := ""
	prevNonBlankRaw := ""

	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if ln.isBlank {
			continue
		}
		if ln.isRule || ln.isTable || ln.isCodeLine {
			lastHeading = ""
			prevNonBlankRaw = ""
			continue
		}

		qEntries := extractQuestionEntriesFromLine(ln.body)
		if len(qEntries) == 0 {
			if ln.isHeading {
				h := cleanInlineMarkdown(ln.body)
				if r := []rune(h); len(r) >= 2 && len(r) <= 48 {
					lastHeading = h
				} else {
					lastHeading = ""
				}
			} else {
				lastHeading = ""
			}
			prevNonBlankRaw = ln.body
			continue
		}

		// Collect options following this line (attached to the last question extracted from this line).
		listOpts, nextIdx := collectFollowingOptions(lines, i)

		// Look ahead to the next non-blank line (after any consumed options) to check for
		// rhetorical self-answered headings or immediate "Ja, ..." / "Nein, ..." self-answers.
		nextProseIdx := nextIdx
		for nextProseIdx < len(lines) && lines[nextProseIdx].isBlank {
			nextProseIdx++
		}
		hasFollowingProse := nextProseIdx < len(lines) &&
			!lines[nextProseIdx].isHeading &&
			!lines[nextProseIdx].isRule &&
			len(extractQuestionEntriesFromLine(lines[nextProseIdx].body)) == 0
		nextProseText := ""
		if hasFollowingProse {
			nextProseText = cleanInlineMarkdown(lines[nextProseIdx].body)
		}

		for qi, entry := range qEntries {
			isLastOnLine := qi == len(qEntries)-1

			var opts []QuestionOption
			if isLastOnLine && len(listOpts) > 0 {
				opts = listOpts
			} else if len(entry.inlineOpts) > 0 {
				opts = entry.inlineOpts
			}

			// Skip self-answered FAQ/explanatory headings (e.g. "## Warum schlägt der Build fehl?").
			if ln.isHeading && len(opts) == 0 && hasFollowingProse && isRhetoricalExplanatoryHeading(entry.question) {
				continue
			}

			// Skip yes/no questions that the assistant immediately answered itself on the next line.
			if len(opts) == 0 && hasFollowingProse && isSelfAnsweredBinaryReply(nextProseText) {
				continue
			}

			// Smart Binary Decision Fallback when no explicit options exist.
			if len(opts) == 0 {
				if lang := detectBinaryDecisionLanguage(entry.question); lang != "" {
					opts = buildBinaryDecisionOptions(lang)
				}
			}

			if opts == nil {
				opts = []QuestionOption{}
			}

			header := entry.header
			if header == "" && qi == 0 && lastHeading != "" {
				header = lastHeading
			}

			multi := entry.multiSelect ||
				hasMultiSelectCue(ln.body) ||
				(qi == 0 && hasMultiSelectCue(prevNonBlankRaw))

			q := ChatQuestion{
				Header:      strings.TrimSpace(header),
				Question:    entry.question,
				MultiSelect: multi,
				Source:      questionSourceMarkdown,
				Options:     opts,
			}

			norm := normalizeQuestionKey(q.Question)
			if norm == "" {
				continue
			}
			if prevPos, exists := seen[norm]; exists {
				// Prefer the richer variant if a duplicate has more options.
				if len(q.Options) > len(candidates[prevPos].Options) {
					candidates[prevPos] = q
				}
				continue
			}
			if len(candidates) >= maxExtractedQuestions {
				break
			}
			seen[norm] = len(candidates)
			candidates = append(candidates, q)
		}

		lastHeading = ""
		prevNonBlankRaw = ln.body
		if nextIdx > i+1 {
			i = nextIdx - 1
		}
		if len(candidates) >= maxExtractedQuestions {
			break
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	for i := range candidates {
		candidates[i].ID = fmt.Sprintf("q-md-%d", i+1)
		candidates[i].Source = questionSourceMarkdown
		if len(candidates[i].Options) > maxOptionsPerQuestion {
			candidates[i].Options = candidates[i].Options[:maxOptionsPerQuestion]
		}
		for oi := range candidates[i].Options {
			candidates[i].Options[oi].ID = fmt.Sprintf("opt-%d", oi+1)
		}
		if candidates[i].Options == nil {
			candidates[i].Options = []QuestionOption{}
		}
	}
	return candidates
}

func stripFencedCodeBlocks(content string) []string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	rawLines := strings.Split(normalized, "\n")

	out := make([]string, 0, len(rawLines))
	inFence := false
	var fenceChar byte
	fenceLen := 0

	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ch, n := detectFenceMarker(trimmed); n >= 3 {
				inFence = true
				fenceChar = ch
				fenceLen = n
				// Emit a blank separator line so surrounding paragraphs don't merge.
				out = append(out, "")
				continue
			}
			out = append(out, line)
			continue
		}
		if isClosingFence(trimmed, fenceChar, fenceLen) {
			inFence = false
			fenceChar = 0
			fenceLen = 0
		}
	}
	return out
}

func detectFenceMarker(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	// Backtick info strings cannot contain backticks (CommonMark rule).
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func isClosingFence(trimmed string, fenceChar byte, fenceLen int) bool {
	if len(trimmed) < fenceLen {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == fenceChar {
		n++
	}
	if n < fenceLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func parseMarkdownLine(raw string) parsedMDLine {
	ln := parsedMDLine{raw: raw}
	if strings.TrimSpace(raw) == "" {
		ln.isBlank = true
		return ln
	}

	// Measure indentation (tab = 4 spaces).
	indent := 0
	idx := 0
	for idx < len(raw) {
		if raw[idx] == ' ' {
			indent++
			idx++
		} else if raw[idx] == '\t' {
			indent += 4
			idx++
		} else {
			break
		}
	}
	ln.indent = indent
	work := strings.TrimSpace(raw[idx:])

	// Strip leading blockquote markers (`> `).
	hadBlockquote := false
	for strings.HasPrefix(work, ">") {
		hadBlockquote = true
		work = strings.TrimSpace(strings.TrimPrefix(work, ">"))
	}
	if work == "" {
		ln.isBlank = true
		return ln
	}

	if reHorizontalRule.MatchString(work) {
		ln.isRule = true
		return ln
	}
	if strings.HasPrefix(work, "|") && strings.HasSuffix(work, "|") && strings.Count(work, "|") >= 2 {
		ln.isTable = true
		return ln
	}

	if m := reHeadingPrefix.FindStringSubmatch(work); m != nil {
		ln.isHeading = true
		ln.body = strings.TrimSpace(m[1])
		return ln
	}

	if m := reOptionWordItem.FindStringSubmatch(work); m != nil {
		ln.listKind = listOption
		if m[2] != "" {
			ln.body = strings.TrimSpace(m[2] + " " + m[3])
		} else {
			ln.body = strings.TrimSpace(m[3])
		}
		return ln
	}
	if reBoldOptionItem.MatchString(work) {
		ln.listKind = listOption
		ln.body = work
		return ln
	}
	if m := reNumberedItem.FindStringSubmatch(work); m != nil {
		ln.listKind = listNumbered
		ln.listNum, _ = strconv.Atoi(m[1])
		ln.body = strings.TrimSpace(m[2])
		return ln
	}
	if m := reLetteredItem.FindStringSubmatch(work); m != nil {
		ln.listKind = listLettered
		ln.body = strings.TrimSpace(m[3])
		return ln
	}
	if m := reBulletItem.FindStringSubmatch(work); m != nil {
		ln.listKind = listBullet
		ln.body = strings.TrimSpace(m[1])
		return ln
	}

	// Indented non-list code line (e.g. 4-space indented SQL/TS snippet).
	if !hadBlockquote && indent >= 4 {
		ln.isCodeLine = true
		return ln
	}

	ln.body = work
	return ln
}

type questionLineEntry struct {
	header      string
	question    string
	inlineOpts  []QuestionOption
	multiSelect bool
}

func extractQuestionEntriesFromLine(body string) []questionLineEntry {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return nil
	}

	// Quick rejection: if masking inline code, URLs, and Markdown link targets leaves no `?`, bail fast.
	masked := maskNonProseForQuestionCheck(trimmed)
	if !strings.ContainsRune(masked, '?') {
		return nil
	}

	// Check for optional bold header prefix like "**Datenbank**: Welche DB soll verwendet werden?"
	lineHeader := ""
	work := trimmed
	if m := reHeaderPrefixBold.FindStringSubmatch(work); m != nil {
		hdr := firstNonEmpty(m[1], m[2])
		rest := strings.TrimSpace(m[3])
		if hdr != "" && len(strings.Fields(hdr)) <= 4 && strings.ContainsRune(maskNonProseForQuestionCheck(rest), '?') {
			lineHeader = strings.TrimSpace(hdr)
			work = rest
		}
	}

	sentences := splitProseSentences(work)
	out := make([]questionLineEntry, 0, len(sentences))

	for idx, sent := range sentences {
		entry, ok := parseQuestionSentence(sent)
		if !ok {
			continue
		}
		if idx == 0 && entry.header == "" && lineHeader != "" {
			entry.header = lineHeader
		}
		out = append(out, entry)
	}
	return out
}

func parseQuestionSentence(rawSentence string) (questionLineEntry, bool) {
	s := strings.TrimSpace(rawSentence)
	if s == "" {
		return questionLineEntry{}, false
	}

	// Unwrap markdown links [label](url) -> label so query params in URLs don't interfere.
	s = reMarkdownLink.ReplaceAllString(s, "$1")
	masked := maskNonProseForQuestionCheck(s)
	if !strings.ContainsRune(masked, '?') {
		return questionLineEntry{}, false
	}

	// Check if the sentence ends with a question mark, optionally followed by markdown wrappers
	// (e.g. `**...?**`) or a trailing parenthetical (`... ? (JWT / Session-Cookie)` or `... ? (Mehrfachauswahl)`).
	var trailingParen string
	work := strings.TrimSpace(s)
	workMasked := strings.TrimSpace(masked)

	trimmedForParen := strings.TrimRight(work, "*_. ")
	if strings.HasSuffix(trimmedForParen, ")") {
		if base, paren, ok := splitTrailingBalancedParen(trimmedForParen); ok {
			base = strings.TrimRight(base, "*_ ")
			baseMasked := strings.TrimSpace(maskNonProseForQuestionCheck(base))
			if endsWithQuestionMark(baseMasked) {
				work = strings.TrimSpace(base)
				workMasked = baseMasked
				trailingParen = strings.TrimSpace(paren)
			}
		}
	}

	if !endsWithQuestionMark(workMasked) {
		return questionLineEntry{}, false
	}

	// Verify the character immediately before the final `?` (in masked text) is natural prose,
	// rejecting SQL placeholders (`WHERE id = ?`), ternary/code operators, and bare `?`.
	if !isNaturalQuestionEnding(workMasked) {
		return questionLineEntry{}, false
	}

	// Reject obvious raw code/SQL lines even outside fenced code blocks.
	plainCheck := strings.TrimSpace(cleanInlineMarkdown(work))
	if reCodeLinePrefix.MatchString(plainCheck) && (strings.Contains(plainCheck, "=") || strings.Contains(plainCheck, ":") || strings.Contains(plainCheck, ";") || strings.Contains(plainCheck, "*")) {
		return questionLineEntry{}, false
	}

	multi := hasMultiSelectCue(work) || hasMultiSelectCue(trailingParen)

	// Extract inline options from trailing parenthetical first, then from pre-`?` parenthetical.
	var inlineOpts []QuestionOption
	if trailingParen != "" {
		inlineOpts = parseInlineChoiceList(trailingParen)
	}

	// Extract optional bold header prefix inside this sentence (e.g. "**Auth:** Welches Verfahren?").
	header := ""
	if m := reHeaderPrefixBold.FindStringSubmatch(work); m != nil {
		hdr := firstNonEmpty(m[1], m[2])
		rest := strings.TrimSpace(m[3])
		if hdr != "" && len(strings.Fields(hdr)) <= 4 && len([]rune(cleanQuestionText(rest))) >= minQuestionRunes && endsWithQuestionMark(maskNonProseForQuestionCheck(rest)) {
			header = strings.TrimSpace(hdr)
			work = rest
		}
	}

	cleanedQ := cleanQuestionText(work)
	if len(inlineOpts) == 0 {
		if qWithoutParen, preOpts := extractPreQuestionInlineChoices(cleanedQ); len(preOpts) > 0 {
			inlineOpts = preOpts
			// Keep the original question readable if stripping would make it awkward/too short;
			// otherwise strip pure choice parentheticals cleanly.
			if len([]rune(qWithoutParen)) >= minQuestionRunes {
				cleanedQ = qWithoutParen
			}
		}
	}

	if len([]rune(cleanedQ)) < minQuestionRunes {
		return questionLineEntry{}, false
	}
	// Reject questions that are purely a URL.
	if reURL.MatchString(cleanedQ) && strings.TrimSpace(reURL.ReplaceAllString(cleanedQ, "")) == "" {
		return questionLineEntry{}, false
	}

	return questionLineEntry{
		header:      header,
		question:    cleanedQ,
		inlineOpts:  inlineOpts,
		multiSelect: multi,
	}, true
}

func collectFollowingOptions(lines []parsedMDLine, qIdx int) ([]QuestionOption, int) {
	qLine := lines[qIdx]
	j := qIdx + 1
	blanksBeforeFirst := 0
	for j < len(lines) && lines[j].isBlank {
		blanksBeforeFirst++
		if blanksBeforeFirst > 1 {
			return nil, qIdx + 1
		}
		j++
	}
	if j >= len(lines) {
		return nil, qIdx + 1
	}

	type rawOption struct {
		opt           QuestionOption
		listKind      mdListKind
		indent        int
		boldChoiceCue bool
	}

	var collected []rawOption
	lastConsumed := qIdx
	blanksBetween := 0

	for j < len(lines) {
		ln := lines[j]
		if ln.isBlank {
			blanksBetween++
			if blanksBetween > 1 {
				break
			}
			j++
			continue
		}
		if ln.isHeading || ln.isRule || ln.isTable || ln.isCodeLine {
			break
		}

		// CRITICAL: If a subsequent line itself is a question (ends with `?`), it is a separate
		// question — NEVER swallow it as an option of the previous question!
		if isLineAQuestion(ln.body) {
			break
		}

		if ln.listKind == listNone {
			// Allow a single short indented continuation line under the most recent option.
			if len(collected) > 0 && blanksBetween == 0 && ln.indent > collected[len(collected)-1].indent {
				cont := cleanInlineMarkdown(ln.body)
				if cont != "" {
					prev := &collected[len(collected)-1]
					if prev.opt.Description == "" {
						prev.opt.Description = cont
					} else {
						prev.opt.Description += " " + cont
					}
					lastConsumed = j
					j++
					continue
				}
			}
			break
		}

		// If the question itself was a numbered list item (e.g. `1. Welche DB?`) and the next
		// line is a sibling numbered item at the same or lesser indent with number > 1
		// (e.g. `2. Hinweis: ...`), it's a sibling list item, NOT an option for Q1!
		if qLine.listKind == listNumbered && ln.listKind == listNumbered && ln.indent <= qLine.indent && ln.listNum > 1 {
			break
		}

		// If we already started collecting options of one style/indent, don't cross into an
		// outer sibling list item at shallower indentation.
		if len(collected) > 0 && ln.indent < collected[0].indent {
			break
		}

		opt, boldCue := parseMarkdownOption(ln.body)
		if opt.Label == "" {
			break
		}

		blanksBetween = 0
		collected = append(collected, rawOption{
			opt:           opt,
			listKind:      ln.listKind,
			indent:        ln.indent,
			boldChoiceCue: boldCue,
		})
		lastConsumed = j
		j++

		if len(collected) >= maxOptionsPerQuestion {
			break
		}
	}

	if len(collected) == 0 {
		return nil, qIdx + 1
	}

	// Validate minimum option counts by list style:
	// - Bullets require at least 2 items, OR at least 1 item starting with `**Option` / bold choice label.
	// - Numbered/lettered items require at least 2 items (unless explicit `Option A:` prefix).
	firstKind := collected[0].listKind
	if len(collected) == 1 {
		switch firstKind {
		case listBullet:
			if !collected[0].boldChoiceCue {
				return nil, qIdx + 1
			}
		case listOption:
			// Explicit `Option A:` is always an option.
		default:
			return nil, qIdx + 1
		}
	}

	opts := make([]QuestionOption, 0, len(collected))
	seen := make(map[string]bool, len(collected))
	for _, item := range collected {
		key := strings.ToLower(strings.TrimSpace(item.opt.Label))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		item.opt.ID = fmt.Sprintf("opt-%d", len(opts)+1)
		opts = append(opts, item.opt)
	}
	if len(opts) == 0 {
		return nil, qIdx + 1
	}
	return opts, lastConsumed + 1
}

func isLineAQuestion(body string) bool {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return false
	}
	masked := strings.TrimSpace(maskNonProseForQuestionCheck(reMarkdownLink.ReplaceAllString(trimmed, "$1")))
	if !strings.ContainsRune(masked, '?') {
		return false
	}
	if strings.HasSuffix(masked, ")") {
		if base, _, ok := splitTrailingBalancedParen(trimmed); ok {
			baseMasked := strings.TrimSpace(maskNonProseForQuestionCheck(reMarkdownLink.ReplaceAllString(base, "$1")))
			if endsWithQuestionMark(baseMasked) && isNaturalQuestionEnding(baseMasked) {
				return true
			}
		}
	}
	return endsWithQuestionMark(masked) && isNaturalQuestionEnding(masked)
}

func parseMarkdownOption(raw string) (QuestionOption, bool) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return QuestionOption{}, false
	}

	lowerBody := strings.ToLower(body)
	boldChoiceCue := strings.HasPrefix(lowerBody, "**option") ||
		strings.HasPrefix(lowerBody, "**variante") ||
		reBoldPrefixColon.MatchString(body) ||
		reBoldColonInside.MatchString(body) ||
		reBoldDashSep.MatchString(body)

	// Unwrap markdown links [label](url) -> label.
	body = reMarkdownLink.ReplaceAllString(body, "$1")

	var label, desc string
	var recommended bool

	// Check leading recommendation tag before bold label, e.g. `(Empfohlen) **PostgreSQL** — Desc`.
	if cleaned, rec := stripRecommendedMarker(body); rec {
		recommended = true
		body = cleaned
	}

	switch {
	case reBoldDashSep.MatchString(body):
		m := reBoldDashSep.FindStringSubmatch(body)
		label = m[1]
		if m[2] != "" {
			if _, rec := stripRecommendedMarker(m[2]); rec {
				recommended = true
			} else {
				label = strings.TrimSpace(label + " " + m[2])
			}
		}
		desc = m[3]
	case reBoldPrefixColon.MatchString(body):
		m := reBoldPrefixColon.FindStringSubmatch(body)
		label = m[1]
		desc = m[2]
	case reBoldColonInside.MatchString(body):
		m := reBoldColonInside.FindStringSubmatch(body)
		label = m[1]
		desc = m[2]
	default:
		label, desc = splitOptionLabelAndDescription(body)
	}

	label = cleanInlineMarkdown(label)
	desc = cleanInlineMarkdown(desc)

	var recL, recD bool
	label, recL = stripRecommendedMarker(label)
	desc, recD = stripRecommendedMarker(desc)
	recommended = recommended || recL || recD

	label = strings.TrimSpace(strings.TrimRight(label, ":-–—"))
	desc = strings.TrimSpace(strings.TrimLeft(desc, ":-–—"))

	if label == "" {
		label = strings.TrimSpace(cleanInlineMarkdown(raw))
		label, recL = stripRecommendedMarker(label)
		recommended = recommended || recL
		desc = ""
	}

	return QuestionOption{
		Label:       label,
		Description: desc,
		Recommended: recommended,
	}, boldChoiceCue
}

func splitOptionLabelAndDescription(body string) (string, string) {
	// Priority 1: explicit em-dash / en-dash / spaced-hyphen separators.
	for _, sep := range []string{" — ", " – ", " - ", "—", "–"} {
		if idx := strings.Index(body, sep); idx > 0 {
			left := strings.TrimSpace(body[:idx])
			right := strings.TrimSpace(body[idx+len(sep):])
			if left != "" && right != "" {
				return left, right
			}
		}
	}
	// Priority 2: colon + space (skip URL schemes like http:// and long prose prefixes).
	if idx := strings.Index(body, ": "); idx > 0 {
		left := strings.TrimSpace(body[:idx])
		right := strings.TrimSpace(body[idx+2:])
		lowerLeft := strings.ToLower(left)
		if left != "" && right != "" &&
			len([]rune(left)) <= 64 &&
			!strings.HasSuffix(lowerLeft, "http") &&
			!strings.HasSuffix(lowerLeft, "https") &&
			!strings.HasSuffix(lowerLeft, "ws") &&
			!strings.HasSuffix(lowerLeft, "wss") {
			return left, right
		}
	}
	return body, ""
}

func stripRecommendedMarker(s string) (string, bool) {
	cur := strings.TrimSpace(s)
	if cur == "" {
		return "", false
	}
	found := false
	for {
		next := reRecPrefix.ReplaceAllString(cur, "")
		if next != cur {
			found = true
			cur = strings.TrimSpace(next)
			continue
		}
		next = reRecSuffix.ReplaceAllString(cur, "")
		if next != cur {
			found = true
			cur = strings.TrimSpace(next)
			continue
		}
		break
	}
	return cur, found
}

func maskNonProseForQuestionCheck(s string) string {
	// Mask inline code spans (double-backtick first, then single-backtick) and URLs
	// so `?` inside code (`foo?.bar`, `a ? b : c`, `WHERE id = ?`) or URLs (`?id=1`) is ignored.
	out := reDoubleBackticks.ReplaceAllString(s, " ")
	out = reSingleBackticks.ReplaceAllString(out, " ")
	out = reURL.ReplaceAllString(out, " ")
	return out
}

func endsWithQuestionMark(masked string) bool {
	s := strings.TrimSpace(masked)
	// Strip trailing markdown emphasis and closing quotes around the question mark.
	for len(s) > 0 {
		last := s[len(s)-1]
		if last == '*' || last == '_' || last == '"' || last == '\'' {
			s = strings.TrimSpace(s[:len(s)-1])
			continue
		}
		if strings.HasSuffix(s, "“") || strings.HasSuffix(s, "”") || strings.HasSuffix(s, "»") || strings.HasSuffix(s, "«") {
			runes := []rune(s)
			s = strings.TrimSpace(string(runes[:len(runes)-1]))
			continue
		}
		break
	}
	return strings.HasSuffix(s, "?")
}

func isNaturalQuestionEnding(masked string) bool {
	s := strings.TrimSpace(masked)
	for len(s) > 0 {
		last := s[len(s)-1]
		if last == '*' || last == '_' || last == '"' || last == '\'' {
			s = strings.TrimSpace(s[:len(s)-1])
			continue
		}
		if strings.HasSuffix(s, "“") || strings.HasSuffix(s, "”") || strings.HasSuffix(s, "»") || strings.HasSuffix(s, "«") {
			runes := []rune(s)
			s = strings.TrimSpace(string(runes[:len(runes)-1]))
			continue
		}
		break
	}
	if !strings.HasSuffix(s, "?") {
		return false
	}
	before := strings.TrimSpace(strings.TrimSuffix(s, "?"))
	if before == "" {
		return false
	}
	runes := []rune(before)
	prev := runes[len(runes)-1]
	// Reject operator/code characters before `?` (e.g. `id = ?`, `( ?`, `: ?`, `?.`).
	switch prev {
	case '=', '+', '-', '*', '/', '<', '>', '!', '&', '|', ':', ',', '(', '[', '{', ';', '?', '\\':
		return false
	}
	return true
}

func splitTrailingBalancedParen(s string) (base string, inner string, ok bool) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasSuffix(trimmed, ")") {
		return "", "", false
	}
	depth := 0
	for i := len(trimmed) - 1; i >= 0; i-- {
		switch trimmed[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return strings.TrimSpace(trimmed[:i]), strings.TrimSpace(trimmed[i+1 : len(trimmed)-1]), true
			}
		}
	}
	return "", "", false
}

func extractPreQuestionInlineChoices(q string) (string, []QuestionOption) {
	if !strings.HasSuffix(q, "?") {
		return q, nil
	}
	withoutQ := strings.TrimSpace(strings.TrimSuffix(q, "?"))
	if !strings.HasSuffix(withoutQ, ")") {
		return q, nil
	}
	base, inner, ok := splitTrailingBalancedParen(withoutQ)
	if !ok || strings.TrimSpace(base) == "" {
		return q, nil
	}
	opts := parseInlineChoiceList(inner)
	if len(opts) == 0 {
		return q, nil
	}
	return strings.TrimSpace(base) + "?", opts
}

func parseInlineChoiceList(raw string) []QuestionOption {
	inner := strings.TrimSpace(raw)
	if inner == "" {
		return nil
	}
	// Strip optional leading hint like "z. B.", "z.B.", "e.g.", "Optionen:", "Choices:".
	for _, prefix := range []string{"z. b.", "z.b.", "e.g.", "optionen:", "choices:", "options:"} {
		if strings.HasPrefix(strings.ToLower(inner), prefix) {
			inner = strings.TrimSpace(inner[len(prefix):])
			break
		}
	}
	if inner == "" {
		return nil
	}

	var parts []string
	switch {
	case strings.Contains(inner, " | "):
		parts = strings.Split(inner, " | ")
	case strings.Contains(inner, "|"):
		parts = strings.Split(inner, "|")
	case strings.Contains(inner, " / "):
		parts = strings.Split(inner, " / ")
	case strings.Contains(inner, "/"):
		// Guard against filesystem paths / API routes like `(/api/v1/users)` or `(internal/repochats/manager.go)`.
		if looksLikePathOrURL(inner) {
			return nil
		}
		parts = strings.Split(inner, "/")
	default:
		return nil
	}

	if len(parts) < 2 || len(parts) > maxOptionsPerQuestion {
		return nil
	}

	opts := make([]QuestionOption, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		lbl, rec := stripRecommendedMarker(cleanInlineMarkdown(p))
		lbl = strings.TrimSpace(lbl)
		if lbl == "" || len([]rune(lbl)) > 64 {
			return nil
		}
		key := strings.ToLower(lbl)
		if seen[key] {
			continue
		}
		seen[key] = true
		opts = append(opts, QuestionOption{
			ID:          fmt.Sprintf("opt-%d", len(opts)+1),
			Label:       lbl,
			Recommended: rec,
		})
	}
	if len(opts) < 2 {
		return nil
	}
	return opts
}

func looksLikePathOrURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../") {
		return true
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "\\") {
		return true
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || len(parts) > 5 {
		return true
	}
	// Reject file extensions or multi-segment all-lowercase paths (e.g. `internal/repochats/types`).
	allLowerPath := len(parts) >= 3
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || strings.Contains(p, ".") {
			return true
		}
		if p != strings.ToLower(p) {
			allLowerPath = false
		}
	}
	return allLowerPath
}

func splitProseSentences(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var out []string
	start := 0
	inCode := false

	for i := 0; i < len(text); i++ {
		if text[i] == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		ch := text[i]
		if ch != '.' && ch != '!' && ch != '?' {
			continue
		}
		// Must be followed by whitespace to end a sentence.
		if i+1 >= len(text) || (text[i+1] != ' ' && text[i+1] != '\t') {
			continue
		}

		// Peek next non-space token.
		nextPos := i + 1
		for nextPos < len(text) && (text[nextPos] == ' ' || text[nextPos] == '\t') {
			nextPos++
		}
		if nextPos >= len(text) {
			continue
		}

		// Keep trailing parenthetical choices attached to the `?` (e.g. `laufen? (JWT / Cookie)`).
		if ch == '?' && text[nextPos] == '(' {
			continue
		}
		// Keep closing markdown emphasis attached to `?` (e.g. `**laufen?** (JWT / Cookie)`).
		if ch == '.' && isTrailingAbbreviation(text[start:i+1]) {
			continue
		}

		// Require next sentence to start with an uppercase letter, bold/quote wrapper, or digit.
		nextRune := firstRune(text[nextPos:])
		if !unicode.IsUpper(nextRune) && nextRune != '*' && nextRune != '"' && nextRune != '„' && nextRune != '\'' {
			continue
		}

		seg := strings.TrimSpace(text[start : i+1])
		if seg != "" {
			out = append(out, seg)
		}
		start = nextPos
	}

	if tail := strings.TrimSpace(text[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func isTrailingAbbreviation(prefix string) bool {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" {
		return false
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false
	}
	last := strings.ToLower(strings.TrimLeft(fields[len(fields)-1], "([\"„'*_"))
	switch last {
	case "z.b.", "b.", "d.h.", "h.", "u.a.", "s.o.", "v.a.", "bzw.", "etc.", "usw.", "ca.", "nr.", "vgl.", "inkl.", "exkl.", "ggf.", "evtl.", "e.g.", "i.e.", "vs.", "dr.", "mr.", "mrs.", "ms.", "prof.", "fig.", "no.":
		return true
	}
	return false
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func cleanQuestionText(raw string) string {
	s := cleanInlineMarkdown(raw)
	s = reMultiWhitespace.ReplaceAllString(strings.TrimSpace(s), " ")
	return s
}

func cleanInlineMarkdown(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reMarkdownLink.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	// Unwrap inline code spans cleanly while preserving their text content.
	s = reDoubleBackticks.ReplaceAllStringFunc(s, func(m string) string {
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(m, "``"), "``"))
	})
	s = reSingleBackticks.ReplaceAllStringFunc(s, func(m string) string {
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(m, "`"), "`"))
	})
	// Strip outer italic `*...*` when the entire string is wrapped.
	if len(s) >= 2 && strings.HasPrefix(s, "*") && strings.HasSuffix(s, "*") && strings.Count(s, "*") == 2 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return strings.TrimSpace(s)
}

func hasMultiSelectCue(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	lower := strings.ToLower(text)
	for _, cue := range []string{
		"mehrfachauswahl",
		"mehrere möglich",
		"mehrere auswählen",
		"mehrere wählen",
		"mehrere optionen",
		"alle zutreffenden",
		"select all",
		"one or more",
		"multiple allowed",
		"select multiple",
		"multiple selections",
		"multiple choices",
		"choose multiple",
		"multi-select",
		"multiselect",
	} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

func isRhetoricalExplanatoryHeading(q string) bool {
	lower := strings.ToLower(strings.TrimSpace(q))
	for _, prefix := range []string{
		"warum ", "wieso ", "weshalb ", "was ist ", "was macht ", "wie funktioniert ", "wie funktionieren ",
		"why ", "how does ", "how do ", "what is ", "what are ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isSelfAnsweredBinaryReply(nextProse string) bool {
	lower := strings.ToLower(strings.TrimSpace(nextProse))
	for _, prefix := range []string{"ja,", "ja.", "ja —", "ja –", "nein,", "nein.", "nein —", "nein –", "yes,", "yes.", "no,", "no."} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func detectBinaryDecisionLanguage(q string) string {
	lower := strings.ToLower(strings.TrimSpace(q))
	if lower == "" {
		return ""
	}

	// Open-ended W-questions (e.g. "Welche Datenbank soll ich nehmen?" or "What should I name it?")
	// must NEVER receive synthetic Yes/No options.
	for _, wPrefix := range []string{
		"wer ", "was ", "wie ", "wo ", "wann ", "warum ", "wieso ", "weshalb ",
		"welche ", "welcher ", "welches ", "welchen ", "welchem ",
		"wofür ", "womit ", "wohin ", "woher ", "wieviel ", "wie viele ",
		"who ", "what ", "where ", "when ", "why ", "how ", "which ", "whose ", "whom ",
	} {
		if strings.HasPrefix(lower, wPrefix) {
			return ""
		}
	}

	// Inspect the full question and any trailing clause after `:` or `, ` for yes/no decision cues.
	clauses := []string{lower}
	for _, sep := range []string{": ", ", "} {
		if idx := strings.LastIndex(lower, sep); idx >= 0 {
			clauses = append(clauses, strings.TrimSpace(lower[idx+len(sep):]))
		}
	}

	// Strip optional leading conjunctions like "und ", "and ", "also ".
	stripConj := func(s string) string {
		for _, c := range []string{"und ", "oder ", "also ", "and ", "or ", "so "} {
			if strings.HasPrefix(s, c) {
				return strings.TrimSpace(s[len(c):])
			}
		}
		return s
	}

	germanCues := []string{"soll ich", "sollen wir", "möchtest du", "möchten sie", "willst du", "darf ich", "wollen wir", "kann ich"}
	englishCues := []string{"should i", "should we", "would you like", "do you want", "shall i", "shall we"}

	for _, clause := range clauses {
		c := stripConj(clause)
		for _, cue := range germanCues {
			if strings.HasPrefix(c, cue) {
				return "de"
			}
		}
		for _, cue := range englishCues {
			if strings.HasPrefix(c, cue) {
				return "en"
			}
		}
	}

	// Fallback substring check (still guarded by W-prefix exclusion above).
	for _, cue := range germanCues {
		if strings.Contains(lower, cue) {
			return "de"
		}
	}
	for _, cue := range englishCues {
		if strings.Contains(lower, cue) {
			return "en"
		}
	}
	return ""
}

func buildBinaryDecisionOptions(lang string) []QuestionOption {
	if lang == "en" {
		return []QuestionOption{
			{ID: "opt-1", Label: "Yes, go ahead", Recommended: true},
			{ID: "opt-2", Label: "No, let's adjust first"},
		}
	}
	return []QuestionOption{
		{ID: "opt-1", Label: "Ja, bitte umsetzen", Recommended: true},
		{ID: "opt-2", Label: "Nein, erst anders planen"},
	}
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
