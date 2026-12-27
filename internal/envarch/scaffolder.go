package envarch

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

// stackSignals captures normalized technology flags extracted from a ProjectProfile.
type stackSignals struct {
	hasAngular     bool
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

	if sig.hasAngular {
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
				RolePrompt:   buildLayerRolePrompt(role, lp.PrimaryStack, lp.Frameworks, lp.TestCommand, devURL),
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
			RolePrompt:   buildLayerRolePrompt("backend", backendStack, profile.Frameworks, backendTest, devURL),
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
			RolePrompt:   buildLayerRolePrompt("frontend", frontendStack, profile.Frameworks, frontendTest, devURL),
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
