package codegraph

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	if isProtectedCodegraphPath(cleanRoot) {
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
	coldGraph, coldCache, err := buildGraph(cleanRoot, newParseCache())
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
		memGraph, _, memErr := buildGraph(cleanRoot, coldCache)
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
