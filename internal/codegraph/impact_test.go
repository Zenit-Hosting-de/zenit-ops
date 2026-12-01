package codegraph

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGitTestCmd(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func writeTestFile(t *testing.T, base, rel, content string) {
	t.Helper()
	full := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestCollectGitIntel_AndApplyGitIntel(t *testing.T) {
	// Non-git directory should gracefully return empty intel without panic or error.
	nonGitDir := t.TempDir()
	emptyIntel := CollectGitIntel(nonGitDir, 50)
	if emptyIntel.HeadSHA != "" {
		t.Fatalf("expected empty HeadSHA for non-git dir, got %q", emptyIntel.HeadSHA)
	}
	if emptyIntel.FileStats == nil || emptyIntel.CoChanges == nil {
		t.Fatalf("expected non-nil maps/slices for non-git dir")
	}

	repoDir := t.TempDir()
	runGitTestCmd(t, repoDir, nil, "init")
	runGitTestCmd(t, repoDir, nil, "config", "user.name", "Alice")
	runGitTestCmd(t, repoDir, nil, "config", "user.email", "alice@example.com")

	aliceEnv := []string{
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com",
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com",
	}
	bobEnv := []string{
		"GIT_AUTHOR_NAME=Bob", "GIT_AUTHOR_EMAIL=bob@example.com",
		"GIT_COMMITTER_NAME=Bob", "GIT_COMMITTER_EMAIL=bob@example.com",
	}

	// Commit 1: api.go + client.ts + readme.md
	writeTestFile(t, repoDir, "api.go", "package app\nfunc HandleV1() {}\n")
	writeTestFile(t, repoDir, "client.ts", "export function callApiV1() {}\n")
	writeTestFile(t, repoDir, "README.md", "# Demo\n")
	runGitTestCmd(t, repoDir, aliceEnv, "add", ".")
	runGitTestCmd(t, repoDir, aliceEnv, "commit", "-m", "commit 1")

	// Commit 2: api.go + client.ts (Bob)
	writeTestFile(t, repoDir, "api.go", "package app\nfunc HandleV2() {}\n")
	writeTestFile(t, repoDir, "client.ts", "export function callApiV2() {}\n")
	runGitTestCmd(t, repoDir, bobEnv, "add", ".")
	runGitTestCmd(t, repoDir, bobEnv, "commit", "-m", "commit 2")

	// Commit 3: api.go + client.ts (Alice)
	writeTestFile(t, repoDir, "api.go", "package app\nfunc HandleV3() {}\n")
	writeTestFile(t, repoDir, "client.ts", "export function callApiV3() {}\n")
	runGitTestCmd(t, repoDir, aliceEnv, "add", ".")
	runGitTestCmd(t, repoDir, aliceEnv, "commit", "-m", "commit 3")

	// Commit 4: api.go + util.go (Alice)
	writeTestFile(t, repoDir, "api.go", "package app\nfunc HandleV4() {}\n")
	writeTestFile(t, repoDir, "util.go", "package app\nfunc Helper() {}\n")
	runGitTestCmd(t, repoDir, aliceEnv, "add", ".")
	runGitTestCmd(t, repoDir, aliceEnv, "commit", "-m", "commit 4")

	intel := CollectGitIntel(repoDir, 200)
	if intel.HeadSHA == "" {
		t.Fatalf("expected non-empty HeadSHA")
	}
	if got := intel.FileStats["api.go"]; got.Commits != 4 || got.Authors != 2 {
		t.Fatalf("expected api.go commits=4 authors=2, got %+v", got)
	}
	if got := intel.FileStats["client.ts"]; got.Commits != 3 || got.Authors != 2 {
		t.Fatalf("expected client.ts commits=3 authors=2, got %+v", got)
	}

	foundCoChange := false
	for _, cc := range intel.CoChanges {
		if (cc.FileA == "api.go" && cc.FileB == "client.ts") || (cc.FileA == "client.ts" && cc.FileB == "api.go") {
			foundCoChange = true
			if cc.CoCommits != 3 {
				t.Fatalf("expected coCommits=3 for api.go<->client.ts, got %d", cc.CoCommits)
			}
			if cc.Confidence < 0.99 {
				t.Fatalf("expected confidence ~1.0, got %v", cc.Confidence)
			}
		}
	}
	if !foundCoChange {
		t.Fatalf("expected api.go <-> client.ts in CoChanges, got %+v", intel.CoChanges)
	}

	// Verify cache file exists and second call hits cache without re-running git log.
	cachePath := filepath.Join(repoDir, graphDirName, gitIntelCacheFile)
	rawCache, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("expected git_intel.json cache file at %s: %v", cachePath, err)
	}
	var sentinel GitIntel
	if err := json.Unmarshal(rawCache, &sentinel); err != nil {
		t.Fatalf("unmarshal cache: %v", err)
	}
	sentinel.FileStats["__cache_sentinel__"] = GitFileStat{Commits: 99, Authors: 1}
	patched, _ := json.MarshalIndent(sentinel, "", "  ")
	if err := os.WriteFile(cachePath, patched, 0o644); err != nil {
		t.Fatalf("write sentinel cache: %v", err)
	}

	cachedIntel := CollectGitIntel(repoDir, 200)
	if cachedIntel.HeadSHA != intel.HeadSHA {
		t.Fatalf("expected matching HeadSHA on cache hit")
	}
	if cachedIntel.FileStats["__cache_sentinel__"].Commits != 99 {
		t.Fatalf("expected second CollectGitIntel call to hit HEAD-SHA cache")
	}

	// ApplyGitIntel onto a CodeGraphSummary and check hotspots + CO_CHANGES_WITH edge.
	g := &CodeGraphSummary{
		RootPath: repoDir,
		Nodes: []GraphNode{
			{ID: "api.go", Label: "api.go", Kind: "file", Language: "go", File: "api.go", Subsystem: "root", Degree: 6, PageRank: 0.42},
			{ID: "client.ts", Label: "client.ts", Kind: "file", Language: "typescript", File: "client.ts", Subsystem: "root", Degree: 3, PageRank: 0.25},
			{ID: "util.go", Label: "util.go", Kind: "file", Language: "go", File: "util.go", Subsystem: "root", Degree: 1, PageRank: 0.10},
		},
		Edges: []GraphEdge{
			{From: "api.go", To: "util.go", Relation: "CALLS", Confidence: "EXTRACTED"},
		},
	}

	hotspots, coChanges := ApplyGitIntel(g, intel)
	if len(hotspots) < 2 {
		t.Fatalf("expected at least 2 hotspots (api.go & client.ts), got %+v", hotspots)
	}
	if hotspots[0].NodeID != "api.go" {
		t.Fatalf("expected api.go as top hotspot, got %+v", hotspots[0])
	}
	if hotspots[0].HotspotScore < 75 || hotspots[0].RiskLevel != "critical" {
		t.Fatalf("expected critical hotspot for api.go, got score=%v risk=%s", hotspots[0].HotspotScore, hotspots[0].RiskLevel)
	}
	if g.Nodes[0].CommitCount != 4 || g.Nodes[0].AuthorCount != 2 {
		t.Fatalf("expected annotated commits/authors on api.go node, got %+v", g.Nodes[0])
	}

	if len(coChanges) == 0 {
		t.Fatalf("expected enriched CoChanges")
	}
	hasCoEdge := false
	for _, e := range g.Edges {
		if e.Relation == "CO_CHANGES_WITH" &&
			((e.From == "api.go" && e.To == "client.ts") || (e.From == "client.ts" && e.To == "api.go")) {
			hasCoEdge = true
			if e.Confidence != "INFERRED" || e.Weight < 0.99 {
				t.Fatalf("unexpected CO_CHANGES_WITH edge metadata: %+v", e)
			}
		}
	}
	if !hasCoEdge {
		t.Fatalf("expected CO_CHANGES_WITH edge added to graph, edges=%+v", g.Edges)
	}

	// Idempotency check: applying twice should not duplicate CO_CHANGES_WITH edge.
	edgeCountBefore := len(g.Edges)
	ApplyGitIntel(g, intel)
	if len(g.Edges) != edgeCountBefore {
		t.Fatalf("expected idempotent ApplyGitIntel, edge count grew from %d to %d", edgeCountBefore, len(g.Edges))
	}
}

func TestAnalyzeImpact(t *testing.T) {
	// Nil/empty graph safety check.
	emptyReport := AnalyzeImpact(nil, []string{"api.go"}, 0)
	if emptyReport.MaxHops != 3 || emptyReport.AffectedNodes == nil || emptyReport.AffectedRoutes == nil ||
		emptyReport.AffectedTests == nil || emptyReport.CoChangeFiles == nil || emptyReport.RecommendedCmds == nil {
		t.Fatalf("expected non-nil slices and default maxHops=3 on nil graph, got %+v", emptyReport)
	}

	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "internal/api/handler.go", Label: "handler.go", Kind: "file", Language: "go", File: "internal/api/handler.go", Subsystem: "internal/api", Degree: 5, PageRank: 0.35, Symbols: []string{"OrderHandler"}},
			{ID: "internal/server/router.go", Label: "router.go", Kind: "file", Language: "go", File: "internal/server/router.go", Subsystem: "internal/server", Degree: 3, PageRank: 0.20},
			{ID: "cmd/app/main.go", Label: "main.go", Kind: "file", Language: "go", File: "cmd/app/main.go", Subsystem: "cmd/app", Degree: 2, PageRank: 0.10},
			{ID: "route:GET /api/orders", Label: "GET /api/orders", Kind: "route", Language: "go", File: "internal/api/handler.go", Subsystem: "internal/api", Degree: 2, PageRank: 0.15},
			{ID: "web/src/app/orders.service.ts", Label: "orders.service.ts", Kind: "file", Language: "typescript", File: "web/src/app/orders.service.ts", Subsystem: "web/src", Degree: 2, PageRank: 0.12},
			{ID: "internal/api/handler_test.go", Label: "handler_test.go", Kind: "file", Language: "go", File: "internal/api/handler_test.go", Subsystem: "internal/api", Degree: 1, PageRank: 0.05},
			{ID: "internal/billing/invoice.go", Label: "invoice.go", Kind: "file", Language: "go", File: "internal/billing/invoice.go", Subsystem: "internal/billing", Degree: 1, PageRank: 0.08},
		},
		Edges: []GraphEdge{
			{From: "internal/server/router.go", To: "internal/api/handler.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "cmd/app/main.go", To: "internal/server/router.go", Relation: "IMPORTS", Confidence: "EXTRACTED"},
			{From: "internal/api/handler.go", To: "route:GET /api/orders", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "web/src/app/orders.service.ts", To: "route:GET /api/orders", Relation: "CALLS", Confidence: "INFERRED"},
			{From: "internal/api/handler_test.go", To: "internal/api/handler.go", Relation: "TESTS", Confidence: "EXTRACTED"},
			{From: "internal/api/handler.go", To: "internal/billing/invoice.go", Relation: "CO_CHANGES_WITH", Confidence: "INFERRED", Weight: 0.85},
		},
	}

	rep := AnalyzeImpact(g, []string{"internal/api/handler.go"}, 3)
	if len(rep.ResolvedSeeds) != 1 || rep.ResolvedSeeds[0].ID != "internal/api/handler.go" {
		t.Fatalf("expected resolved seed internal/api/handler.go, got %+v", rep.ResolvedSeeds)
	}
	if rep.DirectCount != 1 {
		t.Fatalf("expected DirectCount=1 (router.go), got %d (affected=%+v)", rep.DirectCount, rep.AffectedNodes)
	}
	if rep.TransitiveCount != 2 {
		t.Fatalf("expected TransitiveCount=2 (main.go + orders.service.ts), got %d (affected=%+v)", rep.TransitiveCount, rep.AffectedNodes)
	}
	if len(rep.AffectedRoutes) != 1 || rep.AffectedRoutes[0].ID != "route:GET /api/orders" {
		t.Fatalf("expected AffectedRoutes=[route:GET /api/orders], got %+v", rep.AffectedRoutes)
	}
	if len(rep.AffectedTests) != 1 || rep.AffectedTests[0].ID != "internal/api/handler_test.go" {
		t.Fatalf("expected AffectedTests=[internal/api/handler_test.go], got %+v", rep.AffectedTests)
	}
	if len(rep.CoChangeFiles) != 1 || rep.CoChangeFiles[0] != "internal/billing/invoice.go" {
		t.Fatalf("expected CoChangeFiles=[internal/billing/invoice.go], got %+v", rep.CoChangeFiles)
	}
	if rep.RiskScore < 25 || rep.RiskScore > 100 {
		t.Fatalf("expected meaningful RiskScore in [25,100], got %d (level=%s)", rep.RiskScore, rep.RiskLevel)
	}
	if rep.Summary == "" {
		t.Fatalf("expected non-empty German Summary")
	}

	joinedCmds := strings.Join(rep.RecommendedCmds, "\n")
	if !strings.Contains(joinedCmds, "go test -race ./internal/api/...") {
		t.Fatalf("expected go test command for internal/api, got %v", rep.RecommendedCmds)
	}
	if !strings.Contains(joinedCmds, "npx ngc --noEmit") || !strings.Contains(joinedCmds, "npm test") {
		t.Fatalf("expected Angular/TS commands for orders.service.ts, got %v", rep.RecommendedCmds)
	}
}

func TestAnalyzeGitDiffImpact(t *testing.T) {
	repoDir := t.TempDir()
	runGitTestCmd(t, repoDir, nil, "init")
	runGitTestCmd(t, repoDir, nil, "config", "user.name", "Dev")
	runGitTestCmd(t, repoDir, nil, "config", "user.email", "dev@example.com")

	writeTestFile(t, repoDir, "go.mod", "module example.com/demo\n\ngo 1.22\n")
	writeTestFile(t, repoDir, "internal/core/engine.go", "package core\n\nfunc RunEngine() string { return \"v1\" }\n")
	writeTestFile(t, repoDir, "internal/api/handler.go", "package api\n\nimport \"example.com/demo/internal/core\"\n\nfunc Serve() string { return core.RunEngine() }\n")
	writeTestFile(t, repoDir, "cmd/app/main.go", "package main\n\nimport \"example.com/demo/internal/api\"\n\nfunc main() { _ = api.Serve() }\n")
	writeTestFile(t, repoDir, ".claude/settings.json", `{"secret": true}`+"\n")
	writeTestFile(t, repoDir, "CLAUDE.md", "# Private instructions\n")

	runGitTestCmd(t, repoDir, nil, "add", ".")
	runGitTestCmd(t, repoDir, nil, "commit", "-m", "initial")

	g, err := BuildGraph(repoDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	// Clean working tree -> zero resolved seeds, no error.
	cleanRep, err := AnalyzeGitDiffImpact(g, repoDir, 3)
	if err != nil {
		t.Fatalf("AnalyzeGitDiffImpact clean failed: %v", err)
	}
	if len(cleanRep.ResolvedSeeds) != 0 {
		t.Fatalf("expected 0 seeds on clean repo, got %+v", cleanRep.ResolvedSeeds)
	}

	// Modify core/engine.go AND protected .claude/settings.json AND .zenit-graph artifact.
	writeTestFile(t, repoDir, "internal/core/engine.go", "package core\n\nfunc RunEngine() string { return \"v2\" }\n")
	writeTestFile(t, repoDir, ".claude/settings.json", `{"secret": false}`+"\n")
	writeTestFile(t, repoDir, ".zenit-graph/tmp.json", `{}`+"\n")

	rep, err := AnalyzeGitDiffImpact(g, repoDir, 3)
	if err != nil {
		t.Fatalf("AnalyzeGitDiffImpact dirty failed: %v", err)
	}
	if len(rep.Targets) != 1 || rep.Targets[0] != "internal/core/engine.go" {
		t.Fatalf("expected only internal/core/engine.go in Targets (skipping .claude & .zenit-graph), got %v", rep.Targets)
	}
	if len(rep.ResolvedSeeds) != 1 || rep.ResolvedSeeds[0].ID != "internal/core/engine.go" {
		t.Fatalf("expected seed internal/core/engine.go, got %+v", rep.ResolvedSeeds)
	}

	foundHandler := false
	foundMain := false
	for _, a := range rep.AffectedNodes {
		if a.Node.ID == "internal/api/handler.go" {
			foundHandler = true
		}
		if a.Node.ID == "cmd/app/main.go" {
			foundMain = true
		}
	}
	if !foundHandler || !foundMain {
		t.Fatalf("expected handler.go and main.go in blast radius, got %+v", rep.AffectedNodes)
	}
}

func TestPackContext(t *testing.T) {
	dir := t.TempDir()

	tokenSvcCode := strings.Join([]string{
		"package auth",
		"",
		"import \"time\"",
		"",
		"// TokenService handles JWT refresh and validation.",
		"type TokenService struct {",
		"	TTL time.Duration",
		"}",
		"",
		"func (s *TokenService) RefreshToken(old string) (string, error) {",
		"	return old + \"-refreshed\", nil",
		"}",
	}, "\n")
	tokenTestCode := "package auth\n\nimport \"testing\"\n\nfunc TestRefreshToken(t *testing.T) {}\n"
	handlerCode := "package api\n\nfunc LoginHandler() { /* calls TokenService */ }\n"
	uiCode := "export class LoginComponent { submit() {} }\n"
	unrelatedCode := "package huge\n\n" + strings.Repeat("// unrelated filler line for repo size estimation\n", 120)

	writeTestFile(t, dir, "internal/auth/token_service.go", tokenSvcCode)
	writeTestFile(t, dir, "internal/auth/token_service_test.go", tokenTestCode)
	writeTestFile(t, dir, "internal/api/auth_handler.go", handlerCode)
	writeTestFile(t, dir, "web/login.component.ts", uiCode)
	writeTestFile(t, dir, "internal/unrelated/huge.go", unrelatedCode)
	writeTestFile(t, dir, "CLAUDE.md", "TOP_SECRET_CLAUDE_CONTENT_DO_NOT_LEAK\n")
	writeTestFile(t, dir, ".claude/secret.md", "TOP_SECRET_CLAUDE_DIR_CONTENT\n")

	g := &CodeGraphSummary{
		RootPath:  dir,
		FileCount: 5,
		Nodes: []GraphNode{
			{
				ID: "internal/auth/token_service.go", Label: "token_service.go", Kind: "file", Language: "go",
				File: "internal/auth/token_service.go", Subsystem: "internal/auth", Degree: 4, PageRank: 0.40,
				ByteSize: len(tokenSvcCode), Symbols: []string{"TokenService", "RefreshToken"},
				SymbolDefs: []SymbolDef{{Name: "RefreshToken", Kind: "method", File: "internal/auth/token_service.go", Line: 10}},
			},
			{
				ID: "internal/auth/token_service_test.go", Label: "token_service_test.go", Kind: "file", Language: "go",
				File: "internal/auth/token_service_test.go", Subsystem: "internal/auth", Degree: 1, PageRank: 0.05,
				ByteSize: len(tokenTestCode), Symbols: []string{"TestRefreshToken"},
			},
			{
				ID: "internal/api/auth_handler.go", Label: "auth_handler.go", Kind: "file", Language: "go",
				File: "internal/api/auth_handler.go", Subsystem: "internal/api", Degree: 3, PageRank: 0.25,
				ByteSize: len(handlerCode), Symbols: []string{"LoginHandler"},
			},
			{
				ID: "route:POST /api/login", Label: "POST /api/login", Kind: "route", Language: "go",
				File: "internal/api/auth_handler.go", Subsystem: "internal/api", Degree: 2, PageRank: 0.15,
			},
			{
				ID: "web/login.component.ts", Label: "login.component.ts", Kind: "file", Language: "typescript",
				File: "web/login.component.ts", Subsystem: "web", Degree: 1, PageRank: 0.10,
				ByteSize: len(uiCode), Symbols: []string{"LoginComponent"},
			},
			{
				ID: "internal/unrelated/huge.go", Label: "huge.go", Kind: "file", Language: "go",
				File: "internal/unrelated/huge.go", Subsystem: "internal/unrelated", Degree: 0, PageRank: 0.01,
				ByteSize: len(unrelatedCode) * 4,
			},
			// Rogue protected and path-traversal nodes to prove strict defense-in-depth filtering.
			{
				ID: "CLAUDE.md", Label: "CLAUDE.md", Kind: "doc", Language: "markdown",
				File: "CLAUDE.md", Subsystem: "root", Degree: 10, PageRank: 0.99,
			},
			{
				ID: ".claude/secret.md", Label: "secret.md", Kind: "doc", Language: "markdown",
				File: ".claude/secret.md", Subsystem: ".claude", Degree: 10, PageRank: 0.99,
			},
			{
				ID: "../../etc/passwd", Label: "passwd", Kind: "file", Language: "text",
				File: "../../etc/passwd", Subsystem: "external", Degree: 10, PageRank: 0.99,
			},
		},
		Edges: []GraphEdge{
			{From: "internal/api/auth_handler.go", To: "internal/auth/token_service.go", Relation: "CALLS", Confidence: "EXTRACTED"},
			{From: "internal/api/auth_handler.go", To: "route:POST /api/login", Relation: "ROUTES_TO", Confidence: "EXTRACTED"},
			{From: "web/login.component.ts", To: "route:POST /api/login", Relation: "CALLS", Confidence: "INFERRED"},
			{From: "internal/auth/token_service_test.go", To: "internal/auth/token_service.go", Relation: "TESTS", Confidence: "EXTRACTED"},
			{From: "internal/auth/token_service.go", To: "internal/api/auth_handler.go", Relation: "CO_CHANGES_WITH", Confidence: "INFERRED", Weight: 0.8},
		},
	}

	res := PackContext(g, dir, ContextPackRequest{
		Task:            "fix token_service RefreshToken expiration",
		FocusFiles:      []string{"CLAUDE.md", ".claude/secret.md"},
		MaxTokens:       500,
		MaxFiles:        8,
		IncludeSnippets: true,
		IncludeTests:    true,
	})

	if res.TokenBudget != 500 {
		t.Fatalf("expected TokenBudget=500, got %d", res.TokenBudget)
	}
	if len(res.PromptMarkdown) > res.TokenBudget*4 {
		t.Fatalf("PromptMarkdown exceeded MaxTokens*4 budget: len=%d max=%d", len(res.PromptMarkdown), res.TokenBudget*4)
	}
	if res.EstimatedTokens > res.TokenBudget || res.EstimatedTokens <= 0 {
		t.Fatalf("expected 0 < EstimatedTokens <= %d, got %d", res.TokenBudget, res.EstimatedTokens)
	}
	if res.SavingsPercent <= 0 || res.SavingsPercent > 99 {
		t.Fatalf("expected positive SavingsPercent in (0,99], got %d (est=%d full=%d)", res.SavingsPercent, res.EstimatedTokens, res.FullRepoTokens)
	}
	if len(res.Files) == 0 || res.Files[0].File != "internal/auth/token_service.go" {
		t.Fatalf("expected internal/auth/token_service.go ranked #1, got %+v", res.Files)
	}
	if !strings.Contains(res.Files[0].Excerpt, "RefreshToken") {
		t.Fatalf("expected RefreshToken in smart excerpt, got %q", res.Files[0].Excerpt)
	}

	// Verify test inclusion & related metadata.
	hasTest := false
	for _, rt := range res.RelatedTests {
		if rt == "internal/auth/token_service_test.go" {
			hasTest = true
		}
	}
	if !hasTest {
		t.Fatalf("expected token_service_test.go in RelatedTests, got %v", res.RelatedTests)
	}

	hasRoute := false
	for _, rr := range res.RelatedRoutes {
		if strings.Contains(rr, "/api/login") {
			hasRoute = true
		}
	}
	if !hasRoute {
		t.Fatalf("expected /api/login in RelatedRoutes, got %v", res.RelatedRoutes)
	}

	if len(res.CoChangeWarnings) == 0 {
		t.Fatalf("expected CoChangeWarnings for token_service <-> auth_handler")
	}

	// Strict Claude & path-traversal protection assertions.
	for _, f := range res.Files {
		if strings.Contains(strings.ToLower(f.File), "claude") || strings.Contains(f.File, "passwd") {
			t.Fatalf("protected or traversal file leaked into PackedFiles: %+v", f)
		}
	}
	for _, forbidden := range []string{"CLAUDE.md", ".claude/", "TOP_SECRET_CLAUDE", "etc/passwd"} {
		if strings.Contains(res.PromptMarkdown, forbidden) {
			t.Fatalf("PromptMarkdown leaked forbidden content %q", forbidden)
		}
	}
}
