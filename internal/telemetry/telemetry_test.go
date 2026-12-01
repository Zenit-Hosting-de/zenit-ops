package telemetry

import (
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestParseUsageLineFormats(t *testing.T) {
	// 1. Claude stream-json
	claudeLine := `{"type":"result","total_cost_usd":0.055,"usage":{"input_tokens":2000,"output_tokens":500,"cache_read_input_tokens":1000}}`
	rec, ok := ParseUsageLine("ws-1", "claude-code", claudeLine)
	if !ok || rec == nil {
		t.Fatal("expected claude usage to parse")
	}
	if rec.Estimated || rec.InputTokens != 2000 || rec.OutputTokens != 500 || rec.CacheReadTokens != 1000 || rec.CostUSD != 0.055 {
		t.Fatalf("unexpected claude record: %+v", rec)
	}

	// 2. Gemini usageMetadata
	geminiLine := `{"usageMetadata":{"promptTokenCount":1500,"candidatesTokenCount":350,"cachedContentTokenCount":200}}`
	rec2, ok := ParseUsageLine("ws-1", "gemini-cli", geminiLine)
	if !ok || rec2 == nil {
		t.Fatal("expected gemini usageMetadata to parse")
	}
	if rec2.InputTokens != 1500 || rec2.OutputTokens != 350 || rec2.CacheReadTokens != 200 {
		t.Fatalf("unexpected gemini record: %+v", rec2)
	}

	// 3. Plain-text fallback pattern
	textLine := `Usage summary: 1,200 input / 450 output tokens (cost $0.012)`
	rec3, ok := ParseUsageLine("ws-1", "codex", textLine)
	if !ok || rec3 == nil {
		t.Fatal("expected text usage to parse")
	}
	if rec3.InputTokens != 1200 || rec3.OutputTokens != 450 || rec3.CostUSD != 0.012 {
		t.Fatalf("unexpected text record: %+v", rec3)
	}
}

func TestCharacterFallbackMarkedEstimated(t *testing.T) {
	rec := EstimateFallback("ws-1", "custom", "12345678", "123456789012")
	if !rec.Estimated || rec.Source != "char-fallback" {
		t.Fatalf("expected Estimated=true and char-fallback source, got %+v", rec)
	}
	if rec.InputTokens != 2 || rec.OutputTokens != 3 || rec.TotalTokens != 5 {
		t.Fatalf("unexpected fallback token counts: %+v", rec)
	}
}

func TestBudgetGuardianWarningAndAutoPause(t *testing.T) {
	limit := config.BudgetLimit{
		DailyTokenLimit:  1000,
		WeeklyTokenLimit: 10000,
		DailyCostUSD:     10,
		WeeklyCostUSD:    50,
		AutoPauseAt95:    true,
	}

	// 50% -> ok
	st50 := EvaluateBudget("claude-code", ProviderAggregate{DailyTokens: 500}, limit)
	if st50.Warning || st50.Paused {
		t.Fatalf("expected neither warning nor pause at 50%%: %+v", st50)
	}

	// 80% -> warning, not paused
	st80 := EvaluateBudget("claude-code", ProviderAggregate{DailyTokens: 800}, limit)
	if !st80.Warning || st80.Paused {
		t.Fatalf("expected warning=true, paused=false at 80%%: %+v", st80)
	}

	// 96% -> warning + auto-pause
	st96 := EvaluateBudget("claude-code", ProviderAggregate{DailyTokens: 960}, limit)
	if !st96.Warning || !st96.Paused {
		t.Fatalf("expected warning=true, paused=true at 96%%: %+v", st96)
	}

	// 96% with AutoPauseAt95=false -> warning only
	limitNoPause := limit
	limitNoPause.AutoPauseAt95 = false
	stNoPause := EvaluateBudget("claude-code", ProviderAggregate{DailyTokens: 960}, limitNoPause)
	if !stNoPause.Warning || stNoPause.Paused {
		t.Fatalf("expected warning=true, paused=false when AutoPauseAt95=false: %+v", stNoPause)
	}
}
