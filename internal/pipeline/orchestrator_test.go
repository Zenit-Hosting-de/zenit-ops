package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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

func TestRetryWithNote_ResumesPersistedFailedRunWithPriorAnswers(t *testing.T) {
	var capturedPrompt string
	var promptMu sync.Mutex

	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			promptMu.Lock()
			capturedPrompt = req.Prompt
			promptMu.Unlock()
			return "STATUS: DONE\nSUMMARY: Nahtlos ab bestehendem Stand fertiggestellt", nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: ".", Provider: "scripted"},
	}, prov)

	// Persist a FAILED run (e.g. after timeout + daemon restart) containing 2 prior HumanAnswers.
	failedRun := &PipelineRun{
		ID:          "pipe-resume-test",
		WorkspaceID: ws.ID,
		Ticket:      "A128 DEV-Zertifikat & A116 Fix",
		StartLayer:  "backend",
		Status:      RunFailed,
		LayerOrder:  []string{"backend"},
		Layers: map[string]*LayerExecution{
			"backend": {
				LayerID:   "backend",
				LayerName: "Backend",
				Provider:  "scripted",
				Status:    StateFailed,
				LastError: "Ebene backend hat Timeout (900s) überschritten",
			},
		},
		HumanAnswers: []HumanAnswerRecord{
			{LayerID: "backend", Question: "Alte Sitzungen gestoppt?", Answer: "Ja, gestoppt. Erst A128 dann A116."},
			{LayerID: "backend", Question: "Entscheider & Ausfall?", Answer: "Entscheider Kian, kurzer Ausfall ok."},
		},
		CreatedAt: time.Now().UTC().Add(-10 * time.Minute),
		UpdatedAt: time.Now().UTC().Add(-1 * time.Minute),
	}

	eng.mu.Lock()
	eng.runs[failedRun.ID] = eng.buildRestoredRuntime(failedRun)
	eng.SaveWorkspaceRunsLocked(ws.ID)
	eng.mu.Unlock()
	eng.FlushPersistence()

	// Create a brand new Engine instance (simulating restart after zenit-ops --update) and load persisted runs.
	reg2 := providers.NewRegistry(config.CustomProviderConfig{})
	reg2.Register(prov)
	b2 := bus.New(eng.store.DataDir())
	eng2 := NewEngine(b2, reg2, eng.store, eng.tracker, eng.guardian)
	t.Cleanup(eng2.FlushPersistence)
	if err := eng2.LoadPersistedRuns(); err != nil {
		t.Fatalf("LoadPersistedRuns: %v", err)
	}

	// Continue directly in the existing run without starting over.
	resumed, err := eng2.RetryWithNote(ws.ID, failedRun.ID, "", "Mach direkt ab dem aktuellen Stand weiter.")
	if err != nil {
		t.Fatalf("RetryWithNote: %v", err)
	}
	if resumed.ID != failedRun.ID {
		t.Fatalf("expected same run ID %q, got %q", failedRun.ID, resumed.ID)
	}

	done := waitForStatus(t, eng2, failedRun.ID, RunDone)
	if done.Layers["backend"].Status != StateDone {
		t.Fatalf("expected backend DONE after continuation, got %s", done.Layers["backend"].Status)
	}
	if len(done.HumanAnswers) != 3 {
		t.Fatalf("expected 3 HumanAnswers (2 prior + 1 continuation note), got %d", len(done.HumanAnswers))
	}

	promptMu.Lock()
	p := capturedPrompt
	promptMu.Unlock()
	for _, want := range []string{
		"Fortsetzung eines bestehenden Laufs",
		"Ja, gestoppt. Erst A128 dann A116.",
		"Entscheider Kian, kurzer Ausfall ok.",
		"Mach direkt ab dem aktuellen Stand weiter.",
		"NICHT erneut fragen",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("resumed prompt missing %q:\n%s", want, p)
		}
	}
}

func TestGetLiveSnapshot_ReturnsTelemetryAndOutputTail(t *testing.T) {
	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "Reading files...\nSTATUS: DONE\nSUMMARY: Live snapshot ok", nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: ".", Provider: "scripted"},
	}, prov)

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Test live telemetry snapshot",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	_ = waitForStatus(t, eng, run.ID, RunDone)

	live, err := eng.GetLiveSnapshot(ws.ID, run.ID)
	if err != nil {
		t.Fatalf("GetLiveSnapshot: %v", err)
	}
	if live.RunID != run.ID || len(live.Layers) != 1 {
		t.Fatalf("unexpected live snapshot: %+v", live)
	}
	layer := live.Layers[0]
	if layer.EventCount == 0 || len(layer.OutputTail) == 0 {
		t.Fatalf("expected non-empty EventCount & OutputTail, got events=%d tail=%v", layer.EventCount, layer.OutputTail)
	}
	if len(live.RecentEvents) == 0 {
		t.Fatalf("expected RecentEvents scoped to run %s", run.ID)
	}
}

func TestRunLayerDiffGate_UntrackedSecretsAndLocaleHelpers(t *testing.T) {
	// 1. UTF-8 rune-safe truncation never splits multi-byte German umlauts or emojis
	input := strings.Repeat("äöüß🚀", 30)
	for _, limit := range []int{10, 72, 140} {
		got := truncateRunes(input, limit, "…")
		if !utf8.ValidString(got) {
			t.Fatalf("truncateRunes(%d) produced invalid UTF-8: %q", limit, got)
		}
		if utf8.RuneCountInString(got) != limit+1 {
			t.Fatalf("truncateRunes(%d) rune count = %d, want %d", limit, utf8.RuneCountInString(got), limit+1)
		}
	}

	// 2. gitCmd sets LC_ALL=C, LANGUAGE=C, GIT_TERMINAL_PROMPT=0
	cmd := gitCmd(context.Background(), t.TempDir(), "status")
	envMap := map[string]string{}
	for _, kv := range cmd.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["LC_ALL"] != "C" || envMap["LANGUAGE"] != "C" || envMap["GIT_TERMINAL_PROMPT"] != "0" {
		t.Fatalf("gitCmd missing required locale/non-interactive env: LC_ALL=%q LANGUAGE=%q GIT_TERMINAL_PROMPT=%q",
			envMap["LC_ALL"], envMap["LANGUAGE"], envMap["GIT_TERMINAL_PROMPT"])
	}

	// 3. runLayerDiffGate blocks untracked .env file
	repo := t.TempDir()
	runGit := func(args ...string) {
		c := gitCmd(context.Background(), repo, args...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@zenit.local")
	runGit("config", "user.name", "Zenit Test")
	_ = os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n"), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "init")

	// Untracked .env with secret
	_ = os.WriteFile(filepath.Join(repo, ".env"), []byte("API_SECRET=ProdLiveSecretValue_1234567890\n"), 0o600)
	safe, findings := runLayerDiffGate(context.Background(), repo, "backend")
	if safe {
		t.Fatalf("expected runLayerDiffGate to fail on untracked .env, got safe=true findings=%+v", findings)
	}
	if len(findings) == 0 {
		t.Fatalf("expected findings for untracked .env")
	}
}

func TestVerifierFixLoopSkipsUnchangedDiffAndPassesFindings(t *testing.T) {
	for _, changeOnFix := range []bool{false, true} {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		var mu sync.Mutex
		var verifierPrompts []string
		up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if req.Mode == "verifier" {
				mu.Lock()
				verifierPrompts = append(verifierPrompts, req.Prompt)
				mu.Unlock()
				onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "VERDICT: CHANGES_REQUESTED\nFinding-XYZ: nil check fehlt"})
				return nil
			}
			if callNum == 1 || changeOnFix {
				body := "package app\nfunc Hello() string { return \"pass " + strings.Repeat("x", callNum) + "\" }\n"
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "app.go"), []byte(body), 0o644); err != nil {
					return err
				}
			}
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE\nSUMMARY: fix"})
			return nil
		}}
		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
		}, &scriptedProvider{})
		eng.registry.Register(up)
		ws.Path = repoDir

		run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", AutoRetry: true, EnableVerifier: true, MaxVerifierFixLoops: 1})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		final := waitForStatus(t, eng, run.ID, RunBlocked)
		if final.VerifierFixCount != 1 || final.Synthesis == nil || final.Synthesis.VerifierVerdict != "CHANGES_REQUESTED" {
			t.Fatalf("changeOnFix=%v: expected one fix loop ending in CHANGES_REQUESTED, got fix=%d synthesis=%+v", changeOnFix, final.VerifierFixCount, final.Synthesis)
		}
		mu.Lock()
		if !changeOnFix && len(verifierPrompts) != 1 {
			t.Fatalf("unchanged diff must not re-run the verifier, got %d runs", len(verifierPrompts))
		}
		if changeOnFix {
			if len(verifierPrompts) != 2 {
				t.Fatalf("changed diff must re-run the verifier, got %d runs", len(verifierPrompts))
			}
			if p := verifierPrompts[1]; !strings.Contains(p, "Befunde der vorherigen Prüfung") || !strings.Contains(p, "Finding-XYZ") {
				t.Fatalf("second verifier prompt must carry the previous findings, got:\n%s", p)
			}
		}
		mu.Unlock()
	}
}
