package tasks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// TaskAssistDraft is a deterministic, zero-LLM structured ticket draft produced
// from raw user input, workspace layer metadata, and optional CodeGraph context.
type TaskAssistDraft struct {
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	Priority      Priority `json:"priority"`
	TargetLayer   string   `json:"targetLayer,omitempty"`
	Tags          []string `json:"tags"`
	AutoTriage    bool     `json:"autoTriage"`
	AffectedFiles []string `json:"affectedFiles,omitempty"`
	Hints         []string `json:"hints,omitempty"`
}

// TriageResult holds the structured findings extracted from an AI (or static) triage run.
type TriageResult struct {
	Summary       string   `json:"summary"`
	RootCause     string   `json:"rootCause"`
	FixPlan       string   `json:"fixPlan"`
	AffectedFiles []string `json:"affectedFiles,omitempty"`
}

var (
	reAssistFilePath = regexp.MustCompile(`(?:^|[\s("'\x60\[,])([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+\.[A-Za-z0-9]{1,10})(?::\d+(?::\d+)?)?`)
	reFencedBlock    = regexp.MustCompile("(?s)```(?:json|JSON)?\\s*\\n?(.*?)\\n?```")
)

// BuildTaskAssistDraft deterministically analyzes raw text, error messages, or ideas
// together with workspace layers and an existing CodeGraph (if present) without LLM calls.
func BuildTaskAssistDraft(ws config.Workspace, rawInput, categoryHint string) TaskAssistDraft {
	raw := strings.TrimSpace(rawInput)
	lower := strings.ToLower(raw)

	category := detectAssistCategory(lower, categoryHint)
	priority := detectAssistPriority(lower, category)
	autoTriage := category == CategoryBug || category == CategoryIncident || priority == PriorityCritical

	title := extractAssistTitle(raw, category)
	description := raw

	mentionedFiles := extractFilePathsFromText(raw)
	targetLayer := matchAssistTargetLayer(ws, lower, mentionedFiles)

	affectedFiles := append([]string(nil), mentionedFiles...)
	hints := make([]string, 0, 5)

	// Enrich with CodeGraph if an existing graph artifact is already present on disk.
	if graphDir := resolveAssistGraphDir(ws, targetLayer); graphDir != "" {
		if g, err := loadExistingGraph(graphDir); err == nil && g != nil && len(g.Nodes) > 0 {
			plan := codegraph.PlanTaskFromGraph(g, nil, graphDir, raw, mentionedFiles, 6)
			for _, step := range plan.Steps {
				if f := strings.TrimSpace(step.File); f != "" {
					affectedFiles = append(affectedFiles, f)
				}
			}
			if len(plan.AffectedRoutes) > 0 {
				limit := len(plan.AffectedRoutes)
				if limit > 3 {
					limit = 3
				}
				hints = append(hints, fmt.Sprintf("CodeGraph: Betroffene Routen erkannt (%s).", strings.Join(plan.AffectedRoutes[:limit], ", ")))
			}
			if len(plan.AffectedTests) > 0 {
				hints = append(hints, fmt.Sprintf("CodeGraph: %d relevante Testdatei(en) identifiziert.", len(plan.AffectedTests)))
			}
			if plan.RiskLevel == "high" || plan.RiskLevel == "critical" {
				hints = append(hints, fmt.Sprintf("CodeGraph: Erhöhtes Änderungsrisiko (%s, Score %d).", plan.RiskLevel, plan.RiskScore))
			}
		}
	}

	affectedFiles = cleanStringSlice(affectedFiles, false)
	tags := buildAssistTags(lower, category, targetLayer)

	if autoTriage {
		hints = append(hints, "KI-Auto-Triage empfohlen: Analysiert Ist-Zustand, Ursache und Fix-Plan automatisch im Hintergrund.")
	}
	if targetLayer != "" {
		hints = append(hints, fmt.Sprintf("Ziel-Layer automatisch zugeordnet: %s.", targetLayer))
	}
	if (category == CategoryBug || category == CategoryIncident) && len(raw) < 40 {
		hints = append(hints, "Tipp: Ergänze Fehlermeldung, Stacktrace oder Reproduktionsschritte für eine präzisere Triage.")
	}

	return TaskAssistDraft{
		Title:         title,
		Description:   description,
		Category:      category,
		Priority:      priority,
		TargetLayer:   targetLayer,
		Tags:          tags,
		AutoTriage:    autoTriage,
		AffectedFiles: affectedFiles,
		Hints:         cleanStringSlice(hints, false),
	}
}

// BuildTriagePrompt constructs a strict read-only diagnostic prompt for an AI provider.
func BuildTriagePrompt(ws config.Workspace, t Task, focusFiles []string) string {
	var sb strings.Builder
	sb.WriteString("Du führst eine strikte READ-ONLY-Triage für eine Aufgabe/ein Ticket durch.\n")
	sb.WriteString("WICHTIG: Verändere KEINE Dateien, erstelle keine Commits und führe keine schreibenden Befehle aus!\n\n")

	if strings.TrimSpace(ws.Name) != "" {
		fmt.Fprintf(&sb, "Workspace: %s\n", strings.TrimSpace(ws.Name))
	}
	if strings.TrimSpace(ws.Path) != "" {
		fmt.Fprintf(&sb, "Workspace-Pfad: %s\n", strings.TrimSpace(ws.Path))
	}
	if len(ws.Layers) > 0 {
		layerNames := make([]string, 0, len(ws.Layers))
		for _, l := range ws.Layers {
			if strings.TrimSpace(l.Role) != "" {
				layerNames = append(layerNames, fmt.Sprintf("%s (%s)", l.ID, l.Role))
			} else {
				layerNames = append(layerNames, l.ID)
			}
		}
		fmt.Fprintf(&sb, "Layer: %s\n", strings.Join(layerNames, ", "))
	}

	sb.WriteString("\n--- Ticket / Aufgabe ---\n")
	if strings.TrimSpace(t.ID) != "" {
		fmt.Fprintf(&sb, "ID: %s\n", strings.TrimSpace(t.ID))
	}
	fmt.Fprintf(&sb, "Kategorie: %s\n", NormalizeCategory(t.Category))
	if t.Priority != "" {
		fmt.Fprintf(&sb, "Priorität: %s\n", t.Priority)
	}
	if strings.TrimSpace(t.TargetLayer) != "" {
		fmt.Fprintf(&sb, "Ziel-Layer: %s\n", strings.TrimSpace(t.TargetLayer))
	}
	if len(t.Tags) > 0 {
		fmt.Fprintf(&sb, "Tags: %s\n", strings.Join(t.Tags, ", "))
	}
	fmt.Fprintf(&sb, "Titel: %s\n", strings.TrimSpace(t.Title))
	if desc := strings.TrimSpace(t.Description); desc != "" {
		sb.WriteString("\nBeschreibung:\n")
		sb.WriteString(desc)
		sb.WriteString("\n")
	}

	cleanedFocus := cleanStringSlice(focusFiles, false)
	if len(cleanedFocus) > 0 {
		sb.WriteString("\nPotenziell relevante Dateien (Voranalyse):\n")
		for _, f := range cleanedFocus {
			fmt.Fprintf(&sb, "- %s\n", f)
		}
	}

	sb.WriteString(`
Auftrag:
Analysiere den Ist-Zustand im Repository, identifiziere die genaue Ursache, entwerfe einen konkreten Fix-Vorschlag und liste die betroffenen Dateien (relative Pfade) auf. Verändere keine Dateien!

Antworte abschließend zwingend mit genau einem JSON-Codeblock in folgendem Format:
` + "```json" + `
{
  "summary": "Kurze, präzise Zusammenfassung des Ist-Zustands",
  "rootCause": "Genaue technische Ursache bzw. Ausgangslage",
  "fixPlan": "Konkreter Schritt-für-Schritt Fix-Vorschlag inkl. sinnvoller Tests",
  "affectedFiles": ["relativer/pfad/zur/datei1.go", "relativer/pfad/zur/datei2.go"]
}
` + "```" + "\n")

	return sb.String()
}

// ParseTriageOutput robustly extracts a structured TriageResult from raw provider output
// (fenced JSON blocks, inline JSON objects, or plain-text fallback).
func ParseTriageOutput(raw string) TriageResult {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return TriageResult{}
	}

	// 1. Prefer fenced code blocks (scan from last to first because models emit the final summary last).
	matches := reFencedBlock.FindAllStringSubmatch(trimmed, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		if len(matches[i]) < 2 {
			continue
		}
		if res, ok := unmarshalTriageJSON(matches[i][1]); ok {
			return res
		}
	}

	// 2. Scan for balanced JSON objects embedded in free text (last valid object wins).
	if res, ok := extractEmbeddedTriageJSON(trimmed); ok {
		return res
	}

	// 3. Fallback: derive summary and file references from raw text.
	summary := trimmed
	if utf8.RuneCountInString(summary) > 1800 {
		runes := []rune(summary)
		summary = strings.TrimSpace(string(runes[:1800])) + "..."
	}
	return TriageResult{
		Summary:       summary,
		AffectedFiles: extractFilePathsFromText(trimmed),
	}
}

// BuildFixTicketPrompt builds a focused pipeline prompt combining the task/ticket details
// with any available AI triage findings (Ist-Zustand, Ursache, Fix-Plan, Betroffene Dateien).
func BuildFixTicketPrompt(t Task) string {
	var sb strings.Builder
	cat := strings.ToUpper(NormalizeCategory(t.Category))
	if t.GitHubIssue > 0 {
		fmt.Fprintf(&sb, "[%s] #%d: %s\n", cat, t.GitHubIssue, strings.TrimSpace(t.Title))
	} else {
		fmt.Fprintf(&sb, "[%s] %s\n", cat, strings.TrimSpace(t.Title))
	}

	if t.Priority != "" {
		fmt.Fprintf(&sb, "Priorität: %s\n", t.Priority)
	}
	if strings.TrimSpace(t.TargetLayer) != "" {
		fmt.Fprintf(&sb, "Ziel-Layer: %s\n", strings.TrimSpace(t.TargetLayer))
	}
	if strings.TrimSpace(t.Branch) != "" {
		fmt.Fprintf(&sb, "Branch: %s\n", strings.TrimSpace(t.Branch))
	}
	if strings.TrimSpace(t.ForgeIssueURL) != "" {
		if strings.TrimSpace(t.ForgeProvider) != "" {
			fmt.Fprintf(&sb, "Forge-Issue (%s): %s\n", strings.TrimSpace(t.ForgeProvider), strings.TrimSpace(t.ForgeIssueURL))
		} else {
			fmt.Fprintf(&sb, "Forge-Issue: %s\n", strings.TrimSpace(t.ForgeIssueURL))
		}
	}
	if len(t.Tags) > 0 {
		fmt.Fprintf(&sb, "Tags: %s\n", strings.Join(t.Tags, ", "))
	}

	if desc := strings.TrimSpace(t.Description); desc != "" {
		sb.WriteString("\n## Beschreibung\n")
		sb.WriteString(desc)
		sb.WriteString("\n")
	}

	hasTriage := strings.TrimSpace(t.TriageSummary) != "" ||
		strings.TrimSpace(t.TriageRootCause) != "" ||
		strings.TrimSpace(t.TriageFixPlan) != "" ||
		len(t.TriageAffectedFiles) > 0

	if hasTriage {
		sb.WriteString("\n## KI-Triage-Befund\n")
		if s := strings.TrimSpace(t.TriageSummary); s != "" {
			sb.WriteString("\n### Ist-Zustand\n")
			sb.WriteString(s)
			sb.WriteString("\n")
		}
		if rc := strings.TrimSpace(t.TriageRootCause); rc != "" {
			sb.WriteString("\n### Ursache\n")
			sb.WriteString(rc)
			sb.WriteString("\n")
		}
		if fp := strings.TrimSpace(t.TriageFixPlan); fp != "" {
			sb.WriteString("\n### Fix-Plan\n")
			sb.WriteString(fp)
			sb.WriteString("\n")
		}
		if files := cleanStringSlice(t.TriageAffectedFiles, false); len(files) > 0 {
			sb.WriteString("\n### Betroffene Dateien\n")
			for _, f := range files {
				fmt.Fprintf(&sb, "- %s\n", f)
			}
		}
	}

	sb.WriteString("\n## Umsetzungsauftrag\n")
	sb.WriteString("Behebe bzw. implementiere die Aufgabe gezielt anhand der Beschreibung")
	if hasTriage {
		sb.WriteString(" und des KI-Triage-Befunds")
	}
	sb.WriteString(" und verifiziere die Änderungen mit passenden Tests.\n")

	return strings.TrimSpace(sb.String())
}

func detectAssistCategory(lower, categoryHint string) string {
	if strings.TrimSpace(categoryHint) != "" {
		return NormalizeCategory(categoryHint)
	}
	incidentKeywords := []string{
		"outage", "downtime", "prod down", "production down",
		"502", "503", "504", "incident", "sev1", "sev-1", "p0",
		"ausfall", "nicht erreichbar", "datenverlust", "data loss", "security breach",
	}
	for _, kw := range incidentKeywords {
		if strings.Contains(lower, kw) {
			return CategoryIncident
		}
	}

	bugKeywords := []string{
		"error", "exception", "500", "crash", "fail", "failed", "timeout",
		"panic", "nil pointer", "null pointer", "undefined", "traceback",
		"stack trace", "segfault", "broken", "bug", "fehler", "kaputt",
		"stürzt ab", "funktioniert nicht", "regression",
	}
	for _, kw := range bugKeywords {
		if strings.Contains(lower, kw) {
			return CategoryBug
		}
	}

	featureKeywords := []string{
		"neu", "neues", "neue ", "hinzufügen", "implementieren", "implement",
		"feature", "add ", "create ", "build ", "unterstützung", "support for",
		"erweitern", "ermöglichen", "einbauen",
	}
	for _, kw := range featureKeywords {
		if strings.Contains(lower, kw) {
			return CategoryFeature
		}
	}

	choreKeywords := []string{
		"refactor", "upgrade", "cleanup", "clean up", "aufräumen",
		"migrieren", "migrate", "chore", "lint", "format", "bump",
		"deprecate", "dokumentation", "docs",
	}
	for _, kw := range choreKeywords {
		if strings.Contains(lower, kw) {
			return CategoryChore
		}
	}

	supportKeywords := []string{
		"support", "anfrage", "frage", "question", "hilfe", "onboarding",
	}
	for _, kw := range supportKeywords {
		if strings.Contains(lower, kw) {
			return CategorySupport
		}
	}

	return CategoryTask
}

func detectAssistPriority(lower, category string) Priority {
	criticalKeywords := []string{
		"outage", "downtime", "p0", "sev1", "sev-1", "critical", "kritisch",
		"datenverlust", "data loss", "security", "panic", "crash", "500", "502", "503",
	}
	if category == CategoryIncident {
		return PriorityCritical
	}
	for _, kw := range criticalKeywords {
		if strings.Contains(lower, kw) {
			return PriorityCritical
		}
	}

	highKeywords := []string{
		"error", "exception", "timeout", "fail", "failed", "broken",
		"urgent", "dringend", "blocker", "regression", "p1",
	}
	if category == CategoryBug {
		return PriorityHigh
	}
	for _, kw := range highKeywords {
		if strings.Contains(lower, kw) {
			return PriorityHigh
		}
	}

	lowKeywords := []string{
		"cleanup", "clean up", "aufräumen", "typo", "minor", "cosmetic", "nice to have", "docs", "dokumentation",
	}
	if category == CategoryChore {
		return PriorityLow
	}
	for _, kw := range lowKeywords {
		if strings.Contains(lower, kw) {
			return PriorityLow
		}
	}

	return PriorityMedium
}

func extractAssistTitle(raw, category string) string {
	lines := strings.Split(raw, "\n")
	candidate := ""
	for _, line := range lines {
		clean := strings.TrimSpace(line)
		clean = strings.TrimLeft(clean, "#-*•> ")
		clean = strings.TrimSpace(clean)
		if clean != "" {
			candidate = clean
			break
		}
	}
	if candidate == "" {
		switch category {
		case CategoryBug:
			return "Neuer Bug-Report"
		case CategoryIncident:
			return "Neuer Incident"
		case CategoryFeature:
			return "Neues Feature"
		case CategoryChore:
			return "Neue Wartungsaufgabe"
		default:
			return "Neue Aufgabe"
		}
	}
	runes := []rune(candidate)
	if len(runes) > 100 {
		return strings.TrimSpace(string(runes[:97])) + "..."
	}
	return candidate
}

func extractFilePathsFromText(text string) []string {
	matches := reAssistFilePath.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		p := strings.TrimSpace(m[1])
		if p == "" || strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			continue
		}
		out = append(out, p)
	}
	return cleanStringSlice(out, false)
}

func matchAssistTargetLayer(ws config.Workspace, lower string, mentionedFiles []string) string {
	if len(ws.Layers) == 0 {
		return ""
	}
	bestID := ""
	bestScore := 0

	frontendKWs := []string{"frontend", "angular", "react", "vue", "component", "css", "scss", "html", "template", "ui", "button", "modal", "dialog", "browser", "layout", "styles", ".ts", ".tsx", ".jsx"}
	backendKWs := []string{"backend", "api", "handler", "endpoint", "server", "http", "rest", "sql", "database", "db", "store", "auth", "jwt", "middleware", "panic", "golang", ".go"}
	infraKWs := []string{"infra", "devops", "docker", "k8s", "kubernetes", "helm", "terraform", "nginx", "systemd", "deploy", "ci/cd", "pipeline"}

	for _, l := range ws.Layers {
		score := 0
		idLower := strings.ToLower(strings.TrimSpace(l.ID))
		nameLower := strings.ToLower(strings.TrimSpace(l.Name))
		roleLower := strings.ToLower(strings.TrimSpace(l.Role))
		pathLower := strings.ToLower(filepath.ToSlash(strings.TrimSpace(l.Path)))

		if idLower != "" && strings.Contains(lower, idLower) {
			score += 5
		}
		if nameLower != "" && strings.Contains(lower, nameLower) {
			score += 4
		}
		if pathLower != "" && pathLower != "." {
			base := filepath.Base(pathLower)
			for _, f := range mentionedFiles {
				fl := strings.ToLower(filepath.ToSlash(f))
				if strings.HasPrefix(fl, pathLower+"/") || strings.HasPrefix(fl, base+"/") {
					score += 6
				}
			}
		}

		isFrontend := strings.Contains(roleLower, "front") || strings.Contains(roleLower, "ui") || strings.Contains(idLower, "front") || strings.Contains(idLower, "ui")
		isBackend := strings.Contains(roleLower, "back") || strings.Contains(roleLower, "api") || strings.Contains(idLower, "back") || strings.Contains(idLower, "api")
		isInfra := strings.Contains(roleLower, "infra") || strings.Contains(roleLower, "devops") || strings.Contains(idLower, "infra")

		if isFrontend {
			for _, kw := range frontendKWs {
				if strings.Contains(lower, kw) {
					score += 2
				}
			}
		}
		if isBackend {
			for _, kw := range backendKWs {
				if strings.Contains(lower, kw) {
					score += 2
				}
			}
		}
		if isInfra {
			for _, kw := range infraKWs {
				if strings.Contains(lower, kw) {
					score += 2
				}
			}
		}

		// Slight penalty for orchestrator/hub layers so concrete layers win ties.
		if roleLower == "orchestrator" || idLower == "steuerer" {
			if score > 0 {
				score--
			}
		}

		if score > bestScore {
			bestScore = score
			bestID = l.ID
		}
	}

	return bestID
}

func resolveAssistGraphDir(ws config.Workspace, targetLayer string) string {
	candidates := make([]string, 0, 2)
	if targetLayer != "" {
		for _, l := range ws.Layers {
			if l.ID == targetLayer && strings.TrimSpace(l.Path) != "" {
				p := strings.TrimSpace(l.Path)
				if !filepath.IsAbs(p) && strings.TrimSpace(ws.Path) != "" {
					p = filepath.Join(ws.Path, p)
				}
				candidates = append(candidates, p)
				break
			}
		}
	}
	if strings.TrimSpace(ws.Path) != "" {
		candidates = append(candidates, strings.TrimSpace(ws.Path))
	}

	for _, dir := range candidates {
		if dir == "" || config.IsProtectedPath(dir) {
			continue
		}
		graphFile := filepath.Join(dir, ".zenit-graph", "graph.json")
		if info, err := os.Stat(graphFile); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

func loadExistingGraph(dir string) (*codegraph.CodeGraphSummary, error) {
	return codegraph.LoadOrBuild(dir)
}

func buildAssistTags(lower, category, targetLayer string) []string {
	tags := make([]string, 0, 6)
	if category != "" && category != CategoryTask {
		tags = append(tags, category)
	}
	if targetLayer != "" {
		tags = append(tags, strings.ToLower(strings.TrimSpace(targetLayer)))
	}

	domainTags := []struct {
		tag string
		kws []string
	}{
		{"api", []string{"api", "endpoint", "http", "rest", "handler", "500", "502", "503"}},
		{"ui", []string{"ui", "frontend", "css", "html", "component", "button", "modal", "angular"}},
		{"auth", []string{"auth", "login", "jwt", "token", "oauth", "401", "403", "csrf"}},
		{"database", []string{"sql", "postgres", "mysql", "sqlite", "database", "db ", "migration"}},
		{"security", []string{"security", "xss", "csrf", "vulnerability", "cve", "secret"}},
		{"performance", []string{"timeout", "slow", "latency", "memory leak", "performance", "cpu"}},
		{"tests", []string{"test", "spec", "flaky", "e2e", "unit test"}},
	}
	for _, dt := range domainTags {
		for _, kw := range dt.kws {
			if strings.Contains(lower, kw) {
				tags = append(tags, dt.tag)
				break
			}
		}
	}

	return cleanStringSlice(tags, true)
}

type rawTriagePayload struct {
	Summary          string   `json:"summary"`
	RootCause        string   `json:"rootCause"`
	RootCauseSnake   string   `json:"root_cause"`
	FixPlan          string   `json:"fixPlan"`
	FixPlanSnake     string   `json:"fix_plan"`
	AffectedFiles    []string `json:"affectedFiles"`
	AffectedFilesSnk []string `json:"affected_files"`
}

func unmarshalTriageJSON(candidate string) (TriageResult, bool) {
	clean := strings.TrimSpace(candidate)
	if !strings.HasPrefix(clean, "{") || !strings.HasSuffix(clean, "}") {
		return TriageResult{}, false
	}
	var payload rawTriagePayload
	if err := json.Unmarshal([]byte(clean), &payload); err != nil {
		return TriageResult{}, false
	}
	res := TriageResult{
		Summary:   strings.TrimSpace(payload.Summary),
		RootCause: strings.TrimSpace(payload.RootCause),
		FixPlan:   strings.TrimSpace(payload.FixPlan),
	}
	if res.RootCause == "" {
		res.RootCause = strings.TrimSpace(payload.RootCauseSnake)
	}
	if res.FixPlan == "" {
		res.FixPlan = strings.TrimSpace(payload.FixPlanSnake)
	}
	files := payload.AffectedFiles
	if len(files) == 0 {
		files = payload.AffectedFilesSnk
	}
	res.AffectedFiles = cleanStringSlice(files, false)

	if res.Summary == "" && res.RootCause == "" && res.FixPlan == "" && len(res.AffectedFiles) == 0 {
		return TriageResult{}, false
	}
	return res, true
}

func extractEmbeddedTriageJSON(text string) (TriageResult, bool) {
	var last TriageResult
	found := false

	inString := false
	escaped := false
	depth := 0
	start := -1

	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}

		switch ch {
		case '"':
			if depth > 0 {
				inString = true
			}
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					if res, ok := unmarshalTriageJSON(text[start : i+1]); ok {
						last = res
						found = true
					}
					start = -1
				}
			}
		}
	}
	return last, found
}
