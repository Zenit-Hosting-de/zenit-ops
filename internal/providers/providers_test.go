package providers

import (
	"context"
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
			name:     "prompt only uses -p syntax",
			req:      RunRequest{Prompt: "fix unit tests"},
			wantArgs: []string{"agy", "-p", "fix unit tests"},
		},
		{
			name:     "model and effort appended for base model",
			req:      RunRequest{Prompt: "plan api", Model: "gemini-4-neon", Effort: "high"},
			wantArgs: []string{"agy", "-p", "plan api", "--model", "gemini-4-neon", "--effort", "high"},
		},
		{
			name:     "effort appended when model is empty",
			req:      RunRequest{Prompt: "quick fix", Effort: "medium"},
			wantArgs: []string{"agy", "-p", "quick fix", "--effort", "medium"},
		},
		{
			name:     "skip effort when model ends with -xhigh",
			req:      RunRequest{Prompt: "deep review", Model: "gemini-4-neon-xhigh", Effort: "high"},
			wantArgs: []string{"agy", "-p", "deep review", "--model", "gemini-4-neon-xhigh"},
		},
		{
			name:     "skip effort when model ends with -high",
			req:      RunRequest{Prompt: "ui task", Model: "gemini-4-hydrogen-high", Effort: "medium"},
			wantArgs: []string{"agy", "-p", "ui task", "--model", "gemini-4-hydrogen-high"},
		},
		{
			name:     "skip effort when model ends with -medium",
			req:      RunRequest{Prompt: "task", Model: "gemini-4-neon-medium", Effort: "low"},
			wantArgs: []string{"agy", "-p", "task", "--model", "gemini-4-neon-medium"},
		},
		{
			name:     "skip effort when model ends with -low",
			req:      RunRequest{Prompt: "task", Model: "gemini-4-hydrogen-low", Effort: "high"},
			wantArgs: []string{"agy", "-p", "task", "--model", "gemini-4-hydrogen-low"},
		},
		{
			name:     "skip effort for orchestrator slug",
			req:      RunRequest{Prompt: "coordinate", Model: "gemini-4-orchestrator", Effort: "high"},
			wantArgs: []string{"agy", "-p", "coordinate", "--model", "gemini-4-orchestrator"},
		},
		{
			name:     "skip effort for uppercase orchestrator slug with whitespace",
			req:      RunRequest{Prompt: "coordinate", Model: "  Antigravity-Orchestrator-v2  ", Effort: "xhigh"},
			wantArgs: []string{"agy", "-p", "coordinate", "--model", "Antigravity-Orchestrator-v2"},
		},
		{
			name:     "extra args appended after model and effort",
			req:      RunRequest{Prompt: "hello", Model: "gemini-4-carbon", Effort: "xhigh", ExtraArgs: []string{"--json", "--no-color"}},
			wantArgs: []string{"agy", "-p", "hello", "--model", "gemini-4-carbon", "--effort", "xhigh", "--json", "--no-color"},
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

