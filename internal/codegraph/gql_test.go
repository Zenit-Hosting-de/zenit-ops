package codegraph

import (
	"strings"
	"testing"
)

func buildGQLTestFixture() *CodeGraphSummary {
	g := &CodeGraphSummary{
		RootPath: "/repo",
		Nodes: []GraphNode{
			{
				ID:          "internal/server/handler.go",
				Label:       "handler.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/server/handler.go",
				Subsystem:   "internal/server",
				InDegree:    2,
				OutDegree:   4,
				Degree:      6,
				PageRank:    0.24,
				CommitCount: 12,
				Complexity:  42,
				Symbols:     []string{"HandleUsers", "RegisterRoutes"},
				SymbolDefs: []SymbolDef{
					{Name: "HandleUsers", Kind: "method", Receiver: "Server", File: "internal/server/handler.go", Line: 25, Exported: true},
				},
			},
			{
				ID:          "internal/auth/service.go",
				Label:       "service.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/auth/service.go",
				Subsystem:   "internal/auth",
				InDegree:    3,
				OutDegree:   2,
				Degree:      5,
				PageRank:    0.31,
				CommitCount: 8,
				Complexity:  18,
				Symbols:     []string{"VerifyToken", "AuthService"},
			},
			{
				ID:          "internal/auth/service_test.go",
				Label:       "service_test.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/auth/service_test.go",
				Subsystem:   "internal/auth",
				InDegree:    0,
				OutDegree:   1,
				Degree:      1,
				PageRank:    0.04,
				CommitCount: 4,
				Complexity:  6,
				Symbols:     []string{"TestVerifyToken"},
			},
			{
				ID:          "internal/billing/invoice.go",
				Label:       "invoice.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/billing/invoice.go",
				Subsystem:   "internal/billing",
				InDegree:    1,
				OutDegree:   1,
				Degree:      2,
				PageRank:    0.11,
				CommitCount: 5,
				Complexity:  40,
				Symbols:     []string{"GenerateInvoice"},
			},
			{
				ID:          "internal/billing/ledger.go",
				Label:       "ledger.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/billing/ledger.go",
				Subsystem:   "internal/billing",
				InDegree:    1,
				OutDegree:   1,
				Degree:      2,
				PageRank:    0.10,
				CommitCount: 2,
				Complexity:  15,
				Symbols:     []string{"RecordEntry"},
			},
			{
				ID:          "internal/legacy/unused.go",
				Label:       "unused.go",
				Kind:        "file",
				Language:    "go",
				File:        "internal/legacy/unused.go",
				Subsystem:   "internal/legacy",
				InDegree:    0,
				OutDegree:   0,
				Degree:      0,
				PageRank:    0.02,
				CommitCount: 1,
				Complexity:  5,
				Symbols:     []string{"LegacyHelper"},
			},
			{
				ID:          "web/src/app/users.component.ts",
				Label:       "users.component.ts",
				Kind:        "file",
				Language:    "typescript",
				File:        "web/src/app/users.component.ts",
				Subsystem:   "web/src/app",
				InDegree:    0,
				OutDegree:   2,
				Degree:      2,
				PageRank:    0.08,
				CommitCount: 6,
				Complexity:  22,
				Symbols:     []string{"UsersComponent"},
			},
			{
				ID:        "route:GET /api/users",
				Label:     "GET /api/users",
				Kind:      "route",
				Language:  "go",
				File:      "internal/server/handler.go",
				Subsystem: "internal/server",
				InDegree:  2,
				OutDegree: 0,
				Degree:    2,
				PageRank:  0.09,
			},
			{
				ID:        "route:DELETE /api/legacy",
				Label:     "DELETE /api/legacy",
				Kind:      "route",
				Language:  "go",
				File:      "internal/server/handler.go",
				Subsystem: "internal/server",
				InDegree:  1,
				OutDegree: 0,
				Degree:    1,
				PageRank:  0.03,
			},
			{
				ID:        "docs/ARCH.md",
				Label:     "ARCH.md",
				Kind:      "doc",
				Language:  "markdown",
				File:      "docs/ARCH.md",
				Subsystem: "docs",
				InDegree:  0,
				OutDegree: 1,
				Degree:    1,
				PageRank:  0.01,
			},
		},
		Edges: []GraphEdge{
			{From: "internal/server/handler.go", To: "internal/auth/service.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "internal/server/handler.go", To: "internal/auth/service.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "internal/server/handler.go", To: "route:GET /api/users", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "internal/server/handler.go", To: "route:DELETE /api/legacy", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "web/src/app/users.component.ts", To: "route:GET /api/users", Relation: "CALLS", Confidence: "INFERRED"},
			{From: "web/src/app/users.component.ts", To: "internal/auth/service.go", Relation: "INJECTS", Confidence: "INFERRED"},
			{From: "internal/auth/service_test.go", To: "internal/auth/service.go", Relation: "TESTS", Confidence: "EXTRACTED"},
			// Circular dependency between billing/invoice.go <-> billing/ledger.go via IMPORTS
			{From: "internal/billing/invoice.go", To: "internal/billing/ledger.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "internal/billing/ledger.go", To: "internal/billing/invoice.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			// Co-change edge
			{From: "internal/server/handler.go", To: "internal/auth/service.go", Relation: "CO_CHANGES_WITH", Confidence: "INFERRED"},
			{From: "docs/ARCH.md", To: "internal/server/handler.go", Relation: "DOCUMENTS", Confidence: "INFERRED"},
		},
		Analytics: &GraphAnalytics{
			Hotspots: []GitHotspot{
				{NodeID: "internal/server/handler.go", File: "internal/server/handler.go", RiskLevel: "critical", CommitCount: 12, Degree: 6},
				{NodeID: "internal/auth/service.go", File: "internal/auth/service.go", RiskLevel: "high", CommitCount: 8, Degree: 5},
				{NodeID: "internal/billing/invoice.go", File: "internal/billing/invoice.go", RiskLevel: "medium", CommitCount: 5, Degree: 2},
			},
			CoChanges: []CoChangePair{
				{FileA: "internal/server/handler.go", FileB: "web/src/app/users.component.ts", CoCommits: 4, Confidence: 0.8},
			},
		},
	}
	return g
}

func gqlNodeIDSet(nodes []GraphNode) map[string]bool {
	m := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		m[n.ID] = true
	}
	return m
}

func TestDefaultGQLPresets(t *testing.T) {
	presets := DefaultGQLPresets()
	if len(presets) != 8 {
		t.Fatalf("expected 8 presets, got %d", len(presets))
	}

	expectedIDs := []string{
		"untested-hotspots",
		"unused-routes",
		"complex-files",
		"top-pagerank",
		"cycle-nodes",
		"churn-hotspots",
		"orphans",
		"api-callers",
	}

	g := buildGQLTestFixture()
	idx := BuildIndex(g)

	for i, expID := range expectedIDs {
		p := presets[i]
		if p.ID != expID {
			t.Errorf("preset[%d].ID = %q, want %q", i, p.ID, expID)
		}
		if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Query) == "" ||
			strings.TrimSpace(p.Description) == "" || strings.TrimSpace(p.Category) == "" {
			t.Errorf("preset %q has empty metadata: %+v", p.ID, p)
		}

		res := ExecuteGQL(g, idx, p.Query)
		if res.Error != "" {
			t.Errorf("preset %q (%q) returned error: %s", p.ID, p.Query, res.Error)
		}
		if res.Nodes == nil || res.Edges == nil || res.ParsedTerms == nil {
			t.Errorf("preset %q returned nil slice(s)", p.ID)
		}
		if res.Summary == "" {
			t.Errorf("preset %q returned empty summary", p.ID)
		}
		if res.DurationUs < 0 {
			t.Errorf("preset %q returned negative durationUs: %d", p.ID, res.DurationUs)
		}
	}
}

func TestExecuteGQLFilters(t *testing.T) {
	g := buildGQLTestFixture()
	idx := BuildIndex(g)

	t.Run("kind filter", func(t *testing.T) {
		res := ExecuteGQL(g, idx, "kind:route")
		if res.Error != "" {
			t.Fatalf("unexpected error: %s", res.Error)
		}
		if res.TotalMatch != 2 || len(res.Nodes) != 2 {
			t.Fatalf("expected 2 routes, got total=%d nodes=%d", res.TotalMatch, len(res.Nodes))
		}
	})

	t.Run("language and lang alias", func(t *testing.T) {
		res1 := ExecuteGQL(g, idx, "language:typescript")
		res2 := ExecuteGQL(g, idx, "lang:typescript")
		if res1.TotalMatch != 1 || res2.TotalMatch != 1 {
			t.Fatalf("expected 1 typescript node, got %d / %d", res1.TotalMatch, res2.TotalMatch)
		}
		if res1.Nodes[0].ID != "web/src/app/users.component.ts" {
			t.Fatalf("unexpected node: %s", res1.Nodes[0].ID)
		}
	})

	t.Run("subsystem quoted and glob", func(t *testing.T) {
		resQuoted := ExecuteGQL(g, idx, `subsystem:"internal/server" kind:file`)
		if resQuoted.Error != "" {
			t.Fatalf("unexpected error: %s", resQuoted.Error)
		}
		if resQuoted.TotalMatch != 1 || resQuoted.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("unexpected quoted subsystem result: %+v", resQuoted.Nodes)
		}

		resGlob := ExecuteGQL(g, idx, "sub:internal/* kind:file")
		if resGlob.TotalMatch != 6 {
			t.Fatalf("expected 6 internal/* files, got %d", resGlob.TotalMatch)
		}
	})

	t.Run("numeric filters degree complexity commits pagerank", func(t *testing.T) {
		resDeg := ExecuteGQL(g, idx, "degree:>4")
		ids := gqlNodeIDSet(resDeg.Nodes)
		if !ids["internal/server/handler.go"] || !ids["internal/auth/service.go"] || len(ids) != 2 {
			t.Fatalf("degree:>4 mismatch: %v", ids)
		}

		resComp := ExecuteGQL(g, idx, "complexity:>35 sort:complexity")
		if len(resComp.Nodes) != 2 || resComp.Nodes[0].ID != "internal/server/handler.go" || resComp.Nodes[1].ID != "internal/billing/invoice.go" {
			t.Fatalf("complexity:>35 mismatch: %+v", resComp.Nodes)
		}

		resChurn := ExecuteGQL(g, idx, "commits:>=8 sort:churn")
		if len(resChurn.Nodes) != 2 || resChurn.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("commits:>=8 mismatch: %+v", resChurn.Nodes)
		}

		resPR := ExecuteGQL(g, idx, "pagerank:>0.25")
		if len(resPR.Nodes) != 1 || resPR.Nodes[0].ID != "internal/auth/service.go" {
			t.Fatalf("pagerank:>0.25 mismatch: %+v", resPR.Nodes)
		}

		resIn := ExecuteGQL(g, idx, "indegree:>=3")
		if len(resIn.Nodes) != 1 || resIn.Nodes[0].ID != "internal/auth/service.go" {
			t.Fatalf("indegree:>=3 mismatch: %+v", resIn.Nodes)
		}

		resOut := ExecuteGQL(g, idx, "outdegree:>=4")
		if len(resOut.Nodes) != 1 || resOut.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("outdegree:>=4 mismatch: %+v", resOut.Nodes)
		}
	})

	t.Run("relation existence has and !has", func(t *testing.T) {
		resUntested := ExecuteGQL(g, idx, "kind:file !has:TESTS degree:>4")
		if len(resUntested.Nodes) != 1 || resUntested.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("expected only handler.go as untested hotspot, got %+v", resUntested.Nodes)
		}

		resInjects := ExecuteGQL(g, idx, "has:INJECTS")
		ids := gqlNodeIDSet(resInjects.Nodes)
		if !ids["web/src/app/users.component.ts"] || !ids["internal/auth/service.go"] || len(ids) != 2 {
			t.Fatalf("has:INJECTS mismatch: %v", ids)
		}
	})

	t.Run("structural neighbor filters calls called_by imports imported_by co_changes_with", func(t *testing.T) {
		// !called_by:* on routes finds unused routes (ignoring ROUTES_TO!)
		resUnusedRoutes := ExecuteGQL(g, idx, "kind:route !called_by:*")
		if len(resUnusedRoutes.Nodes) != 1 || resUnusedRoutes.Nodes[0].ID != "route:DELETE /api/legacy" {
			t.Fatalf("expected only DELETE /api/legacy as unused route, got %+v", resUnusedRoutes.Nodes)
		}

		resCalledRoutes := ExecuteGQL(g, idx, "kind:route called_by:*")
		if len(resCalledRoutes.Nodes) != 1 || resCalledRoutes.Nodes[0].ID != "route:GET /api/users" {
			t.Fatalf("expected only GET /api/users as called route, got %+v", resCalledRoutes.Nodes)
		}

		resCalls := ExecuteGQL(g, idx, "calls:service.go")
		if len(resCalls.Nodes) != 1 || resCalls.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("calls:service.go mismatch: %+v", resCalls.Nodes)
		}

		resImports := ExecuteGQL(g, idx, "imports:ledger.go")
		if len(resImports.Nodes) != 1 || resImports.Nodes[0].ID != "internal/billing/invoice.go" {
			t.Fatalf("imports:ledger.go mismatch: %+v", resImports.Nodes)
		}

		resImportedBy := ExecuteGQL(g, idx, "imported_by:handler.go")
		if len(resImportedBy.Nodes) != 1 || resImportedBy.Nodes[0].ID != "internal/auth/service.go" {
			t.Fatalf("imported_by:handler.go mismatch: %+v", resImportedBy.Nodes)
		}

		resCoChange := ExecuteGQL(g, idx, "co_changes_with:handler.go")
		ccIDs := gqlNodeIDSet(resCoChange.Nodes)
		if !ccIDs["internal/auth/service.go"] || !ccIDs["web/src/app/users.component.ts"] {
			t.Fatalf("co_changes_with:handler.go mismatch: %v", ccIDs)
		}
	})

	t.Run("boolean intelligence flags cycle orphan test hotspot", func(t *testing.T) {
		resCycle := ExecuteGQL(g, idx, "cycle:true")
		cycIDs := gqlNodeIDSet(resCycle.Nodes)
		if !cycIDs["internal/billing/invoice.go"] || !cycIDs["internal/billing/ledger.go"] || len(cycIDs) != 2 {
			t.Fatalf("cycle:true mismatch: %v", cycIDs)
		}

		resOrphan := ExecuteGQL(g, idx, "orphan:true")
		orpIDs := gqlNodeIDSet(resOrphan.Nodes)
		if !orpIDs["internal/legacy/unused.go"] {
			t.Fatalf("expected internal/legacy/unused.go in orphan:true, got %v", orpIDs)
		}

		resTest := ExecuteGQL(g, idx, "test:true")
		if len(resTest.Nodes) != 1 || resTest.Nodes[0].ID != "internal/auth/service_test.go" {
			t.Fatalf("test:true mismatch: %+v", resTest.Nodes)
		}

		resHotspot := ExecuteGQL(g, idx, "hotspot:critical")
		if len(resHotspot.Nodes) != 1 || resHotspot.Nodes[0].ID != "internal/server/handler.go" {
			t.Fatalf("hotspot:critical mismatch: %+v", resHotspot.Nodes)
		}
	})

	t.Run("sort limit bare text and induced edges", func(t *testing.T) {
		resLim := ExecuteGQL(g, idx, "kind:file sort:name limit:2")
		if resLim.TotalMatch != 7 || len(resLim.Nodes) != 2 {
			t.Fatalf("expected TotalMatch=7, len(Nodes)=2, got total=%d len=%d", resLim.TotalMatch, len(resLim.Nodes))
		}
		if resLim.Nodes[0].Label != "handler.go" || resLim.Nodes[1].Label != "invoice.go" {
			t.Fatalf("sort:name order wrong: %s, %s", resLim.Nodes[0].Label, resLim.Nodes[1].Label)
		}

		resBare := ExecuteGQL(g, idx, "VerifyToken")
		if len(resBare.Nodes) != 2 {
			t.Fatalf("expected 2 nodes matching bare symbol 'VerifyToken', got %d", len(resBare.Nodes))
		}
		if len(resBare.Edges) == 0 {
			t.Fatalf("expected induced TESTS edge between service_test.go and service.go")
		}
	})

	t.Run("nil graph and syntax errors handled gracefully", func(t *testing.T) {
		resNil := ExecuteGQL(nil, nil, "kind:file")
		if resNil.Nodes == nil || resNil.Edges == nil || resNil.ParsedTerms == nil {
			t.Fatalf("nil graph must return non-nil slices")
		}

		resErrNum := ExecuteGQL(g, nil, "degree:>notanumber")
		if resErrNum.Error == "" || resErrNum.Nodes == nil || resErrNum.Edges == nil {
			t.Fatalf("expected error with non-nil slices for bad number, got %+v", resErrNum)
		}

		resErrQuote := ExecuteGQL(g, idx, `subsystem:"unclosed`)
		if resErrQuote.Error == "" {
			t.Fatalf("expected error for unclosed quote")
		}
	})
}

func TestTraceCallChains(t *testing.T) {
	g := &CodeGraphSummary{
		RootPath: "/repo",
		Nodes: []GraphNode{
			{
				ID:        "a.go",
				Label:     "a.go",
				Kind:      "file",
				Language:  "go",
				File:      "a.go",
				Subsystem: "app",
				PageRank:  0.20,
				Degree:    3,
				SymbolDefs: []SymbolDef{
					{Name: "StartEntry", Receiver: "App", Kind: "method", File: "a.go", Line: 10, Exported: true},
				},
			},
			{ID: "b.go", Label: "b.go", Kind: "file", Language: "go", File: "b.go", Subsystem: "app", PageRank: 0.25, Degree: 4},
			{ID: "c.go", Label: "c.go", Kind: "file", Language: "go", File: "c.go", Subsystem: "app", PageRank: 0.22, Degree: 3},
			{ID: "d.go", Label: "d.go", Kind: "file", Language: "go", File: "d.go", Subsystem: "db", PageRank: 0.30, Degree: 4, Symbols: []string{"SaveRecord"}},
			{ID: "e.go", Label: "e.go", Kind: "file", Language: "go", File: "e.go", Subsystem: "cache", PageRank: 0.15, Degree: 2},
			{ID: "isolated.go", Label: "isolated.go", Kind: "file", Language: "go", File: "isolated.go", Subsystem: "misc", PageRank: 0.05, Degree: 0},
			{ID: "x.go", Label: "x.go", Kind: "file", Language: "go", File: "x.go", Subsystem: "ui", PageRank: 0.10, Degree: 1},
			{ID: "y.go", Label: "y.go", Kind: "file", Language: "go", File: "y.go", Subsystem: "ui", PageRank: 0.10, Degree: 1},
			{ID: "shared.go", Label: "shared.go", Kind: "file", Language: "go", File: "shared.go", Subsystem: "core", PageRank: 0.18, Degree: 2},
		},
		Edges: []GraphEdge{
			// Path 1: a -> b -> d (2 hops)
			{From: "a.go", To: "b.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "b.go", To: "d.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			// Path 2: a -> c -> d (2 hops)
			{From: "a.go", To: "c.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "c.go", To: "d.go", Relation: "USES_TYPE", Confidence: "EXTRACTED"},
			// Path 3: a -> b -> e -> d (3 hops)
			{From: "b.go", To: "e.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "e.go", To: "d.go", Relation: "REFERENCES", Confidence: "EXTRACTED"},
			// Back-edge creating a cycle to verify strict cycle avoidance
			{From: "b.go", To: "a.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			// Undirected-only pair: x -> shared <- y
			{From: "x.go", To: "shared.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "y.go", To: "shared.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		},
	}

	idx := BuildIndex(g)

	t.Run("multiple distinct directed paths and mermaid", func(t *testing.T) {
		rep := TraceCallChains(g, idx, "a.go", "d.go", 3, 6)
		if !rep.Found {
			t.Fatalf("expected call chains to be found, summary=%s", rep.Summary)
		}
		if rep.PathCount != 3 || len(rep.Paths) != 3 {
			t.Fatalf("expected 3 distinct paths, got pathCount=%d len=%d", rep.PathCount, len(rep.Paths))
		}

		// First two paths must be the 2-hop paths (A->B->D and A->C->D), third is 3-hop (A->B->E->D)
		if rep.Paths[0].Hops != 2 || rep.Paths[1].Hops != 2 || rep.Paths[2].Hops != 3 {
			t.Fatalf("unexpected hop counts: [%d, %d, %d]", rep.Paths[0].Hops, rep.Paths[1].Hops, rep.Paths[2].Hops)
		}

		seenSeq := make(map[string]bool)
		for i, p := range rep.Paths {
			if !p.Directed {
				t.Errorf("path[%d] expected Directed=true", i)
			}
			if len(p.Nodes) != p.Hops+1 || len(p.Edges) != p.Hops {
				t.Errorf("path[%d] node/edge count mismatch: hops=%d nodes=%d edges=%d", i, p.Hops, len(p.Nodes), len(p.Edges))
			}
			// Verify no cycles in path
			visited := make(map[string]bool)
			ids := make([]string, 0, len(p.Nodes))
			for _, n := range p.Nodes {
				if visited[n.ID] {
					t.Errorf("path[%d] contains cycle on node %s", i, n.ID)
				}
				visited[n.ID] = true
				ids = append(ids, n.ID)
			}
			seq := strings.Join(ids, "->")
			if seenSeq[seq] {
				t.Errorf("duplicate path returned: %s", seq)
			}
			seenSeq[seq] = true
		}

		if !seenSeq["a.go->b.go->d.go"] || !seenSeq["a.go->c.go->d.go"] || !seenSeq["a.go->b.go->e.go->d.go"] {
			t.Fatalf("missing expected paths, got %v", seenSeq)
		}

		if !strings.HasPrefix(rep.Mermaid, "flowchart LR\n") {
			t.Fatalf("expected Mermaid flowchart LR, got:\n%s", rep.Mermaid)
		}
		if !strings.Contains(rep.Mermaid, "a.go") || !strings.Contains(rep.Mermaid, "d.go") || !strings.Contains(rep.Mermaid, "CALLS") {
			t.Fatalf("Mermaid output missing expected labels/edges:\n%s", rep.Mermaid)
		}
		if rep.Summary == "" {
			t.Fatalf("expected non-empty German summary")
		}
	})

	t.Run("symbol owner fallback via LookupSymbol", func(t *testing.T) {
		rep := TraceCallChains(g, idx, "App.StartEntry", "SaveRecord", 2, 4)
		if !rep.Found || rep.From != "a.go" || rep.To != "d.go" || rep.PathCount != 2 {
			t.Fatalf("symbol fallback resolution failed: %+v", rep)
		}
	})

	t.Run("undirected fallback when no directed path exists", func(t *testing.T) {
		rep := TraceCallChains(g, idx, "x.go", "y.go", 3, 4)
		if !rep.Found || rep.PathCount != 1 {
			t.Fatalf("expected 1 undirected fallback path, got found=%v count=%d", rep.Found, rep.PathCount)
		}
		if rep.Paths[0].Directed {
			t.Fatalf("expected Directed=false for undirected fallback path")
		}
		if rep.Paths[0].Hops != 2 {
			t.Fatalf("expected 2 hops for x -> shared <- y, got %d", rep.Paths[0].Hops)
		}
		if !strings.Contains(rep.Mermaid, "-.->") {
			t.Fatalf("expected dashed edge in Mermaid for undirected fallback:\n%s", rep.Mermaid)
		}
	})

	t.Run("graceful not found and nil handling", func(t *testing.T) {
		repDisconnected := TraceCallChains(g, idx, "a.go", "isolated.go", 3, 6)
		if repDisconnected.Found || repDisconnected.PathCount != 0 || repDisconnected.Paths == nil {
			t.Fatalf("expected graceful not-found with non-nil Paths, got %+v", repDisconnected)
		}
		if repDisconnected.Summary == "" {
			t.Fatalf("expected German summary for disconnected nodes")
		}

		repMissing := TraceCallChains(g, idx, "nonexistent_symbol_xyz", "d.go", 3, 6)
		if repMissing.Found || repMissing.Paths == nil || repMissing.Summary == "" {
			t.Fatalf("expected graceful missing-node report, got %+v", repMissing)
		}

		repNil := TraceCallChains(nil, nil, "a.go", "d.go", 0, 0)
		if repNil.Found || repNil.Paths == nil || repNil.Summary == "" {
			t.Fatalf("expected graceful nil-graph report, got %+v", repNil)
		}
	})
}
