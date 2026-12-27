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
	"sync/atomic"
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

// EventFilter specifies optional predicates for SSE/WebSocket event stream filtering.
type EventFilter struct {
	WorkspaceID  string
	RunID        string
	LayerID      string
	Types        []EventType
	ExcludeTypes []EventType
	AgentName    string
}

// IsEmpty reports whether no filter predicates are configured.
func (f EventFilter) IsEmpty() bool {
	return strings.TrimSpace(f.WorkspaceID) == "" &&
		strings.TrimSpace(f.RunID) == "" &&
		strings.TrimSpace(f.LayerID) == "" &&
		len(f.Types) == 0 &&
		len(f.ExcludeTypes) == 0 &&
		strings.TrimSpace(f.AgentName) == ""
}

// Matches evaluates whether ev satisfies all configured predicates in f.
func (f EventFilter) Matches(ev Event) bool {
	return MatchesFilter(ev, f)
}

// MatchesFilter returns true when ev satisfies every non-empty predicate in filter.
func MatchesFilter(ev Event, filter EventFilter) bool {
	if wantWS := strings.TrimSpace(filter.WorkspaceID); wantWS != "" {
		if strings.TrimSpace(ev.WorkspaceID) != wantWS {
			return false
		}
	}

	if wantRun := strings.TrimSpace(filter.RunID); wantRun != "" {
		runID := strings.TrimSpace(ev.RunID)
		if runID == "" {
			runID = eventDataString(ev.Data, "pipelineRunId")
		}
		if runID == "" {
			runID = eventDataString(ev.Data, "runId")
		}
		if runID != wantRun {
			return false
		}
	}

	if wantLayer := strings.TrimSpace(filter.LayerID); wantLayer != "" {
		layerID := eventDataString(ev.Data, "layerId")
		if !strings.EqualFold(layerID, wantLayer) {
			return false
		}
	}

	if wantAgent := strings.TrimSpace(filter.AgentName); wantAgent != "" {
		if !strings.EqualFold(strings.TrimSpace(ev.AgentName), wantAgent) {
			return false
		}
	}

	if len(filter.Types) > 0 {
		hasFilter := false
		matched := false
		for _, t := range filter.Types {
			trimmed := strings.TrimSpace(string(t))
			if trimmed == "" {
				continue
			}
			hasFilter = true
			if strings.EqualFold(string(ev.Type), trimmed) {
				matched = true
				break
			}
		}
		if hasFilter && !matched {
			return false
		}
	}

	for _, ex := range filter.ExcludeTypes {
		trimmed := strings.TrimSpace(string(ex))
		if trimmed != "" && strings.EqualFold(string(ev.Type), trimmed) {
			return false
		}
	}

	return true
}

// ParseEventTypes parses a comma-separated list of event types into normalized EventTypes.
func ParseEventTypes(csv string) []EventType {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	parts := strings.Split(csv, ",")
	out := make([]EventType, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.ToLower(strings.TrimSpace(p)); trimmed != "" {
			out = append(out, EventType(trimmed))
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func eventDataString(data map[string]any, key string) string {
	if len(data) == 0 {
		return ""
	}
	v, ok := data[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

type subscriber struct {
	mu          sync.Mutex
	closed      bool
	id          string
	workspaceID string // empty means all workspaces
	ch          chan Event
	dropped     atomic.Uint64
}

func (s *subscriber) send(ev Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.ch <- ev:
		return false
	default:
		// Drop oldest event for slow subscriber instead of blocking the bus
		dropped := false
		select {
		case <-s.ch:
			dropped = true
		default:
		}
		select {
		case s.ch <- ev:
		default:
			dropped = true
		}
		if dropped {
			s.dropped.Add(1)
		}
		return dropped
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

// SubHandle wraps a live Bus subscription with per-subscriber drop statistics.
type SubHandle struct {
	Events <-chan Event
	sub    *subscriber
	unsub  func()
}

// DroppedCount returns the number of events dropped for this subscriber because its buffer filled up.
func (h *SubHandle) DroppedCount() uint64 {
	if h == nil || h.sub == nil {
		return 0
	}
	return h.sub.dropped.Load()
}

// Close unsubscribes from the bus and closes the underlying channel (idempotent).
func (h *SubHandle) Close() {
	if h != nil && h.unsub != nil {
		h.unsub()
	}
}

// Bus is the central typed event broker with live pub/sub and size-bounded JSONL log persistence.
type Bus struct {
	mu           sync.RWMutex
	logDir       string
	maxHistory   int
	maxLogBytes  int64
	history      map[string][]Event
	subscribers  map[string]*subscriber
	fileMu       sync.RWMutex
	onPublish    []func(Event)
	totalDropped atomic.Uint64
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

// DroppedCount returns the total number of events dropped across all slow subscribers since bus creation.
func (b *Bus) DroppedCount() uint64 {
	if b == nil {
		return 0
	}
	return b.totalDropped.Load()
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
	ev.Message = redactEventText(ev.Message)
	if len(ev.Data) > 0 {
		ev.Data = redactEventData(ev.Data)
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
		if s.send(ev) {
			b.totalDropped.Add(1)
		}
	}

	return ev
}

// Subscribe returns a read-only event channel and an unsubscribe function.
// If workspaceID is empty, events from all workspaces are delivered.
func (b *Bus) Subscribe(workspaceID string) (<-chan Event, func()) {
	h := b.SubscribeWithStats(workspaceID)
	return h.Events, h.Close
}

// SubscribeWithStats returns a SubHandle providing the live event channel, idempotent Close,
// and per-subscriber DroppedCount tracking for reliable SSE/WebSocket backpressure reporting.
func (b *Bus) SubscribeWithStats(workspaceID string) *SubHandle {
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
	return &SubHandle{
		Events: sub.ch,
		sub:    sub,
		unsub:  unsub,
	}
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

// HistorySince returns buffered events for workspaceID (or all workspaces when workspaceID is empty)
// strictly after sinceID, capped to the most recent limit events.
// When sinceID is empty or not found in memory or persisted JSONL logs, the last limit events are returned.
func (b *Bus) HistorySince(workspaceID, sinceID string, limit int) []Event {
	if limit <= 0 {
		limit = 200
	}
	wsID := strings.TrimSpace(workspaceID)
	sinceID = strings.TrimSpace(sinceID)
	if sinceID == "" {
		res := b.History(wsID, limit)
		if res == nil {
			return []Event{}
		}
		return res
	}

	b.mu.RLock()
	var mem []Event
	if wsID == "" {
		for _, evs := range b.history {
			mem = append(mem, evs...)
		}
	} else {
		mem = append([]Event(nil), b.history[wsID]...)
	}
	maxHist := b.maxHistory
	b.mu.RUnlock()

	if wsID == "" || !isMonotonicTimestamps(mem) {
		sortEventsAscending(mem)
	}
	if after, found := sliceEventsAfterID(mem, sinceID, limit); found {
		return after
	}

	readWindow := max(maxHist*2, limit*2)
	if readWindow < 1000 {
		readWindow = 1000
	}
	var disk []Event
	if wsID == "" {
		disk = b.readAllDiskJSONL(readWindow)
	} else {
		disk = b.readJSONL(wsID, readWindow)
	}
	merged := mergeUniqueEvents(disk, mem, len(disk)+len(mem)+1)
	if after, found := sliceEventsAfterID(merged, sinceID, limit); found {
		return after
	}

	if len(merged) > limit {
		out := make([]Event, limit)
		copy(out, merged[len(merged)-limit:])
		return out
	}
	if merged == nil {
		return []Event{}
	}
	return merged
}

func sliceEventsAfterID(evs []Event, sinceID string, limit int) ([]Event, bool) {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].ID == sinceID {
			after := evs[i+1:]
			if len(after) > limit {
				after = after[len(after)-limit:]
			}
			out := make([]Event, len(after))
			copy(out, after)
			return out, true
		}
	}
	return nil, false
}

func isMonotonicTimestamps(evs []Event) bool {
	for i := 1; i < len(evs); i++ {
		if evs[i].Timestamp.Before(evs[i-1].Timestamp) {
			return false
		}
	}
	return true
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
