package codegraph

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

const (
	memorySyncSource          = "codegraph-auto"
	memorySyncMaxContentBytes = 8 * 1024

	memTitleArchOverview = "[Graph] Architektur-Überblick & God-Nodes"
	memTitleSubsystems   = "[Graph] Subsystem-Struktur & Kopplung"
	memTitleAPIContracts = "[Graph] API-Contract-Status (Frontend <-> Backend)"
	memTitleHotspots     = "[Graph] Hotspots & Testlücken"
	memTitleCyclesGuard  = "[Graph] Zirkuläre Abhängigkeiten & Guardrails"
)

type memorySyncCandidate struct {
	entryType memory.EntryType
	title     string
	tags      []string
	content   string
}

// SyncGraphToMemory distills live architectural intelligence from the Code Knowledge Graph
// into up to 5 concise, human- and AI-readable Long-Term Memory entries via 100% idempotent upsert.
func SyncGraphToMemory(
	g *CodeGraphSummary,
	idx *GraphIndex,
	rootPath string,
	workspaceID string,
	memStore *memory.Store,
) (MemorySyncReport, error) {
	return SyncGraphToMemoryWithContext(g, idx, rootPath, workspaceID, memStore, nil)
}

// SyncGraphToMemoryWithContext performs an idempotent Graph-to-Long-Term-Memory sync while
// reusing precomputed analytics, communities, contracts, guardrails, and untested hotspots.
func SyncGraphToMemoryWithContext(
	g *CodeGraphSummary,
	idx *GraphIndex,
	rootPath string,
	workspaceID string,
	memStore *memory.Store,
	pre *PrecomputedIntelContext,
) (MemorySyncReport, error) {
	now := time.Now().UTC()
	wsID := strings.TrimSpace(workspaceID)

	report := MemorySyncReport{
		WorkspaceID: wsID,
		SyncedAt:    now,
		Items:       []MemorySyncItem{},
	}

	if memStore == nil {
		return report, errors.New("memory store must not be nil")
	}
	if wsID == "" {
		return report, errors.New("workspaceID must not be empty")
	}

	effectiveRoot := strings.TrimSpace(rootPath)
	if effectiveRoot == "" && g != nil {
		effectiveRoot = strings.TrimSpace(g.RootPath)
	}
	if effectiveRoot != "" {
		effectiveRoot = filepath.Clean(effectiveRoot)
		if isProtectedCodegraphPath(effectiveRoot) {
			return report, config.ErrProtectedPath
		}
	}

	if g == nil {
		if effectiveRoot == "" {
			return report, errors.New("graph is nil and rootPath is empty")
		}
		built, err := BuildGraph(effectiveRoot)
		if err != nil {
			return report, fmt.Errorf("build graph for memory sync: %w", err)
		}
		g = built
	}

	if idx == nil {
		idx = BuildIndex(g)
	}

	var analytics *GraphAnalytics
	if pre != nil && pre.Analytics != nil {
		analytics = pre.Analytics
	} else {
		// Preserve precomputed Git hotspots/co-changes while computing fresh structural analytics.
		var existingHotspots []GitHotspot
		var existingCoChanges []CoChangePair
		if g.Analytics != nil {
			existingHotspots = g.Analytics.Hotspots
			existingCoChanges = g.Analytics.CoChanges
		}
		analytics = AnalyzeArchitecture(g, existingHotspots, existingCoChanges)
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
		contracts = AnalyzeContractDrift(g, effectiveRoot)
	}

	var guard ArchGuardReport
	if pre != nil && pre.Guard != nil {
		guard = *pre.Guard
	} else {
		guard = EvaluateArchRules(effectiveRoot, g, nil)
	}

	var untestedHotspots []GraphNode
	if pre != nil && pre.HasUntested {
		untestedHotspots = pre.UntestedHotspots
	} else {
		untestedHotspots = findUntestedHotspots(g, idx)
	}

	existingEntries := memStore.List(wsID, "")
	existingByTitle := make(map[string]memory.Entry, len(existingEntries))
	for _, e := range existingEntries {
		key := normalizeMemoryTitleKey(e.Title)
		if key == "" {
			continue
		}
		if _, exists := existingByTitle[key]; !exists {
			existingByTitle[key] = e
		}
	}

	candidates := make([]memorySyncCandidate, 0, 5)

	// 1. Architecture overview & God-Nodes
	if len(g.Nodes) > 0 {
		candidates = append(candidates, memorySyncCandidate{
			entryType: memory.TypeADR,
			title:     memTitleArchOverview,
			tags:      []string{"codegraph", "architecture", "auto"},
			content:   formatArchOverviewMemory(g, idx, analytics, communities),
		})
	}

	// 2. Subsystem structure & coupling
	if len(analytics.Subsystems) > 0 || len(communities.BridgeNodes) > 0 {
		candidates = append(candidates, memorySyncCandidate{
			entryType: memory.TypeConvention,
			title:     memTitleSubsystems,
			tags:      []string{"codegraph", "subsystems", "auto"},
			content:   formatSubsystemCouplingMemory(analytics, communities),
		})
	}

	// 3. API contract status (Frontend <-> Backend)
	if contracts.TotalBackendRoutes > 0 || contracts.TotalFrontendCalls > 0 {
		candidates = append(candidates, memorySyncCandidate{
			entryType: memory.TypeAPIContract,
			title:     memTitleAPIContracts,
			tags:      []string{"codegraph", "api-contracts", "auto"},
			content:   formatAPIContractMemory(contracts),
		})
	}

	// 4. Hotspots & test gaps
	_, hasExistingHotspots := existingByTitle[normalizeMemoryTitleKey(memTitleHotspots)]
	if len(untestedHotspots) > 0 || len(analytics.Hotspots) > 0 || hasExistingHotspots {
		candidates = append(candidates, memorySyncCandidate{
			entryType: memory.TypeGotcha,
			title:     memTitleHotspots,
			tags:      []string{"codegraph", "hotspots", "testing", "auto"},
			content:   formatHotspotsMemory(idx, analytics, untestedHotspots),
		})
	}

	// 5. Circular dependencies & architectural guardrails
	_, hasExistingCycles := existingByTitle[normalizeMemoryTitleKey(memTitleCyclesGuard)]
	if len(analytics.Cycles) > 0 || len(guard.Violations) > 0 || hasExistingCycles {
		candidates = append(candidates, memorySyncCandidate{
			entryType: memory.TypeGotcha,
			title:     memTitleCyclesGuard,
			tags:      []string{"codegraph", "cycles", "guardrails", "auto"},
			content:   formatCyclesGuardrailsMemory(analytics, guard),
		})
	}

	// Idempotent upsert by normalized exact title.
	for _, cand := range candidates {
		normTitle := normalizeMemoryTitleKey(cand.title)
		// Content embeds repo-controlled strings (route literals, arch-rule names) up to 512 KB each.
		trimmedContent := truncateUTF8(strings.TrimSpace(cand.content), memorySyncMaxContentBytes)
		tagsCopy := make([]string, len(cand.tags))
		copy(tagsCopy, cand.tags)

		var action string
		if existing, found := existingByTitle[normTitle]; found && strings.EqualFold(strings.TrimSpace(existing.Title), cand.title) {
			if strings.TrimSpace(existing.Content) == trimmedContent {
				action = "unchanged"
				report.Unchanged++
			} else {
				_, err := memStore.Update(wsID, existing.ID, memory.Entry{
					Type:    cand.entryType,
					Title:   cand.title,
					Content: trimmedContent,
					Tags:    tagsCopy,
					Pinned:  existing.Pinned,
					Source:  memorySyncSource,
				})
				if err != nil {
					return report, fmt.Errorf("update memory entry %q: %w", cand.title, err)
				}
				action = "updated"
				report.Updated++
			}
		} else {
			created, err := memStore.Create(wsID, memory.Entry{
				Type:    cand.entryType,
				Title:   cand.title,
				Content: trimmedContent,
				Tags:    tagsCopy,
				Pinned:  false,
				Source:  memorySyncSource,
			})
			if err != nil {
				return report, fmt.Errorf("create memory entry %q: %w", cand.title, err)
			}
			existingByTitle[normTitle] = created
			action = "created"
			report.Created++
		}

		report.Items = append(report.Items, MemorySyncItem{
			Type:   string(cand.entryType),
			Title:  cand.title,
			Action: action,
			Tags:   tagsCopy,
		})
	}

	report.Summary = buildMemorySyncSummary(report)
	return report, nil
}

func normalizeMemoryTitleKey(title string) string {
	return strings.ToLower(strings.TrimSpace(title))
}

func formatArchOverviewMemory(
	g *CodeGraphSummary,
	idx *GraphIndex,
	analytics *GraphAnalytics,
	communities CommunityReport,
) string {
	fileCount := g.FileCount
	if fileCount <= 0 {
		for _, n := range g.Nodes {
			if strings.EqualFold(n.Kind, "file") {
				fileCount++
			}
		}
	}
	nodeCount := len(g.Nodes)
	edgeCount := len(g.Edges)

	healthScore := 100
	healthGrade := "A"
	if analytics != nil {
		healthScore = analytics.HealthScore
		healthGrade = strings.TrimSpace(analytics.HealthGrade)
		if healthGrade == "" {
			healthGrade = analyticsHealthGrade(healthScore)
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Codebase-Struktur: %d Dateien, %d Knoten, %d Kanten.\n", fileCount, nodeCount, edgeCount)
	fmt.Fprintf(&sb, "Architektur-Health: %d/100 (Note %s) | Modularität Q=%.2f (%d Communities).\n",
		healthScore, healthGrade, communities.Modularity, communities.CommunityCount)

	// Rank top 5 God Nodes live so graph mutations are reflected deterministically.
	rankedNodes := make([]GraphNode, len(g.Nodes))
	for i, n := range g.Nodes {
		cp := n
		effDeg := effectiveNodeDegree(n, idx)
		if effDeg > cp.Degree {
			cp.Degree = effDeg
		}
		rankedNodes[i] = cp
	}
	godNodes := rankGodNodesHybrid(rankedNodes, 5)
	if len(godNodes) > 0 {
		sb.WriteString("\nTop God-Nodes (zentrale Hubs):\n")
		for _, n := range godNodes {
			name := n.File
			if name == "" {
				name = n.ID
			}
			sub := strings.TrimSpace(n.Subsystem)
			if sub == "" {
				sub = "root"
			}
			fmt.Fprintf(&sb, "- %s [%s] — PageRank %.4f, Degree %d\n", name, sub, n.PageRank, n.Degree)
		}
	}

	if len(communities.Communities) > 0 {
		limit := min(3, len(communities.Communities))
		sb.WriteString("\nGrößte Communities:\n")
		for i := 0; i < limit; i++ {
			c := communities.Communities[i]
			fmt.Fprintf(&sb, "- %s: %d Knoten, Kohäsion %.0f%% (intern %d, extern %d)\n",
				c.Label, c.NodeCount, c.Cohesion*100.0, c.InternalEdges, c.ExternalEdges)
		}
	}

	return strings.TrimSpace(sb.String())
}

func formatSubsystemCouplingMemory(analytics *GraphAnalytics, communities CommunityReport) string {
	var sb strings.Builder
	sb.WriteString("Subsystem-Metriken (Robert C. Martin Kopplung & Instabilität):\n")

	if analytics != nil && len(analytics.Subsystems) > 0 {
		limit := min(8, len(analytics.Subsystems))
		for i := 0; i < limit; i++ {
			s := analytics.Subsystems[i]
			hubInfo := ""
			if strings.TrimSpace(s.TopHub) != "" {
				hubInfo = fmt.Sprintf(", Top-Hub: %s", s.TopHub)
			}
			fmt.Fprintf(&sb, "- %s: %d Knoten, Ca=%d, Ce=%d, Instabilität I=%.2f, Kohäsion=%.2f%s\n",
				s.Name, s.NodeCount, s.AfferentCoupling, s.EfferentCoupling, s.Instability, s.Cohesion, hubInfo)
		}
	} else {
		sb.WriteString("- Keine Subsystem-Metriken ermittelt.\n")
	}

	if len(communities.BridgeNodes) > 0 {
		limit := min(5, len(communities.BridgeNodes))
		sb.WriteString("\nWichtige Brücken-Dateien zwischen Communities:\n")
		for i := 0; i < limit; i++ {
			b := communities.BridgeNodes[i]
			name := b.File
			if name == "" {
				name = b.ID
			}
			sub := strings.TrimSpace(b.Subsystem)
			if sub == "" {
				sub = "root"
			}
			fmt.Fprintf(&sb, "- %s [%s] (Degree %d, PageRank %.4f)\n", name, sub, b.Degree, b.PageRank)
		}
	}

	return strings.TrimSpace(sb.String())
}

func formatAPIContractMemory(contracts ContractDriftReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "API-Contract-Abdeckung: %d%% (Note %s).\n", contracts.CoveragePercent, contracts.HealthGrade)
	if contracts.MethodMismatchCount > 0 {
		fmt.Fprintf(&sb, "Backend-Routen: %d | Frontend-Aufrufe: %d | Verknüpft: %d | Methoden-Konflikte: %d | Defekt: %d | Ungenutzt: %d.\n",
			contracts.TotalBackendRoutes,
			contracts.TotalFrontendCalls,
			contracts.MatchedCount,
			contracts.MethodMismatchCount,
			contracts.BrokenCallCount,
			contracts.UnusedRouteCount,
		)
	} else {
		fmt.Fprintf(&sb, "Backend-Routen: %d | Frontend-Aufrufe: %d | Verknüpft: %d | Defekt: %d | Ungenutzt: %d.\n",
			contracts.TotalBackendRoutes,
			contracts.TotalFrontendCalls,
			contracts.MatchedCount,
			contracts.BrokenCallCount,
			contracts.UnusedRouteCount,
		)
	}

	if len(contracts.MethodMismatches) > 0 {
		limit := min(10, len(contracts.MethodMismatches))
		sb.WriteString("\nHTTP-Methoden-Konflikte (Pfad existiert, aber anderes HTTP-Verb):\n")
		for i := 0; i < limit; i++ {
			mm := contracts.MethodMismatches[i]
			fmt.Fprintf(&sb, "- %s %s (Datei: %s) vs. Backend %s\n", mm.Method, mm.Route, mm.FrontendFile, mm.BackendRoute)
		}
		if len(contracts.MethodMismatches) > limit {
			fmt.Fprintf(&sb, "- … (+%d weitere Methoden-Konflikte)\n", len(contracts.MethodMismatches)-limit)
		}
	}

	if len(contracts.BrokenCalls) > 0 {
		limit := min(10, len(contracts.BrokenCalls))
		sb.WriteString("\nDefekte Frontend-API-Aufrufe (ohne passende Backend-Route):\n")
		for i := 0; i < limit; i++ {
			bc := contracts.BrokenCalls[i]
			verb := strings.TrimSpace(bc.Method)
			if verb == "" {
				verb = "ANY"
			}
			fmt.Fprintf(&sb, "- %s %s (Datei: %s)\n", verb, bc.Route, bc.FrontendFile)
		}
		if len(contracts.BrokenCalls) > limit {
			fmt.Fprintf(&sb, "- … (+%d weitere defekte Aufrufe)\n", len(contracts.BrokenCalls)-limit)
		}
	} else {
		sb.WriteString("\nKeine defekten Frontend-API-Aufrufe erkannt.\n")
	}

	if len(contracts.UnusedRoutes) > 0 {
		limit := min(5, len(contracts.UnusedRoutes))
		sb.WriteString("\nBeispielhaft ungenutzte Backend-Routen:\n")
		for i := 0; i < limit; i++ {
			ur := contracts.UnusedRoutes[i]
			label := strings.TrimSpace(ur.BackendRoute)
			if label == "" {
				label = ur.Route
			}
			fmt.Fprintf(&sb, "- %s (%s)\n", label, ur.BackendFile)
		}
	}

	return strings.TrimSpace(sb.String())
}

func formatHotspotsMemory(idx *GraphIndex, analytics *GraphAnalytics, untested []GraphNode) string {
	var sb strings.Builder
	coverageHint := 0.0
	if analytics != nil {
		coverageHint = analytics.TestCoverageHint
	}

	if len(untested) == 0 && (analytics == nil || len(analytics.Hotspots) == 0) {
		fmt.Fprintf(&sb, "Keine kritischen Git-Hotspots oder ungetesteten High-Degree-Dateien erkannt (Test-Verknüpfung: %.1f%%).", coverageHint)
		return sb.String()
	}

	fmt.Fprintf(&sb, "Test-Verknüpfungsgrad (Graph-Heuristik): %.1f%%.\n", coverageHint)

	if len(untested) > 0 {
		limit := min(5, len(untested))
		sb.WriteString("\nUngetestete High-Degree-Dateien (ohne TESTS-Kante):\n")
		for i := 0; i < limit; i++ {
			n := untested[i]
			name := n.File
			if name == "" {
				name = n.ID
			}
			deg := effectiveNodeDegree(n, idx)
			fmt.Fprintf(&sb, "- %s [%s] — Degree %d, PageRank %.4f\n", name, n.Subsystem, deg, n.PageRank)
		}
	}

	if analytics != nil && len(analytics.Hotspots) > 0 {
		hotspots := make([]GitHotspot, len(analytics.Hotspots))
		copy(hotspots, analytics.Hotspots)
		sort.Slice(hotspots, func(i, j int) bool {
			if hotspots[i].HotspotScore != hotspots[j].HotspotScore {
				return hotspots[i].HotspotScore > hotspots[j].HotspotScore
			}
			if hotspots[i].CommitCount != hotspots[j].CommitCount {
				return hotspots[i].CommitCount > hotspots[j].CommitCount
			}
			return hotspots[i].File < hotspots[j].File
		})

		limit := min(5, len(hotspots))
		sb.WriteString("\nTop Git-Änderungs-Hotspots:\n")
		for i := 0; i < limit; i++ {
			h := hotspots[i]
			fmt.Fprintf(&sb, "- %s (Risiko %s, Score %.1f, %d Commits, Degree %d)\n",
				h.File, strings.ToUpper(h.RiskLevel), h.HotspotScore, h.CommitCount, h.Degree)
		}
	}

	return strings.TrimSpace(sb.String())
}

func formatCyclesGuardrailsMemory(analytics *GraphAnalytics, guard ArchGuardReport) string {
	var cycles []DependencyCycle
	if analytics != nil {
		cycles = analytics.Cycles
	}

	if len(cycles) == 0 && len(guard.Violations) == 0 {
		return fmt.Sprintf(
			"Status sauber: Keine zirkulären Abhängigkeiten und keine Architektur-Guardrail-Verstöße erkannt (Compliance %d/100, Note %s).",
			guard.ComplianceScore, guard.Grade,
		)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Guardrail-Compliance: %d/100 (Note %s) | Zyklen: %d | Verstöße: %d (%d kritisch, %d Warnungen).\n",
		guard.ComplianceScore,
		guard.Grade,
		len(cycles),
		len(guard.Violations),
		guard.CriticalCount,
		guard.WarningCount,
	)

	if len(cycles) > 0 {
		limit := min(5, len(cycles))
		sb.WriteString("\nErkannte zirkuläre Abhängigkeiten:\n")
		for i := 0; i < limit; i++ {
			c := cycles[i]
			fmt.Fprintf(&sb, "- [%s] %s (%d Knoten): %s\n",
				strings.ToUpper(c.Severity), c.ID, c.Length, strings.Join(c.Nodes, " ↔ "))
		}
		if len(cycles) > limit {
			fmt.Fprintf(&sb, "- … (+%d weitere Zyklen)\n", len(cycles)-limit)
		}
	}

	if len(guard.Violations) > 0 {
		limit := min(8, len(guard.Violations))
		sb.WriteString("\nAktive Architektur-Guardrail-Verstöße:\n")
		for i := 0; i < limit; i++ {
			v := guard.Violations[i]
			target := v.From
			if v.To != "" {
				target = fmt.Sprintf("%s → %s", v.From, v.To)
			}
			fmt.Fprintf(&sb, "- [%s] %s (%s): %s\n",
				strings.ToUpper(v.Severity), v.RuleName, target, v.Message)
		}
		if len(guard.Violations) > limit {
			fmt.Fprintf(&sb, "- … (+%d weitere Verstöße)\n", len(guard.Violations)-limit)
		}
	}

	return strings.TrimSpace(sb.String())
}

func buildMemorySyncSummary(r MemorySyncReport) string {
	if len(r.Items) == 0 {
		return fmt.Sprintf("Graph-to-Memory Sync (%s): Keine Einträge zu synchronisieren.", r.WorkspaceID)
	}
	return fmt.Sprintf(
		"Graph-to-Memory Sync (%s): %d erstellt, %d aktualisiert, %d unverändert (%d Architektur-Einträge geprüft).",
		r.WorkspaceID, r.Created, r.Updated, r.Unchanged, len(r.Items),
	)
}
