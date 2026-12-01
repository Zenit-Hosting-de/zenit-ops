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

func isPlannerRole(role string) bool {
	switch role {
	case "backend", "ui-lib", "architect", "api", "infra", "qa-browser", "qa", "e2e":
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
