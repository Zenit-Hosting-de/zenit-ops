package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestDiamondFanInBarrierMergesAllUpstreamArtifacts(t *testing.T) {
	rootDir := t.TempDir()
	apiDir := filepath.Join(rootDir, "api")
	uiDir := filepath.Join(rootDir, "ui")
	webDir := filepath.Join(rootDir, "web")
	for _, d := range []string{apiDir, uiDir, webDir} {
		_ = os.MkdirAll(d, 0o755)
	}

	var mu sync.Mutex
	runCounts := map[string]int{}
	webPrompt := ""

	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			runCounts[layerID]++
			if layerID == "web" {
				webPrompt = req.Prompt
			}
			mu.Unlock()

			switch layerID {
			case "gateway":
				return "STATUS: DONE\nSUMMARY: Gateway schema updated", nil
			case "api":
				time.Sleep(40 * time.Millisecond)
				return "```json\n{\"status\":\"DONE\",\"summary\":\"API endpoints added\",\"contractDiff\":\"POST /api/v2/nodes\"}\n```", nil
			case "ui":
				time.Sleep(80 * time.Millisecond)
				return "```json\n{\"status\":\"DONE\",\"summary\":\"UI badge component added\",\"contractDiff\":\"export class ZNodeBadge\"}\n```", nil
			case "web":
				return "STATUS: DONE\nSUMMARY: Web integrated API + UI", nil
			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	layers := []config.LayerConfig{
		{ID: "gateway", Name: "Gateway", Role: "architect", Path: rootDir, Provider: "scripted", Triggers: []string{"api", "ui"}},
		{ID: "api", Name: "API", Role: "backend", Path: apiDir, Provider: "scripted", Triggers: []string{"web"}},
		{ID: "ui", Name: "UI Lib", Role: "ui-lib", Path: uiDir, Provider: "scripted", Triggers: []string{"web"}},
		{ID: "web", Name: "Web App", Role: "frontend", Path: webDir, Provider: "scripted", DependsOn: []string{"api", "ui"}},
	}

	eng, ws := newTestEngine(t, layers, prov)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "gateway",
		Ticket:     "Add node status badge end-to-end",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.HopCount != 0 {
		t.Fatalf("expected HopCount=0 (no bogus cycle count on fan-in), got %d", final.HopCount)
	}

	mu.Lock()
	defer mu.Unlock()
	if runCounts["web"] != 1 {
		t.Fatalf("expected Diamond Fan-In target 'web' to run EXACTLY once, ran %d times", runCounts["web"])
	}
	if !strings.Contains(webPrompt, "POST /api/v2/nodes") || !strings.Contains(webPrompt, "export class ZNodeBadge") {
		t.Fatalf("expected web prompt to contain merged contracts from BOTH api and ui:\n%s", webPrompt)
	}
	if final.Synthesis == nil || final.Synthesis.Verdict != "PASS" {
		t.Fatalf("expected SynthesisReport PASS, got %+v", final.Synthesis)
	}
}

func TestHybridOrchestratorAutoPlanVerifierAndBlackboard(t *testing.T) {
	wsDir := t.TempDir()
	if _, err := config.SetupHarness(wsDir); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var backendPrompt string
	verifierRan := false

	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			switch req.Mode {
			case "orchestrator":
				return "```json\n{\"rationale\":\"Only backend needs updates; docs can be skipped\",\"tasks\":{\"backend\":{\"subtaskPrompt\":\"Implement rate-limit middleware\",\"acceptanceCriteria\":[\"Add unit test\",\"Return HTTP 429\"]},\"docs\":{\"skip\":true,\"skipReason\":\"No public doc changes\"}}}\n```", nil
			case "verifier":
				mu.Lock()
				verifierRan = true
				mu.Unlock()
				if !req.ReadOnly {
					t.Errorf("expected verifier to run with ReadOnly=true")
				}
				return "VERDICT: PASS\nAll unit tests and contracts verified.", nil
			default:
				mu.Lock()
				if req.AgentName == "pipeline:backend" {
					backendPrompt = req.Prompt
				}
				mu.Unlock()
				return "STATUS: DONE\nSUMMARY: Rate-limit middleware implemented", nil
			}
		},
	}

	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", AgentProfile: "builder", Path: wsDir, Provider: "scripted", Triggers: []string{"docs"}},
		{ID: "docs", Name: "Docs", Role: "docs", Path: wsDir, Provider: "scripted"},
	}

	eng, ws := newTestEngine(t, layers, prov)
	ws.Path = wsDir

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:     "backend",
		Ticket:         "Add API rate limiting",
		AutoPlan:       true,
		EnableVerifier: true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)

	if final.Plan == nil || final.Plan.Mode != "hybrid-llm" {
		t.Fatalf("expected hybrid-llm OrchestratorPlan, got %+v", final.Plan)
	}
	if final.Layers["docs"].Status != StateSkipped {
		t.Fatalf("expected docs layer skipped by orchestrator plan, got %s", final.Layers["docs"].Status)
	}

	mu.Lock()
	bp := backendPrompt
	vr := verifierRan
	mu.Unlock()

	if !strings.Contains(bp, "Implement rate-limit middleware") || !strings.Contains(bp, "Return HTTP 429") {
		t.Fatalf("expected decomposed subtaskPrompt & acceptanceCriteria in backend prompt:\n%s", bp)
	}
	if !strings.Contains(bp, "[Subagent-Persona: builder") {
		t.Fatalf("expected builder persona injected into backend prompt:\n%s", bp)
	}
	if !vr || final.Synthesis == nil || final.Synthesis.VerifierVerdict != "PASS" {
		t.Fatalf("expected verifier to run and return PASS, ran=%v synthesis=%+v", vr, final.Synthesis)
	}

	// Verify Run Blackboard artifacts were persisted on disk
	bbDir := filepath.Join(eng.store.DataDir(), "pipelines", "runs", run.ID)
	for _, rel := range []string{"plan.json", filepath.Join("artifacts", "backend.json"), "synthesis.json"} {
		if _, err := os.Stat(filepath.Join(bbDir, rel)); err != nil {
			t.Fatalf("expected blackboard file %s to exist: %v", rel, err)
		}
	}
}

func TestStrictOutcomeFlagsMissingStatusMarker(t *testing.T) {
	wsDir := t.TempDir()

	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "Did some work without emitting STATUS block.", nil
		},
	}

	layers := []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: wsDir, Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, prov)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:    "backend",
		Ticket:        "Strict check",
		StrictOutcome: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	final := waitForStatus(t, eng, run.ID, RunBlocked)
	if final.Layers["backend"].Status != StateNeedsReview || !final.Layers["backend"].MissingOutcomeMarker {
		t.Fatalf("expected NEEDS_REVIEW with MissingOutcomeMarker=true, got %+v", final.Layers["backend"])
	}
}

func TestProviderAgnosticSmartTierRouting(t *testing.T) {
	tests := []struct {
		provider   string
		tier       string
		retry      int
		wantModel  string
		wantEffort string
	}{
		{"claude-code", config.TierOrchestrator, 0, "claude-opus-4-6", "high"},
		{"claude-code", config.TierBuilder, 0, "claude-sonnet-4-6", "high"},
		{"claude-code", config.TierFast, 0, "claude-haiku-4-5", "medium"},
		{"claude-code", config.TierBuilder, 1, "claude-opus-4-6", "high"},
		{"codex", config.TierPlanner, 0, "gpt-5.4", "high"},
		{"codex", config.TierBuilder, 0, "gpt-5.4", "medium"},
		{"codex", config.TierBuilder, 1, "gpt-5.4", "xhigh"},
		{"gemini-cli", config.TierPlanner, 0, "gemini-2.5-pro", ""},
		{"gemini-cli", config.TierBuilder, 0, "gemini-2.5-flash", ""},
		{"gemini-cli", config.TierBuilder, 1, "gemini-2.5-pro", ""},
	}
	for _, tc := range tests {
		m, e, r := ResolveTierModel(tc.provider, tc.tier, tc.retry)
		if m != tc.wantModel || e != tc.wantEffort || r == "" {
			t.Errorf("ResolveTierModel(%s, %s, %d) = (%q, %q, %q), want (%q, %q, non-empty)",
				tc.provider, tc.tier, tc.retry, m, e, r, tc.wantModel, tc.wantEffort)
		}
	}
}
