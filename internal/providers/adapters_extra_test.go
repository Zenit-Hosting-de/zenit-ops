package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type stubProvider struct {
	id     string
	name   string
	binary string
	status ProviderStatus
}

func (s *stubProvider) ID() string     { return s.id }
func (s *stubProvider) Name() string   { return s.name }
func (s *stubProvider) Binary() string { return s.binary }
func (s *stubProvider) Discover(ctx context.Context) ProviderStatus {
	return s.status
}
func (s *stubProvider) BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error) {
	return nil, errors.New("not implemented")
}
func (s *stubProvider) ParseStreamLine(line string, isStderr bool) ParsedLine {
	return ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (s *stubProvider) Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error {
	return errors.New("not implemented")
}

func TestRegistryLifecycleAndStatuses(t *testing.T) {
	reg := NewRegistry(config.CustomProviderConfig{Command: "nonexistent-custom-cli"})

	wantBuiltins := []string{"antigravity", "claude-code", "codex", "gemini-cli", "custom"}
	for _, id := range wantBuiltins {
		if p, ok := reg.Get(id); !ok || p == nil || p.ID() != id {
			t.Fatalf("expected built-in provider %q to be registered, got (%v, %v)", id, p, ok)
		}
	}
	if _, ok := reg.Get("does-not-exist"); ok {
		t.Fatalf("expected unknown provider lookup to return false")
	}

	// Before DiscoverAll, Statuses returns curated models for each built-in provider in order.
	initial := reg.Statuses()
	if len(initial) != len(wantBuiltins) {
		t.Fatalf("expected %d initial statuses, got %d", len(wantBuiltins), len(initial))
	}
	for i, id := range wantBuiltins {
		if initial[i].ID != id {
			t.Fatalf("status[%d].ID = %q, want %q", i, initial[i].ID, id)
		}
		if id == "custom" {
			if len(initial[i].Models) != 0 {
				t.Fatalf("expected empty models for custom provider, got %+v", initial[i].Models)
			}
		} else if len(initial[i].Models) == 0 {
			t.Fatalf("expected curated models for %q", id)
		}
	}

	// UpdateCustom replaces the custom adapter configuration cleanly.
	reg.UpdateCustom(config.CustomProviderConfig{Label: "Updated CLI", Command: "updated-cli"})
	customProv, ok := reg.Get("custom")
	if !ok || customProv.Name() != "Updated CLI" || customProv.Binary() != "updated-cli" {
		t.Fatalf("unexpected custom provider after UpdateCustom: (%v, %v)", customProv, ok)
	}

	// Exercise Register replacement, addition, and concurrent DiscoverAll caching without spawning real CLIs.
	fastReg := &Registry{
		providers: make(map[string]AgentProvider),
		statuses:  make(map[string]ProviderStatus),
	}
	fastReg.Register(&stubProvider{
		id:     "alpha",
		name:   "Alpha Old",
		binary: "alpha",
		status: ProviderStatus{ID: "alpha", Name: "Alpha Old", Found: false},
	})
	fastReg.Register(&stubProvider{
		id:     "alpha",
		name:   "Alpha New",
		binary: "alpha2",
		status: ProviderStatus{ID: "alpha", Name: "Alpha New", Found: true, Version: "1.2.3"},
	})
	fastReg.Register(&stubProvider{
		id:     "beta",
		name:   "Beta",
		binary: "beta",
		status: ProviderStatus{ID: "beta", Name: "Beta", Found: false, Error: "missing"},
	})

	discovered := fastReg.DiscoverAll(context.Background())
	if len(discovered) != 2 || discovered[0].ID != "alpha" || discovered[0].Name != "Alpha New" || !discovered[0].Found {
		t.Fatalf("unexpected DiscoverAll results: %+v", discovered)
	}
	cached := fastReg.Statuses()
	if !reflect.DeepEqual(cached, discovered) {
		t.Fatalf("Statuses() did not return cached DiscoverAll results:\ngot:  %+v\nwant: %+v", cached, discovered)
	}
}

func TestAdapterBinaryAndDefaults(t *testing.T) {
	if got := NewAntigravityAdapter().Binary(); got != "agy" {
		t.Fatalf("antigravity Binary() = %q, want agy", got)
	}
	if got := NewClaudeCodeAdapter().Binary(); got != "claude" {
		t.Fatalf("claude Binary() = %q, want claude", got)
	}
	if got := NewCodexAdapter().Binary(); got != "codex" {
		t.Fatalf("codex Binary() = %q, want codex", got)
	}
	if got := NewGeminiCLIAdapter().Binary(); got != "gemini" {
		t.Fatalf("gemini Binary() = %q, want gemini", got)
	}

	customDefault := NewCustomAdapter(config.CustomProviderConfig{Label: "   ", Command: "my-cli"})
	if customDefault.Name() != "Custom CLI" {
		t.Fatalf("expected blank custom label to default to 'Custom CLI', got %q", customDefault.Name())
	}
	if customDefault.Binary() != "my-cli" {
		t.Fatalf("custom Binary() = %q, want my-cli", customDefault.Binary())
	}

	emptyCustom := NewCustomAdapter(config.CustomProviderConfig{Command: "   "})
	if _, err := emptyCustom.BuildCommand(context.Background(), RunRequest{Prompt: "hi"}); err == nil {
		t.Fatalf("expected BuildCommand error when custom command is empty")
	}

	if got := curatedModelsForProvider("unknown-provider"); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil curated models slice for unknown provider, got %#v", got)
	}
}

func TestAdapterArgumentBuildingAndStdinPrivacy(t *testing.T) {
	if shouldUseStdinPrompt(RunRequest{Prompt: "", PromptViaStdin: true}) {
		t.Fatalf("empty prompt must never trigger stdin mode")
	}

	// Claude Code AllowedTools
	claude := NewClaudeCodeAdapter()
	claudeCmd, err := claude.BuildCommand(context.Background(), RunRequest{
		Prompt:       "inspect",
		AllowedTools: []string{"Read", "Grep"},
	})
	if err != nil {
		t.Fatalf("claude BuildCommand: %v", err)
	}
	wantClaudeArgs := []string{
		"claude", "-p", "inspect",
		"--output-format", "stream-json", "--verbose",
		"--dangerously-skip-permissions",
		"--allowedTools", "Read,Grep",
	}
	if !reflect.DeepEqual(claudeCmd.Args, wantClaudeArgs) {
		t.Fatalf("claude AllowedTools args mismatch:\ngot:  %#v\nwant: %#v", claudeCmd.Args, wantClaudeArgs)
	}

	// Antigravity ZENIT_AGY_NO_TURBO=true (case-insensitive) disables turbo flag.
	agy := NewAntigravityAdapter()
	agyCmd, err := agy.BuildCommand(context.Background(), RunRequest{
		Prompt: "safe task",
		Env:    map[string]string{"ZENIT_AGY_NO_TURBO": "TRUE"},
	})
	if err != nil {
		t.Fatalf("agy BuildCommand: %v", err)
	}
	for _, a := range agyCmd.Args {
		if a == "--dangerously-skip-permissions" {
			t.Fatalf("ZENIT_AGY_NO_TURBO=TRUE must omit turbo flag: %v", agyCmd.Args)
		}
	}

	// Gemini CLI ReadOnly strips --approval-mode=yolo as well as --yolo/-y.
	gemini := NewGeminiCLIAdapter()
	geminiCmd, err := gemini.BuildCommand(context.Background(), RunRequest{
		Prompt:    "audit",
		ReadOnly:  true,
		ExtraArgs: []string{"--approval-mode=yolo", "--model", "gemini-2.5-flash"},
	})
	if err != nil {
		t.Fatalf("gemini BuildCommand: %v", err)
	}
	for _, a := range geminiCmd.Args {
		if strings.Contains(strings.ToLower(a), "yolo") {
			t.Fatalf("gemini ReadOnly command must strip %q: %v", a, geminiCmd.Args)
		}
	}

	// Custom adapter PromptViaStdin with standalone {{prompt}} keeps sensitive prompts out of argv.
	secretPrompt := "API_KEY=sk-live-super-secret-value"
	custom := NewCustomAdapter(config.CustomProviderConfig{
		Command: "secret-runner",
		Args:    []string{"--run", "{{prompt}}", "--model", "{{model}}", "--effort", "{{effort}}"},
	})
	customCmd, err := custom.BuildCommand(context.Background(), RunRequest{
		Prompt:         secretPrompt,
		PromptViaStdin: true,
	})
	if err != nil {
		t.Fatalf("custom BuildCommand stdin: %v", err)
	}
	if !reflect.DeepEqual(customCmd.Args, []string{"secret-runner", "--run"}) {
		t.Fatalf("expected standalone {{prompt}} and empty model/effort pairs dropped, got %#v", customCmd.Args)
	}
	if strings.Contains(strings.Join(customCmd.Args, " "), "sk-live-super-secret-value") {
		t.Fatalf("secret prompt leaked into argv: %v", customCmd.Args)
	}
	if customCmd.Stdin == nil {
		t.Fatalf("expected cmd.Stdin to carry prompt payload")
	}
	stdinBytes, err := io.ReadAll(customCmd.Stdin)
	if err != nil || string(stdinBytes) != secretPrompt {
		t.Fatalf("unexpected stdin payload: got %q err=%v", string(stdinBytes), err)
	}
}

func TestModelNormalizationAndFlagHelpers(t *testing.T) {
	// MergeModels skips empty/whitespace IDs in both curated and discovered slices.
	merged := MergeModels(
		[]ModelOption{{ID: "  "}, {ID: "gemini-4-neon", Label: "Neon"}},
		[]ModelOption{{ID: "\t"}, {ID: "gemini-4-neon", Label: "Ignored"}, {ID: "gpt-5.4", Label: "GPT-5.4"}},
	)
	if len(merged) != 2 || merged[0].ID != "gemini-4-neon" || !merged[0].Discovered || merged[1].ID != "gpt-5.4" {
		t.Fatalf("unexpected MergeModels result: %+v", merged)
	}

	if !isHeaderOrProseLine("|│ ") {
		t.Fatalf("expected pipe-only line to be treated as header/prose")
	}
	if slug, desc, tier := extractModelFromLine("   "); slug != "" || desc != "" || tier != "" {
		t.Fatalf("expected empty extraction for blank line, got (%q, %q, %q)", slug, desc, tier)
	}
	for _, bad := range []string{"gemini-4-", "gemini-4.", "gemini-4_", "123-456"} {
		if isModelSlug(bad) {
			t.Errorf("isModelSlug(%q) = true, want false", bad)
		}
	}

	tierCases := map[string]string{
		"gemini-4-orchestrator": "orchestrator",
		"gemini-4-carbon":       "deep",
		"gemini-2.5-pro":        "planner",
		"gemini-2.5-flash":      "fast",
		"gpt-4o-mini":           "fast",
		"gpt-5-mini":            "fast",
		"model-carbon":          "deep",
		"claude-opus-4-6":       "deep",
		"model-pro":             "planner",
		"custom-model-v1":       "standard",
	}
	for slug, want := range tierCases {
		if got := inferModelTier(slug); got != want {
			t.Errorf("inferModelTier(%q) = %q, want %q", slug, got, want)
		}
	}

	if got := formatModelLabel("gpt--5.4-high"); got != "GPT 5.4 (high)" {
		t.Fatalf("formatModelLabel('gpt--5.4-high') = %q, want 'GPT 5.4 (high)'", got)
	}
	if got := formatModelLabel("---"); got != "---" {
		t.Fatalf("formatModelLabel('---') = %q, want '---'", got)
	}

	if got := extractFlags("no flags here at all"); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil flag slice, got %#v", got)
	}
	var manyFlags strings.Builder
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&manyFlags, " --flag-%02d", i)
	}
	flags := extractFlags(manyFlags.String())
	if len(flags) != 40 || flags[0] != "--flag-00" || flags[39] != "--flag-39" {
		t.Fatalf("expected 40 sorted unique flags, got len=%d first=%v last=%v", len(flags), flags[0], flags[len(flags)-1])
	}
}

func TestDiscoverBinaryAndProbeEdgeCases(t *testing.T) {
	st := discoverBinary(context.Background(), "empty", "Empty", "   ")
	if st.Found || st.Error != "no binary configured" {
		t.Fatalf("expected 'no binary configured' error, got %+v", st)
	}

	if out, err := runProbeCmd(context.Background(), "definitely-missing-probe-cli-xyz", "--version"); err == nil || out != "" {
		t.Fatalf("expected error and empty output for missing probe binary, got out=%q err=%v", out, err)
	}

	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		scriptPath := filepath.Join(dir, "nonzero-help.sh")
		if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho 'usage: tool --help' >&2\nexit 2\n"), 0o755); err != nil {
			t.Fatalf("write probe script: %v", err)
		}
		out, err := runProbeCmd(context.Background(), scriptPath, "--help")
		if err != nil || !strings.Contains(out, "usage: tool --help") {
			t.Fatalf("expected output preserved on non-zero exit, got out=%q err=%v", out, err)
		}
	}
}

func TestAntigravityMalformedAndEdgeStreamLines(t *testing.T) {
	adapter := NewAntigravityAdapter()

	// Flat step_update without nested step_update object, plus tool_info error and stepObj question fallback.
	flatTool := `{"event":"step_update","step_type":"tool","tool_name":"ask_question","tool_info":{"error":{"type":"ToolErr","message":"timeout"}},"questions":[{"question":"Retry?","options":["Yes","No"]}]}`
	pTool := adapter.ParseStreamLine(flatTool, false)
	if pTool.EventType != bus.EventToolCall || pTool.ToolName != "ask_question" {
		t.Fatalf("expected tool call ask_question, got %+v", pTool)
	}
	if pTool.Data["toolError"] != "ToolErr: timeout" {
		t.Fatalf("expected toolError preserved, got %#v", pTool.Data["toolError"])
	}
	if qs := ExtractQuestionsFromParsedLine(pTool); len(qs) != 1 || qs[0]["question"] != "Retry?" {
		t.Fatalf("expected question extracted from stepObj fallback, got %+v", qs)
	}

	// Default step branch with subagent_info covering all label formatting cases.
	subLine := `{"event":"step_update","step_update":{"step_type":"delegate","subagent_info":{"subagents":[{"role":"Reviewer","type_name":"research"},{"role":"Planner"},{"type_name":"browser"},"skip-non-map"]}}}`
	pSub := adapter.ParseStreamLine(subLine, false)
	if pSub.EventType != bus.EventToolCall || pSub.ToolName != "subagent" {
		t.Fatalf("expected subagent tool call, got %+v", pSub)
	}
	if want := "Subagent: Reviewer (research), Planner, browser"; pSub.Message != want {
		t.Fatalf("subagent message = %q, want %q", pSub.Message, want)
	}
	if got := formatAntigravitySubagentMessage(map[string]any{"subagents": []any{}}); got != "Tool call: subagent" {
		t.Fatalf("empty subagents message = %q, want 'Tool call: subagent'", got)
	}

	// Default step branch with non-empty text_delta.
	pDelta := adapter.ParseStreamLine(`{"event":"step_update","step_update":{"step_type":"thinking_delta","text_delta":"chunk"}}`, false)
	if pDelta.EventType != bus.EventStdout || pDelta.Message != "chunk" || pDelta.Data["delta"] != true {
		t.Fatalf("unexpected default text_delta result: %+v", pDelta)
	}

	// Default step branch with tool_info error.
	pStepErr := adapter.ParseStreamLine(`{"event":"step_update","step_update":{"step_index":2,"step_type":"run_command","state":"ERROR","tool_info":{"error":"exit 1"}}}`, false)
	if pStepErr.Data["toolError"] != "exit 1" {
		t.Fatalf("expected toolError 'exit 1' on default step branch, got %#v", pStepErr.Data["toolError"])
	}

	// Result event without nested result map, sessionId from outer map, ERROR without error message.
	pErrRes := adapter.ParseStreamLine(`{"event":"result","conversation_id":"conv-outer-1","status":"ERROR"}`, false)
	if pErrRes.EventType != bus.EventStderr || pErrRes.Message != "Antigravity run failed (ERROR)" || ExtractSessionID(pErrRes) != "conv-outer-1" {
		t.Fatalf("unexpected error result line: %+v", pErrRes)
	}

	// Single-envelope --output-format json (no event wrapper).
	pSingle := adapter.ParseStreamLine(`{"conversation_id":"conv-single-1","status":"SUCCESS","response":"Final answer"}`, false)
	if pSingle.EventType != bus.EventHandoff || pSingle.Message != "Final answer" || ExtractSessionID(pSingle) != "conv-single-1" {
		t.Fatalf("unexpected single-envelope result: %+v", pSingle)
	}

	// Generic JSON fallback when neither event wrapper nor status+conversation_id exists.
	pGeneric := adapter.ParseStreamLine(`{"type":"error","error":"boom"}`, false)
	if pGeneric.EventType != bus.EventError || pGeneric.Message != "boom" {
		t.Fatalf("expected generic error fallback, got %+v", pGeneric)
	}

	// Formatting fallbacks for empty tool/step names and parameterless tools.
	if got := formatAntigravityToolMessage("  ", nil); got != "Tool call: tool" {
		t.Fatalf("formatAntigravityToolMessage('', nil) = %q", got)
	}
	if got := formatAntigravityStepStatusMessage(0, false, "  ", "", nil); got != "step" {
		t.Fatalf("formatAntigravityStepStatusMessage('', '') = %q", got)
	}
}

func TestClaudeCodeMalformedAndEdgeStreamLines(t *testing.T) {
	adapter := NewClaudeCodeAdapter()

	if p := adapter.ParseStreamLine("  warning line  ", true); p.EventType != bus.EventStderr || p.Message != "warning line" {
		t.Fatalf("unexpected stderr line: %+v", p)
	}
	if p := adapter.ParseStreamLine("plain stdout", false); p.EventType != bus.EventStdout || p.Message != "plain stdout" {
		t.Fatalf("unexpected plain stdout line: %+v", p)
	}
	if p := adapter.ParseStreamLine("{malformed json", false); p.EventType != bus.EventStdout || p.Message != "{malformed json" {
		t.Fatalf("malformed JSON should fall back to stdout, got %+v", p)
	}
	if p := adapter.ParseStreamLine(`{"type":"ping","usage":{"input_tokens":10,"output_tokens":5}}`, false); p.EventType != bus.EventMetric || p.Usage == nil {
		t.Fatalf("expected metric event for unknown type with usage, got %+v", p)
	}
	if p := adapter.ParseStreamLine(`{"type":"ping","ok":true}`, false); p.EventType != bus.EventStdout {
		t.Fatalf("expected stdout fallback for unknown type without usage, got %+v", p)
	}

	// Assistant event with non-map content item, usage model backfill, and raw fallback when no text/tool exists.
	pAsst := adapter.ParseStreamLine(`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":["not-a-map"],"usage":{"input_tokens":12,"output_tokens":3}}}`, false)
	if pAsst.EventType != bus.EventChat || pAsst.Usage == nil || pAsst.Usage.Model != "claude-sonnet-4-6" || !strings.HasPrefix(pAsst.Message, `{"type":"assistant"`) {
		t.Fatalf("unexpected assistant fallback result: %+v", pAsst)
	}

	// Result events covering total_cost_usd and cost_usd with nil usage, is_error=true, and summary formatting.
	pCost1 := adapter.ParseStreamLine(`{"type":"result","total_cost_usd":0.25,"is_error":true}`, false)
	if pCost1.EventType != bus.EventError || pCost1.Usage == nil || pCost1.Usage.CostUSD != 0.25 || !strings.Contains(pCost1.Message, "$0.2500") {
		t.Fatalf("unexpected total_cost_usd error result: %+v", pCost1)
	}
	pCost2 := adapter.ParseStreamLine(`{"type":"result","cost_usd":0.05}`, false)
	if pCost2.EventType != bus.EventHandoff || pCost2.Usage == nil || pCost2.Usage.CostUSD != 0.05 || !pCost2.Usage.IsAggregate {
		t.Fatalf("unexpected cost_usd result: %+v", pCost2)
	}
}

func TestGenericJSONAndHelperEdgeCases(t *testing.T) {
	// Codex/Gemini generic JSON lifecycle, error, and result variants.
	pErr := parseGenericOrJSONLine(`{"type":"turn.failed","error":{"type":"rate_limit","message":"slow down"}}`, false, "codex")
	if pErr.EventType != bus.EventError || pErr.Message != "rate_limit: slow down" {
		t.Fatalf("unexpected turn.failed parse: %+v", pErr)
	}
	pRes1 := parseGenericOrJSONLine(`{"type":"result","result":"done ok"}`, false, "gemini-cli")
	if pRes1.EventType != bus.EventHandoff || pRes1.Data["finalResponse"] != "done ok" {
		t.Fatalf("unexpected result parse: %+v", pRes1)
	}
	pRes2 := parseGenericOrJSONLine(`{"type":"result","status":"error","response":"partial"}`, false, "gemini-cli")
	if pRes2.EventType != bus.EventError || pRes2.Data["finalResponse"] != "partial" {
		t.Fatalf("unexpected error status result parse: %+v", pRes2)
	}
	// Question tool with invalid questions deletes "questions" key rather than propagating junk.
	pBadQ := parseGenericOrJSONLine(`{"type":"tool_call","name":"ask_user","questions":"not-json"}`, false, "gemini-cli")
	if _, exists := pBadQ.Data["questions"]; exists {
		t.Fatalf("expected invalid questions key deleted, got %#v", pBadQ.Data["questions"])
	}
	// JSON object with no text/error/usage falls back to trimmed raw line.
	pRaw := parseGenericOrJSONLine(`  {"custom_key":123}  `, false, "custom")
	if pRaw.Message != `{"custom_key":123}` {
		t.Fatalf("expected trimmed raw message fallback, got %q", pRaw.Message)
	}

	// Nested tool names and nested session/thread IDs.
	if got := extractToolNameFromMap(map[string]any{"type": "function_call", "function": map[string]any{"name": "run_tests"}}); got != "run_tests" {
		t.Fatalf("nested function tool name = %q, want run_tests", got)
	}
	if got := extractSessionIDFromMap(map[string]any{"session": map[string]any{"id": "sess-nested-1"}}); got != "sess-nested-1" {
		t.Fatalf("nested session.id = %q", got)
	}
	if got := extractSessionIDFromMap(map[string]any{"thread": map[string]any{"id": "thr-nested-1"}}); got != "thr-nested-1" {
		t.Fatalf("nested thread.id = %q", got)
	}

	// Error extraction fallbacks.
	if got := extractErrorMessage(nil, "fallback"); got != "fallback" {
		t.Fatalf("nil obj error = %q", got)
	}
	if got := extractErrorMessage(map[string]any{"error": map[string]any{"type": "timeout_error"}}, ""); got != "timeout_error" {
		t.Fatalf("type-only error = %q", got)
	}
	if got := extractErrorMessage(map[string]any{"message": "top message"}, ""); got != "top message" {
		t.Fatalf("top-level message error = %q", got)
	}

	// Usage alias coverage, stats.tokens, and nested stats.models edge cases.
	if extractUsageFromMap(nil, "test") != nil {
		t.Fatalf("expected nil usage for nil map")
	}
	aliasMaps := []struct {
		name string
		obj  map[string]any
		want UsageHint
	}{
		{"prompt_tokens/completion_tokens/cost_usd", map[string]any{"prompt_tokens": 11, "completion_tokens": 22, "cost_usd": int64(2)}, UsageHint{InputTokens: 11, OutputTokens: 22, CostUSD: 2}},
		{"promptTokenCount/candidatesTokenCount/cachedContentTokenCount", map[string]any{"promptTokenCount": json.Number("30"), "candidatesTokenCount": json.Number("40"), "cachedContentTokenCount": 5}, UsageHint{InputTokens: 30, OutputTokens: 40, CacheReadTokens: 5}},
		{"input/output/cache_creation_input_tokens", map[string]any{"input": 7, "output": 8, "cache_creation_input_tokens": 9}, UsageHint{InputTokens: 7, OutputTokens: 8, CacheWriteTokens: 9}},
		{"prompt/candidates", map[string]any{"prompt": 3, "candidates": 4}, UsageHint{InputTokens: 3, OutputTokens: 4}},
		{"stats.tokens and stats.models edge", map[string]any{
			"stats": map[string]any{
				"tokens": map[string]any{"input_tokens": 0},
				"models": map[string]any{
					"bad-entry": "skip",
					"flat-model": map[string]any{
						"input_tokens":                100,
						"output_tokens":               20,
						"cache_creation_input_tokens": 15,
					},
				},
			},
		}, UsageHint{InputTokens: 100, OutputTokens: 20, CacheWriteTokens: 15, Model: "flat-model"}},
	}
	for _, tc := range aliasMaps {
		got := extractUsageFromMap(tc.obj, "src")
		if got == nil {
			t.Fatalf("%s: expected non-nil usage", tc.name)
		}
		if got.InputTokens != tc.want.InputTokens || got.OutputTokens != tc.want.OutputTokens ||
			got.CacheReadTokens != tc.want.CacheReadTokens || got.CacheWriteTokens != tc.want.CacheWriteTokens ||
			got.CostUSD != tc.want.CostUSD || (tc.want.Model != "" && got.Model != tc.want.Model) {
			t.Fatalf("%s: got %+v, want %+v", tc.name, *got, tc.want)
		}
	}

	if int64FromAny("bad") != 0 || int64FromAny(int(42)) != 42 || int64FromAny(json.Number("99")) != 99 {
		t.Fatalf("unexpected int64FromAny conversion")
	}
	if floatFromAny("bad") != 0 || floatFromAny(int(3)) != 3 || floatFromAny(int64(4)) != 4 || floatFromAny(json.Number("1.5")) != 1.5 {
		t.Fatalf("unexpected floatFromAny conversion")
	}

	// Parameter summary, formatting, and rune truncation helpers.
	if formatToolParamsSummary(nil) != "" {
		t.Fatalf("expected empty summary for nil params")
	}
	summary := formatToolParamsSummary(map[string]any{
		"command": "echo hi",
		"empty":   nil,
		"flagOn":  true,
		"flagOff": false,
		"whole":   float64(10),
		"frac":    float64(1.25),
		"badJSON": make(chan int),
	})
	if !strings.Contains(summary, "command=echo hi") || len(strings.Split(summary, ", ")) > 3 {
		t.Fatalf("unexpected formatted summary: %q", summary)
	}
	if formatToolParamValue(false) != "false" || formatToolParamValue(float64(10)) != "10" || formatToolParamValue(float64(1.25)) != "1.25" || formatToolParamValue(make(chan int)) != "" {
		t.Fatalf("unexpected formatToolParamValue results")
	}
	if truncateStringRunes("äöü", 3) != "äöü" {
		t.Fatalf("expected multibyte string fitting within maxRunes to stay intact")
	}
	if truncateStringRunes("abcdef", 1) != "…" {
		t.Fatalf("expected maxRunes=1 truncation to return ellipsis")
	}

	// Question extraction helpers.
	if extractStructuredQuestionsDepth([]map[string]any{{}}, 0) != nil {
		t.Fatalf("expected empty normalized []map[string]any to return nil")
	}
	if extractStructuredQuestionsDepth(42, 0) != nil {
		t.Fatalf("expected unsupported type to return nil")
	}
	if qs := extractStructuredQuestionsFromInput(map[string]any{
		"question": "Pick",
		"type":     "checkbox",
		"options":  []string{"  ", "One", "Two"},
	}); len(qs) != 1 || qs[0]["multiSelect"] != true || len(qs[0]["options"].([]map[string]any)) != 2 {
		t.Fatalf("unexpected checkbox question normalization: %+v", qs)
	}
	if normalizeSingleOptionMap(map[string]any{}) != nil {
		t.Fatalf("expected empty option map to return nil")
	}
	if b, ok := boolValFromAny("true"); !ok || !b {
		t.Fatalf("expected boolValFromAny('true') = (true, true)")
	}
	if b, ok := boolValFromAny(" FALSE "); !ok || b {
		t.Fatalf("expected boolValFromAny(' FALSE ') = (false, true)")
	}
	if _, ok := boolValFromAny("maybe"); ok {
		t.Fatalf("expected boolValFromAny('maybe') to fail")
	}
	if !isToolResultEvent(map[string]any{"item": map[string]any{"type": "tool_result"}}, "item.completed") {
		t.Fatalf("expected nested item.type='tool_result' detected as tool result event")
	}
	if extractQuestionsFromToolMap(nil) != nil {
		t.Fatalf("expected nil for empty tool map")
	}
	if qs := extractQuestionsFromToolMap(map[string]any{"question": "Direct?"}); len(qs) != 1 || qs[0]["question"] != "Direct?" {
		t.Fatalf("expected direct fallback question extraction, got %+v", qs)
	}
}

func TestKillProcessGroupGuardsAndRunEdgeCases(t *testing.T) {
	if err := killProcessGroup(nil); err != nil {
		t.Fatalf("killProcessGroup(nil): %v", err)
	}
	if err := killProcessGroup(&exec.Cmd{}); err != nil {
		t.Fatalf("killProcessGroup(nil process): %v", err)
	}
	if err := killProcessGroup(&exec.Cmd{Process: &os.Process{Pid: 0}}); err != nil {
		t.Fatalf("killProcessGroup(pid=0): %v", err)
	}

	// BuildCommand error propagates from runNonInteractive.
	emptyCustom := NewCustomAdapter(config.CustomProviderConfig{})
	if err := emptyCustom.Run(context.Background(), RunRequest{Prompt: "x"}, nil); err == nil {
		t.Fatalf("expected BuildCommand error from empty custom adapter Run")
	}

	// cmd.Start error propagates cleanly.
	missingCustom := NewCustomAdapter(config.CustomProviderConfig{Command: "definitely-nonexistent-bin-xyz"})
	if err := missingCustom.Run(context.Background(), RunRequest{Prompt: "x"}, nil); err == nil || !strings.Contains(err.Error(), "start ") {
		t.Fatalf("expected start error, got %v", err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("shell script fixtures require POSIX shell")
	}

	dir := t.TempDir()

	// Test WorkspacePath, cfg.Env merging, and req.Env override via CustomAdapter.Run.
	envScript := filepath.Join(dir, "env.sh")
	if err := os.WriteFile(envScript, []byte("#!/bin/sh\npwd\necho \"CFG=$CFG_KEY REQ=$REQ_KEY\"\n"), 0o755); err != nil {
		t.Fatalf("write env script: %v", err)
	}
	customEnv := NewCustomAdapter(config.CustomProviderConfig{
		Command: envScript,
		Env:     map[string]string{"CFG_KEY": "from-cfg"},
	})
	var envOut []string
	if err := customEnv.Run(context.Background(), RunRequest{
		WorkspacePath: dir,
		Prompt:        "check",
		AgentName:     "env-agent",
	}, func(line ParsedLine) {
		envOut = append(envOut, line.Message)
	}); err != nil {
		t.Fatalf("customEnv.Run failed: %v", err)
	}
	joinedEnv := strings.Join(envOut, "\n")
	if !strings.Contains(joinedEnv, dir) || !strings.Contains(joinedEnv, "CFG=from-cfg") {
		t.Fatalf("expected WorkspacePath and cfg.Env in output, got %q", joinedEnv)
	}

	// CodexAdapter.Run and GeminiCLIAdapter.Run execute through runNonInteractive.
	echoScript := filepath.Join(dir, "echo.sh")
	if err := os.WriteFile(echoScript, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write echo script: %v", err)
	}
	if err := (&CodexAdapter{binary: echoScript}).Run(context.Background(), RunRequest{Prompt: "hi"}, nil); err != nil {
		t.Fatalf("CodexAdapter.Run(nil onLine) failed: %v", err)
	}
	if err := (&GeminiCLIAdapter{binary: echoScript}).Run(context.Background(), RunRequest{Prompt: "hi"}, nil); err != nil {
		t.Fatalf("GeminiCLIAdapter.Run(nil onLine) failed: %v", err)
	}

	// stderr ErrTooLong warning and maxScannerBufferSize < 4096 clamping.
	origLimit := maxScannerBufferSize
	maxScannerBufferSize = 1024
	t.Cleanup(func() { maxScannerBufferSize = origLimit })
	bigErrScript := filepath.Join(dir, "bigerr.sh")
	if err := os.WriteFile(bigErrScript, []byte("#!/bin/sh\nhead -c 6000 /dev/zero | tr '\\0' 'E' >&2\nprintf '\\n' >&2\n"), 0o755); err != nil {
		t.Fatalf("write bigerr script: %v", err)
	}
	sawStderrTooLong := false
	err := NewCustomAdapter(config.CustomProviderConfig{Command: bigErrScript}).Run(context.Background(), RunRequest{Prompt: "go"}, func(line ParsedLine) {
		if line.EventType == bus.EventStderr && line.Data["stream"] == "stderr" && line.Data["tooLong"] == true {
			sawStderrTooLong = true
		}
	})
	if err != nil || !sawStderrTooLong {
		t.Fatalf("expected stderr ErrTooLong warning with nil err, got saw=%v err=%v", sawStderrTooLong, err)
	}
	maxScannerBufferSize = origLimit

	// Timeout / context cancellation terminates process group cleanly and returns DeadlineExceeded.
	sleepScript := filepath.Join(dir, "sleep.sh")
	if err := os.WriteFile(sleepScript, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write sleep script: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	timeoutErr := NewCustomAdapter(config.CustomProviderConfig{Command: sleepScript}).Run(ctx, RunRequest{Prompt: "wait"}, nil)
	if !errors.Is(timeoutErr, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", timeoutErr)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("timed-out process group was not killed promptly (took %v)", time.Since(start))
	}
}

func TestAntigravityAndClaudeRunEdgeCases(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixtures require POSIX shell")
	}
	dir := t.TempDir()

	// Antigravity: nil onLine + anonymous step usage backfilling zero-token aggregate result and model.
	agyScript := filepath.Join(dir, "agy")
	agyBody := `#!/bin/sh
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-anon","step_type":"agent_response","text_delta":""}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-anon","step_type":"run_command","usage":{"input_tokens":50,"output_tokens":10,"model":"gemini-4-neon"}}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-anon","status":"SUCCESS","response":"ok","usage":{"input_tokens":0,"output_tokens":0,"total_cost_usd":0.01}}}'
`
	if err := os.WriteFile(agyScript, []byte(agyBody), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	agy := &AntigravityAdapter{binary: agyScript}
	if err := agy.Run(context.Background(), RunRequest{Prompt: "hi"}, nil); err != nil {
		t.Fatalf("agy.Run(nil) failed: %v", err)
	}
	var agyAgg *UsageHint
	if err := agy.Run(context.Background(), RunRequest{Prompt: "hi"}, func(line ParsedLine) {
		if line.Usage != nil && line.Usage.IsAggregate {
			u := *line.Usage
			agyAgg = &u
		}
	}); err != nil {
		t.Fatalf("agy.Run failed: %v", err)
	}
	if agyAgg == nil || agyAgg.InputTokens != 50 || agyAgg.OutputTokens != 10 || agyAgg.Model != "gemini-4-neon" {
		t.Fatalf("expected zero-token aggregate backfilled from anonymous step, got %+v", agyAgg)
	}

	// Claude: nil onLine + anonymous turn usage backfilling zero-token aggregate result and sessionId fallback.
	claudeScript := filepath.Join(dir, "claude")
	claudeBody := `#!/bin/sh
printf '%s\n' 'plain non-usage line'
printf '%s\n' '{"type":"assistant","session_id":"sess-anon","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"work"}],"usage":{"input_tokens":80,"output_tokens":20}}}'
printf '%s\n' '{"type":"result","session_id":"sess-anon","total_cost_usd":0.02,"usage":{"input_tokens":0,"output_tokens":0}}'
`
	if err := os.WriteFile(claudeScript, []byte(claudeBody), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	claude := &ClaudeCodeAdapter{binary: claudeScript}
	if err := claude.Run(context.Background(), RunRequest{Prompt: "hi"}, nil); err != nil {
		t.Fatalf("claude.Run(nil) failed: %v", err)
	}
	var claudeAgg *UsageHint
	sawPlain := false
	if err := claude.Run(context.Background(), RunRequest{Prompt: "hi"}, func(line ParsedLine) {
		if line.Message == "plain non-usage line" {
			sawPlain = true
		}
		if line.Usage != nil && line.Usage.IsAggregate {
			u := *line.Usage
			claudeAgg = &u
		}
	}); err != nil {
		t.Fatalf("claude.Run failed: %v", err)
	}
	if !sawPlain || claudeAgg == nil || claudeAgg.InputTokens != 80 || claudeAgg.OutputTokens != 20 || claudeAgg.Model != "claude-sonnet-4-6" {
		t.Fatalf("unexpected claude run edge result: sawPlain=%v agg=%+v", sawPlain, claudeAgg)
	}
}

func TestWatchdogAndGitDirEdgeCases(t *testing.T) {
	// Nil-receiver safety.
	var nilWD *IdleWatchdog
	nilWD.Touch()
	nilWD.Stop()
	if !nilWD.LastActivity().IsZero() {
		t.Fatalf("expected zero LastActivity for nil watchdog")
	}
	if nilWD.TimedOut() {
		t.Fatalf("expected TimedOut=false for nil watchdog")
	}

	// Short idleLimit exercises the 25ms poll floor and LastActivityUTC / zero-timestamp handling.
	wd := NewIdleWatchdog(context.Background(), 40*time.Millisecond, "")
	defer wd.Stop()
	if wd.LastActivity().IsZero() {
		t.Fatalf("expected non-zero LastActivity on new watchdog")
	}
	select {
	case <-wd.Context().Done():
		if !wd.TimedOut() {
			t.Fatalf("expected TimedOut=true after short idleLimit")
		}
	case <-time.After(time.Second):
		t.Fatalf("expected watchdog timeout within 1s")
	}
	wd.lastActive.Store(0)
	if !wd.LastActivity().IsZero() {
		t.Fatalf("expected zero LastActivity when timestamp store is 0")
	}

	// resolveGitDir edge cases.
	stdRepo := t.TempDir()
	stdGit := filepath.Join(stdRepo, ".git")
	if err := os.Mkdir(stdGit, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if got := resolveGitDir(stdRepo); got != stdGit {
		t.Fatalf("resolveGitDir(standard) = %q, want %q", got, stdGit)
	}
	for name, content := range map[string]string{
		"empty-file":   "",
		"empty-gitdir": "gitdir:   \n",
		"missing-dir":  "gitdir: /path/that/does/not/exist-zenit\n",
		"no-directive": "something else\n",
	} {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, ".git"), []byte(content), 0o644); err != nil {
			t.Fatalf("write .git for %s: %v", name, err)
		}
		if got := resolveGitDir(d); got != "" {
			t.Fatalf("resolveGitDir(%s) = %q, want empty", name, got)
		}
	}

	// latestWorkDirActivity: missing dir returns false; symlink skipped; >400 files samples last entry.
	if _, ok := latestWorkDirActivity(filepath.Join(t.TempDir(), "missing"), time.Now().Add(-time.Hour)); ok {
		t.Fatalf("expected false for missing workDir")
	}
	dir := t.TempDir()
	oldTime := time.Now().Add(-2 * time.Hour)
	freshTime := time.Now().Add(-10 * time.Second)
	since := time.Now().Add(-5 * time.Minute)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	_ = os.Chtimes(outside, freshTime, freshTime)
	if runtime.GOOS != "windows" {
		_ = os.Symlink(outside, filepath.Join(dir, "link.txt"))
	}
	// Write 805 old files and make the last alphabetically-sorted entry fresh to hit the tail-check branch.
	for i := 0; i < 805; i++ {
		p := filepath.Join(dir, fmt.Sprintf("f_%04d.txt", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatalf("write sampled file %d: %v", i, err)
		}
		mtime := oldTime
		if i == 804 {
			mtime = freshTime
		}
		_ = os.Chtimes(p, mtime, mtime)
	}
	if newest, ok := latestWorkDirActivity(dir, since); !ok || !newest.After(since) {
		t.Fatalf("expected sampled tail file activity detected, got newest=%v ok=%v", newest, ok)
	}
}
