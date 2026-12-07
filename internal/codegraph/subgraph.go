package codegraph

import (
	"fmt"
	"sort"
	"strings"
)

const (
	subgraphDefaultMaxHops  = 2
	subgraphMinMaxHops      = 1
	subgraphMaxMaxHops      = 4
	subgraphDefaultMaxNodes = 40
	subgraphMinMaxNodes     = 5
	subgraphMaxMaxNodes     = 120
)

// ExtractSubgraph extracts a focused k-hop dependency subgraph around one or more seed nodes
// using BFS in the requested direction ("both", "callers", "callees"), computes entry/leaf
// nodes, and renders a Mermaid diagram plus German summary.
func ExtractSubgraph(g *CodeGraphSummary, idx *GraphIndex, req SubgraphRequest) SubgraphResult {
	direction := normalizeSubgraphDirection(req.Direction)
	maxHops := clampOrDefault(req.MaxHops, subgraphDefaultMaxHops, subgraphMinMaxHops, subgraphMaxMaxHops)
	maxNodes := clampOrDefault(req.MaxNodes, subgraphDefaultMaxNodes, subgraphMinMaxNodes, subgraphMaxMaxNodes)

	res := SubgraphResult{
		Seeds:       []GraphNode{},
		Direction:   direction,
		MaxHops:     maxHops,
		Nodes:       []GraphNode{},
		Edges:       []GraphEdge{},
		EntryPoints: []string{},
		LeafNodes:   []string{},
		Mermaid:     "flowchart LR\n",
		Summary:     "Kein Graph für Subgraph-Extraktion verfügbar.",
	}

	if g == nil || len(g.Nodes) == 0 {
		return res
	}
	if idx == nil {
		idx = BuildIndex(g)
	}

	relFilter := buildRelationFilter(req.Relations)

	// 1. Resolve seeds deterministically and deduplicate while preserving input order.
	seenSeeds := make(map[string]bool, len(req.Seeds))
	seeds := make([]GraphNode, 0, len(req.Seeds))
	for i, rawSeed := range req.Seeds {
		// resolveNode scans the whole graph; seeds past maxNodes could never be selected anyway.
		if i >= maxNodes {
			break
		}
		seedNode, ok := resolveNode(g, rawSeed)
		if !ok || seenSeeds[seedNode.ID] {
			continue
		}
		seenSeeds[seedNode.ID] = true
		seeds = append(seeds, seedNode)
	}

	var notes []string
	if skipped := len(req.Seeds) - maxNodes; skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d Startknoten über dem Knotenlimit von %d ignoriert", skipped, maxNodes))
	}
	if len(seeds) == 0 {
		res.Summary = "Keine passenden Startknoten im Code-Graph gefunden."
		return res
	}
	res.Seeds = seeds

	// 2. Level-by-level BFS up to maxHops, prioritizing higher PageRank/Degree neighbors on cap.
	selected := make(map[string]GraphNode, maxNodes)
	hopDist := make(map[string]int, maxNodes)
	frontier := make([]string, 0, len(seeds))

	for _, s := range seeds {
		if len(selected) >= maxNodes {
			break
		}
		selected[s.ID] = s
		hopDist[s.ID] = 0
		frontier = append(frontier, s.ID)
	}

	followCallers := direction == "callers" || direction == "both"
	followCallees := direction == "callees" || direction == "both"

	for hop := 0; hop < maxHops && len(frontier) > 0 && len(selected) < maxNodes; hop++ {
		candMap := make(map[string]GraphNode)
		for _, curID := range frontier {
			if followCallers {
				for _, e := range idx.Incoming(curID) {
					if e.From == curID || !relationAllowed(e.Relation, relFilter) {
						continue
					}
					if _, already := selected[e.From]; already {
						continue
					}
					if _, queued := candMap[e.From]; queued {
						continue
					}
					if n, ok := idx.Node(e.From); ok {
						candMap[n.ID] = n
					}
				}
			}
			if followCallees {
				for _, e := range idx.Outgoing(curID) {
					if e.To == curID || !relationAllowed(e.Relation, relFilter) {
						continue
					}
					if _, already := selected[e.To]; already {
						continue
					}
					if _, queued := candMap[e.To]; queued {
						continue
					}
					if n, ok := idx.Node(e.To); ok {
						candMap[n.ID] = n
					}
				}
			}
		}

		if len(candMap) == 0 {
			break
		}

		cands := make([]GraphNode, 0, len(candMap))
		for _, n := range candMap {
			cands = append(cands, n)
		}
		sortNodesByAuthority(cands)

		nextFrontier := make([]string, 0, len(cands))
		for i, n := range cands {
			if len(selected) >= maxNodes {
				notes = append(notes, fmt.Sprintf("Knotenlimit %d erreicht: %d Nachbarn in Hop %d und weitere Hops nicht aufgenommen, Einstiegs-/Endknoten daher unvollständig", maxNodes, len(cands)-i, hop+1))
				break
			}
			selected[n.ID] = n
			hopDist[n.ID] = hop + 1
			nextFrontier = append(nextFrontier, n.ID)
		}
		frontier = nextFrontier
	}

	// 3. Sort selected nodes deterministically: hop distance asc, then authority desc, then ID asc.
	nodes := make([]GraphNode, 0, len(selected))
	for _, n := range selected {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		di, dj := hopDist[nodes[i].ID], hopDist[nodes[j].ID]
		if di != dj {
			return di < dj
		}
		if nodes[i].PageRank != nodes[j].PageRank {
			return nodes[i].PageRank > nodes[j].PageRank
		}
		if nodes[i].Degree != nodes[j].Degree {
			return nodes[i].Degree > nodes[j].Degree
		}
		return nodes[i].ID < nodes[j].ID
	})

	// 4. Collect all induced edges between selected nodes (respecting optional relation filter).
	type edgeKey struct {
		from, to, rel string
	}
	seenEdges := make(map[edgeKey]bool)
	edges := make([]GraphEdge, 0)
	inCount := make(map[string]int, len(selected))
	outCount := make(map[string]int, len(selected))

	for _, n := range nodes {
		for _, e := range idx.Outgoing(n.ID) {
			if _, ok := selected[e.To]; !ok {
				continue
			}
			if !relationAllowed(e.Relation, relFilter) {
				continue
			}
			ek := edgeKey{from: e.From, to: e.To, rel: e.Relation}
			if seenEdges[ek] {
				continue
			}
			seenEdges[ek] = true
			edges = append(edges, e)
			if e.From != e.To {
				outCount[e.From]++
				inCount[e.To]++
			}
		}
	}
	sortGraphEdges(edges)

	// 5. Identify entry points (0 incoming induced edges) and leaf nodes (0 outgoing induced edges).
	entryPoints := make([]string, 0)
	leafNodes := make([]string, 0)
	for _, n := range nodes {
		if inCount[n.ID] == 0 {
			entryPoints = append(entryPoints, n.ID)
		}
		if outCount[n.ID] == 0 {
			leafNodes = append(leafNodes, n.ID)
		}
	}
	sort.Strings(entryPoints)
	sort.Strings(leafNodes)

	res.Nodes = nodes
	res.Edges = edges
	res.EntryPoints = entryPoints
	res.LeafNodes = leafNodes
	res.Mermaid = renderMermaidDiagram(g, nodes, edges, "subsystem", nil)
	res.Summary = fmt.Sprintf(
		"Subgraph um %d Startknoten (%s, max. %d Hops): %d Knoten, %d Kanten, %d Einstiegspunkte, %d Endknoten.",
		len(res.Seeds), res.Direction, res.MaxHops, len(res.Nodes), len(res.Edges), len(res.EntryPoints), len(res.LeafNodes),
	)
	if len(notes) > 0 {
		res.Truncated = true
		res.TruncationNote = "Subgraph gekürzt: " + strings.Join(notes, "; ") + "."
		res.Summary += " " + res.TruncationNote
	}

	return res
}

func normalizeSubgraphDirection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "callers":
		return "callers"
	case "callees":
		return "callees"
	default:
		return "both"
	}
}

// clampOrDefault returns def for v <= 0, otherwise v clamped to [lo, hi].
func clampOrDefault(v, def, lo, hi int) int {
	if v <= 0 {
		return def
	}
	return min(max(v, lo), hi)
}

func buildRelationFilter(relations []string) map[string]bool {
	if len(relations) == 0 {
		return nil
	}
	filter := make(map[string]bool, len(relations))
	for _, r := range relations {
		norm := strings.ToUpper(strings.TrimSpace(r))
		if norm != "" {
			filter[norm] = true
		}
	}
	if len(filter) == 0 {
		return nil
	}
	return filter
}

func relationAllowed(relation string, filter map[string]bool) bool {
	if len(filter) == 0 {
		return true
	}
	return filter[strings.ToUpper(strings.TrimSpace(relation))]
}
