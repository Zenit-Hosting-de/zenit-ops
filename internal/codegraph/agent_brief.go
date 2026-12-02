package codegraph

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	agentBriefFileName      = "agent-brief.md"
	defaultBriefMaxTokens   = 800
	minBriefMaxTokens       = 250
	maxBriefMaxTokens       = 4000
	briefCharsPerTokenRatio = 4
)

// PrecomputedIntelContext bundles expensive graph analyses computed once per background sweep
// so Agent Brief generation and Long-Term Memory sync avoid redundant recomputation.
type PrecomputedIntelContext struct {
	Analytics        *GraphAnalytics
	Communities      *CommunityReport
	Contracts        *ContractDriftReport
	Guard            *ArchGuardReport
	UntestedHotspots []GraphNode
	HasUntested      bool
}

// AgentBriefReport is a dense, token-budgeted architectural orientation snapshot
// generated directly from the Code Knowledge Graph for instant AI-agent onboarding.
type AgentBriefReport struct {
	RootPath         string    `json:"rootPath"`
	GeneratedAt      time.Time `json:"generatedAt"`
	TotalFiles       int       `json:"totalFiles"`
	TotalNodes       int       `json:"totalNodes"`
	TotalEdges       int       `json:"totalEdges"`
	HealthScore      int       `json:"healthScore"`
	HealthGrade      string    `json:"healthGrade"`
	Modularity       float64   `json:"modularity"`
	ContractCoverage int       `json:"contractCoverage"`
	CycleCount       int       `json:"cycleCount"`
	EstimatedTokens  int       `json:"estimatedTokens"`
	WrittenPath      string    `json:"writtenPath,omitempty"`
	TopGodNodes      []string  `json:"topGodNodes"`
	KeySubsystems    []string  `json:"keySubsystems"`
	ActiveWarnings   []string  `json:"activeWarnings"`
	BriefMarkdown    string    `json:"briefMarkdown"`
	Summary          string    `json:"summary"`
}

// GenerateAgentBrief distills the entire Code Knowledge Graph into a single,
// token-budgeted Markdown orientation brief (~500–800 tokens by default) with zero LLM calls.
func GenerateAgentBrief(g *CodeGraphSummary, idx *GraphIndex, rootPath string, maxTokens int) AgentBriefReport {
	return GenerateAgentBriefWithContext(g, idx, rootPath, maxTokens, nil)
}

// GenerateAgentBriefWithContext generates an AgentBriefReport reusing precomputed analytics,
// communities, contracts, guardrails, and untested hotspots whenever provided.
func GenerateAgentBriefWithContext(
	g *CodeGraphSummary,
	idx *GraphIndex,
	rootPath string,
	maxTokens int,
	pre *PrecomputedIntelContext,
) AgentBriefReport {
	now := time.Now().UTC()
	if maxTokens <= 0 {
		maxTokens = defaultBriefMaxTokens
	}
	if maxTokens < minBriefMaxTokens {
		maxTokens = minBriefMaxTokens
	}
	if maxTokens > maxBriefMaxTokens {
		maxTokens = maxBriefMaxTokens
	}

	rep := AgentBriefReport{
		RootPath:       rootPath,
		GeneratedAt:    now,
		TopGodNodes:    []string{},
		KeySubsystems:  []string{},
		ActiveWarnings: []string{},
	}
	if g == nil {
		rep.Summary = "Kein Code-Graph verfügbar."
		rep.BriefMarkdown = "# Code Graph Agent Brief\n\nKein Code-Graph verfügbar.\n"
		rep.EstimatedTokens = len(rep.BriefMarkdown) / briefCharsPerTokenRatio
		return rep
	}
	if idx == nil {
		idx = BuildIndex(g)
	}

	var analytics *GraphAnalytics
	if pre != nil && pre.Analytics != nil {
		analytics = pre.Analytics
	} else if g.Analytics != nil {
		analytics = g.Analytics
	} else {
		analytics = AnalyzeArchitecture(g, nil, nil)
	}

	var communities CommunityReport
	if pre != nil && pre.Communities != nil {
		communities = *pre.Communities
	} else {
		communities = DetectCommunities(g)
	}

	var contracts ContractDriftReport
	if pre != nil && pre.Contracts != nil {
		contracts = *pre.Contracts
	} else {
		contracts = AnalyzeContractDrift(g, rootPath)
	}

	var guard ArchGuardReport
	if pre != nil && pre.Guard != nil {
		guard = *pre.Guard
	} else {
		guard = EvaluateArchRules(rootPath, g, nil)
	}

	var untested []GraphNode
	if pre != nil && pre.HasUntested {
		untested = pre.UntestedHotspots
	} else {
		untested = findUntestedHotspots(g, idx)
	}
	if len(untested) > 5 {
		untested = untested[:5]
	}

	rep.TotalFiles = g.FileCount
	rep.TotalNodes = g.NodeCount
	rep.TotalEdges = g.EdgeCount
	rep.HealthScore = analytics.HealthScore
	rep.HealthGrade = analytics.HealthGrade
	rep.Modularity = communities.Modularity
	rep.ContractCoverage = contracts.CoveragePercent
	rep.CycleCount = analytics.CycleCount

	// Top God Nodes (up to 6)
	gods := analytics.TopPageRank
	if len(gods) == 0 {
		gods = g.GodNodes
	}
	for i, n := range gods {
		if i >= 6 {
			break
		}
		label := n.File
		if label == "" {
			label = n.ID
		}
		rep.TopGodNodes = append(rep.TopGodNodes, fmt.Sprintf("%s (PR %.4f, Deg %d, %s)", label, n.PageRank, effectiveNodeDegree(n, idx), n.Subsystem))
	}

	// Top Subsystems by node count (up to 6)
	subs := append([]SubsystemMetric(nil), analytics.Subsystems...)
	sort.Slice(subs, func(i, j int) bool {
		if subs[i].NodeCount != subs[j].NodeCount {
			return subs[i].NodeCount > subs[j].NodeCount
		}
		return subs[i].Name < subs[j].Name
	})
	for i, sub := range subs {
		if i >= 6 {
			break
		}
		entry := fmt.Sprintf("%s (%d Dateien, Ca=%d/Ce=%d, I=%.2f)", sub.Name, sub.NodeCount, sub.AfferentCoupling, sub.EfferentCoupling, sub.Instability)
		if sub.TopHub != "" {
			entry += fmt.Sprintf(" — Hub: %s", sub.TopHub)
		}
		rep.KeySubsystems = append(rep.KeySubsystems, entry)
	}

	// Active architectural warnings
	violationCount := len(guard.Violations)
	if analytics.CycleCount > 0 {
		rep.ActiveWarnings = append(rep.ActiveWarnings, fmt.Sprintf("%d zirkuläre Abhängigkeit(en) erkannt", analytics.CycleCount))
	}
	if contracts.BrokenCallCount > 0 {
		rep.ActiveWarnings = append(rep.ActiveWarnings, fmt.Sprintf("%d defekte Frontend->Backend API-Aufrufe", contracts.BrokenCallCount))
	}
	if contracts.MethodMismatchCount > 0 {
		rep.ActiveWarnings = append(rep.ActiveWarnings, fmt.Sprintf("%d HTTP-Methoden-Konflikt(e) zwischen Frontend und Backend", contracts.MethodMismatchCount))
	}
	if violationCount > 0 {
		rep.ActiveWarnings = append(rep.ActiveWarnings, fmt.Sprintf("%d Architektur-Guardrail-Verletzung(en) (Compliance %d%%)", violationCount, guard.ComplianceScore))
	}
	if len(untested) > 0 {
		names := make([]string, 0, min(3, len(untested)))
		for i, u := range untested {
			if i >= 3 {
				break
			}
			if u.File != "" {
				names = append(names, u.File)
			} else {
				names = append(names, u.ID)
			}
		}
		rep.ActiveWarnings = append(rep.ActiveWarnings, fmt.Sprintf("%d ungetestete Hotspots (u. a. %s)", len(untested), strings.Join(names, ", ")))
	}

	var b strings.Builder
	repoName := filepath.Base(rootPath)
	if repoName == "" || repoName == "." {
		repoName = "Workspace"
	}
	fmt.Fprintf(&b, "# Code Knowledge Graph — Agent Brief (%s)\n\n", repoName)
	fmt.Fprintf(&b, "- **Umfang**: %d Dateien · %d Knoten · %d Kanten\n", rep.TotalFiles, rep.TotalNodes, rep.TotalEdges)
	fmt.Fprintf(&b, "- **Architektur-Gesundheit**: %d/100 (Note %s) · Modularität Q=%.2f (%d Communities) · Zyklen: %d\n",
		rep.HealthScore, rep.HealthGrade, rep.Modularity, communities.CommunityCount, rep.CycleCount)
	if contracts.TotalBackendRoutes > 0 || contracts.TotalFrontendCalls > 0 {
		if contracts.MethodMismatchCount > 0 {
			fmt.Fprintf(&b, "- **API-Contracts**: %d%% Abdeckung (Note %s · %d gematcht, %d Methoden-Konflikte, %d defekt, %d ungenutzt)\n",
				contracts.CoveragePercent, contracts.HealthGrade, contracts.MatchedCount, contracts.MethodMismatchCount, contracts.BrokenCallCount, contracts.UnusedRouteCount)
		} else {
			fmt.Fprintf(&b, "- **API-Contracts**: %d%% Abdeckung (Note %s · %d gematcht, %d defekt, %d ungenutzt)\n",
				contracts.CoveragePercent, contracts.HealthGrade, contracts.MatchedCount, contracts.BrokenCallCount, contracts.UnusedRouteCount)
		}
	}
	fmt.Fprintf(&b, "- **Guardrails**: %d%% Compliance (%d Regeln, %d Verletzungen)\n",
		guard.ComplianceScore, guard.TotalRules, violationCount)

	if len(rep.TopGodNodes) > 0 {
		b.WriteString("\n## Zentrale Knoten (God Nodes)\n")
		for _, gLine := range rep.TopGodNodes {
			fmt.Fprintf(&b, "- `%s`\n", gLine)
		}
	}

	if len(rep.KeySubsystems) > 0 {
		b.WriteString("\n## Wichtigste Subsysteme\n")
		for _, sLine := range rep.KeySubsystems {
			fmt.Fprintf(&b, "- %s\n", sLine)
		}
	}

	if len(rep.ActiveWarnings) > 0 {
		b.WriteString("\n## Aktive Architektur-Hinweise\n")
		for _, w := range rep.ActiveWarnings {
			fmt.Fprintf(&b, "- [WARN] %s\n", w)
		}
	} else {
		b.WriteString("\n## Aktive Architektur-Hinweise\n- Keine kritischen Architektur-Warnungen erkannt.\n")
	}

	b.WriteString("\n## Empfohlene Graph-MCP-Tools für tiefe Navigation\n")
	b.WriteString("- `zenit_graph_context_pack` (Token-budgetiertes Kontextpaket für konkrete Aufgaben)\n")
	b.WriteString("- `zenit_graph_plan` (Topologischer 5-Phasen-Umsetzungsplan ohne LLM)\n")
	b.WriteString("- `zenit_graph_impact` / `zenit_graph_refactor_preview` (Blast-Radius & Symbol-Referenzen vor Edits)\n")

	md := b.String()
	maxChars := maxTokens * briefCharsPerTokenRatio
	const briefTruncSuffix = "\n\n_(gekürzt auf Token-Budget)_\n"
	if len(md) > maxChars {
		budget := maxChars - len(briefTruncSuffix)
		if budget < 0 {
			budget = 0
		}
		md = strings.TrimSpace(truncateUTF8ByBytes(md, budget)) + briefTruncSuffix
	}
	rep.BriefMarkdown = md
	rep.EstimatedTokens = max(1, (len(md)+briefCharsPerTokenRatio-1)/briefCharsPerTokenRatio)
	rep.Summary = fmt.Sprintf(
		"Agent-Brief (%d Tokens): %d Dateien, Health %d/100 (%s), Modularität %.2f, API-Contracts %d%%, %d aktive Hinweise.",
		rep.EstimatedTokens, rep.TotalFiles, rep.HealthScore, rep.HealthGrade, rep.Modularity, rep.ContractCoverage, len(rep.ActiveWarnings),
	)
	return rep
}

// truncateUTF8ByBytes truncates s to at most maxBytes without ever splitting a multi-byte UTF-8 rune.
func truncateUTF8ByBytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	lastValid := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		lastValid = i
	}
	if lastValid == 0 {
		r, sz := utf8.DecodeRuneInString(s)
		if r != utf8.RuneError && sz <= maxBytes {
			return s[:sz]
		}
		return ""
	}
	return s[:lastValid]
}

// WriteAgentBriefFile atomically writes the compact agent brief into <rootPath>/.zenit-graph/agent-brief.md.
// Strictly refuses protected paths.
func WriteAgentBriefFile(rootPath string, report AgentBriefReport) (string, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		var err error
		cleanRoot, err = filepath.Abs(cleanRoot)
		if err != nil {
			return "", err
		}
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return "", config.ErrProtectedPath
	}
	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, agentBriefFileName)
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return "", config.ErrProtectedPath
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create .zenit-graph dir: %w", err)
	}
	if err := writeFileAtomic(target, []byte(report.BriefMarkdown), 0o644); err != nil {
		return "", err
	}
	return target, nil
}
