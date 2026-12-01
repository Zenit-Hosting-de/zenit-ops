package telemetry

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

// UsageRecord stores a single token & cost measurement.
type UsageRecord struct {
	Timestamp        time.Time `json:"timestamp"`
	WorkspaceID      string    `json:"workspaceId"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model,omitempty"`
	Purpose          string    `json:"purpose,omitempty"`       // chat, pipeline, round, verifier, ci_debug, k8s_debug, release_notes, handoff, task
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
	DailyCostUSD    float64 `json:"dailyCostUsd"`
	WeeklyTokens    int64   `json:"weeklyTokens"`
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

// Tracker persists usage records in ~/.zenit-ops/usage.json and computes summaries.
type Tracker struct {
	mu        sync.RWMutex
	usagePath string
	records   []UsageRecord
}

// NewTracker loads or initializes the usage store inside dataDir.
func NewTracker(dataDir string) (*Tracker, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	t := &Tracker{
		usagePath: filepath.Join(dataDir, "usage.json"),
		records:   []UsageRecord{},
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
	t.records = recs
	return nil
}

func (t *Tracker) saveLocked() error {
	raw, err := json.MarshalIndent(t.records, "", "  ")
	if err != nil {
		return err
	}
	tmp := t.usagePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, t.usagePath)
}

// Record persists a usage record and returns the normalized copy.
func (t *Tracker) Record(rec UsageRecord) UsageRecord {
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	if rec.Purpose != "" {
		rec.Purpose = NormalizePurpose(rec.Purpose)
	}
	if rec.TotalTokens == 0 {
		rec.TotalTokens = rec.InputTokens + rec.OutputTokens + rec.CacheReadTokens + rec.CacheWriteTokens
	}
	if rec.CostUSD == 0 && rec.TotalTokens > 0 {
		rec.CostUSD = EstimateCostUSDForModel(rec.Provider, rec.Model, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens)
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.records = append(t.records, rec)
	// Keep up to 5000 most recent entries to bound file size
	if len(t.records) > 5000 {
		t.records = t.records[len(t.records)-5000:]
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
	rec.CostUSD = EstimateCostUSDForModel(rec.Provider, rec.Model, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens)
	return rec
}

// EstimateCostUSD calculates approximate USD cost using blended per-1M-token rates.
func EstimateCostUSD(provider string, input, output, cacheRead int64) float64 {
	return EstimateCostUSDForModel(provider, "", input, output, cacheRead)
}

// EstimateCostUSDForModel calculates approximate USD cost using model-aware per-1M-token rates.
// gemini-4-hydrogen is priced at ~4x lower cost/quota than gemini-4-neon.
func EstimateCostUSDForModel(provider, model string, input, output, cacheRead int64) float64 {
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

	cost := (float64(input)*inRate + float64(output)*outRate + float64(cacheRead)*cacheRate) / 1_000_000.0
	return math.Round(cost*100000) / 100000
}

var (
	textTokenRe = regexp.MustCompile(`(?i)(?:tokens?|usage)[^0-9]*([0-9,]+)\s*(?:in|input|prompt)[^0-9]+([0-9,]+)\s*(?:out|output|completion)`)
	textCostRe  = regexp.MustCompile(`(?i)(?:cost|total)[^$0-9]*\$([0-9]+(?:\.[0-9]+)?)`)
)

// ParseUsageLine extracts token and cost metrics from JSON streams (Claude stream-json,
// Codex/Gemini usage blocks) or plain-text usage summaries.
func ParseUsageLine(workspaceID, provider, line string) (*UsageRecord, bool) {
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
	var inTok, outTok, cacheRead, cacheWrite int64
	var cost float64
	var model string
	found := false

	inspect := func(m map[string]any) {
		if m == nil {
			return
		}
		for _, k := range []string{"input_tokens", "prompt_tokens", "promptTokenCount", "input"} {
			if v := toInt64(m[k]); v > 0 {
				inTok = v
				found = true
				break
			}
		}
		for _, k := range []string{"output_tokens", "completion_tokens", "candidatesTokenCount", "output"} {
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
	for _, key := range []string{"usage", "usageMetadata", "stats", "message"} {
		if sub, ok := obj[key].(map[string]any); ok {
			inspect(sub)
			if nested, ok := sub["usage"].(map[string]any); ok {
				inspect(nested)
			}
			if nested, ok := sub["tokens"].(map[string]any); ok {
				inspect(nested)
			}
		}
	}

	if !found {
		return nil
	}
	if cost == 0 {
		cost = EstimateCostUSDForModel(provider, model, inTok, outTok, cacheRead)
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

	for _, r := range t.records {
		agg := byProv[r.Provider]
		agg.Provider = r.Provider
		agg.TotalTokens += r.TotalTokens
		agg.TotalCostUSD += r.CostUSD
		if r.Estimated {
			agg.EstimatedCount++
		} else {
			agg.ExactCount++
		}

		ts := r.Timestamp.UTC()
		if !ts.Before(startOfWeek) {
			agg.WeeklyTokens += r.TotalTokens
			agg.WeeklyCostUSD += r.CostUSD
			weekTok += r.TotalTokens
			weekCost += r.CostUSD
		}
		if !ts.Before(startOfDay) {
			agg.DailyTokens += r.TotalTokens
			agg.DailyInput += r.InputTokens
			agg.DailyOutput += r.OutputTokens
			agg.DailyCache += r.CacheReadTokens + r.CacheWriteTokens
			agg.DailyCostUSD += r.CostUSD
			todayTok += r.TotalTokens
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
