package codegraph

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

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
	const maxQueryNodes = 500
	if maxNodes <= 0 {
		maxNodes = 20
	} else if maxNodes > maxQueryNodes {
		maxNodes = maxQueryNodes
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

	selected := make(map[string]GraphNode)
	var selectedOrder []string

	// Keep space for 1-hop expansion when direct matches are fewer than maxNodes,
	// or reserve up to ~40% of slots for neighbors when direct matches overflow maxNodes.
	directCap := maxNodes
	if len(directNodes) > maxNodes && maxNodes >= 5 {
		directCap = max(3, (maxNodes*6)/10)
	}
	directSet := make(map[string]bool)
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
