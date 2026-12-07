package codegraph

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	impactDefaultMaxHops  = 3
	impactMinMaxHops      = 1
	impactMaxMaxHops      = 5
	impactGitTimeout      = 3 * time.Second
	impactMaxFuzzyTargets = 64
)

// AnalyzeImpact computes the downstream blast radius of modifying one or more target files,
// node IDs, symbol names, or routes using weighted reverse-dependency BFS up to maxHops.
func AnalyzeImpact(g *CodeGraphSummary, targets []string, maxHops int) ImpactReport {
	if maxHops <= 0 {
		maxHops = impactDefaultMaxHops
	}
	if maxHops < impactMinMaxHops {
		maxHops = impactMinMaxHops
	}
	if maxHops > impactMaxMaxHops {
		maxHops = impactMaxMaxHops
	}

	cleanTargets := make([]string, 0, len(targets))
	seenTargets := make(map[string]bool, len(targets))
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" || seenTargets[t] || config.IsProtectedPath(t) {
			continue
		}
		seenTargets[t] = true
		cleanTargets = append(cleanTargets, t)
	}

	report := ImpactReport{
		Targets:         cleanTargets,
		ResolvedSeeds:   []GraphNode{},
		MaxHops:         maxHops,
		RiskLevel:       "low",
		RiskScore:       0,
		AffectedNodes:   []ImpactedNode{},
		AffectedRoutes:  []GraphNode{},
		AffectedTests:   []GraphNode{},
		CoChangeFiles:   []string{},
		AffectedSubsys:  []string{},
		RecommendedCmds: []string{},
	}

	if g == nil || len(g.Nodes) == 0 || len(cleanTargets) == 0 {
		report.Summary = "Keine Zielknoten für die Impact-Analyse gefunden."
		return report
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	maxGraphPR := 0.0
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
		if n.PageRank > maxGraphPR {
			maxGraphPR = n.PageRank
		}
	}

	seedSet := make(map[string]bool, len(cleanTargets))
	fuzzyLookups, fuzzySkipped := 0, 0
	for _, t := range cleanTargets {
		n, ok := nodeByID[t]
		// resolveNode scans the whole graph per call; huge target lists (agent input, mass git diffs) must not multiply that.
		if !ok && fuzzyLookups < impactMaxFuzzyTargets {
			fuzzyLookups++
			n, ok = resolveNode(g, t)
		} else if !ok {
			fuzzySkipped++
		}
		if ok && !seedSet[n.ID] {
			if config.IsProtectedPath(n.ID) || config.IsProtectedPath(n.File) {
				continue
			}
			seedSet[n.ID] = true
			report.ResolvedSeeds = append(report.ResolvedSeeds, n)
		}
	}

	if fuzzySkipped > 0 {
		report.Truncated = true
		report.TruncationNote = fmt.Sprintf("%d Ziele ohne exakte Knoten-ID nicht aufgelöst (Limit %d unscharfe Suchen); der Impact kann größer sein.", fuzzySkipped, impactMaxFuzzyTargets)
	}
	if len(report.ResolvedSeeds) == 0 {
		report.Summary = "Keine der angegebenen Ziele konnten im Code-Graph aufgelöst werden."
		if report.Truncated {
			report.Summary += " " + report.TruncationNote
		}
		return report
	}

	type impactStep struct {
		next     string
		relation string
		weight   float64
		isTest   bool
	}

	// Build structural reverse-dependency adjacency plus Go package DEFINES owner map and CO_CHANGES_WITH map.
	structAdj := make(map[string][]impactStep, len(g.Nodes))
	ownerPkg := make(map[string][]string)
	coChangeAdj := make(map[string][]impactStep)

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
		case "IMPORTS", "CALLS", "INJECTS", "USES_TYPE", "REFERENCES", "TESTS", "ROUTES_TO":
			// Reverse dependency: e.From depends on e.To -> changing e.To impacts e.From.
			w := impactEdgeWeight(e.Relation, e.Weight)
			structAdj[e.To] = append(structAdj[e.To], impactStep{
				next:     e.From,
				relation: e.Relation,
				weight:   w,
				isTest:   e.Relation == "TESTS",
			})
			// Outgoing ROUTES_TO: changing a handler impacts the served API route.
			if e.Relation == "ROUTES_TO" {
				structAdj[e.From] = append(structAdj[e.From], impactStep{
					next:     e.To,
					relation: "ROUTES_TO",
					weight:   impactEdgeWeight("ROUTES_TO", e.Weight),
				})
			}

		case "DEFINES":
			// Go package membership bridge: file <-DEFINES- pkg:dir allows cross-package IMPORTS traversal.
			if fromNode, ok := nodeByID[e.From]; ok && fromNode.Kind == "package" {
				ownerPkg[e.To] = append(ownerPkg[e.To], e.From)
			}

		case "CO_CHANGES_WITH":
			w := impactEdgeWeight("CO_CHANGES_WITH", e.Weight)
			coChangeAdj[e.From] = append(coChangeAdj[e.From], impactStep{
				next:     e.To,
				relation: "CO_CHANGES_WITH",
				weight:   w,
			})
			coChangeAdj[e.To] = append(coChangeAdj[e.To], impactStep{
				next:     e.From,
				relation: "CO_CHANGES_WITH",
				weight:   w,
			})
		}
	}

	// Deterministic adjacency ordering (higher weight first, then node ID).
	for k := range structAdj {
		sort.Slice(structAdj[k], func(i, j int) bool {
			if structAdj[k][i].weight != structAdj[k][j].weight {
				return structAdj[k][i].weight > structAdj[k][j].weight
			}
			if structAdj[k][i].relation != structAdj[k][j].relation {
				return structAdj[k][i].relation < structAdj[k][j].relation
			}
			return structAdj[k][i].next < structAdj[k][j].next
		})
	}
	for k := range coChangeAdj {
		sort.Slice(coChangeAdj[k], func(i, j int) bool {
			if coChangeAdj[k][i].weight != coChangeAdj[k][j].weight {
				return coChangeAdj[k][i].weight > coChangeAdj[k][j].weight
			}
			return coChangeAdj[k][i].next < coChangeAdj[k][j].next
		})
	}

	type reachState struct {
		distance      int
		via           string
		viaTest       bool
		hasStructural bool
		score         float64
	}

	type bfsItem struct {
		id      string
		dist    int
		via     string
		score   float64
		viaTest bool
	}

	reached := make(map[string]*reachState)
	visitedBridge := make(map[string]int) // shortest dist at which a package bridge was expanded
	queue := make([]bfsItem, 0, len(report.ResolvedSeeds)*2)

	enqueueBridges := func(fileID string, dist int, via string, score float64) {
		for _, pkgID := range ownerPkg[fileID] {
			if seedSet[pkgID] {
				continue
			}
			if prev, ok := visitedBridge[pkgID]; ok && prev <= dist {
				continue
			}
			visitedBridge[pkgID] = dist
			queue = append(queue, bfsItem{
				id:    pkgID,
				dist:  dist,
				via:   via,
				score: score,
			})
		}
	}

	for _, seed := range report.ResolvedSeeds {
		queue = append(queue, bfsItem{
			id:    seed.ID,
			dist:  0,
			via:   "",
			score: 1.0,
		})
		enqueueBridges(seed.ID, 0, "", 1.0)
	}

	// Pass 1: Structural weighted reverse-dependency BFS.
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		if curr.dist >= maxHops {
			continue
		}

		for _, step := range structAdj[curr.id] {
			if seedSet[step.next] {
				continue
			}
			nextNode, ok := nodeByID[step.next]
			if !ok {
				continue
			}
			if config.IsProtectedPath(nextNode.ID) || config.IsProtectedPath(nextNode.File) {
				continue
			}

			nextDist := curr.dist + 1
			hopDecay := 1.0 / float64(nextDist)
			centralityBoost := 1.0 + math.Min(0.5, float64(nextNode.Degree)*0.05)
			if maxGraphPR > 0 {
				centralityBoost += 0.35 * (nextNode.PageRank / maxGraphPR)
			}
			nextScore := curr.score * step.weight * hopDecay * centralityBoost
			nextVia := step.relation
			if curr.via != "" {
				nextVia = curr.via + " -> " + step.relation
			}
			nextViaTest := curr.viaTest || step.isTest

			if existing, seen := reached[step.next]; seen {
				if nextViaTest {
					existing.viaTest = true
				}
				if nextScore > existing.score {
					existing.score = nextScore
				}
				if nextDist < existing.distance {
					existing.distance = nextDist
					existing.via = nextVia
				}
				continue
			}

			reached[step.next] = &reachState{
				distance:      nextDist,
				via:           nextVia,
				viaTest:       nextViaTest,
				hasStructural: true,
				score:         nextScore,
			}

			// Do not keep expanding from test files into unrelated code, but DO expand routes & code files.
			if !nextViaTest && !impactIsTestFile(nextNode.File) && !impactIsTestFile(nextNode.ID) {
				queue = append(queue, bfsItem{
					id:      step.next,
					dist:    nextDist,
					via:     nextVia,
					score:   nextScore,
					viaTest: false,
				})
				enqueueBridges(step.next, nextDist, nextVia, nextScore)
			}
		}
	}

	// Pass 2: Temporal CO_CHANGES_WITH warnings (bidirectional from seeds and structurally impacted nodes).
	coChangeFileSet := make(map[string]bool)
	recordCoChange := func(sourceID string, sourceDist int, sourceVia string) {
		if sourceDist >= maxHops {
			return
		}
		for _, step := range coChangeAdj[sourceID] {
			if seedSet[step.next] {
				continue
			}
			partner, ok := nodeByID[step.next]
			if !ok {
				continue
			}
			if config.IsProtectedPath(partner.ID) || config.IsProtectedPath(partner.File) {
				continue
			}
			fileLabel := partner.File
			if fileLabel == "" {
				fileLabel = partner.ID
			}
			if sourceDist == 0 {
				coChangeFileSet[fileLabel] = true
			}

			if _, alreadyStruct := reached[step.next]; alreadyStruct {
				continue
			}
			coChangeFileSet[fileLabel] = true
			nextDist := sourceDist + 1
			via := "CO_CHANGES_WITH"
			if sourceVia != "" {
				via = sourceVia + " -> CO_CHANGES_WITH"
			}
			reached[step.next] = &reachState{
				distance:      nextDist,
				via:           via,
				viaTest:       false,
				hasStructural: false,
				score:         step.weight / float64(nextDist),
			}
		}
	}

	for _, seed := range report.ResolvedSeeds {
		recordCoChange(seed.ID, 0, "")
	}
	// Snapshot structural nodes at distance 1 so we don't mutate map while ranging.
	var dist1Struct []string
	for id, st := range reached {
		if st.hasStructural && st.distance == 1 {
			dist1Struct = append(dist1Struct, id)
		}
	}
	sort.Strings(dist1Struct)
	for _, id := range dist1Struct {
		st := reached[id]
		recordCoChange(id, st.distance, st.via)
	}

	// Classify reached nodes into ImpactedNode entries and summary buckets.
	subsysSet := make(map[string]bool)
	for _, seed := range report.ResolvedSeeds {
		if seed.Subsystem != "" {
			subsysSet[seed.Subsystem] = true
		}
	}

	for id, st := range reached {
		n := nodeByID[id]
		if n.Subsystem != "" {
			subsysSet[n.Subsystem] = true
		}

		kind := impactClassifyNode(n, st.distance, st.viaTest, st.hasStructural)
		score := math.Round(st.score*1000) / 1000
		// Weights/PageRank may come from a repo-committed graph.json; JSON cannot encode Inf/NaN.
		if math.IsInf(score, 0) || math.IsNaN(score) {
			score = 0
		}
		impacted := ImpactedNode{
			Node:       n,
			Distance:   st.distance,
			Via:        st.via,
			ImpactKind: kind,
			Score:      score,
		}
		report.AffectedNodes = append(report.AffectedNodes, impacted)

		switch kind {
		case "route":
			report.AffectedRoutes = append(report.AffectedRoutes, n)
		case "test":
			report.AffectedTests = append(report.AffectedTests, n)
		case "direct":
			report.DirectCount++
		case "transitive":
			report.TransitiveCount++
		}
	}

	sort.Slice(report.AffectedNodes, func(i, j int) bool {
		if report.AffectedNodes[i].Distance != report.AffectedNodes[j].Distance {
			return report.AffectedNodes[i].Distance < report.AffectedNodes[j].Distance
		}
		if report.AffectedNodes[i].Score != report.AffectedNodes[j].Score {
			return report.AffectedNodes[i].Score > report.AffectedNodes[j].Score
		}
		return report.AffectedNodes[i].Node.ID < report.AffectedNodes[j].Node.ID
	})

	sort.Slice(report.AffectedRoutes, func(i, j int) bool {
		return report.AffectedRoutes[i].Label < report.AffectedRoutes[j].Label
	})
	sort.Slice(report.AffectedTests, func(i, j int) bool {
		return report.AffectedTests[i].ID < report.AffectedTests[j].ID
	})

	for f := range coChangeFileSet {
		report.CoChangeFiles = append(report.CoChangeFiles, f)
	}
	sort.Strings(report.CoChangeFiles)

	for s := range subsysSet {
		report.AffectedSubsys = append(report.AffectedSubsys, s)
	}
	sort.Strings(report.AffectedSubsys)

	report.RiskScore, report.RiskLevel = impactComputeRisk(report, maxGraphPR)
	report.RecommendedCmds = impactBuildCommands(report)
	report.Summary = impactBuildSummary(report)
	if report.Truncated {
		report.Summary += " " + report.TruncationNote
	}

	return report
}

// AnalyzeGitDiffImpact inspects uncommitted/staged/untracked files in rootPath via git status
// and runs AnalyzeImpact to compute the live pre-commit blast radius.
func AnalyzeGitDiffImpact(g *CodeGraphSummary, rootPath string, maxHops int) (ImpactReport, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		return AnalyzeImpact(g, nil, maxHops), errors.New("rootPath must not be empty")
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return AnalyzeImpact(g, nil, maxHops), config.ErrProtectedPath
	}

	ctx, cancel := context.WithTimeout(context.Background(), impactGitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", cleanRoot, "-c", "core.quotepath=false", "status", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return AnalyzeImpact(g, nil, maxHops), fmt.Errorf("git status in %s: %w", cleanRoot, err)
	}

	changedFiles := impactParsePorcelain(string(out))
	if len(changedFiles) == 0 {
		rep := AnalyzeImpact(g, nil, maxHops)
		rep.Summary = "Keine geänderten Code-Dateien im Git-Arbeitsverzeichnis gefunden."
		return rep, nil
	}

	return AnalyzeImpact(g, changedFiles, maxHops), nil
}

func impactParsePorcelain(raw string) []string {
	lines := strings.Split(raw, "\n")
	seen := make(map[string]bool)
	out := make([]string, 0, len(lines))

	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if len(line) < 4 {
			continue
		}
		pathPart := strings.TrimSpace(line[3:])
		if pathPart == "" {
			continue
		}
		// Rename format: "old/path -> new/path"
		if idx := strings.LastIndex(pathPart, " -> "); idx >= 0 {
			pathPart = strings.TrimSpace(pathPart[idx+4:])
		}
		pathPart = strings.Trim(pathPart, `"`)
		pathPart = filepath.ToSlash(pathPart)
		pathPart = strings.TrimPrefix(pathPart, "./")
		if pathPart == "" || strings.HasSuffix(pathPart, "/") {
			continue
		}
		if config.IsProtectedPath(pathPart) {
			continue
		}
		if pathPart == graphDirName || strings.HasPrefix(pathPart, graphDirName+"/") {
			continue
		}
		if pathPart == ".git" || strings.HasPrefix(pathPart, ".git/") {
			continue
		}
		if !seen[pathPart] {
			seen[pathPart] = true
			out = append(out, pathPart)
		}
	}
	sort.Strings(out)
	return out
}

func impactEdgeWeight(relation string, explicit float64) float64 {
	if explicit > 0 {
		return explicit
	}
	switch relation {
	case "CALLS":
		return 1.0
	case "IMPORTS":
		return 0.9
	case "INJECTS":
		return 0.9
	case "ROUTES_TO":
		return 0.95
	case "USES_TYPE":
		return 0.8
	case "TESTS":
		return 0.85
	case "REFERENCES":
		return 0.65
	case "CO_CHANGES_WITH":
		return 0.6
	default:
		return 0.5
	}
}

func impactIsTestFile(p string) bool {
	if p == "" {
		return false
	}
	lower := strings.ToLower(filepath.ToSlash(strings.TrimSpace(p)))
	base := path.Base(lower)
	return strings.HasSuffix(lower, "_test.go") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".spec.tsx") ||
		strings.HasSuffix(lower, ".test.tsx") ||
		strings.HasSuffix(lower, ".spec.js") ||
		strings.HasSuffix(lower, ".test.js") ||
		strings.HasSuffix(lower, "_test.py") ||
		strings.HasPrefix(base, "test_")
}

func impactClassifyNode(n GraphNode, distance int, viaTest, hasStructural bool) string {
	if n.Kind == "route" {
		return "route"
	}
	if viaTest || impactIsTestFile(n.File) || impactIsTestFile(n.ID) {
		return "test"
	}
	if !hasStructural {
		return "co_change"
	}
	if distance <= 1 {
		return "direct"
	}
	return "transitive"
}

func impactComputeRisk(report ImpactReport, maxGraphPR float64) (int, string) {
	directPts := min(30, report.DirectCount*8)
	transitivePts := min(25, report.TransitiveCount*4)
	routePts := min(20, len(report.AffectedRoutes)*10)

	maxSeedPR := 0.0
	maxSeedDeg := 0
	for _, s := range report.ResolvedSeeds {
		if s.PageRank > maxSeedPR {
			maxSeedPR = s.PageRank
		}
		if s.Degree > maxSeedDeg {
			maxSeedDeg = s.Degree
		}
	}

	prPts := 0
	if maxGraphPR > 0 && maxSeedPR > 0 {
		prPts = int(math.Round((maxSeedPR / maxGraphPR) * 15.0))
	}
	degPts := min(15, maxSeedDeg*2)
	centralityPts := max(prPts, degPts)

	subsysPts := 0
	if len(report.AffectedSubsys) > 1 {
		subsysPts = min(10, (len(report.AffectedSubsys)-1)*4)
	}

	coChangePts := min(5, len(report.CoChangeFiles)*2)

	score := directPts + transitivePts + routePts + centralityPts + subsysPts + coChangePts
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	level := "low"
	switch {
	case score >= 75:
		level = "critical"
	case score >= 50:
		level = "high"
	case score >= 25:
		level = "medium"
	default:
		level = "low"
	}
	return score, level
}

func impactBuildCommands(report ImpactReport) []string {
	cmds := make([]string, 0, 6)
	seen := make(map[string]bool)
	addCmd := func(c string) {
		if c == "" || seen[c] {
			return
		}
		seen[c] = true
		cmds = append(cmds, c)
	}

	goTestPkgs := make(map[string]bool)
	goSeedPkgs := make(map[string]bool)
	hasTS := false
	hasAngular := false
	hasTSTest := false
	hasPy := false
	hasRust := false

	inspectNode := func(n GraphNode, isTest bool) {
		_, rawID := splitFederatedNodeID(n.ID)
		f := filepath.ToSlash(n.File)
		if f == "" && n.Kind != "route" && n.Kind != "package" && !strings.HasPrefix(rawID, "pkg:") {
			f = filepath.ToSlash(rawID)
		}
		lower := strings.ToLower(f)

		switch {
		case n.Language == "go" || strings.HasSuffix(lower, ".go"):
			dir := path.Dir(f)
			if isTest || strings.HasSuffix(lower, "_test.go") {
				goTestPkgs[dir] = true
			} else if f != "" {
				goSeedPkgs[dir] = true
			}
		case n.Language == "typescript" || n.Language == "javascript" ||
			strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".tsx") ||
			strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".jsx"):
			hasTS = true
			if strings.Contains(lower, ".component.ts") || strings.Contains(lower, ".service.ts") ||
				strings.Contains(lower, ".module.ts") || strings.HasPrefix(lower, "web/") {
				hasAngular = true
			}
			if isTest || strings.HasSuffix(lower, ".spec.ts") || strings.HasSuffix(lower, ".test.ts") ||
				strings.HasSuffix(lower, ".spec.tsx") || strings.HasSuffix(lower, ".test.tsx") {
				hasTSTest = true
			}
		case n.Language == "python" || strings.HasSuffix(lower, ".py"):
			hasPy = true
		case n.Language == "rust" || strings.HasSuffix(lower, ".rs"):
			hasRust = true
		}
	}

	for _, t := range report.AffectedTests {
		inspectNode(t, true)
	}
	for _, s := range report.ResolvedSeeds {
		inspectNode(s, impactIsTestFile(s.File))
	}
	for _, a := range report.AffectedNodes {
		inspectNode(a.Node, a.ImpactKind == "test")
	}

	formatGoPkg := func(dir string) string {
		if dir == "" || dir == "." || dir == "/" {
			return "./..."
		}
		pkg := "./" + strings.TrimPrefix(dir, "./") + "/..."
		// Directory names come from the repo and these commands are pasted into shells and agent prompts.
		if strings.IndexFunc(pkg, func(r rune) bool {
			return !(r == '/' || r == '.' || r == '_' || r == '-' || r == '@' || r == '+' ||
				(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
		}) >= 0 {
			return "'" + strings.ReplaceAll(pkg, "'", `'\''`) + "'"
		}
		return pkg
	}

	if len(goTestPkgs) > 0 {
		dirs := make([]string, 0, len(goTestPkgs))
		for d := range goTestPkgs {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		for i, d := range dirs {
			if i >= 4 {
				break
			}
			addCmd("go test -race " + formatGoPkg(d))
		}
	} else if len(goSeedPkgs) > 0 {
		dirs := make([]string, 0, len(goSeedPkgs))
		for d := range goSeedPkgs {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		for i, d := range dirs {
			if i >= 3 {
				break
			}
			addCmd("go test -race " + formatGoPkg(d))
		}
	}

	if hasTS {
		if hasAngular {
			addCmd("npx ngc --noEmit")
		} else {
			addCmd("npx tsc --noEmit")
		}
		if hasTSTest || hasAngular {
			addCmd("npm test")
		}
	}
	if hasPy {
		addCmd("pytest")
	}
	if hasRust {
		addCmd("cargo test")
	}

	return cmds
}

func impactBuildSummary(report ImpactReport) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(
		"Risiko %s (Score %d/100): %d Ziel(e) betreffen %d direkte und %d transitive Abhängigkeiten, %d Route(n) sowie %d Test(s) über %d Subsystem(e).",
		strings.ToUpper(report.RiskLevel),
		report.RiskScore,
		len(report.ResolvedSeeds),
		report.DirectCount,
		report.TransitiveCount,
		len(report.AffectedRoutes),
		len(report.AffectedTests),
		len(report.AffectedSubsys),
	))
	if len(report.CoChangeFiles) > 0 {
		sb.WriteString(fmt.Sprintf(" Temporal gekoppelt (Co-Change): %d Datei(en).", len(report.CoChangeFiles)))
	}
	return sb.String()
}
