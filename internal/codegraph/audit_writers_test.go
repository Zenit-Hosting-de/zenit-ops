package codegraph

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func initGitRepoForHook(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("hook is run through sh")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return root
}

// runPostCommitHook runs the installed hook like git would and waits for its background jobs.
func runPostCommitHook(t *testing.T, root string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", ". ./.git/hooks/post-commit; wait")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("post-commit hook: %v %s", err, out)
	}
}

// A cloned repo (or an agent editing it) controls .zenit-graph/refresh-hook.sh; the installed
// hook must not execute it on every commit.
func TestOptimizeRepoHookDoesNotRunRepoScript(t *testing.T) {
	root := initGitRepoForHook(t)
	pwned := filepath.Join(t.TempDir(), "pwned")
	if err := os.MkdirAll(filepath.Join(root, graphDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := "#!/bin/sh\ntouch '" + pwned + "'\n"
	if err := os.WriteFile(filepath.Join(root, graphDirName, "refresh-hook.sh"), []byte(payload), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true}); err != nil {
		t.Fatalf("OptimizeRepo: %v", err)
	}
	runPostCommitHook(t, root)
	if _, err := os.Stat(pwned); err == nil {
		t.Fatal("post-commit hook executed the repository's refresh-hook.sh")
	}
	if _, err := os.Stat(filepath.Join(root, graphDirName, ".last-commit")); err != nil {
		t.Errorf("hook no longer records the commit marker: %v", err)
	}
}

// Hooks installed by earlier versions carry the snippet that runs the repo script; re-running
// the optimizer must replace it and keep the user's own hook lines.
func TestOptimizeRepoUpgradesLegacyHookSnippet(t *testing.T) {
	root := initGitRepoForHook(t)
	hookPath := filepath.Join(root, ".git", "hooks", "post-commit")
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := "#!/bin/sh\necho mine\n" + legacyPostCommitSnippet
	if err := os.WriteFile(hookPath, []byte(legacy), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true})
	if err != nil {
		t.Fatalf("OptimizeRepo: %v", err)
	}
	assertContains(t, res.Updated, ".git/hooks/post-commit")
	got, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "refresh-hook.sh") || !strings.Contains(string(got), "echo mine") || !strings.Contains(string(got), hookMarkerZenitOps) {
		t.Fatalf("legacy hook not upgraded in place:\n%s", got)
	}
}

// A hook linked to a tracked script must stay a link: rewriting it would detach the user's script.
func TestOptimizeRepoLeavesSymlinkedHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	root := initGitRepoForHook(t)
	script := filepath.Join(root, "scripts", "post-commit")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(root, ".git", "hooks", "post-commit")
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../scripts/post-commit", hookPath); err != nil {
		t.Fatal(err)
	}

	if _, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true}); err != nil {
		t.Fatalf("OptimizeRepo: %v", err)
	}
	if fi, err := os.Lstat(hookPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("hook link replaced: %v", err)
	}
	if got, _ := os.ReadFile(script); string(got) != "#!/bin/sh\necho mine\n" {
		t.Fatalf("tracked hook script changed:\n%s", got)
	}
}

// A repo can ship .agentignore as a link to a file outside it; topping it up must not copy
// that file's content into the repository.
func TestOptimizeRepoLeavesSymlinkedAgentIgnore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	root := t.TempDir()
	secret := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(secret, []byte("aws_secret_access_key=TOPSECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".agentignore")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	if _, err := OptimizeRepo("ws", "", root, OptimizeOptions{}); err != nil {
		t.Fatalf("OptimizeRepo: %v", err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf(".agentignore link was replaced by a copy of its target (err=%v)", err)
	}
	if raw, _ := os.ReadFile(secret); string(raw) != "aws_secret_access_key=TOPSECRET\n" {
		t.Fatalf("link target modified: %q", raw)
	}
}

// generatedRouteGraph returns a graph whose routes all match every frontend GET call by
// parameter, plus one POST call that only mismatches; the frontend file is written under root.
func generatedRouteGraph(t *testing.T, routes, calls int) (*CodeGraphSummary, string) {
	t.Helper()
	root := t.TempDir()
	var src strings.Builder
	for i := 0; i < calls; i++ {
		fmt.Fprintf(&src, "this.http.get(`/api/r/a%d/${x}`);\n", i)
	}
	src.WriteString("this.http.post(`/api/r/b/${x}`, body);\n")
	if err := os.WriteFile(filepath.Join(root, "f.ts"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &CodeGraphSummary{RootPath: root, Nodes: []GraphNode{{ID: "f.ts", Kind: "file", Language: "typescript", File: "f.ts"}}}
	for i := 0; i < routes; i++ {
		g.Nodes = append(g.Nodes, GraphNode{ID: fmt.Sprintf("route:GET /api/r/{id}/%d", i), Kind: "route", File: "srv/routes.go", Line: i + 1})
	}
	return g, root
}

// Every call matching every generated route made the reports grow with calls×routes
// (200 calls × 10k routes allocated >4 GB).
func TestContractMatchingBoundsLinksPerCall(t *testing.T) {
	const routes, calls = 2000, 40
	g, root := generatedRouteGraph(t, routes, calls)

	drift := AnalyzeContractDrift(g, root)
	if drift.TotalFrontendCalls != calls+1 {
		t.Fatalf("calls = %d, want %d", drift.TotalFrontendCalls, calls+1)
	}
	if drift.MatchedCount == 0 || drift.MatchedCount > calls*maxRouteFallbackMatches {
		t.Errorf("matched contracts = %d, want 1..%d", drift.MatchedCount, calls*maxRouteFallbackMatches)
	}
	if len(drift.MethodMismatches) != 1 {
		t.Fatalf("method mismatches = %d, want 1", len(drift.MethodMismatches))
	}
	if n := strings.Count(drift.MethodMismatches[0].BackendRoute, ",") + 1; n > maxRouteFallbackMatches {
		t.Errorf("method mismatch lists %d routes", n)
	}

	conn := AnalyzeAPIConnections(g, root)
	callers := 0
	for _, ep := range conn.Endpoints {
		callers += len(ep.FrontendCallers)
	}
	if callers == 0 || callers > (calls+1)*maxRouteFallbackMatches {
		t.Errorf("endpoint callers = %d, want 1..%d", callers, (calls+1)*maxRouteFallbackMatches)
	}
}

func TestContractCapCallsBoundsMatchingWork(t *testing.T) {
	calls := make([]contractFrontendCall, 10000)
	for _, routes := range []int{1, 5000, contractMaxMatchPairs + 1} {
		got := contractCapCalls(calls, routes)
		if len(got) == 0 || (len(got) > 1 && len(got)*routes > contractMaxMatchPairs) {
			t.Errorf("routes=%d: kept %d calls", routes, len(got))
		}
	}
	for _, routes := range []int{0, 100} {
		if got := contractCapCalls(calls, routes); len(got) != len(calls) {
			t.Errorf("routes=%d: small input truncated to %d", routes, len(got))
		}
	}
}

// Handler lookup re-scanned the route file (and every sibling file of its package) once per
// route: 10k routes in one 440 KB file took 12 s.
func TestAPIConnectionsHandlerLookupScalesLinearly(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "srv"), 0o755); err != nil {
		t.Fatal(err)
	}
	const routes = 3000
	var reg strings.Builder
	reg.WriteString("package srv\n\nimport \"net/http\"\n\ntype S struct{}\n\nfunc Register(mux *http.ServeMux, s *S) {\n")
	for i := 0; i < routes; i++ {
		fmt.Fprintf(&reg, "\tmux.HandleFunc(\"GET /api/r/%d\", s.h%d)\n", i, i)
	}
	reg.WriteString("}\n\nfunc (s *S) h7(w http.ResponseWriter, r *http.Request) {\n\t_ = r.URL.Query().Get(\"q\")\n}\n")
	if err := os.WriteFile(filepath.Join(root, "srv", "routes.go"), []byte(reg.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for f := 0; f < 10; f++ {
		var b strings.Builder
		b.WriteString("package srv\n\nimport \"net/http\"\n\n")
		for l := 0; l < 3000; l++ {
			fmt.Fprintf(&b, "var v%d_%d = %d\n", f, l, l)
		}
		if f == 9 {
			b.WriteString("func (s *S) h8(w http.ResponseWriter, r *http.Request) {\n\t_ = r.FormValue(\"page\")\n}\n")
		}
		if err := os.WriteFile(filepath.Join(root, "srv", fmt.Sprintf("f%d.go", f)), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, _, err := buildGraph(root, newParseCache())
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	m := AnalyzeAPIConnections(g, root)
	elapsed := time.Since(start)

	params := map[string][]string{}
	for _, ep := range m.Endpoints {
		params[ep.Path] = ep.BackendQueryParams
	}
	if got := params["/api/r/7"]; len(got) != 1 || got[0] != "q" {
		t.Errorf("same-file handler params = %v, want [q]", got)
	}
	if got := params["/api/r/8"]; len(got) != 1 || got[0] != "page" {
		t.Errorf("sibling-file handler params = %v, want [page]", got)
	}
	bound := 3 * time.Second
	if raceDetectorEnabled {
		bound *= 10
	}
	if elapsed > bound {
		t.Errorf("AnalyzeAPIConnections took %v for %d routes", elapsed, routes)
	}
}

// Memory entries embed repo-controlled strings (route literals, arch-rule names) of up to the
// 512 KB file cap each; they are re-scored for every agent prompt.
func TestSyncGraphToMemoryCapsEntrySize(t *testing.T) {
	root := t.TempDir()
	huge := "/api/" + strings.Repeat("A", 300*1024)
	if err := os.WriteFile(filepath.Join(root, "f.ts"), []byte("fetch('"+huge+"');\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &CodeGraphSummary{RootPath: root, Nodes: []GraphNode{
		{ID: "f.ts", Kind: "file", Language: "typescript", File: "f.ts"},
		{ID: "route:GET /api/x", Kind: "route", File: "srv.go"},
	}}
	store, err := memory.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SyncGraphToMemory(g, nil, root, "ws", store); err != nil {
		t.Fatalf("SyncGraphToMemory: %v", err)
	}
	entries := store.List("ws", "")
	if len(entries) == 0 {
		t.Fatal("no memory entries synced")
	}
	for _, e := range entries {
		if len(e.Content) > memorySyncMaxContentBytes {
			t.Errorf("entry %q has %d bytes", e.Title, len(e.Content))
		}
	}
}
