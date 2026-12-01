package telemetry

import (
	"fmt"
	"math"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// BudgetStatus reports daily and weekly budget utilization and warning/pause states.
type BudgetStatus struct {
	Provider         string  `json:"provider"`
	DailyTokens      int64   `json:"dailyTokens"`
	DailyTokenLimit  int64   `json:"dailyTokenLimit"`
	DailyCostUSD     float64 `json:"dailyCostUsd"`
	DailyCostLimit   float64 `json:"dailyCostLimit"`
	DailyPercent     float64 `json:"dailyPercent"`
	WeeklyTokens     int64   `json:"weeklyTokens"`
	WeeklyTokenLimit int64   `json:"weeklyTokenLimit"`
	WeeklyCostUSD    float64 `json:"weeklyCostUsd"`
	WeeklyCostLimit  float64 `json:"weeklyCostLimit"`
	WeeklyPercent    float64 `json:"weeklyPercent"`
	MaxPercent       float64 `json:"maxPercent"`
	Warning          bool    `json:"warning"`       // >= 75%
	Paused           bool    `json:"paused"`        // >= 95% && AutoPauseAt95
	AutoPauseAt95    bool    `json:"autoPauseAt95"`
	Reason           string  `json:"reason,omitempty"`
}

// Guardian enforces configurable daily/weekly budgets per provider.
type Guardian struct {
	tracker *Tracker
	store   *config.Store
}

// NewGuardian creates a budget guardian backed by Tracker and config.Store.
func NewGuardian(tracker *Tracker, store *config.Store) *Guardian {
	return &Guardian{tracker: tracker, store: store}
}

// Check evaluates the current budget status for a single provider.
func (g *Guardian) Check(provider string) BudgetStatus {
	limit := g.store.GetBudget(provider)
	_, _, _, _, byProv, _ := g.tracker.Aggregate(time.Now().UTC())
	agg := byProv[provider]
	return EvaluateBudget(provider, agg, limit)
}

// AllowRun returns false if the provider has hit >= 95% of any daily/weekly limit
// and AutoPauseAt95 is enabled.
func (g *Guardian) AllowRun(provider string) (bool, BudgetStatus) {
	st := g.Check(provider)
	if st.Paused {
		return false, st
	}
	return true, st
}

// Summary produces the complete UsageSummary including all provider budget statuses.
func (g *Guardian) Summary() UsageSummary {
	todayTok, todayCost, weekTok, weekCost, byProv, recent := g.tracker.Aggregate(time.Now().UTC())
	cfg := g.store.Snapshot()

	budgets := make(map[string]BudgetStatus)
	allProviders := map[string]bool{
		"antigravity": true,
		"claude-code": true,
		"codex":       true,
		"gemini-cli":  true,
		"custom":      true,
	}
	for p := range cfg.Budgets {
		allProviders[p] = true
	}
	for p := range byProv {
		allProviders[p] = true
	}

	for p := range allProviders {
		limit := g.store.GetBudget(p)
		budgets[p] = EvaluateBudget(p, byProv[p], limit)
	}

	byPurpose, byAgent, byWorkspace, topRuns := g.tracker.ComputeAttribution()

	return UsageSummary{
		TodayTokens:   todayTok,
		TodayCostUSD:  todayCost,
		WeeklyTokens:  weekTok,
		WeeklyCostUSD: weekCost,
		ByProvider:    byProv,
		ByPurpose:     byPurpose,
		ByAgent:       byAgent,
		ByWorkspace:   byWorkspace,
		TopRuns:       topRuns,
		RecentRecords: recent,
		Budgets:       budgets,
	}
}

// EvaluateBudget computes exact percentages, warning (>=75%), and auto-pause (>=95%).
func EvaluateBudget(provider string, agg ProviderAggregate, limit config.BudgetLimit) BudgetStatus {
	dailyTokPct := percent(float64(agg.DailyTokens), float64(limit.DailyTokenLimit))
	dailyCostPct := percent(agg.DailyCostUSD, limit.DailyCostUSD)
	dailyPct := math.Max(dailyTokPct, dailyCostPct)

	weeklyTokPct := percent(float64(agg.WeeklyTokens), float64(limit.WeeklyTokenLimit))
	weeklyCostPct := percent(agg.WeeklyCostUSD, limit.WeeklyCostUSD)
	weeklyPct := math.Max(weeklyTokPct, weeklyCostPct)

	maxPct := math.Max(dailyPct, weeklyPct)
	warning := maxPct >= 75.0
	paused := limit.AutoPauseAt95 && maxPct >= 95.0

	var reason string
	if paused {
		reason = fmt.Sprintf("Auto-Pause aktiviert: Provider %s hat %.1f%% des Budgets erreicht (>= 95%%)", provider, maxPct)
	} else if warning {
		reason = fmt.Sprintf("Budget-Warnung: Provider %s liegt bei %.1f%% Auslastung (>= 75%%)", provider, maxPct)
	}

	return BudgetStatus{
		Provider:         provider,
		DailyTokens:      agg.DailyTokens,
		DailyTokenLimit:  limit.DailyTokenLimit,
		DailyCostUSD:     roundUSD(agg.DailyCostUSD),
		DailyCostLimit:   limit.DailyCostUSD,
		DailyPercent:     round1(dailyPct),
		WeeklyTokens:     agg.WeeklyTokens,
		WeeklyTokenLimit: limit.WeeklyTokenLimit,
		WeeklyCostUSD:    roundUSD(agg.WeeklyCostUSD),
		WeeklyCostLimit:  limit.WeeklyCostUSD,
		WeeklyPercent:    round1(weeklyPct),
		MaxPercent:       round1(maxPct),
		Warning:          warning,
		Paused:           paused,
		AutoPauseAt95:    limit.AutoPauseAt95,
		Reason:           reason,
	}
}

func percent(val, limit float64) float64 {
	if limit <= 0 {
		return 0
	}
	return (val / limit) * 100.0
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
