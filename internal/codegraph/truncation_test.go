package codegraph

import (
	"fmt"
	"strings"
	"testing"
)

// Routes cut off by maxRouteFallbackMatches were reported as unused although a call matched them.
func TestContractCapsMarkRoutesNotAnalyzed(t *testing.T) {
	g, root := generatedRouteGraph(t, 200, 2)
	drift := AnalyzeContractDrift(g, root)
	if !drift.Truncated || drift.TruncationNote == "" {
		t.Fatalf("drift not flagged truncated: %+v", drift.Summary)
	}
	if drift.UnusedRouteCount != 0 || drift.NotAnalyzedRouteCount != 200-maxRouteFallbackMatches {
		t.Fatalf("unused=%d notAnalyzed=%d", drift.UnusedRouteCount, drift.NotAnalyzedRouteCount)
	}

	conn := AnalyzeAPIConnections(g, root)
	if !conn.Truncated || conn.Summary.NotAnalyzedCount != 200-maxRouteFallbackMatches || conn.Summary.UnusedRouteCount != 0 {
		t.Fatalf("conn truncated=%v notAnalyzed=%d unused=%d", conn.Truncated, conn.Summary.NotAnalyzedCount, conn.Summary.UnusedRouteCount)
	}

	small, smallRoot := generatedRouteGraph(t, 10, 2)
	if d := AnalyzeContractDrift(small, smallRoot); d.Truncated || d.NotAnalyzedRouteCount != 0 {
		t.Fatalf("small graph flagged truncated: %s", d.TruncationNote)
	}
	if c := AnalyzeAPIConnections(small, smallRoot); c.Truncated {
		t.Fatalf("small conn flagged truncated: %s", c.TruncationNote)
	}
}

func TestImpactSubgraphSearchFlagTruncation(t *testing.T) {
	g := &CodeGraphSummary{Nodes: []GraphNode{{ID: "hub.go", Kind: "file", File: "hub.go", Label: "hub"}}}
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("n%d.go", i)
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Kind: "file", File: id, Label: id})
		g.Edges = append(g.Edges, GraphEdge{From: id, To: "hub.go", Relation: "IMPORTS"})
	}

	targets := make([]string, impactMaxFuzzyTargets+3)
	for i := range targets {
		targets[i] = fmt.Sprintf("missing-%d", i)
	}
	if r := AnalyzeImpact(g, targets, 2); !r.Truncated || !strings.Contains(r.TruncationNote, "3 Ziele") {
		t.Fatalf("impact: %v %q", r.Truncated, r.TruncationNote)
	}
	if r := AnalyzeImpact(g, []string{"hub.go"}, 2); r.Truncated {
		t.Fatalf("impact without cap flagged: %q", r.TruncationNote)
	}

	if r := ExtractSubgraph(g, nil, SubgraphRequest{Seeds: []string{"hub.go"}, MaxNodes: 10}); !r.Truncated {
		t.Fatal("subgraph over node cap not flagged")
	}
	if r := ExtractSubgraph(g, nil, SubgraphRequest{Seeds: []string{"n1.go"}, MaxHops: 1, Direction: "callees"}); r.Truncated {
		t.Fatalf("small subgraph flagged: %q", r.TruncationNote)
	}

	if r := Query(g, "qwxa qwxb qwxc qwxd qwxe qwxf qwxg qwxh qwxi", 10); !r.Truncated {
		t.Fatal("search over prefix-scan cap not flagged")
	}
	if r := Query(g, "hub", 10); r.Truncated {
		t.Fatalf("plain search flagged: %q", r.TruncationNote)
	}
}

func TestCallChainFlagsStateBudget(t *testing.T) {
	const width = 120 // width² paths exceed callChainMaxExpandedStates before any reaches the target
	g := &CodeGraphSummary{Nodes: []GraphNode{{ID: "from"}, {ID: "join"}, {ID: "to"}}}
	for i := 0; i < width; i++ {
		a, b := fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i)
		g.Nodes = append(g.Nodes, GraphNode{ID: a}, GraphNode{ID: b})
		g.Edges = append(g.Edges, GraphEdge{From: "from", To: a, Relation: "CALLS"}, GraphEdge{From: b, To: "join", Relation: "CALLS"})
		for j := 0; j < width; j++ {
			g.Edges = append(g.Edges, GraphEdge{From: a, To: fmt.Sprintf("b%d", j), Relation: "CALLS"})
		}
	}
	g.Edges = append(g.Edges, GraphEdge{From: "join", To: "to", Relation: "CALLS"})
	if r := TraceCallChains(g, nil, "from", "to", 3, 6); !r.Truncated {
		t.Fatalf("callchain over state budget not flagged: %s", r.Summary)
	}
	if r := TraceCallChains(g, nil, "a1", "to", 3, 6); r.Truncated || !r.Found {
		t.Fatalf("small callchain: found=%v truncated=%v", r.Found, r.Truncated)
	}
}
