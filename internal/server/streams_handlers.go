package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

var eventWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     checkWebSocketOrigin,
}

// --- Live Event Bus Streams (WebSocket + SSE) ---

func parseEventFilter(r *http.Request) bus.EventFilter {
	q := r.URL.Query()
	agent := strings.TrimSpace(q.Get("agent"))
	if agent == "" {
		agent = strings.TrimSpace(q.Get("agentName"))
	}
	return bus.EventFilter{
		WorkspaceID:  strings.TrimSpace(q.Get("workspaceId")),
		RunID:        strings.TrimSpace(q.Get("runId")),
		LayerID:      strings.TrimSpace(q.Get("layerId")),
		Types:        bus.ParseEventTypes(q.Get("types")),
		ExcludeTypes: bus.ParseEventTypes(q.Get("excludeTypes")),
		AgentName:    agent,
	}
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	filter := parseEventFilter(r)
	wsID := filter.WorkspaceID
	sinceID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("lastEventId"))
	}
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("sinceId"))
	}

	tailLimit := 0
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if n, err := strconv.Atoi(rawTail); err == nil && n > 0 {
			if n > 500 {
				n = 500
			}
			tailLimit = n
		}
	}

	upgrader := eventWSUpgrader
	upgrader.CheckOrigin = s.checkWebSocketOrigin
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(64 * 1024)

	// Subscribe first so live events published during history replay cannot be missed.
	ch, unsub := s.deps.Bus.Subscribe(wsID)
	defer unsub()

	// Drain client pings / detect disconnect
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	seen := make(map[string]struct{})
	if sinceID != "" || tailLimit > 0 {
		fetchLimit := 500
		if tailLimit > 0 && sinceID == "" {
			fetchLimit = tailLimit
			if !filter.IsEmpty() && fetchLimit < 500 {
				fetchLimit = min(max(tailLimit*4, 200), 500)
			}
		}
		history := s.deps.Bus.HistorySince(wsID, sinceID, fetchLimit)
		matched := make([]bus.Event, 0, len(history))
		for _, ev := range history {
			if !filter.IsEmpty() && !bus.MatchesFilter(ev, filter) {
				continue
			}
			matched = append(matched, ev)
		}
		if tailLimit > 0 && len(matched) > tailLimit {
			matched = matched[len(matched)-tailLimit:]
		}
		for _, ev := range matched {
			if ev.ID != "" {
				seen[ev.ID] = struct{}{}
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		}
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-closed:
			return
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !filter.IsEmpty() && !bus.MatchesFilter(ev, filter) {
				continue
			}
			if ev.ID != "" {
				if _, dup := seen[ev.ID]; dup {
					continue
				}
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	filter := parseEventFilter(r)
	wsID := filter.WorkspaceID

	sinceID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("lastEventId"))
	}
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("sinceId"))
	}

	tailLimit := 0
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if n, err := strconv.Atoi(rawTail); err == nil && n > 0 {
			if n > 500 {
				n = 500
			}
			tailLimit = n
		}
	}

	// Subscribe first so live events published during history replay cannot be missed.
	ch, unsub := s.deps.Bus.Subscribe(wsID)
	defer unsub()

	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	writeEvent := func(ev bus.Event) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		evType := strings.TrimSpace(string(ev.Type))
		if evType == "" {
			evType = "message"
		}
		if ev.ID != "" {
			_, _ = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID, evType, data)
		} else {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evType, data)
		}
		flusher.Flush()
	}

	seen := make(map[string]struct{})
	if sinceID != "" || tailLimit > 0 {
		fetchLimit := 500
		if tailLimit > 0 && sinceID == "" {
			fetchLimit = tailLimit
			if !filter.IsEmpty() && fetchLimit < 500 {
				fetchLimit = min(max(tailLimit*4, 200), 500)
			}
		}
		history := s.deps.Bus.HistorySince(wsID, sinceID, fetchLimit)
		matched := make([]bus.Event, 0, len(history))
		for _, ev := range history {
			if !bus.MatchesFilter(ev, filter) {
				continue
			}
			matched = append(matched, ev)
		}
		if tailLimit > 0 && len(matched) > tailLimit {
			matched = matched[len(matched)-tailLimit:]
		}
		for _, ev := range matched {
			if ev.ID != "" {
				seen[ev.ID] = struct{}{}
			}
			writeEvent(ev)
		}
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !bus.MatchesFilter(ev, filter) {
				continue
			}
			if ev.ID != "" {
				if _, dup := seen[ev.ID]; dup {
					continue
				}
			}
			writeEvent(ev)
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
