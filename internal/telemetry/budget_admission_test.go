package telemetry

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestAllowRunConcurrentStartsNearLimitDoNotAllPass(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyTokenLimit: 100000, AutoPauseAt95: true})
	tracker.Record(UsageRecord{Timestamp: time.Now().UTC(), Provider: "codex", InputTokens: 94000, TotalTokens: 94000})

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _, _ := g.AllowRun("codex"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := allowed.Load(); n != 1 {
		t.Fatalf("%d of 10 concurrent starts at 94%% were admitted, want 1", n)
	}
}

func TestAllowRunWithoutLimitsAdmitsBurstsAndReservesNothing(t *testing.T) {
	_, g := newHostileTestGuardian(t, config.BudgetLimit{AutoPauseAt95: true})
	for i := 0; i < 50; i++ {
		if ok, st, _ := g.AllowRun("codex"); !ok {
			t.Fatalf("run %d denied without any limit: %s", i, st.Reason)
		}
	}
	if n := g.ActiveReservations("codex"); n != 0 {
		t.Fatalf("no limit configured must reserve nothing, got %d reservations", n)
	}
}

func TestCheckReservesNothing(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true})
	tracker.Record(UsageRecord{Provider: "codex", CostUSD: 93})
	for i := 0; i < 10; i++ {
		_ = g.Check("codex")
	}
	if n := g.ActiveReservations("codex"); n != 0 {
		t.Fatalf("Check must not reserve, got %d", n)
	}
	ok, st, release := g.AllowRun("codex")
	defer release()
	if !ok {
		t.Fatalf("probes must not use up the budget: %+v", st)
	}
}

func TestReservationReleaseFreesBudgetAndIsIdempotent(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true})
	tracker.Record(UsageRecord{Provider: "codex", CostUSD: 94})

	ok, _, release := g.AllowRun("codex")
	if !ok || g.ActiveReservations("codex") != 1 {
		t.Fatalf("first start must be admitted and reserved")
	}
	ok2, st, _ := g.AllowRun("codex")
	if ok2 {
		t.Fatal("second start must be refused while the first holds its reservation")
	}
	if !strings.Contains(st.Reason, "codex") || !strings.Contains(st.Reason, "Budget") {
		t.Fatalf("refusal needs a clear reason, got %q", st.Reason)
	}
	release()
	release()
	if n := g.ActiveReservations("codex"); n != 0 {
		t.Fatalf("release must free the reservation, %d left", n)
	}
	ok3, st3, release3 := g.AllowRun("codex")
	defer release3()
	if !ok3 {
		t.Fatalf("start after release must be admitted: %+v", st3)
	}
}

func TestLeakedReservationExpires(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true})
	tracker.Record(UsageRecord{Provider: "codex", CostUSD: 94})
	if ok, _, _ := g.AllowRun("codex"); !ok {
		t.Fatal("first start must be admitted")
	}
	g.admitMu.Lock()
	for id, r := range g.reserved {
		r.expires = time.Now().Add(-time.Second)
		g.reserved[id] = r
	}
	g.admitMu.Unlock()
	if ok, st, _ := g.AllowRun("codex"); !ok {
		t.Fatalf("an expired reservation must not block new starts: %+v", st)
	}
}

func TestReservationEstimateUsesRecentRunAverage(t *testing.T) {
	tracker, g := newHostileTestGuardian(t, config.BudgetLimit{DailyTokenLimit: 100000, AutoPauseAt95: true})
	// Two earlier runs averaging 20k tokens (20% of the limit) bring usage to 40%.
	tracker.Record(UsageRecord{Provider: "codex", JobID: "job-a", InputTokens: 15000, TotalTokens: 15000})
	tracker.Record(UsageRecord{Provider: "codex", JobID: "job-b", InputTokens: 25000, TotalTokens: 25000})

	admitted := 0
	for i := 0; i < 10; i++ {
		if ok, _, _ := g.AllowRun("codex"); ok {
			admitted++
		}
	}
	// 40% + 20% per in-flight run: starts at 40, 60, 80% fit, the fourth would project 100%.
	if admitted != 3 {
		t.Fatalf("admitted %d runs, want 3 with a 20%% per-run estimate", admitted)
	}
}
