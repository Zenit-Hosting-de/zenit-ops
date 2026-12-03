package pipeline

import (
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	// ModelAntigravityNeon is the planner/architecture Antigravity model.
	ModelAntigravityNeon = "gemini-4-neon"
	// ModelAntigravityNeonXHigh is the deep-debugging xhigh effort Antigravity Neon model slug.
	ModelAntigravityNeonXHigh = "gemini-4-neon-xhigh"
	// ModelAntigravityHydrogen is the fast, ~4x quota-efficient execution Antigravity model.
	ModelAntigravityHydrogen = "gemini-4-hydrogen"
)

// ResolveExecutionModel determines the optimal (model, effort, reason) for a layer execution
// based on explicit layer configuration, retry escalation, provider capabilities, and layer role.
func ResolveExecutionModel(layer config.LayerConfig, providerID string, retryCount int) (model, effort, reason string) {
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	role := strings.ToLower(strings.TrimSpace(layer.Role))
	explicitModel := strings.TrimSpace(layer.Model)
	explicitEffort := strings.ToLower(strings.TrimSpace(layer.Effort))
	retryModel := strings.TrimSpace(layer.RetryModel)

	// 1. Retry escalation (retryCount > 0)
	if retryCount > 0 {
		if retryModel != "" {
			eff := explicitEffort
			if modelEncodesEffort(retryModel) {
				eff = ""
			} else if eff == "low" || eff == "medium" {
				eff = "high"
			} else if eff == "" && providerID == "antigravity" {
				eff = "high"
			}
			return retryModel, eff, "Retry-Eskalation auf konfiguriertes Retry-Modell (" + retryModel + ")"
		}

		if providerID == "antigravity" {
			// Escalate Hydrogen base model or execution-oriented roles to Neon (high).
			if IsHydrogenModel(explicitModel) || (explicitModel == "" && isExecutionRole(role)) {
				return ModelAntigravityNeon, "high", "Auto-Eskalation: Hydrogen -> Gemini 4 Neon nach Retry"
			}
			// Escalate Neon base model or planner/default Antigravity roles to Neon xhigh.
			if IsNeonModel(explicitModel) || explicitModel == "" {
				return ModelAntigravityNeonXHigh, "", "Auto-Eskalation: Gemini 4 Neon (xhigh) für tiefes Retry-Debugging"
			}
		}
	}

	// 2. Explicit model configured
	if explicitModel != "" {
		eff := explicitEffort
		if eff == "" && providerID == "antigravity" && isBaseAntigravityModel(explicitModel) {
			eff = "high"
		}
		return explicitModel, eff, "Explizite Layer-Konfiguration"
	}

	// 3. Automatic Antigravity Neon + Hydrogen Smart Routing
	if providerID == "antigravity" {
		if isPlannerRole(role) {
			eff := explicitEffort
			if eff == "" {
				eff = "high"
			}
			return ModelAntigravityNeon, eff, "Antigravity Smart Routing: Neon (Planner/Architektur) für Rolle " + role
		}
		if isExecutionRole(role) {
			eff := explicitEffort
			if eff == "" {
				eff = "high"
			}
			return ModelAntigravityHydrogen, eff, "Antigravity Smart Routing: Hydrogen (~4x Quota-effizient) für Rolle " + role
		}
		eff := explicitEffort
		if eff == "" {
			eff = "medium"
		}
		return ModelAntigravityNeon, eff, "Antigravity Standard-Routing (Neon)"
	}

	// 4. Other providers: let the provider CLI choose its default model
	return "", explicitEffort, ""
}

// ResolveExecutionModelWithSpec combines layer configuration with a declarative SubagentSpec
// to perform provider-agnostic tier routing and retry escalation across Antigravity,
// Claude Code, Codex, and Gemini CLI.
func ResolveExecutionModelWithSpec(layer config.LayerConfig, spec *config.SubagentSpec, providerID string, retryCount int) (model, effort, reason string) {
	// If layer explicitly specifies model or retryModel, or provider is antigravity without spec override, reuse core resolver.
	effectiveLayer := layer
	effectiveRetry := retryCount
	if spec != nil {
		if strings.TrimSpace(effectiveLayer.Model) == "" && strings.TrimSpace(spec.Model) != "" {
			effectiveLayer.Model = spec.Model
		}
		if strings.TrimSpace(effectiveLayer.Effort) == "" && strings.TrimSpace(spec.Effort) != "" {
			effectiveLayer.Effort = spec.Effort
		}
		if spec.HasFrontmatter && !spec.EscalateOnRetry {
			effectiveRetry = 0
		}
	}

	m, eff, rsn := ResolveExecutionModel(effectiveLayer, providerID, effectiveRetry)
	if m != "" || spec == nil || strings.TrimSpace(spec.Tier) == "" {
		return m, eff, rsn
	}

	// Provider-agnostic tier routing driven by SubagentSpec.Tier
	tm, te, tr := ResolveTierModel(providerID, spec.Tier, effectiveRetry)
	if eff != "" {
		te = eff
	}
	if tm != "" || te != "" {
		return tm, te, tr
	}
	return m, eff, rsn
}

// ResolveTierModel maps a capability tier (orchestrator, planner, builder, fast, reviewer, verifier)
// and retry count to the optimal model/effort for any supported CLI provider.
func ResolveTierModel(providerID, tier string, retryCount int) (model, effort, reason string) {
	p := strings.ToLower(strings.TrimSpace(providerID))
	t := strings.ToLower(strings.TrimSpace(tier))

	switch p {
	case "antigravity":
		if retryCount > 0 {
			if t == config.TierBuilder || t == config.TierFast {
				return ModelAntigravityNeon, "high", "Tier-Eskalation (Antigravity): Hydrogen -> Neon nach Retry"
			}
			return ModelAntigravityNeonXHigh, "", "Tier-Eskalation (Antigravity): Neon xhigh nach Retry"
		}
		switch t {
		case config.TierOrchestrator, config.TierPlanner:
			return ModelAntigravityNeon, "high", "Smart Tier-Routing (Antigravity): Neon für Tier " + t
		case config.TierReviewer, config.TierVerifier:
			return ModelAntigravityNeon, "medium", "Smart Tier-Routing (Antigravity): Neon (medium) für Tier " + t
		default:
			return ModelAntigravityHydrogen, "high", "Smart Tier-Routing (Antigravity): Hydrogen für Tier " + t
		}

	case "claude-code":
		if retryCount > 0 {
			return "claude-opus-4-6", "high", "Tier-Eskalation (Claude Code): Opus 4.6 nach Retry"
		}
		switch t {
		case config.TierOrchestrator, config.TierPlanner:
			return "claude-opus-4-6", "high", "Smart Tier-Routing (Claude Code): Opus 4.6 für Tier " + t
		case config.TierFast:
			return "claude-haiku-4-5", "medium", "Smart Tier-Routing (Claude Code): Haiku 4.5 für Tier " + t
		default:
			return "claude-sonnet-4-6", "high", "Smart Tier-Routing (Claude Code): Sonnet 4.6 für Tier " + t
		}

	case "codex":
		if retryCount > 0 {
			return "gpt-5.4", "xhigh", "Tier-Eskalation (Codex): gpt-5.4 (xhigh) nach Retry"
		}
		switch t {
		case config.TierOrchestrator, config.TierPlanner:
			return "gpt-5.4", "high", "Smart Tier-Routing (Codex): gpt-5.4 (high) für Tier " + t
		default:
			return "gpt-5.4", "medium", "Smart Tier-Routing (Codex): gpt-5.4 (medium) für Tier " + t
		}

	case "gemini-cli":
		if retryCount > 0 {
			return "gemini-2.5-pro", "", "Tier-Eskalation (Gemini CLI): 2.5 Pro nach Retry"
		}
		switch t {
		case config.TierOrchestrator, config.TierPlanner, config.TierReviewer, config.TierVerifier:
			return "gemini-2.5-pro", "", "Smart Tier-Routing (Gemini CLI): 2.5 Pro für Tier " + t
		default:
			return "gemini-2.5-flash", "", "Smart Tier-Routing (Gemini CLI): 2.5 Flash für Tier " + t
		}

	default:
		return "", "", ""
	}
}

// IsHydrogenModel reports whether the given model identifier refers to an Antigravity Hydrogen model.
func IsHydrogenModel(model string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "hydrogen")
}

// IsNeonModel reports whether the given model identifier refers to an Antigravity Neon model.
func IsNeonModel(model string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "neon")
}

// AntigravityPresetLayers returns a ready-to-use 4-layer Zenit-Hosting workspace configuration
// combining Antigravity Neon (for contract/architecture layers) with Hydrogen (for fast execution layers)
// and automatic retry escalation targets.
func AntigravityPresetLayers(backendPath, frontendPath, uiPath, daemonPath string) []config.LayerConfig {
	return []config.LayerConfig{
		{
			ID:          "backend",
			Name:        "Backend",
			Role:        "backend",
			Path:        strings.TrimSpace(backendPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityNeon,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeonXHigh,
			UseWorktree: true,
			Triggers:    []string{"frontend", "daemon"},
			CanRequest:  []string{},
			MaxHops:     2,
		},
		{
			ID:          "ui-lib",
			Name:        "UI Library",
			Role:        "ui-lib",
			Path:        strings.TrimSpace(uiPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityNeon,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeonXHigh,
			UseWorktree: true,
			Triggers:    []string{"frontend"},
			CanRequest:  []string{},
			MaxHops:     2,
		},
		{
			ID:          "frontend",
			Name:        "Frontend",
			Role:        "frontend",
			Path:        strings.TrimSpace(frontendPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityHydrogen,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeon,
			UseWorktree: true,
			Triggers:    []string{},
			CanRequest:  []string{"backend", "ui-lib"},
			MaxHops:     2,
		},
		{
			ID:          "daemon",
			Name:        "Daemon",
			Role:        "daemon",
			Path:        strings.TrimSpace(daemonPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityHydrogen,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeon,
			UseWorktree: true,
			Triggers:    []string{},
			CanRequest:  []string{"backend"},
			MaxHops:     2,
		},
	}
}

// SteuererHubPresetLayers returns a strict Hub-and-Spoke 5-layer Zenit-Hosting configuration:
// - steuerer (read-only Hub Orchestrator) distributes tasks to backend, frontend, daemon (zenitd), and zenit-ui.
// - None of the 4 repositories communicate directly with each other (all cross-repo coordination routes through steuerer),
//   with the sole explicit exception that frontend may directly request zenit-ui.
func SteuererHubPresetLayers(hubPath, backendPath, frontendPath, uiPath, daemonPath string) []config.LayerConfig {
	return []config.LayerConfig{
		{
			ID:           "steuerer",
			Name:         "Zenit Steuerer (Hub)",
			Role:         "orchestrator",
			AgentProfile: "architect",
			Access:       config.AccessReadOnly,
			RolePrompt:   "Du bist der zentrale Zenit Steuerer (Hub-Orchestrator). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle 4 Repos (backend, frontend, daemon/zenitd, zenit-ui) und verteilst fokussierte Teilaufträge. Die 4 Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme: frontend ↔ zenit-ui) — jede andere Cross-Repo-Abstimmung läuft ausschließlich über dich.",
			Path:         strings.TrimSpace(hubPath),
			Provider:     "antigravity",
			Model:        ModelAntigravityNeon,
			Effort:       "high",
			RetryModel:   ModelAntigravityNeonXHigh,
			UseWorktree:  false,
			Triggers:     []string{"backend", "frontend", "daemon", "zenit-ui"},
			CanRequest:   []string{"backend", "frontend", "daemon", "zenit-ui"},
			MaxHops:      6,
		},
		{
			ID:          "backend",
			Name:        "Zenit Backend",
			Role:        "backend",
			RolePrompt:  "Du bist der isolierte Backend-Agent für Zenit-Hosting. Arbeite ausschließlich im Backend-Repository, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit frontend, daemon oder zenit-ui — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.",
			Path:        strings.TrimSpace(backendPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityNeon,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeonXHigh,
			UseWorktree: true,
			Triggers:    []string{},
			CanRequest:  []string{"steuerer"},
			MaxHops:     6,
		},
		{
			ID:          "frontend",
			Name:        "Zenit Frontend",
			Role:        "frontend",
			RolePrompt:  "Du bist der Angular-Frontend-Agent für Zenit-Hosting. Arbeite isoliert im Frontend-Repo mit @zenit-hosting/zenit-ui Tokens. Einzige erlaubte direkte Repo-Kommunikation ist zenit-ui (TARGET_LAYER: zenit-ui); für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Steuerer (TARGET_LAYER: steuerer).",
			Path:        strings.TrimSpace(frontendPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityHydrogen,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeon,
			UseWorktree: true,
			Triggers:    []string{},
			CanRequest:  []string{"zenit-ui", "steuerer"},
			MaxHops:     6,
		},
		{
			ID:          "daemon",
			Name:        "Zenit Daemon (zenitd)",
			Role:        "daemon",
			RolePrompt:  "Du bist der isolierte Node-Daemon-Agent (zenitd) für Zenit-Hosting. Arbeite ausschließlich im Daemon-Repo und halte Host-/Container-Protokolle & Tests sauber. Kommuniziere NIEMALS direkt mit backend, frontend oder zenit-ui — melde Rückfragen oder API-Änderungsbedarf ausschließlich an TARGET_LAYER: steuerer.",
			Path:        strings.TrimSpace(daemonPath),
			Provider:    "antigravity",
			Model:       ModelAntigravityHydrogen,
			Effort:      "high",
			RetryModel:  ModelAntigravityNeon,
			UseWorktree: true,
			Triggers:    []string{},
			CanRequest:  []string{"steuerer"},
			MaxHops:     6,
		},
		{
			ID:              "zenit-ui",
			Name:            "zenit-ui",
			Role:            "ui-lib",
			RolePrompt:      "Du bist der Maintainer von zenit-ui. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben, Gradients oder CSS-Overrides) und baue die Library grün. Kommuniziere nicht direkt mit backend oder daemon — nutze bei Rückfragen TARGET_LAYER: steuerer.",
			Path:            strings.TrimSpace(uiPath),
			Provider:        "antigravity",
			Model:           ModelAntigravityNeon,
			Effort:          "high",
			RetryModel:      ModelAntigravityNeonXHigh,
			UseWorktree:     true,
			Triggers:        []string{},
			CanRequest:      []string{"steuerer"},
			RequireApproval: true,
			MaxHops:         6,
		},
	}
}

func isOrchestratorRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func isReadOnlyOrchestrator(role, access string) bool {
	if !isOrchestratorRole(role) {
		return false
	}
	acc := strings.ToLower(strings.TrimSpace(access))
	return acc == "" || acc == config.AccessReadOnly
}

func isPlannerRole(role string) bool {
	switch role {
	case "orchestrator", "master", "controller", "hub", "backend", "ui-lib", "architect", "api", "infra", "qa-browser", "qa", "e2e":
		return true
	default:
		return false
	}
}

func isExecutionRole(role string) bool {
	switch role {
	case "frontend", "daemon", "worker", "service", "cli", "docs", "tests":
		return true
	default:
		return false
	}
}

func isBaseAntigravityModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == ModelAntigravityNeon || m == ModelAntigravityHydrogen
}

func modelEncodesEffort(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasSuffix(m, "-xhigh") ||
		strings.HasSuffix(m, "-high") ||
		strings.HasSuffix(m, "-medium") ||
		strings.HasSuffix(m, "-low")
}
