package providers

import (
	"regexp"
	"strings"
)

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

func hasModelToken(m, token string) bool {
	for _, part := range strings.FieldsFunc(m, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if part == token {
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
	case strings.Contains(m, "hydrogen"), strings.Contains(m, "flash"), hasModelToken(m, "mini"), strings.Contains(m, "haiku"):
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
