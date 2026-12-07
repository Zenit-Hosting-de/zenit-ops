package codegraph

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// A hostile repo can commit .zenit-graph as a symlink to any directory; graph artifacts must
// never be written through it.
func TestGraphArtifactsRefuseSymlinkedGraphDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, graphDirName)); err != nil {
		t.Fatal(err)
	}

	g, _ := BuildGraph(root)
	if g == nil {
		t.Fatal("BuildGraph must still build the graph")
	}
	_, _, _ = WriteArtifacts(root, g)
	_, _ = RecordHistoryPoint(root, g)
	_, _ = WriteAgentBriefFile(root, AgentBriefReport{BriefMarkdown: "x"})
	_, _ = NewEngine(nil, nil).Rebuild(root)

	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("wrote %s outside the repository", e.Name())
	}
}

// Fixed-name config files are read outside the size-capped scan; a symlink to /dev/zero must
// not make the build read forever.
func TestBuildGraphIgnoresDeviceSymlinkConfigs(t *testing.T) {
	if _, err := os.Stat("/dev/zero"); err != nil {
		t.Skip("no /dev/zero")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, graphDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.mod", "go.work", ".zenitignore", "tsconfig.json", "package.json", graphDirName + "/" + cacheFileName, graphDirName + "/" + graphJSONName} {
		if err := os.Symlink("/dev/zero", filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = BuildGraph(root)
		_, _ = LoadOrBuild(root)
		_, _ = readNPMPackageMeta(root)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("build kept reading a /dev/zero symlink")
	}
}

func TestRoutePrefixMatchesEqualsLinearScan(t *testing.T) {
	byNorm := map[string][]string{}
	for _, r := range []string{"/", "/api", "/v1", "/api/orders", "/api/orders/{param}", "/api/orders/{param}/items", "/api/ord", "/api/users", "/v1/x/y"} {
		byNorm[r] = []string{"route:" + r}
	}
	sorted := slices.Sorted(maps.Keys(byNorm))
	for _, norm := range []string{"/api/orders/{param}", "/api/orders/{param}/items/7", "/api/orders", "/v1/x", "/api/zzz", "/v1/x/y/z"} {
		var want []string
		for _, rNorm := range sorted {
			if rNorm != "/" && rNorm != "/api" && (strings.HasPrefix(norm, rNorm+"/") || strings.HasPrefix(rNorm, norm+"/")) {
				want = append(want, rNorm)
			}
		}
		got := routePrefixMatches(norm, byNorm, sorted)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", norm, got, want)
		}
	}
}

// A generated spec with 20k routes under one prefix must neither make every API call scan all
// routes nor link each call to every route.
func TestBuildGraphManyRoutesStaysBounded(t *testing.T) {
	root := t.TempDir()
	var spec strings.Builder
	spec.WriteString(`{"openapi":"3.0.0","paths":{`)
	for i := 0; i < 20000; i++ {
		if i > 0 {
			spec.WriteString(",")
		}
		fmt.Fprintf(&spec, `"/api/r/%d":{"get":{}}`, i)
	}
	spec.WriteString("}}")
	if err := os.WriteFile(filepath.Join(root, "openapi.json"), []byte(spec.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		var src strings.Builder
		src.WriteString("fetch('/api/r');\n")
		for j := 0; j < 40; j++ {
			fmt.Fprintf(&src, "fetch('/api/q/%d/%d');\n", i, j)
		}
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.ts", i)), []byte(src.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	g, _, err := buildGraph(root, newParseCache())
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("build took %v", d)
	}
	refs := map[string]int{}
	for _, e := range g.Edges {
		if e.Relation == "REFERENCES" {
			refs[e.From]++
		}
	}
	if refs["f0.ts"] == 0 || refs["f0.ts"] > maxRouteFallbackMatches {
		t.Errorf("f0.ts has %d prefix REFERENCES edges, want 1..%d", refs["f0.ts"], maxRouteFallbackMatches)
	}
}

func TestPreviewSymbolRefactorSkipsSymlinksOutOfRepo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	root := t.TempDir()
	secret := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(secret, []byte("SECRET_TOKEN = hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "leak.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok.go"), []byte("package x\nvar SECRET_TOKEN = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &CodeGraphSummary{RootPath: root, Nodes: []GraphNode{
		{ID: "leak.go", Kind: "file", File: "leak.go"},
		{ID: "ok.go", Kind: "file", File: "ok.go"},
	}}
	res := PreviewSymbolRefactor(g, nil, root, "SECRET_TOKEN", "")
	for _, occ := range res.Occurrences {
		if occ.File == "leak.go" {
			t.Fatalf("snippet read through symlink out of the repo: %+v", occ)
		}
	}
	if len(res.Occurrences) != 1 {
		t.Fatalf("want the in-repo occurrence only, got %+v", res.Occurrences)
	}
}

// A workspace reached through a symlink (macOS /tmp, a pnpm-linked package) must still persist
// its graph state; only symlinks below the root are refused.
func TestGraphArtifactsThroughSymlinkedRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, root); err != nil {
		t.Fatal(err)
	}
	g, err := BuildGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := WriteArtifacts(root, g); err != nil {
		t.Fatalf("WriteArtifacts through symlinked root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(real, graphDirName, cacheFileName)); err != nil {
		t.Fatalf("parse cache not persisted: %v", err)
	}
	g2, err := BuildGraph(root)
	if err != nil || g2.BuildStats == nil || g2.BuildStats.CacheHits == 0 {
		t.Fatalf("second build should hit the persisted cache: stats=%+v err=%v", g2.BuildStats, err)
	}
}
