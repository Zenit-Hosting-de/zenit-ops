package codegraph

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	packerDefaultMaxTokens = 4000
	packerMinMaxTokens     = 500
	packerMaxMaxTokens     = 32000
	packerDefaultMaxFiles  = 12
	packerMinMaxFiles      = 1
	packerMaxMaxFiles      = 40
	packerCharsPerToken    = 4
	packerMaxSeedsDiffuse  = 15
	packerMaxReadBytes     = 512 * 1024
)

var packerStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true,
	"that": true, "this": true, "into": true, "have": true, "will": true,
	"der": true, "die": true, "das": true, "und": true, "mit": true,
	"ein": true, "eine": true, "einer": true, "den": true, "dem": true,
	"des": true, "von": true, "auf": true, "aus": true, "für": true,
	"ist": true, "sind": true, "wird": true, "bei": true, "oder": true,
}

// PackContext builds a token-budgeted, graph-ranked context bundle for an AI task using
// lexical + camelCase/snake_case matching, FocusFiles boosts, PageRank/Degree authority,
// and 2-hop graph diffusion along structural and co-change edges.
func PackContext(g *CodeGraphSummary, rootPath string, req ContextPackRequest) ContextPackResult {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = packerDefaultMaxTokens
	}
	if maxTokens < packerMinMaxTokens {
		maxTokens = packerMinMaxTokens
	}
	if maxTokens > packerMaxMaxTokens {
		maxTokens = packerMaxMaxTokens
	}

	maxFiles := req.MaxFiles
	if maxFiles <= 0 {
		maxFiles = packerDefaultMaxFiles
	}
	if maxFiles < packerMinMaxFiles {
		maxFiles = packerMinMaxFiles
	}
	if maxFiles > packerMaxMaxFiles {
		maxFiles = packerMaxMaxFiles
	}

	task := strings.TrimSpace(req.Task)
	res := ContextPackResult{
		Task:             task,
		TokenBudget:      maxTokens,
		EstimatedTokens:  0,
		FullRepoTokens:   0,
		SavingsPercent:   0,
		Files:            []PackedFileExcerpt{},
		RelatedRoutes:    []string{},
		RelatedTests:     []string{},
		CoChangeWarnings: []string{},
		PromptMarkdown:   "",
	}

	if g == nil || len(g.Nodes) == 0 {
		return res
	}

	effectiveRoot := strings.TrimSpace(rootPath)
	if effectiveRoot == "" {
		effectiveRoot = strings.TrimSpace(g.RootPath)
	}
	if effectiveRoot != "" {
		effectiveRoot = filepath.Clean(effectiveRoot)
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	maxPR := 0.0
	maxDeg := 0
	totalFileBytes := 0
	fileNodeCount := 0
	for _, n := range g.Nodes {
		if packerIsProtectedNode(n) {
			continue
		}
		nodeByID[n.ID] = n
		if n.PageRank > maxPR {
			maxPR = n.PageRank
		}
		if n.Degree > maxDeg {
			maxDeg = n.Degree
		}
		if n.Kind != "route" && n.Kind != "package" {
			fileNodeCount++
			if n.ByteSize > 0 {
				totalFileBytes += n.ByteSize
			}
		}
	}

	// Estimate full repository token count.
	if totalFileBytes > 0 {
		res.FullRepoTokens = max(1, totalFileBytes/packerCharsPerToken)
	} else {
		fc := g.FileCount
		if fc <= 0 {
			fc = fileNodeCount
		}
		res.FullRepoTokens = max(1, fc*900)
	}

	// Resolve FocusFiles (strictly ignoring protected Claude paths).
	focusIDs := make(map[string]bool, len(req.FocusFiles))
	for _, ff := range req.FocusFiles {
		ff = strings.TrimSpace(ff)
		if ff == "" || config.IsProtectedClaudePath(ff) {
			continue
		}
		if n, ok := resolveNode(g, ff); ok && !packerIsProtectedNode(n) {
			focusIDs[n.ID] = true
		}
	}

	qLower := strings.ToLower(task)
	baseTokens := tokenizeQuery(qLower)
	smartTokens := packerExtractSmartTokens(task)

	// Step 1: Base lexical + FocusFiles + PageRank/Degree authority scoring.
	baseScores := make(map[string]float64, len(nodeByID))
	reasons := make(map[string][]string, len(nodeByID))
	addReason := func(id, reason string) {
		for _, r := range reasons[id] {
			if r == reason {
				return
			}
		}
		reasons[id] = append(reasons[id], reason)
	}

	for id, n := range nodeByID {
		sc := 0.0
		if focusIDs[id] {
			sc += 200.0
			addReason(id, "Focus-Datei")
		}
		if qLower != "" {
			lex := float64(scoreNodeMatch(n, qLower, baseTokens))
			smart := packerScoreSmartTokens(n, smartTokens)
			if lex+smart > 0 {
				sc += lex + smart
				addReason(id, "Task-Match")
			}
		}

		authority := packerAuthorityNorm(n, maxPR, maxDeg)
		if sc > 0 {
			sc += authority * 25.0
		} else if qLower == "" && len(focusIDs) == 0 {
			sc = 10.0 + authority*40.0
			if n.Degree > 0 || n.PageRank > 0 {
				addReason(id, "Architektur-Hub")
			}
		}

		if sc > 0 {
			baseScores[id] = sc
		}
	}

	// Step 2: 2-Hop Graph Diffusion along IMPORTS / CALLS / ROUTES_TO / INJECTS / CO_CHANGES_WITH (+ TESTS if requested).
	type diffEdge struct {
		next     string
		relation string
		weight   float64
	}
	adj := make(map[string][]diffEdge, len(nodeByID))
	testNeighbors := make(map[string][]string)

	for _, e := range g.Edges {
		if _, ok := nodeByID[e.From]; !ok {
			continue
		}
		if _, ok := nodeByID[e.To]; !ok {
			continue
		}
		if e.From == e.To {
			continue
		}

		switch e.Relation {
		case "IMPORTS", "CALLS", "ROUTES_TO", "INJECTS", "USES_TYPE", "CO_CHANGES_WITH":
			w := 1.0
			if e.Relation == "CO_CHANGES_WITH" && e.Weight > 0 {
				w = math.Min(1.0, e.Weight)
			}
			adj[e.From] = append(adj[e.From], diffEdge{next: e.To, relation: e.Relation, weight: w})
			adj[e.To] = append(adj[e.To], diffEdge{next: e.From, relation: e.Relation, weight: w})

		case "DEFINES":
			// Bridge Go files <-> owning package nodes so diffusion crosses package boundaries.
			if nodeByID[e.From].Kind == "package" {
				adj[e.From] = append(adj[e.From], diffEdge{next: e.To, relation: "DEFINES", weight: 0.9})
				adj[e.To] = append(adj[e.To], diffEdge{next: e.From, relation: "DEFINES", weight: 0.9})
			}

		case "TESTS":
			testNeighbors[e.To] = append(testNeighbors[e.To], e.From)
			if req.IncludeTests {
				// Propagate from production node (e.To) to its test (e.From) only.
				adj[e.To] = append(adj[e.To], diffEdge{next: e.From, relation: "TESTS", weight: 0.75})
			}
		}
	}

	type seedEntry struct {
		id    string
		score float64
	}
	seeds := make([]seedEntry, 0, len(baseScores))
	for id, sc := range baseScores {
		seeds = append(seeds, seedEntry{id: id, score: sc})
	}
	sort.Slice(seeds, func(i, j int) bool {
		if seeds[i].score != seeds[j].score {
			return seeds[i].score > seeds[j].score
		}
		return seeds[i].id < seeds[j].id
	})
	if len(seeds) > packerMaxSeedsDiffuse {
		seeds = seeds[:packerMaxSeedsDiffuse]
	}

	finalScores := make(map[string]float64, len(nodeByID))
	for id, sc := range baseScores {
		finalScores[id] = sc
	}

	hop1Max := make(map[string]float64)
	hop2Max := make(map[string]float64)
	testBoostMax := make(map[string]float64)

	for _, seed := range seeds {
		seedNode := nodeByID[seed.id]
		seedIsTest := impactIsTestFile(seedNode.File) || impactIsTestFile(seedNode.ID)
		hop1Visited := make(map[string]bool)
		for _, e1 := range adj[seed.id] {
			if e1.next == seed.id {
				continue
			}
			hop1Visited[e1.next] = true
			if e1.relation == "TESTS" {
				if contrib := seed.score * 0.35; contrib > testBoostMax[e1.next] {
					testBoostMax[e1.next] = contrib
				}
				addReason(e1.next, "Zugehöriger Test")
				continue
			}
			contrib1 := seed.score * 0.45 * e1.weight
			if contrib1 > hop1Max[e1.next] {
				hop1Max[e1.next] = contrib1
			}
			if e1.relation == "CO_CHANGES_WITH" {
				addReason(e1.next, "Co-Change Nachbar")
			} else {
				addReason(e1.next, "1-Hop Nachbar ("+e1.relation+")")
			}

			for _, e2 := range adj[e1.next] {
				if e2.next == seed.id || e2.next == e1.next || hop1Visited[e2.next] {
					continue
				}
				if e2.relation == "TESTS" {
					if contrib := seed.score * 0.18; contrib > testBoostMax[e2.next] {
						testBoostMax[e2.next] = contrib
					}
					addReason(e2.next, "Zugehöriger Test")
					continue
				}
				contrib2 := seed.score * 0.20 * e1.weight * e2.weight
				if contrib2 > hop2Max[e2.next] {
					hop2Max[e2.next] = contrib2
				}
				if len(reasons[e2.next]) == 0 {
					addReason(e2.next, "2-Hop Nachbar ("+e2.relation+")")
				}
			}
		}

		if req.IncludeTests && !seedIsTest {
			for _, testID := range testNeighbors[seed.id] {
				if boost := seed.score * 0.35; boost > testBoostMax[testID] {
					testBoostMax[testID] = boost
				}
				addReason(testID, "Zugehöriger Test")
			}
		}
	}

	// If IncludeTests is true, also consider sibling test files matching top production seed stems
	// (merged via max with TESTS edge boost so tests are never double-boosted above production code).
	if req.IncludeTests && len(seeds) > 0 {
		seedStems := make(map[string]float64)
		for _, s := range seeds {
			n := nodeByID[s.id]
			if n.File != "" && !impactIsTestFile(n.File) {
				stem := packerFileStem(n.File)
				if stem != "" && s.score > seedStems[stem] {
					seedStems[stem] = s.score
				}
			}
		}
		for id, n := range nodeByID {
			if n.File != "" && impactIsTestFile(n.File) {
				stem := packerFileStem(n.File)
				if sc, ok := seedStems[stem]; ok {
					if boost := sc * 0.35; boost > testBoostMax[id] {
						testBoostMax[id] = boost
					}
					addReason(id, "Zugehöriger Test")
				}
			}
		}
	}

	for id, b1 := range hop1Max {
		finalScores[id] += b1
	}
	for id, b2 := range hop2Max {
		if _, has1 := hop1Max[id]; !has1 {
			finalScores[id] += b2
		} else {
			finalScores[id] += b2 * 0.25
		}
	}
	for id, tb := range testBoostMax {
		// Apply test boost strongly when test didn't already dominate via lexical match,
		// so related tests surface cleanly without eclipsing the primary production file.
		if baseScores[id] == 0 {
			finalScores[id] += tb
		} else {
			finalScores[id] += tb * 0.25
		}
	}

	// Prefer production files slightly over test files unless the task explicitly mentions testing
	// or the test file was passed in FocusFiles.
	taskMentionsTest := strings.Contains(qLower, "test") || strings.Contains(qLower, "spec")
	for id, n := range nodeByID {
		if finalScores[id] <= 0 || focusIDs[id] {
			continue
		}
		if (impactIsTestFile(n.File) || impactIsTestFile(n.ID)) && !taskMentionsTest {
			finalScores[id] *= 0.85
		}
	}

	// Step 3: Rank packable file nodes.
	type rankedCandidate struct {
		node  GraphNode
		score float64
	}
	candidates := make([]rankedCandidate, 0, len(nodeByID))
	seenFile := make(map[string]bool)
	for id, n := range nodeByID {
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if !packerIsSafeRelPath(filePath) {
			continue
		}
		sc := finalScores[id]
		if sc <= 0 {
			continue
		}
		if !req.IncludeTests && impactIsTestFile(filePath) && !focusIDs[id] && baseScores[id] == 0 {
			sc *= 0.35
		}
		if seenFile[filePath] {
			continue
		}
		seenFile[filePath] = true
		candidates = append(candidates, rankedCandidate{node: n, score: sc})
	}

	// Fallback: if nothing matched the task, pack top hubs by PageRank/Degree.
	if len(candidates) == 0 {
		for _, n := range nodeByID {
			if n.Kind == "route" || n.Kind == "package" {
				continue
			}
			filePath := n.File
			if filePath == "" {
				filePath = n.ID
			}
			if !packerIsSafeRelPath(filePath) || seenFile[filePath] {
				continue
			}
			seenFile[filePath] = true
			auth := packerAuthorityNorm(n, maxPR, maxDeg)
			candidates = append(candidates, rankedCandidate{node: n, score: 1.0 + auth*20.0})
			addReason(n.ID, "Architektur-Hub")
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].node.PageRank != candidates[j].node.PageRank {
			return candidates[i].node.PageRank > candidates[j].node.PageRank
		}
		if candidates[i].node.Degree != candidates[j].node.Degree {
			return candidates[i].node.Degree > candidates[j].node.Degree
		}
		return candidates[i].node.ID < candidates[j].node.ID
	})

	// Step 4: Greedily pack top-ranked files strictly within TokenBudget.
	charBudget := maxTokens * packerCharsPerToken
	// Reserve headroom for prompt header + related routes/tests/co-change footer.
	headerReserveChars := min(900, charBudget/5)
	fileCharBudget := max(200, charBudget-headerReserveChars)

	usedFileChars := 0
	packedIDs := make(map[string]bool, maxFiles)
	packedFiles := make([]PackedFileExcerpt, 0, min(maxFiles, len(candidates)))

	for idx, cand := range candidates {
		if len(packedFiles) >= maxFiles {
			break
		}
		remainingChars := fileCharBudget - usedFileChars
		if remainingChars < 120 {
			break
		}

		n := cand.node
		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}

		syms := make([]string, 0, min(10, len(n.Symbols)))
		for i := 0; i < len(n.Symbols) && i < 10; i++ {
			syms = append(syms, n.Symbols[i])
		}

		reasonText := strings.Join(reasons[n.ID], ", ")
		if reasonText == "" {
			reasonText = "Graph-Relevanz"
		}

		metaOverhead := 100 + len(filePath) + len(n.Subsystem) + len(reasonText) + len(strings.Join(syms, ", "))
		if metaOverhead >= remainingChars {
			break
		}

		excerpt := ""
		if req.IncludeSnippets && effectiveRoot != "" {
			slotsLeft := max(1, min(maxFiles-len(packedFiles), len(candidates)-idx))
			availForExcerpt := remainingChars - metaOverhead - 24
			perFileCap := max(260, min(2200, availForExcerpt/max(1, min(slotsLeft, 3))))
			if perFileCap > availForExcerpt {
				perFileCap = availForExcerpt
			}
			if perFileCap >= 120 {
				excerpt = packerReadSmartExcerpt(effectiveRoot, filePath, smartTokens, n.SymbolDefs, perFileCap)
			}
		}

		entryChars := metaOverhead + len(excerpt)
		if excerpt != "" {
			entryChars += 16 // markdown code fence overhead
		}
		if usedFileChars+entryChars > fileCharBudget {
			if excerpt != "" && usedFileChars+metaOverhead <= fileCharBudget {
				trimmedBudget := fileCharBudget - usedFileChars - metaOverhead - 20
				if trimmedBudget >= 80 {
					excerpt = truncateUTF8(excerpt, trimmedBudget)
					entryChars = metaOverhead + len(excerpt) + 16
				} else {
					excerpt = ""
					entryChars = metaOverhead
				}
			} else {
				break
			}
		}

		estTokens := max(1, (entryChars+packerCharsPerToken-1)/packerCharsPerToken)
		packedFiles = append(packedFiles, PackedFileExcerpt{
			NodeID:          n.ID,
			File:            filePath,
			Kind:            n.Kind,
			Subsystem:       n.Subsystem,
			RelevanceScore:  math.Round(cand.score*10) / 10,
			Reason:          reasonText,
			EstimatedTokens: estTokens,
			Symbols:         syms,
			Excerpt:         excerpt,
		})
		packedIDs[n.ID] = true
		usedFileChars += entryChars
	}

	res.Files = packedFiles

	// Step 5: Collect RelatedRoutes, RelatedTests, and CoChangeWarnings around packed nodes.
	routeSet := make(map[string]bool)
	testSet := make(map[string]bool)
	coChangeSet := make(map[string]bool)

	for _, n := range nodeByID {
		if n.Kind == "route" && finalScores[n.ID] > 0 {
			label := n.Label
			if label == "" {
				label = n.ID
			}
			routeSet[label] = true
		}
	}

	for _, e := range g.Edges {
		fromPacked := packedIDs[e.From]
		toPacked := packedIDs[e.To]
		if !fromPacked && !toPacked {
			continue
		}
		fromNode, okFrom := nodeByID[e.From]
		toNode, okTo := nodeByID[e.To]
		if !okFrom || !okTo {
			continue
		}

		if e.Relation == "ROUTES_TO" || e.Relation == "CALLS" {
			if toNode.Kind == "route" {
				label := toNode.Label
				if label == "" {
					label = toNode.ID
				}
				routeSet[label] = true
			}
			if fromNode.Kind == "route" {
				label := fromNode.Label
				if label == "" {
					label = fromNode.ID
				}
				routeSet[label] = true
			}
		}

		if e.Relation == "TESTS" && toPacked {
			tf := fromNode.File
			if tf == "" {
				tf = fromNode.ID
			}
			if packerIsSafeRelPath(tf) {
				testSet[tf] = true
			}
		}

		if e.Relation == "CO_CHANGES_WITH" {
			fA := fromNode.File
			if fA == "" {
				fA = fromNode.ID
			}
			fB := toNode.File
			if fB == "" {
				fB = toNode.ID
			}
			if packerIsSafeRelPath(fA) && packerIsSafeRelPath(fB) {
				if fA > fB {
					fA, fB = fB, fA
				}
				var warning string
				if e.Weight > 0 {
					warning = fmt.Sprintf("%s <-> %s (Co-Change %.0f%%)", fA, fB, e.Weight*100)
				} else {
					warning = fmt.Sprintf("%s <-> %s (Co-Change)", fA, fB)
				}
				coChangeSet[warning] = true
			}
		}
	}

	for _, pf := range packedFiles {
		if impactIsTestFile(pf.File) {
			testSet[pf.File] = true
		}
	}

	for r := range routeSet {
		res.RelatedRoutes = append(res.RelatedRoutes, r)
	}
	sort.Strings(res.RelatedRoutes)
	if len(res.RelatedRoutes) > 12 {
		res.RelatedRoutes = res.RelatedRoutes[:12]
	}

	for t := range testSet {
		res.RelatedTests = append(res.RelatedTests, t)
	}
	sort.Strings(res.RelatedTests)
	if len(res.RelatedTests) > 12 {
		res.RelatedTests = res.RelatedTests[:12]
	}

	for w := range coChangeSet {
		res.CoChangeWarnings = append(res.CoChangeWarnings, w)
	}
	sort.Strings(res.CoChangeWarnings)
	if len(res.CoChangeWarnings) > 10 {
		res.CoChangeWarnings = res.CoChangeWarnings[:10]
	}

	// Step 6: Render PromptMarkdown strictly bounded by TokenBudget * 4 chars, then compute final token metrics.
	md := packerRenderMarkdown(res, nodeByID, charBudget)
	res.PromptMarkdown = truncateUTF8(md, charBudget)
	res.EstimatedTokens = (len(res.PromptMarkdown) + packerCharsPerToken - 1) / packerCharsPerToken
	if res.EstimatedTokens > res.TokenBudget {
		res.EstimatedTokens = res.TokenBudget
	}

	if res.FullRepoTokens > 0 && res.EstimatedTokens < res.FullRepoTokens {
		pct := int(math.Round((1.0 - float64(res.EstimatedTokens)/float64(res.FullRepoTokens)) * 100.0))
		if pct < 0 {
			pct = 0
		}
		if pct > 99 {
			pct = 99
		}
		res.SavingsPercent = pct
	}

	return res
}

func packerIsProtectedNode(n GraphNode) bool {
	if config.IsProtectedClaudePath(n.ID) || config.IsProtectedClaudePath(n.File) {
		return true
	}
	return false
}

func packerIsSafeRelPath(rel string) bool {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return false
	}
	if config.IsProtectedClaudePath(rel) {
		return false
	}
	slash := filepath.ToSlash(rel)
	if strings.HasPrefix(slash, "/") || strings.HasPrefix(slash, "../") || strings.Contains(slash, "/../") || slash == ".." {
		return false
	}
	if slash == graphDirName || strings.HasPrefix(slash, graphDirName+"/") {
		return false
	}
	return true
}

func packerExtractSmartTokens(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 16)
	add := func(tok string) {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if len(tok) < 2 || packerStopWords[tok] || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}

	for _, raw := range tokenizeQuery(strings.ToLower(text)) {
		add(raw)
	}

	// Split camelCase, PascalCase, snake_case, kebab-case, and paths.
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			add(string(cur))
			cur = cur[:0]
		}
	}
	runes := []rune(text)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, unicode.ToLower(r))
	}
	flush()

	return out
}

func packerScoreSmartTokens(n GraphNode, tokens []string) float64 {
	if len(tokens) == 0 {
		return 0
	}
	idLower := strings.ToLower(n.ID)
	labelLower := strings.ToLower(n.Label)
	fileLower := strings.ToLower(n.File)
	subLower := strings.ToLower(n.Subsystem)

	score := 0.0
	hits := 0
	for _, tok := range tokens {
		matched := false
		if strings.Contains(idLower, tok) {
			score += 10
			matched = true
		}
		if strings.Contains(labelLower, tok) {
			score += 10
			matched = true
		}
		if fileLower != "" && strings.Contains(fileLower, tok) {
			score += 8
			matched = true
		}
		if strings.Contains(subLower, tok) {
			score += 6
			matched = true
		}
		for _, sym := range n.Symbols {
			symLower := strings.ToLower(sym)
			if symLower == tok {
				score += 22
				matched = true
				break
			}
			if strings.Contains(symLower, tok) {
				score += 12
				matched = true
				break
			}
		}
		if !matched {
			for _, sd := range n.SymbolDefs {
				nameLower := strings.ToLower(sd.Name)
				if nameLower == tok {
					score += 22
					matched = true
					break
				}
				if strings.Contains(nameLower, tok) {
					score += 12
					matched = true
					break
				}
			}
		}
		if matched {
			hits++
		}
	}
	if hits > 1 {
		score += float64(hits) * 6.0
	}
	return score
}

func packerAuthorityNorm(n GraphNode, maxPR float64, maxDeg int) float64 {
	var prNorm, degNorm float64
	if maxPR > 0 {
		prNorm = n.PageRank / maxPR
	}
	if maxDeg > 0 {
		degNorm = float64(n.Degree) / float64(maxDeg)
	}
	switch {
	case maxPR > 0 && maxDeg > 0:
		return 0.6*prNorm + 0.4*degNorm
	case maxPR > 0:
		return prNorm
	case maxDeg > 0:
		return degNorm
	default:
		return 0
	}
}

func packerFileStem(rel string) string {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(rel)))
	dir := path.Dir(slash)
	base := path.Base(slash)
	for _, suf := range []string{"_test.go", ".spec.ts", ".test.ts", ".spec.tsx", ".test.tsx", ".spec.js", ".test.js", ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs"} {
		if strings.HasSuffix(base, suf) {
			stem := strings.TrimSuffix(base, suf)
			if dir == "." {
				return stem
			}
			return dir + "/" + stem
		}
	}
	return ""
}

func packerReadSmartExcerpt(rootPath, relPath string, tokens []string, symbolDefs []SymbolDef, maxChars int) string {
	if maxChars <= 0 || !packerIsSafeRelPath(relPath) {
		return ""
	}
	if config.IsProtectedClaudePath(rootPath) {
		return ""
	}

	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return ""
	}
	absFile, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return ""
	}
	relCheck, err := filepath.Rel(absRoot, absFile)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return ""
	}
	if config.IsProtectedClaudePath(relCheck) || config.IsProtectedClaudePath(absFile) {
		return ""
	}

	// Verify symlinks do not escape rootPath or point to protected Claude files.
	realRoot, errRoot := filepath.EvalSymlinks(absRoot)
	realFile, errFile := filepath.EvalSymlinks(absFile)
	if errRoot != nil || errFile != nil {
		return ""
	}
	realRel, err := filepath.Rel(realRoot, realFile)
	if err != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
		return ""
	}
	if config.IsProtectedClaudePath(realRel) || config.IsProtectedClaudePath(realFile) {
		return ""
	}

	f, err := os.Open(realFile)
	if err != nil {
		return ""
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return ""
	}

	raw, err := io.ReadAll(io.LimitReader(f, packerMaxReadBytes))
	if err != nil || len(raw) == 0 {
		return ""
	}
	// Reject binary content.
	sniff := raw
	if len(sniff) > 4096 {
		sniff = sniff[:4096]
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		return ""
	}

	content := strings.TrimSpace(string(raw))
	if len(content) <= maxChars {
		return content
	}

	return packerExtractSmartExcerpt(content, tokens, symbolDefs, maxChars)
}

func packerExtractSmartExcerpt(content string, tokens []string, symbolDefs []SymbolDef, maxChars int) string {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return ""
	}

	symbolLines := make(map[int]bool, len(symbolDefs))
	for _, sd := range symbolDefs {
		if sd.Line > 0 && sd.Line <= len(lines) {
			symbolLines[sd.Line-1] = true
		}
	}

	type scoredLine struct {
		idx   int
		score int
	}
	scored := make([]scoredLine, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		sc := 0
		if i < 12 {
			sc += 15
		}
		if symbolLines[i] {
			sc += 35
		}
		if packerLooksLikeDecl(trimmed) {
			sc += 20
		}
		lower := strings.ToLower(trimmed)
		for _, tok := range tokens {
			if strings.Contains(lower, tok) {
				sc += 25
			}
		}
		if sc > 0 {
			scored = append(scored, scoredLine{idx: i, score: sc})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].idx < scored[j].idx
	})

	selected := make([]bool, len(lines))
	approxChars := 0
	// Always include top header lines first (package / imports / module signature).
	for i := 0; i < min(8, len(lines)); i++ {
		if approxChars+len(lines[i])+1 > maxChars/2 {
			break
		}
		selected[i] = true
		approxChars += len(lines[i]) + 1
	}

	// Add highest-scoring lines with ±2 lines of surrounding context.
	for _, sl := range scored {
		if approxChars >= maxChars {
			break
		}
		lo := max(0, sl.idx-1)
		hi := min(len(lines)-1, sl.idx+2)
		for i := lo; i <= hi; i++ {
			if selected[i] {
				continue
			}
			lineCost := len(lines[i]) + 1
			if approxChars+lineCost > maxChars {
				break
			}
			selected[i] = true
			approxChars += lineCost
		}
	}

	var sb strings.Builder
	prevIdx := -1
	for i, line := range lines {
		if !selected[i] {
			continue
		}
		if prevIdx >= 0 && i > prevIdx+1 {
			sb.WriteString("// ...\n")
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
		prevIdx = i
	}

	return truncateUTF8(strings.TrimSpace(sb.String()), maxChars)
}

func packerLooksLikeDecl(trimmed string) bool {
	prefixes := []string{
		"package ", "func ", "type ", "const ", "var ",
		"export ", "class ", "interface ", "function ", "async function ",
		"def ", "async def ", "pub fn ", "fn ", "struct ", "impl ", "enum ",
		"@Component", "@Injectable", "@NgModule", "CREATE TABLE",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	return false
}

func packerRenderMarkdown(res ContextPackResult, nodeByID map[string]GraphNode, charBudget int) string {
	var sb strings.Builder
	sb.WriteString("# Smart Context Pack\n\n")
	if res.Task != "" {
		sb.WriteString(fmt.Sprintf("- **Aufgabe:** %s\n", res.Task))
	}
	sb.WriteString(fmt.Sprintf("- **Token-Budget:** %d Tokens | **Dateien:** %d | **Repo-Basis:** ~%d Tokens\n",
		res.TokenBudget, len(res.Files), res.FullRepoTokens))

	if len(res.Files) > 0 {
		sb.WriteString("\n## Relevante Dateien\n")
		for i, f := range res.Files {
			if sb.Len() >= charBudget-120 {
				break
			}
			sb.WriteString(fmt.Sprintf("\n### %d. `%s` (%s | Score %.1f | %s)\n",
				i+1, f.File, f.Subsystem, f.RelevanceScore, f.Reason))
			if len(f.Symbols) > 0 {
				sb.WriteString(fmt.Sprintf("- Symbole: `%s`\n", strings.Join(f.Symbols, "`, `")))
			}
			if f.Excerpt != "" {
				lang := ""
				if n, ok := nodeByID[f.NodeID]; ok {
					lang = packerFenceLang(n.Language, f.File)
				}
				rem := charBudget - sb.Len() - 80
				if rem > 60 {
					body := truncateUTF8(f.Excerpt, rem)
					sb.WriteString("```" + lang + "\n")
					sb.WriteString(body)
					sb.WriteString("\n```\n")
				}
			}
		}
	}

	if len(res.RelatedRoutes) > 0 && sb.Len() < charBudget-80 {
		sb.WriteString("\n## Betroffene Routen\n")
		for _, r := range res.RelatedRoutes {
			sb.WriteString(fmt.Sprintf("- `%s`\n", r))
		}
	}
	if len(res.RelatedTests) > 0 && sb.Len() < charBudget-80 {
		sb.WriteString("\n## Zugehörige Tests\n")
		for _, t := range res.RelatedTests {
			sb.WriteString(fmt.Sprintf("- `%s`\n", t))
		}
	}
	if len(res.CoChangeWarnings) > 0 && sb.Len() < charBudget-80 {
		sb.WriteString("\n## Co-Change Warnungen\n")
		for _, w := range res.CoChangeWarnings {
			sb.WriteString(fmt.Sprintf("- %s\n", w))
		}
	}

	return strings.TrimSpace(sb.String())
}

func packerFenceLang(lang, file string) string {
	switch strings.ToLower(lang) {
	case "go":
		return "go"
	case "typescript":
		return "ts"
	case "javascript":
		return "js"
	case "python":
		return "python"
	case "rust":
		return "rust"
	case "sql":
		return "sql"
	case "markdown":
		return "markdown"
	case "yaml":
		return "yaml"
	case "json":
		return "json"
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(file)), ".")
	if ext == "tsx" || ext == "ts" {
		return "ts"
	}
	return ext
}
