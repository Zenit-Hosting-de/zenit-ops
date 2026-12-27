package codegraph

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// BuildGraph scans rootPath locally (no LLM or external binaries) and builds a deterministic Code Knowledge Graph.
func BuildGraph(rootPath string) (*CodeGraphSummary, error) {
	buildStart := time.Now()
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		abs, err := filepath.Abs(cleanRoot)
		if err == nil {
			cleanRoot = abs
		}
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return nil, config.ErrProtectedPath
	}

	files, goModule, buildStats, err := scanRepositoryIncremental(cleanRoot)
	if err != nil {
		return nil, fmt.Errorf("scan repository %s: %w", cleanRoot, err)
	}

	nodeMap := make(map[string]GraphNode, len(files)*2)
	fileSet := make(map[string]*parsedFile, len(files))
	basenameIndex := make(map[string][]string, len(files))
	languages := make(map[string]int)
	goPkgNames := make(map[string]string)
	sqlTableOwners := make(map[string]string)

	// Pass 1: Register file, doc, schema, and Go package nodes.
	for _, pf := range files {
		fileSet[pf.RelPath] = pf
		languages[pf.Language]++
		base := path.Base(pf.RelPath)
		basenameIndex[base] = append(basenameIndex[base], pf.RelPath)

		nodeMap[pf.RelPath] = GraphNode{
			ID:         pf.RelPath,
			Label:      base,
			Kind:       pf.Kind,
			Language:   pf.Language,
			File:       pf.RelPath,
			Subsystem:  pf.Subsystem,
			ByteSize:   pf.ByteSize,
			Complexity: pf.Complexity,
			Symbols:    pf.Symbols,
			SymbolDefs: pf.SymbolDefs,
		}

		if pf.Language == "go" && pf.PackageName != "" {
			prev := goPkgNames[pf.PackageDir]
			if prev == "" || (strings.HasSuffix(prev, "_test") && !strings.HasSuffix(pf.PackageName, "_test")) {
				goPkgNames[pf.PackageDir] = pf.PackageName
			}
		}

		if pf.Language == "sql" {
			for _, sym := range pf.Symbols {
				sqlTableOwners[strings.ToLower(sym)] = pf.RelPath
			}
		}
	}

	// Create Go package nodes
	for pkgDir, pkgName := range goPkgNames {
		pkgID := "pkg:" + pkgDir
		sub := computeSubsystem(pkgDir + "/pkg.go")
		if pkgDir == "." {
			sub = "root"
		}
		nodeMap[pkgID] = GraphNode{
			ID:        pkgID,
			Label:     fmt.Sprintf("%s (pkg %s)", pkgDir, pkgName),
			Kind:      "package",
			Language:  "go",
			Subsystem: sub,
		}
	}

	type edgeKey struct {
		from, to, relation string
	}
	edgeMap := make(map[edgeKey]GraphEdge, len(files)*3)
	addEdge := func(from, to, relation, confidence string) {
		if from == "" || to == "" || from == to {
			return
		}
		if _, ok := nodeMap[from]; !ok {
			return
		}
		if _, ok := nodeMap[to]; !ok {
			return
		}
		k := edgeKey{from: from, to: to, relation: relation}
		if existing, exists := edgeMap[k]; exists {
			// Prefer EXTRACTED over INFERRED
			if existing.Confidence == "INFERRED" && confidence == "EXTRACTED" {
				edgeMap[k] = GraphEdge{From: from, To: to, Relation: relation, Confidence: confidence}
			}
			return
		}
		edgeMap[k] = GraphEdge{From: from, To: to, Relation: relation, Confidence: confidence}
	}

	// Pass 2: Create route nodes and package-membership edges.
	routeByNormalizedPath := make(map[string][]string)
	for _, pf := range files {
		if pf.Language == "go" && pf.PackageName != "" {
			pkgID := "pkg:" + pf.PackageDir
			addEdge(pkgID, pf.RelPath, "DEFINES", "EXTRACTED")
		}

		for _, r := range pf.Routes {
			routeID := formatRouteID(r.Method, r.Path)
			label := strings.TrimPrefix(routeID, "route:")
			if _, exists := nodeMap[routeID]; !exists {
				var syms []string
				if r.Handler != "" {
					syms = []string{r.Handler}
				}
				nodeMap[routeID] = GraphNode{
					ID:        routeID,
					Label:     label,
					Kind:      "route",
					Language:  pf.Language,
					File:      pf.RelPath,
					Line:      r.Line,
					Subsystem: pf.Subsystem,
					Symbols:   syms,
				}
			}
			addEdge(pf.RelPath, routeID, "ROUTES_TO", "EXTRACTED")
			if r.Method != "UI" {
				norm := normalizeRouteTemplate(r.Path)
				routeByNormalizedPath[norm] = appendUnique(routeByNormalizedPath[norm], routeID)
			}
		}
	}

	// Discover nested go.mod / go.work modules and tsconfig.json path aliases for accurate import resolution.
	goModules := discoverGoModules(cleanRoot)
	if goModule != "" {
		hasRoot := false
		for _, m := range goModules {
			if m.ModPath == goModule && m.Dir == "." {
				hasRoot = true
				break
			}
		}
		if !hasRoot {
			goModules = append([]goModuleInfo{{ModPath: goModule, Dir: "."}}, goModules...)
		}
	}
	tsConfigs := loadTSConfigs(cleanRoot)

	// Pass 3: Resolve imports, API calls, SQL references, and Markdown cross-references.
	for _, pf := range files {
		switch pf.Language {
		case "go":
			if len(goModules) > 0 {
				for _, imp := range pf.Imports {
					targetDir := resolveGoImportDirMulti(imp, goModules)
					if targetDir == "" || targetDir == pf.PackageDir {
						continue
					}
					pkgID := "pkg:" + targetDir
					if _, exists := nodeMap[pkgID]; exists {
						addEdge(pf.RelPath, pkgID, "IMPORTS", "EXTRACTED")
					}
				}
			}

		case "typescript", "javascript":
			for _, imp := range pf.Imports {
				if target := resolveTSImportWithConfigs(pf.RelPath, imp, fileSet, tsConfigs); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}
			for _, apiURL := range pf.APIURLs {
				norm := normalizeRouteTemplate(apiURL)
				if routes, ok := routeByNormalizedPath[norm]; ok {
					for _, routeID := range routes {
						addEdge(pf.RelPath, routeID, "CALLS", "INFERRED")
					}
					continue
				}
				// Prefix fallback for parameterized API calls like /api/workspaces/{param}/...
				if norm != "/" && norm != "/api" && strings.Count(norm, "/") >= 2 {
					for rNorm, routes := range routeByNormalizedPath {
						if rNorm != "/" && rNorm != "/api" && (strings.HasPrefix(norm, rNorm+"/") || strings.HasPrefix(rNorm, norm+"/")) {
							for _, routeID := range routes {
								addEdge(pf.RelPath, routeID, "REFERENCES", "INFERRED")
							}
						}
					}
				}
			}

		case "python":
			for _, imp := range pf.Imports {
				if target := resolvePythonImport(pf.RelPath, imp, fileSet); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}

		case "rust":
			for _, imp := range pf.Imports {
				if target := resolveRustImport(pf.RelPath, imp, fileSet); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}

		case "sql":
			for _, mention := range pf.Mentions {
				if strings.HasPrefix(mention, "table:") {
					tbl := strings.TrimPrefix(mention, "table:")
					if owner, ok := sqlTableOwners[tbl]; ok && owner != pf.RelPath {
						addEdge(pf.RelPath, owner, "REFERENCES", "EXTRACTED")
					}
				}
			}

		case "markdown":
			for _, link := range pf.DocLinks {
				if target := resolveDocLink(pf.RelPath, link, fileSet); target != "" {
					addEdge(pf.RelPath, target, "DOCUMENTS", "EXTRACTED")
				}
			}
			for _, mention := range pf.Mentions {
				if target := resolveCodeMention(pf.RelPath, mention, fileSet, basenameIndex); target != "" {
					addEdge(pf.RelPath, target, "DOCUMENTS", "INFERRED")
				}
			}
		}
	}

	// Pass 4 (Engine v2): Resolve deep CALLS, INJECTS, USES_TYPE, and TESTS edges.
	resolveCallAndTestEdgesWithContext(files, goModules, tsConfigs, nodeMap, addEdge)

	// Collect edges and compute in/out/total degrees.
	edges := make([]GraphEdge, 0, len(edgeMap))
	for _, e := range edgeMap {
		edges = append(edges, e)
		fromNode := nodeMap[e.From]
		fromNode.OutDegree++
		fromNode.Degree = fromNode.InDegree + fromNode.OutDegree
		nodeMap[e.From] = fromNode

		toNode := nodeMap[e.To]
		toNode.InDegree++
		toNode.Degree = toNode.InDegree + toNode.OutDegree
		nodeMap[e.To] = toNode
	}

	sortGraphEdges(edges)

	nodes := make([]GraphNode, 0, len(nodeMap))
	for _, n := range nodeMap {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Degree != nodes[j].Degree {
			return nodes[i].Degree > nodes[j].Degree
		}
		if nodes[i].InDegree != nodes[j].InDegree {
			return nodes[i].InDegree > nodes[j].InDegree
		}
		return nodes[i].ID < nodes[j].ID
	})

	// Build Subsystems summary.
	subNodes := make(map[string][]GraphNode)
	for _, n := range nodes {
		subNodes[n.Subsystem] = append(subNodes[n.Subsystem], n)
	}
	subEdgeCount := make(map[string]int)
	for _, e := range edges {
		sFrom := nodeMap[e.From].Subsystem
		sTo := nodeMap[e.To].Subsystem
		subEdgeCount[sFrom]++
		if sTo != sFrom {
			subEdgeCount[sTo]++
		}
	}

	subsystems := make([]GraphSubsystem, 0, len(subNodes))
	for name, list := range subNodes {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Degree != list[j].Degree {
				return list[i].Degree > list[j].Degree
			}
			return list[i].ID < list[j].ID
		})
		topLimit := min(5, len(list))
		top := make([]string, 0, topLimit)
		for i := 0; i < topLimit; i++ {
			top = append(top, list[i].ID)
		}
		subsystems = append(subsystems, GraphSubsystem{
			Name:      name,
			NodeCount: len(list),
			EdgeCount: subEdgeCount[name],
			TopNodes:  top,
		})
	}
	sort.Slice(subsystems, func(i, j int) bool {
		if subsystems[i].NodeCount != subsystems[j].NodeCount {
			return subsystems[i].NodeCount > subsystems[j].NodeCount
		}
		if subsystems[i].EdgeCount != subsystems[j].EdgeCount {
			return subsystems[i].EdgeCount > subsystems[j].EdgeCount
		}
		return subsystems[i].Name < subsystems[j].Name
	})

	summary := &CodeGraphSummary{
		RootPath:              cleanRoot,
		GeneratedAt:           time.Now().UTC(),
		FileCount:             len(files),
		NodeCount:             len(nodes),
		EdgeCount:             len(edges),
		SubsystemCount:        len(subsystems),
		Languages:             languages,
		Subsystems:            subsystems,
		GodNodes:              []GraphNode{},
		Nodes:                 nodes,
		Edges:                 edges,
		EstimatedTokenSavings: estimateTokenSavings(len(files)),
	}

	// Engine v2 Phase 1: Iterative PageRank over structural dependency edges.
	ComputePageRank(summary, 20, 0.85)

	// Engine v2 Phase 2: Git Churn & Temporal Co-Change Intelligence.
	prevEdgeCount := len(summary.Edges)
	gitIntel := CollectGitIntel(cleanRoot, 200)
	hotspots, coChanges := ApplyGitIntel(summary, gitIntel)
	buildStats.GitIntelMs = gitIntel.DurationMs
	if len(summary.Edges) != prevEdgeCount {
		recomputeGraphDegrees(summary)
		sortGraphEdges(summary.Edges)
		summary.EdgeCount = len(summary.Edges)
	}

	// Rank top 15 God Nodes using hybrid PageRank + Degree so real architectural hubs rise to the top.
	summary.GodNodes = rankGodNodesHybrid(summary.Nodes, maxGodNodes)

	// Engine v2 Phase 3: Architecture Analytics (Tarjan SCC cycles, coupling, orphans, health score).
	analyticsStart := time.Now()
	summary.Analytics = AnalyzeArchitecture(summary, hotspots, coChanges)
	buildStats.AnalyticsMs = time.Since(analyticsStart).Milliseconds()

	buildStats.DurationMs = time.Since(buildStart).Milliseconds()
	summary.BuildStats = &buildStats
	normalizeGraphSlices(summary)

	return summary, nil
}

func sortGraphEdges(edges []GraphEdge) {
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		return edges[i].Relation < edges[j].Relation
	})
}

func recomputeGraphDegrees(g *CodeGraphSummary) {
	if g == nil {
		return
	}
	idxByID := make(map[string]int, len(g.Nodes))
	for i := range g.Nodes {
		g.Nodes[i].InDegree = 0
		g.Nodes[i].OutDegree = 0
		g.Nodes[i].Degree = 0
		idxByID[g.Nodes[i].ID] = i
	}
	for _, e := range g.Edges {
		if fi, ok := idxByID[e.From]; ok {
			g.Nodes[fi].OutDegree++
			g.Nodes[fi].Degree++
		}
		if ti, ok := idxByID[e.To]; ok {
			g.Nodes[ti].InDegree++
			g.Nodes[ti].Degree++
		}
	}
	sort.Slice(g.Nodes, func(i, j int) bool {
		if g.Nodes[i].Degree != g.Nodes[j].Degree {
			return g.Nodes[i].Degree > g.Nodes[j].Degree
		}
		if g.Nodes[i].InDegree != g.Nodes[j].InDegree {
			return g.Nodes[i].InDegree > g.Nodes[j].InDegree
		}
		return g.Nodes[i].ID < g.Nodes[j].ID
	})
}

func rankGodNodesHybrid(nodes []GraphNode, limit int) []GraphNode {
	if len(nodes) == 0 || limit <= 0 {
		return []GraphNode{}
	}
	maxPR := 0.0
	maxDeg := 0
	connected := make([]GraphNode, 0, len(nodes))
	for _, n := range nodes {
		if n.PageRank > maxPR {
			maxPR = n.PageRank
		}
		if n.Degree > maxDeg {
			maxDeg = n.Degree
		}
		if n.Degree > 0 {
			connected = append(connected, n)
		}
	}
	if len(connected) > 0 {
		scoreOf := func(n GraphNode) float64 {
			var prNorm, degNorm float64
			if maxPR > 0 {
				prNorm = n.PageRank / maxPR
			}
			if maxDeg > 0 {
				degNorm = float64(n.Degree) / float64(maxDeg)
			}
			return 0.55*prNorm + 0.45*degNorm
		}
		sort.Slice(connected, func(i, j int) bool {
			si, sj := scoreOf(connected[i]), scoreOf(connected[j])
			if si != sj {
				return si > sj
			}
			if connected[i].PageRank != connected[j].PageRank {
				return connected[i].PageRank > connected[j].PageRank
			}
			if connected[i].Degree != connected[j].Degree {
				return connected[i].Degree > connected[j].Degree
			}
			return connected[i].ID < connected[j].ID
		})
		if len(connected) > limit {
			connected = connected[:limit]
		}
		return connected
	}

	// Fallback for small/disconnected repos: pick nodes with most symbols.
	fallback := append([]GraphNode(nil), nodes...)
	sort.Slice(fallback, func(i, j int) bool {
		if len(fallback[i].Symbols) != len(fallback[j].Symbols) {
			return len(fallback[i].Symbols) > len(fallback[j].Symbols)
		}
		return fallback[i].ID < fallback[j].ID
	})
	if len(fallback) > limit {
		fallback = fallback[:limit]
	}
	return fallback
}

func formatRouteID(method, routePath string) string {
	m := strings.ToUpper(strings.TrimSpace(method))
	p := strings.TrimSpace(routePath)
	if m != "" {
		return "route:" + m + " " + p
	}
	return "route:" + p
}

var reRouteParam = regexp.MustCompile(`(\{[^}]+\}|:[A-Za-z_][A-Za-z0-9_]*)`)

func normalizeRouteTemplate(p string) string {
	p = strings.TrimSpace(p)
	if idx := strings.IndexByte(p, '?'); idx >= 0 {
		p = p[:idx]
	}
	p = reRouteParam.ReplaceAllString(p, "{param}")
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	return p
}

func estimateTokenSavings(fileCount int) string {
	switch {
	case fileCount < 15:
		return "~4x–8x weniger Such-Tokens (Graph statt Volltext-Grep)"
	case fileCount < 50:
		return "~8x–18x weniger Such-Tokens (Graph statt Volltext-Grep)"
	case fileCount < 200:
		return "~12x–40x weniger Such-Tokens (Graph statt Volltext-Grep)"
	default:
		return "~25x–70x weniger Such-Tokens (Graph statt Volltext-Grep)"
	}
}
