package bus

import (
	"fmt"
	"testing"
	"time"
)

func TestBusHistorySinceSingleWorkspaceAndGlobal(t *testing.T) {
	logDir := t.TempDir()
	b := New(logDir)

	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	b.Publish(Event{ID: "ev-1", Timestamp: base.Add(1 * time.Second), WorkspaceID: "ws-a", Type: EventTask, Message: "one"})
	b.Publish(Event{ID: "ev-2", Timestamp: base.Add(2 * time.Second), WorkspaceID: "ws-b", Type: EventChat, Message: "two"})
	b.Publish(Event{ID: "ev-3", Timestamp: base.Add(3 * time.Second), WorkspaceID: "ws-a", Type: EventToolCall, Message: "three"})
	b.Publish(Event{ID: "ev-4", Timestamp: base.Add(4 * time.Second), WorkspaceID: "ws-a", Type: EventStdout, Message: "four"})
	b.Publish(Event{ID: "ev-5", Timestamp: base.Add(5 * time.Second), WorkspaceID: "ws-b", Type: EventError, Message: "five"})

	// Single workspace strictly after ev-1 -> [ev-3, ev-4]
	got := b.HistorySince("ws-a", "ev-1", 10)
	if len(got) != 2 || got[0].ID != "ev-3" || got[1].ID != "ev-4" {
		t.Fatalf("HistorySince(ws-a, ev-1) = %+v, want [ev-3, ev-4]", got)
	}

	// Single workspace strictly after latest event -> empty non-nil slice
	gotLatest := b.HistorySince("ws-a", "ev-4", 10)
	if gotLatest == nil || len(gotLatest) != 0 {
		t.Fatalf("HistorySince(ws-a, ev-4) = %#v, want empty non-nil slice", gotLatest)
	}

	// Single workspace with limit smaller than remaining events -> last limit events
	gotLimited := b.HistorySince("ws-a", "ev-1", 1)
	if len(gotLimited) != 1 || gotLimited[0].ID != "ev-4" {
		t.Fatalf("HistorySince(ws-a, ev-1, 1) = %+v, want [ev-4]", gotLimited)
	}

	// Empty sinceID -> last limit events
	gotEmptySince := b.HistorySince("ws-a", "", 2)
	if len(gotEmptySince) != 2 || gotEmptySince[0].ID != "ev-3" || gotEmptySince[1].ID != "ev-4" {
		t.Fatalf("HistorySince(ws-a, '', 2) = %+v, want [ev-3, ev-4]", gotEmptySince)
	}

	// Unknown sinceID -> fallback to last limit events
	gotUnknown := b.HistorySince("ws-a", "ev-missing", 2)
	if len(gotUnknown) != 2 || gotUnknown[0].ID != "ev-3" || gotUnknown[1].ID != "ev-4" {
		t.Fatalf("HistorySince(ws-a, ev-missing, 2) = %+v, want [ev-3, ev-4]", gotUnknown)
	}

	// Global history strictly after ev-2 -> [ev-3, ev-4, ev-5]
	gotGlobal := b.HistorySince("", "ev-2", 10)
	if len(gotGlobal) != 3 || gotGlobal[0].ID != "ev-3" || gotGlobal[1].ID != "ev-4" || gotGlobal[2].ID != "ev-5" {
		t.Fatalf("HistorySince('', ev-2, 10) = %+v, want [ev-3, ev-4, ev-5]", gotGlobal)
	}

	// Restart simulation: fresh Bus replays across disk JSONL + new in-memory event
	b2 := New(logDir)
	b2.Publish(Event{ID: "ev-6", Timestamp: base.Add(6 * time.Second), WorkspaceID: "ws-a", Type: EventTask, Message: "six"})
	gotAfterRestart := b2.HistorySince("ws-a", "ev-3", 10)
	if len(gotAfterRestart) != 2 || gotAfterRestart[0].ID != "ev-4" || gotAfterRestart[1].ID != "ev-6" {
		t.Fatalf("HistorySince after restart = %+v, want [ev-4, ev-6]", gotAfterRestart)
	}
}

func TestBusSlowSubscriberDropTracking(t *testing.T) {
	b := New(t.TempDir())

	slow := b.SubscribeWithStats("ws-drop")
	defer slow.Close()

	// Subscriber channel capacity is 128; publish 160 events without reading -> 32 dropped
	const total = 160
	for i := 0; i < total; i++ {
		b.Publish(Event{
			ID:          fmt.Sprintf("drop-%03d", i),
			WorkspaceID: "ws-drop",
			Type:        EventStdout,
			Message:     fmt.Sprintf("line %d", i),
		})
	}

	const wantDropped = total - 128
	if got := slow.DroppedCount(); got != wantDropped {
		t.Fatalf("slow.DroppedCount() = %d, want %d", got, wantDropped)
	}
	if got := b.DroppedCount(); got != wantDropped {
		t.Fatalf("bus.DroppedCount() = %d, want %d", got, wantDropped)
	}

	// Oldest events were dropped; first drained event must be drop-032 and last drop-159
	var drained []Event
	for len(drained) < 128 {
		select {
		case ev := <-slow.Events:
			drained = append(drained, ev)
		case <-time.After(time.Second):
			t.Fatalf("timed out draining buffered events at %d", len(drained))
		}
	}
	if drained[0].ID != "drop-032" || drained[len(drained)-1].ID != "drop-159" {
		t.Fatalf("expected drop-oldest window [drop-032..drop-159], got [%s..%s]", drained[0].ID, drained[len(drained)-1].ID)
	}
}

func TestBusMatchesFilter(t *testing.T) {
	evPipeline := Event{
		ID:          "e-1",
		WorkspaceID: "ws-1",
		AgentName:   "pipeline:backend",
		RunID:       "run-42",
		Type:        EventTask,
		Message:     "running backend",
		Data:        map[string]any{"layerId": "backend"},
	}
	evFallbackRun := Event{
		ID:          "e-2",
		WorkspaceID: "ws-1",
		AgentName:   "agent:frontend",
		Type:        EventStdout,
		Message:     "compiling angular",
		Data:        map[string]any{"pipelineRunId": "run-42", "layerId": "frontend"},
	}
	evMetric := Event{
		ID:          "e-3",
		WorkspaceID: "global",
		AgentName:   "metrics",
		Type:        EventMetric,
		Message:     "CPU 12%",
	}

	if !(EventFilter{}).IsEmpty() {
		t.Fatal("empty EventFilter should report IsEmpty() == true")
	}
	if !MatchesFilter(evPipeline, EventFilter{}) {
		t.Fatal("empty filter must match every event")
	}

	// RunID + LayerID + Types + AgentName
	f := EventFilter{
		WorkspaceID: "ws-1",
		RunID:       "run-42",
		LayerID:     "backend",
		AgentName:   "PIPELINE:BACKEND",
		Types:       ParseEventTypes("task, error"),
	}
	if !MatchesFilter(evPipeline, f) {
		t.Fatalf("expected filter %+v to match %+v", f, evPipeline)
	}
	if MatchesFilter(evFallbackRun, f) {
		t.Fatalf("expected filter %+v NOT to match frontend event", f)
	}

	// RunID fallback via Data["pipelineRunId"]
	fRun := EventFilter{RunID: "run-42", LayerID: "frontend"}
	if !MatchesFilter(evFallbackRun, fRun) {
		t.Fatalf("expected fallback pipelineRunId + layerId filter to match")
	}

	// ExcludeTypes
	fEx := EventFilter{ExcludeTypes: ParseEventTypes("metric,stdout")}
	if MatchesFilter(evMetric, fEx) {
		t.Fatal("expected metric event to be excluded")
	}
	if MatchesFilter(evFallbackRun, fEx) {
		t.Fatal("expected stdout event to be excluded")
	}
	if !MatchesFilter(evPipeline, fEx) {
		t.Fatal("expected task event to pass ExcludeTypes(metric,stdout)")
	}
}
