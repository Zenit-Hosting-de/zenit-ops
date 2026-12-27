package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// --- Low-level CDP WebSocket session ---

type cdpRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpMessage struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

type cdpSession struct {
	cmd         *exec.Cmd
	userDataDir string
	ws          *websocket.Conn
	onEvent     func(sess *cdpSession, method string, params json.RawMessage)

	writeMu   sync.Mutex
	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[int64]chan cdpMessage

	loadMu      sync.Mutex
	loadWaiters map[chan struct{}]struct{}

	done      chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
}

func startCDPSession(
	ctx context.Context,
	bin string,
	width, height int,
	onEvent func(sess *cdpSession, method string, params json.RawMessage),
) (*cdpSession, error) {
	userDataDir, err := os.MkdirTemp("", "zenit-browser-*")
	if err != nil {
		return nil, fmt.Errorf("create temp user-data-dir: %w", err)
	}

	args := []string{
		"--headless=new",
		"--no-sandbox",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-default-apps",
		"--disable-sync",
		"--no-first-run",
		"--mute-audio",
		"--remote-debugging-port=0",
		"--user-data-dir=" + userDataDir,
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"about:blank",
	}

	cmd := exec.Command(bin, args...)
	cmd.Stdout = io.Discard
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(userDataDir)
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(userDataDir)
		return nil, fmt.Errorf("launch browser %q: %w", bin, err)
	}

	cleanupLaunch := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		_ = os.RemoveAll(userDataDir)
	}

	wsURLCh := make(chan string, 1)
	stderrTailCh := make(chan string, 1)

	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		var tail []string
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if !found {
				if m := reDevToolsWS.FindStringSubmatch(line); len(m) == 2 {
					found = true
					wsURLCh <- m[1]
				} else {
					if len(tail) >= 10 {
						tail = tail[1:]
					}
					tail = append(tail, line)
				}
			}
		}
		if !found {
			stderrTailCh <- strings.Join(tail, "\n")
		}
	}()

	startCtx, cancel := context.WithTimeout(ctx, cdpStartupTimeout)
	defer cancel()

	var browserWS string
	select {
	case browserWS = <-wsURLCh:
	case tail := <-stderrTailCh:
		cleanupLaunch()
		return nil, fmt.Errorf("browser exited before DevTools became ready: %s", strings.TrimSpace(tail))
	case <-startCtx.Done():
		cleanupLaunch()
		return nil, fmt.Errorf("timed out waiting for browser DevTools URL: %w", startCtx.Err())
	}

	parsedWS, err := url.Parse(browserWS)
	if err != nil || parsedWS.Host == "" {
		cleanupLaunch()
		return nil, fmt.Errorf("invalid DevTools WebSocket URL %q", browserWS)
	}

	pageWS, err := discoverPageTargetWS(startCtx, parsedWS.Host)
	if err != nil {
		cleanupLaunch()
		return nil, err
	}

	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
	}
	wsConn, _, err := dialer.DialContext(startCtx, pageWS, nil)
	if err != nil {
		cleanupLaunch()
		return nil, fmt.Errorf("connect CDP WebSocket %q: %w", pageWS, err)
	}

	sess := &cdpSession{
		cmd:         cmd,
		userDataDir: userDataDir,
		ws:          wsConn,
		onEvent:     onEvent,
		pending:     make(map[int64]chan cdpMessage),
		loadWaiters: make(map[chan struct{}]struct{}),
		done:        make(chan struct{}),
	}

	go sess.readLoop()
	return sess, nil
}

func discoverPageTargetWS(ctx context.Context, host string) (string, error) {
	listURL := fmt.Sprintf("http://%s/json/list", host)
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(15 * time.Second)

	type targetInfo struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				var targets []targetInfo
				if json.Unmarshal(body, &targets) == nil {
					for _, t := range targets {
						if t.Type == "page" && t.WebSocketDebuggerURL != "" {
							return t.WebSocketDebuggerURL, nil
						}
					}
				}
			}
		}

		if time.Now().After(deadline) {
			// Fallback: ask Chrome to open a new page target.
			newURL := fmt.Sprintf("http://%s/json/new?about:blank", host)
			for _, method := range []string{http.MethodPut, http.MethodGet} {
				nreq, nerr := http.NewRequestWithContext(ctx, method, newURL, nil)
				if nerr != nil {
					continue
				}
				nresp, nerr := client.Do(nreq)
				if nerr != nil {
					continue
				}
				body, _ := io.ReadAll(nresp.Body)
				_ = nresp.Body.Close()
				var created targetInfo
				if json.Unmarshal(body, &created) == nil && created.WebSocketDebuggerURL != "" {
					return created.WebSocketDebuggerURL, nil
				}
			}
			return "", fmt.Errorf("no CDP page target found at %s within 5s", listURL)
		}

		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		}
	}
}

func (s *cdpSession) readLoop() {
	defer func() {
		s.closed.Store(true)
		s.pendingMu.Lock()
		for id, ch := range s.pending {
			close(ch)
			delete(s.pending, id)
		}
		s.pendingMu.Unlock()
		close(s.done)
	}()

	for {
		_, data, err := s.ws.ReadMessage()
		if err != nil {
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		if msg.ID != 0 {
			s.pendingMu.Lock()
			ch, ok := s.pending[msg.ID]
			if ok {
				delete(s.pending, msg.ID)
			}
			s.pendingMu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}

		if msg.Method == "Page.loadEventFired" {
			s.notifyLoadWaiters()
		}
		if s.onEvent != nil && msg.Method != "" {
			s.onEvent(s, msg.Method, msg.Params)
		}
	}
}

func (s *cdpSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if s.isClosed() {
		return nil, errors.New("browser CDP session is closed")
	}

	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, cdpDefaultCallTimeout)
		defer cancel()
	}

	id := s.nextID.Add(1)
	ch := make(chan cdpMessage, 1)

	s.pendingMu.Lock()
	if s.isClosed() {
		s.pendingMu.Unlock()
		return nil, errors.New("browser CDP session is closed")
	}
	s.pending[id] = ch
	s.pendingMu.Unlock()

	s.writeMu.Lock()
	err := s.ws.WriteJSON(cdpRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
	s.writeMu.Unlock()
	if err != nil {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, fmt.Errorf("cdp send %s: %w", method, err)
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("cdp session closed waiting for %s", method)
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("cdp %s error (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, nil
	case <-callCtx.Done():
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, fmt.Errorf("cdp %s canceled: %w", method, callCtx.Err())
	case <-s.done:
		return nil, fmt.Errorf("cdp session closed during %s", method)
	}
}

func (s *cdpSession) addLoadWaiter() chan struct{} {
	ch := make(chan struct{}, 1)
	s.loadMu.Lock()
	s.loadWaiters[ch] = struct{}{}
	s.loadMu.Unlock()
	return ch
}

func (s *cdpSession) removeLoadWaiter(ch chan struct{}) {
	s.loadMu.Lock()
	delete(s.loadWaiters, ch)
	s.loadMu.Unlock()
}

func (s *cdpSession) notifyLoadWaiters() {
	s.loadMu.Lock()
	for ch := range s.loadWaiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.loadMu.Unlock()
}

func (s *cdpSession) isClosed() bool {
	return s.closed.Load()
}

func (s *cdpSession) close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		if s.ws != nil {
			s.writeMu.Lock()
			_ = s.ws.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
				time.Now().Add(500*time.Millisecond),
			)
			closeErr = s.ws.Close()
			s.writeMu.Unlock()
		}

		// Wait briefly for readLoop to finish.
		select {
		case <-s.done:
		case <-time.After(1 * time.Second):
		}

		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
			_ = s.cmd.Wait()
		}

		if s.userDataDir != "" {
			_ = os.RemoveAll(s.userDataDir)
		}
	})
	return closeErr
}
