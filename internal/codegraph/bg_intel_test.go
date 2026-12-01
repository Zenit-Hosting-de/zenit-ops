package codegraph

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func createIntelTestFixture(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/inteltest\n\ngo 1.22\n",

		// Tested utility package (must NOT appear in UntestedHotspots).
		"internal/util/util.go": `package util

func FormatID(s string) string {
	return "id:" + s
}
`,
		"internal/util/util_test.go": `package util

import "testing"

func TestFormatID(t *testing.T) {
	if FormatID("x") != "id:x" {
		t.Fatal("mismatch")
	}
}
`,

		// High-degree untested hub file (Degree >= 4, no hub_test.go).
		"internal/core/hub.go": `package core

import (
	"example.com/inteltest/internal/util"
)

func ComputeHub(name string) string {
	return util.FormatID(name)
}

func ValidateHub(name string) bool {
	return len(name) > 0
}

func ResolveHub(name string) string {
	return ComputeHub(name)
}
`,
		"internal/service/service.go": `package service

import (
	"example.com/inteltest/internal/core"
	"example.com/inteltest/internal/util"
)

func RunService(name string) string {
	if core.ValidateHub(name) {
		return core.ComputeHub(name)
	}
	return util.FormatID("fallback")
}
`,
		"internal/worker/worker.go": `package worker

import (
	"example.com/inteltest/internal/core"
	"example.com/inteltest/internal/service"
)

func ProcessJob(name string) string {
	_ = core.ResolveHub(name)
	return service.RunService(name)
}
`,
		"internal/cli/cli.go": `package cli

import (
	"example.com/inteltest/internal/core"
	"example.com/inteltest/internal/worker"
)

func RunCLI(name string) string {
	_ = core.ComputeHub(name)
	return worker.ProcessJob(name)
}
`,
		"internal/api/routes.go": `package api

import (
	"net/http"

	"example.com/inteltest/internal/core"
	"example.com/inteltest/internal/service"
)

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects", handleProjects)
	mux.HandleFunc("POST /api/deploy", handleDeploy)
}

func handleProjects(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(core.ComputeHub("projects")))
}

func handleDeploy(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(service.RunService("deploy")))
}
`,

		// Frontend service with one valid API call and one broken API call.
		"frontend/src/app/api.service.ts": `export class ApiService {
  async listProjects() {
    return fetch('/api/projects');
  }

  async triggerBrokenGhost() {
    return fetch('/api/nonexistent/ghost-endpoint');
  }
}
`,
	}

	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	return repo
}

func TestRunBackgroundIntelSweepFixtureAndProtectedPaths(t *testing.T) {
	repo := createIntelTestFixture(t)
	eventBus := bus.New(t.TempDir())
	subCh, unsub := eventBus.Subscribe("global")
	defer unsub()

	e := NewEngine(nil, eventBus)

	report, err := e.RunBackgroundIntelSweep(repo)
	if err != nil {
		t.Fatalf("RunBackgroundIntelSweep failed: %v", err)
	}

	if report.TotalSweeps != 1 {
		t.Fatalf("expected TotalSweeps == 1, got %d", report.TotalSweeps)
	}
	if report.HealthGrade == "" {
		t.Fatalf("expected non-empty HealthGrade")
	}
	if report.Summary == "" {
		t.Fatalf("expected non-empty German Summary")
	}
	if report.UntestedHotspots == nil || len(report.UntestedHotspots) == 0 {
		t.Fatalf("expected non-empty UntestedHotspots on fixture, got %#v", report.UntestedHotspots)
	}

	foundHub := false
	for _, n := range report.UntestedHotspots {
		if isTestFilePath(n.File) || isTestFilePath(n.ID) {
			t.Fatalf("test file must not appear in UntestedHotspots: %+v", n)
		}
		if n.ID == "internal/util/util.go" || n.File == "internal/util/util.go" {
			t.Fatalf("tested file internal/util/util.go must not appear in UntestedHotspots")
		}
		if n.ID == "internal/core/hub.go" || n.File == "internal/core/hub.go" {
			foundHub = true
		}
	}
	if !foundHub {
		t.Fatalf("expected internal/core/hub.go in UntestedHotspots, got %+v", report.UntestedHotspots)
	}

	if report.Alerts == nil || len(report.Alerts) == 0 {
		t.Fatalf("expected proactive Alerts for broken API call, got empty alerts")
	}
	foundContractAlert := false
	for _, a := range report.Alerts {
		if a.Category == "contract_drift" && a.Severity == "critical" {
			foundContractAlert = true
		}
	}
	if !foundContractAlert {
		t.Fatalf("expected critical contract_drift alert for broken frontend API call, got %+v", report.Alerts)
	}

	// Verify .zenit-graph/intel_digest.json was atomically persisted and is valid JSON.
	digestPath := filepath.Join(repo, graphDirName, intelDigestFileName)
	raw, err := os.ReadFile(digestPath)
	if err != nil {
		t.Fatalf("expected intel_digest.json to exist at %s: %v", digestPath, err)
	}
	var persisted BackgroundIntelReport
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("unmarshal intel_digest.json failed: %v", err)
	}
	if persisted.TotalSweeps != 1 || len(persisted.Alerts) != len(report.Alerts) {
		t.Fatalf("persisted digest mismatch: persisted=%+v, report=%+v", persisted, report)
	}

	// Verify critical alert triggered a bus event.
	select {
	case ev := <-subCh:
		if ev.Provider != "zenit-ops" || ev.AgentName != "graph-intel" || ev.Type != bus.EventTask {
			t.Fatalf("unexpected bus event metadata: %+v", ev)
		}
		if !strings.Contains(ev.Message, "kritische") {
			t.Fatalf("expected German critical alert message on bus, got %q", ev.Message)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("expected bus event to be published for critical intel alert")
	}

	// Verify .claude/ protected paths are strictly rejected.
	claudeDir := filepath.Join(repo, ".claude")
	if _, err := e.RunBackgroundIntelSweep(claudeDir); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .claude dir in RunBackgroundIntelSweep, got %v", err)
	}
	if _, err := e.GetBackgroundIntel(filepath.Join(claudeDir, "settings.json"), false); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .claude path in GetBackgroundIntel, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(claudeDir, graphDirName, intelDigestFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("intel_digest.json must never be written inside .claude/")
	}
}

func TestGetBackgroundIntelCacheHitAndForceRefresh(t *testing.T) {
	repo := createIntelTestFixture(t)
	e := NewEngine(nil, nil)

	r1, err := e.GetBackgroundIntel(repo, false)
	if err != nil {
		t.Fatalf("initial GetBackgroundIntel failed: %v", err)
	}
	if r1.TotalSweeps != 1 {
		t.Fatalf("expected TotalSweeps == 1 after initial cold sweep, got %d", r1.TotalSweeps)
	}

	// Second call with forceRefresh=false must hit O(1) cache without running another sweep.
	r2, err := e.GetBackgroundIntel(repo, false)
	if err != nil {
		t.Fatalf("cached GetBackgroundIntel failed: %v", err)
	}
	if r2.TotalSweeps != 1 {
		t.Fatalf("expected O(1) cache hit with TotalSweeps == 1, got %d", r2.TotalSweeps)
	}
	if !r2.UpdatedAt.Equal(r1.UpdatedAt) {
		t.Fatalf("expected identical UpdatedAt on cache hit (%v vs %v)", r2.UpdatedAt, r1.UpdatedAt)
	}

	// Mutating returned slices must not corrupt cached snapshot.
	if len(r2.Alerts) > 0 {
		r2.Alerts[0].Title = "mutated"
	}
	r2Check, err := e.GetBackgroundIntel(repo, false)
	if err != nil {
		t.Fatalf("re-read cached GetBackgroundIntel failed: %v", err)
	}
	if len(r2Check.Alerts) > 0 && r2Check.Alerts[0].Title == "mutated" {
		t.Fatalf("expected defensive copy of cached report slices")
	}

	// forceRefresh=true must run a fresh sweep and increment TotalSweeps to 2.
	r3, err := e.GetBackgroundIntel(repo, true)
	if err != nil {
		t.Fatalf("forced GetBackgroundIntel failed: %v", err)
	}
	if r3.TotalSweeps != 2 {
		t.Fatalf("expected TotalSweeps == 2 after forceRefresh=true, got %d", r3.TotalSweeps)
	}

	// Rebuilding the graph changes GeneratedAt -> next GetBackgroundIntel(false) auto-refreshes.
	time.Sleep(5 * time.Millisecond)
	if _, err := e.Rebuild(repo); err != nil {
		t.Fatalf("Rebuild failed: %v", err)
	}
	r4, err := e.GetBackgroundIntel(repo, false)
	if err != nil {
		t.Fatalf("post-rebuild GetBackgroundIntel failed: %v", err)
	}
	if r4.TotalSweeps != 3 {
		t.Fatalf("expected TotalSweeps == 3 after graph GeneratedAt changed, got %d", r4.TotalSweeps)
	}
}

func TestStartBackgroundIntelLoopAndCleanExit(t *testing.T) {
	repo := createIntelTestFixture(t)
	e := NewEngine(nil, nil)
	e.SetWatchPaths([]string{repo})

	ctx, cancel := context.WithCancel(context.Background())
	e.StartBackgroundIntelLoop(ctx, 25*time.Millisecond)

	// Wait until the initial background sweep populates cache + digest.
	deadline := time.Now().Add(3 * time.Second)
	var swept BackgroundIntelReport
	for time.Now().Before(deadline) {
		cleanRoot, key, err := normalizeIntelRoot(repo)
		if err == nil && cleanRoot != "" {
			if cached, ok := e.loadCachedIntel(key); ok && cached.report.TotalSweeps >= 1 {
				swept = cached.report
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if swept.TotalSweeps != 1 {
		cancel()
		e.waitBackgroundIntelLoop()
		t.Fatalf("expected background loop to perform initial sweep (TotalSweeps==1), got %d", swept.TotalSweeps)
	}

	// Wait several tick intervals while idle: GeneratedAt has not changed so no extra sweeps may run.
	time.Sleep(100 * time.Millisecond)
	afterIdle, err := e.GetBackgroundIntel(repo, false)
	if err != nil {
		cancel()
		e.waitBackgroundIntelLoop()
		t.Fatalf("GetBackgroundIntel after idle failed: %v", err)
	}
	if afterIdle.TotalSweeps != 1 {
		cancel()
		e.waitBackgroundIntelLoop()
		t.Fatalf("expected zero idle sweeps (TotalSweeps == 1), got %d", afterIdle.TotalSweeps)
	}

	// Cancel context and verify goroutine exits cleanly and promptly without races.
	cancel()
	exited := make(chan struct{})
	go func() {
		e.waitBackgroundIntelLoop()
		close(exited)
	}()

	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatalf("background intel loop did not exit cleanly after context cancellation")
	}
}

func TestBuildBackgroundAlertsAllCategories(t *testing.T) {
	now := time.Now().UTC()
	analytics := &GraphAnalytics{
		HealthScore: 68,
		HealthGrade: "C",
		CycleCount:  1,
		Cycles: []DependencyCycle{
			{ID: "cyc-1", Length: 2, Severity: "high", Nodes: []string{"a.go", "b.go"}, Summary: "a.go → b.go → a.go"},
		},
	}
	guard := ArchGuardReport{
		ComplianceScore: 70,
		Grade:           "C",
		CriticalCount:   1,
		Violations: []ArchViolation{
			{RuleID: "no-domain-to-server", Severity: "critical", From: "internal/config/c.go", To: "internal/server/s.go", Message: "Verbotene Abhängigkeit"},
		},
	}
	contract := ContractDriftReport{
		CoveragePercent: 50,
		BrokenCallCount: 1,
		BrokenCalls: []ContractLink{
			{Status: "broken_frontend_call", Route: "/api/missing", FrontendFile: "frontend/src/app.ts"},
		},
	}
	delta := GraphHistoryDelta{
		HasBaseline: true,
		HealthDelta: -8,
		NewHubs:     []string{"internal/core/hub.go"},
		Trend:       "degrading",
		Summary:     "Architektur verschlechtert sich (Health -8).",
	}
	untested := []GraphNode{
		{ID: "a.go", File: "a.go", Kind: "file", Degree: 6},
		{ID: "b.go", File: "b.go", Kind: "file", Degree: 5},
		{ID: "c.go", File: "c.go", Kind: "file", Degree: 4},
	}

	alerts := buildBackgroundAlerts(now, analytics, guard, contract, delta, untested)
	if len(alerts) != 5 {
		t.Fatalf("expected 5 alerts across all categories, got %d: %+v", len(alerts), alerts)
	}

	cats := make(map[string]string, len(alerts))
	for _, a := range alerts {
		cats[a.Category] = a.Severity
	}
	if cats["contract_drift"] != "critical" {
		t.Errorf("expected critical contract_drift alert, got %q", cats["contract_drift"])
	}
	if cats["guardrail"] != "critical" {
		t.Errorf("expected critical guardrail alert, got %q", cats["guardrail"])
	}
	if cats["cycle"] != "critical" {
		t.Errorf("expected critical cycle alert for high-severity cycle, got %q", cats["cycle"])
	}
	if cats["health_drop"] != "warning" {
		t.Errorf("expected warning health_drop alert, got %q", cats["health_drop"])
	}
	if cats["untested_hotspot"] != "info" && cats["untested_hotspot"] != "warning" {
		t.Errorf("expected info/warning untested_hotspot alert, got %q", cats["untested_hotspot"])
	}

	// Clean input should return non-nil empty slice.
	clean := buildBackgroundAlerts(now, &GraphAnalytics{HealthScore: 100}, ArchGuardReport{ComplianceScore: 100}, ContractDriftReport{CoveragePercent: 100}, GraphHistoryDelta{}, []GraphNode{})
	if clean == nil || len(clean) != 0 {
		t.Fatalf("expected empty non-nil alerts slice when clean, got %#v", clean)
	}
}
