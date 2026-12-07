package codegraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	archRulesRelPath     = config.AgentDirName + "/arch-rules.json"
	archRulesFileVersion = "1"
)

var validArchRuleKinds = map[string]bool{
	"forbid_edge":    true,
	"max_cycles":     true,
	"max_fan_out":    true,
	"max_complexity": true,
	"require_tests":  true,
}

var validArchRuleSeverities = map[string]bool{
	"critical": true,
	"warning":  true,
	"info":     true,
}

var archStructuralRelations = map[string]bool{
	"IMPORTS":    true,
	"CALLS":      true,
	"INJECTS":    true,
	"USES_TYPE":  true,
	"REFERENCES": true,
}

// DefaultArchRules generates smart, high-signal architectural guardrails tailored
// to the detected repository structure in g.
func DefaultArchRules(g *CodeGraphSummary) []ArchRule {
	rules := []ArchRule{
		{
			ID:          "no-circular-deps",
			Name:        "Keine zirkulären Abhängigkeiten",
			Description: "Keine zirkulären Modul-Abhängigkeiten (Tarjan SCC).",
			Kind:        "max_cycles",
			Severity:    "critical",
			Threshold:   0,
			Enabled:     true,
		},
		{
			ID:          "max-file-fan-out",
			Name:        "Maximaler Datei-Fan-Out",
			Description: "Begrenzt exzessiven Fan-Out pro Datei (Entkopplung).",
			Kind:        "max_fan_out",
			Severity:    "warning",
			Threshold:   35,
			Enabled:     true,
		},
		{
			ID:          "max-file-complexity",
			Name:        "Maximale Datei-Komplexität",
			Description: "Begrenzt zyklomatische Komplexität einzelner Dateien.",
			Kind:        "max_complexity",
			Severity:    "warning",
			Threshold:   80,
			Enabled:     true,
		},
	}

	if g == nil || len(g.Nodes) == 0 {
		return rules
	}

	hasServer := graphHasPathPrefix(g, "internal/server")
	hasConfig := graphHasPathPrefix(g, "internal/config")
	hasMemory := graphHasPathPrefix(g, "internal/memory")
	if hasServer && (hasConfig || hasMemory) {
		rules = append(rules, ArchRule{
			ID:          "no-domain-to-server",
			Name:        "Keine Domain-zu-Server-Abhängigkeit",
			Description: "Domain-Pakete dürfen nicht vom HTTP-Server abhängen.",
			Kind:        "forbid_edge",
			Severity:    "critical",
			FromPattern: "internal/config/**",
			ToPattern:   "internal/server/**",
			Enabled:     true,
		})
	}

	if graphHasPathPrefix(g, "frontend/src/app/features") {
		rules = append(rules, ArchRule{
			ID:          "no-core-to-features",
			Name:        "Keine Core-zu-Feature-Abhängigkeit",
			Description: "Core-Services dürfen nicht auf Feature-Komponenten zugreifen.",
			Kind:        "forbid_edge",
			Severity:    "warning",
			FromPattern: "frontend/src/app/core/**",
			ToPattern:   "frontend/src/app/features/**",
			Enabled:     true,
		})
	}

	return rules
}

// LoadArchRules loads declarative architectural rules from <rootPath>/.agent/arch-rules.json.
// Automatically migrates legacy .agents/arch-rules.json on first access.
// If the file is missing, invalid, empty, or targets a protected path, it falls back
// to DefaultArchRules(g).
func LoadArchRules(rootPath string, g *CodeGraphSummary) (rules []ArchRule, source string, configPath string) {
	absPath, ok := resolveArchRulesPath(rootPath)
	if !ok {
		return DefaultArchRules(g), "smart_defaults", ""
	}
	_ = config.EnsureAgentDirMigrated(filepath.Clean(strings.TrimSpace(rootPath)))

	raw, err := readRegularFile(absPath, maxFileBytes)
	if err != nil || len(raw) == 0 {
		return DefaultArchRules(g), "smart_defaults", absPath
	}

	var file ArchRuleFile
	if err := json.Unmarshal(raw, &file); err != nil || len(file.Rules) == 0 {
		return DefaultArchRules(g), "smart_defaults", absPath
	}

	out := make([]ArchRule, len(file.Rules))
	copy(out, file.Rules)
	return out, "project_file", absPath
}

// SaveArchRules validates and atomically persists architectural rules to <rootPath>/.agent/arch-rules.json.
// Strictly enforces config.IsProtectedPath so protected system/secret paths are never touched.
func SaveArchRules(rootPath string, rules []ArchRule) (string, error) {
	trimmedRoot := strings.TrimSpace(rootPath)
	if trimmedRoot == "" {
		return "", errors.New("rootPath darf nicht leer sein")
	}

	cleanRoot := filepath.Clean(trimmedRoot)
	if isProtectedCodegraphPath(cleanRoot) {
		return "", config.ErrProtectedPath
	}

	target := filepath.Join(cleanRoot, filepath.FromSlash(archRulesRelPath))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		absTarget = target
	}
	if config.IsProtectedPath(target) ||
		config.IsProtectedPath(absTarget) ||
		config.IsProtectedPath(filepath.Dir(absTarget)) {
		return "", config.ErrProtectedPath
	}
	_ = config.EnsureAgentDirMigrated(cleanRoot)

	normRules := make([]ArchRule, 0, len(rules))
	for i, r := range rules {
		if err := validateArchRule(r, i); err != nil {
			return "", err
		}
		normRules = append(normRules, r)
	}

	dir := filepath.Dir(target)
	if err := mkdirInRepo(cleanRoot, dir); err != nil {
		return "", fmt.Errorf("create arch rules dir %s: %w", dir, err)
	}

	payload := ArchRuleFile{
		Version: archRulesFileVersion,
		Rules:   normRules,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal arch rules: %w", err)
	}
	data = append(data, '\n')

	if err := writeFileAtomic(absTarget, data, 0o644); err != nil {
		return "", err
	}
	return absTarget, nil
}

// EvaluateArchRules evaluates configured, overridden, or smart default architectural
// rules against g and returns a scored ArchGuardReport.
func EvaluateArchRules(rootPath string, g *CodeGraphSummary, overrideRules []ArchRule) ArchGuardReport {
	var rules []ArchRule
	var source string
	var configPath string

	if len(overrideRules) > 0 {
		rules = make([]ArchRule, len(overrideRules))
		copy(rules, overrideRules)
		source = "override"
		if resolved, ok := resolveArchRulesPath(rootPath); ok {
			configPath = resolved
		}
	} else {
		rules, source, configPath = LoadArchRules(rootPath, g)
	}
	if rules == nil {
		rules = []ArchRule{}
	}

	report := ArchGuardReport{
		Source:          source,
		ConfigPath:      configPath,
		ComplianceScore: 100,
		Grade:           "A",
		Passed:          true,
		Rules:           rules,
		Violations:      []ArchViolation{},
		CheckedAt:       time.Now().UTC(),
	}

	// Build lightweight graph indexes once so all rules evaluate in <2ms.
	var (
		nodeMap      map[string]GraphNode
		fileNodes    []GraphNode
		structOutCnt map[string]int
		totalDeg     map[string]int
		hasTestsEdge map[string]bool
		cycles       []DependencyCycle
		cyclesLoaded bool
	)

	if g != nil {
		nodeMap = make(map[string]GraphNode, len(g.Nodes))
		fileNodes = make([]GraphNode, 0, len(g.Nodes))
		for _, n := range g.Nodes {
			nodeMap[n.ID] = n
			if n.Kind == "file" {
				fileNodes = append(fileNodes, n)
			}
		}

		structOutCnt = make(map[string]int, len(g.Nodes))
		totalDeg = make(map[string]int, len(g.Nodes))
		hasTestsEdge = make(map[string]bool)

		for _, e := range g.Edges {
			if e.Relation == "TESTS" {
				hasTestsEdge[e.To] = true
			}
			if e.From == e.To {
				continue
			}
			if e.Relation != "CO_CHANGES_WITH" {
				totalDeg[e.From]++
				totalDeg[e.To]++
			}
			if archStructuralRelations[e.Relation] {
				structOutCnt[e.From]++
			}
		}
	}

	violations := make([]ArchViolation, 0)
	totalEnabled := 0
	passedRules := 0
	failedRules := 0

	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		totalEnabled++

		sev := normalizeArchSeverity(rule.Severity)
		beforeCount := len(violations)

		if g != nil && len(g.Nodes) > 0 {
			switch rule.Kind {
			case "forbid_edge":
				violations = append(violations, evalForbidEdgeRule(rule, sev, g, nodeMap)...)
			case "max_cycles":
				if !cyclesLoaded {
					cycles = DetectCycles(g)
					cyclesLoaded = true
				}
				violations = append(violations, evalMaxCyclesRule(rule, sev, cycles)...)
			case "max_fan_out":
				violations = append(violations, evalMaxFanOutRule(rule, sev, fileNodes, structOutCnt)...)
			case "max_complexity":
				violations = append(violations, evalMaxComplexityRule(rule, sev, fileNodes)...)
			case "require_tests":
				violations = append(violations, evalRequireTestsRule(rule, sev, fileNodes, totalDeg, hasTestsEdge)...)
			}
		}

		if len(violations) > beforeCount {
			failedRules++
		} else {
			passedRules++
		}
	}

	sort.Slice(violations, func(i, j int) bool {
		ri := archSeverityRank(violations[i].Severity)
		rj := archSeverityRank(violations[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if violations[i].RuleID != violations[j].RuleID {
			return violations[i].RuleID < violations[j].RuleID
		}
		if violations[i].From != violations[j].From {
			return violations[i].From < violations[j].From
		}
		if violations[i].To != violations[j].To {
			return violations[i].To < violations[j].To
		}
		return violations[i].Relation < violations[j].Relation
	})

	criticalCount := 0
	warningCount := 0
	infoCount := 0
	for _, v := range violations {
		switch v.Severity {
		case "critical":
			criticalCount++
		case "warning":
			warningCount++
		default:
			infoCount++
		}
	}

	score := 100 - 15*criticalCount - 5*warningCount - 1*infoCount
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	grade := analyticsHealthGrade(score)
	passed := criticalCount == 0

	var summary string
	switch {
	case len(violations) == 0:
		summary = fmt.Sprintf("Alle %d Architektur-Regeln bestanden (Score %d/100, Note %s).",
			totalEnabled, score, grade)
	case passed:
		summary = fmt.Sprintf("Architektur-Check bestanden mit Hinweisen: %d/%d Regeln OK, %d Warnungen, %d Infos (Score %d/100, Note %s).",
			passedRules, totalEnabled, warningCount, infoCount, score, grade)
	default:
		summary = fmt.Sprintf("Architektur-Check fehlgeschlagen: %d kritische Verstöße, %d Warnungen (%d/%d Regeln bestanden, Score %d/100, Note %s).",
			criticalCount, warningCount, passedRules, totalEnabled, score, grade)
	}

	report.ComplianceScore = score
	report.Grade = grade
	report.Passed = passed
	report.TotalRules = totalEnabled
	report.PassedRules = passedRules
	report.FailedRules = failedRules
	report.CriticalCount = criticalCount
	report.WarningCount = warningCount
	report.Violations = violations
	report.Summary = summary
	return report
}

func evalForbidEdgeRule(rule ArchRule, sev string, g *CodeGraphSummary, nodeMap map[string]GraphNode) []ArchViolation {
	fromPat := strings.TrimSpace(rule.FromPattern)
	toPat := strings.TrimSpace(rule.ToPattern)
	if fromPat == "" || toPat == "" {
		return nil
	}

	allowedRel := archStructuralRelations
	if len(rule.Relations) > 0 {
		allowedRel = make(map[string]bool, len(rule.Relations))
		for _, r := range rule.Relations {
			norm := strings.ToUpper(strings.TrimSpace(r))
			if norm != "" {
				allowedRel[norm] = true
			}
		}
		if len(allowedRel) == 0 {
			allowedRel = archStructuralRelations
		}
	}

	type edgeKey struct {
		from string
		to   string
		rel  string
	}
	seen := make(map[edgeKey]struct{})
	out := make([]ArchViolation, 0)

	for _, e := range g.Edges {
		if e.From == e.To || !allowedRel[e.Relation] {
			continue
		}
		fromNode := nodeMap[e.From]
		toNode := nodeMap[e.To]
		if !matchesNodeArchPattern(fromPat, e.From, fromNode) || !matchesNodeArchPattern(toPat, e.To, toNode) {
			continue
		}

		k := edgeKey{from: e.From, to: e.To, rel: e.Relation}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}

		out = append(out, ArchViolation{
			RuleID:   rule.ID,
			RuleName: rule.Name,
			Severity: sev,
			From:     e.From,
			To:       e.To,
			Relation: e.Relation,
			Message: fmt.Sprintf("Verbotene Abhängigkeit (%s): %s → %s verstößt gegen Regel „%s“.",
				e.Relation, e.From, e.To, rule.Name),
			Suggestion: fmt.Sprintf("Entkopple %s von %s (z. B. über ein Interface, Dependency Inversion oder ein gemeinsames Basis-Paket).",
				e.From, e.To),
		})
	}
	return out
}

func evalMaxCyclesRule(rule ArchRule, sev string, cycles []DependencyCycle) []ArchViolation {
	threshold := rule.Threshold
	if threshold < 0 {
		threshold = 0
	}
	if len(cycles) <= threshold {
		return nil
	}

	excess := cycles[threshold:]
	out := make([]ArchViolation, 0, len(excess))
	for _, c := range excess {
		from := ""
		to := ""
		if len(c.Nodes) > 0 {
			from = c.Nodes[0]
		}
		if len(c.Nodes) > 1 {
			to = c.Nodes[len(c.Nodes)-1]
		}
		chain := strings.Join(c.Nodes, " → ")
		out = append(out, ArchViolation{
			RuleID:   rule.ID,
			RuleName: rule.Name,
			Severity: sev,
			From:     from,
			To:       to,
			Relation: "CYCLE",
			Message: fmt.Sprintf("Zirkuläre Abhängigkeit (%d Knoten, Limit %d): %s.",
				c.Length, threshold, chain),
			Suggestion: "Zyklus aufbrechen durch Extraktion gemeinsamer Typen/Interfaces in ein unabhängiges Modul oder Dependency Inversion.",
		})
	}
	return out
}

func evalMaxFanOutRule(rule ArchRule, sev string, fileNodes []GraphNode, structOutCnt map[string]int) []ArchViolation {
	threshold := rule.Threshold
	if threshold < 0 {
		threshold = 0
	}
	pat := strings.TrimSpace(rule.FromPattern)
	out := make([]ArchViolation, 0)

	for _, n := range fileNodes {
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if isTestFilePath(filePath) {
			continue
		}
		if pat != "" && !matchesNodeArchPattern(pat, n.ID, n) {
			continue
		}
		fanOut := structOutCnt[n.ID]
		if fanOut <= threshold {
			continue
		}
		out = append(out, ArchViolation{
			RuleID:   rule.ID,
			RuleName: rule.Name,
			Severity: sev,
			From:     n.ID,
			Message: fmt.Sprintf("Datei %s überschreitet Fan-Out-Limit (%d > %d ausgehende strukturelle Abhängigkeiten).",
				n.ID, fanOut, threshold),
			Suggestion: fmt.Sprintf("Teile %s in kleinere, kohäsive Module auf oder bündele Abhängigkeiten über eine Fassade.", n.ID),
		})
	}
	return out
}

func evalMaxComplexityRule(rule ArchRule, sev string, fileNodes []GraphNode) []ArchViolation {
	threshold := rule.Threshold
	if threshold < 0 {
		threshold = 0
	}
	pat := strings.TrimSpace(rule.FromPattern)
	out := make([]ArchViolation, 0)

	for _, n := range fileNodes {
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if isTestFilePath(filePath) {
			continue
		}
		if pat != "" && !matchesNodeArchPattern(pat, n.ID, n) {
			continue
		}
		if n.Complexity <= threshold {
			continue
		}
		out = append(out, ArchViolation{
			RuleID:   rule.ID,
			RuleName: rule.Name,
			Severity: sev,
			From:     n.ID,
			Message: fmt.Sprintf("Datei %s überschreitet Komplexitäts-Limit (Komplexität %d > %d).",
				n.ID, n.Complexity, threshold),
			Suggestion: fmt.Sprintf("Reduziere Verzweigungen in %s und lagere komplexe Logik in fokussierte Hilfsfunktionen aus.", n.ID),
		})
	}
	return out
}

func evalRequireTestsRule(
	rule ArchRule,
	sev string,
	fileNodes []GraphNode,
	totalDeg map[string]int,
	hasTestsEdge map[string]bool,
) []ArchViolation {
	pat := strings.TrimSpace(rule.FromPattern)
	out := make([]ArchViolation, 0)

	for _, n := range fileNodes {
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if isTestFilePath(filePath) {
			continue
		}
		if pat != "" && !matchesNodeArchPattern(pat, n.ID, n) {
			continue
		}

		deg := n.Degree
		if totalDeg[n.ID] > deg {
			deg = totalDeg[n.ID]
		}
		if deg < 3 && !archNodeHasExportedSymbols(n) {
			continue
		}
		if hasTestsEdge[n.ID] {
			continue
		}

		out = append(out, ArchViolation{
			RuleID:   rule.ID,
			RuleName: rule.Name,
			Severity: sev,
			From:     n.ID,
			Relation: "TESTS",
			Message:  fmt.Sprintf("Datei %s besitzt keine zugeordnete Test-Abdeckung (fehlende TESTS-Kante).", n.ID),
			Suggestion: fmt.Sprintf("Ergänze gezielte Unit-Tests für %s, um exportierte Symbole und zentrale Abhängigkeiten abzusichern.",
				n.ID),
		})
	}
	return out
}

func validateArchRule(r ArchRule, idx int) error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("rule[%d]: id darf nicht leer sein", idx)
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("rule[%d] (%s): name darf nicht leer sein", idx, r.ID)
	}
	if !validArchRuleKinds[r.Kind] {
		return fmt.Errorf("rule[%d] (%s): ungültige kind %q", idx, r.ID, r.Kind)
	}
	if !validArchRuleSeverities[r.Severity] {
		return fmt.Errorf("rule[%d] (%s): ungültige severity %q", idx, r.ID, r.Severity)
	}
	return nil
}

func resolveArchRulesPath(rootPath string) (string, bool) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return "", false
	}
	cleanRoot := filepath.Clean(trimmed)
	if isProtectedCodegraphPath(cleanRoot) {
		return "", false
	}
	target := filepath.Join(cleanRoot, filepath.FromSlash(archRulesRelPath))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		absTarget = target
	}
	if config.IsProtectedPath(target) || config.IsProtectedPath(absTarget) {
		return "", false
	}
	return absTarget, true
}

func graphHasPathPrefix(g *CodeGraphSummary, prefix string) bool {
	if g == nil {
		return false
	}
	normPrefix := strings.TrimSuffix(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	if normPrefix == "" {
		return false
	}
	withSlash := normPrefix + "/"

	matchCandidate := func(raw string) bool {
		if raw == "" {
			return false
		}
		c := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
		c = strings.TrimPrefix(c, "pkg:")
		return c == normPrefix || strings.HasPrefix(c, withSlash)
	}

	for _, n := range g.Nodes {
		if matchCandidate(n.File) || matchCandidate(n.ID) || matchCandidate(n.Subsystem) {
			return true
		}
	}
	return false
}

func matchesNodeArchPattern(pattern string, nodeID string, node GraphNode) bool {
	pat := strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/")
	if pat == "" {
		return false
	}

	candidates := make([]string, 0, 4)
	addCand := func(s string) {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\\", "/")
		if s == "" {
			return
		}
		for _, existing := range candidates {
			if existing == s {
				return
			}
		}
		candidates = append(candidates, s)
	}

	addCand(nodeID)
	if strings.HasPrefix(nodeID, "pkg:") {
		addCand(strings.TrimPrefix(nodeID, "pkg:"))
	}
	addCand(node.File)
	addCand(node.Subsystem)

	for _, cand := range candidates {
		if matchArchGlob(pat, cand) {
			return true
		}
	}
	return false
}

// matchArchGlob matches a slash-normalized candidate path or subsystem against a pattern
// supporting "**" (multi-segment glob / prefix glob), "*" (single-segment wildcard),
// trailing "/" prefix shorthand, and exact matches.
func matchArchGlob(pattern, candidate string) bool {
	if pattern == "" || candidate == "" {
		return false
	}
	if pattern == candidate || pattern == "**" {
		return true
	}

	// Trailing slash acts as directory prefix match (e.g. "internal/server/").
	if strings.HasSuffix(pattern, "/") {
		prefix := strings.TrimSuffix(pattern, "/")
		return candidate == prefix || strings.HasPrefix(candidate, pattern)
	}

	// Fast path for "prefix/**" (most common architectural boundary pattern).
	if strings.HasSuffix(pattern, "/**") && !strings.ContainsAny(pattern[:len(pattern)-3], "*?") {
		prefix := pattern[:len(pattern)-3]
		return candidate == prefix || strings.HasPrefix(candidate, prefix+"/")
	}

	// Fast path when pattern has no glob metacharacters: exact match only.
	if !strings.ContainsAny(pattern, "*?") {
		return pattern == candidate
	}

	// General segment-aware glob matching supporting "**", "*", and "?".
	patSegs := strings.Split(pattern, "/")
	candSegs := strings.Split(candidate, "/")
	return matchSegments(patSegs, candSegs)
}

func matchSegments(patSegs, candSegs []string) bool {
	pLen := len(patSegs)
	cLen := len(candSegs)
	dp := make([][]bool, pLen+1)
	for i := range dp {
		dp[i] = make([]bool, cLen+1)
	}
	dp[0][0] = true

	for i := 1; i <= pLen; i++ {
		if patSegs[i-1] == "**" {
			dp[i][0] = dp[i-1][0]
		}
	}

	for i := 1; i <= pLen; i++ {
		ps := patSegs[i-1]
		for j := 1; j <= cLen; j++ {
			if ps == "**" {
				dp[i][j] = dp[i-1][j] || dp[i][j-1]
			} else if dp[i-1][j-1] {
				if matched, err := path.Match(ps, candSegs[j-1]); err == nil && matched {
					dp[i][j] = true
				}
			}
		}
	}

	return dp[pLen][cLen]
}

func archNodeHasExportedSymbols(n GraphNode) bool {
	if len(n.SymbolDefs) > 0 {
		for _, sd := range n.SymbolDefs {
			if sd.Exported {
				return true
			}
		}
		return false
	}
	for _, sym := range n.Symbols {
		sym = strings.TrimSpace(sym)
		if sym == "" {
			continue
		}
		for _, r := range sym {
			if unicode.IsUpper(r) {
				return true
			}
			break
		}
	}
	return false
}

func normalizeArchSeverity(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return "critical"
	case "warning":
		return "warning"
	case "info":
		return "info"
	default:
		return "warning"
	}
}

func archSeverityRank(sev string) int {
	switch sev {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}
