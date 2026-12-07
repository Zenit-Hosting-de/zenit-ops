package telemetry

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

const (
	maxUsageRecords = 25000
	// Bounds for one record's claimed usage: far above any real run, low enough that
	// summing every stored record can never overflow int64 or reach +Inf.
	maxRecordTokens  int64 = 1 << 40
	maxRecordCostUSD       = 1e6
)

func clampTokens(v int64) int64 {
	return min(max(v, 0), maxRecordTokens)
}

// sanitizeUsage clamps hostile or corrupt CLI-reported values (negative, overflowed,
// NaN/Inf) so they can neither lower budget totals nor break JSON persistence.
func sanitizeUsage(rec *UsageRecord) {
	rec.InputTokens = clampTokens(rec.InputTokens)
	rec.OutputTokens = clampTokens(rec.OutputTokens)
	rec.CacheReadTokens = clampTokens(rec.CacheReadTokens)
	rec.CacheWriteTokens = clampTokens(rec.CacheWriteTokens)
	rec.ContextTokens = clampTokens(rec.ContextTokens)
	rec.TotalTokens = clampTokens(rec.TotalTokens)
	switch {
	case math.IsNaN(rec.CostUSD) || rec.CostUSD < 0:
		rec.CostUSD = 0
	case rec.CostUSD > maxRecordCostUSD:
		rec.CostUSD = maxRecordCostUSD
	}
}

// UsageRecord stores a single token & cost measurement.
type UsageRecord struct {
	Timestamp        time.Time `json:"timestamp"`
	WorkspaceID      string    `json:"workspaceId"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model,omitempty"`
	Purpose          string    `json:"purpose,omitempty"`       // chat, pipeline, round, verifier, ci_debug, k8s_debug, release_notes, handoff, task, subagent, orchestrator_plan, pipeline_verifier, scheduled
	AgentName        string    `json:"agentName,omitempty"`     // master, pipeline:backend, agent:frontend, etc.
	LayerID          string    `json:"layerId,omitempty"`       // backend, frontend, zenit-ui, daemon, etc.
	TaskSummary      string    `json:"taskSummary,omitempty"`   // short human-readable label (max ~100 chars)
	JobID            string    `json:"jobId,omitempty"`         // job or pipeline run ID
	ContextTokens    int64     `json:"contextTokens,omitempty"` // estimated injected context tokens (policy+memory+graph+handoff)
	InputTokens      int64     `json:"inputTokens"`
	OutputTokens     int64     `json:"outputTokens"`
	CacheReadTokens  int64     `json:"cacheReadTokens"`
	CacheWriteTokens int64     `json:"cacheWriteTokens"`
	TotalTokens      int64     `json:"totalTokens"`
	CostUSD          float64   `json:"costUsd"`
	Estimated        bool      `json:"estimated"`
	Source           string    `json:"source"`
}

// UsageMeta carries optional attribution metadata applied to UsageRecord instances.
type UsageMeta struct {
	Model         string
	Purpose       string
	AgentName     string
	LayerID       string
	TaskSummary   string
	JobID         string
	ContextTokens int64
}

// ProviderAggregate summarizes usage for a provider over a time window.
type ProviderAggregate struct {
	Provider        string  `json:"provider"`
	DailyTokens     int64   `json:"dailyTokens"`
	DailyInput      int64   `json:"dailyInput"`
	DailyOutput     int64   `json:"dailyOutput"`
	DailyCache      int64   `json:"dailyCache"`
	DailyCacheRead  int64   `json:"dailyCacheRead,omitempty"`
	DailyCostUSD    float64 `json:"dailyCostUsd"`
	WeeklyTokens    int64   `json:"weeklyTokens"`
	WeeklyCache     int64   `json:"weeklyCache,omitempty"`
	WeeklyCacheRead int64   `json:"weeklyCacheRead,omitempty"`
	WeeklyCostUSD   float64 `json:"weeklyCostUsd"`
	TotalTokens     int64   `json:"totalTokens"`
	TotalCostUSD    float64 `json:"totalCostUsd"`
	EstimatedCount  int     `json:"estimatedCount"`
	ExactCount      int     `json:"exactCount"`
}

// UsageSummary is returned to the UI for top-bar & telemetry dashboard.
type UsageSummary struct {
	TodayTokens   int64                        `json:"todayTokens"`
	TodayCostUSD  float64                      `json:"todayCostUsd"`
	WeeklyTokens  int64                        `json:"weeklyTokens"`
	WeeklyCostUSD float64                      `json:"weeklyCostUsd"`
	ByProvider    map[string]ProviderAggregate `json:"byProvider"`
	ByPurpose     []PurposeUsage               `json:"byPurpose,omitempty"`
	ByAgent       []AgentUsage                 `json:"byAgent,omitempty"`
	ByWorkspace   []WorkspaceUsage             `json:"byWorkspace,omitempty"`
	TopRuns       []UsageRecord                `json:"topRuns,omitempty"`
	RecentRecords []UsageRecord                `json:"recentRecords"`
	Budgets       map[string]BudgetStatus      `json:"budgets"`
}

// dailyRollup preserves per-day/per-provider totals for records evicted past maxUsageRecords
// so weekly/all-time budget rollups never undercount under heavy multi-agent usage.
type dailyRollup struct {
	Day            string  `json:"day"` // YYYY-MM-DD (UTC)
	Provider       string  `json:"provider"`
	InputTokens    int64   `json:"inputTokens"`
	OutputTokens   int64   `json:"outputTokens"`
	CacheTokens    int64   `json:"cacheTokens"`
	TotalTokens    int64   `json:"totalTokens"`
	CostUSD        float64 `json:"costUsd"`
	EstimatedCount int     `json:"estimatedCount"`
	ExactCount     int     `json:"exactCount"`
}

// Tracker persists usage records in ~/.zenit-ops/usage.json and computes summaries.
type Tracker struct {
	mu           sync.RWMutex
	usagePath    string
	rollupPath   string
	records      []UsageRecord
	rollups      map[string]dailyRollup
	dirty        bool
	rollupsDirty bool
}

// NewTracker loads or initializes the usage store inside dataDir.
func NewTracker(dataDir string) (*Tracker, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	t := &Tracker{
		usagePath:  filepath.Join(dataDir, "usage.json"),
		rollupPath: filepath.Join(dataDir, "usage_rollups.json"),
		records:    []UsageRecord{},
		rollups:    make(map[string]dailyRollup),
	}
	if err := t.load(); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *Tracker) load() error {
	raw, err := os.ReadFile(t.usagePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.dirty = true
			return t.saveLocked()
		}
		return err
	}
	var recs []UsageRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		return err
	}
	if recs == nil {
		recs = []UsageRecord{}
	}
	// Records persisted before sanitizing existed may still carry overflowed negatives.
	for i := range recs {
		sanitizeUsage(&recs[i])
	}
	t.records = recs

	// Optionally load persisted evicted daily rollups if present.
	if rRaw, rErr := os.ReadFile(t.rollupPath); rErr == nil {
		var list []dailyRollup
		if json.Unmarshal(rRaw, &list) == nil {
			for _, ru := range list {
				if ru.Day == "" || ru.Provider == "" {
					continue
				}
				t.rollups[ru.Day+"|"+ru.Provider] = ru
			}
		}
	}
	return nil
}

func (t *Tracker) saveLocked() error {
	if !t.dirty && !t.rollupsDirty {
		return nil
	}
	if t.dirty {
		var (
			raw []byte
			err error
		)
		if len(t.records) > 500 {
			raw, err = json.Marshal(t.records)
		} else {
			raw, err = json.MarshalIndent(t.records, "", "  ")
		}
		if err != nil {
			return err
		}
		if err := config.WriteFileAtomic(t.usagePath, raw, 0o600); err != nil {
			return err
		}
		t.dirty = false
	}
	if t.rollupsDirty {
		list := make([]dailyRollup, 0, len(t.rollups))
		for _, ru := range t.rollups {
			list = append(list, ru)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Day != list[j].Day {
				return list[i].Day < list[j].Day
			}
			return list[i].Provider < list[j].Provider
		})
		raw, err := json.Marshal(list)
		if err != nil {
			return err
		}
		if err := config.WriteFileAtomic(t.rollupPath, raw, 0o600); err != nil {
			return err
		}
		t.rollupsDirty = false
	}
	return nil
}

// Flush persists any pending dirty tracker state to disk.
func (t *Tracker) Flush() error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.saveLocked()
}

func (t *Tracker) addToRollupLocked(rec UsageRecord) {
	day := rec.Timestamp.UTC().Format("2006-01-02")
	key := day + "|" + rec.Provider
	ru := t.rollups[key]
	ru.Day = day
	ru.Provider = rec.Provider
	ru.InputTokens += rec.InputTokens
	ru.OutputTokens += rec.OutputTokens
	ru.CacheTokens += rec.CacheReadTokens + rec.CacheWriteTokens
	ru.TotalTokens += effectiveTotalTokens(rec)
	ru.CostUSD += rec.CostUSD
	if rec.Estimated {
		ru.EstimatedCount++
	} else {
		ru.ExactCount++
	}
	t.rollups[key] = ru
	t.rollupsDirty = true
}

// Record persists a usage record and returns the normalized copy.
func (t *Tracker) Record(rec UsageRecord) UsageRecord {
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	if rec.Purpose != "" {
		rec.Purpose = NormalizePurpose(rec.Purpose)
	}
	sanitizeUsage(&rec)
	if rec.TotalTokens == 0 {
		rec.TotalTokens = rec.InputTokens + rec.OutputTokens + rec.CacheReadTokens + rec.CacheWriteTokens
	}
	if rec.CostUSD == 0 && rec.TotalTokens > 0 {
		rec.CostUSD = EstimateCostUSDForModel(rec.Provider, rec.Model, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens, rec.CacheWriteTokens)
	}
	// Avoid mutating state or rewriting usage.json for empty zero-token/zero-cost turns.
	if rec.TotalTokens == 0 && rec.CostUSD == 0 {
		return rec
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.records = append(t.records, rec)
	t.dirty = true
	// Keep up to maxUsageRecords (25,000) detailed entries and roll up any evicted older
	// entries into daily buckets so weekly/all-time budgets never undercount.
	if len(t.records) > maxUsageRecords {
		evictCount := len(t.records) - maxUsageRecords
		for i := 0; i < evictCount; i++ {
			t.addToRollupLocked(t.records[i])
		}
		t.records = append([]UsageRecord(nil), t.records[evictCount:]...)
	}
	_ = t.saveLocked()
	return rec
}

// ApplyMeta enriches a UsageRecord with optional attribution metadata.
// It sets Model only if rec.Model is empty, normalizes Purpose, and collapses/truncates
// TaskSummary to at most 100 runes of clean single-line text.
func ApplyMeta(rec *UsageRecord, meta UsageMeta) {
	if rec == nil {
		return
	}
	if strings.TrimSpace(rec.Model) == "" && strings.TrimSpace(meta.Model) != "" {
		rec.Model = strings.TrimSpace(meta.Model)
	}
	if strings.TrimSpace(meta.Purpose) != "" {
		rec.Purpose = NormalizePurpose(meta.Purpose)
	}
	if s := strings.TrimSpace(meta.AgentName); s != "" {
		rec.AgentName = s
	}
	if s := strings.TrimSpace(meta.LayerID); s != "" {
		rec.LayerID = s
	}
	if s := strings.TrimSpace(meta.JobID); s != "" {
		rec.JobID = s
	}
	if meta.ContextTokens > 0 {
		rec.ContextTokens = meta.ContextTokens
	}
	if summary := sanitizeTaskSummary(meta.TaskSummary, 100); summary != "" {
		rec.TaskSummary = summary
	}
}

func sanitizeTaskSummary(raw string, maxRunes int) string {
	singleLine := strings.Join(strings.Fields(raw), " ")
	if singleLine == "" || maxRunes <= 0 {
		return singleLine
	}
	runes := []rune(singleLine)
	if len(runes) <= maxRunes {
		return singleLine
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// RecordFromHint converts a structured providers.UsageHint into a UsageRecord.
func (t *Tracker) RecordFromHint(workspaceID, provider string, hint *providers.UsageHint) UsageRecord {
	rec := UsageRecord{
		Timestamp:        time.Now().UTC(),
		WorkspaceID:      workspaceID,
		Provider:         provider,
		Model:            hint.Model,
		InputTokens:      hint.InputTokens,
		OutputTokens:     hint.OutputTokens,
		CacheReadTokens:  hint.CacheReadTokens,
		CacheWriteTokens: hint.CacheWriteTokens,
		CostUSD:          hint.CostUSD,
		Estimated:        false,
		Source:           hint.Source,
	}
	if rec.Source == "" {
		rec.Source = "stream-json"
	}
	return t.Record(rec)
}

// RecordFromHintWithMeta converts a structured providers.UsageHint into a UsageRecord
// enriched with attribution metadata and persists it.
func (t *Tracker) RecordFromHintWithMeta(workspaceID, provider string, hint *providers.UsageHint, meta UsageMeta) UsageRecord {
	rec := UsageRecord{
		Timestamp:   time.Now().UTC(),
		WorkspaceID: workspaceID,
		Provider:    provider,
		Estimated:   false,
		Source:      "stream-json",
	}
	if hint != nil {
		rec.Model = hint.Model
		rec.InputTokens = hint.InputTokens
		rec.OutputTokens = hint.OutputTokens
		rec.CacheReadTokens = hint.CacheReadTokens
		rec.CacheWriteTokens = hint.CacheWriteTokens
		rec.CostUSD = hint.CostUSD
		if hint.Source != "" {
			rec.Source = hint.Source
		}
	}
	ApplyMeta(&rec, meta)
	return t.Record(rec)
}

// EstimateFallback creates a clearly marked character-based fallback usage record
// (~4 chars per token) when a CLI provider does not emit raw token counts.
func EstimateFallback(workspaceID, provider, inputText, outputText string) UsageRecord {
	inTokens := int64(math.Ceil(float64(len(inputText)) / 4.0))
	outTokens := int64(math.Ceil(float64(len(outputText)) / 4.0))
	if inTokens == 0 && len(inputText) > 0 {
		inTokens = 1
	}
	if outTokens == 0 && len(outputText) > 0 {
		outTokens = 1
	}
	return UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  workspaceID,
		Provider:     provider,
		InputTokens:  inTokens,
		OutputTokens: outTokens,
		TotalTokens:  inTokens + outTokens,
		CostUSD:      EstimateCostUSD(provider, inTokens, outTokens, 0),
		Estimated:    true,
		Source:       "char-fallback",
	}
}

// EstimateFallbackWithMeta creates a character-based fallback usage record enriched
// with attribution metadata and model-aware cost estimation.
func EstimateFallbackWithMeta(workspaceID, provider, inputText, outputText string, meta UsageMeta) UsageRecord {
	rec := EstimateFallback(workspaceID, provider, inputText, outputText)
	ApplyMeta(&rec, meta)
	rec.CostUSD = EstimateCostUSDForModel(rec.Provider, rec.Model, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens, rec.CacheWriteTokens)
	return rec
}

// EstimateCostUSD calculates approximate USD cost using blended per-1M-token rates.
func EstimateCostUSD(provider string, input, output, cacheRead int64) float64 {
	return EstimateCostUSDForModel(provider, "", input, output, cacheRead)
}

// EstimateCostUSDForModel calculates approximate USD cost using model-aware per-1M-token rates.
// gemini-4-hydrogen is priced at ~4x lower cost/quota than gemini-4-neon.
// Optional cacheWrite token counts are billed at the standard 1.25x input token rate.
func EstimateCostUSDForModel(provider, model string, input, output, cacheRead int64, cacheWrite ...int64) float64 {
	var inRate, outRate, cacheRate float64 // USD per 1M tokens
	m := strings.ToLower(strings.TrimSpace(model))

	switch {
	case strings.Contains(m, "hydrogen"):
		// gemini-4-hydrogen: 0.25x of gemini-4-neon baseline (1.5 / 6.0 / 0.35)
		inRate, outRate, cacheRate = 0.375, 1.5, 0.0875
	case (strings.Contains(m, "neon") && strings.Contains(m, "xhigh")) || strings.Contains(m, "carbon"):
		// gemini-4-neon-xhigh / carbon: 1.5x of gemini-4-neon baseline
		inRate, outRate, cacheRate = 2.25, 9.0, 0.525
	case strings.Contains(m, "neon"):
		// gemini-4-neon: 1.0x Antigravity baseline
		inRate, outRate, cacheRate = 1.5, 6.0, 0.35
	case strings.Contains(m, "haiku"):
		inRate, outRate, cacheRate = 0.80, 4.0, 0.08
	case strings.Contains(m, "opus"):
		inRate, outRate, cacheRate = 15.0, 75.0, 1.50
	case strings.Contains(m, "flash"):
		inRate, outRate, cacheRate = 0.30, 1.20, 0.075
	case strings.Contains(m, "mini"):
		inRate, outRate, cacheRate = 0.40, 1.60, 0.10
	default:
		switch provider {
		case "claude-code":
			inRate, outRate, cacheRate = 3.0, 15.0, 0.30
		case "codex":
			inRate, outRate, cacheRate = 2.5, 10.0, 0.625
		case "gemini-cli":
			inRate, outRate, cacheRate = 1.25, 5.0, 0.31
		case "antigravity":
			inRate, outRate, cacheRate = 1.5, 6.0, 0.35
		default:
			inRate, outRate, cacheRate = 2.0, 8.0, 0.40
		}
	}

	var totalCacheWrite int64
	for _, cw := range cacheWrite {
		if cw > 0 {
			totalCacheWrite += cw
		}
	}
	cacheWriteRate := inRate * 1.25

	cost := (float64(input)*inRate + float64(output)*outRate + float64(cacheRead)*cacheRate + float64(totalCacheWrite)*cacheWriteRate) / 1_000_000.0
	return math.Round(cost*100000) / 100000
}

var (
	textTokenRe = regexp.MustCompile(`(?i)(?:tokens?|usage)[^0-9]*([0-9,]+)\s*(?:in|input|prompt)[^0-9]+([0-9,]+)\s*(?:out|output|completion)`)
	textCostRe  = regexp.MustCompile(`(?i)(?:cost|total)[^$0-9]*\$([0-9]+(?:\.[0-9]+)?)`)
)

// ParseUsageLine extracts token and cost metrics from JSON streams (Claude stream-json,
// Codex/Gemini usage blocks) or plain-text usage summaries.
func ParseUsageLine(workspaceID, provider, line string) (*UsageRecord, bool) {
	rec, ok := parseUsageLine(workspaceID, provider, line)
	if ok {
		sanitizeUsage(rec)
		rec.TotalTokens = rec.InputTokens + rec.OutputTokens + rec.CacheReadTokens + rec.CacheWriteTokens
	}
	return rec, ok
}

func parseUsageLine(workspaceID, provider, line string) (*UsageRecord, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, false
	}

	// 1. Try JSON parsing (Claude stream-json, Codex JSONL, Gemini stats)
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
			if rec := parseUsageJSON(workspaceID, provider, obj); rec != nil {
				return rec, true
			}
		}
	}

	// 2. Try plain-text token pattern
	if m := textTokenRe.FindStringSubmatch(trimmed); len(m) == 3 {
		inTok, _ := strconv.ParseInt(strings.ReplaceAll(m[1], ",", ""), 10, 64)
		outTok, _ := strconv.ParseInt(strings.ReplaceAll(m[2], ",", ""), 10, 64)
		if inTok > 0 || outTok > 0 {
			var cost float64
			if cm := textCostRe.FindStringSubmatch(trimmed); len(cm) == 2 {
				cost, _ = strconv.ParseFloat(cm[1], 64)
			}
			if cost == 0 {
				cost = EstimateCostUSD(provider, inTok, outTok, 0)
			}
			return &UsageRecord{
				Timestamp:    time.Now().UTC(),
				WorkspaceID:  workspaceID,
				Provider:     provider,
				InputTokens:  inTok,
				OutputTokens: outTok,
				TotalTokens:  inTok + outTok,
				CostUSD:      cost,
				Estimated:    false,
				Source:       "text-usage",
			}, true
		}
	}

	return nil, false
}

func parseUsageJSON(workspaceID, provider string, obj map[string]any) *UsageRecord {
	// Claude Code stream-json emits per-turn usage inside {"type":"assistant","message":{"usage":...}}
	// AND a cumulative session aggregate inside {"type":"result","usage":...,"total_cost_usd":...}.
	// Skipping turn-level "assistant" lines here avoids ~2x double-counting when callers fall back
	// to ParseUsageLine on assistant lines whose UsageHint was intentionally deferred by ClaudeCodeAdapter.Run.
	if provider == "claude-code" {
		if msgType, _ := obj["type"].(string); msgType == "assistant" {
			return nil
		}
	}

	var inTok, outTok, cacheRead, cacheWrite int64
	var cost float64
	var model string
	found := false

	inspect := func(m map[string]any) {
		if m == nil {
			return
		}
		for _, k := range []string{"input_tokens", "prompt_tokens", "promptTokenCount", "input", "prompt"} {
			if v := toInt64(m[k]); v > 0 {
				inTok = v
				found = true
				break
			}
		}
		for _, k := range []string{"output_tokens", "completion_tokens", "candidatesTokenCount", "output", "candidates"} {
			if v := toInt64(m[k]); v > 0 {
				outTok = v
				found = true
				break
			}
		}
		for _, k := range []string{"cache_read_input_tokens", "cached_input_tokens", "cachedContentTokenCount", "cached"} {
			if v := toInt64(m[k]); v > 0 {
				cacheRead = v
				found = true
				break
			}
		}
		if v := toInt64(m["cache_creation_input_tokens"]); v > 0 {
			cacheWrite = v
			found = true
		}
		for _, k := range []string{"total_cost_usd", "cost_usd", "costUsd"} {
			if c := toFloat64(m[k]); c > 0 {
				cost = c
				found = true
				break
			}
		}
		if s, ok := m["model"].(string); ok && s != "" && model == "" {
			model = s
		}
	}

	inspect(obj)
	var statsObj map[string]any
	for _, key := range []string{"usage", "usageMetadata", "stats", "message"} {
		if sub, ok := obj[key].(map[string]any); ok {
			if key == "stats" {
				statsObj = sub
			}
			inspect(sub)
			if nested, ok := sub["usage"].(map[string]any); ok {
				inspect(nested)
			}
			if nested, ok := sub["tokens"].(map[string]any); ok {
				inspect(nested)
			}
		}
	}

	// Parse Gemini CLI nested stats.models.<model>.tokens without double-counting top-level totals.
	if statsObj != nil {
		if modelsMap, ok := statsObj["models"].(map[string]any); ok && len(modelsMap) > 0 {
			modelNames := make([]string, 0, len(modelsMap))
			for k := range modelsMap {
				modelNames = append(modelNames, k)
			}
			sort.Strings(modelNames)

			var sumIn, sumOut, sumCacheRead, sumCacheWrite int64
			var primaryModel string
			var primaryTokens int64
			foundNested := false

			for _, modelName := range modelNames {
				entry, ok := modelsMap[modelName].(map[string]any)
				if !ok {
					continue
				}
				tokMap, ok := entry["tokens"].(map[string]any)
				if !ok {
					tokMap = entry
				}
				var mIn, mOut, mCacheRead, mCacheWrite int64
				for _, k := range []string{"input_tokens", "prompt_tokens", "promptTokenCount", "input", "prompt"} {
					if v := toInt64(tokMap[k]); v > 0 {
						mIn = v
						break
					}
				}
				for _, k := range []string{"output_tokens", "completion_tokens", "candidatesTokenCount", "output", "candidates"} {
					if v := toInt64(tokMap[k]); v > 0 {
						mOut = v
						break
					}
				}
				for _, k := range []string{"cache_read_input_tokens", "cached_input_tokens", "cachedContentTokenCount", "cached"} {
					if v := toInt64(tokMap[k]); v > 0 {
						mCacheRead = v
						break
					}
				}
				if v := toInt64(tokMap["cache_creation_input_tokens"]); v > 0 {
					mCacheWrite = v
				}
				mTotal := mIn + mOut + mCacheRead + mCacheWrite
				if mTotal > 0 {
					foundNested = true
					sumIn += mIn
					sumOut += mOut
					sumCacheRead += mCacheRead
					sumCacheWrite += mCacheWrite
					if mTotal > primaryTokens {
						primaryTokens = mTotal
						primaryModel = modelName
					}
				}
			}

			if foundNested {
				found = true
				if inTok == 0 && sumIn > 0 {
					inTok = sumIn
				}
				if outTok == 0 && sumOut > 0 {
					outTok = sumOut
				}
				if cacheRead == 0 && sumCacheRead > 0 {
					cacheRead = sumCacheRead
				}
				if cacheWrite == 0 && sumCacheWrite > 0 {
					cacheWrite = sumCacheWrite
				}
				if model == "" && primaryModel != "" {
					model = primaryModel
				}
			}
		}
	}

	if !found {
		return nil
	}
	if cost == 0 {
		cost = EstimateCostUSDForModel(provider, model, inTok, outTok, cacheRead, cacheWrite)
	}
	return &UsageRecord{
		Timestamp:        time.Now().UTC(),
		WorkspaceID:      workspaceID,
		Provider:         provider,
		Model:            model,
		InputTokens:      inTok,
		OutputTokens:     outTok,
		CacheReadTokens:  cacheRead,
		CacheWriteTokens: cacheWrite,
		TotalTokens:      inTok + outTok + cacheRead + cacheWrite,
		CostUSD:          cost,
		Estimated:        false,
		Source:           "stream-json",
	}
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

func toFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	default:
		return 0
	}
}

// Aggregate computes today, 7-day, and all-time usage per provider.
func (t *Tracker) Aggregate(now time.Time) (int64, float64, int64, float64, map[string]ProviderAggregate, []UsageRecord) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	startOfDay := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	startOfWeek := startOfDay.AddDate(0, 0, -6)

	byProv := make(map[string]ProviderAggregate)
	var todayTok, weekTok int64
	var todayCost, weekCost float64

	// Include any evicted daily rollups so weekly/all-time budgets never undercount.
	for _, ru := range t.rollups {
		agg := byProv[ru.Provider]
		agg.Provider = ru.Provider
		agg.TotalTokens += ru.TotalTokens
		agg.TotalCostUSD += ru.CostUSD
		agg.EstimatedCount += ru.EstimatedCount
		agg.ExactCount += ru.ExactCount

		if dayTS, err := time.Parse("2006-01-02", ru.Day); err == nil {
			if !dayTS.Before(startOfWeek) {
				agg.WeeklyTokens += ru.TotalTokens
				agg.WeeklyCache += ru.CacheTokens
				agg.WeeklyCacheRead += ru.CacheTokens
				agg.WeeklyCostUSD += ru.CostUSD
				weekTok += ru.TotalTokens
				weekCost += ru.CostUSD
			}
			if !dayTS.Before(startOfDay) {
				agg.DailyTokens += ru.TotalTokens
				agg.DailyInput += ru.InputTokens
				agg.DailyOutput += ru.OutputTokens
				agg.DailyCache += ru.CacheTokens
				agg.DailyCacheRead += ru.CacheTokens
				agg.DailyCostUSD += ru.CostUSD
				todayTok += ru.TotalTokens
				todayCost += ru.CostUSD
			}
		}
		byProv[ru.Provider] = agg
	}

	for _, r := range t.records {
		agg := byProv[r.Provider]
		agg.Provider = r.Provider
		tok := effectiveTotalTokens(r)
		agg.TotalTokens += tok
		agg.TotalCostUSD += r.CostUSD
		if r.Estimated {
			agg.EstimatedCount++
		} else {
			agg.ExactCount++
		}

		ts := r.Timestamp.UTC()
		if !ts.Before(startOfWeek) {
			agg.WeeklyTokens += tok
			agg.WeeklyCache += r.CacheReadTokens + r.CacheWriteTokens
			agg.WeeklyCacheRead += r.CacheReadTokens
			agg.WeeklyCostUSD += r.CostUSD
			weekTok += tok
			weekCost += r.CostUSD
		}
		if !ts.Before(startOfDay) {
			agg.DailyTokens += tok
			agg.DailyInput += r.InputTokens
			agg.DailyOutput += r.OutputTokens
			agg.DailyCache += r.CacheReadTokens + r.CacheWriteTokens
			agg.DailyCacheRead += r.CacheReadTokens
			agg.DailyCostUSD += r.CostUSD
			todayTok += tok
			todayCost += r.CostUSD
		}
		byProv[r.Provider] = agg
	}

	recentCount := 50
	if len(t.records) < recentCount {
		recentCount = len(t.records)
	}
	recent := make([]UsageRecord, recentCount)
	for i := 0; i < recentCount; i++ {
		recent[i] = t.records[len(t.records)-1-i]
	}

	return todayTok, roundUSD(todayCost), weekTok, roundUSD(weekCost), byProv, recent
}

// TokensSince returns total tokens and distinct job count accumulated for workspaceID
// on or after since (all workspaces if workspaceID is empty; all time if since is zero).
func (t *Tracker) TokensSince(workspaceID string, since time.Time) (tokens int64, jobCount int) {
	if t == nil {
		return 0, 0
	}
	t.mu.RLock()
	defer t.mu.RUnlock()

	wsFilter := strings.TrimSpace(workspaceID)
	hasSince := !since.IsZero()
	sinceUTC := since.UTC()
	seenJobs := make(map[string]struct{})

	for _, r := range t.records {
		if wsFilter != "" && r.WorkspaceID != wsFilter {
			continue
		}
		if hasSince && r.Timestamp.UTC().Before(sinceUTC) {
			continue
		}
		tokens += effectiveTotalTokens(r)
		if r.JobID != "" {
			if _, ok := seenJobs[r.JobID]; !ok {
				seenJobs[r.JobID] = struct{}{}
				jobCount++
			}
		} else {
			jobCount++
		}
	}
	return tokens, jobCount
}

func roundUSD(v float64) float64 {
	return math.Round(v*10000) / 10000
}
