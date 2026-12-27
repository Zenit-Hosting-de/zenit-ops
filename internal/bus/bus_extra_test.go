package bus

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBusReplayBufferMaxHistoryBoundary(t *testing.T) {
	t.Run("in-memory exact cap and eviction", func(t *testing.T) {
		b := &Bus{
			maxHistory:  500,
			history:     make(map[string][]Event),
			subscribers: make(map[string]*subscriber),
		}
		base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

		// Exactly maxHistory events retained.
		for i := 0; i < 500; i++ {
			b.Publish(Event{
				ID:          fmt.Sprintf("h-%03d", i),
				Timestamp:   base.Add(time.Duration(i) * time.Millisecond),
				WorkspaceID: "ws-cap",
				Type:        EventStdout,
				Message:     fmt.Sprintf("msg-%d", i),
			})
		}
		hist := b.History("ws-cap", 600)
		if len(hist) != 500 {
			t.Fatalf("expected 500 retained events at cap, got %d", len(hist))
		}
		if hist[0].ID != "h-000" || hist[499].ID != "h-499" {
			t.Fatalf("unexpected cap bounds [%s..%s]", hist[0].ID, hist[499].ID)
		}

		// Publish 5 more events -> oldest 5 evicted from memory.
		for i := 500; i < 505; i++ {
			b.Publish(Event{
				ID:          fmt.Sprintf("h-%03d", i),
				Timestamp:   base.Add(time.Duration(i) * time.Millisecond),
				WorkspaceID: "ws-cap",
				Type:        EventStdout,
				Message:     fmt.Sprintf("msg-%d", i),
			})
		}
		hist = b.History("ws-cap", 600)
		if len(hist) != 500 {
			t.Fatalf("expected 500 retained events after overflow, got %d", len(hist))
		}
		if hist[0].ID != "h-005" || hist[499].ID != "h-504" {
			t.Fatalf("expected evicted window [h-005..h-504], got [%s..%s]", hist[0].ID, hist[499].ID)
		}

		// Evicted ID falls back to last limit events (capped to buffer size).
		evicted := b.HistorySince("ws-cap", "h-004", 600)
		if len(evicted) != 500 || evicted[0].ID != "h-005" || evicted[499].ID != "h-504" {
			t.Fatalf("expected fallback [h-005..h-504] for evicted ID, got len=%d", len(evicted))
		}

		// Oldest retained ID returns remaining 499 events.
		fromOldest := b.HistorySince("ws-cap", "h-005", 600)
		if len(fromOldest) != 499 || fromOldest[0].ID != "h-006" || fromOldest[498].ID != "h-504" {
			t.Fatalf("expected [h-006..h-504], got len=%d", len(fromOldest))
		}

		// Latest ID returns empty non-nil slice.
		fromLatest := b.HistorySince("ws-cap", "h-504", 600)
		if fromLatest == nil || len(fromLatest) != 0 {
			t.Fatalf("expected empty non-nil slice after latest ID, got %#v", fromLatest)
		}
	})

	t.Run("disk fallback recovers evicted events beyond maxHistory", func(t *testing.T) {
		b := New(t.TempDir())
		base := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

		const total = 520
		for i := 0; i < total; i++ {
			b.Publish(Event{
				ID:          fmt.Sprintf("d-%03d", i),
				Timestamp:   base.Add(time.Duration(i) * time.Millisecond),
				WorkspaceID: "ws-disk-evict",
				Type:        EventTask,
				Message:     fmt.Sprintf("disk-%d", i),
			})
		}

		// Single-workspace lookup recovers evicted ID d-010 from JSONL.
		got := b.HistorySince("ws-disk-evict", "d-010", 600)
		if len(got) != total-11 {
			t.Fatalf("expected %d events after d-010, got %d", total-11, len(got))
		}
		if got[0].ID != "d-011" || got[len(got)-1].ID != "d-519" {
			t.Fatalf("unexpected disk replay bounds [%s..%s]", got[0].ID, got[len(got)-1].ID)
		}

		// Global lookup also recovers evicted ID d-010 via readAllDiskJSONL.
		gotGlobal := b.HistorySince("", "d-010", 600)
		if len(gotGlobal) != total-11 {
			t.Fatalf("expected %d global events after d-010, got %d", total-11, len(gotGlobal))
		}
		if gotGlobal[0].ID != "d-011" || gotGlobal[len(gotGlobal)-1].ID != "d-519" {
			t.Fatalf("unexpected global disk replay bounds [%s..%s]", gotGlobal[0].ID, gotGlobal[len(gotGlobal)-1].ID)
		}

		// Unknown ID with limit smaller than merged history returns exact tail of limit.
		fallback := b.HistorySince("ws-disk-evict", "d-missing", 5)
		if len(fallback) != 5 || fallback[0].ID != "d-515" || fallback[4].ID != "d-519" {
			t.Fatalf("expected fallback tail [d-515..d-519], got %+v", fallback)
		}
	})
}

func TestBusHistoryLimitsAndMemoryFastPath(t *testing.T) {
	b := New(t.TempDir())
	if empty := b.History("", 0); len(empty) != 0 {
		t.Fatalf("expected empty history on new bus, got %d", len(empty))
	}

	base := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	const total = 210
	for i := 0; i < total; i++ {
		ws := "ws-1"
		if i%2 == 1 {
			ws = "ws-2"
		}
		b.Publish(Event{
			ID:          fmt.Sprintf("lim-%03d", i),
			Timestamp:   base.Add(time.Duration(i) * time.Second),
			WorkspaceID: ws,
			Type:        EventChat,
			Message:     fmt.Sprintf("m-%d", i),
		})
	}

	// limit <= 0 defaults to 200.
	if got := b.History("", 0); len(got) != 200 || got[0].ID != "lim-010" || got[199].ID != "lim-209" {
		t.Fatalf("History('', 0) got len=%d bounds", len(got))
	}
	if got := b.History("", -5); len(got) != 200 || got[0].ID != "lim-010" {
		t.Fatalf("History('', -5) got len=%d", len(got))
	}
	// Single-workspace memory fast path (len(mem)=105 >= limit=10).
	ws1 := b.History("ws-1", 10)
	if len(ws1) != 10 || ws1[0].ID != "lim-190" || ws1[9].ID != "lim-208" {
		t.Fatalf("unexpected ws-1 fast path history: len=%d first=%s last=%s", len(ws1), ws1[0].ID, ws1[len(ws1)-1].ID)
	}
	// Global memory fast path with non-positive limit after >200 events in one workspace.
	for i := 0; i < 100; i++ {
		b.Publish(Event{
			ID:          fmt.Sprintf("ws1x-%03d", i),
			Timestamp:   base.Add(time.Duration(total+i) * time.Second),
			WorkspaceID: "ws-1",
			Type:        EventChat,
		})
	}
	if got := b.History("ws-1", 0); len(got) != 200 || got[199].ID != "ws1x-099" {
		t.Fatalf("History('ws-1', 0) expected 200 events ending in ws1x-099, got len=%d", len(got))
	}
}

func TestBusHistorySinceEdgeCases(t *testing.T) {
	t.Run("empty bus returns non-nil slices", func(t *testing.T) {
		b := &Bus{
			maxHistory:  500,
			history:     make(map[string][]Event),
			subscribers: make(map[string]*subscriber),
		}
		if got := b.HistorySince("ws-empty", "", 10); got == nil || len(got) != 0 {
			t.Fatalf("expected non-nil empty slice for empty sinceID, got %#v", got)
		}
		if got := b.HistorySince("ws-empty", "missing", 10); got == nil || len(got) != 0 {
			t.Fatalf("expected non-nil empty slice for missing sinceID on empty bus, got %#v", got)
		}
	})

	t.Run("default limit, whitespace, non-monotonic, ties, and duplicates", func(t *testing.T) {
		b := New(t.TempDir())
		base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

		// Default limit <= 0 returns last 200 after sinceID.
		for i := 0; i < 205; i++ {
			b.Publish(Event{
				ID:          fmt.Sprintf("dl-%03d", i),
				Timestamp:   base.Add(time.Duration(i) * time.Millisecond),
				WorkspaceID: "ws-dl",
				Type:        EventStdout,
			})
		}
		gotDefault := b.HistorySince("  ws-dl  ", "  dl-000  ", 0)
		if len(gotDefault) != 200 || gotDefault[0].ID != "dl-005" || gotDefault[199].ID != "dl-204" {
			t.Fatalf("expected default limit 200 [dl-005..dl-204], got len=%d", len(gotDefault))
		}

		// Non-monotonic timestamps + equal timestamp tie-break by ID ascending.
		b.Publish(Event{ID: "t-b", Timestamp: base.Add(20 * time.Second), WorkspaceID: "ws-order", Type: EventTask})
		b.Publish(Event{ID: "t-a", Timestamp: base.Add(20 * time.Second), WorkspaceID: "ws-order", Type: EventTask})
		b.Publish(Event{ID: "t-0", Timestamp: base.Add(10 * time.Second), WorkspaceID: "ws-order", Type: EventTask})
		b.Publish(Event{ID: "t-c", Timestamp: base.Add(30 * time.Second), WorkspaceID: "ws-order", Type: EventTask})

		ordered := b.HistorySince("ws-order", "t-0", 10)
		want := []string{"t-a", "t-b", "t-c"}
		if len(ordered) != len(want) {
			t.Fatalf("expected %v, got %+v", want, ordered)
		}
		for i, id := range want {
			if ordered[i].ID != id {
				t.Fatalf("ordered[%d] = %s, want %s", i, ordered[i].ID, id)
			}
		}

		// Returned slice is a copy; mutating it must not mutate internal history.
		ordered[0].ID = "mutated"
		check := b.HistorySince("ws-order", "t-0", 10)
		if check[0].ID != "t-a" {
			t.Fatalf("internal history mutated: got %s", check[0].ID)
		}

		// Unknown sinceID with len(merged) <= limit returns all merged events.
		all := b.HistorySince("ws-order", "no-such-id", 10)
		if len(all) != 4 || all[0].ID != "t-0" || all[3].ID != "t-c" {
			t.Fatalf("expected all 4 events for missing ID when <= limit, got %+v", all)
		}

		// Unknown sinceID on global bus with len(merged) > limit.
		tailGlobal := b.HistorySince("", "no-such-id", 3)
		if len(tailGlobal) != 3 || tailGlobal[0].ID != "t-a" || tailGlobal[2].ID != "t-c" {
			t.Fatalf("expected global fallback [t-a, t-b, t-c], got %+v", tailGlobal)
		}
	})

	t.Run("mergeUniqueEvents deduplication and empty IDs", func(t *testing.T) {
		base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		mem := []Event{
			{ID: "dup", Timestamp: base.Add(1 * time.Second), Message: "mem-copy"},
			{ID: "dup", Timestamp: base.Add(1 * time.Second), Message: "mem-dup"},
			{ID: "", Timestamp: base.Add(2 * time.Second), Message: "empty-mem"},
		}
		disk := []Event{
			{ID: "dup", Timestamp: base.Add(1 * time.Second), Message: "disk-copy"},
			{ID: "disk-dup", Timestamp: base.Add(3 * time.Second), Message: "disk-1"},
			{ID: "disk-dup", Timestamp: base.Add(3 * time.Second), Message: "disk-2"},
			{ID: "", Timestamp: base.Add(4 * time.Second), Message: "empty-disk"},
		}
		merged := mergeUniqueEvents(disk, mem, 3)
		if len(merged) != 3 {
			t.Fatalf("expected 3 events after limit truncation, got %d: %+v", len(merged), merged)
		}
		if merged[0].Message != "empty-mem" || merged[1].Message != "disk-1" || merged[2].Message != "empty-disk" {
			t.Fatalf("unexpected merged tail: %+v", merged)
		}

		allMerged := mergeUniqueEvents(disk, mem, 10)
		if len(allMerged) != 4 || allMerged[0].Message != "mem-copy" {
			t.Fatalf("expected mem copy preferred and 4 unique events, got %+v", allMerged)
		}

		// sliceEventsAfterID matches the last occurrence when duplicate IDs exist.
		after, ok := sliceEventsAfterID([]Event{{ID: "x"}, {ID: "y"}, {ID: "x"}, {ID: "z"}}, "x", 10)
		if !ok || len(after) != 1 || after[0].ID != "z" {
			t.Fatalf("expected [z] after last 'x', got ok=%v after=%+v", ok, after)
		}
	})
}

func TestBusSlowSubscriberBackpressureAndCleanup(t *testing.T) {
	// Nil safety checks.
	var nilBus *Bus
	if nilBus.DroppedCount() != 0 {
		t.Fatal("nil Bus DroppedCount must be 0")
	}
	var nilHandle *SubHandle
	if nilHandle.DroppedCount() != 0 {
		t.Fatal("nil SubHandle DroppedCount must be 0")
	}
	nilHandle.Close()
	if (&SubHandle{}).DroppedCount() != 0 {
		t.Fatal("empty SubHandle DroppedCount must be 0")
	}
	(&SubHandle{}).Close()

	b := New(t.TempDir())
	slowWS := b.SubscribeWithStats("ws-a")
	fastWS := b.SubscribeWithStats("ws-a")
	otherWS := b.SubscribeWithStats("ws-b")
	slowAll := b.SubscribeWithStats("")
	defer fastWS.Close()
	defer otherWS.Close()

	const total = 150
	for i := 0; i < total; i++ {
		b.Publish(Event{
			ID:          fmt.Sprintf("bp-%03d", i),
			WorkspaceID: "ws-a",
			Type:        EventStdout,
			Message:     fmt.Sprintf("line-%d", i),
		})
		// Drain fast subscriber immediately so it never drops.
		select {
		case <-fastWS.Events:
		case <-time.After(time.Second):
			t.Fatalf("fast subscriber timed out at %d", i)
		}
	}

	const wantPerSlow = total - 128
	if got := slowWS.DroppedCount(); got != wantPerSlow {
		t.Fatalf("slowWS.DroppedCount() = %d, want %d", got, wantPerSlow)
	}
	if got := slowAll.DroppedCount(); got != wantPerSlow {
		t.Fatalf("slowAll.DroppedCount() = %d, want %d", got, wantPerSlow)
	}
	if got := fastWS.DroppedCount(); got != 0 {
		t.Fatalf("fastWS.DroppedCount() = %d, want 0", got)
	}
	if got := otherWS.DroppedCount(); got != 0 {
		t.Fatalf("otherWS.DroppedCount() = %d, want 0", got)
	}
	if got := b.DroppedCount(); got != uint64(2*wantPerSlow) {
		t.Fatalf("bus.DroppedCount() = %d, want %d", got, 2*wantPerSlow)
	}

	// Unrelated workspace subscriber must receive nothing.
	select {
	case ev := <-otherWS.Events:
		t.Fatalf("ws-b subscriber received unexpected event: %+v", ev)
	default:
	}

	// Closing twice is idempotent and stops further delivery/drops.
	slowWS.Close()
	slowWS.Close()
	slowAll.Close()
	for range slowWS.Events {
	}
	for i := 0; i < 10; i++ {
		b.Publish(Event{WorkspaceID: "ws-a", Type: EventStdout, Message: "after-close"})
	}
	if got := b.DroppedCount(); got != uint64(2*wantPerSlow) {
		t.Fatalf("dropped count changed after close: got %d, want %d", got, 2*wantPerSlow)
	}

	// Closed subscriber send returns false without panicking.
	closedSub := &subscriber{ch: make(chan Event, 1)}
	closedSub.close()
	closedSub.close()
	if closedSub.send(Event{ID: "ignored"}) {
		t.Fatal("send on closed subscriber must return false")
	}

	// Zero-capacity subscriber exercises the inner default drop branch.
	zeroSub := &subscriber{ch: make(chan Event)}
	if !zeroSub.send(Event{ID: "unbuffered-drop"}) {
		t.Fatal("expected dropped=true for zero-capacity unbuffered channel")
	}
	if got := zeroSub.dropped.Load(); got != 1 {
		t.Fatalf("expected zeroSub.dropped=1, got %d", got)
	}
}

func TestBusPublishDefaultsAndHooks(t *testing.T) {
	b := New(t.TempDir())
	var order []string
	var seen []Event

	b.AddHook(func(ev Event) {
		order = append(order, "hook-1")
		seen = append(seen, ev)
	})
	b.AddHook(func(ev Event) {
		order = append(order, "hook-2")
	})

	published := b.Publish(Event{Type: EventMetric, Message: "defaults"})
	if len(published.ID) != 16 {
		t.Fatalf("expected 16-hex generated ID, got %q", published.ID)
	}
	if published.Timestamp.IsZero() || published.Timestamp.Location() != time.UTC {
		t.Fatalf("expected non-zero UTC timestamp, got %v", published.Timestamp)
	}
	if published.WorkspaceID != "global" {
		t.Fatalf("expected default workspace 'global', got %q", published.WorkspaceID)
	}
	if !reflect.DeepEqual(order, []string{"hook-1", "hook-2"}) {
		t.Fatalf("unexpected hook order: %v", order)
	}
	if len(seen) != 1 || seen[0].ID != published.ID || seen[0].WorkspaceID != "global" {
		t.Fatalf("hook did not receive normalized event: %+v", seen)
	}
}

func TestBusConcurrentPublishSubscribeHistoryAndHooks(t *testing.T) {
	b := New(t.TempDir())
	var hookCount atomic.Int64
	b.AddHook(func(Event) {
		hookCount.Add(1)
	})

	const (
		publishers  = 6
		eventsPerGo = 40
		readers     = 4
		subscribers = 6
	)

	var wg sync.WaitGroup
	start := make(chan struct{})

	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func(pid int) {
			defer wg.Done()
			<-start
			for i := 0; i < eventsPerGo; i++ {
				ws := "ws-c1"
				if i%2 == 0 {
					ws = "ws-c2"
				}
				b.Publish(Event{
					ID:          fmt.Sprintf("c-%d-%d", pid, i),
					WorkspaceID: ws,
					Type:        EventStdout,
					Message:     "concurrent",
				})
			}
		}(p)
	}

	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func(rid int) {
			defer wg.Done()
			<-start
			ws := "ws-c1"
			if rid%2 == 0 {
				ws = ""
			}
			for i := 0; i < 30; i++ {
				_ = b.History(ws, 25)
				_ = b.HistorySince(ws, "c-0-5", 25)
				_ = b.DroppedCount()
			}
		}(r)
	}

	for s := 0; s < subscribers; s++ {
		wg.Add(1)
		go func(sid int) {
			defer wg.Done()
			<-start
			ws := ""
			if sid%2 == 0 {
				ws = "ws-c1"
			}
			for i := 0; i < 15; i++ {
				h := b.SubscribeWithStats(ws)
				select {
				case <-h.Events:
				default:
				}
				_ = h.DroppedCount()
				h.Close()
				h.Close()
				for range h.Events {
				}
			}
		}(s)
	}

	close(start)
	wg.Wait()

	wantHooks := int64(publishers * eventsPerGo)
	if got := hookCount.Load(); got != wantHooks {
		t.Fatalf("hookCount = %d, want %d", got, wantHooks)
	}
}

func TestBusWorkspaceAndEventFilterEdgeCases(t *testing.T) {
	t.Run("IsEmpty checks all fields", func(t *testing.T) {
		if !(EventFilter{WorkspaceID: "  ", RunID: "\t", LayerID: " ", AgentName: "  "}).IsEmpty() {
			t.Fatal("whitespace-only EventFilter should be empty")
		}
		nonEmpty := []EventFilter{
			{WorkspaceID: "ws"},
			{RunID: "r"},
			{LayerID: "l"},
			{AgentName: "a"},
			{Types: []EventType{EventChat}},
			{ExcludeTypes: []EventType{EventError}},
		}
		for i, f := range nonEmpty {
			if f.IsEmpty() {
				t.Fatalf("case %d: expected IsEmpty() == false for %+v", i, f)
			}
		}
	})

	t.Run("MatchesFilter predicates and fallbacks", func(t *testing.T) {
		base := Event{
			WorkspaceID: "ws-main",
			AgentName:   "Builder",
			Type:        EventToolCall,
		}
		cases := []struct {
			name string
			ev   Event
			f    EventFilter
			want bool
		}{
			{
				name: "workspace mismatch",
				ev:   base,
				f:    EventFilter{WorkspaceID: "ws-other"},
				want: false,
			},
			{
				name: "workspace trimmed match",
				ev:   Event{WorkspaceID: " ws-main "},
				f:    EventFilter{WorkspaceID: " ws-main "},
				want: true,
			},
			{
				name: "runId direct takes priority over data",
				ev:   Event{RunID: "direct", Data: map[string]any{"pipelineRunId": "pipe", "runId": "data-run"}},
				f:    EventFilter{RunID: "pipe"},
				want: false,
			},
			{
				name: "runId fallback via data runId",
				ev:   Event{Data: map[string]any{"runId": " data-run "}},
				f:    EventFilter{RunID: "data-run"},
				want: true,
			},
			{
				name: "runId fallback via data pipelineRunId",
				ev:   Event{Data: map[string]any{"pipelineRunId": "pipe-9"}},
				f:    EventFilter{RunID: "pipe-9"},
				want: true,
			},
			{
				name: "runId non-string data value fails match",
				ev:   Event{Data: map[string]any{"runId": 12345}},
				f:    EventFilter{RunID: "12345"},
				want: false,
			},
			{
				name: "layerId case-insensitive match",
				ev:   Event{Data: map[string]any{"layerId": "Backend"}},
				f:    EventFilter{LayerID: "backend"},
				want: true,
			},
			{
				name: "layerId mismatch with nil value",
				ev:   Event{Data: map[string]any{"layerId": nil}},
				f:    EventFilter{LayerID: "backend"},
				want: false,
			},
			{
				name: "agentName case-insensitive trimmed match",
				ev:   Event{AgentName: "  Builder  "},
				f:    EventFilter{AgentName: "builder"},
				want: true,
			},
			{
				name: "agentName mismatch",
				ev:   base,
				f:    EventFilter{AgentName: "reviewer"},
				want: false,
			},
			{
				name: "types containing only blanks do not filter",
				ev:   base,
				f:    EventFilter{Types: []EventType{"", "   "}},
				want: true,
			},
			{
				name: "types mixed blank and matching case-insensitive",
				ev:   base,
				f:    EventFilter{Types: []EventType{"  ", "TOOL_CALL"}},
				want: true,
			},
			{
				name: "types mismatch",
				ev:   base,
				f:    EventFilter{Types: []EventType{EventChat, EventError}},
				want: false,
			},
			{
				name: "excludeTypes ignores blank entries",
				ev:   base,
				f:    EventFilter{ExcludeTypes: []EventType{"", "  "}},
				want: true,
			},
			{
				name: "excludeTypes case-insensitive exclusion",
				ev:   base,
				f:    EventFilter{ExcludeTypes: []EventType{"TOOL_CALL"}},
				want: false,
			},
		}
		for _, tc := range cases {
			if got := tc.f.Matches(tc.ev); got != tc.want {
				t.Errorf("%s: Matches() = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("ParseEventTypes", func(t *testing.T) {
		if got := ParseEventTypes(""); got != nil {
			t.Fatalf("expected nil for empty csv, got %v", got)
		}
		if got := ParseEventTypes(" ,  , \t "); got != nil {
			t.Fatalf("expected nil for blank csv, got %v", got)
		}
		want := []EventType{EventTask, EventError, EventStdout}
		if got := ParseEventTypes(" Task , , ERROR , stdout "); !reflect.DeepEqual(got, want) {
			t.Fatalf("ParseEventTypes = %v, want %v", got, want)
		}
	})

	t.Run("eventDataString and sanitizeID", func(t *testing.T) {
		if eventDataString(nil, "k") != "" || eventDataString(map[string]any{}, "k") != "" {
			t.Fatal("expected empty string for nil/empty map")
		}
		if eventDataString(map[string]any{"k": 42}, "k") != "" {
			t.Fatal("expected empty string for non-string value")
		}
		if eventDataString(map[string]any{"k": "  val  "}, "k") != "val" {
			t.Fatal("expected trimmed string value")
		}

		if got := sanitizeID(""); got != "global" {
			t.Fatalf("sanitizeID('') = %q, want global", got)
		}
		if got := sanitizeID("   "); got != "global" {
			t.Fatalf("sanitizeID('   ') = %q, want global", got)
		}
		if got := sanitizeID("ws-1_A9"); got != "ws-1_A9" {
			t.Fatalf("sanitizeID('ws-1_A9') = %q", got)
		}
		if got := sanitizeID("../a/b:c d!?"); got != "___a_b_c_d__" {
			t.Fatalf("sanitizeID('../a/b:c d!?') = %q, want ___a_b_c_d__", got)
		}
	})
}

func TestBusDiskJSONLEdgeCasesAndRotationDisabled(t *testing.T) {
	t.Run("empty logDir and missing logDir", func(t *testing.T) {
		noDisk := &Bus{
			maxHistory:  500,
			history:     make(map[string][]Event),
			subscribers: make(map[string]*subscriber),
		}
		if err := noDisk.appendJSONL(Event{ID: "x", WorkspaceID: "ws"}); err != nil {
			t.Fatalf("expected nil error for empty logDir appendJSONL, got %v", err)
		}
		if got := noDisk.readAllDiskJSONL(10); len(got) != 0 {
			t.Fatalf("expected empty slice for empty logDir readAllDiskJSONL, got %+v", got)
		}
		if got := noDisk.readJSONL("ws", 10); len(got) != 0 {
			t.Fatalf("expected empty slice for empty logDir readJSONL, got %+v", got)
		}

		missing := &Bus{logDir: filepath.Join(t.TempDir(), "does-not-exist")}
		if got := missing.readAllDiskJSONL(10); len(got) != 0 {
			t.Fatalf("expected empty slice for missing dir, got %+v", got)
		}
	})

	t.Run("readAllDiskJSONL skips dirs and non-jsonl files", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "subdir.jsonl"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not jsonl\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		content := "\n{corrupt json\n" + `{"id":"valid-1","timestamp":"2026-12-01T10:00:00Z","workspaceId":"ws-ok","type":"chat","message":"ok"}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "ws-ok.jsonl"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		b := New(dir)
		evs := b.readAllDiskJSONL(10)
		if len(evs) != 1 || evs[0].ID != "valid-1" {
			t.Fatalf("expected only valid-1, got %+v", evs)
		}
	})

	t.Run("readJSONLWithBackupLocked branches", func(t *testing.T) {
		dir := t.TempDir()
		activePath := filepath.Join(dir, "ws.jsonl")
		backupPath := activePath + ".1"

		// Neither file exists -> empty non-nil slice.
		if got := readJSONLWithBackupLocked(activePath, 5); got == nil || len(got) != 0 {
			t.Fatalf("expected empty non-nil slice when no files exist, got %#v", got)
		}

		line := func(id string) string {
			return fmt.Sprintf(`{"id":"%s","timestamp":"2026-12-01T10:00:00Z","workspaceId":"ws","type":"stdout"}`+"\n", id)
		}
		if err := os.WriteFile(activePath, []byte(line("a1")+line("a2")+line("a3")), 0o600); err != nil {
			t.Fatal(err)
		}

		// len(active) >= limit returns tail from active only.
		gotActive := readJSONLWithBackupLocked(activePath, 2)
		if len(gotActive) != 2 || gotActive[0].ID != "a2" || gotActive[1].ID != "a3" {
			t.Fatalf("expected [a2, a3], got %+v", gotActive)
		}

		// len(active) < limit with no backup returns active.
		gotNoBackup := readJSONLWithBackupLocked(activePath, 5)
		if len(gotNoBackup) != 3 || gotNoBackup[0].ID != "a1" {
			t.Fatalf("expected [a1, a2, a3], got %+v", gotNoBackup)
		}

		// Add backup: combined <= limit keeps all.
		if err := os.WriteFile(backupPath, []byte(line("b1")+line("b2")), 0o600); err != nil {
			t.Fatal(err)
		}
		gotCombinedAll := readJSONLWithBackupLocked(activePath, 10)
		if len(gotCombinedAll) != 5 || gotCombinedAll[0].ID != "b1" || gotCombinedAll[4].ID != "a3" {
			t.Fatalf("expected [b1..a3], got %+v", gotCombinedAll)
		}

		// Add backup: combined > limit trims oldest from backup.
		gotCombinedTrim := readJSONLWithBackupLocked(activePath, 4)
		if len(gotCombinedTrim) != 4 || gotCombinedTrim[0].ID != "b2" || gotCombinedTrim[3].ID != "a3" {
			t.Fatalf("expected [b2, a1, a2, a3], got %+v", gotCombinedTrim)
		}
	})

	t.Run("SetMaxLogBytes zero disables rotation", func(t *testing.T) {
		b := New(t.TempDir())
		b.SetMaxLogBytes(0)
		for i := 0; i < 10; i++ {
			b.Publish(Event{
				ID:          fmt.Sprintf("norot-%d", i),
				WorkspaceID: "ws-norot",
				Type:        EventStdout,
				Message:     strings.Repeat("x", 120),
			})
		}
		if _, err := os.Stat(b.LogFilePath("ws-norot") + ".1"); !os.IsNotExist(err) {
			t.Fatalf("expected no .1 backup when maxLogBytes=0, stat err=%v", err)
		}
	})

	t.Run("appendJSONL error paths", func(t *testing.T) {
		// Unmarshalable Data payload.
		b := New(t.TempDir())
		if err := b.appendJSONL(Event{ID: "bad", WorkspaceID: "ws", Data: map[string]any{"ch": make(chan int)}}); err == nil {
			t.Fatal("expected json marshal error for chan value")
		}

		// logDir collides with an existing regular file -> MkdirAll fails.
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		bFile := &Bus{logDir: filePath}
		if err := bFile.appendJSONL(Event{ID: "bad-dir", WorkspaceID: "ws"}); err == nil {
			t.Fatal("expected MkdirAll error when logDir is a regular file")
		}

		// logPath is an existing directory -> OpenFile fails.
		bOpen := New(t.TempDir())
		if err := os.Mkdir(bOpen.LogFilePath("ws-dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := bOpen.appendJSONL(Event{ID: "bad-open", WorkspaceID: "ws-dir"}); err == nil {
			t.Fatal("expected OpenFile error when log file path is a directory")
		}
	})
}
