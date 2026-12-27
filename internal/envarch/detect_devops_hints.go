package envarch

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func inspectDevOps(repoPath string, acc *techAccumulator) {
	// Dockerfile (root or common subdirs)
	for _, candidate := range []string{"Dockerfile", "dockerfile", "frontend/Dockerfile", "backend/Dockerfile"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "high", Evidence: candidate})
			break
		}
	}

	// Docker Compose
	for _, candidate := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "docker-compose", Name: "Docker Compose", Category: "devops", Confidence: "high", Evidence: candidate})
			acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "high", Evidence: candidate})
			break
		}
	}

	// Kubernetes / Helm
	for _, candidate := range []string{"k8s", "kubernetes", "deploy/k8s"} {
		if dirExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: candidate + "/"})
			break
		}
	}
	if fileExists(filepath.Join(repoPath, "Chart.yaml")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "Chart.yaml"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "Chart.yaml"})
	} else if dirExists(filepath.Join(repoPath, "helm")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "helm/"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "helm/"})
	} else if dirExists(filepath.Join(repoPath, "charts")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "charts/"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "charts/"})
	}

	// Terraform (*.tf in root, terraform/, or infra/)
	if tfEvidence := findTerraformEvidence(repoPath); tfEvidence != "" {
		acc.add(DetectedTech{ID: "terraform", Name: "Terraform", Category: "devops", Confidence: "high", Evidence: tfEvidence})
	}

	// GitHub Actions (.github/workflows/)
	if dirExists(filepath.Join(repoPath, ".github", "workflows")) {
		acc.add(DetectedTech{ID: "github-actions", Name: "GitHub Actions", Category: "devops", Confidence: "high", Evidence: ".github/workflows/"})
	}

	// GitHub remote in .git/config (read-only)
	if raw, err := os.ReadFile(filepath.Join(repoPath, ".git", "config")); err == nil {
		if strings.Contains(strings.ToLower(string(raw)), "github.com") {
			acc.add(DetectedTech{ID: "github", Name: "GitHub", Category: "devops", Confidence: "high", Evidence: ".git/config"})
		}
	}

	// Standalone Playwright config if not already detected via package.json
	for _, candidate := range []string{"playwright.config.ts", "playwright.config.js", "frontend/playwright.config.ts"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Confidence: "high", Evidence: candidate})
			break
		}
	}
}

func findTerraformEvidence(repoPath string) string {
	for _, sub := range []string{"", "terraform", "infra"} {
		dir := joinSubdir(repoPath, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var matches []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".tf") {
				matches = append(matches, e.Name())
			}
		}
		if len(matches) > 0 {
			sort.Strings(matches)
			return relEvidence(sub, matches[0])
		}
	}
	return ""
}

func normalizeStackID(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	switch s {
	case "angular", "ng":
		return "angular"
	case "react", "react-vite":
		return "react"
	case "next", "nextjs", "next.js":
		return "nextjs"
	case "vue", "vue3", "nuxt", "nuxt3":
		return "vue"
	case "svelte", "sveltekit":
		return "svelte"
	case "go", "golang":
		return "go"
	case "node", "nodejs", "node.js", "node-ts", "express", "nestjs", "nest", "fastify":
		return "node-ts"
	case "python", "py", "fastapi", "django", "flask":
		return "python"
	case "rust", "cargo", "axum":
		return "rust"
	case "postgresql", "postgres", "pg":
		return "postgres"
	case "k8s", "kubernetes":
		return "kubernetes"
	case "mongo", "mongodb":
		return "mongodb"
	case "tailwind", "tailwindcss":
		return "tailwindcss"
	default:
		return s
	}
}

func applyStackToken(token, evidence string, acc *techAccumulator) {
	switch token {
	case "angular":
		acc.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "react":
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "vite":
		acc.add(DetectedTech{ID: "vite", Name: "Vite", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "nextjs":
		acc.add(DetectedTech{ID: "nextjs", Name: "Next.js", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "vue":
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "nuxt":
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "svelte":
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "sveltekit":
		acc.add(DetectedTech{ID: "sveltekit", Name: "SvelteKit", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "astro":
		acc.add(DetectedTech{ID: "astro", Name: "Astro", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "go":
		acc.add(DetectedTech{ID: "go", Name: "Go", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "node-ts":
		acc.add(DetectedTech{ID: "nodejs", Name: "Node.js", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "nestjs":
		acc.add(DetectedTech{ID: "nestjs", Name: "NestJS", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "express":
		acc.add(DetectedTech{ID: "express", Name: "Express", Category: "backend", Confidence: "user_override", Evidence: evidence})
	case "fastify":
		acc.add(DetectedTech{ID: "fastify", Name: "Fastify", Category: "backend", Confidence: "user_override", Evidence: evidence})
	case "python":
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "fastapi":
		acc.add(DetectedTech{ID: "fastapi", Name: "FastAPI", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "django":
		acc.add(DetectedTech{ID: "django", Name: "Django", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "flask":
		acc.add(DetectedTech{ID: "flask", Name: "Flask", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "rust":
		acc.add(DetectedTech{ID: "rust", Name: "Rust", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "axum":
		acc.add(DetectedTech{ID: "axum", Name: "Axum", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "rust", Name: "Rust", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "postgres":
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "mysql":
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "sqlite":
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "mongodb":
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "redis":
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "prisma":
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "docker":
		acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "kubernetes":
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "helm":
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "terraform":
		acc.add(DetectedTech{ID: "terraform", Name: "Terraform", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "github":
		acc.add(DetectedTech{ID: "github", Name: "GitHub", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "playwright":
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "cypress":
		acc.add(DetectedTech{ID: "cypress", Name: "Cypress", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "vitest":
		acc.add(DetectedTech{ID: "vitest", Name: "Vitest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "jest":
		acc.add(DetectedTech{ID: "jest", Name: "Jest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "pytest":
		acc.add(DetectedTech{ID: "pytest", Name: "pytest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "tailwindcss":
		acc.add(DetectedTech{ID: "tailwindcss", Name: "Tailwind CSS", Category: "ui", Confidence: "user_override", Evidence: evidence})
	case "primeng":
		acc.add(DetectedTech{ID: "primeng", Name: "PrimeNG", Category: "ui", Confidence: "user_override", Evidence: evidence})
	}
}

type hintRule struct {
	re      *regexp.Regexp
	tokens  []string
	stackID string
}

var (
	angularVerHintRe = regexp.MustCompile(`(?i)\bangular\s+(\d+(?:\.\d+)?)\b`)
	hintRules        = []hintRule{
		{regexp.MustCompile(`(?i)\bangular\b`), []string{"angular"}, "angular"},
		{regexp.MustCompile(`(?i)\bnext(?:\.?js)?\b`), []string{"nextjs"}, "nextjs"},
		{regexp.MustCompile(`(?i)\breact\b`), []string{"react"}, "react"},
		{regexp.MustCompile(`(?i)\bvite\b`), []string{"vite"}, ""},
		{regexp.MustCompile(`(?i)\bnuxt\b`), []string{"nuxt"}, "vue"},
		{regexp.MustCompile(`(?i)\bvue(?:\s*3)?\b`), []string{"vue"}, "vue"},
		{regexp.MustCompile(`(?i)\bsveltekit\b`), []string{"sveltekit"}, "svelte"},
		{regexp.MustCompile(`(?i)\bsvelte\b`), []string{"svelte"}, "svelte"},
		{regexp.MustCompile(`(?i)\bastro\b`), []string{"astro"}, ""},
		{regexp.MustCompile(`(?i)\b(golang|go)\b`), []string{"go"}, "go"},
		{regexp.MustCompile(`(?i)\bnest(?:js)?\b`), []string{"nestjs"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bexpress(?:js)?\b`), []string{"express"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bfastify\b`), []string{"fastify"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bnode(?:\.?js)?\b`), []string{"node-ts"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bfastapi\b`), []string{"fastapi"}, "python"},
		{regexp.MustCompile(`(?i)\bdjango\b`), []string{"django"}, "python"},
		{regexp.MustCompile(`(?i)\bflask\b`), []string{"flask"}, "python"},
		{regexp.MustCompile(`(?i)\bpython\b`), []string{"python"}, "python"},
		{regexp.MustCompile(`(?i)\baxum\b`), []string{"axum"}, "rust"},
		{regexp.MustCompile(`(?i)\b(rust|cargo)\b`), []string{"rust"}, "rust"},
		{regexp.MustCompile(`(?i)\b(postgres(?:ql)?)\b`), []string{"postgres"}, ""},
		{regexp.MustCompile(`(?i)\bmysql\b`), []string{"mysql"}, ""},
		{regexp.MustCompile(`(?i)\bsqlite\b`), []string{"sqlite"}, ""},
		{regexp.MustCompile(`(?i)\bmongo(?:db)?\b`), []string{"mongodb"}, ""},
		{regexp.MustCompile(`(?i)\bredis\b`), []string{"redis"}, ""},
		{regexp.MustCompile(`(?i)\bprisma\b`), []string{"prisma"}, ""},
		{regexp.MustCompile(`(?i)\bdocker\b`), []string{"docker"}, ""},
		{regexp.MustCompile(`(?i)\b(kubernetes|k8s)\b`), []string{"kubernetes"}, ""},
		{regexp.MustCompile(`(?i)\bhelm\b`), []string{"helm"}, ""},
		{regexp.MustCompile(`(?i)\bterraform\b`), []string{"terraform"}, ""},
		{regexp.MustCompile(`(?i)\bgithub\b`), []string{"github"}, ""},
		{regexp.MustCompile(`(?i)\bplaywright\b`), []string{"playwright"}, ""},
		{regexp.MustCompile(`(?i)\bcypress\b`), []string{"cypress"}, ""},
		{regexp.MustCompile(`(?i)\bvitest\b`), []string{"vitest"}, ""},
		{regexp.MustCompile(`(?i)\bjest\b`), []string{"jest"}, ""},
		{regexp.MustCompile(`(?i)\bpytest\b`), []string{"pytest"}, ""},
		{regexp.MustCompile(`(?i)\btailwind(?:css)?\b`), []string{"tailwindcss"}, ""},
		{regexp.MustCompile(`(?i)\bprimeng\b`), []string{"primeng"}, ""},
	}
)

func parseProjectHint(hint string, acc *techAccumulator) []string {
	var matchedStacks []string
	seen := make(map[string]bool)
	for _, r := range hintRules {
		if r.re.MatchString(hint) {
			for _, tok := range r.tokens {
				applyStackToken(tok, "projectHint", acc)
			}
			if r.stackID != "" && !seen[r.stackID] {
				seen[r.stackID] = true
				matchedStacks = append(matchedStacks, r.stackID)
			}
		}
	}
	// If Angular version is explicitly mentioned in hint (e.g. "Angular 22"), preserve it when not already known.
	if m := angularVerHintRe.FindStringSubmatch(hint); len(m) == 2 {
		if t, ok := acc.get("angular"); ok && t.Version == "" {
			t.Version = m[1]
			acc.byID["angular"] = t
		}
	}
	return matchedStacks
}
