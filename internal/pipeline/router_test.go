package pipeline

import (
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestResolveExecutionModel_AntigravitySmartRouting(t *testing.T) {
	tests := []struct {
		name           string
		layer          config.LayerConfig
		providerID     string
		wantModel      string
		wantEffort     string
		wantReasonPart string
	}{
		{
			name:           "backend routes to neon high",
			layer:          config.LayerConfig{Role: "backend"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Neon (Planner/Architektur) für Rolle backend",
		},
		{
			name:           "ui-lib routes to neon high",
			layer:          config.LayerConfig{Role: "ui-lib"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Neon (Planner/Architektur) für Rolle ui-lib",
		},
		{
			name:           "architect routes to neon high",
			layer:          config.LayerConfig{Role: "architect"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Neon (Planner/Architektur) für Rolle architect",
		},
		{
			name:           "api routes to neon high",
			layer:          config.LayerConfig{Role: "api"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Neon (Planner/Architektur) für Rolle api",
		},
		{
			name:           "infra routes to neon high",
			layer:          config.LayerConfig{Role: "infra"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Neon (Planner/Architektur) für Rolle infra",
		},
		{
			name:           "frontend routes to hydrogen high",
			layer:          config.LayerConfig{Role: "frontend"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle frontend",
		},
		{
			name:           "daemon routes to hydrogen high",
			layer:          config.LayerConfig{Role: "daemon"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle daemon",
		},
		{
			name:           "worker routes to hydrogen high",
			layer:          config.LayerConfig{Role: "worker"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle worker",
		},
		{
			name:           "service routes to hydrogen high",
			layer:          config.LayerConfig{Role: "service"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle service",
		},
		{
			name:           "cli routes to hydrogen high",
			layer:          config.LayerConfig{Role: "cli"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle cli",
		},
		{
			name:           "docs routes to hydrogen high",
			layer:          config.LayerConfig{Role: "docs"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle docs",
		},
		{
			name:           "tests routes to hydrogen high",
			layer:          config.LayerConfig{Role: "tests"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen (~4x Quota-effizient) für Rolle tests",
		},
		{
			name:           "empty role falls back to neon medium",
			layer:          config.LayerConfig{Role: ""},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "medium",
			wantReasonPart: "Antigravity Standard-Routing (Neon)",
		},
		{
			name:           "unknown role falls back to neon medium",
			layer:          config.LayerConfig{Role: "analytics"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "medium",
			wantReasonPart: "Antigravity Standard-Routing (Neon)",
		},
		{
			name:           "explicit effort respected with role routing",
			layer:          config.LayerConfig{Role: "frontend", Effort: "medium"},
			providerID:     "antigravity",
			wantModel:      ModelAntigravityHydrogen,
			wantEffort:     "medium",
			wantReasonPart: "Hydrogen",
		},
		{
			name:           "case and whitespace normalization",
			layer:          config.LayerConfig{Role: "  BACKEND  ", Effort: "  LOW  "},
			providerID:     "  AntiGravity  ",
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "low",
			wantReasonPart: "backend",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotModel, gotEffort, gotReason := ResolveExecutionModel(tc.layer, tc.providerID, 0)
			if gotModel != tc.wantModel {
				t.Errorf("model = %q, want %q", gotModel, tc.wantModel)
			}
			if gotEffort != tc.wantEffort {
				t.Errorf("effort = %q, want %q", gotEffort, tc.wantEffort)
			}
			if !strings.Contains(gotReason, tc.wantReasonPart) {
				t.Errorf("reason = %q, want substring %q", gotReason, tc.wantReasonPart)
			}
		})
	}
}

func TestResolveExecutionModel_ExplicitConfig(t *testing.T) {
	tests := []struct {
		name       string
		layer      config.LayerConfig
		providerID string
		wantModel  string
		wantEffort string
		wantReason string
	}{
		{
			name:       "antigravity explicit neon defaults effort to high",
			layer:      config.LayerConfig{Role: "frontend", Model: "gemini-4-neon"},
			providerID: "antigravity",
			wantModel:  "gemini-4-neon",
			wantEffort: "high",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "antigravity explicit hydrogen defaults effort to high",
			layer:      config.LayerConfig{Role: "backend", Model: "gemini-4-hydrogen"},
			providerID: "antigravity",
			wantModel:  "gemini-4-hydrogen",
			wantEffort: "high",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "antigravity explicit hydrogen keeps explicit effort",
			layer:      config.LayerConfig{Role: "frontend", Model: "gemini-4-hydrogen", Effort: "low"},
			providerID: "antigravity",
			wantModel:  "gemini-4-hydrogen",
			wantEffort: "low",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "antigravity explicit xhigh slug keeps empty effort",
			layer:      config.LayerConfig{Role: "backend", Model: "gemini-4-neon-xhigh"},
			providerID: "antigravity",
			wantModel:  "gemini-4-neon-xhigh",
			wantEffort: "",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "claude-code explicit model preserved",
			layer:      config.LayerConfig{Role: "backend", Model: "claude-sonnet-4-5"},
			providerID: "claude-code",
			wantModel:  "claude-sonnet-4-5",
			wantEffort: "",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "codex explicit model and effort preserved",
			layer:      config.LayerConfig{Role: "worker", Model: "o3", Effort: "high"},
			providerID: "codex",
			wantModel:  "o3",
			wantEffort: "high",
			wantReason: "Explizite Layer-Konfiguration",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotModel, gotEffort, gotReason := ResolveExecutionModel(tc.layer, tc.providerID, 0)
			if gotModel != tc.wantModel || gotEffort != tc.wantEffort || gotReason != tc.wantReason {
				t.Errorf("got (%q, %q, %q), want (%q, %q, %q)",
					gotModel, gotEffort, gotReason, tc.wantModel, tc.wantEffort, tc.wantReason)
			}
		})
	}
}

func TestResolveExecutionModel_RetryEscalation(t *testing.T) {
	tests := []struct {
		name           string
		layer          config.LayerConfig
		providerID     string
		retryCount     int
		wantModel      string
		wantEffort     string
		wantReasonPart string
	}{
		{
			name:           "configured retryModel on antigravity defaults effort to high",
			layer:          config.LayerConfig{Role: "frontend", Model: "gemini-4-hydrogen", RetryModel: "gemini-4-neon"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      "gemini-4-neon",
			wantEffort:     "high",
			wantReasonPart: "Retry-Eskalation auf konfiguriertes Retry-Modell (gemini-4-neon)",
		},
		{
			name:           "configured retryModel bumps low effort to high",
			layer:          config.LayerConfig{Role: "frontend", Effort: "low", RetryModel: "gemini-4-carbon"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      "gemini-4-carbon",
			wantEffort:     "high",
			wantReasonPart: "gemini-4-carbon",
		},
		{
			name:           "configured retryModel with xhigh slug clears effort",
			layer:          config.LayerConfig{Role: "backend", Effort: "medium", RetryModel: "gemini-4-neon-xhigh"},
			providerID:     "antigravity",
			retryCount:     2,
			wantModel:      "gemini-4-neon-xhigh",
			wantEffort:     "",
			wantReasonPart: "gemini-4-neon-xhigh",
		},
		{
			name:           "configured retryModel on claude-code",
			layer:          config.LayerConfig{Role: "backend", Model: "claude-sonnet-4-5", RetryModel: "claude-opus-4-1"},
			providerID:     "claude-code",
			retryCount:     1,
			wantModel:      "claude-opus-4-1",
			wantEffort:     "",
			wantReasonPart: "claude-opus-4-1",
		},
		{
			name:           "auto escalate explicit hydrogen to neon high",
			layer:          config.LayerConfig{Role: "backend", Model: "gemini-4-hydrogen"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen -> Gemini 4 Neon",
		},
		{
			name:           "auto escalate execution role frontend to neon high",
			layer:          config.LayerConfig{Role: "frontend"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen -> Gemini 4 Neon",
		},
		{
			name:           "auto escalate execution role daemon to neon high",
			layer:          config.LayerConfig{Role: "daemon"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeon,
			wantEffort:     "high",
			wantReasonPart: "Hydrogen -> Gemini 4 Neon",
		},
		{
			name:           "auto escalate explicit neon to neon-xhigh",
			layer:          config.LayerConfig{Role: "frontend", Model: "gemini-4-neon"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeonXHigh,
			wantEffort:     "",
			wantReasonPart: "Gemini 4 Neon (xhigh)",
		},
		{
			name:           "auto escalate planner role backend to neon-xhigh",
			layer:          config.LayerConfig{Role: "backend"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeonXHigh,
			wantEffort:     "",
			wantReasonPart: "Gemini 4 Neon (xhigh)",
		},
		{
			name:           "auto escalate planner role ui-lib to neon-xhigh",
			layer:          config.LayerConfig{Role: "ui-lib"},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeonXHigh,
			wantEffort:     "",
			wantReasonPart: "Gemini 4 Neon (xhigh)",
		},
		{
			name:           "auto escalate unknown role fallback from neon to neon-xhigh",
			layer:          config.LayerConfig{Role: ""},
			providerID:     "antigravity",
			retryCount:     1,
			wantModel:      ModelAntigravityNeonXHigh,
			wantEffort:     "",
			wantReasonPart: "Gemini 4 Neon (xhigh)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotModel, gotEffort, gotReason := ResolveExecutionModel(tc.layer, tc.providerID, tc.retryCount)
			if gotModel != tc.wantModel {
				t.Errorf("model = %q, want %q", gotModel, tc.wantModel)
			}
			if gotEffort != tc.wantEffort {
				t.Errorf("effort = %q, want %q", gotEffort, tc.wantEffort)
			}
			if !strings.Contains(gotReason, tc.wantReasonPart) {
				t.Errorf("reason = %q, want substring %q", gotReason, tc.wantReasonPart)
			}
		})
	}
}

func TestResolveExecutionModel_OtherProviders(t *testing.T) {
	tests := []struct {
		name       string
		layer      config.LayerConfig
		providerID string
		retryCount int
		wantModel  string
		wantEffort string
		wantReason string
	}{
		{
			name:       "claude-code default returns empty model and reason",
			layer:      config.LayerConfig{Role: "backend"},
			providerID: "claude-code",
			retryCount: 0,
			wantModel:  "",
			wantEffort: "",
			wantReason: "",
		},
		{
			name:       "codex default preserves explicit effort",
			layer:      config.LayerConfig{Role: "frontend", Effort: "high"},
			providerID: "codex",
			retryCount: 0,
			wantModel:  "",
			wantEffort: "high",
			wantReason: "",
		},
		{
			name:       "claude-code retry without retryModel keeps explicit model",
			layer:      config.LayerConfig{Role: "backend", Model: "claude-sonnet-4-5"},
			providerID: "claude-code",
			retryCount: 1,
			wantModel:  "claude-sonnet-4-5",
			wantEffort: "",
			wantReason: "Explizite Layer-Konfiguration",
		},
		{
			name:       "codex retry without explicit or retryModel stays empty",
			layer:      config.LayerConfig{Role: "daemon"},
			providerID: "codex",
			retryCount: 2,
			wantModel:  "",
			wantEffort: "",
			wantReason: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotModel, gotEffort, gotReason := ResolveExecutionModel(tc.layer, tc.providerID, tc.retryCount)
			if gotModel != tc.wantModel || gotEffort != tc.wantEffort || gotReason != tc.wantReason {
				t.Errorf("got (%q, %q, %q), want (%q, %q, %q)",
					gotModel, gotEffort, gotReason, tc.wantModel, tc.wantEffort, tc.wantReason)
			}
		})
	}
}

func TestModelHelpersAndPresets(t *testing.T) {
	if !IsHydrogenModel("gemini-4-hydrogen") || !IsHydrogenModel("  Gemini-4-Hydrogen-High ") {
		t.Errorf("expected IsHydrogenModel to match hydrogen models")
	}
	if IsHydrogenModel("gemini-4-neon") || IsHydrogenModel("") {
		t.Errorf("expected IsHydrogenModel to reject non-hydrogen models")
	}

	if !IsNeonModel("gemini-4-neon") || !IsNeonModel("gemini-4-neon-xhigh") {
		t.Errorf("expected IsNeonModel to match neon models")
	}
	if IsNeonModel("gemini-4-hydrogen") || IsNeonModel("claude-sonnet-4-5") {
		t.Errorf("expected IsNeonModel to reject non-neon models")
	}

	layers := AntigravityPresetLayers("/repos/backend", "/repos/frontend", "/repos/zenit-ui", "/repos/daemon")
	if len(layers) != 4 {
		t.Fatalf("expected 4 preset layers, got %d", len(layers))
	}

	wantFirst := map[string]string{
		"backend":  ModelAntigravityNeon,
		"ui-lib":   ModelAntigravityNeon,
		"frontend": ModelAntigravityHydrogen,
		"daemon":   ModelAntigravityHydrogen,
	}
	wantRetry := map[string]string{
		"backend":  ModelAntigravityNeonXHigh,
		"ui-lib":   ModelAntigravityNeonXHigh,
		"frontend": ModelAntigravityNeon,
		"daemon":   ModelAntigravityNeon,
	}

	for _, l := range layers {
		m0, _, _ := ResolveExecutionModel(l, l.Provider, 0)
		if m0 != wantFirst[l.ID] {
			t.Errorf("layer %s attempt 0 model = %q, want %q", l.ID, m0, wantFirst[l.ID])
		}
		m1, _, _ := ResolveExecutionModel(l, l.Provider, 1)
		if m1 != wantRetry[l.ID] {
			t.Errorf("layer %s retry model = %q, want %q", l.ID, m1, wantRetry[l.ID])
		}
	}
}
