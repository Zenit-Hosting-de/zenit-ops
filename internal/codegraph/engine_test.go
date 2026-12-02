package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func createMinimalGoRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/watchdemo\n\ngo 1.24.0\n",
		"main.go": `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ping", handlePing)
}

func handlePing(w http.ResponseWriter, r *http.Request) {}
`,
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

func graphHasNode(g *CodeGraphSummary, id string) bool {
	if g == nil {
		return false
	}
	for _, n := range g.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}

func TestEngineGetRebuildInvalidate(t *testing.T) {
	repo := createMinimalGoRepo(t)
	eng := NewEngine(nil, nil)

	if eng.CachedCount() != 0 {
		t.Fatalf("expected 0 cached graphs initially, got %d", eng.CachedCount())
	}

	// First Get: cold miss -> builds and caches in memory.
	g1, err := eng.Get(repo)
	if err != nil {
		t.Fatalf("Engine.Get failed: %v", err)
	}
	if g1 == nil || !graphHasNode(g1, "main.go") {
		t.Fatalf("expected main.go in graph, got %+v", g1)
	}
	if eng.CachedCount() != 1 {
		t.Fatalf("expected CachedCount == 1, got %d", eng.CachedCount())
	}

	// Second Get: hot in-memory cache hit (returns identical cached pointer).
	g2, err := eng.Get(repo)
	if err != nil {
		t.Fatalf("second Engine.Get failed: %v", err)
	}
	if g2 != g1 {
		t.Fatalf("expected hot in-memory cache hit to return same *CodeGraphSummary pointer")
	}

	// Add a new file on disk; hot cache should still return g1 until Rebuild/Invalidate.
	addedPath := filepath.Join(repo, "extra.go")
	if err := os.WriteFile(addedPath, []byte("package main\n\nfunc ExtraHelper() {}\n"), 0o644); err != nil {
		t.Fatalf("write extra.go: %v", err)
	}
	gCached, err := eng.Get(repo)
	if err != nil {
		t.Fatalf("cached Engine.Get failed: %v", err)
	}
	if graphHasNode(gCached, "extra.go") {
		t.Fatalf("expected cached graph not to contain extra.go before Rebuild")
	}

	// Rebuild: writes .zenit-graph/graph.json & GRAPH_REPORT.md and updates hot cache.
	gRebuilt, err := eng.Rebuild(repo)
	if err != nil {
		t.Fatalf("Engine.Rebuild failed: %v", err)
	}
	if !graphHasNode(gRebuilt, "extra.go") {
		t.Fatalf("expected rebuilt graph to include extra.go")
	}
	if _, err := os.Stat(filepath.Join(repo, ".zenit-graph", "graph.json")); err != nil {
		t.Fatalf("expected .zenit-graph/graph.json to be written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".zenit-graph", "GRAPH_REPORT.md")); err != nil {
		t.Fatalf("expected .zenit-graph/GRAPH_REPORT.md to be written: %v", err)
	}

	// Hot Get now returns rebuilt graph.
	gAfterRebuild, err := eng.Get(repo)
	if err != nil {
		t.Fatalf("Engine.Get after Rebuild failed: %v", err)
	}
	if gAfterRebuild != gRebuilt {
		t.Fatalf("expected hot cache to be updated by Rebuild")
	}

	st := eng.WatcherStatus()
	if st.LastRebuildAt == nil {
		t.Fatalf("expected LastRebuildAt to be recorded after Rebuild")
	}
	if st.CacheHitRate <= 0 {
		t.Fatalf("expected positive CacheHitRate after cache hits, got %d", st.CacheHitRate)
	}

	// Invalidate evicts from hot cache.
	eng.Invalidate(repo)
	if eng.CachedCount() != 0 {
		t.Fatalf("expected CachedCount == 0 after Invalidate, got %d", eng.CachedCount())
	}

	// Concurrent Get + Rebuild stress test (exercises single-flight and race safety).
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%3 == 0 {
				if _, err := eng.Rebuild(repo); err != nil {
					t.Errorf("concurrent Rebuild failed: %v", err)
				}
			} else {
				if _, err := eng.Get(repo); err != nil {
					t.Errorf("concurrent Get failed: %v", err)
				}
			}
		}(i)
	}
	wg.Wait()
	if eng.CachedCount() != 1 {
		t.Fatalf("expected CachedCount == 1 after concurrent access, got %d", eng.CachedCount())
	}
}

func TestEngineLiveWatcher(t *testing.T) {
	repo := createMinimalGoRepo(t)
	eventBus := bus.New(t.TempDir())
	eng := NewEngine(nil, eventBus)

	// Warm initial cache so we verify watcher updates the hot cache automatically.
	if _, err := eng.Get(repo); err != nil {
		t.Fatalf("initial Get failed: %v", err)
	}

	evCh, unsub := eventBus.Subscribe("")
	defer unsub()

	baseGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	eng.SetWatchPaths([]string{repo})
	eng.StartWatcher(ctx, 150*time.Millisecond)
	defer eng.StopWatcher()

	// Wait for initial baseline fingerprint to settle.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := eng.WatcherStatus()
		if st.Running && st.LastCheckAt != nil && st.WatchedRepos == 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	initialSt := eng.WatcherStatus()
	if !initialSt.Running || !initialSt.Enabled || initialSt.LastCheckAt == nil {
		t.Fatalf("expected watcher running and baseline settled, got %+v", initialSt)
	}
	if initialSt.TotalAutoBuilds != 0 {
		t.Fatalf("expected 0 auto-builds on initial baseline, got %d", initialSt.TotalAutoBuilds)
	}

	// Write a new Go source file into the watched repo.
	featurePath := filepath.Join(repo, "feature.go")
	featureSrc := `package main

func FeatureOrderFlow() string {
	return "ok"
}
`
	if err := os.WriteFile(featurePath, []byte(featureSrc), 0o644); err != nil {
		t.Fatalf("write feature.go: %v", err)
	}

	// Wait up to 3s for automatic background rebuild.
	rebuildDeadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(rebuildDeadline) {
		st := eng.WatcherStatus()
		if st.TotalAutoBuilds >= 1 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	stAfter := eng.WatcherStatus()
	if stAfter.TotalAutoBuilds < 1 {
		t.Fatalf("expected TotalAutoBuilds >= 1 after writing feature.go, got %+v", stAfter)
	}
	if stAfter.LastRebuildAt == nil {
		t.Fatalf("expected LastRebuildAt to be populated after auto-rebuild")
	}
	if stAfter.LastChangedCnt < 1 {
		t.Fatalf("expected LastChangedCnt >= 1, got %d", stAfter.LastChangedCnt)
	}

	// Verify feature.go appears automatically in hot eng.Get(repo).
	gUpdated, err := eng.Get(repo)
	if err != nil {
		t.Fatalf("eng.Get after auto-rebuild failed: %v", err)
	}
	if !graphHasNode(gUpdated, "feature.go") {
		t.Fatalf("expected feature.go to appear automatically in hot cache graph")
	}

	// Verify bus.Event was published by graph-watcher.
	var receivedEvent *bus.Event
	evDeadline := time.After(1 * time.Second)
	for receivedEvent == nil {
		select {
		case ev := <-evCh:
			if ev.AgentName == "graph-watcher" {
				evCopy := ev
				receivedEvent = &evCopy
			}
		case <-evDeadline:
			t.Fatalf("timed out waiting for graph-watcher bus.Event")
		}
	}
	if receivedEvent.Type != bus.EventTask || receivedEvent.Provider != "zenit-ops" {
		t.Fatalf("unexpected bus.Event metadata: %+v", receivedEvent)
	}
	if strings.TrimSpace(receivedEvent.Message) == "" {
		t.Fatalf("expected non-empty bus.Event message")
	}

	// Disable watcher auto-rebuilds without killing the goroutine.
	disabledSt := eng.SetWatcherEnabled(false)
	if disabledSt.Enabled {
		t.Fatalf("expected Enabled == false after SetWatcherEnabled(false)")
	}
	if !disabledSt.Running {
		t.Fatalf("expected watcher loop to remain Running while disabled")
	}
	buildsBeforePause := disabledSt.TotalAutoBuilds

	if err := os.WriteFile(filepath.Join(repo, "while_disabled.go"), []byte("package main\nfunc Paused() {}\n"), 0o644); err != nil {
		t.Fatalf("write while_disabled.go: %v", err)
	}
	time.Sleep(450 * time.Millisecond)

	stPaused := eng.WatcherStatus()
	if stPaused.TotalAutoBuilds != buildsBeforePause {
		t.Fatalf("expected no auto-builds while watcher disabled (before=%d, after=%d)", buildsBeforePause, stPaused.TotalAutoBuilds)
	}

	// Clean shutdown (safe to call multiple times, no goroutine leaks).
	eng.StopWatcher()
	eng.StopWatcher()

	stStopped := eng.WatcherStatus()
	if stStopped.Running {
		t.Fatalf("expected Running == false after StopWatcher")
	}

	// Allow runtime to settle and ensure no watcher goroutine leaked.
	time.Sleep(50 * time.Millisecond)
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+2 {
		t.Fatalf("possible goroutine leak: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}

func TestEngineWatcherProtectedPaths(t *testing.T) {
	repo := createMinimalGoRepo(t)
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	gitConfigPath := filepath.Join(gitDir, "config")
	if err := os.WriteFile(gitConfigPath, []byte("[core]\n\tbare = false\n"), 0o644); err != nil {
		t.Fatalf("write .git/config: %v", err)
	}
	envFile := filepath.Join(repo, ".env")
	if err := os.WriteFile(envFile, []byte("SECRET=initial\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	eng := NewEngine(nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	eng.SetWatchPaths([]string{repo})
	eng.StartWatcher(ctx, 100*time.Millisecond)
	defer eng.StopWatcher()

	// Wait for baseline to settle.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := eng.WatcherStatus(); st.LastCheckAt != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Modify protected .git/config, .git/HEAD, and .env.
	updatedConfig := "[core]\n\tbare = false\n\tfilemode = true\n"
	if err := os.WriteFile(gitConfigPath, []byte(updatedConfig), 0o644); err != nil {
		t.Fatalf("update .git/config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatalf("write .git/HEAD: %v", err)
	}
	if err := os.WriteFile(envFile, []byte("SECRET=updated\n"), 0o600); err != nil {
		t.Fatalf("update .env: %v", err)
	}

	// Wait several watcher intervals and assert ZERO rebuilds were triggered.
	time.Sleep(450 * time.Millisecond)
	st := eng.WatcherStatus()
	if st.TotalAutoBuilds != 0 {
		t.Fatalf("modifying .git/ or .env MUST NOT trigger auto-rebuild, got TotalAutoBuilds=%d", st.TotalAutoBuilds)
	}

	// Also verify Rebuild never indexes .git/ or .env and preserves files intact.
	g, err := eng.Rebuild(repo)
	if err != nil {
		t.Fatalf("Rebuild failed: %v", err)
	}
	for _, n := range g.Nodes {
		if config.IsProtectedPath(n.ID) || config.IsProtectedPath(n.File) {
			t.Fatalf("protected path leaked into graph: %+v", n)
		}
	}
	raw, err := os.ReadFile(gitConfigPath)
	if err != nil || string(raw) != updatedConfig {
		t.Fatalf("expected .git/config untouched, got %q (err=%v)", string(raw), err)
	}
}

func TestEngineSyncWorkspace(t *testing.T) {
	backendDir := createMinimalGoRepo(t)
	frontendDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(frontendDir, "app.ts"), []byte("export const api = () => fetch('/api/ping');\n"), 0o644); err != nil {
		t.Fatalf("write app.ts: %v", err)
	}

	eng := NewEngine(nil, nil)
	ws := config.Workspace{
		ID:   "ws-sync-test",
		Name: "Sync Test",
		Path: backendDir,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Backend", Role: "backend", Path: backendDir},
			{ID: "frontend", Name: "Frontend", Role: "frontend", Path: frontendDir},
		},
	}

	g, st, err := eng.SyncWorkspace(ws)
	if err != nil {
		t.Fatalf("SyncWorkspace failed: %v", err)
	}
	if g == nil || !graphHasNode(g, "main.go") {
		t.Fatalf("expected primary workspace graph to contain main.go")
	}
	if st.LastRebuildAt == nil || st.LastCheckAt == nil {
		t.Fatalf("expected SyncWorkspace to update LastRebuildAt and LastCheckAt, got %+v", st)
	}
	if eng.CachedCount() != 2 {
		t.Fatalf("expected both backend and frontend layers cached, got CachedCount=%d", eng.CachedCount())
	}
}

func TestBuildFederatedGraph(t *testing.T) {
	frontendDir := t.TempDir()
	backendDir := t.TempDir()
	uiLibDir := t.TempDir()

	// UI shared library layer exporting @acme/ui
	if err := os.WriteFile(filepath.Join(uiLibDir, "package.json"), []byte(`{"name":"@acme/ui","version":"1.0.0"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write ui package.json: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(uiLibDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir ui src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(uiLibDir, "src", "button.ts"), []byte("export class OrderButton {}\n"), 0o644); err != nil {
		t.Fatalf("write ui button.ts: %v", err)
	}

	// Frontend layer calling /api/orders and importing @acme/ui
	if err := os.MkdirAll(filepath.Join(frontendDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir frontend src: %v", err)
	}
	frontendOrdersTS := `import { OrderButton } from '@acme/ui';

export class OrdersService {
  button = new OrderButton();
  listOrders() {
    return fetch('/api/orders');
  }
  getOrder(id: string) {
    return fetch(` + "`/api/orders/${id}`" + `);
  }
}
`
	if err := os.WriteFile(filepath.Join(frontendDir, "src", "orders.service.ts"), []byte(frontendOrdersTS), 0o644); err != nil {
		t.Fatalf("write frontend orders.service.ts: %v", err)
	}

	// Backend layer serving GET /api/orders and GET /api/orders/{id}
	if err := os.WriteFile(filepath.Join(backendDir, "go.mod"), []byte("module example.com/orders-backend\n\ngo 1.24.0\n"), 0o644); err != nil {
		t.Fatalf("write backend go.mod: %v", err)
	}
	backendMainGo := `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/orders", handleListOrders)
	mux.HandleFunc("GET /api/orders/{id}", handleGetOrder)
}

func handleListOrders(w http.ResponseWriter, r *http.Request) {}
func handleGetOrder(w http.ResponseWriter, r *http.Request) {}
`
	if err := os.WriteFile(filepath.Join(backendDir, "main.go"), []byte(backendMainGo), 0o644); err != nil {
		t.Fatalf("write backend main.go: %v", err)
	}

	eng := NewEngine(nil, nil)

	// 2-layer workspace test (frontend -> backend)
	ws2 := config.Workspace{
		ID:   "ws-fed-2",
		Name: "Orders Platform",
		Path: backendDir,
		Layers: []config.LayerConfig{
			{ID: "frontend", Name: "Web Frontend", Role: "frontend", Path: frontendDir},
			{ID: "backend", Name: "Orders API", Role: "backend", Path: backendDir},
		},
	}

	fed, err := BuildFederatedGraph(ws2, eng)
	if err != nil {
		t.Fatalf("BuildFederatedGraph failed: %v", err)
	}
	if fed.LayerCount != 2 {
		t.Fatalf("expected LayerCount == 2, got %d", fed.LayerCount)
	}
	if len(fed.Layers) != 2 {
		t.Fatalf("expected 2 layer summaries, got %d", len(fed.Layers))
	}
	if fed.Layers[0].LayerID != "frontend" || fed.Layers[1].LayerID != "backend" {
		t.Fatalf("unexpected layer IDs: %s, %s", fed.Layers[0].LayerID, fed.Layers[1].LayerID)
	}
	if fed.Unified == nil {
		t.Fatalf("expected non-nil Unified graph")
	}
	if fed.TotalFiles != fed.Unified.FileCount || fed.TotalNodes != fed.Unified.NodeCount || fed.TotalEdges != fed.Unified.EdgeCount {
		t.Fatalf("federated totals mismatch unified stats: totals=(%d,%d,%d) unified=(%d,%d,%d)",
			fed.TotalFiles, fed.TotalNodes, fed.TotalEdges,
			fed.Unified.FileCount, fed.Unified.NodeCount, fed.Unified.EdgeCount)
	}
	if !graphHasNode(fed.Unified, "frontend::src/orders.service.ts") {
		t.Fatalf("expected namespaced frontend node in Unified graph")
	}
	if !graphHasNode(fed.Unified, "backend::route:GET /api/orders") {
		t.Fatalf("expected namespaced backend route node in Unified graph")
	}

	// Verify CrossLayerLinks connects frontend -> backend across repos on /api/orders.
	foundOrdersLink := false
	for _, link := range fed.CrossLayerLinks {
		if link.FromLayer == "frontend" &&
			link.FromNode == "frontend::src/orders.service.ts" &&
			link.ToLayer == "backend" &&
			link.ToNode == "backend::route:GET /api/orders" &&
			link.Route == "/api/orders" {
			foundOrdersLink = true
			break
		}
	}
	if !foundOrdersLink {
		t.Fatalf("expected CrossLayerLink from frontend::src/orders.service.ts to backend::route:GET /api/orders, got %+v", fed.CrossLayerLinks)
	}

	// Verify cross-layer edge was merged into Unified.Edges.
	foundUnifiedEdge := false
	for _, e := range fed.Unified.Edges {
		if e.From == "frontend::src/orders.service.ts" && e.To == "backend::route:GET /api/orders" {
			foundUnifiedEdge = true
			break
		}
	}
	if !foundUnifiedEdge {
		t.Fatalf("expected cross-layer edge in Unified.Edges")
	}

	// 3-layer workspace test also verifies shared NPM package cross-layer link (frontend -> ui-lib).
	ws3 := config.Workspace{
		ID:   "ws-fed-3",
		Name: "Orders Platform + UI Lib",
		Path: backendDir,
		Layers: []config.LayerConfig{
			{ID: "frontend", Name: "Web Frontend", Role: "frontend", Path: frontendDir},
			{ID: "backend", Name: "Orders API", Role: "backend", Path: backendDir},
			{ID: "ui-lib", Name: "Shared UI", Role: "ui-lib", Path: uiLibDir},
		},
	}
	fed3, err := BuildFederatedGraph(ws3, eng)
	if err != nil {
		t.Fatalf("3-layer BuildFederatedGraph failed: %v", err)
	}
	foundPkgLink := false
	for _, link := range fed3.CrossLayerLinks {
		if link.FromLayer == "frontend" && link.ToLayer == "ui-lib" && link.Relation == "IMPORTS" {
			foundPkgLink = true
			break
		}
	}
	if !foundPkgLink {
		t.Fatalf("expected shared package CrossLayerLink from frontend to ui-lib, got %+v", fed3.CrossLayerLinks)
	}

	// Empty layers fallback: treats ws.Path as single "workspace" layer, all slices non-nil.
	wsSingle := config.Workspace{
		ID:   "ws-single",
		Name: "Solo Backend",
		Path: backendDir,
	}
	fedSingle, err := BuildFederatedGraph(wsSingle, nil)
	if err != nil {
		t.Fatalf("single-layer BuildFederatedGraph failed: %v", err)
	}
	if fedSingle.LayerCount != 1 || len(fedSingle.Layers) != 1 || fedSingle.Layers[0].LayerID != "workspace" {
		t.Fatalf("expected single 'workspace' layer fallback, got %+v", fedSingle)
	}
	if fedSingle.CrossLayerLinks == nil || fedSingle.Layers == nil || fedSingle.Unified == nil {
		t.Fatalf("expected all federated slices and Unified to be non-nil")
	}
}

func TestEngineInvalidateAndCloseEvictAllCaches(t *testing.T) {
	repo := createMinimalGoRepo(t)
	eng := NewEngine(nil, nil)

	if _, _, err := eng.GetIndexed(repo); err != nil {
		t.Fatalf("GetIndexed: %v", err)
	}
	if _, err := eng.GetBackgroundIntel(repo, true); err != nil {
		t.Fatalf("GetBackgroundIntel: %v", err)
	}

	eng.indexMu.RLock()
	idxLen := len(eng.indexCache)
	eng.indexMu.RUnlock()
	eng.intelMu.RLock()
	intelLen := len(eng.intelCache)
	lockLen := len(eng.intelLocks)
	eng.intelMu.RUnlock()
	if idxLen != 1 || intelLen != 1 || lockLen != 1 {
		t.Fatalf("expected populated engine-scoped caches, got index=%d intel=%d locks=%d", idxLen, intelLen, lockLen)
	}

	// Invalidate must evict graph, index, intel cache, and sweep lock for repo
	eng.Invalidate(repo)
	if eng.CachedCount() != 0 {
		t.Fatalf("expected CachedCount == 0 after Invalidate, got %d", eng.CachedCount())
	}
	eng.indexMu.RLock()
	idxAfter := len(eng.indexCache)
	eng.indexMu.RUnlock()
	eng.intelMu.RLock()
	intelAfter := len(eng.intelCache)
	lockAfter := len(eng.intelLocks)
	eng.intelMu.RUnlock()
	if idxAfter != 0 || intelAfter != 0 || lockAfter != 0 {
		t.Fatalf("expected all engine-scoped caches evicted on Invalidate, got index=%d intel=%d locks=%d", idxAfter, intelAfter, lockAfter)
	}

	// Re-populate and verify Close clears everything cleanly
	if _, _, err := eng.GetIndexed(repo); err != nil {
		t.Fatalf("GetIndexed #2: %v", err)
	}
	if _, err := eng.GetBackgroundIntel(repo, true); err != nil {
		t.Fatalf("GetBackgroundIntel #2: %v", err)
	}
	eng.Close()
	if eng.CachedCount() != 0 {
		t.Fatalf("expected CachedCount == 0 after Close, got %d", eng.CachedCount())
	}
	eng.indexMu.RLock()
	idxClosed := len(eng.indexCache)
	eng.indexMu.RUnlock()
	eng.intelMu.RLock()
	intelClosed := len(eng.intelCache)
	eng.intelMu.RUnlock()
	if idxClosed != 0 || intelClosed != 0 {
		t.Fatalf("expected caches cleared after Close, got index=%d intel=%d", idxClosed, intelClosed)
	}
}
