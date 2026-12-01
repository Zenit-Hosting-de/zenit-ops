package providers

import (
	"context"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestClaudeCodeStreamJSONParsing(t *testing.T) {
	adapter := NewClaudeCodeAdapter()

	assistantLine := `{"type":"assistant","message":{"model":"claude-sonnet-4-5","content":[{"type":"text","text":"Prüfe Go-Module..."}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}`
	p1 := adapter.ParseStreamLine(assistantLine, false)
	if p1.EventType != bus.EventChat {
		t.Fatalf("expected chat event, got %s", p1.EventType)
	}
	if p1.Message != "Prüfe Go-Module..." {
		t.Fatalf("unexpected message: %q", p1.Message)
	}
	if p1.Usage == nil || p1.Usage.InputTokens != 1200 || p1.Usage.OutputTokens != 85 || p1.Usage.CacheReadTokens != 400 {
		t.Fatalf("unexpected usage: %+v", p1.Usage)
	}

	toolLine := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`
	p2 := adapter.ParseStreamLine(toolLine, false)
	if p2.EventType != bus.EventToolCall || p2.ToolName != "Bash" {
		t.Fatalf("expected tool_call Bash, got %+v", p2)
	}

	resultLine := `{"type":"result","result":"Alle Tests bestanden.","total_cost_usd":0.0421,"usage":{"input_tokens":3000,"output_tokens":600,"cache_read_input_tokens":1500}}`
	p3 := adapter.ParseStreamLine(resultLine, false)
	if p3.EventType != bus.EventHandoff {
		t.Fatalf("expected handoff event, got %s", p3.EventType)
	}
	if p3.Usage == nil || p3.Usage.CostUSD != 0.0421 {
		t.Fatalf("expected cost 0.0421, got %+v", p3.Usage)
	}
}

func TestCustomAdapterBuildCommand(t *testing.T) {
	custom := NewCustomAdapter(config.CustomProviderConfig{
		Label:               "Local Runner",
		Command:             "echo",
		NonInteractiveFlags: []string{"-n"},
		Args:                []string{"prompt={{prompt}}"},
	})

	cmd, err := custom.BuildCommand(context.Background(), RunRequest{Prompt: "hello world"})
	if err != nil {
		t.Fatalf("BuildCommand: %v", err)
	}
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "prompt=hello world") || !strings.Contains(joined, "-n") {
		t.Fatalf("unexpected command args: %v", cmd.Args)
	}
}

func TestDiscoverBinary(t *testing.T) {
	st := discoverBinary(context.Background(), "git-test", "Git", "git")
	if !st.Found || st.ResolvedPath == "" {
		t.Fatalf("expected git to be found in PATH: %+v", st)
	}
	if st.Version == "" {
		t.Fatalf("expected git version to be discovered")
	}

	missing := discoverBinary(context.Background(), "none", "Missing", "definitely-nonexistent-cli-xyz")
	if missing.Found {
		t.Fatalf("expected nonexistent binary not to be found")
	}
}
