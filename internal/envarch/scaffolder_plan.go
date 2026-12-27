package envarch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// --- Stack Signal Extraction ---

func extractStackSignals(p ProjectProfile) stackSignals {
	var sig stackSignals
	tokens := make(map[string]bool)
	rawPhrases := make([]string, 0, 32)

	addToken := func(s string) {
		norm := strings.ToLower(strings.TrimSpace(s))
		if norm == "" {
			return
		}
		tokens[norm] = true
		rawPhrases = append(rawPhrases, norm)
	}

	for _, s := range p.SelectedStacks {
		addToken(s)
	}
	for _, s := range p.Languages {
		addToken(s)
	}
	for _, s := range p.Frameworks {
		addToken(s)
	}
	for _, s := range p.Databases {
		addToken(s)
		sig.databases = append(sig.databases, strings.TrimSpace(s))
	}
	for _, s := range p.DevOps {
		addToken(s)
		sig.devOps = append(sig.devOps, strings.TrimSpace(s))
	}
	for _, s := range p.Testing {
		addToken(s)
	}
	for _, t := range p.Techs {
		addToken(t.ID)
		addToken(t.Name)
		if strings.EqualFold(t.Category, "database") {
			sig.databases = append(sig.databases, strings.TrimSpace(t.Name))
		}
		if strings.EqualFold(t.Category, "devops") {
			sig.devOps = append(sig.devOps, strings.TrimSpace(t.Name))
		}
	}
	for _, l := range p.Layers {
		addToken(l.PrimaryStack)
		for _, s := range l.Languages {
			addToken(s)
		}
		for _, s := range l.Frameworks {
			addToken(s)
		}
		for _, s := range l.Databases {
			addToken(s)
			sig.databases = append(sig.databases, strings.TrimSpace(s))
		}
		for _, s := range l.DevOps {
			addToken(s)
			sig.devOps = append(sig.devOps, strings.TrimSpace(s))
		}
		for _, t := range l.Techs {
			addToken(t.ID)
			addToken(t.Name)
		}
	}

	hasAny := func(needles ...string) bool {
		for _, n := range needles {
			if tokens[n] {
				return true
			}
			for _, phrase := range rawPhrases {
				if phrase == n || strings.Contains(phrase, n) {
					return true
				}
			}
		}
		return false
	}

	hasExactOrWord := func(needles ...string) bool {
		for _, n := range needles {
			if tokens[n] {
				return true
			}
			for _, phrase := range rawPhrases {
				fields := strings.FieldsFunc(phrase, func(r rune) bool {
					return r == ' ' || r == ',' || r == '/' || r == '+' || r == '-' || r == '_' || r == '(' || r == ')' || r == '@'
				})
				for _, f := range fields {
					if f == n {
						return true
					}
				}
			}
		}
		return false
	}

	// Frontend stacks
	sig.hasAngular = hasAny("angular", "@angular/")
	sig.hasNextJS = hasAny("next.js", "nextjs") || hasExactOrWord("next")
	sig.hasReact = sig.hasNextJS || hasAny("react", "preact")
	sig.hasVue = hasAny("vue", "nuxt")
	sig.hasSvelte = hasAny("svelte", "sveltekit")

	// Backend & systems stacks
	sig.hasGo = hasExactOrWord("go", "golang") || hasAny("gin-gonic", "gofiber", "labstack/echo", "go-chi")
	sig.hasPython = hasAny("python", "fastapi", "django", "flask", "pydantic", "pytest")
	sig.hasRust = hasExactOrWord("rust", "cargo", "axum", "actix", "tokio", "rocket")
	sig.hasPHP = hasExactOrWord("php", "composer", "laravel", "symfony", "phpunit") || hasAny("laravel", "symfony", "phpunit", "phpstan")
	sig.hasJava = hasExactOrWord("java", "maven", "gradle", "jvm", "kotlin", "quarkus", "micronaut") || hasAny("spring-boot", "spring boot", "springframework")
	sig.hasCSharp = hasExactOrWord("csharp", "c#", "dotnet", ".net", "aspnet", "blazor") || hasAny("c#", "csharp", "dotnet", ".net", "asp.net", "entity framework")

	explicitNodeBackend := hasAny("node-backend", "node-api", "nodejs", "express", "nestjs", "fastify", "hono", "koa", "elysia", "trpc") || hasExactOrWord("node", "bun", "deno")
	hasTSOrJS := hasAny("typescript", "javascript") || hasExactOrWord("ts", "js")
	hasBackendTSLayer := false
	for _, l := range p.Layers {
		role := strings.ToLower(strings.TrimSpace(l.Role))
		if role == "backend" || role == "api" || role == "service" || role == "worker" || role == "daemon" {
			for _, lang := range l.Languages {
				ll := strings.ToLower(strings.TrimSpace(lang))
				if ll == "typescript" || ll == "javascript" || ll == "node" || ll == "nodejs" {
					hasBackendTSLayer = true
				}
			}
		}
	}
	// Trigger Node/TS backend when explicit Node backend tech is detected, a backend layer uses TS/JS,
	// or HasBackend is set alongside TS/JS (and no exclusive non-Node backend language explains HasBackend alone).
	sig.hasNodeBackend = explicitNodeBackend || hasBackendTSLayer || (p.HasBackend && hasTSOrJS && !sig.hasGo && !sig.hasPython && !sig.hasRust && !sig.hasPHP && !sig.hasJava && !sig.hasCSharp)

	// Databases
	sig.hasDatabase = len(sig.databases) > 0 || hasAny(
		"postgres", "postgresql", "sqlite", "mongo", "mongodb",
		"mysql", "mariadb", "prisma", "drizzle", "typeorm",
		"sqlalchemy", "redis", "gorm", "sqlx", "supabase",
	)
	sig.databases = uniqueStrings(sig.databases)
	if sig.hasDatabase && len(sig.databases) == 0 {
		for _, candidate := range []struct {
			needle string
			label  string
		}{
			{"postgres", "PostgreSQL"},
			{"sqlite", "SQLite"},
			{"mongo", "MongoDB"},
			{"mysql", "MySQL"},
			{"mariadb", "MariaDB"},
			{"prisma", "Prisma"},
			{"drizzle", "Drizzle"},
			{"redis", "Redis"},
		} {
			if hasAny(candidate.needle) {
				sig.databases = append(sig.databases, candidate.label)
			}
		}
	}

	// DevOps / Infra
	sig.hasDocker = p.HasDocker || hasAny("docker", "dockerfile", "docker-compose", "podman")
	sig.hasKubernetes = p.HasKubernetes || hasAny("kubernetes", "helm", "kustomize", "argocd") || hasExactOrWord("k8s")
	sig.hasInfra = sig.hasDocker || sig.hasKubernetes
	sig.devOps = uniqueStrings(sig.devOps)
	if sig.hasDocker && !containsFold(sig.devOps, "Docker") {
		sig.devOps = append(sig.devOps, "Docker")
	}
	if sig.hasKubernetes && !containsFold(sig.devOps, "Kubernetes") {
		sig.devOps = append(sig.devOps, "Kubernetes")
	}

	sig.hasFrontend = p.HasFrontend || sig.hasAngular || sig.hasReact || sig.hasVue || sig.hasSvelte
	sig.hasBackend = p.HasBackend || sig.hasGo || sig.hasNodeBackend || sig.hasPython || sig.hasRust || sig.hasPHP || sig.hasJava || sig.hasCSharp

	return sig
}

// --- Planning & Non-Destructive File Status ---

func planMarkdownArtifact(rootPath string, spec artifactSpec) PlannedFile {
	action := "create"
	preview := spec.content

	if strings.TrimSpace(rootPath) != "" {
		full := filepath.Join(rootPath, filepath.FromSlash(spec.relPath))
		if raw, err := os.ReadFile(full); err == nil {
			if strings.TrimSpace(string(raw)) != "" {
				action = "skip"
				preview = string(raw)
			} else {
				action = "update"
			}
		}
	}

	return PlannedFile{
		Path:     spec.relPath,
		Action:   action,
		Category: spec.category,
		Summary:  spec.summary,
		Preview:  preview,
	}
}

func planAgentsIgnore(rootPath string, sig stackSignals) PlannedFile {
	sections := buildAgentsIgnoreSections(sig)
	fullContent := renderIgnoreSections(sections)

	pf := PlannedFile{
		Path:     ".agentignore",
		Action:   "create",
		Category: "ignore",
		Summary:  "Stack-tailored ignore rules excluding build artifacts, caches, lockfiles, and runtime state",
		Preview:  fullContent,
	}

	if strings.TrimSpace(rootPath) == "" {
		return pf
	}

	fullPath := filepath.Join(rootPath, ".agentignore")
	existingBytes, err := os.ReadFile(fullPath)
	if err != nil {
		return pf
	}

	existing := string(existingBytes)
	if strings.TrimSpace(existing) == "" {
		pf.Action = "update"
		pf.Preview = fullContent
		return pf
	}

	existingLines := make(map[string]bool)
	for _, line := range strings.Split(existing, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			existingLines[trimmed] = true
		}
	}

	var missing []string
	seenMissing := make(map[string]bool)
	for _, sec := range sections {
		for _, entry := range sec.entries {
			trimmed := strings.TrimSpace(entry)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if !existingLines[trimmed] && !seenMissing[trimmed] {
				seenMissing[trimmed] = true
				missing = append(missing, trimmed)
			}
		}
	}

	if len(missing) == 0 {
		pf.Action = "skip"
		pf.Preview = existing
		pf.Summary = "All stack-recommended ignore entries already present in .agentignore"
		return pf
	}

	var sb strings.Builder
	sb.WriteString(existing)
	if !strings.HasSuffix(existing, "\n") {
		sb.WriteString("\n")
	}
	sb.WriteString("\n# Added by Zenit Ops Environment Architect\n")
	for _, m := range missing {
		sb.WriteString(m)
		sb.WriteString("\n")
	}

	pf.Action = "merge"
	pf.Preview = sb.String()
	pf.Summary = fmt.Sprintf("Merge %d missing stack-specific ignore patterns into existing .agentignore", len(missing))
	return pf
}

type ignoreSection struct {
	header  string
	entries []string
}

func buildAgentsIgnoreSections(sig stackSignals) []ignoreSection {
	sections := []ignoreSection{
		{
			header: "# Zenit Ops Runtime & Graph Artifacts",
			entries: []string{
				"state/",
				"logs/",
				"*.jsonl",
				".zenit-graph/graph.json",
			},
		},
		{
			header: "# Common Dependencies, Build Outputs & Caches",
			entries: []string{
				"node_modules/",
				"dist/",
				"build/",
				"coverage/",
				".cache/",
			},
		},
		{
			header: "# Lockfiles (high token noise)",
			entries: []string{
				"package-lock.json",
				"pnpm-lock.yaml",
				"yarn.lock",
			},
		},
	}

	if sig.hasAngular {
		sections = append(sections, ignoreSection{
			header:  "# Angular",
			entries: []string{".angular/", ".nx/"},
		})
	}
	if sig.hasReact {
		entries := []string{".turbo/"}
		if sig.hasNextJS {
			entries = append([]string{".next/", "out/", ".vercel/"}, entries...)
		}
		sections = append(sections, ignoreSection{
			header:  "# React / Next.js",
			entries: entries,
		})
	}
	if sig.hasVue || sig.hasSvelte {
		entries := []string{".vite/"}
		if sig.hasVue {
			entries = append(entries, ".nuxt/", ".output/")
		}
		if sig.hasSvelte {
			entries = append(entries, ".svelte-kit/")
		}
		sections = append(sections, ignoreSection{
			header:  "# Vue / Svelte",
			entries: entries,
		})
	}
	if sig.hasGo {
		sections = append(sections, ignoreSection{
			header:  "# Go",
			entries: []string{"vendor/", "go.sum", "bin/", "*.test", "*.out"},
		})
	}
	if sig.hasPython {
		sections = append(sections, ignoreSection{
			header:  "# Python",
			entries: []string{"__pycache__/", ".venv/", "venv/", ".pytest_cache/", ".mypy_cache/", ".ruff_cache/", "*.pyc", "poetry.lock", "uv.lock"},
		})
	}
	if sig.hasRust {
		sections = append(sections, ignoreSection{
			header:  "# Rust",
			entries: []string{"target/", "Cargo.lock"},
		})
	}
	if sig.hasPHP {
		sections = append(sections, ignoreSection{
			header:  "# PHP",
			entries: []string{"vendor/", "composer.lock", "storage/framework/cache/", ".phpunit.result.cache"},
		})
	}
	if sig.hasJava {
		sections = append(sections, ignoreSection{
			header:  "# Java / JVM",
			entries: []string{"target/", ".gradle/", "*.class", "*.jar", "*.war"},
		})
	}
	if sig.hasCSharp {
		sections = append(sections, ignoreSection{
			header:  "# C# / .NET",
			entries: []string{"bin/", "obj/", ".vs/", "TestResults/", "*.nupkg"},
		})
	}
	if sig.hasDatabase {
		sections = append(sections, ignoreSection{
			header:  "# Local Database Artifacts",
			entries: []string{"*.sqlite", "*.sqlite3", "*.db", "*.db-wal", "*.db-shm"},
		})
	}
	if sig.hasInfra {
		sections = append(sections, ignoreSection{
			header:  "# Infrastructure & Containers",
			entries: []string{".terraform/", "*.tfstate", "*.tfstate.backup"},
		})
	}

	return sections
}

func renderIgnoreSections(sections []ignoreSection) string {
	var sb strings.Builder
	for i, sec := range sections {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(sec.header)
		sb.WriteString("\n")
		for _, entry := range sec.entries {
			sb.WriteString(entry)
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

// --- Rule & Subagent Builders ---

func buildRuleSpecs(profile ProjectProfile, sig stackSignals, mcps []MCPServerSpec) []artifactSpec {
	specs := make([]artifactSpec, 0, 10)

	if sig.hasAngular {
		summary := "Angular Standalone, OnPush, Signals, modern control flow, and strictTemplates rules"
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/angular-frontend.md",
			category: "rules",
			summary:  summary,
			content:  renderAngularRuleMD(profile, sig),
		})
	}
	if sig.hasReact {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/react-nextjs.md",
			category: "rules",
			summary:  "React/Next.js Hooks hygiene, Server/Client boundaries, and TypeScript strictness",
			content:  renderReactRuleMD(sig),
		})
	}
	if sig.hasVue || sig.hasSvelte {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/web-frontend.md",
			category: "rules",
			summary:  "Vue Composition API / Svelte Runes reactive state hygiene and accessibility rules",
			content:  renderWebFrontendRuleMD(sig),
		})
	}
	if sig.hasGo {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/go-engineering.md",
			category: "rules",
			summary:  "Go engineering rules: go test -race, go vet, error wrapping, context propagation, zero goroutine leaks",
			content:  renderGoRuleMD(),
		})
	}
	if sig.hasNodeBackend {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/node-backend.md",
			category: "rules",
			summary:  "Node/TypeScript backend rules: strict TS, schema validation, structured errors, graceful shutdown",
			content:  renderNodeBackendRuleMD(),
		})
	}
	if sig.hasPython {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/python-engineering.md",
			category: "rules",
			summary:  "Python engineering rules: type annotations, Pydantic validation, pytest, venv discipline",
			content:  renderPythonRuleMD(),
		})
	}
	if sig.hasRust {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/rust-engineering.md",
			category: "rules",
			summary:  "Rust engineering rules: cargo test, clippy, Result/?, zero .unwrap() in production",
			content:  renderRustRuleMD(),
		})
	}
	if sig.hasPHP {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/php-engineering.md",
			category: "rules",
			summary:  "PHP engineering rules: strict_types, PSR-12, static analysis, phpunit, parameterized queries",
			content:  renderPHPRuleMD(),
		})
	}
	if sig.hasJava {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/java-engineering.md",
			category: "rules",
			summary:  "Java/JVM engineering rules: constructor DI, records, Bean Validation, Maven/Gradle test gate",
			content:  renderJavaRuleMD(),
		})
	}
	if sig.hasCSharp {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/csharp-dotnet.md",
			category: "rules",
			summary:  "C#/.NET engineering rules: nullable safety, CancellationToken propagation, async/await hygiene, dotnet test",
			content:  renderCSharpRuleMD(),
		})
	}
	if sig.hasDatabase {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/database-safety.md",
			category: "rules",
			summary:  "Database safety rules: backward-compatible migrations, parameterized queries, drop protection",
			content:  renderDatabaseSafetyRuleMD(sig),
		})
	}
	if sig.hasInfra {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/rules/infra-devops.md",
			category: "rules",
			summary:  "Docker & Kubernetes hardening: multi-stage non-root builds, healthchecks, resource limits, zero secrets",
			content:  renderInfraDevOpsRuleMD(sig),
		})
	}

	// Always include the MCP & Code Knowledge Graph workflow rule.
	specs = append(specs, artifactSpec{
		relPath:  ".agent/rules/mcp-and-graph-workflow.md",
		category: "rules",
		summary:  "Mandatory Code Knowledge Graph (.zenit-graph), memory ADR, and Zenit Browser MCP workflow",
		content:  renderMCPGraphWorkflowRuleMD(profile, sig, mcps),
	})

	return specs
}

func buildAgentSpecs(profile ProjectProfile, sig stackSignals) []artifactSpec {
	specs := make([]artifactSpec, 0, 5)

	if sig.hasAngular {
		summary := "Senior Angular Engineer subagent persona"
		specs = append(specs, artifactSpec{
			relPath:  ".agent/agents/angular-engineer.md",
			category: "subagent",
			summary:  summary,
			content:  renderAngularEngineerAgentMD(profile, sig),
		})
	}
	if sig.hasReact || sig.hasVue || sig.hasSvelte {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/agents/frontend-engineer.md",
			category: "subagent",
			summary:  "Senior Frontend Engineer subagent persona tailored to detected web framework(s)",
			content:  renderFrontendEngineerAgentMD(profile, sig),
		})
	}
	if sig.hasGo || sig.hasNodeBackend || sig.hasPython || sig.hasRust || sig.hasPHP || sig.hasJava || sig.hasCSharp {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/agents/backend-engineer.md",
			category: "subagent",
			summary:  "Senior Backend Engineer subagent persona tailored to detected API & database stack",
			content:  renderBackendEngineerAgentMD(profile, sig),
		})
	}
	if sig.hasFrontend {
		specs = append(specs, artifactSpec{
			relPath:  ".agent/agents/qa-browser-tester.md",
			category: "subagent",
			summary:  "Headless Browser QA Tester persona using zenit_browser_* MCP tools",
			content:  renderQABrowserTesterAgentMD(profile, sig),
		})
	}

	// Always include pre-PR code reviewer persona.
	specs = append(specs, artifactSpec{
		relPath:  ".agent/agents/code-reviewer.md",
		category: "subagent",
		summary:  "Pre-PR security, test coverage, and contract compliance reviewer persona",
		content:  renderCodeReviewerAgentMD(profile, sig),
	})

	return specs
}
