package providers

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

func readCmdStdin(t *testing.T, r io.Reader) string {
	t.Helper()
	if r == nil {
		t.Fatalf("expected cmd.Stdin to be non-nil")
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read cmd.Stdin: %v", err)
	}
	return string(b)
}

func assertNoStandaloneDashArg(t *testing.T, providerName string, args []string) {
	t.Helper()
	for _, a := range args {
		if a == "-" {
			t.Fatalf("%s argv MUST NEVER contain standalone '-': %#v", providerName, args)
		}
	}
}

func TestSessionResumeBuildCommand_AllAdapters(t *testing.T) {
	ctx := context.Background()
	largePrompt := strings.Repeat("L", LargePromptArgvThreshold+512)
	hugeAgyPrompt := strings.Repeat("H", antigravityArgvLimit()+1024)
	dashPrompt := "---\nsection: follow-up\n---\nContinue refactoring"

	t.Run("AntigravityAdapter --conversation short, dash, and stdin prompts", func(t *testing.T) {
		agy := NewAntigravityAdapter()

		// Short prompt with SessionID (with surrounding whitespace trimmed)
		cmd, err := agy.BuildCommand(ctx, RunRequest{
			Prompt:    "follow up question",
			Model:     "gemini-4-neon",
			Effort:    "high",
			SessionID: "  c3b66b04-872b-4fbe-a3a4-058a026ef20a  ",
			ExtraArgs: []string{"--output-format", "stream-json"},
		})
		if err != nil {
			t.Fatalf("agy short BuildCommand: %v", err)
		}
		wantShort := []string{
			"agy", "-p", "follow up question",
			"--dangerously-skip-permissions",
			"--model", "gemini-4-neon",
			"--effort", "high",
			"--conversation", "c3b66b04-872b-4fbe-a3a4-058a026ef20a",
			"--output-format", "stream-json",
		}
		if !reflect.DeepEqual(cmd.Args, wantShort) {
			t.Fatalf("agy short args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, wantShort)
		}
		assertNoStandaloneDashArg(t, "antigravity", cmd.Args)

		// Leading-dash prompt with SessionID uses --prompt=... and never emits "-"
		dashCmd, err := agy.BuildCommand(ctx, RunRequest{
			Prompt:    dashPrompt,
			SessionID: "conv-dash-1",
		})
		if err != nil {
			t.Fatalf("agy dash BuildCommand: %v", err)
		}
		wantDash := []string{"agy", "--prompt=" + dashPrompt, "--output-format", "stream-json", "--dangerously-skip-permissions", "--conversation", "conv-dash-1"}
		if !reflect.DeepEqual(dashCmd.Args, wantDash) {
			t.Fatalf("agy dash args mismatch:\ngot:  %#v\nwant: %#v", dashCmd.Args, wantDash)
		}
		assertNoStandaloneDashArg(t, "antigravity", dashCmd.Args)

		// Huge stdin prompt with SessionID omits -p, never emits "-", pipes stdin
		stdinCmd, err := agy.BuildCommand(ctx, RunRequest{
			Prompt:    hugeAgyPrompt,
			Model:     "gemini-4-neon",
			SessionID: "conv-stdin-99",
		})
		if err != nil {
			t.Fatalf("agy huge BuildCommand: %v", err)
		}
		wantStdin := []string{"agy", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-neon", "--conversation", "conv-stdin-99"}
		if !reflect.DeepEqual(stdinCmd.Args, wantStdin) {
			t.Fatalf("agy huge stdin args mismatch:\ngot:  %#v\nwant: %#v", stdinCmd.Args, wantStdin)
		}
		assertNoStandaloneDashArg(t, "antigravity", stdinCmd.Args)
		for _, a := range stdinCmd.Args {
			if a == "-p" {
				t.Fatalf("agy stdin command must omit -p: %#v", stdinCmd.Args)
			}
		}
		if got := readCmdStdin(t, stdinCmd.Stdin); got != hugeAgyPrompt {
			t.Fatalf("agy stdin mismatch: got len %d, want %d", len(got), len(hugeAgyPrompt))
		}

		// Explicit PromptViaStdin with SessionID
		explicitStdinCmd, err := agy.BuildCommand(ctx, RunRequest{
			Prompt:         "short via stdin",
			PromptViaStdin: true,
			SessionID:      "conv-explicit-stdin",
		})
		if err != nil {
			t.Fatalf("agy explicit stdin BuildCommand: %v", err)
		}
		if !reflect.DeepEqual(explicitStdinCmd.Args, []string{"agy", "--output-format", "stream-json", "--dangerously-skip-permissions", "--conversation", "conv-explicit-stdin"}) {
			t.Fatalf("unexpected explicit stdin args: %#v", explicitStdinCmd.Args)
		}
		assertNoStandaloneDashArg(t, "antigravity", explicitStdinCmd.Args)
		if got := readCmdStdin(t, explicitStdinCmd.Stdin); got != "short via stdin" {
			t.Fatalf("agy explicit stdin payload mismatch: %q", got)
		}

		// Whitespace-only SessionID must NOT add --conversation
		blankCmd, err := agy.BuildCommand(ctx, RunRequest{
			Prompt:    "fresh chat",
			SessionID: "   \t  ",
		})
		if err != nil {
			t.Fatalf("agy blank session BuildCommand: %v", err)
		}
		if !reflect.DeepEqual(blankCmd.Args, []string{"agy", "-p", "fresh chat", "--output-format", "stream-json", "--dangerously-skip-permissions"}) {
			t.Fatalf("expected no --conversation for whitespace SessionID, got %#v", blankCmd.Args)
		}
	})

	t.Run("ClaudeCodeAdapter --resume short, dash, and large stdin prompts", func(t *testing.T) {
		claude := NewClaudeCodeAdapter()

		// Short prompt with SessionID
		cmd, err := claude.BuildCommand(ctx, RunRequest{
			Prompt:    "continue fixing tests",
			Model:     "claude-sonnet-4-6",
			Effort:    "medium",
			SessionID: "  sess_claude_001  ",
		})
		if err != nil {
			t.Fatalf("claude short BuildCommand: %v", err)
		}
		wantShort := []string{
			"claude", "-p", "continue fixing tests",
			"--output-format", "stream-json",
			"--verbose",
			"--resume", "sess_claude_001",
			"--dangerously-skip-permissions",
			"--model", "claude-sonnet-4-6",
			"--effort", "medium",
		}
		if !reflect.DeepEqual(cmd.Args, wantShort) {
			t.Fatalf("claude short args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, wantShort)
		}
		assertNoStandaloneDashArg(t, "claude-code", cmd.Args)

		// Large prompt via stdin with SessionID (preserves -p without literal "-")
		largeCmd, err := claude.BuildCommand(ctx, RunRequest{
			Prompt:    largePrompt,
			Model:     "claude-opus-4-6",
			ReadOnly:  true,
			SessionID: "sess_claude_large",
		})
		if err != nil {
			t.Fatalf("claude large BuildCommand: %v", err)
		}
		wantLarge := []string{
			"claude", "-p",
			"--output-format", "stream-json",
			"--verbose",
			"--resume", "sess_claude_large",
			"--permission-mode", "plan",
			"--disallowedTools", "Edit,Write,NotebookEdit,Bash",
			"--model", "claude-opus-4-6",
		}
		if !reflect.DeepEqual(largeCmd.Args, wantLarge) {
			t.Fatalf("claude large args mismatch:\ngot:  %#v\nwant: %#v", largeCmd.Args, wantLarge)
		}
		assertNoStandaloneDashArg(t, "claude-code", largeCmd.Args)
		if got := readCmdStdin(t, largeCmd.Stdin); got != largePrompt {
			t.Fatalf("claude large stdin mismatch: got len %d, want %d", len(got), len(largePrompt))
		}

		// Leading-dash prompt with SessionID routes via stdin and never emits "-"
		dashCmd, err := claude.BuildCommand(ctx, RunRequest{
			Prompt:    dashPrompt,
			SessionID: "sess_claude_dash",
		})
		if err != nil {
			t.Fatalf("claude dash BuildCommand: %v", err)
		}
		assertNoStandaloneDashArg(t, "claude-code", dashCmd.Args)
		if dashCmd.Args[1] != "-p" || dashCmd.Args[2] != "--output-format" {
			t.Fatalf("expected leading-dash claude prompt to omit positional prompt, got %#v", dashCmd.Args)
		}
		if !strings.Contains(strings.Join(dashCmd.Args, " "), "--resume sess_claude_dash") {
			t.Fatalf("expected --resume sess_claude_dash in args, got %#v", dashCmd.Args)
		}
		if got := readCmdStdin(t, dashCmd.Stdin); got != dashPrompt {
			t.Fatalf("claude dash stdin mismatch: %q", got)
		}

		// Whitespace-only SessionID must NOT add --resume
		blankCmd, err := claude.BuildCommand(ctx, RunRequest{
			Prompt:    "fresh",
			SessionID: "   ",
		})
		if err != nil {
			t.Fatalf("claude blank session BuildCommand: %v", err)
		}
		if strings.Contains(strings.Join(blankCmd.Args, " "), "--resume") {
			t.Fatalf("expected no --resume for blank SessionID, got %#v", blankCmd.Args)
		}
	})

	t.Run("CodexAdapter exec resume short, read-only, and large stdin prompts", func(t *testing.T) {
		codex := NewCodexAdapter()

		// Short prompt with SessionID
		cmd, err := codex.BuildCommand(ctx, RunRequest{
			Prompt:    "add unit tests",
			Model:     "gpt-5.4",
			Effort:    "high",
			SessionID: "  0199a213-81c0-7800-8aa1-bbab2a035a53  ",
			ExtraArgs: []string{"--cd", "/repo"},
		})
		if err != nil {
			t.Fatalf("codex short BuildCommand: %v", err)
		}
		wantShort := []string{
			"codex", "exec", "resume", "0199a213-81c0-7800-8aa1-bbab2a035a53", "--json",
			"--full-auto",
			"--model", "gpt-5.4",
			"-c", "model_reasoning_effort=high",
			"--cd", "/repo",
			"add unit tests",
		}
		if !reflect.DeepEqual(cmd.Args, wantShort) {
			t.Fatalf("codex short resume args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, wantShort)
		}

		// ReadOnly + large prompt via stdin ("-") with SessionID
		largeCmd, err := codex.BuildCommand(ctx, RunRequest{
			Prompt:    largePrompt,
			Model:     "gpt-5.3-codex",
			Effort:    "medium",
			ReadOnly:  true,
			SessionID: "thread-ro-77",
			ExtraArgs: []string{"--skip-git-repo-check"},
		})
		if err != nil {
			t.Fatalf("codex large BuildCommand: %v", err)
		}
		wantLarge := []string{
			"codex", "exec", "resume", "thread-ro-77", "--json",
			"--sandbox", "read-only",
			"--model", "gpt-5.3-codex",
			"-c", "model_reasoning_effort=medium",
			"--skip-git-repo-check",
			"-",
		}
		if !reflect.DeepEqual(largeCmd.Args, wantLarge) {
			t.Fatalf("codex large resume args mismatch:\ngot:  %#v\nwant: %#v", largeCmd.Args, wantLarge)
		}
		if got := readCmdStdin(t, largeCmd.Stdin); got != largePrompt {
			t.Fatalf("codex large stdin mismatch: got len %d, want %d", len(got), len(largePrompt))
		}
	})

	t.Run("GeminiCLIAdapter --resume short, read-only, and large stdin prompts", func(t *testing.T) {
		gemini := NewGeminiCLIAdapter()

		// Short prompt with SessionID
		cmd, err := gemini.BuildCommand(ctx, RunRequest{
			Prompt:    "explain diff",
			Model:     "gemini-2.5-pro",
			SessionID: "  gem-sess-42  ",
		})
		if err != nil {
			t.Fatalf("gemini short BuildCommand: %v", err)
		}
		wantShort := []string{
			"gemini", "-p", "explain diff",
			"--output-format", "stream-json",
			"--resume", "gem-sess-42",
			"--yolo",
			"--model", "gemini-2.5-pro",
		}
		if !reflect.DeepEqual(cmd.Args, wantShort) {
			t.Fatalf("gemini short resume args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, wantShort)
		}

		// Large stdin prompt + ReadOnly with SessionID
		largeCmd, err := gemini.BuildCommand(ctx, RunRequest{
			Prompt:    largePrompt,
			Model:     "gemini-2.5-flash",
			ReadOnly:  true,
			SessionID: "gem-sess-large",
			ExtraArgs: []string{"--yolo", "-y", "--sandbox"},
		})
		if err != nil {
			t.Fatalf("gemini large BuildCommand: %v", err)
		}
		wantLarge := []string{
			"gemini", "-p", "",
			"--output-format", "stream-json",
			"--resume", "gem-sess-large",
			"--model", "gemini-2.5-flash",
			"--sandbox",
		}
		if !reflect.DeepEqual(largeCmd.Args, wantLarge) {
			t.Fatalf("gemini large resume args mismatch:\ngot:  %#v\nwant: %#v", largeCmd.Args, wantLarge)
		}
		if got := readCmdStdin(t, largeCmd.Stdin); got != largePrompt {
			t.Fatalf("gemini large stdin mismatch: got len %d, want %d", len(got), len(largePrompt))
		}
	})
}

func TestAntigravityStreamJSONParsing(t *testing.T) {
	agy := NewAntigravityAdapter()
	convID := "c3b66b04-872b-4fbe-a3a4-058a026ef20a"

	t.Run("init event extracts sessionId without spamming chat text", func(t *testing.T) {
		line := `{"event":"init","conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","init":{"cwd":"/home/user/project","tools":["ask_permission","run_command","write_to_file"],"permission_mode":"request-review","model":"gemini-4-neon"}}`
		p := agy.ParseStreamLine(line, false)
		if p.EventType != bus.EventTask {
			t.Fatalf("expected bus.EventTask for init, got %s", p.EventType)
		}
		if p.Message != "" {
			t.Fatalf("expected empty Message on init so chat is not spammed, got %q", p.Message)
		}
		if got := ExtractSessionID(p); got != convID {
			t.Fatalf("ExtractSessionID = %q, want %q", got, convID)
		}
		if p.Data["sessionId"] != convID {
			t.Fatalf("Data[sessionId] = %v, want %q", p.Data["sessionId"], convID)
		}
		if p.Data["model"] != "gemini-4-neon" {
			t.Fatalf("expected model extracted from init, got %v", p.Data["model"])
		}
	})

	t.Run("step_update user_input and checkpoint stay silent while capturing sessionId", func(t *testing.T) {
		userStep := `{"event":"step_update","step_update":{"conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","step_index":0,"state":"DONE","step_type":"user_input"}}`
		pu := agy.ParseStreamLine(userStep, false)
		if pu.EventType != bus.EventTask || pu.Message != "" {
			t.Fatalf("expected silent EventTask for user_input, got type=%s msg=%q", pu.EventType, pu.Message)
		}
		if ExtractSessionID(pu) != convID {
			t.Fatalf("expected sessionId %q, got %q", convID, ExtractSessionID(pu))
		}

		cpStep := `{"event":"step_update","step_update":{"conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","step_index":4,"state":"DONE","step_type":"checkpoint","duration_seconds":0.53,"usage":{"input_tokens":116,"output_tokens":7,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":123}}}`
		pc := agy.ParseStreamLine(cpStep, false)
		if pc.EventType != bus.EventTask || pc.Message != "" {
			t.Fatalf("expected silent EventTask for checkpoint, got type=%s msg=%q", pc.EventType, pc.Message)
		}
		if pc.Usage == nil || pc.Usage.InputTokens != 116 || pc.Usage.OutputTokens != 7 || pc.Usage.IsAggregate {
			t.Fatalf("unexpected checkpoint usage: %+v", pc.Usage)
		}
	})

	t.Run("step_update agent_response emits text_delta, delta flag, sessionId, and per-step usage", func(t *testing.T) {
		activeLine := `{"event":"step_update","step_update":{"conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"Git rebase "}}`
		p1 := agy.ParseStreamLine(activeLine, false)
		if p1.EventType != bus.EventStdout {
			t.Fatalf("expected bus.EventStdout for agent_response, got %s", p1.EventType)
		}
		if p1.Message != "Git rebase " {
			t.Fatalf("expected exact text_delta with trailing space preserved, got %q", p1.Message)
		}
		if delta, _ := p1.Data["delta"].(bool); !delta {
			t.Fatalf("expected Data[delta]=true, got %#v", p1.Data["delta"])
		}
		if ExtractSessionID(p1) != convID {
			t.Fatalf("ExtractSessionID = %q, want %q", ExtractSessionID(p1), convID)
		}
		if p1.Usage != nil {
			t.Fatalf("expected nil usage on ACTIVE chunk without usage, got %+v", p1.Usage)
		}

		doneLine := `{"event":"step_update","step_update":{"conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"rewrites commit history.\n","duration_seconds":6.28,"usage":{"input_tokens":10302,"output_tokens":582,"thinking_tokens":551,"cache_read_tokens":8113,"total_tokens":10884}}}`
		p2 := agy.ParseStreamLine(doneLine, false)
		if p2.EventType != bus.EventStdout || p2.Message != "rewrites commit history.\n" {
			t.Fatalf("unexpected DONE agent_response: type=%s msg=%q", p2.EventType, p2.Message)
		}
		if delta, _ := p2.Data["delta"].(bool); !delta {
			t.Fatalf("expected Data[delta]=true on DONE agent_response")
		}
		if p2.Usage == nil || p2.Usage.InputTokens != 10302 || p2.Usage.OutputTokens != 582 || p2.Usage.CacheReadTokens != 8113 || p2.Usage.IsAggregate {
			t.Fatalf("unexpected per-step usage: %+v", p2.Usage)
		}
	})

	t.Run("step_update tool emits EventToolCall with clean tool name and parameters summary", func(t *testing.T) {
		toolActive := `{"event":"step_update","step_update":{"conversation_id":"edb1c8c1-50ba-4f3f-87eb-412d0e9d47c3","step_index":4,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"echo hello_headless_demo"}}}}`
		pt1 := agy.ParseStreamLine(toolActive, false)
		if pt1.EventType != bus.EventToolCall {
			t.Fatalf("expected bus.EventToolCall, got %s", pt1.EventType)
		}
		if pt1.ToolName != "run_command" || pt1.Data["toolName"] != "run_command" {
			t.Fatalf("expected toolName run_command, got ToolName=%q Data=%v", pt1.ToolName, pt1.Data["toolName"])
		}
		if ExtractSessionID(pt1) != "edb1c8c1-50ba-4f3f-87eb-412d0e9d47c3" {
			t.Fatalf("unexpected sessionId: %q", ExtractSessionID(pt1))
		}
		if pt1.Data["state"] != "ACTIVE" {
			t.Fatalf("expected state ACTIVE, got %v", pt1.Data["state"])
		}
		if !strings.Contains(pt1.Message, "run_command") || !strings.Contains(pt1.Message, "echo hello_headless_demo") {
			t.Fatalf("expected tool name + param summary in Message, got %q", pt1.Message)
		}

		toolDone := `{"event":"step_update","step_update":{"conversation_id":"edb1c8c1-50ba-4f3f-87eb-412d0e9d47c3","step_index":4,"state":"DONE","step_type":"tool","tool_name":"run_command","duration_seconds":0.07,"tool_info":{"name":"run_command","parameters":{"CommandLine":"echo hello_headless_demo"},"output":"hello_headless_demo\r\n"}}}`
		pt2 := agy.ParseStreamLine(toolDone, false)
		if pt2.EventType != bus.EventToolCall || pt2.ToolName != "run_command" || pt2.Data["state"] != "DONE" {
			t.Fatalf("unexpected DONE tool event: %+v", pt2)
		}
	})

	t.Run("result SUCCESS emits aggregate UsageHint, sessionId, finalResponse, and resultEvent", func(t *testing.T) {
		resLine := `{"event":"result","result":{"conversation_id":"c3b66b04-872b-4fbe-a3a4-058a026ef20a","status":"SUCCESS","response":"Git rebase rewrites commit history.\n","duration_seconds":6.88,"num_turns":1,"usage":{"input_tokens":10418,"output_tokens":589,"thinking_tokens":551,"cache_read_tokens":8113,"total_tokens":11007}}}`
		pr := agy.ParseStreamLine(resLine, false)
		if pr.EventType != bus.EventHandoff {
			t.Fatalf("expected bus.EventHandoff for SUCCESS result, got %s", pr.EventType)
		}
		if ExtractSessionID(pr) != convID {
			t.Fatalf("ExtractSessionID = %q, want %q", ExtractSessionID(pr), convID)
		}
		if isRes, _ := pr.Data["resultEvent"].(bool); !isRes {
			t.Fatalf("expected Data[resultEvent]=true")
		}
		if pr.Data["finalResponse"] != "Git rebase rewrites commit history.\n" {
			t.Fatalf("unexpected finalResponse: %#v", pr.Data["finalResponse"])
		}
		if pr.Message != "" {
			t.Fatalf("expected empty Message on stream-json result to prevent duplicating streamed deltas, got %q", pr.Message)
		}
		if pr.Usage == nil || !pr.Usage.IsAggregate || pr.Usage.InputTokens != 10418 || pr.Usage.OutputTokens != 589 || pr.Usage.CacheReadTokens != 8113 {
			t.Fatalf("unexpected aggregate result usage: %+v", pr.Usage)
		}
	})

	t.Run("result ERROR emits EventStderr with error message and sessionId", func(t *testing.T) {
		errLine := `{"event":"result","result":{"conversation_id":"4fae3a70-409d-42a4-86ea-9de206a49ff4","status":"ERROR","response":"","error":"invalid model selection: unknown model","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0}}}`
		pe := agy.ParseStreamLine(errLine, false)
		if pe.EventType != bus.EventStderr {
			t.Fatalf("expected bus.EventStderr for ERROR result, got %s", pe.EventType)
		}
		if pe.Message != "invalid model selection: unknown model" {
			t.Fatalf("unexpected error message: %q", pe.Message)
		}
		if ExtractSessionID(pe) != "4fae3a70-409d-42a4-86ea-9de206a49ff4" {
			t.Fatalf("ExtractSessionID = %q", ExtractSessionID(pe))
		}
		if isRes, _ := pe.Data["resultEvent"].(bool); !isRes {
			t.Fatalf("expected Data[resultEvent]=true on ERROR result")
		}
	})

	t.Run("plain text non-JSON and stderr lines remain unchanged", func(t *testing.T) {
		plain := agy.ParseStreamLine("  Plain text response line", false)
		if plain.EventType != bus.EventStdout || plain.Message != "  Plain text response line" || ExtractSessionID(plain) != "" {
			t.Fatalf("unexpected plain text parse: %+v", plain)
		}
		brokenJSON := agy.ParseStreamLine("{not valid json", false)
		if brokenJSON.EventType != bus.EventStdout || brokenJSON.Message != "{not valid json" {
			t.Fatalf("unexpected malformed JSON parse: %+v", brokenJSON)
		}
		errOut := agy.ParseStreamLine("  warning: auth cache refreshed  ", true)
		if errOut.EventType != bus.EventStderr || errOut.Message != "warning: auth cache refreshed" {
			t.Fatalf("unexpected stderr parse: %+v", errOut)
		}
	})
}

func TestAntigravityRunUsageDeduplication(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "agy")
	script := `#!/bin/sh
printf '%s\n' '{"event":"init","conversation_id":"conv-run-1","init":{"cwd":"/repo","model":"gemini-4-neon"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-run-1","step_index":0,"state":"DONE","step_type":"user_input"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-run-1","step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"Hello "}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-run-1","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"world!","usage":{"input_tokens":10302,"output_tokens":582,"cache_read_tokens":8113}}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-run-1","step_index":2,"state":"DONE","step_type":"checkpoint","usage":{"input_tokens":116,"output_tokens":7,"cache_read_tokens":0}}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-run-1","status":"SUCCESS","response":"Hello world!","num_turns":1,"usage":{"input_tokens":10418,"output_tokens":589,"cache_read_tokens":8113}}}'
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}

	adapter := &AntigravityAdapter{binary: scriptPath}
	var streamed strings.Builder
	var sessionIDs []string
	var usageEvents []UsageHint
	var finalResp string

	err := adapter.Run(context.Background(), RunRequest{Prompt: "say hi", AgentName: "agy-test"}, func(line ParsedLine) {
		if sid := ExtractSessionID(line); sid != "" {
			sessionIDs = append(sessionIDs, sid)
		}
		if line.EventType == bus.EventStdout {
			streamed.WriteString(line.Message)
		}
		if line.Data != nil {
			if fr, ok := line.Data["finalResponse"].(string); ok && fr != "" {
				finalResp = fr
			}
		}
		if line.Usage != nil {
			usageEvents = append(usageEvents, *line.Usage)
		}
	})
	if err != nil {
		t.Fatalf("agy Run failed: %v", err)
	}
	if streamed.String() != "Hello world!" {
		t.Fatalf("streamed delta text = %q, want %q", streamed.String(), "Hello world!")
	}
	if finalResp != "Hello world!" {
		t.Fatalf("finalResponse = %q, want %q", finalResp, "Hello world!")
	}
	if len(sessionIDs) == 0 || sessionIDs[0] != "conv-run-1" {
		t.Fatalf("expected captured sessionId conv-run-1, got %v", sessionIDs)
	}
	if len(usageEvents) != 1 {
		t.Fatalf("expected exactly 1 aggregate usage event (no 2x double-counting), got %d: %+v", len(usageEvents), usageEvents)
	}
	u := usageEvents[0]
	if !u.IsAggregate || u.InputTokens != 10418 || u.OutputTokens != 589 || u.CacheReadTokens != 8113 || u.Model != "gemini-4-neon" {
		t.Fatalf("unexpected reconciled antigravity usage: %+v", u)
	}
}

func TestAntigravityPipelineStreamJSONUsage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	makeFakeAgy := func(t *testing.T, emitResult bool) string {
		t.Helper()
		dir := t.TempDir()
		scriptPath := filepath.Join(dir, "agy")
		resultLine := ""
		if emitResult {
			resultLine = `printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-pipe-1","status":"SUCCESS","response":"Pipeline done","num_turns":1,"usage":{"input_tokens":4200,"output_tokens":310,"cache_read_tokens":1500}}}'`
		}
		// Only emit NDJSON when `--output-format stream-json` is actually passed on argv,
		// mirroring real `agy` CLI behavior (default output format is plain text).
		script := `#!/bin/sh
has_stream_json=0
prev=""
for arg in "$@"; do
  if [ "$prev" = "--output-format" ] && [ "$arg" = "stream-json" ]; then
    has_stream_json=1
  fi
  if [ "$arg" = "--output-format=stream-json" ]; then
    has_stream_json=1
  fi
  prev="$arg"
done
if [ "$has_stream_json" -ne 1 ]; then
  printf 'Plain text response without stream-json\n'
  exit 0
fi
printf '%s\n' '{"event":"init","conversation_id":"conv-pipe-1","init":{"cwd":"/repo","model":"gemini-4-neon-xhigh"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-pipe-1","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"Pipeline done","usage":{"input_tokens":4200,"output_tokens":310,"cache_read_tokens":1500}}}'
` + resultLine + "\n"
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write fake agy: %v", err)
		}
		return scriptPath
	}

	t.Run("pipeline run emits antigravity-stream-json usage without ExtraArgs", func(t *testing.T) {
		adapter := &AntigravityAdapter{binary: makeFakeAgy(t, true)}
		var usageEvents []UsageHint
		err := adapter.Run(context.Background(), RunRequest{
			Prompt:    "run pipeline layer",
			Model:     "gemini-4-neon-xhigh",
			Mode:      "pipeline",
			AgentName: "pipeline:builder",
		}, func(line ParsedLine) {
			if line.Usage != nil {
				usageEvents = append(usageEvents, *line.Usage)
			}
		})
		if err != nil {
			t.Fatalf("pipeline agy Run failed: %v", err)
		}
		if len(usageEvents) != 1 {
			t.Fatalf("expected 1 structured usage event (not char-fallback), got %d: %+v", len(usageEvents), usageEvents)
		}
		u := usageEvents[0]
		if u.Source != "antigravity-stream-json" || !u.IsAggregate || u.InputTokens != 4200 || u.OutputTokens != 310 || u.CacheReadTokens != 1500 || u.Model != "gemini-4-neon-xhigh" {
			t.Fatalf("unexpected pipeline usage: %+v", u)
		}
	})

	t.Run("pipeline run without terminal result falls back to antigravity-stream-json-steps", func(t *testing.T) {
		adapter := &AntigravityAdapter{binary: makeFakeAgy(t, false)}
		var usageEvents []UsageHint
		err := adapter.Run(context.Background(), RunRequest{
			Prompt:    "run pipeline layer",
			Model:     "gemini-4-neon-xhigh",
			Mode:      "pipeline",
			AgentName: "pipeline:verifier",
		}, func(line ParsedLine) {
			if line.Usage != nil {
				usageEvents = append(usageEvents, *line.Usage)
			}
		})
		if err != nil {
			t.Fatalf("pipeline agy Run (step fallback) failed: %v", err)
		}
		if len(usageEvents) != 1 {
			t.Fatalf("expected 1 step-fallback usage event, got %d: %+v", len(usageEvents), usageEvents)
		}
		u := usageEvents[0]
		if u.Source != "antigravity-stream-json-steps" || !u.IsAggregate || u.InputTokens != 4200 || u.OutputTokens != 310 || u.CacheReadTokens != 1500 || u.Model != "gemini-4-neon-xhigh" {
			t.Fatalf("unexpected step-fallback usage: %+v", u)
		}
	})
}

func TestClaudeCodexGeminiSessionIDAndStreamParsing(t *testing.T) {
	t.Run("Claude Code extracts session_id on system/init, assistant (text+tool), and result + finalResponse", func(t *testing.T) {
		claude := NewClaudeCodeAdapter()
		wantSID := "sess-claude-9f8e7d"

		initLine := `{"type":"system","subtype":"init","session_id":"sess-claude-9f8e7d","model":"claude-sonnet-4-6","tools":["Read","Bash"]}`
		pInit := claude.ParseStreamLine(initLine, false)
		if pInit.EventType != bus.EventTask {
			t.Fatalf("expected EventTask for system/init, got %s", pInit.EventType)
		}
		if ExtractSessionID(pInit) != wantSID || pInit.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on system/init, got %q / %v", wantSID, ExtractSessionID(pInit), pInit.Data["sessionId"])
		}

		asstText := `{"type":"assistant","session_id":"sess-claude-9f8e7d","message":{"id":"msg_1","model":"claude-sonnet-4-6","content":[{"type":"text","text":"Analyzing repo..."}],"usage":{"input_tokens":500,"output_tokens":40}}}`
		pText := claude.ParseStreamLine(asstText, false)
		if pText.EventType != bus.EventChat || pText.Message != "Analyzing repo..." {
			t.Fatalf("unexpected assistant text parse: %+v", pText)
		}
		if ExtractSessionID(pText) != wantSID || pText.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on assistant text, got %q", wantSID, ExtractSessionID(pText))
		}

		asstTool := `{"type":"assistant","session_id":"sess-claude-9f8e7d","message":{"id":"msg_2","model":"claude-sonnet-4-6","content":[{"type":"tool_use","name":"Read","input":{"file_path":"main.go"}}]}}`
		pTool := claude.ParseStreamLine(asstTool, false)
		if pTool.EventType != bus.EventToolCall || pTool.ToolName != "Read" {
			t.Fatalf("unexpected assistant tool parse: %+v", pTool)
		}
		if ExtractSessionID(pTool) != wantSID || pTool.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on assistant tool_use, got %q", wantSID, ExtractSessionID(pTool))
		}

		resLine := `{"type":"result","subtype":"success","is_error":false,"session_id":"sess-claude-9f8e7d","result":"Done inspecting.","total_cost_usd":0.015,"usage":{"input_tokens":1200,"output_tokens":150,"cache_read_input_tokens":300}}`
		pRes := claude.ParseStreamLine(resLine, false)
		if pRes.EventType != bus.EventHandoff {
			t.Fatalf("expected EventHandoff on result, got %s", pRes.EventType)
		}
		if ExtractSessionID(pRes) != wantSID || pRes.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on result, got %q", wantSID, ExtractSessionID(pRes))
		}
		if isRes, _ := pRes.Data["resultEvent"].(bool); !isRes {
			t.Fatalf("expected Data[resultEvent]=true on claude result")
		}
		if pRes.Data["finalResponse"] != "Done inspecting." {
			t.Fatalf("expected Data[finalResponse]='Done inspecting.', got %#v", pRes.Data["finalResponse"])
		}
		if pRes.Usage == nil || !pRes.Usage.IsAggregate || pRes.Usage.InputTokens != 1200 || pRes.Usage.OutputTokens != 150 || pRes.Usage.CostUSD != 0.015 {
			t.Fatalf("unexpected claude result usage: %+v", pRes.Usage)
		}
	})

	t.Run("Codex exec --json extracts thread_id and session_id plus tools, chat, and usage", func(t *testing.T) {
		codex := NewCodexAdapter()
		wantThreadID := "0199a213-81c0-7800-8aa1-bbab2a035a53"

		started := `{"type":"thread.started","thread_id":"0199a213-81c0-7800-8aa1-bbab2a035a53"}`
		pStart := codex.ParseStreamLine(started, false)
		if pStart.EventType != bus.EventTask || pStart.Message != "" {
			t.Fatalf("expected silent EventTask for thread.started, got type=%s msg=%q", pStart.EventType, pStart.Message)
		}
		if ExtractSessionID(pStart) != wantThreadID || pStart.Data["sessionId"] != wantThreadID {
			t.Fatalf("expected sessionId %q from thread.started, got %q / %v", wantThreadID, ExtractSessionID(pStart), pStart.Data["sessionId"])
		}

		// Also support session_id on any other Codex JSON event
		altLine := `{"type":"item.completed","session_id":"codex-sess-alt","item":{"id":"item_1","type":"agent_message","text":"Tests updated."}}`
		pAlt := codex.ParseStreamLine(altLine, false)
		if pAlt.EventType != bus.EventChat || pAlt.Message != "Tests updated." {
			t.Fatalf("unexpected codex item.completed parse: %+v", pAlt)
		}
		if ExtractSessionID(pAlt) != "codex-sess-alt" {
			t.Fatalf("expected codex-sess-alt, got %q", ExtractSessionID(pAlt))
		}

		cmdItem := `{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"go test ./internal/providers/..."}}`
		pCmd := codex.ParseStreamLine(cmdItem, false)
		if pCmd.EventType != bus.EventToolCall || pCmd.ToolName != "command_execution" {
			t.Fatalf("unexpected codex command_execution parse: %+v", pCmd)
		}

		turnDone := `{"type":"turn.completed","usage":{"input_tokens":24763,"cached_input_tokens":24448,"output_tokens":122}}`
		pDone := codex.ParseStreamLine(turnDone, false)
		if pDone.Usage == nil || !pDone.Usage.IsAggregate || pDone.Usage.InputTokens != 24763 || pDone.Usage.CacheReadTokens != 24448 || pDone.Usage.OutputTokens != 122 {
			t.Fatalf("unexpected codex turn.completed usage: %+v", pDone.Usage)
		}
		if isRes, _ := pDone.Data["resultEvent"].(bool); !isRes {
			t.Fatalf("expected Data[resultEvent]=true on codex turn.completed")
		}
	})

	t.Run("Gemini CLI stream-json extracts session_id on init/result plus message deltas, tools, and stats", func(t *testing.T) {
		gemini := NewGeminiCLIAdapter()
		wantSID := "gem-session-8842"

		initLine := `{"type":"init","timestamp":"2026-04-01T10:00:00Z","session_id":"gem-session-8842","model":"gemini-2.5-pro"}`
		pInit := gemini.ParseStreamLine(initLine, false)
		if pInit.EventType != bus.EventTask || pInit.Message != "" {
			t.Fatalf("expected silent EventTask for gemini init, got type=%s msg=%q", pInit.EventType, pInit.Message)
		}
		if ExtractSessionID(pInit) != wantSID || pInit.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on gemini init, got %q", wantSID, ExtractSessionID(pInit))
		}

		msgLine := `{"type":"message","role":"assistant","content":"Checking files...","delta":true}`
		pMsg := gemini.ParseStreamLine(msgLine, false)
		if pMsg.EventType != bus.EventChat || pMsg.Message != "Checking files..." {
			t.Fatalf("unexpected gemini message parse: %+v", pMsg)
		}

		toolLine := `{"type":"tool_use","tool_name":"read_file","tool_id":"t1","parameters":{"path":"internal/providers/adapters.go"}}`
		pTool := gemini.ParseStreamLine(toolLine, false)
		if pTool.EventType != bus.EventToolCall || pTool.ToolName != "read_file" {
			t.Fatalf("unexpected gemini tool_use parse: %+v", pTool)
		}
		if !strings.Contains(pTool.Message, "read_file") || !strings.Contains(pTool.Message, "adapters.go") {
			t.Fatalf("expected tool name and path in gemini tool message, got %q", pTool.Message)
		}

		resLine := `{"type":"result","status":"success","session_id":"gem-session-8842","stats":{"total_tokens":1500,"input_tokens":1200,"output_tokens":300,"cached":200,"models":{"gemini-2.5-pro":{"tokens":{"prompt":1200,"candidates":300,"cached":200}}}}}`
		pRes := gemini.ParseStreamLine(resLine, false)
		if ExtractSessionID(pRes) != wantSID || pRes.Data["sessionId"] != wantSID {
			t.Fatalf("expected sessionId %q on gemini result, got %q", wantSID, ExtractSessionID(pRes))
		}
		if isRes, _ := pRes.Data["resultEvent"].(bool); !isRes {
			t.Fatalf("expected Data[resultEvent]=true on gemini result")
		}
		if pRes.Usage == nil || !pRes.Usage.IsAggregate || pRes.Usage.InputTokens != 1200 || pRes.Usage.OutputTokens != 300 || pRes.Usage.CacheReadTokens != 200 || pRes.Usage.Model != "gemini-2.5-pro" {
			t.Fatalf("unexpected gemini result usage: %+v", pRes.Usage)
		}
	})

	t.Run("ExtractSessionID handles nil data, direct keys, and nested payloads", func(t *testing.T) {
		if got := ExtractSessionID(ParsedLine{}); got != "" {
			t.Fatalf("expected empty for nil Data, got %q", got)
		}
		if got := ExtractSessionID(ParsedLine{Data: map[string]any{"sessionId": "  s-1  "}}); got != "s-1" {
			t.Fatalf("expected s-1, got %q", got)
		}
		if got := ExtractSessionID(ParsedLine{Data: map[string]any{"thread_id": "t-2"}}); got != "t-2" {
			t.Fatalf("expected t-2, got %q", got)
		}
		if got := ExtractSessionID(ParsedLine{Data: map[string]any{"conversation_id": "c-3"}}); got != "c-3" {
			t.Fatalf("expected c-3, got %q", got)
		}
		if got := ExtractSessionID(ParsedLine{Data: map[string]any{"step_update": map[string]any{"conversation_id": "c-nested"}}}); got != "c-nested" {
			t.Fatalf("expected c-nested, got %q", got)
		}
	})
}

func TestAntigravityDeltaLineBuffering(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake agy test is unix-only")
	}
	dir := t.TempDir()
	fakeAgy := filepath.Join(dir, "fake-agy")
	script := `#!/bin/sh
printf '%s\n' '{"event":"init","conversation_id":"conv-buf-1","init":{"model":"gemini-4-neon"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","text_delta":"STATUS: DO"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","text_delta":"NE\nSUMMARY: Read-on"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_index":1,"step_type":"agent_response","text_delta":"ly Prüfung abgeschlossen"}}'
printf '%s\n' '{"event":"result","result":{"status":"ok","conversation_id":"conv-buf-1","usage":{"input_tokens":100,"output_tokens":50}}}'
`
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	adapter := &AntigravityAdapter{binary: fakeAgy}
	var stdoutLines []string
	err := adapter.Run(context.Background(), RunRequest{Prompt: "test"}, func(pl ParsedLine) {
		if pl.EventType == bus.EventStdout {
			stdoutLines = append(stdoutLines, pl.Message)
		}
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if len(stdoutLines) != 2 || stdoutLines[0] != "STATUS: DONE" || stdoutLines[1] != "SUMMARY: Read-only Prüfung abgeschlossen" {
		t.Fatalf("expected 2 coalesced lines [STATUS: DONE, SUMMARY: Read-only Prüfung abgeschlossen], got %q", stdoutLines)
	}
}

func TestAntigravityStepUpdateToolStatusAndLiveUsage(t *testing.T) {
	agy := NewAntigravityAdapter()

	t.Run("step_update with tool step_type without text_delta produces readable status line", func(t *testing.T) {
		runCmdLine := `{"event":"step_update","step_update":{"conversation_id":"conv-step-1","step_index":3,"state":"DONE","step_type":"run_command"}}`
		p1 := agy.ParseStreamLine(runCmdLine, false)
		if p1.EventType != bus.EventToolCall {
			t.Fatalf("expected bus.EventToolCall for run_command step_type, got %s", p1.EventType)
		}
		if p1.ToolName != "run_command" {
			t.Fatalf("expected ToolName=run_command, got %q", p1.ToolName)
		}
		if p1.Message != "[step 3] run_command (DONE)" {
			t.Fatalf("unexpected Message: got %q, want %q", p1.Message, "[step 3] run_command (DONE)")
		}
		if p1.Data["stepStatus"] != true {
			t.Fatalf("expected Data[stepStatus]=true, got %#v", p1.Data["stepStatus"])
		}

		viewFileLine := `{"event":"step_update","step_update":{"conversation_id":"conv-step-1","step_index":5,"state":"ACTIVE","step_type":"view_file","tool_info":{"name":"view_file","parameters":{"Path":"internal/providers/adapters.go"}}}}`
		p2 := agy.ParseStreamLine(viewFileLine, false)
		if p2.EventType != bus.EventToolCall || p2.ToolName != "view_file" {
			t.Fatalf("unexpected view_file event: type=%s tool=%q", p2.EventType, p2.ToolName)
		}
		if !strings.HasPrefix(p2.Message, "[step 5] view_file (ACTIVE)") || !strings.Contains(p2.Message, "adapters.go") {
			t.Fatalf("expected step status + param summary, got %q", p2.Message)
		}

		thinkingLine := `{"event":"step_update","step_update":{"conversation_id":"conv-step-1","step_index":2,"state":"ACTIVE","step_type":"thinking"}}`
		p3 := agy.ParseStreamLine(thinkingLine, false)
		if p3.EventType != bus.EventTask || p3.ToolName != "" {
			t.Fatalf("expected EventTask without ToolName for thinking step, got type=%s tool=%q", p3.EventType, p3.ToolName)
		}
		if p3.Message != "[step 2] thinking (ACTIVE)" {
			t.Fatalf("unexpected thinking status message: %q", p3.Message)
		}
	})

	t.Run("Run deduplicates identical step status heartbeats and attaches cumulative liveUsage without double-counting", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell script fake agy test is unix-only")
		}
		dir := t.TempDir()
		fakeAgy := filepath.Join(dir, "fake-agy")
		script := `#!/bin/sh
printf '%s\n' '{"event":"init","conversation_id":"conv-live-1","init":{"model":"gemini-4-neon"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-live-1","step_index":3,"state":"ACTIVE","step_type":"run_command"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-live-1","step_index":3,"state":"ACTIVE","step_type":"run_command"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-live-1","step_index":3,"state":"DONE","step_type":"run_command","usage":{"input_tokens":500,"output_tokens":120,"cache_read_tokens":200}}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-live-1","step_index":4,"state":"DONE","step_type":"replace_file_content","usage":{"input_tokens":700,"output_tokens":180,"cache_read_tokens":300}}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-live-1","status":"SUCCESS","response":"All done","usage":{"input_tokens":1200,"output_tokens":300,"cache_read_tokens":500}}}'
`
		if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
			t.Fatalf("write fake agy: %v", err)
		}
		adapter := &AntigravityAdapter{binary: fakeAgy}
		var nonEmptyMsgs []string
		var liveUsages []map[string]any
		var usageEvents []UsageHint

		err := adapter.Run(context.Background(), RunRequest{Prompt: "live test"}, func(pl ParsedLine) {
			if pl.Message != "" {
				nonEmptyMsgs = append(nonEmptyMsgs, pl.Message)
			}
			if pl.Data != nil {
				if lu, ok := pl.Data["liveUsage"].(map[string]any); ok {
					liveUsages = append(liveUsages, lu)
				}
			}
			if pl.Usage != nil {
				usageEvents = append(usageEvents, *pl.Usage)
			}
		})
		if err != nil {
			t.Fatalf("Run failed: %v", err)
		}

		wantMsgs := []string{
			"[step 3] run_command (ACTIVE)",
			"[step 3] run_command (DONE)",
			"[step 4] replace_file_content (DONE)",
		}
		if !reflect.DeepEqual(nonEmptyMsgs, wantMsgs) {
			t.Fatalf("unexpected deduplicated step messages:\ngot:  %#v\nwant: %#v", nonEmptyMsgs, wantMsgs)
		}

		if len(liveUsages) != 2 {
			t.Fatalf("expected 2 cumulative liveUsage snapshots during run, got %d: %#v", len(liveUsages), liveUsages)
		}
		if liveUsages[0]["inputTokens"] != int64(500) || liveUsages[0]["outputTokens"] != int64(120) || liveUsages[0]["totalTokens"] != int64(820) {
			t.Fatalf("unexpected first liveUsage snapshot: %#v", liveUsages[0])
		}
		if liveUsages[1]["inputTokens"] != int64(1200) || liveUsages[1]["outputTokens"] != int64(300) || liveUsages[1]["totalTokens"] != int64(2000) {
			t.Fatalf("unexpected second cumulative liveUsage snapshot: %#v", liveUsages[1])
		}

		if len(usageEvents) != 1 || !usageEvents[0].IsAggregate || usageEvents[0].InputTokens != 1200 || usageEvents[0].OutputTokens != 300 {
			t.Fatalf("expected exactly 1 aggregate UsageHint (no double-counting), got %#v", usageEvents)
		}
	})
}
