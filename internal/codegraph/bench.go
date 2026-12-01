package codegraph

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	benchSearchIterations = 5
	benchGQLIterations    = 5
	benchSearchQuery      = "server graph handler"
	benchGQLQuery         = "kind:file degree:>2 sort:pagerank limit:10"
	benchContextTask      = "optimize graph engine"
	benchContextTokens    = 6000
)

// benchmarkSimilarityHook optionally supplies real TF-IDF similarity latency in milliseconds
// when wired by similarity.go, avoiding any compile-time coupling.
var benchmarkSimilarityHook func(g *CodeGraphSummary, rootPath, targetFile string, limit int) int64

// BenchmarkEngine runs a live end-to-end performance benchmark suite of the Code Graph Engine
// on rootPath without corrupting or wiping any existing .zenit-graph/cache.json.
func BenchmarkEngine(rootPath string) (GraphBenchmarkReport, error) {
	now := time.Now().UTC()
	report := GraphBenchmarkReport{
		MeasuredAt: now,
		Grade:      "C",
	}

	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return report, errors.New("rootPath must not be empty")
	}

	cleanRoot := filepath.Clean(trimmed)
	if abs, err := filepath.Abs(cleanRoot); err == nil {
		cleanRoot = filepath.Clean(abs)
	}
	if config.IsProtectedClaudePath(cleanRoot) {
		return report, config.ErrProtectedPath
	}

	info, err := os.Stat(cleanRoot)
	if err != nil {
		return report, fmt.Errorf("stat rootPath %s: %w", cleanRoot, err)
	}
	if !info.IsDir() {
		return report, fmt.Errorf("rootPath %s is not a directory", cleanRoot)
	}
	report.RootPath = cleanRoot

	// 1. Cold Build: pure uncached full parallel scan + graph assembly in memory.
	//    Never reads, wipes, or modifies <rootPath>/.zenit-graph/cache.json.
	coldStart := time.Now()
	coldGraph, coldCache, err := benchBuildGraphWithCache(cleanRoot, nil)
	coldDur := time.Since(coldStart)
	if err != nil {
		return report, fmt.Errorf("cold benchmark build: %w", err)
	}

	// 2. Warm Build: measure incremental cached build without clobbering existing .zenit-graph/ cache.
	cachePath := filepath.Join(cleanRoot, graphDirName, cacheFileName)
	_, cacheStatErr := os.Stat(cachePath)
	cacheExisted := cacheStatErr == nil

	if !cacheExisted {
		// Prime incremental cache on first run so the timed warm pass measures cached performance.
		_, _ = BuildGraph(cleanRoot)
	}

	warmStart := time.Now()
	warmGraph, warmErr := BuildGraph(cleanRoot)
	warmDur := time.Since(warmStart)
	if warmErr != nil {
		return report, fmt.Errorf("warm benchmark build: %w", warmErr)
	}

	// If an existing disk cache was stale, BuildGraph refreshed it; take one clean warm measurement.
	if warmGraph != nil && warmGraph.FileCount > 0 &&
		(warmGraph.BuildStats == nil || warmGraph.BuildStats.CacheHitRate < 90) {
		retryStart := time.Now()
		retryGraph, retryErr := BuildGraph(cleanRoot)
		retryDur := time.Since(retryStart)
		if retryErr == nil && retryGraph != nil {
			warmGraph = retryGraph
			warmDur = retryDur
		}
	}

	// Read-only directory fallback: if disk cache could not be persisted, benchmark using in-memory coldCache.
	if warmGraph != nil && warmGraph.FileCount > 0 &&
		(warmGraph.BuildStats == nil || warmGraph.BuildStats.CacheHits == 0) &&
		coldCache != nil && len(coldCache.Entries) > 0 {
		memStart := time.Now()
		memGraph, _, memErr := benchBuildGraphWithCache(cleanRoot, coldCache)
		memDur := time.Since(memStart)
		if memErr == nil && memGraph != nil {
			warmGraph = memGraph
			warmDur = memDur
		}
	}

	g := warmGraph
	if g == nil {
		g = coldGraph
	}

	report.TotalFiles = g.FileCount
	report.TotalNodes = g.NodeCount
	report.TotalEdges = g.EdgeCount
	report.ColdBuildMs = coldDur.Milliseconds()
	report.WarmBuildMs = warmDur.Milliseconds()

	// Compute CacheHitRate (0..100%).
	cacheHitRate := 0.0
	if g.BuildStats != nil {
		total := g.BuildStats.CacheHits + g.BuildStats.CacheMisses
		if total > 0 {
			cacheHitRate = roundFloat(float64(g.BuildStats.CacheHits)*100.0/float64(total), 1)
		} else {
			cacheHitRate = float64(g.BuildStats.CacheHitRate)
		}
	}
	if math.IsNaN(cacheHitRate) || math.IsInf(cacheHitRate, 0) || cacheHitRate < 0 {
		cacheHitRate = 0.0
	}
	if cacheHitRate > 100.0 {
		cacheHitRate = 100.0
	}
	report.CacheHitRate = cacheHitRate

	// Compute SpeedupFactor safely without division by zero, NaN, or Inf.
	var speedup float64
	if report.ColdBuildMs > 0 {
		speedup = float64(report.ColdBuildMs) / math.Max(float64(report.WarmBuildMs), 0.5)
	} else {
		coldFracMs := float64(coldDur.Microseconds()) / 1000.0
		warmFracMs := math.Max(float64(warmDur.Microseconds())/1000.0, 0.05)
		if coldFracMs > 0 {
			speedup = coldFracMs / warmFracMs
		} else {
			speedup = 1.0
		}
	}
	if math.IsNaN(speedup) || math.IsInf(speedup, 0) || speedup < 0 {
		speedup = 1.0
	}
	report.SpeedupFactor = roundFloat(speedup, 2)

	// 3. In-memory Index Build latency (µs).
	idxStart := time.Now()
	idx := BuildIndex(g)
	report.IndexBuildUs = time.Since(idxStart).Microseconds()

	// 4. BM25 Search latency (µs, average over 5 runs).
	bm25Start := time.Now()
	for i := 0; i < benchSearchIterations; i++ {
		_ = idx.SearchBM25(benchSearchQuery, 10)
	}
	report.BM25SearchUs = time.Since(bm25Start).Microseconds() / benchSearchIterations

	// 5. GQL Query latency (µs, average over 5 runs).
	gqlStart := time.Now()
	for i := 0; i < benchGQLIterations; i++ {
		_ = ExecuteGQL(g, idx, benchGQLQuery)
	}
	report.GQLQueryUs = time.Since(gqlStart).Microseconds() / benchGQLIterations

	// 6. Impact BFS latency (µs) starting from top God-Node / central file.
	topNodeID, topFile := benchPickTopTargets(g)
	if topNodeID != "" {
		impactStart := time.Now()
		_ = AnalyzeImpact(g, []string{topNodeID}, 3)
		report.ImpactBFSUs = time.Since(impactStart).Microseconds()
	}

	// 7. Context Packer latency (µs).
	packStart := time.Now()
	_ = PackContext(g, cleanRoot, ContextPackRequest{
		Task:      benchContextTask,
		MaxTokens: benchContextTokens,
	})
	report.ContextPackUs = time.Since(packStart).Microseconds()

	// 8. Similarity / Analytics pass latency (ms).
	if benchmarkSimilarityHook != nil && topFile != "" {
		simMs := benchmarkSimilarityHook(g, cleanRoot, topFile, 10)
		if simMs < 0 {
			simMs = 0
		}
		report.SimilarityMs = simMs
	} else {
		simStart := time.Now()
		_ = AnalyzeArchitecture(g, nil, nil)
		report.SimilarityMs = time.Since(simStart).Milliseconds()
	}

	// 9. Heap allocation snapshot (KB).
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	report.MemoryAllocKB = memStats.Alloc / 1024

	// 10. Compute overall benchmark grade and crisp German summary.
	report.Grade = computeBenchmarkGrade(report.WarmBuildMs, report.GQLQueryUs, report.BM25SearchUs)
	report.Summary = buildBenchmarkSummary(report)

	return report, nil
}

func computeBenchmarkGrade(warmBuildMs, gqlQueryUs, bm25SearchUs int64) string {
	switch {
	case warmBuildMs <= 80 && gqlQueryUs <= 2000 && bm25SearchUs <= 2000:
		return "S"
	case warmBuildMs <= 250 && gqlQueryUs <= 5000:
		return "A"
	case warmBuildMs <= 800:
		return "B"
	default:
		return "C"
	}
}

func buildBenchmarkSummary(r GraphBenchmarkReport) string {
	return fmt.Sprintf(
		"Graph-Engine Benchmark Note %s (%d Dateien, %d Knoten, %d Kanten): Cold %dms → Warm %dms (%.2fx Speedup, %.1f%% Cache-Hit), Index %dµs, BM25 %dµs, GQL %dµs, Impact %dµs, ContextPack %dµs, Analyse %dms, Heap %d KB.",
		r.Grade,
		r.TotalFiles,
		r.TotalNodes,
		r.TotalEdges,
		r.ColdBuildMs,
		r.WarmBuildMs,
		r.SpeedupFactor,
		r.CacheHitRate,
		r.IndexBuildUs,
		r.BM25SearchUs,
		r.GQLQueryUs,
		r.ImpactBFSUs,
		r.ContextPackUs,
		r.SimilarityMs,
		r.MemoryAllocKB,
	)
}

func benchPickTopTargets(g *CodeGraphSummary) (topNodeID string, topFile string) {
	if g == nil || len(g.Nodes) == 0 {
		return "", ""
	}
	if len(g.GodNodes) > 0 {
		topNodeID = g.GodNodes[0].ID
		for _, n := range g.GodNodes {
			if strings.EqualFold(n.Kind, "file") && n.File != "" {
				topFile = n.File
				break
			}
		}
	}
	for _, n := range g.Nodes {
		if topNodeID == "" {
			topNodeID = n.ID
		}
		if topFile == "" && strings.EqualFold(n.Kind, "file") && n.File != "" {
			topFile = n.File
			if topNodeID == "" {
				topNodeID = n.ID
			}
		}
		if topNodeID != "" && topFile != "" {
			break
		}
	}
	return topNodeID, topFile
}

// benchScanRepositoryWithCache mirrors scanRepositoryIncremental without reading or writing
// <rootPath>/.zenit-graph/cache.json, allowing isolated cold/warm benchmarking.
func benchScanRepositoryWithCache(
	rootPath string,
	oldCache *parseCache,
) (files []*parsedFile, goModule string, outCache *parseCache, stats BuildStats, err error) {
	start := time.Now()
	workers := max(2, min(runtime.GOMAXPROCS(0), 8))
	stats = BuildStats{
		WorkersUsed:   workers,
		EngineVersion: "v2.0",
	}

	info, statErr := os.Stat(rootPath)
	if statErr != nil {
		return nil, "", nil, stats, statErr
	}
	if !info.IsDir() {
		return nil, "", nil, stats, fs.ErrInvalid
	}

	ignores := loadIgnoreMatcher(rootPath)
	goModule = readGoModulePath(rootPath)

	var candidates []scanCandidate
	walkErr := filepath.WalkDir(rootPath, func(fullPath string, d fs.DirEntry, walkItemErr error) error {
		if walkItemErr != nil {
			return nil
		}
		if fullPath == rootPath {
			return nil
		}
		rel, relErr := filepath.Rel(rootPath, fullPath)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)

		if config.IsProtectedClaudePath(relSlash) || config.IsProtectedClaudePath(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if defaultSkipDirs[name] || defaultSkipDirs[lowerName] {
				return filepath.SkipDir
			}
			if ignores.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}

		if len(candidates) >= maxScanFiles {
			return fs.SkipAll
		}
		if skipFileNames[lowerName] {
			return nil
		}
		if strings.HasSuffix(lowerName, ".min.js") ||
			strings.HasSuffix(lowerName, ".min.css") ||
			strings.HasSuffix(lowerName, ".map") {
			return nil
		}
		if ignores.Match(relSlash, false) {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(name))
		if binaryExtensions[ext] {
			return nil
		}
		lang, kind, supported := detectLanguage(relSlash, ext)
		if !supported {
			return nil
		}

		fi, infoErr := d.Info()
		if infoErr != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
			return nil
		}

		candidates = append(candidates, scanCandidate{
			relPath:         relSlash,
			absPath:         fullPath,
			size:            fi.Size(),
			modTimeUnixNano: fi.ModTime().UnixNano(),
			lang:            lang,
			kind:            kind,
		})
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll {
		stats.DurationMs = time.Since(start).Milliseconds()
		return nil, goModule, nil, stats, walkErr
	}

	results := make([]scanWorkerResult, len(candidates))
	if len(candidates) > 0 {
		workerCount := min(workers, len(candidates))
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workerCount)
		for w := 0; w < workerCount; w++ {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(candidates) {
						return
					}
					results[idx] = parseCandidateWithCache(candidates[idx], oldCache)
				}
			}()
		}
		wg.Wait()
	}

	files = make([]*parsedFile, 0, len(candidates))
	outCache = newParseCache()
	cacheHits := 0
	cacheMisses := 0

	for i := range results {
		res := results[i]
		if res.skipped || res.parsed == nil {
			continue
		}
		files = append(files, res.parsed)
		if res.cacheHit {
			cacheHits++
		} else {
			cacheMisses++
		}
		if res.hasEntry {
			outCache.Entries[res.entry.RelPath] = res.entry
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelPath < files[j].RelPath
	})

	total := cacheHits + cacheMisses
	hitRate := 0
	if total > 0 {
		hitRate = (cacheHits * 100) / total
	}
	stats = BuildStats{
		DurationMs:    time.Since(start).Milliseconds(),
		Incremental:   cacheHits > 0,
		CacheHits:     cacheHits,
		CacheMisses:   cacheMisses,
		CacheHitRate:  hitRate,
		WorkersUsed:   workers,
		EngineVersion: "v2.0",
	}

	return files, goModule, outCache, stats, nil
}

// benchBuildGraphWithCache runs the full BuildGraph pipeline using an isolated in-memory cache
// (pass nil for a pure cold build) so disk .zenit-graph/ artifacts are never touched.
func benchBuildGraphWithCache(cleanRoot string, oldCache *parseCache) (*CodeGraphSummary, *parseCache, error) {
	buildStart := time.Now()
	files, goModule, outCache, buildStats, err := benchScanRepositoryWithCache(cleanRoot, oldCache)
	if err != nil {
		return nil, nil, fmt.Errorf("scan repository %s: %w", cleanRoot, err)
	}

	nodeMap := make(map[string]GraphNode, len(files)*2)
	fileSet := make(map[string]*parsedFile, len(files))
	basenameIndex := make(map[string][]string, len(files))
	languages := make(map[string]int)
	goPkgNames := make(map[string]string)
	sqlTableOwners := make(map[string]string)

	for _, pf := range files {
		fileSet[pf.RelPath] = pf
		languages[pf.Language]++
		base := path.Base(pf.RelPath)
		basenameIndex[base] = append(basenameIndex[base], pf.RelPath)

		nodeMap[pf.RelPath] = GraphNode{
			ID:         pf.RelPath,
			Label:      base,
			Kind:       pf.Kind,
			Language:   pf.Language,
			File:       pf.RelPath,
			Subsystem:  pf.Subsystem,
			ByteSize:   pf.ByteSize,
			Complexity: pf.Complexity,
			Symbols:    pf.Symbols,
			SymbolDefs: pf.SymbolDefs,
		}

		if pf.Language == "go" && pf.PackageName != "" {
			prev := goPkgNames[pf.PackageDir]
			if prev == "" || (strings.HasSuffix(prev, "_test") && !strings.HasSuffix(pf.PackageName, "_test")) {
				goPkgNames[pf.PackageDir] = pf.PackageName
			}
		}

		if pf.Language == "sql" {
			for _, sym := range pf.Symbols {
				sqlTableOwners[strings.ToLower(sym)] = pf.RelPath
			}
		}
	}

	for pkgDir, pkgName := range goPkgNames {
		pkgID := "pkg:" + pkgDir
		sub := computeSubsystem(pkgDir + "/pkg.go")
		if pkgDir == "." {
			sub = "root"
		}
		nodeMap[pkgID] = GraphNode{
			ID:        pkgID,
			Label:     fmt.Sprintf("%s (pkg %s)", pkgDir, pkgName),
			Kind:      "package",
			Language:  "go",
			Subsystem: sub,
		}
	}

	type edgeKey struct {
		from, to, relation string
	}
	edgeMap := make(map[edgeKey]GraphEdge, len(files)*3)
	addEdge := func(from, to, relation, confidence string) {
		if from == "" || to == "" || from == to {
			return
		}
		if _, ok := nodeMap[from]; !ok {
			return
		}
		if _, ok := nodeMap[to]; !ok {
			return
		}
		k := edgeKey{from: from, to: to, relation: relation}
		if existing, exists := edgeMap[k]; exists {
			if existing.Confidence == "INFERRED" && confidence == "EXTRACTED" {
				edgeMap[k] = GraphEdge{From: from, To: to, Relation: relation, Confidence: confidence}
			}
			return
		}
		edgeMap[k] = GraphEdge{From: from, To: to, Relation: relation, Confidence: confidence}
	}

	routeByNormalizedPath := make(map[string][]string)
	for _, pf := range files {
		if pf.Language == "go" && pf.PackageName != "" {
			addEdge("pkg:"+pf.PackageDir, pf.RelPath, "DEFINES", "EXTRACTED")
		}
		for _, r := range pf.Routes {
			routeID := formatRouteID(r.Method, r.Path)
			label := strings.TrimPrefix(routeID, "route:")
			if _, exists := nodeMap[routeID]; !exists {
				var syms []string
				if r.Handler != "" {
					syms = []string{r.Handler}
				}
				nodeMap[routeID] = GraphNode{
					ID:        routeID,
					Label:     label,
					Kind:      "route",
					Language:  pf.Language,
					File:      pf.RelPath,
					Line:      r.Line,
					Subsystem: pf.Subsystem,
					Symbols:   syms,
				}
			}
			addEdge(pf.RelPath, routeID, "ROUTES_TO", "EXTRACTED")
			if r.Method != "UI" {
				norm := normalizeRouteTemplate(r.Path)
				routeByNormalizedPath[norm] = appendUnique(routeByNormalizedPath[norm], routeID)
			}
		}
	}

	for _, pf := range files {
		switch pf.Language {
		case "go":
			if goModule != "" {
				for _, imp := range pf.Imports {
					var targetDir string
					if imp == goModule {
						targetDir = "."
					} else if strings.HasPrefix(imp, goModule+"/") {
						targetDir = strings.TrimPrefix(imp, goModule+"/")
					} else {
						continue
					}
					if targetDir == pf.PackageDir {
						continue
					}
					pkgID := "pkg:" + targetDir
					if _, exists := nodeMap[pkgID]; exists {
						addEdge(pf.RelPath, pkgID, "IMPORTS", "EXTRACTED")
					}
				}
			}
		case "typescript", "javascript":
			for _, imp := range pf.Imports {
				if target := resolveTSImport(pf.RelPath, imp, fileSet); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}
			for _, apiURL := range pf.APIURLs {
				norm := normalizeRouteTemplate(apiURL)
				if routes, ok := routeByNormalizedPath[norm]; ok {
					for _, routeID := range routes {
						addEdge(pf.RelPath, routeID, "CALLS", "INFERRED")
					}
					continue
				}
				for rNorm, routes := range routeByNormalizedPath {
					if rNorm != "/" && (strings.HasPrefix(norm, rNorm+"/") || strings.HasPrefix(rNorm, norm+"/")) {
						for _, routeID := range routes {
							addEdge(pf.RelPath, routeID, "REFERENCES", "INFERRED")
						}
					}
				}
			}
		case "python":
			for _, imp := range pf.Imports {
				if target := resolvePythonImport(pf.RelPath, imp, fileSet); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}
		case "rust":
			for _, imp := range pf.Imports {
				if target := resolveRustImport(pf.RelPath, imp, fileSet); target != "" {
					addEdge(pf.RelPath, target, "IMPORTS", "EXTRACTED")
				}
			}
		case "sql":
			for _, mention := range pf.Mentions {
				if strings.HasPrefix(mention, "table:") {
					tbl := strings.TrimPrefix(mention, "table:")
					if owner, ok := sqlTableOwners[tbl]; ok && owner != pf.RelPath {
						addEdge(pf.RelPath, owner, "REFERENCES", "EXTRACTED")
					}
				}
			}
		case "markdown":
			for _, link := range pf.DocLinks {
				if target := resolveDocLink(pf.RelPath, link, fileSet); target != "" {
					addEdge(pf.RelPath, target, "DOCUMENTS", "EXTRACTED")
				}
			}
			for _, mention := range pf.Mentions {
				if target := resolveCodeMention(pf.RelPath, mention, fileSet, basenameIndex); target != "" {
					addEdge(pf.RelPath, target, "DOCUMENTS", "INFERRED")
				}
			}
		}
	}

	resolveCallAndTestEdges(files, goModule, nodeMap, addEdge)

	edges := make([]GraphEdge, 0, len(edgeMap))
	for _, e := range edgeMap {
		edges = append(edges, e)
		fromNode := nodeMap[e.From]
		fromNode.OutDegree++
		fromNode.Degree = fromNode.InDegree + fromNode.OutDegree
		nodeMap[e.From] = fromNode

		toNode := nodeMap[e.To]
		toNode.InDegree++
		toNode.Degree = toNode.InDegree + toNode.OutDegree
		nodeMap[e.To] = toNode
	}
	sortGraphEdges(edges)

	nodes := make([]GraphNode, 0, len(nodeMap))
	for _, n := range nodeMap {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Degree != nodes[j].Degree {
			return nodes[i].Degree > nodes[j].Degree
		}
		if nodes[i].InDegree != nodes[j].InDegree {
			return nodes[i].InDegree > nodes[j].InDegree
		}
		return nodes[i].ID < nodes[j].ID
	})

	subNodes := make(map[string][]GraphNode)
	for _, n := range nodes {
		subNodes[n.Subsystem] = append(subNodes[n.Subsystem], n)
	}
	subEdgeCount := make(map[string]int)
	for _, e := range edges {
		sFrom := nodeMap[e.From].Subsystem
		sTo := nodeMap[e.To].Subsystem
		subEdgeCount[sFrom]++
		if sTo != sFrom {
			subEdgeCount[sTo]++
		}
	}

	subsystems := make([]GraphSubsystem, 0, len(subNodes))
	for name, list := range subNodes {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Degree != list[j].Degree {
				return list[i].Degree > list[j].Degree
			}
			return list[i].ID < list[j].ID
		})
		topLimit := min(5, len(list))
		top := make([]string, 0, topLimit)
		for i := 0; i < topLimit; i++ {
			top = append(top, list[i].ID)
		}
		subsystems = append(subsystems, GraphSubsystem{
			Name:      name,
			NodeCount: len(list),
			EdgeCount: subEdgeCount[name],
			TopNodes:  top,
		})
	}
	sort.Slice(subsystems, func(i, j int) bool {
		if subsystems[i].NodeCount != subsystems[j].NodeCount {
			return subsystems[i].NodeCount > subsystems[j].NodeCount
		}
		if subsystems[i].EdgeCount != subsystems[j].EdgeCount {
			return subsystems[i].EdgeCount > subsystems[j].EdgeCount
		}
		return subsystems[i].Name < subsystems[j].Name
	})

	summary := &CodeGraphSummary{
		RootPath:              cleanRoot,
		GeneratedAt:           time.Now().UTC(),
		FileCount:             len(files),
		NodeCount:             len(nodes),
		EdgeCount:             len(edges),
		SubsystemCount:        len(subsystems),
		Languages:             languages,
		Subsystems:            subsystems,
		GodNodes:              []GraphNode{},
		Nodes:                 nodes,
		Edges:                 edges,
		EstimatedTokenSavings: estimateTokenSavings(len(files)),
	}

	ComputePageRank(summary, 20, 0.85)

	prevEdgeCount := len(summary.Edges)
	gitIntel := CollectGitIntel(cleanRoot, 200)
	hotspots, coChanges := ApplyGitIntel(summary, gitIntel)
	buildStats.GitIntelMs = gitIntel.DurationMs
	if len(summary.Edges) != prevEdgeCount {
		recomputeGraphDegrees(summary)
		sortGraphEdges(summary.Edges)
		summary.EdgeCount = len(summary.Edges)
	}

	summary.GodNodes = rankGodNodesHybrid(summary.Nodes, maxGodNodes)

	analyticsStart := time.Now()
	summary.Analytics = AnalyzeArchitecture(summary, hotspots, coChanges)
	buildStats.AnalyticsMs = time.Since(analyticsStart).Milliseconds()
	buildStats.DurationMs = time.Since(buildStart).Milliseconds()
	summary.BuildStats = &buildStats

	return summary, outCache, nil
}
