package codegraph

import (
	"math"
	"path"
	"sort"
	"strings"
	"unicode"
)

const (
	defaultBM25K1 = 1.2
	defaultBM25B  = 0.75

	bm25MaxPrefixScans = 8
)

// ScoredNode pairs a GraphNode with its hybrid BM25 + PageRank relevance score.
type ScoredNode struct {
	Node  GraphNode `json:"node"`
	Score float64   `json:"score"`
}

// GraphIndex provides O(1) adjacency/symbol lookups, BM25+PageRank hybrid search,
// and pre-indexed BFS pathfinding over a CodeGraphSummary.
type GraphIndex struct {
	nodes        map[string]GraphNode
	inAdj        map[string][]GraphEdge
	outAdj       map[string][]GraphEdge
	fileToID     map[string]string
	symbolIndex  map[string][]SymbolDef
	symbolOwners map[string][]string

	// BM25 inverted index state
	postings  map[string]map[string]int // token -> nodeID -> term frequency
	idf       map[string]float64        // token -> IDF weight
	docLen    map[string]int            // nodeID -> token count
	avgDocLen float64
	docCount  int
	k1        float64
	b         float64
}

// SplitCodeTokens splits code identifiers and paths into lowercase searchable tokens.
// It handles camelCase, PascalCase, acronyms (e.g. HTTPServerHandler), snake_case,
// kebab-case, and path/namespace delimiters ('/', '.', ':', etc.).
func SplitCodeTokens(s string) []string {
	if s == "" {
		return []string{}
	}

	var tokens []string
	var seg []rune

	flushSegment := func() {
		if len(seg) == 0 {
			return
		}
		start := 0
		for i := 1; i < len(seg); i++ {
			cur := seg[i]
			prev := seg[i-1]
			if unicode.IsUpper(cur) {
				if unicode.IsLower(prev) || unicode.IsDigit(prev) {
					tokens = append(tokens, strings.ToLower(string(seg[start:i])))
					start = i
				} else if unicode.IsUpper(prev) && i+1 < len(seg) && unicode.IsLower(seg[i+1]) {
					tokens = append(tokens, strings.ToLower(string(seg[start:i])))
					start = i
				}
			}
		}
		if start < len(seg) {
			tokens = append(tokens, strings.ToLower(string(seg[start:])))
		}
		seg = seg[:0]
	}

	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			seg = append(seg, r)
		} else {
			flushSegment()
		}
	}
	flushSegment()

	if tokens == nil {
		return []string{}
	}
	return tokens
}

// BuildIndex constructs a sub-millisecond in-memory index and BM25 inverted index from g.
func BuildIndex(g *CodeGraphSummary) *GraphIndex {
	idx := &GraphIndex{
		nodes:        make(map[string]GraphNode),
		inAdj:        make(map[string][]GraphEdge),
		outAdj:       make(map[string][]GraphEdge),
		fileToID:     make(map[string]string),
		symbolIndex:  make(map[string][]SymbolDef),
		symbolOwners: make(map[string][]string),
		postings:     make(map[string]map[string]int),
		idf:          make(map[string]float64),
		docLen:       make(map[string]int),
		k1:           defaultBM25K1,
		b:            defaultBM25B,
	}
	if g == nil || len(g.Nodes) == 0 {
		return idx
	}

	idx.nodes = make(map[string]GraphNode, len(g.Nodes))
	idx.inAdj = make(map[string][]GraphEdge, len(g.Nodes))
	idx.outAdj = make(map[string][]GraphEdge, len(g.Nodes))
	idx.fileToID = make(map[string]string, len(g.Nodes))
	idx.docLen = make(map[string]int, len(g.Nodes))
	idx.docCount = len(g.Nodes)

	totalDocLen := 0

	for _, n := range g.Nodes {
		idx.nodes[n.ID] = n

		if n.File != "" {
			if existing, exists := idx.fileToID[n.File]; !exists || n.Kind == "file" || n.ID == n.File {
				if existing == "" || n.Kind == "file" || n.ID == n.File {
					idx.fileToID[n.File] = n.ID
				}
			}
		}

		// Index SymbolDefs and fallback Symbols
		seenSym := make(map[string]bool, len(n.SymbolDefs)+len(n.Symbols))
		for _, sd := range n.SymbolDefs {
			name := strings.TrimSpace(sd.Name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			entry := sd
			entry.Name = name
			if entry.File == "" {
				entry.File = n.File
			}
			idx.symbolIndex[key] = append(idx.symbolIndex[key], entry)
			idx.addSymbolOwner(key, n.ID)
			seenSym[key] = true
		}
		for _, sym := range n.Symbols {
			name := strings.TrimSpace(sym)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			idx.addSymbolOwner(key, n.ID)
			if !seenSym[key] {
				idx.symbolIndex[key] = append(idx.symbolIndex[key], SymbolDef{
					Name: name,
					Kind: "symbol",
					File: n.File,
					Line: n.Line,
				})
				seenSym[key] = true
			}
		}

		// Collect BM25 tokens for ID, Label, File, Subsystem, Symbols, SymbolDefs
		tf := make(map[string]int)
		addTokens := func(text string) {
			for _, tok := range SplitCodeTokens(text) {
				tf[tok]++
			}
		}
		addTokens(n.ID)
		addTokens(n.Label)
		if n.File != "" && n.File != n.ID {
			addTokens(n.File)
		}
		addTokens(n.Subsystem)
		tokenizedSym := make(map[string]bool, len(n.Symbols)+len(n.SymbolDefs))
		for _, sym := range n.Symbols {
			key := strings.ToLower(strings.TrimSpace(sym))
			if key == "" || tokenizedSym[key] {
				continue
			}
			tokenizedSym[key] = true
			addTokens(sym)
		}
		for _, sd := range n.SymbolDefs {
			key := strings.ToLower(strings.TrimSpace(sd.Name))
			if key == "" || tokenizedSym[key] {
				continue
			}
			tokenizedSym[key] = true
			addTokens(sd.Name)
		}

		dLen := 0
		for tok, count := range tf {
			dLen += count
			posting := idx.postings[tok]
			if posting == nil {
				posting = make(map[string]int)
				idx.postings[tok] = posting
			}
			posting[n.ID] = count
		}
		idx.docLen[n.ID] = dLen
		totalDocLen += dLen
	}

	if idx.docCount > 0 {
		idx.avgDocLen = float64(totalDocLen) / float64(idx.docCount)
		if idx.avgDocLen == 0 {
			idx.avgDocLen = 1.0
		}
	}

	// Compute IDF: log((N - df + 0.5) / (df + 0.5) + 1)
	nFloat := float64(idx.docCount)
	for tok, posting := range idx.postings {
		df := float64(len(posting))
		idx.idf[tok] = math.Log((nFloat-df+0.5)/(df+0.5) + 1.0)
	}

	// Build O(1) adjacency lists
	for _, e := range g.Edges {
		if _, ok := idx.nodes[e.From]; !ok {
			continue
		}
		if _, ok := idx.nodes[e.To]; !ok {
			continue
		}
		idx.outAdj[e.From] = append(idx.outAdj[e.From], e)
		idx.inAdj[e.To] = append(idx.inAdj[e.To], e)
	}

	return idx
}

// addSymbolOwner dedupes against the last owner only (nodes are indexed in sequence); a full scan is quadratic for widely shared symbols.
func (idx *GraphIndex) addSymbolOwner(key, id string) {
	if owners := idx.symbolOwners[key]; len(owners) == 0 || owners[len(owners)-1] != id {
		idx.symbolOwners[key] = append(owners, id)
	}
}

// Node returns the GraphNode with the given ID in O(1) time.
func (idx *GraphIndex) Node(id string) (GraphNode, bool) {
	if idx == nil {
		return GraphNode{}, false
	}
	n, ok := idx.nodes[id]
	return n, ok
}

// Incoming returns a copy of all edges targeting id (never nil).
func (idx *GraphIndex) Incoming(id string) []GraphEdge {
	if idx == nil {
		return []GraphEdge{}
	}
	edges := idx.inAdj[id]
	if len(edges) == 0 {
		return []GraphEdge{}
	}
	out := make([]GraphEdge, len(edges))
	copy(out, edges)
	return out
}

// Outgoing returns a copy of all edges originating from id (never nil).
func (idx *GraphIndex) Outgoing(id string) []GraphEdge {
	if idx == nil {
		return []GraphEdge{}
	}
	edges := idx.outAdj[id]
	if len(edges) == 0 {
		return []GraphEdge{}
	}
	out := make([]GraphEdge, len(edges))
	copy(out, edges)
	return out
}

// Neighbors returns all unique 1-hop neighbor nodes of id sorted by PageRank desc,
// then Degree desc, then ID asc (never nil).
func (idx *GraphIndex) Neighbors(id string) []GraphNode {
	if idx == nil {
		return []GraphNode{}
	}
	seen := make(map[string]struct{})
	var res []GraphNode
	for _, e := range idx.inAdj[id] {
		if e.From == id {
			continue
		}
		if _, ok := seen[e.From]; ok {
			continue
		}
		if n, ok := idx.nodes[e.From]; ok {
			seen[e.From] = struct{}{}
			res = append(res, n)
		}
	}
	for _, e := range idx.outAdj[id] {
		if e.To == id {
			continue
		}
		if _, ok := seen[e.To]; ok {
			continue
		}
		if n, ok := idx.nodes[e.To]; ok {
			seen[e.To] = struct{}{}
			res = append(res, n)
		}
	}
	if res == nil {
		return []GraphNode{}
	}
	sortNodesByAuthority(res)
	return res
}

// SearchBM25 ranks nodes using BM25 over split code tokens combined with exact/prefix
// identifier boosts and a PageRank authority multiplier (1 + pageRank*15).
func (idx *GraphIndex) SearchBM25(query string, limit int) []ScoredNode {
	hits, _ := idx.searchBM25(query, limit)
	return hits
}

// searchBM25 also returns how many query tokens skipped the prefix fallback because of bm25MaxPrefixScans.
func (idx *GraphIndex) searchBM25(query string, limit int) (results []ScoredNode, skippedPrefix int) {
	if idx == nil || len(idx.nodes) == 0 {
		return []ScoredNode{}, 0
	}
	if limit <= 0 {
		limit = 20
	}

	qTrim := strings.TrimSpace(query)
	if qTrim == "" {
		all := make([]GraphNode, 0, len(idx.nodes))
		for _, n := range idx.nodes {
			all = append(all, n)
		}
		sortNodesByAuthority(all)
		if len(all) > limit {
			all = all[:limit]
		}
		out := make([]ScoredNode, len(all))
		for i, n := range all {
			score := n.PageRank*100.0 + float64(n.Degree)*0.01
			out[i] = ScoredNode{Node: n, Score: roundFloat(score, 6)}
		}
		return out, 0
	}

	qLower := strings.ToLower(qTrim)
	qTokens := SplitCodeTokens(qTrim)
	uniqueQTokens := make([]string, 0, len(qTokens))
	seenTok := make(map[string]bool, len(qTokens))
	for _, t := range qTokens {
		if !seenTok[t] {
			seenTok[t] = true
			uniqueQTokens = append(uniqueQTokens, t)
		}
	}

	bm25Scores := make(map[string]float64)
	prefixScans := 0
	for _, tok := range uniqueQTokens {
		if posting, ok := idx.postings[tok]; ok {
			idf := idx.idf[tok]
			for nodeID, tfCount := range posting {
				bm25Scores[nodeID] += idx.bm25TermScore(nodeID, tfCount, idf)
			}
			continue
		}
		// Prefix fallback when exact token is absent; each scans all postings, so it is capped per query.
		if len(tok) >= 3 && prefixScans >= bm25MaxPrefixScans {
			skippedPrefix++
		} else if len(tok) >= 3 {
			prefixScans++
			for indexedTok, posting := range idx.postings {
				if strings.HasPrefix(indexedTok, tok) {
					idf := idx.idf[indexedTok]
					for nodeID, tfCount := range posting {
						bm25Scores[nodeID] += 0.6 * idx.bm25TermScore(nodeID, tfCount, idf)
					}
				}
			}
		}
	}

	// Ensure exact/prefix matches on ID, File, Label, or Symbols are also considered even if tokenization differed
	candidateIDs := make(map[string]struct{}, len(bm25Scores)+8)
	for id := range bm25Scores {
		candidateIDs[id] = struct{}{}
	}
	if _, ok := idx.nodes[qTrim]; ok {
		candidateIDs[qTrim] = struct{}{}
	}
	if id, ok := idx.fileToID[qTrim]; ok {
		candidateIDs[id] = struct{}{}
	}
	if owners, ok := idx.symbolOwners[qLower]; ok {
		for _, id := range owners {
			candidateIDs[id] = struct{}{}
		}
	}
	if len(candidateIDs) == 0 {
		for id, n := range idx.nodes {
			if strings.Contains(strings.ToLower(n.ID), qLower) ||
				strings.Contains(strings.ToLower(n.Label), qLower) ||
				strings.Contains(strings.ToLower(n.File), qLower) {
				candidateIDs[id] = struct{}{}
			}
		}
	}

	results = make([]ScoredNode, 0, len(candidateIDs))
	for id := range candidateIDs {
		n, ok := idx.nodes[id]
		if !ok {
			continue
		}
		baseScore := bm25Scores[id] + computeIdentifierBoost(n, qLower)
		if baseScore <= 0 {
			continue
		}
		finalScore := baseScore * (1.0 + n.PageRank*15.0)
		results = append(results, ScoredNode{
			Node:  n,
			Score: roundFloat(finalScore, 6),
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		if results[i].Node.PageRank != results[j].Node.PageRank {
			return results[i].Node.PageRank > results[j].Node.PageRank
		}
		if results[i].Node.Degree != results[j].Node.Degree {
			return results[i].Node.Degree > results[j].Node.Degree
		}
		return results[i].Node.ID < results[j].Node.ID
	})

	if len(results) > limit {
		results = results[:limit]
	}
	return results, skippedPrefix
}

func (idx *GraphIndex) bm25TermScore(nodeID string, tfCount int, idf float64) float64 {
	tf := float64(tfCount)
	dl := float64(idx.docLen[nodeID])
	if dl <= 0 {
		dl = 1.0
	}
	denom := tf + idx.k1*(1.0-idx.b+idx.b*(dl/idx.avgDocLen))
	if denom <= 0 {
		return 0
	}
	return idf * (tf * (idx.k1 + 1.0) / denom)
}

func computeIdentifierBoost(n GraphNode, qLower string) float64 {
	if qLower == "" {
		return 0
	}
	boost := 0.0

	idLower := strings.ToLower(n.ID)
	labelLower := strings.ToLower(n.Label)
	fileLower := strings.ToLower(n.File)

	switch {
	case idLower == qLower || (fileLower != "" && fileLower == qLower):
		boost += 12.0
	case labelLower == qLower:
		boost += 10.0
	case strings.HasPrefix(labelLower, qLower):
		boost += 5.0
	case strings.Contains(idLower, qLower) || strings.Contains(labelLower, qLower):
		boost += 2.0
	}

	bestSymBoost := 0.0
	checkSym := func(sym string) {
		sl := strings.ToLower(strings.TrimSpace(sym))
		if sl == "" {
			return
		}
		switch {
		case sl == qLower:
			if bestSymBoost < 10.0 {
				bestSymBoost = 10.0
			}
		case strings.HasPrefix(sl, qLower):
			if bestSymBoost < 5.0 {
				bestSymBoost = 5.0
			}
		case strings.Contains(sl, qLower):
			if bestSymBoost < 2.0 {
				bestSymBoost = 2.0
			}
		}
	}
	for _, sym := range n.Symbols {
		checkSym(sym)
	}
	for _, sd := range n.SymbolDefs {
		checkSym(sd.Name)
	}
	boost += bestSymBoost

	return boost
}

// LookupSymbol finds exact (case-insensitive) or substring symbol definitions across the graph
// and returns owner nodes, callers, callees, and test nodes (all slices guaranteed non-nil).
func (idx *GraphIndex) LookupSymbol(query string) SymbolLookupResult {
	res := SymbolLookupResult{
		Query:      strings.TrimSpace(query),
		Found:      false,
		Matches:    []SymbolDef{},
		OwnerNodes: []GraphNode{},
		Callers:    []GraphNode{},
		Callees:    []GraphNode{},
		Tests:      []GraphNode{},
	}
	if idx == nil || res.Query == "" || len(idx.nodes) == 0 {
		return res
	}

	qLower := strings.ToLower(res.Query)

	type matchKey struct {
		name, file string
		line       int
	}
	seenMatches := make(map[matchKey]bool)
	ownerIDSet := make(map[string]bool)

	addMatch := func(sd SymbolDef) {
		mk := matchKey{name: strings.ToLower(sd.Name), file: sd.File, line: sd.Line}
		if seenMatches[mk] {
			return
		}
		seenMatches[mk] = true
		res.Matches = append(res.Matches, sd)
		if sd.File != "" {
			if id, ok := idx.fileToID[sd.File]; ok {
				ownerIDSet[id] = true
			}
		}
	}

	// Phase 1: Exact case-insensitive lookup in symbolIndex and symbolOwners
	if defs, ok := idx.symbolIndex[qLower]; ok {
		for _, sd := range defs {
			addMatch(sd)
		}
	}
	if owners, ok := idx.symbolOwners[qLower]; ok {
		for _, id := range owners {
			ownerIDSet[id] = true
		}
	}

	// Phase 2: Substring fallback across symbolIndex, symbolOwners, and node symbols
	if len(res.Matches) == 0 && len(ownerIDSet) == 0 {
		for key, defs := range idx.symbolIndex {
			if strings.Contains(key, qLower) {
				for _, sd := range defs {
					addMatch(sd)
				}
				for _, id := range idx.symbolOwners[key] {
					ownerIDSet[id] = true
				}
				continue
			}
			// Also check Receiver.Name matches (e.g. "Server.Handle")
			for _, sd := range defs {
				if sd.Receiver != "" && strings.Contains(strings.ToLower(sd.Receiver+"."+sd.Name), qLower) {
					addMatch(sd)
					for _, id := range idx.symbolOwners[key] {
						ownerIDSet[id] = true
					}
				}
			}
		}
		for key, owners := range idx.symbolOwners {
			if strings.Contains(key, qLower) {
				for _, id := range owners {
					ownerIDSet[id] = true
				}
			}
		}
		// Safety check on node.Symbols if not already captured
		if len(ownerIDSet) == 0 {
			for _, n := range idx.nodes {
				for _, sym := range n.Symbols {
					if strings.Contains(strings.ToLower(sym), qLower) {
						ownerIDSet[n.ID] = true
						addMatch(SymbolDef{
							Name: sym,
							Kind: "symbol",
							File: n.File,
							Line: n.Line,
						})
					}
				}
			}
		}
	}

	if len(res.Matches) == 0 && len(ownerIDSet) == 0 {
		return res
	}
	res.Found = true

	// Sort matches deterministically: exact match first, then exported, then file/line/name
	sort.Slice(res.Matches, func(i, j int) bool {
		iExact := strings.EqualFold(res.Matches[i].Name, res.Query)
		jExact := strings.EqualFold(res.Matches[j].Name, res.Query)
		if iExact != jExact {
			return iExact
		}
		if res.Matches[i].Exported != res.Matches[j].Exported {
			return res.Matches[i].Exported
		}
		if res.Matches[i].File != res.Matches[j].File {
			return res.Matches[i].File < res.Matches[j].File
		}
		if res.Matches[i].Line != res.Matches[j].Line {
			return res.Matches[i].Line < res.Matches[j].Line
		}
		return res.Matches[i].Name < res.Matches[j].Name
	})

	for id := range ownerIDSet {
		if n, ok := idx.nodes[id]; ok {
			res.OwnerNodes = append(res.OwnerNodes, n)
		}
	}
	sortNodesByAuthority(res.OwnerNodes)

	callerSet := make(map[string]GraphNode)
	calleeSet := make(map[string]GraphNode)
	testSet := make(map[string]GraphNode)

	for ownerID := range ownerIDSet {
		for _, e := range idx.inAdj[ownerID] {
			if e.From == ownerID {
				continue
			}
			src, ok := idx.nodes[e.From]
			if !ok {
				continue
			}
			srcPath := src.File
			if srcPath == "" {
				srcPath = src.ID
			}
			isTest := isTestFilePath(srcPath)
			if e.Relation == "TESTS" || isTest {
				testSet[src.ID] = src
				continue
			}
			switch e.Relation {
			case "CALLS", "IMPORTS", "INJECTS":
				if !ownerIDSet[src.ID] {
					callerSet[src.ID] = src
				}
			}
		}

		for _, e := range idx.outAdj[ownerID] {
			if e.To == ownerID {
				continue
			}
			dst, ok := idx.nodes[e.To]
			if !ok {
				continue
			}
			switch e.Relation {
			case "CALLS", "IMPORTS", "ROUTES_TO":
				if !ownerIDSet[dst.ID] {
					calleeSet[dst.ID] = dst
				}
			}
		}
	}

	for _, n := range callerSet {
		res.Callers = append(res.Callers, n)
	}
	for _, n := range calleeSet {
		res.Callees = append(res.Callees, n)
	}
	for _, n := range testSet {
		res.Tests = append(res.Tests, n)
	}

	sortNodesByAuthority(res.Callers)
	sortNodesByAuthority(res.Callees)
	sortNodesByAuthority(res.Tests)

	return res
}

// ShortestPath finds the shortest dependency path between fromQuery and toQuery in O(V+E)
// using pre-built adjacency lists (directed BFS first, falling back to undirected BFS).
func (idx *GraphIndex) ShortestPath(fromQuery, toQuery string) GraphPathResult {
	res := GraphPathResult{
		From:  strings.TrimSpace(fromQuery),
		To:    strings.TrimSpace(toQuery),
		Found: false,
		Hops:  0,
		Nodes: []GraphNode{},
		Edges: []GraphEdge{},
	}
	if idx == nil || res.From == "" || res.To == "" || len(idx.nodes) == 0 {
		return res
	}

	startNode, okFrom := idx.resolveNode(res.From)
	endNode, okTo := idx.resolveNode(res.To)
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

	if pathNodes, pathEdges, ok := idx.bfs(startNode.ID, endNode.ID, true); ok {
		res.Found = true
		res.Hops = len(pathEdges)
		res.Nodes = pathNodes
		res.Edges = pathEdges
		return res
	}

	if pathNodes, pathEdges, ok := idx.bfs(startNode.ID, endNode.ID, false); ok {
		res.Found = true
		res.Hops = len(pathEdges)
		res.Nodes = pathNodes
		res.Edges = pathEdges
		return res
	}

	return res
}

func (idx *GraphIndex) resolveNode(query string) (GraphNode, bool) {
	qTrim := strings.TrimSpace(query)
	if qTrim == "" {
		return GraphNode{}, false
	}
	if n, ok := idx.nodes[qTrim]; ok {
		return n, true
	}
	if id, ok := idx.fileToID[qTrim]; ok {
		if n, exists := idx.nodes[id]; exists {
			return n, true
		}
	}

	qLower := strings.ToLower(qTrim)
	var exactCands []GraphNode
	for _, n := range idx.nodes {
		if strings.ToLower(n.ID) == qLower ||
			(n.File != "" && strings.ToLower(n.File) == qLower) ||
			strings.ToLower(n.Label) == qLower {
			exactCands = append(exactCands, n)
		}
	}
	if len(exactCands) > 0 {
		sortNodesByAuthority(exactCands)
		return exactCands[0], true
	}

	hits := idx.SearchBM25(qTrim, 1)
	if len(hits) > 0 {
		return hits[0].Node, true
	}
	return GraphNode{}, false
}

func (idx *GraphIndex) bfs(startID, endID string, directed bool) ([]GraphNode, []GraphEdge, bool) {
	visited := make(map[string]bool)
	parentNode := make(map[string]string)
	parentEdge := make(map[string]GraphEdge)

	queue := []string{startID}
	visited[startID] = true

	found := false
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		if cur == endID {
			found = true
			break
		}

		for _, e := range idx.outAdj[cur] {
			if !visited[e.To] {
				visited[e.To] = true
				parentNode[e.To] = cur
				parentEdge[e.To] = e
				if e.To == endID {
					found = true
					break
				}
				queue = append(queue, e.To)
			}
		}
		if found {
			break
		}

		if !directed {
			for _, e := range idx.inAdj[cur] {
				if !visited[e.From] {
					visited[e.From] = true
					parentNode[e.From] = cur
					parentEdge[e.From] = e
					if e.From == endID {
						found = true
						break
					}
					queue = append(queue, e.From)
				}
			}
			if found {
				break
			}
		}
	}

	if !found {
		return nil, nil, false
	}

	var revNodes []GraphNode
	var revEdges []GraphEdge
	cur := endID
	for cur != startID {
		revNodes = append(revNodes, idx.nodes[cur])
		revEdges = append(revEdges, parentEdge[cur])
		cur = parentNode[cur]
	}
	revNodes = append(revNodes, idx.nodes[startID])

	nodes := make([]GraphNode, len(revNodes))
	for i := range revNodes {
		nodes[i] = revNodes[len(revNodes)-1-i]
	}
	edges := make([]GraphEdge, len(revEdges))
	for i := range revEdges {
		edges[i] = revEdges[len(revEdges)-1-i]
	}
	return nodes, edges, true
}

func sortNodesByAuthority(nodes []GraphNode) {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].PageRank != nodes[j].PageRank {
			return nodes[i].PageRank > nodes[j].PageRank
		}
		if nodes[i].Degree != nodes[j].Degree {
			return nodes[i].Degree > nodes[j].Degree
		}
		return nodes[i].ID < nodes[j].ID
	})
}

func isTestFilePath(filePath string) bool {
	if filePath == "" {
		return false
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(filePath, "\\", "/")))
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, ".spec.ts") ||
		strings.HasSuffix(base, ".spec.tsx") ||
		strings.HasSuffix(base, ".spec.js") ||
		strings.HasSuffix(base, ".spec.jsx") ||
		strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, ".test.jsx") ||
		strings.HasSuffix(base, "_test.py") ||
		(strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py"))
}

func roundFloat(v float64, decimals int) float64 {
	factor := math.Pow(10, float64(decimals))
	return math.Round(v*factor) / factor
}
