package runner

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

type dxUsageMockProvider struct {
	id         string
	delay      time.Duration
	emitUsage  *providers.UsageHint
	lastPrompt string
}

func (m *dxUsageMockProvider) ID() string     { return m.id }
func (m *dxUsageMockProvider) Name() string   { return "DXUsageMock" }
func (m *dxUsageMockProvider) Binary() string { return "dx-mock" }
func (m *dxUsageMockProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: m.id, Name: "DXUsageMock", Found: true}
}
func (m *dxUsageMockProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (m *dxUsageMockProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (m *dxUsageMockProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	m.lastPrompt = req.Prompt
	if m.delay > 0 {
		select {
		case <-time.After(m.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	onLine(providers.ParsedLine{
		EventType: bus.EventChat,
		Message:   "DX mock execution completed.",
		Usage:     m.emitUsage,
	})
	return nil
}

func TestEnqueuePreservesRawPromptContextAndMetricsAcrossReload(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	mockProv := &dxUsageMockProvider{
		id:    "dx-mock",
		delay: 15 * time.Millisecond,
		emitUsage: &providers.UsageHint{
			InputTokens:  1200,
			OutputTokens: 350,
			CostUSD:      0.0425,
			Source:       "stream-json",
		},
	}
	r.registry.Register(mockProv)

	ws, err := store.AddWorkspace("DXRepo", wsDir, "Core", "dx-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Long user prompt (> 1200 runes so legacy Prompt is truncated in history,
	// while RawPrompt stays completely intact up to 8000 runes).
	userPrompt := "Bitte analysiere die Architektur und refaktoriere den Auth-Flow.\n" +
		strings.Repeat("Detailanforderung mit Umlauten äöüß. ", 80) +
		"END_OF_REAL_USER_PROMPT"
	if runeCount := len([]rune(userPrompt)); runeCount <= maxStoredPromptRunes || runeCount >= maxStoredRawPromptRunes {
		t.Fatalf("test prompt rune length %d must be between %d and %d", runeCount, maxStoredPromptRunes, maxStoredRawPromptRunes)
	}

	inCtx := ContextOptions{
		IncludePolicies: boolPtr(true),
		IncludeMemory:   boolPtr(false),
		IncludeGraph:    boolPtr(false),
		IncludeSSH:      boolPtr(true),
	}

	queued, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		Provider: "dx-mock",
		Model:    "claude-sonnet-4-6",
		Effort:   "high",
		Mode:     "chat",
		Prompt:   userPrompt,
		Context:  inCtx,
	})
	if err != nil {
		t.Fatalf("EnqueueWithOptions: %v", err)
	}

	// Mutating caller's bool pointers after enqueue must not affect captured job.Context.
	*inCtx.IncludePolicies = false
	*inCtx.IncludeMemory = true

	if queued.RawPrompt != userPrompt {
		t.Fatalf("expected queued.RawPrompt to equal original user prompt")
	}
	if queued.Prompt == userPrompt || !strings.Contains(queued.Prompt, userPrompt) {
		t.Fatalf("expected queued.Prompt to include policy prefix + user prompt")
	}
	if queued.Context.IncludePolicies == nil || !*queued.Context.IncludePolicies ||
		queued.Context.IncludeMemory == nil || *queued.Context.IncludeMemory ||
		queued.Context.IncludeGraph == nil || *queued.Context.IncludeGraph ||
		queued.Context.IncludeSSH == nil || !*queued.Context.IncludeSSH {
		t.Fatalf("unexpected captured job.Context: %+v", queued.Context)
	}

	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	finished, found, waitErr := r.WaitJob(waitCtx, queued.ID)
	if waitErr != nil || !found {
		t.Fatalf("WaitJob failed: found=%v err=%v", found, waitErr)
	}
	if finished.Status != JobCompleted {
		t.Fatalf("expected COMPLETED, got %s (err=%q)", finished.Status, finished.Error)
	}
	if finished.TotalTokens != 1550 {
		t.Fatalf("expected TotalTokens=1550, got %d", finished.TotalTokens)
	}
	if finished.CostUSD < 0.0424 || finished.CostUSD > 0.0426 {
		t.Fatalf("expected CostUSD≈0.0425, got %f", finished.CostUSD)
	}
	if finished.DurationSec <= 0 {
		t.Fatalf("expected positive DurationSec, got %f", finished.DurationSec)
	}

	// Verify JSON serialization includes expected field names.
	rawJSON, err := json.Marshal(finished)
	if err != nil {
		t.Fatalf("json.Marshal(Job): %v", err)
	}
	jsonText := string(rawJSON)
	for _, wantKey := range []string{`"rawPrompt"`, `"context"`, `"totalTokens"`, `"costUsd"`, `"durationSec"`} {
		if !strings.Contains(jsonText, wantKey) {
			t.Fatalf("expected JSON key %s in %s", wantKey, jsonText)
		}
	}

	// Verify persistence & reload across a brand-new Runner (simulating daemon restart).
	r2, _, _, _ := newTestRunnerDeps(t, dataDir)
	reloaded, ok := r2.GetHistoryJob(ws.ID, queued.ID)
	if !ok {
		t.Fatalf("expected GetHistoryJob to find %s after reload", queued.ID)
	}
	if reloaded.RawPrompt != userPrompt {
		t.Fatalf("expected reloaded.RawPrompt to remain untruncated (len=%d, got=%d)", len(userPrompt), len(reloaded.RawPrompt))
	}
	if !strings.HasSuffix(reloaded.RawPrompt, "END_OF_REAL_USER_PROMPT") {
		t.Fatalf("expected reloaded.RawPrompt tail marker to survive persistence")
	}
	if len([]rune(reloaded.Prompt)) > maxStoredPromptRunes {
		t.Fatalf("expected legacy Prompt truncation <= %d runes, got %d", maxStoredPromptRunes, len([]rune(reloaded.Prompt)))
	}
	if reloaded.TotalTokens != 1550 {
		t.Fatalf("expected reloaded TotalTokens=1550, got %d", reloaded.TotalTokens)
	}
	if reloaded.CostUSD < 0.0424 || reloaded.CostUSD > 0.0426 {
		t.Fatalf("expected reloaded CostUSD≈0.0425, got %f", reloaded.CostUSD)
	}
	if reloaded.DurationSec <= 0 {
		t.Fatalf("expected reloaded DurationSec > 0, got %f", reloaded.DurationSec)
	}
	if reloaded.Context.IncludePolicies == nil || !*reloaded.Context.IncludePolicies ||
		reloaded.Context.IncludeMemory == nil || *reloaded.Context.IncludeMemory ||
		reloaded.Context.IncludeGraph == nil || *reloaded.Context.IncludeGraph ||
		reloaded.Context.IncludeSSH == nil || !*reloaded.Context.IncludeSSH {
		t.Fatalf("expected reloaded ContextOptions preserved, got %+v", reloaded.Context)
	}

	// Wrong workspace or invalid workspace ID must not leak the job.
	if _, ok := r2.GetHistoryJob("ws-other", queued.ID); ok {
		t.Fatal("expected GetHistoryJob to reject mismatched workspaceID")
	}
	if _, ok := r2.GetHistoryJob("../etc", queued.ID); ok {
		t.Fatal("expected GetHistoryJob to reject unsafe workspaceID")
	}
}

func TestRawPromptCapAt8000RunesInHistory(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	exact8000 := strings.Repeat("ü", maxStoredRawPromptRunes)
	over8000 := strings.Repeat("ä", maxStoredRawPromptRunes+500) + "OVERFLOW_TAIL"

	r.RecordJobHistory(Job{
		ID:          "job-exact-8k",
		WorkspaceID: "ws-raw",
		Prompt:      exact8000,
		RawPrompt:   exact8000,
		Status:      JobCompleted,
		StartedAt:   time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
		FinishedAt:  time.Date(2026, 12, 2, 12, 0, 4, 500_000_000, time.UTC),
	})
	r.RecordJobHistory(Job{
		ID:          "job-over-8k",
		WorkspaceID: "ws-raw",
		Prompt:      over8000,
		RawPrompt:   over8000,
		Status:      JobCompleted,
	})

	r2, _, _, _ := newTestRunnerDeps(t, dataDir)

	jExact, ok := r2.GetHistoryJob("ws-raw", "job-exact-8k")
	if !ok {
		t.Fatal("expected job-exact-8k in reloaded history")
	}
	if jExact.RawPrompt != exact8000 {
		t.Fatalf("expected 8000-rune RawPrompt to survive untruncated (got %d runes)", len([]rune(jExact.RawPrompt)))
	}
	if len([]rune(jExact.Prompt)) > maxStoredPromptRunes {
		t.Fatalf("expected Prompt truncated to <= %d runes, got %d", maxStoredPromptRunes, len([]rune(jExact.Prompt)))
	}
	if jExact.DurationSec != 4.5 {
		t.Fatalf("expected computed DurationSec=4.5, got %v", jExact.DurationSec)
	}

	jOver, ok := r2.GetHistoryJob("ws-raw", "job-over-8k")
	if !ok {
		t.Fatal("expected job-over-8k in reloaded history")
	}
	if len([]rune(jOver.RawPrompt)) > maxStoredRawPromptRunes {
		t.Fatalf("expected oversized RawPrompt capped at <= %d runes, got %d", maxStoredRawPromptRunes, len([]rune(jOver.RawPrompt)))
	}
	if strings.Contains(jOver.RawPrompt, "OVERFLOW_TAIL") {
		t.Fatal("expected oversized RawPrompt tail to be trimmed")
	}
	if !strings.HasSuffix(jOver.RawPrompt, promptTruncatedSuffix) {
		t.Fatalf("expected truncated RawPrompt suffix %q", promptTruncatedSuffix)
	}
}
