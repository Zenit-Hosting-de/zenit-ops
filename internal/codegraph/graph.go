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
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Kind      string   `json:"kind"` // file, package, symbol, route, doc, schema
	Language  string   `json:"language,omitempty"`
	File      string   `json:"file,omitempty"`
	Line      int      `json:"line,omitempty"`
	Subsystem string   `json:"subsystem"`
	InDegree  int      `json:"inDegree"`
	OutDegree int      `json:"outDegree"`
	Degree    int      `json:"degree"`
	Symbols   []string `json:"symbols,omitempty"`
}

// GraphEdge represents a directed relationship between two GraphNodes.
type GraphEdge struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Relation   string `json:"relation"`   // IMPORTS, DEFINES, CALLS, ROUTES_TO, DOCUMENTS, REFERENCES
	Confidence string `json:"confidence"` // EXTRACTED, INFERRED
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
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		abs, err := filepath.Abs(cleanRoot)
		if err == nil {
			cleanRoot = abs
		}
	}
	if config.IsProtectedClaudePath(cleanRoot) {
		return nil, config.ErrProtectedPath
	}

	files, goModule, err := scanRepository(cleanRoot)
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
			ID:        pf.RelPath,
			Label:     base,
			Kind:      pf.Kind,
			Language:  pf.Language,
			File:      pf.RelPath,
			Subsystem: pf.Subsystem,
			Symbols:   pf.Symbols,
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

	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		return edges[i].Relation < edges[j].Relation
	})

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

	// Rank top 15 God Nodes (most-connected hubs).
	godNodes := make([]GraphNode, 0, min(maxGodNodes, len(nodes)))
	for _, n := range nodes {
		if len(godNodes) >= maxGodNodes {
			break
		}
		if n.Degree > 0 {
			godNodes = append(godNodes, n)
		}
	}
	if len(godNodes) == 0 && len(nodes) > 0 {
		// Fallback for small/disconnected repos: pick nodes with most symbols
		fallback := append([]GraphNode(nil), nodes...)
		sort.Slice(fallback, func(i, j int) bool {
			if len(fallback[i].Symbols) != len(fallback[j].Symbols) {
				return len(fallback[i].Symbols) > len(fallback[j].Symbols)
			}
			return fallback[i].ID < fallback[j].ID
		})
		for _, n := range fallback {
			if len(godNodes) >= maxGodNodes {
				break
			}
			godNodes = append(godNodes, n)
		}
	}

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
		GodNodes:              godNodes,
		Nodes:                 nodes,
		Edges:                 edges,
		EstimatedTokenSavings: estimateTokenSavings(len(files)),
	}
	return summary, nil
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
	if config.IsProtectedClaudePath(cleanRoot) {
		return "", "", config.ErrProtectedPath
	}

	dir := filepath.Join(cleanRoot, graphDirName)
	if config.IsProtectedClaudePath(dir) {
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
	if cleanRoot == "" || config.IsProtectedClaudePath(cleanRoot) {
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
}

// Query searches the graph by case-insensitive token matching on ID, Label, File, Subsystem, and Symbols,
// expands 1-hop neighbors, and builds a compact prompt-ready ContextSnippet.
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

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	qLower := strings.ToLower(res.Query)
	tokens := tokenizeQuery(qLower)

	type scoredNode struct {
		node  GraphNode
		score int
	}

	var direct []scoredNode
	if len(tokens) == 0 {
		// Empty query: return top GodNodes
		for _, n := range g.GodNodes {
			direct = append(direct, scoredNode{node: n, score: 10 + n.Degree})
		}
	} else {
		for _, n := range g.Nodes {
			sc := scoreNodeMatch(n, qLower, tokens)
			if sc > 0 {
				direct = append(direct, scoredNode{node: n, score: sc})
			}
		}
		sort.Slice(direct, func(i, j int) bool {
			if direct[i].score != direct[j].score {
				return direct[i].score > direct[j].score
			}
			if direct[i].node.Degree != direct[j].node.Degree {
				return direct[i].node.Degree > direct[j].node.Degree
			}
			return direct[i].node.ID < direct[j].node.ID
		})
	}

	selected := make(map[string]GraphNode, maxNodes)
	selectedOrder := make([]string, 0, maxNodes)

	// Keep space for 1-hop expansion when direct matches are fewer than maxNodes,
	// or reserve up to ~40% of slots for neighbors when direct matches overflow maxNodes.
	directCap := maxNodes
	if len(direct) > maxNodes && maxNodes >= 5 {
		directCap = max(3, (maxNodes*6)/10)
	}
	directSet := make(map[string]bool, directCap)
	for i := 0; i < len(direct) && len(selectedOrder) < directCap; i++ {
		n := direct[i].node
		selected[n.ID] = n
		selectedOrder = append(selectedOrder, n.ID)
		directSet[n.ID] = true
	}

	// Expand 1-hop neighbors of direct matches prioritized by degree.
	if len(selectedOrder) < maxNodes && len(directSet) > 0 {
		neighborScores := make(map[string]int)
		for _, e := range g.Edges {
			if directSet[e.From] && !selected[e.To].isPresent() {
				neighborScores[e.To] += 10 + nodeByID[e.To].Degree
			}
			if directSet[e.To] && !selected[e.From].isPresent() {
				neighborScores[e.From] += 10 + nodeByID[e.From].Degree
			}
		}
		type nCand struct {
			id    string
			score int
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
			if n, ok := nodeByID[c.id]; ok {
				selected[c.id] = n
				selectedOrder = append(selectedOrder, c.id)
			}
		}
	}

	matched := make([]GraphNode, 0, len(selectedOrder))
	for _, id := range selectedOrder {
		matched = append(matched, selected[id])
	}

	var related []GraphEdge
	for _, e := range g.Edges {
		_, okFrom := selected[e.From]
		_, okTo := selected[e.To]
		if okFrom && okTo {
			related = append(related, e)
		}
	}
	if related == nil {
		related = []GraphEdge{}
	}

	res.MatchedNodes = matched
	res.RelatedEdges = related
	res.ContextSnippet = formatQuerySnippet(res.Query, matched, related)
	return res
}

func (n GraphNode) isPresent() bool {
	return n.ID != ""
}

// TracePath resolves fromQuery and toQuery to nodes in g and runs directed (falling back to undirected) BFS
// to return the shortest dependency path between them.
func TracePath(g *CodeGraphSummary, fromQuery, toQuery string) GraphPathResult {
	res := GraphPathResult{
		From:  strings.TrimSpace(fromQuery),
		To:    strings.TrimSpace(toQuery),
		Found: false,
		Hops:  0,
		Nodes: []GraphNode{},
		Edges: []GraphEdge{},
	}
	if g == nil || res.From == "" || res.To == "" || len(g.Nodes) == 0 {
		return res
	}

	startNode, okFrom := resolveNode(g, res.From)
	endNode, okTo := resolveNode(g, res.To)
	if !okFrom || !okTo {
		return res
	}

	res.From = startNode.ID
	res.To = endNode.ID

	if startNode.ID == endNode.ID {
		res.Found = true
		res.Hops = 0
		res.Nodes = []GraphNode{startNode}
		res.Edges = []GraphEdge{}
		return res
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	// First try directed BFS (following dependency direction From -> To)
	if pathNodes, pathEdges, ok := bfsPath(nodeByID, g.Edges, startNode.ID, endNode.ID, true); ok {
		res.Found = true
		res.Hops = len(pathEdges)
		res.Nodes = pathNodes
		res.Edges = pathEdges
		return res
	}

	// Fallback to undirected BFS so sibling/architectural paths are still discoverable
	if pathNodes, pathEdges, ok := bfsPath(nodeByID, g.Edges, startNode.ID, endNode.ID, false); ok {
		res.Found = true
		res.Hops = len(pathEdges)
		res.Nodes = pathNodes
		res.Edges = pathEdges
		return res
	}

	return res
}

// Explain resolves a node by ID or best substring match and returns its incoming/outgoing edges and neighbors.
func Explain(g *CodeGraphSummary, nodeQuery string) (GraphNodeExplain, bool) {
	if g == nil || strings.TrimSpace(nodeQuery) == "" || len(g.Nodes) == 0 {
		return GraphNodeExplain{}, false
	}
	target, ok := resolveNode(g, nodeQuery)
	if !ok {
		return GraphNodeExplain{}, false
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	incoming := []GraphEdge{}
	outgoing := []GraphEdge{}
	neighborSet := make(map[string]GraphNode)

	for _, e := range g.Edges {
		if e.To == target.ID {
			incoming = append(incoming, e)
			if n, exists := nodeByID[e.From]; exists {
				neighborSet[n.ID] = n
			}
		}
		if e.From == target.ID {
			outgoing = append(outgoing, e)
			if n, exists := nodeByID[e.To]; exists {
				neighborSet[n.ID] = n
			}
		}
	}

	neighbors := make([]GraphNode, 0, len(neighborSet))
	for _, n := range neighborSet {
		neighbors = append(neighbors, n)
	}
	sort.Slice(neighbors, func(i, j int) bool {
		if neighbors[i].Degree != neighbors[j].Degree {
			return neighbors[i].Degree > neighbors[j].Degree
		}
		return neighbors[i].ID < neighbors[j].ID
	})

	return GraphNodeExplain{
		Node:      target,
		Incoming:  incoming,
		Outgoing:  outgoing,
		Neighbors: neighbors,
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
	sb.WriteString(fmt.Sprintf("- Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme (%s)\n",
		g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount, g.EstimatedTokenSavings))
	sb.WriteString("- Vollbericht: `.zenit-graph/GRAPH_REPORT.md` (zuerst konsultieren statt Blind-Grep)\n")

	if len(g.GodNodes) > 0 {
		sb.WriteString("\n### Zentrale Architektur-Hubs (God Nodes)\n")
		limit := min(6, len(g.GodNodes))
		for i := 0; i < limit; i++ {
			n := g.GodNodes[i]
			syms := formatTopSymbols(n.Symbols, 4)
			if syms != "" {
				sb.WriteString(fmt.Sprintf("- `%s` [%s, deg=%d] — %s\n", n.ID, n.Subsystem, n.Degree, syms))
			} else {
				sb.WriteString(fmt.Sprintf("- `%s` [%s, deg=%d]\n", n.ID, n.Subsystem, n.Degree))
			}
		}
	}

	if q := strings.TrimSpace(query); q != "" {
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

type adjStep struct {
	next string
	edge GraphEdge
}

func bfsPath(nodeByID map[string]GraphNode, edges []GraphEdge, startID, endID string, directed bool) ([]GraphNode, []GraphEdge, bool) {
	adj := make(map[string][]adjStep, len(nodeByID))
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], adjStep{next: e.To, edge: e})
		if !directed {
			adj[e.To] = append(adj[e.To], adjStep{next: e.From, edge: e})
		}
	}

	visited := map[string]bool{startID: true}
	parentNode := make(map[string]string)
	parentEdge := make(map[string]GraphEdge)
	queue := []string{startID}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if curr == endID {
			// Reconstruct path
			var revNodes []GraphNode
			var revEdges []GraphEdge
			for cur := endID; cur != startID; cur = parentNode[cur] {
				revNodes = append(revNodes, nodeByID[cur])
				revEdges = append(revEdges, parentEdge[cur])
			}
			revNodes = append(revNodes, nodeByID[startID])

			nodes := make([]GraphNode, len(revNodes))
			for i := range revNodes {
				nodes[i] = revNodes[len(revNodes)-1-i]
			}
			pathEdges := make([]GraphEdge, len(revEdges))
			for i := range revEdges {
				pathEdges[i] = revEdges[len(revEdges)-1-i]
			}
			return nodes, pathEdges, true
		}
		for _, step := range adj[curr] {
			if visited[step.next] {
				continue
			}
			visited[step.next] = true
			parentNode[step.next] = curr
			parentEdge[step.next] = step.edge
			queue = append(queue, step.next)
		}
	}
	return nil, nil, false
}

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
			if syms != "" {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d) — Symbole: %s\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, syms))
			} else {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d)\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree))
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

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	if config.IsProtectedClaudePath(target) {
		return config.ErrProtectedPath
	}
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
