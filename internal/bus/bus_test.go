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
