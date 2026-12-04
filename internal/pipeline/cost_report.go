package pipeline

import (
	"math"
	"sort"
	"strings"
)

// LayerModelSummary captures model selection, retry count, runtime, and relative quota weight for one layer.
type LayerModelSummary struct {
	LayerID       string  `json:"layerId"`
	LayerName     string  `json:"layerName"`
	Role          string  `json:"role,omitempty"`
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	Effort        string  `json:"effort,omitempty"`
	RoutingReason string  `json:"routingReason,omitempty"`
	Retries       int     `json:"retries"`
	RuntimeSec    float64 `json:"runtimeSec"`
	QuotaWeight   float64 `json:"quotaWeight"` // Relative quota weight: Hydrogen=0.25, Neon=1.0, Neon-xhigh=1.5
}

// RunCostSummary aggregates per-layer model distribution and estimated Antigravity quota savings for a PipelineRun.
type RunCostSummary struct {
	RunID                  string              `json:"runId"`
	TotalLayers            int                 `json:"totalLayers"`
	HydrogenLayers         int                 `json:"hydrogenLayers"`
	NeonLayers             int                 `json:"neonLayers"`
	OtherLayers            int                 `json:"otherLayers"`
	EstimatedQuotaSavedPct float64             `json:"estimatedQuotaSavedPct"` // % quota saved vs running all Antigravity layers on Neon
	TotalCostUSD           float64             `json:"totalCostUsd,omitempty"`
	TotalTokensIn          int64               `json:"totalTokensIn,omitempty"`
	TotalTokensOut         int64               `json:"totalTokensOut,omitempty"`
	Layers                 []LayerModelSummary `json:"layers"`
}

// ModelQuotaWeight returns the relative quota consumption weight for a model/effort pair.
// Hydrogen=0.25, Neon-xhigh/Carbon=1.5, Neon=1.0, default=1.0.
func ModelQuotaWeight(model, effort string) float64 {
	m := strings.ToLower(strings.TrimSpace(model))
	eff := strings.ToLower(strings.TrimSpace(effort))

	switch {
	case IsHydrogenModel(m):
		return 0.25
	case strings.Contains(m, "carbon"):
		return 1.5
	case IsNeonModel(m):
		if strings.Contains(m, "xhigh") || eff == "xhigh" {
			return 1.5
		}
		return 1.0
	default:
		return 1.0
	}
}

// SummarizeRunModels inspects a PipelineRun and reports layer model distribution, relative quota weights,
// and estimated Antigravity quota savings compared to running all Antigravity layers on the Neon baseline (1.0).
func SummarizeRunModels(run *PipelineRun) RunCostSummary {
	summary := RunCostSummary{
		Layers: []LayerModelSummary{},
	}
	if run == nil {
		return summary
	}
	summary.RunID = run.ID
	if len(run.Layers) == 0 {
		return summary
	}

	// Build a deterministic ordering: LayerOrder first, then any remaining map keys sorted alphabetically.
	orderedIDs := make([]string, 0, len(run.Layers))
	seen := make(map[string]bool, len(run.Layers))
	for _, id := range run.LayerOrder {
		if _, ok := run.Layers[id]; ok && !seen[id] {
			orderedIDs = append(orderedIDs, id)
			seen[id] = true
		}
	}
	if len(seen) < len(run.Layers) {
		extra := make([]string, 0, len(run.Layers)-len(seen))
		for id := range run.Layers {
			if !seen[id] {
				extra = append(extra, id)
			}
		}
		sort.Strings(extra)
		orderedIDs = append(orderedIDs, extra...)
	}

	var antigravityActual float64
	var antigravityBaseline float64

	for _, id := range orderedIDs {
		le := run.Layers[id]
		if le == nil {
			continue
		}

		layerID := le.LayerID
		if layerID == "" {
			layerID = id
		}
		layerName := le.LayerName
		if layerName == "" {
			layerName = layerID
		}

		weight := ModelQuotaWeight(le.Model, le.Effort)
		isHydrogen := IsHydrogenModel(le.Model)
		isNeon := IsNeonModel(le.Model)
		isCarbon := strings.Contains(strings.ToLower(strings.TrimSpace(le.Model)), "carbon")

		switch {
		case isHydrogen:
			summary.HydrogenLayers++
		case isNeon:
			summary.NeonLayers++
		default:
			summary.OtherLayers++
		}

		if strings.EqualFold(strings.TrimSpace(le.Provider), "antigravity") || isHydrogen || isNeon || isCarbon {
			antigravityActual += weight
			antigravityBaseline += 1.0
		}

		summary.TotalCostUSD += le.CostUSD
		summary.TotalTokensIn += le.InputTokens
		summary.TotalTokensOut += le.OutputTokens

		summary.Layers = append(summary.Layers, LayerModelSummary{
			LayerID:       layerID,
			LayerName:     layerName,
			Role:          le.Role,
			Provider:      le.Provider,
			Model:         le.Model,
			Effort:        le.Effort,
			RoutingReason: le.RoutingReason,
			Retries:       le.RetryCount,
			RuntimeSec:    le.RuntimeSec,
			QuotaWeight:   weight,
		})
	}

	summary.TotalLayers = len(summary.Layers)
	if summary.TotalCostUSD == 0 && run.RunCostUSD > 0 {
		summary.TotalCostUSD = run.RunCostUSD
	}
	summary.TotalCostUSD = math.Round(summary.TotalCostUSD*10000) / 10000

	if antigravityBaseline > 0 {
		savedPct := ((antigravityBaseline - antigravityActual) / antigravityBaseline) * 100.0
		if savedPct < 0 {
			savedPct = 0
		} else if savedPct > 100 {
			savedPct = 100
		}
		summary.EstimatedQuotaSavedPct = math.Round(savedPct*10) / 10
	}

	return summary
}
