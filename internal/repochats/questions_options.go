package repochats

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reBoldPrefixColon = regexp.MustCompile(`^\*\*([^*]+?)\*\*\s*:\s*(.+)$`)
	reBoldColonInside = regexp.MustCompile(`^\*\*([^*]+?):\*\*\s*(.+)$`)
	reBoldDashSep     = regexp.MustCompile(`^\*\*([^*]+?)\*\*(?:\s*(\([^)]+\)|\[[^\]]+\]))?\s*(?:—|–|\s-\s)\s*(.+)$`)

	reRecPrefix = regexp.MustCompile(`(?i)^(?:\*{0,2}[\(\[]\s*(?:recommended|empfohlen)\s*[\)\]]\*{0,2})\s*[:\-–—]?\s*`)
	reRecSuffix = regexp.MustCompile(`(?i)(?:\s*[,:\-–—]?\s*\*{0,2}[\(\[]\s*(?:recommended|empfohlen)\s*[\)\]]\*{0,2}|\s*(?:—|–|-)\s*\*{0,2}(?:recommended|empfohlen)\*{0,2})\s*$`)
)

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
