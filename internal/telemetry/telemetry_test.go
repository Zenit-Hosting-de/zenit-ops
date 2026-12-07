package telemetry

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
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

func TestNormalizePurposeAndLabels(t *testing.T) {
	cases := []struct {
		raw       string
		wantKey   string
		wantLabel string
	}{
		{"pipeline", "pipeline", "Multi-Repo Pipeline"},
		{"  Multi-Repo Pipeline ", "pipeline", "Multi-Repo Pipeline"},
		{"chat", "chat", "Mission Control Chat"},
		{"round", "round", "Entwicklungs-Runde"},
		{"verifier", "verifier", "Verifier / Review"},
		{"ci_debug", "ci_debug", "GitHub CI-Debug"},
		{"CI-Debug", "ci_debug", "GitHub CI-Debug"},
		{"k8s_debug", "k8s_debug", "Kubernetes Pod-Debug"},
		{"release_notes", "release_notes", "Release-Notes"},
		{"handoff", "handoff", "Handoff-Fortsetzung"},
		{"task", "task", "Kanban-Aufgabe"},
		{"", "other", "Sonstiges"},
		{"unknown-kind", "other", "Sonstiges"},
	}

	for _, tc := range cases {
		gotKey := NormalizePurpose(tc.raw)
		if gotKey != tc.wantKey {
			t.Errorf("NormalizePurpose(%q) = %q, want %q", tc.raw, gotKey, tc.wantKey)
		}
		gotLabel := PurposeLabel(tc.raw)
		if gotLabel != tc.wantLabel {
			t.Errorf("PurposeLabel(%q) = %q, want %q", tc.raw, gotLabel, tc.wantLabel)
		}
	}
}

func TestApplyMetaAndMetaHelpers(t *testing.T) {
	// Nil safety
	ApplyMeta(nil, UsageMeta{Purpose: "chat"})

	// Model only filled if empty; multiline summary collapsed and truncated to <=100 runes cleanly with multi-byte UTF-8.
	longUTF8 := "  Überschrift:\n\t" + strings.Repeat("Änderung ", 20)
	rec := UsageRecord{Model: ""}
	ApplyMeta(&rec, UsageMeta{
		Model:         "gemini-4-hydrogen",
		Purpose:       "CI-Debug",
		AgentName:     " pipeline:backend ",
		LayerID:       " backend ",
		TaskSummary:   longUTF8,
		JobID:         "job-42",
		ContextTokens: 3200,
	})

	if rec.Model != "gemini-4-hydrogen" {
		t.Fatalf("expected model to be filled when empty, got %q", rec.Model)
	}
	if rec.Purpose != "ci_debug" {
		t.Fatalf("expected normalized purpose ci_debug, got %q", rec.Purpose)
	}
	if rec.AgentName != "pipeline:backend" || rec.LayerID != "backend" || rec.JobID != "job-42" || rec.ContextTokens != 3200 {
		t.Fatalf("unexpected meta fields on record: %+v", rec)
	}
	if strings.ContainsAny(rec.TaskSummary, "\n\r\t") {
		t.Fatalf("expected single-line task summary, got %q", rec.TaskSummary)
	}
	if !utf8.ValidString(rec.TaskSummary) {
		t.Fatalf("expected valid UTF-8 task summary, got %q", rec.TaskSummary)
	}
	if runeCount := utf8.RuneCountInString(rec.TaskSummary); runeCount > 100 {
		t.Fatalf("expected TaskSummary <= 100 runes, got %d (%q)", runeCount, rec.TaskSummary)
	}
	if !strings.HasSuffix(rec.TaskSummary, "…") {
		t.Fatalf("expected truncated TaskSummary to end with ellipsis, got %q", rec.TaskSummary)
	}

	// Existing model must NOT be overwritten by ApplyMeta
	recWithModel := UsageRecord{Model: "gemini-4-neon"}
	ApplyMeta(&recWithModel, UsageMeta{Model: "gemini-4-hydrogen", Purpose: "pipeline"})
	if recWithModel.Model != "gemini-4-neon" {
		t.Fatalf("expected existing model to be preserved, got %q", recWithModel.Model)
	}

	// RecordFromHintWithMeta
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	hint := &providers.UsageHint{
		InputTokens:     100_000,
		OutputTokens:    20_000,
		CacheReadTokens: 40_000,
	}
	recorded := tracker.RecordFromHintWithMeta("ws-alpha", "antigravity", hint, UsageMeta{
		Model:         "gemini-4-hydrogen",
		Purpose:       "pipeline",
		AgentName:     "pipeline:frontend",
		LayerID:       "frontend",
		TaskSummary:   "Build telemetry dashboard\nwith charts",
		JobID:         "run-99",
		ContextTokens: 4500,
	})
	if recorded.Model != "gemini-4-hydrogen" || recorded.Purpose != "pipeline" || recorded.AgentName != "pipeline:frontend" || recorded.LayerID != "frontend" {
		t.Fatalf("unexpected recorded attribution: %+v", recorded)
	}
	if recorded.TaskSummary != "Build telemetry dashboard with charts" {
		t.Fatalf("unexpected task summary: %q", recorded.TaskSummary)
	}
	if recorded.Source != "stream-json" || recorded.Estimated {
		t.Fatalf("unexpected source/estimated: %+v", recorded)
	}
	wantHydrogenCost := EstimateCostUSDForModel("antigravity", "gemini-4-hydrogen", 100_000, 20_000, 40_000)
	if recorded.CostUSD != wantHydrogenCost {
		t.Fatalf("expected model-aware hydrogen cost %.5f, got %.5f", wantHydrogenCost, recorded.CostUSD)
	}

	// EstimateFallbackWithMeta
	fbHydrogen := EstimateFallbackWithMeta("ws-alpha", "antigravity", strings.Repeat("a", 40000), strings.Repeat("b", 12000), UsageMeta{
		Model:         "gemini-4-hydrogen",
		Purpose:       "task",
		AgentName:     "agent:ui",
		LayerID:       "zenit-ui",
		TaskSummary:   "Update button styles",
		JobID:         "job-fb-1",
		ContextTokens: 1200,
	})
	fbNeon := EstimateFallbackWithMeta("ws-alpha", "antigravity", strings.Repeat("a", 40000), strings.Repeat("b", 12000), UsageMeta{
		Model: "gemini-4-neon",
	})
	if !fbHydrogen.Estimated || fbHydrogen.Source != "char-fallback" {
		t.Fatalf("expected fallback record to be estimated: %+v", fbHydrogen)
	}
	if fbHydrogen.Purpose != "task" || fbHydrogen.AgentName != "agent:ui" || fbHydrogen.LayerID != "zenit-ui" || fbHydrogen.JobID != "job-fb-1" || fbHydrogen.ContextTokens != 1200 {
		t.Fatalf("unexpected fallback attribution: %+v", fbHydrogen)
	}
	if fbHydrogen.CostUSD <= 0 || fbNeon.CostUSD <= 0 {
		t.Fatalf("expected positive fallback costs: hydrogen=%v neon=%v", fbHydrogen.CostUSD, fbNeon.CostUSD)
	}
	ratio := fbNeon.CostUSD / fbHydrogen.CostUSD
	if math.Abs(ratio-4.0) > 0.05 {
		t.Fatalf("expected fallback neon/hydrogen cost ratio ~4.0, got %.4f (neon=%.5f hydrogen=%.5f)", ratio, fbNeon.CostUSD, fbHydrogen.CostUSD)
	}
}

func TestEstimateCostUSDForModelHydrogenVsNeon(t *testing.T) {
	const inTok, outTok, cacheTok int64 = 100_000, 20_000, 40_000

	neonCost := EstimateCostUSDForModel("antigravity", "gemini-4-neon", inTok, outTok, cacheTok)
	hydrogenCost := EstimateCostUSDForModel("antigravity", "gemini-4-hydrogen", inTok, outTok, cacheTok)
	hydrogenHighCost := EstimateCostUSDForModel("antigravity", "gemini-4-hydrogen-high", inTok, outTok, cacheTok)
	neonXHighCost := EstimateCostUSDForModel("antigravity", "gemini-4-neon-xhigh", inTok, outTok, cacheTok)
	defaultAntigravityCost := EstimateCostUSD("antigravity", inTok, outTok, cacheTok)

	if neonCost != defaultAntigravityCost {
		t.Fatalf("expected gemini-4-neon (%.5f) to match default antigravity rate (%.5f)", neonCost, defaultAntigravityCost)
	}
	if hydrogenCost != hydrogenHighCost {
		t.Fatalf("expected hydrogen variants to share rate: %.5f vs %.5f", hydrogenCost, hydrogenHighCost)
	}
	ratio := neonCost / hydrogenCost
	if math.Abs(ratio-4.0) > 0.01 {
		t.Fatalf("expected gemini-4-neon to be ~4x cost of gemini-4-hydrogen, got ratio %.4f (neon=%.5f, hydrogen=%.5f)", ratio, neonCost, hydrogenCost)
	}
	if neonXHighCost <= neonCost {
		t.Fatalf("expected gemini-4-neon-xhigh (%.5f) to cost more than gemini-4-neon (%.5f)", neonXHighCost, neonCost)
	}

	// Verify Record uses EstimateCostUSDForModel when CostUSD == 0
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	recH := tracker.Record(UsageRecord{
		WorkspaceID:     "ws-1",
		Provider:        "antigravity",
		Model:           "gemini-4-hydrogen",
		InputTokens:     inTok,
		OutputTokens:    outTok,
		CacheReadTokens: cacheTok,
	})
	recN := tracker.Record(UsageRecord{
		WorkspaceID:     "ws-1",
		Provider:        "antigravity",
		Model:           "gemini-4-neon",
		InputTokens:     inTok,
		OutputTokens:    outTok,
		CacheReadTokens: cacheTok,
	})
	if recH.CostUSD != hydrogenCost || recN.CostUSD != neonCost {
		t.Fatalf("Record did not apply model-aware pricing: recH=%.5f (want %.5f), recN=%.5f (want %.5f)", recH.CostUSD, hydrogenCost, recN.CostUSD, neonCost)
	}
}

func TestComputeAttribution(t *testing.T) {
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	// Empty tracker returns empty non-nil slices
	p0, a0, w0, top0 := tracker.ComputeAttribution()
	if len(p0) != 0 || len(a0) != 0 || len(w0) != 0 || len(top0) != 0 {
		t.Fatalf("expected empty attribution on empty tracker")
	}

	baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	// Insert 12 records across multiple purposes, agents, and workspaces to test sorting, shares, and top-10 cap.
	records := []UsageRecord{
		{Timestamp: baseTime.Add(1 * time.Minute), WorkspaceID: "ws-main", Provider: "antigravity", Model: "gemini-4-neon", Purpose: "pipeline", AgentName: "pipeline:backend", LayerID: "backend", InputTokens: 3000, OutputTokens: 1000, CacheReadTokens: 1000, TotalTokens: 5000, CostUSD: 0.05, TaskSummary: "Backend API"},
		{Timestamp: baseTime.Add(2 * time.Minute), WorkspaceID: "ws-main", Provider: "antigravity", Model: "gemini-4-hydrogen", Purpose: "pipeline", AgentName: "pipeline:frontend", LayerID: "frontend", InputTokens: 2000, OutputTokens: 1000, TotalTokens: 3000, CostUSD: 0.01, TaskSummary: "Frontend UI"},
		{Timestamp: baseTime.Add(3 * time.Minute), WorkspaceID: "ws-ops", Provider: "claude-code", Purpose: "chat", AgentName: "master", InputTokens: 1500, OutputTokens: 500, TotalTokens: 2000, CostUSD: 0.03, TaskSummary: "Chat Q&A"},
		{Timestamp: baseTime.Add(4 * time.Minute), WorkspaceID: "ws-ops", Provider: "claude-code", Purpose: "ci_debug", AgentName: "master", InputTokens: 1000, OutputTokens: 200, TotalTokens: 1200, CostUSD: 0.02, TaskSummary: "CI failure"},
		{Timestamp: baseTime.Add(5 * time.Minute), WorkspaceID: "ws-ops", Provider: "codex", Purpose: "verifier", AgentName: "verifier", InputTokens: 800, OutputTokens: 200, TotalTokens: 1000, CostUSD: 0.015},
		{Timestamp: baseTime.Add(6 * time.Minute), WorkspaceID: "ws-main", Provider: "gemini-cli", Purpose: "k8s_debug", AgentName: "k8s-agent", InputTokens: 700, OutputTokens: 200, TotalTokens: 900, CostUSD: 0.01},
		{Timestamp: baseTime.Add(7 * time.Minute), WorkspaceID: "ws-main", Provider: "claude-code", Purpose: "round", AgentName: "pipeline:backend", LayerID: "backend", InputTokens: 600, OutputTokens: 200, TotalTokens: 800, CostUSD: 0.01},
		{Timestamp: baseTime.Add(8 * time.Minute), WorkspaceID: "ws-extra", Provider: "claude-code", Purpose: "release_notes", AgentName: "releaser", InputTokens: 500, OutputTokens: 200, TotalTokens: 700, CostUSD: 0.008},
		{Timestamp: baseTime.Add(9 * time.Minute), WorkspaceID: "ws-extra", Provider: "claude-code", Purpose: "handoff", AgentName: "master", InputTokens: 400, OutputTokens: 200, TotalTokens: 600, CostUSD: 0.007},
		{Timestamp: baseTime.Add(10 * time.Minute), WorkspaceID: "ws-extra", Provider: "claude-code", Purpose: "task", AgentName: "kanban-bot", InputTokens: 300, OutputTokens: 200, TotalTokens: 500, CostUSD: 0.006},
		{Timestamp: baseTime.Add(11 * time.Minute), WorkspaceID: "ws-legacy", Provider: "codex", InputTokens: 200, OutputTokens: 100, TotalTokens: 300, CostUSD: 0.004}, // legacy: no purpose, no agentName
		{Timestamp: baseTime.Add(12 * time.Minute), WorkspaceID: "ws-legacy", Provider: "codex", InputTokens: 100, OutputTokens: 100, TotalTokens: 200, CostUSD: 0.002}, // legacy
	}
	// Grand total tokens = 5000+3000+2000+1200+1000+900+800+700+600+500+300+200 = 16200
	for _, r := range records {
		tracker.Record(r)
	}

	byPurpose, byAgent, byWorkspace, topRuns := tracker.ComputeAttribution()

	// Verify byPurpose sorted descending by TotalTokens
	if len(byPurpose) != 10 {
		t.Fatalf("expected 10 purpose buckets, got %d: %+v", len(byPurpose), byPurpose)
	}
	if byPurpose[0].Purpose != "pipeline" || byPurpose[0].Label != "Multi-Repo Pipeline" || byPurpose[0].TotalTokens != 8000 || byPurpose[0].Runs != 2 {
		t.Fatalf("unexpected top purpose bucket: %+v", byPurpose[0])
	}
	if byPurpose[0].InputTokens != 5000 || byPurpose[0].OutputTokens != 2000 || byPurpose[0].CacheTokens != 1000 {
		t.Fatalf("unexpected pipeline token breakdown: %+v", byPurpose[0])
	}
	wantPipelineShare := round1(8000.0 / 16200.0 * 100.0) // 49.4%
	if byPurpose[0].SharePct != wantPipelineShare {
		t.Fatalf("expected pipeline share %.1f%%, got %.1f%%", wantPipelineShare, byPurpose[0].SharePct)
	}
	for i := 1; i < len(byPurpose); i++ {
		if byPurpose[i].TotalTokens > byPurpose[i-1].TotalTokens {
			t.Fatalf("byPurpose not sorted descending at index %d: %+v", i, byPurpose)
		}
	}
	// Legacy records should land in "other" / "Sonstiges" with 500 tokens
	var foundOther bool
	for _, p := range byPurpose {
		if p.Purpose == "other" {
			foundOther = true
			if p.Label != "Sonstiges" || p.TotalTokens != 500 || p.Runs != 2 {
				t.Fatalf("unexpected 'other' bucket: %+v", p)
			}
		}
	}
	if !foundOther {
		t.Fatal("expected 'other' bucket for legacy records")
	}

	// Verify byAgent sorted descending by TotalTokens
	// pipeline:backend = 5000 + 800 = 5800 (2 runs, layerId="backend")
	// master = 2000 + 1200 + 600 = 3800 (3 runs)
	// pipeline:frontend = 3000 (1 run, layerId="frontend")
	if len(byAgent) == 0 || byAgent[0].AgentName != "pipeline:backend" || byAgent[0].LayerID != "backend" || byAgent[0].TotalTokens != 5800 || byAgent[0].Runs != 2 {
		t.Fatalf("unexpected top agent: %+v", byAgent)
	}
	if byAgent[1].AgentName != "master" || byAgent[1].TotalTokens != 3800 || byAgent[1].Runs != 3 {
		t.Fatalf("unexpected second agent: %+v", byAgent[1])
	}
	if byAgent[2].AgentName != "pipeline:frontend" || byAgent[2].LayerID != "frontend" || byAgent[2].TotalTokens != 3000 {
		t.Fatalf("unexpected third agent: %+v", byAgent[2])
	}
	for i := 1; i < len(byAgent); i++ {
		if byAgent[i].TotalTokens > byAgent[i-1].TotalTokens {
			t.Fatalf("byAgent not sorted descending at index %d: %+v", i, byAgent)
		}
	}

	// Verify byWorkspace sorted descending by TotalTokens
	// ws-main = 5000+3000+900+800 = 9700
	// ws-ops = 2000+1200+1000 = 4200
	// ws-extra = 700+600+500 = 1800
	// ws-legacy = 300+200 = 500
	if len(byWorkspace) != 4 {
		t.Fatalf("expected 4 workspaces, got %d", len(byWorkspace))
	}
	if byWorkspace[0].WorkspaceID != "ws-main" || byWorkspace[0].TotalTokens != 9700 || byWorkspace[0].Runs != 4 {
		t.Fatalf("unexpected top workspace: %+v", byWorkspace[0])
	}
	if byWorkspace[1].WorkspaceID != "ws-ops" || byWorkspace[1].TotalTokens != 4200 {
		t.Fatalf("unexpected second workspace: %+v", byWorkspace[1])
	}
	if byWorkspace[2].WorkspaceID != "ws-extra" || byWorkspace[2].TotalTokens != 1800 {
		t.Fatalf("unexpected third workspace: %+v", byWorkspace[2])
	}
	if byWorkspace[3].WorkspaceID != "ws-legacy" || byWorkspace[3].TotalTokens != 500 {
		t.Fatalf("unexpected fourth workspace: %+v", byWorkspace[3])
	}

	// Verify topRuns capped at 10 and sorted descending by TotalTokens
	if len(topRuns) != 10 {
		t.Fatalf("expected topRuns to be capped at 10, got %d", len(topRuns))
	}
	if topRuns[0].TotalTokens != 5000 || topRuns[9].TotalTokens != 500 {
		t.Fatalf("unexpected topRuns bounds: first=%d last=%d", topRuns[0].TotalTokens, topRuns[9].TotalTokens)
	}
	for i := 1; i < len(topRuns); i++ {
		if topRuns[i].TotalTokens > topRuns[i-1].TotalTokens {
			t.Fatalf("topRuns not sorted descending at index %d", i)
		}
	}
}

func TestTokensSinceFiltering(t *testing.T) {
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	t0 := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	handoffAt := t0.Add(1 * time.Hour)

	// Before handoff (ws-1)
	tracker.Record(UsageRecord{Timestamp: t0, WorkspaceID: "ws-1", Provider: "claude-code", TotalTokens: 10_000, JobID: "job-old"})
	// Exactly at handoff (ws-1)
	tracker.Record(UsageRecord{Timestamp: handoffAt, WorkspaceID: "ws-1", Provider: "claude-code", TotalTokens: 2_500, JobID: "job-a"})
	// Second chunk of same job-a after handoff (ws-1) -> tokens add up, jobCount stays deduplicated
	tracker.Record(UsageRecord{Timestamp: handoffAt.Add(2 * time.Minute), WorkspaceID: "ws-1", Provider: "claude-code", TotalTokens: 1_500, JobID: "job-a"})
	// Distinct job without JobID after handoff (ws-1)
	tracker.Record(UsageRecord{Timestamp: handoffAt.Add(5 * time.Minute), WorkspaceID: "ws-1", Provider: "antigravity", TotalTokens: 4_000})
	// Different workspace after handoff (ws-2)
	tracker.Record(UsageRecord{Timestamp: handoffAt.Add(10 * time.Minute), WorkspaceID: "ws-2", Provider: "antigravity", TotalTokens: 7_000, JobID: "job-ws2"})

	tok, jobs := tracker.TokensSince("ws-1", handoffAt)
	if tok != 8_000 || jobs != 2 {
		t.Fatalf("TokensSince(ws-1, handoffAt) = (%d, %d), want (8000, 2)", tok, jobs)
	}

	// Strictly later cutoff excludes handoffAt record
	tok2, jobs2 := tracker.TokensSince("ws-1", handoffAt.Add(1*time.Minute))
	if tok2 != 5_500 || jobs2 != 2 {
		t.Fatalf("TokensSince(ws-1, handoffAt+1m) = (%d, %d), want (5500, 2)", tok2, jobs2)
	}

	// Other workspace
	tokWS2, jobsWS2 := tracker.TokensSince("ws-2", handoffAt)
	if tokWS2 != 7_000 || jobsWS2 != 1 {
		t.Fatalf("TokensSince(ws-2, handoffAt) = (%d, %d), want (7000, 1)", tokWS2, jobsWS2)
	}

	// Empty workspace + zero time returns all records
	tokAll, jobsAll := tracker.TokensSince("", time.Time{})
	if tokAll != 25_000 || jobsAll != 4 {
		t.Fatalf("TokensSince('', zero) = (%d, %d), want (25000, 4)", tokAll, jobsAll)
	}
}

func TestLegacyUsageJSONBackwardsCompatibility(t *testing.T) {
	dir := t.TempDir()
	legacyJSON := `[
  {
    "timestamp": "2026-11-30T12:00:00Z",
    "workspaceId": "ws-legacy",
    "provider": "claude-code",
    "model": "claude-sonnet-4-5",
    "inputTokens": 1000,
    "outputTokens": 250,
    "cacheReadTokens": 500,
    "cacheWriteTokens": 0,
    "totalTokens": 1750,
    "costUsd": 0.0069,
    "estimated": false,
    "source": "stream-json"
  }
]`
	if err := os.WriteFile(filepath.Join(dir, "usage.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("failed to seed legacy usage.json: %v", err)
	}

	tracker, err := NewTracker(dir)
	if err != nil {
		t.Fatalf("NewTracker failed to load legacy usage.json: %v", err)
	}

	byPurpose, byAgent, byWorkspace, topRuns := tracker.ComputeAttribution()
	if len(byPurpose) != 1 || byPurpose[0].Purpose != "other" || byPurpose[0].Label != "Sonstiges" || byPurpose[0].TotalTokens != 1750 {
		t.Fatalf("unexpected legacy byPurpose: %+v", byPurpose)
	}
	if len(byAgent) != 1 || byAgent[0].AgentName != "claude-code" || byAgent[0].TotalTokens != 1750 {
		t.Fatalf("unexpected legacy byAgent: %+v", byAgent)
	}
	if len(byWorkspace) != 1 || byWorkspace[0].WorkspaceID != "ws-legacy" || byWorkspace[0].SharePct != 100.0 {
		t.Fatalf("unexpected legacy byWorkspace: %+v", byWorkspace)
	}
	if len(topRuns) != 1 || topRuns[0].TotalTokens != 1750 {
		t.Fatalf("unexpected legacy topRuns: %+v", topRuns)
	}

	// Verify omitempty keeps unattributed UsageRecord JSON clean
	raw, err := json.Marshal(topRuns[0])
	if err != nil {
		t.Fatalf("marshal UsageRecord failed: %v", err)
	}
	for _, omitted := range []string{"purpose", "agentName", "layerId", "taskSummary", "jobId", "contextTokens"} {
		if strings.Contains(string(raw), `"`+omitted+`"`) {
			t.Errorf("expected %q to be omitted for legacy record, got JSON: %s", omitted, string(raw))
		}
	}
}

func TestAttributionConcurrencySafe(t *testing.T) {
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				tracker.Record(UsageRecord{
					WorkspaceID:  "ws-race",
					Provider:     "antigravity",
					Model:        "gemini-4-hydrogen",
					Purpose:      "pipeline",
					AgentName:    "pipeline:backend",
					LayerID:      "backend",
					InputTokens:  100,
					OutputTokens: 50,
				})
				tracker.ComputeAttribution()
				tracker.TokensSince("ws-race", time.Time{})
			}
		}(i)
	}
	wg.Wait()

	tok, jobs := tracker.TokensSince("ws-race", time.Time{})
	if tok != 80*150 || jobs != 80 {
		t.Fatalf("unexpected totals after concurrent writes: tok=%d jobs=%d", tok, jobs)
	}
}

func TestEstimateCostUSDForModel_CacheWriteTokens(t *testing.T) {
	// Claude Sonnet default inRate = $3.00 / 1M -> CacheWrite rate = 1.25 * $3.00 = $3.75 / 1M.
	cwOnly := EstimateCostUSDForModel("claude-code", "claude-sonnet-4-6", 0, 0, 0, 1_000_000)
	if math.Abs(cwOnly-3.75) > 0.0001 {
		t.Fatalf("expected 1M cacheWrite tokens for claude-sonnet to cost $3.75, got $%.5f", cwOnly)
	}

	// Verify 5-arg call matches 6-arg call with 0 cacheWrite and adds 1.25x input rate when > 0.
	baseNeon := EstimateCostUSDForModel("antigravity", "gemini-4-neon", 100_000, 20_000, 40_000)
	withCW := EstimateCostUSDForModel("antigravity", "gemini-4-neon", 100_000, 20_000, 40_000, 200_000)
	// gemini-4-neon inRate = 1.5 -> cacheWriteRate = 1.875 -> 200k * 1.875 / 1M = 0.375
	wantWithCW := math.Round((baseNeon+0.375)*100000) / 100000
	if math.Abs(withCW-wantWithCW) > 0.0001 {
		t.Fatalf("expected neon with 200k cacheWrite = %.5f, got %.5f (base=%.5f)", wantWithCW, withCW, baseNeon)
	}

	// Verify Tracker.Record bills CacheWriteTokens when CostUSD == 0.
	tracker, err := NewTracker(t.TempDir())
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	rec := tracker.Record(UsageRecord{
		WorkspaceID:      "ws-cw",
		Provider:         "claude-code",
		Model:            "claude-sonnet-4-6",
		CacheWriteTokens: 1_000_000,
	})
	if rec.TotalTokens != 1_000_000 {
		t.Fatalf("expected TotalTokens=1000000, got %d", rec.TotalTokens)
	}
	if math.Abs(rec.CostUSD-3.75) > 0.0001 {
		t.Fatalf("expected Tracker.Record to include CacheWriteTokens cost $3.75, got $%.5f", rec.CostUSD)
	}
}

func TestParseUsageLine_ClaudeAssistantSkipAndGeminiNestedStats(t *testing.T) {
	// Claude turn-level "assistant" line must be skipped by ParseUsageLine to prevent ~2x double-counting
	// when ClaudeCodeAdapter.Run defers turn usage in favor of the session-aggregate "result" event.
	claudeAssistant := `{"type":"assistant","message":{"model":"claude-sonnet-4-5","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":1200,"output_tokens":85,"cache_read_input_tokens":400}}}`
	if rec, ok := ParseUsageLine("ws-1", "claude-code", claudeAssistant); ok || rec != nil {
		t.Fatalf("expected ParseUsageLine to skip claude-code assistant turn line, got %+v", rec)
	}

	// Claude "result" line with cache_creation_input_tokens and no explicit cost still parses & bills cacheWrite.
	claudeResult := `{"type":"result","usage":{"input_tokens":0,"output_tokens":0,"cache_creation_input_tokens":1000000}}`
	recRes, ok := ParseUsageLine("ws-1", "claude-code", claudeResult)
	if !ok || recRes == nil {
		t.Fatalf("expected claude result line to parse")
	}
	if recRes.CacheWriteTokens != 1_000_000 || math.Abs(recRes.CostUSD-3.75) > 0.0001 {
		t.Fatalf("expected cacheWrite cost $3.75 on claude result, got %+v", recRes)
	}

	// Gemini CLI nested stats.models.<model>.tokens parses accurately without double-counting.
	geminiNested := `{"type":"result","stats":{"models":{"gemini-2.5-pro":{"tokens":{"prompt":3000,"candidates":600,"cached":200}},"gemini-2.5-flash":{"tokens":{"prompt":500,"candidates":100}}}}}`
	recGem, ok := ParseUsageLine("ws-1", "gemini-cli", geminiNested)
	if !ok || recGem == nil {
		t.Fatalf("expected gemini nested stats.models.<model>.tokens to parse")
	}
	if recGem.InputTokens != 3500 || recGem.OutputTokens != 700 || recGem.CacheReadTokens != 200 || recGem.Model != "gemini-2.5-pro" {
		t.Fatalf("unexpected gemini nested record: %+v", recGem)
	}
}

func TestNormalizePurposeAndLabels_NewPurposes(t *testing.T) {
	cases := []struct {
		raw       string
		wantKey   string
		wantLabel string
	}{
		{"subagent", "subagent", "Subagent"},
		{"sub-agent", "subagent", "Subagent"},
		{"delegated_subagent", "subagent", "Subagent"},
		{"orchestrator_plan", "orchestrator_plan", "Orchestrator-Planung"},
		{"orchestrator", "orchestrator_plan", "Orchestrator-Planung"},
		{"pipeline_verifier", "pipeline_verifier", "Pipeline-Verifier"},
		{"post-pipeline-verifier", "pipeline_verifier", "Pipeline-Verifier"},
		{"task", "task", "Kanban-Aufgabe"},
		{"scheduled", "scheduled", "Geplanter Job"},
		{"cron", "scheduled", "Geplanter Job"},
		{"scheduled-job", "scheduled", "Geplanter Job"},
	}

	for _, tc := range cases {
		gotKey := NormalizePurpose(tc.raw)
		if gotKey != tc.wantKey {
			t.Errorf("NormalizePurpose(%q) = %q, want %q", tc.raw, gotKey, tc.wantKey)
		}
		if gotKey == "other" {
			t.Errorf("purpose %q unexpectedly collapsed into 'other'", tc.raw)
		}
		gotLabel := PurposeLabel(tc.raw)
		if gotLabel != tc.wantLabel {
			t.Errorf("PurposeLabel(%q) = %q, want %q", tc.raw, gotLabel, tc.wantLabel)
		}
	}
}

func TestBudgetGuardian_HardStopAt100AndCheckMidRunBudget(t *testing.T) {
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

	// 1. Provider with AutoPauseAt95=false and explicit DailyTokenLimit=1000 (HardStopAt100 defaults to true).
	if err := store.SetBudget("antigravity", config.BudgetLimit{
		DailyTokenLimit:  1000,
		WeeklyTokenLimit: 10000,
		DailyCostUSD:     10,
		WeeklyCostUSD:    50,
		AutoPauseAt95:    false,
	}); err != nil {
		t.Fatalf("SetBudget antigravity: %v", err)
	}

	// At 96% -> warning only, AllowRun and CheckMidRunBudget both allow!
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "antigravity", TotalTokens: 960, CostUSD: 0.01})
	if ok, st, _ := guardian.AllowRun("antigravity"); !ok || !st.Warning || st.Paused || st.HardStopped {
		t.Fatalf("expected 96%% with AutoPauseAt95=false to allow run (warning only), got ok=%v st=%+v", ok, st)
	}
	if ok, st := guardian.CheckMidRunBudget("antigravity"); !ok || st.HardStopped {
		t.Fatalf("expected CheckMidRunBudget to allow at 96%%, got ok=%v st=%+v", ok, st)
	}

	// Push to 100% -> HardStopAt100 enforces hard block in BOTH AllowRun and CheckMidRunBudget!
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "antigravity", TotalTokens: 40, CostUSD: 0.01})
	if ok, st, _ := guardian.AllowRun("antigravity"); ok || !st.HardStopped || !st.Paused {
		t.Fatalf("expected hard block at 100%% in AllowRun, got ok=%v st=%+v", ok, st)
	}
	if ok, st := guardian.CheckMidRunBudget("antigravity"); ok || !st.HardStopped {
		t.Fatalf("expected hard block at 100%% in CheckMidRunBudget, got ok=%v st=%+v", ok, st)
	}

	// Disabling HardStopAt100 when AutoPauseAt95=false allows runs even above 100%.
	guardian.SetHardStopAt100(false)
	if ok, st, _ := guardian.AllowRun("antigravity"); !ok || st.HardStopped || st.Paused {
		t.Fatalf("expected AllowRun=true when both AutoPauseAt95 and HardStopAt100 are disabled, got ok=%v st=%+v", ok, st)
	}
	if ok, st := guardian.CheckMidRunBudget("antigravity"); !ok || st.HardStopped {
		t.Fatalf("expected CheckMidRunBudget=true when both AutoPauseAt95 and HardStopAt100 are disabled, got ok=%v st=%+v", ok, st)
	}

	// 2. Provider with AutoPauseAt95=true blocks AllowRun at 96% and blocks CheckMidRunBudget at >=100%
	// even if Guardian.HardStopAt100 is false.
	if err := store.SetBudget("claude-code", config.BudgetLimit{
		DailyTokenLimit:  1000,
		WeeklyTokenLimit: 10000,
		AutoPauseAt95:    true,
	}); err != nil {
		t.Fatalf("SetBudget claude-code: %v", err)
	}
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "claude-code", TotalTokens: 960, CostUSD: 0.01})
	if ok, st, _ := guardian.AllowRun("claude-code"); ok || !st.Paused || st.HardStopped {
		t.Fatalf("expected AllowRun blocked (auto-pause) at 96%%, got ok=%v st=%+v", ok, st)
	}
	if ok, st := guardian.CheckMidRunBudget("claude-code"); !ok || st.HardStopped {
		t.Fatalf("expected CheckMidRunBudget to allow in-flight wrap-up at 96%% (<100%%), got ok=%v st=%+v", ok, st)
	}
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "claude-code", TotalTokens: 50, CostUSD: 0.01})
	if ok, st := guardian.CheckMidRunBudget("claude-code"); ok || !st.HardStopped {
		t.Fatalf("expected CheckMidRunBudget hard stop at 101%% with AutoPauseAt95=true, got ok=%v st=%+v", ok, st)
	}

	// 3. Zero (unlimited) limits never hard-block.
	guardian.SetHardStopAt100(true)
	if err := store.SetBudget("custom", config.BudgetLimit{AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget custom: %v", err)
	}
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "custom", TotalTokens: 9_000_000, CostUSD: 500})
	if ok, st, _ := guardian.AllowRun("custom"); !ok || st.Paused || st.HardStopped {
		t.Fatalf("expected unlimited (0) budget never to block, got ok=%v st=%+v", ok, st)
	}
}

func TestGuardianWorkspaceSummary(t *testing.T) {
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

	now := time.Now().UTC()
	// Today in ws-1
	tracker.Record(UsageRecord{Timestamp: now, WorkspaceID: "ws-1", Provider: "claude-code", InputTokens: 1000, OutputTokens: 500, TotalTokens: 1500, CostUSD: 0.25})
	// 3 days ago in ws-1 (in weekly window, not today)
	tracker.Record(UsageRecord{Timestamp: now.AddDate(0, 0, -3), WorkspaceID: "ws-1", Provider: "codex", InputTokens: 2000, OutputTokens: 500, TotalTokens: 2500, CostUSD: 0.50})
	// 14 days ago in ws-1 (all-time only)
	tracker.Record(UsageRecord{Timestamp: now.AddDate(0, 0, -14), WorkspaceID: "ws-1", Provider: "claude-code", InputTokens: 4000, OutputTokens: 1000, TotalTokens: 5000, CostUSD: 1.00})
	// Today in ws-2 (must NOT leak into ws-1 summary)
	tracker.Record(UsageRecord{Timestamp: now, WorkspaceID: "ws-2", Provider: "claude-code", InputTokens: 9000, OutputTokens: 1000, TotalTokens: 10000, CostUSD: 5.00})

	ws1 := guardian.WorkspaceSummary("ws-1")
	if ws1.WorkspaceID != "ws-1" || ws1.Runs != 3 {
		t.Fatalf("unexpected ws-1 header: %+v", ws1)
	}
	if ws1.TodayTokens != 1500 || ws1.TodayCostUSD != 0.25 {
		t.Fatalf("unexpected ws-1 today totals: %+v", ws1)
	}
	if ws1.WeeklyTokens != 4000 || ws1.WeeklyCostUSD != 0.75 {
		t.Fatalf("unexpected ws-1 weekly totals: %+v", ws1)
	}
	if ws1.TotalTokens != 9000 || ws1.TotalCostUSD != 1.75 {
		t.Fatalf("unexpected ws-1 all-time totals: %+v", ws1)
	}
	if len(ws1.ByProvider) != 2 || ws1.ByProvider["claude-code"].TotalTokens != 6500 || ws1.ByProvider["codex"].TotalTokens != 2500 {
		t.Fatalf("unexpected ws-1 ByProvider breakdown: %+v", ws1.ByProvider)
	}
}

func TestTrackerSkipsEmptyRecordAndMetricsCollectorSafe(t *testing.T) {
	dir := t.TempDir()
	tracker, err := NewTracker(dir)
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	// Recording an empty zero-token/zero-cost turn must not add noise or mark dirty.
	tracker.Record(UsageRecord{WorkspaceID: "ws-empty", Provider: "claude-code"})
	_, _, _, _, byProv, recent := tracker.Aggregate(time.Now().UTC())
	if len(byProv) != 0 || len(recent) != 0 {
		t.Fatalf("expected empty zero-token record to be ignored, got byProv=%+v recent=%+v", byProv, recent)
	}
	if err := tracker.Flush(); err != nil {
		t.Fatalf("Flush on clean tracker failed: %v", err)
	}

	// Verify MetricsCollector collects cleanly without errors or negative values.
	mc := NewMetricsCollector()
	snap := mc.Collect(nil, 2)
	if snap.NumCPU <= 0 || snap.GoRoutines <= 0 || snap.QueueLength != 2 || snap.ActiveRuns == nil {
		t.Fatalf("unexpected MetricsCollector snapshot: %+v", snap)
	}
	if snap.CPUPercent < 0 || snap.CPUPercent > 100 || snap.HostMemPercent < 0 {
		t.Fatalf("out-of-range host metrics: %+v", snap)
	}
}

func TestBudgetExcludesCacheReadsFromTokenLimit(t *testing.T) {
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

	if err := store.SetBudget("antigravity", config.BudgetLimit{
		DailyTokenLimit:  2_000_000,
		WeeklyTokenLimit: 10_000_000,
		DailyCostUSD:     25,
		WeeklyCostUSD:    120,
		AutoPauseAt95:    true,
	}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}

	// Simulate a multi-turn agent run with 7.3M prompt cache reads, 300k input, 60k output, $3.40 cost.
	tracker.Record(UsageRecord{
		WorkspaceID:     "ws-1",
		Provider:        "antigravity",
		InputTokens:     300_000,
		OutputTokens:    60_000,
		CacheReadTokens: 7_300_000,
		TotalTokens:     7_660_000,
		CostUSD:         3.40,
	})

	ok, st, _ := guardian.AllowRun("antigravity")
	if !ok || st.Paused || st.HardStopped || st.Warning {
		t.Fatalf("expected cache-heavy run to stay well within budget, got ok=%v st=%+v", ok, st)
	}
	if st.DailyTokens != 360_000 {
		t.Fatalf("expected daily billable tokens 360000, got %d", st.DailyTokens)
	}
	if st.DailyCacheTokens != 7_300_000 {
		t.Fatalf("expected daily cache tokens 7300000, got %d", st.DailyCacheTokens)
	}
	if st.DailyTokenPercent != 18.0 {
		t.Fatalf("expected dailyTokenPercent 18.0, got %.1f", st.DailyTokenPercent)
	}
	if st.DailyCostPercent != 13.6 {
		t.Fatalf("expected dailyCostPercent 13.6, got %.1f", st.DailyCostPercent)
	}
}

func TestBudgetGuardian_AdmissionEstimate(t *testing.T) {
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

	// No limit at all: the per-run estimate must never pause the provider, however many runs start.
	if err := store.SetBudget("codex", config.BudgetLimit{AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget codex: %v", err)
	}
	for i := 0; i < 200; i++ {
		if ok, st, _ := guardian.AllowRun("codex"); !ok {
			t.Fatalf("start %d refused without any budget limit: %+v", i, st)
		}
	}

	// 90% used with auto-pause at 95%: five starts fit (90..94%), the sixth is refused with a reason.
	if err := store.SetBudget("antigravity", config.BudgetLimit{DailyCostUSD: 100, AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget antigravity: %v", err)
	}
	tracker.Record(UsageRecord{WorkspaceID: "ws-1", Provider: "antigravity", CostUSD: 90})
	for i := 0; i < 5; i++ {
		if ok, st, _ := guardian.AllowRun("antigravity"); !ok {
			t.Fatalf("start %d refused below the pause threshold: %+v", i, st)
		}
	}
	if ok, st, _ := guardian.AllowRun("antigravity"); ok || !strings.Contains(st.Reason, "antigravity") {
		t.Fatalf("expected the sixth start to be refused with a reason, got ok=%v st=%+v", ok, st)
	}
	// Probing with Check does not count as an admission.
	if st := guardian.Check("antigravity"); st.Paused {
		t.Fatalf("Check must report real usage only, got %+v", st)
	}
}
