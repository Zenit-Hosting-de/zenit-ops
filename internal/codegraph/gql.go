package codegraph

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	gqlDefaultLimit = 30
	gqlMinLimit     = 1
	gqlMaxLimit     = 150
	// Every term is evaluated against every node (and its edges/symbols), so cost grows with both.
	gqlMaxQueryLen = 512
	gqlMaxTerms    = 32
)

// DefaultGQLPresets returns 8 curated German Graph Query Language presets covering
// test gaps, unused API routes, complexity outliers, PageRank hubs, cycles, churn, orphans, and callers.
func DefaultGQLPresets() []GQLPreset {
	return []GQLPreset{
		{
			ID:          "untested-hotspots",
			Name:        "Ungetestete Hotspots",
			Query:       "kind:file !has:TESTS degree:>4 sort:pagerank limit:20",
			Description: "Ungetestete zentrale Dateien ohne TESTS-Kante",
			Category:    "quality",
		},
		{
			ID:          "unused-routes",
			Name:        "Ungenutzte API-Routen",
			Query:       "kind:route !called_by:* limit:30",
			Description: "Ungenutzte API-Routen (kein Frontend-Aufruf)",
			Category:    "security",
		},
		{
			ID:          "complex-files",
			Name:        "Komplexitäts-Ausreißer",
			Query:       "kind:file complexity:>35 sort:complexity limit:20",
			Description: "Komplexitäts-Ausreißer mit besonders hoher zyklomatischer Komplexität",
			Category:    "quality",
		},
		{
			ID:          "top-pagerank",
			Name:        "Top PageRank-Hubs",
			Query:       "kind:file sort:pagerank limit:15",
			Description: "Wichtigste PageRank-Hubs im Code-Graph",
			Category:    "navigation",
		},
		{
			ID:          "cycle-nodes",
			Name:        "Zirkuläre Abhängigkeiten",
			Query:       "cycle:true sort:degree limit:30",
			Description: "Dateien in zirkulären Abhängigkeiten",
			Category:    "architecture",
		},
		{
			ID:          "churn-hotspots",
			Name:        "High-Churn × High-Degree",
			Query:       "commits:>3 degree:>5 sort:churn limit:20",
			Description: "High-Churn × High-Degree Hotspots mit erhöhtem Änderungsrisiko",
			Category:    "quality",
		},
		{
			ID:          "orphans",
			Name:        "Verwaiste Dateien",
			Query:       "orphan:true sort:outdegree limit:30",
			Description: "Verwaiste / unreferenzierte Dateien ohne eingehende Referenzen",
			Category:    "architecture",
		},
		{
			ID:          "api-callers",
			Name:        "Stark vernetzte Aufrufer",
			Query:       "has:CALLS kind:file sort:outdegree limit:25",
			Description: "Stark vernetzte Aufrufer-Module mit aktiven CALLS-Kanten",
			Category:    "navigation",
		},
	}
}

type gqlNumericOp int

const (
	gqlOpEq gqlNumericOp = iota
	gqlOpNe
	gqlOpGt
	gqlOpGte
	gqlOpLt
	gqlOpLte
)

type gqlNumericFilter struct {
	op  gqlNumericOp
	val float64
}

func (f gqlNumericFilter) match(actual float64) bool {
	switch f.op {
	case gqlOpEq:
		return actual == f.val
	case gqlOpNe:
		return actual != f.val
	case gqlOpGt:
		return actual > f.val
	case gqlOpGte:
		return actual >= f.val
	case gqlOpLt:
		return actual < f.val
	case gqlOpLte:
		return actual <= f.val
	default:
		return false
	}
}

type gqlPredicate struct {
	negated bool
	kind    string // filter key or "bare"
	rawVal  string
	num     gqlNumericFilter
	boolVal bool
}

type gqlParsedQuery struct {
	terms      []string
	predicates []gqlPredicate
	sortBy     string
	limit      int
	needCycles bool
	needOrphan bool
}

// ExecuteGQL parses and executes a structured Graph Query Language (GQL-Lite) expression
// over g (building idx on demand if nil) and returns matched nodes, induced edges, timing,
// and a concise German summary. All returned slices are guaranteed non-nil.
func ExecuteGQL(g *CodeGraphSummary, idx *GraphIndex, query string) GQLResult {
	start := time.Now()
	trimmed := strings.TrimSpace(query)

	res := GQLResult{
		Query:       trimmed,
		ParsedTerms: []string{},
		SortBy:      "pagerank",
		TotalMatch:  0,
		DurationUs:  0,
		Nodes:       []GraphNode{},
		Edges:       []GraphEdge{},
		Summary:     "",
	}
	defer func() {
		res.DurationUs = time.Since(start).Microseconds()
	}()

	if g == nil || len(g.Nodes) == 0 {
		res.Summary = "Kein Graph für GQL-Abfrage verfügbar."
		return res
	}

	parsed, err := parseGQLQuery(trimmed)
	if err != nil {
		res.Error = err.Error()
		res.Summary = fmt.Sprintf("Ungültige GQL-Abfrage: %s", err.Error())
		return res
	}

	res.ParsedTerms = parsed.terms
	res.SortBy = parsed.sortBy

	if idx == nil {
		idx = BuildIndex(g)
	}

	// Lazily compute graph-intelligence lookup sets only when referenced in query.
	var cycleSet map[string]bool
	if parsed.needCycles {
		cycleSet = make(map[string]bool)
		for _, c := range DetectCycles(g) {
			for _, id := range c.Nodes {
				cycleSet[id] = true
			}
		}
	}

	var orphanSet map[string]bool
	if parsed.needOrphan {
		orphanSet = make(map[string]bool)
		for _, o := range DetectOrphans(g) {
			orphanSet[o.NodeID] = true
		}
	}

	hotspotLevels := make(map[string]string)
	if g.Analytics != nil {
		for _, h := range g.Analytics.Hotspots {
			level := strings.ToLower(strings.TrimSpace(h.RiskLevel))
			if level == "" {
				continue
			}
			if h.NodeID != "" {
				hotspotLevels[h.NodeID] = level
			}
			if h.File != "" {
				hotspotLevels["file:"+strings.ToLower(h.File)] = level
			}
		}
	}

	coChangePartners := buildCoChangePartnerMap(g)

	evalCtx := &gqlEvalContext{
		graph:            g,
		idx:              idx,
		cycleSet:         cycleSet,
		orphanSet:        orphanSet,
		hotspotLevels:    hotspotLevels,
		coChangePartners: coChangePartners,
	}

	matched := make([]GraphNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if evalCtx.matchAll(n, parsed.predicates) {
			matched = append(matched, n)
		}
	}

	res.TotalMatch = len(matched)
	sortGQLNodes(matched, parsed.sortBy, idx)

	if len(matched) > parsed.limit {
		matched = matched[:parsed.limit]
	}

	selectedMap := make(map[string]GraphNode, len(matched))
	for _, n := range matched {
		selectedMap[n.ID] = n
	}
	inducedEdges := collectInducedEdges(g.Edges, selectedMap, nil)

	res.Nodes = matched
	res.Edges = inducedEdges
	res.Summary = formatGQLSummary(res.TotalMatch, len(res.Nodes), len(res.Edges), res.SortBy)
	return res
}

type gqlEvalContext struct {
	graph            *CodeGraphSummary
	idx              *GraphIndex
	cycleSet         map[string]bool
	orphanSet        map[string]bool
	hotspotLevels    map[string]string
	coChangePartners map[string][]string
}

func (c *gqlEvalContext) matchAll(n GraphNode, preds []gqlPredicate) bool {
	for _, p := range preds {
		ok := c.matchPredicate(n, p)
		if p.negated {
			ok = !ok
		}
		if !ok {
			return false
		}
	}
	return true
}

func (c *gqlEvalContext) matchPredicate(n GraphNode, p gqlPredicate) bool {
	switch p.kind {
	case "kind":
		return matchCSVExactFold(n.Kind, p.rawVal)
	case "language":
		return matchCSVExactFold(n.Language, p.rawVal)
	case "subsystem":
		return matchSubsystemPattern(n.Subsystem, p.rawVal)
	case "degree":
		return p.num.match(float64(effectiveNodeDegree(n, c.idx)))
	case "indegree":
		return p.num.match(float64(effectiveNodeInDegree(n, c.idx)))
	case "outdegree":
		return p.num.match(float64(effectiveNodeOutDegree(n, c.idx)))
	case "complexity":
		return p.num.match(float64(n.Complexity))
	case "commits":
		return p.num.match(float64(n.CommitCount))
	case "pagerank":
		return p.num.match(n.PageRank)
	case "has":
		return c.nodeHasRelation(n.ID, p.rawVal)
	case "calls":
		return c.nodeMatchesOutgoingRelation(n.ID, p.rawVal, "CALLS", "REFERENCES")
	case "called_by":
		return c.nodeMatchesIncomingRelation(n.ID, p.rawVal, "CALLS", "REFERENCES")
	case "imports":
		return c.nodeMatchesOutgoingRelation(n.ID, p.rawVal, "IMPORTS")
	case "imported_by":
		return c.nodeMatchesIncomingRelation(n.ID, p.rawVal, "IMPORTS")
	case "co_changes_with":
		return c.nodeMatchesCoChange(n, p.rawVal)
	case "cycle":
		return c.cycleSet[n.ID] == p.boolVal
	case "orphan":
		return c.orphanSet[n.ID] == p.boolVal
	case "test":
		if n.Kind != "file" {
			return !p.boolVal
		}
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		return isTestFilePath(filePath) == p.boolVal
	case "hotspot":
		level := c.hotspotLevels[n.ID]
		if level == "" && n.Kind == "file" && n.File != "" {
			level = c.hotspotLevels["file:"+strings.ToLower(n.File)]
		}
		switch strings.ToLower(p.rawVal) {
		case "true", "any", "*":
			return level != ""
		case "false", "none":
			return level == ""
		default:
			return matchCSVExactFold(level, p.rawVal)
		}
	case "bare":
		return matchBareToken(n, p.rawVal)
	default:
		return matchBareToken(n, p.rawVal)
	}
}

func (c *gqlEvalContext) nodeHasRelation(nodeID, rel string) bool {
	want := strings.ToUpper(strings.TrimSpace(rel))
	if want == "" {
		return false
	}
	for _, e := range c.idx.inAdj[nodeID] {
		if want == "*" || strings.EqualFold(e.Relation, want) {
			return true
		}
	}
	for _, e := range c.idx.outAdj[nodeID] {
		if want == "*" || strings.EqualFold(e.Relation, want) {
			return true
		}
	}
	return false
}

func (c *gqlEvalContext) nodeMatchesOutgoingRelation(nodeID, target string, rels ...string) bool {
	for _, e := range c.idx.outAdj[nodeID] {
		if !edgeHasAnyRelation(e.Relation, rels) {
			continue
		}
		if target == "*" {
			return true
		}
		if neighbor, ok := c.idx.nodes[e.To]; ok {
			if matchTargetNode(neighbor, target) {
				return true
			}
		} else if matchStringPattern(e.To, target) {
			return true
		}
	}
	return false
}

func (c *gqlEvalContext) nodeMatchesIncomingRelation(nodeID, target string, rels ...string) bool {
	for _, e := range c.idx.inAdj[nodeID] {
		if !edgeHasAnyRelation(e.Relation, rels) {
			continue
		}
		if target == "*" {
			return true
		}
		if neighbor, ok := c.idx.nodes[e.From]; ok {
			if matchTargetNode(neighbor, target) {
				return true
			}
		} else if matchStringPattern(e.From, target) {
			return true
		}
	}
	return false
}

func (c *gqlEvalContext) nodeMatchesCoChange(n GraphNode, target string) bool {
	// Check CO_CHANGES_WITH edges in both directions.
	for _, e := range c.idx.outAdj[n.ID] {
		if !strings.EqualFold(e.Relation, "CO_CHANGES_WITH") {
			continue
		}
		if target == "*" {
			return true
		}
		if neighbor, ok := c.idx.nodes[e.To]; ok && matchTargetNode(neighbor, target) {
			return true
		}
		if matchStringPattern(e.To, target) {
			return true
		}
	}
	for _, e := range c.idx.inAdj[n.ID] {
		if !strings.EqualFold(e.Relation, "CO_CHANGES_WITH") {
			continue
		}
		if target == "*" {
			return true
		}
		if neighbor, ok := c.idx.nodes[e.From]; ok && matchTargetNode(neighbor, target) {
			return true
		}
		if matchStringPattern(e.From, target) {
			return true
		}
	}

	// Fallback: check Analytics.CoChanges pairs (file-level temporal coupling).
	if n.Kind != "file" {
		return false
	}
	key := strings.ToLower(n.File)
	if key == "" {
		key = strings.ToLower(n.ID)
	}
	partners := c.coChangePartners[key]
	if len(partners) == 0 && n.ID != "" {
		partners = c.coChangePartners[strings.ToLower(n.ID)]
	}
	for _, partner := range partners {
		if target == "*" {
			return true
		}
		if matchStringPattern(partner, target) {
			return true
		}
		if id, ok := c.idx.fileToID[partner]; ok {
			if neighbor, exists := c.idx.nodes[id]; exists && matchTargetNode(neighbor, target) {
				return true
			}
		}
	}
	return false
}

func buildCoChangePartnerMap(g *CodeGraphSummary) map[string][]string {
	partners := make(map[string][]string)
	if g == nil || g.Analytics == nil {
		return partners
	}
	for _, cc := range g.Analytics.CoChanges {
		a := strings.TrimSpace(cc.FileA)
		b := strings.TrimSpace(cc.FileB)
		if a == "" || b == "" {
			continue
		}
		al := strings.ToLower(a)
		bl := strings.ToLower(b)
		partners[al] = append(partners[al], b)
		partners[bl] = append(partners[bl], a)
	}
	return partners
}

func edgeHasAnyRelation(actual string, allowed []string) bool {
	for _, r := range allowed {
		if strings.EqualFold(actual, r) {
			return true
		}
	}
	return false
}

func matchCSVExactFold(actual, expected string) bool {
	act := strings.TrimSpace(actual)
	if act == "" {
		return false
	}
	for _, part := range strings.Split(expected, ",") {
		if strings.EqualFold(act, strings.TrimSpace(part)) {
			return true
		}
	}
	return false
}

func matchSubsystemPattern(actual, pattern string) bool {
	sub := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(actual, "\\", "/")))
	pat := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/")))
	if pat == "" {
		return true
	}
	if pat == "*" {
		return sub != ""
	}
	if strings.ContainsAny(pat, "*?") {
		if matched, err := path.Match(pat, sub); err == nil && matched {
			return true
		}
		// Support prefix globs like "internal/*" matching nested paths "internal/a/b".
		if strings.HasSuffix(pat, "/*") {
			prefix := strings.TrimSuffix(pat, "/*")
			if sub == prefix || strings.HasPrefix(sub, prefix+"/") {
				return true
			}
		}
		if strings.HasSuffix(pat, "*") {
			prefix := strings.TrimSuffix(pat, "*")
			if strings.HasPrefix(sub, prefix) {
				return true
			}
		}
		return false
	}
	return sub == pat || strings.HasPrefix(sub, pat+"/") || strings.Contains(sub, pat)
}

func matchStringPattern(actual, pattern string) bool {
	a := strings.ToLower(strings.TrimSpace(actual))
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" || p == "*" {
		return a != ""
	}
	if strings.ContainsAny(p, "*?") {
		if ok, err := path.Match(p, a); err == nil && ok {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(a, strings.TrimSuffix(p, "*")) {
			return true
		}
		if strings.HasPrefix(p, "*") && strings.HasSuffix(a, strings.TrimPrefix(p, "*")) {
			return true
		}
		return false
	}
	return a == p || strings.Contains(a, p)
}

func matchTargetNode(n GraphNode, target string) bool {
	if target == "*" {
		return true
	}
	if matchStringPattern(n.ID, target) ||
		matchStringPattern(n.Label, target) ||
		(n.File != "" && matchStringPattern(n.File, target)) {
		return true
	}
	for _, sym := range n.Symbols {
		if matchStringPattern(sym, target) {
			return true
		}
	}
	for _, sd := range n.SymbolDefs {
		if matchStringPattern(sd.Name, target) {
			return true
		}
	}
	return false
}

func matchBareToken(n GraphNode, token string) bool {
	q := strings.ToLower(strings.TrimSpace(token))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(n.ID), q) ||
		strings.Contains(strings.ToLower(n.Label), q) ||
		strings.Contains(strings.ToLower(n.File), q) ||
		strings.Contains(strings.ToLower(n.Subsystem), q) {
		return true
	}
	for _, sym := range n.Symbols {
		if strings.Contains(strings.ToLower(sym), q) {
			return true
		}
	}
	for _, sd := range n.SymbolDefs {
		if strings.Contains(strings.ToLower(sd.Name), q) {
			return true
		}
	}
	return false
}

func effectiveNodeInDegree(n GraphNode, idx *GraphIndex) int {
	deg := n.InDegree
	if idx != nil && len(idx.inAdj[n.ID]) > deg {
		deg = len(idx.inAdj[n.ID])
	}
	return deg
}

func effectiveNodeOutDegree(n GraphNode, idx *GraphIndex) int {
	deg := n.OutDegree
	if idx != nil && len(idx.outAdj[n.ID]) > deg {
		deg = len(idx.outAdj[n.ID])
	}
	return deg
}

func effectiveNodeDegree(n GraphNode, idx *GraphIndex) int {
	deg := n.Degree
	if idx != nil {
		edgeDeg := len(idx.inAdj[n.ID]) + len(idx.outAdj[n.ID])
		if edgeDeg > deg {
			deg = edgeDeg
		}
	}
	return deg
}

func sortGQLNodes(nodes []GraphNode, sortBy string, idx *GraphIndex) {
	sort.Slice(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		switch sortBy {
		case "degree":
			da, db := effectiveNodeDegree(a, idx), effectiveNodeDegree(b, idx)
			if da != db {
				return da > db
			}
		case "indegree":
			da, db := effectiveNodeInDegree(a, idx), effectiveNodeInDegree(b, idx)
			if da != db {
				return da > db
			}
		case "outdegree":
			da, db := effectiveNodeOutDegree(a, idx), effectiveNodeOutDegree(b, idx)
			if da != db {
				return da > db
			}
		case "complexity":
			if a.Complexity != b.Complexity {
				return a.Complexity > b.Complexity
			}
		case "churn":
			if a.CommitCount != b.CommitCount {
				return a.CommitCount > b.CommitCount
			}
		case "name":
			la := strings.ToLower(a.Label)
			lb := strings.ToLower(b.Label)
			if la == "" {
				la = strings.ToLower(a.ID)
			}
			if lb == "" {
				lb = strings.ToLower(b.ID)
			}
			if la != lb {
				return la < lb
			}
			return a.ID < b.ID
		default: // pagerank
			if a.PageRank != b.PageRank {
				return a.PageRank > b.PageRank
			}
		}

		// Deterministic fallback tie-breakers
		if a.PageRank != b.PageRank {
			return a.PageRank > b.PageRank
		}
		da, db := effectiveNodeDegree(a, idx), effectiveNodeDegree(b, idx)
		if da != db {
			return da > db
		}
		return a.ID < b.ID
	})
}

func parseGQLQuery(query string) (gqlParsedQuery, error) {
	out := gqlParsedQuery{
		terms:      []string{},
		predicates: []gqlPredicate{},
		sortBy:     "pagerank",
		limit:      gqlDefaultLimit,
	}

	if len(query) > gqlMaxQueryLen {
		return out, fmt.Errorf("Abfrage zu lang (max. %d Zeichen)", gqlMaxQueryLen)
	}
	rawTokens, err := tokenizeGQL(query)
	if err != nil {
		return out, err
	}
	if len(rawTokens) > gqlMaxTerms {
		return out, fmt.Errorf("zu viele Terme in der Abfrage (max. %d)", gqlMaxTerms)
	}

	for _, tok := range rawTokens {
		if tok == "" {
			continue
		}
		out.terms = append(out.terms, tok)

		negated := false
		body := tok
		if strings.HasPrefix(body, "!") && len(body) > 1 {
			negated = true
			body = body[1:]
		}

		colonIdx := strings.IndexByte(body, ':')
		if colonIdx <= 0 {
			out.predicates = append(out.predicates, gqlPredicate{
				negated: negated,
				kind:    "bare",
				rawVal:  body,
			})
			continue
		}

		key := strings.ToLower(strings.TrimSpace(body[:colonIdx]))
		val := strings.TrimSpace(body[colonIdx+1:])

		switch key {
		case "kind":
			if val == "" {
				return out, fmt.Errorf("fehlender Wert für Filter 'kind:'")
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: "kind", rawVal: val})

		case "language", "lang":
			if val == "" {
				return out, fmt.Errorf("fehlender Wert für Filter '%s:'", key)
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: "language", rawVal: val})

		case "subsystem", "sub":
			if val == "" {
				return out, fmt.Errorf("fehlender Wert für Filter '%s:'", key)
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: "subsystem", rawVal: val})

		case "degree", "indegree", "in_degree", "outdegree", "out_degree", "complexity", "commits", "churn", "pagerank":
			nf, err := parseGQLNumeric(val)
			if err != nil {
				return out, fmt.Errorf("ungültiger Zahlenfilter '%s:%s': %w", key, val, err)
			}
			normKey := normalizeGQLNumericKey(key)
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: normKey, rawVal: val, num: nf})

		case "has":
			if val == "" {
				return out, fmt.Errorf("fehlende Relation für Filter 'has:'")
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: "has", rawVal: val})

		case "calls", "called_by", "imports", "imported_by", "co_changes_with":
			if val == "" {
				return out, fmt.Errorf("fehlendes Ziel für Filter '%s:'", key)
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: key, rawVal: val})

		case "cycle", "orphan", "test":
			bv, err := parseGQLBool(val)
			if err != nil {
				return out, fmt.Errorf("ungültiger Bool-Wert für '%s:%s' (erwartet true oder false)", key, val)
			}
			if key == "cycle" {
				out.needCycles = true
			}
			if key == "orphan" {
				out.needOrphan = true
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: key, rawVal: val, boolVal: bv})

		case "hotspot":
			if val == "" {
				return out, fmt.Errorf("fehlender Wert für Filter 'hotspot:'")
			}
			out.predicates = append(out.predicates, gqlPredicate{negated: negated, kind: "hotspot", rawVal: val})

		case "sort":
			normSort, ok := normalizeGQLSort(val)
			if !ok {
				return out, fmt.Errorf("unbekannte Sortierung %q (erlaubt: pagerank, degree, indegree, outdegree, complexity, churn, name)", val)
			}
			out.sortBy = normSort

		case "limit":
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 {
				return out, fmt.Errorf("ungültiges Limit %q", val)
			}
			if n < gqlMinLimit {
				n = gqlDefaultLimit
			}
			if n > gqlMaxLimit {
				n = gqlMaxLimit
			}
			out.limit = n

		default:
			// Unrecognized prefix (e.g. node IDs like "pkg:internal/server" or "route:GET") -> treat as bare text search.
			out.predicates = append(out.predicates, gqlPredicate{
				negated: negated,
				kind:    "bare",
				rawVal:  body,
			})
		}
	}

	return out, nil
}

func normalizeGQLNumericKey(key string) string {
	switch key {
	case "in_degree":
		return "indegree"
	case "out_degree":
		return "outdegree"
	case "churn":
		return "commits"
	default:
		return key
	}
}

func normalizeGQLSort(val string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "pagerank", "pr":
		return "pagerank", true
	case "degree", "deg":
		return "degree", true
	case "indegree", "in_degree":
		return "indegree", true
	case "outdegree", "out_degree":
		return "outdegree", true
	case "complexity", "comp":
		return "complexity", true
	case "churn", "commits":
		return "churn", true
	case "name", "label", "id":
		return "name", true
	default:
		return "", false
	}
}

func parseGQLBool(val string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "1", "yes", "ja":
		return true, nil
	case "false", "0", "no", "nein":
		return false, nil
	default:
		return false, fmt.Errorf("erwartet true oder false")
	}
}

func parseGQLNumeric(raw string) (gqlNumericFilter, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return gqlNumericFilter{}, fmt.Errorf("leerer Vergleichswert")
	}

	op := gqlOpEq
	switch {
	case strings.HasPrefix(s, ">="):
		op = gqlOpGte
		s = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, "<="):
		op = gqlOpLte
		s = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, "!="):
		op = gqlOpNe
		s = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, "=="):
		op = gqlOpEq
		s = strings.TrimSpace(s[2:])
	case strings.HasPrefix(s, ">"):
		op = gqlOpGt
		s = strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, "<"):
		op = gqlOpLt
		s = strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, "="):
		op = gqlOpEq
		s = strings.TrimSpace(s[1:])
	}

	numVal, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return gqlNumericFilter{}, fmt.Errorf("keine gültige Zahl: %q", s)
	}
	return gqlNumericFilter{op: op, val: numVal}, nil
}

// tokenizeGQL splits a GQL query into space-separated terms while preserving quoted values
// such as subsystem:"internal/server" or "GET /api/v1/users".
func tokenizeGQL(query string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inQuote := rune(0)
	hasToken := false
	escaped := false

	runes := []rune(query)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if escaped {
			cur.WriteRune(r)
			escaped = false
			hasToken = true
			continue
		}
		if inQuote != 0 {
			if r == '\\' && i+1 < len(runes) {
				escaped = true
				continue
			}
			if r == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteRune(r)
			hasToken = true
			continue
		}

		if unicode.IsSpace(r) {
			if hasToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				hasToken = false
			}
			continue
		}

		if r == '"' || r == '\'' {
			inQuote = r
			hasToken = true
			continue
		}

		cur.WriteRune(r)
		hasToken = true
	}

	if inQuote != 0 {
		return nil, fmt.Errorf("nicht geschlossenes Anführungszeichen in der Abfrage")
	}
	if hasToken {
		tokens = append(tokens, cur.String())
	}
	if tokens == nil {
		return []string{}, nil
	}
	return tokens, nil
}

func formatGQLSummary(totalMatch, returnedNodes, edgeCount int, sortBy string) string {
	if totalMatch == 0 {
		return fmt.Sprintf("Keine passenden Knoten gefunden (Sortierung: %s).", sortBy)
	}
	if returnedNodes < totalMatch {
		return fmt.Sprintf("%d von %d passenden Knoten angezeigt (Sortierung: %s, %d induzierte Kanten).",
			returnedNodes, totalMatch, sortBy, edgeCount)
	}
	if totalMatch == 1 {
		return fmt.Sprintf("1 passender Knoten gefunden (Sortierung: %s, %d induzierte Kanten).",
			sortBy, edgeCount)
	}
	return fmt.Sprintf("%d passende Knoten gefunden (Sortierung: %s, %d induzierte Kanten).",
		totalMatch, sortBy, edgeCount)
}
