package pipeline

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestResumeRun_PreservesDoneAndLaunchesFrontier(t *testing.T) {
	var mu sync.Mutex
	failFrontendOnce := true
	callCounts := make(map[string]int)

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			callCounts[layerID]++
			shouldFail := layerID == "frontend" && failFrontendOnce
			if shouldFail {
				failFrontendOnce = false
			}
			mu.Unlock()

			if shouldFail {
				return `ZENIT_OUTCOME: {"status":"FAILED","reason":"simulated frontend crash"}`, errors.New("exit status 1")
			}
			return `ZENIT_OUTCOME: {"status":"DONE","summary":"layer ` + layerID + ` ok"}`, nil
		},
	}

	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Provider: "scripted", Triggers: []string{"frontend"}},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Provider: "scripted", DependsOn: []string{"backend"}, Triggers: []string{"e2e"}},
		{ID: "e2e", Name: "E2E", Role: "worker", Provider: "scripted", DependsOn: []string{"frontend"}},
	}

	eng, ws := newTestEngine(t, layers, sp)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Implement crash recovery test",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// Wait until run reaches RunFailed (backend DONE, frontend FAILED, e2e IDLE).
	deadline := time.Now().Add(5 * time.Second)
	var snap *PipelineRun
	for time.Now().Before(deadline) {
		snap, _ = eng.GetRun(run.ID)
		if snap != nil && snap.Status == RunFailed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if snap == nil || snap.Status != RunFailed {
		t.Fatalf("expected run to reach FAILED, got %+v", snap)
	}
	if snap.Layers["backend"].Status != StateDone {
		t.Fatalf("expected backend DONE, got %s", snap.Layers["backend"].Status)
	}
	if snap.Layers["frontend"].Status != StateFailed {
		t.Fatalf("expected frontend FAILED, got %s", snap.Layers["frontend"].Status)
	}

	// Attach a PRURL on backend to verify it is preserved across ResumeRun.
	eng.mu.Lock()
	eng.runs[run.ID].run.Layers["backend"].PRURL = "https://github.com/org/repo/pull/42"
	eng.mu.Unlock()

	// ResumeRun should preserve backend, launch frontend frontier, and continue to e2e -> DONE.
	resumed, err := eng.ResumeRun(ws, run.ID)
	if err != nil {
		t.Fatalf("ResumeRun: %v", err)
	}
	if resumed.Status != RunRunning {
		t.Fatalf("expected resumed status RUNNING, got %s", resumed.Status)
	}

	// Wait for completion.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap, _ = eng.GetRun(run.ID)
		if snap != nil && snap.Status == RunDone {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if snap == nil || snap.Status != RunDone {
		t.Fatalf("expected resumed run to complete DONE, got %+v", snap)
	}

	mu.Lock()
	beCalls := callCounts["backend"]
	feCalls := callCounts["frontend"]
	e2eCalls := callCounts["e2e"]
	mu.Unlock()

	if beCalls != 1 {
		t.Fatalf("expected backend NOT to be re-run (calls=1), got %d", beCalls)
	}
	if feCalls != 2 {
		t.Fatalf("expected frontend to run twice (fail + resume), got %d", feCalls)
	}
	if e2eCalls != 1 {
		t.Fatalf("expected e2e to run once after frontend succeeded, got %d", e2eCalls)
	}
	if snap.Layers["backend"].PRURL != "https://github.com/org/repo/pull/42" {
		t.Fatalf("expected backend PRURL preserved, got %q", snap.Layers["backend"].PRURL)
	}

	// Verify handoff event was emitted.
	foundHandoff := false
	for _, ev := range eng.bus.History(ws.ID, 100) {
		if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Resume") && strings.Contains(ev.Message, "frontend") {
			foundHandoff = true
			break
		}
	}
	if !foundHandoff {
		t.Fatalf("expected bus.EventHandoff for resumed run")
	}

	// Resuming an already DONE run must fail with a clear error.
	if _, err := eng.ResumeRun(ws, run.ID); err == nil {
		t.Fatalf("expected error when resuming DONE run")
	}
}
