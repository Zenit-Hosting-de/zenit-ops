package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
)

// --- JSON-RPC 2.0 / MCP Wire Types ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type initializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ServerInfo      serverInfo         `json:"serverInfo"`
}

type serverCapabilities struct {
	Tools     struct{}       `json:"tools"`
	Resources struct{}       `json:"resources"`
	Prompts   map[string]any `json:"prompts"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolsListResult struct {
	Tools []mcpTool `json:"tools"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type callToolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError"`
}

type mcpResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourcesListResult struct {
	Resources []mcpResource `json:"resources"`
}

type readResourceParams struct {
	URI string `json:"uri"`
}

type resourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

type readResourceResult struct {
	Contents []resourceContent `json:"contents"`
}

type mcpPromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type mcpPrompt struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Arguments   []mcpPromptArgument `json:"arguments,omitempty"`
}

type promptsListResult struct {
	Prompts []mcpPrompt `json:"prompts"`
}

type getPromptParams struct {
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments,omitempty"`
}

type promptMessageContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type promptMessage struct {
	Role    string               `json:"role"`
	Content promptMessageContent `json:"content"`
}

type getPromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []promptMessage `json:"messages"`
}

type cancelNotificationParams struct {
	RequestID json.RawMessage `json:"requestId"`
	Reason    string          `json:"reason,omitempty"`
}

type inFlightRequest struct {
	cancel    context.CancelFunc
	cancelled atomic.Bool
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 requests from r and writes single-line
// JSON-RPC 2.0 responses to w until r reaches EOF or ctx is canceled.
// Tool and resource requests execute concurrently in bounded goroutines (max 16),
// stdout writes are serialized with a mutex, and notifications/cancelled cancels in-flight requests.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	if r == nil {
		return errors.New("input reader is required")
	}
	if w == nil {
		return errors.New("output writer is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	defer func() {
		s.mu.RLock()
		mgr := s.browser
		s.mu.RUnlock()
		if mgr != nil {
			_ = mgr.Close()
		}
	}()

	serveCtx, serveCancel := context.WithCancel(ctx)
	defer serveCancel()

	type scanResult struct {
		line string
		err  error
		eof  bool
	}

	lines := make(chan scanResult, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)
		for scanner.Scan() {
			lines <- scanResult{line: scanner.Text()}
		}
		if err := scanner.Err(); err != nil {
			lines <- scanResult{err: err}
			return
		}
		lines <- scanResult{eof: true}
	}()

	var (
		writeMu       sync.Mutex
		writeErrMu    sync.Mutex
		firstWriteErr error
		inFlightMu    sync.Mutex
		inFlight      = make(map[string]*inFlightRequest)
		sem           = make(chan struct{}, maxConcurrentMCPCalls)
		wg            sync.WaitGroup
	)

	getWriteErr := func() error {
		writeErrMu.Lock()
		defer writeErrMu.Unlock()
		return firstWriteErr
	}

	safeWrite := func(resp *rpcResponse) error {
		if resp == nil {
			return nil
		}
		writeMu.Lock()
		err := writeRPCResponse(w, resp)
		writeMu.Unlock()
		if err != nil {
			writeErrMu.Lock()
			if firstWriteErr == nil {
				firstWriteErr = err
			}
			writeErrMu.Unlock()
			serveCancel()
		}
		return err
	}

	cancelInFlight := func(rawParams json.RawMessage) {
		if len(bytes.TrimSpace(rawParams)) == 0 {
			return
		}
		var params cancelNotificationParams
		if err := json.Unmarshal(rawParams, &params); err != nil {
			return
		}
		key := canonicalRPCIDKey(params.RequestID)
		if key == "" {
			return
		}
		inFlightMu.Lock()
		entry, ok := inFlight[key]
		inFlightMu.Unlock()
		if ok && entry != nil {
			entry.cancelled.Store(true)
			entry.cancel()
		}
	}

	for {
		select {
		case <-serveCtx.Done():
			wg.Wait()
			if wErr := getWriteErr(); wErr != nil {
				return fmt.Errorf("write stdio response: %w", wErr)
			}
			return ctx.Err()

		case item, ok := <-lines:
			if !ok || item.eof {
				wg.Wait()
				if wErr := getWriteErr(); wErr != nil {
					return fmt.Errorf("write stdio response: %w", wErr)
				}
				return nil
			}
			if item.err != nil {
				serveCancel()
				wg.Wait()
				return fmt.Errorf("read stdio: %w", item.err)
			}
			trimmed := strings.TrimSpace(item.line)
			if trimmed == "" {
				continue
			}

			var req rpcRequest
			if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
				resp := &rpcResponse{
					JSONRPC: "2.0",
					ID:      json.RawMessage("null"),
					Error: &rpcError{
						Code:    errCodeParseError,
						Message: fmt.Sprintf("Parse error: %v", err),
					},
				}
				if wErr := safeWrite(resp); wErr != nil {
					wg.Wait()
					return fmt.Errorf("write stdio response: %w", wErr)
				}
				continue
			}

			method := strings.TrimSpace(req.Method)
			if method == "notifications/cancelled" {
				cancelInFlight(req.Params)
				continue
			}

			isNotification := isMissingID(req.ID)
			if isConcurrentMCPMethod(method) {
				if isNotification {
					continue
				}
				reqCtx, reqCancel := context.WithCancel(serveCtx)
				entry := &inFlightRequest{cancel: reqCancel}
				idKey := canonicalRPCIDKey(req.ID)
				if idKey != "" {
					inFlightMu.Lock()
					inFlight[idKey] = entry
					inFlightMu.Unlock()
				}

				reqCopy := req
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() {
						reqCancel()
						if idKey != "" {
							inFlightMu.Lock()
							if cur, exists := inFlight[idKey]; exists && cur == entry {
								delete(inFlight, idKey)
							}
							inFlightMu.Unlock()
						}
					}()

					select {
					case sem <- struct{}{}:
						defer func() { <-sem }()
					case <-reqCtx.Done():
						return
					}

					if entry.cancelled.Load() {
						return
					}

					resp := s.handleParsedRequest(reqCtx, reqCopy)
					if entry.cancelled.Load() || serveCtx.Err() != nil {
						return
					}
					_ = safeWrite(resp)
				}()
				continue
			}

			resp := s.handleParsedRequest(serveCtx, req)
			if resp == nil {
				continue
			}
			if wErr := safeWrite(resp); wErr != nil {
				wg.Wait()
				return fmt.Errorf("write stdio response: %w", wErr)
			}
		}
	}
}

func isConcurrentMCPMethod(method string) bool {
	switch method {
	case "tools/call", "resources/list", "resources/read", "prompts/list", "prompts/get":
		return true
	default:
		return false
	}
}

func canonicalRPCIDKey(id json.RawMessage) string {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err == nil {
		return buf.String()
	}
	return string(trimmed)
}

func writeRPCResponse(w io.Writer, resp *rpcResponse) error {
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	_, err = w.Write(raw)
	return err
}

func (s *Server) handleRawMessage(ctx context.Context, raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error: &rpcError{
				Code:    errCodeParseError,
				Message: fmt.Sprintf("Parse error: %v", err),
			},
		}
	}
	return s.handleParsedRequest(ctx, req)
}

func (s *Server) handleParsedRequest(ctx context.Context, req rpcRequest) *rpcResponse {
	isNotification := isMissingID(req.ID)
	method := strings.TrimSpace(req.Method)
	if method == "" {
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Error: &rpcError{
				Code:    errCodeInvalidRequest,
				Message: "Invalid Request: method is required",
			},
		}
	}

	switch method {
	case "initialize":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result: initializeResult{
				ProtocolVersion: protocolVersion,
				Capabilities: serverCapabilities{
					Prompts: map[string]any{},
				},
				ServerInfo: serverInfo{
					Name:    serverName,
					Version: s.version,
				},
			},
		}

	case "notifications/initialized", "initialized", "notifications/cancelled":
		// MCP client notification; never reply when no id is present.
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  struct{}{},
		}

	case "ping":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  struct{}{},
		}

	case "tools/list":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  s.buildToolsList(),
		}

	case "tools/call":
		if isNotification {
			return nil
		}
		var params callToolParams
		if len(bytes.TrimSpace(req.Params)) == 0 {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: tool name is required",
				},
			}
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: fmt.Sprintf("Invalid params: %v", err),
				},
			}
		}
		if strings.TrimSpace(params.Name) == "" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: tool name is required",
				},
			}
		}
		result := s.dispatchTool(ctx, strings.TrimSpace(params.Name), params.Arguments)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  result,
		}

	case "resources/list":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  s.buildResourcesList(),
		}

	case "resources/read":
		if isNotification {
			return nil
		}
		var params readResourceParams
		if len(bytes.TrimSpace(req.Params)) == 0 {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: uri is required",
				},
			}
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: fmt.Sprintf("Invalid params: %v", err),
				},
			}
		}
		uri := strings.TrimSpace(params.URI)
		if uri == "" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: uri is required",
				},
			}
		}
		res, rpcErr := s.readResource(ctx, uri)
		if rpcErr != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error:   rpcErr,
			}
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  res,
		}

	case "prompts/list":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  s.buildPromptsList(),
		}

	case "prompts/get":
		if isNotification {
			return nil
		}
		var params getPromptParams
		if len(bytes.TrimSpace(req.Params)) == 0 {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: prompt name is required",
				},
			}
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: fmt.Sprintf("Invalid params: %v", err),
				},
			}
		}
		promptName := strings.TrimSpace(params.Name)
		if promptName == "" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: prompt name is required",
				},
			}
		}
		res, rpcErr := s.getPrompt(promptName, params.Arguments)
		if rpcErr != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error:   rpcErr,
			}
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  res,
		}

	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Error: &rpcError{
				Code:    errCodeMethodNotFound,
				Message: fmt.Sprintf("Method not found: %s", method),
			},
		}
	}
}
