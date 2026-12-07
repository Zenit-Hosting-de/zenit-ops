package telemetry

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// BudgetStatus reports daily and weekly budget utilization and warning/pause states.
type BudgetStatus struct {
	Provider           string  `json:"provider"`
	DailyTokens        int64   `json:"dailyTokens"`
	DailyCacheTokens   int64   `json:"dailyCacheTokens,omitempty"`
	DailyTokenLimit    int64   `json:"dailyTokenLimit"`
	DailyTokenPercent  float64 `json:"dailyTokenPercent,omitempty"`
	DailyCostUSD       float64 `json:"dailyCostUsd"`
	DailyCostLimit     float64 `json:"dailyCostLimit"`
	DailyCostPercent   float64 `json:"dailyCostPercent,omitempty"`
	DailyPercent       float64 `json:"dailyPercent"`
	WeeklyTokens       int64   `json:"weeklyTokens"`
	WeeklyCacheTokens  int64   `json:"weeklyCacheTokens,omitempty"`
	WeeklyTokenLimit   int64   `json:"weeklyTokenLimit"`
	WeeklyTokenPercent float64 `json:"weeklyTokenPercent,omitempty"`
	WeeklyCostUSD      float64 `json:"weeklyCostUsd"`
	WeeklyCostLimit    float64 `json:"weeklyCostLimit"`
	WeeklyCostPercent  float64 `json:"weeklyCostPercent,omitempty"`
	WeeklyPercent      float64 `json:"weeklyPercent"`
	MaxPercent         float64 `json:"maxPercent"`
	Warning            bool    `json:"warning"` // >= 75%
	Paused             bool    `json:"paused"`  // (>= 95% && AutoPauseAt95) || HardStopped
	AutoPauseAt95      bool    `json:"autoPauseAt95"`
	HardStopAt100      bool    `json:"hardStopAt100,omitempty"` // whether >= 100% hard block is enabled
	HardStopped        bool    `json:"hardStopped,omitempty"`   // >= 100% of a non-zero explicit limit && (AutoPauseAt95 || HardStopAt100)
	Reason             string  `json:"reason,omitempty"`
}

// WorkspaceCostSummary summarizes daily, weekly, and all-time usage scoped to one workspace.
type WorkspaceCostSummary struct {
	WorkspaceID   string                       `json:"workspaceId"`
	Runs          int                          `json:"runs"`
	TodayTokens   int64                        `json:"todayTokens"`
	TodayCostUSD  float64                      `json:"todayCostUsd"`
	WeeklyTokens  int64                        `json:"weeklyTokens"`
	WeeklyCostUSD float64                      `json:"weeklyCostUsd"`
	TotalTokens   int64                        `json:"totalTokens"`
	TotalCostUSD  float64                      `json:"totalCostUsd"`
	ByProvider    map[string]ProviderAggregate `json:"byProvider"`
}

// Guardian enforces configurable daily/weekly budgets per provider.
type Guardian struct {
	tracker       *Tracker
	store         *config.Store
	mu            sync.RWMutex
	hardStopAt100 bool

	admitMu   sync.Mutex
	reserved  map[uint64]budgetReservation
	nextResID uint64
}

// budgetReservation holds an admitted run's estimated usage against its provider's budget.
type budgetReservation struct {
	provider string
	tokens   int64
	costUSD  float64
	expires  time.Time
}

const (
	// reservationTTL frees reservations whose release was never called, so a lost run cannot lock the budget.
	reservationTTL = 2 * time.Hour
	// reservationFloorPct is the minimum share of the tightest limit a run reserves, also used without history.
	reservationFloorPct = 1.0
	estimateWindow      = 7 * 24 * time.Hour
)

// NewGuardian creates a budget guardian backed by Tracker and config.Store.
// HardStopAt100 is enabled by default so explicit non-zero daily/weekly limits
// cannot be exceeded past 100% unless explicitly disabled via SetHardStopAt100(false).
func NewGuardian(tracker *Tracker, store *config.Store) *Guardian {
	return &Guardian{
		tracker:       tracker,
		store:         store,
		hardStopAt100: true,
	}
}

// SetHardStopAt100 enables or disables hard blocking at >= 100% of explicit non-zero limits.
func (g *Guardian) SetHardStopAt100(enabled bool) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.hardStopAt100 = enabled
	g.mu.Unlock()
}

// HardStopAt100 reports whether >= 100% hard blocking is enabled on this guardian.
func (g *Guardian) HardStopAt100() bool {
	if g == nil {
		return false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.hardStopAt100
}

// Check evaluates the current budget status for a single provider from recorded usage only.
// It reserves nothing, so probes (resume checks, queued-job re-checks, UI) never count as runs.
func (g *Guardian) Check(provider string) BudgetStatus {
	if g == nil || g.tracker == nil || g.store == nil {
		return BudgetStatus{Provider: provider}
	}
	limit := g.store.GetBudget(provider)
	_, _, _, _, byProv, _ := g.tracker.Aggregate(time.Now().UTC())
	agg := byProv[provider]
	return EvaluateBudgetWithHardStop(provider, agg, limit, g.HardStopAt100())
}

func noRelease() {}

// AllowRun admits a run for provider and reserves its estimated usage against the budget.
// It refuses when recorded usage plus the reservations of runs still in flight reaches the
// auto-pause (>= 95%) or hard-stop (>= 100%) threshold of an explicit limit. The returned
// release is never nil and idempotent; callers defer it so the reservation ends with the run
// (or call it earlier once the run has recorded real usage). Without an explicit limit nothing is reserved.
func (g *Guardian) AllowRun(provider string) (bool, BudgetStatus, func()) {
	if g == nil || g.tracker == nil || g.store == nil {
		return true, BudgetStatus{Provider: provider}, noRelease
	}
	g.admitMu.Lock()
	defer g.admitMu.Unlock()

	limit := g.store.GetBudget(provider)
	now := time.Now().UTC()
	_, _, _, _, byProv, _ := g.tracker.Aggregate(now)
	agg := byProv[provider]
	hardStop := g.HardStopAt100()
	st := EvaluateBudgetWithHardStop(provider, agg, limit, hardStop)
	if st.Paused || st.HardStopped {
		return false, st, noRelease
	}
	if !hasExplicitLimit(limit) {
		return true, st, noRelease
	}

	held := 0
	for id, r := range g.reserved {
		if now.After(r.expires) {
			delete(g.reserved, id)
			continue
		}
		if r.provider != provider {
			continue
		}
		held++
		agg.DailyTokens += r.tokens
		agg.WeeklyTokens += r.tokens
		agg.DailyCostUSD += r.costUSD
		agg.WeeklyCostUSD += r.costUSD
	}
	if held > 0 {
		if proj := EvaluateBudgetWithHardStop(provider, agg, limit, hardStop); proj.Paused || proj.HardStopped {
			st.Paused = true
			st.Reason = fmt.Sprintf("Budget-Limit: Provider %s liegt mit %d laufenden/reservierten Runs bei geschätzt %.1f%% des Budgets", provider, held, proj.MaxPercent)
			return false, st, noRelease
		}
	}

	tok, cost := g.tracker.avgRunUsage(provider, now.Add(-estimateWindow))
	if f := int64(float64(minPositive(limit.DailyTokenLimit, limit.WeeklyTokenLimit)) * reservationFloorPct / 100); tok < f {
		tok = f
	}
	if f := minPositive(limit.DailyCostUSD, limit.WeeklyCostUSD) * reservationFloorPct / 100; cost < f {
		cost = f
	}
	if g.reserved == nil {
		g.reserved = make(map[uint64]budgetReservation)
	}
	g.nextResID++
	id := g.nextResID
	g.reserved[id] = budgetReservation{provider: provider, tokens: tok, costUSD: cost, expires: now.Add(reservationTTL)}
	var once sync.Once
	return true, st, func() {
		once.Do(func() {
			g.admitMu.Lock()
			delete(g.reserved, id)
			g.admitMu.Unlock()
		})
	}
}

// ActiveReservations returns how many admitted runs currently hold a reservation for provider.
func (g *Guardian) ActiveReservations(provider string) int {
	if g == nil {
		return 0
	}
	g.admitMu.Lock()
	defer g.admitMu.Unlock()
	now := time.Now().UTC()
	n := 0
	for _, r := range g.reserved {
		if r.provider == provider && !now.After(r.expires) {
			n++
		}
	}
	return n
}

func hasExplicitLimit(l config.BudgetLimit) bool {
	return l.DailyTokenLimit > 0 || l.WeeklyTokenLimit > 0 || l.DailyCostUSD > 0 || l.WeeklyCostUSD > 0
}

func minPositive[T int64 | float64](a, b T) T {
	if a <= 0 {
		return max(b, 0)
	}
	if b <= 0 {
		return a
	}
	return min(a, b)
}

// CheckMidRunBudget checks whether an already-running agent for provider may continue.
// It returns (false, status) when an explicit non-zero daily/weekly limit has been
// exceeded (>= 100%) and AutoPauseAt95 or HardStopAt100 is enabled.
func (g *Guardian) CheckMidRunBudget(provider string) (bool, BudgetStatus) {
	st := g.Check(provider)
	if st.HardStopped {
		return false, st
	}
	return true, st
}

// avgRunUsage returns the average billable tokens and cost per agent run (job+layer) of provider
// since the given time; anonymous records without a job are not runs and are ignored.
func (t *Tracker) avgRunUsage(provider string, since time.Time) (int64, float64) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	type sum struct {
		tok  int64
		cost float64
	}
	runs := map[string]sum{}
	for _, r := range t.records {
		if r.Provider != provider || r.JobID == "" || r.Timestamp.Before(since) {
			continue
		}
		k := r.JobID + "\x00" + r.LayerID
		s := runs[k]
		s.tok += max(effectiveTotalTokens(r)-r.CacheReadTokens, 0)
		s.cost += r.CostUSD
		runs[k] = s
	}
	if len(runs) == 0 {
		return 0, 0
	}
	var tok int64
	var cost float64
	for _, s := range runs {
		tok += s.tok
		cost += s.cost
	}
	return tok / int64(len(runs)), cost / float64(len(runs))
}

// WorkspaceSummary computes daily, weekly, and all-time token & cost usage for a single workspace.
func (g *Guardian) WorkspaceSummary(workspaceID string) WorkspaceCostSummary {
	if g == nil || g.tracker == nil {
		return WorkspaceCostSummary{
			WorkspaceID: strings.TrimSpace(workspaceID),
			ByProvider:  map[string]ProviderAggregate{},
		}
	}
	return g.tracker.WorkspaceSummary(workspaceID, time.Now().UTC())
}

// WorkspaceSummary computes daily, weekly, and all-time token & cost usage scoped to workspaceID.
func (t *Tracker) WorkspaceSummary(workspaceID string, now time.Time) WorkspaceCostSummary {
	wsID := strings.TrimSpace(workspaceID)
	summary := WorkspaceCostSummary{
		WorkspaceID: wsID,
		ByProvider:  make(map[string]ProviderAggregate),
	}
	if t == nil {
		return summary
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	startOfDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	startOfWeek := startOfDay.AddDate(0, 0, -6)

	var todayCost, weekCost, totalCost float64
	for _, r := range t.records {
		if wsID != "" && strings.TrimSpace(r.WorkspaceID) != wsID {
			continue
		}
		tok := effectiveTotalTokens(r)
		summary.Runs++
		summary.TotalTokens += tok
		totalCost += r.CostUSD

		agg := summary.ByProvider[r.Provider]
		agg.Provider = r.Provider
		agg.TotalTokens += tok
		agg.TotalCostUSD += r.CostUSD
		if r.Estimated {
			agg.EstimatedCount++
		} else {
			agg.ExactCount++
		}

		ts := r.Timestamp.UTC()
		if !ts.Before(startOfWeek) {
			summary.WeeklyTokens += tok
			weekCost += r.CostUSD
			agg.WeeklyTokens += tok
			agg.WeeklyCostUSD += r.CostUSD
		}
		if !ts.Before(startOfDay) {
			summary.TodayTokens += tok
			todayCost += r.CostUSD
			agg.DailyTokens += tok
			agg.DailyInput += r.InputTokens
			agg.DailyOutput += r.OutputTokens
			agg.DailyCache += r.CacheReadTokens + r.CacheWriteTokens
			agg.DailyCostUSD += r.CostUSD
		}
		summary.ByProvider[r.Provider] = agg
	}

	for p, agg := range summary.ByProvider {
		agg.DailyCostUSD = roundUSD(agg.DailyCostUSD)
		agg.WeeklyCostUSD = roundUSD(agg.WeeklyCostUSD)
		agg.TotalCostUSD = roundUSD(agg.TotalCostUSD)
		summary.ByProvider[p] = agg
	}
	summary.TodayCostUSD = roundUSD(todayCost)
	summary.WeeklyCostUSD = roundUSD(weekCost)
	summary.TotalCostUSD = roundUSD(totalCost)
	return summary
}

// Summary produces the complete UsageSummary including all provider budget statuses.
func (g *Guardian) Summary() UsageSummary {
	todayTok, todayCost, weekTok, weekCost, byProv, recent := g.tracker.Aggregate(time.Now().UTC())
	cfg := g.store.Snapshot()
	hardStop := g.HardStopAt100()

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
		budgets[p] = EvaluateBudgetWithHardStop(p, byProv[p], limit, hardStop)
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

// EvaluateBudget computes exact percentages, warning (>=75%), auto-pause (>=95%),
// and hard-stop (>=100% when AutoPauseAt95 is enabled).
func EvaluateBudget(provider string, agg ProviderAggregate, limit config.BudgetLimit) BudgetStatus {
	return EvaluateBudgetWithHardStop(provider, agg, limit, false)
}

// EvaluateBudgetWithHardStop evaluates provider utilization with configurable >=100% hard blocking.
// Prompt cache reads (DailyCacheRead / WeeklyCacheRead) are excluded from the token-limit numerator
// because cached prefix re-reads are heavily discounted and already reflected accurately in CostUSD.
func EvaluateBudgetWithHardStop(provider string, agg ProviderAggregate, limit config.BudgetLimit, hardStopAt100 bool) BudgetStatus {
	dailyBillable := agg.DailyTokens - agg.DailyCacheRead
	if dailyBillable < 0 {
		dailyBillable = 0
	}
	weeklyBillable := agg.WeeklyTokens - agg.WeeklyCacheRead
	if weeklyBillable < 0 {
		weeklyBillable = 0
	}

	dailyTokPct := percent(float64(dailyBillable), float64(limit.DailyTokenLimit))
	dailyCostPct := percent(agg.DailyCostUSD, limit.DailyCostUSD)
	dailyPct := math.Max(dailyTokPct, dailyCostPct)

	weeklyTokPct := percent(float64(weeklyBillable), float64(limit.WeeklyTokenLimit))
	weeklyCostPct := percent(agg.WeeklyCostUSD, limit.WeeklyCostUSD)
	weeklyPct := math.Max(weeklyTokPct, weeklyCostPct)

	maxPct := math.Max(dailyPct, weeklyPct)
	warning := maxPct >= 75.0
	hardStopped := hasExplicitLimit(limit) && maxPct >= 100.0 && (limit.AutoPauseAt95 || hardStopAt100)
	paused := (limit.AutoPauseAt95 && maxPct >= 95.0) || hardStopped

	var reason string
	if hardStopped {
		reason = fmt.Sprintf("Budget-Limit erreicht (Hard-Stop): Provider %s hat %.1f%% des Budgets erreicht (>= 100%%)", provider, maxPct)
	} else if paused {
		reason = fmt.Sprintf("Auto-Pause aktiviert: Provider %s hat %.1f%% des Budgets erreicht (>= 95%%)", provider, maxPct)
	} else if warning {
		reason = fmt.Sprintf("Budget-Warnung: Provider %s liegt bei %.1f%% Auslastung (>= 75%%)", provider, maxPct)
	}

	return BudgetStatus{
		Provider:           provider,
		DailyTokens:        dailyBillable,
		DailyCacheTokens:   agg.DailyCacheRead,
		DailyTokenLimit:    limit.DailyTokenLimit,
		DailyTokenPercent:  round1(dailyTokPct),
		DailyCostUSD:       roundUSD(agg.DailyCostUSD),
		DailyCostLimit:     limit.DailyCostUSD,
		DailyCostPercent:   round1(dailyCostPct),
		DailyPercent:       round1(dailyPct),
		WeeklyTokens:       weeklyBillable,
		WeeklyCacheTokens:  agg.WeeklyCacheRead,
		WeeklyTokenLimit:   limit.WeeklyTokenLimit,
		WeeklyTokenPercent: round1(weeklyTokPct),
		WeeklyCostUSD:      roundUSD(agg.WeeklyCostUSD),
		WeeklyCostLimit:    limit.WeeklyCostUSD,
		WeeklyCostPercent:  round1(weeklyCostPct),
		WeeklyPercent:      round1(weeklyPct),
		MaxPercent:         round1(maxPct),
		Warning:            warning,
		Paused:             paused,
		AutoPauseAt95:      limit.AutoPauseAt95,
		HardStopAt100:      hardStopAt100,
		HardStopped:        hardStopped,
		Reason:             reason,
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
