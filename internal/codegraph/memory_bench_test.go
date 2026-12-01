package codegraph

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func createMemoryBenchTestRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/benchdemo\n\ngo 1.22\n")

	writeFile("internal/core/model.go", `package core

type Item struct {
	ID   string
	Name string
}

func NormalizeName(s string) string {
	return s
}
`)

	writeFile("internal/service/handler.go", `package service

import "example.com/benchdemo/internal/core"

type Service struct{}

func NewService() *Service {
	return &Service{}
}

func (s *Service) FetchItem(id string) core.Item {
	return core.Item{ID: id, Name: core.NormalizeName(id)}
}
`)

	writeFile("internal/server/routes.go", `package server

import (
	"net/http"
	"example.com/benchdemo/internal/core"
	"example.com/benchdemo/internal/service"
)

type Server struct {
	svc *service.Service
}

func RegisterRoutes(mux *http.ServeMux, s *Server) {
	mux.HandleFunc("GET /api/items", s.handleListItems)
	mux.HandleFunc("POST /api/items", s.handleCreateItem)
	mux.HandleFunc("GET /api/unused-endpoint", s.handleUnused)
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	_ = s.svc.FetchItem("1")
	_ = core.NormalizeName("ok")
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {}
func (s *Server) handleUnused(w http.ResponseWriter, r *http.Request)     {}
`)

	writeFile("internal/server/routes_test.go", `package server

import "testing"

func TestRegisterRoutes(t *testing.T) {
	_ = &Server{}
}
`)

	writeFile("frontend/src/api/client.ts", `export async function loadItems() {
  return fetch('/api/items');
}

export async function loadBroken() {
  return fetch('/api/nonexistent-route');
}
`)

	writeFile("frontend/src/app/dashboard.ts", `import { loadItems } from '../api/client';

export function initDashboard() {
  return loadItems();
}
`)

	return root
}

func TestMemorySync_Validation(t *testing.T) {
	store, err := memory.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	if _, err := SyncGraphToMemory(&CodeGraphSummary{}, nil, "", "ws-1", nil); err == nil {
		t.Fatalf("expected error when memStore is nil")
	}

	if _, err := SyncGraphToMemory(&CodeGraphSummary{}, nil, "", "   ", store); err == nil {
		t.Fatalf("expected error when workspaceID is empty")
	}

	if _, err := SyncGraphToMemory(nil, nil, "", "ws-1", store); err == nil {
		t.Fatalf("expected error when both graph and rootPath are empty")
	}

	// Nil graph with valid rootPath should auto-build and sync cleanly.
	repoDir := createMemoryBenchTestRepo(t)
	rep, err := SyncGraphToMemory(nil, nil, repoDir, "ws-auto-build", store)
	if err != nil {
		t.Fatalf("SyncGraphToMemory with nil graph & valid rootPath: %v", err)
	}
	if rep.Created < 2 {
		t.Fatalf("expected Created >= 2, got %d", rep.Created)
	}
	if rep.Items == nil {
		t.Fatalf("expected non-nil Items slice")
	}
}

func TestMemorySync_IdempotentUpsertAndMutation(t *testing.T) {
	repoDir := createMemoryBenchTestRepo(t)
	g, err := BuildGraph(repoDir)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}

	store, err := memory.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Seed a GitHotspot on the graph so the Hotspots & Testlücken entry is also deterministically verified.
	if g.Analytics != nil {
		g.Analytics.Hotspots = append(g.Analytics.Hotspots, GitHotspot{
			NodeID:       "internal/service/handler.go",
			File:         "internal/service/handler.go",
			Subsystem:    "internal/service",
			CommitCount:  12,
			AuthorCount:  2,
			PageRank:     0.15,
			Degree:       6,
			HotspotScore: 78.5,
			RiskLevel:    "high",
		})
	}

	const wsID = "ws-sync-idempotent"

	// 1. First sync: creates initial distilled entries.
	rep1, err := SyncGraphToMemory(g, nil, repoDir, wsID, store)
	if err != nil {
		t.Fatalf("first SyncGraphToMemory: %v", err)
	}
	if rep1.Created < 4 {
		t.Fatalf("expected Created >= 4 (Arch, Subsystems, API-Contracts, Hotspots), got %d (items=%+v)", rep1.Created, rep1.Items)
	}
	if rep1.Updated != 0 || rep1.Unchanged != 0 {
		t.Fatalf("expected Updated=0, Unchanged=0 on first sync, got Updated=%d Unchanged=%d", rep1.Updated, rep1.Unchanged)
	}
	if len(rep1.Items) != rep1.Created {
		t.Fatalf("expected len(Items)=%d to match Created=%d", len(rep1.Items), rep1.Created)
	}
	if strings.TrimSpace(rep1.Summary) == "" {
		t.Fatalf("expected non-empty German summary")
	}

	stored1 := store.List(wsID, "")
	if len(stored1) != rep1.Created {
		t.Fatalf("expected %d stored entries, got %d", rep1.Created, len(stored1))
	}
	byTitle1 := make(map[string]memory.Entry, len(stored1))
	for _, e := range stored1 {
		if e.Source != memorySyncSource {
			t.Errorf("expected Source=%q for entry %q, got %q", memorySyncSource, e.Title, e.Source)
		}
		byTitle1[e.Title] = e
	}

	if e, ok := byTitle1[memTitleAPIContracts]; !ok {
		t.Fatalf("expected %q entry to be created", memTitleAPIContracts)
	} else {
		if e.Type != memory.TypeAPIContract {
			t.Errorf("expected type %q, got %q", memory.TypeAPIContract, e.Type)
		}
		if !strings.Contains(e.Content, "/api/nonexistent-route") {
			t.Errorf("expected API contract entry to list broken call /api/nonexistent-route, got: %s", e.Content)
		}
	}
	if e, ok := byTitle1[memTitleHotspots]; !ok {
		t.Fatalf("expected %q entry to be created", memTitleHotspots)
	} else if !strings.Contains(e.Content, "internal/service/handler.go") {
		t.Errorf("expected Hotspots entry to mention internal/service/handler.go, got: %s", e.Content)
	}

	// Pin the Architecture Overview entry to ensure updates preserve user pins.
	var archEntryID string
	for _, e := range stored1 {
		if e.Title == memTitleArchOverview {
			archEntryID = e.ID
			if _, err := store.Update(wsID, e.ID, memory.Entry{Pinned: true}); err != nil {
				t.Fatalf("pin arch entry: %v", err)
			}
			break
		}
	}
	if archEntryID == "" {
		t.Fatalf("expected %q entry to be created", memTitleArchOverview)
	}

	// 2. Second identical sync: 100% idempotent.
	rep2, err := SyncGraphToMemory(g, nil, repoDir, wsID, store)
	if err != nil {
		t.Fatalf("second SyncGraphToMemory: %v", err)
	}
	if rep2.Created != 0 || rep2.Updated != 0 || rep2.Unchanged != rep1.Created {
		t.Fatalf("expected 100%% idempotent sync (Created=0, Updated=0, Unchanged=%d), got Created=%d Updated=%d Unchanged=%d",
			rep1.Created, rep2.Created, rep2.Updated, rep2.Unchanged)
	}
	if got := len(store.List(wsID, "")); got != len(stored1) {
		t.Fatalf("expected zero duplicate entries (%d), got %d", len(stored1), got)
	}

	// 3. Mutate graph (add new nodes + cross-file circular dependency) and re-sync.
	g.Nodes = append(g.Nodes,
		GraphNode{
			ID:        "frontend/src/a.ts",
			Label:     "a.ts",
			Kind:      "file",
			Language:  "typescript",
			File:      "frontend/src/a.ts",
			Subsystem: "frontend/src",
			Degree:    2,
		},
		GraphNode{
			ID:        "frontend/src/b.ts",
			Label:     "b.ts",
			Kind:      "file",
			Language:  "typescript",
			File:      "frontend/src/b.ts",
			Subsystem: "frontend/src",
			Degree:    2,
		},
	)
	g.Edges = append(g.Edges,
		GraphEdge{From: "frontend/src/a.ts", To: "frontend/src/b.ts", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		GraphEdge{From: "frontend/src/b.ts", To: "frontend/src/a.ts", Relation: "IMPORTS", Confidence: "EXTRACTED"},
	)
	g.NodeCount = len(g.Nodes)
	g.EdgeCount = len(g.Edges)

	rep3, err := SyncGraphToMemory(g, nil, repoDir, wsID, store)
	if err != nil {
		t.Fatalf("mutated SyncGraphToMemory: %v", err)
	}
	if rep3.Updated < 1 {
		t.Fatalf("expected Updated >= 1 after mutating graph, got Updated=%d Created=%d Unchanged=%d",
			rep3.Updated, rep3.Created, rep3.Unchanged)
	}

	// Verify pinned state was preserved on update and zero duplicate titles exist.
	stored3 := store.List(wsID, "")
	seenTitles := make(map[string]bool, len(stored3))
	foundCycleEntry := false
	for _, e := range stored3 {
		key := strings.ToLower(strings.TrimSpace(e.Title))
		if seenTitles[key] {
			t.Fatalf("duplicate memory entry title detected: %q", e.Title)
		}
		seenTitles[key] = true
		if e.ID == archEntryID && !e.Pinned {
			t.Errorf("expected Pinned=true to be preserved on updated entry %q", e.Title)
		}
		if e.Title == memTitleCyclesGuard {
			foundCycleEntry = true
			if !strings.Contains(e.Content, "frontend/src/a.ts") {
				t.Errorf("expected cycle entry to mention frontend/src/a.ts, got: %s", e.Content)
			}
		}
	}
	if !foundCycleEntry {
		t.Fatalf("expected %q entry to be created when cycle exists", memTitleCyclesGuard)
	}

	// 4. Remove the cycle so the graph is clean again and verify existing cycle entry updates to clean status.
	g.Edges = g.Edges[:len(g.Edges)-1]
	g.EdgeCount = len(g.Edges)

	rep4, err := SyncGraphToMemory(g, nil, repoDir, wsID, store)
	if err != nil {
		t.Fatalf("clean SyncGraphToMemory: %v", err)
	}
	if rep4.Updated < 1 {
		t.Fatalf("expected Updated >= 1 when cycle resolved, got %+v", rep4)
	}

	stored4 := store.List(wsID, "")
	if len(stored4) != len(stored3) {
		t.Fatalf("expected entry count to stay %d with zero duplicates, got %d", len(stored3), len(stored4))
	}
	for _, e := range stored4 {
		if e.Title == memTitleCyclesGuard {
			if !strings.Contains(strings.ToLower(e.Content), "sauber") &&
				!strings.Contains(strings.ToLower(e.Content), "keine zirkulären") {
				t.Errorf("expected cycle entry to report clean status, got: %s", e.Content)
			}
		}
	}
}

func TestBenchmarkEngine_TempRepo(t *testing.T) {
	repoDir := createMemoryBenchTestRepo(t)

	rep, err := BenchmarkEngine(repoDir)
	if err != nil {
		t.Fatalf("BenchmarkEngine: %v", err)
	}

	if rep.TotalFiles == 0 || rep.TotalNodes == 0 || rep.TotalEdges == 0 {
		t.Fatalf("expected non-zero files/nodes/edges, got files=%d nodes=%d edges=%d",
			rep.TotalFiles, rep.TotalNodes, rep.TotalEdges)
	}

	switch rep.Grade {
	case "S", "A", "B", "C":
	default:
		t.Fatalf("unexpected Grade %q (want S/A/B/C)", rep.Grade)
	}

	if math.IsNaN(rep.SpeedupFactor) || math.IsInf(rep.SpeedupFactor, 0) || rep.SpeedupFactor <= 0 {
		t.Fatalf("invalid SpeedupFactor: %v", rep.SpeedupFactor)
	}
	if math.IsNaN(rep.CacheHitRate) || math.IsInf(rep.CacheHitRate, 0) || rep.CacheHitRate < 0 || rep.CacheHitRate > 100 {
		t.Fatalf("invalid CacheHitRate: %v", rep.CacheHitRate)
	}

	if rep.ColdBuildMs < 0 || rep.WarmBuildMs < 0 {
		t.Fatalf("negative build timings: cold=%d warm=%d", rep.ColdBuildMs, rep.WarmBuildMs)
	}
	if rep.IndexBuildUs < 0 || rep.BM25SearchUs < 0 || rep.GQLQueryUs < 0 || rep.ImpactBFSUs < 0 || rep.ContextPackUs < 0 {
		t.Fatalf("negative microsecond timings: idx=%d bm25=%d gql=%d impact=%d pack=%d",
			rep.IndexBuildUs, rep.BM25SearchUs, rep.GQLQueryUs, rep.ImpactBFSUs, rep.ContextPackUs)
	}
	if rep.SimilarityMs < 0 {
		t.Fatalf("negative SimilarityMs: %d", rep.SimilarityMs)
	}
	if rep.MemoryAllocKB == 0 {
		t.Fatalf("expected MemoryAllocKB > 0")
	}
	if strings.TrimSpace(rep.Summary) == "" {
		t.Fatalf("expected non-empty Summary")
	}

	// Ensure .zenit-graph/cache.json is intact and valid JSON, and a second benchmark achieves warm cache hits.
	cachePath := filepath.Join(repoDir, graphDirName, cacheFileName)
	rawBefore, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("expected cache file %s to exist after benchmark: %v", cachePath, err)
	}
	var parsedBefore parseCache
	if err := json.Unmarshal(rawBefore, &parsedBefore); err != nil || len(parsedBefore.Entries) == 0 {
		t.Fatalf("invalid cache JSON before second benchmark: err=%v entries=%d", err, len(parsedBefore.Entries))
	}

	rep2, err := BenchmarkEngine(repoDir)
	if err != nil {
		t.Fatalf("second BenchmarkEngine: %v", err)
	}
	if rep2.CacheHitRate < 90.0 {
		t.Fatalf("expected warm CacheHitRate >= 90%% on second run, got %.1f%%", rep2.CacheHitRate)
	}

	rawAfter, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("expected cache file to remain intact after second benchmark: %v", err)
	}
	var parsedAfter parseCache
	if err := json.Unmarshal(rawAfter, &parsedAfter); err != nil || len(parsedAfter.Entries) != len(parsedBefore.Entries) {
		t.Fatalf("cache corrupted by benchmark: before=%d after=%d err=%v",
			len(parsedBefore.Entries), len(parsedAfter.Entries), err)
	}
}

func TestBenchmarkEngine_ValidationAndHook(t *testing.T) {
	if _, err := BenchmarkEngine(""); err == nil {
		t.Fatalf("expected error for empty rootPath")
	}
	if _, err := BenchmarkEngine(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatalf("expected error for non-existent path")
	}

	filePath := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(filePath, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	if _, err := BenchmarkEngine(filePath); err == nil {
		t.Fatalf("expected error when rootPath is a regular file")
	}

	// Verify Grade thresholds.
	if got := computeBenchmarkGrade(50, 1500, 1200); got != "S" {
		t.Errorf("expected grade S, got %s", got)
	}
	if got := computeBenchmarkGrade(200, 4000, 3000); got != "A" {
		t.Errorf("expected grade A, got %s", got)
	}
	if got := computeBenchmarkGrade(600, 8000, 6000); got != "B" {
		t.Errorf("expected grade B, got %s", got)
	}
	if got := computeBenchmarkGrade(1200, 8000, 6000); got != "C" {
		t.Errorf("expected grade C, got %s", got)
	}

	// Verify optional benchmarkSimilarityHook integration.
	repoDir := createMemoryBenchTestRepo(t)
	hookCalled := false
	prevHook := benchmarkSimilarityHook
	benchmarkSimilarityHook = func(g *CodeGraphSummary, rootPath, targetFile string, limit int) int64 {
		hookCalled = true
		return 17
	}
	defer func() { benchmarkSimilarityHook = prevHook }()

	rep, err := BenchmarkEngine(repoDir)
	if err != nil {
		t.Fatalf("BenchmarkEngine with hook: %v", err)
	}
	if !hookCalled {
		t.Fatalf("expected benchmarkSimilarityHook to be called")
	}
	if rep.SimilarityMs != 17 {
		t.Fatalf("expected SimilarityMs=17 from hook, got %d", rep.SimilarityMs)
	}
}
