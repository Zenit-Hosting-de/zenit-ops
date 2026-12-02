package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestModelContextWindow(t *testing.T) {
	cases := []struct {
		model string
		want  int64
	}{
		{"gemini-4-neon", 250000},
		{"gemini-4-neon-preview", 250000},
		{"gemini-4-hydrogen", 250000},
		{"gemini-4-hydrogen-fast", 250000},
		{"gemini-4-carbon", 250000},
		{"gemini-4-pro", 250000},
		{"gemini-3-pro", 250000},
		{"gemini-3.1-flash", 250000},
		{"gemini-2.5-pro", 250000},
		{"gemini-2.5-flash", 250000},
		{"gemini-cli", 250000},
		{"google/gemini-2.5-pro", 250000},
		{"google/gemini-3-pro", 250000},
		{"claude-sonnet-4-6", 180000},
		{"claude-opus-4-6", 180000},
		{"Claude-Sonnet-4-6", 180000},
		{"claude-4", 180000},
		{"anthropic/claude-4-opus", 180000},
		{"gpt-5", 160000},
		{"gpt-5-codex", 160000},
		{"gpt-4.1", 160000},
		{"gpt-4.1-mini", 160000},
		{"o4-mini", 160000},
		{"o3", 160000},
		{"o3-mini", 160000},
		{"openai/o1", 160000},
		{"o1-pro", 160000},
		{"gpt-4o", 100000},
		{"gpt-4-turbo", 100000},
		{"gpt-4", 100000},
		{"custom", 150000},
		{"custom-local", 150000},
		{"unknown-local-model", 150000},
		{"", 150000},
	}

	for _, tc := range cases {
		if got := ModelContextWindow(tc.model); got != tc.want {
			t.Errorf("ModelContextWindow(%q) = %d, want %d", tc.model, got, tc.want)
		}
		if got := MaxContextWindowForModel(tc.model); got != tc.want {
			t.Errorf("MaxContextWindowForModel(%q) = %d, want %d", tc.model, got, tc.want)
		}
	}
}

func TestEvaluatePressure(t *testing.T) {
	last := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		model         string
		tokens        int64
		jobs          int
		lastHandoff   *time.Time
		wantWindow    int64
		wantPercent   float64
		wantLevel     string
		wantRecommend bool
	}{
		{
			name:          "gemini healthy",
			model:         "gemini-4-neon",
			tokens:        100000,
			jobs:          3,
			lastHandoff:   &last,
			wantWindow:    250000,
			wantPercent:   40.0,
			wantLevel:     LevelHealthy,
			wantRecommend: false,
		},
		{
			name:          "claude warning below recommend threshold",
			model:         "claude-sonnet-4-6",
			tokens:        126000, // 70.0%
			jobs:          5,
			wantWindow:    180000,
			wantPercent:   70.0,
			wantLevel:     LevelWarning,
			wantRecommend: false,
		},
		{
			name:          "claude warning at recommend threshold",
			model:         "claude-sonnet-4-6",
			tokens:        135000, // 75.0%
			jobs:          7,
			wantWindow:    180000,
			wantPercent:   75.0,
			wantLevel:     LevelWarning,
			wantRecommend: true,
		},
		{
			name:          "gemini critical",
			model:         "gemini-4-neon",
			tokens:        210000, // 84.0%
			jobs:          11,
			wantWindow:    250000,
			wantPercent:   84.0,
			wantLevel:     LevelCritical,
			wantRecommend: true,
		},
		{
			name:          "default model capped at 100%",
			model:         "custom-model",
			tokens:        300000,
			jobs:          14,
			wantWindow:    150000,
			wantPercent:   100.0,
			wantLevel:     LevelCritical,
			wantRecommend: true,
		},
		{
			name:          "negative tokens clamped",
			model:         "",
			tokens:        -500,
			jobs:          -2,
			wantWindow:    150000,
			wantPercent:   0.0,
			wantLevel:     LevelHealthy,
			wantRecommend: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluatePressure("ws-alpha", tc.model, tc.tokens, tc.jobs, tc.lastHandoff)
			if got.WorkspaceID != "ws-alpha" {
				t.Fatalf("WorkspaceID = %q, want ws-alpha", got.WorkspaceID)
			}
			if got.ContextWindow != tc.wantWindow {
				t.Errorf("ContextWindow = %d, want %d", got.ContextWindow, tc.wantWindow)
			}
			if got.PercentUsed != tc.wantPercent {
				t.Errorf("PercentUsed = %.1f, want %.1f", got.PercentUsed, tc.wantPercent)
			}
			if got.Level != tc.wantLevel {
				t.Errorf("Level = %q, want %q", got.Level, tc.wantLevel)
			}
			if got.RecommendHandoff != tc.wantRecommend {
				t.Errorf("RecommendHandoff = %v, want %v", got.RecommendHandoff, tc.wantRecommend)
			}
			if strings.TrimSpace(got.Message) == "" {
				t.Errorf("Message must not be empty")
			}
			if tc.tokens < 0 && got.EstimatedTokens != 0 {
				t.Errorf("EstimatedTokens = %d, want 0", got.EstimatedTokens)
			}
			if tc.jobs < 0 && got.RecentJobCount != 0 {
				t.Errorf("RecentJobCount = %d, want 0", got.RecentJobCount)
			}
			if tc.lastHandoff != nil {
				if got.LastHandoffAt == nil || !got.LastHandoffAt.Equal(*tc.lastHandoff) {
					t.Errorf("LastHandoffAt = %v, want %v", got.LastHandoffAt, tc.lastHandoff)
				}
			} else if got.LastHandoffAt != nil {
				t.Errorf("LastHandoffAt = %v, want nil", got.LastHandoffAt)
			}
		})
	}

	// Verify exact JSON keys match frontend/src/app/core/models.ts.
	p := EvaluatePressure("ws-json", "claude-sonnet-4-6", 144000, 6, nil)
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal ContextPressure: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal ContextPressure map: %v", err)
	}
	for _, key := range []string{
		"workspaceId", "model", "contextWindow", "estimatedTokens",
		"percentUsed", "level", "recommendHandoff", "message", "recentJobCount",
	} {
		if _, ok := m[key]; !ok {
			t.Errorf("missing expected JSON key %q in %s", key, string(raw))
		}
	}
	if _, exists := m["lastHandoffAt"]; exists {
		t.Errorf("expected lastHandoffAt to be omitted when nil")
	}
}

func TestStoreCRUDPersistenceAndRepoSync(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Empty workspace returns empty non-nil slice and Latest(_, false).
	list, err := store.List("ws-1")
	if err != nil {
		t.Fatalf("List empty: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("expected non-nil empty list, got %#v", list)
	}
	if _, ok := store.Latest("ws-1"); ok {
		t.Fatalf("expected Latest to return false on empty workspace")
	}

	// Create first handoff with repo sync enabled.
	rec1, err := store.Create(CreateInput{
		WorkspaceID:       "ws-1",
		WorkspaceName:     "Zenit Ops",
		RepoPath:          repoDir,
		LayerID:           "backend",
		Title:             "Auth-Refactor & API-Migration",
		Trigger:           "", // should default to "manual"
		Branch:            "feat/auth-refactor",
		Summary:           "JWT-Middleware auf RS256 umgestellt und Refresh-Rotation implementiert.",
		ChangedFiles:      []string{"internal/auth/jwt.go", "internal/auth/refresh.go", "internal/auth/jwt.go"},
		RecentEvents:      []string{"go test ./internal/auth/... erfolgreich", "Migration 004 angelegt"},
		OpenTasks:         []string{"Rate-Limiting für /api/auth/refresh ergänzen"},
		KeyDecisions:      []string{"Access-Token 15m TTL + rotierende Refresh-Tokens"},
		GraphHighlights:   []string{"internal/auth/middleware.go (14 eingehende Referenzen)"},
		NextSteps:         []string{"Rate-Limiter einbauen", "Staging E2E-Tests ausführen"},
		PreviousTokens:    195000,
		SyncToRepoHandoff: true,
	})
	if err != nil {
		t.Fatalf("Create rec1: %v", err)
	}

	if !strings.HasPrefix(rec1.ID, "ho-") || len(rec1.ID) < 10 {
		t.Errorf("unexpected handoff ID format: %q", rec1.ID)
	}
	if rec1.Trigger != TriggerManual {
		t.Errorf("Trigger = %q, want %q", rec1.Trigger, TriggerManual)
	}
	if len(rec1.ChangedFiles) != 2 {
		t.Errorf("ChangedFiles should be deduplicated, got %v", rec1.ChangedFiles)
	}

	// Check Markdown structure & German headings.
	for _, wantSection := range []string{
		"# Session-Handoff: Auth-Refactor & API-Migration",
		"## Stand & Zusammenfassung",
		"## Geänderte Dateien",
		"## Architektur-Entscheidungen & Memory",
		"## Code-Graph Hotspots",
		"## Offene Aufgaben",
		"## Nächste Schritte",
	} {
		if !strings.Contains(rec1.Markdown, wantSection) {
			t.Errorf("Markdown missing section %q:\n%s", wantSection, rec1.Markdown)
		}
	}

	// Check TokenEstimate and SavedTokensEstimate.
	wantEst := int64((len(rec1.Markdown) + 3) / 4)
	if rec1.TokenEstimate != wantEst || rec1.TokenEstimate <= 0 {
		t.Errorf("TokenEstimate = %d, want %d", rec1.TokenEstimate, wantEst)
	}
	wantSaved := int64(195000) - rec1.TokenEstimate
	if rec1.SavedTokensEstimate != wantSaved {
		t.Errorf("SavedTokensEstimate = %d, want %d", rec1.SavedTokensEstimate, wantSaved)
	}

	// Verify .agent/HANDOFF.md written cleanly without creating unrelated files.
	repoHandoffPath := filepath.Join(repoDir, ".agent", "HANDOFF.md")
	repoBytes, err := os.ReadFile(repoHandoffPath)
	if err != nil {
		t.Fatalf("expected .agent/HANDOFF.md to be written: %v", err)
	}
	if string(repoBytes) != rec1.Markdown {
		t.Errorf(".agent/HANDOFF.md content differs from rec1.Markdown")
	}

	// Verify file permissions of persisted store JSON (0o600).
	storeFile := filepath.Join(dataDir, "handoffs", "ws-1.json")
	info, err := os.Stat(storeFile)
	if err != nil {
		t.Fatalf("stat store file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("store file perms = %o, want 0600", perm)
	}

	// Create second handoff slightly later with smaller PreviousTokens (SavedTokensEstimate should clamp to 0).
	time.Sleep(5 * time.Millisecond)
	rec2, err := store.Create(CreateInput{
		WorkspaceID:       "ws-1",
		Title:             "Context-Guard Checkpoint",
		Trigger:           TriggerContextThreshold,
		Summary:           "Kontext-Schwelle erreicht, Zwischenstand gesichert.",
		PreviousTokens:    10, // smaller than TokenEstimate -> SavedTokensEstimate == 0
		SyncToRepoHandoff: false,
	})
	if err != nil {
		t.Fatalf("Create rec2: %v", err)
	}
	if rec2.Trigger != TriggerContextThreshold {
		t.Errorf("rec2.Trigger = %q, want %q", rec2.Trigger, TriggerContextThreshold)
	}
	if rec2.SavedTokensEstimate != 0 {
		t.Errorf("rec2.SavedTokensEstimate = %d, want 0 when PreviousTokens < TokenEstimate", rec2.SavedTokensEstimate)
	}

	// Verify List is sorted newest-first and Latest returns rec2.
	list, err = store.List("ws-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].ID != rec2.ID || list[1].ID != rec1.ID {
		t.Fatalf("List order unexpected: got %v, want [%s, %s]", []string{list[0].ID, list[1].ID}, rec2.ID, rec1.ID)
	}
	latest, ok := store.Latest("ws-1")
	if !ok || latest.ID != rec2.ID {
		t.Fatalf("Latest = (%q, %v), want %q", latest.ID, ok, rec2.ID)
	}
	got1, ok := store.Get("ws-1", rec1.ID)
	if !ok || got1.ID != rec1.ID || got1.Title != rec1.Title {
		t.Fatalf("Get(rec1) = (%+v, %v), want %q", got1, ok, rec1.ID)
	}

	// Reload store from disk and verify full persistence & non-nil slices.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore reload: %v", err)
	}
	reloadedList, err := reloaded.List("ws-1")
	if err != nil {
		t.Fatalf("reloaded.List: %v", err)
	}
	if len(reloadedList) != 2 || reloadedList[0].ID != rec2.ID || reloadedList[1].ID != rec1.ID {
		t.Fatalf("reloaded list mismatch: %+v", reloadedList)
	}
	if reloadedList[0].ChangedFiles == nil || reloadedList[0].OpenTasks == nil ||
		reloadedList[0].KeyDecisions == nil || reloadedList[0].GraphHighlights == nil ||
		reloadedList[0].NextSteps == nil {
		t.Errorf("reloaded empty slices must be non-nil for JSON contract")
	}

	// Delete rec2 and verify Latest falls back to rec1 and persists across reload.
	if err := reloaded.Delete("ws-1", rec2.ID); err != nil {
		t.Fatalf("Delete rec2: %v", err)
	}
	if _, ok := reloaded.Get("ws-1", rec2.ID); ok {
		t.Errorf("expected rec2 to be deleted")
	}
	if err := reloaded.Delete("ws-1", "ho-nonexistent"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete nonexistent err = %v, want ErrNotFound", err)
	}

	reloaded2, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore reload2: %v", err)
	}
	latestAfterDel, ok := reloaded2.Latest("ws-1")
	if !ok || latestAfterDel.ID != rec1.ID {
		t.Fatalf("Latest after delete = (%q, %v), want %q", latestAfterDel.ID, ok, rec1.ID)
	}
}

func TestBuildResumePrompt(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	rec := HandoffRecord{
		ID:              "ho-deadbeef1234",
		WorkspaceID:     "ws-ops",
		LayerID:         "frontend",
		Title:           "Context-Guard UI",
		Trigger:         TriggerPipelineCheckpoint,
		Branch:          "feat/context-guard",
		Summary:         "Context-Banner und Handoff-Dialog verdrahtet.",
		ChangedFiles:    []string{"frontend/src/app/features/mission-control/mission-control.component.ts"},
		KeyDecisions:    []string{"Signal-basierter Polling-Refresh für ContextPressure"},
		GraphHighlights: []string{"frontend/src/app/core/state.service.ts"},
		OpenTasks:       []string{"Unit-Tests für Handoff-Modal schreiben"},
		NextSteps:       []string{"Modal-Tests ergänzen", "Production-Build prüfen"},
	}

	withoutExtra := store.BuildResumePrompt(rec, "")
	for _, want := range []string{
		".agent/HANDOFF.md",
		".zenit-graph/GRAPH_REPORT.md",
		"ho-deadbeef1234",
		"Context-Guard UI",
		"feat/context-guard",
		"Context-Banner und Handoff-Dialog verdrahtet.",
		"frontend/src/app/features/mission-control/mission-control.component.ts",
		"Modal-Tests ergänzen",
	} {
		if !strings.Contains(withoutExtra, want) {
			t.Errorf("ResumePrompt missing %q:\n%s", want, withoutExtra)
		}
	}
	if strings.Contains(withoutExtra, "Zusätzlicher Auftrag:") {
		t.Errorf("ResumePrompt should not include extra section when extraPrompt is empty")
	}

	withExtra := BuildResumePrompt(rec, "Bitte zuerst die fehlschlagenden Spec-Tests beheben.")
	if !strings.Contains(withExtra, "Zusätzlicher Auftrag:") {
		t.Errorf("ResumePrompt missing extra section:\n%s", withExtra)
	}
	if !strings.Contains(withExtra, "Bitte zuerst die fehlschlagenden Spec-Tests beheben.") {
		t.Errorf("ResumePrompt missing extraPrompt text:\n%s", withExtra)
	}
}

func TestStoreRetentionLimitAndConcurrency(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Create 55 handoffs concurrently across goroutines to exercise -race and retention cap (50).
	const total = 55
	var wg sync.WaitGroup
	errs := make(chan error, total)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := store.Create(CreateInput{
				WorkspaceID:    "ws-cap",
				Title:          fmt.Sprintf("Checkpoint #%02d", idx),
				Summary:        fmt.Sprintf("Stand #%02d", idx),
				PreviousTokens: 120000,
			})
			if err != nil {
				errs <- err
			}
			_, _ = store.List("ws-cap")
			_, _ = store.Latest("ws-cap")
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Create failed: %v", err)
	}

	list, err := store.List("ws-cap")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != MaxHandoffsPerWorkspace {
		t.Fatalf("expected retention cap of %d handoffs, got %d", MaxHandoffsPerWorkspace, len(list))
	}
	for i := 1; i < len(list); i++ {
		if list[i].CreatedAt.After(list[i-1].CreatedAt) {
			t.Fatalf("list not sorted newest-first at index %d", i)
		}
	}
}

func TestHandoffRecordJSONContract(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	rec, err := store.Create(CreateInput{
		WorkspaceID:    "ws-contract",
		Title:          "Contract Check",
		Summary:        "Prüft exakte JSON-Keys.",
		PreviousTokens: 50000,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal HandoffRecord: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	requiredKeys := []string{
		"id", "workspaceId", "title", "trigger", "summary",
		"changedFiles", "openTasks", "keyDecisions", "graphHighlights", "nextSteps",
		"resumePrompt", "markdown", "tokenEstimate", "savedTokensEstimate", "createdAt",
	}
	for _, k := range requiredKeys {
		v, ok := m[k]
		if !ok {
			t.Errorf("missing JSON key %q in %s", k, string(raw))
		}
		if v == nil {
			t.Errorf("JSON key %q must not be null", k)
		}
	}
}
