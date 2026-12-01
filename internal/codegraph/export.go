package codegraph

import (
	"fmt"
	"sort"
	"strings"
)

const (
	exportDefaultMaxNodes = 50
	exportMinMaxNodes     = 5
	exportMaxMaxNodes     = 150
	exportDefaultMaxHops  = 2
	exportMarkdownMaxHubs = 10
	exportMarkdownMaxEdge = 25
)

// ExportGraph renders the Code Knowledge Graph (or a focused/subsystem slice) as a
// Mermaid flowchart, Graphviz DOT digraph, or compact AI-ready Markdown Architecture Digest.
func ExportGraph(g *CodeGraphSummary, opts ExportOptions) ExportResult {
	format := normalizeExportFormat(opts.Format)
	maxNodes := clampExportMaxNodes(opts.MaxNodes)
	maxHops := clampSubgraphHops(opts.MaxHops)
	clusterBy := normalizeExportClusterBy(opts.ClusterBy)
	relFilter := buildRelationFilter(opts.Relations)

	res := ExportResult{
		Format:    format,
		NodeCount: 0,
		EdgeCount: 0,
		Content:   "",
		Truncated: false,
	}

	if g == nil || len(g.Nodes) == 0 {
		switch format {
		case "dot":
			res.Content = "digraph ZenitCodeGraph {\n  rankdir=LR;\n}\n"
		case "markdown":
			res.Content = "# Architecture Digest\n\nKeine Knoten im Code-Graph vorhanden.\n"
		default:
			res.Content = "flowchart LR\n"
		}
		return res
	}

	nodes, edges, truncated := selectExportSlice(g, opts, maxNodes, maxHops, relFilter)
	res.NodeCount = len(nodes)
	res.EdgeCount = len(edges)
	res.Truncated = truncated

	var commState *communityDetectionState
	if clusterBy == "community" || format == "markdown" {
		st := detectCommunitiesInternal(g)
		commState = &st
	}

	switch format {
	case "dot":
		res.Content = renderDOTDiagram(g, nodes, edges, clusterBy, commState)
	case "markdown":
		res.Content = renderMarkdownDigest(g, opts, nodes, edges, truncated, clusterBy, commState)
	default:
		res.Content = renderMermaidDiagram(g, nodes, edges, clusterBy, commState)
	}

	return res
}

func normalizeExportFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dot":
		return "dot"
	case "markdown", "md":
		return "markdown"
	default:
		return "mermaid"
	}
}

func normalizeExportClusterBy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "community":
		return "community"
	case "none":
		return "none"
	default:
		return "subsystem"
	}
}

func clampExportMaxNodes(v int) int {
	if v <= 0 {
		return exportDefaultMaxNodes
	}
	if v < exportMinMaxNodes {
		return exportMinMaxNodes
	}
	if v > exportMaxMaxNodes {
		return exportMaxMaxNodes
	}
	return v
}

func selectExportSlice(g *CodeGraphSummary, opts ExportOptions, maxNodes, maxHops int, relFilter map[string]bool) ([]GraphNode, []GraphEdge, bool) {
	focus := strings.TrimSpace(opts.Focus)
	subsystem := strings.TrimSpace(opts.Subsystem)

	// Case 1: Focused k-hop neighborhood via ExtractSubgraph.
	if focus != "" {
		subMax := maxNodes
		if subMax > subgraphMaxMaxNodes {
			subMax = subgraphMaxMaxNodes
		}
		sub := ExtractSubgraph(g, nil, SubgraphRequest{
			Seeds:     []string{focus},
			Direction: "both",
			MaxHops:   maxHops,
			MaxNodes:  subMax,
			Relations: opts.Relations,
		})
		truncated := false
		if len(sub.Nodes) >= subMax {
			inSub := make(map[string]bool, len(sub.Nodes))
			for _, n := range sub.Nodes {
				inSub[n.ID] = true
			}
			for _, e := range g.Edges {
				if !relationAllowed(e.Relation, relFilter) {
					continue
				}
				if (inSub[e.From] && !inSub[e.To]) || (!inSub[e.From] && inSub[e.To]) {
					truncated = true
					break
				}
			}
		}
		return sub.Nodes, sub.Edges, truncated
	}

	// Case 2: Subsystem slice + 1-hop boundary neighbors up to maxNodes.
	if subsystem != "" {
		subLower := strings.ToLower(subsystem)
		nodeByID := make(map[string]GraphNode, len(g.Nodes))
		matched := make([]GraphNode, 0)
		for _, n := range g.Nodes {
			nodeByID[n.ID] = n
			if strings.EqualFold(strings.TrimSpace(n.Subsystem), subsystem) {
				matched = append(matched, n)
			}
		}
		if len(matched) == 0 {
			for _, n := range g.Nodes {
				ns := strings.ToLower(strings.TrimSpace(n.Subsystem))
				if ns != "" && (strings.HasPrefix(ns, subLower+"/") || strings.Contains(ns, subLower)) {
					matched = append(matched, n)
				}
			}
		}

		sortNodesByAuthority(matched)
		truncated := false
		selectedMap := make(map[string]GraphNode, maxNodes)
		if len(matched) > maxNodes {
			matched = matched[:maxNodes]
			truncated = true
		}
		for _, n := range matched {
			selectedMap[n.ID] = n
		}

		// Add 1-hop boundary neighbors if room remains.
		if len(selectedMap) < maxNodes && len(selectedMap) > 0 {
			boundaryMap := make(map[string]GraphNode)
			for _, e := range g.Edges {
				if !relationAllowed(e.Relation, relFilter) {
					continue
				}
				_, fromIn := selectedMap[e.From]
				_, toIn := selectedMap[e.To]
				if fromIn && !toIn {
					if n, ok := nodeByID[e.To]; ok {
						boundaryMap[n.ID] = n
					}
				} else if toIn && !fromIn {
					if n, ok := nodeByID[e.From]; ok {
						boundaryMap[n.ID] = n
					}
				}
			}
			boundary := make([]GraphNode, 0, len(boundaryMap))
			for _, n := range boundaryMap {
				boundary = append(boundary, n)
			}
			sortNodesByAuthority(boundary)
			rem := maxNodes - len(selectedMap)
			if len(boundary) > rem {
				boundary = boundary[:rem]
				truncated = true
			}
			for _, n := range boundary {
				selectedMap[n.ID] = n
			}
		}

		nodes := make([]GraphNode, 0, len(selectedMap))
		for _, n := range selectedMap {
			nodes = append(nodes, n)
		}
		sortNodesByAuthority(nodes)
		edges := collectInducedEdges(g.Edges, selectedMap, relFilter)
		return nodes, edges, truncated
	}

	// Case 3: Global top-N nodes by authority (excluding noisy docs if code nodes dominate).
	codeCount := 0
	for _, n := range g.Nodes {
		if !strings.EqualFold(n.Kind, "doc") {
			codeCount++
		}
	}
	excludeDocs := codeCount > 0 && codeCount*2 >= len(g.Nodes)

	candidates := make([]GraphNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if excludeDocs && strings.EqualFold(n.Kind, "doc") {
			continue
		}
		candidates = append(candidates, n)
	}
	if len(candidates) == 0 {
		candidates = append(candidates, g.Nodes...)
	}

	sortNodesByAuthority(candidates)
	truncated := false
	if len(candidates) > maxNodes {
		candidates = candidates[:maxNodes]
		truncated = true
	}

	selectedMap := make(map[string]GraphNode, len(candidates))
	for _, n := range candidates {
		selectedMap[n.ID] = n
	}
	edges := collectInducedEdges(g.Edges, selectedMap, relFilter)
	return candidates, edges, truncated
}

func collectInducedEdges(allEdges []GraphEdge, selected map[string]GraphNode, relFilter map[string]bool) []GraphEdge {
	type edgeKey struct {
		from, to, rel string
	}
	seen := make(map[edgeKey]bool)
	edges := make([]GraphEdge, 0)
	for _, e := range allEdges {
		if _, ok := selected[e.From]; !ok {
			continue
		}
		if _, ok := selected[e.To]; !ok {
			continue
		}
		if !relationAllowed(e.Relation, relFilter) {
			continue
		}
		ek := edgeKey{from: e.From, to: e.To, rel: e.Relation}
		if seen[ek] {
			continue
		}
		seen[ek] = true
		edges = append(edges, e)
	}
	sortGraphEdges(edges)
	return edges
}

type exportCluster struct {
	key   string
	label string
	nodes []GraphNode
}

func buildExportClusters(nodes []GraphNode, clusterBy string, commState *communityDetectionState) []exportCluster {
	if clusterBy == "none" || len(nodes) == 0 {
		return nil
	}

	groupMap := make(map[string]*exportCluster)
	for _, n := range nodes {
		var key, label string
		if clusterBy == "community" && commState != nil {
			if cid, ok := commState.nodeToComm[n.ID]; ok {
				key = cid
				label = commState.commLabels[cid]
				if label == "" {
					label = cid
				}
			} else {
				key = "other"
				label = "other"
			}
		} else {
			sub := strings.TrimSpace(n.Subsystem)
			if sub == "" {
				sub = "root"
			}
			key = sub
			label = sub
		}

		c, exists := groupMap[key]
		if !exists {
			c = &exportCluster{key: key, label: label}
			groupMap[key] = c
		}
		c.nodes = append(c.nodes, n)
	}

	clusters := make([]exportCluster, 0, len(groupMap))
	for _, c := range groupMap {
		sortNodesByAuthority(c.nodes)
		clusters = append(clusters, *c)
	}
	sort.Slice(clusters, func(i, j int) bool {
		if len(clusters[i].nodes) != len(clusters[j].nodes) {
			return len(clusters[i].nodes) > len(clusters[j].nodes)
		}
		return clusters[i].key < clusters[j].key
	})
	return clusters
}

func renderMermaidDiagram(_ *CodeGraphSummary, nodes []GraphNode, edges []GraphEdge, clusterBy string, commState *communityDetectionState) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	if len(nodes) == 0 {
		return b.String()
	}

	sortedNodes := make([]GraphNode, len(nodes))
	copy(sortedNodes, nodes)
	sortNodesByAuthority(sortedNodes)

	nodeIDMap := make(map[string]string, len(sortedNodes))
	for i, n := range sortedNodes {
		nodeIDMap[n.ID] = fmt.Sprintf("n%d", i)
	}

	clusters := buildExportClusters(sortedNodes, clusterBy, commState)
	if len(clusters) > 0 {
		for ci, cl := range clusters {
			fmt.Fprintf(&b, "  subgraph c%d[\"%s\"]\n", ci, sanitizeMermaidLabel(cl.label))
			for _, n := range cl.nodes {
				fmt.Fprintf(&b, "    %s[\"%s\"]\n", nodeIDMap[n.ID], formatExportNodeLabel(n))
			}
			b.WriteString("  end\n")
		}
	} else {
		for _, n := range sortedNodes {
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", nodeIDMap[n.ID], formatExportNodeLabel(n))
		}
	}

	for _, e := range edges {
		fromID, okF := nodeIDMap[e.From]
		toID, okT := nodeIDMap[e.To]
		if !okF || !okT {
			continue
		}
		rel := sanitizeMermaidRelation(e.Relation)
		if rel != "" {
			fmt.Fprintf(&b, "  %s -->|%s| %s\n", fromID, rel, toID)
		} else {
			fmt.Fprintf(&b, "  %s --> %s\n", fromID, toID)
		}
	}

	return b.String()
}

func renderDOTDiagram(_ *CodeGraphSummary, nodes []GraphNode, edges []GraphEdge, clusterBy string, commState *communityDetectionState) string {
	var b strings.Builder
	b.WriteString("digraph ZenitCodeGraph {\n")
	b.WriteString("  rankdir=LR;\n")
	b.WriteString("  node [shape=box, style=rounded, fontname=\"Helvetica\"];\n")

	if len(nodes) == 0 {
		b.WriteString("}\n")
		return b.String()
	}

	sortedNodes := make([]GraphNode, len(nodes))
	copy(sortedNodes, nodes)
	sortNodesByAuthority(sortedNodes)

	nodeIDMap := make(map[string]string, len(sortedNodes))
	for i, n := range sortedNodes {
		nodeIDMap[n.ID] = fmt.Sprintf("n%d", i)
	}

	clusters := buildExportClusters(sortedNodes, clusterBy, commState)
	if len(clusters) > 0 {
		for ci, cl := range clusters {
			fmt.Fprintf(&b, "  subgraph cluster_%d {\n", ci)
			fmt.Fprintf(&b, "    label=\"%s\";\n", escapeDOTString(cl.label))
			for _, n := range cl.nodes {
				fmt.Fprintf(&b, "    %s [label=\"%s\"];\n", nodeIDMap[n.ID], escapeDOTString(formatExportNodeLabel(n)))
			}
			b.WriteString("  }\n")
		}
	} else {
		for _, n := range sortedNodes {
			fmt.Fprintf(&b, "  %s [label=\"%s\"];\n", nodeIDMap[n.ID], escapeDOTString(formatExportNodeLabel(n)))
		}
	}

	for _, e := range edges {
		fromID, okF := nodeIDMap[e.From]
		toID, okT := nodeIDMap[e.To]
		if !okF || !okT {
			continue
		}
		rel := strings.TrimSpace(e.Relation)
		if rel != "" {
			fmt.Fprintf(&b, "  %s -> %s [label=\"%s\"];\n", fromID, toID, escapeDOTString(rel))
		} else {
			fmt.Fprintf(&b, "  %s -> %s;\n", fromID, toID)
		}
	}

	b.WriteString("}\n")
	return b.String()
}

func renderMarkdownDigest(g *CodeGraphSummary, opts ExportOptions, nodes []GraphNode, edges []GraphEdge, truncated bool, clusterBy string, commState *communityDetectionState) string {
	var b strings.Builder
	b.WriteString("# Architecture Digest\n\n")

	scope := "Gesamt-Repository"
	if f := strings.TrimSpace(opts.Focus); f != "" {
		scope = fmt.Sprintf("Fokus `%s`", f)
	} else if s := strings.TrimSpace(opts.Subsystem); s != "" {
		scope = fmt.Sprintf("Subsystem `%s`", s)
	}
	fmt.Fprintf(&b, "- **Scope:** %s\n", scope)
	fmt.Fprintf(&b, "- **Graph-Gesamt:** %d Dateien, %d Knoten, %d Kanten, %d Subsysteme\n",
		g.FileCount, len(g.Nodes), len(g.Edges), len(g.Subsystems))
	truncLabel := ""
	if truncated {
		truncLabel = " (gekürzt)"
	}
	fmt.Fprintf(&b, "- **Export-Auswahl:** %d Knoten, %d Kanten%s\n", len(nodes), len(edges), truncLabel)

	if g.Analytics != nil {
		fmt.Fprintf(&b, "- **Architektur-Health:** Note **%s** (%d/100) | Zyklen: %d | Orphans: %d | Test-Coverage-Hint: %.1f%%\n",
			g.Analytics.HealthGrade,
			g.Analytics.HealthScore,
			g.Analytics.CycleCount,
			len(g.Analytics.Orphans),
			g.Analytics.TestCoverageHint,
		)
	}

	if commState != nil && commState.report.CommunityCount > 0 {
		rep := commState.report
		b.WriteString("\n## Communities\n\n")
		fmt.Fprintf(&b, "%s\n\n", rep.Summary)
		b.WriteString("| ID | Subsystem | Knoten | Kohäsion | Top-Knoten |\n")
		b.WriteString("| --- | --- | ---: | ---: | --- |\n")
		limit := len(rep.Communities)
		if limit > 10 {
			limit = 10
		}
		for i := 0; i < limit; i++ {
			c := rep.Communities[i]
			topStr := strings.Join(c.TopNodes, ", ")
			if topStr == "" {
				topStr = "-"
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %.2f | %s |\n",
				c.ID, c.DominantSub, c.NodeCount, c.Cohesion, topStr)
		}
		if len(rep.MisplacedFiles) > 0 {
			b.WriteString("\n### Potenziell falsch platzierte Dateien\n")
			mLimit := len(rep.MisplacedFiles)
			if mLimit > 5 {
				mLimit = 5
			}
			for i := 0; i < mLimit; i++ {
				mf := rep.MisplacedFiles[i]
				fmt.Fprintf(&b, "- `%s` (%s -> %s, %.0f%%): %s\n",
					mf.File, mf.CurrentSubsystem, mf.SuggestedSubsystem, mf.ExternalAffinity*100.0, mf.Reason)
			}
		}
	}

	// Subsystems breakdown from selected slice (or global subsystems).
	clusters := buildExportClusters(nodes, "subsystem", nil)
	if len(clusters) > 0 && clusterBy != "community" {
		b.WriteString("\n## Subsysteme\n\n")
		b.WriteString("| Subsystem | Knoten | Top-Knoten |\n")
		b.WriteString("| --- | ---: | --- |\n")
		limit := len(clusters)
		if limit > 12 {
			limit = 12
		}
		for i := 0; i < limit; i++ {
			cl := clusters[i]
			topN := len(cl.nodes)
			if topN > 3 {
				topN = 3
			}
			names := make([]string, 0, topN)
			for k := 0; k < topN; k++ {
				names = append(names, cl.nodes[k].ID)
			}
			fmt.Fprintf(&b, "| %s | %d | %s |\n", cl.label, len(cl.nodes), strings.Join(names, ", "))
		}
	}

	// Top Hubs
	if len(nodes) > 0 {
		sorted := make([]GraphNode, len(nodes))
		copy(sorted, nodes)
		sortNodesByAuthority(sorted)
		hubLimit := len(sorted)
		if hubLimit > exportMarkdownMaxHubs {
			hubLimit = exportMarkdownMaxHubs
		}
		b.WriteString("\n## Top Hubs\n\n")
		b.WriteString("| Knoten | Typ | Subsystem | Grad | PageRank |\n")
		b.WriteString("| --- | --- | --- | ---: | ---: |\n")
		for i := 0; i < hubLimit; i++ {
			n := sorted[i]
			sub := n.Subsystem
			if sub == "" {
				sub = "root"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %d | %.4f |\n",
				n.ID, n.Kind, sub, n.Degree, n.PageRank)
		}
	}

	// Key Edges
	if len(edges) > 0 {
		b.WriteString("\n## Wichtige Kanten\n\n")
		edgeLimit := len(edges)
		if edgeLimit > exportMarkdownMaxEdge {
			edgeLimit = exportMarkdownMaxEdge
		}
		for i := 0; i < edgeLimit; i++ {
			e := edges[i]
			fmt.Fprintf(&b, "- `%s` --[%s]--> `%s`\n", e.From, e.Relation, e.To)
		}
	}

	return b.String()
}

func formatExportNodeLabel(n GraphNode) string {
	base := strings.TrimSpace(n.Label)
	if base == "" {
		base = n.ID
	}
	base = sanitizeMermaidLabel(base)
	if n.PageRank > 0 {
		return fmt.Sprintf("%s (PR %.2f)", base, n.PageRank)
	}
	if n.Degree > 0 {
		return fmt.Sprintf("%s (deg %d)", base, n.Degree)
	}
	return base
}

func sanitizeMermaidLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "node"
	}
	replacer := strings.NewReplacer(
		"\r", " ",
		"\n", " ",
		"\t", " ",
		"\"", "'",
		"<", "",
		">", "",
		"[", "(",
		"]", ")",
		"{", "(",
		"}", ")",
		"|", "/",
		"`", "",
	)
	s = replacer.Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "node"
	}
	return s
}

func sanitizeMermaidRelation(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var out strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == ':' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func escapeDOTString(raw string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"\r", " ",
		"\n", " ",
		"\t", " ",
	)
	return strings.TrimSpace(replacer.Replace(raw))
}
