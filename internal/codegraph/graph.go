package codegraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	graphDirName    = ".zenit-graph"
	graphJSONName   = "graph.json"
	graphReportName = "GRAPH_REPORT.md"
	maxGodNodes     = 15
)

// GraphNode represents a code artifact, package, symbol, route, doc, or schema in the repository graph.
type GraphNode struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Kind        string      `json:"kind"` // file, package, symbol, route, doc, schema
	Language    string      `json:"language,omitempty"`
	File        string      `json:"file,omitempty"`
	Line        int         `json:"line,omitempty"`
	Subsystem   string      `json:"subsystem"`
	InDegree    int         `json:"inDegree"`
	OutDegree   int         `json:"outDegree"`
	Degree      int         `json:"degree"`
	PageRank    float64     `json:"pageRank,omitempty"`
	CommitCount int         `json:"commitCount,omitempty"`
	AuthorCount int         `json:"authorCount,omitempty"`
	ByteSize    int         `json:"byteSize,omitempty"`
	Complexity  int         `json:"complexity,omitempty"`
	Symbols     []string    `json:"symbols,omitempty"`
	SymbolDefs  []SymbolDef `json:"symbolDefs,omitempty"`
}

// GraphEdge represents a directed relationship between two GraphNodes.
type GraphEdge struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Relation   string  `json:"relation"`   // IMPORTS, DEFINES, CALLS, ROUTES_TO, DOCUMENTS, REFERENCES, TESTS, INJECTS, USES_TYPE, CO_CHANGES_WITH
	Confidence string  `json:"confidence"` // EXTRACTED, INFERRED
	Weight     float64 `json:"weight,omitempty"`
}

// GraphSubsystem summarizes an architectural cluster/directory in the graph.
type GraphSubsystem struct {
	Name      string   `json:"name"`
	NodeCount int      `json:"nodeCount"`
	EdgeCount int      `json:"edgeCount"`
	TopNodes  []string `json:"topNodes"`
}

// CodeGraphSummary is the complete persisted and API-served Code Knowledge Graph model.
type CodeGraphSummary struct {
	RootPath              string           `json:"rootPath"`
	LayerID               string           `json:"layerId,omitempty"`
	LayerName             string           `json:"layerName,omitempty"`
	GeneratedAt           time.Time        `json:"generatedAt"`
	FileCount             int              `json:"fileCount"`
	NodeCount             int              `json:"nodeCount"`
	EdgeCount             int              `json:"edgeCount"`
	SubsystemCount        int              `json:"subsystemCount"`
	Languages             map[string]int   `json:"languages"`
	Subsystems            []GraphSubsystem `json:"subsystems"`
	GodNodes              []GraphNode      `json:"godNodes"`
	Nodes                 []GraphNode      `json:"nodes"`
	Edges                 []GraphEdge      `json:"edges"`
	ReportPath            string           `json:"reportPath,omitempty"`
	GraphPath             string           `json:"graphPath,omitempty"`
	EstimatedTokenSavings string           `json:"estimatedTokenSavings"`
	BuildStats            *BuildStats      `json:"buildStats,omitempty"`
	Analytics             *GraphAnalytics  `json:"analytics,omitempty"`
}

// GraphQueryResult returns nodes matching a query plus 1-hop neighborhood and a prompt-ready snippet.
type GraphQueryResult struct {
	Query          string      `json:"query"`
	MatchedNodes   []GraphNode `json:"matchedNodes"`
	RelatedEdges   []GraphEdge `json:"relatedEdges"`
	ContextSnippet string      `json:"contextSnippet"`
	// Truncated is set only when the per-query prefix-scan cap skipped search terms.
	Truncated      bool   `json:"truncated,omitempty"`
	TruncationNote string `json:"truncationNote,omitempty"`
}

// GraphPathResult describes the shortest dependency path between two nodes.
type GraphPathResult struct {
	From  string      `json:"from"`
	To    string      `json:"to"`
	Found bool        `json:"found"`
	Hops  int         `json:"hops"`
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNodeExplain provides full incoming/outgoing edge and neighbor context for a single node.
type GraphNodeExplain struct {
	Node      GraphNode   `json:"node"`
	Incoming  []GraphEdge `json:"incoming"`
	Outgoing  []GraphEdge `json:"outgoing"`
	Neighbors []GraphNode `json:"neighbors"`
}

// BuildGraph scans rootPath locally (no LLM or external binaries) and builds a deterministic Code Knowledge Graph.
func BuildGraph(rootPath string) (*CodeGraphSummary, error) {
	g, _, err := buildGraph(rootPath, nil)
	return g, err
}

// buildGraph is BuildGraph with an optional in-memory parse cache (see scanRepositoryIncremental);
// it also returns the refreshed cache.
func buildGraph(rootPath string, memCache *parseCache) (*CodeGraphSummary, *parseCache, error) {
	buildStart := time.Now()
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		abs, err := filepath.Abs(cleanRoot)
		if err == nil {
			cleanRoot = abs
		}
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return nil, nil, config.ErrProtectedPath
	}

	files, goModule, outCache, buildStats, err := scanRepositoryIncremental(cleanRoot, memCache)
	if err != nil {
		return nil, nil, fmt.Errorf("scan repository %s: %w", cleanRoot, err)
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
	var sortedRouteNorms []string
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
					if sortedRouteNorms == nil {
						sortedRouteNorms = slices.Sorted(maps.Keys(routeByNormalizedPath))
					}
					for _, rNorm := range routePrefixMatches(norm, routeByNormalizedPath, sortedRouteNorms) {
						for _, routeID := range routeByNormalizedPath[rNorm] {
							addEdge(pf.RelPath, routeID, "REFERENCES", "INFERRED")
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

	return summary, outCache, nil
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

// WriteArtifacts persists .zenit-graph/graph.json and .zenit-graph/GRAPH_REPORT.md atomically.
func WriteArtifacts(rootPath string, g *CodeGraphSummary) (graphPath, reportPath string, err error) {
	if g == nil {
		return "", "", errors.New("code graph summary is nil")
	}
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" {
		return "", "", errors.New("rootPath must not be empty")
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return "", "", config.ErrProtectedPath
	}

	dir := filepath.Join(cleanRoot, graphDirName)
	if config.IsProtectedPath(dir) {
		return "", "", config.ErrProtectedPath
	}
	if err := mkdirInRepo(cleanRoot, dir); err != nil {
		return "", "", fmt.Errorf("create %s: %w", graphDirName, err)
	}

	graphPath = filepath.Join(dir, graphJSONName)
	reportPath = filepath.Join(dir, graphReportName)
	g.GraphPath = graphPath
	g.ReportPath = reportPath
	normalizeGraphSlices(g)

	rawJSON, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal graph.json: %w", err)
	}
	rawJSON = append(rawJSON, '\n')
	if err := writeFileAtomic(graphPath, rawJSON, 0o644); err != nil {
		return "", "", fmt.Errorf("write graph.json: %w", err)
	}

	reportMD := renderGraphReportMarkdown(g)
	if err := writeFileAtomic(reportPath, []byte(reportMD), 0o644); err != nil {
		return "", "", fmt.Errorf("write GRAPH_REPORT.md: %w", err)
	}

	return graphPath, reportPath, nil
}

// LoadOrBuild loads an existing .zenit-graph/graph.json or builds and writes a fresh graph if missing.
func LoadOrBuild(rootPath string) (*CodeGraphSummary, error) {
	if g, err := loadGraphIfExists(rootPath); err == nil && g != nil {
		return g, nil
	}
	g, err := BuildGraph(rootPath)
	if err != nil {
		return nil, err
	}
	if _, _, err := WriteArtifacts(rootPath, g); err != nil {
		return nil, err
	}
	return g, nil
}

func loadGraphIfExists(rootPath string) (*CodeGraphSummary, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return nil, os.ErrNotExist
	}
	graphPath := filepath.Join(cleanRoot, graphDirName, graphJSONName)
	raw, err := readRegularFile(graphPath, maxGraphStateBytes)
	if err != nil {
		return nil, err
	}
	var g CodeGraphSummary
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	if g.GraphPath == "" {
		g.GraphPath = graphPath
	}
	if g.ReportPath == "" {
		g.ReportPath = filepath.Join(cleanRoot, graphDirName, graphReportName)
	}
	normalizeGraphSlices(&g)
	return &g, nil
}

func normalizeGraphSlices(g *CodeGraphSummary) {
	if g.Languages == nil {
		g.Languages = map[string]int{}
	}
	if g.Subsystems == nil {
		g.Subsystems = []GraphSubsystem{}
	}
	for i := range g.Subsystems {
		if g.Subsystems[i].TopNodes == nil {
			g.Subsystems[i].TopNodes = []string{}
		}
	}
	if g.GodNodes == nil {
		g.GodNodes = []GraphNode{}
	}
	if g.Nodes == nil {
		g.Nodes = []GraphNode{}
	}
	if g.Edges == nil {
		g.Edges = []GraphEdge{}
	}
	if g.Analytics != nil {
		if g.Analytics.Cycles == nil {
			g.Analytics.Cycles = []DependencyCycle{}
		}
		for i := range g.Analytics.Cycles {
			if g.Analytics.Cycles[i].Nodes == nil {
				g.Analytics.Cycles[i].Nodes = []string{}
			}
		}
		if g.Analytics.Subsystems == nil {
			g.Analytics.Subsystems = []SubsystemMetric{}
		}
		if g.Analytics.Orphans == nil {
			g.Analytics.Orphans = []OrphanCandidate{}
		}
		if g.Analytics.TopPageRank == nil {
			g.Analytics.TopPageRank = []GraphNode{}
		}
		if g.Analytics.Hotspots == nil {
			g.Analytics.Hotspots = []GitHotspot{}
		}
		if g.Analytics.CoChanges == nil {
			g.Analytics.CoChanges = []CoChangePair{}
		}
		if g.Analytics.Findings == nil {
			g.Analytics.Findings = []ArchitectureFinding{}
		}
	}
}

// Query searches the graph using BM25 + camelCase/snake_case + PageRank ranking via GraphIndex,
// expands 1-hop neighbors in O(1) per node via adjacency lists, and builds a compact prompt-ready ContextSnippet.
func Query(g *CodeGraphSummary, query string, maxNodes int) GraphQueryResult {
	res := GraphQueryResult{
		Query:        strings.TrimSpace(query),
		MatchedNodes: []GraphNode{},
		RelatedEdges: []GraphEdge{},
	}
	if g == nil || len(g.Nodes) == 0 {
		return res
	}
	if maxNodes <= 0 {
		maxNodes = 20
	}

	idx := BuildIndex(g)

	var directNodes []GraphNode
	if res.Query == "" {
		// Empty query: return top GodNodes (or PageRank hubs if GodNodes is empty)
		if len(g.GodNodes) > 0 {
			directNodes = append(directNodes, g.GodNodes...)
		} else {
			for _, hit := range idx.SearchBM25("", maxNodes) {
				directNodes = append(directNodes, hit.Node)
			}
		}
	} else {
		hits, skippedPrefix := idx.searchBM25(res.Query, maxNodes+1)
		if skippedPrefix > 0 {
			res.Truncated = true
			res.TruncationNote = fmt.Sprintf("Präfix-Suche für %d Suchbegriffe übersprungen (Limit %d pro Anfrage); Treffer können fehlen.", skippedPrefix, bm25MaxPrefixScans)
		}
		directNodes = make([]GraphNode, 0, len(hits))
		for _, h := range hits {
			directNodes = append(directNodes, h.Node)
		}
	}

	selected := make(map[string]GraphNode, maxNodes)
	selectedOrder := make([]string, 0, maxNodes)

	// Keep space for 1-hop expansion when direct matches are fewer than maxNodes,
	// or reserve up to ~40% of slots for neighbors when direct matches overflow maxNodes.
	directCap := maxNodes
	if len(directNodes) > maxNodes && maxNodes >= 5 {
		directCap = max(3, (maxNodes*6)/10)
	}
	directSet := make(map[string]bool, directCap)
	for i := 0; i < len(directNodes) && len(selectedOrder) < directCap; i++ {
		n := directNodes[i]
		if _, exists := selected[n.ID]; exists {
			continue
		}
		selected[n.ID] = n
		selectedOrder = append(selectedOrder, n.ID)
		directSet[n.ID] = true
	}

	// Expand 1-hop neighbors of direct matches in O(1) per node via idx.Outgoing / idx.Incoming.
	if len(selectedOrder) < maxNodes && len(directSet) > 0 {
		neighborScores := make(map[string]float64)
		for id := range directSet {
			for _, e := range idx.Outgoing(id) {
				if _, exists := selected[e.To]; !exists {
					if n, ok := idx.Node(e.To); ok {
						neighborScores[e.To] += 10.0 + float64(n.Degree) + n.PageRank*100.0
					}
				}
			}
			for _, e := range idx.Incoming(id) {
				if _, exists := selected[e.From]; !exists {
					if n, ok := idx.Node(e.From); ok {
						neighborScores[e.From] += 10.0 + float64(n.Degree) + n.PageRank*100.0
					}
				}
			}
		}
		type nCand struct {
			id    string
			score float64
		}
		cands := make([]nCand, 0, len(neighborScores))
		for id, sc := range neighborScores {
			if _, exists := selected[id]; !exists {
				cands = append(cands, nCand{id: id, score: sc})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].score != cands[j].score {
				return cands[i].score > cands[j].score
			}
			return cands[i].id < cands[j].id
		})
		for _, c := range cands {
			if len(selectedOrder) >= maxNodes {
				break
			}
			if n, ok := idx.Node(c.id); ok {
				selected[c.id] = n
				selectedOrder = append(selectedOrder, c.id)
			}
		}
	}

	// If slots remain and direct matches exceeded directCap, top up with remaining direct hits.
	for i := directCap; i < len(directNodes) && len(selectedOrder) < maxNodes; i++ {
		n := directNodes[i]
		if _, exists := selected[n.ID]; exists {
			continue
		}
		selected[n.ID] = n
		selectedOrder = append(selectedOrder, n.ID)
	}

	matched := make([]GraphNode, 0, len(selectedOrder))
	for _, id := range selectedOrder {
		matched = append(matched, selected[id])
	}

	type relKey struct {
		from, to, relation string
	}
	seenRel := make(map[relKey]bool)
	related := make([]GraphEdge, 0)
	for _, id := range selectedOrder {
		for _, e := range idx.Outgoing(id) {
			if _, okTo := selected[e.To]; okTo {
				k := relKey{from: e.From, to: e.To, relation: e.Relation}
				if !seenRel[k] {
					seenRel[k] = true
					related = append(related, e)
				}
			}
		}
	}
	sortGraphEdges(related)

	res.MatchedNodes = matched
	res.RelatedEdges = related
	res.ContextSnippet = formatQuerySnippet(res.Query, matched, related)
	if res.Truncated {
		res.ContextSnippet += "\n" + res.TruncationNote
	}
	return res
}

// TracePath resolves fromQuery and toQuery to nodes in g and runs directed (falling back to undirected) BFS
// to return the shortest dependency path between them.
func TracePath(g *CodeGraphSummary, fromQuery, toQuery string) GraphPathResult {
	return BuildIndex(g).ShortestPath(fromQuery, toQuery)
}

// Explain resolves a node by ID or best match and returns its incoming/outgoing edges and neighbors in O(1).
func Explain(g *CodeGraphSummary, nodeQuery string) (GraphNodeExplain, bool) {
	if g == nil || strings.TrimSpace(nodeQuery) == "" || len(g.Nodes) == 0 {
		return GraphNodeExplain{}, false
	}
	idx := BuildIndex(g)
	target, ok := idx.resolveNode(nodeQuery)
	if !ok {
		return GraphNodeExplain{}, false
	}

	return GraphNodeExplain{
		Node:      target,
		Incoming:  idx.Incoming(target.ID),
		Outgoing:  idx.Outgoing(target.ID),
		Neighbors: idx.Neighbors(target.ID),
	}, true
}

// RenderPromptGraphBlock builds a compact Markdown architecture block (bounded by maxChars) from an existing
// .zenit-graph/graph.json. Returns "" immediately if no graph has been built yet (zero latency penalty).
func RenderPromptGraphBlock(rootPath, query string, maxChars int) string {
	g, err := loadGraphIfExists(rootPath)
	if err != nil || g == nil || g.NodeCount == 0 {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 2000
	}

	var sb strings.Builder
	sb.WriteString("## Code Knowledge Graph (lokaler Architektur-Index)\n")
	if g.Analytics != nil && g.Analytics.HealthGrade != "" {
		sb.WriteString(fmt.Sprintf("- Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme | Architektur-Note: **%s** (%d/100) (%s)\n",
			g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount,
			g.Analytics.HealthGrade, g.Analytics.HealthScore, g.EstimatedTokenSavings))
	} else {
		sb.WriteString(fmt.Sprintf("- Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme (%s)\n",
			g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount, g.EstimatedTokenSavings))
	}
	sb.WriteString("- Vollbericht: `.zenit-graph/GRAPH_REPORT.md` (zuerst konsultieren statt Blind-Grep)\n")

	hubs := g.GodNodes
	if g.Analytics != nil && len(g.Analytics.TopPageRank) > 0 {
		hubs = g.Analytics.TopPageRank
	}
	if len(hubs) > 0 {
		sb.WriteString("\n### Zentrale Architektur-Hubs (PageRank)\n")
		limit := min(5, len(hubs))
		for i := 0; i < limit; i++ {
			n := hubs[i]
			syms := formatTopSymbols(n.Symbols, 3)
			meta := fmt.Sprintf("%s, deg=%d", n.Subsystem, n.Degree)
			if n.PageRank > 0 {
				meta = fmt.Sprintf("%s, pr=%.4f, deg=%d", n.Subsystem, n.PageRank, n.Degree)
			}
			if syms != "" {
				sb.WriteString(fmt.Sprintf("- `%s` [%s] — %s\n", n.ID, meta, syms))
			} else {
				sb.WriteString(fmt.Sprintf("- `%s` [%s]\n", n.ID, meta))
			}
		}
	}

	if q := strings.TrimSpace(query); q != "" {
		pack := PackContext(g, rootPath, ContextPackRequest{
			Task:            q,
			MaxTokens:       max(300, maxChars/4),
			MaxFiles:        8,
			IncludeSnippets: false,
			IncludeTests:    true,
		})
		if len(pack.Files) > 0 {
			sb.WriteString("\n### Relevante Dateien zur Aufgabe\n")
			for _, f := range pack.Files {
				syms := formatTopSymbols(f.Symbols, 4)
				if syms != "" {
					sb.WriteString(fmt.Sprintf("- `%s` [%s | %s] — %s\n", f.File, f.Subsystem, f.Reason, syms))
				} else {
					sb.WriteString(fmt.Sprintf("- `%s` [%s | %s]\n", f.File, f.Subsystem, f.Reason))
				}
			}
			if len(pack.RelatedRoutes) > 0 {
				limit := min(6, len(pack.RelatedRoutes))
				sb.WriteString("- **Verwandte Routen:** `" + strings.Join(pack.RelatedRoutes[:limit], "`, `") + "`\n")
			}
			if len(pack.RelatedTests) > 0 {
				limit := min(6, len(pack.RelatedTests))
				sb.WriteString("- **Verwandte Tests:** `" + strings.Join(pack.RelatedTests[:limit], "`, `") + "`\n")
			}
			if len(pack.CoChangeWarnings) > 0 {
				limit := min(4, len(pack.CoChangeWarnings))
				sb.WriteString("- **Co-Change-Warnungen:** " + strings.Join(pack.CoChangeWarnings[:limit], "; ") + "\n")
			}
		} else {
			qr := Query(g, q, 8)
			if len(qr.MatchedNodes) > 0 {
				sb.WriteString("\n### Relevanter Subgraph zur Aufgabe\n")
				for _, n := range qr.MatchedNodes {
					syms := formatTopSymbols(n.Symbols, 4)
					if syms != "" {
						sb.WriteString(fmt.Sprintf("- `%s` (%s, %s): %s\n", n.ID, n.Kind, n.Subsystem, syms))
					} else {
						sb.WriteString(fmt.Sprintf("- `%s` (%s, %s)\n", n.ID, n.Kind, n.Subsystem))
					}
				}
				if len(qr.RelatedEdges) > 0 {
					sb.WriteString("Verbindungen:\n")
					edgeLimit := min(10, len(qr.RelatedEdges))
					for i := 0; i < edgeLimit; i++ {
						e := qr.RelatedEdges[i]
						sb.WriteString(fmt.Sprintf("- `%s` --%s--> `%s`\n", e.From, e.Relation, e.To))
					}
				}
			}
		}
	} else if len(g.Subsystems) > 0 {
		sb.WriteString("\n### Subsysteme\n")
		subLimit := min(8, len(g.Subsystems))
		for i := 0; i < subLimit; i++ {
			s := g.Subsystems[i]
			sb.WriteString(fmt.Sprintf("- `%s` (%d Knoten, %d Kanten)\n", s.Name, s.NodeCount, s.EdgeCount))
		}
	}

	return truncateUTF8(strings.TrimSpace(sb.String()), maxChars)
}

// --- Internal helpers ---

func resolveNode(g *CodeGraphSummary, query string) (GraphNode, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return GraphNode{}, false
	}
	qLower := strings.ToLower(q)

	// 1. Exact ID match
	for _, n := range g.Nodes {
		if n.ID == q {
			return n, true
		}
	}
	for _, n := range g.Nodes {
		if strings.ToLower(n.ID) == qLower {
			return n, true
		}
	}
	// 2. Exact File or Label match
	for _, n := range g.Nodes {
		if strings.ToLower(n.File) == qLower || strings.ToLower(n.Label) == qLower {
			return n, true
		}
	}
	// 3. Suffix match on ID or File
	var best GraphNode
	bestScore := -1
	tokens := tokenizeQuery(qLower)
	for _, n := range g.Nodes {
		idLower := strings.ToLower(n.ID)
		fileLower := strings.ToLower(n.File)
		score := 0
		if strings.HasSuffix(idLower, "/"+qLower) || strings.HasSuffix(fileLower, "/"+qLower) {
			score += 90
		} else if strings.Contains(idLower, qLower) {
			score += 70
		} else if strings.Contains(strings.ToLower(n.Label), qLower) {
			score += 65
		} else {
			score += scoreNodeMatch(n, qLower, tokens)
		}
		if score > 0 {
			// Prefer higher score, then higher degree, then shorter ID
			if score > bestScore ||
				(score == bestScore && n.Degree > best.Degree) ||
				(score == bestScore && n.Degree == best.Degree && len(n.ID) < len(best.ID)) {
				best = n
				bestScore = score
			}
		}
	}
	if bestScore > 0 {
		return best, true
	}
	return GraphNode{}, false
}

var reQuerySplit = regexp.MustCompile(`[\s,;:()\[\]{}<>"'` + "`" + `|]+`)

func tokenizeQuery(qLower string) []string {
	if qLower == "" {
		return nil
	}
	raw := reQuerySplit.Split(qLower, -1)
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		tok = strings.TrimSpace(tok)
		if len(tok) < 2 && len(raw) > 1 {
			continue
		}
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

func scoreNodeMatch(n GraphNode, qLower string, tokens []string) int {
	idLower := strings.ToLower(n.ID)
	labelLower := strings.ToLower(n.Label)
	fileLower := strings.ToLower(n.File)
	subLower := strings.ToLower(n.Subsystem)

	score := 0
	if idLower == qLower || labelLower == qLower {
		score += 120
	} else {
		if strings.Contains(idLower, qLower) {
			score += 55
		}
		if strings.Contains(labelLower, qLower) {
			score += 50
		}
		if fileLower != "" && strings.Contains(fileLower, qLower) {
			score += 45
		}
		if strings.Contains(subLower, qLower) {
			score += 35
		}
	}

	for _, sym := range n.Symbols {
		symLower := strings.ToLower(sym)
		if symLower == qLower {
			score += 100
		} else if strings.Contains(symLower, qLower) {
			score += 45
		}
	}

	matchedTokens := 0
	for _, tok := range tokens {
		tokHit := false
		if strings.Contains(idLower, tok) {
			score += 18
			tokHit = true
		}
		if strings.Contains(labelLower, tok) {
			score += 16
			tokHit = true
		}
		if fileLower != "" && strings.Contains(fileLower, tok) {
			score += 12
			tokHit = true
		}
		if strings.Contains(subLower, tok) {
			score += 10
			tokHit = true
		}
		for _, sym := range n.Symbols {
			symLower := strings.ToLower(sym)
			if symLower == tok {
				score += 28
				tokHit = true
				break
			}
			if strings.Contains(symLower, tok) {
				score += 14
				tokHit = true
				break
			}
		}
		if tokHit {
			matchedTokens++
		}
	}

	if matchedTokens > 1 {
		score += matchedTokens * 12
	}
	if score > 0 && n.Degree > 0 {
		score += min(15, n.Degree)
	}
	return score
}

func formatQuerySnippet(query string, nodes []GraphNode, edges []GraphEdge) string {
	if len(nodes) == 0 {
		return ""
	}
	var sb strings.Builder
	if query != "" {
		sb.WriteString(fmt.Sprintf("Graph-Query `%s` (%d Knoten, %d Kanten):\n", query, len(nodes), len(edges)))
	} else {
		sb.WriteString(fmt.Sprintf("Graph-Übersicht (%d Knoten, %d Kanten):\n", len(nodes), len(edges)))
	}
	for _, n := range nodes {
		syms := formatTopSymbols(n.Symbols, 5)
		if syms != "" {
			sb.WriteString(fmt.Sprintf("- `%s` [%s | %s | deg=%d] Symbole: %s\n", n.ID, n.Kind, n.Subsystem, n.Degree, syms))
		} else {
			sb.WriteString(fmt.Sprintf("- `%s` [%s | %s | deg=%d]\n", n.ID, n.Kind, n.Subsystem, n.Degree))
		}
	}
	if len(edges) > 0 {
		sb.WriteString("Kanten:\n")
		limit := min(20, len(edges))
		for i := 0; i < limit; i++ {
			e := edges[i]
			sb.WriteString(fmt.Sprintf("- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To))
		}
	}
	return strings.TrimSpace(sb.String())
}

func renderGraphReportMarkdown(g *CodeGraphSummary) string {
	var sb strings.Builder
	sb.WriteString("# Code Knowledge Graph Report (Zenit Ops)\n\n")
	sb.WriteString("> **Anleitung für AI-Coding-Agents:** Konsultiere diesen Architektur-Graph (`GRAPH_REPORT.md` / `graph.json`) **vor** breitflächigem Volltext-Grep. Nutze God Nodes, Subsysteme und Kanten, um gezielt nur die wirklich relevanten Dateien zu lesen.\n\n")
	sb.WriteString("## Übersicht\n")
	sb.WriteString(fmt.Sprintf("- **Repository:** `%s`\n", g.RootPath))
	sb.WriteString(fmt.Sprintf("- **Generiert am:** `%s`\n", g.GeneratedAt.UTC().Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("- **Dateien gescannt:** %d\n", g.FileCount))
	sb.WriteString(fmt.Sprintf("- **Knoten:** %d | **Kanten:** %d | **Subsysteme:** %d\n", g.NodeCount, g.EdgeCount, g.SubsystemCount))
	sb.WriteString(fmt.Sprintf("- **Geschätzte Token-Ersparnis:** %s\n", g.EstimatedTokenSavings))

	if g.BuildStats != nil || g.Analytics != nil {
		sb.WriteString("\n## Engine v2 Metriken\n")
		if g.BuildStats != nil {
			incLabel := "nein"
			if g.BuildStats.Incremental {
				incLabel = "ja"
			}
			version := g.BuildStats.EngineVersion
			if version == "" {
				version = "v2.0"
			}
			sb.WriteString(fmt.Sprintf("- **Engine:** `%s` | **Build-Zeit:** %d ms (Inkrementell: %s, Cache-Hit-Rate: %d%%, Worker: %d)\n",
				version, g.BuildStats.DurationMs, incLabel, g.BuildStats.CacheHitRate, g.BuildStats.WorkersUsed))
			if g.BuildStats.GitIntelMs > 0 || g.BuildStats.AnalyticsMs > 0 {
				sb.WriteString(fmt.Sprintf("- **Phasen-Timing:** Git-Intel %d ms | Analytics %d ms\n",
					g.BuildStats.GitIntelMs, g.BuildStats.AnalyticsMs))
			}
		}
		if g.Analytics != nil {
			sb.WriteString(fmt.Sprintf("- **Architektur-Note:** **%s** (%d/100) | **Zyklen:** %d | **Test-Abdeckung (Graph):** %.1f%%\n",
				g.Analytics.HealthGrade, g.Analytics.HealthScore, g.Analytics.CycleCount, g.Analytics.TestCoverageHint))
		}
	}

	if len(g.Languages) > 0 {
		sb.WriteString("\n## Sprachen\n")
		langs := make([]string, 0, len(g.Languages))
		for l := range g.Languages {
			langs = append(langs, l)
		}
		sort.Slice(langs, func(i, j int) bool {
			if g.Languages[langs[i]] != g.Languages[langs[j]] {
				return g.Languages[langs[i]] > g.Languages[langs[j]]
			}
			return langs[i] < langs[j]
		})
		for _, l := range langs {
			sb.WriteString(fmt.Sprintf("- **%s:** %d Dateien\n", l, g.Languages[l]))
		}
	}

	if len(g.Subsystems) > 0 {
		sb.WriteString("\n## Subsysteme\n")
		sb.WriteString("| Subsystem | Knoten | Kanten | Zentrale Knoten |\n")
		sb.WriteString("|---|---:|---:|---|\n")
		for _, s := range g.Subsystems {
			tops := make([]string, 0, min(3, len(s.TopNodes)))
			for i := 0; i < min(3, len(s.TopNodes)); i++ {
				tops = append(tops, "`"+s.TopNodes[i]+"`")
			}
			sb.WriteString(fmt.Sprintf("| `%s` | %d | %d | %s |\n", s.Name, s.NodeCount, s.EdgeCount, strings.Join(tops, ", ")))
		}
	}

	if len(g.GodNodes) > 0 {
		sb.WriteString("\n## God Nodes (Zentrale Architektur-Hubs)\n")
		for i, n := range g.GodNodes {
			syms := formatTopSymbols(n.Symbols, 6)
			prPart := ""
			if n.PageRank > 0 {
				prPart = fmt.Sprintf(", pr=%.4f", n.PageRank)
			}
			if syms != "" {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d%s) — Symbole: %s\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, prPart, syms))
			} else {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d%s)\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, prPart))
			}
		}
	}

	if g.Analytics != nil {
		if len(g.Analytics.Cycles) > 0 {
			sb.WriteString("\n## Zirkuläre Abhängigkeiten (Tarjan SCC)\n")
			limit := min(15, len(g.Analytics.Cycles))
			for i := 0; i < limit; i++ {
				c := g.Analytics.Cycles[i]
				sb.WriteString(fmt.Sprintf("- **[%s]** `%s` (%d Knoten): %s\n",
					strings.ToUpper(c.Severity), c.ID, c.Length, c.Summary))
			}
		}

		if len(g.Analytics.Hotspots) > 0 {
			sb.WriteString("\n## Git-Churn × PageRank Danger-Hotspots\n")
			sb.WriteString("| Datei | Risiko | Score | Commits | Autoren | PageRank | Degree |\n")
			sb.WriteString("|---|---|---:|---:|---:|---:|---:|\n")
			limit := min(15, len(g.Analytics.Hotspots))
			for i := 0; i < limit; i++ {
				h := g.Analytics.Hotspots[i]
				sb.WriteString(fmt.Sprintf("| `%s` | %s | %.1f | %d | %d | %.4f | %d |\n",
					h.File, strings.ToUpper(h.RiskLevel), h.HotspotScore, h.CommitCount, h.AuthorCount, h.PageRank, h.Degree))
			}
		}

		if len(g.Analytics.CoChanges) > 0 {
			sb.WriteString("\n## Temporale Kopplungen (`CO_CHANGES_WITH`)\n")
			limit := min(15, len(g.Analytics.CoChanges))
			for i := 0; i < limit; i++ {
				cc := g.Analytics.CoChanges[i]
				codeEdge := "nein"
				if cc.HasCodeEdge {
					codeEdge = "ja"
				}
				sb.WriteString(fmt.Sprintf("- `%s` ↔ `%s` (%d Co-Commits, Konfidenz %.0f%%, direkte Code-Kante: %s)\n",
					cc.FileA, cc.FileB, cc.CoCommits, cc.Confidence*100, codeEdge))
			}
		}

		if len(g.Analytics.Findings) > 0 || len(g.Analytics.Orphans) > 0 {
			sb.WriteString("\n## Architektur-Hinweise & Orphans\n")
			findingLimit := min(15, len(g.Analytics.Findings))
			for i := 0; i < findingLimit; i++ {
				f := g.Analytics.Findings[i]
				sb.WriteString(fmt.Sprintf("- **[%s]** (`%s`) %s — %s\n",
					strings.ToUpper(f.Severity), f.Category, f.Title, f.Detail))
			}
			if len(g.Analytics.Orphans) > 0 {
				sb.WriteString(fmt.Sprintf("\n### Potenzielle Orphans (%d)\n", len(g.Analytics.Orphans)))
				orphanLimit := min(15, len(g.Analytics.Orphans))
				for i := 0; i < orphanLimit; i++ {
					o := g.Analytics.Orphans[i]
					sb.WriteString(fmt.Sprintf("- `%s` (`%s`, out=%d) — %s\n",
						o.File, o.Subsystem, o.OutDegree, o.Reason))
				}
			}
		}
	}

	var routes []GraphNode
	for _, n := range g.Nodes {
		if n.Kind == "route" {
			routes = append(routes, n)
		}
	}
	if len(routes) > 0 {
		sort.Slice(routes, func(i, j int) bool { return routes[i].Label < routes[j].Label })
		sb.WriteString("\n## API- & Route-Entrypoints\n")
		limit := min(60, len(routes))
		for i := 0; i < limit; i++ {
			r := routes[i]
			loc := r.File
			if r.Line > 0 {
				loc = fmt.Sprintf("%s:%d", r.File, r.Line)
			}
			sb.WriteString(fmt.Sprintf("- `%s` → `%s`\n", r.Label, loc))
		}
	}

	if len(g.Edges) > 0 {
		sb.WriteString("\n## Wichtige Beziehungen (Auszug)\n")
		printed := 0
		for _, e := range g.Edges {
			if e.Relation == "DEFINES" {
				continue
			}
			sb.WriteString(fmt.Sprintf("- `%s` --**%s** (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To))
			printed++
			if printed >= 50 {
				break
			}
		}
		if printed == 0 {
			limit := min(30, len(g.Edges))
			for i := 0; i < limit; i++ {
				e := g.Edges[i]
				sb.WriteString(fmt.Sprintf("- `%s` --**%s** (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To))
			}
		}
	}

	return sb.String()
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

// maxRouteFallbackMatches bounds the routes linked to one API URL by prefix: a generated spec
// with tens of thousands of routes under one prefix would otherwise add an edge per route per call.
const maxRouteFallbackMatches = 64

// routePrefixMatches returns the route templates (keys of byNorm, excluding "/" and "/api") that are
// a path prefix of norm or have norm as a path prefix. sortedNorms holds the sorted keys of byNorm.
func routePrefixMatches[V any](norm string, byNorm map[string]V, sortedNorms []string) []string {
	var out []string
	for i := strings.LastIndexByte(norm, '/'); i > 0; i = strings.LastIndexByte(norm[:i], '/') {
		if p := norm[:i]; p != "/api" {
			if _, ok := byNorm[p]; ok {
				out = append(out, p)
			}
		}
	}
	prefix := norm + "/"
	for j := sort.SearchStrings(sortedNorms, prefix); j < len(sortedNorms) && strings.HasPrefix(sortedNorms[j], prefix) && len(out) < maxRouteFallbackMatches; j++ {
		out = append(out, sortedNorms[j])
	}
	return out
}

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

type tsPathMapping struct {
	prefix  string
	suffix  string
	hasWild bool
	targets []string // repo-relative slash patterns (may contain '*')
}

type tsConfigInfo struct {
	ConfigDir string // "." for root, or slash-separated relative dir like "frontend"
	BaseDir   string // resolved baseUrl relative to repo root
	HasBase   bool
	Mappings  []tsPathMapping
}

type rawTSConfigJSON struct {
	Extends         string `json:"extends"`
	CompilerOptions struct {
		BaseURL string              `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func stripJSONC(raw []byte) []byte {
	// Pass 1: strip // and /* */ comments while respecting double-quoted JSON strings.
	noComments := make([]byte, 0, len(raw))
	inStr := false
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inStr {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '/' {
			i += 2
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			if i < len(raw) {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			i += 2
			for i+1 < len(raw) && !(raw[i] == '*' && raw[i+1] == '/') {
				i++
			}
			i++ // skip '/'
			continue
		}
		noComments = append(noComments, c)
	}

	// Pass 2: strip trailing commas before '}' or ']' outside strings.
	out := make([]byte, 0, len(noComments))
	inStr = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inStr {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func loadTSConfigs(rootPath string) []tsConfigInfo {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return nil
	}

	ignores := loadIgnoreMatcher(cleanRoot)
	byDir := make(map[string]*tsConfigInfo)

	mergeConfig := func(fullPath, configRelDir string) {
		baseURL, hasBase, paths := parseTSConfigRecursive(cleanRoot, fullPath, 0, map[string]bool{})
		if !hasBase && len(paths) == 0 {
			return
		}
		if configRelDir == "" {
			configRelDir = "."
		}
		resolvedBase := configRelDir
		if hasBase && strings.TrimSpace(baseURL) != "" {
			b := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(baseURL)), "./")
			if configRelDir == "." {
				resolvedBase = path.Clean(b)
			} else {
				resolvedBase = path.Clean(path.Join(configRelDir, b))
			}
			if resolvedBase == "" {
				resolvedBase = "."
			}
		}

		info, exists := byDir[configRelDir]
		if !exists {
			info = &tsConfigInfo{
				ConfigDir: configRelDir,
				BaseDir:   resolvedBase,
				HasBase:   hasBase,
			}
			byDir[configRelDir] = info
		} else if hasBase && !info.HasBase {
			info.BaseDir = resolvedBase
			info.HasBase = true
		}

		for alias, rawTargets := range paths {
			alias = strings.TrimSpace(alias)
			if alias == "" || len(rawTargets) == 0 {
				continue
			}
			m := tsPathMapping{}
			if star := strings.IndexByte(alias, '*'); star >= 0 {
				m.hasWild = true
				m.prefix = alias[:star]
				m.suffix = alias[star+1:]
			} else {
				m.prefix = alias
			}
			for _, t := range rawTargets {
				t = strings.TrimSpace(filepath.ToSlash(t))
				if t == "" {
					continue
				}
				// Resolve target relative to BaseDir (or ConfigDir if baseUrl not set).
				anchor := resolvedBase
				if anchor == "" {
					anchor = configRelDir
				}
				var fullTarget string
				if anchor == "." {
					fullTarget = strings.TrimPrefix(path.Clean(t), "./")
				} else {
					fullTarget = strings.TrimPrefix(path.Clean(path.Join(anchor, t)), "./")
				}
				if fullTarget != "" && !strings.HasPrefix(fullTarget, "..") {
					m.targets = append(m.targets, fullTarget)
				}
			}
			if len(m.targets) > 0 {
				info.Mappings = append(info.Mappings, m)
			}
		}
	}

	_ = filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || fullPath == cleanRoot {
			return nil
		}
		rel, relErr := filepath.Rel(cleanRoot, fullPath)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if defaultSkipDirs[name] || defaultSkipDirs[lowerName] || ignores.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}
		switch lowerName {
		case "tsconfig.json", "tsconfig.base.json", "tsconfig.app.json", "jsconfig.json":
			mergeConfig(fullPath, path.Dir(relSlash))
		}
		return nil
	})

	configs := make([]tsConfigInfo, 0, len(byDir))
	for _, cfg := range byDir {
		// Sort mappings by specificity: exact matches & longest prefixes first.
		sort.Slice(cfg.Mappings, func(i, j int) bool {
			if cfg.Mappings[i].hasWild != cfg.Mappings[j].hasWild {
				return !cfg.Mappings[i].hasWild
			}
			if len(cfg.Mappings[i].prefix) != len(cfg.Mappings[j].prefix) {
				return len(cfg.Mappings[i].prefix) > len(cfg.Mappings[j].prefix)
			}
			return cfg.Mappings[i].prefix < cfg.Mappings[j].prefix
		})
		configs = append(configs, *cfg)
	}
	// Sort configs by deepest directory first so nested frontend/tsconfig.json wins over root tsconfig.json.
	sort.Slice(configs, func(i, j int) bool {
		if configs[i].ConfigDir == "." && configs[j].ConfigDir != "." {
			return false
		}
		if configs[i].ConfigDir != "." && configs[j].ConfigDir == "." {
			return true
		}
		if len(configs[i].ConfigDir) != len(configs[j].ConfigDir) {
			return len(configs[i].ConfigDir) > len(configs[j].ConfigDir)
		}
		return configs[i].ConfigDir < configs[j].ConfigDir
	})
	return configs
}

func parseTSConfigRecursive(cleanRoot, cfgPath string, depth int, visited map[string]bool) (baseURL string, hasBase bool, paths map[string][]string) {
	if depth > 6 {
		return "", false, nil
	}
	absCfg := filepath.Clean(cfgPath)
	if visited[absCfg] || isProtectedCodegraphPath(absCfg) {
		return "", false, nil
	}
	visited[absCfg] = true

	raw, err := readRegularFile(absCfg, maxFileBytes)
	if err != nil || len(raw) == 0 {
		return "", false, nil
	}
	var parsed rawTSConfigJSON
	if err := json.Unmarshal(stripJSONC(raw), &parsed); err != nil {
		return "", false, nil
	}

	paths = make(map[string][]string)
	if ext := strings.TrimSpace(parsed.Extends); ext != "" && (strings.HasPrefix(ext, "./") || strings.HasPrefix(ext, "../")) {
		parentPath := filepath.Clean(filepath.Join(filepath.Dir(absCfg), filepath.FromSlash(ext)))
		if !strings.HasSuffix(strings.ToLower(parentPath), ".json") {
			parentPath += ".json"
		}
		if rel, relErr := filepath.Rel(cleanRoot, parentPath); relErr == nil && !strings.HasPrefix(rel, "..") {
			pBase, pHasBase, pPaths := parseTSConfigRecursive(cleanRoot, parentPath, depth+1, visited)
			if pHasBase {
				// Adjust inherited baseUrl relative to child config dir if needed
				baseURL = pBase
				hasBase = true
			}
			for k, v := range pPaths {
				paths[k] = append([]string(nil), v...)
			}
		}
	}

	if strings.TrimSpace(parsed.CompilerOptions.BaseURL) != "" {
		baseURL = strings.TrimSpace(parsed.CompilerOptions.BaseURL)
		hasBase = true
	}
	for k, v := range parsed.CompilerOptions.Paths {
		paths[k] = append([]string(nil), v...)
	}
	return baseURL, hasBase, paths
}

func probeTSFileCandidates(joined string, fileSet map[string]*parsedFile) string {
	joined = strings.TrimPrefix(path.Clean(joined), "./")
	if joined == "" || joined == "." || strings.HasPrefix(joined, "..") {
		return ""
	}
	candidates := []string{joined}
	// Handle ESM TS imports ending in .js/.mjs referring to .ts/.tsx
	if strings.HasSuffix(joined, ".js") {
		stem := strings.TrimSuffix(joined, ".js")
		candidates = append(candidates, stem+".ts", stem+".tsx")
	} else if strings.HasSuffix(joined, ".mjs") {
		stem := strings.TrimSuffix(joined, ".mjs")
		candidates = append(candidates, stem+".ts", stem+".tsx")
	}
	exts := []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}
	for _, ext := range exts {
		candidates = append(candidates, joined+ext)
	}
	for _, idx := range []string{"/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs"} {
		candidates = append(candidates, joined+idx)
	}
	for _, c := range candidates {
		c = strings.TrimPrefix(c, "./")
		if _, ok := fileSet[c]; ok {
			return c
		}
	}
	return ""
}

func resolveTSImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	return resolveTSImportWithConfigs(fromRel, spec, fileSet, nil)
}

func resolveTSImportWithConfigs(fromRel, spec string, fileSet map[string]*parsedFile, tsConfigs []tsConfigInfo) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	// 1. Standard relative imports (./ and ../)
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		baseDir := path.Dir(fromRel)
		joined := path.Clean(path.Join(baseDir, spec))
		if target := probeTSFileCandidates(joined, fileSet); target != "" && target != fromRel {
			return target
		}
		return ""
	}

	// 2. tsconfig.json / jsconfig.json compilerOptions.paths & baseUrl resolution
	if len(tsConfigs) == 0 {
		return ""
	}
	fromClean := strings.TrimPrefix(filepath.ToSlash(fromRel), "./")
	for _, cfg := range tsConfigs {
		if cfg.ConfigDir != "." && fromClean != cfg.ConfigDir && !strings.HasPrefix(fromClean, cfg.ConfigDir+"/") {
			continue
		}
		// Try compilerOptions.paths aliases first.
		for _, m := range cfg.Mappings {
			if m.hasWild {
				if strings.HasPrefix(spec, m.prefix) && strings.HasSuffix(spec, m.suffix) && len(spec) >= len(m.prefix)+len(m.suffix) {
					captured := spec[len(m.prefix) : len(spec)-len(m.suffix)]
					for _, t := range m.targets {
						candidate := strings.Replace(t, "*", captured, 1)
						if resolved := probeTSFileCandidates(candidate, fileSet); resolved != "" && resolved != fromRel {
							return resolved
						}
					}
				}
			} else if spec == m.prefix {
				for _, t := range m.targets {
					if resolved := probeTSFileCandidates(t, fileSet); resolved != "" && resolved != fromRel {
						return resolved
					}
				}
			}
		}
		// Fallback to compilerOptions.baseUrl non-relative lookup (e.g. import 'app/core/api.service').
		if cfg.HasBase {
			var joined string
			if cfg.BaseDir == "." {
				joined = spec
			} else {
				joined = path.Join(cfg.BaseDir, spec)
			}
			if resolved := probeTSFileCandidates(joined, fileSet); resolved != "" && resolved != fromRel {
				return resolved
			}
		}
	}
	return ""
}

func resolvePythonImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}

	tryCandidates := func(base string) string {
		if base == "" || base == "." || strings.HasPrefix(base, "..") {
			return ""
		}
		for _, c := range []string{base + ".py", base + "/__init__.py"} {
			c = strings.TrimPrefix(path.Clean(c), "./")
			if c != fromRel {
				if _, ok := fileSet[c]; ok {
					return c
				}
			}
		}
		return ""
	}

	if strings.HasPrefix(spec, ".") {
		dots := 0
		for dots < len(spec) && spec[dots] == '.' {
			dots++
		}
		dir := path.Dir(fromRel)
		for i := 1; i < dots; i++ {
			if dir == "." || dir == "/" {
				return ""
			}
			dir = path.Dir(dir)
		}
		restRaw := strings.Trim(spec[dots:], ".")
		rest := strings.ReplaceAll(restRaw, ".", "/")
		var base string
		if rest == "" {
			base = dir
		} else if dir == "." {
			base = rest
		} else {
			base = path.Clean(path.Join(dir, rest))
		}
		if hit := tryCandidates(base); hit != "" {
			return hit
		}
		// When `from .pkg import Symbol` or `from . import Symbol` imports a symbol from a module file,
		// fall back to the parent module file (pkg.py or pkg/__init__.py).
		if rest != "" {
			parent := path.Dir(base)
			if hit := tryCandidates(parent); hit != "" {
				return hit
			}
		}
		return ""
	}

	base := strings.ReplaceAll(spec, ".", "/")
	if hit := tryCandidates(base); hit != "" {
		return hit
	}
	// Try stripping trailing symbol segment (e.g. `from app.utils import helper` -> `app/utils.py`).
	if strings.Contains(base, "/") {
		if hit := tryCandidates(path.Dir(base)); hit != "" {
			return hit
		}
	}
	// Common Python src/ layout fallback (`src/<pkg>/<mod>.py`).
	if hit := tryCandidates(path.Join("src", base)); hit != "" {
		return hit
	}
	if strings.Contains(base, "/") {
		if hit := tryCandidates(path.Join("src", path.Dir(base))); hit != "" {
			return hit
		}
	}
	return ""
}

func rustCrateSrcRoot(fromRel string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(fromRel), "./")
	if idx := strings.LastIndex(clean, "/src/"); idx >= 0 {
		return clean[:idx+4] // e.g. "crates/engine/src"
	}
	if strings.HasPrefix(clean, "src/") {
		return "src"
	}
	return "src"
}

func resolveRustImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	dir := path.Dir(fromRel)
	baseName := path.Base(fromRel)
	fileStem := ""
	if baseName != "mod.rs" && baseName != "lib.rs" && baseName != "main.rs" && strings.HasSuffix(baseName, ".rs") {
		fileStem = strings.TrimSuffix(baseName, ".rs")
	}
	crateSrc := rustCrateSrcRoot(fromRel)

	var candidates []string
	appendModPaths := func(anchor, sub string) {
		if sub == "" {
			return
		}
		if anchor == "" || anchor == "." {
			candidates = append(candidates, sub+".rs", path.Join(sub, "mod.rs"))
		} else {
			candidates = append(candidates, path.Join(anchor, sub+".rs"), path.Join(anchor, sub, "mod.rs"))
		}
	}

	switch {
	case strings.HasPrefix(spec, "mod:"):
		name := strings.TrimPrefix(spec, "mod:")
		appendModPaths(dir, name)
		if fileStem != "" {
			appendModPaths(path.Join(dir, fileStem), name)
		}
		appendModPaths(crateSrc, name)
		if crateSrc != "src" {
			appendModPaths("src", name)
		}

	case strings.HasPrefix(spec, "crate::"):
		parts := strings.Split(strings.TrimPrefix(spec, "crate::"), "::")
		for k := len(parts); k >= 1; k-- {
			sub := path.Join(parts[:k]...)
			appendModPaths(crateSrc, sub)
			if crateSrc != "src" {
				appendModPaths("src", sub)
			}
			candidates = append(candidates, sub+".rs")
		}

	case strings.HasPrefix(spec, "self::"):
		parts := strings.Split(strings.TrimPrefix(spec, "self::"), "::")
		for k := len(parts); k >= 1; k-- {
			sub := path.Join(parts[:k]...)
			appendModPaths(dir, sub)
			if fileStem != "" {
				appendModPaths(path.Join(dir, fileStem), sub)
			}
		}

	case strings.HasPrefix(spec, "super::"):
		rest := spec
		levels := 0
		for strings.HasPrefix(rest, "super::") {
			levels++
			rest = strings.TrimPrefix(rest, "super::")
		}
		parts := strings.Split(rest, "::")
		// In Rust 2018, for `dir/foo.rs`, `super::` points to `dir`; for `dir/foo/mod.rs`, `super::` points to `path.Dir(dir)`.
		anchors := []string{}
		if fileStem != "" {
			a := dir
			for i := 1; i < levels; i++ {
				a = path.Dir(a)
			}
			anchors = append(anchors, a)
		}
		aParent := dir
		for i := 0; i < levels; i++ {
			aParent = path.Dir(aParent)
		}
		anchors = append(anchors, aParent)
		for _, anchor := range anchors {
			for k := len(parts); k >= 1; k-- {
				sub := path.Join(parts[:k]...)
				appendModPaths(anchor, sub)
			}
		}

	case strings.Contains(spec, "::"):
		// Cargo workspace cross-crate import: e.g. `use shared_core::models::Order;` -> `crates/shared_core/src/...` or `crates/shared-core/src/...`
		parts := strings.Split(spec, "::")
		crateName := parts[0]
		subParts := parts[1:]
		crateNames := []string{crateName}
		if hyph := strings.ReplaceAll(crateName, "_", "-"); hyph != crateName {
			crateNames = append(crateNames, hyph)
		}
		for _, rootPrefix := range []string{"crates", "packages", "libs", "services"} {
			for _, cn := range crateNames {
				srcDir := path.Join(rootPrefix, cn, "src")
				for k := len(subParts); k >= 1; k-- {
					appendModPaths(srcDir, path.Join(subParts[:k]...))
				}
				candidates = append(candidates, path.Join(srcDir, "lib.rs"))
			}
		}
	}

	for _, c := range candidates {
		c = strings.TrimPrefix(path.Clean(c), "./")
		if c == "" || c == fromRel || strings.HasPrefix(c, "..") {
			continue
		}
		if _, ok := fileSet[c]; ok {
			return c
		}
	}
	return ""
}

func resolveDocLink(fromRel, link string, fileSet map[string]*parsedFile) string {
	cleanLink := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(link)), "./")
	if cleanLink == "" {
		return ""
	}
	relCandidate := strings.TrimPrefix(path.Clean(path.Join(path.Dir(fromRel), cleanLink)), "./")
	if _, ok := fileSet[relCandidate]; ok {
		return relCandidate
	}
	rootCandidate := strings.TrimPrefix(path.Clean(cleanLink), "./")
	if _, ok := fileSet[rootCandidate]; ok {
		return rootCandidate
	}
	return ""
}

func resolveCodeMention(fromRel, mention string, fileSet map[string]*parsedFile, basenameIndex map[string][]string) string {
	m := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(mention)), "./")
	if m == "" {
		return ""
	}
	if _, ok := fileSet[m]; ok {
		return m
	}
	relCandidate := strings.TrimPrefix(path.Clean(path.Join(path.Dir(fromRel), m)), "./")
	if _, ok := fileSet[relCandidate]; ok {
		return relCandidate
	}
	if !strings.Contains(m, "/") {
		if matches := basenameIndex[m]; len(matches) == 1 {
			return matches[0]
		}
	}
	return ""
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

func formatTopSymbols(symbols []string, maxCount int) string {
	if len(symbols) == 0 {
		return ""
	}
	limit := min(maxCount, len(symbols))
	if len(symbols) > limit {
		return strings.Join(symbols[:limit], ", ") + fmt.Sprintf(" (+%d)", len(symbols)-limit)
	}
	return strings.Join(symbols[:limit], ", ")
}

func appendUnique(list []string, item string) []string {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

func truncateUTF8(s string, maxChars int) string {
	if maxChars <= 0 {
		return ""
	}
	if len(s) <= maxChars && utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	const suffix = "\n... (gekürzt)"
	budget := maxChars - len(suffix)
	if budget <= 0 {
		// Edge case: tiny maxChars
		var b strings.Builder
		for _, r := range s {
			if b.Len()+utf8.RuneLen(r) > maxChars {
				break
			}
			b.WriteRune(r)
		}
		return b.String()
	}

	var b strings.Builder
	for _, r := range s {
		if b.Len()+utf8.RuneLen(r) > budget {
			break
		}
		b.WriteRune(r)
	}
	cut := b.String()
	if idx := strings.LastIndexByte(cut, '\n'); idx > budget/2 {
		cut = cut[:idx]
	}
	return strings.TrimRight(cut, " \t\n") + suffix
}

// isProtectedCodegraphPath checks both full path and basename against config.IsProtectedPath
// so directory roots ending directly with /.git (without trailing slash) are also rejected.
func isProtectedCodegraphPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	if config.IsProtectedPath(trimmed) {
		return true
	}
	base := filepath.Base(filepath.Clean(trimmed))
	if base != "" && base != "." && base != "/" {
		return config.IsProtectedPath(base)
	}
	return false
}

// mkdirInRepo creates dir below root one component at a time and refuses any component that is a
// symlink or not a directory: a hostile repo can commit .zenit-graph as a link to any directory.
func mkdirInRepo(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return config.ErrProtectedPath
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			if err = os.Mkdir(cur, 0o755); err == nil {
				continue
			}
			if !errors.Is(err, fs.ErrExist) {
				return err
			}
			fi, err = os.Lstat(cur)
		}
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return fmt.Errorf("refusing to write through %s: not a directory", cur)
		}
	}
	return nil
}

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	if isProtectedCodegraphPath(target) {
		return config.ErrProtectedPath
	}
	return config.WriteFileAtomic(target, data, perm)
}
