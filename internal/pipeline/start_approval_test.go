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

func TestStartLayerRequireApprovalGatesBeforeRunning(t *testing.T) {
	sp := &scriptedProvider{handler: func(layerID string, _ int, _ providers.RunRequest) (string, error) {
		return `ZENIT_OUTCOME: {"status":"DONE","summary":"` + layerID + ` ok"}`, nil
	}}
	layers := []config.LayerConfig{
		{ID: "uilib", Name: "UI Lib", Role: "ui-lib", Provider: "scripted", RequireApproval: true, Triggers: []string{"app"}},
		{ID: "app", Name: "App", Role: "frontend", Provider: "scripted", DependsOn: []string{"uilib"}},
	}
	eng, ws := newTestEngine(t, layers, sp)

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "uilib", Ticket: "bump tokens"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != RunAwaitingApproval || run.Layers["uilib"].Status != StateAwaitingApproval {
		t.Fatalf("protected start layer must wait for approval, got run=%s layer=%s", run.Status, run.Layers["uilib"].Status)
	}
	if run.PendingApproval == nil || run.PendingApproval.TargetLayer != "uilib" {
		t.Fatalf("want a pending approval for the start layer, got %+v", run.PendingApproval)
	}
	time.Sleep(100 * time.Millisecond)
	sp.mu.Lock()
	calls := sp.calls["uilib"]
	sp.mu.Unlock()
	if calls != 0 {
		t.Fatalf("start layer ran %d times before approval", calls)
	}

	if _, err := eng.Approve(ws.ID, run.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	done := waitForStatus(t, eng, run.ID, RunDone)
	if done.Layers["uilib"].Status != StateDone || done.Layers["app"].Status != StateDone {
		t.Fatalf("approved run must complete both layers, got %s / %s", done.Layers["uilib"].Status, done.Layers["app"].Status)
	}
	// A clone is an explicit UI action on that start layer and needs no second approval.
	clone, err := eng.CloneRun(ws, run.ID, StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if clone.Status == RunAwaitingApproval {
		t.Fatal("cloned run must not wait for a second approval")
	}
	waitForStatus(t, eng, clone.ID, RunDone)
}

func TestStartLayerApprovalRejectAbortsRun(t *testing.T) {
	sp := &scriptedProvider{handler: func(string, int, providers.RunRequest) (string, error) {
		return `ZENIT_OUTCOME: {"status":"DONE","summary":"ok"}`, nil
	}}
	layers := []config.LayerConfig{{ID: "uilib", Name: "UI Lib", Role: "ui-lib", Provider: "scripted", RequireApproval: true}}
	eng, ws := newTestEngine(t, layers, sp)

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "uilib", Ticket: "bump"})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := eng.Approve(ws.ID, run.ID, false, "nein")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != RunAborted || snap.Layers["uilib"].Status != StateAborted {
		t.Fatalf("rejected start must abort, got %s / %s", snap.Status, snap.Layers["uilib"].Status)
	}
}

func TestQuestionToolCallAsFinalTurnBlocksLayerAndCanBeAnswered(t *testing.T) {
	var secondPrompt string
	up := &usageProvider{handler: func(_ context.Context, _ string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if callNum == 1 {
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "Ich prüfe das Schema."})
			onLine(providers.ParsedLine{
				EventType: bus.EventToolCall,
				ToolName:  "AskUserQuestion",
				Message:   "Tool call: AskUserQuestion",
				Data: map[string]any{"questions": []any{map[string]any{
					"question": "Welche Datenbank?",
					"options":  []any{"postgres", "mysql"},
				}}},
			})
			onLine(providers.ParsedLine{EventType: bus.EventHandoff, Message: ""})
			return nil
		}
		secondPrompt = req.Prompt
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: `ZENIT_OUTCOME: {"status":"DONE","summary":"postgres gewählt"}`})
		return nil
	}}
	layers := []config.LayerConfig{{ID: "backend", Name: "Backend", Role: "backend", Provider: "scripted"}}
	eng, ws, _, _, _ := newTestEngineWithProviders(t, layers, up)

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "DB anbinden"})
	if err != nil {
		t.Fatal(err)
	}
	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	if blocked.Layers["backend"].Status != StateBlocked || !strings.Contains(blocked.BlockedReason, "Welche Datenbank?") || !strings.Contains(blocked.BlockedReason, "postgres") {
		t.Fatalf("want BLOCKED with the question as reason, got %s %q", blocked.Layers["backend"].Status, blocked.BlockedReason)
	}
	if _, err := eng.RespondBlocked(ws.ID, run.ID, "backend", "postgres"); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, eng, run.ID, RunDone)
	if !strings.Contains(secondPrompt, "postgres") {
		t.Fatal("the answer must reach the resumed layer")
	}
}
