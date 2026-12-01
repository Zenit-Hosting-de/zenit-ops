package bus

import (
	"os"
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
