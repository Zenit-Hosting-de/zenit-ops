package telemetry

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestParseUsageLine_HostileValuesCannotOverflowOrPoisonBudgets(t *testing.T) {
	lines := []string{
		// int64 overflow via strconv range error (MaxInt64 + 1 wraps negative).
		`tokens 99999999999999999999 in 1 out`,
		// int64 overflow when summing two large JSON values.
		`{"usage":{"input_tokens":6e18,"output_tokens":6e18}}`,
		// +Inf cost from an out-of-range float.
		`tokens 10 in 10 out cost $` + strings.Repeat("9", 400),
	}
	for _, line := range lines {
		rec, ok := ParseUsageLine("ws-1", "codex", line)
		if !ok || rec == nil {
			t.Fatalf("expected %q to parse", line[:30])
		}
		if rec.TotalTokens <= 0 || rec.InputTokens < 0 || rec.OutputTokens < 0 {
			t.Fatalf("token counts must stay positive for %q: %+v", line[:30], rec)
		}
		if math.IsNaN(rec.CostUSD) || math.IsInf(rec.CostUSD, 0) || rec.CostUSD < 0 {
			t.Fatalf("cost must be finite and non-negative for %q: %v", line[:30], rec.CostUSD)
		}
	}
}

func newHostileTestGuardian(t *testing.T, limit config.BudgetLimit) (*Tracker, *Guardian) {
	t.Helper()
	dir := t.TempDir()
	tracker, err := NewTracker(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetBudget("codex", limit); err != nil {
		t.Fatal(err)
	}
	return tracker, NewGuardian(tracker, store)
}

func TestTrackerRecord_OverflowingTokensCannotDisableTokenBudget(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyTokenLimit: 1000, WeeklyTokenLimit: 5000})

	tracker.Record(UsageRecord{Provider: "codex", InputTokens: math.MaxInt64, OutputTokens: 1})
	tracker.Record(UsageRecord{Provider: "codex", InputTokens: 2000})

	if allowed, st, _ := g.AllowRun("codex"); allowed || !st.HardStopped {
		t.Fatalf("overflowing usage must not disable the token budget: %+v", st)
	}
}

func TestNewTracker_SanitizesOverflowedRecordsPersistedEarlier(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Format(time.RFC3339)
	poisoned := `[{"timestamp":"` + now + `","provider":"codex","inputTokens":9223372036854775807,"outputTokens":1,"totalTokens":-9223372036854775808,"costUsd":0}]`
	if err := os.WriteFile(filepath.Join(dir, "usage.json"), []byte(poisoned), 0o600); err != nil {
		t.Fatal(err)
	}
	tracker, err := NewTracker(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tok, _ := tracker.TokensSince("", time.Time{}); tok <= 0 {
		t.Fatalf("persisted overflowed record must not yield negative totals, got %d", tok)
	}
}

func TestTrackerRecord_NonFiniteOrNegativeCostKeepsStorePersistable(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyCostUSD: 10, WeeklyCostUSD: 50})

	tracker.Record(UsageRecord{Provider: "codex", InputTokens: 10, OutputTokens: 10, CostUSD: math.Inf(1)})
	tracker.Record(UsageRecord{Provider: "codex", InputTokens: 10, OutputTokens: 10, CostUSD: math.NaN()})
	tracker.Record(UsageRecord{Provider: "codex", InputTokens: 10, CostUSD: -1e9})

	if _, _, _, weekCost, _, _ := tracker.Aggregate(time.Now()); weekCost < 0 || math.IsInf(weekCost, 0) || math.IsNaN(weekCost) {
		t.Fatalf("aggregate cost poisoned: %v", weekCost)
	}
	if allowed, st, _ := g.AllowRun("codex"); allowed {
		t.Fatalf("an infinite claimed cost must keep the cost budget closed: %+v", st)
	}
	if err := tracker.Flush(); err != nil {
		t.Fatalf("usage store must stay persistable: %v", err)
	}
	if _, err := json.Marshal(g.Summary()); err != nil {
		t.Fatalf("summary must stay JSON-encodable: %v", err)
	}
}
