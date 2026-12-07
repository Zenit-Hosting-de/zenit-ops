package envarch

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

func TestScaffolderAngularZenitUI(t *testing.T) {
	dir := t.TempDir()
	profile := ProjectProfile{
		WorkspaceID:     "ws-ng-zenit",
		WorkspaceName:   "Zenit Panel",
		RootPath:        dir,
		ProjectType:     "Angular 22 + @acme/ui-kit",
		UserDescription: "Cloud hosting dashboard built strictly with zenit-ui tokens",
		SelectedStacks:  []string{"angular-zenit"},
		Languages:       []string{"TypeScript"},
		Frameworks:      []string{"Angular", "@acme/ui-kit"},
		Testing:         []string{"Vitest"},
		HasFrontend:     true,
		HasBackend:      false,
		DevServerURL:    "http://localhost:4200",
	}
	mcps := []MCPServerSpec{
		{
			ID:          "zenit-ops",
			Name:        "Zenit Ops Core MCP",
			Category:    "core",
			Description: "Code Knowledge Graph, Memory, Handoff, and Browser QA tools",
		},
		{
			ID:          "context7",
			Name:        "Context7 Docs",
			Category:    "docs",
			Description: "Up-to-date Angular framework documentation",
			Reason:      "Angular 22 Signals & control flow docs",
		},
	}

	// Verify RecommendedRuleNames & RecommendedAgentNames match plan
	wantRules := []string{"angular-frontend.md", "mcp-and-graph-workflow.md"}
	if got := RecommendedRuleNames(profile); !reflect.DeepEqual(got, wantRules) {
		t.Fatalf("RecommendedRuleNames() = %v, want %v", got, wantRules)
	}
	wantAgents := []string{"angular-engineer.md", "qa-browser-tester.md", "code-reviewer.md"}
	if got := RecommendedAgentNames(profile); !reflect.DeepEqual(got, wantAgents) {
		t.Fatalf("RecommendedAgentNames() = %v, want %v", got, wantAgents)
	}

	// Write artifacts
	files, created, updated, skipped, err := WriteContextArtifacts(profile, mcps, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}
	if created != len(files) || updated != 0 || skipped != 0 {
		t.Fatalf("counts = (%d, %d, %d), want (%d, 0, 0)", created, updated, skipped, len(files))
	}

	// Verify .agent/AGENTS.md content
	agentsMD := mustReadFile(t, filepath.Join(dir, ".agent", "AGENTS.md"))
	for _, needle := range []string{
		"Zenit Panel",
		"Angular 22 + @acme/ui-kit",
		"http://localhost:4200",
		"context7",
		".zenit-graph/GRAPH_REPORT.md",
		"zenit_graph_query",
		".agent/rules/",
		".agent/CONTRACTS.md",
	} {
		if !strings.Contains(agentsMD, needle) {
			t.Errorf(".agent/AGENTS.md missing %q", needle)
		}
	}

	// Verify .agent/rules/angular-frontend.md includes Angular modern rules
	ngRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "angular-frontend.md"))
	for _, needle := range []string{
		"Standalone",
		"ChangeDetectionStrategy.OnPush",
		"signal()",
		"@if",
		"@for",
		"strictTemplates",
	} {
		if !strings.Contains(ngRule, needle) {
			t.Errorf("angular-frontend.md missing %q", needle)
		}
	}

	// Verify .agent/rules/mcp-and-graph-workflow.md
	mcpRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "mcp-and-graph-workflow.md"))
	for _, needle := range []string{
		"zenit_graph_query",
		".zenit-graph/GRAPH_REPORT.md",
		"zenit_memory_save",
		"zenit_browser_navigate",
		"http://localhost:4200",
	} {
		if !strings.Contains(mcpRule, needle) {
			t.Errorf("mcp-and-graph-workflow.md missing %q", needle)
		}
	}

	// Verify qa-browser-tester.md references all required browser tools + DevServerURL
	qaAgent := mustReadFile(t, filepath.Join(dir, ".agent", "agents", "qa-browser-tester.md"))
	for _, needle := range []string{
		"zenit_browser_navigate",
		"zenit_browser_dom",
		"zenit_browser_click",
		"zenit_browser_type",
		"zenit_browser_console",
		"zenit_browser_test",
		"http://localhost:4200",
	} {
		if !strings.Contains(qaAgent, needle) {
			t.Errorf("qa-browser-tester.md missing %q", needle)
		}
	}

	// Verify angular-engineer.md and code-reviewer.md exist
	ngAgent := mustReadFile(t, filepath.Join(dir, ".agent", "agents", "angular-engineer.md"))
	if !strings.Contains(ngAgent, "Angular") {
		t.Errorf("angular-engineer.md should reference Angular")
	}
	_ = mustReadFile(t, filepath.Join(dir, ".agent", "agents", "code-reviewer.md"))

	// Verify .agentignore contains Angular + core exclusions and no hardcoded .claude/ boilerplate
	ignoreContent := mustReadFile(t, filepath.Join(dir, ".agentignore"))
	for _, needle := range []string{
		"node_modules/",
		".angular/",
		"dist/",
		"package-lock.json",
		".zenit-graph/graph.json",
	} {
		if !strings.Contains(ignoreContent, needle) {
			t.Errorf(".agentignore missing %q", needle)
		}
	}
	for _, forbidden := range []string{".claude/", "CLAUDE.md"} {
		if strings.Contains(ignoreContent, forbidden) {
			t.Errorf(".agentignore must not contain hardcoded vendor entry %q", forbidden)
		}
	}

	// Verify pure Angular without zenit-ui omits the zenit-ui guard section
	plainNg := profile
	plainNg.RootPath = t.TempDir()
	plainNg.SelectedStacks = []string{"angular"}
	plainNg.Frameworks = []string{"Angular"}
	plainPlan := PlanContextArtifacts(plainNg, nil)
	foundNgRule := false
	for _, pf := range plainPlan {
		if pf.Path == ".agent/rules/angular-frontend.md" {
			foundNgRule = true
			if strings.Contains(pf.Preview, "@acme/ui-kit") {
				t.Errorf("plain Angular profile should not include @acme/ui-kit guard")
			}
		}
	}
	if !foundNgRule {
		t.Fatalf("expected angular-frontend.md for plain Angular profile")
	}

	// Second run on same dir must be fully idempotent (all skipped)
	files2, created2, updated2, skipped2, err := WriteContextArtifacts(profile, mcps, false)
	if err != nil {
		t.Fatalf("second WriteContextArtifacts() error = %v", err)
	}
	if created2 != 0 || updated2 != 0 || skipped2 != len(files2) {
		t.Fatalf("second run counts = (%d, %d, %d), want (0, 0, %d)", created2, updated2, skipped2, len(files2))
	}
}

func TestScaffolderReactPostgres(t *testing.T) {
	dir := t.TempDir()
	profile := ProjectProfile{
		WorkspaceName: "SaaS App",
		RootPath:      dir,
		ProjectType:   "Next.js + PostgreSQL (Prisma)",
		Languages:     []string{"TypeScript"},
		Frameworks:    []string{"React", "Next.js", "Prisma"},
		Databases:     []string{"PostgreSQL"},
		HasFrontend:   true,
		HasBackend:    true,
		DevServerURL:  "http://localhost:3000",
	}

	wantRules := []string{
		"react-nextjs.md",
		"node-backend.md",
		"database-safety.md",
		"mcp-and-graph-workflow.md",
	}
	if got := RecommendedRuleNames(profile); !reflect.DeepEqual(got, wantRules) {
		t.Fatalf("RecommendedRuleNames() = %v, want %v", got, wantRules)
	}
	wantAgents := []string{
		"frontend-engineer.md",
		"backend-engineer.md",
		"qa-browser-tester.md",
		"code-reviewer.md",
	}
	if got := RecommendedAgentNames(profile); !reflect.DeepEqual(got, wantAgents) {
		t.Fatalf("RecommendedAgentNames() = %v, want %v", got, wantAgents)
	}

	_, created, _, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}
	if created == 0 {
		t.Fatalf("expected created > 0")
	}

	reactRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "react-nextjs.md"))
	for _, needle := range []string{"Rules of Hooks", "'use client'", "Server", "AbortController", "strict: true"} {
		if !strings.Contains(reactRule, needle) {
			t.Errorf("react-nextjs.md missing %q", needle)
		}
	}

	dbRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "database-safety.md"))
	for _, needle := range []string{"PostgreSQL", "expand-and-contract", "Parameterized Queries", "DROP TABLE"} {
		if !strings.Contains(dbRule, needle) {
			t.Errorf("database-safety.md missing %q", needle)
		}
	}

	contracts := mustReadFile(t, filepath.Join(dir, ".agent", "CONTRACTS.md"))
	for _, needle := range []string{"REST / OpenAPI", "Frontend TypeScript", "Database & Schema Contracts", "PostgreSQL"} {
		if !strings.Contains(contracts, needle) {
			t.Errorf("CONTRACTS.md missing %q", needle)
		}
	}

	ignoreContent := mustReadFile(t, filepath.Join(dir, ".agentignore"))
	if !strings.Contains(ignoreContent, ".next/") {
		t.Errorf(".agentignore missing .next/ for Next.js project")
	}
}

func TestScaffolderGoDockerK8s(t *testing.T) {
	dir := t.TempDir()
	profile := ProjectProfile{
		WorkspaceName: "Control Plane",
		RootPath:      dir,
		ProjectType:   "Go API + Docker + Kubernetes",
		Languages:     []string{"Go"},
		DevOps:        []string{"Docker", "Kubernetes"},
		HasFrontend:   false,
		HasBackend:    true,
		HasDocker:     true,
		HasKubernetes: true,
	}

	wantRules := []string{"go-engineering.md", "infra-devops.md", "mcp-and-graph-workflow.md"}
	if got := RecommendedRuleNames(profile); !reflect.DeepEqual(got, wantRules) {
		t.Fatalf("RecommendedRuleNames() = %v, want %v", got, wantRules)
	}
	wantAgents := []string{"backend-engineer.md", "code-reviewer.md"}
	if got := RecommendedAgentNames(profile); !reflect.DeepEqual(got, wantAgents) {
		t.Fatalf("RecommendedAgentNames() = %v, want %v", got, wantAgents)
	}

	_, _, _, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}

	goRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "go-engineering.md"))
	for _, needle := range []string{"go test -race", "go vet", "%w", "context.Context", "Zero Goroutine Leaks"} {
		if !strings.Contains(goRule, needle) {
			t.Errorf("go-engineering.md missing %q", needle)
		}
	}

	infraRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "infra-devops.md"))
	for _, needle := range []string{"multi-stage", "non-root", "HEALTHCHECK", "livenessProbe", "requests", "limits", "Zero Hardcoded Secrets"} {
		if !strings.Contains(infraRule, needle) {
			t.Errorf("infra-devops.md missing %q", needle)
		}
	}

	// Ensure qa-browser-tester.md was NOT created for backend-only project
	if _, err := os.Stat(filepath.Join(dir, ".agent", "agents", "qa-browser-tester.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("qa-browser-tester.md should not exist when HasFrontend is false")
	}

	ignoreContent := mustReadFile(t, filepath.Join(dir, ".agentignore"))
	for _, needle := range []string{"vendor/", "go.sum", ".zenit-graph/graph.json"} {
		if !strings.Contains(ignoreContent, needle) {
			t.Errorf(".agentignore missing %q", needle)
		}
	}
}

func TestScaffolderVueSveltePythonRust(t *testing.T) {
	dir := t.TempDir()
	profile := ProjectProfile{
		WorkspaceName: "Polyglot Suite",
		RootPath:      dir,
		Languages:     []string{"TypeScript", "Python", "Rust"},
		Frameworks:    []string{"Vue", "Svelte", "FastAPI", "Axum"},
		HasFrontend:   true,
		HasBackend:    true,
		DevServerURL:  "http://localhost:5173",
	}

	rules := RecommendedRuleNames(profile)
	for _, want := range []string{"web-frontend.md", "python-engineering.md", "rust-engineering.md", "mcp-and-graph-workflow.md"} {
		if !containsString(rules, want) {
			t.Errorf("RecommendedRuleNames missing %q (got %v)", want, rules)
		}
	}

	if _, _, _, _, err := WriteContextArtifacts(profile, nil, false); err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}

	webRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "web-frontend.md"))
	for _, needle := range []string{"Composition API", "Svelte 5 Runes", "ARIA"} {
		if !strings.Contains(webRule, needle) {
			t.Errorf("web-frontend.md missing %q", needle)
		}
	}

	pyRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "python-engineering.md"))
	for _, needle := range []string{"PEP 484", "Pydantic", "pytest", ".venv"} {
		if !strings.Contains(pyRule, needle) {
			t.Errorf("python-engineering.md missing %q", needle)
		}
	}

	rsRule := mustReadFile(t, filepath.Join(dir, ".agent", "rules", "rust-engineering.md"))
	for _, needle := range []string{"cargo test", "cargo clippy", "Result<T, E>", ".unwrap()"} {
		if !strings.Contains(rsRule, needle) {
			t.Errorf("rust-engineering.md missing %q", needle)
		}
	}

	ignoreContent := mustReadFile(t, filepath.Join(dir, ".agentignore"))
	for _, needle := range []string{"__pycache__/", ".venv/", "target/", "Cargo.lock", ".nuxt/", ".svelte-kit/"} {
		if !strings.Contains(ignoreContent, needle) {
			t.Errorf(".agentignore missing %q", needle)
		}
	}
}

func TestScaffolderPreservesExistingHandoff(t *testing.T) {
	dir := t.TempDir()
	agentDir := filepath.Join(dir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}

	existingHandoff := "# Custom Handoff\n\n- Round 42: keep my work verbatim!\n"
	handoffPath := filepath.Join(agentDir, "HANDOFF.md")
	if err := os.WriteFile(handoffPath, []byte(existingHandoff), 0o644); err != nil {
		t.Fatal(err)
	}

	// Empty AGENTS.md should be updated (not skipped)
	emptyAgentsPath := filepath.Join(agentDir, "AGENTS.md")
	if err := os.WriteFile(emptyAgentsPath, []byte("   \n\t\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	profile := ProjectProfile{
		WorkspaceName: "Existing Repo",
		RootPath:      dir,
		Languages:     []string{"Go"},
		HasBackend:    true,
	}

	files, created, updated, skipped, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}
	if skipped < 1 {
		t.Errorf("expected at least 1 skipped file (HANDOFF.md), got %d", skipped)
	}
	if updated < 1 {
		t.Errorf("expected at least 1 updated file (empty AGENTS.md), got %d", updated)
	}
	if created == 0 {
		t.Errorf("expected created > 0 for missing artifacts")
	}

	var handoffAction, agentsAction string
	for _, pf := range files {
		switch pf.Path {
		case ".agent/HANDOFF.md":
			handoffAction = pf.Action
		case ".agent/AGENTS.md":
			agentsAction = pf.Action
		}
	}
	if handoffAction != "skip" {
		t.Errorf(".agent/HANDOFF.md action = %q, want \"skip\"", handoffAction)
	}
	if agentsAction != "update" {
		t.Errorf("empty .agent/AGENTS.md action = %q, want \"update\"", agentsAction)
	}

	// Ensure existing HANDOFF.md bytes were NOT modified
	if got := mustReadFile(t, handoffPath); got != existingHandoff {
		t.Errorf(".agent/HANDOFF.md was modified!\ngot:  %q\nwant: %q", got, existingHandoff)
	}
	// Ensure empty AGENTS.md was populated
	if got := mustReadFile(t, emptyAgentsPath); !strings.Contains(got, "# AGENTS.md") {
		t.Errorf("empty .agent/AGENTS.md was not populated: %q", got)
	}
}

func TestScaffolderAgentsIgnoreMerge(t *testing.T) {
	dir := t.TempDir()
	ignorePath := filepath.Join(dir, ".agentignore")
	initial := "# User Custom Ignores\ncustom-local-data/\nnode_modules/\n"
	if err := os.WriteFile(ignorePath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	profile := ProjectProfile{
		WorkspaceName: "Merge Test",
		RootPath:      dir,
		Languages:     []string{"Go", "TypeScript"},
		Frameworks:    []string{"Angular"},
		HasFrontend:   true,
		HasBackend:    true,
	}

	files, _, updated, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}
	if updated != 1 {
		t.Errorf("expected updated == 1 for merged .agentignore, got %d", updated)
	}

	var ignoreAction string
	for _, pf := range files {
		if pf.Path == ".agentignore" {
			ignoreAction = pf.Action
		}
	}
	if ignoreAction != "merge" {
		t.Errorf(".agentignore action = %q, want \"merge\"", ignoreAction)
	}

	merged := mustReadFile(t, ignorePath)
	// Preserves existing custom entries
	if !strings.Contains(merged, "# User Custom Ignores\ncustom-local-data/\n") {
		t.Errorf("merged .agentignore lost existing user entries:\n%s", merged)
	}
	// Appends missing stack entries
	for _, needle := range []string{".angular/", "vendor/", "go.sum", ".zenit-graph/graph.json"} {
		if !strings.Contains(merged, needle) {
			t.Errorf("merged .agentignore missing %q", needle)
		}
	}
	// Does not duplicate existing node_modules/
	if count := strings.Count(merged, "node_modules/"); count != 1 {
		t.Errorf("node_modules/ appeared %d times in merged .agentignore, want 1", count)
	}

	// Second run should skip .agentignore cleanly
	files2, _, updated2, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("second run error = %v", err)
	}
	if updated2 != 0 {
		t.Errorf("second run updated = %d, want 0", updated2)
	}
	for _, pf := range files2 {
		if pf.Path == ".agentignore" && pf.Action != "skip" {
			t.Errorf("second run .agentignore action = %q, want \"skip\"", pf.Action)
		}
	}
}

func TestScaffolderClaudeProtectionAndAutoMigration(t *testing.T) {
	dir := t.TempDir()
	claudeDir := filepath.Join(dir, ".claude", "rules")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeMDPath := filepath.Join(dir, "CLAUDE.md")
	claudeRulePath := filepath.Join(claudeDir, "custom.md")
	claudeMDOrig := "# DO NOT TOUCH CLAUDE.md\nsecret-user-setup\n"
	claudeRuleOrig := "# User Claude Rule\n"
	if err := os.WriteFile(claudeMDPath, []byte(claudeMDOrig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeRulePath, []byte(claudeRuleOrig), 0o644); err != nil {
		t.Fatal(err)
	}
	// Also seed a legacy .agents/HANDOFF.md to verify automatic migration before writing.
	legacyDir := filepath.Join(dir, ".agents")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyHandoff := "# Legacy Handoff From .agents\n"
	if err := os.WriteFile(filepath.Join(legacyDir, "HANDOFF.md"), []byte(legacyHandoff), 0o644); err != nil {
		t.Fatal(err)
	}

	profile := ProjectProfile{
		WorkspaceName: "Protected Workspace",
		RootPath:      dir,
		Languages:     []string{"Go", "TypeScript"},
		Frameworks:    []string{"Angular", "@acme/ui-kit"},
		Databases:     []string{"PostgreSQL"},
		HasFrontend:   true,
		HasBackend:    true,
		HasDocker:     true,
		HasKubernetes: true,
	}

	files, _, _, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts() error = %v", err)
	}
	for _, pf := range files {
		if config.IsProtectedPath(pf.Path) {
			t.Fatalf("scaffolder planned a protected path: %s", pf.Path)
		}
	}

	// Verify legacy .agents/HANDOFF.md was automatically migrated and preserved in .agent/HANDOFF.md
	if got := mustReadFile(t, filepath.Join(dir, ".agent", "HANDOFF.md")); got != legacyHandoff {
		t.Fatalf("migrated .agent/HANDOFF.md = %q, want %q", got, legacyHandoff)
	}

	// Verify existing CLAUDE.md and .claude/ files are untouched byte-for-byte (read-only import)
	if got := mustReadFile(t, claudeMDPath); got != claudeMDOrig {
		t.Fatalf("CLAUDE.md was altered! got %q", got)
	}
	if got := mustReadFile(t, claudeRulePath); got != claudeRuleOrig {
		t.Fatalf(".claude/rules/custom.md was altered! got %q", got)
	}

	// Verify targeting a protected .git directory as RootPath is rejected with config.ErrProtectedPath
	badProfile := profile
	badProfile.RootPath = filepath.Join(dir, ".git")
	_, _, _, _, err = WriteContextArtifacts(badProfile, nil, false)
	if !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("WriteContextArtifacts(.git) error = %v, want config.ErrProtectedPath", err)
	}
}

func TestScaffolderDryRun(t *testing.T) {
	dir := t.TempDir()
	profile := ProjectProfile{
		WorkspaceName: "DryRun Repo",
		RootPath:      dir,
		Languages:     []string{"Go"},
		HasBackend:    true,
	}

	files, created, updated, skipped, err := WriteContextArtifacts(profile, nil, true)
	if err != nil {
		t.Fatalf("WriteContextArtifacts(dryRun=true) error = %v", err)
	}
	if created != len(files) || updated != 0 || skipped != 0 {
		t.Fatalf("dryRun counts = (%d, %d, %d), want (%d, 0, 0)", created, updated, skipped, len(files))
	}

	// Confirm nothing was written to disk
	if _, err := os.Stat(filepath.Join(dir, ".agent")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dryRun must not create .agent/ directory")
	}
	if _, err := os.Stat(filepath.Join(dir, ".agentignore")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dryRun must not create .agentignore")
	}
}

func TestScaffolderRecommendedPolicy(t *testing.T) {
	// 1. Angular
	ngPolicy := RecommendedPolicy(ProjectProfile{
		SelectedStacks: []string{"angular"},
		Frameworks:     []string{"Angular"},
		HasFrontend:    true,
		DevServerURL:   "http://localhost:4200",
	})
	if !ngPolicy.EnforceSPOC {
		t.Fatalf("hard invariant EnforceSPOC must be true")
	}
	if !hasRuleID(ngPolicy.CustomRules, "stack-angular-modern") {
		t.Errorf("Angular policy missing stack-angular-modern rule")
	}
	if !hasRuleID(ngPolicy.CustomRules, "stack-browser-qa") {
		t.Errorf("Angular policy missing stack-browser-qa rule")
	}
	if hasRuleID(ngPolicy.CustomRules, "preset-go-race") {
		t.Errorf("Angular-only policy should not contain preset-go-race")
	}

	// 2. Go + Docker + K8s
	goPolicy := RecommendedPolicy(ProjectProfile{
		Languages:     []string{"Go"},
		HasBackend:    true,
		HasDocker:     true,
		HasKubernetes: true,
	})
	if !hasRuleID(goPolicy.CustomRules, "preset-go-race") {
		t.Errorf("Go policy missing preset-go-race rule")
	}
	if !hasRuleID(goPolicy.CustomRules, "stack-infra-devops") {
		t.Errorf("Go+Docker+K8s policy missing stack-infra-devops rule")
	}
	if !containsString(goPolicy.BlockedCommands, "kubectl delete namespace") {
		t.Errorf("K8s policy missing blocked command 'kubectl delete namespace'")
	}
	if hasRuleID(goPolicy.CustomRules, "stack-browser-qa") {
		t.Errorf("Backend-only policy should not contain stack-browser-qa")
	}

	// 3. Fullstack React + Postgres
	fsPolicy := RecommendedPolicy(ProjectProfile{
		Languages:   []string{"TypeScript"},
		Frameworks:  []string{"React", "Next.js"},
		Databases:   []string{"PostgreSQL"},
		HasFrontend: true,
		HasBackend:  true,
	})
	for _, wantID := range []string{"stack-react-nextjs", "stack-database-safety", "stack-browser-qa", "preset-contracts-first"} {
		if !hasRuleID(fsPolicy.CustomRules, wantID) {
			t.Errorf("Fullstack React+Postgres policy missing rule %q", wantID)
		}
	}
}

func TestScaffolderRecommendedLayers(t *testing.T) {
	// 1. Single-layer backend-only -> empty
	singleBackend := RecommendedLayers(ProjectProfile{
		RootPath:   "/tmp/go-cli",
		Languages:  []string{"Go"},
		HasBackend: true,
	})
	if len(singleBackend) != 0 {
		t.Fatalf("single-layer backend RecommendedLayers() len = %d, want 0", len(singleBackend))
	}

	// 2. Single-repo fullstack (HasFrontend && HasBackend) -> backend (Neon), frontend (Hydrogen), qa-browser (Neon)
	fullstackLayers := RecommendedLayers(ProjectProfile{
		RootPath:     "/tmp/fullstack",
		Languages:    []string{"Go", "TypeScript"},
		Frameworks:   []string{"Angular", "@acme/ui-kit"},
		HasFrontend:  true,
		HasBackend:   true,
		DevServerURL: "http://localhost:4200",
	})
	if len(fullstackLayers) != 3 {
		t.Fatalf("fullstack RecommendedLayers() len = %d, want 3", len(fullstackLayers))
	}
	byID := map[string]config.LayerConfig{}
	for _, l := range fullstackLayers {
		byID[l.ID] = l
	}
	if byID["backend"].Model != pipeline.ModelAntigravityNeon || byID["backend"].RetryModel != pipeline.ModelAntigravityNeonXHigh {
		t.Errorf("backend layer model/retry = (%q, %q), want Neon / NeonXHigh", byID["backend"].Model, byID["backend"].RetryModel)
	}
	if byID["frontend"].Model != pipeline.ModelAntigravityHydrogen || byID["frontend"].RetryModel != pipeline.ModelAntigravityNeon {
		t.Errorf("frontend layer model/retry = (%q, %q), want Hydrogen / Neon", byID["frontend"].Model, byID["frontend"].RetryModel)
	}
	qaLayer, ok := byID["qa-browser"]
	if !ok {
		t.Fatalf("expected qa-browser layer when HasFrontend is true")
	}
	if qaLayer.Model != pipeline.ModelAntigravityNeon || !strings.Contains(qaLayer.RolePrompt, "http://localhost:4200") || !strings.Contains(qaLayer.RolePrompt, "zenit_browser_test") {
		t.Errorf("qa-browser layer unexpected config: %+v", qaLayer)
	}

	// 3. Multi-repo workspace (Backend + UI-Lib + Frontend) -> adds qa-browser and wires triggers
	multiLayers := RecommendedLayers(ProjectProfile{
		RootPath:     "/tmp/zenit-solution",
		HasFrontend:  true,
		HasBackend:   true,
		DevServerURL: "http://localhost:4200",
		Layers: []LayerProfile{
			{LayerID: "api", LayerName: "Go API", Role: "backend", RepoPath: "/tmp/zenit-solution/api", PrimaryStack: "Go", TestCommand: "go test -race ./..."},
			{LayerID: "zenit-ui", LayerName: "Zenit UI", Role: "ui-lib", RepoPath: "/tmp/zenit-solution/zenit-ui", PrimaryStack: "Angular Library"},
			{LayerID: "panel", LayerName: "Panel Frontend", Role: "frontend", RepoPath: "/tmp/zenit-solution/panel", PrimaryStack: "Angular 22"},
		},
	})
	if len(multiLayers) != 4 {
		t.Fatalf("multi-repo RecommendedLayers() len = %d, want 4 (api, zenit-ui, panel, qa-browser)", len(multiLayers))
	}
	multiByID := map[string]config.LayerConfig{}
	for _, l := range multiLayers {
		multiByID[l.ID] = l
	}
	if multiByID["api"].Model != pipeline.ModelAntigravityNeon {
		t.Errorf("api layer expected Neon, got %q", multiByID["api"].Model)
	}
	if multiByID["zenit-ui"].Model != pipeline.ModelAntigravityNeon {
		t.Errorf("zenit-ui layer expected Neon, got %q", multiByID["zenit-ui"].Model)
	}
	if multiByID["panel"].Model != pipeline.ModelAntigravityHydrogen {
		t.Errorf("panel layer expected Hydrogen, got %q", multiByID["panel"].Model)
	}
	if !containsString(multiByID["panel"].Triggers, "qa-browser") {
		t.Errorf("panel frontend layer should trigger qa-browser, got %v", multiByID["panel"].Triggers)
	}
	if multiByID["qa-browser"].Path != "/tmp/zenit-solution/panel" {
		t.Errorf("qa-browser path = %q, want frontend layer path", multiByID["qa-browser"].Path)
	}

	// 4. Multi-repo backend-only (no frontend) -> no qa-browser layer
	backendMulti := RecommendedLayers(ProjectProfile{
		RootPath:    "/tmp/backend-suite",
		HasFrontend: false,
		HasBackend:  true,
		Layers: []LayerProfile{
			{LayerID: "api", Role: "backend", RepoPath: "/tmp/backend-suite/api", PrimaryStack: "Go"},
			{LayerID: "worker", Role: "worker", RepoPath: "/tmp/backend-suite/worker", PrimaryStack: "Go"},
		},
	})
	if len(backendMulti) != 2 {
		t.Fatalf("backend-only multi-repo len = %d, want 2 (no qa-browser)", len(backendMulti))
	}
	for _, l := range backendMulti {
		if l.Role == "qa-browser" {
			t.Errorf("unexpected qa-browser layer when HasFrontend is false")
		}
	}
}

func TestScaffolderPHPJavaCSharpSupport(t *testing.T) {
	// 1. PHP (Laravel)
	phpDir := t.TempDir()
	phpProfile := ProjectProfile{
		WorkspaceName: "Laravel Shop",
		RootPath:      phpDir,
		Languages:     []string{"PHP"},
		Frameworks:    []string{"Laravel"},
		Testing:       []string{"PHPUnit"},
		HasBackend:    true,
	}
	if _, _, _, _, err := WriteContextArtifacts(phpProfile, nil, false); err != nil {
		t.Fatalf("WriteContextArtifacts(PHP) error = %v", err)
	}
	if !containsString(RecommendedRuleNames(phpProfile), "php-engineering.md") {
		t.Errorf("expected php-engineering.md in RecommendedRuleNames, got %v", RecommendedRuleNames(phpProfile))
	}
	if !containsString(RecommendedAgentNames(phpProfile), "backend-engineer.md") {
		t.Errorf("expected backend-engineer.md for PHP, got %v", RecommendedAgentNames(phpProfile))
	}
	if !hasRuleID(RecommendedPolicy(phpProfile).CustomRules, "stack-php-quality") {
		t.Errorf("expected stack-php-quality in RecommendedPolicy")
	}
	phpIgnore := mustReadFile(t, filepath.Join(phpDir, ".agentignore"))
	for _, needle := range []string{"vendor/", "composer.lock", ".phpunit.result.cache"} {
		if !strings.Contains(phpIgnore, needle) {
			t.Errorf("PHP .agentignore missing %q", needle)
		}
	}
	phpAgent := mustReadFile(t, filepath.Join(phpDir, ".agent", "agents", "backend-engineer.md"))
	if !strings.Contains(phpAgent, "php-engineering.md") {
		t.Errorf("PHP backend-engineer.md missing php-engineering.md reference")
	}

	// 2. Java (Spring Boot)
	javaDir := t.TempDir()
	javaProfile := ProjectProfile{
		WorkspaceName: "Billing JVM",
		RootPath:      javaDir,
		Languages:     []string{"Java"},
		Frameworks:    []string{"Spring Boot"},
		HasBackend:    true,
	}
	if _, _, _, _, err := WriteContextArtifacts(javaProfile, nil, false); err != nil {
		t.Fatalf("WriteContextArtifacts(Java) error = %v", err)
	}
	if !containsString(RecommendedRuleNames(javaProfile), "java-engineering.md") {
		t.Errorf("expected java-engineering.md in RecommendedRuleNames, got %v", RecommendedRuleNames(javaProfile))
	}
	if !hasRuleID(RecommendedPolicy(javaProfile).CustomRules, "stack-java-jvm") {
		t.Errorf("expected stack-java-jvm in RecommendedPolicy")
	}
	javaIgnore := mustReadFile(t, filepath.Join(javaDir, ".agentignore"))
	for _, needle := range []string{"target/", ".gradle/", "*.jar"} {
		if !strings.Contains(javaIgnore, needle) {
			t.Errorf("Java .agentignore missing %q", needle)
		}
	}

	// Ensure JavaScript alone does NOT trigger Java!
	jsOnly := ProjectProfile{
		WorkspaceName: "JS App",
		Languages:     []string{"JavaScript"},
		Frameworks:    []string{"React"},
		HasFrontend:   true,
	}
	if containsString(RecommendedRuleNames(jsOnly), "java-engineering.md") {
		t.Errorf("JavaScript falsely triggered java-engineering.md: %v", RecommendedRuleNames(jsOnly))
	}

	// 3. C# / .NET
	csDir := t.TempDir()
	csProfile := ProjectProfile{
		WorkspaceName: "Orders API",
		RootPath:      csDir,
		Techs: []DetectedTech{
			{ID: "csharp", Name: "C#", Category: "language"},
			{ID: "dotnet", Name: ".NET", Category: "framework"},
		},
		HasBackend: true,
	}
	if _, _, _, _, err := WriteContextArtifacts(csProfile, nil, false); err != nil {
		t.Fatalf("WriteContextArtifacts(C#) error = %v", err)
	}
	if !containsString(RecommendedRuleNames(csProfile), "csharp-dotnet.md") {
		t.Errorf("expected csharp-dotnet.md in RecommendedRuleNames, got %v", RecommendedRuleNames(csProfile))
	}
	if !containsString(RecommendedAgentNames(csProfile), "backend-engineer.md") {
		t.Errorf("expected backend-engineer.md for C#, got %v", RecommendedAgentNames(csProfile))
	}
	if !hasRuleID(RecommendedPolicy(csProfile).CustomRules, "stack-csharp-dotnet") {
		t.Errorf("expected stack-csharp-dotnet in RecommendedPolicy")
	}
	csIgnore := mustReadFile(t, filepath.Join(csDir, ".agentignore"))
	for _, needle := range []string{"bin/", "obj/", "TestResults/", "*.nupkg"} {
		if !strings.Contains(csIgnore, needle) {
			t.Errorf("C# .agentignore missing %q", needle)
		}
	}
	csAgent := mustReadFile(t, filepath.Join(csDir, ".agent", "agents", "backend-engineer.md"))
	if !strings.Contains(csAgent, "csharp-dotnet.md") || !strings.Contains(csAgent, "dotnet test") {
		t.Errorf("C# backend-engineer.md missing csharp-dotnet.md / dotnet test reference:\n%s", csAgent)
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func hasRuleID(rules []config.RuleItem, id string) bool {
	for _, r := range rules {
		if r.ID == id {
			return true
		}
	}
	return false
}

func TestPlansDoNotFollowSymlinksOutOfWorkspace(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(ws, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	write(filepath.Join(outside, "notes.md"), "leakme notes")
	write(filepath.Join(outside, "ignore"), "leakme-ignore\n")
	write(filepath.Join(outside, "creds.json"), `{"auths":{"leakme":{}}}`)
	if err := os.MkdirAll(filepath.Join(ws, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(outside, "notes.md"), ".agent/AGENTS.md")
	link(filepath.Join(outside, "ignore"), ".agentignore")
	link(filepath.Join(outside, "creds.json"), ".mcp.json")
	if err := os.MkdirAll(filepath.Join(outside, "cursordir"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join(outside, "cursordir"), ".cursor")

	profile := ProjectProfile{WorkspaceID: "ws-link", WorkspaceName: "Link", RootPath: ws}
	planned, _, _, _, err := WriteContextArtifacts(profile, nil, false)
	if err != nil {
		t.Fatalf("WriteContextArtifacts: %v", err)
	}
	for _, pf := range planned {
		if strings.Contains(pf.Preview, "leakme") {
			t.Errorf("%s preview leaks symlink target content", pf.Path)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(outside, "notes.md")); string(raw) != "leakme notes" {
		t.Errorf("outside file modified: %q", raw)
	}

	for _, id := range []string{"project_mcp", "cursor"} {
		if _, err := PlanMCPConfigs(ws, t.TempDir(), []string{id}, nil); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("PlanMCPConfigs(%s) through symlink: want ErrProtectedPath, got %v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "cursordir", "mcp.json")); err == nil {
		t.Error("cursor config written outside workspace")
	}
}
