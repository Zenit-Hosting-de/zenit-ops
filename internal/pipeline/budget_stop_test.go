package pipeline

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestLayerStopsWhenMidRunBudgetHardStopIsReached(t *testing.T) {
	stopped := make(chan struct{}, 1)
	up := &usageProvider{handler: func(ctx context.Context, layerID string, _ int, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
		onLine(providers.ParsedLine{EventType: bus.EventMetric, Usage: &providers.UsageHint{InputTokens: 10, CostUSD: 2}})
		select {
		case <-ctx.Done():
			stopped <- struct{}{}
			return ctx.Err()
		case <-time.After(5 * time.Second):
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: `ZENIT_OUTCOME: {"status":"DONE","summary":"kept spending"}`})
			return nil
		}
	}}
	layers := []config.LayerConfig{{ID: "backend", Name: "Backend", Role: "backend", Provider: "scripted"}}
	eng, ws, store, _, _ := newTestEngineWithProviders(t, layers, up)
	if err := store.SetBudget("scripted", config.BudgetLimit{DailyCostUSD: 1}); err != nil {
		t.Fatal(err)
	}

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "spend"})
	if err != nil {
		t.Fatal(err)
	}
	snap := waitForStatus(t, eng, run.ID, RunBlocked)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("agent process context was not canceled")
	}
	if snap.Layers["backend"].Status != StateBlocked || !strings.Contains(strings.ToLower(snap.BlockedReason), "budget") {
		t.Fatalf("want layer BLOCKED with a budget reason, got %s %q", snap.Layers["backend"].Status, snap.BlockedReason)
	}
	if eng.CanResumeBudgetBlocked(run.ID) {
		t.Fatal("run must stay blocked while the budget is still exhausted")
	}
	if n := eng.guardian.ActiveReservations("scripted"); n != 0 {
		t.Fatalf("finished layer must release its reservation, %d left", n)
	}
}
