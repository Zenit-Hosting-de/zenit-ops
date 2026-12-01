package codegraph

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestSplitCodeTokens(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "camelCase",
			in:   "camelCase",
			want: []string{"camel", "case"},
		},
		{
			name: "PascalCase",
			in:   "PascalCaseIdentifier",
			want: []string{"pascal", "case", "identifier"},
		},
		{
			name: "acronym HTTPServerHandler",
			in:   "HTTPServerHandler",
			want: []string{"http", "server", "handler"},
		},
		{
			name: "snake_case",
			in:   "snake_case_name",
			want: []string{"snake", "case", "name"},
		},
		{
			name: "kebab-case api-studio",
			in:   "api-studio",
			want: []string{"api", "studio"},
		},
		{
			name: "path and route delimiters",
			in:   "internal/codegraph/index.go:BuildIndex",
			want: []string{"internal", "codegraph", "index", "go", "build", "index"},
		},
		{
			name: "empty string",
			in:   "",
			want: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitCodeTokens(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitCodeTokens(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestGraphIndex_SearchLookupAndShortestPath(t *testing.T) {
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{
				ID:        "internal/auth/token_service.go",
				Label:     "token_service.go",
				Kind:      "file",
				Language:  "go",
				File:      "internal/auth/token_service.go",
				Subsystem: "internal/auth",
				Degree:    6,
				PageRank:  0.32,
				Symbols:   []string{"ValidateAuthToken", "IssueToken"},
				SymbolDefs: []SymbolDef{
					{
						Name:      "ValidateAuthToken",
						Kind:      "func",
						File:      "internal/auth/token_service.go",
						Line:      42,
						Exported:  true,
						Signature: "func ValidateAuthToken(raw string) (*Claims, error)",
					},
				},
			},
			{
				ID:        "internal/misc/noise_validator.go",
				Label:     "noise_validator.go",
				Kind:      "file",
				Language:  "go",
				File:      "internal/misc/noise_validator.go",
				Subsystem: "internal/misc",
				Degree:    1,
				PageRank:  0.04,
				Symbols:   []string{"checkValidateHelper", "parseAuthConfig", "randomTokenNote"},
			},
			{
				ID:        "internal/api/auth_handler.go",
				Label:     "auth_handler.go",
				Kind:      "file",
				Language:  "go",
				File:      "internal/api/auth_handler.go",
				Subsystem: "internal/api",
				Degree:    4,
				PageRank:  0.18,
				Symbols:   []string{"HandleLogin"},
			},
			{
				ID:        "internal/crypto/jwt.go",
				Label:     "jwt.go",
				Kind:      "file",
				Language:  "go",
				File:      "internal/crypto/jwt.go",
				Subsystem: "internal/crypto",
				Degree:    3,
				PageRank:  0.22,
				Symbols:   []string{"VerifyJWT"},
			},
			{
				ID:        "internal/auth/token_service_test.go",
				Label:     "token_service_test.go",
				Kind:      "file",
				Language:  "go",
				File:      "internal/auth/token_service_test.go",
				Subsystem: "internal/auth",
				Degree:    1,
				PageRank:  0.03,
				Symbols:   []string{"TestValidateAuthToken"},
			},
			{
				ID:        "web/src/auth/login.spec.ts",
				Label:     "login.spec.ts",
				Kind:      "file",
				Language:  "typescript",
				File:      "web/src/auth/login.spec.ts",
				Subsystem: "web/src",
				Degree:    1,
				PageRank:  0.02,
			},
			{
				ID:        "route:POST /api/login",
				Label:     "POST /api/login",
				Kind:      "route",
				Language:  "go",
				File:      "internal/api/auth_handler.go",
				Subsystem: "internal/api",
				Degree:    2,
				PageRank:  0.19,
			},
		},
		Edges: []GraphEdge{
			{From: "internal/api/auth_handler.go", To: "internal/auth/token_service.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "internal/auth/token_service.go", To: "internal/crypto/jwt.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "internal/auth/token_service.go", To: "route:POST /api/login", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "internal/auth/token_service_test.go", To: "internal/auth/token_service.go", Relation: "TESTS", Confidence: "EXTRACTED"},
			{From: "web/src/auth/login.spec.ts", To: "internal/auth/token_service.go", Relation: "REFERENCES", Confidence: "INFERRED"},
		},
	}

	idx := BuildIndex(g)

	// Basic O(1) lookups
	if n, ok := idx.Node("internal/auth/token_service.go"); !ok || n.Label != "token_service.go" {
		t.Fatalf("expected to find token_service.go node, got ok=%v node=%+v", ok, n)
	}
	if _, ok := idx.Node("non-existent"); ok {
		t.Fatal("expected non-existent node lookup to return false")
	}
	if got := idx.Incoming("non-existent"); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil Incoming slice, got %#v", got)
	}
	if got := idx.Outgoing("non-existent"); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil Outgoing slice, got %#v", got)
	}

	// Neighbors sorted by PageRank desc
	neighbors := idx.Neighbors("internal/auth/token_service.go")
	if len(neighbors) != 5 {
		t.Fatalf("expected 5 neighbors, got %d", len(neighbors))
	}
	if neighbors[0].ID != "internal/crypto/jwt.go" {
		t.Fatalf("expected highest PageRank neighbor jwt.go first, got %s", neighbors[0].ID)
	}

	// SearchBM25: exact camelCase symbol match ranks decisively above noisy substring file
	hits := idx.SearchBM25("ValidateAuthToken", 5)
	if len(hits) < 2 {
		t.Fatalf("expected at least 2 BM25 hits, got %d", len(hits))
	}
	if hits[0].Node.ID != "internal/auth/token_service.go" {
		t.Fatalf("expected token_service.go ranked #1 for ValidateAuthToken, got %s (score %.4f)", hits[0].Node.ID, hits[0].Score)
	}
	for i := 1; i < len(hits); i++ {
		if hits[i].Node.ID == "internal/misc/noise_validator.go" && hits[0].Score <= hits[i].Score {
			t.Fatalf("expected exact symbol match score (%.4f) > noisy match score (%.4f)", hits[0].Score, hits[i].Score)
		}
	}

	// Empty query returns top PageRank nodes
	topHits := idx.SearchBM25("   ", 3)
	if len(topHits) != 3 {
		t.Fatalf("expected 3 top nodes for empty query, got %d", len(topHits))
	}
	if topHits[0].Node.ID != "internal/auth/token_service.go" {
		t.Fatalf("expected highest PageRank node first on empty query, got %s", topHits[0].Node.ID)
	}

	// LookupSymbol: verify exact match, owners, callers, callees, and tests
	sym := idx.LookupSymbol("validateauthtoken")
	if !sym.Found {
		t.Fatal("expected ValidateAuthToken to be found case-insensitively")
	}
	if len(sym.Matches) != 1 || sym.Matches[0].Line != 42 || sym.Matches[0].Kind != "func" {
		t.Fatalf("unexpected Matches: %+v", sym.Matches)
	}
	if len(sym.OwnerNodes) != 1 || sym.OwnerNodes[0].ID != "internal/auth/token_service.go" {
		t.Fatalf("unexpected OwnerNodes: %+v", sym.OwnerNodes)
	}
	if len(sym.Callers) != 1 || sym.Callers[0].ID != "internal/api/auth_handler.go" {
		t.Fatalf("unexpected Callers: %+v", sym.Callers)
	}
	if len(sym.Callees) != 2 {
		t.Fatalf("expected 2 Callees (jwt.go + route), got %+v", sym.Callees)
	}
	if len(sym.Tests) != 2 {
		t.Fatalf("expected 2 Tests (TESTS edge + spec.ts), got %+v", sym.Tests)
	}

	// LookupSymbol miss returns non-nil slices
	miss := idx.LookupSymbol("DoesNotExistSymbol")
	if miss.Found {
		t.Fatal("expected Found=false for missing symbol")
	}
	if miss.Matches == nil || miss.OwnerNodes == nil || miss.Callers == nil || miss.Callees == nil || miss.Tests == nil {
		t.Fatal("expected all slices in SymbolLookupResult to be non-nil")
	}

	// ShortestPath: directed multi-hop
	sp := idx.ShortestPath("internal/api/auth_handler.go", "internal/crypto/jwt.go")
	if !sp.Found || sp.Hops != 2 || len(sp.Nodes) != 3 || len(sp.Edges) != 2 {
		t.Fatalf("expected 2-hop directed path, got %+v", sp)
	}
	if sp.Nodes[0].ID != "internal/api/auth_handler.go" || sp.Nodes[1].ID != "internal/auth/token_service.go" || sp.Nodes[2].ID != "internal/crypto/jwt.go" {
		t.Fatalf("unexpected path node sequence: %+v", sp.Nodes)
	}

	// ShortestPath: undirected fallback (reverse direction)
	rev := idx.ShortestPath("internal/crypto/jwt.go", "internal/api/auth_handler.go")
	if !rev.Found || rev.Hops != 2 {
		t.Fatalf("expected undirected fallback path of 2 hops, got %+v", rev)
	}

	// ShortestPath: self
	self := idx.ShortestPath("jwt.go", "jwt.go")
	if !self.Found || self.Hops != 0 || len(self.Nodes) != 1 {
		t.Fatalf("expected 0-hop self path, got %+v", self)
	}
}

func TestComputePageRank(t *testing.T) {
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "hub.go", Label: "hub.go", Kind: "file", Subsystem: "core"},
			{ID: "a.go", Label: "a.go", Kind: "file", Subsystem: "api"},
			{ID: "b.go", Label: "b.go", Kind: "file", Subsystem: "api"},
			{ID: "c.go", Label: "c.go", Kind: "file", Subsystem: "api"},
			{ID: "d.go", Label: "d.go", Kind: "file", Subsystem: "worker"},
			{ID: "readme.md", Label: "README.md", Kind: "doc", Subsystem: "docs"},
		},
		GodNodes: []GraphNode{
			{ID: "hub.go", Label: "hub.go", Kind: "file", Subsystem: "core"},
		},
		Edges: []GraphEdge{
			{From: "a.go", To: "hub.go", Relation: "IMPORTS"},
			{From: "b.go", To: "hub.go", Relation: "CALLS"},
			{From: "c.go", To: "hub.go", Relation: "INJECTS"},
			{From: "d.go", To: "hub.go", Relation: "USES_TYPE"},
			{From: "a.go", To: "b.go", Relation: "CALLS"},
			// Non-dependency edges should be ignored by PageRank
			{From: "readme.md", To: "d.go", Relation: "DOCUMENTS"},
		},
	}

	ComputePageRank(g, 0, 0) // defaults: 20 iterations, damping 0.85

	prByID := make(map[string]float64, len(g.Nodes))
	sum := 0.0
	for _, n := range g.Nodes {
		if n.PageRank <= 0 {
			t.Fatalf("expected positive PageRank for %s, got %f", n.ID, n.PageRank)
		}
		prByID[n.ID] = n.PageRank
		sum += n.PageRank
	}

	if math.Abs(sum-1.0) > 1e-4 {
		t.Fatalf("expected PageRank sum ≈ 1.0, got %.6f", sum)
	}

	hubPR := prByID["hub.go"]
	for id, pr := range prByID {
		if id != "hub.go" && pr >= hubPR {
			t.Fatalf("expected hub.go (%.6f) to have strictly highest PageRank, but %s has %.6f", hubPR, id, pr)
		}
	}

	if g.GodNodes[0].PageRank != hubPR {
		t.Fatalf("expected GodNodes[0].PageRank=%.6f to match hub.go=%.6f", g.GodNodes[0].PageRank, hubPR)
	}
}

func TestDetectCycles_TarjanSCC(t *testing.T) {
	// 1. Cyclic graph with 3-node cycle A->B->C->A and 2-node same-subsystem cycle X<->Y,
	// plus ignored non-structural cycles via TESTS and DOCUMENTS.
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "a.go", Subsystem: "subA"},
			{ID: "b.go", Subsystem: "subB"},
			{ID: "c.go", Subsystem: "subC"},
			{ID: "x.go", Subsystem: "subX"},
			{ID: "y.go", Subsystem: "subX"},
			{ID: "dag1.go", Subsystem: "dag"},
			{ID: "dag2.go", Subsystem: "dag"},
			{ID: "dag_test.go", Subsystem: "dag"},
			{ID: "doc.md", Subsystem: "docs"},
		},
		Edges: []GraphEdge{
			// 3-node cycle A -> B -> C -> A
			{From: "a.go", To: "b.go", Relation: "IMPORTS"},
			{From: "b.go", To: "c.go", Relation: "CALLS"},
			{From: "c.go", To: "a.go", Relation: "USES_TYPE"},
			// 2-node same-subsystem cycle X <-> Y
			{From: "x.go", To: "y.go", Relation: "INJECTS"},
			{From: "y.go", To: "x.go", Relation: "REFERENCES"},
			// Acyclic DAG + non-structural back-edges (must NOT be reported as cycle)
			{From: "dag1.go", To: "dag2.go", Relation: "IMPORTS"},
			{From: "dag2.go", To: "dag_test.go", Relation: "CALLS"},
			{From: "dag_test.go", To: "dag1.go", Relation: "TESTS"},
			{From: "dag2.go", To: "doc.md", Relation: "REFERENCES"},
			{From: "doc.md", To: "dag2.go", Relation: "DOCUMENTS"},
		},
	}

	cycles := DetectCycles(g)
	if len(cycles) != 2 {
		t.Fatalf("expected exactly 2 cycles, got %d: %+v", len(cycles), cycles)
	}

	// Largest cycle first
	if cycles[0].Length != 3 || cycles[0].Severity != "high" || cycles[0].ID != "cycle-1" {
		t.Fatalf("unexpected first cycle: %+v", cycles[0])
	}
	if !reflect.DeepEqual(cycles[0].Nodes, []string{"a.go", "b.go", "c.go"}) {
		t.Fatalf("expected sorted cycle nodes [a.go b.go c.go], got %v", cycles[0].Nodes)
	}
	if !strings.Contains(cycles[0].Summary, "zirkuläre Abhängigkeit") && !strings.Contains(cycles[0].Summary, "Zirkuläre Abhängigkeit") {
		t.Fatalf("expected German cycle summary, got %q", cycles[0].Summary)
	}

	// Second cycle: 2 nodes within same subsystem -> medium
	if cycles[1].Length != 2 || cycles[1].Severity != "medium" || cycles[1].ID != "cycle-2" {
		t.Fatalf("unexpected second cycle: %+v", cycles[1])
	}
	if !reflect.DeepEqual(cycles[1].Nodes, []string{"x.go", "y.go"}) {
		t.Fatalf("expected sorted cycle nodes [x.go y.go], got %v", cycles[1].Nodes)
	}

	// Pure DAG produces empty non-nil slice
	dag := &CodeGraphSummary{
		Nodes: []GraphNode{{ID: "n1"}, {ID: "n2"}, {ID: "n3"}},
		Edges: []GraphEdge{
			{From: "n1", To: "n2", Relation: "IMPORTS"},
			{From: "n2", To: "n3", Relation: "CALLS"},
		},
	}
	dagCycles := DetectCycles(dag)
	if dagCycles == nil || len(dagCycles) != 0 {
		t.Fatalf("expected empty non-nil cycles for DAG, got %#v", dagCycles)
	}
}

func TestComputeSubsystemMetrics(t *testing.T) {
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "api/h1.go", Subsystem: "api", PageRank: 0.10, Degree: 2},
			{ID: "api/h2.go", Subsystem: "api", PageRank: 0.20, Degree: 3},
			{ID: "api/h3.go", Subsystem: "api", PageRank: 0.05, Degree: 1},
			{ID: "core/svc.go", Subsystem: "core", PageRank: 0.45, Degree: 5},
			{ID: "core/repo.go", Subsystem: "core", PageRank: 0.20, Degree: 2},
			{ID: "isolated/x.go", Subsystem: "isolated", PageRank: 0.0, Degree: 0},
		},
		Edges: []GraphEdge{
			// api internal: 1
			{From: "api/h1.go", To: "api/h2.go", Relation: "CALLS"},
			// api -> core: 2 (api Ce=2, core Ca=2)
			{From: "api/h1.go", To: "core/svc.go", Relation: "IMPORTS"},
			{From: "api/h2.go", To: "core/svc.go", Relation: "CALLS"},
			// core -> api: 1 (core Ce=1, api Ca=1)
			{From: "core/repo.go", To: "api/h3.go", Relation: "REFERENCES"},
			// core internal: 1
			{From: "core/svc.go", To: "core/repo.go", Relation: "CALLS"},
			// CO_CHANGES_WITH must be ignored
			{From: "isolated/x.go", To: "core/svc.go", Relation: "CO_CHANGES_WITH"},
		},
	}

	metrics := ComputeSubsystemMetrics(g)
	if len(metrics) != 3 {
		t.Fatalf("expected 3 subsystem metrics, got %d", len(metrics))
	}

	// Sorted by NodeCount desc: api (3), core (2), isolated (1)
	if metrics[0].Name != "api" || metrics[1].Name != "core" || metrics[2].Name != "isolated" {
		t.Fatalf("unexpected sort order: %+v", metrics)
	}

	// api: NodeCount=3, Internal=1, Ca=1, Ce=2
	// Instability = 2 / (1+2) = 0.6667, Cohesion = 1 / (1+1+2) = 0.25
	api := metrics[0]
	if api.InternalEdges != 1 || api.AfferentCoupling != 1 || api.EfferentCoupling != 2 {
		t.Fatalf("unexpected api coupling counts: %+v", api)
	}
	if math.Abs(api.Instability-0.6667) > 1e-4 {
		t.Fatalf("expected api Instability ≈ 0.6667, got %.4f", api.Instability)
	}
	if math.Abs(api.Cohesion-0.25) > 1e-4 {
		t.Fatalf("expected api Cohesion = 0.25, got %.4f", api.Cohesion)
	}
	if api.TopHub != "api/h2.go" {
		t.Fatalf("expected api TopHub = api/h2.go, got %s", api.TopHub)
	}

	// core: NodeCount=2, Internal=1, Ca=2, Ce=1
	// Instability = 1 / 3 = 0.3333, Cohesion = 1 / 4 = 0.25
	core := metrics[1]
	if core.InternalEdges != 1 || core.AfferentCoupling != 2 || core.EfferentCoupling != 1 {
		t.Fatalf("unexpected core coupling counts: %+v", core)
	}
	if math.Abs(core.Instability-0.3333) > 1e-4 {
		t.Fatalf("expected core Instability ≈ 0.3333, got %.4f", core.Instability)
	}
	if math.Abs(core.Cohesion-0.25) > 1e-4 {
		t.Fatalf("expected core Cohesion = 0.25, got %.4f", core.Cohesion)
	}
	if core.TopHub != "core/svc.go" {
		t.Fatalf("expected core TopHub = core/svc.go, got %s", core.TopHub)
	}
	if math.Abs(core.AvgPageRank-0.325) > 1e-6 {
		t.Fatalf("expected core AvgPageRank = 0.325, got %.6f", core.AvgPageRank)
	}

	// isolated: no NaN
	iso := metrics[2]
	if iso.Instability != 0 || iso.Cohesion != 0 || math.IsNaN(iso.Instability) || math.IsNaN(iso.Cohesion) {
		t.Fatalf("expected 0 instability/cohesion for isolated subsystem, got %+v", iso)
	}
}

func TestDetectOrphans(t *testing.T) {
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "pkg:internal/util", Kind: "package", Subsystem: "internal/util"},
			{ID: "internal/util/unused_helper.go", File: "internal/util/unused_helper.go", Kind: "file", Language: "go", Subsystem: "internal/util"},
			{ID: "internal/util/used_helper.go", File: "internal/util/used_helper.go", Kind: "file", Language: "go", Subsystem: "internal/util"},
			{ID: "cmd/app/main.go", File: "cmd/app/main.go", Kind: "file", Language: "go", Subsystem: "cmd/app"},
			{ID: "internal/util/unused_helper_test.go", File: "internal/util/unused_helper_test.go", Kind: "file", Language: "go", Subsystem: "internal/util"},
			{ID: "web/src/index.ts", File: "web/src/index.ts", Kind: "file", Language: "typescript", Subsystem: "web/src"},
			{ID: "web/src/app.routes.ts", File: "web/src/app.routes.ts", Kind: "file", Language: "typescript", Subsystem: "web/src"},
			{ID: "web/vite.config.ts", File: "web/vite.config.ts", Kind: "file", Language: "typescript", Subsystem: "web"},
			{ID: "web/src/foo.spec.ts", File: "web/src/foo.spec.ts", Kind: "file", Language: "typescript", Subsystem: "web/src"},
			{ID: "Dockerfile", File: "Dockerfile", Kind: "file", Subsystem: "root"},
			{ID: "Makefile", File: "Makefile", Kind: "file", Subsystem: "root"},
			{ID: "docs/README.md", File: "docs/README.md", Kind: "doc", Subsystem: "docs"},
		},
		Edges: []GraphEdge{
			// pkg DEFINES does NOT rescue unused_helper.go from being an orphan
			{From: "pkg:internal/util", To: "internal/util/unused_helper.go", Relation: "DEFINES"},
			{From: "pkg:internal/util", To: "internal/util/used_helper.go", Relation: "DEFINES"},
			// used_helper.go is imported by main.go -> NOT an orphan
			{From: "cmd/app/main.go", To: "internal/util/used_helper.go", Relation: "IMPORTS"},
		},
	}

	orphans := DetectOrphans(g)
	if len(orphans) != 1 {
		t.Fatalf("expected exactly 1 orphan (unused_helper.go), got %d: %+v", len(orphans), orphans)
	}
	if orphans[0].NodeID != "internal/util/unused_helper.go" {
		t.Fatalf("expected orphan internal/util/unused_helper.go, got %s", orphans[0].NodeID)
	}
	if orphans[0].Reason == "" {
		t.Fatal("expected non-empty orphan reason")
	}

	// Verify cap at 30
	many := &CodeGraphSummary{}
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("internal/dead/file_%02d.go", i)
		many.Nodes = append(many.Nodes, GraphNode{ID: id, File: id, Kind: "file", Language: "go", Subsystem: "internal/dead"})
	}
	capped := DetectOrphans(many)
	if len(capped) != 30 {
		t.Fatalf("expected orphans capped at 30, got %d", len(capped))
	}
}

func TestAnalyzeArchitecture_CleanDAGVsProblematicGraph(t *testing.T) {
	// 1. Clean DAG with test coverage -> Grade A
	clean := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "cmd/main.go", File: "cmd/main.go", Label: "main.go", Kind: "file", Subsystem: "cmd"},
			{ID: "internal/api/server.go", File: "internal/api/server.go", Label: "server.go", Kind: "file", Subsystem: "internal/api"},
			{ID: "internal/core/service.go", File: "internal/core/service.go", Label: "service.go", Kind: "file", Subsystem: "internal/core"},
			{ID: "internal/api/server_test.go", File: "internal/api/server_test.go", Label: "server_test.go", Kind: "file", Subsystem: "internal/api"},
			{ID: "internal/core/service_test.go", File: "internal/core/service_test.go", Label: "service_test.go", Kind: "file", Subsystem: "internal/core"},
			{ID: "README.md", File: "README.md", Label: "README.md", Kind: "doc", Subsystem: "docs"},
		},
		Edges: []GraphEdge{
			{From: "cmd/main.go", To: "internal/api/server.go", Relation: "IMPORTS"},
			{From: "internal/api/server.go", To: "internal/core/service.go", Relation: "CALLS"},
			{From: "internal/api/server_test.go", To: "internal/api/server.go", Relation: "TESTS"},
			{From: "internal/core/service_test.go", To: "internal/core/service.go", Relation: "TESTS"},
		},
	}

	cleanRes := AnalyzeArchitecture(clean, nil, nil)
	if cleanRes == nil {
		t.Fatal("expected non-nil GraphAnalytics")
	}
	if cleanRes.HealthGrade != "A" || cleanRes.HealthScore < 90 {
		t.Fatalf("expected Grade A (>=90) for clean DAG, got grade=%s score=%d findings=%+v",
			cleanRes.HealthGrade, cleanRes.HealthScore, cleanRes.Findings)
	}
	if cleanRes.CycleCount != 0 || len(cleanRes.Cycles) != 0 {
		t.Fatalf("expected 0 cycles for clean DAG, got %d", cleanRes.CycleCount)
	}
	if cleanRes.TestCoverageHint < 60 {
		t.Fatalf("expected high TestCoverageHint for tested DAG, got %.1f", cleanRes.TestCoverageHint)
	}
	for _, n := range cleanRes.TopPageRank {
		if n.Kind == "doc" {
			t.Fatalf("TopPageRank must exclude doc nodes, found %s", n.ID)
		}
	}
	if cleanRes.Hotspots == nil || cleanRes.CoChanges == nil || cleanRes.Findings == nil || cleanRes.Orphans == nil {
		t.Fatal("expected all GraphAnalytics slices to be non-nil")
	}

	// 2. Problematic graph: 2 high cycles + 2 critical hotspots + extreme god node -> much lower score & concrete findings
	bad := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "a.go", File: "a.go", Label: "a.go", Kind: "file", Subsystem: "subA", Degree: 55},
			{ID: "b.go", File: "b.go", Label: "b.go", Kind: "file", Subsystem: "subB", Degree: 5},
			{ID: "c.go", File: "c.go", Label: "c.go", Kind: "file", Subsystem: "subC", Degree: 5},
			{ID: "d.go", File: "d.go", Label: "d.go", Kind: "file", Subsystem: "subD", Degree: 4},
			{ID: "e.go", File: "e.go", Label: "e.go", Kind: "file", Subsystem: "subE", Degree: 4},
		},
		Edges: []GraphEdge{
			// High cycle 1 (3 nodes)
			{From: "a.go", To: "b.go", Relation: "IMPORTS"},
			{From: "b.go", To: "c.go", Relation: "CALLS"},
			{From: "c.go", To: "a.go", Relation: "IMPORTS"},
			// High cycle 2 (2 nodes across subsystems)
			{From: "d.go", To: "e.go", Relation: "IMPORTS"},
			{From: "e.go", To: "d.go", Relation: "IMPORTS"},
		},
	}

	hotspots := []GitHotspot{
		{NodeID: "a.go", File: "a.go", Subsystem: "subA", CommitCount: 45, AuthorCount: 4, Degree: 55, HotspotScore: 95.0, RiskLevel: "critical"},
		{NodeID: "b.go", File: "b.go", Subsystem: "subB", CommitCount: 30, AuthorCount: 3, Degree: 12, HotspotScore: 84.0, RiskLevel: "critical"},
	}

	badRes := AnalyzeArchitecture(bad, hotspots, nil)
	if badRes.HealthScore >= cleanRes.HealthScore {
		t.Fatalf("expected problematic graph score (%d) < clean DAG score (%d)", badRes.HealthScore, cleanRes.HealthScore)
	}
	if badRes.HealthGrade == "A" {
		t.Fatalf("expected problematic graph grade below A, got %s (score=%d)", badRes.HealthGrade, badRes.HealthScore)
	}
	if badRes.CycleCount != 2 {
		t.Fatalf("expected 2 detected cycles, got %d", badRes.CycleCount)
	}

	categories := make(map[string]bool)
	for _, f := range badRes.Findings {
		categories[f.Category] = true
	}
	for _, wantCat := range []string{"cycle", "hotspot", "god_node"} {
		if !categories[wantCat] {
			t.Fatalf("expected finding category %q in findings: %+v", wantCat, badRes.Findings)
		}
	}

	// Nil graph safety
	nilRes := AnalyzeArchitecture(nil, nil, nil)
	if nilRes == nil || nilRes.Cycles == nil || nilRes.Subsystems == nil || nilRes.Orphans == nil || nilRes.Findings == nil || nilRes.TopPageRank == nil {
		t.Fatal("expected nil-safe GraphAnalytics with non-nil slices")
	}
}
