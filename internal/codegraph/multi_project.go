package codegraph

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const federatedImpactDefaultMaxDepth = 4

// BuildMultiWorkspaceGraph combines any arbitrary set of workspaces (single-repo or multi-layer,
// related or unrelated repositories) into a single federated graph with unified PageRank,
// architecture analytics, cross-project API connections, shared package links, and a
// project-to-project dependency matrix.
func BuildMultiWorkspaceGraph(workspaces []config.Workspace, eng *Engine) (*FederatedGraphSummary, error) {
	if len(workspaces) == 0 {
		return nil, errors.New("at least one workspace is required for multi-workspace graph")
	}

	specs := make([]federatedLayerSpec, 0, len(workspaces))
	seenPaths := make(map[string]bool)
	seenLayerIDs := make(map[string]int)
	wsIDs := make([]string, 0, len(workspaces))
	seenWSIDs := make(map[string]bool)
	wsNames := make([]string, 0, len(workspaces))
	firstBase := ""

	allocUniqueLayerID := func(raw string) string {
		base := sanitizeMultiProjectID(raw)
		if base == "" {
			base = "project"
		}
		if count, exists := seenLayerIDs[base]; exists {
			seenLayerIDs[base] = count + 1
			return fmt.Sprintf("%s-%d", base, count+1)
		}
		seenLayerIDs[base] = 1
		return base
	}

	for idx, ws := range workspaces {
		wsBase := resolveRepoPath("", ws.Path)
		if wsBase != "" && isProtectedCodegraphPath(wsBase) {
			return nil, config.ErrProtectedPath
		}

		wsName := strings.TrimSpace(ws.Name)
		if wsName == "" && wsBase != "" {
			wsName = filepath.Base(wsBase)
		}
		if wsName == "" {
			wsName = strings.TrimSpace(ws.ID)
		}
		if wsName == "" {
			wsName = fmt.Sprintf("Project %d", idx+1)
		}

		wsSlug := sanitizeMultiProjectID(ws.ID)
		if wsSlug == "" {
			wsSlug = sanitizeMultiProjectID(wsName)
		}
		if wsSlug == "" {
			wsSlug = fmt.Sprintf("ws-%d", idx+1)
		}

		addedAny := false

		if len(ws.Layers) == 0 {
			if wsBase == "" {
				continue
			}
			key := canonicalPathKey(wsBase)
			if key != "" && seenPaths[key] {
				continue
			}
			if key != "" {
				seenPaths[key] = true
			}
			if firstBase == "" {
				firstBase = wsBase
			}
			specs = append(specs, federatedLayerSpec{
				ID:   allocUniqueLayerID(wsSlug),
				Name: wsName,
				Role: inferWorkspaceRoleFromMetadata(ws),
				Path: wsBase,
			})
			addedAny = true
		} else {
			layerSpecs, resolvedBase, err := resolveFederatedLayers(ws)
			if err != nil {
				if errors.Is(err, config.ErrProtectedPath) {
					return nil, err
				}
				continue
			}
			if firstBase == "" && resolvedBase != "" {
				firstBase = resolvedBase
			}
			for _, ls := range layerSpecs {
				if isProtectedCodegraphPath(ls.Path) {
					return nil, config.ErrProtectedPath
				}
				key := canonicalPathKey(ls.Path)
				if key != "" && seenPaths[key] {
					continue
				}
				if key != "" {
					seenPaths[key] = true
				}

				combinedID := ls.ID
				if len(workspaces) > 1 {
					combinedID = wsSlug + "/" + ls.ID
				}
				combinedName := ls.Name
				if len(workspaces) > 1 && !strings.HasPrefix(strings.ToLower(combinedName), strings.ToLower(wsName)) {
					combinedName = fmt.Sprintf("%s · %s", wsName, ls.Name)
				}

				specs = append(specs, federatedLayerSpec{
					ID:           allocUniqueLayerID(combinedID),
					Name:         combinedName,
					Role:         ls.Role,
					Path:         ls.Path,
					ContractFile: ls.ContractFile,
				})
				addedAny = true
			}
		}

		if addedAny {
			wsID := strings.TrimSpace(ws.ID)
			if wsID == "" {
				wsID = wsSlug
			}
			if !seenWSIDs[wsID] {
				seenWSIDs[wsID] = true
				wsIDs = append(wsIDs, wsID)
			}
			wsNames = append(wsNames, wsName)
		}
	}

	if len(specs) == 0 {
		return nil, errors.New("no valid workspaces or layers found for multi-workspace graph")
	}

	compositeID := ""
	if len(wsIDs) == 1 {
		compositeID = wsIDs[0]
	} else {
		compositeID = "multi:" + strings.Join(wsIDs, "+")
	}

	compositeName := formatMultiWorkspaceTitle(wsNames)
	return buildFederatedGraphFromSpecs(compositeID, compositeName, firstBase, wsIDs, specs, eng)
}

// SimulateFederatedImpact computes the cross-project blast radius of modifying a node, file,
// symbol, or HTTP route in a federated / multi-workspace graph. For example, targeting a
// backend route or backend handler file traces impact across API edges into downstream
// frontend services and UI components in other repositories.
func SimulateFederatedImpact(fed *FederatedGraphSummary, targetNodeID string, maxDepth int) ImpactReport {
	effectiveDepth := maxDepth
	if effectiveDepth <= 0 {
		effectiveDepth = federatedImpactDefaultMaxDepth
	}
	if effectiveDepth < impactMinMaxHops {
		effectiveDepth = impactMinMaxHops
	}
	if effectiveDepth > impactMaxMaxHops {
		effectiveDepth = impactMaxMaxHops
	}

	target := strings.TrimSpace(targetNodeID)
	empty := ImpactReport{
		Targets:         []string{},
		ResolvedSeeds:   []GraphNode{},
		MaxHops:         effectiveDepth,
		RiskLevel:       "low",
		RiskScore:       0,
		AffectedNodes:   []ImpactedNode{},
		AffectedRoutes:  []GraphNode{},
		AffectedTests:   []GraphNode{},
		CoChangeFiles:   []string{},
		AffectedSubsys:  []string{},
		RecommendedCmds: []string{},
	}
	if target != "" && !config.IsProtectedPath(target) {
		empty.Targets = []string{target}
	}

	if fed == nil || fed.Unified == nil || len(fed.Unified.Nodes) == 0 || len(empty.Targets) == 0 {
		empty.Summary = "Keine Zielknoten für die Cross-Projekt-Impact-Analyse gefunden."
		return empty
	}

	// Build a shallow working view of Unified that guarantees any cross-project API links
	// discovered in fed.APIConnections are traversable during BFS without mutating fed.Unified.
	workingGraph := buildFederatedImpactWorkingGraph(fed)

	seedIDs := resolveFederatedImpactSeeds(workingGraph, target)
	if len(seedIDs) == 0 {
		empty.Summary = fmt.Sprintf("Zielknoten %q konnte im Multi-Projekt-Graph nicht aufgelöst werden.", target)
		return empty
	}

	report := AnalyzeImpact(workingGraph, seedIDs, effectiveDepth)
	report.Targets = []string{target}

	// Map layerID -> human-readable layer name for clear cross-project reporting.
	layerNameByID := make(map[string]string, len(fed.Layers))
	for _, lg := range fed.Layers {
		name := strings.TrimSpace(lg.LayerName)
		if name == "" {
			name = lg.LayerID
		}
		layerNameByID[lg.LayerID] = name
	}

	seedLayers := make(map[string]bool)
	impactedLayers := make(map[string]bool)
	externalLayers := make(map[string]bool)

	for _, seed := range report.ResolvedSeeds {
		if lid, _ := splitFederatedNodeID(seed.ID); lid != "" {
			seedLayers[lid] = true
			impactedLayers[lid] = true
		}
	}
	for _, affected := range report.AffectedNodes {
		if lid, _ := splitFederatedNodeID(affected.Node.ID); lid != "" {
			impactedLayers[lid] = true
			if !seedLayers[lid] {
				externalLayers[lid] = true
			}
		}
	}

	// Ensure every impacted project/layer is reflected in AffectedSubsys.
	subsysSeen := make(map[string]bool, len(report.AffectedSubsys)+len(impactedLayers))
	for _, s := range report.AffectedSubsys {
		subsysSeen[s] = true
	}
	for lid := range impactedLayers {
		if !subsysSeen[lid] {
			subsysSeen[lid] = true
			report.AffectedSubsys = append(report.AffectedSubsys, lid)
		}
	}
	sort.Strings(report.AffectedSubsys)

	// Boost risk score when changes ripple across repository/project boundaries.
	if len(externalLayers) > 0 {
		crossBonus := min(20, len(externalLayers)*10)
		report.RiskScore = min(100, report.RiskScore+crossBonus)
		report.RiskLevel = impactRiskLevelFromScore(report.RiskScore)
	}

	// Enrich summary with explicit cross-project blast radius context.
	report.Summary = buildFederatedImpactSummary(report, seedLayers, externalLayers, layerNameByID)
	return report
}

func buildFederatedImpactWorkingGraph(fed *FederatedGraphSummary) *CodeGraphSummary {
	base := fed.Unified
	if fed.APIConnections == nil || len(fed.APIConnections.Endpoints) == 0 {
		return base
	}

	nodeSet := make(map[string]bool, len(base.Nodes))
	for _, n := range base.Nodes {
		nodeSet[n.ID] = true
	}

	type edgeKey struct{ from, to, rel string }
	existingEdges := make(map[edgeKey]bool, len(base.Edges))
	for _, e := range base.Edges {
		existingEdges[edgeKey{from: e.From, to: e.To, rel: e.Relation}] = true
	}

	var extraEdges []GraphEdge
	for _, ep := range fed.APIConnections.Endpoints {
		if ep.GraphNodeID == "" || !nodeSet[ep.GraphNodeID] {
			continue
		}
		for _, caller := range ep.FrontendCallers {
			if caller.File == "" {
				continue
			}
			callerNodeID := caller.File
			if caller.Layer != "" {
				callerNodeID = namespaceNodeID(caller.Layer, caller.File)
			}
			if !nodeSet[callerNodeID] || callerNodeID == ep.GraphNodeID {
				continue
			}
			rel := "CALLS"
			if caller.Status == "method_mismatch" {
				rel = "REFERENCES"
			}
			if existingEdges[edgeKey{from: callerNodeID, to: ep.GraphNodeID, rel: "CALLS"}] ||
				existingEdges[edgeKey{from: callerNodeID, to: ep.GraphNodeID, rel: "REFERENCES"}] {
				continue
			}
			existingEdges[edgeKey{from: callerNodeID, to: ep.GraphNodeID, rel: rel}] = true
			extraEdges = append(extraEdges, GraphEdge{
				From:       callerNodeID,
				To:         ep.GraphNodeID,
				Relation:   rel,
				Confidence: "INFERRED",
				Weight:     1.0,
			})
		}
	}

	if len(extraEdges) == 0 {
		return base
	}

	cp := *base
	cp.Edges = make([]GraphEdge, 0, len(base.Edges)+len(extraEdges))
	cp.Edges = append(cp.Edges, base.Edges...)
	cp.Edges = append(cp.Edges, extraEdges...)
	cp.EdgeCount = len(cp.Edges)
	return &cp
}

func resolveFederatedImpactSeeds(g *CodeGraphSummary, target string) []string {
	q := strings.TrimSpace(target)
	if g == nil || q == "" {
		return nil
	}

	// Support APIConnectionMap endpoint IDs ("api:GET /api/orders" -> "GET /api/orders").
	qNoAPIPrefix := strings.TrimPrefix(q, "api:")
	qLower := strings.ToLower(q)
	qNoAPILower := strings.ToLower(qNoAPIPrefix)

	// 1. Exact node ID match (case-sensitive, then case-insensitive).
	for _, n := range g.Nodes {
		if n.ID == q {
			return []string{n.ID}
		}
	}
	for _, n := range g.Nodes {
		if strings.ToLower(n.ID) == qLower {
			return []string{n.ID}
		}
	}

	// 2. Exact un-namespaced suffix match (e.g. "internal/orders/handler.go" or "route:GET /api/orders").
	var exactSuffix []string
	for _, n := range g.Nodes {
		_, rawID := splitFederatedNodeID(n.ID)
		if rawID != "" && (strings.EqualFold(rawID, q) || strings.EqualFold(rawID, qNoAPIPrefix)) {
			exactSuffix = append(exactSuffix, n.ID)
		}
	}
	if len(exactSuffix) > 0 {
		sort.Strings(exactSuffix)
		return exactSuffix
	}

	// 3. Route matching: "/api/orders", "GET /api/orders", "route:GET /api/orders".
	qMethod, qRoutePath := splitRouteString(strings.TrimPrefix(qNoAPIPrefix, "route:"))
	if qRoutePath != "" {
		qNorm := normalizeRouteTemplate(qRoutePath)
		var routeMatches []string
		for _, n := range g.Nodes {
			if n.Kind != "route" && !strings.Contains(n.ID, "route:") {
				continue
			}
			_, rawID := splitFederatedNodeID(n.ID)
			rawNode := n
			if rawID != "" {
				rawNode.ID = rawID
			}
			rMethod, rPath := parseRouteNodeEndpoint(rawNode)
			if rPath == "" || strings.EqualFold(rMethod, "UI") {
				continue
			}
			if normalizeRouteTemplate(rPath) != qNorm {
				continue
			}
			if qMethod != "" && rMethod != "" && !strings.EqualFold(qMethod, rMethod) {
				continue
			}
			routeMatches = append(routeMatches, n.ID)
		}
		if len(routeMatches) > 0 {
			sort.Strings(routeMatches)
			return routeMatches
		}
	}

	// 4. Exact File or Label match across layers.
	var fileMatches []string
	for _, n := range g.Nodes {
		if (n.File != "" && strings.ToLower(filepath.ToSlash(n.File)) == qLower) ||
			strings.ToLower(n.Label) == qLower ||
			strings.ToLower(n.Label) == qNoAPILower {
			fileMatches = append(fileMatches, n.ID)
		}
	}
	if len(fileMatches) > 0 {
		sort.Strings(fileMatches)
		return fileMatches
	}

	// 5. General fuzzy/symbol fallback via resolveNode.
	if n, ok := resolveNode(g, qNoAPIPrefix); ok {
		return []string{n.ID}
	}
	if qNoAPIPrefix != q {
		if n, ok := resolveNode(g, q); ok {
			return []string{n.ID}
		}
	}
	return nil
}

func splitFederatedNodeID(id string) (layerID, rawID string) {
	if idx := strings.Index(id, "::"); idx > 0 {
		return id[:idx], id[idx+2:]
	}
	return "", id
}

func impactRiskLevelFromScore(score int) string {
	switch {
	case score >= 75:
		return "critical"
	case score >= 50:
		return "high"
	case score >= 25:
		return "medium"
	default:
		return "low"
	}
}

func buildFederatedImpactSummary(
	report ImpactReport,
	seedLayers map[string]bool,
	externalLayers map[string]bool,
	layerNameByID map[string]string,
) string {
	formatLayer := func(lid string) string {
		if name := layerNameByID[lid]; name != "" {
			return name
		}
		return lid
	}

	seedList := make([]string, 0, len(seedLayers))
	for lid := range seedLayers {
		seedList = append(seedList, formatLayer(lid))
	}
	sort.Strings(seedList)

	extList := make([]string, 0, len(externalLayers))
	for lid := range externalLayers {
		extList = append(extList, formatLayer(lid))
	}
	sort.Strings(extList)

	totalProjects := len(seedLayers) + len(externalLayers)
	baseSummary := impactBuildSummary(report)

	if len(externalLayers) > 0 {
		return fmt.Sprintf(
			"Cross-Projekt Impact (%d Projekt(e) betroffen: %s -> %s): %s",
			totalProjects,
			strings.Join(seedList, ", "),
			strings.Join(extList, ", "),
			baseSummary,
		)
	}
	if len(seedList) > 0 {
		return fmt.Sprintf(
			"Projekt-Impact (%d Projekt betroffen: %s): %s",
			len(seedList),
			strings.Join(seedList, ", "),
			baseSummary,
		)
	}
	return baseSummary
}

func sanitizeMultiProjectID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "::", "-")
	var sb strings.Builder
	sb.Grow(len(s))
	lastDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '/' || r == '.':
			sb.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && sb.Len() > 0 {
				sb.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(sb.String(), "-/.")
}

func inferWorkspaceRoleFromMetadata(ws config.Workspace) string {
	combined := strings.ToLower(strings.TrimSpace(ws.Name + " " + ws.Group + " " + strings.Join(ws.Tags, " ")))
	switch {
	case strings.Contains(combined, "frontend") || strings.Contains(combined, "web") || strings.Contains(combined, "client") || strings.Contains(combined, "ui"):
		return "frontend"
	case strings.Contains(combined, "backend") || strings.Contains(combined, "api") || strings.Contains(combined, "server"):
		return "backend"
	case strings.Contains(combined, "shared") || strings.Contains(combined, "common") || strings.Contains(combined, "lib") || strings.Contains(combined, "sdk"):
		return "shared"
	default:
		return ""
	}
}

func formatMultiWorkspaceTitle(names []string) string {
	if len(names) == 0 {
		return "Multi-Projekt Graph"
	}
	if len(names) == 1 {
		return names[0]
	}
	if len(names) <= 4 {
		return strings.Join(names, " + ")
	}
	return fmt.Sprintf("%s (+%d weitere)", strings.Join(names[:3], " + "), len(names)-3)
}
