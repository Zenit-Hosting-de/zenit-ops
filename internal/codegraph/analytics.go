package codegraph

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

const (
	defaultPageRankIterations = 20
	defaultPageRankDamping    = 0.85
	maxOrphanCandidates       = 30
	maxTopPageRankNodes       = 12
)

var pageRankRelations = map[string]bool{
	"IMPORTS":    true,
	"CALLS":      true,
	"ROUTES_TO":  true,
	"INJECTS":    true,
	"USES_TYPE":  true,
	"REFERENCES": true,
	"DEFINES":    true,
}

var cycleRelations = map[string]bool{
	"IMPORTS":    true,
	"CALLS":      true,
	"INJECTS":    true,
	"USES_TYPE":  true,
	"REFERENCES": true,
}

// ComputePageRank runs iterative PageRank over the directed dependency graph and writes
// 6-decimal rounded PageRank values onto every g.Nodes[i] and matching g.GodNodes[i].
func ComputePageRank(g *CodeGraphSummary, iterations int, damping float64) {
	if g == nil || len(g.Nodes) == 0 {
		return
	}
	if iterations <= 0 {
		iterations = defaultPageRankIterations
	}
	if damping <= 0 || damping >= 1 {
		damping = defaultPageRankDamping
	}

	n := len(g.Nodes)
	idToIdx := make(map[string]int, n)
	for i, node := range g.Nodes {
		idToIdx[node.ID] = i
	}

	// Build deduplicated outgoing neighbor index lists over directed dependency edges.
	outAdj := make([][]int, n)
	seenEdge := make(map[[2]int]struct{}, len(g.Edges))
	for _, e := range g.Edges {
		if !pageRankRelations[e.Relation] || e.From == e.To {
			continue
		}
		fromIdx, okFrom := idToIdx[e.From]
		toIdx, okTo := idToIdx[e.To]
		if !okFrom || !okTo {
			continue
		}
		pair := [2]int{fromIdx, toIdx}
		if _, exists := seenEdge[pair]; exists {
			continue
		}
		seenEdge[pair] = struct{}{}
		outAdj[fromIdx] = append(outAdj[fromIdx], toIdx)
	}

	nFloat := float64(n)
	rank := make([]float64, n)
	next := make([]float64, n)
	initVal := 1.0 / nFloat
	for i := range rank {
		rank[i] = initVal
	}

	teleport := (1.0 - damping) / nFloat

	for iter := 0; iter < iterations; iter++ {
		danglingSum := 0.0
		for i := 0; i < n; i++ {
			if len(outAdj[i]) == 0 {
				danglingSum += rank[i]
			}
		}

		base := teleport + damping*(danglingSum/nFloat)
		for i := 0; i < n; i++ {
			next[i] = base
		}

		for u := 0; u < n; u++ {
			deg := len(outAdj[u])
			if deg == 0 {
				continue
			}
			share := damping * rank[u] / float64(deg)
			for _, v := range outAdj[u] {
				next[v] += share
			}
		}

		rank, next = next, rank
	}

	rankByID := make(map[string]float64, n)
	for i := range g.Nodes {
		rounded := roundFloat(rank[i], 6)
		g.Nodes[i].PageRank = rounded
		rankByID[g.Nodes[i].ID] = rounded
	}

	for i := range g.GodNodes {
		if pr, ok := rankByID[g.GodNodes[i].ID]; ok {
			g.GodNodes[i].PageRank = pr
		}
	}
}

// DetectCycles finds real circular dependencies (SCCs with size >= 2) using Tarjan's
// Strongly Connected Components algorithm over structural dependency edges.
func DetectCycles(g *CodeGraphSummary) []DependencyCycle {
	if g == nil || len(g.Nodes) == 0 {
		return []DependencyCycle{}
	}

	nodeMap := make(map[string]GraphNode, len(g.Nodes))
	nodeIDs := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeMap[n.ID] = n
		nodeIDs = append(nodeIDs, n.ID)
	}
	sort.Strings(nodeIDs)

	adjSet := make(map[string]map[string]struct{}, len(g.Nodes))
	for _, e := range g.Edges {
		if !cycleRelations[e.Relation] || e.From == e.To {
			continue
		}
		fromNode, ok := nodeMap[e.From]
		if !ok {
			continue
		}
		toNode, ok := nodeMap[e.To]
		if !ok {
			continue
		}
		// In Go, multiple .go files in the exact same package directory form a single
		// compilation unit; intra-package CALLS/USES_TYPE edges are idiomatic and not circular imports.
		if e.Relation != "IMPORTS" &&
			fromNode.Language == "go" && toNode.Language == "go" &&
			fromNode.File != "" && toNode.File != "" &&
			path.Dir(fromNode.File) == path.Dir(toNode.File) {
			continue
		}
		if adjSet[e.From] == nil {
			adjSet[e.From] = make(map[string]struct{})
		}
		adjSet[e.From][e.To] = struct{}{}
	}

	adj := make(map[string][]string, len(adjSet))
	for from, targets := range adjSet {
		list := make([]string, 0, len(targets))
		for to := range targets {
			list = append(list, to)
		}
		sort.Strings(list)
		adj[from] = list
	}

	// Tarjan's SCC algorithm
	indexCounter := 0
	indices := make(map[string]int, len(nodeIDs))
	lowlink := make(map[string]int, len(nodeIDs))
	onStack := make(map[string]bool, len(nodeIDs))
	stack := make([]string, 0, len(nodeIDs))

	var sccs [][]string

	var strongConnect func(v string)
	strongConnect = func(v string) {
		indexCounter++
		indices[v] = indexCounter
		lowlink[v] = indexCounter
		stack = append(stack, v)
		onStack[v] = true

		for _, w := range adj[v] {
			if indices[w] == 0 {
				strongConnect(w)
				if lowlink[w] < lowlink[v] {
					lowlink[v] = lowlink[w]
				}
			} else if onStack[w] {
				if indices[w] < lowlink[v] {
					lowlink[v] = indices[w]
				}
			}
		}

		if lowlink[v] == indices[v] {
			var component []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				component = append(component, w)
				if w == v {
					break
				}
			}
			if len(component) >= 2 {
				sort.Strings(component)
				sccs = append(sccs, component)
			}
		}
	}

	for _, id := range nodeIDs {
		if indices[id] == 0 {
			strongConnect(id)
		}
	}

	if len(sccs) == 0 {
		return []DependencyCycle{}
	}

	cycles := make([]DependencyCycle, 0, len(sccs))
	for _, scc := range sccs {
		subSet := make(map[string]struct{})
		for _, id := range scc {
			sub := strings.TrimSpace(nodeMap[id].Subsystem)
			if sub == "" {
				sub = "root"
			}
			subSet[sub] = struct{}{}
		}

		crossesSubsystems := len(subSet) > 1
		severity := "medium"
		if len(scc) >= 3 || crossesSubsystems {
			severity = "high"
		}

		preview := make([]string, 0, min(5, len(scc)))
		for i := 0; i < len(scc) && i < 5; i++ {
			preview = append(preview, scc[i])
		}
		chainText := strings.Join(preview, " ↔ ")
		if len(scc) > 5 {
			chainText += fmt.Sprintf(" … (+%d weitere)", len(scc)-5)
		}

		var summary string
		if crossesSubsystems {
			summary = fmt.Sprintf("Subsystem-übergreifende zirkuläre Abhängigkeit (%d Knoten, %d Subsysteme): %s",
				len(scc), len(subSet), chainText)
		} else {
			var onlySub string
			for s := range subSet {
				onlySub = s
			}
			summary = fmt.Sprintf("Zirkuläre Abhängigkeit im Subsystem %s (%d Knoten): %s",
				onlySub, len(scc), chainText)
		}

		cycles = append(cycles, DependencyCycle{
			Length:   len(scc),
			Severity: severity,
			Nodes:    scc,
			Summary:  summary,
		})
	}

	sort.Slice(cycles, func(i, j int) bool {
		if cycles[i].Length != cycles[j].Length {
			return cycles[i].Length > cycles[j].Length
		}
		if cycles[i].Severity != cycles[j].Severity {
			return cycles[i].Severity == "high"
		}
		return strings.Join(cycles[i].Nodes, "\x00") < strings.Join(cycles[j].Nodes, "\x00")
	})

	for i := range cycles {
		cycles[i].ID = fmt.Sprintf("cycle-%d", i+1)
	}

	return cycles
}

// ComputeSubsystemMetrics calculates Robert C. Martin coupling, instability, cohesion,
// average PageRank, and TopHub metrics per subsystem, sorted by NodeCount desc.
func ComputeSubsystemMetrics(g *CodeGraphSummary) []SubsystemMetric {
	if g == nil || len(g.Nodes) == 0 {
		return []SubsystemMetric{}
	}

	type subAcc struct {
		name          string
		nodeCount     int
		internalEdges int
		ca            int
		ce            int
		pageRankSum   float64
		topHub        GraphNode
		hasHub        bool
	}

	subs := make(map[string]*subAcc)
	nodeSub := make(map[string]string, len(g.Nodes))

	for _, n := range g.Nodes {
		sub := strings.TrimSpace(n.Subsystem)
		if sub == "" {
			sub = "root"
		}
		nodeSub[n.ID] = sub

		acc := subs[sub]
		if acc == nil {
			acc = &subAcc{name: sub}
			subs[sub] = acc
		}
		acc.nodeCount++
		acc.pageRankSum += n.PageRank
		if !acc.hasHub || isHigherAuthority(n, acc.topHub) {
			acc.topHub = n
			acc.hasHub = true
		}
	}

	for _, e := range g.Edges {
		if e.From == e.To || e.Relation == "CO_CHANGES_WITH" {
			continue
		}
		subFrom, okFrom := nodeSub[e.From]
		subTo, okTo := nodeSub[e.To]
		if !okFrom || !okTo {
			continue
		}
		if subFrom == subTo {
			subs[subFrom].internalEdges++
		} else {
			subs[subFrom].ce++
			subs[subTo].ca++
		}
	}

	metrics := make([]SubsystemMetric, 0, len(subs))
	for _, acc := range subs {
		instability := 0.0
		if totalExternal := acc.ca + acc.ce; totalExternal > 0 {
			instability = roundFloat(float64(acc.ce)/float64(totalExternal), 4)
		}

		cohesion := 0.0
		if totalAll := acc.internalEdges + acc.ca + acc.ce; totalAll > 0 {
			cohesion = roundFloat(float64(acc.internalEdges)/float64(totalAll), 4)
		}

		avgPR := 0.0
		if acc.nodeCount > 0 {
			avgPR = roundFloat(acc.pageRankSum/float64(acc.nodeCount), 6)
		}

		topHubID := ""
		if acc.hasHub {
			topHubID = acc.topHub.ID
		}

		metrics = append(metrics, SubsystemMetric{
			Name:             acc.name,
			NodeCount:        acc.nodeCount,
			InternalEdges:    acc.internalEdges,
			AfferentCoupling: acc.ca,
			EfferentCoupling: acc.ce,
			Instability:      instability,
			Cohesion:         cohesion,
			AvgPageRank:      avgPR,
			TopHub:           topHubID,
		})
	}

	sort.Slice(metrics, func(i, j int) bool {
		if metrics[i].NodeCount != metrics[j].NodeCount {
			return metrics[i].NodeCount > metrics[j].NodeCount
		}
		return metrics[i].Name < metrics[j].Name
	})

	return metrics
}

// DetectOrphans identifies non-entrypoint, non-test code files with zero incoming
// references (excluding DEFINES edges from Go pkg: nodes and CO_CHANGES_WITH edges).
func DetectOrphans(g *CodeGraphSummary) []OrphanCandidate {
	if g == nil || len(g.Nodes) == 0 {
		return []OrphanCandidate{}
	}

	inRefCount := make(map[string]int, len(g.Nodes))
	outRefCount := make(map[string]int, len(g.Nodes))
	for _, e := range g.Edges {
		if e.From == e.To || e.Relation == "CO_CHANGES_WITH" {
			continue
		}
		outRefCount[e.From]++
		if e.Relation == "DEFINES" && strings.HasPrefix(e.From, "pkg:") {
			continue
		}
		inRefCount[e.To]++
	}

	orphans := make([]OrphanCandidate, 0)
	for _, n := range g.Nodes {
		if n.Kind != "file" {
			continue
		}
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if isEntrypointOrTestFile(filePath) {
			continue
		}
		if inRefCount[n.ID] > 0 {
			continue
		}

		outDeg := n.OutDegree
		if outRefCount[n.ID] > outDeg {
			outDeg = outRefCount[n.ID]
		}
		reason := "Keine eingehenden Code-, Test- oder Dokumentations-Referenzen im Graphen"
		if outDeg == 0 {
			reason = "Vollständig isolierte Datei ohne eingehende oder ausgehende Referenzen"
		}

		orphans = append(orphans, OrphanCandidate{
			NodeID:    n.ID,
			File:      filePath,
			Language:  n.Language,
			Subsystem: n.Subsystem,
			OutDegree: outDeg,
			Reason:    reason,
		})
	}

	sort.Slice(orphans, func(i, j int) bool {
		if orphans[i].OutDegree != orphans[j].OutDegree {
			return orphans[i].OutDegree < orphans[j].OutDegree
		}
		return orphans[i].File < orphans[j].File
	})

	if len(orphans) > maxOrphanCandidates {
		orphans = orphans[:maxOrphanCandidates]
	}
	return orphans
}

// AnalyzeArchitecture orchestrates PageRank, Tarjan cycle detection, subsystem coupling
// metrics, orphan analysis, test coverage hints, actionable German findings, and health scoring.
func AnalyzeArchitecture(g *CodeGraphSummary, hotspots []GitHotspot, coChanges []CoChangePair) *GraphAnalytics {
	normHotspots := make([]GitHotspot, len(hotspots))
	copy(normHotspots, hotspots)
	normCoChanges := make([]CoChangePair, len(coChanges))
	copy(normCoChanges, coChanges)

	analytics := &GraphAnalytics{
		HealthScore:      100,
		HealthGrade:      "A",
		CycleCount:       0,
		Cycles:           []DependencyCycle{},
		Subsystems:       []SubsystemMetric{},
		Orphans:          []OrphanCandidate{},
		TopPageRank:      []GraphNode{},
		Hotspots:         normHotspots,
		CoChanges:        normCoChanges,
		Findings:         []ArchitectureFinding{},
		TestCoverageHint: 0,
		ComputedAt:       time.Now().UTC(),
	}
	if g == nil || len(g.Nodes) == 0 {
		return analytics
	}

	// Ensure PageRank has been computed
	hasPageRank := false
	for _, n := range g.Nodes {
		if n.PageRank > 0 {
			hasPageRank = true
			break
		}
	}
	if !hasPageRank {
		ComputePageRank(g, defaultPageRankIterations, defaultPageRankDamping)
	}

	cycles := DetectCycles(g)
	subsystems := ComputeSubsystemMetrics(g)
	orphans := DetectOrphans(g)

	// Top 12 non-doc nodes by PageRank
	nonDoc := make([]GraphNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if n.Kind == "doc" {
			continue
		}
		nonDoc = append(nonDoc, n)
	}
	sortNodesByAuthority(nonDoc)
	if len(nonDoc) > maxTopPageRankNodes {
		nonDoc = nonDoc[:maxTopPageRankNodes]
	}

	testCoverage := computeTestCoverageHint(g)

	// Effective node degrees for god-node detection even on graphs with unpopulated Degree fields
	effDegree := make(map[string]int, len(g.Nodes))
	for _, e := range g.Edges {
		if e.From == e.To || e.Relation == "CO_CHANGES_WITH" {
			continue
		}
		effDegree[e.From]++
		effDegree[e.To]++
	}

	findings := make([]ArchitectureFinding, 0)

	// 1. Cycle findings
	highCycles := 0
	medCycles := 0
	for _, c := range cycles {
		sev := "warning"
		if c.Severity == "high" {
			sev = "critical"
			highCycles++
		} else {
			medCycles++
		}
		nodesCopy := make([]string, len(c.Nodes))
		copy(nodesCopy, c.Nodes)
		findings = append(findings, ArchitectureFinding{
			Severity: sev,
			Category: "cycle",
			Title:    fmt.Sprintf("Zirkuläre Abhängigkeit (%d Knoten)", c.Length),
			Detail:   c.Summary,
			Nodes:    nodesCopy,
		})
	}

	// 2. High-risk hotspot findings
	criticalHotspots := 0
	for _, h := range normHotspots {
		switch h.RiskLevel {
		case "critical":
			criticalHotspots++
			findings = append(findings, ArchitectureFinding{
				Severity: "critical",
				Category: "hotspot",
				Title:    fmt.Sprintf("Kritischer Änderungs-Hotspot: %s", h.File),
				Detail: fmt.Sprintf("Hohe Git-Änderungsfrequenz (%d Commits, %d Autoren) bei zentraler Architektur-Rolle (Hotspot-Score %.1f, Degree %d).",
					h.CommitCount, h.AuthorCount, h.HotspotScore, h.Degree),
				Nodes: []string{h.NodeID},
			})
		case "high":
			findings = append(findings, ArchitectureFinding{
				Severity: "warning",
				Category: "hotspot",
				Title:    fmt.Sprintf("Erhöhter Änderungs-Hotspot: %s", h.File),
				Detail: fmt.Sprintf("Häufig modifizierte Kernkomponente (%d Commits, Hotspot-Score %.1f, Degree %d).",
					h.CommitCount, h.HotspotScore, h.Degree),
				Nodes: []string{h.NodeID},
			})
		}
	}

	// 3. Extreme God Nodes (degree > 40)
	type godCand struct {
		node GraphNode
		deg  int
	}
	var extremeGods []godCand
	for _, n := range g.Nodes {
		if n.Kind == "doc" {
			continue
		}
		deg := n.Degree
		if effDegree[n.ID] > deg {
			deg = effDegree[n.ID]
		}
		if deg > 40 {
			extremeGods = append(extremeGods, godCand{node: n, deg: deg})
		}
	}
	sort.Slice(extremeGods, func(i, j int) bool {
		if extremeGods[i].deg != extremeGods[j].deg {
			return extremeGods[i].deg > extremeGods[j].deg
		}
		return extremeGods[i].node.ID < extremeGods[j].node.ID
	})
	for i := 0; i < len(extremeGods) && i < 5; i++ {
		gc := extremeGods[i]
		label := gc.node.Label
		if label == "" {
			label = gc.node.ID
		}
		findings = append(findings, ArchitectureFinding{
			Severity: "warning",
			Category: "god_node",
			Title:    fmt.Sprintf("Extremer God-Node: %s (Degree %d)", label, gc.deg),
			Detail: fmt.Sprintf("Knoten %s bündelt %d Verbindungen (PageRank %.4f) und erhöht den Blast-Radius bei Änderungen.",
				gc.node.ID, gc.deg, gc.node.PageRank),
			Nodes: []string{gc.node.ID},
		})
	}

	// 4. Unstable core subsystems (high Ca AND high Ce)
	for _, sub := range subsystems {
		if sub.AfferentCoupling >= 5 && sub.EfferentCoupling >= 5 {
			var nodes []string
			if sub.TopHub != "" {
				nodes = []string{sub.TopHub}
			}
			findings = append(findings, ArchitectureFinding{
				Severity: "warning",
				Category: "coupling",
				Title:    fmt.Sprintf("Instabiles Kern-Subsystem: %s", sub.Name),
				Detail: fmt.Sprintf("Hohe eingehende (Ca=%d) und ausgehende (Ce=%d) Kopplung (Instabilität %.2f, Kohäsion %.2f) erschwert isolierte Änderungen.",
					sub.AfferentCoupling, sub.EfferentCoupling, sub.Instability, sub.Cohesion),
				Nodes: nodes,
			})
		}
	}

	// 5. High orphan count
	if len(orphans) >= 5 {
		sev := "info"
		if len(orphans) >= 10 {
			sev = "warning"
		}
		sampleNodes := make([]string, 0, min(5, len(orphans)))
		for i := 0; i < len(orphans) && i < 5; i++ {
			sampleNodes = append(sampleNodes, orphans[i].NodeID)
		}
		findings = append(findings, ArchitectureFinding{
			Severity: sev,
			Category: "orphan",
			Title:    fmt.Sprintf("%d potenziell ungenutzte Dateien (Orphans)", len(orphans)),
			Detail:   fmt.Sprintf("%d Code-Dateien besitzen keine eingehenden Referenzen im Graphen und sollten auf toten Code geprüft werden.", len(orphans)),
			Nodes:    sampleNodes,
		})
	}

	sort.Slice(findings, func(i, j int) bool {
		ri := findingSeverityRank(findings[i].Severity)
		rj := findingSeverityRank(findings[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if findings[i].Category != findings[j].Category {
			return findings[i].Category < findings[j].Category
		}
		return findings[i].Title < findings[j].Title
	})

	// Health score calculation:
	// Starts at 100
	// -12 per high cycle / -6 per medium cycle (max -36)
	// -8 per critical hotspot (max -24)
	// -4 per non-cycle warning finding (max -20)
	// +bonus up to 5 for strong test links
	// clamped 0..100
	cyclePenalty := min(36, highCycles*12+medCycles*6)
	hotspotPenalty := min(24, criticalHotspots*8)

	nonCycleWarnings := 0
	for _, f := range findings {
		if f.Severity == "warning" && f.Category != "cycle" {
			nonCycleWarnings++
		}
	}
	warningPenalty := min(20, nonCycleWarnings*4)

	testBonus := 0
	if testCoverage >= 20 {
		testBonus = min(5, int(testCoverage/20.0))
	}

	score := 100 - cyclePenalty - hotspotPenalty - warningPenalty + testBonus
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	analytics.HealthScore = score
	analytics.HealthGrade = analyticsHealthGrade(score)
	analytics.CycleCount = len(cycles)
	analytics.Cycles = cycles
	analytics.Subsystems = subsystems
	analytics.Orphans = orphans
	analytics.TopPageRank = nonDoc
	analytics.Findings = findings
	analytics.TestCoverageHint = testCoverage
	return analytics
}

func computeTestCoverageHint(g *CodeGraphSummary) float64 {
	if g == nil || len(g.Nodes) == 0 {
		return 0
	}

	nodeMap := make(map[string]GraphNode, len(g.Nodes))
	testTargetExact := make(map[string]bool)
	testTargetBase := make(map[string]bool)
	codeFiles := make([]GraphNode, 0)

	for _, n := range g.Nodes {
		nodeMap[n.ID] = n
		if n.Kind != "file" {
			continue
		}
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		norm := strings.ToLower(strings.ReplaceAll(filePath, "\\", "/"))
		if isTestFilePath(norm) {
			registerTestTargets(norm, testTargetExact, testTargetBase)
			continue
		}
		codeFiles = append(codeFiles, n)
	}

	if len(codeFiles) == 0 {
		return 0
	}

	coveredByEdge := make(map[string]bool)
	for _, e := range g.Edges {
		if e.Relation == "TESTS" {
			coveredByEdge[e.To] = true
			continue
		}
		if src, ok := nodeMap[e.From]; ok {
			srcPath := src.File
			if srcPath == "" {
				srcPath = src.ID
			}
			if isTestFilePath(srcPath) {
				coveredByEdge[e.To] = true
			}
		}
	}

	covered := 0
	for _, n := range codeFiles {
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		norm := strings.ToLower(strings.ReplaceAll(filePath, "\\", "/"))
		base := path.Base(norm)
		if coveredByEdge[n.ID] || testTargetExact[norm] || testTargetBase[base] {
			covered++
		}
	}

	return roundFloat(float64(covered)*100.0/float64(len(codeFiles)), 1)
}

func registerTestTargets(normTestPath string, exact map[string]bool, baseMap map[string]bool) {
	dir := path.Dir(normTestPath)
	base := path.Base(normTestPath)

	add := func(targetBase string) {
		if dir == "." || dir == "" {
			exact[targetBase] = true
		} else {
			exact[dir+"/"+targetBase] = true
		}
	}

	switch {
	case strings.HasSuffix(base, "_test.go"):
		add(strings.TrimSuffix(base, "_test.go") + ".go")
	case strings.HasSuffix(base, ".spec.ts"):
		stem := strings.TrimSuffix(base, ".spec.ts")
		add(stem + ".ts")
		add(stem + ".tsx")
	case strings.HasSuffix(base, ".test.ts"):
		stem := strings.TrimSuffix(base, ".test.ts")
		add(stem + ".ts")
		add(stem + ".tsx")
	case strings.HasSuffix(base, ".spec.tsx"):
		stem := strings.TrimSuffix(base, ".spec.tsx")
		add(stem + ".tsx")
		add(stem + ".ts")
	case strings.HasSuffix(base, ".test.tsx"):
		stem := strings.TrimSuffix(base, ".test.tsx")
		add(stem + ".tsx")
		add(stem + ".ts")
	case strings.HasSuffix(base, ".spec.js"):
		stem := strings.TrimSuffix(base, ".spec.js")
		add(stem + ".js")
		add(stem + ".jsx")
	case strings.HasSuffix(base, ".test.js"):
		stem := strings.TrimSuffix(base, ".test.js")
		add(stem + ".js")
		add(stem + ".jsx")
	case strings.HasSuffix(base, "_test.py"):
		stem := strings.TrimSuffix(base, "_test.py") + ".py"
		add(stem)
		baseMap[stem] = true
	case strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"):
		stem := strings.TrimPrefix(base, "test_")
		add(stem)
		baseMap[stem] = true
	}
}

func isEntrypointOrTestFile(filePath string) bool {
	if isTestFilePath(filePath) {
		return true
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(filePath, "\\", "/")))
	switch base {
	case "main.go",
		"index.ts", "index.tsx", "index.js", "index.jsx",
		"main.ts", "main.tsx", "main.js", "main.py", "main.rs",
		"lib.rs", "mod.rs", "__init__.py",
		"app.routes.ts", "app.config.ts", "app.ts", "app.tsx", "app.component.ts", "app.module.ts",
		"dockerfile", "makefile":
		return true
	}
	if strings.Contains(base, ".config.") {
		return true
	}
	if strings.HasPrefix(base, "dockerfile.") || strings.HasPrefix(base, "makefile.") {
		return true
	}
	return false
}

func isHigherAuthority(a, b GraphNode) bool {
	if a.PageRank != b.PageRank {
		return a.PageRank > b.PageRank
	}
	if a.Degree != b.Degree {
		return a.Degree > b.Degree
	}
	return a.ID < b.ID
}

func findingSeverityRank(sev string) int {
	switch sev {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

func analyticsHealthGrade(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}
