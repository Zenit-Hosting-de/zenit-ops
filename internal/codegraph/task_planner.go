package codegraph

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	plannerDefaultMaxSteps = 10
	plannerMinMaxSteps     = 3
	plannerMaxMaxSteps     = 20
	plannerMaxImpactSeeds  = 5
)

const (
	phaseTypesContracts = "types_contracts"
	phaseBackendDomain  = "backend_domain"
	phaseBackendAPI     = "backend_api"
	phaseFrontendUI     = "frontend_ui"
	phaseVerification   = "verification"
)

type plannerCandidate struct {
	nodeID         string
	node           GraphNode
	file           string
	subsystem      string
	phase          string
	relevanceScore float64
	reason         string
	symbols        []string
	isFocus        bool
}

// PlanTaskFromGraph computes a deterministic, zero-LLM, dependency-ordered implementation and
// verification plan directly from the Code Knowledge Graph by combining PackContext and AnalyzeImpact.
func PlanTaskFromGraph(g *CodeGraphSummary, idx *GraphIndex, rootPath, task string, focusFiles []string, maxSteps int) TaskExecutionPlan {
	if maxSteps <= 0 {
		maxSteps = plannerDefaultMaxSteps
	}
	if maxSteps < plannerMinMaxSteps {
		maxSteps = plannerMinMaxSteps
	}
	if maxSteps > plannerMaxMaxSteps {
		maxSteps = plannerMaxMaxSteps
	}

	cleanTask := strings.TrimSpace(task)
	plan := TaskExecutionPlan{
		Task:              cleanTask,
		RiskLevel:         "low",
		RiskScore:         0,
		EstimatedFiles:    0,
		Steps:             []TaskPlanStep{},
		AffectedRoutes:    []string{},
		AffectedTests:     []string{},
		CoChangeChecklist: []string{},
		RecommendedCmds:   []string{},
		PlanMarkdown:      "",
		Summary:           "",
	}

	if g == nil || len(g.Nodes) == 0 {
		plan.Summary = "Kein Code-Graph verfügbar, um einen Ausführungsplan zu erstellen."
		plan.PlanMarkdown = "# Ausführungsplan\n\n_Kein Code-Graph verfügbar._\n"
		return plan
	}

	// Build fast node lookup (preferring pre-built GraphIndex when provided).
	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	if idx == nil {
		for _, n := range g.Nodes {
			nodeByID[n.ID] = n
		}
	}
	lookupNode := func(id string) (GraphNode, bool) {
		if idx != nil {
			return idx.Node(id)
		}
		n, ok := nodeByID[id]
		return n, ok
	}

	// Track which file nodes serve non-UI backend HTTP routes via ROUTES_TO edges.
	routeServers := make(map[string]bool)
	pkgOwners := make(map[string][]string) // pkgID -> []fileID
	for _, e := range g.Edges {
		switch e.Relation {
		case "ROUTES_TO":
			if target, ok := lookupNode(e.To); ok {
				if _, okRoute := contractParseBackendRoute(target); okRoute {
					routeServers[e.From] = true
				}
			}
		case "DEFINES":
			if fromNode, ok := lookupNode(e.From); ok && fromNode.Kind == "package" {
				pkgOwners[e.From] = append(pkgOwners[e.From], e.To)
			}
		}
	}

	// Track hotspots and God Nodes for per-step risk classification.
	hotspotRisk := make(map[string]string)
	if g.Analytics != nil {
		for _, h := range g.Analytics.Hotspots {
			if h.NodeID != "" {
				hotspotRisk[h.NodeID] = strings.ToLower(strings.TrimSpace(h.RiskLevel))
			}
			if h.File != "" {
				hotspotRisk[filepath.ToSlash(h.File)] = strings.ToLower(strings.TrimSpace(h.RiskLevel))
			}
		}
	}
	godNodeSet := make(map[string]bool, len(g.GodNodes))
	for _, gn := range g.GodNodes {
		godNodeSet[gn.ID] = true
	}

	// Filter protected paths out of focusFiles.
	cleanFocus := make([]string, 0, len(focusFiles))
	focusFileSet := make(map[string]bool, len(focusFiles))
	for _, f := range focusFiles {
		f = strings.TrimSpace(f)
		if f == "" || config.IsProtectedClaudePath(f) {
			continue
		}
		cleanFocus = append(cleanFocus, f)
		focusFileSet[filepath.ToSlash(f)] = true
	}

	// 1. Identify highest-signal files via PackContext.
	packed := PackContext(g, rootPath, ContextPackRequest{
		Task:            cleanTask,
		FocusFiles:      cleanFocus,
		MaxTokens:       4000,
		MaxFiles:        maxSteps,
		IncludeSnippets: false,
		IncludeTests:    true,
	})

	// 2. Select up to 5 top seed files for blast-radius Impact Analysis (preferring production files first).
	seedIDs := make([]string, 0, plannerMaxImpactSeeds)
	seedSeen := make(map[string]bool)
	addSeed := func(id string) {
		if id == "" || seedSeen[id] || len(seedIDs) >= plannerMaxImpactSeeds {
			return
		}
		if config.IsProtectedClaudePath(id) {
			return
		}
		seedSeen[id] = true
		seedIDs = append(seedIDs, id)
	}

	for _, pf := range packed.Files {
		if !impactIsTestFile(pf.File) && !impactIsTestFile(pf.NodeID) {
			addSeed(pf.NodeID)
		}
	}
	for _, pf := range packed.Files {
		addSeed(pf.NodeID)
	}
	for _, f := range cleanFocus {
		if len(seedIDs) >= plannerMaxImpactSeeds {
			break
		}
		if n, ok := resolveNode(g, f); ok {
			addSeed(n.ID)
		}
	}

	// 3. Run AnalyzeImpact(g, seedIDs, 2) to enrich risk, routes, tests, co-changes, and verification commands.
	impact := AnalyzeImpact(g, seedIDs, 2)
	plan.RiskLevel = impact.RiskLevel
	plan.RiskScore = impact.RiskScore

	routeSet := make(map[string]bool)
	for _, r := range impact.AffectedRoutes {
		lbl := strings.TrimSpace(r.Label)
		if lbl == "" {
			lbl = strings.TrimPrefix(r.ID, "route:")
		}
		if lbl != "" {
			routeSet[lbl] = true
		}
	}
	for _, r := range packed.RelatedRoutes {
		r = strings.TrimSpace(r)
		if r != "" {
			routeSet[r] = true
		}
	}
	for r := range routeSet {
		plan.AffectedRoutes = append(plan.AffectedRoutes, r)
	}
	sort.Strings(plan.AffectedRoutes)

	testSet := make(map[string]bool)
	for _, t := range impact.AffectedTests {
		tf := plannerNodeFile(t)
		if tf != "" && !config.IsProtectedClaudePath(tf) {
			testSet[tf] = true
		}
	}
	for _, t := range packed.RelatedTests {
		t = filepath.ToSlash(strings.TrimSpace(t))
		if t != "" && !config.IsProtectedClaudePath(t) {
			testSet[t] = true
		}
	}
	for _, pf := range packed.Files {
		if impactIsTestFile(pf.File) && !config.IsProtectedClaudePath(pf.File) {
			testSet[filepath.ToSlash(pf.File)] = true
		}
	}
	for t := range testSet {
		plan.AffectedTests = append(plan.AffectedTests, t)
	}
	sort.Strings(plan.AffectedTests)

	coChangeSet := make(map[string]bool)
	for _, cf := range impact.CoChangeFiles {
		cf = filepath.ToSlash(strings.TrimSpace(cf))
		if cf != "" && !config.IsProtectedClaudePath(cf) {
			coChangeSet[cf] = true
		}
	}
	for _, cw := range packed.CoChangeWarnings {
		cw = strings.TrimSpace(cw)
		if cw != "" && len(coChangeSet) == 0 {
			coChangeSet[cw] = true
		}
	}
	for cf := range coChangeSet {
		plan.CoChangeChecklist = append(plan.CoChangeChecklist, cf)
	}
	sort.Strings(plan.CoChangeChecklist)

	cmdSeen := make(map[string]bool)
	for _, cmd := range impact.RecommendedCmds {
		cmd = strings.TrimSpace(cmd)
		if cmd != "" && !cmdSeen[cmd] {
			cmdSeen[cmd] = true
			plan.RecommendedCmds = append(plan.RecommendedCmds, cmd)
		}
	}

	// 4. Assemble candidate steps from packed files (+ affected tests discovered by AnalyzeImpact).
	candidates := make([]plannerCandidate, 0, maxSteps)
	includedFiles := make(map[string]bool, maxSteps)
	hasVerificationStep := false

	for _, pf := range packed.Files {
		filePath := filepath.ToSlash(strings.TrimSpace(pf.File))
		if filePath == "" {
			filePath = filepath.ToSlash(strings.TrimSpace(pf.NodeID))
		}
		if filePath == "" || includedFiles[filePath] || config.IsProtectedClaudePath(filePath) || config.IsProtectedClaudePath(pf.NodeID) {
			continue
		}

		n, ok := lookupNode(pf.NodeID)
		if !ok {
			n = GraphNode{
				ID:        pf.NodeID,
				File:      filePath,
				Kind:      pf.Kind,
				Subsystem: pf.Subsystem,
				Symbols:   pf.Symbols,
			}
		}
		phase := plannerClassifyPhase(n, filePath, routeServers[n.ID])
		if phase == phaseVerification {
			hasVerificationStep = true
		}
		syms := plannerPickKeySymbols(pf.Symbols, n.Symbols, 6)
		includedFiles[filePath] = true
		candidates = append(candidates, plannerCandidate{
			nodeID:         n.ID,
			node:           n,
			file:           filePath,
			subsystem:      plannerSubsystem(n, filePath),
			phase:          phase,
			relevanceScore: pf.RelevanceScore,
			reason:         strings.TrimSpace(pf.Reason),
			symbols:        syms,
			isFocus:        focusFileSet[filePath] || focusFileSet[n.ID],
		})
	}

	// Ensure affected tests from AnalyzeImpact are represented as verification steps within maxSteps.
	for _, testNode := range impact.AffectedTests {
		tf := plannerNodeFile(testNode)
		if tf == "" || includedFiles[tf] || config.IsProtectedClaudePath(tf) {
			continue
		}
		if len(candidates) >= maxSteps {
			if hasVerificationStep {
				break
			}
			// Replace the lowest-relevance non-focus production candidate so at least 1 verification step is included.
			replaceIdx := -1
			for i := len(candidates) - 1; i >= 0; i-- {
				if !candidates[i].isFocus && candidates[i].phase != phaseVerification {
					replaceIdx = i
					break
				}
			}
			if replaceIdx < 0 {
				break
			}
			delete(includedFiles, candidates[replaceIdx].file)
			candidates = append(candidates[:replaceIdx], candidates[replaceIdx+1:]...)
		}
		includedFiles[tf] = true
		hasVerificationStep = true
		candidates = append(candidates, plannerCandidate{
			nodeID:         testNode.ID,
			node:           testNode,
			file:           tf,
			subsystem:      plannerSubsystem(testNode, tf),
			phase:          phaseVerification,
			relevanceScore: 10.0,
			reason:         "Betroffener Test (Impact-Analyse)",
			symbols:        plannerPickKeySymbols(testNode.Symbols, nil, 6),
		})
	}

	// Fallback recommended commands if AnalyzeImpact produced none.
	if len(plan.RecommendedCmds) == 0 && len(candidates) > 0 {
		plan.RecommendedCmds = plannerFallbackCommands(candidates)
	}

	// 5. Build intra-plan dependency map so files within the same phase are ordered dependencies-first.
	candByID := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		candByID[c.nodeID] = true
	}
	depsOf := make(map[string]map[string]bool, len(candidates))
	addDep := func(fromID, toID string) {
		if fromID == "" || toID == "" || fromID == toID {
			return
		}
		if !candByID[fromID] || !candByID[toID] {
			return
		}
		if depsOf[fromID] == nil {
			depsOf[fromID] = make(map[string]bool)
		}
		depsOf[fromID][toID] = true
	}

	for _, c := range candidates {
		var outEdges []GraphEdge
		if idx != nil {
			outEdges = idx.Outgoing(c.nodeID)
		} else {
			for _, e := range g.Edges {
				if e.From == c.nodeID {
					outEdges = append(outEdges, e)
				}
			}
		}
		for _, e := range outEdges {
			switch e.Relation {
			case "IMPORTS", "CALLS", "INJECTS", "USES_TYPE", "REFERENCES":
				if candByID[e.To] {
					addDep(c.nodeID, e.To)
				} else if members := pkgOwners[e.To]; len(members) > 0 {
					for _, mID := range members {
						addDep(c.nodeID, mID)
					}
				}
			}
		}
	}

	// 6. Group by phase in strict architectural order and topologically sort within each phase.
	phaseOrder := []string{
		phaseTypesContracts,
		phaseBackendDomain,
		phaseBackendAPI,
		phaseFrontendUI,
		phaseVerification,
	}
	byPhase := make(map[string][]plannerCandidate, len(phaseOrder))
	for _, c := range candidates {
		byPhase[c.phase] = append(byPhase[c.phase], c)
	}

	orderedCandidates := make([]plannerCandidate, 0, len(candidates))
	for _, phase := range phaseOrder {
		group := byPhase[phase]
		if len(group) == 0 {
			continue
		}
		orderedCandidates = append(orderedCandidates, plannerSortPhaseCandidates(group, depsOf)...)
	}

	// 7. Materialize sequential TaskPlanStep entries (1..N) with German Action/Reason and per-step Risk.
	plan.Steps = make([]TaskPlanStep, 0, len(orderedCandidates))
	for i, c := range orderedCandidates {
		risk := plannerStepRisk(c, hotspotRisk, godNodeSet, coChangeSet)
		action := plannerStepAction(c.phase, c.file, c.node)
		reason := plannerStepReason(c, risk, hotspotRisk, godNodeSet, coChangeSet)

		step := TaskPlanStep{
			Order:      i + 1,
			Phase:      c.phase,
			NodeID:     c.nodeID,
			File:       c.file,
			Subsystem:  c.subsystem,
			Action:     action,
			Reason:     reason,
			Risk:       risk,
			KeySymbols: c.symbols,
		}
		plan.Steps = append(plan.Steps, step)
	}

	plan.EstimatedFiles = len(plan.Steps)
	plan.PlanMarkdown = plannerRenderMarkdown(plan)
	plan.Summary = plannerBuildSummary(plan)

	return plan
}

func plannerClassifyPhase(n GraphNode, filePath string, servesBackendRoute bool) string {
	slash := strings.ToLower(filepath.ToSlash(strings.TrimSpace(filePath)))
	base := path.Base(slash)
	dir := path.Dir(slash)
	ext := path.Ext(base)

	// Phase 5: Tests always belong to verification.
	if isTestFile(slash) || impactIsTestFile(slash) {
		return phaseVerification
	}

	// Phase 1: Models, types, schemas, contracts.
	if n.Kind == "schema" || ext == ".sql" || ext == ".proto" {
		return phaseTypesContracts
	}
	if plannerIsTypesOrContractFile(slash, base, dir, n) {
		return phaseTypesContracts
	}

	// Phase 4: Frontend UI files (Angular/React/Vue/TS/JS frontend layer).
	if plannerIsFrontendUIFile(slash, base, dir, ext, n) {
		return phaseFrontendUI
	}

	// Phase 3: Backend API handlers, routes, HTTP servers, MCP tools, CLI commands.
	if servesBackendRoute || plannerIsBackendAPIFile(slash, base, dir, n) {
		return phaseBackendAPI
	}

	// Phase 2: Backend domain packages, stores, engines, analyzers.
	return phaseBackendDomain
}

func plannerIsTypesOrContractFile(slash, base, dir string, n GraphNode) bool {
	if strings.Contains(base, "contract") ||
		strings.Contains(base, "schema") ||
		strings.Contains(base, "openapi") ||
		strings.Contains(base, "swagger") ||
		strings.HasPrefix(base, "model.") ||
		strings.HasPrefix(base, "models.") ||
		strings.HasSuffix(base, "_model.go") ||
		strings.HasSuffix(base, "_models.go") ||
		strings.HasSuffix(base, ".model.ts") ||
		strings.HasSuffix(base, ".models.ts") ||
		strings.HasPrefix(base, "type.") ||
		strings.HasPrefix(base, "types.") ||
		strings.HasSuffix(base, "_types.go") ||
		strings.HasSuffix(base, "_type.go") ||
		strings.HasSuffix(base, ".types.ts") ||
		strings.HasSuffix(base, ".d.ts") ||
		strings.HasPrefix(base, "dto.") ||
		strings.HasSuffix(base, "_dto.go") ||
		strings.HasSuffix(base, ".dto.ts") ||
		strings.HasPrefix(base, "interface") {
		return true
	}

	for _, seg := range strings.Split(dir, "/") {
		switch seg {
		case "models", "types", "contracts", "schemas", "proto", "dto", "entities":
			return true
		}
	}

	if n.Kind == "doc" {
		return strings.Contains(base, "contract") ||
			strings.Contains(base, "spec") ||
			strings.Contains(base, "api") ||
			strings.Contains(base, "arch") ||
			strings.Contains(base, "design")
	}

	// Heuristic: pure type-definition Go/TS file (only struct/interface/type defs, no funcs/methods/components).
	if len(n.SymbolDefs) > 0 && !strings.Contains(base, "handler") && !strings.Contains(base, "server") && !strings.Contains(base, "service") && !strings.Contains(base, "component") {
		allTypes := true
		for _, sd := range n.SymbolDefs {
			switch sd.Kind {
			case "struct", "interface", "type":
			default:
				allTypes = false
			}
		}
		if allTypes {
			return true
		}
	}

	return false
}

func plannerIsFrontendUIFile(slash, base, dir, ext string, n GraphNode) bool {
	isJSOrTS := n.Language == "typescript" || n.Language == "javascript" ||
		ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".vue" || ext == ".svelte"
	if !isJSOrTS {
		return false
	}

	if ext == ".tsx" || ext == ".jsx" || ext == ".vue" || ext == ".svelte" {
		return true
	}

	for _, suffix := range []string{
		".component.ts", ".service.ts", ".directive.ts", ".pipe.ts",
		".guard.ts", ".interceptor.ts", ".routes.ts", ".routing.ts",
		".module.ts", ".store.ts", ".page.ts",
	} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}

	for _, prefix := range []string{"frontend/", "web/", "client/", "ui/", "src/app/", "src/components/", "src/pages/", "src/views/"} {
		if strings.HasPrefix(slash, prefix) || strings.Contains(slash, "/"+prefix) {
			return true
		}
	}

	for _, sd := range n.SymbolDefs {
		if sd.Kind == "component" || sd.Kind == "service" {
			return true
		}
	}

	return false
}

func plannerIsBackendAPIFile(slash, base, dir string, n GraphNode) bool {
	if n.Kind == "doc" {
		return false
	}
	for _, seg := range strings.Split(dir, "/") {
		switch seg {
		case "server", "api", "handler", "handlers", "routes", "router", "http", "mcp", "cmd", "cli", "controller", "controllers", "endpoint", "endpoints", "rpc", "grpc", "graphql":
			return true
		}
	}
	for _, kw := range []string{"handler", "handlers", "router", "routes", "server", "controller", "endpoint", "mcp", "cli"} {
		if strings.Contains(base, kw) {
			return true
		}
	}
	return false
}

func plannerPhaseRank(phase string) int {
	switch phase {
	case phaseTypesContracts:
		return 1
	case phaseBackendDomain:
		return 2
	case phaseBackendAPI:
		return 3
	case phaseFrontendUI:
		return 4
	case phaseVerification:
		return 5
	default:
		return 6
	}
}

func plannerPhaseLabel(phase string) string {
	switch phase {
	case phaseTypesContracts:
		return "Phase 1: Typen, Modelle & Verträge"
	case phaseBackendDomain:
		return "Phase 2: Backend-Domain & Kernlogik"
	case phaseBackendAPI:
		return "Phase 3: Backend-API, Routen & Entrypoints"
	case phaseFrontendUI:
		return "Phase 4: Frontend-Services & UI-Komponenten"
	case phaseVerification:
		return "Phase 5: Verifikation & Tests"
	default:
		return "Weitere Schritte"
	}
}

func plannerSubTier(c plannerCandidate) int {
	base := strings.ToLower(path.Base(c.file))
	switch c.phase {
	case phaseTypesContracts:
		if strings.Contains(base, "contract") || strings.HasSuffix(base, ".sql") || strings.Contains(base, "openapi") {
			return 0
		}
		if c.node.Language == "go" || c.node.Language == "python" || c.node.Language == "rust" {
			return 1
		}
		return 2
	case phaseFrontendUI:
		if strings.HasSuffix(base, ".service.ts") || strings.Contains(base, "api") {
			return 0
		}
		if strings.HasSuffix(base, ".store.ts") {
			return 1
		}
		if strings.HasSuffix(base, ".component.ts") || strings.HasSuffix(base, ".tsx") {
			return 2
		}
		return 3
	default:
		return 0
	}
}

// plannerSortPhaseCandidates performs deterministic topological ordering within a single phase
// so that dependencies appear before their dependents (with graceful cycle breaking).
func plannerSortPhaseCandidates(group []plannerCandidate, depsOf map[string]map[string]bool) []plannerCandidate {
	if len(group) <= 1 {
		return group
	}

	inGroup := make(map[string]plannerCandidate, len(group))
	remDeps := make(map[string]map[string]bool, len(group))
	for _, c := range group {
		inGroup[c.nodeID] = c
		remDeps[c.nodeID] = make(map[string]bool)
	}
	for _, c := range group {
		for depID := range depsOf[c.nodeID] {
			if _, ok := inGroup[depID]; ok && depID != c.nodeID {
				remDeps[c.nodeID][depID] = true
			}
		}
	}

	lessCandidate := func(a, b plannerCandidate) bool {
		ta, tb := plannerSubTier(a), plannerSubTier(b)
		if ta != tb {
			return ta < tb
		}
		if a.relevanceScore != b.relevanceScore {
			return a.relevanceScore > b.relevanceScore
		}
		return a.file < b.file
	}

	placed := make(map[string]bool, len(group))
	result := make([]plannerCandidate, 0, len(group))

	for len(result) < len(group) {
		ready := make([]plannerCandidate, 0)
		for _, c := range group {
			if placed[c.nodeID] {
				continue
			}
			if len(remDeps[c.nodeID]) == 0 {
				ready = append(ready, c)
			}
		}

		var chosen plannerCandidate
		if len(ready) > 0 {
			sort.Slice(ready, func(i, j int) bool {
				return lessCandidate(ready[i], ready[j])
			})
			chosen = ready[0]
		} else {
			// Cycle inside same phase: pick candidate with fewest unresolved intra-phase deps.
			remaining := make([]plannerCandidate, 0)
			for _, c := range group {
				if !placed[c.nodeID] {
					remaining = append(remaining, c)
				}
			}
			sort.Slice(remaining, func(i, j int) bool {
				di, dj := len(remDeps[remaining[i].nodeID]), len(remDeps[remaining[j].nodeID])
				if di != dj {
					return di < dj
				}
				return lessCandidate(remaining[i], remaining[j])
			})
			chosen = remaining[0]
		}

		placed[chosen.nodeID] = true
		result = append(result, chosen)
		for id := range remDeps {
			delete(remDeps[id], chosen.nodeID)
		}
	}

	return result
}

func plannerStepRisk(c plannerCandidate, hotspotRisk map[string]string, godNodeSet map[string]bool, coChangeSet map[string]bool) string {
	hr := hotspotRisk[c.nodeID]
	if hr == "" {
		hr = hotspotRisk[c.file]
	}
	if hr == "critical" || hr == "high" || godNodeSet[c.nodeID] || c.node.Degree >= 10 || c.node.Complexity >= 40 {
		return "high"
	}
	if hr == "medium" || c.node.Degree >= 4 || c.node.InDegree >= 3 || c.node.CommitCount >= 5 || coChangeSet[c.file] {
		return "medium"
	}
	return "low"
}

func plannerStepAction(phase, filePath string, n GraphNode) string {
	lower := strings.ToLower(filePath)
	switch phase {
	case phaseTypesContracts:
		if n.Kind == "schema" || strings.HasSuffix(lower, ".sql") {
			return "Schema-/Datenbank-Strukturen und Verträge aktualisieren"
		}
		if n.Kind == "doc" {
			return "API-Vertrag und Spezifikation abgleichen"
		}
		return "Typen, Datenmodelle & Schnittstellen-Verträge definieren oder erweitern"
	case phaseBackendDomain:
		return "Domain-Logik, Store oder Engine-Implementierung anpassen"
	case phaseBackendAPI:
		if strings.Contains(lower, "mcp") {
			return "MCP-Tool-Definitionen und Parameter-Mapping erweitern"
		}
		if strings.Contains(lower, "cmd/") || strings.Contains(lower, "cli") {
			return "CLI-Kommando und Flags aktualisieren"
		}
		return "HTTP-Handler, Routing und Request/Response-Validierung anpassen"
	case phaseFrontendUI:
		if strings.HasSuffix(lower, ".service.ts") {
			return "Frontend-API-Service und State-Anbindung aktualisieren"
		}
		if strings.HasSuffix(lower, ".routes.ts") || strings.HasSuffix(lower, ".routing.ts") {
			return "Frontend-Routing-Konfiguration erweitern"
		}
		return "UI-Komponente, Template und Interaktionslogik anpassen"
	case phaseVerification:
		return "Automatisierte Tests aktualisieren und Regressionen absichern"
	default:
		return "Datei gemäß Aufgabenstellung prüfen und aktualisieren"
	}
}

func plannerStepReason(c plannerCandidate, risk string, hotspotRisk map[string]string, godNodeSet map[string]bool, coChangeSet map[string]bool) string {
	parts := make([]string, 0, 3)
	if c.reason != "" {
		parts = append(parts, c.reason)
	} else {
		parts = append(parts, "Graph-Relevanz")
	}
	hr := hotspotRisk[c.nodeID]
	if hr == "" {
		hr = hotspotRisk[c.file]
	}
	if hr == "critical" || hr == "high" {
		parts = append(parts, "Hotspot ("+strings.ToUpper(hr)+")")
	} else if godNodeSet[c.nodeID] {
		parts = append(parts, fmt.Sprintf("Zentraler Architektur-Hub (Degree %d)", c.node.Degree))
	} else if risk == "high" && c.node.Degree >= 10 {
		parts = append(parts, fmt.Sprintf("Hoher Kopplungsgrad (Degree %d)", c.node.Degree))
	}
	if coChangeSet[c.file] {
		parts = append(parts, "Häufiger Co-Change-Partner")
	}
	return strings.Join(parts, " · ")
}

func plannerNodeFile(n GraphNode) string {
	if n.File != "" {
		return filepath.ToSlash(strings.TrimSpace(n.File))
	}
	if n.Kind != "route" && !strings.HasPrefix(n.ID, "pkg:") {
		return filepath.ToSlash(strings.TrimSpace(n.ID))
	}
	return ""
}

func plannerSubsystem(n GraphNode, filePath string) string {
	if n.Subsystem != "" {
		return n.Subsystem
	}
	return computeSubsystem(filePath)
}

func plannerPickKeySymbols(primary, fallback []string, limit int) []string {
	src := primary
	if len(src) == 0 {
		src = fallback
	}
	if len(src) == 0 || limit <= 0 {
		return nil
	}
	out := make([]string, 0, min(limit, len(src)))
	seen := make(map[string]bool, len(src))
	for _, s := range src {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func plannerFallbackCommands(candidates []plannerCandidate) []string {
	cmds := make([]string, 0, 3)
	seen := make(map[string]bool)
	add := func(cmd string) {
		if cmd == "" || seen[cmd] {
			return
		}
		seen[cmd] = true
		cmds = append(cmds, cmd)
	}

	hasGo := false
	hasTS := false
	hasPy := false
	hasRust := false
	for _, c := range candidates {
		lower := strings.ToLower(c.file)
		switch {
		case c.node.Language == "go" || strings.HasSuffix(lower, ".go"):
			hasGo = true
		case c.node.Language == "typescript" || c.node.Language == "javascript" ||
			strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".tsx") ||
			strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".jsx"):
			hasTS = true
		case c.node.Language == "python" || strings.HasSuffix(lower, ".py"):
			hasPy = true
		case c.node.Language == "rust" || strings.HasSuffix(lower, ".rs"):
			hasRust = true
		}
	}
	if hasGo {
		add("go test -race ./...")
	}
	if hasTS {
		add("npm test")
	}
	if hasPy {
		add("pytest")
	}
	if hasRust {
		add("cargo test")
	}
	return cmds
}

func plannerRenderMarkdown(plan TaskExecutionPlan) string {
	var sb strings.Builder
	title := plan.Task
	if title == "" {
		title = "Graph-basierter Aufgabenplan"
	}
	sb.WriteString(fmt.Sprintf("# Ausführungsplan: %s\n\n", title))
	sb.WriteString(fmt.Sprintf("- **Risikostufe:** %s (Score %d/100)\n", strings.ToUpper(plan.RiskLevel), plan.RiskScore))
	sb.WriteString(fmt.Sprintf("- **Geschätzte Dateien:** %d\n", plan.EstimatedFiles))
	sb.WriteString(fmt.Sprintf("- **Betroffene Routen:** %d | **Betroffene Tests:** %d\n", len(plan.AffectedRoutes), len(plan.AffectedTests)))

	if len(plan.Steps) > 0 {
		currentPhase := ""
		for _, step := range plan.Steps {
			if step.Phase != currentPhase {
				currentPhase = step.Phase
				sb.WriteString(fmt.Sprintf("\n## %s\n", plannerPhaseLabel(currentPhase)))
			}
			sb.WriteString(fmt.Sprintf("%d. **`%s`** (`%s` · Risiko: **%s**)\n",
				step.Order, step.File, step.Subsystem, strings.ToUpper(step.Risk)))
			sb.WriteString(fmt.Sprintf("   - **Aktion:** %s\n", step.Action))
			sb.WriteString(fmt.Sprintf("   - **Begründung:** %s\n", step.Reason))
			if len(step.KeySymbols) > 0 {
				sb.WriteString(fmt.Sprintf("   - **Schlüsselsymbole:** `%s`\n", strings.Join(step.KeySymbols, "`, `")))
			}
		}
	}

	if len(plan.AffectedRoutes) > 0 {
		sb.WriteString("\n## Betroffene API-Routen\n")
		for _, r := range plan.AffectedRoutes {
			sb.WriteString(fmt.Sprintf("- `%s`\n", r))
		}
	}

	if len(plan.CoChangeChecklist) > 0 {
		sb.WriteString("\n## Co-Change Checkliste\n")
		for _, cf := range plan.CoChangeChecklist {
			sb.WriteString(fmt.Sprintf("- [ ] `%s` auf notwendige Begleitänderungen prüfen\n", cf))
		}
	}

	if len(plan.RecommendedCmds) > 0 {
		sb.WriteString("\n## Empfohlene Test- & Verifikationsbefehle\n```bash\n")
		for _, cmd := range plan.RecommendedCmds {
			sb.WriteString(cmd + "\n")
		}
		sb.WriteString("```\n")
	}

	return strings.TrimSpace(sb.String())
}

func plannerBuildSummary(plan TaskExecutionPlan) string {
	phaseSet := make(map[string]bool)
	for _, s := range plan.Steps {
		phaseSet[s.Phase] = true
	}
	return fmt.Sprintf(
		"Ausführungsplan mit %d Schritt(en) über %d Phase(n) — Risiko %s (Score %d/100), %d betroffene Route(n), %d Test(s), %d empfohlene Prüf-Kommandos.",
		len(plan.Steps),
		len(phaseSet),
		strings.ToUpper(plan.RiskLevel),
		plan.RiskScore,
		len(plan.AffectedRoutes),
		len(plan.AffectedTests),
		len(plan.RecommendedCmds),
	)
}
