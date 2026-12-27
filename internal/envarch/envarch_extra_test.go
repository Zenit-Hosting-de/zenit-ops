package envarch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func TestDetectExtra_EmptyAndInvalidRepoPaths(t *testing.T) {
	t.Run("empty path", func(t *testing.T) {
		got := DetectRepo("   ", "", "", "  backend  ")
		if got.LayerID != "root" || got.LayerName != "root" || got.Role != "backend" || got.PrimaryStack != "Unbekannt" {
			t.Fatalf("unexpected empty-path LayerProfile: %+v", got)
		}
	})

	t.Run("nonexistent path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		got := DetectRepo(missing, "", "", "")
		if got.LayerID != "root" || got.LayerName != "does-not-exist" || got.PrimaryStack != "Unbekannt" {
			t.Fatalf("unexpected nonexistent-path LayerProfile: %+v", got)
		}
	})

	t.Run("regular file instead of dir", func(t *testing.T) {
		dir := t.TempDir()
		f := filepath.Join(dir, "plain.txt")
		if err := os.WriteFile(f, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := DetectRepo(f, "file-layer", "", "")
		if got.PrimaryStack != "Unbekannt" {
			t.Fatalf("expected Unbekannt for file path, got %q", got.PrimaryStack)
		}
	})
}

func TestDetectExtra_TechAccumulatorAndVersions(t *testing.T) {
	if confidenceRank("user_override") != 3 ||
		confidenceRank("high") != 2 ||
		confidenceRank("medium") != 1 ||
		confidenceRank("low") != 0 ||
		confidenceRank("") != 0 {
		t.Fatalf("unexpected confidenceRank values")
	}

	acc := newTechAccumulator()
	acc.add(DetectedTech{ID: "  ", Name: "Ignored"})
	if len(acc.list()) != 0 {
		t.Fatalf("expected empty ID to be ignored")
	}

	acc.add(DetectedTech{ID: "Custom", Confidence: "", Evidence: ""})
	acc.add(DetectedTech{
		ID:         "custom",
		Name:       "Custom Tech",
		Category:   "backend",
		Version:    "1.2.3",
		Confidence: "user_override",
		Evidence:   "a.toml",
	})
	acc.add(DetectedTech{
		ID:         "custom",
		Confidence: "medium",
		Evidence:   "a.toml",
	})
	acc.add(DetectedTech{
		ID:       "custom",
		Evidence: "b.toml",
	})

	got, ok := acc.get("CUSTOM")
	if !ok {
		t.Fatal("expected custom tech to exist")
	}
	if got.Name != "Custom Tech" || got.Category != "backend" || got.Version != "1.2.3" || got.Confidence != "user_override" || got.Evidence != "a.toml, b.toml" {
		t.Fatalf("unexpected merged tech: %+v", got)
	}

	versionCases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"*", ""},
		{"latest", ""},
		{"npm:@scope/pkg@^0.2.4", "0.2.4"},
		{"^20.11.2", "20.11.2"},
		{"no-semver-here", ""},
	}
	for _, tc := range versionCases {
		if got := cleanVersion(tc.raw); got != tc.want {
			t.Errorf("cleanVersion(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if extractMajor("") != "" || extractMajor("latest") != "" || extractMajor("^22.3.1") != "22" {
		t.Fatalf("unexpected extractMajor results")
	}
	if formatWithMajor("Angular", "") != "Angular" || formatWithMajor("Angular", "22.3.1") != "Angular 22" {
		t.Fatalf("unexpected formatWithMajor results")
	}
}

func TestDetectExtra_PackageJSONAndPrismaAllBranches(t *testing.T) {
	t.Run("invalid package.json ignored", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "package.json", "{not valid json")
		acc := newTechAccumulator()
		res := inspectPackageJSON(dir, dir, "", filepath.Join(dir, "package.json"), "package.json", acc)
		if res.packageManager != "" || len(acc.list()) != 0 {
			t.Fatalf("expected empty result for invalid package.json, got res=%+v techs=%+v", res, acc.list())
		}
	})

	t.Run("tsconfig fallback and broad deps", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "web/tsconfig.json", `{}`)
		writeTestFile(t, dir, "web/package.json", `{
			"packageManager": "yarn@4.1.0",
			"scripts": {"test:e2e": "playwright test", "build": "vite build"},
			"dependencies": {
				"@remix-run/react": "^2.0.0",
				"nuxt3": "^3.10.0",
				"@sveltejs/kit": "^2.0.0",
				"svelte": "^5.0.0",
				"astro": "^4.0.0",
				"@angular/material": "^19.0.0",
				"@nx/workspace": "^20.0.0",
				"hono": "^4.0.0",
				"@trpc/server": "^11.0.0",
				"drizzle-orm": "^0.30.0",
				"typeorm": "^0.3.0",
				"postgres": "^3.4.0",
				"mysql2": "^3.9.0",
				"mongodb": "^6.0.0",
				"redis": "^4.6.0",
				"better-sqlite3": "^9.0.0",
				"playwright": "^1.44.0",
				"cypress": "^13.0.0",
				"jest": "^29.0.0",
				"karma": "^6.4.0",
				"@storybook/react": "^8.0.0"
			}
		}`)
		acc := newTechAccumulator()
		res := inspectPackageJSON(dir, filepath.Join(dir, "web"), "web", filepath.Join(dir, "web/package.json"), "web/package.json", acc)
		if res.packageManager != "yarn" {
			t.Fatalf("packageManager = %q, want yarn", res.packageManager)
		}
		if res.testCmd != "cd web && yarn test:e2e" || res.buildCmd != "cd web && yarn build" {
			t.Fatalf("unexpected yarn commands: %+v", res)
		}
		if res.frontendDevURL != "http://127.0.0.1:3000" || res.backendDevURL != "http://127.0.0.1:3000" {
			t.Fatalf("unexpected dev URLs: %+v", res)
		}
		for _, id := range []string{"typescript", "remix", "nuxt", "sveltekit", "svelte", "astro", "angular-material", "nx", "hono", "trpc", "drizzle", "typeorm", "postgres", "mysql", "mongodb", "redis", "sqlite", "playwright", "cypress", "jest", "karma", "storybook"} {
			if !acc.has(id) {
				t.Errorf("expected tech %q to be detected", id)
			}
		}
	})

	t.Run("alternate aliases and pure javascript", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "package-lock.json", `{}`)
		writeTestFile(t, dir, "package.json", `{
			"dependencies": {
				"remix": "^1.0.0",
				"@nx/angular": "^20.0.0",
				"mysql": "^2.18.0",
				"mongoose": "^8.0.0",
				"ioredis": "^5.0.0",
				"sqlite3": "^5.1.0",
				"storybook": "^8.1.0"
			}
		}`)
		acc := newTechAccumulator()
		res := inspectPackageJSON(dir, dir, "", filepath.Join(dir, "package.json"), "package.json", acc)
		if res.packageManager != "npm" {
			t.Fatalf("expected npm, got %q", res.packageManager)
		}
		for _, id := range []string{"javascript", "remix", "nx", "mysql", "mongodb", "redis", "sqlite", "storybook"} {
			if !acc.has(id) {
				t.Errorf("expected tech %q to be detected", id)
			}
		}

		// nx.json fallback + bun/pnpm packageManager + DevServerURLs
		dir2 := t.TempDir()
		writeTestFile(t, dir2, "nx.json", `{}`)
		writeTestFile(t, dir2, "package.json", `{"packageManager":"bun@1.1.0","dependencies":{"astro":"^4.0.0"}}`)
		acc2 := newTechAccumulator()
		res2 := inspectPackageJSON(dir2, dir2, "", filepath.Join(dir2, "package.json"), "package.json", acc2)
		if res2.packageManager != "bun" || res2.frontendDevURL != "http://127.0.0.1:4321" || !acc2.has("nx") {
			t.Fatalf("unexpected bun/astro/nx result: res=%+v", res2)
		}

		dir3 := t.TempDir()
		writeTestFile(t, dir3, "package.json", `{"packageManager":"pnpm@9.0.0","dependencies":{"svelte":"^5.0.0"}}`)
		acc3 := newTechAccumulator()
		res3 := inspectPackageJSON(dir3, dir3, "", filepath.Join(dir3, "package.json"), "package.json", acc3)
		if res3.packageManager != "pnpm" || res3.frontendDevURL != "http://127.0.0.1:5173" {
			t.Fatalf("unexpected pnpm/svelte result: res=%+v", res3)
		}

		dir4 := t.TempDir()
		writeTestFile(t, dir4, "package.json", `{"dependencies":{"@sveltejs/kit":"^2.0.0"}}`)
		acc4 := newTechAccumulator()
		if res4 := inspectPackageJSON(dir4, dir4, "", filepath.Join(dir4, "package.json"), "package.json", acc4); res4.frontendDevURL != "http://127.0.0.1:5173" {
			t.Fatalf("unexpected sveltekit devURL: %q", res4.frontendDevURL)
		}

		dir5 := t.TempDir()
		writeTestFile(t, dir5, "package.json", `{"dependencies":{"next":"^15.0.0"}}`)
		acc5 := newTechAccumulator()
		if res5 := inspectPackageJSON(dir5, dir5, "", filepath.Join(dir5, "package.json"), "package.json", acc5); res5.frontendDevURL != "http://127.0.0.1:3000" {
			t.Fatalf("unexpected next devURL: %q", res5.frontendDevURL)
		}

		dir6 := t.TempDir()
		writeTestFile(t, dir6, "package.json", `{"dependencies":{"react":"^19.0.0"}}`)
		acc6 := newTechAccumulator()
		if res6 := inspectPackageJSON(dir6, dir6, "", filepath.Join(dir6, "package.json"), "package.json", acc6); res6.frontendDevURL != "http://127.0.0.1:3000" {
			t.Fatalf("unexpected react devURL: %q", res6.frontendDevURL)
		}
	})

	t.Run("package manager root lockfile fallback and script formatting", func(t *testing.T) {
		root := t.TempDir()
		sub := filepath.Join(root, "apps", "web")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, root, "pnpm-lock.yaml", "")
		pm, ev := detectJSPackageManager(root, sub, "apps/web", "")
		if pm != "pnpm" || ev != "pnpm-lock.yaml" {
			t.Fatalf("got pm=%q ev=%q, want pnpm / pnpm-lock.yaml", pm, ev)
		}
		if formatJSScriptCmd("pnpm", "test") != "pnpm test" ||
			formatJSScriptCmd("pnpm", "build") != "pnpm run build" ||
			formatJSScriptCmd("yarn", "build") != "yarn build" ||
			formatJSScriptCmd("bun", "test") != "bun run test" ||
			formatJSScriptCmd("npm", "test") != "npm test" ||
			formatJSScriptCmd("npm", "build") != "npm run build" {
			t.Fatalf("unexpected formatJSScriptCmd output")
		}
	})

	t.Run("prisma datasource providers", func(t *testing.T) {
		for _, tc := range []struct {
			provider string
			wantID   string
		}{
			{"postgresql", "postgres"},
			{"mysql", "mysql"},
			{"sqlite", "sqlite"},
			{"mongodb", "mongodb"},
		} {
			dir := t.TempDir()
			writeTestFile(t, dir, "prisma/schema.prisma", `datasource db { provider = "`+tc.provider+`" }`)
			acc := newTechAccumulator()
			inspectPrismaSchema(dir, "", acc)
			if !acc.has("prisma") || !acc.has(tc.wantID) {
				t.Errorf("provider %q: expected prisma and %q, got %+v", tc.provider, tc.wantID, acc.list())
			}
		}
	})
}

func TestDetectExtra_PythonComposerJavaDevOps(t *testing.T) {
	t.Run("python poetry uv pip flask django", func(t *testing.T) {
		dirPoetry := t.TempDir()
		writeTestFile(t, dirPoetry, "backend/poetry.lock", "")
		writeTestFile(t, dirPoetry, "backend/requirements.txt", "django==5.0\npytest==8.0\n")
		accPoetry := newTechAccumulator()
		resPoetry := inspectPython(filepath.Join(dirPoetry, "backend"), "backend", filepath.Join(dirPoetry, "backend/pyproject.toml"), filepath.Join(dirPoetry, "backend/requirements.txt"), accPoetry)
		if resPoetry.packageManager != "poetry" || resPoetry.testCmd != "cd backend && poetry run pytest" || resPoetry.backendDevURL != "http://127.0.0.1:8000" {
			t.Fatalf("unexpected poetry result: %+v", resPoetry)
		}

		dirUV := t.TempDir()
		writeTestFile(t, dirUV, "pyproject.toml", "[tool.uv]\n[project]\nrequires-python = \">=3.12\"\ndependencies = [\"flask\", \"pytest\"]\n")
		accUV := newTechAccumulator()
		resUV := inspectPython(dirUV, "", filepath.Join(dirUV, "pyproject.toml"), filepath.Join(dirUV, "requirements.txt"), accUV)
		if resUV.packageManager != "uv" || resUV.testCmd != "uv run pytest" || resUV.backendDevURL != "http://127.0.0.1:5000" {
			t.Fatalf("unexpected uv/flask result: %+v", resUV)
		}

		dirPip := t.TempDir()
		writeTestFile(t, dirPip, "requirements.txt", "requests==2.32\npytest==8.0\n")
		accPip := newTechAccumulator()
		resPip := inspectPython(dirPip, "", filepath.Join(dirPip, "pyproject.toml"), filepath.Join(dirPip, "requirements.txt"), accPip)
		if resPip.packageManager != "pip" || resPip.testCmd != "pytest" || resPip.backendDevURL != "http://127.0.0.1:8000" {
			t.Fatalf("unexpected pip result: %+v", resPip)
		}
	})

	t.Run("composer invalid symfony phpunit", func(t *testing.T) {
		dirBad := t.TempDir()
		writeTestFile(t, dirBad, "composer.json", "{broken")
		accBad := newTechAccumulator()
		if res := inspectComposerJSON(filepath.Join(dirBad, "composer.json"), "composer.json", accBad); res.backendDevURL != "" || len(accBad.list()) != 0 {
			t.Fatalf("expected empty result for broken composer.json")
		}

		dirSym := t.TempDir()
		writeTestFile(t, dirSym, "composer.json", `{"require":{"php":"^8.3","symfony/framework-bundle":"^7.0"},"require-dev":{"phpunit/phpunit":"^11.0"}}`)
		accSym := newTechAccumulator()
		resSym := inspectComposerJSON(filepath.Join(dirSym, "composer.json"), "composer.json", accSym)
		if !accSym.has("symfony") || !accSym.has("phpunit") || resSym.testCmd != "vendor/bin/phpunit" {
			t.Fatalf("unexpected symfony/phpunit result: res=%+v techs=%+v", resSym, accSym.list())
		}
	})

	t.Run("java gradle kts and maven", func(t *testing.T) {
		dirGradle := t.TempDir()
		writeTestFile(t, dirGradle, "build.gradle", "dependencies { implementation 'org.springframework.boot:spring-boot-starter'; testImplementation 'junit:junit'; runtimeOnly 'org.postgresql:postgresql' }")
		accG := newTechAccumulator()
		resG, found := inspectJava(dirGradle, "", accG)
		if !found || resG.packageManager != "gradle" || !accG.has("spring-boot") || !accG.has("postgres") || !accG.has("junit") {
			t.Fatalf("unexpected gradle result: found=%v res=%+v techs=%+v", found, resG, accG.list())
		}

		dirKts := t.TempDir()
		writeTestFile(t, dirKts, "build.gradle.kts", "dependencies { implementation(\"org.springframework.boot:spring-boot-starter\") }")
		accK := newTechAccumulator()
		resK, foundK := inspectJava(dirKts, "", accK)
		if !foundK || resK.packageManager != "gradle" || resK.buildCmd != "./gradlew build -x test" {
			t.Fatalf("unexpected gradle.kts result: found=%v res=%+v", foundK, resK)
		}

		dirNone := t.TempDir()
		if err := os.Mkdir(filepath.Join(dirNone, "pom.xml"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, foundNone := inspectJava(dirNone, "", newTechAccumulator()); foundNone {
			t.Fatalf("expected dir named pom.xml not to count as file")
		}
	})

	t.Run("devops helm charts terraform infra", func(t *testing.T) {
		dir1 := t.TempDir()
		writeTestFile(t, dir1, "frontend/Dockerfile", "FROM node:22")
		writeTestFile(t, dir1, "docker-compose.yaml", "services: {}")
		if err := os.MkdirAll(filepath.Join(dir1, "helm"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, dir1, "terraform/main.tf", "")
		writeTestFile(t, dir1, "frontend/playwright.config.ts", "")
		acc1 := newTechAccumulator()
		inspectDevOps(dir1, acc1)
		for _, id := range []string{"docker", "docker-compose", "helm", "kubernetes", "terraform", "playwright"} {
			if !acc1.has(id) {
				t.Errorf("expected devops tech %q in dir1", id)
			}
		}

		dir2 := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir2, "charts"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, dir2, "infra/cluster.tf", "")
		acc2 := newTechAccumulator()
		inspectDevOps(dir2, acc2)
		if !acc2.has("helm") || !acc2.has("kubernetes") || !acc2.has("terraform") {
			t.Fatalf("expected helm/kubernetes/terraform in dir2, got %+v", acc2.list())
		}
	})
}

func TestDetectExtra_StackTokensPresetsDevURLAndPrimaryStack(t *testing.T) {
	normCases := map[string]string{
		"ng":          "angular",
		"react-vite":  "react",
		"next.js":     "nextjs",
		"vue3":        "vue",
		"sveltekit":   "svelte",
		"golang":      "go",
		"express":     "node-ts",
		"py":          "python",
		"cargo":       "rust",
		"postgresql":  "postgres",
		"k8s":         "kubernetes",
		"mongo":       "mongodb",
		"tailwind":    "tailwindcss",
		"custom-tech": "custom-tech",
	}
	for in, want := range normCases {
		if got := normalizeStackID(in); got != want {
			t.Errorf("normalizeStackID(%q) = %q, want %q", in, got, want)
		}
	}

	allTokens := []string{
		"angular", "react", "vite", "nextjs", "vue", "nuxt", "svelte", "sveltekit", "astro",
		"go", "node-ts", "nestjs", "express", "fastify",
		"python", "fastapi", "django", "flask", "rust", "axum",
		"postgres", "mysql", "sqlite", "mongodb", "redis", "prisma",
		"docker", "kubernetes", "helm", "terraform", "github",
		"playwright", "cypress", "vitest", "jest", "pytest",
		"tailwindcss", "primeng",
	}
	accAll := newTechAccumulator()
	for _, tok := range allTokens {
		applyStackToken(tok, "test", accAll)
	}
	presets := inferStackPresets(accAll)
	for _, want := range []string{"angular", "nextjs", "vue", "svelte", "go", "node-ts", "python", "rust"} {
		if !slices.Contains(presets, want) {
			t.Errorf("expected preset %q in %v", want, presets)
		}
	}

	// hasFrontendSignal / hasBackendSignal via layer role
	if !hasFrontendSignal(newTechAccumulator(), []LayerProfile{{Role: "ui-lib"}}) {
		t.Error("expected hasFrontendSignal true for ui-lib role")
	}
	if !hasBackendSignal(newTechAccumulator(), []LayerProfile{{Role: "daemon"}}) {
		t.Error("expected hasBackendSignal true for daemon role")
	}

	// hasBackendTech direct coverage
	goOnly := newTechAccumulator()
	goOnly.add(DetectedTech{ID: "go", Name: "Go", Category: "language"})
	if !hasBackendTech(goOnly) {
		t.Error("expected hasBackendTech true for Go language")
	}
	beCat := newTechAccumulator()
	beCat.add(DetectedTech{ID: "custom", Name: "Custom", Category: "backend"})
	if !hasBackendTech(beCat) {
		t.Error("expected hasBackendTech true for backend category")
	}
	feOnly := newTechAccumulator()
	feOnly.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend"})
	if hasBackendTech(feOnly) {
		t.Error("expected hasBackendTech false for frontend-only tech")
	}

	// resolveWorkspaceDevURL fallback tiers
	if got := resolveWorkspaceDevURL([]LayerProfile{{Role: "backend", DevServerURL: "http://127.0.0.1:9000"}}, nil, newTechAccumulator()); got != "http://127.0.0.1:9000" {
		t.Errorf("tier 2 devURL = %q, want :9000", got)
	}
	if got := resolveWorkspaceDevURL(nil, []string{"go"}, newTechAccumulator()); got == "" {
		t.Errorf("tier 3 backend preset devURL should not be empty")
	}
	for _, tc := range []struct {
		id   string
		want string
	}{
		{"angular", "http://127.0.0.1:4200"},
		{"vite", "http://127.0.0.1:5173"},
		{"react", "http://127.0.0.1:3000"},
		{"fastapi", "http://127.0.0.1:8000"},
		{"rust", "http://127.0.0.1:8080"},
	} {
		a := newTechAccumulator()
		a.add(DetectedTech{ID: tc.id, Name: tc.id})
		if got := resolveWorkspaceDevURL(nil, nil, a); got != tc.want {
			t.Errorf("tier 4 devURL(%s) = %q, want %q", tc.id, got, tc.want)
		}
	}
	if got := resolveWorkspaceDevURL(nil, nil, newTechAccumulator()); got != "" {
		t.Errorf("expected empty devURL when no signals, got %q", got)
	}

	// buildPrimaryStack variants
	stackCases := []struct {
		ids       []string
		multiRepo bool
		want      string
	}{
		{[]string{"nextjs", "gin", "go"}, false, "Next.js Fullstack + Go (Gin) Backend"},
		{[]string{"nuxt", "echo", "go"}, false, "Nuxt + Go (Echo) Backend"},
		{[]string{"sveltekit", "fiber", "go"}, false, "SvelteKit + Go (Fiber) Backend"},
		{[]string{"remix", "chi", "go"}, true, "Remix + Go (Chi) Backend (Multi-Repo)"},
		{[]string{"vue", "vite", "django"}, false, "Vue + Vite + Python Django"},
		{[]string{"svelte", "vite", "flask"}, false, "Svelte + Vite + Python Flask"},
		{[]string{"astro", "python"}, false, "Astro + Python Backend"},
		{[]string{"axum"}, false, "Rust (Axum)"},
		{[]string{"actix-web"}, false, "Rust (Actix-web)"},
		{[]string{"rust"}, false, "Rust"},
		{[]string{"nestjs"}, false, "NestJS API"},
		{[]string{"fastify"}, false, "Fastify API"},
		{[]string{"express"}, false, "Express API"},
		{[]string{"hono"}, false, "Hono API"},
		{[]string{"nodejs"}, false, "Node.js API"},
		{[]string{"spring-boot"}, false, "Java Spring Boot"},
		{[]string{"java"}, false, "Java Backend"},
		{[]string{"laravel"}, false, "PHP Laravel"},
		{[]string{"symfony"}, false, "PHP Symfony"},
		{[]string{"php"}, false, "PHP Backend"},
		{[]string{"dotnet"}, false, ".NET Backend"},
		{[]string{"docker"}, false, "DevOps / Infrastruktur"},
		{nil, false, "Allgemeines Softwareprojekt"},
	}
	for _, tc := range stackCases {
		a := newTechAccumulator()
		for _, id := range tc.ids {
			a.add(DetectedTech{ID: id, Name: id})
		}
		if got := buildPrimaryStack(a, tc.multiRepo); got != tc.want {
			t.Errorf("buildPrimaryStack(%v, %v) = %q, want %q", tc.ids, tc.multiRepo, got, tc.want)
		}
	}
	langOnly := newTechAccumulator()
	langOnly.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language"})
	if got := buildPrimaryStack(langOnly, false); got != "TypeScript" {
		t.Errorf("buildPrimaryStack(langOnly) = %q, want TypeScript", got)
	}

	// DetectWorkspace edge cases: empty layer path, relative layer path, blank layer name, root DevOps, blank stack, URL override
	root := t.TempDir()
	writeTestFile(t, root, "Dockerfile", "FROM alpine")
	writeTestFile(t, root, "api/go.mod", "module example.com/api\n\ngo 1.24\n")
	prof := DetectWorkspace(config.Workspace{
		ID:   "ws-edge",
		Name: "Edge WS",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "root-layer", Name: "", Path: ""},
			{ID: "api-layer", Name: "API", Path: "api"},
		},
	}, AnalyzeRequest{
		SelectedStacks: []string{"  ", "k8s"},
		DevServerURL:   "http://127.0.0.1:4321",
	})
	if prof.DevServerURL != "http://127.0.0.1:4321" || !prof.HasDocker || !prof.HasKubernetes {
		t.Fatalf("unexpected DetectWorkspace profile: %+v", prof)
	}
	if prof.Layers[0].LayerName != "root-layer" {
		t.Fatalf("expected blank layer name to fall back to ID, got %q", prof.Layers[0].LayerName)
	}

	// Empty workspace path with empty layers
	emptyWS := DetectWorkspace(config.Workspace{ID: "empty", Name: ""}, AnalyzeRequest{})
	if emptyWS.ProjectType != "Allgemeines Softwareprojekt" {
		t.Fatalf("unexpected empty workspace ProjectType: %q", emptyWS.ProjectType)
	}
}

func TestMCPCatalogExtra_CanonicalTokensHelpersAndSanitization(t *testing.T) {
	sig := profileSignals{tokens: make(map[string]struct{})}
	inputs := []string{
		"", "angular-zenit", "@angular/core", "reactjs", "next.js", "nuxtjs", "sveltekit",
		"golang", "ts", "node/ts", "fastify", "py", "django", "flask", "actix",
		"playwright", "github", "pgvector", "prisma", "drizzle", "typeorm", "sqlite3",
		"docker compose", "dockerfile", "kubectl", "helm", "monorepo", "full-stack",
		"microservices", "openapi", "backend", "frontend", "documentation",
	}
	for _, in := range inputs {
		addCanonicalTokens(&sig, in)
	}
	for _, want := range []string{"angular-zenit", "angular", "react", "nextjs", "vue", "svelte", "go", "typescript", "node-ts", "python", "rust", "playwright", "github", "postgres", "postgresql", "prisma", "drizzle", "typeorm", "sqlite", "docker-compose", "docker", "kubernetes", "k8s", "helm", "multi-repo", "fullstack", "architecture", "api", "backend", "frontend", "docs"} {
		if !sig.has(want) {
			t.Errorf("expected canonical signal %q", want)
		}
	}

	if got := fallbackMatched(nil, "basis"); !slices.Equal(got, []string{"basis"}) {
		t.Errorf("fallbackMatched(nil) = %v", got)
	}
	if got := fallbackMatched([]string{"go"}, "basis"); !slices.Equal(got, []string{"go"}) {
		t.Errorf("fallbackMatched(non-empty) = %v", got)
	}

	if formatMatchedList(nil) != "" {
		t.Errorf("expected empty string for empty matched list")
	}
	if got := formatMatchedList([]string{"a", "b", "c"}); got != "a, b, c" {
		t.Errorf("formatMatchedList(3) = %q", got)
	}
	if got := formatMatchedList([]string{"a", "b", "c", "d", "e"}); got != "a, b, c +2" {
		t.Errorf("formatMatchedList(5) = %q", got)
	}

	cache := map[string]bool{"cached-tool": true}
	if isExecutableInstalled("   ", cache) {
		t.Errorf("expected blank command not installed")
	}
	if !isExecutableInstalled("cached-tool", cache) {
		t.Errorf("expected cached-tool hit to return true")
	}

	// sanitizeCustomMCP edge cases
	origLookPath := lookPathFn
	t.Cleanup(func() { lookPathFn = origLookPath })
	lookPathFn = func(file string) (string, error) { return "", errors.New("missing") }

	if _, ok := sanitizeCustomMCP(MCPServerSpec{ID: "  ", Command: "npx"}, cache); ok {
		t.Error("expected empty ID rejected")
	}
	if _, ok := sanitizeCustomMCP(MCPServerSpec{ID: "bad-sse", Transport: "sse"}, cache); ok {
		t.Error("expected sse without URL rejected")
	}
	if _, ok := sanitizeCustomMCP(MCPServerSpec{ID: "bad-http", Transport: "https", Command: "npx"}, cache); ok {
		t.Error("expected https without URL rejected")
	}

	promoted, ok := sanitizeCustomMCP(MCPServerSpec{
		ID:          "My Remote!",
		Transport:   "stdio",
		URL:         "https://example.com/mcp",
		Env:         map[string]string{"   ": "ignored"},
		RequiredEnv: []string{" TOKEN ", "TOKEN", ""},
		Triggers:    []string{" Go ", "go", ""},
	}, cache)
	if !ok || promoted.Transport != "http" || promoted.Name != promoted.ID || promoted.Category != "custom" || promoted.Env != nil || !promoted.InstalledLocally {
		t.Fatalf("unexpected promoted custom MCP: ok=%v spec=%+v", ok, promoted)
	}
	if !slices.Equal(promoted.RequiredEnv, []string{"TOKEN"}) || !slices.Equal(promoted.Triggers, []string{"go"}) {
		t.Fatalf("unexpected deduped slices: reqEnv=%v triggers=%v", promoted.RequiredEnv, promoted.Triggers)
	}

	defaultHTTP, ok := sanitizeCustomMCP(MCPServerSpec{ID: "auto-http", URL: "https://example.com/auto"}, cache)
	if !ok || defaultHTTP.Transport != "http" {
		t.Fatalf("expected URL-only custom MCP to default to http: %+v", defaultHTTP)
	}
	defaultStdio, ok := sanitizeCustomMCP(MCPServerSpec{ID: "auto-stdio", Transport: "weird", Command: "my-mcp"}, cache)
	if !ok || defaultStdio.Transport != "stdio" || defaultStdio.InstalledLocally {
		t.Fatalf("expected command custom MCP with unknown transport to default to stdio: %+v", defaultStdio)
	}

	// cloneMCPServerSpec deep copy isolation
	orig := MCPServerSpec{
		ID:          "orig",
		Args:        []string{"-y", "pkg"},
		RequiredEnv: []string{"KEY"},
		Triggers:    []string{"go"},
		Env:         map[string]string{"KEY": "val"},
	}
	cloned := cloneMCPServerSpec(orig)
	cloned.Args[0] = "mutated"
	cloned.RequiredEnv[0] = "OTHER"
	cloned.Triggers[0] = "rust"
	cloned.Env["KEY"] = "changed"
	if orig.Args[0] != "-y" || orig.RequiredEnv[0] != "KEY" || orig.Triggers[0] != "go" || orig.Env["KEY"] != "val" {
		t.Fatalf("cloneMCPServerSpec did not deep-copy fields: orig=%+v", orig)
	}
}

func TestScaffolderExtra_WriteGuardsAndAgentsIgnoreStates(t *testing.T) {
	// Dry-run with empty RootPath succeeds
	dryFiles, created, updated, skipped, err := WriteContextArtifacts(ProjectProfile{Languages: []string{"Go"}}, nil, true)
	if err != nil || len(dryFiles) == 0 || created == 0 || updated != 0 || skipped != 0 {
		t.Fatalf("unexpected dry-run with empty root: files=%d c=%d u=%d s=%d err=%v", len(dryFiles), created, updated, skipped, err)
	}

	// Non-dry-run with empty RootPath fails
	if _, _, _, _, err := WriteContextArtifacts(ProjectProfile{Languages: []string{"Go"}}, nil, false); err == nil {
		t.Fatal("expected error when writing with empty RootPath")
	}

	// Protected root path fails even in dry-run
	if _, _, _, _, err := WriteContextArtifacts(ProjectProfile{RootPath: filepath.Join(t.TempDir(), ".git")}, nil, true); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .git root, got %v", err)
	}

	// Empty .agentignore -> Action="update"
	dirEmpty := t.TempDir()
	writeTestFile(t, dirEmpty, ".agentignore", "   \n")
	files, _, upd, _, err := WriteContextArtifacts(ProjectProfile{RootPath: dirEmpty, Languages: []string{"Go"}}, nil, false)
	if err != nil || upd < 1 {
		t.Fatalf("expected empty .agentignore update, upd=%d err=%v", upd, err)
	}
	var ignorePlan PlannedFile
	for _, f := range files {
		if f.Path == ".agentignore" {
			ignorePlan = f
		}
	}
	if ignorePlan.Action != "update" {
		t.Fatalf("expected .agentignore action update, got %q", ignorePlan.Action)
	}

	// Complete .agentignore -> Action="skip"
	sig := extractStackSignals(ProjectProfile{Languages: []string{"Go"}})
	fullIgnore := planAgentsIgnore("", sig).Preview
	dirSkip := t.TempDir()
	writeTestFile(t, dirSkip, ".agentignore", fullIgnore)
	if got := planAgentsIgnore(dirSkip, sig); got.Action != "skip" {
		t.Fatalf("expected .agentignore action skip, got %q", got.Action)
	}

	// Partial .agentignore without trailing newline -> Action="merge"
	dirMerge := t.TempDir()
	writeTestFile(t, dirMerge, ".agentignore", "custom-cache/")
	merged := planAgentsIgnore(dirMerge, sig)
	if merged.Action != "merge" || !strings.Contains(merged.Preview, "custom-cache/\n\n# Added by Zenit Ops") {
		t.Fatalf("unexpected .agentignore merge result: %+v", merged)
	}

	// Blocked write when .agent is a regular file
	dirBlocked := t.TempDir()
	writeTestFile(t, dirBlocked, ".agent", "not-a-directory")
	if _, _, _, _, err := WriteContextArtifacts(ProjectProfile{RootPath: dirBlocked, Languages: []string{"Go"}}, nil, false); err == nil {
		t.Fatal("expected write error when .agent is a regular file")
	}
}

func TestScaffolderExtra_LayersSignalsAndHelpers(t *testing.T) {
	// RecommendedLayers with duplicate/empty/special IDs, blank names, protected RepoPath, ui-lib, daemon, infra, qa-browser
	protectedRoot := filepath.Join(t.TempDir(), ".git")
	singleProtected := RecommendedLayers(ProjectProfile{
		RootPath:    protectedRoot,
		HasFrontend: true,
		HasBackend:  true,
		Languages:   []string{"Go", "TypeScript"},
		Frameworks:  []string{"Angular"},
	})
	if len(singleProtected) != 3 || singleProtected[0].Path != "" {
		t.Fatalf("expected protected single-repo root cleared, got %+v", singleProtected)
	}

	multi := RecommendedLayers(ProjectProfile{
		RootPath:    "/ws",
		HasFrontend: true,
		Layers: []LayerProfile{
			{LayerID: "!!!", LayerName: "", PrimaryStack: "design-system", RepoPath: protectedRoot},
			{LayerID: "web app", LayerName: "", PrimaryStack: "Svelte", TestCommand: "npm test"},
			{LayerID: "web app", LayerName: "", PrimaryStack: "worker daemon"},
			{LayerID: "infra-stack", LayerName: "", PrimaryStack: "terraform helm"},
			{LayerID: "qa-e2e", LayerName: "", PrimaryStack: "playwright qa"},
		},
	})
	if len(multi) != 5 {
		t.Fatalf("expected no duplicate qa-browser layer when qa layer exists, got %d: %+v", len(multi), multi)
	}
	if multi[0].ID != "ui-lib" || multi[0].Path != "/ws" || multi[0].Name != "UI Library" {
		t.Fatalf("unexpected ui-lib layer normalization: %+v", multi[0])
	}
	if multi[1].ID != "web-app" || multi[2].ID != "web-app-3" {
		t.Fatalf("unexpected deduplicated layer IDs: %q, %q", multi[1].ID, multi[2].ID)
	}
	if multi[3].Name != "Infrastructure" || multi[4].Name != "Browser QA & E2E" {
		t.Fatalf("unexpected humanized names: %q, %q", multi[3].Name, multi[4].Name)
	}

	// inferLayerRole fallbacks
	if inferLayerRole(LayerProfile{LayerID: "svc"}) != "backend" {
		t.Errorf("expected default role backend")
	}

	// buildLayerRolePrompt edge cases
	p := buildLayerRolePrompt("api", "", []string{"Go", "Go"}, "go test ./...", "")
	if !strings.Contains(p, "(Go)") || !strings.Contains(p, "go test ./...") {
		t.Errorf("unexpected api prompt: %q", p)
	}
	p2 := buildLayerRolePrompt("infra", "", nil, "", "")
	if !strings.Contains(p2, "infra layer (infra)") {
		t.Errorf("unexpected default role prompt: %q", p2)
	}
	p3 := buildLayerRolePrompt("frontend", "React", nil, "npm test", "http://localhost:5173")
	if !strings.Contains(p3, "http://localhost:5173") {
		t.Errorf("unexpected frontend prompt: %q", p3)
	}
	p4 := buildLayerRolePrompt("ui-lib", "DesignSystem", nil, "", "")
	if !strings.Contains(p4, "UI primitives") {
		t.Errorf("unexpected ui-lib prompt: %q", p4)
	}

	// collectWorkspaceCommands & defaultBackendTestCmd
	bEmpty, tEmpty := collectWorkspaceCommands(ProjectProfile{}, stackSignals{})
	if bEmpty[0] != "(configure project build command)" || tEmpty[0] != "(configure project test command)" {
		t.Fatalf("unexpected empty commands: %v / %v", bEmpty, tEmpty)
	}
	bPoly, tPoly := collectWorkspaceCommands(ProjectProfile{}, stackSignals{hasReact: true, hasPHP: true, hasJava: true, hasCSharp: true})
	if len(bPoly) < 4 || len(tPoly) < 4 {
		t.Fatalf("unexpected polyglot commands: %v / %v", bPoly, tPoly)
	}
	for _, tc := range []struct {
		sig  stackSignals
		want string
	}{
		{stackSignals{hasRust: true}, "cargo test"},
		{stackSignals{hasPython: true}, "pytest"},
		{stackSignals{hasPHP: true}, "vendor/bin/phpunit"},
		{stackSignals{hasJava: true}, "./mvnw -B test || ./gradlew test"},
		{stackSignals{hasCSharp: true}, "dotnet test"},
		{stackSignals{hasNodeBackend: true}, "npm test"},
		{stackSignals{}, "npm test"},
	} {
		if got := defaultBackendTestCmd(tc.sig); got != tc.want {
			t.Errorf("defaultBackendTestCmd(%+v) = %q, want %q", tc.sig, got, tc.want)
		}
	}

	// resolveDevServerURL, workspaceDisplayName, projectTypeDisplay, describeFrontendStack, describeBackendStack
	if got := resolveDevServerURL(ProjectProfile{Layers: []LayerProfile{{DevServerURL: "http://localhost:9999"}}}, stackSignals{}); got != "http://localhost:9999" {
		t.Errorf("layer DevServerURL = %q", got)
	}
	if resolveDevServerURL(ProjectProfile{}, stackSignals{hasNextJS: true}) != "http://localhost:3000" ||
		resolveDevServerURL(ProjectProfile{}, stackSignals{hasVue: true}) != "http://localhost:5173" ||
		resolveDevServerURL(ProjectProfile{}, stackSignals{}) != "http://localhost:3000" {
		t.Errorf("unexpected resolveDevServerURL defaults")
	}
	if workspaceDisplayName(ProjectProfile{RootPath: "/"}) != "Workspace" ||
		workspaceDisplayName(ProjectProfile{RootPath: "/srv/my-app"}) != "my-app" ||
		workspaceDisplayName(ProjectProfile{}) != "Workspace" {
		t.Errorf("unexpected workspaceDisplayName")
	}
	if projectTypeDisplay(ProjectProfile{}, stackSignals{}) != "Polyglot Workspace" {
		t.Errorf("unexpected empty projectTypeDisplay")
	}
	if got := projectTypeDisplay(ProjectProfile{}, stackSignals{hasNextJS: true, hasVue: true, hasSvelte: true, hasGo: true, hasNodeBackend: true, hasPython: true, hasRust: true, hasPHP: true, hasJava: true, hasCSharp: true}); !strings.Contains(got, "Next.js") || !strings.Contains(got, "C#/.NET") {
		t.Errorf("unexpected full projectTypeDisplay: %q", got)
	}
	if describeFrontendStack(ProjectProfile{Frameworks: []string{"Lit"}}, stackSignals{}) != "Lit" ||
		describeFrontendStack(ProjectProfile{}, stackSignals{}) != "Web Frontend" {
		t.Errorf("unexpected describeFrontendStack fallbacks")
	}
	if describeBackendStack(ProjectProfile{Languages: []string{"Elixir"}}, stackSignals{}) != "Elixir" ||
		describeBackendStack(ProjectProfile{}, stackSignals{}) != "Backend API" {
		t.Errorf("unexpected describeBackendStack fallbacks")
	}
	if humanizeRoleName("worker", "x") != "Worker" || humanizeRoleName("daemon", "x") != "Daemon" || humanizeRoleName("unknown", "Fallback") != "Fallback" {
		t.Errorf("unexpected humanizeRoleName results")
	}
	if fallbackDash("  ") != "—" || fallbackDash("ok") != "ok" {
		t.Errorf("unexpected fallbackDash results")
	}
	if got := uniqueStrings([]string{" Go ", "go", "", "Rust"}); !slices.Equal(got, []string{"Go", "Rust"}) {
		t.Errorf("unexpected uniqueStrings: %v", got)
	}
	if sanitizeLayerID("  ") != "" || sanitizeLayerID("@@Api--Core!!") != "api-core" {
		t.Errorf("unexpected sanitizeLayerID results")
	}

	// extractStackSignals: Techs/Layers DB/DevOps categories, backend TS layer, DB fallbacks
	sig := extractStackSignals(ProjectProfile{
		Techs: []DetectedTech{
			{ID: "supabase", Name: "Supabase", Category: "database"},
			{ID: "podman", Name: "Podman", Category: "devops"},
		},
		Layers: []LayerProfile{
			{Role: "backend", Languages: []string{"TypeScript"}, Databases: []string{"MariaDB"}, DevOps: []string{"ArgoCD"}},
		},
	})
	if !sig.hasNodeBackend || !sig.hasDatabase || !sig.hasDocker || !sig.hasKubernetes {
		t.Fatalf("unexpected extracted stackSignals: %+v", sig)
	}

	sigDBFallback := extractStackSignals(ProjectProfile{
		SelectedStacks: []string{"mariadb", "drizzle", "redis", "mongo", "sqlite", "mysql", "postgres", "prisma"},
	})
	if !sigDBFallback.hasDatabase || len(sigDBFallback.databases) < 8 {
		t.Fatalf("expected DB label fallbacks populated, got %+v", sigDBFallback.databases)
	}
}

func TestMCPWriterExtra_MalformedConfigRecoveryAndTOMLEdgeCases(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	specs := []MCPServerSpec{
		{
			ID:        "zenit-ops",
			Transport: "stdio",
			Command:   "zenit-ops",
			Args:      []string{"mcp"},
		},
	}

	// Malformed JSON config must fail without overwriting the existing file
	badJSONPath := filepath.Join(ws, ".agent", "mcp.json")
	badJSONContent := `{"mcpServers": {`
	writeTestFile(t, ws, ".agent/mcp.json", badJSONContent)
	if _, _, err := WriteMCPConfigs(ws, home, []string{"agents"}, specs, false); err == nil || !strings.Contains(err.Error(), "parse existing JSON") {
		t.Fatalf("expected JSON parse error, got %v", err)
	}
	if got := mustReadFile(t, badJSONPath); got != badJSONContent {
		t.Fatalf("malformed JSON file was altered: %q", got)
	}

	// Non-object servers field must fail without overwriting
	nonObjContent := `{"servers": ["not-an-object"]}`
	writeTestFile(t, ws, ".vscode/mcp.json", nonObjContent)
	if _, _, err := WriteMCPConfigs(ws, home, []string{"vscode"}, specs, false); err == nil || !strings.Contains(err.Error(), "is not a JSON object") {
		t.Fatalf("expected non-object servers error, got %v", err)
	}
	if got := mustReadFile(t, filepath.Join(ws, ".vscode", "mcp.json")); got != nonObjContent {
		t.Fatalf("non-object servers file was altered: %q", got)
	}

	// Literal JSON "null" and whitespace-only JSON recover cleanly
	for _, raw := range []string{"null", "   \n\t  "} {
		out, err := mcpMergeJSONConfig([]byte(raw), "cursor", specs)
		if err != nil {
			t.Fatalf("mcpMergeJSONConfig(%q) error = %v", raw, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(out), &parsed); err != nil {
			t.Fatalf("merged JSON invalid: %v", err)
		}
		if _, ok := parsed["mcpServers"].(map[string]any); !ok {
			t.Fatalf("expected mcpServers map in %s", out)
		}
	}

	// Malformed Codex TOML marker blocks fail cleanly
	if _, err := mcpMergeCodexTOML("# END ZENIT-OPS MCP\n", specs); err == nil || !strings.Contains(err.Error(), "end marker without begin marker") {
		t.Fatalf("expected end-without-begin marker error, got %v", err)
	}
	if _, err := mcpMergeCodexTOML("# BEGIN ZENIT-OPS MCP\n[mcp_servers.foo]\n", specs); err == nil || !strings.Contains(err.Error(), "missing end marker") {
		t.Fatalf("expected missing-end marker error, got %v", err)
	}

	// Empty / whitespace TOML produces valid managed block
	emptyTOML, err := mcpMergeCodexTOML("  \r\n ", specs)
	if err != nil || !strings.Contains(emptyTOML, codexMCPBeginMarker) || !strings.Contains(emptyTOML, codexMCPEndMarker) {
		t.Fatalf("unexpected empty TOML result: err=%v out=%q", err, emptyTOML)
	}

	// TOML parsing helpers: quoted keys, escaped chars, inline [mcp_servers], [[array]], comments inside quotes
	existingTOML := strings.Join([]string{
		`title = "hash # inside \"double\" quotes" # trailing comment`,
		`alt = 'single # quote' # trailing`,
		`[mcp_servers]`,
		`"my.quoted\nserver" = { command = "x" } # comment`,
		`'lit.key' = { command = "y" }`,
		`[[mcp_servers."arr\tkey"]]`,
		`command = "z"`,
	}, "\r\n")
	mergedTOML, err := mcpMergeCodexTOML(existingTOML, []MCPServerSpec{
		{ID: "my.quoted\nserver", Transport: "stdio", Command: "x"},
		{ID: "lit.key", Transport: "stdio", Command: "y"},
		{ID: "arr\tkey", Transport: "stdio", Command: "z"},
		{ID: "new-srv", Transport: "stdio", Command: "cmd", Args: []string{"a\bb\fc\rd\ne\tf\x01\x7f\\\""}},
	})
	if err != nil {
		t.Fatalf("mcpMergeCodexTOML complex error: %v", err)
	}
	for _, want := range []string{
		`Preserved existing user-defined MCP server "my.quoted\nserver"`,
		`Preserved existing user-defined MCP server "lit.key"`,
		`Preserved existing user-defined MCP server "arr\tkey"`,
		`\b`, `\f`, `\r`, `\n`, `\t`, `\u0001`, `\u007F`, `\\`, `\"`,
	} {
		if !strings.Contains(mergedTOML, want) {
			t.Errorf("expected %q in merged TOML:\n%s", want, mergedTOML)
		}
	}

	if mcpFormatTOMLKey("") != `""` || mcpFormatTOMLKey("plain_key-1") != "plain_key-1" {
		t.Errorf("unexpected mcpFormatTOMLKey results")
	}
	if mcpParseTOMLKeyPath("   ") != nil {
		t.Errorf("expected nil key path for whitespace")
	}
	if got := mcpParseTOMLKeyPath(`"a\r\\b\x" . 'c.d' . bare`); !slices.Equal(got, []string{"a\r\\bx", "c.d", "bare"}) {
		t.Errorf("unexpected mcpParseTOMLKeyPath: %q", got)
	}
	sample := `"a\"=b" 'c=d' e = 1`
	if want := strings.LastIndex(sample, "="); mcpIndexUnquoted(sample, '=') != want {
		t.Errorf("unexpected mcpIndexUnquoted index: got %d want %d", mcpIndexUnquoted(sample, '='), want)
	}
	if mcpIndexUnquoted(`"a\"=b" 'c=d'`, '=') != -1 {
		t.Errorf("expected -1 when target only appears inside quotes")
	}
}

func TestMCPWriterExtra_GuardsValidationTransportsAndBackups(t *testing.T) {
	// Empty workspace & userHome in AvailableClientTargets
	targets := AvailableClientTargets("", "")
	if len(targets) == 0 {
		t.Fatal("expected non-empty client targets")
	}
	if mcpResolveUserHome("") == "" {
		t.Log("os.UserHomeDir returned empty in this environment")
	}
	if mcpFileExists("") || mcpFileExists(t.TempDir()) {
		t.Fatal("expected mcpFileExists false for empty path and directory")
	}

	// PlanMCPConfigs validation errors
	specs := []MCPServerSpec{{ID: "s1", Transport: "stdio", Command: "cmd"}}
	if _, err := PlanMCPConfigs("", t.TempDir(), []string{"cursor"}, specs); err == nil {
		t.Fatal("expected error for workspace target without workspacePath")
	}
	if _, err := PlanMCPConfigs(t.TempDir(), t.TempDir(), []string{"unknown-client"}, specs); err == nil {
		t.Fatal("expected error for unknown client target")
	}
	if _, err := PlanMCPConfigs(t.TempDir(), t.TempDir(), []string{"agents"}, []MCPServerSpec{{ID: "  "}}); err == nil {
		t.Fatal("expected error for blank MCP spec ID")
	}
	for _, protected := range []string{"claude", "claude_code", "claude-code", "claude_desktop", "claude-desktop", ".ssh/config"} {
		if _, err := PlanMCPConfigs(t.TempDir(), t.TempDir(), []string{protected}, specs); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("expected ErrProtectedPath for %q, got %v", protected, err)
		}
	}

	// Duplicate spec IDs (last wins) + "agent" alias normalized to "agents"
	ws := t.TempDir()
	home := t.TempDir()
	planned, err := PlanMCPConfigs(ws, home, []string{"agent", "agents"}, []MCPServerSpec{
		{ID: "dup", Transport: "stdio", Command: "old-cmd"},
		{ID: "dup", Transport: "https", URL: "https://example.com/mcp"},
	})
	if err != nil || len(planned) != 1 || !strings.Contains(planned[0].Preview, "https://example.com/mcp") || strings.Contains(planned[0].Preview, "old-cmd") {
		t.Fatalf("unexpected deduped plan: err=%v planned=%+v", err, planned)
	}

	// WriteMCPConfigs fails when target path is a directory
	dirWS := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirWS, ".cursor", "mcp.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := WriteMCPConfigs(dirWS, home, []string{"cursor"}, specs, false); err == nil {
		t.Fatal("expected error when target path is a directory")
	}

	// Transport switching strips stale fields (stdio -> sse -> stdio)
	if !mcpIsHTTPTransport(MCPServerSpec{Transport: "streamable_http"}) ||
		!mcpIsHTTPTransport(MCPServerSpec{URL: "https://example.com"}) ||
		mcpIsHTTPTransport(MCPServerSpec{Transport: "stdio"}) {
		t.Fatal("unexpected mcpIsHTTPTransport results")
	}
	sseEntry := mcpBuildJSONServerEntry("cursor", MCPServerSpec{ID: "s", Transport: "sse", URL: "https://example.com/sse"}, map[string]any{"command": "old", "args": []string{"x"}})
	if _, hasCmd := sseEntry["command"]; hasCmd || sseEntry["type"] != "sse" {
		t.Fatalf("expected sse entry to strip command: %+v", sseEntry)
	}
	stdioEntry := mcpBuildJSONServerEntry("vscode", MCPServerSpec{ID: "s", Transport: "stdio", Command: "bin"}, map[string]any{"url": "https://old"})
	if _, hasURL := stdioEntry["url"]; hasURL || stdioEntry["type"] != "stdio" {
		t.Fatalf("expected stdio entry to strip url: %+v", stdioEntry)
	}

	// mcpBuildGermanSummary singular/plural
	target := MCPClientTarget{Label: "Cursor"}
	if !strings.Contains(mcpBuildGermanSummary(target, "merge", 1), "1 MCP-Server") ||
		!strings.Contains(mcpBuildGermanSummary(target, "merge", 2), "2 MCP-Server") ||
		!strings.Contains(mcpBuildGermanSummary(target, "create", 1), "1 MCP-Server") ||
		!strings.Contains(mcpBuildGermanSummary(target, "create", 2), "2 MCP-Servern") {
		t.Fatal("unexpected German summary output")
	}

	// mcpEnsureOneTimeBackup preserves original, rejects protected and missing paths
	if err := mcpEnsureOneTimeBackup(filepath.Join(t.TempDir(), ".env")); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .env backup, got %v", err)
	}
	if err := mcpEnsureOneTimeBackup(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected error backing up missing file")
	}
	targetFile := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(targetFile, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mcpEnsureOneTimeBackup(targetFile); err != nil {
		t.Fatalf("first backup error = %v", err)
	}
	if err := os.WriteFile(targetFile, []byte("updated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mcpEnsureOneTimeBackup(targetFile); err != nil {
		t.Fatalf("second backup error = %v", err)
	}
	if got := mustReadFile(t, targetFile+mcpBackupSuffix); got != "original" {
		t.Fatalf("expected original backup preserved, got %q", got)
	}
}

func TestAIArchitectExtra_HelpersGuardsAndPromptFallbacks(t *testing.T) {
	// archNormalizeTargetClients
	if got := archNormalizeTargetClients([]string{"agent", " ", "AGENT", "cursor", "Cursor"}); !slices.Equal(got, []string{"agents", "cursor"}) {
		t.Fatalf("unexpected archNormalizeTargetClients: %v", got)
	}
	if got := archNormalizeTargetClients([]string{"  "}); !slices.Equal(got, []string{"agents"}) {
		t.Fatalf("expected default [agents], got %v", got)
	}

	// archAppendUnique
	if got := archAppendUnique([]string{"a"}, "a"); len(got) != 1 {
		t.Fatalf("expected duplicate ignored: %v", got)
	}
	if got := archAppendUnique([]string{"a"}, "b"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("expected unique append: %v", got)
	}

	// archBuildStackMemoryContent & archBuildMCPMemoryContent
	stackMem := archBuildStackMemoryContent(ProjectProfile{
		Layers: []LayerProfile{
			{LayerID: "api", BuildCommand: "go build", TestCommand: "go test"},
			{LayerID: "api2", Role: "backend", PrimaryStack: "Go", BuildCommand: "go build", TestCommand: "go test"},
		},
	}, "Workspace")
	if !strings.Contains(stackMem, "- api: Unbekannt") || !strings.Contains(stackMem, "Build-Befehle: go build") {
		t.Fatalf("unexpected stack memory content:\n%s", stackMem)
	}
	mcpEmpty := archBuildMCPMemoryContent(nil)
	if !strings.Contains(mcpEmpty, "zenit-ops (core)") {
		t.Fatalf("expected default zenit-ops in empty MCP memory: %s", mcpEmpty)
	}
	mcpMixed := archBuildMCPMemoryContent([]MCPServerSpec{
		{ID: "  "},
		{ID: "plain"},
		{ID: "db", Category: "database", RequiredEnv: []string{"DB_URL", "DB_URL"}},
	})
	if !strings.Contains(mcpMixed, "plain, db (database)") || !strings.Contains(mcpMixed, "DB_URL") {
		t.Fatalf("unexpected mixed MCP memory:\n%s", mcpMixed)
	}

	// archRecordGraphFiles
	res := &ApplyResult{Files: []PlannedFile{{Path: ".zenit-graph/existing.json"}}}
	archRecordGraphFiles(res, codegraph.WorkspaceOptimizeReport{
		Results: []codegraph.RepoOptimizeResult{
			{
				RepoPath: "/ws/root",
				Created:  []string{"README.md", ".zenit-graph/existing.json", ".git/hooks/post-commit"},
			},
			{
				RepoPath: "/ws/api",
				Updated:  []string{".zenit-graph/GRAPH_REPORT.md"},
			},
		},
	}, "/ws/root")
	if res.CreatedCount != 1 || res.UpdatedCount != 1 || len(res.Files) != 3 {
		t.Fatalf("unexpected archRecordGraphFiles result: c=%d u=%d files=%+v", res.CreatedCount, res.UpdatedCount, res.Files)
	}
	if res.Files[1].Path != ".git/hooks/post-commit" || !strings.Contains(res.Files[1].Summary, "post-commit") {
		t.Fatalf("unexpected hook entry: %+v", res.Files[1])
	}
	if res.Files[2].Path != "api/.zenit-graph/GRAPH_REPORT.md" {
		t.Fatalf("unexpected multi-repo graph path: %+v", res.Files[2])
	}

	// archBuildDryRunMessage & archBuildApplyMessage fallbacks
	dryMsg := archBuildDryRunMessage(ProjectProfile{}, ApplyResult{CreatedCount: 2}, []string{"agents"})
	if !strings.Contains(dryMsg, "Workspace") {
		t.Fatalf("unexpected dry run message: %s", dryMsg)
	}
	applyMsg := archBuildApplyMessage(ProjectProfile{}, ApplyResult{}, false, false)
	if !strings.Contains(applyMsg, "(keine)") || !strings.Contains(applyMsg, "Memory: 0 neue Einträge") {
		t.Fatalf("unexpected apply message: %s", applyMsg)
	}

	// BuildArchitectPrompt fallbacks
	prompt := BuildArchitectPrompt(ProjectProfile{
		WorkspaceID: "ws-fallback",
		HasFrontend: true,
		Layers:      []LayerProfile{{LayerID: "svc"}},
	}, ApplyResult{
		AppliedMCPs: []MCPServerSpec{{ID: "nocat"}},
	}, "")
	for _, want := range []string{"ws-fallback", "Unbekannter Stack", "- `svc` — Unbekannt", "`nocat`", "Falls ein lokaler Frontend-Dev-Server läuft"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("expected %q in prompt:\n%s", want, prompt)
		}
	}
	promptEmpty := BuildArchitectPrompt(ProjectProfile{}, ApplyResult{}, "")
	if !strings.Contains(promptEmpty, "für Workspace") {
		t.Errorf("expected fallback Workspace name in prompt:\n%s", promptEmpty)
	}

	// SeedProjectMemory: empty ProjectType fallback, >6 stacks tag cap, protected RootPath skips sync
	memStore, err := memory.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	seeded := SeedProjectMemory(memStore, ProjectProfile{
		WorkspaceID:    "ws-cap",
		RootPath:       filepath.Join(t.TempDir(), ".git"),
		SelectedStacks: []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"},
	}, nil)
	if seeded != 2 {
		t.Fatalf("expected 2 seeded entries, got %d", seeded)
	}
	entries := memStore.List("ws-cap", "")
	if len(entries) == 0 || len(entries[0].Tags) > 9 {
		t.Fatalf("expected tags capped at 9, got %+v", entries)
	}

	// Apply: cancelled context, protected workspace path, BuildCodeGraph=false & SeedMemory=false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Apply(ctx, config.Workspace{ID: "ws", Path: t.TempDir()}, t.TempDir(), ApplyRequest{}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	wsDir := t.TempDir()
	writeTestFile(t, wsDir, "go.mod", "module example.com/test\n\ngo 1.24\n")
	resAudit, err := Apply(context.Background(), config.Workspace{ID: "ws-audit", Path: wsDir}, t.TempDir(), ApplyRequest{
		SeedMemory:     boolPtr(false),
		BuildCodeGraph: boolPtr(false),
	}, memStore, nil)
	if err != nil {
		t.Fatalf("Apply(BuildCodeGraph=false) error = %v", err)
	}
	if resAudit.MemorySeededCount != 0 || resAudit.GraphNodes != 0 || !slices.Equal(resAudit.WrittenClients, []string{"agents"}) {
		t.Fatalf("unexpected audit apply result: %+v", resAudit)
	}
}
