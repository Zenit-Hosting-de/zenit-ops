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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type federatedLayerSpec struct {
	ID           string
	Name         string
	Role         string
	Path         string
	ContractFile string
}

type layerRouteEntry struct {
	layerID   string
	layerName string
	role      string
	nsNodeID  string
	rawNodeID string
	method    string
	routePath string
	normPath  string
}

type layerPackageExport struct {
	layerID  string
	nsNodeID string
	pkgName  string
}

var reGenericQuotedPath = regexp.MustCompile("['\"`](/[A-Za-z0-9_./:${}-]+)['\"`]")

// BuildFederatedGraph loads or builds each workspace layer's Code Knowledge Graph, merges all nodes and edges
// into a collision-free namespaced Unified graph (<layerID>::<nodeID>), and discovers cross-layer API route
// and shared contract/package links across repositories.
func BuildFederatedGraph(ws config.Workspace, eng *Engine) (*FederatedGraphSummary, error) {
	specs, wsBase, err := resolveFederatedLayers(ws)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	wsName := strings.TrimSpace(ws.Name)
	if wsName == "" && wsBase != "" {
		wsName = filepath.Base(wsBase)
	}
	if wsName == "" {
		wsName = ws.ID
	}

	layerGraphs := make([]CodeGraphSummary, 0, len(specs))
	specByLayerID := make(map[string]federatedLayerSpec, len(specs))

	for _, spec := range specs {
		var loaded *CodeGraphSummary
		var loadErr error
		if eng != nil {
			loaded, loadErr = eng.Get(spec.Path)
		} else {
			loaded, loadErr = LoadOrBuild(spec.Path)
		}
		if loadErr != nil {
			return nil, fmt.Errorf("build layer %s (%s): %w", spec.ID, spec.Path, loadErr)
		}
		if loaded == nil {
			continue
		}

		layerCopy := cloneGraphSummary(loaded)
		layerCopy.LayerID = spec.ID
		layerCopy.LayerName = spec.Name
		if layerCopy.RootPath == "" {
			layerCopy.RootPath = spec.Path
		}
		normalizeGraphSlices(&layerCopy)

		layerGraphs = append(layerGraphs, layerCopy)
		specByLayerID[spec.ID] = spec
	}

	if len(layerGraphs) == 0 {
		return nil, errors.New("no valid layers found for federated graph")
	}

	type unifiedEdgeKey struct {
		from, to, relation string
	}

	unifiedNodeMap := make(map[string]GraphNode)
	unifiedEdgeMap := make(map[unifiedEdgeKey]GraphEdge)
	unifiedLanguages := make(map[string]int)
	totalFiles := 0

	addUnifiedEdge := func(from, to, relation, confidence string, weight float64) {
		if from == "" || to == "" || from == to {
			return
		}
		if _, ok := unifiedNodeMap[from]; !ok {
			return
		}
		if _, ok := unifiedNodeMap[to]; !ok {
			return
		}
		k := unifiedEdgeKey{from: from, to: to, relation: relation}
		if existing, exists := unifiedEdgeMap[k]; exists {
			if existing.Confidence == "INFERRED" && confidence == "EXTRACTED" {
				unifiedEdgeMap[k] = GraphEdge{
					From:       from,
					To:         to,
					Relation:   relation,
					Confidence: confidence,
					Weight:     weight,
				}
			}
			return
		}
		unifiedEdgeMap[k] = GraphEdge{
			From:       from,
			To:         to,
			Relation:   relation,
			Confidence: confidence,
			Weight:     weight,
		}
	}

	// Merge nodes and intra-layer edges with <layerID>::<nodeID> namespacing.
	for _, lg := range layerGraphs {
		totalFiles += lg.FileCount
		for lang, count := range lg.Languages {
			unifiedLanguages[lang] += count
		}
		for _, n := range lg.Nodes {
			nsID := namespaceNodeID(lg.LayerID, n.ID)
			sub := lg.LayerID
			if n.Subsystem != "" {
				sub = lg.LayerID + "/" + n.Subsystem
			}
			cp := n
			cp.ID = nsID
			cp.Subsystem = sub
			cp.InDegree = 0
			cp.OutDegree = 0
			cp.Degree = 0
			if n.Symbols != nil {
				cp.Symbols = append([]string(nil), n.Symbols...)
			}
			if n.SymbolDefs != nil {
				cp.SymbolDefs = append([]SymbolDef(nil), n.SymbolDefs...)
			}
			unifiedNodeMap[nsID] = cp
		}
		for _, e := range lg.Edges {
			addUnifiedEdge(
				namespaceNodeID(lg.LayerID, e.From),
				namespaceNodeID(lg.LayerID, e.To),
				e.Relation,
				e.Confidence,
				e.Weight,
			)
		}
	}

	// Compute cross-layer links (API routes + shared contracts/packages).
	crossLinks := computeCrossLayerLinks(layerGraphs, specByLayerID, unifiedNodeMap)
	for _, link := range crossLinks {
		addUnifiedEdge(link.FromNode, link.ToNode, link.Relation, "INFERRED", 1.0)
	}

	// Finalize unified edges and recompute node degrees.
	unifiedEdges := make([]GraphEdge, 0, len(unifiedEdgeMap))
	for _, e := range unifiedEdgeMap {
		unifiedEdges = append(unifiedEdges, e)
		fromNode := unifiedNodeMap[e.From]
		fromNode.OutDegree++
		fromNode.Degree = fromNode.InDegree + fromNode.OutDegree
		unifiedNodeMap[e.From] = fromNode

		toNode := unifiedNodeMap[e.To]
		toNode.InDegree++
		toNode.Degree = toNode.InDegree + toNode.OutDegree
		unifiedNodeMap[e.To] = toNode
	}

	sort.Slice(unifiedEdges, func(i, j int) bool {
		if unifiedEdges[i].From != unifiedEdges[j].From {
			return unifiedEdges[i].From < unifiedEdges[j].From
		}
		if unifiedEdges[i].To != unifiedEdges[j].To {
			return unifiedEdges[i].To < unifiedEdges[j].To
		}
		return unifiedEdges[i].Relation < unifiedEdges[j].Relation
	})

	unifiedNodes := make([]GraphNode, 0, len(unifiedNodeMap))
	for _, n := range unifiedNodeMap {
		unifiedNodes = append(unifiedNodes, n)
	}
	sort.Slice(unifiedNodes, func(i, j int) bool {
		if unifiedNodes[i].Degree != unifiedNodes[j].Degree {
			return unifiedNodes[i].Degree > unifiedNodes[j].Degree
		}
		if unifiedNodes[i].InDegree != unifiedNodes[j].InDegree {
			return unifiedNodes[i].InDegree > unifiedNodes[j].InDegree
		}
		return unifiedNodes[i].ID < unifiedNodes[j].ID
	})

	godNodes := buildUnifiedGodNodes(unifiedNodes)
	subsystems := buildUnifiedSubsystems(unifiedNodes, unifiedEdges, unifiedNodeMap)

	unified := &CodeGraphSummary{
		RootPath:              wsBase,
		LayerID:               "unified",
		LayerName:             wsName,
		GeneratedAt:           now,
		FileCount:             totalFiles,
		NodeCount:             len(unifiedNodes),
		EdgeCount:             len(unifiedEdges),
		SubsystemCount:        len(subsystems),
		Languages:             unifiedLanguages,
		Subsystems:            subsystems,
		GodNodes:              godNodes,
		Nodes:                 unifiedNodes,
		Edges:                 unifiedEdges,
		EstimatedTokenSavings: estimateTokenSavings(totalFiles),
	}
	normalizeGraphSlices(unified)

	return &FederatedGraphSummary{
		WorkspaceID:     ws.ID,
		WorkspaceName:   wsName,
		GeneratedAt:     now,
		LayerCount:      len(layerGraphs),
		TotalFiles:      totalFiles,
		TotalNodes:      len(unifiedNodes),
		TotalEdges:      len(unifiedEdges),
		CrossLayerLinks: crossLinks,
		Layers:          layerGraphs,
		Unified:         unified,
	}, nil
}

func resolveFederatedLayers(ws config.Workspace) ([]federatedLayerSpec, string, error) {
	wsBase := resolveRepoPath("", ws.Path)

	if len(ws.Layers) == 0 {
		if wsBase == "" {
			return nil, "", errors.New("workspace path must not be empty")
		}
		if isProtectedCodegraphPath(wsBase) {
			return nil, "", config.ErrProtectedPath
		}
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = filepath.Base(wsBase)
		}
		return []federatedLayerSpec{
			{
				ID:   "workspace",
				Name: name,
				Path: wsBase,
			},
		}, wsBase, nil
	}

	seenIDs := make(map[string]int, len(ws.Layers))
	specs := make([]federatedLayerSpec, 0, len(ws.Layers))
	for i, l := range ws.Layers {
		resolved := resolveRepoPathWithRole(wsBase, l.Path, l.Role)
		if resolved == "" {
			continue
		}
		if isProtectedCodegraphPath(resolved) {
			return nil, "", config.ErrProtectedPath
		}
		id := strings.TrimSpace(l.ID)
		if id == "" {
			id = fmt.Sprintf("layer-%d", i+1)
		}
		if count, exists := seenIDs[id]; exists {
			seenIDs[id] = count + 1
			id = fmt.Sprintf("%s-%d", id, count+1)
		} else {
			seenIDs[id] = 1
		}
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = id
		}
		specs = append(specs, federatedLayerSpec{
			ID:           id,
			Name:         name,
			Role:         strings.ToLower(strings.TrimSpace(l.Role)),
			Path:         resolved,
			ContractFile: strings.TrimSpace(l.ContractFile),
		})
	}

	if len(specs) == 0 {
		return nil, wsBase, errors.New("no valid layers configured in workspace")
	}
	if wsBase == "" {
		wsBase = specs[0].Path
	}
	return specs, wsBase, nil
}

func computeCrossLayerLinks(
	layers []CodeGraphSummary,
	specs map[string]federatedLayerSpec,
	unifiedNodes map[string]GraphNode,
) []CrossLayerLink {
	links := []CrossLayerLink{}
	if len(layers) < 2 {
		return links
	}

	type linkKey struct {
		fromLayer, fromNode, toLayer, toNode, relation string
	}
	seenLinks := make(map[linkKey]struct{})
	addLink := func(l CrossLayerLink) {
		if l.FromLayer == "" || l.ToLayer == "" || l.FromLayer == l.ToLayer {
			return
		}
		if l.FromNode == "" || l.ToNode == "" || l.FromNode == l.ToNode {
			return
		}
		if _, ok := unifiedNodes[l.FromNode]; !ok {
			return
		}
		if _, ok := unifiedNodes[l.ToNode]; !ok {
			return
		}
		k := linkKey{
			fromLayer: l.FromLayer,
			fromNode:  l.FromNode,
			toLayer:   l.ToLayer,
			toNode:    l.ToNode,
			relation:  l.Relation,
		}
		if _, dup := seenLinks[k]; dup {
			return
		}
		seenLinks[k] = struct{}{}
		links = append(links, l)
	}

	// 1. Index all non-UI HTTP/API route nodes across layers.
	routesByNorm := make(map[string][]layerRouteEntry)
	schemaByBase := make(map[string][]layerPackageExport)
	pkgExports := make(map[string]layerPackageExport) // Go module or NPM package name -> export

	for _, lg := range layers {
		spec := specs[lg.LayerID]
		nodeByID := make(map[string]GraphNode, len(lg.Nodes))
		for _, n := range lg.Nodes {
			nodeByID[n.ID] = n
			if n.Kind == "route" || strings.HasPrefix(n.ID, "route:") {
				method, rPath := parseRouteNodeEndpoint(n)
				if rPath == "" || strings.EqualFold(method, "UI") {
					continue
				}
				norm := normalizeRouteTemplate(rPath)
				routesByNorm[norm] = append(routesByNorm[norm], layerRouteEntry{
					layerID:   lg.LayerID,
					layerName: lg.LayerName,
					role:      spec.Role,
					nsNodeID:  namespaceNodeID(lg.LayerID, n.ID),
					rawNodeID: n.ID,
					method:    method,
					routePath: rPath,
					normPath:  norm,
				})
			}
			if n.Kind == "schema" && n.File != "" {
				base := strings.ToLower(path.Base(n.File))
				schemaByBase[base] = append(schemaByBase[base], layerPackageExport{
					layerID:  lg.LayerID,
					nsNodeID: namespaceNodeID(lg.LayerID, n.ID),
					pkgName:  base,
				})
			}
		}

		// Index Go module and package.json package exports for cross-repo package reference matching.
		if lg.RootPath != "" {
			if goMod := readGoModulePath(lg.RootPath); goMod != "" {
				targetNode := pickLayerRepresentativeNode(lg, "go")
				if targetNode != "" {
					pkgExports[goMod] = layerPackageExport{
						layerID:  lg.LayerID,
						nsNodeID: namespaceNodeID(lg.LayerID, targetNode),
						pkgName:  goMod,
					}
				}
			}
			if npmPkg := readNPMPackageName(lg.RootPath); npmPkg != "" {
				targetNode := pickLayerRepresentativeNode(lg, "typescript")
				if targetNode != "" {
					pkgExports[npmPkg] = layerPackageExport{
						layerID:  lg.LayerID,
						nsNodeID: namespaceNodeID(lg.LayerID, targetNode),
						pkgName:  npmPkg,
					}
				}
			}
		}
		_ = nodeByID
	}

	// Helper to link a client/caller node in srcLayer against matching backend routes in other layers.
	matchEndpointAgainstRoutes := func(srcLayerID, srcNSNode, rawEndpoint, preferredRel string) {
		norm := normalizeRouteTemplate(rawEndpoint)
		if norm == "" || norm == "/" {
			return
		}
		if targets, ok := routesByNorm[norm]; ok {
			rel := preferredRel
			if rel == "" {
				rel = "CALLS"
			}
			for _, t := range targets {
				if t.layerID == srcLayerID {
					continue
				}
				addLink(CrossLayerLink{
					FromLayer: srcLayerID,
					FromNode:  srcNSNode,
					ToLayer:   t.layerID,
					ToNode:    t.nsNodeID,
					Relation:  rel,
					Route:     t.routePath,
				})
			}
			return
		}

		// Prefix fallback for parameterized endpoints (e.g. /api/orders/{param} vs /api/orders).
		if strings.Count(norm, "/") < 2 {
			return
		}
		for rNorm, targets := range routesByNorm {
			if rNorm == "/" || strings.Count(rNorm, "/") < 2 {
				continue
			}
			if strings.HasPrefix(norm, rNorm+"/") || strings.HasPrefix(rNorm, norm+"/") {
				for _, t := range targets {
					if t.layerID == srcLayerID {
						continue
					}
					addLink(CrossLayerLink{
						FromLayer: srcLayerID,
						FromNode:  srcNSNode,
						ToLayer:   t.layerID,
						ToNode:    t.nsNodeID,
						Relation:  "REFERENCES",
						Route:     t.routePath,
					})
				}
			}
		}
	}

	// 2. Match route nodes, CALLS/REFERENCES edges, source-level API calls, and shared packages/contracts.
	for _, lg := range layers {
		spec := specs[lg.LayerID]
		nodeByID := make(map[string]GraphNode, len(lg.Nodes))
		for _, n := range lg.Nodes {
			nodeByID[n.ID] = n
		}

		// 2a. Match existing CALLS / REFERENCES edges targeting route-like nodes.
		for _, e := range lg.Edges {
			if e.Relation != "CALLS" && e.Relation != "REFERENCES" {
				continue
			}
			srcNS := namespaceNodeID(lg.LayerID, e.From)
			if targetNode, ok := nodeByID[e.To]; ok && (targetNode.Kind == "route" || strings.HasPrefix(targetNode.ID, "route:")) {
				_, rPath := parseRouteNodeEndpoint(targetNode)
				if rPath != "" {
					matchEndpointAgainstRoutes(lg.LayerID, srcNS, rPath, e.Relation)
				}
			} else if strings.HasPrefix(e.To, "route:") || strings.HasPrefix(e.To, "/") {
				_, rPath := splitRouteString(strings.TrimPrefix(e.To, "route:"))
				if rPath != "" {
					matchEndpointAgainstRoutes(lg.LayerID, srcNS, rPath, e.Relation)
				}
			}
		}

		// 2b. Match route: nodes in this layer (e.g. client/frontend/schema routes) against other layers' backend routes.
		for _, n := range lg.Nodes {
			if n.Kind != "route" && !strings.HasPrefix(n.ID, "route:") {
				continue
			}
			method, rPath := parseRouteNodeEndpoint(n)
			if rPath == "" {
				continue
			}
			srcNS := namespaceNodeID(lg.LayerID, n.ID)
			if strings.EqualFold(method, "UI") {
				// Match UI route only if it explicitly references an API path.
				if strings.HasPrefix(rPath, "/api/") {
					matchEndpointAgainstRoutes(lg.LayerID, srcNS, rPath, "REFERENCES")
				}
				continue
			}
			// If this layer is a frontend/client or schema-defining layer, link its route nodes to backend routes.
			isClientOrContract := isClientLikeRole(spec.Role) || n.Language == "yaml" || n.Language == "json"
			if isClientOrContract {
				matchEndpointAgainstRoutes(lg.LayerID, srcNS, rPath, "REFERENCES")
			}
		}

		// 2c. Inspect source files in this layer for cross-repo API calls & cross-repo package imports.
		if lg.RootPath != "" {
			for _, n := range lg.Nodes {
				if n.Kind != "file" || n.File == "" {
					continue
				}
				if !isCrossLayerScannableLanguage(n.Language) {
					continue
				}
				if config.IsProtectedPath(n.File) {
					continue
				}
				fullPath := filepath.Join(lg.RootPath, filepath.FromSlash(n.File))
				fi, statErr := os.Stat(fullPath)
				if statErr != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
					continue
				}
				raw, readErr := os.ReadFile(fullPath)
				if readErr != nil || isLikelyBinary(raw) {
					continue
				}

				srcNS := namespaceNodeID(lg.LayerID, n.ID)

				// Extract API endpoint literals (e.g. fetch('/api/orders'), http.Get("/api/orders")).
				for _, endpoint := range extractCrossLayerEndpoints(raw, routesByNorm) {
					matchEndpointAgainstRoutes(lg.LayerID, srcNS, endpoint, "CALLS")
				}

				// Extract cross-repo package imports (Go modules / NPM packages).
				if len(pkgExports) > 0 {
					for _, imp := range extractCrossLayerImports(n.Language, raw) {
						for pkgName, exp := range pkgExports {
							if exp.layerID == lg.LayerID {
								continue
							}
							if imp == pkgName || strings.HasPrefix(imp, pkgName+"/") {
								addLink(CrossLayerLink{
									FromLayer: lg.LayerID,
									FromNode:  srcNS,
									ToLayer:   exp.layerID,
									ToNode:    exp.nsNodeID,
									Relation:  "IMPORTS",
								})
							}
						}
					}
				}
			}
		}

		// 2d. Match explicit LayerConfig.ContractFile or shared schema contract files across layers.
		if spec.ContractFile != "" {
			contractRel := strings.TrimPrefix(filepath.ToSlash(spec.ContractFile), "./")
			contractBase := strings.ToLower(path.Base(contractRel))
			srcContractNode := ""
			if _, ok := nodeByID[contractRel]; ok {
				srcContractNode = namespaceNodeID(lg.LayerID, contractRel)
			} else {
				for _, n := range lg.Nodes {
					if strings.EqualFold(path.Base(n.File), contractBase) {
						srcContractNode = namespaceNodeID(lg.LayerID, n.ID)
						break
					}
				}
			}
			if srcContractNode != "" {
				for _, other := range schemaByBase[contractBase] {
					if other.layerID == lg.LayerID {
						continue
					}
					addLink(CrossLayerLink{
						FromLayer: lg.LayerID,
						FromNode:  srcContractNode,
						ToLayer:   other.layerID,
						ToNode:    other.nsNodeID,
						Relation:  "REFERENCES",
					})
				}
			}
		}
	}

	sort.Slice(links, func(i, j int) bool {
		if links[i].FromLayer != links[j].FromLayer {
			return links[i].FromLayer < links[j].FromLayer
		}
		if links[i].FromNode != links[j].FromNode {
			return links[i].FromNode < links[j].FromNode
		}
		if links[i].ToLayer != links[j].ToLayer {
			return links[i].ToLayer < links[j].ToLayer
		}
		if links[i].ToNode != links[j].ToNode {
			return links[i].ToNode < links[j].ToNode
		}
		return links[i].Relation < links[j].Relation
	})

	return links
}

func extractCrossLayerEndpoints(raw []byte, routesByNorm map[string][]layerRouteEntry) []string {
	if len(routesByNorm) == 0 {
		return nil
	}
	text := string(raw)
	seen := make(map[string]struct{})
	out := make([]string, 0)

	// Always pick up /api/... literals via the parser's TS/JS regex.
	for _, m := range reTSAPIURL.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			ep := normalizeAPIPath(m[1])
			if _, ok := seen[ep]; !ok {
				seen[ep] = struct{}{}
				out = append(out, ep)
			}
		}
	}

	// Also match any quoted path literal that resolves to a known route in another layer.
	for _, m := range reGenericQuotedPath.FindAllStringSubmatch(text, -1) {
		if len(m) <= 1 {
			continue
		}
		ep := normalizeAPIPath(m[1])
		if _, dup := seen[ep]; dup {
			continue
		}
		norm := normalizeRouteTemplate(ep)
		if _, ok := routesByNorm[norm]; ok {
			seen[ep] = struct{}{}
			out = append(out, ep)
		}
	}
	return out
}

func extractCrossLayerImports(lang string, raw []byte) []string {
	text := string(raw)
	var out []string
	switch lang {
	case "typescript", "javascript":
		for _, m := range reTSImportFrom.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 {
				imp := strings.TrimSpace(m[1])
				if imp != "" && !strings.HasPrefix(imp, ".") {
					out = append(out, imp)
				}
			}
		}
		for _, m := range reTSRequire.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 {
				imp := strings.TrimSpace(m[1])
				if imp != "" && !strings.HasPrefix(imp, ".") {
					out = append(out, imp)
				}
			}
		}
	case "go":
		pf := &parsedFile{}
		parseGoFile("federated.go", "federated.go", raw, pf)
		out = append(out, pf.Imports...)
	}
	return out
}

func readNPMPackageName(rootPath string) string {
	raw, err := os.ReadFile(filepath.Join(rootPath, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return ""
	}
	return strings.TrimSpace(pkg.Name)
}

func pickLayerRepresentativeNode(lg CodeGraphSummary, preferLang string) string {
	for _, n := range lg.GodNodes {
		if preferLang == "" || n.Language == preferLang {
			return n.ID
		}
	}
	for _, n := range lg.Nodes {
		if n.Kind == "package" && (preferLang == "" || n.Language == preferLang) {
			return n.ID
		}
	}
	for _, n := range lg.Nodes {
		if n.Kind == "file" && (preferLang == "" || n.Language == preferLang) {
			return n.ID
		}
	}
	if len(lg.Nodes) > 0 {
		return lg.Nodes[0].ID
	}
	return ""
}

func parseRouteNodeEndpoint(n GraphNode) (method, routePath string) {
	raw := strings.TrimPrefix(n.ID, "route:")
	if raw == n.ID && n.Label != "" {
		raw = n.Label
	}
	return splitRouteString(raw)
}

func splitRouteString(raw string) (method, routePath string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	parts := strings.Fields(raw)
	if len(parts) >= 2 && (isHTTPMethod(parts[0]) || strings.EqualFold(parts[0], "UI")) {
		return strings.ToUpper(parts[0]), parts[1]
	}
	if strings.HasPrefix(raw, "/") {
		return "", raw
	}
	return "", ""
}

func isClientLikeRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "frontend", "web", "client", "ui", "ui-lib", "mobile", "app":
		return true
	default:
		return false
	}
}

func isCrossLayerScannableLanguage(lang string) bool {
	switch lang {
	case "typescript", "javascript", "go", "python", "rust":
		return true
	default:
		return false
	}
}

func namespaceNodeID(layerID, nodeID string) string {
	return layerID + "::" + nodeID
}

func cloneGraphSummary(src *CodeGraphSummary) CodeGraphSummary {
	cp := *src
	if src.Languages != nil {
		cp.Languages = make(map[string]int, len(src.Languages))
		for k, v := range src.Languages {
			cp.Languages[k] = v
		}
	}
	if src.Subsystems != nil {
		cp.Subsystems = make([]GraphSubsystem, len(src.Subsystems))
		for i, s := range src.Subsystems {
			sc := s
			if s.TopNodes != nil {
				sc.TopNodes = append([]string(nil), s.TopNodes...)
			}
			cp.Subsystems[i] = sc
		}
	}
	if src.GodNodes != nil {
		cp.GodNodes = make([]GraphNode, len(src.GodNodes))
		copy(cp.GodNodes, src.GodNodes)
	}
	if src.Nodes != nil {
		cp.Nodes = make([]GraphNode, len(src.Nodes))
		copy(cp.Nodes, src.Nodes)
	}
	if src.Edges != nil {
		cp.Edges = make([]GraphEdge, len(src.Edges))
		copy(cp.Edges, src.Edges)
	}
	return cp
}

func buildUnifiedGodNodes(nodes []GraphNode) []GraphNode {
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
	return godNodes
}

func buildUnifiedSubsystems(nodes []GraphNode, edges []GraphEdge, nodeMap map[string]GraphNode) []GraphSubsystem {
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
	return subsystems
}
