package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func callWave2JSON(t *testing.T, srv *Server, tool string, args map[string]any) map[string]any {
	t.Helper()
	var raw json.RawMessage
	if len(args) == 0 {
		raw = json.RawMessage("{}")
	} else {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal args for %s: %v", tool, err)
		}
		raw = b
	}
	res := srv.dispatchTool(context.Background(), tool, raw)
	if res.IsError {
		msg := ""
		if len(res.Content) > 0 {
			msg = res.Content[0].Text
		}
		t.Fatalf("%s returned unexpected error: %s", tool, msg)
	}
	if len(res.Content) == 0 {
		t.Fatalf("%s returned empty content", tool)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("decode JSON from %s: %v\nraw:\n%s", tool, err, res.Content[0].Text)
	}
	return out
}

func TestServeStdioConcurrencyAndCancellation(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	req1Started := make(chan struct{})
	req1Release := make(chan struct{})
	cancelStarted := make(chan struct{})
	cancelObserved := make(chan struct{})

	var activeCount atomic.Int32
	var maxObserved atomic.Int32

	srv.testToolHook = func(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
		switch name {
		case "test_block_one":
			close(req1Started)
			select {
			case <-req1Release:
				return toolSuccess("req1-done"), true
			case <-ctx.Done():
				return toolError("req1-canceled"), true
			}
		case "test_fast_two":
			return toolSuccess("req2-fast"), true
		case "test_cancellable":
			close(cancelStarted)
			<-ctx.Done()
			close(cancelObserved)
			return toolError("canceled"), true
		case "test_bounded":
			cur := activeCount.Add(1)
			for {
				prev := maxObserved.Load()
				if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			activeCount.Add(-1)
			return toolSuccess("bounded-ok"), true
		default:
			return callToolResult{}, false
		}
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.ServeStdio(ctx, inR, outW)
		_ = outW.Close()
	}()

	sendLine := func(v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal req: %v", err)
		}
		if _, err := inW.Write(append(raw, '\n')); err != nil {
			t.Fatalf("write req: %v", err)
		}
	}

	respCh := make(chan map[string]any, 64)
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 0, 64*1024), maxScanToken)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal([]byte(sc.Text()), &m); err == nil {
				respCh <- m
			}
		}
		close(respCh)
	}()

	readResp := func() map[string]any {
		t.Helper()
		select {
		case m, ok := <-respCh:
			if !ok {
				t.Fatal("response stream closed unexpectedly")
			}
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for JSON-RPC response")
			return nil
		}
	}

	// 1. Launch slow request 1, wait until it is executing, then send fast request 2.
	//    Request 2 MUST complete while request 1 is still blocked (proving concurrent dispatch).
	sendLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": "test_block_one", "arguments": map[string]any{}},
	})
	select {
	case <-req1Started:
	case <-time.After(3 * time.Second):
		t.Fatal("req1 did not start")
	}

	sendLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": "test_fast_two", "arguments": map[string]any{}},
	})
	resp2 := readResp()
	if resp2["id"] != float64(2) {
		t.Fatalf("expected fast request id=2 to complete before blocked id=1, got id=%#v", resp2["id"])
	}

	// 2. Launch cancellable request, wait until started, then send notifications/cancelled.
	sendLine(map[string]any{
		"jsonrpc": "2.0",
		"id":      "cancel-me",
		"method":  "tools/call",
		"params":  map[string]any{"name": "test_cancellable", "arguments": map[string]any{}},
	})
	select {
	case <-cancelStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellable request did not start")
	}

	sendLine(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params":  map[string]any{"requestId": "cancel-me", "reason": "client abort"},
	})
	select {
	case <-cancelObserved:
	case <-time.After(3 * time.Second):
		t.Fatal("notifications/cancelled did not cancel in-flight request context")
	}

	// Release request 1 and verify we receive id=1 and NOT "cancel-me".
	close(req1Release)
	resp1 := readResp()
	if resp1["id"] != float64(1) {
		t.Fatalf("expected req1 response (id=1) and NO response for cancelled request, got %#v", resp1)
	}

	// 3. Fire 24 concurrent calls and verify bounded concurrency <= 16 and clean serialized stdout writes.
	const burstCount = 24
	for i := 0; i < burstCount; i++ {
		sendLine(map[string]any{
			"jsonrpc": "2.0",
			"id":      100 + i,
			"method":  "tools/call",
			"params":  map[string]any{"name": "test_bounded", "arguments": map[string]any{}},
		})
	}
	seenIDs := make(map[int]bool, burstCount)
	for i := 0; i < burstCount; i++ {
		r := readResp()
		idFloat, ok := r["id"].(float64)
		if !ok {
			t.Fatalf("unexpected non-numeric id in burst: %#v", r["id"])
		}
		seenIDs[int(idFloat)] = true
	}
	if len(seenIDs) != burstCount {
		t.Fatalf("expected %d distinct burst responses, got %d", burstCount, len(seenIDs))
	}
	if peak := maxObserved.Load(); peak > maxConcurrentMCPCalls {
		t.Fatalf("concurrency exceeded cap %d: observed %d", maxConcurrentMCPCalls, peak)
	}

	// 4. Real concurrent tools + resource reads over ServeStdio under -race.
	srv.testToolHook = nil
	realReqs := []map[string]any{
		{"jsonrpc": "2.0", "id": 201, "method": "tools/call", "params": map[string]any{"name": "zenit_graph_query", "arguments": map[string]any{"query": "auth"}}},
		{"jsonrpc": "2.0", "id": 202, "method": "tools/call", "params": map[string]any{"name": "zenit_graph_hotspots", "arguments": map[string]any{}}},
		{"jsonrpc": "2.0", "id": 203, "method": "tools/call", "params": map[string]any{"name": "zenit_code_search", "arguments": map[string]any{"query": "Authenticate"}}},
		{"jsonrpc": "2.0", "id": 204, "method": "resources/read", "params": map[string]any{"uri": "zenit://workspace/agent-brief"}},
	}
	for _, r := range realReqs {
		sendLine(r)
	}
	realSeen := make(map[int]bool, len(realReqs))
	for range realReqs {
		r := readResp()
		if r["error"] != nil {
			t.Fatalf("unexpected RPC error on concurrent real request: %#v", r)
		}
		realSeen[int(r["id"].(float64))] = true
	}
	if len(realSeen) != len(realReqs) {
		t.Fatalf("expected %d real concurrent responses, got %d", len(realReqs), len(realSeen))
	}

	_ = inW.Close()
	if err := <-serveDone; err != nil {
		t.Fatalf("ServeStdio returned error on clean EOF: %v", err)
	}
}

func TestMCPResourcesListAndRead(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	if err := os.MkdirAll(filepath.Join(repoDir, ".agent"), 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "AGENTS.md"), []byte("# Workspace Agents\nAlways run tests.\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "CONTRACTS.md"), []byte("# Contracts\nGET /api/v1/items\n"), 0o644); err != nil {
		t.Fatalf("write CONTRACTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".agent", "HANDOFF.md"), []byte("# Handoff\nWave-2 in progress.\n"), 0o644); err != nil {
		t.Fatalf("write HANDOFF.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".agent", "memory.md"), []byte("# Memory\nUse cached CodeGraph engine.\n"), 0o644); err != nil {
		t.Fatalf("write memory.md: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-res",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. initialize advertises capabilities.resources: {}
	initResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	rawInit, _ := json.Marshal(initResp)
	var parsedInit struct {
		Result struct {
			Capabilities map[string]any `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rawInit, &parsedInit); err != nil {
		t.Fatalf("unmarshal init: %v", err)
	}
	if _, ok := parsedInit.Result.Capabilities["resources"].(map[string]any); !ok {
		t.Fatalf("expected capabilities.resources object, got %#v", parsedInit.Result.Capabilities)
	}

	// 2. resources/list returns all 5 canonical workspace URIs
	listResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`))
	if listResp.Error != nil {
		t.Fatalf("resources/list error: %+v", listResp.Error)
	}
	listResult, ok := listResp.Result.(resourcesListResult)
	if !ok {
		t.Fatalf("expected resourcesListResult, got %T", listResp.Result)
	}
	wantURIs := map[string]bool{
		"zenit://workspace/agents-md":   false,
		"zenit://workspace/agent-brief": false,
		"zenit://workspace/handoff":     false,
		"zenit://workspace/memory":      false,
		"zenit://workspace/contracts":   false,
	}
	for _, r := range listResult.Resources {
		if _, exists := wantURIs[r.URI]; exists {
			wantURIs[r.URI] = true
		}
	}
	for uri, seen := range wantURIs {
		if !seen {
			t.Errorf("missing expected resource URI %q in resources/list", uri)
		}
	}

	// 3. resources/read for all 5 URIs (including dynamic agent-brief before .zenit-graph/agent-brief.md exists)
	readURI := func(uri string) string {
		t.Helper()
		reqRaw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      3,
			"method":  "resources/read",
			"params":  map[string]any{"uri": uri},
		})
		resp := srv.handleRawMessage(context.Background(), reqRaw)
		if resp.Error != nil {
			t.Fatalf("resources/read(%q) error: %+v", uri, resp.Error)
		}
		res, ok := resp.Result.(readResourceResult)
		if !ok || len(res.Contents) != 1 {
			t.Fatalf("resources/read(%q) unexpected result: %#v", uri, resp.Result)
		}
		if res.Contents[0].URI != uri || res.Contents[0].MimeType != "text/markdown" {
			t.Fatalf("unexpected content metadata for %q: %+v", uri, res.Contents[0])
		}
		return res.Contents[0].Text
	}

	if got := readURI("zenit://workspace/agents-md"); !strings.Contains(got, "Always run tests.") {
		t.Fatalf("unexpected agents-md content: %q", got)
	}
	if got := readURI("zenit://workspace/contracts"); !strings.Contains(got, "GET /api/v1/items") {
		t.Fatalf("unexpected contracts content: %q", got)
	}
	if got := readURI("zenit://workspace/handoff"); !strings.Contains(got, "Wave-2 in progress.") {
		t.Fatalf("unexpected handoff content: %q", got)
	}
	if got := readURI("zenit://workspace/memory"); !strings.Contains(got, "Use cached CodeGraph engine.") {
		t.Fatalf("unexpected memory content: %q", got)
	}
	// Dynamically generated agent-brief
	if got := readURI("zenit://workspace/agent-brief"); !strings.Contains(got, "Health") && !strings.Contains(got, "Code") && len(got) < 20 {
		t.Fatalf("expected dynamically generated agent brief, got: %q", got)
	}
	// Static .zenit-graph/agent-brief.md takes precedence when present
	if err := os.MkdirAll(filepath.Join(repoDir, ".zenit-graph"), 0o755); err != nil {
		t.Fatalf("mkdir .zenit-graph: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".zenit-graph", "agent-brief.md"), []byte("# Static Brief\nCached orientation.\n"), 0o644); err != nil {
		t.Fatalf("write agent-brief.md: %v", err)
	}
	if got := readURI("zenit://workspace/agent-brief"); !strings.Contains(got, "Cached orientation.") {
		t.Fatalf("expected static agent-brief.md content, got: %q", got)
	}

	// 4. Store fallback when .agent/HANDOFF.md and .agent/memory.md do not exist on disk
	_ = os.Remove(filepath.Join(repoDir, ".agent", "HANDOFF.md"))
	_ = os.Remove(filepath.Join(repoDir, ".agent", "memory.md"))
	_, _ = srv.handoffStore.Create(handoff.CreateInput{
		WorkspaceID:   srv.workspaceID,
		WorkspaceName: "TestRepo",
		Title:         "Stored Handoff",
		Trigger:       handoff.TriggerManual,
		Summary:       "Resume from store.",
	})
	_, _ = srv.memStore.Create(srv.workspaceID, memory.Entry{
		Type:    memory.TypeADR,
		Title:   "Stored ADR",
		Content: "Memory store fallback works.",
	})
	if got := readURI("zenit://workspace/handoff"); !strings.Contains(got, "Resume from store.") {
		t.Fatalf("expected handoff store fallback, got: %q", got)
	}
	if got := readURI("zenit://workspace/memory"); !strings.Contains(got, "Memory store fallback works.") {
		t.Fatalf("expected memory store fallback, got: %q", got)
	}

	// 5. Symlink escape protection: AGENTS.md symlinked outside workspace must NOT be read
	outsideSecret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("TOP-SECRET-OUTSIDE"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	_ = os.Remove(filepath.Join(repoDir, "AGENTS.md"))
	if err := os.Symlink(outsideSecret, filepath.Join(repoDir, "AGENTS.md")); err != nil {
		t.Fatalf("symlink AGENTS.md: %v", err)
	}
	if got := readURI("zenit://workspace/agents-md"); strings.Contains(got, "TOP-SECRET-OUTSIDE") {
		t.Fatalf("resources/read leaked file outside workspace via symlink: %q", got)
	}

	// 6. Unknown URI & empty URI return proper JSON-RPC errors
	unknownResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"zenit://workspace/does-not-exist"}}`))
	if unknownResp.Error == nil || unknownResp.Error.Code != errCodeResourceNotFound {
		t.Fatalf("expected error code %d for unknown URI, got %+v", errCodeResourceNotFound, unknownResp.Error)
	}
	emptyResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":""}}`))
	if emptyResp.Error == nil || emptyResp.Error.Code != errCodeInvalidParams {
		t.Fatalf("expected error code %d for empty URI, got %+v", errCodeInvalidParams, emptyResp.Error)
	}
}

func TestBrowserScreenshotImageContentBlock(t *testing.T) {
	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	res := buildScreenshotToolResult(map[string]any{
		"path":     "/tmp/shot.png",
		"bytes":    len(fakePNG),
		"url":      "http://127.0.0.1:4200/",
		"fullPage": true,
	}, fakePNG)

	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("expected 2 content blocks (text + image), got isError=%v len=%d", res.IsError, len(res.Content))
	}
	if res.Content[0].Type != "text" || !strings.Contains(res.Content[0].Text, "/tmp/shot.png") {
		t.Fatalf("unexpected text content block: %+v", res.Content[0])
	}
	if strings.Contains(res.Content[0].Text, "data:image/png;base64,") {
		t.Fatalf("text metadata block should not embed dataUrl when saved path exists")
	}
	if res.Content[1].Type != "image" || res.Content[1].MimeType != "image/png" {
		t.Fatalf("unexpected image content block metadata: %+v", res.Content[1])
	}
	decoded, err := base64.StdEncoding.DecodeString(res.Content[1].Data)
	if err != nil || !bytes.Equal(decoded, fakePNG) {
		t.Fatalf("image content block base64 mismatch: err=%v decoded=%x", err, decoded)
	}

	// Verify wire JSON omits empty fields cleanly
	rawWire, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal callToolResult: %v", err)
	}
	var wire struct {
		Content []map[string]any `json:"content"`
	}
	if err := json.Unmarshal(rawWire, &wire); err != nil {
		t.Fatalf("unmarshal wire: %v", err)
	}
	if _, hasData := wire.Content[0]["data"]; hasData {
		t.Fatalf("text block should omit empty data field: %#v", wire.Content[0])
	}
	if _, hasText := wire.Content[1]["text"]; hasText {
		t.Fatalf("image block should omit empty text field: %#v", wire.Content[1])
	}
}

func TestSSRFBlocks_ServiceLogsAndBrowser(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-ssrf",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.SetDaemonURL("http://127.0.0.1:4310")

	// 1. toolServiceLogs blocks metadata, non-loopback, unspecified, and self-SSRF URLs
	blockedHealthURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://10.0.0.1:8080/health",
		"http://example.com/health",
		"http://0.0.0.0:8080/health",
		"http://127.0.0.1:3333/api/health",
		"http://127.0.0.1:4310/api/health",
		"http://localhost:4310/api/workspaces",
		"file:///etc/passwd",
	}
	for _, u := range blockedHealthURLs {
		raw, _ := json.Marshal(map[string]any{"healthUrl": u})
		res := srv.toolServiceLogs(context.Background(), raw)
		if !res.IsError {
			t.Errorf("toolServiceLogs(%q) MUST block SSRF/non-loopback/metadata URL", u)
		}
	}

	// 2. toolServiceLogs blocks redirect from localhost to AWS IMDS 169.254.169.254
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redirSrv.Close()
	redirArgs, _ := json.Marshal(map[string]any{"healthUrl": redirSrv.URL})
	redirRes := srv.toolServiceLogs(context.Background(), redirArgs)
	if redirRes.IsError {
		// Error is acceptable; if returned as JSON probe failure, healthOk must be false and healthError must mention block
	} else {
		var parsed map[string]any
		_ = json.Unmarshal([]byte(redirRes.Content[0].Text), &parsed)
		if parsed["healthOk"] == true {
			t.Fatalf("redirect to 169.254.169.254 MUST NOT succeed: %#v", parsed)
		}
		errMsg, _ := parsed["healthError"].(string)
		if !strings.Contains(strings.ToLower(errMsg), "block") {
			t.Fatalf("expected redirect block message in healthError, got %q", errMsg)
		}
	}

	// 3. toolBrowserTest blocks SSRF in custom steps even when base url is a benign loopback server
	benignSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer benignSrv.Close()

	stepSSRFArgs, _ := json.Marshal(map[string]any{
		"url": benignSrv.URL,
		"steps": []map[string]any{
			{"action": "navigate", "target": "http://169.254.169.254/latest/meta-data/"},
		},
	})
	if res := srv.toolBrowserTest(context.Background(), stepSSRFArgs); !res.IsError {
		t.Fatalf("toolBrowserTest MUST block SSRF inside custom navigate step")
	}

	stepSelfArgs, _ := json.Marshal(map[string]any{
		"url": benignSrv.URL,
		"steps": []map[string]any{
			{"action": "navigate", "target": "http://127.0.0.1:4310/api/workspaces"},
		},
	})
	if res := srv.toolBrowserTest(context.Background(), stepSelfArgs); !res.IsError {
		t.Fatalf("toolBrowserTest MUST block self-SSRF inside custom navigate step")
	}
}

func TestServiceLogsRealDaemonAndLocalFileLogs(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	// Write a local service log file in <repo>/logs/
	if err := os.MkdirAll(filepath.Join(repoDir, "logs"), 0o755); err != nil {
		t.Fatalf("mkdir logs: %v", err)
	}
	logContent := "2026-12-02 INFO starting app server\n2026-12-02 WARN cache miss\n2026-12-02 ERROR connection reset\n"
	if err := os.WriteFile(filepath.Join(repoDir, "logs", "app.log"), []byte(logContent), 0o644); err != nil {
		t.Fatalf("write app.log: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-logs",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Point daemonURL to closed port so daemon is unreachable -> reads local workspace .log file!
	srv.SetDaemonURL("http://127.0.0.1:1")
	fileOut := callWave2JSON(t, srv, "zenit_service_logs", map[string]any{"limit": 10})
	if fileOut["logSource"] != "file" {
		t.Fatalf("expected logSource='file', got %#v", fileOut["logSource"])
	}
	fileLogs, ok := fileOut["logs"].([]any)
	if !ok || len(fileLogs) != 3 {
		t.Fatalf("expected 3 log lines from app.log, got %#v", fileOut["logs"])
	}
	lastLine := fileLogs[2].(map[string]any)
	if lastLine["level"] != "error" || !strings.Contains(lastLine["text"].(string), "connection reset") {
		t.Fatalf("unexpected parsed log line: %#v", lastLine)
	}

	// Now start a mock Zenit Ops daemon serving /api/health and /api/workspaces/{id}/services/{svc}/logs
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"ok":true}`)
		case strings.HasPrefix(r.URL.Path, "/api/workspaces/") && strings.HasSuffix(r.URL.Path, "/logs"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"serviceId": "custom-api",
				"lines": []devstack.LogLine{
					{Timestamp: time.Now().UTC(), Stream: "stdout", Level: "info", Text: "daemon: server listening on :8080"},
					{Timestamp: time.Now().UTC(), Stream: "stderr", Level: "error", Text: "daemon: db pool warning"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	srv.SetDaemonURL(mockDaemon.URL)
	daemonOut := callWave2JSON(t, srv, "zenit_service_logs", map[string]any{
		"serviceId": "custom-api",
		"limit":     50,
	})
	if daemonOut["logSource"] != "daemon" {
		t.Fatalf("expected logSource='daemon', got %#v", daemonOut["logSource"])
	}
	daemonLogs, ok := daemonOut["logs"].([]any)
	if !ok || len(daemonLogs) != 2 {
		t.Fatalf("expected 2 daemon log lines, got %#v", daemonOut["logs"])
	}
	if !strings.Contains(daemonLogs[0].(map[string]any)["text"].(string), "daemon: server listening") {
		t.Fatalf("unexpected daemon log line: %#v", daemonLogs[0])
	}
}

func TestGitCloneAddAsWorkspaceAndNonProtectedDirs(t *testing.T) {
	dataDir := t.TempDir()
	activeWS := t.TempDir()
	outsideProjectsDir := t.TempDir()

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: activeWS,
		Version:       "wave2-clone",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. action='init' into a valid non-protected user dir OUTSIDE activeWS with addAsWorkspace=true
	initOut := callWave2JSON(t, srv, "zenit_git_clone", map[string]any{
		"action":         "init",
		"parentDir":      outsideProjectsDir,
		"folderName":     "fresh-external-app",
		"defaultBranch":  "main",
		"createReadme":   true,
		"initialCommit":  true,
		"addAsWorkspace": true,
		"workspaceName":  "Fresh External App",
	})
	wsID, _ := initOut["workspaceId"].(string)
	if wsID == "" {
		t.Fatalf("expected workspaceId after init with addAsWorkspace=true, got %#v", initOut)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	registeredWS, ok := cfgStore.GetWorkspace(wsID)
	if !ok {
		t.Fatalf("expected workspace %q to be persisted in config.Store", wsID)
	}
	if registeredWS.Name != "Fresh External App" {
		t.Fatalf("expected workspace name 'Fresh External App', got %q", registeredWS.Name)
	}
	expectedRepoPath := filepath.Join(outsideProjectsDir, "fresh-external-app")
	if resolvedReg, _ := filepath.EvalSymlinks(registeredWS.Path); resolvedReg != "" {
		resolvedExp, _ := filepath.EvalSymlinks(expectedRepoPath)
		if resolvedReg != resolvedExp {
			t.Fatalf("expected workspace path %q, got %q", resolvedExp, resolvedReg)
		}
	}

	// 2. action='clone' via local git-http-backend into outsideProjectsDir with addAsWorkspace=true
	execPathOut, err := exec.Command("git", "--exec-path").Output()
	if err == nil {
		backendPath := filepath.Join(strings.TrimSpace(string(execPathOut)), "git-http-backend")
		if _, statErr := os.Stat(backendPath); statErr == nil {
			projectRoot := t.TempDir()
			bareDir := filepath.Join(projectRoot, "org", "cloned-demo.git")
			if err := os.MkdirAll(bareDir, 0o755); err != nil {
				t.Fatalf("mkdir bareDir: %v", err)
			}
			runTestGit(t, bareDir, "init", "--bare")
			runTestGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

			seedDir := filepath.Join(t.TempDir(), "seed")
			runTestGit(t, filepath.Dir(seedDir), "clone", bareDir, seedDir)
			runTestGit(t, seedDir, "config", "user.name", "Wave2 Bot")
			runTestGit(t, seedDir, "config", "user.email", "wave2@zenit-hosting.de")
			runTestGit(t, seedDir, "config", "commit.gpgsign", "false")
			runTestGit(t, seedDir, "checkout", "-B", "main")
			if err := os.WriteFile(filepath.Join(seedDir, "README.md"), []byte("# Cloned Demo\n"), 0o644); err != nil {
				t.Fatalf("write README: %v", err)
			}
			runTestGit(t, seedDir, "add", "README.md")
			runTestGit(t, seedDir, "commit", "-m", "feat: initial")
			runTestGit(t, seedDir, "push", "-u", "origin", "main")

			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h := &cgi.Handler{
					Path: backendPath,
					Env: []string{
						"GIT_PROJECT_ROOT=" + projectRoot,
						"GIT_HTTP_EXPORT_ALL=1",
					},
				}
				h.ServeHTTP(w, r)
			}))
			defer ts.Close()

			cloneOut := callWave2JSON(t, srv, "zenit_git_clone", map[string]any{
				"action":         "clone",
				"cloneUrl":       ts.URL + "/org/cloned-demo.git",
				"targetDir":      outsideProjectsDir,
				"folderName":     "cloned-external-demo",
				"addAsWorkspace": true,
				"workspaceName":  "Cloned External Demo",
			})
			cloneWSID, _ := cloneOut["workspaceId"].(string)
			if cloneWSID == "" {
				t.Fatalf("expected workspaceId after clone with addAsWorkspace=true, got %#v", cloneOut)
			}
			cfgStore2, err := config.NewStore(dataDir)
			if err != nil {
				t.Fatalf("config.NewStore after clone: %v", err)
			}
			if _, found := cfgStore2.GetWorkspace(cloneWSID); !found {
				t.Fatalf("expected cloned workspace %q to be persisted in config.Store", cloneWSID)
			}
		}
	}
}

func TestWorkspaceResolutionTildeSymlinksAndSubdirs(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	dataDir := t.TempDir()
	parentWS := filepath.Join(fakeHome, "projects", "monorepo")
	innerWS := filepath.Join(parentWS, "apps", "billing")
	layerDir := filepath.Join(fakeHome, "projects", "shared-sdk")
	nestedSubdir := filepath.Join(parentWS, "services", "api", "v1")
	layerSubdir := filepath.Join(layerDir, "src", "client")

	for _, dir := range []string{parentWS, innerWS, layerDir, nestedSubdir, layerSubdir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	symlinkToSubdir := filepath.Join(fakeHome, "link-to-api")
	if err := os.Symlink(nestedSubdir, symlinkToSubdir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	wsOuter, err := cfgStore.AddWorkspace("Monorepo", parentWS, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace outer: %v", err)
	}
	if _, err := cfgStore.SetLayers(wsOuter.ID, []config.LayerConfig{
		{ID: "sdk", Name: "Shared SDK", Path: layerDir, Role: "library"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	wsInner, err := cfgStore.AddWorkspace("Billing", innerWS, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace inner: %v", err)
	}

	// 1. Subdirectory inside registered workspace resolves to wsOuter
	if got := matchWorkspaceIDByPath(cfgStore, nestedSubdir); got != wsOuter.ID {
		t.Fatalf("subdir match: expected %q, got %q", wsOuter.ID, got)
	}
	// 2. Tilde (~) path to subdirectory resolves to wsOuter
	if got := matchWorkspaceIDByPath(cfgStore, "~/projects/monorepo/services/api/v1"); got != wsOuter.ID {
		t.Fatalf("tilde subdir match: expected %q, got %q", wsOuter.ID, got)
	}
	// 3. Symlink pointing to subdirectory resolves to wsOuter
	if got := matchWorkspaceIDByPath(cfgStore, symlinkToSubdir); got != wsOuter.ID {
		t.Fatalf("symlink match: expected %q, got %q", wsOuter.ID, got)
	}
	// 4. Subdirectory inside a registered layer resolves to wsOuter
	if got := matchWorkspaceIDByPath(cfgStore, layerSubdir); got != wsOuter.ID {
		t.Fatalf("layer subdir match: expected %q, got %q", wsOuter.ID, got)
	}
	// 5. Deepest/most-specific nested workspace wins (innerWS beats outerWS)
	innerSub := filepath.Join(innerWS, "internal", "ledger")
	if err := os.MkdirAll(innerSub, 0o755); err != nil {
		t.Fatalf("mkdir innerSub: %v", err)
	}
	if got := matchWorkspaceIDByPath(cfgStore, innerSub); got != wsInner.ID {
		t.Fatalf("deepest nested workspace match: expected %q, got %q", wsInner.ID, got)
	}
	// 6. NewServer with unregistered dir keeps "local-<slug>" prefix
	unreg := filepath.Join(t.TempDir(), "My Demo App")
	if err := os.MkdirAll(unreg, 0o755); err != nil {
		t.Fatalf("mkdir unreg: %v", err)
	}
	srv, err := NewServer(Options{DataDir: dataDir, WorkspacePath: unreg})
	if err != nil {
		t.Fatalf("NewServer unregistered: %v", err)
	}
	defer srv.Close()
	if srv.WorkspaceID() != "local-My-Demo-App" {
		t.Fatalf("expected fallback 'local-My-Demo-App', got %q", srv.WorkspaceID())
	}
}

func TestCachedCodeGraphEngineReusedAcrossCalls(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-cache",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	if srv.graphEngine != nil {
		t.Fatal("expected graphEngine to be lazily initialized (nil initially)")
	}

	if res := srv.dispatchTool(context.Background(), "zenit_graph_query", json.RawMessage(`{"query":"auth"}`)); res.IsError {
		t.Fatalf("zenit_graph_query failed: %+v", res)
	}
	firstEng := srv.graphEngine
	if firstEng == nil {
		t.Fatal("expected graphEngine to be initialized after first graph call")
	}
	if firstEng.CachedCount() < 1 {
		t.Fatalf("expected CachedCount >= 1, got %d", firstEng.CachedCount())
	}

	// Subsequent graph calls reuse the exact same *codegraph.Engine instance.
	for _, tc := range []struct {
		tool string
		args string
	}{
		{"zenit_graph_explain", `{"node":"internal/auth/service.go"}`},
		{"zenit_graph_symbol", `{"symbol":"Authenticate"}`},
		{"zenit_graph_gql", `{"query":"kind:file limit:5"}`},
		{"zenit_graph_alerts", `{}`},
		{"zenit_graph_brief", `{}`},
	} {
		if res := srv.dispatchTool(context.Background(), tc.tool, json.RawMessage(tc.args)); res.IsError {
			t.Fatalf("%s failed: %+v", tc.tool, res)
		}
		if srv.graphEngine != firstEng {
			t.Fatalf("%s replaced cached graphEngine instead of reusing it", tc.tool)
		}
	}
}

func createFullStackMultiLayerRepo(t *testing.T) (backendDir, frontendDir string) {
	t.Helper()
	backendDir = filepath.Join(t.TempDir(), "backend")
	frontendDir = filepath.Join(t.TempDir(), "frontend")

	backendFiles := map[string]string{
		"go.mod": "module example.com/fullstack-backend\n\ngo 1.24.0\n",
		"main.go": `package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/users", handleListUsers)
	mux.HandleFunc("POST /api/orders", handleCreateOrder)
	mux.HandleFunc("DELETE /api/internal/cleanup", handleCleanup)
	_ = http.ListenAndServe(":8080", mux)
}

func handleListUsers(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("role")
	w.WriteHeader(http.StatusOK)
}

func handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func handleCleanup(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
`,
	}
	for rel, content := range backendFiles {
		full := filepath.Join(backendDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir backend %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write backend %s: %v", rel, err)
		}
	}

	frontendFiles := map[string]string{
		"package.json": `{"name":"fullstack-frontend","version":"1.0.0"}`,
		"src/api.ts": `export async function fetchUsers() {
  return fetch('/api/users?role=admin');
}

export async function createOrder(payload: unknown) {
  return fetch('/api/orders', { method: 'POST', body: JSON.stringify(payload) });
}

export async function brokenLegacyCall() {
  return fetch('/api/legacy/missing');
}
`,
	}
	for rel, content := range frontendFiles {
		full := filepath.Join(frontendDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir frontend %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write frontend %s: %v", rel, err)
		}
	}
	return backendDir, frontendDir
}

func TestWave2Tool_GraphAPIConnectionsAndFederated(t *testing.T) {
	dataDir := t.TempDir()
	backendDir, frontendDir := createFullStackMultiLayerRepo(t)

	// Also build a single combined repo for single-repo mode testing
	combinedDir := t.TempDir()
	copyFile := func(src, dst string) {
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dst, err)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	copyFile(filepath.Join(backendDir, "go.mod"), filepath.Join(combinedDir, "go.mod"))
	copyFile(filepath.Join(backendDir, "main.go"), filepath.Join(combinedDir, "main.go"))
	copyFile(filepath.Join(frontendDir, "package.json"), filepath.Join(combinedDir, "frontend", "package.json"))
	copyFile(filepath.Join(frontendDir, "src", "api.ts"), filepath.Join(combinedDir, "frontend", "src", "api.ts"))

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	wsMulti, err := cfgStore.AddWorkspace("FullStack", combinedDir, "Apps", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace multi: %v", err)
	}
	if _, err := cfgStore.SetLayers(wsMulti.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend API", Path: backendDir, Role: "backend"},
		{ID: "frontend", Name: "Frontend UI", Path: frontendDir, Role: "frontend"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	wsExtra, err := cfgStore.AddWorkspace("StandaloneBackend", backendDir, "Apps", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace extra: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspaceID:   wsMulti.ID,
		WorkspacePath: combinedDir,
		Version:       "wave2-graph",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. zenit_graph_api_connections (single repo)
	singleAPI := callWave2JSON(t, srv, "zenit_graph_api_connections", map[string]any{})
	if singleAPI["mode"] != "single" {
		t.Fatalf("expected mode='single', got %#v", singleAPI["mode"])
	}
	summary := singleAPI["summary"].(map[string]any)
	if matched, _ := summary["matchedCount"].(float64); matched < 1 {
		t.Fatalf("expected >=1 matched API connection in combined repo, got summary=%#v", summary)
	}

	// 1b. zenit_graph_api_connections with statusFilter & group filter
	brokenOnly := callWave2JSON(t, srv, "zenit_graph_api_connections", map[string]any{
		"statusFilter": "broken_call",
		"group":        "/api/legacy",
	})
	eps := brokenOnly["endpoints"].([]any)
	if len(eps) != 1 {
		t.Fatalf("expected 1 filtered broken_call in /api/legacy, got %d (%#v)", len(eps), eps)
	}

	// 1c. zenit_graph_api_connections (federated across backend + frontend layers)
	fedAPI := callWave2JSON(t, srv, "zenit_graph_api_connections", map[string]any{
		"federated": true,
	})
	if fedAPI["mode"] != "federated" || fedAPI["federated"] != true {
		t.Fatalf("expected federated mode, got %#v", fedAPI["mode"])
	}
	fedSummary := fedAPI["summary"].(map[string]any)
	if cross, _ := fedSummary["crossRepoConnections"].(float64); cross < 1 {
		t.Fatalf("expected crossRepoConnections >= 1 across layers, got %#v", fedSummary)
	}

	// Invalid statusFilter rejected cleanly
	if badRes := srv.dispatchTool(context.Background(), "zenit_graph_api_connections", json.RawMessage(`{"statusFilter":"bogus"}`)); !badRes.IsError {
		t.Fatal("expected error for invalid statusFilter")
	}

	// 2. zenit_graph_federated (active multi-layer workspace + cross-project impactTarget)
	fedGraph := callWave2JSON(t, srv, "zenit_graph_federated", map[string]any{
		"impactTarget": "/api/users",
		"maxDepth":     3,
	})
	if lc, _ := fedGraph["layerCount"].(float64); lc != 2 {
		t.Fatalf("expected layerCount=2, got %#v", fedGraph["layerCount"])
	}
	if _, ok := fedGraph["projectMatrix"].([]any); !ok {
		t.Fatalf("expected projectMatrix array, got %#v", fedGraph["projectMatrix"])
	}
	if _, ok := fedGraph["crossLayerLinks"].([]any); !ok {
		t.Fatalf("expected crossLayerLinks array, got %#v", fedGraph["crossLayerLinks"])
	}
	if _, ok := fedGraph["unifiedHealth"].(map[string]any); !ok {
		t.Fatalf("expected unifiedHealth object, got %#v", fedGraph["unifiedHealth"])
	}
	impactMap, ok := fedGraph["impact"].(map[string]any)
	if !ok {
		t.Fatalf("expected impact report when impactTarget is set, got %#v", fedGraph["impact"])
	}
	if affected, _ := impactMap["affectedNodes"].([]any); len(affected) == 0 {
		t.Fatalf("expected affectedNodes for /api/users cross-project impact, got %#v", impactMap)
	}

	// 2b. zenit_graph_federated (multi-workspace via workspaceIds)
	multiWS := callWave2JSON(t, srv, "zenit_graph_federated", map[string]any{
		"workspaceIds": []string{wsMulti.ID, wsExtra.ID},
	})
	if totalNodes, _ := multiWS["totalNodes"].(float64); totalNodes < 1 {
		t.Fatalf("expected positive totalNodes from multi-workspace graph, got %#v", multiWS)
	}
}

func TestWave2Tool_SubagentsManage(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "wave2-subagents",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. catalog
	catOut := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{
		"action":   "catalog",
		"category": "security",
	})
	templates := catOut["templates"].([]any)
	if len(templates) == 0 {
		t.Fatalf("expected security templates in catalog, got %#v", catOut)
	}

	// 2. install built-in template
	instOut := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{
		"action":     "install",
		"templateId": "security-auditor",
	})
	instSpec := instOut["installed"].(map[string]any)
	if instSpec["id"] != "security-auditor" {
		t.Fatalf("expected installed id='security-auditor', got %#v", instSpec)
	}

	// 3. save custom persona
	saveOut := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{
		"action":      "save",
		"id":          "db-migrator",
		"title":       "Database Migration Specialist",
		"description": "Designs safe zero-downtime SQL migrations.",
		"tier":        "builder",
		"access":      "worktree-write",
		"body":        "# Database Migration Specialist\nAlways keep migrations reversible.",
	})
	savedSpec := saveOut["saved"].(map[string]any)
	if savedSpec["id"] != "db-migrator" || savedSpec["access"] != "worktree-write" {
		t.Fatalf("unexpected saved subagent spec: %#v", savedSpec)
	}

	// 4. list returns both installed & saved personas
	listOut := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{"action": "list"})
	if cnt, _ := listOut["count"].(float64); cnt != 2 {
		t.Fatalf("expected 2 subagents in list, got %#v", listOut)
	}

	// 5. delete custom persona
	delOut := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{
		"action": "delete",
		"id":     "db-migrator",
	})
	if delOut["ok"] != true {
		t.Fatalf("expected ok=true on delete, got %#v", delOut)
	}
	listAfter := callWave2JSON(t, srv, "zenit_subagents_manage", map[string]any{"action": "list"})
	if cnt, _ := listAfter["count"].(float64); cnt != 1 {
		t.Fatalf("expected 1 subagent after delete, got %#v", listAfter)
	}

	// 6. Path traversal ID must be rejected
	if badRes := srv.dispatchTool(context.Background(), "zenit_subagents_manage", json.RawMessage(`{"action":"save","id":"../../evil","body":"bad"}`)); !badRes.IsError {
		t.Fatal("expected error for path traversal subagent id")
	}
	if badDel := srv.dispatchTool(context.Background(), "zenit_subagents_manage", json.RawMessage(`{"action":"delete","id":"../AGENTS"}`)); !badDel.IsError {
		t.Fatal("expected error for path traversal subagent delete")
	}
}

func TestWave2Tool_QualityRun(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(wsDir, ".agent"), 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	customQuality := `{
  "mode": "override",
  "stack": "CustomTest",
  "checks": [
    {"name": "Echo Pass", "command": "echo quality-ok"}
  ]
}`
	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "quality.json"), []byte(customQuality), 0o644); err != nil {
		t.Fatalf("write quality.json: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "wave2-quality",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. detectOnly
	detectOut := callWave2JSON(t, srv, "zenit_quality_run", map[string]any{"detectOnly": true})
	if detectOut["stack"] != "CustomTest" {
		t.Fatalf("expected stack='CustomTest', got %#v", detectOut)
	}

	// 2. passing run
	passOut := callWave2JSON(t, srv, "zenit_quality_run", map[string]any{})
	if passOut["passed"] != true || passOut["passedChecks"] != float64(1) || passOut["failedChecks"] != float64(0) {
		t.Fatalf("expected passing quality run, got %#v", passOut)
	}

	// 3. failing check
	failingQuality := `{
  "mode": "override",
  "stack": "CustomTest",
  "checks": [
    {"name": "Echo Pass", "command": "echo ok"},
    {"name": "Intentional Fail", "command": "exit 1"}
  ]
}`
	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "quality.json"), []byte(failingQuality), 0o644); err != nil {
		t.Fatalf("write failing quality.json: %v", err)
	}
	failOut := callWave2JSON(t, srv, "zenit_quality_run", map[string]any{})
	if failOut["passed"] != false || failOut["passedChecks"] != float64(1) || failOut["failedChecks"] != float64(1) {
		t.Fatalf("expected 1 pass / 1 fail quality run, got %#v", failOut)
	}
}

func TestWave2Tool_DiffReview(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	runTestGit(t, repoDir, "init")
	runTestGit(t, repoDir, "config", "user.name", "Wave2 Reviewer")
	runTestGit(t, repoDir, "config", "user.email", "review@zenit-hosting.de")
	runTestGit(t, repoDir, "config", "commit.gpgsign", "false")

	if err := os.WriteFile(filepath.Join(repoDir, "app.js"), []byte("export const version = '1.0.0';\n"), 0o644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	runTestGit(t, repoDir, "add", "app.js")
	runTestGit(t, repoDir, "commit", "-m", "feat: initial")

	// Commit 2 with clean change for range scope
	if err := os.WriteFile(filepath.Join(repoDir, "app.js"), []byte("export const version = '1.1.0';\n"), 0o644); err != nil {
		t.Fatalf("write app.js v2: %v", err)
	}
	runTestGit(t, repoDir, "add", "app.js")
	runTestGit(t, repoDir, "commit", "-m", "chore: bump version")

	// Stage a clean helper
	if err := os.WriteFile(filepath.Join(repoDir, "helper.js"), []byte("export function sum(a, b) { return a + b; }\n"), 0o644); err != nil {
		t.Fatalf("write helper.js: %v", err)
	}
	runTestGit(t, repoDir, "add", "helper.js")

	// Add an unstaged file containing a high-confidence secret pattern + debug console.log
	fakeKey := "sk_" + "live_" + "9876543210abcdef12345678"
	dirtyContent := fmt.Sprintf("export const stripeKey = %q;\nconsole.log('debug leak');\n", fakeKey)
	if err := os.WriteFile(filepath.Join(repoDir, "leak.js"), []byte(dirtyContent), 0o644); err != nil {
		t.Fatalf("write leak.js: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-review",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. working scope detects the secret & marks safeToCommit=false without leaking raw key
	workOut := callWave2JSON(t, srv, "zenit_diff_review", map[string]any{"scope": "working"})
	if workOut["safeToCommit"] != false {
		t.Fatalf("expected safeToCommit=false for secret finding, got %#v", workOut)
	}
	if crit, _ := workOut["criticalCount"].(float64); crit < 1 {
		t.Fatalf("expected criticalCount >= 1, got %#v", workOut)
	}
	rawJSON, _ := json.Marshal(workOut)
	if strings.Contains(string(rawJSON), fakeKey) {
		t.Fatalf("zenit_diff_review MUST NOT leak raw secret in findings output")
	}

	// 2. staged scope only sees helper.js -> safeToCommit=true
	stagedOut := callWave2JSON(t, srv, "zenit_diff_review", map[string]any{"scope": "staged"})
	if stagedOut["safeToCommit"] != true || stagedOut["scope"] != "staged" {
		t.Fatalf("expected clean staged review, got %#v", stagedOut)
	}

	// 3. range scope HEAD~1..HEAD
	rangeOut := callWave2JSON(t, srv, "zenit_diff_review", map[string]any{"scope": "range:HEAD~1..HEAD"})
	if rangeOut["safeToCommit"] != true || rangeOut["changedFiles"] != float64(1) {
		t.Fatalf("expected clean 1-file range review, got %#v", rangeOut)
	}

	// 4. invalid scope returns error
	if badRes := srv.dispatchTool(context.Background(), "zenit_diff_review", json.RawMessage(`{"scope":"range:--evil"}`)); !badRes.IsError {
		t.Fatal("expected error for invalid diff review scope")
	}
}

func TestWave2Tool_CodeSearch(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := createSampleGoRepo(t)

	// Add a TS file and TODO/FIXME markers
	tsDir := filepath.Join(repoDir, "web")
	if err := os.MkdirAll(tsDir, 0o755); err != nil {
		t.Fatalf("mkdir web: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tsDir, "app.ts"), []byte("// TODO: add dark theme toggle\nexport const AppName = 'ZenitWeb';\n"), 0o644); err != nil {
		t.Fatalf("write app.ts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "internal", "auth", "notes.go"), []byte("package auth\n// FIXME: rotate signing keys monthly\nfunc AuthTokenCheck() bool { return true }\n"), 0o644); err != nil {
		t.Fatalf("write notes.go: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-search",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. Plain search with pathGlob
	goSearch := callWave2JSON(t, srv, "zenit_code_search", map[string]any{
		"query":        "Authenticate",
		"pathGlob":     "*.go",
		"contextLines": 1,
	})
	if cnt, _ := goSearch["count"].(float64); cnt < 1 {
		t.Fatalf("expected >=1 match for Authenticate in *.go, got %#v", goSearch)
	}

	// 2. Regex + caseSensitive search
	regexSearch := callWave2JSON(t, srv, "zenit_code_search", map[string]any{
		"query":         "func AuthToken[A-Z][a-z]+",
		"regex":         true,
		"caseSensitive": true,
	})
	if cnt, _ := regexSearch["count"].(float64); cnt != 1 {
		t.Fatalf("expected exactly 1 regex match, got %#v", regexSearch)
	}

	// 3. todos: true mode
	todoOut := callWave2JSON(t, srv, "zenit_code_search", map[string]any{
		"todos": true,
	})
	if todoOut["mode"] != "todos" {
		t.Fatalf("expected mode='todos', got %#v", todoOut["mode"])
	}
	if cnt, _ := todoOut["count"].(float64); cnt < 2 {
		t.Fatalf("expected >=2 TODO/FIXME items, got %#v", todoOut)
	}

	// 4. todos filtered by query
	fixmeOut := callWave2JSON(t, srv, "zenit_code_search", map[string]any{
		"todos": true,
		"query": "FIXME",
	})
	if cnt, _ := fixmeOut["count"].(float64); cnt != 1 {
		t.Fatalf("expected 1 FIXME item, got %#v", fixmeOut)
	}

	// 5. Missing query with todos=false -> error
	if badRes := srv.dispatchTool(context.Background(), "zenit_code_search", json.RawMessage(`{}`)); !badRes.IsError {
		t.Fatal("expected error when query is empty and todos=false")
	}
}

func TestWave2Tool_WorktreeManage(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	runTestGit(t, repoDir, "init")
	runTestGit(t, repoDir, "config", "user.name", "Wave2 Worktree")
	runTestGit(t, repoDir, "config", "user.email", "wt@zenit-hosting.de")
	runTestGit(t, repoDir, "config", "commit.gpgsign", "false")
	runTestGit(t, repoDir, "checkout", "-B", "main")

	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Base Repo\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runTestGit(t, repoDir, "add", "README.md")
	runTestGit(t, repoDir, "commit", "-m", "feat: base commit")

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "wave2-wt",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Create managed worktree #1
	wt1 := callWave2JSON(t, srv, "zenit_worktree_create", map[string]any{
		"name":   "feat-login",
		"branch": "agent/feat-login",
	})
	wt1Path := wt1["path"].(string)

	// Commit a change inside worktree #1
	if err := os.WriteFile(filepath.Join(wt1Path, "login.txt"), []byte("login feature\n"), 0o644); err != nil {
		t.Fatalf("write login.txt: %v", err)
	}
	runTestGit(t, wt1Path, "add", "login.txt")
	runTestGit(t, wt1Path, "commit", "-m", "feat: add login")

	// 1. action='diff'
	diffOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action":       "diff",
		"worktreePath": wt1Path,
	})
	diffSummary := diffOut["diff"].(map[string]any)
	changedFiles := diffSummary["changedFiles"].([]any)
	if len(changedFiles) == 0 || changedFiles[0] != "login.txt" {
		t.Fatalf("expected login.txt in worktree diff, got %#v", diffSummary)
	}

	// 2. action='lock' & action='unlock'
	lockOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action":       "lock",
		"worktreePath": wt1Path,
		"reason":       "in-review",
	})
	if lockOut["ok"] != true {
		t.Fatalf("expected lock ok=true, got %#v", lockOut)
	}
	unlockOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action":       "unlock",
		"worktreePath": wt1Path,
	})
	if unlockOut["ok"] != true {
		t.Fatalf("expected unlock ok=true, got %#v", unlockOut)
	}

	// 3. action='merge' with strategy=squash, deleteAfterMerge=true, deleteBranch=true
	mergeOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action":           "merge",
		"branch":           "agent/feat-login",
		"strategy":         "squash",
		"deleteAfterMerge": true,
		"deleteBranch":     true,
		"commitMessage":    "feat: merge login",
	})
	mergeRes := mergeOut["result"].(map[string]any)
	if mergeRes["merged"] != true || mergeRes["worktreeDeleted"] != true || mergeRes["branchDeleted"] != true {
		t.Fatalf("expected squash merge with cleanup, got %#v", mergeRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "login.txt")); err != nil {
		t.Fatalf("expected login.txt to be merged into main worktree: %v", err)
	}

	// 4. Create worktree #2 and test action='remove' (force + deleteBranch)
	wt2 := callWave2JSON(t, srv, "zenit_worktree_create", map[string]any{
		"name":   "temp-scratch",
		"branch": "agent/temp-scratch",
	})
	wt2Path := wt2["path"].(string)
	if err := os.WriteFile(filepath.Join(wt2Path, "dirty.txt"), []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatalf("write dirty.txt: %v", err)
	}
	remOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action":       "remove",
		"worktreePath": wt2Path,
		"force":        true,
		"deleteBranch": true,
	})
	if remOut["ok"] != true {
		t.Fatalf("expected remove ok=true, got %#v", remOut)
	}

	// 5. action='prune'
	pruneOut := callWave2JSON(t, srv, "zenit_worktree_manage", map[string]any{
		"action": "prune",
	})
	if pruneOut["ok"] != true {
		t.Fatalf("expected prune ok=true, got %#v", pruneOut)
	}

	// 6. Refuses to remove main worktree
	badMain, _ := json.Marshal(map[string]any{
		"action":       "remove",
		"worktreePath": repoDir,
	})
	if res := srv.dispatchTool(context.Background(), "zenit_worktree_manage", badMain); !res.IsError {
		t.Fatal("expected error when attempting to remove main worktree")
	}

	// 7. Concurrent safety smoke check across multiple Wave-2 read tools
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = srv.dispatchTool(context.Background(), "zenit_code_search", json.RawMessage(`{"query":"Base"}`))
			_ = srv.dispatchTool(context.Background(), "zenit_diff_review", json.RawMessage(`{"scope":"working"}`))
		}()
	}
	wg.Wait()
}
