package tasks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestStoreUnifiedFieldsAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Default category should be "task".
	defTask, err := store.Create("ws-1", Task{Title: "Default category task"})
	if err != nil {
		t.Fatalf("Create default: %v", err)
	}
	if defTask.Category != CategoryTask {
		t.Fatalf("expected default category %q, got %q", CategoryTask, defTask.Category)
	}

	// Invalid triageStatus rejected.
	if _, err := store.Create("ws-1", Task{Title: "Bad triage", TriageStatus: "unknown"}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected ErrInvalidTask for invalid triageStatus, got %v", err)
	}

	// Create with unified fields + custom category normalization.
	created, err := store.Create("ws-1", Task{
		Title:        "Crash on login",
		Description:  "HTTP 500 on /api/auth/verify",
		Category:     "  Bug Report!  ",
		Source:       "Wizard",
		AutoTriage:   true,
		TriageStatus: TriageStatusPending,
	})
	if err != nil {
		t.Fatalf("Create unified: %v", err)
	}
	if created.Category != "bug-report" {
		t.Fatalf("expected normalized category 'bug-report', got %q", created.Category)
	}
	if created.Source != "wizard" {
		t.Fatalf("expected normalized source 'wizard', got %q", created.Source)
	}
	if !created.AutoTriage || created.TriageStatus != TriageStatusPending {
		t.Fatalf("unexpected autoTriage/triageStatus: %+v", created)
	}

	// Update triage findings via TaskPatch.
	done := TriageStatusDone
	summary := "Auth handler panics on empty header"
	rootCause := "Missing nil check in verifyToken"
	fixPlan := "Add nil guard and unit test"
	files := []string{"internal/server/auth.go", "internal/server/auth_test.go", "internal/server/auth.go"}
	now := time.Now().UTC().Truncate(time.Second)
	errStr := ""

	updated, err := store.Update("ws-1", created.ID, TaskPatch{
		TriageStatus:        &done,
		TriageSummary:       &summary,
		TriageRootCause:     &rootCause,
		TriageFixPlan:       &fixPlan,
		TriageAffectedFiles: &files,
		TriageUpdatedAt:     &now,
		TriageError:         &errStr,
	})
	if err != nil {
		t.Fatalf("Update triage fields: %v", err)
	}
	if updated.TriageStatus != TriageStatusDone || updated.TriageSummary != summary || updated.TriageRootCause != rootCause || updated.TriageFixPlan != fixPlan {
		t.Fatalf("unexpected updated triage fields: %+v", updated)
	}
	if len(updated.TriageAffectedFiles) != 2 {
		t.Fatalf("expected deduplicated 2 affected files, got %#v", updated.TriageAffectedFiles)
	}
	if updated.TriageUpdatedAt == nil || !updated.TriageUpdatedAt.Equal(now) {
		t.Fatalf("expected TriageUpdatedAt %v, got %v", now, updated.TriageUpdatedAt)
	}

	// Deep-copy protection on TriageAffectedFiles and TriageUpdatedAt.
	updated.TriageAffectedFiles[0] = "mutated.go"
	mutatedTime := now.Add(24 * time.Hour)
	*updated.TriageUpdatedAt = mutatedTime
	fetched, ok := store.Get("ws-1", created.ID)
	if !ok {
		t.Fatalf("Get failed")
	}
	if fetched.TriageAffectedFiles[0] != "internal/server/auth.go" {
		t.Fatalf("expected deep copy protection for TriageAffectedFiles, got %#v", fetched.TriageAffectedFiles)
	}
	if !fetched.TriageUpdatedAt.Equal(now) {
		t.Fatalf("expected deep copy protection for TriageUpdatedAt, got %v", fetched.TriageUpdatedAt)
	}

	// Reload from disk and verify persistence.
	reloadedStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore reload: %v", err)
	}
	reloaded, ok := reloadedStore.Get("ws-1", created.ID)
	if !ok {
		t.Fatalf("reloaded task not found")
	}
	if reloaded.Category != "bug-report" || reloaded.Source != "wizard" || !reloaded.AutoTriage || reloaded.TriageStatus != TriageStatusDone || reloaded.TriageRootCause != rootCause {
		t.Fatalf("reloaded task lost unified fields: %+v", reloaded)
	}

	// Legacy JSON without category field should default to "task" on load.
	legacyRaw, _ := json.Marshal([]map[string]any{
		{"id": "task-legacy1", "title": "Old task", "status": "backlog", "priority": "low"},
	})
	if err := os.WriteFile(filepath.Join(dataDir, "tasks", "ws-legacy.json"), legacyRaw, 0o600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}
	legacyStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore legacy: %v", err)
	}
	legacyTask, ok := legacyStore.Get("ws-legacy", "task-legacy1")
	if !ok || legacyTask.Category != CategoryTask {
		t.Fatalf("expected legacy task default category 'task', got %+v (ok=%v)", legacyTask, ok)
	}
}

func TestBuildTaskAssistDraft_CategoriesLayersAndGraph(t *testing.T) {
	repoDir := t.TempDir()
	backendDir := filepath.Join(repoDir, "backend")
	frontendDir := filepath.Join(repoDir, "frontend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatalf("mkdir backend: %v", err)
	}
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatalf("mkdir frontend: %v", err)
	}

	goSrc := "package auth\n\nfunc VerifyToken(tok string) bool {\n\treturn tok != \"\"\n}\n"
	if err := os.WriteFile(filepath.Join(backendDir, "auth.go"), []byte(goSrc), 0o644); err != nil {
		t.Fatalf("write auth.go: %v", err)
	}
	if _, err := codegraph.LoadOrBuild(backendDir); err != nil {
		t.Fatalf("codegraph.LoadOrBuild: %v", err)
	}

	ws := config.Workspace{
		ID:   "ws-assist",
		Name: "Demo App",
		Path: repoDir,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Backend API", Role: "backend", Path: "backend"},
			{ID: "frontend", Name: "Frontend UI", Role: "frontend", Path: "frontend"},
		},
	}

	// 1. Bug/Error input -> bug, critical, autoTriage=true, backend layer, graph affected files.
	bugDraft := BuildTaskAssistDraft(ws, "HTTP 500 panic in backend/auth.go:42 when VerifyToken receives empty header", "")
	if bugDraft.Category != CategoryBug {
		t.Fatalf("expected category 'bug', got %q", bugDraft.Category)
	}
	if bugDraft.Priority != PriorityCritical {
		t.Fatalf("expected priority 'critical', got %q", bugDraft.Priority)
	}
	if !bugDraft.AutoTriage {
		t.Fatal("expected AutoTriage=true for bug")
	}
	if bugDraft.TargetLayer != "backend" {
		t.Fatalf("expected targetLayer 'backend', got %q", bugDraft.TargetLayer)
	}
	if len(bugDraft.AffectedFiles) == 0 {
		t.Fatalf("expected affected files from input/graph, got none")
	}
	if len(bugDraft.Hints) == 0 {
		t.Fatalf("expected helpful hints, got none")
	}

	// 2. Incident input -> incident, critical, autoTriage=true.
	incDraft := BuildTaskAssistDraft(ws, "Production outage: 503 Service Unavailable across API gateway", "")
	if incDraft.Category != CategoryIncident || incDraft.Priority != PriorityCritical || !incDraft.AutoTriage {
		t.Fatalf("unexpected incident draft: %+v", incDraft)
	}

	// 3. Feature input -> feature, medium, autoTriage=false, frontend layer.
	featDraft := BuildTaskAssistDraft(ws, "Neues Feature hinzufügen: Filter-Leiste in der Angular Frontend Component", "")
	if featDraft.Category != CategoryFeature {
		t.Fatalf("expected category 'feature', got %q", featDraft.Category)
	}
	if featDraft.AutoTriage {
		t.Fatal("expected AutoTriage=false for feature")
	}
	if featDraft.TargetLayer != "frontend" {
		t.Fatalf("expected targetLayer 'frontend', got %q", featDraft.TargetLayer)
	}

	// 4. Chore input -> chore, low.
	choreDraft := BuildTaskAssistDraft(ws, "Refactor und Cleanup alter Hilfsfunktionen", "")
	if choreDraft.Category != CategoryChore || choreDraft.Priority != PriorityLow || choreDraft.AutoTriage {
		t.Fatalf("unexpected chore draft: %+v", choreDraft)
	}

	// 5. Explicit categoryHint overrides auto-detection.
	hintDraft := BuildTaskAssistDraft(ws, "HTTP 500 error in logs", "Custom Security")
	if hintDraft.Category != "custom-security" {
		t.Fatalf("expected categoryHint 'custom-security', got %q", hintDraft.Category)
	}
}

func TestBuildTriagePromptAndParseTriageOutput(t *testing.T) {
	ws := config.Workspace{
		ID:   "ws-1",
		Name: "TestApp",
		Path: "/tmp/testapp",
		Layers: []config.LayerConfig{
			{ID: "backend", Role: "backend"},
		},
	}
	task := Task{
		ID:          "task-123",
		Title:       "Timeout in /api/orders",
		Description: "Requests hang after 30s",
		Category:    CategoryBug,
		Priority:    PriorityHigh,
		TargetLayer: "backend",
	}

	prompt := BuildTriagePrompt(ws, task, []string{"internal/orders/handler.go"})
	for _, mustContain := range []string{"READ-ONLY", "Verändere KEINE Dateien", "Timeout in /api/orders", "internal/orders/handler.go", `"summary"`, `"rootCause"`, `"fixPlan"`, `"affectedFiles"`} {
		if !strings.Contains(prompt, mustContain) {
			t.Fatalf("expected triage prompt to contain %q, got:\n%s", mustContain, prompt)
		}
	}

	// 1. Parse fenced JSON block.
	fenced := "Analyse abgeschlossen.\n```json\n{\"summary\":\"DB-Lock blockiert Handler\",\"rootCause\":\"Fehlender Context-Timeout\",\"fixPlan\":\"1. Context mit Timeout setzen\\n2. Test ergänzen\",\"affectedFiles\":[\"internal/orders/handler.go\",\"internal/orders/store.go\"]}\n```"
	res1 := ParseTriageOutput(fenced)
	if res1.Summary != "DB-Lock blockiert Handler" || res1.RootCause != "Fehlender Context-Timeout" || len(res1.AffectedFiles) != 2 {
		t.Fatalf("unexpected parsed fenced triage result: %+v", res1)
	}

	// 2. Parse inline JSON with snake_case aliases.
	inline := `Vorabtext {"summary":"Kurz","root_cause":"Ursache X","fix_plan":"Plan Y","affected_files":["cmd/main.go"]} Nachsatz`
	res2 := ParseTriageOutput(inline)
	if res2.Summary != "Kurz" || res2.RootCause != "Ursache X" || res2.FixPlan != "Plan Y" || len(res2.AffectedFiles) != 1 || res2.AffectedFiles[0] != "cmd/main.go" {
		t.Fatalf("unexpected parsed inline triage result: %+v", res2)
	}

	// 3. Fallback when no JSON present.
	plain := "Fehler liegt vermutlich in internal/orders/handler.go wegen fehlendem Unlock."
	res3 := ParseTriageOutput(plain)
	if !strings.Contains(res3.Summary, "fehlendem Unlock") {
		t.Fatalf("expected plain text fallback summary, got %+v", res3)
	}
	if len(res3.AffectedFiles) != 1 || res3.AffectedFiles[0] != "internal/orders/handler.go" {
		t.Fatalf("expected extracted file in fallback, got %#v", res3.AffectedFiles)
	}
}

func TestBuildFixTicketPrompt(t *testing.T) {
	task := Task{
		Title:               "Fix nil pointer in auth",
		Description:         "Crashes when token header is missing",
		Category:            CategoryBug,
		Priority:            PriorityCritical,
		TargetLayer:         "backend",
		TriageSummary:       "Handler dereferenziert nil-Session",
		TriageRootCause:     "VerifyToken prüft session == nil nicht",
		TriageFixPlan:       "1. Nil-Check in auth.go ergänzen\n2. Regressionstest schreiben",
		TriageAffectedFiles: []string{"internal/server/auth.go", "internal/server/auth_test.go"},
	}

	prompt := BuildFixTicketPrompt(task)
	for _, want := range []string{
		"[BUG] Fix nil pointer in auth",
		"Crashes when token header is missing",
		"## KI-Triage-Befund",
		"### Ist-Zustand",
		"Handler dereferenziert nil-Session",
		"### Ursache",
		"VerifyToken prüft session == nil nicht",
		"### Fix-Plan",
		"### Betroffene Dateien",
		"- internal/server/auth.go",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected fix prompt to contain %q, got:\n%s", want, prompt)
		}
	}

	plainPrompt := BuildFixTicketPrompt(Task{Title: "Simple task"})
	if strings.Contains(plainPrompt, "KI-Triage-Befund") {
		t.Fatalf("expected no triage section when triage fields are empty, got:\n%s", plainPrompt)
	}
}
