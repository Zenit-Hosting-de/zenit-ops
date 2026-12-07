package envarch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func findTech(techs []DetectedTech, id string) (DetectedTech, bool) {
	for _, tech := range techs {
		if tech.ID == id {
			return tech, true
		}
	}
	return DetectedTech{}, false
}

func TestStackPresets(t *testing.T) {
	presets := StackPresets()
	if len(presets) != 9 {
		t.Fatalf("expected 9 curated stack presets, got %d", len(presets))
	}

	want := map[string]struct {
		label    string
		category string
		devURL   string
		mcps     []string
	}{
		"angular": {"Angular (Standalone & Signals)", "frontend", "http://127.0.0.1:4200", []string{"zenit-ops", "angular-cli", "context7", "playwright"}},
		"react":   {"React + Vite / TypeScript", "frontend", "http://127.0.0.1:5173", []string{"zenit-ops", "context7", "playwright"}},
		"nextjs":  {"Next.js Fullstack (App Router)", "fullstack", "http://127.0.0.1:3000", []string{"zenit-ops", "context7", "playwright", "postgres"}},
		"vue":     {"Vue 3 / Nuxt", "frontend", "http://127.0.0.1:5173", []string{"zenit-ops", "context7", "playwright"}},
		"svelte":  {"Svelte / SvelteKit", "frontend", "http://127.0.0.1:5173", []string{"zenit-ops", "context7", "playwright"}},
		"go":      {"Go Backend / CLI / Microservice", "backend", "http://127.0.0.1:8080", []string{"zenit-ops", "context7", "github"}},
		"node-ts": {"Node.js / TypeScript API (Express/NestJS/Fastify)", "backend", "http://127.0.0.1:3000", []string{"zenit-ops", "context7", "postgres"}},
		"python":  {"Python / FastAPI / Django", "backend", "http://127.0.0.1:8000", []string{"zenit-ops", "context7", "postgres"}},
		"rust":    {"Rust / Cargo / Axum", "systems", "http://127.0.0.1:8080", []string{"zenit-ops", "context7"}},
	}

	seen := make(map[string]bool)
	for _, p := range presets {
		if seen[p.ID] {
			t.Fatalf("duplicate preset id: %s", p.ID)
		}
		seen[p.ID] = true
		exp, ok := want[p.ID]
		if !ok {
			t.Fatalf("unexpected preset id: %s", p.ID)
		}
		if p.Label != exp.label {
			t.Errorf("preset %s label = %q, want %q", p.ID, p.Label, exp.label)
		}
		if p.Category != exp.category {
			t.Errorf("preset %s category = %q, want %q", p.ID, p.Category, exp.category)
		}
		if p.DefaultDevURL != exp.devURL {
			t.Errorf("preset %s devURL = %q, want %q", p.ID, p.DefaultDevURL, exp.devURL)
		}
		if !reflect.DeepEqual(p.RecommendedMCP, exp.mcps) {
			t.Errorf("preset %s mcps = %v, want %v", p.ID, p.RecommendedMCP, exp.mcps)
		}
		if strings.TrimSpace(p.Description) == "" {
			t.Errorf("preset %s has empty description", p.ID)
		}
	}

	// Ensure returned slice is fresh (mutating it does not affect future calls)
	presets[0].Label = "mutated"
	if StackPresets()[0].Label == "mutated" {
		t.Fatal("StackPresets must return a fresh slice copy")
	}
}

func TestDetectRepo_AngularZenitUI_AndIgnoresClaudeFiles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "package.json", `{
		"name": "zenit-portal",
		"scripts": {
			"start": "ng serve",
			"build": "ng build",
			"test": "playwright test"
		},
		"dependencies": {
			"@angular/core": "^22.1.0",
			"@acme/ui-kit": "^0.3.0",
			"tailwindcss": "^4.0.0",
			"primeng": "^19.0.0"
		},
		"devDependencies": {
			"typescript": "~5.8.0",
			"@playwright/test": "^1.51.0",
			"nx": "^20.0.0"
		}
	}`)
	writeTestFile(t, dir, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	// Add .claude/ and CLAUDE.md decoy files that must NEVER be inspected.
	writeTestFile(t, dir, ".claude/settings.json", `{"rust": true, "django": true, "kubernetes": true}`)
	writeTestFile(t, dir, "CLAUDE.md", "We secretly use Rust, Django, and Kubernetes here.\n")

	layer := DetectRepo(dir, "frontend", "Portal Frontend", "frontend")

	if layer.PackageManager != "pnpm" {
		t.Errorf("PackageManager = %q, want pnpm", layer.PackageManager)
	}
	if layer.DevServerURL != "http://127.0.0.1:4200" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:4200", layer.DevServerURL)
	}
	if layer.BuildCommand != "pnpm run build" {
		t.Errorf("BuildCommand = %q, want pnpm run build", layer.BuildCommand)
	}
	if layer.TestCommand != "pnpm test" {
		t.Errorf("TestCommand = %q, want pnpm test", layer.TestCommand)
	}

	ang, ok := findTech(layer.Techs, "angular")
	if !ok || ang.Version != "22.1.0" {
		t.Fatalf("expected angular 22.1.0, got %+v (ok=%v)", ang, ok)
	}
	if !containsStr(layer.Frameworks, "Tailwind CSS") || !containsStr(layer.Frameworks, "PrimeNG") {
		t.Errorf("expected Tailwind CSS and PrimeNG in Frameworks, got %v", layer.Frameworks)
	}
	if !containsStr(layer.Testing, "Playwright") {
		t.Errorf("expected Playwright in Testing, got %v", layer.Testing)
	}
	if !containsStr(layer.DevOps, "Nx") {
		t.Errorf("expected Nx in DevOps, got %v", layer.DevOps)
	}
	if !strings.Contains(layer.PrimaryStack, "Angular 22") {
		t.Errorf("PrimaryStack = %q, expected Angular 22", layer.PrimaryStack)
	}

	// Ensure decoy .claude / CLAUDE.md content was completely ignored
	for _, forbidden := range []string{"rust", "django", "kubernetes"} {
		if _, found := findTech(layer.Techs, forbidden); found {
			t.Errorf("forbidden tech %q was detected; .claude/CLAUDE.md must never be read", forbidden)
		}
	}
}

func TestDetectRepo_ReactVitePrismaPostgres(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "package.json", `{
		"name": "saas-web",
		"scripts": {
			"dev": "vite",
			"build": "vite build",
			"test": "vitest run"
		},
		"dependencies": {
			"react": "^19.0.0",
			"@prisma/client": "^6.4.0",
			"pg": "^8.13.0"
		},
		"devDependencies": {
			"vite": "^6.1.0",
			"vitest": "^3.0.0",
			"typescript": "^5.7.0"
		}
	}`)
	writeTestFile(t, dir, "yarn.lock", "# yarn lockfile v1\n")
	writeTestFile(t, dir, "prisma/schema.prisma", `datasource db { provider = "postgresql" }`)

	layer := DetectRepo(dir, "web", "SaaS Web", "frontend")

	if layer.PackageManager != "yarn" {
		t.Errorf("PackageManager = %q, want yarn", layer.PackageManager)
	}
	if layer.DevServerURL != "http://127.0.0.1:5173" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:5173", layer.DevServerURL)
	}
	if layer.BuildCommand != "yarn build" {
		t.Errorf("BuildCommand = %q, want yarn build", layer.BuildCommand)
	}
	if layer.TestCommand != "yarn test" {
		t.Errorf("TestCommand = %q, want yarn test", layer.TestCommand)
	}
	if !containsStr(layer.Frameworks, "React") || !containsStr(layer.Frameworks, "Vite") {
		t.Errorf("expected React and Vite, got %v", layer.Frameworks)
	}
	if !containsStr(layer.Databases, "Prisma") || !containsStr(layer.Databases, "PostgreSQL") {
		t.Errorf("expected Prisma and PostgreSQL, got %v", layer.Databases)
	}
	if !containsStr(layer.Testing, "Vitest") {
		t.Errorf("expected Vitest, got %v", layer.Testing)
	}
	if layer.PrimaryStack != "React + Vite" {
		t.Errorf("PrimaryStack = %q, want React + Vite", layer.PrimaryStack)
	}
}

func TestDetectRepo_GoDockerK8s(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", `module example.com/orders-api

go 1.24.0

require (
	github.com/gin-gonic/gin v1.10.0
	github.com/jackc/pgx/v5 v5.7.2
	github.com/redis/go-redis/v9 v9.7.0
	google.golang.org/grpc v1.70.0
)
`)
	writeTestFile(t, dir, "Dockerfile", "FROM golang:1.24-alpine\n")
	writeTestFile(t, dir, "compose.yml", "services:\n  api:\n    build: .\n")
	writeTestFile(t, dir, "k8s/deployment.yaml", "apiVersion: apps/v1\nkind: Deployment\n")
	writeTestFile(t, dir, "Chart.yaml", "apiVersion: v2\nname: orders-api\n")
	writeTestFile(t, dir, "infra/main.tf", `resource "null_resource" "example" {}`)
	writeTestFile(t, dir, ".github/workflows/ci.yml", "name: CI\n")
	writeTestFile(t, dir, ".git/config", "[remote \"origin\"]\n\turl = git@github.com:example/orders-api.git\n")

	ws := config.Workspace{
		ID:   "ws-go-1",
		Name: "Orders API",
		Path: dir,
	}
	profile := DetectWorkspace(ws, AnalyzeRequest{})

	if !profile.HasBackend || profile.HasFrontend {
		t.Errorf("expected HasBackend=true HasFrontend=false, got backend=%v frontend=%v", profile.HasBackend, profile.HasFrontend)
	}
	if !profile.HasDocker || !profile.HasKubernetes || !profile.HasGitHub {
		t.Errorf("expected Docker/K8s/GitHub all true, got docker=%v k8s=%v github=%v", profile.HasDocker, profile.HasKubernetes, profile.HasGitHub)
	}
	goTech, ok := findTech(profile.Techs, "go")
	if !ok || goTech.Version != "1.24.0" {
		t.Errorf("expected go 1.24.0, got %+v (ok=%v)", goTech, ok)
	}
	if !containsStr(profile.Frameworks, "Gin") || !containsStr(profile.Frameworks, "gRPC") {
		t.Errorf("expected Gin and gRPC in Frameworks, got %v", profile.Frameworks)
	}
	if !containsStr(profile.Databases, "PostgreSQL") || !containsStr(profile.Databases, "Redis") {
		t.Errorf("expected PostgreSQL and Redis in Databases, got %v", profile.Databases)
	}
	for _, wantDevOps := range []string{"Docker", "Docker Compose", "Kubernetes", "Helm", "Terraform", "GitHub Actions", "GitHub"} {
		if !containsStr(profile.DevOps, wantDevOps) {
			t.Errorf("expected %q in DevOps, got %v", wantDevOps, profile.DevOps)
		}
	}
	if profile.DevServerURL != "http://127.0.0.1:8080" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:8080", profile.DevServerURL)
	}
	if profile.ProjectType != "Go (Gin) Backend" {
		t.Errorf("ProjectType = %q, want Go (Gin) Backend", profile.ProjectType)
	}
}

func TestDetectRepo_PythonFastAPI(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "pyproject.toml", `
[project]
name = "billing-api"
requires-python = ">=3.12"
dependencies = [
  "fastapi>=0.115.0",
  "sqlalchemy>=2.0.0",
  "psycopg[binary]>=3.2.0",
]

[dependency-groups]
dev = ["pytest>=8.3.0"]

[tool.uv]
managed = true
`)
	writeTestFile(t, dir, "uv.lock", "version = 1\n")

	layer := DetectRepo(dir, "py", "Billing API", "backend")

	if layer.PackageManager != "uv" {
		t.Errorf("PackageManager = %q, want uv", layer.PackageManager)
	}
	if layer.TestCommand != "uv run pytest" {
		t.Errorf("TestCommand = %q, want uv run pytest", layer.TestCommand)
	}
	if layer.DevServerURL != "http://127.0.0.1:8000" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:8000", layer.DevServerURL)
	}
	py, ok := findTech(layer.Techs, "python")
	if !ok || py.Version != "3.12" {
		t.Errorf("expected python 3.12, got %+v (ok=%v)", py, ok)
	}
	if !containsStr(layer.Frameworks, "FastAPI") {
		t.Errorf("expected FastAPI, got %v", layer.Frameworks)
	}
	if !containsStr(layer.Databases, "SQLAlchemy") || !containsStr(layer.Databases, "PostgreSQL") {
		t.Errorf("expected SQLAlchemy and PostgreSQL, got %v", layer.Databases)
	}
	if !containsStr(layer.Testing, "pytest") {
		t.Errorf("expected pytest, got %v", layer.Testing)
	}
	if layer.PrimaryStack != "Python FastAPI" {
		t.Errorf("PrimaryStack = %q, want Python FastAPI", layer.PrimaryStack)
	}
}

func TestDetectRepo_AdditionalEcosystemsAndNestedLayout(t *testing.T) {
	t.Run("Rust Axum SQLx", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "Cargo.toml", `
[package]
name = "edge-gw"
edition = "2024"

[dependencies]
axum = "0.8"
tokio = { version = "1", features = ["full"] }
sqlx = { version = "0.8", features = ["postgres", "runtime-tokio"] }
`)
		layer := DetectRepo(dir, "rust", "Edge GW", "backend")
		if layer.PackageManager != "cargo" || layer.BuildCommand != "cargo build" || layer.TestCommand != "cargo test" {
			t.Errorf("unexpected cargo cmds: pm=%q build=%q test=%q", layer.PackageManager, layer.BuildCommand, layer.TestCommand)
		}
		if !containsStr(layer.Frameworks, "Axum") || !containsStr(layer.Frameworks, "Tokio") {
			t.Errorf("expected Axum and Tokio, got %v", layer.Frameworks)
		}
		if !containsStr(layer.Databases, "SQLx") || !containsStr(layer.Databases, "PostgreSQL") {
			t.Errorf("expected SQLx and PostgreSQL, got %v", layer.Databases)
		}
	})

	t.Run("Nested web/package.json + backend/go.mod", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "web/package.json", `{
			"dependencies": {
				"@sveltejs/kit": "^2.15.0",
				"svelte": "^5.0.0"
			},
			"devDependencies": {
				"vite": "^6.0.0",
				"typescript": "^5.7.0"
			}
		}`)
		writeTestFile(t, dir, "web/bun.lock", "")
		writeTestFile(t, dir, "backend/go.mod", "module example.com/app/backend\n\ngo 1.23\n\nrequire github.com/labstack/echo/v4 v4.13.0\n")

		layer := DetectRepo(dir, "mono", "Monorepo", "")
		if layer.PackageManager != "bun" {
			t.Errorf("PackageManager = %q, want bun", layer.PackageManager)
		}
		if layer.DevServerURL != "http://127.0.0.1:5173" {
			t.Errorf("DevServerURL = %q, want http://127.0.0.1:5173", layer.DevServerURL)
		}
		if !containsStr(layer.Frameworks, "SvelteKit") || !containsStr(layer.Frameworks, "Echo") {
			t.Errorf("expected SvelteKit and Echo, got %v", layer.Frameworks)
		}
	})

	t.Run("PHP Laravel, Java Spring Boot, .NET", func(t *testing.T) {
		phpDir := t.TempDir()
		writeTestFile(t, phpDir, "composer.json", `{"require":{"php":"^8.3","laravel/framework":"^11.0"},"require-dev":{"phpunit/phpunit":"^11.0"}}`)
		phpLayer := DetectRepo(phpDir, "php", "Shop", "backend")
		if !containsStr(phpLayer.Frameworks, "Laravel") || phpLayer.TestCommand != "php artisan test" {
			t.Errorf("unexpected PHP layer: frameworks=%v test=%q", phpLayer.Frameworks, phpLayer.TestCommand)
		}

		javaDir := t.TempDir()
		writeTestFile(t, javaDir, "pom.xml", `<project><dependencies><dependency><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>`)
		javaLayer := DetectRepo(javaDir, "java", "Core", "backend")
		if !containsStr(javaLayer.Frameworks, "Spring Boot") || javaLayer.PackageManager != "maven" {
			t.Errorf("unexpected Java layer: frameworks=%v pm=%q", javaLayer.Frameworks, javaLayer.PackageManager)
		}

		netDir := t.TempDir()
		writeTestFile(t, netDir, "Billing.csproj", `<Project Sdk="Microsoft.NET.Sdk.Web"><ItemGroup><PackageReference Include="Npgsql" Version="9.0.0" /></ItemGroup></Project>`)
		netLayer := DetectRepo(netDir, "dotnet", "Billing", "backend")
		if !containsStr(netLayer.Frameworks, ".NET") || !containsStr(netLayer.Databases, "PostgreSQL") {
			t.Errorf("unexpected .NET layer: frameworks=%v dbs=%v", netLayer.Frameworks, netLayer.Databases)
		}
	})
}

func TestDetectWorkspace_MultiRepoSolution(t *testing.T) {
	root := t.TempDir()
	beDir := filepath.Join(root, "backend")
	feDir := filepath.Join(root, "frontend")
	uiDir := filepath.Join(root, "zenit-ui")

	writeTestFile(t, beDir, "go.mod", "module example.com/be\n\ngo 1.24.0\n\nrequire github.com/jackc/pgx/v5 v5.7.0\n")
	writeTestFile(t, beDir, "Dockerfile", "FROM scratch\n")

	writeTestFile(t, feDir, "package.json", `{
		"scripts": {"build": "ng build", "test": "ng test"},
		"dependencies": {
			"@angular/core": "^22.1.0",
			"zenit-ui": "npm:@acme/ui-kit@^0.2.4"
		},
		"devDependencies": {
			"typescript": "^5.8.0",
			"@playwright/test": "^1.50.0"
		}
	}`)
	writeTestFile(t, uiDir, "package.json", `{
		"dependencies": {"@angular/core": "^22.1.0"},
		"devDependencies": {"@storybook/angular": "^8.6.0", "typescript": "^5.8.0"}
	}`)

	ws := config.Workspace{
		ID:   "ws-sol-1",
		Name: "Zenit Cloud Suite",
		Path: beDir,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Go API", Role: "backend", Path: beDir},
			{ID: "frontend", Name: "Cloud Portal", Role: "frontend", Path: feDir},
			{ID: "ui-lib", Name: "Zenit UI", Role: "ui-lib", Path: uiDir},
		},
	}

	profile := DetectWorkspace(ws, AnalyzeRequest{})

	if len(profile.Layers) != 3 {
		t.Fatalf("expected 3 layers, got %d", len(profile.Layers))
	}
	if !profile.HasFrontend || !profile.HasBackend || !profile.HasDocker {
		t.Errorf("expected frontend+backend+docker, got fe=%v be=%v docker=%v", profile.HasFrontend, profile.HasBackend, profile.HasDocker)
	}
	if profile.DevServerURL != "http://127.0.0.1:4200" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:4200 (frontend priority)", profile.DevServerURL)
	}
	if profile.ProjectType != "Angular 22 + Go Backend (Multi-Repo)" {
		t.Errorf("ProjectType = %q, want Angular 22 + Go Backend (Multi-Repo)", profile.ProjectType)
	}
	if !containsStr(profile.SelectedStacks, "angular") || !containsStr(profile.SelectedStacks, "go") {
		t.Errorf("SelectedStacks = %v, expected angular and go", profile.SelectedStacks)
	}
	if !containsStr(profile.Testing, "Playwright") || !containsStr(profile.Testing, "Storybook") {
		t.Errorf("expected Playwright and Storybook in Testing, got %v", profile.Testing)
	}
	if !strings.Contains(profile.Summary, "Multi-Repo-Solution (3 Layer)") {
		t.Errorf("unexpected German summary: %q", profile.Summary)
	}

	// Verify non-nil JSON slices (no "null" arrays in marshaled output)
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatalf("json marshal: %v", err)
	}
	if strings.Contains(string(raw), ":null") {
		t.Errorf("marshaled ProjectProfile contains null slice: %s", string(raw))
	}
}

func TestDetectWorkspace_ProjectHintAndSelectedStacksOverride(t *testing.T) {
	emptyDir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-hint-1",
		Name: "Greenfield",
		Path: emptyDir,
	}

	req := AnalyzeRequest{
		ProjectHint:    "Angular 22 Frontend mit Tailwind, Go API, Postgres, Redis, Docker, k8s und Playwright",
		SelectedStacks: []string{"angular", "go", "postgres"},
		DevServerURL:   "http://127.0.0.1:4321",
	}

	profile := DetectWorkspace(ws, req)

	if profile.DevServerURL != "http://127.0.0.1:4321" {
		t.Errorf("DevServerURL = %q, want override http://127.0.0.1:4321", profile.DevServerURL)
	}
	if profile.UserDescription != req.ProjectHint {
		t.Errorf("UserDescription = %q, want %q", profile.UserDescription, req.ProjectHint)
	}
	if !profile.HasFrontend || !profile.HasBackend || !profile.HasDocker || !profile.HasKubernetes {
		t.Errorf("flags mismatch: fe=%v be=%v docker=%v k8s=%v", profile.HasFrontend, profile.HasBackend, profile.HasDocker, profile.HasKubernetes)
	}
	for _, id := range []string{"angular", "tailwindcss", "go", "postgres", "redis", "docker", "kubernetes", "playwright"} {
		tech, ok := findTech(profile.Techs, id)
		if !ok {
			t.Errorf("expected hinted/selected tech %q to be present", id)
			continue
		}
		if tech.Confidence != "user_override" {
			t.Errorf("tech %q confidence = %q, want user_override", id, tech.Confidence)
		}
	}
	if ang, _ := findTech(profile.Techs, "angular"); ang.Version != "22" {
		t.Errorf("expected Angular version 22 parsed from ProjectHint, got %q", ang.Version)
	}
	if profile.ProjectType != "Angular 22 + Go Backend" {
		t.Errorf("ProjectType = %q, want Angular 22 + Go Backend", profile.ProjectType)
	}
}

func TestDetectWorkspace_HintWordBoundariesAndNonNilSlices(t *testing.T) {
	ws := config.Workspace{
		ID:   "ws-empty",
		Name: "Empty",
		Path: filepath.Join(t.TempDir(), "does-not-exist"),
	}
	profile := DetectWorkspace(ws, AnalyzeRequest{
		ProjectHint: "Django Backend mit MongoDB",
	})

	if _, found := findTech(profile.Techs, "go"); found {
		t.Fatal("word-boundary bug: 'Django' or 'MongoDB' falsely matched 'go'")
	}
	if _, found := findTech(profile.Techs, "django"); !found {
		t.Fatal("expected django to match")
	}
	if _, found := findTech(profile.Techs, "mongodb"); !found {
		t.Fatal("expected mongodb to match")
	}

	// Verify all slices are non-nil even on an empty/missing workspace
	emptyProfile := DetectWorkspace(config.Workspace{ID: "ws-none", Name: "None"}, AnalyzeRequest{})
	if emptyProfile.SelectedStacks == nil || emptyProfile.Languages == nil || emptyProfile.Frameworks == nil ||
		emptyProfile.Databases == nil || emptyProfile.DevOps == nil || emptyProfile.Testing == nil ||
		emptyProfile.Techs == nil || emptyProfile.Layers == nil {
		t.Fatalf("all ProjectProfile slices must be non-nil: %+v", emptyProfile)
	}
}

func TestDetectWorkspace_LiveZenitOpsSmoke(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		t.Skipf("skipping live smoke test: go.mod not found at %s", repoRoot)
	}

	ws := config.Workspace{
		ID:   "ws-zenit-ops",
		Name: "zenit-ops",
		Path: repoRoot,
	}
	profile := DetectWorkspace(ws, AnalyzeRequest{})

	if !profile.HasFrontend || !profile.HasBackend {
		t.Fatalf("zenit-ops must detect both frontend and backend, got fe=%v be=%v", profile.HasFrontend, profile.HasBackend)
	}
	if !profile.HasGitHub {
		t.Errorf("zenit-ops should detect GitHub via .github/workflows or .git/config")
	}
	if _, ok := findTech(profile.Techs, "go"); !ok {
		t.Errorf("zenit-ops must detect Go")
	}
	ang, ok := findTech(profile.Techs, "angular")
	if !ok {
		t.Errorf("zenit-ops must detect Angular from frontend/package.json")
	} else if !strings.HasPrefix(ang.Version, "22.") {
		t.Errorf("expected Angular 22.x in zenit-ops, got %q", ang.Version)
	}
	if profile.DevServerURL != "http://127.0.0.1:4200" {
		t.Errorf("DevServerURL = %q, want http://127.0.0.1:4200", profile.DevServerURL)
	}
	if !strings.Contains(profile.ProjectType, "Angular 22") || !strings.Contains(profile.ProjectType, "Go Backend") {
		t.Errorf("ProjectType = %q, expected Angular 22 + Go Backend", profile.ProjectType)
	}
	if strings.TrimSpace(profile.Summary) == "" {
		t.Errorf("Summary must not be empty")
	}
	t.Logf("Live zenit-ops fingerprint: ProjectType=%q Summary=%q TechCount=%d", profile.ProjectType, profile.Summary, len(profile.Techs))
}

func TestDetectRepoSkipsDeviceFileManifests(t *testing.T) {
	if fi, err := os.Stat("/dev/zero"); err != nil || fi.Mode().IsRegular() {
		t.Skip("/dev/zero unavailable")
	}
	root := t.TempDir()
	writeTestFile(t, root, "package.json", `{"dependencies":{"react":"18.0.0"}}`)
	for _, rel := range []string{"go.mod", "prisma/schema.prisma", "backend/package.json"} {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/zero", full); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	done := make(chan LayerProfile, 1)
	go func() { done <- DetectRepo(root, "root", "x", "") }()
	select {
	case layer := <-done:
		if _, ok := findTech(layer.Techs, "react"); !ok {
			t.Errorf("regular manifest no longer detected: %+v", layer.Techs)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("DetectRepo kept reading a /dev/zero manifest symlink")
	}
}
