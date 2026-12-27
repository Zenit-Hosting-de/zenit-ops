package telemetry

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestParseUsageLineMalformedAndEdgeCases(t *testing.T) {
	// Empty / whitespace-only lines
	for _, line := range []string{"", "   \t\n  "} {
		if rec, ok := ParseUsageLine("ws-1", "claude-code", line); ok || rec != nil {
			t.Fatalf("expected empty line %q to return (nil, false), got %+v", line, rec)
		}
	}

	// Malformed JSON and valid JSON without usage metrics
	noUsageLines := []string{
		`{not valid json`,
		`{"usage":{"input_tokens":100`,
		`{"type":"system","message":"hello"}`,
		`{"usage":null}`,
		`{"usage":{}}`,
		`{"usage":{"input_tokens":0,"output_tokens":0}}`,
		`usage summary: 0 input / 0 output tokens`,
		`totally unrelated log line`,
	}
	for _, line := range noUsageLines {
		if rec, ok := ParseUsageLine("ws-1", "claude-code", line); ok || rec != nil {
			t.Fatalf("expected line %q to return (nil, false), got %+v", line, rec)
		}
	}

	// Malformed JSON prefix that still contains a valid plain-text usage summary falls through to text parsing
	fallbackLine := `{broken json tokens: 200 in, 50 out`
	rec, ok := ParseUsageLine("ws-1", "codex", fallbackLine)
	if !ok || rec == nil {
		t.Fatal("expected malformed JSON line with text tokens to fall back to text-usage")
	}
	if rec.Source != "text-usage" || rec.InputTokens != 200 || rec.OutputTokens != 50 || rec.TotalTokens != 250 {
		t.Fatalf("unexpected fallback text record: %+v", rec)
	}
	wantCost := EstimateCostUSD("codex", 200, 50, 0)
	if rec.CostUSD != wantCost {
		t.Fatalf("expected estimated text cost %.5f, got %.5f", wantCost, rec.CostUSD)
	}

	// Plain-text usage with explicit $0 cost falls back to EstimateCostUSD
	zeroCostText := `Usage: 100 input / 100 output tokens (cost $0)`
	recZero, ok := ParseUsageLine("ws-1", "gemini-cli", zeroCostText)
	if !ok || recZero == nil || recZero.CostUSD != EstimateCostUSD("gemini-cli", 100, 100, 0) {
		t.Fatalf("expected explicit $0 cost to fall back to EstimateCostUSD, got ok=%v rec=%+v", ok, recZero)
	}

	// Non-claude-code provider with type="assistant" must NOT be skipped
	codexAssistant := `{"type":"assistant","model":"gpt-5-mini","message":{"usage":{"prompt_tokens":400,"completion_tokens":100,"cached_input_tokens":50}},"cost_usd":0.02}`
	recCodex, ok := ParseUsageLine("ws-1", "codex", codexAssistant)
	if !ok || recCodex == nil {
		t.Fatal("expected non-claude-code assistant line to parse")
	}
	if recCodex.Model != "gpt-5-mini" || recCodex.InputTokens != 400 || recCodex.OutputTokens != 100 || recCodex.CacheReadTokens != 50 || recCodex.CostUSD != 0.02 {
		t.Fatalf("unexpected codex assistant record: %+v", recCodex)
	}

	// Nested stats.tokens parsing and costUsd key
	statsTokens := `{"costUsd":0.04,"stats":{"tokens":{"input":300,"output":120,"cached":80}}}`
	recStats, ok := ParseUsageLine("ws-1", "antigravity", statsTokens)
	if !ok || recStats == nil {
		t.Fatal("expected stats.tokens JSON to parse")
	}
	if recStats.InputTokens != 300 || recStats.OutputTokens != 120 || recStats.CacheReadTokens != 80 || recStats.CostUSD != 0.04 {
		t.Fatalf("unexpected stats.tokens record: %+v", recStats)
	}

	// Gemini stats.models edge cases: non-map entry skipped, direct token map without "tokens" key, zero entry skipped
	geminiEdge := `{"stats":{"models":{"bad":"not-a-map","empty":{},"gemini-2.5-pro":{"input_tokens":200,"output_tokens":50,"cache_read_input_tokens":25,"cache_creation_input_tokens":10}}}}`
	recGem, ok := ParseUsageLine("ws-1", "gemini-cli", geminiEdge)
	if !ok || recGem == nil {
		t.Fatal("expected gemini stats.models edge JSON to parse")
	}
	if recGem.Model != "gemini-2.5-pro" || recGem.InputTokens != 200 || recGem.OutputTokens != 50 || recGem.CacheReadTokens != 25 || recGem.CacheWriteTokens != 10 {
		t.Fatalf("unexpected gemini edge record: %+v", recGem)
	}

	// Top-level values preserved when stats.models also present
	geminiTopWins := `{"model":"explicit-model","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":2,"cache_creation_input_tokens":1},"stats":{"models":{"other-model":{"tokens":{"prompt":999,"candidates":999}}}}}`
	recTop, ok := ParseUsageLine("ws-1", "gemini-cli", geminiTopWins)
	if !ok || recTop == nil {
		t.Fatal("expected gemini top-level + models JSON to parse")
	}
	if recTop.Model != "explicit-model" || recTop.InputTokens != 10 || recTop.OutputTokens != 5 || recTop.CacheReadTokens != 2 || recTop.CacheWriteTokens != 1 {
		t.Fatalf("expected top-level values to be preserved, got %+v", recTop)
	}

	// Direct parseUsageJSON covering int, int64, float64, and unsupported types in toInt64/toFloat64
	recTypes := parseUsageJSON("ws-1", "custom", map[string]any{
		"input_tokens":  int64(111),
		"output_tokens": int(222),
		"cost_usd":      int64(3),
	})
	if recTypes == nil || recTypes.InputTokens != 111 || recTypes.OutputTokens != 222 || recTypes.CostUSD != 3 {
		t.Fatalf("unexpected int/int64 parseUsageJSON result: %+v", recTypes)
	}
	recFloat := parseUsageJSON("ws-1", "custom", map[string]any{
		"input_tokens":  "not-a-number",
		"output_tokens": float64(55),
		"cost_usd":      int(2),
	})
	if recFloat == nil || recFloat.InputTokens != 0 || recFloat.OutputTokens != 55 || recFloat.CostUSD != 2 {
		t.Fatalf("unexpected float64/default parseUsageJSON result: %+v", recFloat)
	}
	if got := toFloat64("invalid"); got != 0 {
		t.Fatalf("expected toFloat64(string) == 0, got %v", got)
	}
	if got := toInt64(true); got != 0 {
		t.Fatalf("expected toInt64(bool) == 0, got %v", got)
	}
}

func TestCostAndTokenCalculationEdgeCases(t *testing.T) {
	// Model-aware rates (case-insensitive, trimmed) and all provider defaults for 1M input tokens
	cases := []struct {
		provider string
		model    string
		want     float64
	}{
		{"antigravity", "gemini-4-hydrogen", 0.375},
		{"antigravity", "  GEMINI-4-CARBON  ", 2.25},
		{"antigravity", "gemini-4-neon", 1.5},
		{"claude-code", "claude-haiku-4", 0.80},
		{"claude-code", "  CLAUDE-OPUS-4  ", 15.0},
		{"gemini-cli", "gemini-2.5-flash", 0.30},
		{"codex", "gpt-5-mini", 0.40},
		{"claude-code", "", 3.0},
		{"codex", "", 2.5},
		{"gemini-cli", "", 1.25},
		{"antigravity", "", 1.5},
		{"custom", "", 2.0},
	}
	for _, tc := range cases {
		got := EstimateCostUSDForModel(tc.provider, tc.model, 1_000_000, 0, 0)
		if math.Abs(got-tc.want) > 0.00001 {
			t.Errorf("EstimateCostUSDForModel(%q, %q) = %.5f, want %.5f", tc.provider, tc.model, got, tc.want)
		}
	}

	// Negative cacheWrite entries ignored; multiple positive entries summed
	cwCost := EstimateCostUSDForModel("claude-code", "", 0, 0, 0, -500_000, 400_000, 600_000)
	if math.Abs(cwCost-3.75) > 0.00001 {
		t.Fatalf("expected 1M effective cacheWrite cost $3.75, got %.5f", cwCost)
	}

	// EstimateFallback empty and 1-char edge cases
	emptyFB := EstimateFallback("ws-1", "custom", "", "")
	if emptyFB.InputTokens != 0 || emptyFB.OutputTokens != 0 || emptyFB.TotalTokens != 0 || emptyFB.CostUSD != 0 {
		t.Fatalf("expected zero fallback record for empty strings, got %+v", emptyFB)
	}
	oneCharFB := EstimateFallback("ws-1", "custom", "a", "b")
	if oneCharFB.InputTokens != 1 || oneCharFB.OutputTokens != 1 || oneCharFB.TotalTokens != 2 {
		t.Fatalf("expected 1 token each for 1-char strings, got %+v", oneCharFB)
	}

	// sanitizeTaskSummary edge cases
	if got := sanitizeTaskSummary("   \n\t  ", 10); got != "" {
		t.Fatalf("expected empty summary for whitespace input, got %q", got)
	}
	if got := sanitizeTaskSummary("hello world", 0); got != "hello world" {
		t.Fatalf("expected untruncated summary when maxRunes<=0, got %q", got)
	}
	if got := sanitizeTaskSummary("abcdef", 1); got != "…" {
		t.Fatalf("expected ellipsis for maxRunes==1, got %q", got)
	}

	// RecordFromHint (default & custom Source), RecordFromHintWithMeta (nil hint & custom Source), and cost-only Record
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	hintRec := tracker.RecordFromHint("ws-1", "claude-code", &providers.UsageHint{
		Model:        "claude-haiku-4",
		InputTokens:  1000,
		OutputTokens: 500,
	})
	if hintRec.Source != "stream-json" || hintRec.TotalTokens != 1500 || hintRec.Estimated {
		t.Fatalf("unexpected RecordFromHint default source record: %+v", hintRec)
	}
	customHintRec := tracker.RecordFromHint("ws-1", "codex", &providers.UsageHint{
		InputTokens:  200,
		OutputTokens: 100,
		Source:       "api-response",
	})
	if customHintRec.Source != "api-response" || customHintRec.TotalTokens != 300 {
		t.Fatalf("unexpected RecordFromHint custom source record: %+v", customHintRec)
	}
	nilHintRec := tracker.RecordFromHintWithMeta("ws-1", "codex", nil, UsageMeta{Purpose: "chat", Model: "gpt-5-mini"})
	if nilHintRec.TotalTokens != 0 || nilHintRec.Purpose != "chat" || nilHintRec.Model != "gpt-5-mini" {
		t.Fatalf("unexpected RecordFromHintWithMeta(nil) result: %+v", nilHintRec)
	}
	customMetaRec := tracker.RecordFromHintWithMeta("ws-1", "codex", &providers.UsageHint{
		InputTokens: 100,
		Source:      "custom-stream",
	}, UsageMeta{Purpose: "task"})
	if customMetaRec.Source != "custom-stream" || customMetaRec.Purpose != "task" {
		t.Fatalf("unexpected RecordFromHintWithMeta custom source result: %+v", customMetaRec)
	}

	// Cost-only record with TotalTokens==0 is still persisted
	costOnly := tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "custom", CostUSD: 0.25})
	if costOnly.CostUSD != 0.25 || costOnly.TotalTokens != 0 {
		t.Fatalf("unexpected cost-only record: %+v", costOnly)
	}
}

func TestAggregationWindowsAndRollups(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	tracker, err := NewTracker(dir)
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	guardian := NewGuardian(tracker, store)

	// Nil receiver guards
	var nilGuardian *Guardian
	nilGuardian.SetHardStopAt100(true)
	if nilGuardian.HardStopAt100() {
		t.Fatal("expected nil Guardian HardStopAt100() == false")
	}
	if st := nilGuardian.Check("claude-code"); st.Provider != "claude-code" {
		t.Fatalf("unexpected nil Guardian Check: %+v", st)
	}
	if ws := nilGuardian.WorkspaceSummary("ws-1"); ws.WorkspaceID != "ws-1" || ws.ByProvider == nil {
		t.Fatalf("unexpected nil Guardian WorkspaceSummary: %+v", ws)
	}
	var nilTracker *Tracker
	if tok, jobs := nilTracker.TokensSince("ws-1", time.Time{}); tok != 0 || jobs != 0 {
		t.Fatalf("expected nil Tracker TokensSince == (0,0), got (%d,%d)", tok, jobs)
	}
	if ws := nilTracker.WorkspaceSummary("ws-1", time.Now()); ws.WorkspaceID != "ws-1" || ws.ByProvider == nil {
		t.Fatalf("unexpected nil Tracker WorkspaceSummary: %+v", ws)
	}
	if p, a, w, top := nilTracker.ComputeAttribution(); len(p) != 0 || len(a) != 0 || len(w) != 0 || len(top) != 0 {
		t.Fatalf("expected nil Tracker ComputeAttribution to return empty slices")
	}

	// Fixed UTC reference day with non-UTC timezone location to verify UTC normalization
	cet := time.FixedZone("CET", 3600)
	nowUTC := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	nowCET := nowUTC.In(cet)
	startOfDay := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	startOfWeek := startOfDay.AddDate(0, 0, -6)

	// Seed rollups spanning today, weekly window, older than week, and unparseable Day
	tracker.rollups = map[string]dailyRollup{
		"2026-12-20|claude-code": {Day: "2026-12-20", Provider: "claude-code", InputTokens: 100, OutputTokens: 50, CacheTokens: 20, TotalTokens: 170, CostUSD: 0.10, ExactCount: 1},
		"2026-12-14|claude-code": {Day: "2026-12-14", Provider: "claude-code", TotalTokens: 300, CacheTokens: 30, CostUSD: 0.20, EstimatedCount: 2},
		"2026-12-13|claude-code": {Day: "2026-12-13", Provider: "claude-code", TotalTokens: 500, CostUSD: 0.50, ExactCount: 1},
		"invalid-day|codex":      {Day: "invalid-day", Provider: "codex", TotalTokens: 400, CostUSD: 0.40, EstimatedCount: 1},
	}

	// Exact boundary records
	tracker.Record(UsageRecord{Timestamp: startOfWeek.Add(-time.Second).In(cet), WorkspaceID: "ws-a", Provider: "claude-code", TotalTokens: 1000, CostUSD: 1.0, Estimated: true})
	tracker.Record(UsageRecord{Timestamp: startOfWeek.In(cet), WorkspaceID: "ws-a", Provider: "claude-code", TotalTokens: 200, CostUSD: 0.2, Estimated: false})
	tracker.Record(UsageRecord{Timestamp: startOfDay.Add(-time.Second).In(cet), WorkspaceID: "ws-a", Provider: "claude-code", TotalTokens: 100, CostUSD: 0.1, Estimated: true})
	tracker.Record(UsageRecord{Timestamp: startOfDay.In(cet), WorkspaceID: "ws-b", Provider: "claude-code", InputTokens: 60, OutputTokens: 40, TotalTokens: 100, CostUSD: 0.1, Estimated: true})

	todayTok, todayCost, weekTok, weekCost, byProv, recent := tracker.Aggregate(nowCET)
	if todayTok != 270 || math.Abs(todayCost-0.20) > 0.0001 {
		t.Fatalf("unexpected today aggregate: tokens=%d cost=%.4f", todayTok, todayCost)
	}
	if weekTok != 870 || math.Abs(weekCost-0.70) > 0.0001 {
		t.Fatalf("unexpected week aggregate: tokens=%d cost=%.4f", weekTok, weekCost)
	}
	cc := byProv["claude-code"]
	if cc.TotalTokens != 2370 || cc.EstimatedCount != 5 || cc.ExactCount != 3 {
		t.Fatalf("unexpected claude-code aggregate: %+v", cc)
	}
	if cx := byProv["codex"]; cx.TotalTokens != 400 || cx.WeeklyTokens != 0 || cx.DailyTokens != 0 || cx.EstimatedCount != 1 {
		t.Fatalf("unexpected invalid-day codex rollup aggregate: %+v", cx)
	}
	if len(recent) != 4 {
		t.Fatalf("expected 4 recent records, got %d", len(recent))
	}

	// WorkspaceSummary with empty workspaceID aggregates all workspaces and tracks EstimatedCount
	allWS := tracker.WorkspaceSummary("", nowUTC)
	if allWS.Runs != 4 || allWS.TotalTokens != 1400 || allWS.ByProvider["claude-code"].EstimatedCount != 3 {
		t.Fatalf("unexpected empty-workspace summary: %+v", allWS)
	}

	// Recent slice capped at 50 with newest record first
	manyTracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	for i := 1; i <= 60; i++ {
		manyTracker.records = append(manyTracker.records, UsageRecord{
			Timestamp:   nowUTC.Add(time.Duration(i) * time.Second),
			WorkspaceID: "ws-many",
			Provider:    "custom",
			TotalTokens: int64(i),
			CostUSD:     0.01,
		})
	}
	_, _, _, _, _, recentMany := manyTracker.Aggregate(nowUTC)
	if len(recentMany) != 50 || recentMany[0].TotalTokens != 60 || recentMany[49].TotalTokens != 11 {
		t.Fatalf("unexpected capped recent slice: len=%d first=%d last=%d", len(recentMany), recentMany[0].TotalTokens, recentMany[49].TotalTokens)
	}

	// Guardian.Summary includes configured budget providers and recorded unknown providers
	if err := store.SetBudget("partner-ai", config.BudgetLimit{DailyTokenLimit: 1000}); err != nil {
		t.Fatalf("SetBudget partner-ai: %v", err)
	}
	tracker.Record(UsageRecord{WorkspaceID: "ws-sum", Provider: "ephemeral-llm", TotalTokens: 250, CostUSD: 0.05})
	sum := guardian.Summary()
	if sum.ByProvider["ephemeral-llm"].TotalTokens != 250 {
		t.Fatalf("expected ephemeral-llm in Summary.ByProvider: %+v", sum.ByProvider)
	}
	if _, ok := sum.Budgets["partner-ai"]; !ok {
		t.Fatalf("expected partner-ai in Summary.Budgets: %+v", sum.Budgets)
	}
	if _, ok := sum.Budgets["ephemeral-llm"]; !ok {
		t.Fatalf("expected ephemeral-llm in Summary.Budgets: %+v", sum.Budgets)
	}

	// Negative billable tokens (CacheRead > TotalTokens) clamp to 0
	clamped := EvaluateBudgetWithHardStop("claude-code", ProviderAggregate{
		DailyTokens:     100,
		DailyCacheRead:  500,
		WeeklyTokens:    200,
		WeeklyCacheRead: 900,
	}, config.BudgetLimit{DailyTokenLimit: 1000, WeeklyTokenLimit: 1000}, true)
	if clamped.DailyTokens != 0 || clamped.WeeklyTokens != 0 || clamped.MaxPercent != 0 {
		t.Fatalf("expected negative billable tokens clamped to 0, got %+v", clamped)
	}

	// ComputeAttribution edge cases: fallback agent/workspace names, LayerID backfill, zero TotalTokens backfill, and sort tie-breakers
	attrTracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	attrTracker.records = []UsageRecord{
		{Timestamp: t1, LayerID: "backend", Purpose: "chat", InputTokens: 60, OutputTokens: 40, CostUSD: 0.10},
		{Timestamp: t1.Add(time.Minute), WorkspaceID: "ws-tie", AgentName: "shared", Purpose: "task", TotalTokens: 100, CostUSD: 0.20},
		{Timestamp: t1.Add(2 * time.Minute), WorkspaceID: "ws-tie", AgentName: "shared", LayerID: "frontend", Purpose: "task", TotalTokens: 100, CostUSD: 0.20},
		{Timestamp: t1.Add(3 * time.Minute), WorkspaceID: "ws-a", AgentName: "agent-b", Purpose: "round", TotalTokens: 100, CostUSD: 0.10},
		{Timestamp: t1.Add(4 * time.Minute), WorkspaceID: "ws-b", AgentName: "agent-a", Purpose: "ci_debug", TotalTokens: 100, CostUSD: 0.10},
	}
	byPurpose, byAgent, byWorkspace, topRuns := attrTracker.ComputeAttribution()
	if len(byPurpose) != 4 || byPurpose[0].Purpose != "task" {
		t.Fatalf("unexpected tied byPurpose order: %+v", byPurpose)
	}
	// Verify tie-breaking among 100-token purposes: chat/round/ci_debug all have 100 tokens & $0.10 -> alphabetical by purpose
	if byPurpose[1].Purpose != "chat" || byPurpose[2].Purpose != "ci_debug" || byPurpose[3].Purpose != "round" {
		t.Fatalf("expected alphabetical tie-break on byPurpose, got %+v", byPurpose)
	}
	var sawPipelineLayer, sawUnknown, sawBackfilled bool
	for _, a := range byAgent {
		if a.AgentName == "pipeline:backend" && a.TotalTokens == 100 {
			sawPipelineLayer = true
		}
		if a.AgentName == "shared" && a.LayerID == "frontend" {
			sawBackfilled = true
		}
		if a.AgentName == "unknown" {
			sawUnknown = true
		}
	}
	if !sawPipelineLayer || !sawBackfilled || sawUnknown {
		t.Fatalf("unexpected agent fallbacks/backfill: %+v", byAgent)
	}
	// Add a no-provider, no-agent record to verify "unknown" agent & "unknown" workspace and cost-only sharePct==0
	attrTracker.records = append(attrTracker.records, UsageRecord{Timestamp: t1, CostUSD: 0.50})
	_, byAgent, byWorkspace, _ = attrTracker.ComputeAttribution()
	var foundUnknownAgent, foundUnknownWS bool
	for _, a := range byAgent {
		if a.AgentName == "unknown" {
			foundUnknownAgent = true
		}
	}
	for _, w := range byWorkspace {
		if w.WorkspaceID == "unknown" {
			foundUnknownWS = true
		}
	}
	if !foundUnknownAgent || !foundUnknownWS {
		t.Fatalf("expected unknown agent and workspace buckets, agents=%+v ws=%+v", byAgent, byWorkspace)
	}
	if topRuns[0].CostUSD != 0.20 || !topRuns[0].Timestamp.After(topRuns[1].Timestamp) {
		t.Fatalf("expected topRuns tie-break by CostUSD then newest Timestamp, got %+v", topRuns[:2])
	}
	if got := computeSharePct(10, 0); got != 0 {
		t.Fatalf("expected computeSharePct with zero total == 0, got %v", got)
	}
}

func TestAtomicPersistenceRecoveryAndEviction(t *testing.T) {
	// Nil Tracker Flush is safe
	var nilTracker *Tracker
	if err := nilTracker.Flush(); err != nil {
		t.Fatalf("expected nil Flush() == nil, got %v", err)
	}

	// NewTracker fails when dataDir is an existing regular file
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatalf("setup fileAsDir: %v", err)
	}
	if _, err := NewTracker(fileAsDir); err == nil {
		t.Fatal("expected NewTracker to fail when dataDir is a regular file")
	}

	// NewTracker fails on corrupt usage.json
	corruptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptDir, "usage.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("seed corrupt usage.json: %v", err)
	}
	if _, err := NewTracker(corruptDir); err == nil {
		t.Fatal("expected NewTracker to fail on corrupt usage.json")
	}

	// NewTracker fails when usage.json is a directory (non-ErrNotExist ReadFile error)
	dirUsageDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirUsageDir, "usage.json"), 0o700); err != nil {
		t.Fatalf("seed usage.json dir: %v", err)
	}
	if _, err := NewTracker(dirUsageDir); err == nil {
		t.Fatal("expected NewTracker to fail when usage.json is a directory")
	}

	// JSON null in usage.json initializes empty slice; corrupt usage_rollups.json is ignored gracefully
	nullDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(nullDir, "usage.json"), []byte("null"), 0o600); err != nil {
		t.Fatalf("seed null usage.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nullDir, "usage_rollups.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatalf("seed corrupt rollups: %v", err)
	}
	nullTracker, err := NewTracker(nullDir)
	if err != nil {
		t.Fatalf("NewTracker failed on null usage.json + corrupt rollups: %v", err)
	}
	if nullTracker.records == nil || len(nullTracker.records) != 0 {
		t.Fatalf("expected non-nil empty records slice, got %#v", nullTracker.records)
	}

	// Valid usage_rollups.json loads and skips entries missing Day or Provider
	rollupDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rollupDir, "usage.json"), []byte("[]"), 0o600); err != nil {
		t.Fatalf("seed empty usage.json: %v", err)
	}
	rollupJSON := `[
		{"day":"","provider":"claude-code","totalTokens":999},
		{"day":"2026-12-01","provider":"","totalTokens":888},
		{"day":"2026-12-01","provider":"codex","totalTokens":777,"costUsd":0.77,"exactCount":2}
	]`
	if err := os.WriteFile(filepath.Join(rollupDir, "usage_rollups.json"), []byte(rollupJSON), 0o600); err != nil {
		t.Fatalf("seed rollups: %v", err)
	}
	rollupTracker, err := NewTracker(rollupDir)
	if err != nil {
		t.Fatalf("NewTracker failed with rollups: %v", err)
	}
	if len(rollupTracker.rollups) != 1 || rollupTracker.rollups["2026-12-01|codex"].TotalTokens != 777 {
		t.Fatalf("unexpected loaded rollups: %+v", rollupTracker.rollups)
	}

	// Atomic persistence failure leaves dirty/rollupsDirty set and recovers on subsequent Flush()
	recoverDir := t.TempDir()
	rt, err := NewTracker(recoverDir)
	if err != nil {
		t.Fatalf("NewTracker recoverDir: %v", err)
	}
	usagePath := filepath.Join(recoverDir, "usage.json")
	if err := os.Remove(usagePath); err != nil {
		t.Fatalf("remove usage.json: %v", err)
	}
	if err := os.Mkdir(usagePath, 0o700); err != nil {
		t.Fatalf("mkdir usage.json: %v", err)
	}
	rt.Record(UsageRecord{WorkspaceID: "ws-rec", Provider: "claude-code", TotalTokens: 123, CostUSD: 0.01})
	if !rt.dirty {
		t.Fatal("expected dirty=true after failed usage.json write")
	}
	if err := rt.Flush(); err == nil {
		t.Fatal("expected Flush() to fail while usage.json is a directory")
	}
	if err := os.Remove(usagePath); err != nil {
		t.Fatalf("remove usage.json dir: %v", err)
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("expected Flush() to recover once usage.json dir removed: %v", err)
	}
	if rt.dirty {
		t.Fatal("expected dirty=false after successful recovery Flush()")
	}

	rollupPath := filepath.Join(recoverDir, "usage_rollups.json")
	if err := os.Mkdir(rollupPath, 0o700); err != nil {
		t.Fatalf("mkdir usage_rollups.json: %v", err)
	}
	rt.addToRollupLocked(UsageRecord{Timestamp: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Provider: "codex", InputTokens: 10, OutputTokens: 5, Estimated: true})
	if err := rt.Flush(); err == nil {
		t.Fatal("expected Flush() to fail while usage_rollups.json is a directory")
	}
	if !rt.rollupsDirty {
		t.Fatal("expected rollupsDirty=true after failed usage_rollups.json write")
	}
	if err := os.Remove(rollupPath); err != nil {
		t.Fatalf("remove usage_rollups.json dir: %v", err)
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("expected Flush() to recover rollups once dir removed: %v", err)
	}
	if rt.rollupsDirty {
		t.Fatal("expected rollupsDirty=false after successful recovery Flush()")
	}

	// Eviction past maxUsageRecords rolls old records into sorted dailyRollups and uses compact JSON (>500 records)
	evictDir := t.TempDir()
	et, err := NewTracker(evictDir)
	if err != nil {
		t.Fatalf("NewTracker evictDir: %v", err)
	}
	day1 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	et.records = make([]UsageRecord, maxUsageRecords+2)
	et.records[0] = UsageRecord{Timestamp: day2, Provider: "codex", InputTokens: 10, OutputTokens: 5, TotalTokens: 15, CostUSD: 0.01, Estimated: true}
	et.records[1] = UsageRecord{Timestamp: day1, Provider: "claude-code", InputTokens: 20, OutputTokens: 10, CostUSD: 0.02, Estimated: false}
	et.records[2] = UsageRecord{Timestamp: day1, Provider: "antigravity", InputTokens: 30, OutputTokens: 10, TotalTokens: 40, CostUSD: 0.03, Estimated: false}
	for i := 3; i < len(et.records); i++ {
		et.records[i] = UsageRecord{Timestamp: day2, Provider: "custom", TotalTokens: 1, CostUSD: 0.001}
	}
	// Trigger eviction of 3 records across 2 days and same-day providers
	et.Record(UsageRecord{Timestamp: day2, Provider: "custom", TotalTokens: 5, CostUSD: 0.005})
	if len(et.records) != maxUsageRecords {
		t.Fatalf("expected records capped at %d after eviction, got %d", maxUsageRecords, len(et.records))
	}
	if len(et.rollups) != 3 {
		t.Fatalf("expected 3 daily rollup buckets after eviction, got %+v", et.rollups)
	}

	reloaded, err := NewTracker(evictDir)
	if err != nil {
		t.Fatalf("NewTracker reload after eviction failed: %v", err)
	}
	if len(reloaded.rollups) != 3 || reloaded.rollups["2026-11-01|claude-code"].TotalTokens != 30 {
		t.Fatalf("expected evicted rollups persisted and reloaded, got %+v", reloaded.rollups)
	}
}
