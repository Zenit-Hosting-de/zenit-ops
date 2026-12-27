package repochats

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reURL             = regexp.MustCompile(`(?i)\b(?:https?|wss?)://\S+`)
	reMarkdownLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	reDoubleBackticks = regexp.MustCompile("``[^`]+``")
	reSingleBackticks = regexp.MustCompile("`[^`]+`")
	reMultiWhitespace = regexp.MustCompile(`\s+`)
)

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
