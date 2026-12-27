package envarch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type inspectResult struct {
	packageManager string
	frontendDevURL string
	backendDevURL  string
	buildCmd       string
	testCmd        string
}

type packageJSONFile struct {
	Name             string            `json:"name"`
	Scripts          map[string]string `json:"scripts"`
	Dependencies     map[string]string `json:"dependencies"`
	DevDependencies  map[string]string `json:"devDependencies"`
	PeerDependencies map[string]string `json:"peerDependencies"`
	PackageManager   string            `json:"packageManager"`
}

func inspectPackageJSON(repoRoot, dir, sub, pkgPath, relPkg string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return res
	}
	var pkg packageJSONFile
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return res
	}

	// Merge dependencies deterministically (dependencies take precedence over devDependencies for version).
	deps := make(map[string]string, len(pkg.Dependencies)+len(pkg.DevDependencies))
	for k, v := range pkg.DevDependencies {
		deps[k] = v
	}
	for k, v := range pkg.Dependencies {
		deps[k] = v
	}

	// Detect package manager from lockfiles or packageManager field.
	pm, pmEvidence := detectJSPackageManager(repoRoot, dir, sub, pkg.PackageManager)
	res.packageManager = pm
	acc.add(DetectedTech{
		ID:         pm,
		Name:       pm,
		Category:   "package_manager",
		Confidence: "high",
		Evidence:   pmEvidence,
	})

	// TypeScript vs JavaScript
	if tsVer, ok := deps["typescript"]; ok {
		acc.add(DetectedTech{
			ID:         "typescript",
			Name:       "TypeScript",
			Category:   "language",
			Version:    cleanVersion(tsVer),
			Confidence: "high",
			Evidence:   relPkg,
		})
	} else if fileExists(filepath.Join(dir, "tsconfig.json")) {
		acc.add(DetectedTech{
			ID:         "typescript",
			Name:       "TypeScript",
			Category:   "language",
			Confidence: "high",
			Evidence:   relEvidence(sub, "tsconfig.json"),
		})
	} else {
		acc.add(DetectedTech{
			ID:         "javascript",
			Name:       "JavaScript",
			Category:   "language",
			Confidence: "high",
			Evidence:   relPkg,
		})
	}

	// Ordered deterministic dependency checks:
	// 1. Frontend & Meta-Frameworks
	if ver, ok := deps["@angular/core"]; ok {
		acc.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["next"]; ok {
		acc.add(DetectedTech{ID: "nextjs", Name: "Next.js", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["react"]; ok {
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@remix-run/react"]; ok {
		acc.add(DetectedTech{ID: "remix", Name: "Remix", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["remix"]; ok {
		acc.add(DetectedTech{ID: "remix", Name: "Remix", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["nuxt"]; ok {
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["nuxt3"]; ok {
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vue"]; ok {
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@sveltejs/kit"]; ok {
		acc.add(DetectedTech{ID: "sveltekit", Name: "SvelteKit", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["svelte"]; ok {
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["astro"]; ok {
		acc.add(DetectedTech{ID: "astro", Name: "Astro", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vite"]; ok {
		acc.add(DetectedTech{ID: "vite", Name: "Vite", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}

	// 2. UI Libraries & Monorepo tools
	if ver, ok := deps["tailwindcss"]; ok {
		acc.add(DetectedTech{ID: "tailwindcss", Name: "Tailwind CSS", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["primeng"]; ok {
		acc.add(DetectedTech{ID: "primeng", Name: "PrimeNG", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@angular/material"]; ok {
		acc.add(DetectedTech{ID: "angular-material", Name: "Angular Material", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["nx"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["@nx/workspace"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["@nx/angular"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if fileExists(filepath.Join(dir, "nx.json")) {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Confidence: "high", Evidence: relEvidence(sub, "nx.json")})
	}

	// 3. Node.js Backend Frameworks
	if ver, ok := deps["@nestjs/core"]; ok {
		acc.add(DetectedTech{ID: "nestjs", Name: "NestJS", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["express"]; ok {
		acc.add(DetectedTech{ID: "express", Name: "Express", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["fastify"]; ok {
		acc.add(DetectedTech{ID: "fastify", Name: "Fastify", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["hono"]; ok {
		acc.add(DetectedTech{ID: "hono", Name: "Hono", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@trpc/server"]; ok {
		acc.add(DetectedTech{ID: "trpc", Name: "tRPC", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}

	// 4. Databases & ORMs
	if ver, ok := deps["@prisma/client"]; ok {
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["prisma"]; ok {
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["drizzle-orm"]; ok {
		acc.add(DetectedTech{ID: "drizzle", Name: "Drizzle ORM", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["typeorm"]; ok {
		acc.add(DetectedTech{ID: "typeorm", Name: "TypeORM", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["pg"]; ok {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (pg)"})
	} else if ver, ok := deps["postgres"]; ok {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (postgres)"})
	}
	if ver, ok := deps["mysql2"]; ok {
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mysql2)"})
	} else if ver, ok := deps["mysql"]; ok {
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mysql)"})
	}
	if ver, ok := deps["mongodb"]; ok {
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mongodb)"})
	} else if ver, ok := deps["mongoose"]; ok {
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mongoose)"})
	}
	if ver, ok := deps["redis"]; ok {
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (redis)"})
	} else if ver, ok := deps["ioredis"]; ok {
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (ioredis)"})
	}
	if ver, ok := deps["better-sqlite3"]; ok {
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (better-sqlite3)"})
	} else if ver, ok := deps["sqlite3"]; ok {
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (sqlite3)"})
	}

	// Peek at prisma/schema.prisma if present to detect datasource provider.
	inspectPrismaSchema(dir, sub, acc)

	// 5. Testing frameworks
	if ver, ok := deps["@playwright/test"]; ok {
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["playwright"]; ok {
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["cypress"]; ok {
		acc.add(DetectedTech{ID: "cypress", Name: "Cypress", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vitest"]; ok {
		acc.add(DetectedTech{ID: "vitest", Name: "Vitest", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["jest"]; ok {
		acc.add(DetectedTech{ID: "jest", Name: "Jest", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["karma"]; ok {
		acc.add(DetectedTech{ID: "karma", Name: "Karma", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if sbVer, ok := detectStorybook(deps); ok {
		acc.add(DetectedTech{ID: "storybook", Name: "Storybook", Category: "testing", Version: cleanVersion(sbVer), Confidence: "high", Evidence: relPkg})
	}

	// 6. Commands from scripts
	if _, ok := pkg.Scripts["build"]; ok {
		cmd := formatJSScriptCmd(pm, "build")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.buildCmd = cmd
	}
	if _, ok := pkg.Scripts["test"]; ok {
		cmd := formatJSScriptCmd(pm, "test")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.testCmd = cmd
	} else if _, ok := pkg.Scripts["test:e2e"]; ok {
		cmd := formatJSScriptCmd(pm, "test:e2e")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.testCmd = cmd
	}

	// 7. Smart DevServerURL
	_, hasAngular := deps["@angular/core"]
	_, hasNext := deps["next"]
	_, hasNuxt := deps["nuxt"]
	_, hasNuxt3 := deps["nuxt3"]
	_, hasSvelteKit := deps["@sveltejs/kit"]
	_, hasVite := deps["vite"]
	_, hasAstro := deps["astro"]
	_, hasReact := deps["react"]
	_, hasVue := deps["vue"]
	_, hasSvelte := deps["svelte"]
	_, hasNest := deps["@nestjs/core"]
	_, hasExpress := deps["express"]
	_, hasFastify := deps["fastify"]
	_, hasHono := deps["hono"]

	switch {
	case hasAngular:
		res.frontendDevURL = "http://127.0.0.1:4200"
	case hasNext:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasNuxt || hasNuxt3:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasSvelteKit:
		res.frontendDevURL = "http://127.0.0.1:5173"
	case hasVite:
		res.frontendDevURL = "http://127.0.0.1:5173"
	case hasAstro:
		res.frontendDevURL = "http://127.0.0.1:4321"
	case hasReact:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasVue || hasSvelte:
		res.frontendDevURL = "http://127.0.0.1:5173"
	}

	if hasNest || hasExpress || hasFastify || hasHono {
		res.backendDevURL = "http://127.0.0.1:3000"
	}

	return res
}

func detectStorybook(deps map[string]string) (string, bool) {
	if ver, ok := deps["storybook"]; ok {
		return ver, true
	}
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, "@storybook/") {
			return deps[k], true
		}
	}
	return "", false
}

func detectJSPackageManager(repoRoot, dir, sub, pkgManagerField string) (string, string) {
	type lockCheck struct {
		file string
		pm   string
	}
	checks := []lockCheck{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lockb", "bun"},
		{"bun.lock", "bun"},
	}
	for _, c := range checks {
		if fileExists(filepath.Join(dir, c.file)) {
			return c.pm, relEvidence(sub, c.file)
		}
	}
	if dir != repoRoot {
		for _, c := range checks {
			if fileExists(filepath.Join(repoRoot, c.file)) {
				return c.pm, c.file
			}
		}
	}
	pmField := strings.ToLower(strings.TrimSpace(pkgManagerField))
	switch {
	case strings.HasPrefix(pmField, "pnpm"):
		return "pnpm", relEvidence(sub, "package.json")
	case strings.HasPrefix(pmField, "yarn"):
		return "yarn", relEvidence(sub, "package.json")
	case strings.HasPrefix(pmField, "bun"):
		return "bun", relEvidence(sub, "package.json")
	}
	if fileExists(filepath.Join(dir, "package-lock.json")) {
		return "npm", relEvidence(sub, "package-lock.json")
	}
	return "npm", relEvidence(sub, "package.json")
}

func formatJSScriptCmd(pm, script string) string {
	switch pm {
	case "pnpm":
		if script == "test" {
			return "pnpm test"
		}
		return "pnpm run " + script
	case "yarn":
		return "yarn " + script
	case "bun":
		return "bun run " + script
	default:
		if script == "test" {
			return "npm test"
		}
		return "npm run " + script
	}
}

func inspectPrismaSchema(dir, sub string, acc *techAccumulator) {
	schemaPath := filepath.Join(dir, "prisma", "schema.prisma")
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return
	}
	rel := relEvidence(sub, "prisma/schema.prisma")
	acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Confidence: "high", Evidence: rel})
	lower := strings.ToLower(string(raw))
	switch {
	case strings.Contains(lower, `"postgresql"`) || strings.Contains(lower, `"postgres"`):
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"mysql"`):
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"sqlite"`):
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"mongodb"`):
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Confidence: "high", Evidence: rel})
	}
}
