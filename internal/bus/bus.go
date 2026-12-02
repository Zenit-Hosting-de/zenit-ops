package bus

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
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

	defaultMaxLogBytes int64 = 5 * 1024 * 1024 // 5 MiB per workspace JSONL log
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

// Bus is the central typed event broker with live pub/sub and size-bounded JSONL log persistence.
type Bus struct {
	mu          sync.RWMutex
	logDir      string
	maxHistory  int
	maxLogBytes int64
	history     map[string][]Event
	subscribers map[string]*subscriber
	fileMu      sync.RWMutex
	onPublish   []func(Event)
}

// New creates a new EventBus writing JSONL logs into logDir (with 5 MiB rotation keeping .1 backup).
func New(logDir string) *Bus {
	_ = os.MkdirAll(logDir, 0o755)
	return &Bus{
		logDir:      logDir,
		maxHistory:  500,
		maxLogBytes: defaultMaxLogBytes,
		history:     make(map[string][]Event),
		subscribers: make(map[string]*subscriber),
	}
}

// SetMaxLogBytes configures the per-workspace JSONL rotation size threshold in bytes.
// Values <= 0 disable size-based rotation.
func (b *Bus) SetMaxLogBytes(maxBytes int64) {
	b.fileMu.Lock()
	b.maxLogBytes = maxBytes
	b.fileMu.Unlock()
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

	// Persist to JSONL file (with automatic size-bounded rotation)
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

// History returns up to limit recent events sorted by Timestamp ascending.
// When workspaceID is empty, events across all workspaces are merged and sorted by Timestamp ascending.
// Whenever in-memory history holds fewer than limit events, persisted JSONL logs on disk (including .1
// rotated backups) are read to supplement the result without duplicates.
func (b *Bus) History(workspaceID string, limit int) []Event {
	if limit <= 0 {
		limit = 200
	}

	b.mu.RLock()
	if workspaceID == "" {
		var mem []Event
		for _, evs := range b.history {
			mem = append(mem, evs...)
		}
		b.mu.RUnlock()

		if len(mem) >= limit {
			sortEventsAscending(mem)
			return mem[len(mem)-limit:]
		}
		disk := b.readAllDiskJSONL(limit)
		return mergeUniqueEvents(disk, mem, limit)
	}

	mem := append([]Event(nil), b.history[workspaceID]...)
	b.mu.RUnlock()

	if len(mem) >= limit {
		sortEventsAscending(mem)
		return mem[len(mem)-limit:]
	}

	disk := b.readJSONL(workspaceID, limit)
	return mergeUniqueEvents(disk, mem, limit)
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

	logPath := b.LogFilePath(ev.WorkspaceID)
	if b.maxLogBytes > 0 {
		if info, statErr := os.Stat(logPath); statErr == nil && info.Size() > 0 && info.Size()+int64(len(line)) > b.maxLogBytes {
			backupPath := logPath + ".1"
			_ = os.Remove(backupPath)
			_ = os.Rename(logPath, backupPath)
		}
	}

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

func (b *Bus) readAllDiskJSONL(limit int) []Event {
	if b.logDir == "" {
		return []Event{}
	}

	b.fileMu.RLock()
	defer b.fileMu.RUnlock()

	entries, err := os.ReadDir(b.logDir)
	if err != nil {
		return []Event{}
	}

	var all []Event
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(b.logDir, e.Name())
		evs := readJSONLWithBackupLocked(path, limit)
		all = append(all, evs...)
	}
	return all
}

func (b *Bus) readJSONL(workspaceID string, limit int) []Event {
	if b.logDir == "" {
		return []Event{}
	}
	b.fileMu.RLock()
	defer b.fileMu.RUnlock()

	return readJSONLWithBackupLocked(b.LogFilePath(workspaceID), limit)
}

func readJSONLWithBackupLocked(path string, limit int) []Event {
	active := readJSONLFile(path)
	if len(active) >= limit {
		return active[len(active)-limit:]
	}
	backup := readJSONLFile(path + ".1")
	if len(backup) == 0 {
		if active == nil {
			return []Event{}
		}
		return active
	}
	combined := make([]Event, 0, len(backup)+len(active))
	combined = append(combined, backup...)
	combined = append(combined, active...)
	if len(combined) > limit {
		combined = combined[len(combined)-limit:]
	}
	return combined
}

func readJSONLFile(path string) []Event {
	f, err := os.Open(path)
	if err != nil {
		return nil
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
	return events
}

func mergeUniqueEvents(diskEvs, memEvs []Event, limit int) []Event {
	seen := make(map[string]struct{}, len(diskEvs)+len(memEvs))
	merged := make([]Event, 0, len(diskEvs)+len(memEvs))

	// Prefer in-memory events first when deduplicating by ID, then append non-duplicate disk events.
	for _, ev := range memEvs {
		if ev.ID != "" {
			if _, ok := seen[ev.ID]; ok {
				continue
			}
			seen[ev.ID] = struct{}{}
		}
		merged = append(merged, ev)
	}
	for _, ev := range diskEvs {
		if ev.ID != "" {
			if _, ok := seen[ev.ID]; ok {
				continue
			}
			seen[ev.ID] = struct{}{}
		}
		merged = append(merged, ev)
	}

	sortEventsAscending(merged)
	if len(merged) > limit {
		merged = merged[len(merged)-limit:]
	}
	return merged
}

func sortEventsAscending(evs []Event) {
	sort.SliceStable(evs, func(i, j int) bool {
		if !evs[i].Timestamp.Equal(evs[j].Timestamp) {
			return evs[i].Timestamp.Before(evs[j].Timestamp)
		}
		return evs[i].ID < evs[j].ID
	})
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
