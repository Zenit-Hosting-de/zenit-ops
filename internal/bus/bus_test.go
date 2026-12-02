package bus

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestBusPublishSubscribeAndJSONLPersistence(t *testing.T) {
	logDir := t.TempDir()
	b := New(logDir)

	wsCh, unsubWS := b.Subscribe("ws-alpha")
	defer unsubWS()

	allCh, unsubAll := b.Subscribe("")
	defer unsubAll()

	b.Publish(Event{
		WorkspaceID: "ws-alpha",
		Provider:    "claude-code",
		AgentName:   "master",
		Type:        EventChat,
		Message:     "Starte Analyse",
	})
	b.Publish(Event{
		WorkspaceID: "ws-beta",
		Provider:    "codex",
		AgentName:   "builder",
		Type:        EventToolCall,
		Message:     "go test ./...",
	})

	// ws-alpha subscriber should receive only ws-alpha
	select {
	case ev := <-wsCh:
		if ev.WorkspaceID != "ws-alpha" || ev.Type != EventChat || ev.Message != "Starte Analyse" {
			t.Fatalf("unexpected ws event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for ws-alpha event")
	}

	select {
	case unexpected := <-wsCh:
		t.Fatalf("ws-alpha received unexpected event: %+v", unexpected)
	case <-time.After(50 * time.Millisecond):
	}

	// Global subscriber should receive both events
	count := 0
	for count < 2 {
		select {
		case <-allCh:
			count++
		case <-time.After(time.Second):
			t.Fatalf("expected 2 global events, got %d", count)
		}
	}

	// Verify JSONL file written on disk and reloadable by a fresh Bus instance
	if _, err := os.Stat(b.LogFilePath("ws-alpha")); err != nil {
		t.Fatalf("expected JSONL log file: %v", err)
	}

	freshBus := New(logDir)
	hist := freshBus.History("ws-alpha", 10)
	if len(hist) != 1 || hist[0].Message != "Starte Analyse" {
		t.Fatalf("expected 1 persisted event from JSONL, got %+v", hist)
	}
}

func TestBusConcurrentPublishAndUnsubscribeStress(t *testing.T) {
	// Exercise both disk-persisted (JSONL write widens the race window) and in-memory publishing.
	b := New(t.TempDir())

	const (
		publishers  = 12
		eventsPerGo = 80
		churners    = 16
		churnIters  = 60
	)

	var wg sync.WaitGroup
	start := make(chan struct{})

	// Publishers continuously hammer Publish across workspaces.
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func(pid int) {
			defer wg.Done()
			<-start
			for i := 0; i < eventsPerGo; i++ {
				ws := "ws-stress"
				if i%3 == 0 {
					ws = "ws-other"
				}
				b.Publish(Event{
					WorkspaceID: ws,
					Provider:    "test",
					AgentName:   fmt.Sprintf("pub-%d", pid),
					Type:        EventStdout,
					Message:     fmt.Sprintf("msg-%d-%d", pid, i),
				})
			}
		}(p)
	}

	// Subscribers rapidly subscribe, partially drain or leave full (to exercise drop-oldest path),
	// and unsubscribe concurrently — including calling unsub multiple times.
	for c := 0; c < churners; c++ {
		wg.Add(1)
		go func(cid int) {
			defer wg.Done()
			<-start
			ws := ""
			if cid%2 == 0 {
				ws = "ws-stress"
			}
			for i := 0; i < churnIters; i++ {
				ch, unsub := b.Subscribe(ws)
				if i%2 == 0 {
					// Drain a few events while active
					select {
					case <-ch:
					default:
					}
				}
				unsub()
				// Idempotent double-unsub must never panic
				unsub()
				// Channel must observe closure cleanly
				for range ch {
				}
			}
		}(c)
	}

	close(start)
	wg.Wait()
}

func TestBusGlobalHistorySortedAscendingAndDiskSupplementation(t *testing.T) {
	logDir := t.TempDir()
	b1 := New(logDir)

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	// Publish events across multiple workspaces with interleaved timestamps
	b1.Publish(Event{ID: "e3", Timestamp: base.Add(3 * time.Second), WorkspaceID: "ws-c", Type: EventTask, Message: "third"})
	b1.Publish(Event{ID: "e1", Timestamp: base.Add(1 * time.Second), WorkspaceID: "ws-a", Type: EventChat, Message: "first"})
	b1.Publish(Event{ID: "e4", Timestamp: base.Add(4 * time.Second), WorkspaceID: "ws-b", Type: EventToolCall, Message: "fourth"})
	b1.Publish(Event{ID: "e2", Timestamp: base.Add(2 * time.Second), WorkspaceID: "ws-a", Type: EventStdout, Message: "second"})

	// Global History("", 10) must be strictly sorted by Timestamp ascending
	all := b1.History("", 10)
	if len(all) != 4 {
		t.Fatalf("expected 4 global events, got %d", len(all))
	}
	wantOrder := []string{"e1", "e2", "e3", "e4"}
	for i, wantID := range wantOrder {
		if all[i].ID != wantID {
			t.Fatalf("global history[%d] = %s (%v), want %s", i, all[i].ID, all[i].Timestamp, wantID)
		}
	}

	// Global History("", 2) must keep the 2 NEWEST events in ascending order
	recent := b1.History("", 2)
	if len(recent) != 2 || recent[0].ID != "e3" || recent[1].ID != "e4" {
		t.Fatalf("expected [e3, e4], got %+v", recent)
	}

	// Restart simulation: fresh Bus publishes 1 new event in ws-a (len(mem)=1 < limit=10).
	// History("ws-a", 10) must supplement from JSONL on disk without duplicating e5!
	b2 := New(logDir)
	b2.Publish(Event{ID: "e5", Timestamp: base.Add(5 * time.Second), WorkspaceID: "ws-a", Type: EventChat, Message: "fifth"})

	wsAHist := b2.History("ws-a", 10)
	if len(wsAHist) != 3 {
		t.Fatalf("expected 3 deduplicated ws-a events (2 disk + 1 mem), got %d: %+v", len(wsAHist), wsAHist)
	}
	if wsAHist[0].ID != "e1" || wsAHist[1].ID != "e2" || wsAHist[2].ID != "e5" {
		t.Fatalf("unexpected supplemented ws-a order: [%s, %s, %s]", wsAHist[0].ID, wsAHist[1].ID, wsAHist[2].ID)
	}

	// Global history on restarted bus supplements from all disk JSONL files sorted ascending
	globalAfterRestart := b2.History("", 10)
	if len(globalAfterRestart) != 5 {
		t.Fatalf("expected 5 total global events after restart, got %d", len(globalAfterRestart))
	}
	for i, wantID := range []string{"e1", "e2", "e3", "e4", "e5"} {
		if globalAfterRestart[i].ID != wantID {
			t.Fatalf("restarted global[%d] = %s, want %s", i, globalAfterRestart[i].ID, wantID)
		}
	}
}

func TestBusJSONLLogRotationAndBackupRead(t *testing.T) {
	logDir := t.TempDir()
	b := New(logDir)
	b.SetMaxLogBytes(700)

	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	const total = 15
	for i := 0; i < total; i++ {
		b.Publish(Event{
			ID:          fmt.Sprintf("rot-%02d", i),
			Timestamp:   base.Add(time.Duration(i) * time.Second),
			WorkspaceID: "ws-rot",
			Provider:    "test",
			AgentName:   "agent",
			Type:        EventStdout,
			Message:     fmt.Sprintf("payload-%02d-padding-to-trigger-rotation-cleanly", i),
		})
	}

	activePath := b.LogFilePath("ws-rot")
	backupPath := activePath + ".1"

	activeInfo, err := os.Stat(activePath)
	if err != nil {
		t.Fatalf("expected active JSONL log file: %v", err)
	}
	backupInfo, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("expected rotated .1 backup log file: %v", err)
	}
	if activeInfo.Size() > 700 {
		t.Fatalf("expected active log size <= 700 bytes after rotation, got %d", activeInfo.Size())
	}
	if backupInfo.Size() == 0 {
		t.Fatal("expected non-empty .1 rotated backup file")
	}

	// Fresh bus reading from disk must seamlessly span .1 backup + active log in ascending order
	fresh := New(logDir)
	hist := fresh.History("ws-rot", 6)
	if len(hist) < 4 {
		t.Fatalf("expected history spanning active + .1 backup, got only %d events", len(hist))
	}
	for i := 1; i < len(hist); i++ {
		if hist[i].Timestamp.Before(hist[i-1].Timestamp) {
			t.Fatalf("rotated history out of ascending order at %d: %v < %v", i, hist[i].Timestamp, hist[i-1].Timestamp)
		}
	}
	if hist[len(hist)-1].ID != fmt.Sprintf("rot-%02d", total-1) {
		t.Fatalf("expected newest rotated event %s last, got %s", fmt.Sprintf("rot-%02d", total-1), hist[len(hist)-1].ID)
	}
}
