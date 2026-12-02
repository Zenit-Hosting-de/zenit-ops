package envarch

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const (
	defaultZenitBinary = "zenit-ops"
	maxCustomServerID  = 64
)

// lookPathFn wraps exec.LookPath so tests can deterministically verify binary detection.
var lookPathFn = exec.LookPath

// MCPCatalog returns the full curated registry of 12 verified MCP servers.
// No secret values are ever hardcoded; servers requiring credentials only declare RequiredEnv names.
func MCPCatalog(workspacePath, binaryPath string) []MCPServerSpec {
	ws := normalizeWorkspacePath(workspacePath)
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		bin = defaultZenitBinary
	}

	installedCache := make(map[string]bool, 2)
	catalog := []MCPServerSpec{
		{
			ID:                "zenit-ops",
			Name:              "Zenit Ops",
			Category:          "core",
			Description:       "70+ native Zenit-Ops-Tools: Code Knowledge Graph, Langzeit-Speicher, Handoffs, Kanban-Tasks, Eingebauter CDP-Browser & Env-Architekt",
			Transport:         "stdio",
			Command:           bin,
			Args:              []string{"mcp", "--workspace", ws},
			Triggers:          []string{},
			SelectedByDefault: true,
			RequiresNode:      false,
		},
		{
			ID:                "angular-cli",
			Name:              "Angular CLI",
			Category:          "frontend",
			Description:       "Offizieller Angular CLI MCP-Server (Best Practices, Projekt-Struktur & Angular-Doku)",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@angular/cli", "mcp"},
			Triggers:          []string{"angular", "angular-zenit"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "context7",
			Name:              "Context7 Docs",
			Category:          "docs",
			Description:       "Aktuelle, versionsgenaue Framework- & Bibliotheks-Dokumentation direkt im Agent-Kontext",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@upstash/context7-mcp"},
			Triggers:          []string{"angular", "react", "nextjs", "vue", "svelte", "go", "node-ts", "python", "rust", "typescript"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "playwright",
			Name:              "Playwright Browser",
			Category:          "browser",
			Description:       "Offizieller Playwright Browser-Automation-MCP (ergänzt den eingebauten Zenit-CDP-Browser)",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@playwright/mcp@latest"},
			Triggers:          []string{"playwright", "frontend", "angular", "react", "nextjs", "vue", "svelte"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "github",
			Name:              "GitHub",
			Category:          "git",
			Description:       "GitHub Issues, Pull Requests, Reviews & Repository-Suche via MCP",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@modelcontextprotocol/server-github"},
			RequiredEnv:       []string{"GITHUB_PERSONAL_ACCESS_TOKEN"},
			Triggers:          []string{"github"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "postgres",
			Name:              "PostgreSQL",
			Category:          "database",
			Description:       "Read-only PostgreSQL Schema-Inspektion & SQL-Abfragen für Backend-Agenten",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@modelcontextprotocol/server-postgres", "${DATABASE_URL}"},
			RequiredEnv:       []string{"DATABASE_URL"},
			Triggers:          []string{"postgres", "postgresql", "prisma", "drizzle", "typeorm"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "sqlite",
			Name:              "SQLite",
			Category:          "database",
			Description:       "Lokale SQLite Datenbank-Inspektion & Query-Ausführung (Python/uvx MCP-Server)",
			Transport:         "stdio",
			Command:           "uvx",
			Args:              []string{"mcp-server-sqlite", "--db-path", "./data.db"},
			Triggers:          []string{"sqlite"},
			SelectedByDefault: false,
			RequiresNode:      false,
		},
		{
			ID:                "docker",
			Name:              "Docker",
			Category:          "devops",
			Description:       "Container-, Image- & Compose-Inspektion für lokale Entwicklungsumgebungen",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@docker/mcp-server"},
			Triggers:          []string{"docker", "docker-compose"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "kubernetes",
			Name:              "Kubernetes",
			Category:          "devops",
			Description:       "Kubernetes Cluster-, Pod-, Deployment- & Log-Zugriff für DevOps-Agenten",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "mcp-server-kubernetes"},
			Triggers:          []string{"kubernetes", "k8s", "helm"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "sequential-thinking",
			Name:              "Sequential Thinking",
			Category:          "reasoning",
			Description:       "Strukturiertes mehrstufiges Architektur- & Debugging-Reasoning",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@modelcontextprotocol/server-sequential-thinking"},
			Triggers:          []string{"multi-repo", "fullstack", "architecture"},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
		{
			ID:                "fetch",
			Name:              "Web & API Fetch",
			Category:          "docs",
			Description:       "Abrufen von OpenAPI-Specs, API-Endpunkten und Web-Dokumentation (Python/uvx MCP-Server)",
			Transport:         "stdio",
			Command:           "uvx",
			Args:              []string{"mcp-server-fetch"},
			Triggers:          []string{"api", "backend", "docs"},
			SelectedByDefault: false,
			RequiresNode:      false,
		},
		{
			ID:                "filesystem",
			Name:              "Filesystem",
			Category:          "core",
			Description:       "Sandbox-Dateisystem-Zugriff für MCP-Clients ohne eigene Datei-Tools",
			Transport:         "stdio",
			Command:           "npx",
			Args:              []string{"-y", "@modelcontextprotocol/server-filesystem", ws},
			Triggers:          []string{},
			SelectedByDefault: false,
			RequiresNode:      true,
		},
	}

	for i := range catalog {
		catalog[i].InstalledLocally = isExecutableInstalled(catalog[i].Command, installedCache)
	}

	return catalog
}

// RecommendMCPs matches a detected or user-configured ProjectProfile against the curated MCP catalog.
// It marks stack-matched servers as SelectedByDefault with German explanations, verifies local binary
// availability, and sorts selected servers first (with zenit-ops always #1) followed by optional servers.
func RecommendMCPs(profile ProjectProfile, binaryPath string) []MCPServerSpec {
	catalog := MCPCatalog(profile.RootPath, binaryPath)
	signals := collectProfileSignals(profile)

	for i := range catalog {
		spec := &catalog[i]
		switch spec.ID {
		case "zenit-ops":
			spec.SelectedByDefault = true
			spec.Reason = "Immer aktiv: Stellt 70+ native Zenit-Ops-Tools (Code-Graph, Memory, Handoffs, Kanban & CDP-Browser) bereit."

		case "angular-cli":
			if matched := matchedTriggers(spec.Triggers, signals); len(matched) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = fmt.Sprintf("Angular-Stack erkannt (%s) – liefert offizielle Angular CLI Best Practices, Schematics & Doku.", formatMatchedList(matched))
			}

		case "context7":
			matched := matchedTriggers(spec.Triggers, signals)
			if len(matched) > 0 || signals.hasAnyFrameworkOrLanguage {
				spec.SelectedByDefault = true
				if len(matched) > 0 {
					spec.Reason = fmt.Sprintf("Aktuelle, versionsgenaue Framework- & Bibliotheks-Doku für den erkannten Stack (%s).", formatMatchedList(matched))
				} else {
					spec.Reason = "Aktuelle, versionsgenaue Framework- & Bibliotheks-Doku für die erkannten Projekt-Technologien."
				}
			}

		case "playwright":
			matched := matchedTriggers(spec.Triggers, signals)
			if len(matched) > 0 || profile.HasFrontend {
				spec.SelectedByDefault = true
				if signals.has("playwright") {
					spec.Reason = "Playwright-Setup erkannt – ermöglicht direkte Browser-Automation & E2E-Debugging."
				} else {
					spec.Reason = fmt.Sprintf("Frontend-Stack erkannt (%s) – ergänzt den eingebauten Zenit-CDP-Browser um Playwright-Automation.", formatMatchedList(fallbackMatched(matched, "frontend")))
				}
			}

		case "github":
			if profile.HasGitHub || len(matchedTriggers(spec.Triggers, signals)) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = "GitHub-Repository erkannt – ermöglicht Issue-, PR- & Review-Workflows (benötigt GITHUB_PERSONAL_ACCESS_TOKEN)."
			}

		case "postgres":
			if matched := matchedTriggers(spec.Triggers, signals); len(matched) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = fmt.Sprintf("PostgreSQL-/ORM-Stack erkannt (%s) – Read-only Schema-Inspektion & SQL-Abfragen (benötigt DATABASE_URL).", formatMatchedList(matched))
			}

		case "sqlite":
			if len(matchedTriggers(spec.Triggers, signals)) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = "SQLite-Datenbank erkannt – ermöglicht lokale Schema-Inspektion & SQL-Abfragen."
			}

		case "docker":
			if profile.HasDocker || len(matchedTriggers(spec.Triggers, signals)) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = "Docker-/Compose-Umgebung erkannt – unterstützt Container-, Image- & Service-Inspektion."
			}

		case "kubernetes":
			if profile.HasKubernetes || len(matchedTriggers(spec.Triggers, signals)) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = "Kubernetes-/Helm-Setup erkannt – Cluster-, Pod-, Deployment- & Log-Zugriff für DevOps-Agenten (nutzt lokale kubeconfig)."
			}

		case "sequential-thinking":
			matched := matchedTriggers(spec.Triggers, signals)
			if len(matched) > 0 || len(profile.Layers) > 1 || (profile.HasFrontend && profile.HasBackend) {
				spec.SelectedByDefault = true
				if len(profile.Layers) > 1 || signals.has("multi-repo") {
					spec.Reason = "Multi-Repo-Architektur erkannt – strukturiert mehrstufiges Cross-Repo-Reasoning & Debugging."
				} else {
					spec.Reason = "Fullstack-/Architektur-Komplexität erkannt – unterstützt strukturiertes mehrstufiges Reasoning."
				}
			}

		case "fetch":
			matched := matchedTriggers(spec.Triggers, signals)
			if profile.HasBackend || len(matched) > 0 {
				spec.SelectedByDefault = true
				spec.Reason = "Backend-/API-Stack erkannt – ermöglicht das Abrufen von OpenAPI-Specs, Endpunkten & Web-Dokumentation."
			}

		case "filesystem":
			// Optional fallback for MCP clients that lack native filesystem tools.
			spec.SelectedByDefault = false
		}
	}

	// Preserve original catalog order within each tier while pinning zenit-ops to #1
	// and placing all SelectedByDefault servers ahead of optional catalog entries.
	sort.SliceStable(catalog, func(i, j int) bool {
		return mcpSortRank(catalog[i]) < mcpSortRank(catalog[j])
	})

	return catalog
}

// ResolveSelectedMCPs resolves the final ordered, deduplicated list of MCP servers to provision.
// If selectedIDs is empty, all SelectedByDefault entries from RecommendMCPs are included.
// Otherwise matching catalog entries are selected in caller order. Valid custom entries are
// sanitized, checked for non-empty ID and command, deduplicated by ID, and appended.
func ResolveSelectedMCPs(profile ProjectProfile, binaryPath string, selectedIDs []string, custom []MCPServerSpec) []MCPServerSpec {
	recommended := RecommendMCPs(profile, binaryPath)
	byID := make(map[string]MCPServerSpec, len(recommended))
	for _, spec := range recommended {
		byID[spec.ID] = spec
	}

	resolved := make([]MCPServerSpec, 0, len(recommended)+len(custom))
	seen := make(map[string]struct{}, len(recommended)+len(custom))

	if len(selectedIDs) == 0 {
		for _, spec := range recommended {
			if !spec.SelectedByDefault {
				continue
			}
			seen[spec.ID] = struct{}{}
			resolved = append(resolved, cloneMCPServerSpec(spec))
		}
	} else {
		for _, rawID := range selectedIDs {
			id := strings.ToLower(strings.TrimSpace(rawID))
			if id == "" {
				continue
			}
			if _, exists := seen[id]; exists {
				continue
			}
			spec, ok := byID[id]
			if !ok {
				continue
			}
			seen[id] = struct{}{}
			resolved = append(resolved, cloneMCPServerSpec(spec))
		}
	}

	installedCache := make(map[string]bool, len(custom))
	for _, entry := range custom {
		sanitized, ok := sanitizeCustomMCP(entry, installedCache)
		if !ok {
			continue
		}
		if _, exists := seen[sanitized.ID]; exists {
			continue
		}
		seen[sanitized.ID] = struct{}{}
		resolved = append(resolved, sanitized)
	}

	return resolved
}

type profileSignals struct {
	tokens                    map[string]struct{}
	hasAnyFrameworkOrLanguage bool
}

func (s profileSignals) add(token string) {
	if token != "" {
		s.tokens[token] = struct{}{}
	}
}

func (s profileSignals) has(token string) bool {
	_, ok := s.tokens[token]
	return ok
}

func collectProfileSignals(profile ProjectProfile) profileSignals {
	s := profileSignals{
		tokens: make(map[string]struct{}, 32),
	}

	addSlice := func(items []string, marksFrameworkOrLang bool) {
		for _, item := range items {
			if strings.TrimSpace(item) == "" {
				continue
			}
			if marksFrameworkOrLang {
				s.hasAnyFrameworkOrLanguage = true
			}
			addCanonicalTokens(&s, item)
		}
	}

	addSlice(profile.SelectedStacks, false)
	addSlice(profile.Frameworks, true)
	addSlice(profile.Languages, true)
	addSlice(profile.Databases, false)
	addSlice(profile.DevOps, false)
	addSlice(profile.Testing, false)

	for _, tech := range profile.Techs {
		addTechSignals(&s, tech)
	}

	for _, layer := range profile.Layers {
		if strings.TrimSpace(layer.PrimaryStack) != "" {
			addCanonicalTokens(&s, layer.PrimaryStack)
		}
		if strings.TrimSpace(layer.Role) != "" {
			addCanonicalTokens(&s, layer.Role)
		}
		addSlice(layer.Frameworks, true)
		addSlice(layer.Languages, true)
		addSlice(layer.Databases, false)
		addSlice(layer.DevOps, false)
		addSlice(layer.Testing, false)
		for _, tech := range layer.Techs {
			addTechSignals(&s, tech)
		}
	}

	if profile.HasFrontend {
		s.add("frontend")
	}
	if profile.HasBackend {
		s.add("backend")
	}
	if profile.HasGitHub {
		s.add("github")
	}
	if profile.HasDocker {
		s.add("docker")
	}
	if profile.HasKubernetes {
		s.add("kubernetes")
	}
	if len(profile.Layers) > 1 {
		s.add("multi-repo")
	}
	if profile.HasFrontend && profile.HasBackend {
		s.add("fullstack")
	}

	return s
}

func addTechSignals(s *profileSignals, tech DetectedTech) {
	cat := strings.ToLower(strings.TrimSpace(tech.Category))
	if cat == "language" || cat == "frontend" || cat == "backend" || cat == "ui" {
		if strings.TrimSpace(tech.ID) != "" || strings.TrimSpace(tech.Name) != "" {
			s.hasAnyFrameworkOrLanguage = true
		}
	}
	if cat == "frontend" {
		s.add("frontend")
	}
	if cat == "backend" {
		s.add("backend")
	}
	if strings.TrimSpace(tech.ID) != "" {
		addCanonicalTokens(s, tech.ID)
	}
	if strings.TrimSpace(tech.Name) != "" {
		addCanonicalTokens(s, tech.Name)
	}
}

func addCanonicalTokens(s *profileSignals, raw string) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return
	}
	s.add(lower)

	// Normalize common separators so inputs like "Next.js", "Docker Compose", "Node/TS", or "Angular 22"
	// match their canonical trigger identifiers reliably without substring false positives (e.g. "mongo" != "go").
	slug := sanitizeMCPServerID(lower)
	if slug != "" {
		s.add(slug)
	}

	words := splitSignalWords(lower)
	firstWord := ""
	if len(words) > 0 {
		firstWord = words[0]
	}

	// Exact & structured alias matching.
	switch {
	case lower == "angular-zenit" || slug == "angular-zenit":
		s.add("angular-zenit")
		s.add("angular")
		s.add("frontend")
	case lower == "angular" || firstWord == "angular" || strings.HasPrefix(lower, "@angular/"):
		s.add("angular")
		s.add("frontend")
	case lower == "react" || lower == "reactjs" || lower == "react.js" || firstWord == "react":
		s.add("react")
		s.add("frontend")
	case lower == "nextjs" || lower == "next.js" || lower == "next" || firstWord == "nextjs" || firstWord == "next":
		s.add("nextjs")
		s.add("frontend")
	case lower == "vue" || lower == "vuejs" || lower == "vue.js" || lower == "nuxt" || lower == "nuxtjs" || firstWord == "vue" || firstWord == "nuxt":
		s.add("vue")
		s.add("frontend")
	case lower == "svelte" || lower == "sveltekit" || firstWord == "svelte":
		s.add("svelte")
		s.add("frontend")
	case lower == "go" || lower == "golang" || firstWord == "go" || firstWord == "golang":
		s.add("go")
	case lower == "typescript" || lower == "ts" || firstWord == "typescript":
		s.add("typescript")
	case lower == "node" || lower == "nodejs" || lower == "node.js" || lower == "node-ts" || lower == "node/ts" ||
		lower == "nestjs" || lower == "express" || lower == "fastify" || lower == "javascript" ||
		firstWord == "node" || firstWord == "nodejs" || firstWord == "nestjs" || firstWord == "express" || firstWord == "fastify":
		s.add("node-ts")
	case lower == "python" || lower == "py" || lower == "fastapi" || lower == "django" || lower == "flask" ||
		firstWord == "python" || firstWord == "fastapi" || firstWord == "django" || firstWord == "flask":
		s.add("python")
	case lower == "rust" || lower == "cargo" || lower == "axum" || lower == "actix" || firstWord == "rust":
		s.add("rust")
	case lower == "playwright" || firstWord == "playwright" || strings.Contains(lower, "playwright"):
		s.add("playwright")
	case lower == "github" || firstWord == "github" || strings.Contains(lower, "github"):
		s.add("github")
	case lower == "postgres" || lower == "postgresql" || lower == "pg" || lower == "pgvector" ||
		firstWord == "postgres" || firstWord == "postgresql" || strings.Contains(lower, "postgres"):
		s.add("postgres")
		s.add("postgresql")
	case lower == "prisma" || firstWord == "prisma":
		s.add("prisma")
	case lower == "drizzle" || firstWord == "drizzle":
		s.add("drizzle")
	case lower == "typeorm" || firstWord == "typeorm":
		s.add("typeorm")
	case lower == "sqlite" || lower == "sqlite3" || firstWord == "sqlite" || strings.Contains(lower, "sqlite"):
		s.add("sqlite")
	case lower == "docker-compose" || lower == "docker compose" || (strings.Contains(lower, "docker") && strings.Contains(lower, "compose")):
		s.add("docker-compose")
		s.add("docker")
	case lower == "docker" || lower == "dockerfile" || firstWord == "docker":
		s.add("docker")
	case lower == "kubernetes" || lower == "k8s" || lower == "kubectl" || firstWord == "kubernetes" || firstWord == "k8s":
		s.add("kubernetes")
		s.add("k8s")
	case lower == "helm" || firstWord == "helm":
		s.add("helm")
	case lower == "multi-repo" || lower == "multirepo" || lower == "multi repo" || lower == "monorepo":
		s.add("multi-repo")
	case lower == "fullstack" || lower == "full-stack" || lower == "full stack":
		s.add("fullstack")
	case lower == "architecture" || lower == "microservices":
		s.add("architecture")
	case lower == "api" || lower == "openapi" || lower == "swagger" || lower == "rest" || lower == "graphql" || lower == "grpc":
		s.add("api")
	case lower == "backend":
		s.add("backend")
	case lower == "frontend":
		s.add("frontend")
	case lower == "docs" || lower == "documentation":
		s.add("docs")
	}
}

func splitSignalWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func matchedTriggers(triggers []string, signals profileSignals) []string {
	var matched []string
	for _, trigger := range triggers {
		if signals.has(trigger) {
			matched = append(matched, trigger)
		}
	}
	return matched
}

func fallbackMatched(matched []string, fallback string) []string {
	if len(matched) > 0 {
		return matched
	}
	return []string{fallback}
}

func formatMatchedList(matched []string) string {
	if len(matched) == 0 {
		return ""
	}
	// Cap reason badge list so German explanations stay crisp and scannable.
	const maxItems = 3
	if len(matched) <= maxItems {
		return strings.Join(matched, ", ")
	}
	return fmt.Sprintf("%s +%d", strings.Join(matched[:maxItems], ", "), len(matched)-maxItems)
}

func mcpSortRank(spec MCPServerSpec) int {
	if spec.ID == "zenit-ops" {
		return 0
	}
	if spec.SelectedByDefault {
		return 1
	}
	return 2
}

func normalizeWorkspacePath(workspacePath string) string {
	ws := strings.TrimSpace(workspacePath)
	if ws == "" {
		return "."
	}
	return filepath.Clean(ws)
}

func isExecutableInstalled(command string, cache map[string]bool) bool {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return false
	}
	if ok, found := cache[cmd]; found {
		return ok
	}
	_, err := lookPathFn(cmd)
	ok := err == nil
	cache[cmd] = ok
	return ok
}

func sanitizeCustomMCP(entry MCPServerSpec, installedCache map[string]bool) (MCPServerSpec, bool) {
	id := sanitizeMCPServerID(entry.ID)
	cmd := strings.TrimSpace(entry.Command)
	rawURL := strings.TrimSpace(entry.URL)
	if id == "" || (cmd == "" && rawURL == "") {
		return MCPServerSpec{}, false
	}

	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = id
	}

	category := strings.ToLower(strings.TrimSpace(entry.Category))
	if category == "" {
		category = "custom"
	}

	transport := strings.ToLower(strings.TrimSpace(entry.Transport))
	switch transport {
	case "http", "https", "streamable-http", "streamable_http":
		transport = "http"
	case "sse":
		transport = "sse"
	case "stdio":
		if cmd == "" && rawURL != "" {
			transport = "http"
		}
	default:
		if cmd == "" && rawURL != "" {
			transport = "http"
		} else {
			transport = "stdio"
		}
	}

	isRemote := transport == "http" || transport == "sse"
	if isRemote && rawURL == "" {
		return MCPServerSpec{}, false
	}
	if !isRemote && cmd == "" {
		return MCPServerSpec{}, false
	}

	args := make([]string, 0, len(entry.Args))
	for _, a := range entry.Args {
		args = append(args, a)
	}

	var envCopy map[string]string
	if len(entry.Env) > 0 {
		envCopy = make(map[string]string, len(entry.Env))
		for k, v := range entry.Env {
			cleanKey := strings.TrimSpace(k)
			if cleanKey == "" {
				continue
			}
			envCopy[cleanKey] = v
		}
		if len(envCopy) == 0 {
			envCopy = nil
		}
	}

	var reqEnv []string
	for _, k := range entry.RequiredEnv {
		cleanKey := strings.TrimSpace(k)
		if cleanKey != "" && !slices.Contains(reqEnv, cleanKey) {
			reqEnv = append(reqEnv, cleanKey)
		}
	}

	var triggers []string
	for _, t := range entry.Triggers {
		cleanTrigger := strings.ToLower(strings.TrimSpace(t))
		if cleanTrigger != "" && !slices.Contains(triggers, cleanTrigger) {
			triggers = append(triggers, cleanTrigger)
		}
	}

	installed := false
	if cmd != "" {
		installed = isExecutableInstalled(cmd, installedCache)
	} else if isRemote {
		installed = true
	}

	return MCPServerSpec{
		ID:                id,
		Name:              name,
		Category:          category,
		Description:       strings.TrimSpace(entry.Description),
		Reason:            strings.TrimSpace(entry.Reason),
		Transport:         transport,
		Command:           cmd,
		Args:              args,
		Env:               envCopy,
		RequiredEnv:       reqEnv,
		URL:               rawURL,
		Triggers:          triggers,
		SelectedByDefault: true,
		RequiresNode:      entry.RequiresNode,
		InstalledLocally:  installed,
	}, true
}

func sanitizeMCPServerID(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}

	var b strings.Builder
	b.Grow(len(lower))
	lastDash := false

	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_':
			b.WriteRune(r)
			lastDash = false
		default:
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}

	cleaned := strings.Trim(b.String(), "-_")
	if len(cleaned) > maxCustomServerID {
		cleaned = strings.TrimRight(cleaned[:maxCustomServerID], "-_")
	}
	return cleaned
}

func cloneMCPServerSpec(spec MCPServerSpec) MCPServerSpec {
	out := spec
	if spec.Args != nil {
		out.Args = slices.Clone(spec.Args)
	}
	if spec.RequiredEnv != nil {
		out.RequiredEnv = slices.Clone(spec.RequiredEnv)
	}
	if spec.Triggers != nil {
		out.Triggers = slices.Clone(spec.Triggers)
	}
	if len(spec.Env) > 0 {
		out.Env = make(map[string]string, len(spec.Env))
		for k, v := range spec.Env {
			out.Env[k] = v
		}
	}
	return out
}
