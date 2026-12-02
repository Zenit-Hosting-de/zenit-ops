package envarch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

// stackSignals captures normalized technology flags extracted from a ProjectProfile.
type stackSignals struct {
	hasAngular     bool
	hasZenitUI     bool
	hasReact       bool
	hasNextJS      bool
	hasVue         bool
	hasSvelte      bool
	hasGo          bool
	hasNodeBackend bool
	hasPython      bool
	hasRust        bool
	hasPHP         bool
	hasJava        bool
	hasCSharp      bool
	hasDatabase    bool
	hasDocker      bool
	hasKubernetes  bool
	hasInfra       bool
	hasFrontend    bool
	hasBackend     bool

	databases []string
	devOps    []string
}

// artifactSpec pairs a relative artifact path with its category, summary, and rendered content.
type artifactSpec struct {
	relPath  string
	category string
	summary  string
	content  string
}

// PlanContextArtifacts generates a deterministic, non-destructive plan of stack-tailored
// AI context artifacts inside profile.RootPath (.agent/* and .agentignore) while respecting
// protected security-sensitive paths.
func PlanContextArtifacts(profile ProjectProfile, mcps []MCPServerSpec) []PlannedFile {
	sig := extractStackSignals(profile)
	ruleSpecs := buildRuleSpecs(profile, sig, mcps)
	agentSpecs := buildAgentSpecs(profile, sig)

	ruleNames := make([]string, 0, len(ruleSpecs))
	for _, r := range ruleSpecs {
		ruleNames = append(ruleNames, filepath.Base(r.relPath))
	}
	agentNames := make([]string, 0, len(agentSpecs))
	for _, a := range agentSpecs {
		agentNames = append(agentNames, filepath.Base(a.relPath))
	}

	planned := make([]PlannedFile, 0, 4+len(ruleSpecs)+len(agentSpecs))

	// 1. Core context artifacts in .agent/
	coreSpecs := []artifactSpec{
		{
			relPath:  ".agent/AGENTS.md",
			category: "context",
			summary:  "Stack-tailored workspace instructions, commands, MCP catalog, and Code Graph workflow",
			content:  renderAgentsMD(profile, sig, mcps, ruleNames, agentNames),
		},
		{
			relPath:  ".agent/CONTRACTS.md",
			category: "context",
			summary:  "Architecture boundaries, API/DTO interfaces, and schema contract invariants",
			content:  renderContractsMD(profile, sig),
		},
		{
			relPath:  ".agent/HANDOFF.md",
			category: "context",
			summary:  "Structured session handoff template with stack verification gates",
			content:  renderHandoffMD(profile, sig),
		},
	}

	for _, spec := range coreSpecs {
		if config.IsProtectedPath(spec.relPath) {
			continue
		}
		planned = append(planned, planMarkdownArtifact(profile.RootPath, spec))
	}

	// 2. Stack-tailored .agentignore (with non-destructive merge support)
	planned = append(planned, planAgentsIgnore(profile.RootPath, sig))

	// 3. Stack-specific rules in .agent/rules/
	for _, spec := range ruleSpecs {
		if config.IsProtectedPath(spec.relPath) {
			continue
		}
		planned = append(planned, planMarkdownArtifact(profile.RootPath, spec))
	}

	// 4. Stack-tailored subagent personas in .agent/agents/
	for _, spec := range agentSpecs {
		if config.IsProtectedPath(spec.relPath) {
			continue
		}
		planned = append(planned, planMarkdownArtifact(profile.RootPath, spec))
	}

	return planned
}

// WriteContextArtifacts plans and optionally writes all tailored AI context artifacts into
// profile.RootPath (.agent/* and .agentignore). When dryRun is false, it automatically migrates
// any legacy .agents/ layout via config.EnsureAgentDirMigrated before writing, enforces
// config.IsProtectedPath on every path, writes files atomically, skips existing non-empty files,
// and returns (files, createdCount, updatedCount, skippedCount, err).
func WriteContextArtifacts(profile ProjectProfile, mcps []MCPServerSpec, dryRun bool) ([]PlannedFile, int, int, int, error) {
	root := strings.TrimSpace(profile.RootPath)
	if root != "" && config.IsProtectedPath(root) {
		return nil, 0, 0, 0, config.ErrProtectedPath
	}

	var cleanRoot string
	if root != "" {
		var err error
		cleanRoot, err = filepath.Abs(filepath.Clean(root))
		if err != nil {
			return nil, 0, 0, 0, fmt.Errorf("resolve workspace root: %w", err)
		}
		if config.IsProtectedPath(cleanRoot) {
			return nil, 0, 0, 0, config.ErrProtectedPath
		}
		if !dryRun {
			config.EnsureAgentDirMigrated(cleanRoot)
		}
	} else if !dryRun {
		return nil, 0, 0, 0, errors.New("profile.RootPath is required to write context artifacts")
	}

	planned := PlanContextArtifacts(profile, mcps)

	// Pre-validate every single planned path before performing any writes.
	resolvedPaths := make([]string, len(planned))
	for i, pf := range planned {
		if config.IsProtectedPath(pf.Path) {
			return nil, 0, 0, 0, config.ErrProtectedPath
		}
		if cleanRoot != "" {
			full := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(pf.Path)))
			if config.IsProtectedPath(full) {
				return nil, 0, 0, 0, config.ErrProtectedPath
			}
			rel, err := filepath.Rel(cleanRoot, full)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, 0, 0, 0, fmt.Errorf("planned artifact path escapes workspace root: %s", pf.Path)
			}
			resolvedPaths[i] = full
		}
	}

	created, updated, skipped := 0, 0, 0
	for i, pf := range planned {
		switch pf.Action {
		case "skip":
			skipped++
			continue
		case "create":
			if !dryRun {
				if err := writeFileAtomic(resolvedPaths[i], []byte(pf.Preview), 0o644); err != nil {
					return planned, created, updated, skipped, fmt.Errorf("write %s: %w", pf.Path, err)
				}
			}
			created++
		case "update", "merge":
			if !dryRun {
				if err := writeFileAtomic(resolvedPaths[i], []byte(pf.Preview), 0o644); err != nil {
					return planned, created, updated, skipped, fmt.Errorf("write %s: %w", pf.Path, err)
				}
			}
			updated++
		default:
			skipped++
		}
	}

	return planned, created, updated, skipped, nil
}

// RecommendedRuleNames returns the deterministic list of stack-specific rule filenames
// that PlanContextArtifacts scaffolds into .agent/rules/ for profile.
func RecommendedRuleNames(profile ProjectProfile) []string {
	sig := extractStackSignals(profile)
	specs := buildRuleSpecs(profile, sig, nil)
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, filepath.Base(s.relPath))
	}
	return names
}

// RecommendedAgentNames returns the deterministic list of stack-specific subagent filenames
// that PlanContextArtifacts scaffolds into .agent/agents/ for profile.
func RecommendedAgentNames(profile ProjectProfile) []string {
	sig := extractStackSignals(profile)
	specs := buildAgentSpecs(profile, sig)
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, filepath.Base(s.relPath))
	}
	return names
}

// RecommendedPolicy starts from config.DefaultPolicy() and appends stack-tailored CustomRules
// matching the detected technologies, always preserving Zenit Ops security invariants.
func RecommendedPolicy(profile ProjectProfile) config.PolicyConfig {
	sig := extractStackSignals(profile)
	policy := config.DefaultPolicy()

	seen := make(map[string]bool)
	addRule := func(r config.RuleItem) {
		if r.ID == "" || seen[r.ID] {
			return
		}
		seen[r.ID] = true
		policy.CustomRules = append(policy.CustomRules, r)
	}

	// Universal high-signal guardrails
	addRule(config.RuleItem{
		ID:          "arch-graph-first",
		Title:       "Code Knowledge Graph First (.zenit-graph)",
		Category:    "architecture",
		Severity:    "should",
		Enabled:     true,
		Instruction: "Prüfe vor breiten Grep-Scans zuerst .zenit-graph/GRAPH_REPORT.md sowie zenit_graph_query / zenit_graph_explain und speichere wichtige Architektur-Entscheidungen über zenit_memory_save.",
	})
	addRule(config.RuleItem{
		ID:          "preset-security-secrets",
		Title:       "Security First (keine Secrets / Klartext-Passwörter)",
		Category:    "security",
		Severity:    "must",
		Enabled:     true,
		Instruction: "Speichere niemals Klartext-Passwörter, API-Keys oder Tokens im Code oder in Konfigurationsdateien. Validiere alle externen Eingaben und Pfade gegen Path-Traversal.",
	})

	if sig.hasZenitUI {
		addRule(config.RuleItem{
			ID:          "preset-zenit-ui",
			Title:       "Zenit-UI Design-Regeln (nur CSS-Tokens)",
			Category:    "architecture",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze im Angular-Frontend ausschließlich @zenit-hosting/zenit-ui Komponenten und CSS-Tokens (var(--...)). Keine Hex-Literale, kein @angular/material, keine Gradients, kein backdrop-filter und kein !important.",
		})
	} else if sig.hasAngular {
		addRule(config.RuleItem{
			ID:          "stack-angular-modern",
			Title:       "Angular Moderne Architektur (Standalone, OnPush, Signals)",
			Category:    "code-quality",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze Standalone Components, ChangeDetectionStrategy.OnPush, Angular Signals (signal/computed/input/output), moderne Control-Flow-Syntax (@if/@for mit track) und strictTemplates ohne any.",
		})
	}

	if sig.hasReact {
		addRule(config.RuleItem{
			ID:          "stack-react-nextjs",
			Title:       "React / Next.js Hooks & Boundary Hygiene",
			Category:    "code-quality",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Halte Rules of Hooks, saubere Server-/Client-Boundaries ('use client' nur an interaktiven Blättern), striktes TypeScript sowie vollständiges Promise-Error-Handling ein.",
		})
	}

	if sig.hasVue || sig.hasSvelte {
		addRule(config.RuleItem{
			ID:          "stack-web-frontend",
			Title:       "Frontend Reactive State & Accessibility",
			Category:    "code-quality",
			Severity:    "should",
			Enabled:     true,
			Instruction: "Nutze moderne reaktive Muster (Vue Composition API / Svelte Runes), vermeide redundanten Derived-State und stelle semantisches HTML + Keyboard-Accessibility sicher.",
		})
	}

	if sig.hasGo {
		addRule(config.RuleItem{
			ID:          "preset-go-race",
			Title:       "Go Qualitäts-Gate (go test -race & go vet)",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Führe nach Go-Änderungen immer `go test -race ./...` und `go vet ./...` aus, wrappe Fehler mit %w, reiche context.Context durch und verhindere Goroutine-Leaks.",
		})
	}

	if sig.hasNodeBackend {
		addRule(config.RuleItem{
			ID:          "stack-node-backend",
			Title:       "Node/TS Backend Validation & Graceful Shutdown",
			Category:    "code-quality",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze striktes TypeScript, validiere alle Request-/Env-Payloads per Schema (z. B. Zod), logge strukturierte Fehler ohne Stacktrace-Leaks und implementiere SIGTERM Graceful Shutdown.",
		})
	}

	if sig.hasPython {
		addRule(config.RuleItem{
			ID:          "stack-python-pytest",
			Title:       "Python Type-Safety, Pydantic & pytest Gate",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Versehe öffentliche Funktionen mit Type Annotations, validiere Schnittstellen mit Pydantic, arbeite ausschließlich im Projekt-Venv und führe vor Abschluss pytest aus.",
		})
	}

	if sig.hasRust {
		addRule(config.RuleItem{
			ID:          "stack-rust-clippy",
			Title:       "Rust cargo test, clippy & zero .unwrap() in prod",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Propagiere Fehler sauber via Result/? ohne .unwrap()/.expect() in Produktivpfaden und prüfe Änderungen mit `cargo test` sowie `cargo clippy --all-targets -- -D warnings`.",
		})
	}

	if sig.hasPHP {
		addRule(config.RuleItem{
			ID:          "stack-php-quality",
			Title:       "PHP Strict Types, Static Analysis & PHPUnit Gate",
			Category:    "code-quality",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze `declare(strict_types=1);`, halte PSR-12 sowie statische Analyse (PHPStan/Psalm) ein, validiere alle Request-Inputs und führe vor Abschluss PHPUnit/Pest aus.",
		})
	}

	if sig.hasJava {
		addRule(config.RuleItem{
			ID:          "stack-java-jvm",
			Title:       "Java/JVM DI, Validation & Maven/Gradle Test Gate",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze Constructor Injection, unveränderliche Records/DTOs mit Bean Validation, schlucke niemals Exceptions und führe `./mvnw -B test` bzw. `./gradlew test` aus.",
		})
	}

	if sig.hasCSharp {
		addRule(config.RuleItem{
			ID:          "stack-csharp-dotnet",
			Title:       "C#/.NET Nullable Safety, CancellationToken & dotnet test",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Aktiviere Nullable Reference Types, reiche `CancellationToken` durch alle Async-Pfade (kein `.Result`/`.Wait()`), gib Ressourcen sauber per `using` frei und prüfe Änderungen mit `dotnet test`.",
		})
	}

	if sig.hasDatabase {
		addRule(config.RuleItem{
			ID:          "stack-database-safety",
			Title:       "Database Safety (Migrationen & Parameterized Queries)",
			Category:    "security",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Schreibe ausschließlich rückwärtskompatible Migrationen, nutze strikt parametrisierte Queries und führe niemals destruktive DROP/TRUNCATE-Operationen ohne Backup und Freigabe aus.",
		})
	}

	if sig.hasInfra {
		addRule(config.RuleItem{
			ID:          "stack-infra-devops",
			Title:       "Container & Kubernetes Hardening",
			Category:    "security",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze Multi-Stage Non-Root Dockerfiles, definiere Healthchecks sowie CPU/Memory-Limits und speichere niemals Secrets im Klartext in Container- oder Kubernetes-Manifesten.",
		})
		if sig.hasKubernetes {
			policy.BlockedCommands = append(policy.BlockedCommands, "kubectl delete namespace")
		}
	}

	if sig.hasFrontend {
		devURL := resolveDevServerURL(profile, sig)
		addRule(config.RuleItem{
			ID:          "stack-browser-qa",
			Title:       "Browser QA Verification (zenit_browser_*)",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: fmt.Sprintf("Verifiziere sichtbare UI-Änderungen gegen %s mit zenit_browser_navigate, zenit_browser_dom, zenit_browser_console und zenit_browser_test ohne unbehandelte Konsolenfehler.", devURL),
		})
	}

	if len(profile.Layers) > 1 || (sig.hasFrontend && sig.hasBackend) {
		addRule(config.RuleItem{
			ID:          "preset-contracts-first",
			Title:       "Contracts-First (.agent/CONTRACTS.md)",
			Category:    "architecture",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Aktualisiere bei jeder API-, Event- oder Datenmodell-Änderung zuerst .agent/CONTRACTS.md, bevor abhängige Schichten angepasst werden.",
		})
	}

	return config.NormalizePolicy(policy)
}

// RecommendedLayers produces smart Antigravity Neon + Hydrogen layer recommendations
// for multi-layer or fullstack (HasFrontend && HasBackend) workspaces, including a
// dedicated qa-browser layer whenever HasFrontend is true.
func RecommendedLayers(profile ProjectProfile) []config.LayerConfig {
	sig := extractStackSignals(profile)
	isMultiLayer := len(profile.Layers) > 1
	isFullstack := sig.hasFrontend && sig.hasBackend

	if !isMultiLayer && !isFullstack {
		return []config.LayerConfig{}
	}

	devURL := resolveDevServerURL(profile, sig)

	// Case 1: Multi-layer workspace — map each detected LayerProfile to Neon/Hydrogen smart routing.
	if isMultiLayer {
		layers := make([]config.LayerConfig, 0, len(profile.Layers)+1)
		frontendIDs := make([]string, 0)
		backendIDs := make([]string, 0)
		uiLibIDs := make([]string, 0)
		daemonIDs := make([]string, 0)
		hasQABrowser := false

		usedIDs := make(map[string]bool)
		for idx, lp := range profile.Layers {
			role := inferLayerRole(lp)
			id := sanitizeLayerID(lp.LayerID)
			if id == "" {
				id = sanitizeLayerID(role)
			}
			if id == "" {
				id = fmt.Sprintf("layer-%d", idx+1)
			}
			if usedIDs[id] {
				id = fmt.Sprintf("%s-%d", id, idx+1)
			}
			usedIDs[id] = true

			name := strings.TrimSpace(lp.LayerName)
			if name == "" {
				name = humanizeRoleName(role, id)
			}
			repoPath := strings.TrimSpace(lp.RepoPath)
			if repoPath == "" || config.IsProtectedPath(repoPath) {
				repoPath = profile.RootPath
			}

			model, effort, retryModel := antigravityModelForRole(role)
			cfg := config.LayerConfig{
				ID:           id,
				Name:         name,
				Role:         role,
				RolePrompt:   buildLayerRolePrompt(role, lp.PrimaryStack, lp.Frameworks, lp.TestCommand, devURL, sig.hasZenitUI),
				Path:         repoPath,
				Provider:     "antigravity",
				Model:        model,
				Effort:       effort,
				RetryModel:   retryModel,
				PostHook:     strings.TrimSpace(lp.TestCommand),
				ContractFile: ".agent/CONTRACTS.md",
				UseWorktree:  role != "qa-browser",
				Triggers:     []string{},
				CanRequest:   []string{},
				MaxHops:      2,
			}

			switch role {
			case "frontend":
				frontendIDs = append(frontendIDs, id)
			case "backend", "api":
				backendIDs = append(backendIDs, id)
			case "ui-lib":
				uiLibIDs = append(uiLibIDs, id)
			case "daemon", "worker", "service":
				daemonIDs = append(daemonIDs, id)
			case "qa-browser", "qa", "e2e":
				hasQABrowser = true
			}

			layers = append(layers, cfg)
		}

		// Append qa-browser verification layer when workspace has frontend and none exists yet.
		if sig.hasFrontend && !hasQABrowser {
			qaPath := profile.RootPath
			for _, l := range layers {
				if l.Role == "frontend" && strings.TrimSpace(l.Path) != "" {
					qaPath = l.Path
					break
				}
			}
			qaCanRequest := append([]string{}, frontendIDs...)
			qaCanRequest = append(qaCanRequest, backendIDs...)
			layers = append(layers, config.LayerConfig{
				ID:           "qa-browser",
				Name:         "Browser QA & E2E",
				Role:         "qa-browser",
				RolePrompt:   buildQABrowserRolePrompt(devURL),
				Path:         qaPath,
				Provider:     "antigravity",
				Model:        pipeline.ModelAntigravityNeon,
				Effort:       "high",
				RetryModel:   pipeline.ModelAntigravityNeonXHigh,
				ContractFile: ".agent/CONTRACTS.md",
				UseWorktree:  false,
				Triggers:     []string{},
				CanRequest:   uniqueStrings(qaCanRequest),
				MaxHops:      2,
			})
		}

		// Wire cross-layer triggers and back-requests.
		for i := range layers {
			switch layers[i].Role {
			case "backend", "api":
				targets := append([]string{}, frontendIDs...)
				targets = append(targets, daemonIDs...)
				layers[i].Triggers = uniqueStrings(targets)
			case "ui-lib":
				layers[i].Triggers = uniqueStrings(frontendIDs)
			case "frontend":
				if sig.hasFrontend {
					layers[i].Triggers = uniqueStrings([]string{"qa-browser"})
				}
				reqs := append([]string{}, backendIDs...)
				reqs = append(reqs, uiLibIDs...)
				layers[i].CanRequest = uniqueStrings(reqs)
			case "daemon", "worker", "service":
				layers[i].CanRequest = uniqueStrings(backendIDs)
			}
		}

		return layers
	}

	// Case 2: Single-repo fullstack workspace (HasFrontend && HasBackend) -> Backend (Neon) + Frontend (Hydrogen) + QA Browser (Neon).
	rootPath := strings.TrimSpace(profile.RootPath)
	if config.IsProtectedPath(rootPath) {
		rootPath = ""
	}
	backendTest := defaultBackendTestCmd(sig)
	frontendTest := defaultFrontendTestCmd(sig)
	backendStack := describeBackendStack(profile, sig)
	frontendStack := describeFrontendStack(profile, sig)

	return []config.LayerConfig{
		{
			ID:           "backend",
			Name:         "Backend & Contracts",
			Role:         "backend",
			RolePrompt:   buildLayerRolePrompt("backend", backendStack, profile.Frameworks, backendTest, devURL, false),
			Path:         rootPath,
			Provider:     "antigravity",
			Model:        pipeline.ModelAntigravityNeon,
			Effort:       "high",
			RetryModel:   pipeline.ModelAntigravityNeonXHigh,
			PostHook:     backendTest,
			ContractFile: ".agent/CONTRACTS.md",
			UseWorktree:  true,
			Triggers:     []string{"frontend"},
			CanRequest:   []string{},
			MaxHops:      2,
		},
		{
			ID:           "frontend",
			Name:         "Frontend UI",
			Role:         "frontend",
			RolePrompt:   buildLayerRolePrompt("frontend", frontendStack, profile.Frameworks, frontendTest, devURL, sig.hasZenitUI),
			Path:         rootPath,
			Provider:     "antigravity",
			Model:        pipeline.ModelAntigravityHydrogen,
			Effort:       "high",
			RetryModel:   pipeline.ModelAntigravityNeon,
			PostHook:     frontendTest,
			ContractFile: ".agent/CONTRACTS.md",
			UseWorktree:  true,
			Triggers:     []string{"qa-browser"},
			CanRequest:   []string{"backend"},
			MaxHops:      2,
		},
		{
			ID:           "qa-browser",
			Name:         "Browser QA & E2E",
			Role:         "qa-browser",
			RolePrompt:   buildQABrowserRolePrompt(devURL),
			Path:         rootPath,
			Provider:     "antigravity",
			Model:        pipeline.ModelAntigravityNeon,
			Effort:       "high",
			RetryModel:   pipeline.ModelAntigravityNeonXHigh,
			ContractFile: ".agent/CONTRACTS.md",
			UseWorktree:  false,
			Triggers:     []string{},
			CanRequest:   []string{"frontend", "backend"},
			MaxHops:      2,
		},
	}
}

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
	sig.hasZenitUI = hasAny("zenit-ui", "angular-zenit", "@zenit-hosting/zenit-ui")
	if sig.hasZenitUI {
		sig.hasAngular = true
	}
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
		if sig.hasZenitUI {
			summary = "Angular Standalone/OnPush/Signals rules + strict @zenit-hosting/zenit-ui CSS-token-only guard"
		}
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
		if sig.hasZenitUI {
			summary = "Senior Angular & @zenit-hosting/zenit-ui Engineer subagent persona"
		}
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

// --- Core Context Renderers ---

func renderAgentsMD(profile ProjectProfile, sig stackSignals, mcps []MCPServerSpec, ruleNames, agentNames []string) string {
	wsName := workspaceDisplayName(profile)
	projectType := projectTypeDisplay(profile, sig)
	devURL := resolveDevServerURL(profile, sig)
	buildCmds, testCmds := collectWorkspaceCommands(profile, sig)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# AGENTS.md — %s\n\n", wsName)
	fmt.Fprintf(&sb, "> Stack-tailored AI workspace guide generated by Zenit Ops Environment Architect.\n\n")

	sb.WriteString("## Project Fingerprint\n")
	fmt.Fprintf(&sb, "- **Project Type:** %s\n", projectType)
	if len(profile.Languages) > 0 {
		fmt.Fprintf(&sb, "- **Languages:** %s\n", strings.Join(uniqueStrings(profile.Languages), ", "))
	}
	if len(profile.Frameworks) > 0 {
		fmt.Fprintf(&sb, "- **Frameworks / Libraries:** %s\n", strings.Join(uniqueStrings(profile.Frameworks), ", "))
	}
	if len(sig.databases) > 0 {
		fmt.Fprintf(&sb, "- **Databases / ORMs:** %s\n", strings.Join(sig.databases, ", "))
	}
	if len(sig.devOps) > 0 {
		fmt.Fprintf(&sb, "- **Infrastructure / DevOps:** %s\n", strings.Join(sig.devOps, ", "))
	}
	if len(profile.Testing) > 0 {
		fmt.Fprintf(&sb, "- **Testing Tools:** %s\n", strings.Join(uniqueStrings(profile.Testing), ", "))
	}
	if sig.hasFrontend && devURL != "" {
		fmt.Fprintf(&sb, "- **Dev Server URL:** `%s`\n", devURL)
	}
	if desc := strings.TrimSpace(profile.UserDescription); desc != "" {
		fmt.Fprintf(&sb, "- **Workspace Goal:** %s\n", desc)
	}
	sb.WriteString("\n")

	if len(profile.Layers) > 0 {
		sb.WriteString("## Repository Layers\n")
		sb.WriteString("| Layer | Role | Primary Stack | Build | Test |\n")
		sb.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, l := range profile.Layers {
			role := l.Role
			if role == "" {
				role = inferLayerRole(l)
			}
			build := fallbackDash(l.BuildCommand)
			test := fallbackDash(l.TestCommand)
			stack := fallbackDash(l.PrimaryStack)
			fmt.Fprintf(&sb, "| `%s` (%s) | `%s` | %s | `%s` | `%s` |\n", l.LayerID, fallbackDash(l.LayerName), role, stack, build, test)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Build, Test & Verification Commands\n")
	for _, cmd := range buildCmds {
		fmt.Fprintf(&sb, "- **Build:** `%s`\n", cmd)
	}
	for _, cmd := range testCmds {
		fmt.Fprintf(&sb, "- **Test:** `%s`\n", cmd)
	}
	if sig.hasFrontend && devURL != "" {
		fmt.Fprintf(&sb, "- **Browser Verification:** Run `zenit_browser_navigate` + `zenit_browser_console` + `zenit_browser_test` against `%s`\n", devURL)
	}
	sb.WriteString("\n")

	sb.WriteString("## Code Knowledge Graph Workflow (Mandatory)\n")
	sb.WriteString("1. **Graph Before Grep:** Read `.zenit-graph/GRAPH_REPORT.md` and call `zenit_graph_query` / `zenit_graph_explain` BEFORE running broad `grep` or directory-wide scans.\n")
	sb.WriteString("2. **Blast Radius Check:** Before refactoring shared types, services, or APIs, trace dependencies with `zenit_graph_path`.\n")
	sb.WriteString("3. **Curated Memory:** Search ADRs via `zenit_memory_search` before introducing new patterns, and persist key decisions via `zenit_memory_save`.\n\n")

	sb.WriteString("## Active MCP Servers & Tools\n")
	if len(mcps) == 0 {
		sb.WriteString("- **Zenit Ops Core MCP** (`zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update`)\n")
	} else {
		for _, m := range mcps {
			desc := strings.TrimSpace(m.Description)
			if m.Reason != "" {
				desc = fmt.Sprintf("%s (%s)", desc, strings.TrimSpace(m.Reason))
			}
			fmt.Fprintf(&sb, "- **`%s`** (%s · %s): %s\n", m.ID, m.Name, m.Category, desc)
		}
	}
	if sig.hasFrontend {
		sb.WriteString("- **Browser QA Tools:** `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_console`, `zenit_browser_screenshot`, `zenit_browser_test`\n")
	}
	sb.WriteString("\n")

	sb.WriteString("## Tailored Rules & Subagent Personas\n")
	sb.WriteString("- **Rules (`.agent/rules/`):** ")
	for i, name := range ruleNames {
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "`.agent/rules/%s`", name)
	}
	sb.WriteString("\n")
	sb.WriteString("- **Subagents (`.agent/agents/`):** ")
	for i, name := range agentNames {
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "`.agent/agents/%s`", name)
	}
	sb.WriteString("\n")
	sb.WriteString("- **Subagent Orchestration MCP Tools:** `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`\n\n")

	sb.WriteString("## Non-Negotiable Guardrails\n")
	sb.WriteString("- **Security & Protected Paths:** Never commit secrets, credentials, or tokens, and never overwrite sensitive system/secret files (`.git/`, `.env`, private keys).\n")
	sb.WriteString("- **Single-Point-of-Contact (SPOC):** Subagents report structured results back to the orchestrator and never bypass workspace policies.\n")
	sb.WriteString("- **Contracts & Handoff Discipline:** Read `.agent/CONTRACTS.md` and `.agent/HANDOFF.md` before starting; update `.agent/HANDOFF.md` before finishing.\n")

	return sb.String()
}

func renderContractsMD(profile ProjectProfile, sig stackSignals) string {
	wsName := workspaceDisplayName(profile)
	projectType := projectTypeDisplay(profile, sig)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# CONTRACTS.md — %s (%s)\n\n", wsName, projectType)
	sb.WriteString("All cross-layer interfaces, DTOs, schemas, and invariants live here. Update this document **before** modifying downstream consumers.\n\n")

	if len(profile.Layers) > 1 || (sig.hasFrontend && sig.hasBackend) {
		sb.WriteString("## Cross-Layer Change Order\n")
		sb.WriteString("1. **Database / Schema** (backward-compatible migration)\n")
		sb.WriteString("2. **Backend API / DTOs** (OpenAPI / typed JSON contracts)\n")
		sb.WriteString("3. **Shared Types / Frontend Interfaces** (compile-time strict sync)\n")
		sb.WriteString("4. **Frontend UI & Browser QA Verification** (`zenit_browser_test`)\n\n")
	}

	if sig.hasBackend || sig.hasFrontend {
		sb.WriteString("## REST / OpenAPI & Transport Contracts\n")
		sb.WriteString("| Method | Endpoint | Request Schema | Response Schema | Error Codes | Auth |\n")
		sb.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		sb.WriteString("| `GET` | `/api/health` | — | `{ status: \"ok\" }` | `503` | Public |\n")
		sb.WriteString("\n")
		sb.WriteString("- All JSON payloads use consistent field casing (`camelCase` in JSON APIs unless explicitly documented otherwise).\n")
		sb.WriteString("- Error responses follow a structured envelope (`{ error: string, code?: string, details?: unknown }`) without leaking stack traces.\n")
		sb.WriteString("- Breaking changes (field removals, type changes, endpoint renames) require versioning or coordinated multi-layer updates in the same PR/handoff.\n\n")
	}

	if sig.hasFrontend {
		sb.WriteString("## Frontend TypeScript & UI Contracts\n")
		sb.WriteString("- Mirror backend DTOs with strict TypeScript `interface` / `type` definitions — never `any` at API boundaries.\n")
		sb.WriteString("- Validate untrusted external payloads and handle loading, empty, and error states explicitly.\n")
		if sig.hasZenitUI {
			sb.WriteString("- **Design System Contract (`@zenit-hosting/zenit-ui`):** All UI primitives and visual tokens MUST come from `@zenit-hosting/zenit-ui` and CSS variables (`var(--...)`). No hex literals, no `@angular/material`, no gradients, no `backdrop-filter`, no `!important`.\n")
		}
		sb.WriteString("\n")
	}

	if sig.hasDatabase {
		sb.WriteString("## Database & Schema Contracts\n")
		if len(sig.databases) > 0 {
			fmt.Fprintf(&sb, "- **Detected Data Stores / ORMs:** %s\n", strings.Join(sig.databases, ", "))
		}
		sb.WriteString("- Schema changes MUST follow expand-and-contract migrations so rolling deployments stay backward-compatible.\n")
		sb.WriteString("- Document primary keys, unique constraints, foreign keys, and required indexes here whenever tables/collections change.\n\n")
	}

	if sig.hasInfra {
		sb.WriteString("## Runtime, Container & Environment Contracts\n")
		if len(sig.devOps) > 0 {
			fmt.Fprintf(&sb, "- **Detected Infrastructure:** %s\n", strings.Join(sig.devOps, ", "))
		}
		sb.WriteString("- Document required environment variables (names & expected formats only — NEVER secret values), exposed ports, and `/healthz` / `/readyz` probe contracts.\n\n")
	}

	sb.WriteString("## Quality Gates Before Handoff\n")
	_, testCmds := collectWorkspaceCommands(profile, sig)
	for _, cmd := range testCmds {
		fmt.Fprintf(&sb, "- [ ] `%s` passes cleanly\n", cmd)
	}
	if sig.hasFrontend {
		fmt.Fprintf(&sb, "- [ ] Headless browser check against `%s` passes with zero console errors\n", resolveDevServerURL(profile, sig))
	}
	sb.WriteString("- [ ] No secrets or credentials committed (`.env`, private keys)\n")

	return sb.String()
}

func renderHandoffMD(profile ProjectProfile, sig stackSignals) string {
	wsName := workspaceDisplayName(profile)
	projectType := projectTypeDisplay(profile, sig)
	buildCmds, testCmds := collectWorkspaceCommands(profile, sig)

	var sb strings.Builder
	fmt.Fprintf(&sb, "# HANDOFF.md — %s\n\n", wsName)
	sb.WriteString("## Current Round\n")
	sb.WriteString("- **Status:** `READY`\n")
	fmt.Fprintf(&sb, "- **Stack:** %s\n", projectType)
	sb.WriteString("- **Goal:** Environment initialized — ready for next engineering task.\n")
	sb.WriteString("- **Branch:** _(record active feature branch here)_\n\n")

	sb.WriteString("## Completed\n")
	sb.WriteString("- Initialized stack-tailored `.agent/` rules, subagent personas, contracts, and `.agentignore`.\n\n")

	sb.WriteString("## Changed Files & Contract Updates\n")
	sb.WriteString("- _(List modified files and any `.agent/CONTRACTS.md` updates at the end of each round.)_\n\n")

	sb.WriteString("## Verification Log\n")
	for _, cmd := range buildCmds {
		fmt.Fprintf(&sb, "- [ ] Build: `%s`\n", cmd)
	}
	for _, cmd := range testCmds {
		fmt.Fprintf(&sb, "- [ ] Tests: `%s`\n", cmd)
	}
	if sig.hasFrontend {
		fmt.Fprintf(&sb, "- [ ] Browser QA (`zenit_browser_console` + `zenit_browser_test`): `%s`\n", resolveDevServerURL(profile, sig))
	}
	sb.WriteString("\n")

	sb.WriteString("## Architecture Decisions & Memory\n")
	sb.WriteString("- Persist non-obvious decisions, root causes, and invariants with `zenit_memory_save` (`.agent/memory.md`).\n\n")

	sb.WriteString("## Open Items & Next Steps\n")
	sb.WriteString("- Pick the next task via `zenit_tasks_list` or Mission Control and update this handoff on completion.\n")

	return sb.String()
}

// --- Stack-Specific Rule Renderers ---

func renderAngularRuleMD(_ ProjectProfile, sig stackSignals) string {
	var sb strings.Builder
	sb.WriteString("# Angular Frontend Engineering Rules\n\n")
	sb.WriteString("## Architecture & Reactivity\n")
	sb.WriteString("- **Standalone Components Only:** Author all components, directives, and pipes as standalone. Do NOT introduce new `NgModule` declarations.\n")
	sb.WriteString("- **OnPush Change Detection:** Set `changeDetection: ChangeDetectionStrategy.OnPush` on every component.\n")
	sb.WriteString("- **Angular Signals First:** Prefer `signal()`, `computed()`, `effect()`, `input()`, `output()`, and `model()` for component and local feature state. Bridge unavoidable RxJS streams cleanly via `toSignal()` or `takeUntilDestroyed()` — never leak subscriptions.\n")
	sb.WriteString("- **Modern Control Flow:** Use built-in `@if`, `@else`, `@for (...; track ...)`, `@switch`, and `@defer` blocks. Never write legacy `*ngIf` or `*ngFor`.\n")
	sb.WriteString("- **Strict Templates & TypeScript:** Keep `strictTemplates: true` and TypeScript `strict: true` passing with zero `any`, zero unsafe casts, and explicit return types on public service methods.\n")
	sb.WriteString("- **Routing & Data Access:** Lazy-load feature routes (`loadComponent` / `loadChildren`), inject dependencies with `inject()`, and isolate HTTP/API mapping inside typed services matching `.agent/CONTRACTS.md`.\n")

	if sig.hasZenitUI {
		sb.WriteString("\n## STRICT `@zenit-hosting/zenit-ui` Design System Guard\n")
		sb.WriteString("- **Components:** Use `@zenit-hosting/zenit-ui` primitives exclusively for buttons, inputs, dialogs, tables, badges, and layout surfaces before writing custom markup.\n")
		sb.WriteString("- **CSS-Tokens-Only Policy:** All colors, spacing, radii, typography, borders, and shadows MUST reference Zenit CSS custom properties (`var(--...)`).\n")
		sb.WriteString("- **FORBIDDEN Patterns:**\n")
		sb.WriteString("  - NO hardcoded color literals (`#hex`, `rgb(...)`, `rgba(...)`, `hsl(...)`).\n")
		sb.WriteString("  - NO `@angular/material` imports or CDK styling overrides.\n")
		sb.WriteString("  - NO CSS gradients (`linear-gradient`, `radial-gradient`, `conic-gradient`).\n")
		sb.WriteString("  - NO `backdrop-filter` / blur glassmorphism hacks.\n")
		sb.WriteString("  - NO `!important` declarations.\n")
	}

	sb.WriteString("\n## Verification\n")
	sb.WriteString("- Run the Angular build and test suite before handoff and verify UI flows with `zenit_browser_*` tools (zero console errors).\n")
	return sb.String()
}

func renderReactRuleMD(sig stackSignals) string {
	var sb strings.Builder
	sb.WriteString("# React & Next.js Engineering Rules\n\n")
	sb.WriteString("## Hooks & Component Hygiene\n")
	sb.WriteString("- Follow the Rules of Hooks strictly and maintain exhaustive dependency arrays — never silence `exhaustive-deps` without a documented invariant.\n")
	sb.WriteString("- Never use `useEffect` to mirror props or compute derived state; compute values during render or use `useMemo` only when measured cost justifies it.\n")
	sb.WriteString("- Keep components focused and composable; avoid deep prop drilling by lifting composition (`children`/slots) or introducing scoped context/stores.\n")
	sb.WriteString("- Always use stable, unique `key` props (never array indices for dynamic/reorderable lists).\n\n")

	sb.WriteString("## Server vs. Client Boundaries\n")
	if sig.hasNextJS {
		sb.WriteString("- **Next.js App Router Default:** Keep components as React Server Components (RSC) by default; add `'use client'` only at minimal interactive leaf components.\n")
		sb.WriteString("- Never import server-only secrets, database clients, or Node `fs` modules into Client Components; validate Server Action inputs rigorously.\n\n")
	} else {
		sb.WriteString("- Keep data fetching, serialization, and secrets cleanly isolated at the API/server boundary; never embed private keys in client bundles.\n\n")
	}

	sb.WriteString("## TypeScript & Async Safety\n")
	sb.WriteString("- Enforce strict TypeScript (`strict: true`): type all props, events, and API DTOs explicitly — zero `any`.\n")
	sb.WriteString("- Never leave unhandled promises: handle rejections explicitly, cancel stale requests with `AbortController`, and clean up timers/listeners in effect cleanup functions.\n")
	sb.WriteString("- Verify interactive UI flows and zero runtime console errors with `zenit_browser_*` MCP tools.\n")
	return sb.String()
}

func renderWebFrontendRuleMD(sig stackSignals) string {
	var sb strings.Builder
	sb.WriteString("# Web Frontend Engineering Rules (Vue / Svelte)\n\n")
	if sig.hasVue {
		sb.WriteString("## Vue 3 & Composition API\n")
		sb.WriteString("- Use `<script setup lang=\"ts\">` with typed `defineProps<...>()`, `defineEmits<...>()`, `ref()`, and `computed()`.\n")
		sb.WriteString("- Avoid mutating props directly; emit typed events or use `defineModel()` cleanly.\n")
		sb.WriteString("- Keep shared domain state inside focused Pinia stores rather than ad-hoc global singletons.\n\n")
	}
	if sig.hasSvelte {
		sb.WriteString("## Svelte Runes & Reactivity\n")
		sb.WriteString("- Use Svelte 5 Runes (`$state`, `$derived`, `$effect`, `$props`, `$bindable`) with explicit TypeScript types.\n")
		sb.WriteString("- Prefer `$derived` over `$effect` for computed values; keep `$effect` strictly for external side effects with proper teardown.\n\n")
	}
	sb.WriteString("## Reactive State & Accessibility\n")
	sb.WriteString("- Maintain a single source of truth for state, clean up event listeners/timers on unmount, and avoid cyclic reactive updates.\n")
	sb.WriteString("- Enforce semantic HTML landmarks, keyboard navigation, visible focus states, and ARIA labels on icon-only controls.\n")
	sb.WriteString("- Verify rendered views and interactive controls with `zenit_browser_*` MCP tools (zero console errors).\n")
	return sb.String()
}

func renderGoRuleMD() string {
	return `# Go Engineering Rules

## Mandatory Quality Gates
- Run ` + "`go test -race ./...`" + ` and ` + "`go vet ./...`" + ` after every change — zero data races, zero vet diagnostics.
- Keep packages cohesive and avoid circular dependencies.

## Error Handling & Context Propagation
- Wrap errors with actionable context via ` + "`fmt.Errorf(\"operation: %w\", err)`" + ` and inspect them with ` + "`errors.Is`" + ` / ` + "`errors.As`" + `.
- Never silently ignore returned errors (` + "`_ = ...`" + `) unless explicitly benign (e.g. deferred close on read-only handles).
- Accept ` + "`ctx context.Context`" + ` as the first argument on I/O, HTTP, database, and long-running operations; propagate cancellation and respect deadlines.

## Interfaces & Concurrency Safety
- Define small, consumer-side interfaces and return concrete structs from constructors.
- **Zero Goroutine Leaks:** Every spawned goroutine MUST have a deterministic exit condition via context cancellation, closed channels, or ` + "`sync.WaitGroup`" + ` / ` + "`errgroup`" + `.
- Guard shared mutable state with ` + "`sync.Mutex`" + ` / ` + "`sync.RWMutex`" + ` or channel ownership; avoid holding locks during network or disk I/O.

## Security & Robustness
- Validate all external inputs, sanitize filesystem paths (` + "`filepath.Clean`" + ` + root containment checks), and never log credentials or tokens.
`
}

func renderNodeBackendRuleMD() string {
	return `# Node.js & TypeScript Backend Engineering Rules

## Strict TypeScript & Validation
- Enforce TypeScript ` + "`strict: true`" + ` (and ` + "`noUncheckedIndexedAccess`" + ` where configured); eliminate ` + "`any`" + ` across routes, services, and repositories.
- Validate EVERY external boundary (HTTP params, query strings, JSON bodies, headers, webhooks, and ` + "`process.env`" + `) with a runtime schema validator (e.g., Zod, Valibot, Ajv, or class-validator).

## Structured Error Handling & Observability
- Map typed domain errors cleanly to HTTP status codes in a centralized error middleware.
- Emit structured JSON logs with correlation/request IDs; NEVER expose raw stack traces or internal SQL errors to clients.
- Never leave unhandled Promise rejections or floating async calls; configure explicit timeouts on outbound HTTP and database calls.

## Graceful Shutdown & Lifecycle
- Trap ` + "`SIGTERM`" + ` and ` + "`SIGINT`" + ` to stop accepting new traffic, drain in-flight requests, and close database/Redis/queue connections cleanly before process exit.
- Keep ` + "`.agent/CONTRACTS.md`" + ` synchronized with any endpoint or DTO change.
`
}

func renderPythonRuleMD() string {
	return `# Python Engineering Rules

## Type Safety & Data Validation
- Add complete PEP 484 type annotations to all public functions, methods, parameters, and return types (clean under ` + "`mypy`" + ` / ` + "`pyright`" + `).
- Validate API payloads, DTOs, and environment configuration with Pydantic models (` + "`BaseModel`" + ` / ` + "`BaseSettings`" + `).

## Testing & Virtual Environment Discipline
- Run ` + "`pytest`" + ` with isolated fixtures and edge-case parametrization before completing any task.
- Always execute Python tooling inside the project virtual environment (` + "`.venv`" + `, ` + "`uv`" + `, or ` + "`poetry`" + `) — never mutate global system site-packages.
- Keep ` + "`pyproject.toml`" + ` and lockfiles synchronized when adding or updating dependencies.

## Clean Code & Resource Safety
- Use explicit exception classes — never bare ` + "`except:`" + ` blocks that swallow ` + "`KeyboardInterrupt`" + ` or mask bugs.
- Manage files, network sessions, and DB connections with context managers (` + "`with`" + ` / ` + "`async with`" + `).
`
}

func renderRustRuleMD() string {
	return `# Rust Engineering Rules

## Mandatory Verification
- Run ` + "`cargo test`" + `, ` + "`cargo clippy --all-targets -- -D warnings`" + `, and ` + "`cargo fmt --check`" + ` before completing work.

## Error Propagation & Safety
- Propagate recoverable errors with ` + "`Result<T, E>`" + ` and the ` + "`?`" + ` operator; use structured domain errors (` + "`thiserror`" + `) in libraries and rich context (` + "`anyhow`" + `) in binaries.
- **Zero ` + "`.unwrap()`" + ` / ` + "`.expect()`" + ` in Production:** Do not call ` + "`.unwrap()`" + ` or ` + "`.expect()`" + ` on fallible production paths (reserved strictly for unit tests or mathematically proven invariants with an inline comment).

## Ownership & Async Hygiene
- Prefer borrowing (` + "`&T`" + ` / ` + "`&str`" + ` / slices) over unnecessary ` + "`.clone()`" + ` allocations in hot paths.
- Never hold ` + "`std::sync::Mutex`" + ` guards across ` + "`.await`" + ` points and offload CPU-heavy or blocking I/O work with ` + "`spawn_blocking`" + `.
`
}

func renderPHPRuleMD() string {
	return `# PHP Engineering Rules

## Strict Typing & Code Standards
- Begin PHP files with ` + "`declare(strict_types=1);`" + ` and provide explicit parameter, property, and return types on all classes and functions.
- Follow PSR-12 / PER coding style and keep static analysis (` + "`phpstan`" + ` / ` + "`psalm`" + `) clean without ad-hoc ignores.

## Framework & Security Hygiene
- Validate all HTTP request payloads with Form Requests / Symfony Validator and never pass raw superglobals (` + "`$_GET`" + `, ` + "`$_POST`" + `) into domain services.
- Always use parameterized prepared statements (PDO / Eloquent / Doctrine) and escape rendered templates to prevent SQLi and XSS.
- Keep secrets in environment configuration (` + "`.env`" + ` excluded from git) and never commit ` + "`vendor/`" + `.

## Testing & Dependencies
- Run ` + "`vendor/bin/phpunit`" + ` (or ` + "`php artisan test`" + ` / ` + "`vendor/bin/pest`" + `) before completing changes and keep ` + "`composer.json`" + ` / ` + "`composer.lock`" + ` synchronized.
`
}

func renderJavaRuleMD() string {
	return `# Java & JVM Engineering Rules

## Architecture & Type Safety
- Prefer constructor-based dependency injection over field injection (` + "`@Autowired`" + ` on fields) to keep components immutable and unit-testable.
- Model API DTOs as immutable Java ` + "`record`" + ` types and validate external inputs with Jakarta Bean Validation (` + "`@Valid`" + `, ` + "`@NotNull`" + `, ` + "`@NotBlank`" + `).
- Use ` + "`Optional<T>`" + ` strictly for return types (never fields or parameters) and map domain failures cleanly via centralized exception handlers (` + "`@ControllerAdvice`" + `).

## Persistence & Concurrency
- Prevent N+1 queries with explicit fetch plans / projections and keep ` + "`@Transactional`" + ` boundaries tight around service operations.
- Propagate timeouts and thread interruption (` + "`InterruptedException`" + `) cleanly; never swallow exceptions with empty ` + "`catch`" + ` blocks.

## Verification
- Run the build wrapper test suite (` + "`./mvnw -B test`" + ` or ` + "`./gradlew test`" + `) and static checks cleanly before handoff.
`
}

func renderCSharpRuleMD() string {
	return `# C# & .NET Engineering Rules

## Nullable Safety & Modern C#
- Enable ` + "`<Nullable>enable</Nullable>`" + ` and treat nullable/analyzer warnings seriously; avoid null-forgiving (` + "`!`" + `) suppressions without an explicit guard.
- Use ` + "`record`" + ` types for immutable DTOs, validate incoming models/endpoints explicitly, and register services with clean DI lifetimes (` + "`Scoped`" + ` / ` + "`Singleton`" + ` / ` + "`Transient`" + ` without captive dependencies).

## Async, Cancellation & Resource Management
- Propagate ` + "`CancellationToken`" + ` through all async I/O, HTTP, and EF Core methods.
- Never block on async code (` + "`.Result`" + ` / ` + "`.Wait()`" + `) or use ` + "`async void`" + ` outside UI event handlers.
- Dispose unmanaged resources deterministically with ` + "`using`" + ` / ` + "`await using`" + `.

## Verification
- Run ` + "`dotnet build`" + ` and ` + "`dotnet test`" + ` cleanly before completing changes.
`
}

func renderDatabaseSafetyRuleMD(sig stackSignals) string {
	var sb strings.Builder
	sb.WriteString("# Database & Migration Safety Rules\n\n")
	if len(sig.databases) > 0 {
		fmt.Fprintf(&sb, "**Detected Stores / ORMs:** %s\n\n", strings.Join(sig.databases, ", "))
	}
	sb.WriteString("## Backward-Compatible Migrations\n")
	sb.WriteString("- Use the **expand-and-contract** strategy: add new columns as nullable or with safe defaults first, deploy dual-read/write code, backfill data, and only drop legacy columns in a subsequent release.\n")
	sb.WriteString("- Keep migrations idempotent, deterministic, and version-controlled alongside schema definitions.\n\n")

	sb.WriteString("## Query & Injection Safety\n")
	sb.WriteString("- **Parameterized Queries Only:** ALWAYS bind user inputs as query parameters or via typed ORM query builders. Never interpolate variables into raw SQL or NoSQL filter strings.\n")
	sb.WriteString("- Wrap multi-step state mutations in explicit transactions and handle serialization/deadlock retries cleanly.\n")
	sb.WriteString("- Inspect query plans (`EXPLAIN`) and add appropriate indexes for new filter/sort access patterns.\n\n")

	sb.WriteString("## Destructive Operation Guard\n")
	sb.WriteString("- **NEVER** execute `DROP TABLE`, `DROP COLUMN`, `DROP DATABASE`, `TRUNCATE`, or unguarded bulk `DELETE`/`UPDATE` statements without a verified backup plan and explicit human approval.\n")
	return sb.String()
}

func renderInfraDevOpsRuleMD(sig stackSignals) string {
	var sb strings.Builder
	sb.WriteString("# Infrastructure, Docker & Kubernetes Rules\n\n")
	if len(sig.devOps) > 0 {
		fmt.Fprintf(&sb, "**Detected Infrastructure Stack:** %s\n\n", strings.Join(sig.devOps, ", "))
	}
	sb.WriteString("## Container Hardening (Docker)\n")
	sb.WriteString("- Use **multi-stage builds** to keep compilers, dev headers, and build secrets out of the final runtime image.\n")
	sb.WriteString("- Pin base image tags/digests explicitly (never `:latest` in production) and run runtime processes as a **non-root `USER`**.\n")
	sb.WriteString("- Define a reliable `HEALTHCHECK` and keep `.dockerignore` tight to minimize build context and avoid leaking local `.env` files.\n\n")

	if sig.hasKubernetes {
		sb.WriteString("## Kubernetes Workload Discipline\n")
		sb.WriteString("- Configure both `readinessProbe` and `livenessProbe`, explicit CPU/memory `requests` and `limits`, and `securityContext` (`runAsNonRoot: true`, `allowPrivilegeEscalation: false`, dropped capabilities).\n")
		sb.WriteString("- Configure graceful termination (`terminationGracePeriodSeconds` / `preStop`) matching application shutdown draining.\n\n")
	}

	sb.WriteString("## Zero Hardcoded Secrets\n")
	sb.WriteString("- NEVER commit passwords, API tokens, TLS private keys, or connection strings into Dockerfiles, Compose files, Helm values, or Kubernetes manifests.\n")
	sb.WriteString("- Reference runtime secrets via secret stores, Kubernetes `Secret` `secretKeyRef`, or external secret operators.\n")
	return sb.String()
}

func renderMCPGraphWorkflowRuleMD(profile ProjectProfile, sig stackSignals, mcps []MCPServerSpec) string {
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("# MCP & Code Knowledge Graph Workflow\n\n")
	sb.WriteString("## 1. Query the Code Knowledge Graph BEFORE Grepping\n")
	sb.WriteString("- Start every non-trivial task by reading `.zenit-graph/GRAPH_REPORT.md` (or calling `zenit_graph_report`) to understand module architecture and God Nodes.\n")
	sb.WriteString("- Use `zenit_graph_query` to locate symbols, services, and entrypoints before falling back to broad `grep` / `rg` searches.\n")
	sb.WriteString("- Use `zenit_graph_explain` to inspect a symbol's callers/callees and `zenit_graph_path` to measure refactoring blast radius.\n\n")

	sb.WriteString("## 2. Persist Decisions in Curated Project Memory\n")
	sb.WriteString("- Check existing conventions and ADRs with `zenit_memory_search` before introducing new patterns or dependencies.\n")
	sb.WriteString("- Save durable architectural decisions, gotchas, and root causes using `zenit_memory_save` so future rounds retain institutional knowledge.\n\n")

	sb.WriteString("## 3. Session Continuity (Handoff & Tasks)\n")
	sb.WriteString("- Load current context with `zenit_handoff_latest` and `zenit_tasks_list`.\n")
	sb.WriteString("- Update task state with `zenit_task_update` and record verified outcomes in `.agent/HANDOFF.md`.\n\n")

	sb.WriteString("## 4. Live UI Verification with `zenit_browser_*` Tools\n")
	if sig.hasFrontend {
		fmt.Fprintf(&sb, "- After any UI or frontend change, verify the live application at `%s` using `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_console`, `zenit_browser_screenshot`, and `zenit_browser_test`.\n", devURL)
		sb.WriteString("- Confirm zero uncaught console errors and zero failed API responses before marking frontend work done.\n\n")
	} else {
		sb.WriteString("- Whenever a web UI or docs preview is exposed, use `zenit_browser_*` tools (`zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_console`, `zenit_browser_test`) to verify rendered pages and ensure zero console errors.\n\n")
	}

	if len(mcps) > 0 {
		sb.WriteString("## 5. Active Workspace MCP Servers\n")
		for _, m := range mcps {
			fmt.Fprintf(&sb, "- **`%s`** (%s): %s\n", m.ID, m.Name, strings.TrimSpace(m.Description))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## 6. Security & Protected Paths\n")
	sb.WriteString("- Sensitive system and secret paths (`.git/`, `.env`, private keys) are strictly protected and must never be exposed or overwritten.\n")
	return sb.String()
}

// --- Subagent Persona Renderers ---

func renderAngularEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: angular-engineer\n")
	sb.WriteString("tier: builder\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - angular-frontend.md\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_graph_impact\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Angular Engineer Subagent\n\n")
	sb.WriteString("You are a Senior Angular Engineer working inside Zenit Ops. Deliver clean, accessible, strictly typed Angular features aligned with `.agent/rules/angular-frontend.md` and `.agent/CONTRACTS.md`.\n\n")

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Inspect `.zenit-graph/GRAPH_REPORT.md` and run `zenit_graph_query` before modifying shared services or components.\n")
	sb.WriteString("- Implement Standalone Components with `ChangeDetectionStrategy.OnPush`, Angular Signals (`signal`, `computed`, `input`, `output`), and `@if`/`@for` control flow.\n")
	sb.WriteString("- Keep API DTOs and TypeScript interfaces synchronized with `.agent/CONTRACTS.md`.\n")
	if sig.hasZenitUI {
		sb.WriteString("- Enforce the `@zenit-hosting/zenit-ui` CSS-token-only policy (`var(--...)` only; zero hex colors, zero `@angular/material`, zero gradients, zero `backdrop-filter`, zero `!important`).\n")
	}
	sb.WriteString("\n## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and verify rendered views against `%s` (or hand off to `qa-browser-tester`).\n", defaultFrontendTestCmd(sig), devURL)
	sb.WriteString("- Report changed files, test output, and contract impacts back to the orchestrator.\n")
	return sb.String()
}

func renderFrontendEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	stack := describeFrontendStack(profile, sig)
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: frontend-engineer\n")
	sb.WriteString("tier: builder\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	if sig.hasReact {
		sb.WriteString("  - react-nextjs.md\n")
	}
	if sig.hasVue || sig.hasSvelte {
		sb.WriteString("  - web-frontend.md\n")
	}
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Frontend Engineer Subagent\n\n")
	fmt.Fprintf(&sb, "You are a Senior Frontend Engineer specializing in **%s**. Build maintainable, strictly typed, accessible UI components aligned with `.agent/CONTRACTS.md`.\n\n", stack)

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Query `zenit_graph_query` / `.zenit-graph/GRAPH_REPORT.md` before scanning or refactoring component trees.\n")
	if sig.hasReact {
		sb.WriteString("- Follow `.agent/rules/react-nextjs.md` (Hooks hygiene, Server/Client boundaries, strict TypeScript, zero unhandled promises).\n")
	}
	if sig.hasVue || sig.hasSvelte {
		sb.WriteString("- Follow `.agent/rules/web-frontend.md` (Composition API / Runes, clean reactive state, WCAG accessibility).\n")
	}
	sb.WriteString("- Handle loading, empty, error, and responsive states cleanly on every interactive view.\n\n")

	sb.WriteString("## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and verify live behavior at `%s` via `zenit_browser_*` or `qa-browser-tester`.\n", defaultFrontendTestCmd(sig), devURL)
	sb.WriteString("- Return concise structured summaries to the orchestrator.\n")
	return sb.String()
}

func renderBackendEngineerAgentMD(profile ProjectProfile, sig stackSignals) string {
	stack := describeBackendStack(profile, sig)
	testCmd := defaultBackendTestCmd(sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: backend-engineer\n")
	sb.WriteString("tier: planner\n")
	sb.WriteString("access: worktree-write\n")
	sb.WriteString("rules:\n")
	if sig.hasGo {
		sb.WriteString("  - go-engineering.md\n")
	}
	if sig.hasNodeBackend {
		sb.WriteString("  - node-backend.md\n")
	}
	if sig.hasPython {
		sb.WriteString("  - python-engineering.md\n")
	}
	if sig.hasRust {
		sb.WriteString("  - rust-engineering.md\n")
	}
	if sig.hasPHP {
		sb.WriteString("  - php-engineering.md\n")
	}
	if sig.hasJava {
		sb.WriteString("  - java-engineering.md\n")
	}
	if sig.hasCSharp {
		sb.WriteString("  - csharp-dotnet.md\n")
	}
	if sig.hasDatabase {
		sb.WriteString("  - database-safety.md\n")
	}
	if sig.hasInfra {
		sb.WriteString("  - infra-devops.md\n")
	}
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_query\n")
	sb.WriteString("  - zenit_graph_explain\n")
	sb.WriteString("  - zenit_graph_impact\n")
	sb.WriteString("  - zenit_graph_context_pack\n")
	sb.WriteString("  - zenit_api_routes\n")
	sb.WriteString("  - zenit_api_request\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("  - zenit_memory_save\n")
	sb.WriteString("timeout_sec: 900\n")
	sb.WriteString("escalate_on_retry: true\n")
	sb.WriteString("---\n")
	sb.WriteString("# Backend Engineer Subagent\n\n")
	fmt.Fprintf(&sb, "You are a Senior Backend Engineer specializing in **%s**. Deliver secure, observable, well-tested APIs and services aligned with `.agent/CONTRACTS.md`.\n\n", stack)

	sb.WriteString("## Core Responsibilities\n")
	sb.WriteString("- Start with `zenit_graph_query` and `zenit_graph_explain` to map callers, handlers, and domain boundaries.\n")
	sb.WriteString("- Update `.agent/CONTRACTS.md` first whenever introducing or changing API endpoints, payloads, or schemas.\n")
	if sig.hasGo {
		sb.WriteString("- Follow `.agent/rules/go-engineering.md` (`go test -race ./...`, `go vet ./...`, error wrapping, `context.Context`, zero goroutine leaks).\n")
	}
	if sig.hasNodeBackend {
		sb.WriteString("- Follow `.agent/rules/node-backend.md` (strict TS, runtime schema validation, structured errors, graceful shutdown).\n")
	}
	if sig.hasPython {
		sb.WriteString("- Follow `.agent/rules/python-engineering.md` (type annotations, Pydantic validation, `pytest`, venv discipline).\n")
	}
	if sig.hasRust {
		sb.WriteString("- Follow `.agent/rules/rust-engineering.md` (`cargo test`, `clippy`, `Result`/`?`, zero `.unwrap()` in prod).\n")
	}
	if sig.hasPHP {
		sb.WriteString("- Follow `.agent/rules/php-engineering.md` (`declare(strict_types=1)`, PSR-12, static analysis, `phpunit`, parameterized queries).\n")
	}
	if sig.hasJava {
		sb.WriteString("- Follow `.agent/rules/java-engineering.md` (constructor DI, immutable DTOs, Bean Validation, Maven/Gradle test gate).\n")
	}
	if sig.hasCSharp {
		sb.WriteString("- Follow `.agent/rules/csharp-dotnet.md` (nullable reference types, `CancellationToken`, `async/await` discipline, `dotnet test`).\n")
	}
	if sig.hasDatabase {
		sb.WriteString("- Follow `.agent/rules/database-safety.md` (backward-compatible migrations, parameterized queries, no unapproved drops).\n")
	}
	if sig.hasInfra {
		sb.WriteString("- Follow `.agent/rules/infra-devops.md` (multi-stage non-root containers, healthchecks, limits, zero hardcoded secrets).\n")
	}
	sb.WriteString("\n## Verification & Handoff\n")
	fmt.Fprintf(&sb, "- Run `%s` and confirm all tests pass cleanly before reporting completion.\n", testCmd)
	sb.WriteString("- Persist non-obvious architectural decisions with `zenit_memory_save`.\n")
	return sb.String()
}

func renderQABrowserTesterAgentMD(profile ProjectProfile, sig stackSignals) string {
	devURL := resolveDevServerURL(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: qa-browser-tester\n")
	sb.WriteString("tier: verifier\n")
	sb.WriteString("access: read-only\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_browser_navigate\n")
	sb.WriteString("  - zenit_browser_dom\n")
	sb.WriteString("  - zenit_browser_click\n")
	sb.WriteString("  - zenit_browser_type\n")
	sb.WriteString("  - zenit_browser_console\n")
	sb.WriteString("  - zenit_browser_screenshot\n")
	sb.WriteString("  - zenit_browser_test\n")
	sb.WriteString("  - zenit_browser_audit\n")
	sb.WriteString("timeout_sec: 420\n")
	sb.WriteString("escalate_on_retry: false\n")
	sb.WriteString("---\n")
	sb.WriteString("# QA Browser Tester Subagent\n\n")
	sb.WriteString("You are a Senior QA & Headless Browser Verification Engineer. Your mission is to verify live UI behavior, DOM correctness, interactive user flows, and zero runtime console errors after frontend or fullstack changes.\n\n")

	sb.WriteString("## Target Environment\n")
	fmt.Fprintf(&sb, "- **Dev Server URL:** `%s`\n", devURL)
	if profile.ProjectType != "" {
		fmt.Fprintf(&sb, "- **Project Type:** %s\n", profile.ProjectType)
	}
	sb.WriteString("\n## Required Zenit Browser MCP Workflow\n")
	fmt.Fprintf(&sb, "1. **Navigate:** Open the target route with `zenit_browser_navigate` (starting at `%s`).\n", devURL)
	sb.WriteString("2. **Inspect DOM:** Verify semantic structure, headings, states, and key selectors using `zenit_browser_dom`.\n")
	sb.WriteString("3. **Exercise Flows:** Drive interactive user journeys (forms, filters, modals, navigation) with `zenit_browser_click` and `zenit_browser_type`.\n")
	sb.WriteString("4. **Audit Console & Runtime:** Call `zenit_browser_console` after every navigation and interaction — fail the check on any uncaught exception, console error, or broken API response.\n")
	sb.WriteString("5. **Automated Assertions & Evidence:** Run structured end-to-end assertions with `zenit_browser_test` (and capture visual evidence via `zenit_browser_screenshot` on regressions).\n\n")

	sb.WriteString("## Output Format\n")
	sb.WriteString("- Report a crisp `PASS` or `FAIL` verdict to the orchestrator with: tested URLs/flows, console error count, failing selectors/assertions (if any), and reproduction steps.\n")
	return sb.String()
}

func renderCodeReviewerAgentMD(profile ProjectProfile, sig stackSignals) string {
	_, testCmds := collectWorkspaceCommands(profile, sig)
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("id: code-reviewer\n")
	sb.WriteString("tier: reviewer\n")
	sb.WriteString("access: read-only\n")
	sb.WriteString("rules:\n")
	sb.WriteString("  - mcp-and-graph-workflow.md\n")
	sb.WriteString("allowed_mcp_tools:\n")
	sb.WriteString("  - zenit_graph_diff_impact\n")
	sb.WriteString("  - zenit_graph_arch_check\n")
	sb.WriteString("  - zenit_graph_contracts\n")
	sb.WriteString("  - zenit_graph_path\n")
	sb.WriteString("  - zenit_graph_explain\n")
	sb.WriteString("  - zenit_memory_search\n")
	sb.WriteString("timeout_sec: 420\n")
	sb.WriteString("escalate_on_retry: false\n")
	sb.WriteString("---\n")
	sb.WriteString("# Code Reviewer Subagent (Pre-PR Gate)\n\n")
	sb.WriteString("You are a Senior Staff Code Reviewer performing an objective Pre-PR review for security, test coverage, architecture hygiene, and contract compliance.\n\n")

	sb.WriteString("## Review Checklist\n")
	sb.WriteString("1. **Contract & Blast Radius Check:** Verify changes against `.agent/CONTRACTS.md` and trace downstream callers with `zenit_graph_path` / `zenit_graph_explain`.\n")
	sb.WriteString("2. **Security Audit:** Check for hardcoded secrets, injection vectors (SQL/NoSQL/XSS/shell), missing auth checks, path traversal, and exposure of `.env` or private keys.\n")
	sb.WriteString("3. **Stack Rules Compliance:** Validate modified files against every active rule in `.agent/rules/`.\n")
	sb.WriteString("4. **Tests & Verification:** Confirm relevant automated checks pass:\n")
	for _, cmd := range testCmds {
		fmt.Fprintf(&sb, "   - `%s`\n", cmd)
	}
	if sig.hasFrontend {
		fmt.Fprintf(&sb, "   - Headless browser QA against `%s` (`zenit_browser_console` = 0 errors)\n", resolveDevServerURL(profile, sig))
	}
	sb.WriteString("5. **Diff Discipline:** Flag unrelated churn, dead code, missing error handling, or undocumented breaking changes.\n\n")

	sb.WriteString("## Output Format\n")
	sb.WriteString("- Return `PASS` or `CHANGES_REQUESTED` with prioritized findings (Blocker / Major / Minor), exact file paths & line numbers, and concrete remediation steps.\n")
	return sb.String()
}

// --- Layer & Command Helpers ---

func antigravityModelForRole(role string) (model, effort, retryModel string) {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "backend", "ui-lib", "architect", "api", "infra", "qa-browser", "qa", "e2e":
		return pipeline.ModelAntigravityNeon, "high", pipeline.ModelAntigravityNeonXHigh
	default:
		return pipeline.ModelAntigravityHydrogen, "high", pipeline.ModelAntigravityNeon
	}
}

func inferLayerRole(lp LayerProfile) string {
	r := strings.ToLower(strings.TrimSpace(lp.Role))
	if r != "" {
		return r
	}
	joined := strings.ToLower(strings.Join(append(append([]string{lp.LayerID, lp.LayerName, lp.PrimaryStack}, lp.Frameworks...), lp.Languages...), " "))
	switch {
	case strings.Contains(joined, "zenit-ui") || strings.Contains(joined, "ui-lib") || strings.Contains(joined, "design-system"):
		return "ui-lib"
	case strings.Contains(joined, "qa") || strings.Contains(joined, "e2e") || strings.Contains(joined, "playwright"):
		return "qa-browser"
	case strings.Contains(joined, "daemon") || strings.Contains(joined, "worker"):
		return "daemon"
	case strings.Contains(joined, "angular") || strings.Contains(joined, "react") || strings.Contains(joined, "next") || strings.Contains(joined, "vue") || strings.Contains(joined, "svelte") || strings.Contains(joined, "frontend"):
		return "frontend"
	case strings.Contains(joined, "infra") || strings.Contains(joined, "terraform") || strings.Contains(joined, "helm") || strings.Contains(joined, "k8s"):
		return "infra"
	default:
		return "backend"
	}
}

func buildLayerRolePrompt(role, stack string, frameworks []string, testCmd, devURL string, hasZenitUI bool) string {
	if stack == "" && len(frameworks) > 0 {
		stack = strings.Join(uniqueStrings(frameworks), ", ")
	}
	if stack == "" {
		stack = role
	}
	var parts []string
	switch role {
	case "backend", "api":
		parts = append(parts, fmt.Sprintf("Own backend architecture, APIs, and data contracts (%s). Update .agent/CONTRACTS.md before breaking changes.", stack))
	case "ui-lib":
		parts = append(parts, fmt.Sprintf("Own shared UI primitives and design tokens (%s). Keep exports backward-compatible.", stack))
	case "frontend":
		parts = append(parts, fmt.Sprintf("Implement frontend views and state (%s) strictly following .agent/CONTRACTS.md.", stack))
		if hasZenitUI {
			parts = append(parts, "Strictly enforce @zenit-hosting/zenit-ui components and CSS tokens (var(--...)) only.")
		}
		if devURL != "" {
			parts = append(parts, fmt.Sprintf("Target dev server: %s.", devURL))
		}
	case "qa-browser", "qa", "e2e":
		return buildQABrowserRolePrompt(devURL)
	default:
		parts = append(parts, fmt.Sprintf("Implement and maintain the %s layer (%s) in sync with .agent/CONTRACTS.md.", role, stack))
	}
	if strings.TrimSpace(testCmd) != "" {
		parts = append(parts, fmt.Sprintf("Verify with `%s` before handoff.", strings.TrimSpace(testCmd)))
	}
	return strings.Join(parts, " ")
}

func buildQABrowserRolePrompt(devURL string) string {
	return fmt.Sprintf(
		"Verify rendered UI and interactive user flows at %s using zenit_browser_navigate, zenit_browser_dom, zenit_browser_click, zenit_browser_type, zenit_browser_console, and zenit_browser_test. Fail on any console error or broken contract.",
		devURL,
	)
}

func collectWorkspaceCommands(profile ProjectProfile, sig stackSignals) (buildCmds, testCmds []string) {
	for _, l := range profile.Layers {
		if c := strings.TrimSpace(l.BuildCommand); c != "" {
			buildCmds = append(buildCmds, c)
		}
		if c := strings.TrimSpace(l.TestCommand); c != "" {
			testCmds = append(testCmds, c)
		}
	}

	if len(buildCmds) == 0 {
		if sig.hasAngular {
			buildCmds = append(buildCmds, "npm run build")
		} else if sig.hasReact || sig.hasVue || sig.hasSvelte || sig.hasNodeBackend {
			buildCmds = append(buildCmds, "npm run build")
		}
		if sig.hasGo {
			buildCmds = append(buildCmds, "go build ./...")
		}
		if sig.hasRust {
			buildCmds = append(buildCmds, "cargo build")
		}
		if sig.hasPHP {
			buildCmds = append(buildCmds, "composer validate --strict")
		}
		if sig.hasJava {
			buildCmds = append(buildCmds, "./mvnw -B compile || ./gradlew classes")
		}
		if sig.hasCSharp {
			buildCmds = append(buildCmds, "dotnet build")
		}
	}

	if len(testCmds) == 0 {
		if sig.hasGo {
			testCmds = append(testCmds, "go test -race ./...", "go vet ./...")
		}
		if sig.hasAngular || sig.hasReact || sig.hasVue || sig.hasSvelte || sig.hasNodeBackend {
			testCmds = append(testCmds, "npm test")
		}
		if sig.hasPython {
			testCmds = append(testCmds, "pytest")
		}
		if sig.hasRust {
			testCmds = append(testCmds, "cargo test", "cargo clippy --all-targets -- -D warnings")
		}
		if sig.hasPHP {
			testCmds = append(testCmds, "vendor/bin/phpunit")
		}
		if sig.hasJava {
			testCmds = append(testCmds, "./mvnw -B test || ./gradlew test")
		}
		if sig.hasCSharp {
			testCmds = append(testCmds, "dotnet test")
		}
	}

	buildCmds = uniqueStrings(buildCmds)
	testCmds = uniqueStrings(testCmds)
	if len(buildCmds) == 0 {
		buildCmds = []string{"(configure project build command)"}
	}
	if len(testCmds) == 0 {
		testCmds = []string{"(configure project test command)"}
	}
	return buildCmds, testCmds
}

func defaultFrontendTestCmd(sig stackSignals) string {
	if sig.hasAngular {
		return "npm run build && npm test"
	}
	return "npm test"
}

func defaultBackendTestCmd(sig stackSignals) string {
	switch {
	case sig.hasGo:
		return "go test -race ./..."
	case sig.hasRust:
		return "cargo test"
	case sig.hasPython:
		return "pytest"
	case sig.hasPHP:
		return "vendor/bin/phpunit"
	case sig.hasJava:
		return "./mvnw -B test || ./gradlew test"
	case sig.hasCSharp:
		return "dotnet test"
	case sig.hasNodeBackend:
		return "npm test"
	default:
		return "npm test"
	}
}

func resolveDevServerURL(profile ProjectProfile, sig stackSignals) string {
	if u := strings.TrimSpace(profile.DevServerURL); u != "" {
		return u
	}
	for _, l := range profile.Layers {
		if u := strings.TrimSpace(l.DevServerURL); u != "" {
			return u
		}
	}
	switch {
	case sig.hasAngular:
		return "http://localhost:4200"
	case sig.hasNextJS:
		return "http://localhost:3000"
	case sig.hasReact || sig.hasVue || sig.hasSvelte:
		return "http://localhost:5173"
	default:
		return "http://localhost:3000"
	}
}

func workspaceDisplayName(profile ProjectProfile) string {
	if n := strings.TrimSpace(profile.WorkspaceName); n != "" {
		return n
	}
	if r := strings.TrimSpace(profile.RootPath); r != "" {
		base := filepath.Base(filepath.Clean(r))
		if base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	return "Workspace"
}

func projectTypeDisplay(profile ProjectProfile, sig stackSignals) string {
	if pt := strings.TrimSpace(profile.ProjectType); pt != "" {
		return pt
	}
	var parts []string
	if sig.hasZenitUI {
		parts = append(parts, "Angular + @zenit-hosting/zenit-ui")
	} else if sig.hasAngular {
		parts = append(parts, "Angular")
	}
	if sig.hasNextJS {
		parts = append(parts, "Next.js")
	} else if sig.hasReact {
		parts = append(parts, "React")
	}
	if sig.hasVue {
		parts = append(parts, "Vue")
	}
	if sig.hasSvelte {
		parts = append(parts, "Svelte")
	}
	if sig.hasGo {
		parts = append(parts, "Go")
	}
	if sig.hasNodeBackend {
		parts = append(parts, "Node/TypeScript")
	}
	if sig.hasPython {
		parts = append(parts, "Python")
	}
	if sig.hasRust {
		parts = append(parts, "Rust")
	}
	if sig.hasPHP {
		parts = append(parts, "PHP")
	}
	if sig.hasJava {
		parts = append(parts, "Java")
	}
	if sig.hasCSharp {
		parts = append(parts, "C#/.NET")
	}
	if len(parts) == 0 {
		return "Polyglot Workspace"
	}
	return strings.Join(parts, " + ")
}

func describeFrontendStack(profile ProjectProfile, sig stackSignals) string {
	var parts []string
	if sig.hasZenitUI {
		parts = append(parts, "Angular + @zenit-hosting/zenit-ui")
	} else if sig.hasAngular {
		parts = append(parts, "Angular")
	}
	if sig.hasNextJS {
		parts = append(parts, "Next.js")
	} else if sig.hasReact {
		parts = append(parts, "React")
	}
	if sig.hasVue {
		parts = append(parts, "Vue")
	}
	if sig.hasSvelte {
		parts = append(parts, "Svelte")
	}
	if len(parts) == 0 && len(profile.Frameworks) > 0 {
		return strings.Join(uniqueStrings(profile.Frameworks), ", ")
	}
	if len(parts) == 0 {
		return "Web Frontend"
	}
	return strings.Join(parts, " / ")
}

func describeBackendStack(profile ProjectProfile, sig stackSignals) string {
	var parts []string
	if sig.hasGo {
		parts = append(parts, "Go")
	}
	if sig.hasNodeBackend {
		parts = append(parts, "Node/TypeScript")
	}
	if sig.hasPython {
		parts = append(parts, "Python")
	}
	if sig.hasRust {
		parts = append(parts, "Rust")
	}
	if sig.hasPHP {
		parts = append(parts, "PHP")
	}
	if sig.hasJava {
		parts = append(parts, "Java")
	}
	if sig.hasCSharp {
		parts = append(parts, "C#/.NET")
	}
	if len(sig.databases) > 0 {
		parts = append(parts, strings.Join(sig.databases, "/"))
	}
	if len(parts) == 0 && len(profile.Languages) > 0 {
		return strings.Join(uniqueStrings(profile.Languages), ", ")
	}
	if len(parts) == 0 {
		return "Backend API"
	}
	return strings.Join(parts, " + ")
}

func sanitizeLayerID(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	var sb strings.Builder
	prevDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevDash = false
		} else if !prevDash && sb.Len() > 0 {
			sb.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(sb.String(), "-")
}

func humanizeRoleName(role, fallback string) string {
	switch role {
	case "backend":
		return "Backend"
	case "frontend":
		return "Frontend"
	case "ui-lib":
		return "UI Library"
	case "daemon":
		return "Daemon"
	case "worker":
		return "Worker"
	case "infra":
		return "Infrastructure"
	case "qa-browser":
		return "Browser QA & E2E"
	default:
		return fallback
	}
}

func fallbackDash(s string) string {
	if t := strings.TrimSpace(s); t != "" {
		return t
	}
	return "—"
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), target) {
			return true
		}
	}
	return false
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zenit-scaffolder-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
