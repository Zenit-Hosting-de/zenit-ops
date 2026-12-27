package codegraph

import (
	"encoding/json"
	"errors"
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestWriteArtifactsRootAndNilValidation(t *testing.T) {
	tmp := t.TempDir()

	// nil graph summary
	if _, _, err := WriteArtifacts(tmp, nil); err == nil {
		t.Fatalf("expected error for nil graph summary")
	}

	// protected root paths
	for _, p := range []string{
		filepath.Join(tmp, ".git"),
		filepath.Join(tmp, ".env"),
		filepath.Join(tmp, ".access_token"),
	} {
		if _, _, err := WriteArtifacts(p, &CodeGraphSummary{}); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("WriteArtifacts(%q): got err=%v, want ErrProtectedPath", p, err)
		}
	}

	// writeFileAtomic refuses protected targets directly
	if err := writeFileAtomic(filepath.Join(tmp, ".env"), []byte("x"), 0o644); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("writeFileAtomic(.env): got err=%v, want ErrProtectedPath", err)
	}

	// nonexistent root directory fails os.OpenRoot
	missingRoot := filepath.Join(tmp, "does-not-exist")
	if _, _, err := WriteArtifacts(missingRoot, &CodeGraphSummary{}); err == nil {
		t.Fatalf("expected error when rootPath does not exist")
	}

	// regular file used as rootPath fails os.OpenRoot
	notDir := filepath.Join(tmp, "plain-file.txt")
	if err := os.WriteFile(notDir, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, _, err := WriteArtifacts(notDir, &CodeGraphSummary{}); err == nil {
		t.Fatalf("expected error when rootPath is a file")
	}

	// existing regular file named .zenit-graph fails root.Mkdir
	blockerRoot := filepath.Join(tmp, "blocker")
	if err := os.MkdirAll(blockerRoot, 0o755); err != nil {
		t.Fatalf("mkdir blockerRoot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(blockerRoot, graphDirName), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	// os.Mkdir returns EEXIST for an existing file, then writeFileAtomic fails because parent is a file.
	if _, _, err := WriteArtifacts(blockerRoot, &CodeGraphSummary{}); err == nil {
		t.Fatalf("expected error when %s is a regular file", graphDirName)
	}

	// valid write with nil slices and rich Analytics exercises normalizeGraphSlices & renderGraphReportMarkdown
	validRoot := filepath.Join(tmp, "valid")
	if err := os.MkdirAll(validRoot, 0o755); err != nil {
		t.Fatalf("mkdir validRoot: %v", err)
	}
	g := &CodeGraphSummary{
		RootPath:              validRoot,
		GeneratedAt:           time.Now().UTC(),
		FileCount:             4,
		NodeCount:             3,
		EdgeCount:             2,
		SubsystemCount:        1,
		EstimatedTokenSavings: estimateTokenSavings(4),
		Subsystems: []GraphSubsystem{
			{Name: "core", NodeCount: 3, EdgeCount: 2, TopNodes: nil},
		},
		GodNodes: []GraphNode{
			{ID: "a.go", Kind: "file", Subsystem: "core", InDegree: 1, OutDegree: 1, Degree: 2},
		},
		Analytics: &GraphAnalytics{
			HealthGrade: "B",
			HealthScore: 82,
			Cycles: []DependencyCycle{
				{ID: "cyc-1", Severity: "warning", Length: 2, Summary: "a <-> b", Nodes: nil},
			},
			Hotspots: []GitHotspot{
				{File: "a.go", RiskLevel: "high", HotspotScore: 77.5, CommitCount: 12, AuthorCount: 3, PageRank: 0.42, Degree: 5},
			},
			CoChanges: []CoChangePair{
				{FileA: "a.go", FileB: "b.go", CoCommits: 4, Confidence: 0.75, HasCodeEdge: true},
				{FileA: "a.go", FileB: "c.go", CoCommits: 3, Confidence: 0.50, HasCodeEdge: false},
			},
			Findings: []ArchitectureFinding{
				{Severity: "info", Category: "coupling", Title: "Check coupling", Detail: "High fan-in"},
			},
			Orphans: []OrphanCandidate{
				{File: "orphan.go", Subsystem: "core", OutDegree: 0, Reason: "no inbound edges"},
			},
		},
	}
	graphPath, reportPath, err := WriteArtifacts(validRoot, g)
	if err != nil {
		t.Fatalf("WriteArtifacts valid: %v", err)
	}
	if g.Languages == nil || g.Nodes == nil || g.Edges == nil || g.Subsystems[0].TopNodes == nil {
		t.Fatalf("expected normalizeGraphSlices to initialize nil slices")
	}
	if g.Analytics.Cycles[0].Nodes == nil || g.Analytics.Subsystems == nil || g.Analytics.TopPageRank == nil {
		t.Fatalf("expected normalizeGraphSlices to initialize nil analytics slices")
	}
	reportRaw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	report := string(reportRaw)
	for _, want := range []string{
		"Zirkuläre Abhängigkeiten",
		"Danger-Hotspots",
		"Temporale Kopplungen",
		"direkte Code-Kante: ja",
		"direkte Code-Kante: nein",
		"Architektur-Hinweise & Orphans",
		"Potenzielle Orphans",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q", want)
		}
	}
	if _, err := os.Stat(graphPath); err != nil {
		t.Fatalf("stat graph.json: %v", err)
	}

	// Verify normalizeGraphSlices initializes remaining nil Analytics slices too.
	gNilAnalytics := &CodeGraphSummary{Analytics: &GraphAnalytics{}}
	normalizeGraphSlices(gNilAnalytics)
	if gNilAnalytics.Analytics.Cycles == nil || gNilAnalytics.Analytics.Hotspots == nil ||
		gNilAnalytics.Analytics.CoChanges == nil || gNilAnalytics.Analytics.Findings == nil ||
		gNilAnalytics.Analytics.Orphans == nil {
		t.Fatalf("expected all analytics slices initialized")
	}

	// Verify LoadOrBuild rebuilds when existing graph.json is corrupt.
	repo := createFixtureRepo(t)
	gDir := filepath.Join(repo, graphDirName)
	if err := os.MkdirAll(gDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", gDir, err)
	}
	if err := os.WriteFile(filepath.Join(gDir, graphJSONName), []byte("{corrupt json"), 0o644); err != nil {
		t.Fatalf("write corrupt graph.json: %v", err)
	}
	rebuilt, err := LoadOrBuild(repo)
	if err != nil {
		t.Fatalf("LoadOrBuild after corrupt graph.json failed: %v", err)
	}
	if rebuilt.NodeCount == 0 {
		t.Fatalf("expected rebuilt graph to have nodes")
	}
}

func TestLoadGraphIfExistsCorruptionAndMissing(t *testing.T) {
	tmp := t.TempDir()

	// Protected and missing roots
	if _, err := loadGraphIfExists(filepath.Join(tmp, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ErrNotExist for protected root, got %v", err)
	}
	if _, err := loadGraphIfExists(filepath.Join(tmp, "missing")); err == nil {
		t.Fatalf("expected error for missing graph.json")
	}

	// Corrupt JSON
	corruptRoot := filepath.Join(tmp, "corrupt")
	if err := os.MkdirAll(filepath.Join(corruptRoot, graphDirName), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(corruptRoot, graphDirName, graphJSONName), []byte("not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt json: %v", err)
	}
	if _, err := loadGraphIfExists(corruptRoot); err == nil {
		t.Fatalf("expected JSON unmarshal error for corrupt graph.json")
	}
	if block := RenderPromptGraphBlock(corruptRoot, "foo", 500); block != "" {
		t.Fatalf("expected empty prompt block for corrupt graph, got %q", block)
	}

	// Valid JSON with empty GraphPath/ReportPath and nil slices
	minimalRoot := filepath.Join(tmp, "minimal")
	if err := os.MkdirAll(filepath.Join(minimalRoot, graphDirName), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	minimalJSON := `{"rootPath":"` + filepath.ToSlash(minimalRoot) + `","nodeCount":2,"edgeCount":1,"subsystemCount":1,"subsystems":[{"name":"api","nodeCount":2,"edgeCount":1}],"nodes":[{"id":"svc.go","label":"svc.go","kind":"file","subsystem":"api","degree":1},{"id":"util.go","label":"util.go","kind":"file","subsystem":"api","degree":1}],"edges":[{"from":"svc.go","to":"util.go","relation":"IMPORTS","confidence":"EXTRACTED"}]}`
	if err := os.WriteFile(filepath.Join(minimalRoot, graphDirName, graphJSONName), []byte(minimalJSON), 0o644); err != nil {
		t.Fatalf("write minimal json: %v", err)
	}
	loaded, err := loadGraphIfExists(minimalRoot)
	if err != nil {
		t.Fatalf("loadGraphIfExists minimal: %v", err)
	}
	wantGraph := filepath.Join(minimalRoot, graphDirName, graphJSONName)
	wantReport := filepath.Join(minimalRoot, graphDirName, graphReportName)
	if loaded.GraphPath != wantGraph || loaded.ReportPath != wantReport {
		t.Fatalf("unexpected default paths: graph=%q report=%q", loaded.GraphPath, loaded.ReportPath)
	}
	if loaded.Languages == nil || loaded.GodNodes == nil || loaded.Subsystems[0].TopNodes == nil {
		t.Fatalf("expected normalized non-nil slices on loaded graph")
	}

	// RenderPromptGraphBlock with empty query lists subsystems and defaults maxChars <= 0.
	block := RenderPromptGraphBlock(minimalRoot, "", 0)
	if !strings.Contains(block, "### Subsysteme") || !strings.Contains(block, "`api`") {
		t.Fatalf("expected Subsysteme section in prompt block, got:\n%s", block)
	}

	// RenderPromptGraphBlock with query fallback and PackContext metadata (routes/tests/co-changes).
	rich := &CodeGraphSummary{
		RootPath:       minimalRoot,
		FileCount:      3,
		NodeCount:      4,
		EdgeCount:      3,
		SubsystemCount: 1,
		Nodes: []GraphNode{
			{ID: "internal/foo/service.go", Label: "service.go", File: "internal/foo/service.go", Kind: "file", Language: "go", Subsystem: "foo", Symbols: []string{"FooService", "RunFoo"}, Degree: 3, PageRank: 0.5},
			{ID: "internal/foo/service_test.go", Label: "service_test.go", File: "internal/foo/service_test.go", Kind: "file", Language: "go", Subsystem: "foo", Degree: 1},
			{ID: "route:GET /api/foo", Label: "GET /api/foo", Kind: "route", Subsystem: "api", Degree: 1},
			{ID: "internal/foo/helper.go", Label: "helper.go", File: "internal/foo/helper.go", Kind: "file", Language: "go", Subsystem: "foo", Degree: 1},
		},
		Edges: []GraphEdge{
			{From: "internal/foo/service.go", To: "route:GET /api/foo", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "internal/foo/service_test.go", To: "internal/foo/service.go", Relation: "TESTS", Confidence: "EXTRACTED"},
			{From: "internal/foo/service.go", To: "internal/foo/helper.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "internal/foo/service.go", To: "internal/foo/helper.go", Relation: "CO_CHANGES_WITH", Confidence: "INFERRED", Weight: 0.8},
		},
		Analytics: &GraphAnalytics{
			HealthGrade: "A",
			HealthScore: 95,
			TopPageRank: []GraphNode{
				{ID: "internal/foo/service.go", Subsystem: "foo", Degree: 3, PageRank: 0.5},
			},
			CoChanges: []CoChangePair{
				{FileA: "internal/foo/service.go", FileB: "internal/foo/helper.go", CoCommits: 5, Confidence: 0.8},
			},
		},
	}
	if _, _, err := WriteArtifacts(minimalRoot, rich); err != nil {
		t.Fatalf("WriteArtifacts rich: %v", err)
	}
	richBlock := RenderPromptGraphBlock(minimalRoot, "FooService", 2500)
	if !strings.Contains(richBlock, "Verwandte Routen") || !strings.Contains(richBlock, "Co-Change-Warnungen") {
		t.Fatalf("expected routes and co-change warnings in prompt block, got:\n%s", richBlock)
	}

	// Empty node count returns ""
	emptyRoot := filepath.Join(tmp, "empty")
	if err := os.MkdirAll(filepath.Join(emptyRoot, graphDirName), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rawEmpty, _ := json.Marshal(&CodeGraphSummary{NodeCount: 0})
	if err := os.WriteFile(filepath.Join(emptyRoot, graphDirName, graphJSONName), rawEmpty, 0o644); err != nil {
		t.Fatalf("write empty json: %v", err)
	}
	if block := RenderPromptGraphBlock(emptyRoot, "x", 500); block != "" {
		t.Fatalf("expected empty block for NodeCount==0, got %q", block)
	}

	// truncateUTF8 edge cases
	if got := truncateUTF8("abcdef", 0); got != "" {
		t.Fatalf("truncateUTF8 maxChars=0 got %q", got)
	}
	if got := truncateUTF8("hello world", 5); got != "hello" {
		t.Fatalf("truncateUTF8 tiny maxChars got %q", got)
	}
	if got := truncateUTF8("äöüß€hello", 6); len(got) > 6 {
		t.Fatalf("truncateUTF8 unicode exceeded budget: %q (len=%d)", got, len(got))
	}
}

func TestBM25AndQueryEdgeCases(t *testing.T) {
	// Nil index safety
	var nilIdx *GraphIndex
	if _, ok := nilIdx.Node("x"); ok {
		t.Fatalf("expected nilIdx.Node false")
	}
	if got := nilIdx.Incoming("x"); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty Incoming slice")
	}
	if got := nilIdx.Outgoing("x"); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty Outgoing slice")
	}
	if got := nilIdx.Neighbors("x"); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty Neighbors slice")
	}
	if got := nilIdx.SearchBM25("foo", 5); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty SearchBM25 slice")
	}
	if got := nilIdx.LookupSymbol("foo"); got.Found || got.Matches == nil {
		t.Fatalf("expected not-found LookupSymbol with non-nil slices")
	}
	if got := nilIdx.ShortestPath("a", "b"); got.Found || got.Nodes == nil {
		t.Fatalf("expected not-found ShortestPath with non-nil slices")
	}

	// Nil and empty graph Query / BuildIndex
	if got := Query(nil, "foo", 0); len(got.MatchedNodes) != 0 {
		t.Fatalf("expected empty Query for nil graph")
	}
	emptyIdx := BuildIndex(nil)
	if len(emptyIdx.SearchBM25("foo", 0)) != 0 {
		t.Fatalf("expected empty SearchBM25 for nil graph index")
	}
	// Node with no alphanumeric tokens ensures avgDocLen falls back to 1.0
	symOnlyIdx := BuildIndex(&CodeGraphSummary{
		Nodes: []GraphNode{{ID: "---", Label: "..."}},
	})
	if got := symOnlyIdx.bm25TermScore("---", 1, 1.0); got <= 0 {
		t.Fatalf("expected positive bm25TermScore for zero docLen node, got %v", got)
	}

	// Build rich graph exercising prefix fallback, symbolOwners fallback, dangling edges, self-loops,
	// Query overflow directCap + 1-hop neighbor expansion + top-up.
	nodes := []GraphNode{
		{
			ID:        "internal/auth/token_manager.go",
			File:      "internal/auth/token_manager.go",
			Label:     "TokenManager",
			Kind:      "file",
			Subsystem: "auth",
			Degree:    4,
			PageRank:  0.4,
			Symbols:   []string{"TokenManager", "MintToken", " "},
			SymbolDefs: []SymbolDef{
				{Name: "MintToken", Kind: "func", Line: 10, Exported: true, Receiver: "TokenManager"},
				{Name: "   ", Kind: "func"},
				{Name: "issueInternal", Kind: "func", Line: 25, Exported: false},
			},
		},
		{ID: "internal/auth/token_helper.go", File: "internal/auth/token_helper.go", Label: "token_helper", Kind: "file", Subsystem: "auth", Degree: 2, PageRank: 0.2, Symbols: []string{"TokenHelper"}},
		{ID: "internal/auth/token_store.go", File: "internal/auth/token_store.go", Label: "token_store", Kind: "file", Subsystem: "auth", Degree: 1, PageRank: 0.1, Symbols: []string{"TokenStore"}},
		{ID: "internal/auth/token_cache.go", File: "internal/auth/token_cache.go", Label: "token_cache", Kind: "file", Subsystem: "auth", Degree: 1, PageRank: 0.1, Symbols: []string{"TokenCache"}},
		{ID: "internal/auth/token_codec.go", File: "internal/auth/token_codec.go", Label: "token_codec", Kind: "file", Subsystem: "auth", Degree: 1, PageRank: 0.1, Symbols: []string{"TokenCodec"}},
		{ID: "internal/auth/token_guard.go", File: "internal/auth/token_guard.go", Label: "token_guard", Kind: "file", Subsystem: "auth", Degree: 1, PageRank: 0.1, Symbols: []string{"TokenGuard"}},
		{ID: "internal/auth/token_audit.go", File: "internal/auth/token_audit.go", Label: "token_audit", Kind: "file", Subsystem: "auth", Degree: 1, PageRank: 0.1, Symbols: []string{"TokenAudit"}},
		{ID: "internal/auth/token_test.go", File: "internal/auth/token_test.go", Label: "token_test.go", Kind: "file", Subsystem: "auth", Degree: 1, Symbols: []string{"TestMintToken"}},
		{ID: "internal/util/neighbor.go", File: "internal/util/neighbor.go", Label: "neighbor.go", Kind: "file", Subsystem: "util", Degree: 3, PageRank: 0.3},
		{ID: "internal/weird/special.go", File: "internal/weird/special.go", Label: "alpha-beta", Kind: "file", Subsystem: "weird", Symbols: []string{"__raw_sym__"}},
	}
	edges := []GraphEdge{
		{From: "missing-from", To: "internal/auth/token_manager.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "internal/auth/token_manager.go", To: "missing-to", Relation: "CALLS", Confidence: "EXTRACTED"},
		// self-loop skipped by Neighbors
		{From: "internal/auth/token_manager.go", To: "internal/auth/token_manager.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "internal/auth/token_test.go", To: "internal/auth/token_manager.go", Relation: "TESTS", Confidence: "EXTRACTED"},
		{From: "internal/util/neighbor.go", To: "internal/auth/token_manager.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		{From: "internal/auth/token_manager.go", To: "internal/auth/token_store.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
	}
	g := &CodeGraphSummary{Nodes: nodes, Edges: edges}
	idx := BuildIndex(g)

	// Neighbors excludes self-loops
	for _, nb := range idx.Neighbors("internal/auth/token_manager.go") {
		if nb.ID == "internal/auth/token_manager.go" {
			t.Fatalf("Neighbors must exclude self-loop")
		}
	}

	// Empty query & limit <= 0
	all := idx.SearchBM25("   ", 0)
	if len(all) != len(nodes) || all[0].Node.ID != "internal/auth/token_manager.go" {
		t.Fatalf("unexpected empty-query BM25 results: len=%d top=%+v", len(all), all)
	}
	// Prefix fallback (len >= 3) on split code token "manager"
	if hits := idx.SearchBM25("manag", 5); len(hits) == 0 || hits[0].Node.ID != "internal/auth/token_manager.go" {
		t.Fatalf("expected prefix fallback match for manag, got %+v", hits)
	}
	// Exact ID & fileToID & symbolOwners fallback
	if hits := idx.SearchBM25("internal/auth/token_manager.go", 3); len(hits) == 0 || hits[0].Node.ID != "internal/auth/token_manager.go" {
		t.Fatalf("expected exact ID match, got %+v", hits)
	}
	if hits := idx.SearchBM25("__raw_sym__", 3); len(hits) == 0 || hits[0].Node.ID != "internal/weird/special.go" {
		t.Fatalf("expected symbolOwners match for __raw_sym__, got %+v", hits)
	}
	// Substring fallback on Label when tokenization doesn't yield postings hit
	if hits := idx.SearchBM25("pha-be", 3); len(hits) == 0 || hits[0].Node.ID != "internal/weird/special.go" {
		t.Fatalf("expected substring fallback on label, got %+v", hits)
	}

	// computeIdentifierBoost branches
	sample := GraphNode{ID: "pkg/foo.go", File: "pkg/foo.go", Label: "FooBar", Symbols: []string{"ExactSym", "PrefixHelper", "midSubSym"}, SymbolDefs: []SymbolDef{{Name: "DefOnly"}}}
	if computeIdentifierBoost(sample, "") != 0 {
		t.Fatalf("expected 0 boost for empty query")
	}
	if computeIdentifierBoost(sample, "pkg/foo.go") < 12 {
		t.Fatalf("expected exact file/id boost >= 12")
	}
	if computeIdentifierBoost(sample, "foobar") < 10 {
		t.Fatalf("expected exact label boost >= 10")
	}
	if computeIdentifierBoost(sample, "foob") < 5 {
		t.Fatalf("expected prefix label boost >= 5")
	}
	if computeIdentifierBoost(sample, "ooba") < 2 {
		t.Fatalf("expected substring label boost >= 2")
	}
	if computeIdentifierBoost(sample, "exactsym") < 10 {
		t.Fatalf("expected exact symbol boost >= 10")
	}
	if computeIdentifierBoost(sample, "prefixh") < 5 {
		t.Fatalf("expected prefix symbol boost >= 5")
	}
	if computeIdentifierBoost(sample, "subsym") < 2 {
		t.Fatalf("expected substring symbol boost >= 2")
	}

	// LookupSymbol: empty, missing, exact, Receiver.Name substring, caller/callee/tests
	if res := idx.LookupSymbol("   "); res.Found {
		t.Fatalf("expected empty LookupSymbol not found")
	}
	if res := idx.LookupSymbol("NoSuchSymbolXYZ"); res.Found {
		t.Fatalf("expected missing LookupSymbol not found")
	}
	exact := idx.LookupSymbol("MintToken")
	if !exact.Found || len(exact.Callers) == 0 || len(exact.Callees) == 0 || len(exact.Tests) == 0 {
		t.Fatalf("unexpected exact LookupSymbol result: %+v", exact)
	}
	recv := idx.LookupSymbol("TokenManager.MintToken")
	if !recv.Found || len(recv.Matches) == 0 {
		t.Fatalf("expected Receiver.Name match, got %+v", recv)
	}
	sub := idx.LookupSymbol("token")
	if !sub.Found || len(sub.Matches) < 2 {
		t.Fatalf("expected multiple substring matches for token, got %+v", sub)
	}

	// Query with maxNodes <= 0 and empty query (without GodNodes -> uses SearchBM25 fallback)
	qEmpty := Query(g, "", 0)
	if len(qEmpty.MatchedNodes) == 0 || !strings.Contains(qEmpty.ContextSnippet, "Graph-Übersicht") {
		t.Fatalf("unexpected empty Query result: %+v", qEmpty)
	}
	// Query with maxNodes=5 overflowing direct matches (triggers directCap, 1-hop expansion, and top-up)
	qOverflow := Query(g, "token", 5)
	if len(qOverflow.MatchedNodes) != 5 {
		t.Fatalf("expected 5 matched nodes for overflowing Query, got %d", len(qOverflow.MatchedNodes))
	}
	// Query with empty query and GodNodes set
	gWithGod := &CodeGraphSummary{Nodes: nodes, Edges: edges, GodNodes: []GraphNode{nodes[0]}}
	if qGod := Query(gWithGod, "", 3); len(qGod.MatchedNodes) == 0 {
		t.Fatalf("expected matched nodes from GodNodes")
	}
	// formatQuerySnippet edge cases
	if got := formatQuerySnippet("q", nil, nil); got != "" {
		t.Fatalf("expected empty snippet for nil nodes")
	}
	if got := formatQuerySnippet("q", []GraphNode{{ID: "n1", Kind: "file", Subsystem: "s"}}, nil); !strings.Contains(got, "n1") {
		t.Fatalf("expected node without symbols in snippet, got %q", got)
	}

	// tokenizeQuery & package-level resolveNode & scoreNodeMatch
	if got := tokenizeQuery(""); got != nil {
		t.Fatalf("expected nil tokens for empty query")
	}
	toks := tokenizeQuery("a, foo; foo bar")
	if len(toks) != 2 || toks[0] != "foo" || toks[1] != "bar" {
		t.Fatalf("unexpected tokenizeQuery output: %v", toks)
	}
	if _, ok := resolveNode(g, "   "); ok {
		t.Fatalf("expected resolveNode empty false")
	}
	if _, ok := resolveNode(g, "does-not-exist-anywhere-zzz"); ok {
		t.Fatalf("expected resolveNode missing false")
	}
	if n, ok := resolveNode(g, "internal/auth/token_manager.go"); !ok || n.ID != "internal/auth/token_manager.go" {
		t.Fatalf("expected exact resolveNode hit, got %+v ok=%v", n, ok)
	}
	if n, ok := resolveNode(g, "token_helper.go"); !ok || n.ID != "internal/auth/token_helper.go" {
		t.Fatalf("expected suffix resolveNode hit, got %+v ok=%v", n, ok)
	}
	if n, ok := resolveNode(g, "MintToken"); !ok || n.ID != "internal/auth/token_manager.go" {
		t.Fatalf("expected symbol resolveNode hit, got %+v ok=%v", n, ok)
	}
	sc := scoreNodeMatch(nodes[0], "token auth", []string{"token", "auth"})
	if sc <= 0 {
		t.Fatalf("expected positive scoreNodeMatch, got %d", sc)
	}
}

func TestTracePathAndExplainMissingAndEdgeCases(t *testing.T) {
	// Nil & empty graphs
	if res := TracePath(nil, "a", "b"); res.Found {
		t.Fatalf("expected TracePath(nil) not found")
	}
	if _, ok := Explain(nil, "a"); ok {
		t.Fatalf("expected Explain(nil) not found")
	}
	empty := &CodeGraphSummary{}
	if _, ok := Explain(empty, "a"); ok {
		t.Fatalf("expected Explain(empty) not found")
	}

	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "a.go", File: "src/a.go", Label: "Alpha", Kind: "file", Degree: 1},
			{ID: "b.go", File: "src/b.go", Label: "Beta", Kind: "file", Degree: 1},
			{ID: "island.go", File: "src/island.go", Label: "Island", Kind: "file", Degree: 0},
		},
		Edges: []GraphEdge{
			{From: "a.go", To: "b.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		},
	}

	// Missing queries / nodes
	if res := TracePath(g, "", "b.go"); res.Found {
		t.Fatalf("expected empty fromQuery not found")
	}
	if res := TracePath(g, "missing-from-zzz", "b.go"); res.Found {
		t.Fatalf("expected missing from node not found")
	}
	if res := TracePath(g, "a.go", "missing-to-zzz"); res.Found {
		t.Fatalf("expected missing to node not found")
	}
	// Same node
	same := TracePath(g, "a.go", "a.go")
	if !same.Found || same.Hops != 0 || len(same.Nodes) != 1 {
		t.Fatalf("unexpected same-node TracePath: %+v", same)
	}
	// Undirected fallback (b -> a)
	undir := TracePath(g, "b.go", "a.go")
	if !undir.Found || undir.Hops != 1 {
		t.Fatalf("expected undirected fallback path, got %+v", undir)
	}
	// Disconnected node
	if disc := TracePath(g, "a.go", "island.go"); disc.Found {
		t.Fatalf("expected disconnected path not found, got %+v", disc)
	}

	// Explain missing / empty / case-insensitive label / BM25 fallback
	if _, ok := Explain(g, "   "); ok {
		t.Fatalf("expected Explain empty query false")
	}
	if _, ok := Explain(g, "nonexistent-node-zzz"); ok {
		t.Fatalf("expected Explain missing node false")
	}
	if exp, ok := Explain(g, "alpha"); !ok || exp.Node.ID != "a.go" {
		t.Fatalf("expected case-insensitive label Explain match, got %+v ok=%v", exp, ok)
	}
	if exp, ok := Explain(g, "isl"); !ok || exp.Node.ID != "island.go" {
		t.Fatalf("expected BM25 fallback Explain match, got %+v ok=%v", exp, ok)
	}
}

func TestSymlinkEscapeAndPathProtection(t *testing.T) {
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("TOP_SECRET_DATA"), 0o644); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("API_KEY=nope\n"), 0o644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	binFile := filepath.Join(root, "sub", "bin.dat")
	if err := os.WriteFile(binFile, []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	emptyFile := filepath.Join(root, "sub", "empty.go")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatalf("write empty: %v", err)
	}
	largeGo := filepath.Join(root, "sub", "large.go")
	var sb strings.Builder
	sb.WriteString("package sub\n\nimport \"fmt\"\n\n")
	for i := 0; i < 40; i++ {
		sb.WriteString("// padding comment line to exceed excerpt maxChars budget\n")
	}
	sb.WriteString("func ImportantTarget() {\n\tfmt.Println(\"hello\")\n}\n")
	if err := os.WriteFile(largeGo, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write large.go: %v", err)
	}

	// Symlinks: escape outside root, target protected .env, and dangling symlink
	escapeLink := filepath.Join(root, "escape.go")
	if err := os.Symlink(secretFile, escapeLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	envLink := filepath.Join(root, "env_link.go")
	if err := os.Symlink(filepath.Join(root, ".env"), envLink); err != nil {
		t.Fatalf("symlink .env: %v", err)
	}
	brokenLink := filepath.Join(root, "broken.go")
	if err := os.Symlink(filepath.Join(root, "nope.go"), brokenLink); err != nil {
		t.Fatalf("symlink broken: %v", err)
	}

	// packerReadSmartExcerpt checks
	for _, rel := range []string{
		"escape.go",
		"env_link.go",
		"broken.go",
		"../secret.txt",
		"/etc/passwd",
		".env",
		".zenit-graph/graph.json",
		"sub",
		"sub/bin.dat",
		"sub/empty.go",
	} {
		if got := packerReadSmartExcerpt(root, rel, []string{"secret"}, nil, 300); got != "" {
			t.Fatalf("packerReadSmartExcerpt(%q) expected empty, got %q", rel, got)
		}
	}
	if got := packerReadSmartExcerpt(root, "sub/large.go", nil, nil, 0); got != "" {
		t.Fatalf("expected empty excerpt for maxChars=0")
	}
	if got := packerReadSmartExcerpt(filepath.Join(root, ".git"), "sub/large.go", nil, nil, 300); got != "" {
		t.Fatalf("expected empty excerpt for protected rootPath")
	}
	// Large file triggers packerExtractSmartExcerpt & packerLooksLikeDecl
	excerpt := packerReadSmartExcerpt(root, "sub/large.go", []string{"importanttarget"}, []SymbolDef{{Name: "ImportantTarget", Line: 45}}, 260)
	if excerpt == "" || !strings.Contains(excerpt, "ImportantTarget") {
		t.Fatalf("expected smart excerpt containing ImportantTarget, got %q", excerpt)
	}
	if got := packerExtractSmartExcerpt("", nil, nil, 100); got != "" {
		t.Fatalf("unexpected excerpt for empty content: %q", got)
	}

	// contractReadSafeFile checks
	for _, rel := range []string{
		"escape.go",
		"env_link.go",
		"broken.go",
		"../secret.txt",
		".env",
		"sub",
		"sub/bin.dat",
		"sub/empty.go",
	} {
		if _, ok := contractReadSafeFile(root, rel); ok {
			t.Fatalf("contractReadSafeFile(%q) expected blocked", rel)
		}
	}
	if _, ok := contractReadSafeFile(filepath.Join(root, ".git"), "sub/large.go"); ok {
		t.Fatalf("contractReadSafeFile expected blocked for protected root")
	}
	if raw, ok := contractReadSafeFile(root, "sub/large.go"); !ok || len(raw) == 0 {
		t.Fatalf("contractReadSafeFile valid file failed")
	}
	if got := contractNodeFilePath(GraphNode{ID: "web::src/app.ts"}); got != "src/app.ts" {
		t.Fatalf("unexpected contractNodeFilePath: %q", got)
	}

	// packerFenceLang & packerAuthorityNorm
	langCases := map[string]string{
		"go": "go", "typescript": "ts", "javascript": "js", "python": "python",
		"rust": "rust", "sql": "sql", "markdown": "markdown", "yaml": "yaml", "json": "json",
	}
	for in, want := range langCases {
		if got := packerFenceLang(in, "x"); got != want {
			t.Fatalf("packerFenceLang(%q)=%q want %q", in, got, want)
		}
	}
	if got := packerFenceLang("", "comp.tsx"); got != "ts" {
		t.Fatalf("packerFenceLang tsx=%q want ts", got)
	}
	if got := packerFenceLang("", "notes.txt"); got != "txt" {
		t.Fatalf("packerFenceLang txt=%q want txt", got)
	}
	if got := packerAuthorityNorm(GraphNode{PageRank: 0.5, Degree: 0}, 1.0, 0); got != 0.5 {
		t.Fatalf("packerAuthorityNorm PR-only=%v", got)
	}
	if got := packerAuthorityNorm(GraphNode{PageRank: 0, Degree: 2}, 0, 4); got != 0.5 {
		t.Fatalf("packerAuthorityNorm Deg-only=%v", got)
	}
	if got := packerAuthorityNorm(GraphNode{}, 0, 0); got != 0 {
		t.Fatalf("packerAuthorityNorm zero=%v", got)
	}
}

func TestGraphResolversAndTSConfigs(t *testing.T) {
	// estimateTokenSavings all ranges
	if estimateTokenSavings(5) == "" || estimateTokenSavings(25) == "" ||
		estimateTokenSavings(100) == "" || estimateTokenSavings(300) == "" {
		t.Fatalf("expected non-empty token savings for all ranges")
	}

	// resolveTSImportWithConfigs
	fileSet := map[string]*parsedFile{
		"src/app/core/api.service.ts": {},
		"src/shared/index.ts":         {},
		"src/shared/util.ts":          {},
	}
	tsConfigs := []tsConfigInfo{
		{
			ConfigDir: "src",
			BaseDir:   "src",
			HasBase:   true,
			Mappings: []tsPathMapping{
				{prefix: "@shared", hasWild: false, targets: []string{"src/shared"}},
				{prefix: "@core/", hasWild: true, targets: []string{"src/app/core/*"}},
			},
		},
	}
	if got := resolveTSImportWithConfigs("src/app/main.ts", "", fileSet, tsConfigs); got != "" {
		t.Fatalf("expected empty for empty spec")
	}
	if got := resolveTSImportWithConfigs("src/app/main.ts", "@shared", fileSet, tsConfigs); got != "src/shared/index.ts" {
		t.Fatalf("exact alias got %q", got)
	}
	if got := resolveTSImportWithConfigs("src/app/main.ts", "@core/api.service", fileSet, tsConfigs); got != "src/app/core/api.service.ts" {
		t.Fatalf("wildcard alias got %q", got)
	}
	if got := resolveTSImportWithConfigs("src/app/main.ts", "shared/util", fileSet, tsConfigs); got != "src/shared/util.ts" {
		t.Fatalf("baseUrl fallback got %q", got)
	}
	if got := resolveTSImportWithConfigs("other/main.ts", "shared/util", fileSet, tsConfigs); got != "" {
		t.Fatalf("expected configDir mismatch to return empty, got %q", got)
	}

	// loadTSConfigs ordering with nested configs and extends
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "frontend", "app"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "tsconfig.base.json"), []byte(`{"compilerOptions":{"baseUrl":".","paths":{"@root/*":["src/*"]}}}`), 0o644); err != nil {
		t.Fatalf("write base tsconfig: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "frontend", "tsconfig.json"), []byte(`{"extends":"../tsconfig.base.json","compilerOptions":{"paths":{"@fe/*":["src/*"]}}}`), 0o644); err != nil {
		t.Fatalf("write frontend tsconfig: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "frontend", "app", "tsconfig.app.json"), []byte(`{"compilerOptions":{"paths":{"@app/*":["src/app/*"]}}}`), 0o644); err != nil {
		t.Fatalf("write app tsconfig: %v", err)
	}
	loadedCfgs := loadTSConfigs(root)
	if len(loadedCfgs) < 3 || loadedCfgs[0].ConfigDir != "frontend/app" {
		t.Fatalf("expected deepest tsconfig first, got %+v", loadedCfgs)
	}

	// resolvePythonImport
	pyFiles := map[string]*parsedFile{
		"pkg/__init__.py":    {},
		"pkg/utils.py":       {},
		"src/app/helpers.py": {},
	}
	if got := resolvePythonImport("pkg/main.py", ".utils.helper", pyFiles); got != "pkg/utils.py" {
		t.Fatalf("relative parent fallback got %q", got)
	}
	if got := resolvePythonImport("pkg/main.py", "app.helpers.fn", pyFiles); got != "src/app/helpers.py" {
		t.Fatalf("src/ parent fallback got %q", got)
	}
	if got := resolvePythonImport("pkg/main.py", "", pyFiles); got != "" {
		t.Fatalf("empty python spec should be empty")
	}

	// resolveRustImport & rustCrateSrcRoot
	if got := rustCrateSrcRoot("crates/core/src/lib.rs"); got != "crates/core/src" {
		t.Fatalf("rustCrateSrcRoot got %q", got)
	}
	if got := rustCrateSrcRoot("main.rs"); got != "src" {
		t.Fatalf("rustCrateSrcRoot fallback got %q", got)
	}
	rsFiles := map[string]*parsedFile{
		"crates/app/src/mod_a/child.rs": {},
		"crates/app/src/mod_a/mod.rs":   {},
		"crates/app/src/sibling.rs":     {},
		"crates/shared-core/src/lib.rs": {},
	}
	if got := resolveRustImport("crates/app/src/mod_a/mod.rs", "self::child", rsFiles); got != "crates/app/src/mod_a/child.rs" {
		t.Fatalf("self:: got %q", got)
	}
	if got := resolveRustImport("crates/app/src/mod_a/child.rs", "super::mod_a", rsFiles); got != "crates/app/src/mod_a/mod.rs" {
		t.Fatalf("super:: from fileStem got %q", got)
	}
	if got := resolveRustImport("crates/app/src/mod_a/mod.rs", "super::sibling", rsFiles); got != "crates/app/src/sibling.rs" {
		t.Fatalf("super:: from mod.rs got %q", got)
	}
	if got := resolveRustImport("crates/app/src/mod_a/mod.rs", "shared_core::Missing", rsFiles); got != "crates/shared-core/src/lib.rs" {
		t.Fatalf("cross-crate rust import got %q", got)
	}
	if got := resolveRustImport("crates/app/src/mod_a/mod.rs", "", rsFiles); got != "" {
		t.Fatalf("empty rust spec should be empty")
	}
}

func TestFederatedAPIConnectionsAndHelpers(t *testing.T) {
	// AnalyzeFederatedAPIConnections edge cases
	if got := AnalyzeFederatedAPIConnections(nil); got.Summary.TotalEndpoints != 0 {
		t.Fatalf("expected empty map for nil fed")
	}
	if got := AnalyzeFederatedAPIConnections(&FederatedGraphSummary{}); got.Summary.TotalEndpoints != 0 {
		t.Fatalf("expected empty map for empty fed")
	}
	unifiedOnly := &CodeGraphSummary{
		Nodes: []GraphNode{{ID: "route:GET /api/ping", Kind: "route", Label: "GET /api/ping"}},
	}
	if got := AnalyzeFederatedAPIConnections(&FederatedGraphSummary{Unified: unifiedOnly}); got.Summary.TotalBackendRoutes != 1 {
		t.Fatalf("expected 1 backend route for unified-only fed, got %+v", got.Summary)
	}

	// extractAPIGroup & apiEndpointStatusRank & sortAPICallers
	if got := extractAPIGroup("/"); got != "/" {
		t.Fatalf("extractAPIGroup(/) = %q", got)
	}
	if got := extractAPIGroup("/api/v1/orders/{id}"); got != "/api/v1/orders" {
		t.Fatalf("extractAPIGroup v1 = %q", got)
	}
	if got := extractAPIGroup("/api/users"); got != "/api/users" {
		t.Fatalf("extractAPIGroup users = %q", got)
	}
	if got := extractAPIGroup("/v2/items"); got != "/v2/items" {
		t.Fatalf("extractAPIGroup /v2/items = %q", got)
	}
	if got := extractAPIGroup("/health"); got != "/health" {
		t.Fatalf("extractAPIGroup /health = %q", got)
	}
	if apiEndpointStatusRank("broken_call") >= apiEndpointStatusRank("method_mismatch") ||
		apiEndpointStatusRank("method_mismatch") >= apiEndpointStatusRank("matched") ||
		apiEndpointStatusRank("matched") >= apiEndpointStatusRank("unused_route") ||
		apiEndpointStatusRank("unused_route") >= apiEndpointStatusRank("other") {
		t.Fatalf("unexpected apiEndpointStatusRank order")
	}
	callers := []APICallerInfo{
		{Layer: "web", File: "b.ts", Line: 10, Method: "POST"},
		{Layer: "web", File: "a.ts", Line: 20, Method: "GET"},
		{Layer: "web", File: "a.ts", Line: 10, Method: "POST"},
		{Layer: "web", File: "a.ts", Line: 10, Method: "GET"},
		{Layer: "admin", File: "c.ts", Line: 1, Method: "GET"},
	}
	sortAPICallers(callers)
	if callers[0].Layer != "admin" || callers[1].Method != "GET" || callers[1].Line != 10 {
		t.Fatalf("unexpected sortAPICallers order: %+v", callers)
	}

	// extractBackendHandlerQueryParams for Go (same pkg other file), TS/JS, Python, and inline JS handler
	root := t.TempDir()
	files := map[string]string{
		"srv/routes.go": `package srv
func register() {}
`,
		"srv/handlers.go": `package srv
func HandleSearch(w any, r any) {
	_ = r.URL.Query().Get("q")
	_ = r.FormValue("page")
	_ = c.Query("sort")
}
`,
		"srv/app.ts": `export function listItems(req, res) {
	const a = req.query.filter;
	const b = req.query['limit'];
	const { status: st, offset = 0, ...rest } = req.query;
	const h = c.req.query('lang');
}
class Ctrl {
	find(@Query('tag') tag: string) {}
}
app.get('/api/inline', (req, res) => {
	const x = req.query.inlineKey;
});
`,
		"srv/views.py": `def list_items(q: str = Query(None)):
    s = request.args.get('search')
    return s
`,
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "srv/routes.go", File: "srv/routes.go", Kind: "file", Language: "go"},
			{ID: "srv/handlers.go", File: "srv/handlers.go", Kind: "file", Language: "go"},
		},
	}
	cache := map[string][]byte{}
	goParams := extractBackendHandlerQueryParams(root, "srv/routes.go", 1, "s.HandleSearch", g, cache)
	for _, want := range []string{"page", "q", "sort"} {
		assertContains(t, goParams, want)
	}
	tsParams := extractBackendHandlerQueryParams(root, "srv/app.ts", 1, "listItems", g, cache)
	for _, want := range []string{"filter", "lang", "limit", "offset", "status"} {
		assertContains(t, tsParams, want)
	}
	nestParams := extractBackendHandlerQueryParams(root, "srv/app.ts", 7, "find", g, cache)
	assertContains(t, nestParams, "tag")
	inlineParams := extractBackendHandlerQueryParams(root, "srv/app.ts", 10, "", g, cache)
	assertContains(t, inlineParams, "inlineKey")
	pyParams := extractBackendHandlerQueryParams(root, "srv/views.py", 1, "list_items", g, cache)
	for _, want := range []string{"q", "search"} {
		assertContains(t, pyParams, want)
	}

	// buildAPIFlowSubgraph with empty endpoints and unified==nil federated layers
	if n, e := buildAPIFlowSubgraph(nil, nil, nil, false); len(n) != 0 || len(e) != 0 {
		t.Fatalf("expected empty subgraph")
	}
	layerGraph := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "src/page.ts", File: "src/page.ts", Kind: "file", Label: "page.ts"},
			{ID: "src/api.ts", File: "src/api.ts", Kind: "file", Label: "api.ts"},
		},
		Edges: []GraphEdge{
			{From: "src/page.ts", To: "src/api.ts", Relation: "IMPORTS", Confidence: "EXTRACTED"},
		},
	}
	fn, fe := buildAPIFlowSubgraph(
		[]APIEndpointConnection{
			{
				ID:     "GET /api/x",
				Method: "GET",
				Path:   "/api/x",
				Status: "matched",
				FrontendCallers: []APICallerInfo{
					{Layer: "web", File: "src/api.ts", Status: "matched"},
				},
			},
		},
		nil,
		[]apiLayerInput{{layerID: "web", graph: layerGraph}},
		true,
	)
	if len(fn) == 0 || len(fe) == 0 {
		t.Fatalf("expected populated federated flow subgraph, got nodes=%d edges=%d", len(fn), len(fe))
	}

	// Federated helpers: resolveCrossLayerImportTargets, readNPMPackageName, pickLayerRepresentativeNode, buildUnifiedGodNodes
	goTargetLayer := CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "pkg:internal/core", Kind: "package", Language: "go"},
			{ID: "internal/alt/x.go", File: "internal/alt/x.go", Kind: "file", Language: "go"},
		},
	}
	goTargetNodes := map[string]GraphNode{"pkg:internal/core": goTargetLayer.Nodes[0], "internal/alt/x.go": goTargetLayer.Nodes[1]}
	goExp := layerPackageExport{layerID: "be", pkgName: "example.com/be", lang: "go", modDir: ".", nsNodeID: "be::root"}
	if got := resolveCrossLayerImportTargets("example.com/be/internal/core", goExp, goTargetLayer, goTargetNodes, nil, nil); len(got) != 1 || got[0] != "be::pkg:internal/core" {
		t.Fatalf("go pkg resolve got %v", got)
	}
	if got := resolveCrossLayerImportTargets("example.com/be/internal/alt", goExp, goTargetLayer, goTargetNodes, nil, nil); len(got) != 1 || got[0] != "be::internal/alt/x.go" {
		t.Fatalf("go file fallback got %v", got)
	}
	if got := resolveCrossLayerImportTargets("example.com/be/internal/missing", goExp, goTargetLayer, goTargetNodes, nil, nil); len(got) != 1 || got[0] != "be::root" {
		t.Fatalf("go ns fallback got %v", got)
	}

	npmTargetNodes := map[string]GraphNode{
		"src/button.ts": {ID: "src/button.ts"},
		"src/index.ts":  {ID: "src/index.ts"},
	}
	npmExp := layerPackageExport{layerID: "ui", pkgName: "@acme/ui", lang: "typescript", npmMain: "src/index.js", nsNodeID: "ui::root"}
	if got := resolveCrossLayerImportTargets("@acme/ui/button", npmExp, CodeGraphSummary{}, npmTargetNodes, nil, nil); got[0] != "ui::src/button.ts" {
		t.Fatalf("npm subpath got %v", got)
	}
	symOwners := map[string][]string{"OrderBtn": {"src/button.ts"}}
	if got := resolveCrossLayerImportTargets("@acme/ui", npmExp, CodeGraphSummary{}, npmTargetNodes, symOwners, []string{"OrderBtn"}); got[0] != "ui::src/button.ts" {
		t.Fatalf("npm symbol import got %v", got)
	}
	if got := resolveCrossLayerImportTargets("@acme/ui", npmExp, CodeGraphSummary{}, npmTargetNodes, nil, nil); got[0] != "ui::src/index.ts" {
		t.Fatalf("npm main fallback got %v", got)
	}
	if got := resolveCrossLayerImportTargets("@acme/ui", layerPackageExport{layerID: "ui", pkgName: "@acme/ui", lang: "typescript", nsNodeID: "ui::root"}, CodeGraphSummary{}, map[string]GraphNode{}, nil, nil); got[0] != "ui::root" {
		t.Fatalf("npm ns fallback got %v", got)
	}

	pkgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@acme/web","main":"dist/index.js"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if got := readNPMPackageName(pkgDir); got != "@acme/web" {
		t.Fatalf("readNPMPackageName=%q", got)
	}
	if got := pickLayerRepresentativeNode(goTargetLayer, "go"); got != "pkg:internal/core" {
		t.Fatalf("pickLayerRepresentativeNode pkg=%q", got)
	}
	if got := pickLayerRepresentativeNode(CodeGraphSummary{Nodes: []GraphNode{{ID: "f.ts", Kind: "file", Language: "typescript"}}}, "typescript"); got != "f.ts" {
		t.Fatalf("pickLayerRepresentativeNode file=%q", got)
	}
	if got := pickLayerRepresentativeNode(CodeGraphSummary{Nodes: []GraphNode{{ID: "r1", Kind: "route"}}}, ""); got != "r1" {
		t.Fatalf("pickLayerRepresentativeNode first=%q", got)
	}
	if got := pickLayerRepresentativeNode(CodeGraphSummary{}, ""); got != "" {
		t.Fatalf("pickLayerRepresentativeNode empty=%q", got)
	}
	godsFallback := buildUnifiedGodNodes([]GraphNode{{ID: "b", Symbols: []string{"S1"}}, {ID: "a", Symbols: []string{"S1", "S2"}}})
	if len(godsFallback) != 2 || godsFallback[0].ID != "a" {
		t.Fatalf("buildUnifiedGodNodes fallback=%+v", godsFallback)
	}
	godsConnected := buildUnifiedGodNodes([]GraphNode{{ID: "c", Degree: 3}})
	if len(godsConnected) != 1 || godsConnected[0].ID != "c" {
		t.Fatalf("buildUnifiedGodNodes connected=%+v", godsConnected)
	}
}

func TestContractDriftCallgraphAndMiscHelpers(t *testing.T) {
	// contractExtractFrontendCalls with comments, .startsWith, extended /v1/ call, query params, request/response types
	tsSrc := `/* multi-line
comment /api/ignored
*/
/* single-line comment /api/ignored2 */ const a = 1;
// line comment /api/ignored3
if (req.url.startsWith('/api/skip')) {}
export class OrderApi {
  create(payload: CreateOrderDTO): Observable<OrderDTO> {
    const params = new HttpParams().set('dryRun', '1');
    const q = buildQuery({ status: 'open', const: true });
    return this.http.post<OrderDTO>('/v1/orders?region=eu', payload); // trailing comment
  }
}
`
	calls := contractExtractFrontendCalls("web/order.api.ts", []byte(tsSrc))
	if len(calls) == 0 {
		t.Fatalf("expected extended /v1/orders call extracted")
	}
	found := false
	for _, c := range calls {
		if c.normPath == "/v1/orders" {
			found = true
			if c.responseType != "OrderDTO" || c.requestType != "CreateOrderDTO" {
				t.Fatalf("unexpected inferred types: %+v", c)
			}
			assertContains(t, c.queryParams, "region")
			assertContains(t, c.queryParams, "dryRun")
			assertContains(t, c.queryParams, "status")
		}
	}
	if !found {
		t.Fatalf("missing /v1/orders in calls: %+v", calls)
	}
	if !isJSKeywordOrLiteral("undefined") || isJSKeywordOrLiteral("orderId") {
		t.Fatalf("unexpected isJSKeywordOrLiteral behavior")
	}
	if got := contractNormalizeFrontendAPIURL("relative/path"); got != "" {
		t.Fatalf("expected empty for relative URL")
	}
	if got := contractNormalizeFrontendAPIURL("/v1"); got != "" {
		t.Fatalf("expected empty for bare /v1")
	}
	if got := contractNormalizeFrontendAPIURL("/api/bad path"); got != "" {
		t.Fatalf("expected empty for malformed URL")
	}
	routes := []contractBackendRoute{{method: "POST", normPath: "/v1/orders"}}
	if matched := contractFindMatchingRoutes(calls[0], routes); len(matched) == 0 {
		t.Fatalf("expected contractFindMatchingRoutes match")
	}

	// callgraph.go helpers
	if got := resolveGoImportDir("example.com/m/pkg", "example.com/m"); got != "pkg" {
		t.Fatalf("resolveGoImportDir=%q", got)
	}
	if got := resolveGoImportDir("example.com/m", "example.com/m"); got != "." {
		t.Fatalf("resolveGoImportDir root=%q", got)
	}
	if got := resolveGoImportDir("other/pkg", "example.com/m"); got != "" {
		t.Fatalf("resolveGoImportDir other=%q", got)
	}
	if got := resolveGoImportDirMulti("example.com/sub/a", []goModuleInfo{{ModPath: "example.com/sub", Dir: "svc"}}); got != "svc/a" {
		t.Fatalf("resolveGoImportDirMulti=%q", got)
	}
	aliases := buildGoImportAliasMap(&parsedFile{Imports: []string{"example.com/m/internal/foo"}, ImportAliases: map[string]string{"f": "example.com/m/internal/foo"}}, "example.com/m", map[string]string{})
	if aliases["foo"] != "internal/foo" || aliases["f"] != "internal/foo" {
		t.Fatalf("unexpected aliases: %+v", aliases)
	}
	tsFiles := map[string]*parsedFile{
		"src/a.ts":                 {},
		"src/b.ts":                 {},
		"src/__tests__/a.test.ts":  {},
		"py/test_mod.py":           {},
		"py/mod.py":                {},
		"py/tests/other_test.py":   {},
		"py/other.py":              {},
		"py/tests/unique_test.py":  {},
		"somewhere/deep/unique.py": {},
	}
	if got := resolveAllTSImports(&parsedFile{RelPath: "src/a.ts", Imports: []string{"./b"}}, tsFiles); len(got) != 1 || got[0] != "src/b.ts" {
		t.Fatalf("resolveAllTSImports=%v", got)
	}
	if got := resolveTSTestTarget("src/__tests__/a.test.ts", tsFiles, nil); got != "src/a.ts" {
		t.Fatalf("resolveTSTestTarget __tests__=%q", got)
	}
	if got := resolvePythonTestTarget("py/test_mod.py", tsFiles, nil); got != "py/mod.py" {
		t.Fatalf("resolvePythonTestTarget same dir=%q", got)
	}
	if got := resolvePythonTestTarget("py/tests/other_test.py", tsFiles, nil); got != "py/other.py" {
		t.Fatalf("resolvePythonTestTarget parent dir=%q", got)
	}
	if got := resolvePythonTestTarget("py/tests/unique_test.py", tsFiles, map[string][]string{"unique.py": {"somewhere/deep/unique.py"}}); got != "somewhere/deep/unique.py" {
		t.Fatalf("resolvePythonTestTarget unique=%q", got)
	}
	if got := resolvePythonTestTarget("py/not_a_test.py", tsFiles, nil); got != "" {
		t.Fatalf("expected empty for non-test python file")
	}

	// arch_guard.go helpers
	if !matchArchGlob("internal/**/*.go", "internal/a/b/c.go") || matchArchGlob("internal/**/*.go", "web/a.ts") {
		t.Fatalf("unexpected matchArchGlob ** result")
	}
	if !matchArchGlob("internal/server/", "internal/server/http.go") || !matchArchGlob("internal/server/**", "internal/server") {
		t.Fatalf("unexpected trailing slash/wildcard glob")
	}
	if !matchArchGlob("exact.go", "exact.go") || matchArchGlob("", "x") {
		t.Fatalf("unexpected exact/empty glob")
	}
	if !archNodeHasExportedSymbols(GraphNode{Symbols: []string{" ", "ExportedFn"}}) ||
		archNodeHasExportedSymbols(GraphNode{Symbols: []string{"privateFn"}}) {
		t.Fatalf("unexpected archNodeHasExportedSymbols result")
	}
	if normalizeArchSeverity("critical") != "critical" || normalizeArchSeverity("info") != "info" ||
		normalizeArchSeverity("warning") != "warning" || normalizeArchSeverity("unknown") != "warning" {
		t.Fatalf("unexpected normalizeArchSeverity")
	}

	// gql.go helpers
	if !matchStringPattern("internal/server/http.go", "*.go") ||
		!matchStringPattern("internal/server/http.go", "internal/*") ||
		!matchStringPattern("internal/server/http.go", "*http.go") ||
		matchStringPattern("internal/server/http.go", "*foo*") {
		t.Fatalf("unexpected matchStringPattern results")
	}
	if normalizeGQLNumericKey("in_degree") != "indegree" ||
		normalizeGQLNumericKey("out_degree") != "outdegree" ||
		normalizeGQLNumericKey("churn") != "commits" ||
		normalizeGQLNumericKey("degree") != "degree" {
		t.Fatalf("unexpected normalizeGQLNumericKey")
	}
	if b, err := parseGQLBool("ja"); err != nil || !b {
		t.Fatalf("parseGQLBool ja failed")
	}
	if b, err := parseGQLBool("nein"); err != nil || b {
		t.Fatalf("parseGQLBool nein failed")
	}
	if _, err := parseGQLBool("maybe"); err == nil {
		t.Fatalf("expected parseGQLBool error")
	}
	for _, expr := range []string{">=2", "<=5", "!=3", "==4", ">1", "<9", "=7"} {
		if _, err := parseGQLNumeric(expr); err != nil {
			t.Fatalf("parseGQLNumeric(%q): %v", expr, err)
		}
	}
	if _, err := parseGQLNumeric(""); err == nil {
		t.Fatalf("expected error for empty numeric")
	}
	if _, err := parseGQLNumeric("abc"); err == nil {
		t.Fatalf("expected error for non-numeric")
	}

	// task_planner.go helpers
	cmds := plannerFallbackCommands([]plannerCandidate{
		{file: "a.go"}, {file: "b.ts"}, {file: "c.py"}, {file: "d.rs"},
	})
	for _, want := range []string{"go test -race ./...", "npm test", "pytest", "cargo test"} {
		assertContains(t, cmds, want)
	}
	md := plannerRenderMarkdown(TaskExecutionPlan{
		RiskLevel:         "medium",
		RiskScore:         50,
		CoChangeChecklist: []string{"other.go"},
		Steps: []TaskPlanStep{
			{Order: 1, Phase: "implement", File: "a.go", Subsystem: "core", Risk: "low", Action: "edit", Reason: "direct", KeySymbols: []string{"Run"}},
		},
		AffectedRoutes:  []string{"GET /api/x"},
		RecommendedCmds: []string{"go test ./..."},
	})
	if !strings.Contains(md, "Co-Change Checkliste") || !strings.Contains(md, "Graph-basierter Aufgabenplan") {
		t.Fatalf("unexpected plannerRenderMarkdown:\n%s", md)
	}

	// export.go empty & subsystem markdown
	for _, fmtName := range []string{"dot", "markdown", "mermaid"} {
		if res := ExportGraph(nil, ExportOptions{Format: fmtName}); res.Content == "" {
			t.Fatalf("expected non-empty empty export for %s", fmtName)
		}
	}
	expG := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "a.go", Label: "a.go", Kind: "file", Subsystem: "core", Degree: 1},
			{ID: "b.go", Label: "b.go", Kind: "file", Subsystem: "core", Degree: 1},
		},
		Edges: []GraphEdge{{From: "a.go", To: "b.go", Relation: "CALLS", Confidence: "EXTRACTED"}},
	}
	mdExp := ExportGraph(expG, ExportOptions{Format: "markdown", ClusterBy: "subsystem"})
	if !strings.Contains(mdExp.Content, "## Subsysteme") {
		t.Fatalf("expected Subsysteme section in markdown export:\n%s", mdExp.Content)
	}

	// callchain.go helper
	stepA := callChainStep{priority: 1, forward: true, edge: GraphEdge{Relation: "CALLS"}}
	stepB := callChainStep{priority: 2, forward: false, edge: GraphEdge{Relation: "IMPORTS"}}
	if !isBetterCallChainStep(stepA, stepB) {
		t.Fatalf("expected stepA better than stepB")
	}
	stepC := callChainStep{priority: 1, forward: false, edge: GraphEdge{Relation: "CALLS"}}
	if !isBetterCallChainStep(stepA, stepC) {
		t.Fatalf("expected forward step better")
	}
	stepD := callChainStep{priority: 1, forward: true, edge: GraphEdge{Relation: "DEFINES"}}
	if !isBetterCallChainStep(stepA, stepD) {
		t.Fatalf("expected CALLS < DEFINES")
	}

	// engine.go helpers
	eng := &Engine{}
	eng.recordRebuildError(nil)
	eng.recordRebuildError(errors.New("boom"))
	if eng.watcherStatus.LastError != "boom" {
		t.Fatalf("expected recorded error boom, got %q", eng.watcherStatus.LastError)
	}
	if got := eng.computeCacheHitRate(&CodeGraphSummary{BuildStats: &BuildStats{CacheHits: 3, CacheMisses: 1}}); got != 75 {
		t.Fatalf("computeCacheHitRate=%d want 75", got)
	}
	if got := clampPercent(-5); got != 0 {
		t.Fatalf("clampPercent(-5)=%d", got)
	}
	if got := clampPercent(150); got != 100 {
		t.Fatalf("clampPercent(150)=%d", got)
	}

	// similarity.go helpers
	for ext, want := range map[string]string{
		"a.py": "python", "a.sh": "shell", "a.yml": "yaml", "a.toml": "toml",
		"a.ts": "typescript", "a.js": "javascript", "a.rs": "rust", "a.go": "go",
		"a.cpp": "c", "a.txt": "",
	} {
		if got := similarityEffectiveLang("", ext); got != want {
			t.Fatalf("similarityEffectiveLang(%q)=%q want %q", ext, got, want)
		}
	}
	stripped := string(similarityStripComments([]byte("x := 1 // comment\n/* block */ y := 2\n")))
	if strings.Contains(stripped, "comment") || strings.Contains(stripped, "block") {
		t.Fatalf("comments not stripped: %q", stripped)
	}

	// parser.go parseGoWorkUseDirs & parseRustFile
	workFile := filepath.Join(t.TempDir(), "go.work")
	workContent := "go 1.24\nuse ./solo\nuse ( ./inline )\nuse ( ./multi1\n  ./multi2 )\nuse (\n  ./block1\n)\n"
	if err := os.WriteFile(workFile, []byte(workContent), 0o644); err != nil {
		t.Fatalf("write go.work: %v", err)
	}
	workDirs := parseGoWorkUseDirs(workFile)
	for _, want := range []string{"./solo", "./inline", "./multi1", "./multi2", "./block1"} {
		assertContains(t, workDirs, want)
	}
	pfRust := &parsedFile{RelPath: "src/lib.rs"}
	parseRustFile([]byte("use std::collections::HashMap;\nuse crate::foo::{self, Bar as B, *};\nuse crate::only::{*};\npub fn run() {}\n"), pfRust)
	// reRsUse expands braced group items without consuming trailing '::' before '{'.
	assertContains(t, pfRust.Imports, "crate::foo")
	assertContains(t, pfRust.Imports, "crate::foo::Bar")
	assertContains(t, pfRust.Imports, "crate::only")
}

func TestCodegraphAdditionalHelpers(t *testing.T) {
	tmp := t.TempDir()

	// watcher.go: computeRepoFingerprint, fingerprintsEqual, diffFingerprintCount
	if _, err := computeRepoFingerprint(filepath.Join(tmp, ".git")); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath, got %v", err)
	}
	if _, err := computeRepoFingerprint(filepath.Join(tmp, "missing")); err == nil {
		t.Fatalf("expected error for missing fingerprint dir")
	}
	plain := filepath.Join(tmp, "plain.go")
	if err := os.WriteFile(plain, []byte("package p\n"), 0o644); err != nil {
		t.Fatalf("write plain: %v", err)
	}
	if _, err := computeRepoFingerprint(plain); err == nil {
		t.Fatalf("expected error for file root")
	}
	fpDir := filepath.Join(tmp, "fp")
	for rel, content := range map[string]string{
		"main.go":                 "package main\n",
		"skip.min.js":             "var x=1;",
		"app.map":                 "{}",
		"img.png":                 "png",
		"node_modules/a/index.js": "x",
		".env":                    "SECRET=1",
		"ignored/file.go":         "package ignored\n",
		".agentignore":            "ignored/\n",
		"package-lock.json":       "{}",
		"docs/unknown.xyz":        "nope",
	} {
		full := filepath.Join(fpDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	fp1, err := computeRepoFingerprint(fpDir)
	if err != nil {
		t.Fatalf("computeRepoFingerprint: %v", err)
	}
	if fp1.FileCount != 1 {
		t.Fatalf("expected only main.go counted, got %d (%v)", fp1.FileCount, fp1.Files)
	}
	if !fingerprintsEqual(fp1, fp1) {
		t.Fatalf("expected identical fingerprints equal")
	}
	fp2 := repoFingerprint{FileCount: 1, XorHash: fp1.XorHash, SumHash: fp1.SumHash, Files: map[string]uint64{"other.go": 9}}
	if fingerprintsEqual(fp1, fp2) {
		t.Fatalf("expected different file map unequal")
	}
	if diff := diffFingerprintCount(fp1, fp2); diff != 2 {
		t.Fatalf("expected diff=2, got %d", diff)
	}

	// git_diff_arch.go: archDiffParseNameStatus
	rawStatus := strings.Join([]string{
		"",
		"malformed",
		"A\tnew.go",
		"M\tmod.go",
		"T\ttype.go",
		"U\tmerge.go",
		"D\tdel.go",
		"R100\tsame.go\tsame.go",
		"R090\told.go\trenamed.go",
		"C080\tsrc.go\tcopied.go",
	}, "\n")
	ns := archDiffParseNameStatus(rawStatus)
	if ns["new.go"] != "added" || ns["mod.go"] != "modified" || ns["type.go"] != "modified" ||
		ns["merge.go"] != "modified" || ns["del.go"] != "deleted" || ns["same.go"] != "modified" ||
		ns["old.go"] != "deleted" || ns["renamed.go"] != "added" || ns["copied.go"] != "added" {
		t.Fatalf("unexpected archDiffParseNameStatus: %+v", ns)
	}

	// task_planner.go: plannerSubTier & plannerSortPhaseCandidates cycle handling
	if plannerSubTier(plannerCandidate{phase: phaseTypesContracts, file: "schema.sql"}) != 0 ||
		plannerSubTier(plannerCandidate{phase: phaseTypesContracts, file: "types.go", node: GraphNode{Language: "go"}}) != 1 ||
		plannerSubTier(plannerCandidate{phase: phaseTypesContracts, file: "dto.ts", node: GraphNode{Language: "typescript"}}) != 2 ||
		plannerSubTier(plannerCandidate{phase: phaseFrontendUI, file: "api.service.ts"}) != 0 ||
		plannerSubTier(plannerCandidate{phase: phaseFrontendUI, file: "app.store.ts"}) != 1 ||
		plannerSubTier(plannerCandidate{phase: phaseFrontendUI, file: "page.component.ts"}) != 2 ||
		plannerSubTier(plannerCandidate{phase: phaseFrontendUI, file: "util.ts"}) != 3 ||
		plannerSubTier(plannerCandidate{phase: phaseBackendDomain, file: "svc.go"}) != 0 {
		t.Fatalf("unexpected plannerSubTier values")
	}
	cycleGroup := []plannerCandidate{
		{nodeID: "a", file: "a.ts", phase: phaseFrontendUI, relevanceScore: 2},
		{nodeID: "b", file: "b.ts", phase: phaseFrontendUI, relevanceScore: 1},
	}
	sortedCycle := plannerSortPhaseCandidates(cycleGroup, map[string]map[string]bool{
		"a": {"b": true},
		"b": {"a": true},
	})
	if len(sortedCycle) != 2 {
		t.Fatalf("expected 2 cycle-sorted candidates, got %d", len(sortedCycle))
	}

	// parser.go: extractReceiverTypeName
	if extractReceiverTypeName(&ast.StarExpr{X: &ast.Ident{Name: "Svc"}}) != "Svc" ||
		extractReceiverTypeName(&ast.IndexExpr{X: &ast.Ident{Name: "Box"}}) != "Box" ||
		extractReceiverTypeName(&ast.IndexListExpr{X: &ast.Ident{Name: "Pair"}}) != "Pair" ||
		extractReceiverTypeName(&ast.BasicLit{}) != "" {
		t.Fatalf("unexpected extractReceiverTypeName result")
	}

	// multi_project.go: impactRiskLevelFromScore, splitFederatedNodeID, resolveFederatedImpactSeeds
	if impactRiskLevelFromScore(80) != "critical" || impactRiskLevelFromScore(60) != "high" ||
		impactRiskLevelFromScore(30) != "medium" || impactRiskLevelFromScore(10) != "low" {
		t.Fatalf("unexpected impactRiskLevelFromScore")
	}
	if lid, raw := splitFederatedNodeID("web::src/a.ts"); lid != "web" || raw != "src/a.ts" {
		t.Fatalf("splitFederatedNodeID=%q,%q", lid, raw)
	}
	if lid, raw := splitFederatedNodeID("plain.go"); lid != "" || raw != "plain.go" {
		t.Fatalf("splitFederatedNodeID plain=%q,%q", lid, raw)
	}
	fedGraph := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "api::internal/orders/handler.go", File: "internal/orders/handler.go", Label: "handler.go", Kind: "file", Symbols: []string{"OrderHandler"}},
			{ID: "api::route:GET /api/orders", Label: "GET /api/orders", Kind: "route"},
		},
	}
	if got := resolveFederatedImpactSeeds(nil, "x"); got != nil {
		t.Fatalf("expected nil seeds for nil graph")
	}
	if got := resolveFederatedImpactSeeds(fedGraph, "API::INTERNAL/ORDERS/HANDLER.GO"); len(got) != 1 {
		t.Fatalf("case-insensitive seed failed: %v", got)
	}
	if got := resolveFederatedImpactSeeds(fedGraph, "internal/orders/handler.go"); len(got) != 1 {
		t.Fatalf("suffix seed failed: %v", got)
	}
	if got := resolveFederatedImpactSeeds(fedGraph, "api:GET /api/orders"); len(got) != 1 {
		t.Fatalf("route seed failed: %v", got)
	}
	if got := resolveFederatedImpactSeeds(fedGraph, "handler.go"); len(got) != 1 {
		t.Fatalf("label/file seed failed: %v", got)
	}
	if got := resolveFederatedImpactSeeds(fedGraph, "OrderHandler"); len(got) != 1 {
		t.Fatalf("fuzzy symbol seed failed: %v", got)
	}

	// gql.go: normalizeGQLSort
	for alias, want := range map[string]string{
		"pr": "pagerank", "deg": "degree", "in_degree": "indegree",
		"out_degree": "outdegree", "comp": "complexity", "commits": "churn", "label": "name",
	} {
		if got, ok := normalizeGQLSort(alias); !ok || got != want {
			t.Fatalf("normalizeGQLSort(%q)=%q,%v want %q,true", alias, got, ok, want)
		}
	}
	if _, ok := normalizeGQLSort("nope"); ok {
		t.Fatalf("expected false for unknown sort")
	}

	// api_connections.go: extractInlineRouteSnippet edge cases
	if got := extractInlineRouteSnippet("line1\nline2", 0); got != "" {
		t.Fatalf("expected empty for line 0")
	}
	if got := extractInlineRouteSnippet("line1\nline2", 99); got != "" {
		t.Fatalf("expected empty for out-of-range line")
	}
	if got := extractInlineRouteSnippet("app.get('/x', () => {\n  const a = 1;", 1); !strings.Contains(got, "const a = 1") {
		t.Fatalf("expected unclosed fallback snippet, got %q", got)
	}

	// federated.go: helpers
	if m, p := splitRouteString(""); m != "" || p != "" {
		t.Fatalf("unexpected empty splitRouteString")
	}
	if m, p := splitRouteString("/only/path"); m != "" || p != "/only/path" {
		t.Fatalf("unexpected path-only splitRouteString: %q %q", m, p)
	}
	if !isClientLikeRole("frontend") || isClientLikeRole("backend") {
		t.Fatalf("unexpected isClientLikeRole")
	}
	if !isCrossLayerScannableLanguage("go") || isCrossLayerScannableLanguage("markdown") {
		t.Fatalf("unexpected isCrossLayerScannableLanguage")
	}
	cloned := cloneGraphSummary(&CodeGraphSummary{
		Languages:  map[string]int{"go": 1},
		Subsystems: []GraphSubsystem{{Name: "a", TopNodes: []string{"n1"}}},
		GodNodes:   []GraphNode{{ID: "n1"}},
		Nodes:      []GraphNode{{ID: "n1"}},
		Edges:      []GraphEdge{{From: "n1", To: "n1"}},
	})
	if cloned.Languages["go"] != 1 || len(cloned.Subsystems[0].TopNodes) != 1 {
		t.Fatalf("cloneGraphSummary mismatch")
	}
	metaDir := t.TempDir()
	if name, main := readNPMPackageMeta(metaDir); name != "" || main != "" {
		t.Fatalf("expected empty meta when package.json missing")
	}
	if err := os.WriteFile(filepath.Join(metaDir, "package.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatalf("write bad package.json: %v", err)
	}
	if name, main := readNPMPackageMeta(metaDir); name != "" || main != "" {
		t.Fatalf("expected empty meta for corrupt package.json")
	}
	if err := os.WriteFile(filepath.Join(metaDir, "package.json"), []byte(`{"name":"pkg","module":"esm/index.js"}`), 0o644); err != nil {
		t.Fatalf("write module package.json: %v", err)
	}
	if name, main := readNPMPackageMeta(metaDir); name != "pkg" || main != "esm/index.js" {
		t.Fatalf("unexpected module meta: %q %q", name, main)
	}

	// bg_intel.go: resolveWorkspaceIDForRoot nil/empty
	var nilEng *Engine
	if got := nilEng.resolveWorkspaceIDForRoot(tmp, ""); got != "" {
		t.Fatalf("expected empty for nil engine")
	}
	if got := (&Engine{}).resolveWorkspaceIDForRoot("", ""); got != "" {
		t.Fatalf("expected empty for nil store")
	}

	// callchain.go: buildCallChainPath with missing node, empty relation, reverse edge
	ccIdx := BuildIndex(&CodeGraphSummary{Nodes: []GraphNode{{ID: "n1", Label: "N1"}}})
	ccPath := buildCallChainPath(ccIdx, []string{"n1", "ghost"}, []GraphEdge{{From: "ghost", To: "n1", Relation: ""}}, false)
	if !strings.Contains(ccPath.Summary, "<--[LINK]--") {
		t.Fatalf("expected reverse LINK edge in callchain summary, got %q", ccPath.Summary)
	}
}

func TestCodegraphCoverageBoosters(t *testing.T) {
	tmp := t.TempDir()

	// 1. graph.go: RenderPromptGraphBlock fallback to Query subgraph when PackContext finds no files.
	routeOnlyRoot := filepath.Join(tmp, "route-only")
	if err := os.MkdirAll(routeOnlyRoot, 0o755); err != nil {
		t.Fatalf("mkdir routeOnlyRoot: %v", err)
	}
	routeOnly := &CodeGraphSummary{
		RootPath:       routeOnlyRoot,
		NodeCount:      2,
		EdgeCount:      1,
		SubsystemCount: 1,
		Nodes: []GraphNode{
			{ID: "route:GET /api/orders", Label: "GET /api/orders", Kind: "route", Subsystem: "api", Symbols: []string{"OrdersRoute"}, Degree: 1},
			{ID: "pkg:internal/orders", Label: "orders", Kind: "package", Subsystem: "orders", Degree: 1},
		},
		Edges: []GraphEdge{
			{From: "pkg:internal/orders", To: "route:GET /api/orders", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
		},
	}
	if _, _, err := WriteArtifacts(routeOnlyRoot, routeOnly); err != nil {
		t.Fatalf("WriteArtifacts routeOnly: %v", err)
	}
	fallbackBlock := RenderPromptGraphBlock(routeOnlyRoot, "OrdersRoute", 2000)
	if !strings.Contains(fallbackBlock, "Relevanter Subgraph zur Aufgabe") {
		t.Fatalf("expected subgraph fallback in prompt block, got:\n%s", fallbackBlock)
	}

	// 2. federated.go & multi_project.go: two layers with pre-written Analytics, hotspots, co-changes, and route prefix links.
	beDir := filepath.Join(tmp, "be")
	feDir := filepath.Join(tmp, "fe")
	for _, d := range []string{beDir, feDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	beGraph := &CodeGraphSummary{
		RootPath:       beDir,
		FileCount:      1,
		NodeCount:      2,
		EdgeCount:      2,
		SubsystemCount: 1,
		Languages:      map[string]int{"go": 1},
		Nodes: []GraphNode{
			{ID: "srv/orders.go", File: "srv/orders.go", Label: "orders.go", Kind: "file", Language: "go", Subsystem: "srv", Degree: 2},
			{ID: "route:GET /api/orders/{id}", Label: "GET /api/orders/{id}", Kind: "route", Subsystem: "api", Degree: 1},
		},
		Edges: []GraphEdge{
			{From: "srv/orders.go", To: "route:GET /api/orders/{id}", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			// duplicate INFERRED edge overridden by EXTRACTED edge exercises addUnifiedEdge merge
			{From: "srv/orders.go", To: "route:GET /api/orders/{id}", Relation: "ROUTES_TO", Confidence: "INFERRED"},
		},
		Analytics: &GraphAnalytics{
			Hotspots: []GitHotspot{
				{NodeID: "srv/orders.go", File: "srv/orders.go", CommitCount: 10, HotspotScore: 80},
				{NodeID: "srv/orders.go", File: "srv/orders.go", Subsystem: "srv", CommitCount: 4, HotspotScore: 40},
			},
			CoChanges: []CoChangePair{
				{FileA: "srv/orders.go", FileB: "srv/orders.go", CoCommits: 3, Confidence: 0.7},
			},
		},
	}
	feGraph := &CodeGraphSummary{
		RootPath:       feDir,
		FileCount:      1,
		NodeCount:      2,
		EdgeCount:      2,
		SubsystemCount: 1,
		Languages:      map[string]int{"typescript": 1},
		Nodes: []GraphNode{
			{ID: "src/orders.api.ts", File: "src/orders.api.ts", Label: "orders.api.ts", Kind: "file", Language: "typescript", Subsystem: "src", Degree: 1},
			{ID: "route:GET /api/orders", Label: "GET /api/orders", Kind: "route", Subsystem: "web", Degree: 1},
		},
		Edges: []GraphEdge{
			{From: "src/orders.api.ts", To: "route:GET /api/orders", Relation: "CALLS", Confidence: "INFERRED"},
			{From: "src/orders.api.ts", To: "route:GET /api/orders/export", Relation: "REFERENCES", Confidence: "INFERRED"},
		},
	}
	if _, _, err := WriteArtifacts(beDir, beGraph); err != nil {
		t.Fatalf("WriteArtifacts be: %v", err)
	}
	if _, _, err := WriteArtifacts(feDir, feGraph); err != nil {
		t.Fatalf("WriteArtifacts fe: %v", err)
	}
	ws := config.Workspace{
		ID:   "shop",
		Name: "Shop",
		Path: tmp,
		Layers: []config.LayerConfig{
			{ID: "api", Name: "API", Role: "backend", Path: beDir},
			{ID: "web", Name: "Web", Role: "frontend", Path: feDir},
		},
	}
	fed, err := BuildFederatedGraph(ws, nil)
	if err != nil {
		t.Fatalf("BuildFederatedGraph: %v", err)
	}
	if fed.Unified == nil || fed.Unified.NodeCount < 4 {
		t.Fatalf("unexpected federated unified graph: %+v", fed.Unified)
	}

	// BuildMultiWorkspaceGraph edge cases & multi-layer path
	if _, err := BuildMultiWorkspaceGraph(nil, nil); err == nil {
		t.Fatalf("expected error for empty workspaces slice")
	}
	if _, err := BuildMultiWorkspaceGraph([]config.Workspace{{ID: "bad", Path: filepath.Join(tmp, ".git")}}, nil); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for protected workspace")
	}
	mp, err := BuildMultiWorkspaceGraph([]config.Workspace{
		ws,
		{ID: "shop-dup", Name: "", Path: beDir}, // empty name + duplicate path skipped
		{ID: "", Name: "Extra", Path: routeOnlyRoot},
	}, nil)
	if err != nil {
		t.Fatalf("BuildMultiWorkspaceGraph: %v", err)
	}
	if mp.Unified == nil || mp.Unified.NodeCount == 0 {
		t.Fatalf("expected populated multi-workspace graph")
	}

	// 3. bench.go: benchBuildGraphWithCache across Python, Rust, SQL, and Markdown
	polyDir := filepath.Join(tmp, "poly")
	polyFiles := map[string]string{
		"go.mod":         "module example.com/poly\n\ngo 1.24.0\n",
		"py/a.py":        "from .b import helper\n",
		"py/b.py":        "def helper():\n    return 1\n",
		"src/lib.rs":     "pub mod sub;\n",
		"src/sub.rs":     "pub fn run() {}\n",
		"db/001.sql":     "CREATE TABLE users (id TEXT PRIMARY KEY);\n",
		"db/002.sql":     "CREATE TABLE notes (user_id TEXT REFERENCES users(id));\n",
		"docs/readme.md": "See [lib](../src/lib.rs) and `sub.rs`.\n",
	}
	for rel, content := range polyFiles {
		full := filepath.Join(polyDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir poly: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write poly %s: %v", rel, err)
		}
	}
	if pg, _, err := benchBuildGraphWithCache(polyDir, nil); err != nil || pg.NodeCount == 0 {
		t.Fatalf("benchBuildGraphWithCache failed: err=%v g=%+v", err, pg)
	}

	// 4. refactor_preview.go: refactorLocateDefinition tie-breakers
	tieGraph := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "pkg/z_test.go", File: "pkg/z_test.go", Kind: "file", Symbols: []string{"Target"}, PageRank: 0.9},
			{ID: "pkg/b.go", File: "pkg/b.go", Kind: "file", SymbolDefs: []SymbolDef{{Name: "Target", Exported: false, Line: 20}}, PageRank: 0.1},
			{ID: "pkg/a.go", File: "pkg/a.go", Kind: "file", SymbolDefs: []SymbolDef{{Name: "Target", Exported: true, Line: 30}}, PageRank: 0.2},
			{ID: "pkg/c.go", File: "pkg/c.go", Kind: "file", SymbolDefs: []SymbolDef{{Name: "Target", Exported: true, Line: 10}}, PageRank: 0.5},
			{ID: "pkg/d.go", File: "pkg/d.go", Kind: "file", SymbolDefs: []SymbolDef{{Name: "Target", Exported: true, Line: 5}}, PageRank: 0.5},
		},
	}
	loc := refactorLocateDefinition(tieGraph, "Target")
	if !loc.found || loc.file != "pkg/c.go" {
		t.Fatalf("unexpected refactorLocateDefinition winner: %+v", loc)
	}

	// 5. parser.go: collectGoTypeRefs composite AST expressions
	var refs []string
	collectGoTypeRefs(&ast.MapType{Key: &ast.Ident{Name: "KeyType"}, Value: &ast.Ident{Name: "ValType"}}, &refs)
	collectGoTypeRefs(&ast.ChanType{Value: &ast.Ident{Name: "MsgType"}}, &refs)
	collectGoTypeRefs(&ast.Ellipsis{Elt: &ast.Ident{Name: "ArgType"}}, &refs)
	collectGoTypeRefs(&ast.IndexExpr{X: &ast.Ident{Name: "Box"}, Index: &ast.Ident{Name: "Elem"}}, &refs)
	collectGoTypeRefs(&ast.IndexListExpr{X: &ast.Ident{Name: "Pair"}, Indices: []ast.Expr{&ast.Ident{Name: "First"}, &ast.Ident{Name: "Second"}}}, &refs)
	collectGoTypeRefs(&ast.FuncType{
		Params:  &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "InType"}}}},
		Results: &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "OutType"}}}},
	}, &refs)
	collectGoTypeRefs(&ast.StructType{Fields: &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "FieldType"}}}}}, &refs)
	collectGoTypeRefs(&ast.InterfaceType{Methods: &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "IfaceType"}}}}}, &refs)
	for _, want := range []string{"KeyType", "ValType", "MsgType", "ArgType", "Box", "Elem", "Pair", "First", "Second", "InType", "OutType", "FieldType", "IfaceType"} {
		assertContains(t, refs, want)
	}

	// 6. context_packer.go: packerScoreSmartTokens SymbolDefs-only match
	if sc := packerScoreSmartTokens(GraphNode{SymbolDefs: []SymbolDef{{Name: "ExactDef"}, {Name: "PrefDefHelper"}}}, []string{"exactdef", "prefdef"}); sc < 30 {
		t.Fatalf("expected high SymbolDefs-only score, got %v", sc)
	}

	// 7. bench.go: computeBenchmarkGrade & protected root error
	if computeBenchmarkGrade(50, 500, 500) != "S" ||
		computeBenchmarkGrade(150, 3000, 3000) != "A" ||
		computeBenchmarkGrade(500, 9000, 9000) != "B" ||
		computeBenchmarkGrade(1500, 9000, 9000) != "C" {
		t.Fatalf("unexpected computeBenchmarkGrade results")
	}
	if _, err := BenchmarkEngine(filepath.Join(tmp, ".git")); err == nil {
		t.Fatalf("expected BenchmarkEngine error for protected path")
	}

	// 8. export.go: clampExportMaxNodes & focused truncated slice
	if clampExportMaxNodes(0) != exportDefaultMaxNodes ||
		clampExportMaxNodes(1) != exportMinMaxNodes ||
		clampExportMaxNodes(999) != exportMaxMaxNodes ||
		clampExportMaxNodes(20) != 20 {
		t.Fatalf("unexpected clampExportMaxNodes results")
	}
	chainNodes := make([]GraphNode, 7)
	chainEdges := make([]GraphEdge, 6)
	for i := range chainNodes {
		chainNodes[i] = GraphNode{ID: "n" + string(rune('0'+i)), Label: "N", Kind: "file", Subsystem: "s", Degree: 1}
		if i > 0 {
			chainEdges[i-1] = GraphEdge{From: chainNodes[i-1].ID, To: chainNodes[i].ID, Relation: "CALLS", Confidence: "EXTRACTED"}
		}
	}
	truncExp := ExportGraph(&CodeGraphSummary{Nodes: chainNodes, Edges: chainEdges}, ExportOptions{
		Format:    "dot",
		Focus:     "n0",
		MaxHops:   4,
		MaxNodes:  5,
		ClusterBy: "none",
		Relations: []string{"CALLS"},
	})
	if !truncExp.Truncated || truncExp.NodeCount != 5 {
		t.Fatalf("expected truncated focused export with 5 nodes, got %+v", truncExp)
	}

	// 9. refactor_preview.go: same-file line tie-breaker
	lineTie := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "pkg/x.go", File: "pkg/x.go", Kind: "file", SymbolDefs: []SymbolDef{
				{Name: "Dup", Exported: true, Line: 20},
				{Name: "Dup", Exported: true, Line: 5},
			}},
		},
	}
	if l := refactorLocateDefinition(lineTie, "Dup"); !l.found || l.line != 5 {
		t.Fatalf("expected line 5 winner, got %+v", l)
	}

	// 10. multi_project.go: sanitizeMultiProjectID empty fallback & duplicate ID suffix
	dupMP, err := BuildMultiWorkspaceGraph([]config.Workspace{
		{ID: "!!!", Name: "   ", Path: beDir},
		{ID: "!!!", Name: "   ", Path: feDir},
	}, nil)
	if err != nil || len(dupMP.Layers) != 2 {
		t.Fatalf("expected 2 deduplicated layers, err=%v layers=%d", err, len(dupMP.Layers))
	}

	// 11. bench.go: BenchmarkEngine validation & stale cache retry path
	if _, err := BenchmarkEngine(""); err == nil {
		t.Fatalf("expected BenchmarkEngine error for empty rootPath")
	}
	notDirBench := filepath.Join(tmp, "notdir.txt")
	if err := os.WriteFile(notDirBench, []byte("x"), 0o644); err != nil {
		t.Fatalf("write notdir: %v", err)
	}
	if _, err := BenchmarkEngine(notDirBench); err == nil {
		t.Fatalf("expected BenchmarkEngine error for file rootPath")
	}
	if err := os.MkdirAll(filepath.Join(polyDir, graphDirName), 0o755); err != nil {
		t.Fatalf("mkdir poly cache: %v", err)
	}
	if err := os.WriteFile(filepath.Join(polyDir, graphDirName, cacheFileName), []byte(`{"version":1,"entries":{}}`), 0o644); err != nil {
		t.Fatalf("write stale cache: %v", err)
	}
	if rep, err := BenchmarkEngine(polyDir); err != nil || rep.TotalFiles == 0 {
		t.Fatalf("BenchmarkEngine(polyDir) failed: err=%v rep=%+v", err, rep)
	}

	// 12. gql.go: tokenizeGQL quoted & escaped strings
	gqlToks, err := tokenizeGQL(`label="a\"b" path='src/c.go'`)
	if err != nil || len(gqlToks) != 2 || gqlToks[0] != `label=a"b` {
		t.Fatalf("unexpected tokenizeGQL output: toks=%v err=%v", gqlToks, err)
	}

	// 13. context_packer.go: tight token budget triggers excerpt truncation branch
	if pg, err := BuildGraph(polyDir); err == nil {
		_ = PackContext(pg, polyDir, ContextPackRequest{
			Task:            "helper run lib",
			MaxTokens:       260,
			MaxFiles:        5,
			IncludeSnippets: true,
			IncludeTests:    true,
		})
	}
}

func TestParseRustUseGroupExpansion(t *testing.T) {
	pf := &parsedFile{RelPath: "src/lib.rs"}
	src := strings.Join([]string{
		"use std::collections::{HashMap, HashSet};",
		"use crate::foo::{self, Bar as B, *};",
		"use crate::only::{*};",
		"pub(crate) use crate::{alpha, beta as b};",
		"use crate::glob::*;",
		"use crate::single::Item;",
		"pub fn run() {}",
	}, "\n")
	parseRustFile([]byte(src), pf)

	want := []string{
		"crate::foo",
		"crate::foo::Bar",
		"crate::only",
		"crate::alpha",
		"crate::beta",
		"crate::glob",
		"crate::single::Item",
	}
	if len(pf.Imports) != len(want) {
		t.Fatalf("got imports %v, want %v", pf.Imports, want)
	}
	for i := range want {
		if pf.Imports[i] != want[i] {
			t.Fatalf("imports[%d] = %q, want %q (all: %v)", i, pf.Imports[i], want[i], pf.Imports)
		}
	}
}
