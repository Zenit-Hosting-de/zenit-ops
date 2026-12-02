package codegraph

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

type repoBuildFlight struct {
	done chan struct{}
	res  *CodeGraphSummary
	err  error
}

// Engine is the thread-safe hot in-memory Code Knowledge Graph cache and live background watcher engine.
type Engine struct {
	store *config.Store
	bus   *bus.Bus

	mu    sync.RWMutex
	cache map[string]*CodeGraphSummary

	// Hot GraphIndex cache keyed by canonicalRoot (replaces package-global sync.Map).
	indexMu    sync.RWMutex
	indexCache map[string]*cachedIndexEntry

	// Background intelligence cache, per-root sweep locks, and loop handle (replaces package-global sync.Maps).
	intelMu    sync.RWMutex
	intelCache map[string]cachedIntelEntry
	intelLocks map[string]*sync.Mutex
	intelLoop  intelLoopState

	// Optional Long-Term Memory store for background intelligence sync.
	memMu    sync.RWMutex
	memStore *memory.Store

	// Per-repo single-flight and serialization locks prevent duplicate concurrent builds.
	flightMu       sync.Mutex
	repoLocks      map[string]*sync.Mutex
	getFlights     map[string]*repoBuildFlight
	rebuildFlights map[string]*repoBuildFlight

	// Cache efficiency counters (atomic for lock-free hot-read accounting).
	cacheHits   atomic.Int64
	cacheMisses atomic.Int64

	// Background watcher state (implemented in watcher.go).
	watcherMu       sync.Mutex
	watcherRunning  bool
	watcherEnabled  bool
	watcherCancel   context.CancelFunc
	watcherDone     chan struct{}
	pollIntervalSec int
	watchPaths      []string
	fingerprints    map[string]repoFingerprint
	watcherStatus   WatcherStatus
}

// NewEngine creates a new Graph Engine backed by optional config store and event bus.
func NewEngine(store *config.Store, eventBus *bus.Bus) *Engine {
	return &Engine{
		store:          store,
		bus:            eventBus,
		cache:          make(map[string]*CodeGraphSummary),
		indexCache:     make(map[string]*cachedIndexEntry),
		intelCache:     make(map[string]cachedIntelEntry),
		intelLocks:     make(map[string]*sync.Mutex),
		repoLocks:      make(map[string]*sync.Mutex),
		getFlights:     make(map[string]*repoBuildFlight),
		rebuildFlights: make(map[string]*repoBuildFlight),
		watcherEnabled: true,
		fingerprints:   make(map[string]repoFingerprint),
		watcherStatus: WatcherStatus{
			Enabled: true,
		},
	}
}

// Get returns the hot in-memory graph for rootPath if cached; otherwise loads or builds it via LoadOrBuild,
// stores it in the hot cache, and returns it. Concurrent cold calls for the same repository are coalesced.
func (e *Engine) Get(rootPath string) (*CodeGraphSummary, error) {
	cleanRoot, key, err := normalizeEngineRoot(rootPath)
	if err != nil {
		return nil, err
	}

	// Fast path: hot in-memory cache hit.
	e.mu.RLock()
	cached, ok := e.cache[key]
	e.mu.RUnlock()
	if ok && cached != nil {
		e.cacheHits.Add(1)
		return cached, nil
	}

	// Single-flight coordination for concurrent cold Get / in-flight Rebuild calls.
	e.flightMu.Lock()
	if rf, exists := e.rebuildFlights[key]; exists {
		e.flightMu.Unlock()
		<-rf.done
		return rf.res, rf.err
	}
	if gf, exists := e.getFlights[key]; exists {
		e.flightMu.Unlock()
		<-gf.done
		return gf.res, gf.err
	}
	flight := &repoBuildFlight{done: make(chan struct{})}
	e.getFlights[key] = flight
	e.flightMu.Unlock()

	defer func() {
		e.flightMu.Lock()
		delete(e.getFlights, key)
		e.flightMu.Unlock()
		close(flight.done)
	}()

	repoMu := e.repoMutex(key)
	repoMu.Lock()
	defer repoMu.Unlock()

	// Re-check hot cache after acquiring per-repo lock.
	e.mu.RLock()
	cached, ok = e.cache[key]
	e.mu.RUnlock()
	if ok && cached != nil {
		e.cacheHits.Add(1)
		flight.res = cached
		return cached, nil
	}

	e.cacheMisses.Add(1)
	g, err := LoadOrBuild(cleanRoot)
	if err != nil {
		flight.err = err
		return nil, err
	}
	if g != nil {
		normalizeGraphSlices(g)
		e.mu.Lock()
		e.cache[key] = g
		e.mu.Unlock()
	}

	flight.res = g
	return g, nil
}

// Rebuild builds a fresh Code Knowledge Graph for rootPath, atomically writes .zenit-graph/graph.json
// and GRAPH_REPORT.md via WriteArtifacts, updates the hot cache, records rebuild metrics, and returns it.
func (e *Engine) Rebuild(rootPath string) (*CodeGraphSummary, error) {
	cleanRoot, key, err := normalizeEngineRoot(rootPath)
	if err != nil {
		return nil, err
	}

	// Coalesce concurrent Rebuild requests for the same repo.
	e.flightMu.Lock()
	if rf, exists := e.rebuildFlights[key]; exists {
		e.flightMu.Unlock()
		<-rf.done
		return rf.res, rf.err
	}
	flight := &repoBuildFlight{done: make(chan struct{})}
	e.rebuildFlights[key] = flight
	e.flightMu.Unlock()

	defer func() {
		e.flightMu.Lock()
		delete(e.rebuildFlights, key)
		e.flightMu.Unlock()
		close(flight.done)
	}()

	repoMu := e.repoMutex(key)
	repoMu.Lock()
	defer repoMu.Unlock()

	start := time.Now()
	g, err := BuildGraph(cleanRoot)
	if err != nil {
		e.recordRebuildError(err)
		flight.err = err
		return nil, err
	}

	if _, _, err := WriteArtifacts(cleanRoot, g); err != nil {
		e.recordRebuildError(err)
		flight.err = err
		return nil, err
	}
	_, _ = RecordHistoryPoint(cleanRoot, g)

	elapsedMs := time.Since(start).Milliseconds()
	normalizeGraphSlices(g)

	e.mu.Lock()
	e.cache[key] = g
	e.mu.Unlock()

	hitRate := e.computeCacheHitRate(g)
	now := time.Now().UTC()
	e.watcherMu.Lock()
	e.watcherStatus.LastRebuildAt = &now
	e.watcherStatus.LastRebuildMs = elapsedMs
	e.watcherStatus.CacheHitRate = hitRate
	e.watcherStatus.LastError = ""
	e.watcherMu.Unlock()

	flight.res = g
	return g, nil
}

// Invalidate evicts the cached graph, hot GraphIndex, and background intel entries for rootPath from memory.
func (e *Engine) Invalidate(rootPath string) {
	if e == nil {
		return
	}
	_, key, err := normalizeEngineRoot(rootPath)
	if err != nil {
		trimmed := strings.TrimSpace(rootPath)
		if trimmed == "" {
			return
		}
		key = canonicalPathKey(filepath.Clean(trimmed))
	}
	e.mu.Lock()
	delete(e.cache, key)
	e.mu.Unlock()

	e.indexMu.Lock()
	delete(e.indexCache, key)
	e.indexMu.Unlock()

	e.intelMu.Lock()
	delete(e.intelCache, key)
	delete(e.intelLocks, key)
	e.intelMu.Unlock()
}

// Close stops any background watcher and intelligence loops and releases all cached graphs,
// indexes, intel reports, and store references held by Engine.
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.StopWatcher()

	e.intelLoop.mu.Lock()
	cancel := e.intelLoop.cancel
	done := e.intelLoop.done
	e.intelLoop.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}

	e.mu.Lock()
	e.cache = make(map[string]*CodeGraphSummary)
	e.mu.Unlock()

	e.indexMu.Lock()
	e.indexCache = make(map[string]*cachedIndexEntry)
	e.indexMu.Unlock()

	e.intelMu.Lock()
	e.intelCache = make(map[string]cachedIntelEntry)
	e.intelLocks = make(map[string]*sync.Mutex)
	e.intelMu.Unlock()

	e.memMu.Lock()
	e.memStore = nil
	e.memMu.Unlock()
}

// CachedCount returns the number of hot-cached graphs currently held in memory.
func (e *Engine) CachedCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.cache)
}

func (e *Engine) repoMutex(key string) *sync.Mutex {
	e.flightMu.Lock()
	defer e.flightMu.Unlock()
	mu, ok := e.repoLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		e.repoLocks[key] = mu
	}
	return mu
}

func (e *Engine) recordRebuildError(err error) {
	if err == nil {
		return
	}
	e.watcherMu.Lock()
	e.watcherStatus.LastError = err.Error()
	e.watcherMu.Unlock()
}

func (e *Engine) computeCacheHitRate(g *CodeGraphSummary) int {
	if g != nil && g.BuildStats != nil && (g.BuildStats.CacheHits > 0 || g.BuildStats.CacheMisses > 0 || g.BuildStats.CacheHitRate > 0) {
		rate := g.BuildStats.CacheHitRate
		if rate == 0 && (g.BuildStats.CacheHits+g.BuildStats.CacheMisses) > 0 {
			rate = (g.BuildStats.CacheHits * 100) / (g.BuildStats.CacheHits + g.BuildStats.CacheMisses)
		}
		return clampPercent(rate)
	}
	hits := e.cacheHits.Load()
	misses := e.cacheMisses.Load()
	total := hits + misses
	if total <= 0 {
		return 0
	}
	return clampPercent(int((hits * 100) / total))
}

func clampPercent(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func normalizeEngineRoot(rootPath string) (cleanRoot string, key string, err error) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return "", "", errors.New("rootPath must not be empty")
	}
	expanded := expandHomePath(trimmed)
	if abs, absErr := filepath.Abs(expanded); absErr == nil {
		cleanRoot = filepath.Clean(abs)
	} else {
		cleanRoot = filepath.Clean(expanded)
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return "", "", config.ErrProtectedPath
	}
	return cleanRoot, canonicalPathKey(cleanRoot), nil
}
