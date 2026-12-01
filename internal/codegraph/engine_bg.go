package codegraph

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

type engineIndexKey struct {
	engine        *Engine
	canonicalRoot string
}

type cachedIndexEntry struct {
	graph       *CodeGraphSummary
	generatedAt time.Time
	nodeCount   int
	edgeCount   int
	idx         *GraphIndex
}

// engineIndexCache stores hot in-memory GraphIndex instances keyed by (*Engine, canonicalRoot)
// so queries run in microseconds without modifying Engine's struct layout.
var engineIndexCache sync.Map // engineIndexKey -> *cachedIndexEntry

func (e *Engine) loadCachedIndex(canonicalRoot string, g *CodeGraphSummary) (*GraphIndex, bool) {
	if e == nil || g == nil || canonicalRoot == "" {
		return nil, false
	}
	raw, ok := engineIndexCache.Load(engineIndexKey{engine: e, canonicalRoot: canonicalRoot})
	if !ok {
		return nil, false
	}
	entry, ok := raw.(*cachedIndexEntry)
	if !ok || entry == nil || entry.idx == nil {
		return nil, false
	}
	if entry.graph == g &&
		entry.generatedAt.Equal(g.GeneratedAt) &&
		entry.nodeCount == g.NodeCount &&
		entry.edgeCount == g.EdgeCount {
		return entry.idx, true
	}
	return nil, false
}

func (e *Engine) storeCachedIndex(canonicalRoot string, g *CodeGraphSummary, idx *GraphIndex) {
	if e == nil || g == nil || idx == nil || canonicalRoot == "" {
		return
	}
	engineIndexCache.Store(engineIndexKey{engine: e, canonicalRoot: canonicalRoot}, &cachedIndexEntry{
		graph:       g,
		generatedAt: g.GeneratedAt,
		nodeCount:   g.NodeCount,
		edgeCount:   g.EdgeCount,
		idx:         idx,
	})
}

// GetIndexed returns the hot in-memory CodeGraphSummary together with its cached *GraphIndex for rootPath.
// On cache hit (matching GeneratedAt, NodeCount, EdgeCount, and graph instance), returns immediately in microseconds.
// On miss or after Rebuild, builds a fresh GraphIndex via BuildIndex(g) and caches it.
func (e *Engine) GetIndexed(rootPath string) (*CodeGraphSummary, *GraphIndex, error) {
	if e == nil {
		return nil, nil, errors.New("graph engine must not be nil")
	}

	_, key, err := normalizeEngineRoot(rootPath)
	if err != nil {
		return nil, nil, err
	}

	g, err := e.Get(rootPath)
	if err != nil {
		return nil, nil, err
	}
	if g == nil {
		return nil, nil, errors.New("graph summary is nil")
	}

	if idx, ok := e.loadCachedIndex(key, g); ok {
		return g, idx, nil
	}

	idx := BuildIndex(g)
	e.storeCachedIndex(key, g, idx)
	return g, idx, nil
}

// PreWarmWorkspaces loads/builds and indexes graphs for all active workspaces (and layers) in e.store
// as well as any explicitly registered watch paths, respecting ctx cancellation.
// For each warmed repository it also records a best-effort architecture history checkpoint.
// If at least one repository is warmed and e.bus is configured, publishes a concise summary event.
func (e *Engine) PreWarmWorkspaces(ctx context.Context) int {
	if e == nil {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return 0
	}

	targets := e.collectWatchTargets()
	if len(targets) == 0 {
		return 0
	}

	start := time.Now()
	warmed := 0
	totalNodes := 0
	totalEdges := 0

	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		g, _, err := e.GetIndexed(target.repoPath)
		if err != nil || g == nil {
			continue
		}
		warmed++
		totalNodes += g.NodeCount
		totalEdges += g.EdgeCount

		// Best-effort initial architecture history checkpoint.
		_, _ = RecordHistoryPoint(target.repoPath, g)
	}

	if warmed > 0 && e.bus != nil {
		elapsedMs := time.Since(start).Milliseconds()
		e.bus.Publish(bus.Event{
			WorkspaceID: "global",
			Provider:    "zenit-ops",
			AgentName:   "graph-engine",
			Type:        bus.EventTask,
			Message: fmt.Sprintf("Code-Graph Engine vorgewärmt (%d Repo(s), %d Knoten, %d Kanten in %dms)",
				warmed, totalNodes, totalEdges, elapsedMs),
			Data: map[string]any{
				"warmedRepos": warmed,
				"totalNodes":  totalNodes,
				"totalEdges":  totalEdges,
				"durationMs":  elapsedMs,
			},
		})
	}

	return warmed
}

// RecordAndLoadHistory ensures the current graph for rootPath is loaded, records an architecture
// history checkpoint in .zenit-graph/history.jsonl, and returns the chronological history report.
func (e *Engine) RecordAndLoadHistory(rootPath string, limit int) (GraphHistoryReport, error) {
	if e == nil {
		return emptyHistoryReport(), errors.New("graph engine must not be nil")
	}

	g, err := e.Get(rootPath)
	if err != nil {
		return emptyHistoryReport(), err
	}
	if _, err := RecordHistoryPoint(rootPath, g); err != nil {
		return emptyHistoryReport(), err
	}
	return LoadHistory(rootPath, limit), nil
}
