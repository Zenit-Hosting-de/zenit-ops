package repochats

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	reHeadingPrefix    = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	reNumberedItem     = regexp.MustCompile(`^(\d{1,2})[.)]\s+(.+)$`)
	reLetteredItem     = regexp.MustCompile(`^(?:\(([a-hA-H])\)|([a-hA-H])[.)])\s+(.+)$`)
	reOptionWordItem   = regexp.MustCompile(`(?i)^(?:option|variante|choice|ansatz)\s+([a-h0-9]{1,2})(?:\s*(\([^)]+\)|\[[^\]]+\]))?\s*[:\-–—]\s*(.+)$`)
	reBoldOptionItem   = regexp.MustCompile(`(?i)^\*\*(?:option|variante|choice|ansatz)\s+[a-h0-9]{1,2}\b[^*]*\*\*(?:\s*(?:\([^)]+\)|\[[^\]]+\]))?\s*[:\-–—]\s*.+$`)
	reBulletItem       = regexp.MustCompile(`^(?:[-*+•])\s+(?:\[[ xX]\]\s+)?(.+)$`)
	reHorizontalRule   = regexp.MustCompile(`^(?:[-*_]\s*){3,}$`)
	reHeaderPrefixBold = regexp.MustCompile(`^(?:\*\*([^*?:]{2,36})\*\*\s*:|\*\*([^*?:]{2,36}):\*\*)\s+(.+)$`)
	reCodeLinePrefix   = regexp.MustCompile(`(?i)^(?:const|let|var|func|function|return|select|insert|update|delete|where|if|for|while|switch|case|type|import|export|class|interface|struct)\b`)
)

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
