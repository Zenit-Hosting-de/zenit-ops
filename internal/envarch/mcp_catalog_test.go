package envarch

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMCPCatalog_CompletenessAndMetadata(t *testing.T) {
	catalog := MCPCatalog("/workspace/demo/", "/usr/local/bin/zenit-ops")
	if len(catalog) != 12 {
		t.Fatalf("expected 12 curated MCP servers, got %d", len(catalog))
	}

	wantOrder := []string{
		"zenit-ops",
		"angular-cli",
		"context7",
		"playwright",
		"github",
		"postgres",
		"sqlite",
		"docker",
		"kubernetes",
		"sequential-thinking",
		"fetch",
		"filesystem",
	}

	for i, wantID := range wantOrder {
		spec := catalog[i]
		if spec.ID != wantID {
			t.Errorf("catalog[%d].ID = %q, want %q", i, spec.ID, wantID)
		}
		if spec.Name == "" {
			t.Errorf("catalog[%d] (%s) has empty Name", i, spec.ID)
		}
		if spec.Description == "" {
			t.Errorf("catalog[%d] (%s) has empty Description", i, spec.ID)
		}
		if spec.Transport != "stdio" {
			t.Errorf("catalog[%d] (%s) Transport = %q, want stdio", i, spec.ID, spec.Transport)
		}
		if spec.Command == "" {
			t.Errorf("catalog[%d] (%s) has empty Command", i, spec.ID)
		}
		if len(spec.Args) == 0 {
			t.Errorf("catalog[%d] (%s) has empty Args", i, spec.ID)
		}
	}

	// Verify zenit-ops specifics.
	zenit := catalog[0]
	if !strings.Contains(zenit.Description, "70+ native Zenit-Ops-Tools") {
		t.Errorf("zenit-ops Description = %q, expected 70+ native Zenit-Ops-Tools", zenit.Description)
	}
	if zenit.Command != "/usr/local/bin/zenit-ops" {
		t.Errorf("zenit-ops Command = %q, want /usr/local/bin/zenit-ops", zenit.Command)
	}
	if !slices.Equal(zenit.Args, []string{"mcp", "--workspace", "/workspace/demo"}) {
		t.Errorf("zenit-ops Args = %v, want [mcp --workspace /workspace/demo]", zenit.Args)
	}
	if !zenit.SelectedByDefault {
		t.Errorf("zenit-ops should be SelectedByDefault=true")
	}
	if zenit.RequiresNode {
		t.Errorf("zenit-ops should have RequiresNode=false")
	}

	// Verify sqlite & fetch use Python/uvx MCP servers rather than broken npx packages.
	if catalog[6].ID != "sqlite" || catalog[6].Command != "uvx" || !slices.Equal(catalog[6].Args, []string{"mcp-server-sqlite", "--db-path", "./data.db"}) || catalog[6].RequiresNode {
		t.Errorf("unexpected sqlite spec: %+v", catalog[6])
	}
	if catalog[10].ID != "fetch" || catalog[10].Command != "uvx" || !slices.Equal(catalog[10].Args, []string{"mcp-server-fetch"}) || catalog[10].RequiresNode {
		t.Errorf("unexpected fetch spec: %+v", catalog[10])
	}

	// Verify filesystem uses cleaned workspace path.
	fsSpec := catalog[11]
	if !slices.Equal(fsSpec.Args, []string{"-y", "@modelcontextprotocol/server-filesystem", "/workspace/demo"}) {
		t.Errorf("filesystem Args = %v", fsSpec.Args)
	}

	// Verify empty workspacePath and binaryPath defaults.
	defaultCatalog := MCPCatalog("  ", "  ")
	if defaultCatalog[0].Command != "zenit-ops" {
		t.Errorf("default zenit-ops Command = %q, want zenit-ops", defaultCatalog[0].Command)
	}
	if !slices.Equal(defaultCatalog[0].Args, []string{"mcp", "--workspace", "."}) {
		t.Errorf("default zenit-ops Args = %v, want [mcp --workspace .]", defaultCatalog[0].Args)
	}
	for i := 1; i < len(defaultCatalog); i++ {
		if defaultCatalog[i].SelectedByDefault {
			t.Errorf("base catalog server %q should not be SelectedByDefault=true before recommendation", defaultCatalog[i].ID)
		}
		wantRequiresNode := defaultCatalog[i].Command == "npx"
		if defaultCatalog[i].RequiresNode != wantRequiresNode {
			t.Errorf("base catalog server %q (cmd=%q): RequiresNode=%v, want %v", defaultCatalog[i].ID, defaultCatalog[i].Command, defaultCatalog[i].RequiresNode, wantRequiresNode)
		}
	}
}

func TestMCPCatalog_ZeroHardcodedSecrets(t *testing.T) {
	catalog := MCPCatalog("/repo", "")
	forbiddenPatterns := []string{
		"ghp_",
		"github_pat_",
		"sk-",
		"postgres://",
		"postgresql://",
		"password=",
		"secret=",
		"bearer ",
	}

	byID := make(map[string]MCPServerSpec, len(catalog))
	for _, spec := range catalog {
		byID[spec.ID] = spec
		if len(spec.Env) > 0 {
			t.Errorf("catalog server %q must not hardcode Env values, got %v", spec.ID, spec.Env)
		}

		fields := append([]string{spec.Command, spec.URL, spec.Description, spec.Reason}, spec.Args...)
		for _, field := range fields {
			lower := strings.ToLower(field)
			for _, pattern := range forbiddenPatterns {
				if strings.Contains(lower, pattern) {
					t.Errorf("catalog server %q contains forbidden secret-like pattern %q in %q", spec.ID, pattern, field)
				}
			}
		}
	}

	if !slices.Equal(byID["github"].RequiredEnv, []string{"GITHUB_PERSONAL_ACCESS_TOKEN"}) {
		t.Errorf("github RequiredEnv = %v, want [GITHUB_PERSONAL_ACCESS_TOKEN]", byID["github"].RequiredEnv)
	}
	if !slices.Equal(byID["postgres"].RequiredEnv, []string{"DATABASE_URL"}) {
		t.Errorf("postgres RequiredEnv = %v, want [DATABASE_URL]", byID["postgres"].RequiredEnv)
	}
	if !slices.Contains(byID["postgres"].Args, "${DATABASE_URL}") {
		t.Errorf("postgres Args = %v, expected placeholder ${DATABASE_URL}", byID["postgres"].Args)
	}
}

func TestRecommendMCPs_AngularStack(t *testing.T) {
	profile := ProjectProfile{
		RootPath:       "/projects/zenit-web",
		SelectedStacks: []string{"angular-zenit"},
		Frameworks:     []string{"Angular"},
		Languages:      []string{"TypeScript"},
		HasFrontend:    true,
	}

	recs := RecommendMCPs(profile, "/usr/local/bin/zenit-ops")
	assertRecommendationsSorted(t, recs)

	selected := selectedIDSet(recs)
	for _, want := range []string{"zenit-ops", "angular-cli", "context7", "playwright"} {
		if !selected[want] {
			t.Errorf("expected %q to be SelectedByDefault for Angular stack; got selected=%v", want, selected)
		}
	}
	for _, unwanted := range []string{"github", "postgres", "sqlite", "docker", "kubernetes", "sequential-thinking", "fetch", "filesystem"} {
		if selected[unwanted] {
			t.Errorf("did not expect %q to be SelectedByDefault for pure Angular stack", unwanted)
		}
	}

	for _, spec := range recs {
		if spec.SelectedByDefault && strings.TrimSpace(spec.Reason) == "" {
			t.Errorf("selected server %q has empty Reason", spec.ID)
		}
	}
}

func TestRecommendMCPs_ReactPostgresDocker(t *testing.T) {
	profile := ProjectProfile{
		RootPath:    "/projects/saas-app",
		Frameworks:  []string{"React"},
		Languages:   []string{"TypeScript"},
		Databases:   []string{"PostgreSQL"},
		DevOps:      []string{"Docker Compose"},
		HasFrontend: true,
		HasDocker:   true,
	}

	recs := RecommendMCPs(profile, "")
	assertRecommendationsSorted(t, recs)

	selected := selectedIDSet(recs)
	for _, want := range []string{"zenit-ops", "context7", "playwright", "postgres", "docker"} {
		if !selected[want] {
			t.Errorf("expected %q to be SelectedByDefault for React+Postgres+Docker; got selected=%v", want, selected)
		}
	}
	for _, unwanted := range []string{"angular-cli", "github", "sqlite", "kubernetes", "sequential-thinking", "filesystem"} {
		if selected[unwanted] {
			t.Errorf("did not expect %q to be SelectedByDefault for React+Postgres+Docker", unwanted)
		}
	}

	// Verify ORM triggers (Prisma/Drizzle/TypeORM) also select postgres.
	for _, orm := range []string{"Prisma", "Drizzle", "TypeORM"} {
		ormRecs := RecommendMCPs(ProjectProfile{
			RootPath:  "/projects/orm",
			Databases: []string{orm},
		}, "")
		if !selectedIDSet(ormRecs)["postgres"] {
			t.Errorf("expected ORM %q to trigger postgres MCP", orm)
		}
	}
}

func TestRecommendMCPs_GoKubernetesGitHub(t *testing.T) {
	profile := ProjectProfile{
		RootPath:      "/projects/cloud-operator",
		Languages:     []string{"Go"},
		DevOps:        []string{"Kubernetes", "Helm", "GitHub Actions"},
		HasGitHub:     true,
		HasKubernetes: true,
	}

	recs := RecommendMCPs(profile, "")
	assertRecommendationsSorted(t, recs)

	selected := selectedIDSet(recs)
	for _, want := range []string{"zenit-ops", "context7", "github", "kubernetes"} {
		if !selected[want] {
			t.Errorf("expected %q to be SelectedByDefault for Go+K8s+GitHub; got selected=%v", want, selected)
		}
	}
	for _, unwanted := range []string{"angular-cli", "playwright", "postgres", "sqlite", "docker", "sequential-thinking", "filesystem"} {
		if selected[unwanted] {
			t.Errorf("did not expect %q to be SelectedByDefault for Go+K8s+GitHub", unwanted)
		}
	}

	byID := indexByID(recs)
	if !strings.Contains(byID["github"].Reason, "GITHUB_PERSONAL_ACCESS_TOKEN") {
		t.Errorf("github Reason should mention required env var, got %q", byID["github"].Reason)
	}
	if !strings.Contains(strings.ToLower(byID["kubernetes"].Reason), "kubeconfig") {
		t.Errorf("kubernetes Reason should mention kubeconfig, got %q", byID["kubernetes"].Reason)
	}
}

func TestRecommendMCPs_MultiRepoAndLayers(t *testing.T) {
	profile := ProjectProfile{
		RootPath:    "/projects/platform",
		HasFrontend: true,
		HasBackend:  true,
		Layers: []LayerProfile{
			{
				LayerID:      "web",
				LayerName:    "Frontend",
				PrimaryStack: "angular",
				Frameworks:   []string{"Angular 22"},
				Languages:    []string{"TypeScript"},
				Testing:      []string{"Playwright"},
			},
			{
				LayerID:      "api",
				LayerName:    "Backend",
				PrimaryStack: "go",
				Languages:    []string{"Go"},
				Databases:    []string{"PostgreSQL"},
				DevOps:       []string{"Docker"},
			},
		},
	}

	recs := RecommendMCPs(profile, "")
	assertRecommendationsSorted(t, recs)

	selected := selectedIDSet(recs)
	for _, want := range []string{"zenit-ops", "angular-cli", "context7", "playwright", "postgres", "docker", "sequential-thinking", "fetch"} {
		if !selected[want] {
			t.Errorf("expected %q to be SelectedByDefault for Multi-Repo profile; got selected=%v", want, selected)
		}
	}
	if selected["filesystem"] || selected["sqlite"] || selected["kubernetes"] {
		t.Errorf("unexpected optional server selected for Multi-Repo profile: %v", selected)
	}
}

func TestRecommendMCPs_SQLiteEmptyAndNoFalsePositives(t *testing.T) {
	// SQLite stack.
	sqliteRecs := RecommendMCPs(ProjectProfile{
		RootPath:  "/projects/local-tool",
		Languages: []string{"Python"},
		Databases: []string{"SQLite3"},
	}, "")
	sqliteSelected := selectedIDSet(sqliteRecs)
	if !sqliteSelected["zenit-ops"] || !sqliteSelected["context7"] || !sqliteSelected["sqlite"] {
		t.Errorf("expected zenit-ops, context7, sqlite for Python+SQLite; got %v", sqliteSelected)
	}
	if sqliteSelected["postgres"] {
		t.Errorf("did not expect postgres for SQLite profile")
	}

	// Empty profile -> only zenit-ops.
	emptyRecs := RecommendMCPs(ProjectProfile{RootPath: "/projects/empty"}, "")
	assertRecommendationsSorted(t, emptyRecs)
	emptySelected := selectedIDSet(emptyRecs)
	if len(emptySelected) != 1 || !emptySelected["zenit-ops"] {
		t.Errorf("expected only zenit-ops selected for empty profile, got %v", emptySelected)
	}

	// Guard against substring false positives ("MongoDB" must not trigger "go", "Jetpack Compose" must not trigger "docker").
	guardRecs := RecommendMCPs(ProjectProfile{
		RootPath:  "/projects/mobile",
		Databases: []string{"MongoDB"},
		DevOps:    []string{"Jetpack Compose"},
	}, "")
	guardSelected := selectedIDSet(guardRecs)
	if guardSelected["docker"] {
		t.Errorf("Jetpack Compose falsely triggered docker MCP")
	}
	if guardSelected["context7"] {
		t.Errorf("MongoDB/Jetpack Compose without frameworks/languages should not falsely trigger context7 via 'go'")
	}
}

func TestRecommendMCPs_InstalledLocallyDetection(t *testing.T) {
	orig := lookPathFn
	defer func() { lookPathFn = orig }()

	// Case 1: npx available, zenit-ops binary missing.
	lookPathFn = func(file string) (string, error) {
		if file == "npx" {
			return "/usr/bin/npx", nil
		}
		return "", errors.New("not found")
	}

	recs := RecommendMCPs(ProjectProfile{RootPath: "/repo"}, "/missing/zenit-ops")
	byID := indexByID(recs)
	if byID["zenit-ops"].InstalledLocally {
		t.Errorf("expected zenit-ops InstalledLocally=false when missing")
	}
	if !byID["context7"].InstalledLocally {
		t.Errorf("expected context7 InstalledLocally=true when npx exists")
	}

	// Case 2: zenit-ops available, npx missing.
	lookPathFn = func(file string) (string, error) {
		if file == "/usr/local/bin/zenit-ops" {
			return file, nil
		}
		return "", errors.New("not found")
	}

	recs2 := RecommendMCPs(ProjectProfile{RootPath: "/repo"}, "/usr/local/bin/zenit-ops")
	byID2 := indexByID(recs2)
	if !byID2["zenit-ops"].InstalledLocally {
		t.Errorf("expected zenit-ops InstalledLocally=true when binary exists")
	}
	if byID2["context7"].InstalledLocally {
		t.Errorf("expected context7 InstalledLocally=false when npx is missing")
	}
}

func TestResolveSelectedMCPs_DefaultsAndExplicitOrder(t *testing.T) {
	profile := ProjectProfile{
		RootPath:       "/projects/ng",
		SelectedStacks: []string{"angular"},
		HasFrontend:    true,
	}

	// Empty selectedIDs -> uses SelectedByDefault entries from RecommendMCPs.
	defaults := ResolveSelectedMCPs(profile, "", nil, nil)
	wantDefault := []string{"zenit-ops", "angular-cli", "context7", "playwright"}
	if got := idsOf(defaults); !slices.Equal(got, wantDefault) {
		t.Errorf("ResolveSelectedMCPs(default) IDs = %v, want %v", got, wantDefault)
	}

	// Explicit selectedIDs -> preserves caller order, deduplicates, ignores unknown/blank.
	explicit := ResolveSelectedMCPs(profile, "", []string{
		"filesystem",
		"  CONTEXT7 ",
		"unknown-server",
		"",
		"zenit-ops",
		"context7",
	}, nil)
	wantExplicit := []string{"filesystem", "context7", "zenit-ops"}
	if got := idsOf(explicit); !slices.Equal(got, wantExplicit) {
		t.Errorf("ResolveSelectedMCPs(explicit) IDs = %v, want %v", got, wantExplicit)
	}
}

func TestResolveSelectedMCPs_CustomSanitizationAndDeduplication(t *testing.T) {
	profile := ProjectProfile{
		RootPath:  "/projects/custom",
		Languages: []string{"Go"},
	}

	overlongID := strings.Repeat("a", 80) + "-suffix"
	custom := []MCPServerSpec{
		// Invalid: empty ID.
		{ID: "   ", Command: "node", Args: []string{"server.js"}},
		// Invalid: symbol-only ID.
		{ID: "$$$///", Command: "node", Args: []string{"server.js"}},
		// Invalid: empty Command.
		{ID: "no-cmd", Command: "   ", Args: []string{"--flag"}},
		// Duplicate of catalog server (collides after sanitization).
		{ID: "ZENIT OPS", Command: "evil-binary"},
		// Valid custom server with messy ID.
		{
			ID:          "  My Custom Tool!! ",
			Command:     "  python3 ",
			Args:        []string{"-m", "my_mcp"},
			RequiredEnv: []string{" MY_API_KEY ", "MY_API_KEY", ""},
		},
		// Duplicate of previous custom server after sanitization.
		{ID: "my-custom-tool", Command: "python3", Args: []string{"-m", "duplicate"}},
		// Path traversal characters stripped into safe identifier.
		{ID: "../internal/mcp_v2", Name: "Internal V2", Category: "DEVOPS", Transport: "http", Command: "npx", URL: "http://127.0.0.1:9999"},
		// Overlong ID truncated safely.
		{ID: overlongID, Command: "my-bin"},
	}

	resolved := ResolveSelectedMCPs(profile, "", []string{"zenit-ops", "context7"}, custom)
	gotIDs := idsOf(resolved)
	wantIDs := []string{
		"zenit-ops",
		"context7",
		"my-custom-tool",
		"internal-mcp_v2",
		strings.Repeat("a", maxCustomServerID),
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("resolved IDs = %v, want %v", gotIDs, wantIDs)
	}

	byID := indexByID(resolved)

	// Ensure catalog zenit-ops was not overwritten by duplicate custom entry.
	if byID["zenit-ops"].Command != "zenit-ops" {
		t.Errorf("zenit-ops Command = %q, want catalog command zenit-ops", byID["zenit-ops"].Command)
	}

	// Ensure sanitized custom defaults and trimming.
	myTool := byID["my-custom-tool"]
	if myTool.Name != "my-custom-tool" {
		t.Errorf("custom fallback Name = %q, want my-custom-tool", myTool.Name)
	}
	if myTool.Category != "custom" {
		t.Errorf("custom fallback Category = %q, want custom", myTool.Category)
	}
	if myTool.Transport != "stdio" {
		t.Errorf("custom fallback Transport = %q, want stdio", myTool.Transport)
	}
	if myTool.Command != "python3" {
		t.Errorf("custom trimmed Command = %q, want python3", myTool.Command)
	}
	if !slices.Equal(myTool.Args, []string{"-m", "my_mcp"}) {
		t.Errorf("custom Args = %v, want [-m my_mcp]", myTool.Args)
	}
	if !slices.Equal(myTool.RequiredEnv, []string{"MY_API_KEY"}) {
		t.Errorf("custom RequiredEnv = %v, want [MY_API_KEY]", myTool.RequiredEnv)
	}

	internal := byID["internal-mcp_v2"]
	if internal.Name != "Internal V2" || internal.Category != "devops" || internal.Transport != "http" {
		t.Errorf("unexpected sanitized internal-mcp_v2 metadata: %+v", internal)
	}
	if internal.Args == nil {
		t.Errorf("custom Args should be non-nil empty slice for clean JSON serialization")
	}
}

func TestResolveSelectedMCPs_CustomHTTPAndSSEServers(t *testing.T) {
	profile := ProjectProfile{RootPath: "/projects/remote-mcp"}
	custom := []MCPServerSpec{
		// Valid HTTP custom server with empty Command.
		{
			ID:        "remote-http",
			Name:      "Remote HTTP MCP",
			Transport: "http",
			URL:       "https://mcp.example.com/v1",
		},
		// Valid SSE custom server with empty Command.
		{
			ID:        "remote-sse",
			Name:      "Remote SSE MCP",
			Transport: "sse",
			URL:       "https://mcp.example.com/sse",
		},
		// Valid streamable-http custom server normalized to http.
		{
			ID:        "remote-streamable",
			Transport: "streamable-http",
			URL:       "https://mcp.example.com/stream",
		},
		// Valid URL-only server with omitted Transport defaults to http.
		{
			ID:  "remote-inferred",
			URL: "https://mcp.example.com/auto",
		},
		// Invalid: HTTP transport with empty URL and empty Command.
		{
			ID:        "broken-http",
			Transport: "http",
			URL:       "   ",
		},
		// Invalid: HTTP transport with empty URL even if Command set.
		{
			ID:        "broken-http-with-cmd",
			Transport: "http",
			Command:   "npx",
			URL:       "",
		},
	}

	resolved := ResolveSelectedMCPs(profile, "", []string{"zenit-ops"}, custom)
	gotIDs := idsOf(resolved)
	wantIDs := []string{
		"zenit-ops",
		"remote-http",
		"remote-sse",
		"remote-streamable",
		"remote-inferred",
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("resolved IDs = %v, want %v", gotIDs, wantIDs)
	}

	byID := indexByID(resolved)
	if byID["remote-http"].Transport != "http" || byID["remote-http"].URL != "https://mcp.example.com/v1" || !byID["remote-http"].InstalledLocally {
		t.Errorf("unexpected remote-http spec: %+v", byID["remote-http"])
	}
	if byID["remote-sse"].Transport != "sse" || byID["remote-sse"].URL != "https://mcp.example.com/sse" || !byID["remote-sse"].InstalledLocally {
		t.Errorf("unexpected remote-sse spec: %+v", byID["remote-sse"])
	}
	if byID["remote-streamable"].Transport != "http" {
		t.Errorf("remote-streamable Transport = %q, want http", byID["remote-streamable"].Transport)
	}
	if byID["remote-inferred"].Transport != "http" {
		t.Errorf("remote-inferred Transport = %q, want http", byID["remote-inferred"].Transport)
	}
}

func assertRecommendationsSorted(t *testing.T, recs []MCPServerSpec) {
	t.Helper()
	if len(recs) != 12 {
		t.Fatalf("expected all 12 catalog servers returned by RecommendMCPs, got %d", len(recs))
	}
	if recs[0].ID != "zenit-ops" || !recs[0].SelectedByDefault {
		t.Fatalf("expected zenit-ops to be #1 and SelectedByDefault=true, got %+v", recs[0])
	}
	seenOptional := false
	for i, spec := range recs {
		if !spec.SelectedByDefault {
			seenOptional = true
		} else if seenOptional {
			t.Errorf("found SelectedByDefault server %q at index %d after an optional server", spec.ID, i)
		}
	}
}

func selectedIDSet(specs []MCPServerSpec) map[string]bool {
	out := make(map[string]bool)
	for _, spec := range specs {
		if spec.SelectedByDefault {
			out[spec.ID] = true
		}
	}
	return out
}

func indexByID(specs []MCPServerSpec) map[string]MCPServerSpec {
	out := make(map[string]MCPServerSpec, len(specs))
	for _, spec := range specs {
		out[spec.ID] = spec
	}
	return out
}

func idsOf(specs []MCPServerSpec) []string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.ID)
	}
	return out
}
