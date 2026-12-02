package codegraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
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

	// Pass 3: Resolve imports, API calls, SQL references, and Markdown cross-references.
	for _, pf := range files {
		switch pf.Language {
		case "go":
			if goModule != "" {
				for _, imp := range pf.Imports {
					var targetDir string
					if imp == goModule {
						targetDir = "."
					} else if strings.HasPrefix(imp, goModule+"/") {
						targetDir = strings.TrimPrefix(imp, goModule+"/")
					} else {
						continue
					}
					if targetDir == pf.PackageDir {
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
				if target := resolveTSImport(pf.RelPath, imp, fileSet); target != "" {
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
				for rNorm, routes := range routeByNormalizedPath {
					if rNorm != "/" && (strings.HasPrefix(norm, rNorm+"/") || strings.HasPrefix(rNorm, norm+"/")) {
						for _, routeID := range routes {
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
	resolveCallAndTestEdges(files, goModule, nodeMap, addEdge)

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
	if err := os.MkdirAll(dir, 0o755); err != nil {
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
	raw, err := os.ReadFile(graphPath)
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
		hits := idx.SearchBM25(res.Query, maxNodes+1)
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

func resolveTSImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return ""
	}
	baseDir := path.Dir(fromRel)
	joined := path.Clean(path.Join(baseDir, spec))

	candidates := []string{joined}
	// Handle ESM TS imports ending in .js/.mjs referring to .ts/.tsx
	if strings.HasSuffix(joined, ".js") {
		stem := strings.TrimSuffix(joined, ".js")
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

func resolvePythonImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	var base string
	if strings.HasPrefix(spec, ".") {
		dots := 0
		for dots < len(spec) && spec[dots] == '.' {
			dots++
		}
		dir := path.Dir(fromRel)
		for i := 1; i < dots; i++ {
			dir = path.Dir(dir)
		}
		rest := strings.ReplaceAll(spec[dots:], ".", "/")
		if rest == "" {
			base = dir
		} else if dir == "." {
			base = rest
		} else {
			base = path.Clean(path.Join(dir, rest))
		}
	} else {
		base = strings.ReplaceAll(spec, ".", "/")
	}

	for _, c := range []string{base + ".py", base + "/__init__.py"} {
		c = strings.TrimPrefix(path.Clean(c), "./")
		if _, ok := fileSet[c]; ok {
			return c
		}
	}
	return ""
}

func resolveRustImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	dir := path.Dir(fromRel)
	var candidates []string
	if strings.HasPrefix(spec, "mod:") {
		name := strings.TrimPrefix(spec, "mod:")
		candidates = []string{
			path.Join(dir, name+".rs"),
			path.Join(dir, name, "mod.rs"),
			path.Join("src", name+".rs"),
			path.Join("src", name, "mod.rs"),
		}
	} else if strings.HasPrefix(spec, "crate::") {
		parts := strings.Split(strings.TrimPrefix(spec, "crate::"), "::")
		for k := len(parts); k >= 1; k-- {
			sub := path.Join(parts[:k]...)
			candidates = append(candidates,
				path.Join("src", sub+".rs"),
				path.Join("src", sub, "mod.rs"),
				sub+".rs",
			)
		}
	} else if strings.HasPrefix(spec, "super::") {
		parent := path.Dir(dir)
		parts := strings.Split(strings.TrimPrefix(spec, "super::"), "::")
		if len(parts) > 0 {
			candidates = append(candidates,
				path.Join(parent, parts[0]+".rs"),
				path.Join(parent, parts[0], "mod.rs"),
			)
		}
	}
	for _, c := range candidates {
		c = strings.TrimPrefix(path.Clean(c), "./")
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

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	if isProtectedCodegraphPath(target) {
		return config.ErrProtectedPath
	}
	return writeFileAtomicRaw(target, data, perm)
}

func writeFileAtomicRaw(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".zenit-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}
