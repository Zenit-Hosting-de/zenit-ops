package codegraph

import (
	"reflect"
	"strings"
	"testing"
)

func buildSyntheticCommunityGraph() *CodeGraphSummary {
	nodes := []GraphNode{
		// Cluster A (subA)
		{ID: "subA/a1.go", Label: "a1.go", Kind: "file", File: "subA/a1.go", Subsystem: "subA", Degree: 6, PageRank: 0.14},
		{ID: "subA/a2.go", Label: "a2.go", Kind: "file", File: "subA/a2.go", Subsystem: "subA", Degree: 5, PageRank: 0.12},
		{ID: "subA/a3.go", Label: "a3.go", Kind: "file", File: "subA/a3.go", Subsystem: "subA", Degree: 5, PageRank: 0.11},
		{ID: "subA/a4.go", Label: "a4.go", Kind: "file", File: "subA/a4.go", Subsystem: "subA", Degree: 4, PageRank: 0.09},

		// Bridge node connecting subA (3 edges) and subB (2 edges)
		{ID: "subA/bridge.go", Label: "bridge.go", Kind: "file", File: "subA/bridge.go", Subsystem: "subA", Degree: 5, PageRank: 0.10},

		// Misplaced file: lives in subB directory, but wired exclusively to subA
		{ID: "subB/helper.go", Label: "helper.go", Kind: "file", File: "subB/helper.go", Subsystem: "subB", Degree: 3, PageRank: 0.05},

		// Test file wired to subA should be excluded from MisplacedFiles
		{ID: "subB/helper_test.go", Label: "helper_test.go", Kind: "file", File: "subB/helper_test.go", Subsystem: "subB", Degree: 2, PageRank: 0.02},

		// Doc node should be ignored by community detection and excluded from global export when code dominates
		{ID: "docs/arch.md", Label: "arch.md", Kind: "doc", File: "docs/arch.md", Subsystem: "docs", Degree: 1, PageRank: 0.01},

		// Cluster B (subB)
		{ID: "subB/b1.go", Label: "b1.go", Kind: "file", File: "subB/b1.go", Subsystem: "subB", Degree: 5, PageRank: 0.13},
		{ID: "subB/b2.go", Label: "b2.go", Kind: "file", File: "subB/b2.go", Subsystem: "subB", Degree: 5, PageRank: 0.11},
		{ID: "subB/b3.go", Label: "b3.go", Kind: "file", File: "subB/b3.go", Subsystem: "subB", Degree: 4, PageRank: 0.08},
		{ID: "subB/b4.go", Label: "b4.go", Kind: "file", File: "subB/b4.go", Subsystem: "subB", Degree: 4, PageRank: 0.07},
	}

	edges := []GraphEdge{
		// Dense clique in subA
		{From: "subA/a1.go", To: "subA/a2.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subA/a1.go", To: "subA/a3.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subA/a1.go", To: "subA/a4.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subA/a2.go", To: "subA/a3.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subA/a2.go", To: "subA/a4.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subA/a3.go", To: "subA/a4.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},

		// Bridge strongly anchored in subA with 2 cross-community edges into subB
		{From: "subA/bridge.go", To: "subA/a1.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subA/bridge.go", To: "subA/a2.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subA/bridge.go", To: "subA/a3.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subA/bridge.go", To: "subB/b1.go", Relation: "REFERENCES", Confidence: "EXTRACTED"},
		{From: "subA/bridge.go", To: "subB/b2.go", Relation: "REFERENCES", Confidence: "EXTRACTED"},

		// Misplaced file subB/helper.go wired exclusively to subA
		{From: "subB/helper.go", To: "subA/a1.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subB/helper.go", To: "subA/a2.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subA/a3.go", To: "subB/helper.go", Relation: "CALLS", Confidence: "EXTRACTED"},

		// Test file wired to subA (must NOT be flagged as misplaced)
		{From: "subB/helper_test.go", To: "subA/a1.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subB/helper_test.go", To: "subA/a2.go", Relation: "CALLS", Confidence: "EXTRACTED"},

		// Dense clique in subB
		{From: "subB/b1.go", To: "subB/b2.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subB/b1.go", To: "subB/b3.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subB/b1.go", To: "subB/b4.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subB/b2.go", To: "subB/b3.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		{From: "subB/b2.go", To: "subB/b4.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "subB/b3.go", To: "subB/b4.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},

		// Doc link
		{From: "docs/arch.md", To: "subA/a1.go", Relation: "DOCUMENTS", Confidence: "INFERRED"},
	}

	return &CodeGraphSummary{
		FileCount:      len(nodes),
		NodeCount:      len(nodes),
		EdgeCount:      len(edges),
		SubsystemCount: 3,
		Subsystems: []GraphSubsystem{
			{Name: "subA", NodeCount: 5, EdgeCount: 9, TopNodes: []string{"subA/a1.go"}},
			{Name: "subB", NodeCount: 6, EdgeCount: 6, TopNodes: []string{"subB/b1.go"}},
			{Name: "docs", NodeCount: 1, EdgeCount: 1, TopNodes: []string{"docs/arch.md"}},
		},
		Nodes: nodes,
		Edges: edges,
		Analytics: &GraphAnalytics{
			HealthScore:      88,
			HealthGrade:      "B",
			CycleCount:       0,
			Orphans:          []OrphanCandidate{},
			TestCoverageHint: 50.0,
		},
	}
}

func TestDetectCommunities_TwoClustersBridgeAndMisplacedFile(t *testing.T) {
	g := buildSyntheticCommunityGraph()

	report := DetectCommunities(g)

	if report.CommunityCount != 2 || len(report.Communities) != 2 {
		t.Fatalf("expected 2 communities, got count=%d len=%d (communities=%+v)",
			report.CommunityCount, len(report.Communities), report.Communities)
	}
	if report.Modularity <= 0.2 {
		t.Fatalf("expected positive modularity > 0.2, got %.4f", report.Modularity)
	}

	// Verify community IDs, labels, dominant subsystems, and non-nil slices.
	domSubs := map[string]bool{}
	for i, c := range report.Communities {
		wantID := "comm-1"
		if i == 1 {
			wantID = "comm-2"
		}
		if c.ID != wantID {
			t.Errorf("community %d: expected ID %q, got %q", i, wantID, c.ID)
		}
		if c.TopNodes == nil || c.BridgeNodes == nil || c.Subsystems == nil {
			t.Errorf("community %s has nil slice", c.ID)
		}
		if c.Cohesion <= 0 || c.Cohesion > 1.0 {
			t.Errorf("community %s unexpected cohesion %.4f", c.ID, c.Cohesion)
		}
		domSubs[c.DominantSub] = true
	}
	if !domSubs["subA"] || !domSubs["subB"] {
		t.Fatalf("expected dominant subsystems subA and subB, got %+v", domSubs)
	}

	// Verify bridge node detection.
	foundBridge := false
	for _, b := range report.BridgeNodes {
		if b.ID == "subA/bridge.go" {
			foundBridge = true
			break
		}
	}
	if !foundBridge {
		t.Fatalf("expected subA/bridge.go in BridgeNodes, got %+v", report.BridgeNodes)
	}

	// Verify misplaced file detection (and test file exclusion).
	foundMisplaced := false
	for _, mf := range report.MisplacedFiles {
		if mf.NodeID == "subB/helper_test.go" {
			t.Fatalf("test file subB/helper_test.go must not be flagged as misplaced")
		}
		if mf.NodeID == "subB/helper.go" {
			foundMisplaced = true
			if mf.CurrentSubsystem != "subB" || mf.SuggestedSubsystem != "subA" {
				t.Errorf("unexpected misplaced subsystems: current=%q suggested=%q", mf.CurrentSubsystem, mf.SuggestedSubsystem)
			}
			if mf.ExternalAffinity < 0.65 {
				t.Errorf("expected ExternalAffinity >= 0.65, got %.4f", mf.ExternalAffinity)
			}
			if !strings.Contains(mf.Reason, "subA") {
				t.Errorf("expected German reason mentioning subA, got %q", mf.Reason)
			}
		}
	}
	if !foundMisplaced {
		t.Fatalf("expected subB/helper.go to be detected as misplaced, got %+v", report.MisplacedFiles)
	}

	// Verify determinism across repeated invocations.
	report2 := DetectCommunities(g)
	if !reflect.DeepEqual(report, report2) {
		t.Fatalf("DetectCommunities must be deterministic:\nrun1=%+v\nrun2=%+v", report, report2)
	}

	// Verify nil/empty safety.
	empty := DetectCommunities(nil)
	if empty.Communities == nil || empty.BridgeNodes == nil || empty.MisplacedFiles == nil {
		t.Fatalf("expected non-nil slices on nil graph")
	}
}

func TestExtractSubgraph_DirectionsHopsAndMermaid(t *testing.T) {
	g := &CodeGraphSummary{
		FileCount: 6,
		NodeCount: 6,
		EdgeCount: 5,
		Nodes: []GraphNode{
			{ID: "api/handler.go", Label: "handler.go", Kind: "file", File: "api/handler.go", Subsystem: "api", Degree: 1, PageRank: 0.15},
			{ID: "api/auth.go", Label: "auth.go", Kind: "file", File: "api/auth.go", Subsystem: "api", Degree: 1, PageRank: 0.10},
			{ID: "service/orders.go", Label: "orders.go", Kind: "file", File: "service/orders.go", Subsystem: "service", Degree: 4, PageRank: 0.35},
			{ID: "repo/store.go", Label: "store.go", Kind: "file", File: "repo/store.go", Subsystem: "repo", Degree: 2, PageRank: 0.25},
			{ID: "db/conn.go", Label: "conn.go", Kind: "file", File: "db/conn.go", Subsystem: "db", Degree: 1, PageRank: 0.12},
			{ID: "service/orders_test.go", Label: "orders_test.go", Kind: "file", File: "service/orders_test.go", Subsystem: "service", Degree: 1, PageRank: 0.03},
		},
		Edges: []GraphEdge{
			{From: "api/handler.go", To: "service/orders.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "api/auth.go", To: "service/orders.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "service/orders.go", To: "repo/store.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "repo/store.go", To: "db/conn.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "service/orders_test.go", To: "service/orders.go", Relation: "TESTS", Confidence: "EXTRACTED"},
		},
	}

	// 1. Callers direction (1 hop from service/orders.go, excluding TESTS via relation filter).
	callers := ExtractSubgraph(g, nil, SubgraphRequest{
		Seeds:     []string{"orders.go"},
		Direction: "callers",
		MaxHops:   1,
		Relations: []string{"CALLS", "IMPORTS"},
	})
	if callers.Direction != "callers" || callers.MaxHops != 1 {
		t.Fatalf("unexpected normalized params: dir=%q hops=%d", callers.Direction, callers.MaxHops)
	}
	callerIDs := nodeIDSet(callers.Nodes)
	if !callerIDs["service/orders.go"] || !callerIDs["api/handler.go"] || !callerIDs["api/auth.go"] {
		t.Fatalf("missing expected caller nodes: %+v", callerIDs)
	}
	if callerIDs["repo/store.go"] || callerIDs["db/conn.go"] || callerIDs["service/orders_test.go"] {
		t.Fatalf("unexpected non-caller/filtered nodes in callers subgraph: %+v", callerIDs)
	}
	assertStringSliceContains(t, callers.EntryPoints, "api/handler.go")
	assertStringSliceContains(t, callers.EntryPoints, "api/auth.go")
	assertStringSliceContains(t, callers.LeafNodes, "service/orders.go")
	if !strings.HasPrefix(callers.Mermaid, "flowchart LR\n") {
		t.Fatalf("expected Mermaid flowchart LR output, got:\n%s", callers.Mermaid)
	}

	// 2. Callees direction (2 hops from service/orders.go reaches repo/store.go and db/conn.go).
	idx := BuildIndex(g)
	callees := ExtractSubgraph(g, idx, SubgraphRequest{
		Seeds:     []string{"service/orders.go"},
		Direction: "callees",
		MaxHops:   2,
	})
	calleeIDs := nodeIDSet(callees.Nodes)
	if !calleeIDs["service/orders.go"] || !calleeIDs["repo/store.go"] || !calleeIDs["db/conn.go"] {
		t.Fatalf("missing expected callee nodes: %+v", calleeIDs)
	}
	if calleeIDs["api/handler.go"] {
		t.Fatalf("callers must not appear in callees direction: %+v", calleeIDs)
	}
	assertStringSliceContains(t, callees.EntryPoints, "service/orders.go")
	assertStringSliceContains(t, callees.LeafNodes, "db/conn.go")

	// 3. Both directions (1 hop from service/orders.go does NOT reach 2-hop db/conn.go).
	both1 := ExtractSubgraph(g, idx, SubgraphRequest{
		Seeds:     []string{"service/orders.go", "orders.go"}, // duplicate seed must be deduped
		Direction: "both",
		MaxHops:   1,
	})
	if len(both1.Seeds) != 1 {
		t.Fatalf("expected deduplicated 1 seed, got %d", len(both1.Seeds))
	}
	both1IDs := nodeIDSet(both1.Nodes)
	if !both1IDs["api/handler.go"] || !both1IDs["repo/store.go"] {
		t.Fatalf("expected 1-hop caller & callee in both direction: %+v", both1IDs)
	}
	if both1IDs["db/conn.go"] {
		t.Fatalf("2-hop node db/conn.go must not appear with MaxHops=1")
	}
	if !strings.Contains(both1.Mermaid, "-->|CALLS|") {
		t.Fatalf("expected CALLS edge in Mermaid diagram:\n%s", both1.Mermaid)
	}
	if both1.Summary == "" {
		t.Fatalf("expected non-empty summary")
	}
}

func TestExportGraph_AllFormatsAndOptions(t *testing.T) {
	g := buildSyntheticCommunityGraph()
	// Add a label containing characters that must be sanitized in Mermaid.
	g.Nodes[0].Label = "a1<core>[v1].go"

	// 1. Mermaid with community clustering
	merm := ExportGraph(g, ExportOptions{
		Format:    "mermaid",
		ClusterBy: "community",
		MaxNodes:  50,
	})
	if merm.Format != "mermaid" {
		t.Fatalf("expected format mermaid, got %q", merm.Format)
	}
	if !strings.HasPrefix(merm.Content, "flowchart LR\n") {
		t.Fatalf("expected flowchart LR header, got:\n%s", merm.Content)
	}
	if !strings.Contains(merm.Content, "subgraph c0[") {
		t.Fatalf("expected community subgraph in Mermaid output:\n%s", merm.Content)
	}
	if !strings.Contains(merm.Content, "-->|IMPORTS|") {
		t.Fatalf("expected labeled IMPORTS edge in Mermaid output:\n%s", merm.Content)
	}
	if strings.Contains(merm.Content, "<core>") {
		t.Fatalf("Mermaid output must not contain HTML tags:\n%s", merm.Content)
	}
	if strings.Contains(merm.Content, "arch.md") {
		t.Fatalf("expected noisy doc node to be excluded from global export when code dominates:\n%s", merm.Content)
	}

	// 2. DOT with Subsystem filter
	dot := ExportGraph(g, ExportOptions{
		Format:    "dot",
		Subsystem: "subB",
		ClusterBy: "subsystem",
	})
	if dot.Format != "dot" || dot.NodeCount == 0 {
		t.Fatalf("unexpected DOT result: format=%q nodes=%d", dot.Format, dot.NodeCount)
	}
	if !strings.HasPrefix(dot.Content, "digraph ZenitCodeGraph {") {
		t.Fatalf("expected digraph ZenitCodeGraph header:\n%s", dot.Content)
	}
	if !strings.Contains(dot.Content, "rankdir=LR;") || !strings.Contains(dot.Content, "subgraph cluster_0 {") {
		t.Fatalf("expected rankdir and cluster block in DOT output:\n%s", dot.Content)
	}
	if !strings.Contains(dot.Content, "[label=\"IMPORTS\"]") {
		t.Fatalf("expected labeled edges in DOT output:\n%s", dot.Content)
	}

	// 3. Markdown digest with Focus
	md := ExportGraph(g, ExportOptions{
		Format:    "markdown",
		Focus:     "subA/bridge.go",
		MaxHops:   1,
		ClusterBy: "community",
	})
	if md.Format != "markdown" || md.NodeCount == 0 {
		t.Fatalf("unexpected markdown result: format=%q nodes=%d", md.Format, md.NodeCount)
	}
	for _, want := range []string{
		"# Architecture Digest",
		"Fokus `subA/bridge.go`",
		"Note **B** (88/100)",
		"## Communities",
		"## Top Hubs",
		"## Wichtige Kanten",
	} {
		if !strings.Contains(md.Content, want) {
			t.Errorf("markdown digest missing %q:\n%s", want, md.Content)
		}
	}

	// 4. Truncation check when MaxNodes is small (clamped to min 5)
	trunc := ExportGraph(g, ExportOptions{
		Format:   "mermaid",
		MaxNodes: 5,
	})
	if trunc.NodeCount != 5 || !trunc.Truncated {
		t.Fatalf("expected truncated export with 5 nodes, got nodes=%d truncated=%v", trunc.NodeCount, trunc.Truncated)
	}
}

func nodeIDSet(nodes []GraphNode) map[string]bool {
	m := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		m[n.ID] = true
	}
	return m
}

func assertStringSliceContains(t *testing.T, list []string, want string) {
	t.Helper()
	for _, item := range list {
		if item == want {
			return
		}
	}
	t.Errorf("expected %q in %v", want, list)
}
