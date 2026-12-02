package codegraph

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func makeTestGraphSummary(files, nodes, edges, health, cycles int, hubs []string) *CodeGraphSummary {
	godNodes := make([]GraphNode, 0, len(hubs))
	for _, id := range hubs {
		godNodes = append(godNodes, GraphNode{ID: id, Label: id, Kind: "file"})
	}
	return &CodeGraphSummary{
		GeneratedAt:    time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		FileCount:      files,
		NodeCount:      nodes,
		EdgeCount:      edges,
		SubsystemCount: 3,
		GodNodes:       godNodes,
		BuildStats: &BuildStats{
			DurationMs:   42,
			CacheHitRate: 85,
		},
		Analytics: &GraphAnalytics{
			HealthScore:      health,
			HealthGrade:      "B",
			CycleCount:       cycles,
			Orphans:          make([]OrphanCandidate, 2),
			Hotspots:         make([]GitHotspot, 1),
			TestCoverageHint: 66.5,
		},
	}
}

func TestBuildAndRecordHistoryDeduplicationAndLoad(t *testing.T) {
	repo := t.TempDir()

	// Missing history file should return empty non-nil report gracefully.
	emptyRep := LoadHistory(repo, 0)
	if emptyRep.Points == nil || len(emptyRep.Points) != 0 {
		t.Fatalf("expected non-nil empty Points slice, got %#v", emptyRep.Points)
	}
	if emptyRep.Latest != nil {
		t.Fatalf("expected nil Latest when no history exists, got %+v", emptyRep.Latest)
	}
	if emptyRep.Delta.HasBaseline || emptyRep.Delta.NewHubs == nil {
		t.Fatalf("expected HasBaseline=false and non-nil NewHubs, got %+v", emptyRep.Delta)
	}

	g1 := makeTestGraphSummary(10, 25, 40, 82, 1, []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go"})
	p1, err := RecordHistoryPoint(repo, g1)
	if err != nil {
		t.Fatalf("RecordHistoryPoint #1 failed: %v", err)
	}
	if len(p1.TopHubIDs) != 5 {
		t.Fatalf("expected TopHubIDs capped at 5, got %d (%v)", len(p1.TopHubIDs), p1.TopHubIDs)
	}
	if p1.FileCount != 10 || p1.NodeCount != 25 || p1.EdgeCount != 40 || p1.HealthScore != 82 || p1.CycleCount != 1 {
		t.Fatalf("unexpected point #1 metrics: %+v", p1)
	}
	if p1.OrphanCount != 2 || p1.HotspotCount != 1 || p1.BuildMs != 42 || p1.CacheHitRate != 85 {
		t.Fatalf("unexpected point #1 analytics/buildStats: %+v", p1)
	}

	// Recording an identical checkpoint must deduplicate (no extra line written).
	g1Dup := makeTestGraphSummary(10, 25, 40, 82, 1, []string{"a.go", "b.go"})
	g1Dup.GeneratedAt = g1.GeneratedAt.Add(5 * time.Minute)
	if _, err := RecordHistoryPoint(repo, g1Dup); err != nil {
		t.Fatalf("RecordHistoryPoint duplicate failed: %v", err)
	}

	rep1 := LoadHistory(repo, 30)
	if len(rep1.Points) != 1 {
		t.Fatalf("expected deduplication to keep 1 point, got %d", len(rep1.Points))
	}
	if rep1.Latest == nil || rep1.Latest.HealthScore != 82 {
		t.Fatalf("expected Latest health 82, got %+v", rep1.Latest)
	}
	if rep1.Delta.HasBaseline {
		t.Fatalf("expected HasBaseline=false with only 1 checkpoint")
	}

	// Record a second distinct (improved) snapshot.
	g2 := makeTestGraphSummary(12, 30, 48, 90, 0, []string{"a.go", "new_hub.go"})
	g2.GeneratedAt = g1.GeneratedAt.Add(10 * time.Minute)
	if _, err := RecordHistoryPoint(repo, g2); err != nil {
		t.Fatalf("RecordHistoryPoint #2 failed: %v", err)
	}

	// Inject a corrupt line and blank line into history.jsonl to verify graceful tolerance.
	histPath := filepath.Join(repo, graphDirName, historyFileName)
	f, err := os.OpenFile(histPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open history.jsonl: %v", err)
	}
	if _, err := f.WriteString("\n{not valid json}\n"); err != nil {
		_ = f.Close()
		t.Fatalf("append corrupt line: %v", err)
	}
	_ = f.Close()

	rep2 := LoadHistory(repo, 30)
	if len(rep2.Points) != 2 {
		t.Fatalf("expected 2 valid points (corrupt line skipped), got %d", len(rep2.Points))
	}
	if rep2.Latest == nil || rep2.Latest.HealthScore != 90 {
		t.Fatalf("expected Latest health 90, got %+v", rep2.Latest)
	}
	if !rep2.Delta.HasBaseline {
		t.Fatalf("expected HasBaseline=true with 2 points")
	}
	if rep2.Delta.Trend != "improving" {
		t.Fatalf("expected Trend=improving, got %q", rep2.Delta.Trend)
	}
	if rep2.Delta.HealthDelta != 8 || rep2.Delta.CyclesDelta != -1 || rep2.Delta.FilesDelta != 2 {
		t.Fatalf("unexpected delta values: %+v", rep2.Delta)
	}
	if len(rep2.Delta.NewHubs) != 1 || rep2.Delta.NewHubs[0] != "new_hub.go" {
		t.Fatalf("expected NewHubs=[new_hub.go], got %v", rep2.Delta.NewHubs)
	}

	// Verify limit trimming returns latest N points.
	repLimited := LoadHistory(repo, 1)
	if len(repLimited.Points) != 1 || repLimited.Points[0].HealthScore != 90 {
		t.Fatalf("expected limit=1 to return latest point, got %+v", repLimited.Points)
	}
}

func TestBuildHistoryPointGitMetadata(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}
	repo := createMinimalGoRepo(t)
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Zenit Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Zenit Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "initial commit")

	pt := BuildHistoryPoint(repo, makeTestGraphSummary(2, 4, 3, 95, 0, nil))
	if len(pt.HeadSHA) != 8 {
		t.Fatalf("expected 8-char short HeadSHA, got %q", pt.HeadSHA)
	}
	if pt.Branch != "main" {
		t.Fatalf("expected Branch=main, got %q", pt.Branch)
	}
}

func TestRecordHistoryRollingCap100(t *testing.T) {
	repo := t.TempDir()
	const totalWrites = 115
	for i := 1; i <= totalWrites; i++ {
		g := makeTestGraphSummary(i, i*2, i*3, 50+(i%50), 0, nil)
		g.GeneratedAt = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute)
		if _, err := RecordHistoryPoint(repo, g); err != nil {
			t.Fatalf("RecordHistoryPoint #%d failed: %v", i, err)
		}
	}

	// Requesting limit > 100 should clamp to maxHistoryPoints (100).
	rep := LoadHistory(repo, 200)
	if len(rep.Points) != maxHistoryPoints {
		t.Fatalf("expected rolling cap of %d points, got %d", maxHistoryPoints, len(rep.Points))
	}
	// First kept entry should be #16 (115 - 100 + 1), last should be #115.
	if rep.Points[0].FileCount != 16 {
		t.Fatalf("expected oldest retained point FileCount=16, got %d", rep.Points[0].FileCount)
	}
	if rep.Points[len(rep.Points)-1].FileCount != totalWrites {
		t.Fatalf("expected newest retained point FileCount=%d, got %d", totalWrites, rep.Points[len(rep.Points)-1].FileCount)
	}
}

func TestDiffHistoryPointsTrendsAndNewHubs(t *testing.T) {
	base := GraphHistoryPoint{
		HeadSHA:        "1111aaaa",
		FileCount:      20,
		NodeCount:      50,
		EdgeCount:      80,
		HealthScore:    75,
		CycleCount:     2,
		OrphanCount:    4,
		ViolationCount: 3,
		TopHubIDs:      []string{"core.go", "router.go"},
	}

	t.Run("improving", func(t *testing.T) {
		after := base
		after.HeadSHA = "2222bbbb"
		after.HealthScore = 84
		after.CycleCount = 1
		after.ViolationCount = 1
		after.OrphanCount = 2
		after.TopHubIDs = []string{"core.go", "engine.go", "store.go"}

		d := DiffHistoryPoints(base, after)
		if !d.HasBaseline || d.Trend != "improving" {
			t.Fatalf("expected Trend=improving, got %+v", d)
		}
		if d.HealthDelta != 9 || d.CyclesDelta != -1 || d.ViolationsDelta != -2 || d.OrphansDelta != -2 {
			t.Fatalf("unexpected improving deltas: %+v", d)
		}
		if len(d.NewHubs) != 2 || d.NewHubs[0] != "engine.go" || d.NewHubs[1] != "store.go" {
			t.Fatalf("expected NewHubs=[engine.go store.go], got %v", d.NewHubs)
		}
		if !strings.Contains(d.Summary, "Architektur verbessert sich") {
			t.Fatalf("expected German improving summary, got %q", d.Summary)
		}
	})

	t.Run("degrading", func(t *testing.T) {
		after := base
		after.HealthScore = 65
		after.CycleCount = 3
		after.ViolationCount = 5
		after.TopHubIDs = []string{"core.go", "router.go"}

		d := DiffHistoryPoints(base, after)
		if d.Trend != "degrading" {
			t.Fatalf("expected Trend=degrading, got %+v", d)
		}
		if d.NewHubs == nil || len(d.NewHubs) != 0 {
			t.Fatalf("expected empty non-nil NewHubs, got %#v", d.NewHubs)
		}
		if !strings.Contains(d.Summary, "Architektur verschlechtert sich") {
			t.Fatalf("expected German degrading summary, got %q", d.Summary)
		}
	})

	t.Run("mixed_health_up_but_cycles_up_is_degrading", func(t *testing.T) {
		after := base
		after.HealthScore = 78
		after.CycleCount = 3
		d := DiffHistoryPoints(base, after)
		if d.Trend != "degrading" {
			t.Fatalf("expected Trend=degrading when cycles worsened, got %+v", d)
		}
	})

	t.Run("stable", func(t *testing.T) {
		after := base
		after.FileCount = 21
		after.NodeCount = 52
		after.EdgeCount = 82
		after.TopHubIDs = []string{"core.go"}

		d := DiffHistoryPoints(base, after)
		if d.Trend != "stable" {
			t.Fatalf("expected Trend=stable, got %+v", d)
		}
		if d.FilesDelta != 1 || d.NodesDelta != 2 || d.EdgesDelta != 2 {
			t.Fatalf("unexpected structural deltas: %+v", d)
		}
		if d.NewHubs == nil {
			t.Fatalf("expected non-nil NewHubs slice")
		}
		if !strings.Contains(d.Summary, "Architektur stabil") {
			t.Fatalf("expected German stable summary, got %q", d.Summary)
		}
	})
}

func TestRecordHistoryProtectedPathRejected(t *testing.T) {
	base := t.TempDir()
	g := makeTestGraphSummary(1, 1, 0, 100, 0, nil)

	protectedPaths := []string{
		filepath.Join(base, ".git"),
		filepath.Join(base, ".git", "hooks"),
		filepath.Join(base, ".env"),
		filepath.Join(base, ".access_token"),
	}
	for _, p := range protectedPaths {
		if _, err := RecordHistoryPoint(p, g); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected config.ErrProtectedPath for %q, got %v", p, err)
		}
		if _, statErr := os.Stat(filepath.Join(p, graphDirName, historyFileName)); statErr == nil {
			t.Fatalf("history.jsonl must never be created under protected path %q", p)
		}
	}
}

func TestEngineGetIndexedHotCacheAndRebuild(t *testing.T) {
	repo := createMinimalGoRepo(t)
	eng := NewEngine(nil, nil)

	g1, idx1, err := eng.GetIndexed(repo)
	if err != nil {
		t.Fatalf("first GetIndexed failed: %v", err)
	}
	if g1 == nil || idx1 == nil {
		t.Fatalf("expected non-nil graph and index")
	}
	if _, ok := idx1.Node("main.go"); !ok {
		t.Fatalf("expected main.go in GraphIndex")
	}

	// Repeated GetIndexed must return the exact same *GraphIndex pointer (O(1) hot cache hit).
	g2, idx2, err := eng.GetIndexed(repo)
	if err != nil {
		t.Fatalf("second GetIndexed failed: %v", err)
	}
	if g2 != g1 {
		t.Fatalf("expected same *CodeGraphSummary pointer on hot cache hit")
	}
	if idx2 != idx1 {
		t.Fatalf("expected exact same *GraphIndex pointer on hot cache hit (got %p vs %p)", idx2, idx1)
	}

	// Concurrent GetIndexed calls should be race-free and return the cached index.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gC, idxC, cErr := eng.GetIndexed(repo)
			if cErr != nil || gC == nil || idxC == nil {
				t.Errorf("concurrent GetIndexed failed: g=%v idx=%v err=%v", gC, idxC, cErr)
			}
		}()
	}
	wg.Wait()

	// Add a new file and Rebuild; GetIndexed must build and cache a fresh *GraphIndex.
	if err := os.WriteFile(filepath.Join(repo, "service.go"), []byte("package main\n\nfunc ServeOrders() {}\n"), 0o644); err != nil {
		t.Fatalf("write service.go: %v", err)
	}
	gRebuilt, err := eng.Rebuild(repo)
	if err != nil {
		t.Fatalf("Engine.Rebuild failed: %v", err)
	}

	g3, idx3, err := eng.GetIndexed(repo)
	if err != nil {
		t.Fatalf("GetIndexed after Rebuild failed: %v", err)
	}
	if g3 != gRebuilt {
		t.Fatalf("expected rebuilt *CodeGraphSummary")
	}
	if idx3 == idx1 {
		t.Fatalf("expected fresh *GraphIndex pointer after Rebuild, got stale pointer %p", idx3)
	}
	if _, ok := idx3.Node("service.go"); !ok {
		t.Fatalf("expected service.go in refreshed GraphIndex")
	}

	// Next call after Rebuild hits the newly cached index.
	_, idx4, err := eng.GetIndexed(repo)
	if err != nil {
		t.Fatalf("GetIndexed #4 failed: %v", err)
	}
	if idx4 != idx3 {
		t.Fatalf("expected hot cache hit on newly built index (%p vs %p)", idx4, idx3)
	}
}

func TestEnginePreWarmWorkspaces(t *testing.T) {
	repo1 := createMinimalGoRepo(t)
	repo2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo2, "app.ts"), []byte("export function bootApp() { return true; }\n"), 0o644); err != nil {
		t.Fatalf("write app.ts: %v", err)
	}

	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("config.NewStore failed: %v", err)
	}
	if _, err := store.AddSolutionWorkspace("PreWarm Demo", "default", "claude", []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repo1},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: repo2},
	}); err != nil {
		t.Fatalf("AddSolutionWorkspace failed: %v", err)
	}

	eventBus := bus.New(t.TempDir())
	evCh, unsub := eventBus.Subscribe("")
	defer unsub()

	eng := NewEngine(store, eventBus)
	warmed := eng.PreWarmWorkspaces(context.Background())
	if warmed != 2 {
		t.Fatalf("expected 2 pre-warmed repos, got %d", warmed)
	}
	if eng.CachedCount() != 2 {
		t.Fatalf("expected CachedCount == 2 after PreWarmWorkspaces, got %d", eng.CachedCount())
	}

	// Verify both repos have hot cached graphs/indexes AND .zenit-graph/history.jsonl created.
	for _, r := range []string{repo1, repo2} {
		gA, idxA, err := eng.GetIndexed(r)
		if err != nil || gA == nil || idxA == nil {
			t.Fatalf("GetIndexed(%s) after PreWarm failed: %v", r, err)
		}
		_, idxB, err := eng.GetIndexed(r)
		if err != nil || idxB != idxA {
			t.Fatalf("expected pre-warmed index cache hit for %s", r)
		}

		histPath := filepath.Join(r, graphDirName, historyFileName)
		if _, err := os.Stat(histPath); err != nil {
			t.Fatalf("expected %s to exist after PreWarmWorkspaces: %v", histPath, err)
		}
		rep := LoadHistory(r, 10)
		if len(rep.Points) != 1 || rep.Latest == nil {
			t.Fatalf("expected 1 recorded history checkpoint for %s, got %+v", r, rep)
		}
	}

	// Verify summary event published to event bus.
	select {
	case ev := <-evCh:
		if ev.AgentName != "graph-engine" || ev.Type != bus.EventTask {
			t.Fatalf("unexpected pre-warm event: %+v", ev)
		}
		if !strings.Contains(ev.Message, "vorgewärmt") {
			t.Fatalf("unexpected pre-warm event message: %q", ev.Message)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for pre-warm summary bus.Event")
	}

	// Verify canceled context exits cleanly without pre-warming.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	eng2 := NewEngine(nil, nil)
	eng2.SetWatchPaths([]string{repo1})
	if cnt := eng2.PreWarmWorkspaces(canceledCtx); cnt != 0 {
		t.Fatalf("expected 0 warmed repos with canceled context, got %d", cnt)
	}
}

func TestEngineRecordAndLoadHistory(t *testing.T) {
	repo := createMinimalGoRepo(t)
	eng := NewEngine(nil, nil)

	rep, err := eng.RecordAndLoadHistory(repo, 30)
	if err != nil {
		t.Fatalf("RecordAndLoadHistory failed: %v", err)
	}
	if len(rep.Points) != 1 || rep.Latest == nil {
		t.Fatalf("expected 1 point and non-nil Latest, got %+v", rep)
	}
	if rep.Latest.FileCount < 1 || rep.Latest.NodeCount < 1 {
		t.Fatalf("expected positive file/node counts in checkpoint, got %+v", rep.Latest)
	}
}
