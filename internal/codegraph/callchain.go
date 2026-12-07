package codegraph

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

const (
	callChainDefaultMaxPaths   = 3
	callChainMinMaxPaths       = 1
	callChainMaxMaxPaths       = 5
	callChainDefaultMaxHops    = 6
	callChainMinMaxHops        = 1
	callChainMaxMaxHops        = 10
	callChainMaxExpandedStates = 12000
	callChainMaxQueuedStates   = 4 * callChainMaxExpandedStates
)

// callChainStructuralRelations lists directed structural dependency edges in priority order
// (lower value = preferred when parallel edges connect the same node pair).
var callChainStructuralRelations = map[string]int{
	"CALLS":      1,
	"ROUTES_TO":  2,
	"INJECTS":    3,
	"IMPORTS":    4,
	"USES_TYPE":  5,
	"REFERENCES": 6,
	"DEFINES":    7,
}

type callChainStep struct {
	nextID   string
	edge     GraphEdge
	priority int
	forward  bool
}

// TraceCallChains resolves fromQuery and toQuery (via resolveNode with symbol owner fallback),
// enumerates up to maxPaths shortest distinct cycle-free call chains within maxHops (directed
// structural edges first, falling back to undirected simple paths), and renders a compact
// Mermaid flowchart LR plus a concise German summary.
func TraceCallChains(g *CodeGraphSummary, idx *GraphIndex, fromQuery, toQuery string, maxPaths, maxHops int) CallChainReport {
	maxPaths = clampOrDefault(maxPaths, callChainDefaultMaxPaths, callChainMinMaxPaths, callChainMaxMaxPaths)
	maxHops = clampOrDefault(maxHops, callChainDefaultMaxHops, callChainMinMaxHops, callChainMaxMaxHops)

	report := CallChainReport{
		From:      strings.TrimSpace(fromQuery),
		To:        strings.TrimSpace(toQuery),
		Found:     false,
		PathCount: 0,
		Paths:     []CallChainPath{},
	}

	if g == nil || len(g.Nodes) == 0 {
		report.Summary = "Kein Graph für Call-Chain-Analyse verfügbar."
		return report
	}
	if report.From == "" || report.To == "" {
		report.Summary = "Start- und Zielknoten müssen für die Call-Chain-Analyse angegeben werden."
		return report
	}

	if idx == nil {
		idx = BuildIndex(g)
	}

	fromNode, okFrom := resolveCallChainTarget(g, idx, report.From)
	toNode, okTo := resolveCallChainTarget(g, idx, report.To)
	if okFrom {
		nCopy := fromNode
		report.FromNode = &nCopy
	}
	if okTo {
		nCopy := toNode
		report.ToNode = &nCopy
	}

	if !okFrom && !okTo {
		report.Summary = fmt.Sprintf("Weder Startknoten %q noch Zielknoten %q konnten im Code-Graph aufgelöst werden.", report.From, report.To)
		return report
	}
	if !okFrom {
		report.Summary = fmt.Sprintf("Startknoten %q konnte im Code-Graph nicht aufgelöst werden.", report.From)
		return report
	}
	if !okTo {
		report.Summary = fmt.Sprintf("Zielknoten %q konnte im Code-Graph nicht aufgelöst werden.", report.To)
		return report
	}

	report.From = fromNode.ID
	report.To = toNode.ID

	if fromNode.ID == toNode.ID {
		label := callChainNodeLabel(fromNode)
		p := CallChainPath{
			Hops:     0,
			Directed: true,
			Nodes:    []GraphNode{fromNode},
			Edges:    []GraphEdge{},
			Summary:  fmt.Sprintf("%s (identischer Start- und Zielknoten)", label),
		}
		report.Found = true
		report.PathCount = 1
		report.Paths = []CallChainPath{p}
		report.Mermaid = renderCallChainMermaid(fromNode.ID, toNode.ID, report.Paths)
		report.Summary = fmt.Sprintf("Start- und Zielknoten sind identisch (%s, 0 Hops).", label)
		return report
	}

	// Phase 1: Directed structural paths (IMPORTS, CALLS, ROUTES_TO, INJECTS, USES_TYPE, REFERENCES, DEFINES).
	paths, capped := enumerateSimplePaths(idx, fromNode.ID, toNode.ID, maxPaths, maxHops, true)

	// Phase 2: Fallback to undirected simple paths if no directed structural chain exists.
	if len(paths) == 0 {
		var cappedUndirected bool
		paths, cappedUndirected = enumerateSimplePaths(idx, fromNode.ID, toNode.ID, maxPaths, maxHops, false)
		capped = capped || cappedUndirected
	}
	if capped {
		report.Truncated = true
		report.TruncationNote = fmt.Sprintf("Pfadsuche nach %d untersuchten bzw. %d vorgemerkten Zwischenpfaden abgebrochen: weitere (auch kürzere alternative) Ketten sind möglich.",
			callChainMaxExpandedStates, callChainMaxQueuedStates)
	}

	if len(paths) == 0 {
		report.Summary = fmt.Sprintf("Keine Call-Chain zwischen %s und %s innerhalb von max. %d Hops gefunden.",
			callChainNodeLabel(fromNode), callChainNodeLabel(toNode), maxHops)
		if capped {
			report.Summary += " " + report.TruncationNote
		}
		return report
	}

	report.Found = true
	report.PathCount = len(paths)
	report.Paths = paths
	report.Mermaid = renderCallChainMermaid(fromNode.ID, toNode.ID, paths)
	report.Summary = formatCallChainReportSummary(fromNode, toNode, paths, maxHops)
	if capped {
		report.Summary += " " + report.TruncationNote
	}
	return report
}

func resolveCallChainTarget(g *CodeGraphSummary, idx *GraphIndex, query string) (GraphNode, bool) {
	if n, ok := resolveNode(g, query); ok {
		return n, true
	}
	if idx != nil {
		symRes := idx.LookupSymbol(query)
		if symRes.Found && len(symRes.OwnerNodes) > 0 {
			return symRes.OwnerNodes[0], true
		}
	}
	return GraphNode{}, false
}

// capped reports that a state budget cut the search short before maxPaths chains were found.
func enumerateSimplePaths(idx *GraphIndex, startID, endID string, maxPaths, maxHops int, directed bool) (found []CallChainPath, capped bool) {
	distToTarget := computeReverseDistances(idx, endID, maxHops, directed)
	if _, reachable := distToTarget[startID]; !reachable {
		return nil, false
	}

	stepCache := make(map[string][]callChainStep)
	getSteps := func(nodeID string) []callChainStep {
		if steps, ok := stepCache[nodeID]; ok {
			return steps
		}
		steps := buildCallChainSteps(idx, nodeID, directed)
		stepCache[nodeID] = steps
		return steps
	}

	type pathState struct {
		nodeIDs []string
		edges   []GraphEdge
	}

	queue := []pathState{{nodeIDs: []string{startID}, edges: nil}}
	seenPathKeys := make(map[string]bool)
	found = make([]CallChainPath, 0, maxPaths)
	popped := 0
	queueFull := false

	for head := 0; head < len(queue) && len(found) < maxPaths && popped < callChainMaxExpandedStates; head++ {
		cur := queue[head]
		popped++

		curHops := len(cur.edges)
		if curHops >= maxHops {
			continue
		}

		lastID := cur.nodeIDs[len(cur.nodeIDs)-1]
		for _, step := range getSteps(lastID) {
			nextID := step.nextID
			// Strictly avoid cycles within any candidate path.
			if slices.Contains(cur.nodeIDs, nextID) {
				continue
			}

			// Exact reverse-BFS reachability pruning.
			remDist, ok := distToTarget[nextID]
			if !ok || curHops+1+remDist > maxHops {
				continue
			}
			// Each pop may enqueue every neighbour; hubs reached via many paths would otherwise exhaust memory.
			if nextID != endID && curHops+1 >= maxHops {
				continue
			}
			if nextID != endID && len(queue) >= callChainMaxQueuedStates {
				queueFull = true
				continue
			}

			nextNodeIDs := make([]string, len(cur.nodeIDs)+1)
			copy(nextNodeIDs, cur.nodeIDs)
			nextNodeIDs[len(cur.nodeIDs)] = nextID

			nextEdges := make([]GraphEdge, len(cur.edges)+1)
			copy(nextEdges, cur.edges)
			nextEdges[len(cur.edges)] = step.edge

			if nextID == endID {
				key := strings.Join(nextNodeIDs, "\x00")
				if !seenPathKeys[key] {
					seenPathKeys[key] = true
					found = append(found, buildCallChainPath(idx, nextNodeIDs, nextEdges, directed))
					if len(found) >= maxPaths {
						break
					}
				}
				continue
			}

			queue = append(queue, pathState{
				nodeIDs: nextNodeIDs,
				edges:   nextEdges,
			})
		}
	}

	unexplored := popped >= callChainMaxExpandedStates && popped < len(queue)
	return found, len(found) < maxPaths && (queueFull || unexplored)
}

// computeReverseDistances runs a bounded reverse BFS from endID up to maxHops so
// forward path enumeration can prune branches that cannot reach endID in time.
func computeReverseDistances(idx *GraphIndex, endID string, maxHops int, directed bool) map[string]int {
	dist := map[string]int{endID: 0}
	queue := []string{endID}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		d := dist[cur]
		if d >= maxHops {
			continue
		}

		// Incoming edges can always step backward toward callers.
		for _, e := range idx.inAdj[cur] {
			if e.From == cur || !callChainEdgeAllowed(e.Relation, directed) {
				continue
			}
			if _, seen := dist[e.From]; !seen {
				dist[e.From] = d + 1
				queue = append(queue, e.From)
			}
		}

		// In undirected fallback mode, outgoing edges can also be traversed backward.
		if !directed {
			for _, e := range idx.outAdj[cur] {
				if e.To == cur || !callChainEdgeAllowed(e.Relation, false) {
					continue
				}
				if _, seen := dist[e.To]; !seen {
					dist[e.To] = d + 1
					queue = append(queue, e.To)
				}
			}
		}
	}

	return dist
}

func callChainEdgeAllowed(rel string, directed bool) bool {
	upper := strings.ToUpper(strings.TrimSpace(rel))
	if directed {
		_, ok := callChainStructuralRelations[upper]
		return ok
	}
	return upper != "" && upper != "CO_CHANGES_WITH"
}

func callChainEdgePriority(rel string) int {
	if p, ok := callChainStructuralRelations[strings.ToUpper(strings.TrimSpace(rel))]; ok {
		return p
	}
	return 99
}

func buildCallChainSteps(idx *GraphIndex, nodeID string, directed bool) []callChainStep {
	bestByNeighbor := make(map[string]callChainStep)

	consider := func(nextID string, e GraphEdge, forward bool) {
		if nextID == nodeID || nextID == "" {
			return
		}
		if _, ok := idx.nodes[nextID]; !ok {
			return
		}
		if !callChainEdgeAllowed(e.Relation, directed) {
			return
		}
		prio := callChainEdgePriority(e.Relation)
		cand := callChainStep{
			nextID:   nextID,
			edge:     e,
			priority: prio,
			forward:  forward,
		}
		prev, exists := bestByNeighbor[nextID]
		if !exists || isBetterCallChainStep(cand, prev) {
			bestByNeighbor[nextID] = cand
		}
	}

	for _, e := range idx.outAdj[nodeID] {
		consider(e.To, e, true)
	}
	if !directed {
		for _, e := range idx.inAdj[nodeID] {
			consider(e.From, e, false)
		}
	}

	steps := make([]callChainStep, 0, len(bestByNeighbor))
	for _, s := range bestByNeighbor {
		steps = append(steps, s)
	}

	sort.Slice(steps, func(i, j int) bool {
		if steps[i].priority != steps[j].priority {
			return steps[i].priority < steps[j].priority
		}
		if steps[i].forward != steps[j].forward {
			return steps[i].forward
		}
		ni := idx.nodes[steps[i].nextID]
		nj := idx.nodes[steps[j].nextID]
		if ni.PageRank != nj.PageRank {
			return ni.PageRank > nj.PageRank
		}
		if ni.Degree != nj.Degree {
			return ni.Degree > nj.Degree
		}
		return steps[i].nextID < steps[j].nextID
	})

	return steps
}

func isBetterCallChainStep(cand, prev callChainStep) bool {
	if cand.priority != prev.priority {
		return cand.priority < prev.priority
	}
	if cand.forward != prev.forward {
		return cand.forward
	}
	return cand.edge.Relation < prev.edge.Relation
}

func buildCallChainPath(idx *GraphIndex, nodeIDs []string, edges []GraphEdge, directed bool) CallChainPath {
	nodes := make([]GraphNode, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		if n, ok := idx.nodes[id]; ok {
			nodes = append(nodes, n)
		} else {
			nodes = append(nodes, GraphNode{ID: id, Label: id})
		}
	}

	edgesCopy := make([]GraphEdge, len(edges))
	copy(edgesCopy, edges)

	var sb strings.Builder
	for i, n := range nodes {
		if i > 0 {
			e := edgesCopy[i-1]
			rel := strings.TrimSpace(e.Relation)
			if rel == "" {
				rel = "LINK"
			}
			if e.From == nodes[i-1].ID && e.To == n.ID {
				fmt.Fprintf(&sb, " --[%s]--> ", rel)
			} else {
				fmt.Fprintf(&sb, " <--[%s]-- ", rel)
			}
		}
		sb.WriteString(callChainNodeLabel(n))
	}

	return CallChainPath{
		Hops:     len(edgesCopy),
		Directed: directed,
		Nodes:    nodes,
		Edges:    edgesCopy,
		Summary:  sb.String(),
	}
}

func renderCallChainMermaid(fromID, toID string, paths []CallChainPath) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	if len(paths) == 0 {
		return b.String()
	}

	nodeOrder := make([]GraphNode, 0)
	nodeAlias := make(map[string]string)

	registerNode := func(n GraphNode) {
		if _, exists := nodeAlias[n.ID]; exists {
			return
		}
		nodeAlias[n.ID] = fmt.Sprintf("n%d", len(nodeOrder))
		nodeOrder = append(nodeOrder, n)
	}

	for _, p := range paths {
		for _, n := range p.Nodes {
			registerNode(n)
		}
	}

	for _, n := range nodeOrder {
		alias := nodeAlias[n.ID]
		label := sanitizeMermaidLabel(callChainNodeLabel(n))
		if n.ID == fromID || n.ID == toID {
			fmt.Fprintf(&b, "  %s([\"%s\"])\n", alias, label)
		} else {
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", alias, label)
		}
	}

	type edgeKey struct {
		from, to, rel string
		directed      bool
	}
	seenEdges := make(map[edgeKey]bool)
	for _, p := range paths {
		for _, e := range p.Edges {
			fromAlias, okF := nodeAlias[e.From]
			toAlias, okT := nodeAlias[e.To]
			if !okF || !okT {
				continue
			}
			ek := edgeKey{from: e.From, to: e.To, rel: e.Relation, directed: p.Directed}
			if seenEdges[ek] {
				continue
			}
			seenEdges[ek] = true
			rel := sanitizeMermaidRelation(e.Relation)
			if p.Directed {
				if rel != "" {
					fmt.Fprintf(&b, "  %s -->|%s| %s\n", fromAlias, rel, toAlias)
				} else {
					fmt.Fprintf(&b, "  %s --> %s\n", fromAlias, toAlias)
				}
			} else {
				if rel != "" {
					fmt.Fprintf(&b, "  %s -.->|%s| %s\n", fromAlias, rel, toAlias)
				} else {
					fmt.Fprintf(&b, "  %s -.-> %s\n", fromAlias, toAlias)
				}
			}
		}
	}

	if startAlias, ok := nodeAlias[fromID]; ok {
		fmt.Fprintf(&b, "  style %s fill:#0ea5e9,color:#fff,stroke:#0284c7,stroke-width:2px\n", startAlias)
	}
	if endAlias, ok := nodeAlias[toID]; ok && toID != fromID {
		fmt.Fprintf(&b, "  style %s fill:#10b981,color:#fff,stroke:#059669,stroke-width:2px\n", endAlias)
	}

	return b.String()
}

func formatCallChainReportSummary(fromNode, toNode GraphNode, paths []CallChainPath, maxHops int) string {
	fromLabel := callChainNodeLabel(fromNode)
	toLabel := callChainNodeLabel(toNode)
	minHops := paths[0].Hops
	maxFoundHops := paths[len(paths)-1].Hops
	for _, p := range paths {
		if p.Hops < minHops {
			minHops = p.Hops
		}
		if p.Hops > maxFoundHops {
			maxFoundHops = p.Hops
		}
	}

	if paths[0].Directed {
		if len(paths) == 1 {
			return fmt.Sprintf("1 gerichtete Call-Chain von %s nach %s gefunden (%d Hops).",
				fromLabel, toLabel, minHops)
		}
		if minHops == maxFoundHops {
			return fmt.Sprintf("%d gerichtete Call-Chains von %s nach %s gefunden (je %d Hops).",
				len(paths), fromLabel, toLabel, minHops)
		}
		return fmt.Sprintf("%d gerichtete Call-Chains von %s nach %s gefunden (%d–%d Hops).",
			len(paths), fromLabel, toLabel, minHops, maxFoundHops)
	}

	if len(paths) == 1 {
		return fmt.Sprintf("1 ungerichteter Architektur-Pfad zwischen %s und %s gefunden (%d Hops; kein gerichteter Pfad bis %d Hops).",
			fromLabel, toLabel, minHops, maxHops)
	}
	return fmt.Sprintf("%d ungerichtete Architektur-Pfade zwischen %s und %s gefunden (%d–%d Hops; kein gerichteter Pfad bis %d Hops).",
		len(paths), fromLabel, toLabel, minHops, maxFoundHops, maxHops)
}

func callChainNodeLabel(n GraphNode) string {
	if s := strings.TrimSpace(n.Label); s != "" {
		return s
	}
	return n.ID
}
