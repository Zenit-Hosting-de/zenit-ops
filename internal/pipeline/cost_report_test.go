package pipeline

import (
	"encoding/json"
	"testing"
)

func TestSummarizeRunModels_NilAndEmpty(t *testing.T) {
	nilSummary := SummarizeRunModels(nil)
	if nilSummary.RunID != "" || nilSummary.TotalLayers != 0 || nilSummary.EstimatedQuotaSavedPct != 0 {
		t.Fatalf("unexpected nil run summary: %+v", nilSummary)
	}
	if nilSummary.Layers == nil || len(nilSummary.Layers) != 0 {
		t.Fatalf("expected non-nil empty Layers slice for nil run")
	}

	emptySummary := SummarizeRunModels(&PipelineRun{
		ID:     "run-empty",
		Layers: map[string]*LayerExecution{},
	})
	if emptySummary.RunID != "run-empty" || emptySummary.TotalLayers != 0 || emptySummary.EstimatedQuotaSavedPct != 0 {
		t.Fatalf("unexpected empty run summary: %+v", emptySummary)
	}
	if emptySummary.Layers == nil || len(emptySummary.Layers) != 0 {
		t.Fatalf("expected non-nil empty Layers slice for empty run")
	}
}

func TestSummarizeRunModels_MixedZenitFourAgentRun(t *testing.T) {
	t.Run("3 of 4 layers on Hydrogen saves 56.3%", func(t *testing.T) {
		run := &PipelineRun{
			ID:         "run-zenit-3h",
			LayerOrder: []string{"backend", "frontend", "daemon", "worker"},
			Layers: map[string]*LayerExecution{
				"backend": {
					LayerID:       "backend",
					LayerName:     "Backend API",
					Role:          "backend",
					Provider:      "antigravity",
					Model:         ModelAntigravityNeon,
					Effort:        "high",
					RoutingReason: "Antigravity Smart Routing: Neon (Planner/Architektur) für Rolle backend",
					RuntimeSec:    42.5,
				},
				"frontend": {
					LayerID:       "frontend",
					LayerName:     "Frontend App",
					Role:          "frontend",
					Provider:      "antigravity",
					Model:         ModelAntigravityHydrogen,
					Effort:        "high",
					RoutingReason: "Antigravity Smart Routing: Hydrogen (~4x Quota-effizient) für Rolle frontend",
					RuntimeSec:    18.2,
				},
				"daemon": {
					LayerID:    "daemon",
					LayerName:  "Provisioning Daemon",
					Role:       "daemon",
					Provider:   "antigravity",
					Model:      ModelAntigravityHydrogen,
					Effort:     "high",
					RuntimeSec: 15.0,
				},
				"worker": {
					LayerID:    "worker",
					LayerName:  "Billing Worker",
					Role:       "worker",
					Provider:   "antigravity",
					Model:      ModelAntigravityHydrogen,
					Effort:     "high",
					RuntimeSec: 11.8,
				},
			},
		}

		got := SummarizeRunModels(run)
		if got.RunID != "run-zenit-3h" {
			t.Errorf("RunID = %q, want run-zenit-3h", got.RunID)
		}
		if got.TotalLayers != 4 || got.HydrogenLayers != 3 || got.NeonLayers != 1 || got.OtherLayers != 0 {
			t.Errorf("counts = total:%d h:%d n:%d o:%d, want 4/3/1/0",
				got.TotalLayers, got.HydrogenLayers, got.NeonLayers, got.OtherLayers)
		}
		// (4.0 - (1.0 + 3*0.25)) / 4.0 * 100 = 56.25 -> rounded to 1 decimal = 56.3
		if got.EstimatedQuotaSavedPct != 56.3 {
			t.Errorf("EstimatedQuotaSavedPct = %.1f, want 56.3", got.EstimatedQuotaSavedPct)
		}
		if len(got.Layers) != 4 || got.Layers[0].LayerID != "backend" || got.Layers[1].LayerID != "frontend" {
			t.Errorf("expected LayerOrder preserved, got %+v", got.Layers)
		}
		if got.Layers[0].QuotaWeight != 1.0 || got.Layers[1].QuotaWeight != 0.25 {
			t.Errorf("unexpected quota weights: backend=%.2f frontend=%.2f",
				got.Layers[0].QuotaWeight, got.Layers[1].QuotaWeight)
		}
	})

	t.Run("2 of 4 layers on Hydrogen saves 37.5%", func(t *testing.T) {
		run := &PipelineRun{
			ID:         "run-zenit-2h",
			LayerOrder: []string{"backend", "ui-lib", "frontend", "daemon"},
			Layers: map[string]*LayerExecution{
				"backend": {
					LayerID:  "backend",
					Provider: "antigravity",
					Model:    ModelAntigravityNeon,
					Effort:   "high",
				},
				"ui-lib": {
					LayerID:  "ui-lib",
					Provider: "antigravity",
					Model:    ModelAntigravityNeon,
					Effort:   "high",
				},
				"frontend": {
					LayerID:  "frontend",
					Provider: "antigravity",
					Model:    ModelAntigravityHydrogen,
					Effort:   "high",
				},
				"daemon": {
					LayerID:  "daemon",
					Provider: "antigravity",
					Model:    ModelAntigravityHydrogen,
					Effort:   "high",
				},
			},
		}

		got := SummarizeRunModels(run)
		if got.TotalLayers != 4 || got.HydrogenLayers != 2 || got.NeonLayers != 2 || got.OtherLayers != 0 {
			t.Errorf("counts = total:%d h:%d n:%d o:%d, want 4/2/2/0",
				got.TotalLayers, got.HydrogenLayers, got.NeonLayers, got.OtherLayers)
		}
		// (4.0 - (2*1.0 + 2*0.25)) / 4.0 * 100 = 37.5
		if got.EstimatedQuotaSavedPct != 37.5 {
			t.Errorf("EstimatedQuotaSavedPct = %.1f, want 37.5", got.EstimatedQuotaSavedPct)
		}
	})
}

func TestSummarizeRunModels_PureNeonAndEscalatedClamping(t *testing.T) {
	pureNeon := &PipelineRun{
		ID:         "run-neon",
		LayerOrder: []string{"backend", "ui-lib"},
		Layers: map[string]*LayerExecution{
			"backend": {LayerID: "backend", Provider: "antigravity", Model: ModelAntigravityNeon},
			"ui-lib":  {LayerID: "ui-lib", Provider: "antigravity", Model: ModelAntigravityNeon},
		},
	}
	gotNeon := SummarizeRunModels(pureNeon)
	if gotNeon.EstimatedQuotaSavedPct != 0 {
		t.Errorf("pure Neon EstimatedQuotaSavedPct = %.1f, want 0", gotNeon.EstimatedQuotaSavedPct)
	}
	if gotNeon.NeonLayers != 2 || gotNeon.HydrogenLayers != 0 {
		t.Errorf("pure Neon counts = n:%d h:%d, want 2/0", gotNeon.NeonLayers, gotNeon.HydrogenLayers)
	}

	// Escalated run with neon-xhigh and carbon must clamp negative savings cleanly to 0.
	escalated := &PipelineRun{
		ID:         "run-xhigh",
		LayerOrder: []string{"backend", "infra"},
		Layers: map[string]*LayerExecution{
			"backend": {LayerID: "backend", Provider: "antigravity", Model: ModelAntigravityNeonXHigh, RetryCount: 1},
			"infra":   {LayerID: "infra", Provider: "antigravity", Model: "gemini-4-carbon", RetryCount: 2},
		},
	}
	gotEsc := SummarizeRunModels(escalated)
	if gotEsc.EstimatedQuotaSavedPct != 0 {
		t.Errorf("escalated EstimatedQuotaSavedPct = %.1f, want 0 (clamped)", gotEsc.EstimatedQuotaSavedPct)
	}
	if gotEsc.Layers[0].QuotaWeight != 1.5 || gotEsc.Layers[1].QuotaWeight != 1.5 {
		t.Errorf("expected 1.5 quota weights for xhigh/carbon, got %.2f / %.2f",
			gotEsc.Layers[0].QuotaWeight, gotEsc.Layers[1].QuotaWeight)
	}
	if gotEsc.Layers[0].Retries != 1 || gotEsc.Layers[1].Retries != 2 {
		t.Errorf("expected retries 1 and 2, got %d and %d", gotEsc.Layers[0].Retries, gotEsc.Layers[1].Retries)
	}
}

func TestSummarizeRunModels_MixedProvidersAndFallbackOrder(t *testing.T) {
	run := &PipelineRun{
		ID:         "run-mixed-providers",
		LayerOrder: []string{"frontend"},
		Layers: map[string]*LayerExecution{
			"frontend": {
				LayerID:  "frontend",
				Provider: "antigravity",
				Model:    ModelAntigravityHydrogen,
			},
			"claude-review": {
				Provider: "claude-code",
				Model:    "claude-sonnet-4-5",
			},
			"nil-layer": nil,
		},
	}

	got := SummarizeRunModels(run)
	if got.TotalLayers != 2 || got.HydrogenLayers != 1 || got.OtherLayers != 1 {
		t.Fatalf("counts = total:%d h:%d o:%d, want 2/1/1", got.TotalLayers, got.HydrogenLayers, got.OtherLayers)
	}
	// Only the 1 Antigravity layer counts toward the Antigravity Neon baseline: (1.0 - 0.25)/1.0 * 100 = 75.0%
	if got.EstimatedQuotaSavedPct != 75.0 {
		t.Errorf("EstimatedQuotaSavedPct = %.1f, want 75.0", got.EstimatedQuotaSavedPct)
	}
	if got.Layers[1].LayerID != "claude-review" || got.Layers[1].LayerName != "claude-review" {
		t.Errorf("expected fallback LayerID/LayerName from map key, got %+v", got.Layers[1])
	}

	// Verify JSON tags match expected API contract.
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, key := range []string{"runId", "totalLayers", "hydrogenLayers", "neonLayers", "otherLayers", "estimatedQuotaSavedPct", "layers"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("missing expected JSON field %q in %s", key, string(raw))
		}
	}
}

func TestModelQuotaWeight(t *testing.T) {
	cases := []struct {
		model  string
		effort string
		want   float64
	}{
		{"gemini-4-hydrogen", "high", 0.25},
		{"gemini-4-hydrogen-medium", "", 0.25},
		{"gemini-4-neon", "high", 1.0},
		{"gemini-4-neon", "xhigh", 1.5},
		{"gemini-4-neon-xhigh", "", 1.5},
		{"gemini-4-carbon", "", 1.5},
		{"claude-sonnet-4-5", "", 1.0},
		{"", "", 1.0},
	}
	for _, tc := range cases {
		if got := ModelQuotaWeight(tc.model, tc.effort); got != tc.want {
			t.Errorf("ModelQuotaWeight(%q, %q) = %.2f, want %.2f", tc.model, tc.effort, got, tc.want)
		}
	}
}
