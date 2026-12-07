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

func TestAntigravityBuildCommand(t *testing.T) {
	adapter := NewAntigravityAdapter()

	tests := []struct {
		name     string
		req      RunRequest
		wantArgs []string
	}{
		{
			name:     "prompt only uses -p syntax with stream-json and turbo flag without --mode auto",
			req:      RunRequest{Prompt: "fix unit tests"},
			wantArgs: []string{"agy", "-p", "fix unit tests", "--output-format", "stream-json", "--dangerously-skip-permissions"},
		},
		{
			name:     "model and effort appended for base model",
			req:      RunRequest{Prompt: "plan api", Model: "gemini-4-neon", Effort: "high"},
			wantArgs: []string{"agy", "-p", "plan api", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-neon", "--effort", "high"},
		},
		{
			name:     "effort appended when model is empty",
			req:      RunRequest{Prompt: "quick fix", Effort: "medium"},
			wantArgs: []string{"agy", "-p", "quick fix", "--output-format", "stream-json", "--dangerously-skip-permissions", "--effort", "medium"},
		},
		{
			name:     "skip effort when model ends with -xhigh",
			req:      RunRequest{Prompt: "deep review", Model: "gemini-4-neon-xhigh", Effort: "high"},
			wantArgs: []string{"agy", "-p", "deep review", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-neon-xhigh"},
		},
		{
			name:     "skip effort when model ends with -high",
			req:      RunRequest{Prompt: "ui task", Model: "gemini-4-hydrogen-high", Effort: "medium"},
			wantArgs: []string{"agy", "-p", "ui task", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-hydrogen-high"},
		},
		{
			name:     "skip effort when model ends with -medium",
			req:      RunRequest{Prompt: "task", Model: "gemini-4-neon-medium", Effort: "low"},
			wantArgs: []string{"agy", "-p", "task", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-neon-medium"},
		},
		{
			name:     "skip effort when model ends with -low",
			req:      RunRequest{Prompt: "task", Model: "gemini-4-hydrogen-low", Effort: "high"},
			wantArgs: []string{"agy", "-p", "task", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-hydrogen-low"},
		},
		{
			name:     "skip effort for orchestrator slug",
			req:      RunRequest{Prompt: "coordinate", Model: "gemini-4-orchestrator", Effort: "high"},
			wantArgs: []string{"agy", "-p", "coordinate", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-orchestrator"},
		},
		{
			name:     "skip effort for uppercase orchestrator slug with whitespace",
			req:      RunRequest{Prompt: "coordinate", Model: "  Antigravity-Orchestrator-v2  ", Effort: "xhigh"},
			wantArgs: []string{"agy", "-p", "coordinate", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "Antigravity-Orchestrator-v2"},
		},
		{
			name:     "extra args appended after model and effort",
			req:      RunRequest{Prompt: "hello", Model: "gemini-4-carbon", Effort: "xhigh", ExtraArgs: []string{"--json", "--no-color"}},
			wantArgs: []string{"agy", "-p", "hello", "--output-format", "stream-json", "--dangerously-skip-permissions", "--model", "gemini-4-carbon", "--effort", "xhigh", "--json", "--no-color"},
		},
		{
			name:     "explicit --output-format in ExtraArgs is not duplicated",
			req:      RunRequest{Prompt: "hello", Model: "gemini-4-neon-xhigh", ExtraArgs: []string{"--output-format", "json"}},
			wantArgs: []string{"agy", "-p", "hello", "--dangerously-skip-permissions", "--model", "gemini-4-neon-xhigh", "--output-format", "json"},
		},
		{
			name:     "explicit --output-format=text in ExtraArgs is not duplicated",
			req:      RunRequest{Prompt: "hello", Model: "gemini-4-neon-xhigh", ExtraArgs: []string{"--output-format=text"}},
			wantArgs: []string{"agy", "-p", "hello", "--dangerously-skip-permissions", "--model", "gemini-4-neon-xhigh", "--output-format=text"},
		},
		{
			name:     "ZENIT_AGY_NO_TURBO=1 disables automatic turbo flags",
			req:      RunRequest{Prompt: "safe run", Env: map[string]string{"ZENIT_AGY_NO_TURBO": "1"}},
			wantArgs: []string{"agy", "-p", "safe run", "--output-format", "stream-json"},
		},
		{
			name:     "explicit --sandbox disables automatic turbo flags",
			req:      RunRequest{Prompt: "sandbox run", ExtraArgs: []string{"--sandbox"}},
			wantArgs: []string{"agy", "-p", "sandbox run", "--output-format", "stream-json", "--sandbox"},
		},
		{
			name:     "read-only uses --sandbox and drops skip-permissions from ExtraArgs",
			req:      RunRequest{Prompt: "review pr", ReadOnly: true, ExtraArgs: []string{"--dangerously-skip-permissions", "-dangerously-skip-permissions=true", "--no-color"}},
			wantArgs: []string{"agy", "-p", "review pr", "--output-format", "stream-json", "--sandbox", "--no-color"},
		},
		{
			name:     "explicit --dangerously-skip-permissions in ExtraArgs is not duplicated",
			req:      RunRequest{Prompt: "already turbo", ExtraArgs: []string{"--dangerously-skip-permissions"}},
			wantArgs: []string{"agy", "-p", "already turbo", "--output-format", "stream-json", "--dangerously-skip-permissions"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := adapter.BuildCommand(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("BuildCommand returned error: %v", err)
			}
			if !reflect.DeepEqual(cmd.Args, tc.wantArgs) {
				t.Fatalf("unexpected args:\ngot:  %#v\nwant: %#v", cmd.Args, tc.wantArgs)
			}
		})
	}
}

func TestOtherAdaptersBuildCommand(t *testing.T) {
	claude := NewClaudeCodeAdapter()
	cmd, err := claude.BuildCommand(context.Background(), RunRequest{
		Prompt: "review code",
		Model:  "claude-sonnet-4-6",
		Effort: "medium",
	})
	if err != nil {
		t.Fatalf("claude BuildCommand: %v", err)
	}
	wantClaude := []string{"claude", "-p", "review code", "--output-format", "stream-json", "--verbose", "--dangerously-skip-permissions", "--model", "claude-sonnet-4-6", "--effort", "medium"}
	if !reflect.DeepEqual(cmd.Args, wantClaude) {
		t.Fatalf("claude args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, wantClaude)
	}

	cmdXHigh, err := claude.BuildCommand(context.Background(), RunRequest{
		Prompt: "deep review",
		Model:  "claude-opus-4-6",
		Effort: "xhigh",
	})
	if err != nil {
		t.Fatalf("claude BuildCommand xhigh: %v", err)
	}
	if !strings.Contains(strings.Join(cmdXHigh.Args, " "), "--effort high") {
		t.Fatalf("expected xhigh mapped to --effort high for claude, got %v", cmdXHigh.Args)
	}

	codex := NewCodexAdapter()
	codexCmd, err := codex.BuildCommand(context.Background(), RunRequest{
		Prompt: "implement endpoint",
		Model:  "gpt-5.4",
		Effort: "high",
	})
	if err != nil {
		t.Fatalf("codex BuildCommand: %v", err)
	}
	wantCodex := []string{"codex", "exec", "--json", "--full-auto", "--model", "gpt-5.4", "-c", "model_reasoning_effort=high", "implement endpoint"}
	if !reflect.DeepEqual(codexCmd.Args, wantCodex) {
		t.Fatalf("codex args mismatch:\ngot:  %#v\nwant: %#v", codexCmd.Args, wantCodex)
	}

	gemini := NewGeminiCLIAdapter()
	geminiCmd, err := gemini.BuildCommand(context.Background(), RunRequest{
		Prompt: "summarize",
		Model:  "gemini-2.5-pro",
		Effort: "high",
	})
	if err != nil {
		t.Fatalf("gemini BuildCommand: %v", err)
	}
	wantGemini := []string{"gemini", "-p", "summarize", "--output-format", "stream-json", "--yolo", "--model", "gemini-2.5-pro"}
	if !reflect.DeepEqual(geminiCmd.Args, wantGemini) {
		t.Fatalf("gemini args mismatch:\ngot:  %#v\nwant: %#v", geminiCmd.Args, wantGemini)
	}

	geminiReadOnlyCmd, err := gemini.BuildCommand(context.Background(), RunRequest{
		Prompt:    "audit code",
		Model:     "gemini-2.5-pro",
		ReadOnly:  true,
		ExtraArgs: []string{"--yolo", "-y", "--sandbox"},
	})
	if err != nil {
		t.Fatalf("gemini BuildCommand ReadOnly: %v", err)
	}
	wantGeminiRO := []string{"gemini", "-p", "audit code", "--output-format", "stream-json", "--model", "gemini-2.5-pro", "--sandbox"}
	if !reflect.DeepEqual(geminiReadOnlyCmd.Args, wantGeminiRO) {
		t.Fatalf("gemini ReadOnly args mismatch:\ngot:  %#v\nwant: %#v", geminiReadOnlyCmd.Args, wantGeminiRO)
	}
	for _, a := range geminiReadOnlyCmd.Args {
		if a == "--yolo" || a == "-y" {
			t.Fatalf("gemini ReadOnly command MUST NEVER include %q: %v", a, geminiReadOnlyCmd.Args)
		}
	}
}

func TestSlugEncodesEffort(t *testing.T) {
	cases := []struct {
		model string
		want  bool
	}{
		{"", false},
		{"gemini-4-neon", false},
		{"gemini-4-hydrogen", false},
		{"gemini-4-carbon", false},
		{"gemini-4-neon-xhigh", true},
		{"gemini-4-hydrogen-high", true},
		{"gemini-4-neon-medium", true},
		{"gemini-4-neon-low", true},
		{"GEMINI-4-NEON-XHIGH", true},
		{"gemini-4-orchestrator", true},
		{"my-orchestrator-model", true},
		{"orchestrator", true},
	}
	for _, tc := range cases {
		if got := slugEncodesEffort(tc.model); got != tc.want {
			t.Errorf("slugEncodesEffort(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

func TestParseAgyModelsOutput(t *testing.T) {
	t.Run("ANSI table with headers separators bullets and duplicates", func(t *testing.T) {
		raw := strings.Join([]string{
			"\x1b[1mAvailable models:\x1b[0m",
			"",
			"\x1b[1mMODEL                     TIER          DESCRIPTION\x1b[0m",
			"------------------------  ------------  ---------------------------------",
			"\x1b[32m* gemini-4-neon\x1b[0m           planner       Architecture and planning",
			"  gemini-4-neon-xhigh     deep          Maximum reasoning depth",
			"  \x1b[36m- gemini-4-hydrogen\x1b[0m     (default)     Fast coding worker",
			"  gemini-4-orchestrator   orchestrator  Multi-agent coordinator",
			"  gemini-4-neon           planner       Duplicate entry should be ignored",
			"  --model                 Select model flag (should be ignored)",
			"  Tip: run agy -p \"hi\" --model gemini-4-neon for non-interactive runs.",
			"  2026-04-01              Pure date should be ignored",
			"─────────────────────────────────────────────────────────────────────────",
			"  Total: 4 models",
		}, "\n")

		got := ParseAgyModelsOutput(raw)
		wantIDs := []string{
			"gemini-4-neon",
			"gemini-4-neon-xhigh",
			"gemini-4-hydrogen",
			"gemini-4-orchestrator",
		}
		if len(got) != len(wantIDs) {
			t.Fatalf("expected %d models, got %d: %+v", len(wantIDs), len(got), got)
		}
		for i, wantID := range wantIDs {
			if got[i].ID != wantID {
				t.Errorf("index %d: got ID %q, want %q", i, got[i].ID, wantID)
			}
			if !got[i].Discovered {
				t.Errorf("index %d (%s): expected Discovered=true", i, got[i].ID)
			}
		}

		if !got[0].SupportsEffort || got[0].Tier != "planner" {
			t.Errorf("unexpected gemini-4-neon metadata: %+v", got[0])
		}
		if got[1].SupportsEffort || got[1].Tier != "deep" || got[1].Label != "Gemini 4 Neon (xhigh)" {
			t.Errorf("unexpected gemini-4-neon-xhigh metadata: %+v", got[1])
		}
		if !got[2].SupportsEffort || got[2].Tier != "fast" || got[2].Description != "Fast coding worker" {
			t.Errorf("unexpected gemini-4-hydrogen metadata: %+v", got[2])
		}
		if got[3].SupportsEffort || got[3].Tier != "orchestrator" {
			t.Errorf("unexpected gemini-4-orchestrator metadata: %+v", got[3])
		}
	})

	t.Run("markdown pipe table and display-name-first columns", func(t *testing.T) {
		raw := strings.Join([]string{
			"| Name | Model | Notes |",
			"|------|-------|-------|",
			"| Gemini 4 Carbon | gemini-4-carbon | Deep codebase reasoning |",
			"| Experimental | gemini-4-experimental-2026 | Preview build |",
			"| Shorthand | neon | Known prefix without hyphen |",
		}, "\n")

		got := ParseAgyModelsOutput(raw)
		wantIDs := []string{"gemini-4-carbon", "gemini-4-experimental-2026", "neon"}
		if len(got) != len(wantIDs) {
			t.Fatalf("expected %d models, got %d: %+v", len(wantIDs), len(got), got)
		}
		for i, wantID := range wantIDs {
			if got[i].ID != wantID {
				t.Errorf("index %d: got %q, want %q", i, got[i].ID, wantID)
			}
		}
	})

	t.Run("empty or whitespace input", func(t *testing.T) {
		if got := ParseAgyModelsOutput("   \n\t\n"); len(got) != 0 {
			t.Fatalf("expected empty slice, got %+v", got)
		}
	})
}

func TestMergeModels(t *testing.T) {
	curated := curatedAntigravityModels()
	discovered := []ModelOption{
		{
			ID:             "gemini-4-neon",
			Label:          "Generic Discovered Label",
			Tier:           "standard",
			Description:    "Overridden by curated",
			SupportsEffort: false,
			Discovered:     true,
		},
		{
			ID:             "gemini-4-orchestrator",
			Label:          "Gemini 4 Orchestrator",
			Tier:           "orchestrator",
			Description:    "Multi-agent coordinator",
			SupportsEffort: false,
			Discovered:     true,
		},
		{
			ID:         "gemini-4-orchestrator",
			Label:      "Duplicate",
			Discovered: true,
		},
	}

	merged := MergeModels(curated, discovered)
	if len(merged) != len(curated)+1 {
		t.Fatalf("expected %d merged models, got %d: %+v", len(curated)+1, len(merged), merged)
	}

	// Curated metadata for gemini-4-neon must be preserved while marking Discovered=true.
	neon := merged[0]
	if neon.ID != "gemini-4-neon" || !neon.Discovered {
		t.Fatalf("expected gemini-4-neon to be marked discovered, got %+v", neon)
	}
	if neon.Label != "Gemini 4 Neon" || neon.Tier != "planner" || !neon.SupportsEffort {
		t.Fatalf("curated metadata was not preserved: %+v", neon)
	}
	if neon.Description != "Architektur, Planung, API-Contracts & komplexe Backend-Aufgaben" {
		t.Fatalf("curated description was not preserved: %q", neon.Description)
	}

	// Unmatched curated models stay Discovered=false.
	if merged[1].ID != "gemini-4-neon-xhigh" || merged[1].Discovered {
		t.Fatalf("expected non-discovered curated model to keep Discovered=false: %+v", merged[1])
	}

	// Newly discovered model appended at the end without duplicates.
	last := merged[len(merged)-1]
	if last.ID != "gemini-4-orchestrator" || !last.Discovered || last.Tier != "orchestrator" {
		t.Fatalf("expected newly discovered orchestrator at end, got %+v", last)
	}

	// Ensure original curated slice was not mutated.
	if curated[0].Discovered {
		t.Fatalf("MergeModels mutated input curated slice")
	}
}

func TestDiscoverCuratedModelsAllAdapters(t *testing.T) {
	ctx := context.Background()

	// Antigravity (even when binary is missing, returns all 5 curated Gemini 4 models)
	agyMissing := &AntigravityAdapter{binary: "definitely-missing-agy-binary"}
	agyStatus := agyMissing.Discover(ctx)
	if agyStatus.Found {
		t.Fatalf("expected fake agy binary not to be found")
	}
	wantAgyIDs := []string{
		"gemini-4-neon",
		"gemini-4-neon-xhigh",
		"gemini-4-hydrogen",
		"gemini-4-hydrogen-high",
		"gemini-4-carbon",
	}
	assertModelIDs(t, "antigravity", agyStatus.Models, wantAgyIDs)

	// Claude Code
	claudeMissing := &ClaudeCodeAdapter{binary: "definitely-missing-claude-binary"}
	claudeStatus := claudeMissing.Discover(ctx)
	assertModelIDs(t, "claude-code", claudeStatus.Models, []string{
		"claude-sonnet-4-6",
		"claude-opus-4-6",
		"claude-haiku-4-5",
	})

	// Codex
	codexMissing := &CodexAdapter{binary: "definitely-missing-codex-binary"}
	codexStatus := codexMissing.Discover(ctx)
	assertModelIDs(t, "codex", codexStatus.Models, []string{
		"gpt-5.4",
		"gpt-5.3-codex",
		"o4-mini",
	})

	// Gemini CLI
	geminiMissing := &GeminiCLIAdapter{binary: "definitely-missing-gemini-binary"}
	geminiStatus := geminiMissing.Discover(ctx)
	assertModelIDs(t, "gemini-cli", geminiStatus.Models, []string{
		"gemini-2.5-pro",
		"gemini-2.5-flash",
	})

	// Custom adapter: empty slice
	custom := NewCustomAdapter(config.CustomProviderConfig{Label: "My CLI", Command: "definitely-missing-custom-binary"})
	customStatus := custom.Discover(ctx)
	if customStatus.Models == nil || len(customStatus.Models) != 0 {
		t.Fatalf("expected empty non-nil models slice for custom adapter, got %#v", customStatus.Models)
	}
}

func TestAntigravityDiscoverLiveAgyModels(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "agy")
	script := `#!/bin/sh
case "$1" in
  --version)
    echo "agy 2.4.0"
    ;;
  --help)
    echo "Usage: agy -p <prompt> [--model <slug>] [--effort <level>]"
    ;;
  models)
    printf '\033[1mMODEL                  TIER          DESCRIPTION\033[0m\n'
    printf '---------------------  ------------  ---------------------------\n'
    printf '* gemini-4-neon        planner       Live neon\n'
    printf '  gemini-4-orchestrator orchestrator Live orchestrator\n'
    ;;
  *)
    exit 1
    ;;
esac
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy script: %v", err)
	}

	adapter := &AntigravityAdapter{binary: scriptPath}
	st := adapter.Discover(context.Background())
	if !st.Found {
		t.Fatalf("expected fake agy to be found: %+v", st)
	}
	if st.Version != "agy 2.4.0" {
		t.Fatalf("unexpected version: %q", st.Version)
	}

	// Should contain all 5 curated models + newly discovered gemini-4-orchestrator
	wantIDs := []string{
		"gemini-4-neon",
		"gemini-4-neon-xhigh",
		"gemini-4-hydrogen",
		"gemini-4-hydrogen-high",
		"gemini-4-carbon",
		"gemini-4-orchestrator",
	}
	assertModelIDs(t, "antigravity-live", st.Models, wantIDs)

	if !st.Models[0].Discovered || st.Models[0].Description != "Architektur, Planung, API-Contracts & komplexe Backend-Aufgaben" {
		t.Fatalf("expected gemini-4-neon to preserve curated metadata and mark Discovered=true, got %+v", st.Models[0])
	}
	if st.Models[1].Discovered {
		t.Fatalf("expected gemini-4-neon-xhigh to remain Discovered=false, got %+v", st.Models[1])
	}
	if !st.Models[5].Discovered || st.Models[5].SupportsEffort {
		t.Fatalf("expected gemini-4-orchestrator to be Discovered=true and SupportsEffort=false, got %+v", st.Models[5])
	}
}

func assertModelIDs(t *testing.T, provider string, models []ModelOption, wantIDs []string) {
	t.Helper()
	gotIDs := make([]string, len(models))
	for i, m := range models {
		gotIDs[i] = m.ID
	}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("%s models mismatch:\ngot:  %v\nwant: %v", provider, gotIDs, wantIDs)
	}
}

func TestRunNonInteractive_SerializesStdoutAndStderrCallbacks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "chatty.sh")
	script := `#!/bin/sh
(
  i=0
  while [ "$i" -lt 150 ]; do
    echo "stdout-line-$i"
    i=$((i + 1))
  done
) &
(
  j=0
  while [ "$j" -lt 150 ]; do
    echo "stderr-line-$j" >&2
    j=$((j + 1))
  done
) &
wait
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write chatty script: %v", err)
	}

	custom := NewCustomAdapter(config.CustomProviderConfig{
		Label:   "Chatty",
		Command: scriptPath,
	})

	// Deliberately use unsynchronized caller state (mirrors runner.go & pipeline/engine.go)
	// so `go test -race` immediately flags any concurrent onLine invocation.
	var outputBuf strings.Builder
	var stdoutCount, stderrCount int
	sawAny := false

	err := custom.Run(context.Background(), RunRequest{
		Prompt:    "go",
		AgentName: "race-tester",
	}, func(line ParsedLine) {
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')
		sawAny = true
		if line.EventType == bus.EventStderr {
			stderrCount++
		} else {
			stdoutCount++
		}
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !sawAny || stdoutCount != 150 || stderrCount != 150 {
		t.Fatalf("expected 150 stdout and 150 stderr lines, got stdout=%d stderr=%d", stdoutCount, stderrCount)
	}
	if !strings.Contains(outputBuf.String(), "stdout-line-149") || !strings.Contains(outputBuf.String(), "stderr-line-149") {
		t.Fatalf("missing expected output lines in serialized buffer")
	}
}

func TestRunNonInteractive_ScannerErrTooLongEmitsWarningAndDrains(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	if maxScannerBufferSize != 8*1024*1024 {
		t.Fatalf("expected default maxScannerBufferSize=8MiB, got %d", maxScannerBufferSize)
	}

	origLimit := maxScannerBufferSize
	maxScannerBufferSize = 8192
	t.Cleanup(func() { maxScannerBufferSize = origLimit })

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "huge-line.sh")
	script := `#!/bin/sh
echo "before-huge"
head -c 20000 /dev/zero | tr '\0' 'A'
printf '\n'
echo "after-huge-should-drain"
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write huge-line script: %v", err)
	}

	custom := NewCustomAdapter(config.CustomProviderConfig{
		Label:   "HugeLine",
		Command: scriptPath,
	})

	var sawBefore, sawTooLongWarning bool
	err := custom.Run(context.Background(), RunRequest{
		Prompt:    "go",
		AgentName: "scanner-tester",
	}, func(line ParsedLine) {
		if line.Message == "before-huge" {
			sawBefore = true
		}
		if line.EventType == bus.EventStderr && strings.Contains(line.Message, "exceeded") {
			if tooLong, _ := line.Data["tooLong"].(bool); tooLong {
				sawTooLongWarning = true
			}
		}
	})
	if err != nil {
		t.Fatalf("Run should finish cleanly after draining pipe, got err: %v", err)
	}
	if !sawBefore {
		t.Fatalf("expected line before huge line to be streamed")
	}
	if !sawTooLongWarning {
		t.Fatalf("expected scanner ErrTooLong warning ParsedLine to be emitted")
	}
}

func TestLargePromptDeliveredViaStdin(t *testing.T) {
	largePrompt := strings.Repeat("Z", LargePromptArgvThreshold+500)

	readAllStdin := func(t *testing.T, r io.Reader) string {
		t.Helper()
		if r == nil {
			t.Fatalf("expected cmd.Stdin to be wired for large prompt, got nil")
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("read cmd.Stdin: %v", err)
		}
		return string(b)
	}

	// Claude Code: `-p` WITHOUT positional `-` + stdin (passing `-p -` sends literal "-" as prompt!)
	claude := NewClaudeCodeAdapter()
	claudeCmd, err := claude.BuildCommand(context.Background(), RunRequest{Prompt: largePrompt})
	if err != nil {
		t.Fatalf("claude BuildCommand: %v", err)
	}
	if len(claudeCmd.Args) < 3 || claudeCmd.Args[1] != "-p" || claudeCmd.Args[2] != "--output-format" {
		t.Fatalf("expected claude -p --output-format ... (without literal '-') for large prompt, got %v", claudeCmd.Args)
	}
	for _, a := range claudeCmd.Args {
		if a == "-" {
			t.Fatalf("claude argv MUST NEVER contain standalone '-' (interpreted as literal prompt): %v", claudeCmd.Args)
		}
	}
	if strings.Contains(strings.Join(claudeCmd.Args, " "), largePrompt[:100]) {
		t.Fatalf("large prompt must not appear in claude argv")
	}
	if got := readAllStdin(t, claudeCmd.Stdin); got != largePrompt {
		t.Fatalf("claude stdin mismatch: len=%d want=%d", len(got), len(largePrompt))
	}
	// Leading-dash prompt for Claude Code must also be piped via stdin to avoid flag misparsing
	dashPrompt := "---\ntitle: test\n---\nCheck login"
	claudeDashCmd, err := claude.BuildCommand(context.Background(), RunRequest{Prompt: dashPrompt})
	if err != nil {
		t.Fatalf("claude dash BuildCommand: %v", err)
	}
	if len(claudeDashCmd.Args) < 3 || claudeDashCmd.Args[1] != "-p" || claudeDashCmd.Args[2] != "--output-format" {
		t.Fatalf("expected leading-dash prompt to route via stdin for claude, got %v", claudeDashCmd.Args)
	}
	if got := readAllStdin(t, claudeDashCmd.Stdin); got != dashPrompt {
		t.Fatalf("claude dash stdin mismatch: got %q want %q", got, dashPrompt)
	}

	// Codex: extraArgs before "-" + stdin
	codex := NewCodexAdapter()
	codexCmd, err := codex.BuildCommand(context.Background(), RunRequest{
		Prompt:    largePrompt,
		ExtraArgs: []string{"--cd", "/repo"},
	})
	if err != nil {
		t.Fatalf("codex BuildCommand: %v", err)
	}
	if codexCmd.Args[len(codexCmd.Args)-1] != "-" {
		t.Fatalf("expected codex positional prompt to be '-', got %v", codexCmd.Args)
	}
	if got := readAllStdin(t, codexCmd.Stdin); got != largePrompt {
		t.Fatalf("codex stdin mismatch: len=%d want=%d", len(got), len(largePrompt))
	}

	// Gemini CLI: -p "" + stdin
	gemini := NewGeminiCLIAdapter()
	geminiCmd, err := gemini.BuildCommand(context.Background(), RunRequest{Prompt: largePrompt})
	if err != nil {
		t.Fatalf("gemini BuildCommand: %v", err)
	}
	if len(geminiCmd.Args) < 3 || geminiCmd.Args[1] != "-p" || geminiCmd.Args[2] != "" {
		t.Fatalf("expected gemini -p '' for large prompt, got %v", geminiCmd.Args)
	}
	if got := readAllStdin(t, geminiCmd.Stdin); got != largePrompt {
		t.Fatalf("gemini stdin mismatch: len=%d want=%d", len(got), len(largePrompt))
	}

	// Antigravity: typical pipeline prompt (~10 KB) stays on `-p <prompt>` (never `-p -`),
	// while huge prompts (> antigravityArgvLimit) or explicit PromptViaStdin omit `-p` and pipe stdin.
	agy := NewAntigravityAdapter()
	agyPipelineCmd, err := agy.BuildCommand(context.Background(), RunRequest{Prompt: largePrompt, Model: "gemini-4-neon"})
	if err != nil {
		t.Fatalf("agy pipeline BuildCommand: %v", err)
	}
	if len(agyPipelineCmd.Args) < 3 || agyPipelineCmd.Args[1] != "-p" || agyPipelineCmd.Args[2] != largePrompt {
		t.Fatalf("expected agy to pass typical pipeline prompt directly via -p (never '-'), got args[0..2]=%v", agyPipelineCmd.Args[:min(3, len(agyPipelineCmd.Args))])
	}
	hugeAgyPrompt := strings.Repeat("A", antigravityArgvLimit()+1024)
	agyHugeCmd, err := agy.BuildCommand(context.Background(), RunRequest{Prompt: hugeAgyPrompt, Model: "gemini-4-neon"})
	if err != nil {
		t.Fatalf("agy huge BuildCommand: %v", err)
	}
	for _, a := range agyHugeCmd.Args {
		if a == "-p" || a == "-" {
			t.Fatalf("agy stdin command MUST omit '-p' and MUST NEVER contain '-': %v", agyHugeCmd.Args)
		}
	}
	if got := readAllStdin(t, agyHugeCmd.Stdin); got != hugeAgyPrompt {
		t.Fatalf("agy stdin mismatch: len=%d want=%d", len(got), len(hugeAgyPrompt))
	}
	agyDashCmd, err := agy.BuildCommand(context.Background(), RunRequest{Prompt: dashPrompt})
	if err != nil {
		t.Fatalf("agy dash BuildCommand: %v", err)
	}
	if len(agyDashCmd.Args) < 2 || agyDashCmd.Args[1] != "--prompt="+dashPrompt {
		t.Fatalf("expected agy leading-dash prompt to use --prompt=..., got %v", agyDashCmd.Args)
	}

	// End-to-end check that runNonInteractive preserves cmd.Stdin instead of overwriting with empty reader.
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		scriptPath := filepath.Join(dir, "echo-stdin.sh")
		script := "#!/bin/sh\ncat\n"
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write echo-stdin script: %v", err)
		}
		custom := NewCustomAdapter(config.CustomProviderConfig{
			Label:   "EchoStdin",
			Command: scriptPath,
		})
		var got strings.Builder
		err := custom.Run(context.Background(), RunRequest{
			Prompt:         "secret-stdin-prompt",
			PromptViaStdin: true,
		}, func(line ParsedLine) {
			got.WriteString(line.Message)
		})
		if err != nil {
			t.Fatalf("custom Run with stdin prompt failed: %v", err)
		}
		if got.String() != "secret-stdin-prompt" {
			t.Fatalf("expected child process to receive prompt on stdin, got %q", got.String())
		}
	}
}

func TestClaudeCodeReadOnlyDisallowsBash(t *testing.T) {
	claude := NewClaudeCodeAdapter()
	cmd, err := claude.BuildCommand(context.Background(), RunRequest{
		Prompt:   "audit repository",
		Model:    "claude-sonnet-4-6",
		ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("BuildCommand: %v", err)
	}

	joined := strings.Join(cmd.Args, " ")
	if strings.Contains(joined, "--dangerously-skip-permissions") {
		t.Fatalf("ReadOnly claude command must never include --dangerously-skip-permissions: %v", cmd.Args)
	}
	if !strings.Contains(joined, "--permission-mode plan") {
		t.Fatalf("expected --permission-mode plan in ReadOnly mode, got %v", cmd.Args)
	}
	if !strings.Contains(joined, "--disallowedTools Edit,Write,NotebookEdit,Bash") {
		t.Fatalf("expected Bash in --disallowedTools for ReadOnly mode, got %v", cmd.Args)
	}
}

func TestCodexExtraArgsBeforePositionalPrompt(t *testing.T) {
	codex := NewCodexAdapter()
	cmd, err := codex.BuildCommand(context.Background(), RunRequest{
		Prompt:    "check tests",
		Model:     "gpt-5.4",
		Effort:    "high",
		ReadOnly:  true,
		ExtraArgs: []string{"--cd", "/workspace", "--skip-git-repo-check"},
	})
	if err != nil {
		t.Fatalf("codex BuildCommand: %v", err)
	}
	want := []string{
		"codex", "exec", "--json", "--sandbox", "read-only",
		"--model", "gpt-5.4", "-c", "model_reasoning_effort=high",
		"--cd", "/workspace", "--skip-git-repo-check",
		"check tests",
	}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Fatalf("codex args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, want)
	}
}

func TestCustomAdapterPlaceholders(t *testing.T) {
	custom := NewCustomAdapter(config.CustomProviderConfig{
		Label:               "Templated CLI",
		Command:             "my-agent",
		NonInteractiveFlags: []string{"--batch"},
		Args:                []string{"--model", "{{model}}", "--effort", "{{effort}}", "--readonly={{readonly}}", "{{prompt}}"},
	})

	cmdFull, err := custom.BuildCommand(context.Background(), RunRequest{
		Prompt:   "refactor api",
		Model:    "gpt-5.4",
		Effort:   "high",
		ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("BuildCommand full: %v", err)
	}
	wantFull := []string{"my-agent", "--batch", "--model", "gpt-5.4", "--effort", "high", "--readonly=true", "refactor api"}
	if !reflect.DeepEqual(cmdFull.Args, wantFull) {
		t.Fatalf("custom args mismatch:\ngot:  %#v\nwant: %#v", cmdFull.Args, wantFull)
	}

	// Empty model/effort drop their paired standalone flags cleanly while {{readonly}} becomes false.
	cmdMinimal, err := custom.BuildCommand(context.Background(), RunRequest{
		Prompt:   "quick check",
		ReadOnly: false,
	})
	if err != nil {
		t.Fatalf("BuildCommand minimal: %v", err)
	}
	wantMinimal := []string{"my-agent", "--batch", "--readonly=false", "quick check"}
	if !reflect.DeepEqual(cmdMinimal.Args, wantMinimal) {
		t.Fatalf("custom minimal args mismatch:\ngot:  %#v\nwant: %#v", cmdMinimal.Args, wantMinimal)
	}
}

func TestClaudeCodeErrorStringAndObjectParsing(t *testing.T) {
	adapter := NewClaudeCodeAdapter()

	pStr := adapter.ParseStreamLine(`{"type":"error","error":"Invalid API key"}`, false)
	if pStr.EventType != bus.EventError || pStr.Message != "Invalid API key" {
		t.Fatalf("expected string error parsed, got %+v", pStr)
	}

	pObj := adapter.ParseStreamLine(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, false)
	if pObj.EventType != bus.EventError || pObj.Message != "overloaded_error: Overloaded" {
		t.Fatalf("expected object error parsed, got %+v", pObj)
	}

	pMsgOnly := adapter.ParseStreamLine(`{"type":"error","error":{"message":"Rate limit exceeded"}}`, false)
	if pMsgOnly.EventType != bus.EventError || pMsgOnly.Message != "Rate limit exceeded" {
		t.Fatalf("expected object message-only error parsed, got %+v", pMsgOnly)
	}
}

func TestClaudeCodeUsageDeduplicationInRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}

	// First verify stateless ParseStreamLine sets IsAggregate accurately.
	staticAdapter := NewClaudeCodeAdapter()
	pTurn := staticAdapter.ParseStreamLine(`{"type":"assistant","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"text","text":"step 1"}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}`, false)
	if pTurn.Usage == nil || pTurn.Usage.IsAggregate {
		t.Fatalf("expected assistant usage IsAggregate=false, got %+v", pTurn.Usage)
	}
	pRes := staticAdapter.ParseStreamLine(`{"type":"result","result":"done","total_cost_usd":0.0421,"usage":{"input_tokens":3000,"output_tokens":600,"cache_read_input_tokens":1500}}`, false)
	if pRes.Usage == nil || !pRes.Usage.IsAggregate {
		t.Fatalf("expected result usage IsAggregate=true, got %+v", pRes.Usage)
	}

	t.Run("normal run records aggregate result once without double-counting assistant turns", func(t *testing.T) {
		dir := t.TempDir()
		scriptPath := filepath.Join(dir, "claude")
		script := `#!/bin/sh
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Working..."}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"tool_use","name":"Read"}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_2","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Finished."}],"usage":{"input_tokens":1800,"output_tokens":515,"cache_read_input_tokens":1100}}}'
printf '%s\n' '{"type":"result","result":"All tests passed.","total_cost_usd":0.0421,"usage":{"input_tokens":3000,"output_tokens":600,"cache_read_input_tokens":1500}}'
`
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write fake claude: %v", err)
		}

		adapter := &ClaudeCodeAdapter{binary: scriptPath}
		var usageEvents []*UsageHint
		var chatMessages []string
		err := adapter.Run(context.Background(), RunRequest{Prompt: "run tests", AgentName: "claude-test"}, func(line ParsedLine) {
			if line.EventType == bus.EventChat {
				chatMessages = append(chatMessages, line.Message)
			}
			if line.Usage != nil {
				u := *line.Usage
				usageEvents = append(usageEvents, &u)
			}
		})
		if err != nil {
			t.Fatalf("Run failed: %v", err)
		}
		if len(chatMessages) != 2 {
			t.Fatalf("expected 2 streamed chat messages, got %d (%v)", len(chatMessages), chatMessages)
		}
		if len(usageEvents) != 1 {
			t.Fatalf("expected exactly 1 usage event (no double-counting), got %d: %+v", len(usageEvents), usageEvents)
		}
		u := usageEvents[0]
		if !u.IsAggregate || u.InputTokens != 3000 || u.OutputTokens != 600 || u.CacheReadTokens != 1500 || u.CostUSD != 0.0421 {
			t.Fatalf("unexpected reconciled usage: %+v", u)
		}
		if u.Model != "claude-sonnet-4-5" {
			t.Fatalf("expected model backfilled from assistant turn onto result usage, got %q", u.Model)
		}
	})

	t.Run("crashed run without result flushes deduplicated turn totals once", func(t *testing.T) {
		dir := t.TempDir()
		scriptPath := filepath.Join(dir, "claude-crash")
		script := `#!/bin/sh
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Step 1"}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","model":"claude-sonnet-4-5","content":[{"type":"tool_use","name":"Read"}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_2","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Step 2"}],"usage":{"input_tokens":1800,"output_tokens":515,"cache_read_input_tokens":1100}}}'
exit 1
`
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			t.Fatalf("write crashing fake claude: %v", err)
		}

		adapter := &ClaudeCodeAdapter{binary: scriptPath}
		var usageEvents []*UsageHint
		err := adapter.Run(context.Background(), RunRequest{Prompt: "run tests", AgentName: "claude-crash"}, func(line ParsedLine) {
			if line.Usage != nil {
				u := *line.Usage
				usageEvents = append(usageEvents, &u)
			}
		})
		if err == nil {
			t.Fatalf("expected non-zero exit error from crashed script")
		}
		if len(usageEvents) != 1 {
			t.Fatalf("expected 1 turn-fallback usage event, got %d: %+v", len(usageEvents), usageEvents)
		}
		u := usageEvents[0]
		if !u.IsAggregate || u.InputTokens != 3000 || u.OutputTokens != 600 || u.CacheReadTokens != 1500 || u.Model != "claude-sonnet-4-5" {
			t.Fatalf("unexpected turn-fallback usage (msg_1 should not be double-counted): %+v", u)
		}
	})
}

func TestGeminiCLINestedStatsModelsTokensParsing(t *testing.T) {
	adapter := NewGeminiCLIAdapter()

	nestedOnly := `{"type":"result","stats":{"models":{"gemini-2.5-pro":{"tokens":{"prompt":4000,"candidates":800,"cached":600}},"gemini-2.5-flash":{"tokens":{"prompt":1000,"candidates":200,"cached":100}}}}}`
	p1 := adapter.ParseStreamLine(nestedOnly, false)
	if p1.Usage == nil {
		t.Fatalf("expected usage parsed from nested stats.models.<model>.tokens")
	}
	if p1.Usage.InputTokens != 5000 || p1.Usage.OutputTokens != 1000 || p1.Usage.CacheReadTokens != 700 {
		t.Fatalf("unexpected nested Gemini token totals: %+v", p1.Usage)
	}
	if p1.Usage.Model != "gemini-2.5-pro" {
		t.Fatalf("expected primary model gemini-2.5-pro, got %q", p1.Usage.Model)
	}

	// Combined top-level stats + stats.models must NOT double-count totals.
	combined := `{"type":"result","stats":{"input_tokens":4000,"output_tokens":800,"models":{"gemini-2.5-pro":{"tokens":{"prompt":4000,"candidates":800,"cached":600}}}}}`
	p2 := adapter.ParseStreamLine(combined, false)
	if p2.Usage == nil {
		t.Fatalf("expected usage parsed from combined Gemini stats")
	}
	if p2.Usage.InputTokens != 4000 || p2.Usage.OutputTokens != 800 || p2.Usage.CacheReadTokens != 600 || p2.Usage.Model != "gemini-2.5-pro" {
		t.Fatalf("combined stats should not double-count and should fill missing cache/model: %+v", p2.Usage)
	}
}

func TestRunNonInteractive_RejectsFlagLikeModelAndHidesDaemonToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture requires POSIX shell")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	scriptPath := filepath.Join(dir, "env.sh")
	script := "#!/bin/sh\ntouch " + marker + "\necho \"token=${ZENIT_OPS_TOKEN:-unset} lower=${zenit_ops_token:-unset}\"\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZENIT_OPS_TOKEN", "daemon-secret")
	// Windows resolves env names case-insensitively, so the daemon would use this spelling too.
	t.Setenv("zenit_ops_token", "daemon-secret")

	// Gemini parses `--model --yolo` as an empty model plus --yolo, lifting a read-only run.
	gem := &GeminiCLIAdapter{binary: scriptPath}
	for _, req := range []RunRequest{
		{Prompt: "x", Model: "--yolo", ReadOnly: true},
		{Prompt: "x", Effort: "-y", ReadOnly: true},
		{Prompt: "x", SessionID: "--approval-mode=yolo", ReadOnly: true},
	} {
		if err := gem.Run(context.Background(), req, nil); err == nil {
			t.Fatalf("Run(%+v) = nil, want rejection of flag-like value", req)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("CLI must not be started with a flag-like model/effort/session value")
	}

	var out strings.Builder
	custom := NewCustomAdapter(config.CustomProviderConfig{Command: scriptPath})
	if err := custom.Run(context.Background(), RunRequest{Prompt: "go"}, func(l ParsedLine) { out.WriteString(l.Message) }); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "token=unset lower=unset") {
		t.Fatalf("ZENIT_OPS_TOKEN leaked to the agent CLI: %q", out.String())
	}
}
