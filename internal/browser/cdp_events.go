package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

// ConsoleLogs returns a copy of captured console entries (up to 200 most recent).
func (m *Manager) ConsoleLogs() []ConsoleEntry {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()

	out := make([]ConsoleEntry, len(m.consoleLogs))
	copy(out, m.consoleLogs)
	return out
}

// NetworkErrors returns a copy of captured HTTP >= 400 responses and failed network requests (up to 200 most recent).
func (m *Manager) NetworkErrors() []NetworkError {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()

	out := make([]NetworkError, len(m.networkErrors))
	copy(out, m.networkErrors)
	return out
}

// ClearLogs clears the captured console log and network error ring buffers.
func (m *Manager) ClearLogs() {
	m.stateMu.Lock()
	m.consoleLogs = m.consoleLogs[:0]
	m.networkErrors = m.networkErrors[:0]
	m.reqMeta = make(map[string]trackedRequest, 64)
	m.pendingErrBodies = make(map[string]int64, 16)
	m.docStatus = 0
	m.stateMu.Unlock()
}

func (m *Manager) appendConsole(entry ConsoleEntry) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	if len(m.consoleLogs) >= maxLogEntries {
		copy(m.consoleLogs, m.consoleLogs[1:])
		m.consoleLogs[len(m.consoleLogs)-1] = entry
		return
	}
	m.consoleLogs = append(m.consoleLogs, entry)
}

func (m *Manager) appendNetworkError(entry NetworkError) int64 {
	seq := m.netErrSeq.Add(1)
	entry.seq = seq

	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	if len(m.networkErrors) >= maxLogEntries {
		copy(m.networkErrors, m.networkErrors[1:])
		m.networkErrors[len(m.networkErrors)-1] = entry
		return seq
	}
	m.networkErrors = append(m.networkErrors, entry)
	return seq
}

func (m *Manager) waitPendingErrorBodies(ctx context.Context, maxWait time.Duration) {
	if m == nil || m.pendingBodies.Load() <= 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		m.errBodyWG.Wait()
		close(done)
	}()
	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
	}
}

func (m *Manager) fetchErrorResponseBody(sess *cdpSession, requestID string, errSeq int64) {
	defer m.errBodyWG.Done()
	defer m.pendingBodies.Add(-1)

	if sess == nil || sess.isClosed() || requestID == "" {
		return
	}
	fetchCtx, cancel := context.WithTimeout(context.Background(), errBodyFetchTimeout)
	defer cancel()

	resRaw, err := sess.call(fetchCtx, "Network.getResponseBody", map[string]any{
		"requestId": requestID,
	})
	if err != nil || len(resRaw) == 0 {
		return
	}

	var bodyResp struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := json.Unmarshal(resRaw, &bodyResp); err != nil || bodyResp.Body == "" {
		return
	}

	rawBody := bodyResp.Body
	if bodyResp.Base64Encoded {
		decoded, decErr := base64.StdEncoding.DecodeString(bodyResp.Body)
		if decErr != nil || !utf8.Valid(decoded) || strings.IndexByte(string(decoded), 0) >= 0 {
			return
		}
		rawBody = string(decoded)
	} else if strings.IndexByte(rawBody, 0) >= 0 {
		return
	}

	bounded := truncateUTF8Bytes(rawBody, maxErrorResponseBodyBytes)
	if bounded == "" {
		return
	}

	m.stateMu.Lock()
	for i := range m.networkErrors {
		if m.networkErrors[i].seq == errSeq {
			m.networkErrors[i].ResponseBody = bounded
			break
		}
	}
	m.stateMu.Unlock()
}

func isTextualErrorMime(mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if mt == "" {
		return true
	}
	if strings.HasPrefix(mt, "text/") {
		return true
	}
	switch mt {
	case "application/json", "application/problem+json", "application/xml",
		"application/xhtml+xml", "application/javascript", "application/ecmascript",
		"application/x-www-form-urlencoded", "application/graphql-response+json":
		return true
	}
	if strings.HasSuffix(mt, "+json") || strings.HasSuffix(mt, "+xml") {
		return true
	}
	return false
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const ellipsis = "…"
	if maxBytes <= len(ellipsis) {
		return s[:maxBytes]
	}
	limit := maxBytes - len(ellipsis)
	cut := 0
	for i := range s {
		if i > limit {
			break
		}
		cut = i
	}
	if cut == 0 && len(s) > 0 {
		// Single rune larger than limit.
		return ellipsis
	}
	// Advance cut by the rune at cut if it still fits within limit.
	if r, size := utf8.DecodeRuneInString(s[cut:]); r != utf8.RuneError && cut+size <= limit {
		cut += size
	}
	return s[:cut] + ellipsis
}

func (m *Manager) handleCDPEvent(sess *cdpSession, method string, params json.RawMessage) {
	switch method {
	case "Runtime.consoleAPICalled":
		var ev struct {
			Type string `json:"type"`
			Args []struct {
				Type                string          `json:"type"`
				Value               json.RawMessage `json:"value"`
				Description         string          `json:"description"`
				UnserializableValue string          `json:"unserializableValue"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		parts := make([]string, 0, len(ev.Args))
		for _, arg := range ev.Args {
			switch {
			case len(arg.Value) > 0:
				var str string
				if err := json.Unmarshal(arg.Value, &str); err == nil {
					parts = append(parts, str)
				} else {
					parts = append(parts, string(arg.Value))
				}
			case arg.Description != "":
				parts = append(parts, arg.Description)
			case arg.UnserializableValue != "":
				parts = append(parts, arg.UnserializableValue)
			case arg.Type != "":
				parts = append(parts, arg.Type)
			}
		}

		level := strings.ToLower(ev.Type)
		switch level {
		case "warning":
			level = "warn"
		case "assert", "error":
			level = "error"
		case "info", "debug", "log":
		default:
			level = "log"
		}

		entry := ConsoleEntry{
			Level:     level,
			Text:      strings.Join(parts, " "),
			Timestamp: time.Now().UTC(),
		}
		if ev.StackTrace != nil && len(ev.StackTrace.CallFrames) > 0 {
			entry.URL = ev.StackTrace.CallFrames[0].URL
			entry.Line = ev.StackTrace.CallFrames[0].LineNumber + 1
		}
		m.appendConsole(entry)

	case "Runtime.exceptionThrown":
		var ev struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		msg := ev.ExceptionDetails.Text
		if ev.ExceptionDetails.Exception != nil && ev.ExceptionDetails.Exception.Description != "" {
			msg = ev.ExceptionDetails.Exception.Description
		}
		m.appendConsole(ConsoleEntry{
			Level:     "error",
			Text:      msg,
			URL:       ev.ExceptionDetails.URL,
			Line:      ev.ExceptionDetails.LineNumber + 1,
			Timestamp: time.Now().UTC(),
		})

	case "Network.requestWillBeSent":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.RequestID == "" {
			return
		}
		m.stateMu.Lock()
		if len(m.reqMeta) >= maxTrackedRequests {
			m.reqMeta = make(map[string]trackedRequest, 64)
		}
		m.reqMeta[ev.RequestID] = trackedRequest{
			URL:          ev.Request.URL,
			Method:       ev.Request.Method,
			ResourceType: ev.Type,
		}
		m.stateMu.Unlock()

	case "Network.responseReceived":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
				MimeType   string `json:"mimeType"`
			} `json:"response"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		m.stateMu.Lock()
		meta := m.reqMeta[ev.RequestID]
		if ev.Type == "Document" && ev.Response.Status > 0 {
			m.docStatus = ev.Response.Status
		}
		m.stateMu.Unlock()

		if ev.Response.Status >= 400 {
			reqURL := ev.Response.URL
			if reqURL == "" {
				reqURL = meta.URL
			}
			resType := ev.Type
			if resType == "" {
				resType = meta.ResourceType
			}
			errSeq := m.appendNetworkError(NetworkError{
				URL:          reqURL,
				Method:       meta.Method,
				Status:       ev.Response.Status,
				ErrorText:    ev.Response.StatusText,
				ResourceType: resType,
				Timestamp:    time.Now().UTC(),
			})
			if ev.RequestID != "" && isTextualErrorMime(ev.Response.MimeType) {
				m.stateMu.Lock()
				if m.pendingErrBodies == nil || len(m.pendingErrBodies) >= maxTrackedRequests {
					m.pendingErrBodies = make(map[string]int64, 16)
				}
				m.pendingErrBodies[ev.RequestID] = errSeq
				m.stateMu.Unlock()
			}
		}

	case "Network.loadingFinished":
		var ev struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.RequestID == "" {
			return
		}
		m.stateMu.Lock()
		errSeq, ok := m.pendingErrBodies[ev.RequestID]
		if ok {
			delete(m.pendingErrBodies, ev.RequestID)
		}
		m.stateMu.Unlock()
		if ok && sess != nil {
			m.lifecycleMu.Lock()
			if !m.closing && !sess.isClosed() {
				m.pendingBodies.Add(1)
				m.errBodyWG.Add(1)
				go m.fetchErrorResponseBody(sess, ev.RequestID, errSeq)
			}
			m.lifecycleMu.Unlock()
		}

	case "Network.loadingFailed":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			ErrorText string `json:"errorText"`
			Canceled  bool   `json:"canceled"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		m.stateMu.Lock()
		meta := m.reqMeta[ev.RequestID]
		delete(m.pendingErrBodies, ev.RequestID)
		m.stateMu.Unlock()

		if ev.Canceled {
			return
		}

		resType := ev.Type
		if resType == "" {
			resType = meta.ResourceType
		}
		m.appendNetworkError(NetworkError{
			URL:          meta.URL,
			Method:       meta.Method,
			Status:       0,
			ErrorText:    ev.ErrorText,
			ResourceType: resType,
			Timestamp:    time.Now().UTC(),
		})
	}
}
