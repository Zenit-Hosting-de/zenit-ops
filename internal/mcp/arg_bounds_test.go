package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGraphQueryClampsHugeMaxNodes(t *testing.T) {
	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: createSampleGoRepo(t), Version: "test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	res := srv.dispatchTool(context.Background(), "zenit_graph_query", json.RawMessage(`{"query":"Authenticate","maxNodes":1099511627776}`))
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content[0].Text)
	}
}

func TestDispatchToolRecoversPanic(t *testing.T) {
	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: t.TempDir(), Version: "test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.testToolHook = func(context.Context, string, json.RawMessage) (callToolResult, bool) {
		panic("boom-secret-detail")
	}
	res := srv.dispatchTool(context.Background(), "zenit_graph_query", json.RawMessage(`{}`))
	if !res.IsError {
		t.Fatalf("expected tool error after panic")
	}
	if strings.Contains(res.Content[0].Text, "boom-secret-detail") || strings.Contains(res.Content[0].Text, "goroutine") {
		t.Fatalf("panic details leaked into tool result: %s", res.Content[0].Text)
	}
}
