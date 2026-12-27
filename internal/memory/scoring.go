package memory

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// --- Scoring, sorting & formatting helpers ---

var queryStopWords = map[string]struct{}{
	// German stop words
	"der": {}, "die": {}, "das": {}, "den": {}, "dem": {}, "des": {},
	"ein": {}, "eine": {}, "einer": {}, "einem": {}, "einen": {}, "eines": {},
	"und": {}, "oder": {}, "aber": {}, "doch": {}, "denn": {}, "weil": {}, "dass": {},
	"wenn": {}, "als": {}, "wie": {}, "für": {}, "fuer": {}, "mit": {}, "von": {}, "vom": {},
	"aus": {}, "bei": {}, "beim": {}, "nach": {}, "vor": {}, "über": {}, "ueber": {},
	"unter": {}, "durch": {}, "auf": {}, "im": {}, "in": {}, "am": {}, "an": {}, "um": {},
	"zu": {}, "zum": {}, "zur": {}, "ist": {}, "sind": {}, "war": {}, "waren": {},
	"wird": {}, "werden": {}, "hat": {}, "haben": {}, "hatte": {}, "kann": {}, "können": {},
	"koennen": {}, "soll": {}, "sollen": {}, "muss": {}, "müssen": {}, "muessen": {},
	"nicht": {}, "kein": {}, "keine": {}, "auch": {}, "noch": {}, "nur": {}, "schon": {},
	"sehr": {}, "mehr": {}, "hier": {}, "dort": {}, "dies": {}, "diese": {}, "dieser": {},
	"dieses": {}, "alle": {}, "alles": {}, "wir": {}, "ihr": {}, "sie": {}, "ich": {},
	"bitte": {}, "mal": {}, "sich": {}, "so": {}, "da": {}, "es": {}, "er": {},
	// English stop words
	"the": {}, "and": {}, "for": {}, "that": {}, "this": {}, "with": {}, "from": {},
	"into": {}, "onto": {}, "over": {}, "under": {}, "about": {}, "above": {}, "below": {},
	"between": {}, "through": {}, "during": {}, "before": {}, "after": {}, "are": {},
	"was": {}, "were": {}, "been": {}, "being": {}, "have": {}, "has": {}, "had": {},
	"does": {}, "did": {}, "will": {}, "would": {}, "shall": {}, "should": {}, "can": {},
	"could": {}, "may": {}, "might": {}, "must": {}, "not": {}, "only": {}, "also": {},
	"very": {}, "just": {}, "more": {}, "most": {}, "some": {}, "any": {}, "all": {},
	"each": {}, "every": {}, "both": {}, "such": {}, "than": {}, "then": {}, "when": {},
	"where": {}, "which": {}, "who": {}, "whom": {}, "whose": {}, "what": {}, "why": {},
	"how": {}, "our": {}, "your": {}, "their": {}, "its": {}, "his": {}, "her": {},
	"you": {}, "they": {}, "them": {}, "she": {}, "him": {}, "but": {}, "nor": {},
	"yet": {}, "out": {}, "off": {}, "use": {}, "using": {}, "please": {}, "make": {},
	"need": {}, "to": {}, "of": {}, "on": {}, "at": {}, "by": {}, "is": {}, "it": {},
	"as": {}, "be": {}, "or": {}, "we": {}, "do": {},
}

type corpusStats struct {
	docCount  int
	avgDocLen float64
	docFreq   map[string]int
}

func buildCorpusStats(entries []Entry, tokens []string) corpusStats {
	stats := corpusStats{
		docCount: len(entries),
		docFreq:  make(map[string]int, len(tokens)),
	}
	if len(entries) == 0 {
		stats.avgDocLen = 1
		return stats
	}

	totalLen := 0
	for _, e := range entries {
		totalLen += len(e.Title) + len(e.Content)
		if len(tokens) == 0 {
			continue
		}
		combined := strings.ToLower(e.Title + " " + e.Content + " " + string(e.Type) + " " + strings.Join(e.Tags, " "))
		for _, tok := range tokens {
			if strings.Contains(combined, tok) {
				stats.docFreq[tok]++
			}
		}
	}
	stats.avgDocLen = float64(totalLen) / float64(len(entries))
	if stats.avgDocLen < 32 {
		stats.avgDocLen = 32
	}
	return stats
}

func scoreEntryTFIDF(e Entry, queryLower string, tokens []string, stats corpusStats) float64 {
	titleLower := strings.ToLower(e.Title)
	contentLower := strings.ToLower(e.Content)
	typeLower := strings.ToLower(string(e.Type))
	sourceLower := strings.ToLower(e.Source)
	tagsLower := make([]string, len(e.Tags))
	for i, tag := range e.Tags {
		tagsLower[i] = strings.ToLower(tag)
	}

	var score float64

	// Phrase matches give strong signal when the query contains multiple tokens.
	if queryLower != "" && len(tokens) > 0 {
		if strings.Contains(titleLower, queryLower) {
			score += 14.0
		}
		if strings.Contains(contentLower, queryLower) {
			score += 7.0
		}
	}

	docLen := float64(len(e.Title) + len(e.Content))
	if docLen < 16 {
		docLen = 16
	}
	lengthNorm := 0.7 + 0.3*(docLen/stats.avgDocLen)

	matchedTokens := 0
	for _, tok := range tokens {
		var tokScore float64

		if tfTitle := strings.Count(titleLower, tok); tfTitle > 0 {
			tokScore += 8.0 * (1.0 + math.Log(float64(tfTitle)))
			if containsWord(titleLower, tok) {
				tokScore += 3.5
			}
		}

		for _, tag := range tagsLower {
			if tag == tok {
				tokScore += 11.0
				break
			}
			if strings.Contains(tag, tok) {
				tokScore += 5.5
				break
			}
		}

		if typeLower == tok {
			tokScore += 6.5
		} else if strings.Contains(typeLower, tok) {
			tokScore += 3.0
		}

		if tfContent := strings.Count(contentLower, tok); tfContent > 0 {
			// Sublinear TF weighting normalized by document length (BM25-inspired).
			tfWeight := (1.0 + math.Log(float64(tfContent))) / lengthNorm
			if containsWord(contentLower, tok) {
				tfWeight *= 1.25
			}
			tokScore += 4.0 * tfWeight
		}

		if sourceLower != "" && strings.Contains(sourceLower, tok) {
			tokScore += 1.0
		}

		if tokScore > 0 {
			df := stats.docFreq[tok]
			idf := 1.0
			if stats.docCount > 0 {
				idf = 1.0 + math.Log(float64(stats.docCount+1)/float64(df+1))
			}
			matchedTokens++
			score += tokScore * idf
		}
	}

	if len(tokens) > 1 && matchedTokens > 0 {
		coverage := float64(matchedTokens) / float64(len(tokens))
		score += 6.0 * coverage
		if matchedTokens == len(tokens) {
			score += 8.0
		}
	}

	if score > 0 && e.Pinned {
		score += 2.0
	}

	return score
}

func tokenizeQuery(q string) []string {
	raw := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	})
	seen := make(map[string]struct{}, len(raw)*2)
	tokens := make([]string, 0, len(raw))
	add := func(tok string) {
		tok = strings.Trim(tok, "-_")
		if tok == "" {
			return
		}
		if _, ok := seen[tok]; ok {
			return
		}
		seen[tok] = struct{}{}
		tokens = append(tokens, tok)
	}

	for _, part := range raw {
		add(part)
		if strings.ContainsAny(part, "-_") {
			for _, sub := range strings.FieldsFunc(part, func(r rune) bool {
				return r == '-' || r == '_'
			}) {
				if utf8.RuneCountInString(sub) >= 2 {
					add(sub)
				}
			}
		}
	}

	// Filter 1-char noise tokens and German/English stop words whenever meaningful tokens remain.
	meaningful := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if utf8.RuneCountInString(tok) < 2 {
			continue
		}
		if _, isStop := queryStopWords[tok]; isStop {
			continue
		}
		meaningful = append(meaningful, tok)
	}
	if len(meaningful) > 0 {
		return meaningful
	}

	// Fallback if query consisted solely of stop words or 1-char terms: keep non-trivial tokens.
	if len(tokens) > 1 {
		filtered := make([]string, 0, len(tokens))
		for _, tok := range tokens {
			if utf8.RuneCountInString(tok) >= 2 {
				filtered = append(filtered, tok)
			}
		}
		if len(filtered) > 0 {
			return filtered
		}
	}
	return tokens
}

func containsWord(haystack, needle string) bool {
	idx := 0
	for {
		pos := strings.Index(haystack[idx:], needle)
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + len(needle)
		leftOK := start == 0
		if !leftOK {
			r, _ := utf8.DecodeLastRuneInString(haystack[:start])
			leftOK = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		rightOK := end == len(haystack)
		if !rightOK {
			r, _ := utf8.DecodeRuneInString(haystack[end:])
			rightOK = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		if leftOK && rightOK {
			return true
		}
		idx = start + 1
	}
}

func sortEntriesDefault(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		return entryBefore(entries[i], entries[j])
	})
}

func entryBefore(a, b Entry) bool {
	if a.Pinned != b.Pinned {
		return a.Pinned
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID < b.ID
}

func formatPromptEntryLine(e Entry) string {
	badge := strings.ToUpper(string(e.Type))
	if e.Pinned {
		badge += " | PINNED"
	}
	tagStr := ""
	if len(e.Tags) > 0 {
		quoted := make([]string, len(e.Tags))
		for i, t := range e.Tags {
			quoted[i] = "`" + t + "`"
		}
		tagStr = " (" + strings.Join(quoted, ", ") + ")"
	}
	compactContent := collapseWhitespace(e.Content)
	return fmt.Sprintf("- **[%s] %s**%s: %s\n", badge, e.Title, tagStr, compactContent)
}

func renderMarkdownDocument(entries []Entry) string {
	var sb strings.Builder
	sb.WriteString("# Projekt-Gedächtnis (Zenit Ops)\n\n")
	sb.WriteString("_Automatisch synchronisiert aus dem strukturierten Langzeit-Speicher (ADRs, Konventionen, Gotchas, API-Contracts, Infra & Snippets)._\n\n")

	if len(entries) == 0 {
		sb.WriteString("## Einträge\n\n")
		sb.WriteString("_Noch keine Einträge im Langzeit-Speicher vorhanden._\n")
		return sb.String()
	}

	var pinned []Entry
	byType := make(map[EntryType][]Entry)
	for _, e := range entries {
		if e.Pinned {
			pinned = append(pinned, e)
		} else {
			byType[e.Type] = append(byType[e.Type], e)
		}
	}

	writeEntry := func(e Entry) {
		prefix := ""
		if e.Pinned {
			prefix = "[PINNED] "
		}
		fmt.Fprintf(&sb, "### %s%s\n", prefix, e.Title)
		meta := []string{fmt.Sprintf("**Typ:** `%s`", e.Type)}
		if len(e.Tags) > 0 {
			quoted := make([]string, len(e.Tags))
			for i, t := range e.Tags {
				quoted[i] = "`" + t + "`"
			}
			meta = append(meta, "**Tags:** "+strings.Join(quoted, ", "))
		}
		if e.Source != "" {
			meta = append(meta, fmt.Sprintf("**Quelle:** `%s`", e.Source))
		}
		if !e.UpdatedAt.IsZero() {
			meta = append(meta, "**Aktualisiert:** "+e.UpdatedAt.UTC().Format("2006-01-02"))
		}
		sb.WriteString("- " + strings.Join(meta, " | ") + "\n\n")
		sb.WriteString(strings.TrimSpace(e.Content) + "\n\n")
	}

	if len(pinned) > 0 {
		sb.WriteString("## Gepinnte Kern-Entscheidungen\n\n")
		for _, e := range pinned {
			writeEntry(e)
		}
	}

	sections := []struct {
		t     EntryType
		title string
	}{
		{TypeADR, "Architektur-Entscheidungen (ADR)"},
		{TypeAPIContract, "API-Contracts"},
		{TypeConvention, "Konventionen"},
		{TypeGotcha, "Bekannte Fallstricke (Gotchas)"},
		{TypeInfra, "Infrastruktur & Betrieb"},
		{TypeSnippet, "Code-Snippets"},
	}

	for _, sec := range sections {
		items := byType[sec.t]
		if len(items) == 0 {
			continue
		}
		fmt.Fprintf(&sb, "## %s\n\n", sec.title)
		for _, e := range items {
			writeEntry(e)
		}
	}

	return sb.String()
}
