package bus

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// EventType enumerates all structured communication event categories.
type EventType string

const (
	EventChat     EventType = "chat"
	EventTask     EventType = "task"
	EventHandoff  EventType = "handoff"
	EventToolCall EventType = "tool_call"
	EventStdout   EventType = "stdout"
	EventStderr   EventType = "stderr"
	EventError    EventType = "error"
	EventMetric   EventType = "metric"
)

// Event is a typed message transmitted through the central Go communication bus.
type Event struct {
	ID           string         `json:"id"`
	Timestamp    time.Time      `json:"timestamp"`
	WorkspaceID  string         `json:"workspaceId"`
	Provider     string         `json:"provider"`
	AgentName    string         `json:"agentName"`
	RunID        string         `json:"runId,omitempty"`
	SpanID       string         `json:"spanId,omitempty"`
	ParentSpanID string         `json:"parentSpanId,omitempty"`
	Subagent     string         `json:"subagent,omitempty"`
	Type         EventType      `json:"type"`
	Message      string         `json:"message"`
	Data         map[string]any `json:"data,omitempty"`
}

type subscriber struct {
	mu          sync.Mutex
	closed      bool
	id          string
	workspaceID string // empty means all workspaces
	ch          chan Event
}

func (s *subscriber) send(ev Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- ev:
	default:
		// Drop oldest event for slow subscriber instead of blocking the bus
		select {
		case <-s.ch:
		default:
		}
		select {
		case s.ch <- ev:
		default:
		}
	}
}

func (s *subscriber) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.ch)
	}
	s.mu.Unlock()
}

// Bus is the central typed event broker with live pub/sub and JSONL log persistence.
type Bus struct {
	mu          sync.RWMutex
	logDir      string
	maxHistory  int
	history     map[string][]Event
	subscribers map[string]*subscriber
	fileMu      sync.Mutex
	onPublish   []func(Event)
}

// New creates a new EventBus writing JSONL logs into logDir.
func New(logDir string) *Bus {
	_ = os.MkdirAll(logDir, 0o755)
	return &Bus{
		logDir:      logDir,
		maxHistory:  500,
		history:     make(map[string][]Event),
		subscribers: make(map[string]*subscriber),
	}
}

// AddHook registers an internal synchronous callback invoked on every published event
// (e.g., for telemetry parsing).
func (b *Bus) AddHook(fn func(Event)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onPublish = append(b.onPublish, fn)
}

// Publish records, persists (JSONL), and broadcasts an event to all matching subscribers.
func (b *Bus) Publish(ev Event) Event {
	if ev.ID == "" {
		ev.ID = newEventID()
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	if ev.WorkspaceID == "" {
		ev.WorkspaceID = "global"
	}

	b.mu.Lock()
	hist := b.history[ev.WorkspaceID]
	hist = append(hist, ev)
	if len(hist) > b.maxHistory {
		hist = hist[len(hist)-b.maxHistory:]
	}
	b.history[ev.WorkspaceID] = hist

	subs := make([]*subscriber, 0, len(b.subscribers))
	for _, s := range b.subscribers {
		if s.workspaceID == "" || s.workspaceID == ev.WorkspaceID {
			subs = append(subs, s)
		}
	}
	hooks := append([]func(Event){}, b.onPublish...)
	b.mu.Unlock()

	// Persist to JSONL file
	_ = b.appendJSONL(ev)

	// Notify internal hooks
	for _, h := range hooks {
		h(ev)
	}

	// Non-blocking broadcast to live subscribers
	for _, s := range subs {
		s.send(ev)
	}

	return ev
}

// Subscribe returns a read-only event channel and an unsubscribe function.
// If workspaceID is empty, events from all workspaces are delivered.
func (b *Bus) Subscribe(workspaceID string) (<-chan Event, func()) {
	sub := &subscriber{
		id:          newEventID(),
		workspaceID: workspaceID,
		ch:          make(chan Event, 128),
	}
	b.mu.Lock()
	b.subscribers[sub.id] = sub
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		existing, ok := b.subscribers[sub.id]
		if ok {
			delete(b.subscribers, sub.id)
		}
		b.mu.Unlock()
		if ok {
			existing.close()
		}
	}
	return sub.ch, unsub
}

// History returns up to limit recent events for workspaceID.
// If in-memory history is empty, it falls back to reading the JSONL log on disk.
func (b *Bus) History(workspaceID string, limit int) []Event {
	if limit <= 0 {
		limit = 200
	}
	b.mu.RLock()
	if workspaceID == "" {
		var all []Event
		for _, evs := range b.history {
			all = append(all, evs...)
		}
		b.mu.RUnlock()
		if len(all) > limit {
			all = all[len(all)-limit:]
		}
		return all
	}
	mem := append([]Event(nil), b.history[workspaceID]...)
	b.mu.RUnlock()

	if len(mem) > 0 {
		if len(mem) > limit {
			return mem[len(mem)-limit:]
		}
		return mem
	}

	return b.readJSONL(workspaceID, limit)
}

// LogFilePath returns the JSONL log file path for a workspace.
func (b *Bus) LogFilePath(workspaceID string) string {
	return filepath.Join(b.logDir, sanitizeID(workspaceID)+".jsonl")
}

func (b *Bus) appendJSONL(ev Event) error {
	if b.logDir == "" {
		return nil
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	b.fileMu.Lock()
	defer b.fileMu.Unlock()

	if err := os.MkdirAll(b.logDir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(b.LogFilePath(ev.WorkspaceID), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

func (b *Bus) readJSONL(workspaceID string, limit int) []Event {
	path := b.LogFilePath(workspaceID)
	f, err := os.Open(path)
	if err != nil {
		return []Event{}
	}
	defer f.Close()

	var events []Event
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err == nil {
			events = append(events, ev)
		}
	}
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	if events == nil {
		return []Event{}
	}
	return events
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "global"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func newEventID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
