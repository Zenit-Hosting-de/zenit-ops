package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

func TestOrchestratorExtraCommonParentAndExecDir(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "backend")
	webDir := filepath.Join(root, "frontend")
	nestedA := filepath.Join(root, "apps", "web")
	nestedB := filepath.Join(root, "services", "api")
	explicitHub := filepath.Join(root, "hub-explicit")
	for _, d := range []string{apiDir, webDir, nestedA, nestedB, explicitHub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// Protected parent directory (.zenit-ops) must be rejected.
	protParent := filepath.Join(root, ".zenit-ops")
	protA := filepath.Join(protParent, "svc-a")
	protB := filepath.Join(protParent, "svc-b")
	for _, d := range []string{protA, protB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	missingParent := filepath.Join(root, "does-not-exist-parent")

	t.Run("sibling concrete repos share root", func(t *testing.T) {
		ws := config.Workspace{
			Path: apiDir,
			Layers: []config.LayerConfig{
				{ID: "hub", Name: "Hub", Role: "orchestrator", Path: ""},
				{ID: "hub-dot", Name: "Hub Dot", Role: "controller", Path: "."},
				{ID: "hub-exp", Name: "Hub Explicit", Role: "master", Path: explicitHub},
				{ID: "api", Name: "API", Role: "backend", Path: apiDir},
				{ID: "web", Name: "Web", Role: "frontend", Path: webDir},
			},
		}
		if got := resolveCommonParentDir(ws); got != filepath.Clean(root) {
			t.Fatalf("resolveCommonParentDir = %q, want %q", got, filepath.Clean(root))
		}
		if got := resolveLayerExecDir(ws, ws.Layers[0]); got != filepath.Clean(root) {
			t.Fatalf("resolveLayerExecDir(empty hub path) = %q, want %q", got, filepath.Clean(root))
		}
		if got := resolveLayerExecDir(ws, ws.Layers[1]); got != filepath.Clean(root) {
			t.Fatalf("resolveLayerExecDir(dot hub path) = %q, want %q", got, filepath.Clean(root))
		}
		if got := resolveLayerExecDir(ws, ws.Layers[2]); got != filepath.Clean(explicitHub) {
			t.Fatalf("resolveLayerExecDir(explicit hub path) = %q, want %q", got, filepath.Clean(explicitHub))
		}
		if got := resolveLayerExecDir(ws, ws.Layers[3]); got != filepath.Clean(apiDir) {
			t.Fatalf("resolveLayerExecDir(spoke) = %q, want %q", got, filepath.Clean(apiDir))
		}
	})

	t.Run("nested repos walk up to common ancestor", func(t *testing.T) {
		ws := config.Workspace{
			Path: nestedA,
			Layers: []config.LayerConfig{
				{ID: "web", Role: "frontend", Path: nestedA},
				{ID: "api", Role: "backend", Path: nestedB},
			},
		}
		if got := resolveCommonParentDir(ws); got != filepath.Clean(root) {
			t.Fatalf("resolveCommonParentDir(nested) = %q, want %q", got, filepath.Clean(root))
		}
	})

	t.Run("edge cases return empty", func(t *testing.T) {
		cases := []struct {
			name   string
			layers []config.LayerConfig
		}{
			{
				name: "only orchestrators",
				layers: []config.LayerConfig{
					{ID: "hub1", Role: "orchestrator", Path: apiDir},
					{ID: "hub2", Role: "hub", Path: webDir},
				},
			},
			{
				name: "single concrete layer with orchestrator",
				layers: []config.LayerConfig{
					{ID: "hub", Role: "orchestrator", Path: ""},
					{ID: "api", Role: "backend", Path: apiDir},
				},
			},
			{
				name: "protected common parent",
				layers: []config.LayerConfig{
					{ID: "a", Role: "backend", Path: protA},
					{ID: "b", Role: "frontend", Path: protB},
				},
			},
			{
				name: "filesystem root common parent",
				layers: []config.LayerConfig{
					{ID: "a", Role: "backend", Path: string(filepath.Separator) + "nonexistent-root-a/sub"},
					{ID: "b", Role: "frontend", Path: string(filepath.Separator) + "nonexistent-root-b/sub"},
				},
			},
			{
				name: "nonexistent common parent directory",
				layers: []config.LayerConfig{
					{ID: "a", Role: "backend", Path: filepath.Join(missingParent, "a")},
					{ID: "b", Role: "frontend", Path: filepath.Join(missingParent, "b")},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ws := config.Workspace{Path: root, Layers: tc.layers}
				if got := resolveCommonParentDir(ws); got != "" {
					t.Fatalf("resolveCommonParentDir(%s) = %q, want empty", tc.name, got)
				}
			})
		}
	})

	t.Run("findOrchestratorHubLayer", func(t *testing.T) {
		wsNone := config.Workspace{
			Layers: []config.LayerConfig{
				{ID: "api", Role: "backend"},
				{ID: "web", Role: "frontend"},
			},
		}
		if _, ok := findOrchestratorHubLayer(wsNone); ok {
			t.Fatalf("expected no hub layer")
		}

		wsWithHub := config.Workspace{
			Layers: []config.LayerConfig{
				{ID: "api", Role: "backend"},
				{ID: "ctrl", Name: "Controller", Role: " Controller "},
				{ID: "hub2", Name: "Second Hub", Role: "hub"},
			},
		}
		got, ok := findOrchestratorHubLayer(wsWithHub)
		if !ok || got.ID != "ctrl" {
			t.Fatalf("findOrchestratorHubLayer = (%+v, %v), want ctrl/true", got, ok)
		}
	})
}

func TestOrchestratorExtraBlackboardArtifactAndProtectedPaths(t *testing.T) {
	eng, _ := newTestEngine(t, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: ".", Provider: "scripted"},
	}, &scriptedProvider{handler: func(string, int, providers.RunRequest) (string, error) {
		return "STATUS: DONE", nil
	}})

	// Nil receivers and blank identifiers must not panic or write files.
	var nilEng *Engine
	nilEng.writeBlackboardArtifact("run-1", "plan.json", map[string]string{"k": "v"})
	(&Engine{}).writeBlackboardArtifact("run-1", "plan.json", map[string]string{"k": "v"})
	eng.writeBlackboardArtifact("   ", "plan.json", map[string]string{"k": "v"})
	eng.writeBlackboardArtifact("run-1", "  ", map[string]string{"k": "v"})

	// Unmarshalable payload must be skipped silently.
	eng.writeBlackboardArtifact("run-unmarshalable", "bad.json", map[string]any{"ch": make(chan int)})
	if _, err := os.Stat(filepath.Join(eng.store.DataDir(), "pipelines", "runs", "run-unmarshalable", "bad.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unmarshalable artifact not to be written, stat err=%v", err)
	}

	// Protected relative artifact paths must be blocked.
	protectedNames := []string{
		".env",
		"sub/.env.local",
		"../.git/config",
		".ssh/id_rsa",
		"config.json",
		"nested/server.key",
		"nested/cert.pem",
		".zenit-ops/state.json",
	}
	for _, rel := range protectedNames {
		eng.writeBlackboardArtifact("run-prot", rel, map[string]string{"secret": "nope"})
		full := filepath.Join(eng.store.DataDir(), "pipelines", "runs", "run-prot", filepath.FromSlash(rel))
		if _, err := os.Stat(full); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected protected artifact %q to be blocked, stat err=%v", rel, err)
		}
	}

	// Valid artifact with unsafe runID must be sanitized inside pipelines/runs/.
	rawRunID := "run/../evil id:42"
	sanitizedID := sanitizeFileToken(rawRunID)
	payload := map[string]any{"mode": "zero-llm", "ok": true}
	eng.writeBlackboardArtifact(rawRunID, "artifacts/backend.json", payload)

	writtenPath := filepath.Join(eng.store.DataDir(), "pipelines", "runs", sanitizedID, "artifacts", "backend.json")
	info, err := os.Stat(writtenPath)
	if err != nil {
		t.Fatalf("expected sanitized artifact at %s: %v", writtenPath, err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("artifact file mode = %o, want 600", mode)
	}
	data, err := os.ReadFile(writtenPath)
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("invalid artifact JSON: %v", err)
	}
	if decoded["mode"] != "zero-llm" || decoded["ok"] != true {
		t.Fatalf("unexpected artifact contents: %+v", decoded)
	}

	// buildSmartGraphContext must refuse empty and protected paths.
	tmp := t.TempDir()
	for _, dir := range []string{
		"",
		"   ",
		filepath.Join(tmp, ".git"),
		filepath.Join(tmp, ".env"),
		filepath.Join(tmp, ".zenit-ops"),
	} {
		if got := buildSmartGraphContext(dir, "find handlers", nil); got != "" {
			t.Fatalf("buildSmartGraphContext(%q) = %q, want empty", dir, got)
		}
	}

	// BuildGraphPrePlan must skip codegraph building on protected dirs and on hub dir when concrete layers exist.
	hubDir := filepath.Join(tmp, "hub")
	sshDir := filepath.Join(tmp, ".ssh")
	for _, d := range []string{hubDir, sshDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
		if err := os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatalf("write main.go in %s: %v", d, err)
		}
	}
	plan := BuildGraphPrePlan(config.Workspace{
		Path: hubDir,
		Layers: []config.LayerConfig{
			{ID: "hub", Name: "Hub", Role: "orchestrator", Path: hubDir},
			{ID: "secret", Name: "Secret", Role: "backend", Path: sshDir, DependsOn: []string{"hub"}},
		},
	}, "check guards")
	if plan.Mode != "zero-llm" || len(plan.SelectedLayers) != 2 {
		t.Fatalf("unexpected pre-plan header: %+v", plan)
	}
	if len(plan.Tasks["secret"].FocusFiles) != 0 || plan.Tasks["secret"].RiskScore != 0 {
		t.Fatalf("expected protected layer task to skip graph scan, got %+v", plan.Tasks["secret"])
	}
	if !reflect.DeepEqual(plan.Tasks["secret"].DependsOn, []string{"hub"}) {
		t.Fatalf("expected DependsOn preserved, got %+v", plan.Tasks["secret"].DependsOn)
	}
	if _, err := os.Stat(filepath.Join(sshDir, ".zenit-graph")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no .zenit-graph created in protected dir, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(hubDir, ".zenit-graph")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no .zenit-graph created in hub dir with concrete layers, err=%v", err)
	}
}

func TestOrchestratorExtraPlanPromptAndParsing(t *testing.T) {
	wsDir := t.TempDir()
	longContracts := strings.Repeat("GET /api/v1/übung -> StatusDTO\n", 120)
	if err := os.WriteFile(filepath.Join(wsDir, "CONTRACTS.md"), []byte(longContracts), 0o644); err != nil {
		t.Fatalf("write CONTRACTS.md: %v", err)
	}

	ws := config.Workspace{
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "api", Name: "Backend API", Role: "backend", Triggers: []string{"web"}},
			{ID: "web", Name: "Web UI", Role: "frontend", DependsOn: []string{"api"}},
		},
	}
	base := &OrchestratorPlan{
		Mode:           "zero-llm",
		Rationale:      "base rationale",
		SelectedLayers: []string{"api", "web"},
		Tasks: map[string]PlannedLayerTask{
			"api": {
				LayerID:       "api",
				Subagent:      "builder",
				RiskLevel:     "high",
				FocusFiles:    []string{"internal/api/handler.go"},
				AffectedTests: []string{"internal/api/handler_test.go"},
			},
			"web": {
				LayerID:   "web",
				Subagent:  "frontend-engineer",
				RiskLevel: "low",
				DependsOn: []string{"api"},
			},
		},
	}
	masterSpec := &config.SubagentSpec{
		ID:   "master",
		Body: "  Priorisiere minimale, sichere Diffs.  ",
	}

	prompt := buildOrchestratorPlanPrompt(ws, "Add billing export", base, masterSpec)
	if !utf8.ValidString(prompt) {
		t.Fatalf("expected valid UTF-8 prompt")
	}
	for _, want := range []string{
		"Priorisiere minimale, sichere Diffs.",
		"Add billing export",
		"## Aktuelle Verträge (CONTRACTS.md)",
		"... [gekürzt]",
		"internal/api/handler.go",
		"internal/api/handler_test.go",
		"Planungs-Speed-Regel",
		"## Ausgabeformat",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("plan prompt missing %q:\n%s", want, prompt)
		}
	}

	// Nil outputs on empty, non-JSON, or malformed JSON.
	for _, bad := range []string{"", "   \n  ", "plain text without braces", "```json\n{invalid\n```"} {
		if got := parseOrchestratorPlanOutput(bad, base); got != nil {
			t.Fatalf("parseOrchestratorPlanOutput(%q) = %+v, want nil", bad, got)
		}
	}

	// Multiple fenced blocks: must select the LAST JSON block and avoid mutating base.
	multiFence := "Draft:\n```json\n{\"rationale\":\"first\",\"tasks\":{\"api\":{\"skip\":true}}}\n```\nFinal:\n```json\n{\"rationale\":\"  final rationale  \",\"tasks\":{\"api\":{\"subagent\":\"  sec-eng \",\"subtaskPrompt\":\"  Fix auth  \",\"acceptanceCriteria\":[\"401 on missing token\"],\"dependsOn\":[\"web\"]},\"web\":{\"skip\":true,\"skipReason\":\"  no UI delta  \"},\"ghost\":{\"subtaskPrompt\":\"ignored\"}}}\n```"
	parsed := parseOrchestratorPlanOutput(multiFence, base)
	if parsed == nil {
		t.Fatalf("expected parsed plan, got nil")
	}
	if parsed.Rationale != "final rationale" {
		t.Fatalf("rationale = %q, want %q", parsed.Rationale, "final rationale")
	}
	if !reflect.DeepEqual(parsed.SelectedLayers, []string{"api"}) {
		t.Fatalf("SelectedLayers = %v, want [api]", parsed.SelectedLayers)
	}
	if apiTask := parsed.Tasks["api"]; apiTask.Subagent != "sec-eng" || apiTask.SubtaskPrompt != "Fix auth" ||
		!reflect.DeepEqual(apiTask.AcceptanceCriteria, []string{"401 on missing token"}) ||
		!reflect.DeepEqual(apiTask.DependsOn, []string{"web"}) || apiTask.Skip {
		t.Fatalf("unexpected api task merge: %+v", apiTask)
	}
	if webTask := parsed.Tasks["web"]; !webTask.Skip || webTask.SkipReason != "no UI delta" {
		t.Fatalf("unexpected web task merge: %+v", webTask)
	}
	if _, exists := parsed.Tasks["ghost"]; exists {
		t.Fatalf("unknown layer ID 'ghost' should not be injected into merged tasks")
	}
	if base.Rationale != "base rationale" || base.Tasks["web"].Skip || !reflect.DeepEqual(base.SelectedLayers, []string{"api", "web"}) {
		t.Fatalf("parseOrchestratorPlanOutput mutated base plan: %+v", base)
	}

	// Raw unfenced JSON where all layers are skipped preserves base.SelectedLayers.
	rawAllSkipped := `prefix {"rationale":"nothing to do","tasks":{"api":{"skip":true},"web":{"skip":true}}} suffix`
	allSkipped := parseOrchestratorPlanOutput(rawAllSkipped, base)
	if allSkipped == nil {
		t.Fatalf("expected unfenced JSON to parse")
	}
	if !reflect.DeepEqual(allSkipped.SelectedLayers, base.SelectedLayers) {
		t.Fatalf("all-skipped plan should retain base.SelectedLayers %v, got %v", base.SelectedLayers, allSkipped.SelectedLayers)
	}
	if !allSkipped.Tasks["api"].Skip || !allSkipped.Tasks["web"].Skip {
		t.Fatalf("expected both tasks marked skip=true, got %+v", allSkipped.Tasks)
	}
}

func TestOrchestratorExtraSpokeIsolationNotice(t *testing.T) {
	hub := config.LayerConfig{ID: "hub", Name: "Steuerer", Role: "orchestrator"}
	wsNoHub := config.Workspace{
		Layers: []config.LayerConfig{{ID: "api", Name: "API", Role: "backend"}},
	}
	if got := buildSpokeIsolationNotice(wsNoHub, wsNoHub.Layers[0]); got != "" {
		t.Fatalf("expected empty notice without hub, got %q", got)
	}

	ws := config.Workspace{Layers: []config.LayerConfig{hub}}
	if got := buildSpokeIsolationNotice(ws, hub); got != "" {
		t.Fatalf("expected empty notice for orchestrator role, got %q", got)
	}

	// Fully isolated spoke (empty canRequest)
	isolated := buildSpokeIsolationNotice(ws, config.LayerConfig{ID: "worker", Role: "backend"})
	if !strings.Contains(isolated, "STATUS: BLOCKED") || !strings.Contains(isolated, "hub") {
		t.Fatalf("unexpected isolated spoke notice:\n%s", isolated)
	}

	// Spoke allowing only hub
	hubOnly := buildSpokeIsolationNotice(ws, config.LayerConfig{ID: "api", Role: "backend", CanRequest: []string{"hub"}})
	if !strings.Contains(hubOnly, "VERBOTEN") || !strings.Contains(hubOnly, "TARGET_LAYER: hub") {
		t.Fatalf("unexpected hub-only spoke notice:\n%s", hubOnly)
	}

	// Spoke allowing hub + direct sibling
	hubAndSibling := buildSpokeIsolationNotice(ws, config.LayerConfig{ID: "web", Role: "frontend", CanRequest: []string{"hub", "ui-lib"}})
	if !strings.Contains(hubAndSibling, "AUSSCHLIESSLICH erlaubt zu: `ui-lib`") || !strings.Contains(hubAndSibling, "TARGET_LAYER: hub") {
		t.Fatalf("unexpected hub+sibling spoke notice:\n%s", hubAndSibling)
	}

	// Spoke allowing sibling only (without hub)
	siblingOnly := buildSpokeIsolationNotice(ws, config.LayerConfig{ID: "web", Role: "frontend", CanRequest: []string{"ui-lib"}})
	if !strings.Contains(siblingOnly, "`ui-lib`") || strings.Contains(siblingOnly, "TARGET_LAYER: hub") {
		t.Fatalf("unexpected sibling-only spoke notice:\n%s", siblingOnly)
	}
}

func TestOrchestratorExtraReachableExpectedParents(t *testing.T) {
	layerConfigs := map[string]config.LayerConfig{
		"start":    {ID: "start", Triggers: []string{"b", "a", "start", "unknown"}},
		"a":        {ID: "a", Triggers: []string{"join"}},
		"b":        {ID: "b", Triggers: []string{"skipped"}},
		"skipped":  {ID: "skipped", Triggers: []string{"after-skip"}},
		"join":     {ID: "join", DependsOn: []string{"a", "c", "join", "missing"}},
		"c":        {ID: "c"},
		"rev-only": {ID: "rev-only", DependsOn: []string{"start"}},
		"orphan":   {ID: "orphan", DependsOn: []string{"other"}},
		"other":    {ID: "other"},
	}
	plan := &OrchestratorPlan{
		Tasks: map[string]PlannedLayerTask{
			"skipped": {Skip: true},
			"join":    {DependsOn: []string{"rev-only"}},
		},
	}

	got := computeReachableExpectedParents(layerConfigs, "start", plan)
	want := map[string][]string{
		"a":        {"start"},
		"b":        {"start"},
		"join":     {"a", "rev-only"},
		"rev-only": {"start"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("computeReachableExpectedParents = %#v, want %#v", got, want)
	}
}

func TestOrchestratorExtraVerifierBudgetAndFallback(t *testing.T) {
	t.Run("verifier skipped when budget exhausted and verdicts aggregate", func(t *testing.T) {
		var mu sync.Mutex
		verifierCalled := false
		prov := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				if req.Mode == "verifier" {
					mu.Lock()
					verifierCalled = true
					mu.Unlock()
				}
				return "VERDICT: PASS", nil
			},
		}
		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "api", Name: "API", Role: "backend", Path: ".", Provider: "scripted"},
			{ID: "web", Name: "Web", Role: "frontend", Path: ".", Provider: "scripted"},
			{ID: "docs", Name: "Docs", Role: "docs", Path: ".", Provider: "scripted"},
		}, prov)

		cases := []struct {
			name        string
			findings    []reviewer.Finding
			wantVerdict string
			wantCrit    int
			wantWarn    int
		}{
			{name: "pass", wantVerdict: "PASS"},
			{
				name:        "warn",
				findings:    []reviewer.Finding{{Severity: "warning", Category: "debug", File: "a.go", Message: "fmt.Println"}},
				wantVerdict: "WARN",
				wantWarn:    1,
			},
			{
				name: "changes requested",
				findings: []reviewer.Finding{
					{Severity: "warning", Category: "debug", File: "a.go", Message: "warn"},
					{Severity: "critical", Category: "secret", File: ".env", Message: "secret"},
				},
				wantVerdict: "CHANGES_REQUESTED",
				wantCrit:    1,
				wantWarn:    1,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				runID := "pipe-budget-" + strings.ReplaceAll(tc.name, " ", "-")
				run := &PipelineRun{
					ID:             runID,
					WorkspaceID:    ws.ID,
					Ticket:         "Budget gate test",
					Status:         RunRunning,
					EnableVerifier: true,
					MaxCostUSD:     1.0,
					LayerOrder:     []string{"api", "web", "docs"},
					Layers: map[string]*LayerExecution{
						"api": {
							LayerID:         "api",
							LayerName:       "API",
							Role:            "backend",
							Provider:        "scripted",
							Status:          StateDone,
							ContractChanged: true,
							Summary:         "api done",
							ReviewFindings:  tc.findings,
						},
						"web":  {LayerID: "web", LayerName: "Web", Role: "frontend", Status: StateDone},
						"docs": {LayerID: "docs", LayerName: "Docs", Role: "docs", Status: StateSkipped},
					},
					CreatedAt: time.Now().UTC(),
					UpdatedAt: time.Now().UTC(),
				}
				rt := eng.buildRestoredRuntime(run)
				defer rt.cancel()
				rt.runCostUSD = 1.0 // equals MaxCostUSD -> over budget

				rep := eng.runVerifierAndSynthesize(rt)
				if rep.Verdict != tc.wantVerdict || rep.CriticalFindings != tc.wantCrit || rep.WarningFindings != tc.wantWarn {
					t.Fatalf("unexpected report: %+v", rep)
				}
				if rep.VerifierVerdict != "" {
					t.Fatalf("expected VerifierVerdict empty when budget exhausted, got %q", rep.VerifierVerdict)
				}
				if !reflect.DeepEqual(rep.CompletedLayers, []string{"api", "web"}) ||
					!reflect.DeepEqual(rep.SkippedLayers, []string{"docs"}) ||
					!reflect.DeepEqual(rep.ContractLayers, []string{"api"}) {
					t.Fatalf("unexpected layer lists in report: %+v", rep)
				}
				synthPath := filepath.Join(eng.store.DataDir(), "pipelines", "runs", runID, "synthesis.json")
				if _, err := os.Stat(synthPath); err != nil {
					t.Fatalf("expected synthesis.json written at %s: %v", synthPath, err)
				}
			})
		}
		mu.Lock()
		called := verifierCalled
		mu.Unlock()
		if called {
			t.Fatalf("verifier provider must not be called when MaxCostUSD is reached")
		}
	})

	t.Run("verifier changes requested propagates affected layers", func(t *testing.T) {
		prov := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				if req.Mode != "verifier" {
					t.Fatalf("unexpected mode %q", req.Mode)
				}
				return "VERDICT: CHANGES_REQUESTED\nAFFECTED_LAYERS: api\nMissing validation.", nil
			},
		}
		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "api", Name: "API", Role: "backend", Path: ".", Provider: "scripted"},
			{ID: "web", Name: "Web", Role: "frontend", Path: ".", Provider: "scripted"},
		}, prov)
		run := &PipelineRun{
			ID:             "pipe-verify-fail",
			WorkspaceID:    ws.ID,
			Ticket:         "Verify failure",
			Status:         RunRunning,
			EnableVerifier: true,
			LayerOrder:     []string{"api", "web"},
			Layers: map[string]*LayerExecution{
				"api": {LayerID: "api", LayerName: "API", Role: "backend", Provider: "scripted", Status: StateDone},
				"web": {LayerID: "web", LayerName: "Web", Role: "frontend", Provider: "scripted", Status: StateDone},
			},
		}
		rt := eng.buildRestoredRuntime(run)
		defer rt.cancel()
		rep := eng.runVerifierAndSynthesize(rt)
		if rep.Verdict != "CHANGES_REQUESTED" || rep.VerifierVerdict != "CHANGES_REQUESTED" {
			t.Fatalf("expected CHANGES_REQUESTED verdict, got %+v", rep)
		}
		if !reflect.DeepEqual(rep.AffectedLayers, []string{"api"}) {
			t.Fatalf("AffectedLayers = %v, want [api]", rep.AffectedLayers)
		}
	})

	t.Run("runOrchestratorPlan fallback and cancel cases", func(t *testing.T) {
		var mu sync.Mutex
		calls := 0
		mode := "error"
		prov := &scriptedProvider{
			handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
				mu.Lock()
				calls++
				curMode := mode
				mu.Unlock()
				switch curMode {
				case "error":
					return "partial planner output", errors.New("provider boom")
				case "bad-json":
					return "not valid json at all", nil
				default:
					return "```json\n{\"rationale\":\"hybrid ok\",\"tasks\":{\"api\":{\"subtaskPrompt\":\"do work\"}}}\n```", nil
				}
			},
		}
		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "api", Name: "API", Role: "backend", Path: ".", Provider: "scripted"},
		}, prov)

		makeRT := func(id, startLayer string, autoPlan bool, wsOverride *config.Workspace) *runRuntime {
			run := &PipelineRun{
				ID:          id,
				WorkspaceID: ws.ID,
				Ticket:      "Plan test",
				StartLayer:  startLayer,
				AutoPlan:    autoPlan,
				Status:      RunRunning,
				LayerOrder:  []string{"api"},
				Layers:      map[string]*LayerExecution{"api": {LayerID: "api", LayerName: "API"}},
			}
			rt := eng.buildRestoredRuntime(run)
			if wsOverride != nil {
				rt.workspace = *wsOverride
			}
			return rt
		}

		// 1. AutoPlan=false skips provider entirely.
		rtNoAuto := makeRT("pipe-plan-noauto", "api", false, nil)
		defer rtNoAuto.cancel()
		if p := eng.runOrchestratorPlan(rtNoAuto); p == nil || p.Mode != "zero-llm" {
			t.Fatalf("expected zero-llm plan for AutoPlan=false, got %+v", p)
		}
		if calls != 0 {
			t.Fatalf("provider should not be called when AutoPlan=false")
		}

		// 2. Unregistered provider falls back to zero-llm.
		wsMissingProv := ws
		wsMissingProv.DefaultProvider = "nonexistent-provider"
		rtMissing := makeRT("pipe-plan-missing", "api", true, &wsMissingProv)
		defer rtMissing.cancel()
		if p := eng.runOrchestratorPlan(rtMissing); p == nil || p.Mode != "zero-llm" {
			t.Fatalf("expected zero-llm fallback on missing provider, got %+v", p)
		}
		if _, err := os.Stat(filepath.Join(eng.store.DataDir(), "pipelines", "runs", "pipe-plan-missing", "plan.json")); err != nil {
			t.Fatalf("expected fallback plan.json written: %v", err)
		}

		// 3. Provider error falls back to zero-llm and records fallback telemetry cost.
		rtErr := makeRT("pipe-plan-err", "api", true, nil)
		defer rtErr.cancel()
		pErr := eng.runOrchestratorPlan(rtErr)
		if pErr == nil || pErr.Mode != "zero-llm" {
			t.Fatalf("expected zero-llm fallback on provider error, got %+v", pErr)
		}
		if rtErr.runCostUSD <= 0 {
			t.Fatalf("expected fallback telemetry cost recorded on partial output, got %v", rtErr.runCostUSD)
		}

		// 4. Invalid JSON falls back to zero-llm.
		mu.Lock()
		mode = "bad-json"
		mu.Unlock()
		rtBadJSON := makeRT("pipe-plan-badjson", "api", true, nil)
		defer rtBadJSON.cancel()
		if p := eng.runOrchestratorPlan(rtBadJSON); p == nil || p.Mode != "zero-llm" {
			t.Fatalf("expected zero-llm fallback on bad JSON, got %+v", p)
		}

		// 5. Cancelled context returns nil.
		mu.Lock()
		mode = "ok"
		mu.Unlock()
		rtCancel := makeRT("pipe-plan-cancel", "api", true, nil)
		rtCancel.cancel()
		if p := eng.runOrchestratorPlan(rtCancel); p != nil {
			t.Fatalf("expected nil plan when runCtx is cancelled, got %+v", p)
		}

		// 6. Empty workspace DefaultProvider falls back to startLayer provider.
		wsNoDefault := ws
		wsNoDefault.DefaultProvider = ""
		rtLayerProv := makeRT("pipe-plan-layerprov", "api", true, &wsNoDefault)
		defer rtLayerProv.cancel()
		pOK := eng.runOrchestratorPlan(rtLayerProv)
		if pOK == nil || pOK.Mode != "hybrid-llm" || pOK.Rationale != "hybrid ok" {
			t.Fatalf("expected hybrid-llm plan using startLayer provider, got %+v", pOK)
		}
	})
}

func TestOrchestratorExtraGitRefDiffGateAndVerdictErrors(t *testing.T) {
	t.Run("isSafeGitRef", func(t *testing.T) {
		safeRefs := []string{"main", "origin/feature/abc-123", "v1.2.3", "HEAD~1"}
		for _, ref := range safeRefs {
			if !isSafeGitRef(ref) {
				t.Fatalf("expected %q to be safe git ref", ref)
			}
		}
		unsafeRefs := []string{"", "-p", "--exec=sh", "bad ref", "bad\nref", "bad\tref", "bad\x7fref"}
		for _, ref := range unsafeRefs {
			if isSafeGitRef(ref) {
				t.Fatalf("expected %q to be rejected as unsafe git ref", ref)
			}
		}
	})

	t.Run("loadGraphCached rejects blank and dot dirs", func(t *testing.T) {
		for _, dir := range []string{"", "   ", "."} {
			if _, err := loadGraphCached(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("loadGraphCached(%q) err = %v, want os.ErrNotExist", dir, err)
			}
		}
	})

	t.Run("runLayerDiffGate and gitDiffRange", func(t *testing.T) {
		if safe, findings := runLayerDiffGate(context.Background(), "   ", "api"); !safe || findings != nil {
			t.Fatalf("empty execDir = (%v, %+v), want (true, nil)", safe, findings)
		}
		nonRepo := t.TempDir()
		if safe, findings := runLayerDiffGate(context.Background(), nonRepo, "api", "--bad-ref"); !safe || findings == nil || len(findings) != 0 {
			t.Fatalf("non-repo execDir = (%v, %+v), want (true, [])", safe, findings)
		}
		if diff := gitDiffRange(context.Background(), nonRepo, "main"); diff != "" {
			t.Fatalf("expected empty diff in non-repo, got %q", diff)
		}

		repo := t.TempDir()
		runGit := func(args ...string) {
			cmd := gitCmd(context.Background(), repo, args...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v (%s)", args, err, string(out))
			}
		}
		runGit("init", "-b", "main")
		runGit("config", "user.email", "test@zenit.local")
		runGit("config", "user.name", "Zenit Test")
		file := filepath.Join(repo, "app.go")
		if err := os.WriteFile(file, []byte("package app\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-m", "base")
		runGit("checkout", "-b", "feat")
		if err := os.WriteFile(file, []byte("package app\nfunc Hello() string { return \"hi\" }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-m", "add hello")

		diff := gitDiffRange(context.Background(), repo, "main")
		if !strings.Contains(diff, "+func Hello()") {
			t.Fatalf("expected branch diff to contain added function, got:\n%s", diff)
		}
	})

	t.Run("parseVerifierVerdict", func(t *testing.T) {
		cases := []struct {
			out  string
			want string
		}{
			{"", ""},
			{"   \n ", ""},
			{"### VERDICT: FAIL\nFix tests.", "CHANGES_REQUESTED"},
			{"> STATUS: FAILED", "CHANGES_REQUESTED"},
			{"- STATUS: CHANGES_REQUESTED", "CHANGES_REQUESTED"},
			{"**VERDICT: OK**", "PASS"},
			{"`VERDICT: APPROVED`", "PASS"},
			{"VERDICT: PASS\nVERDICT: CHANGES_REQUESTED mentioned later", "PASS"},
			{"Looks good. Keine CHANGES_REQUESTED gefunden.", "PASS"},
			{"Found bug: CHANGES_REQUESTED", "CHANGES_REQUESTED"},
			{"Everything looks clean.", "PASS"},
		}
		for _, tc := range cases {
			if got := parseVerifierVerdict(tc.out); got != tc.want {
				t.Fatalf("parseVerifierVerdict(%q) = %q, want %q", tc.out, got, tc.want)
			}
		}
	})

	t.Run("parseVerifierAffectedLayers", func(t *testing.T) {
		layers := map[string]*LayerExecution{
			"backend":  {LayerID: "backend", LayerName: "Backend API"},
			"frontend": {LayerID: "frontend", LayerName: "Frontend Web"},
			"zenit-ui": {LayerID: "zenit-ui", LayerName: "Zenit UI"},
		}
		if got := parseVerifierAffectedLayers("", layers); got != nil {
			t.Fatalf("expected nil for empty output, got %v", got)
		}
		if got := parseVerifierAffectedLayers("AFFECTED_LAYERS: backend", nil); got != nil {
			t.Fatalf("expected nil for empty layers map, got %v", got)
		}
		out := "> AFFECTED_LAYERS: `backend`; unknown | (frontend) backend\n- AFFECTED_LAYERS: \"Zenit UI\", [frontend]"
		got := parseVerifierAffectedLayers(out, layers)
		want := []string{"backend", "frontend", "zenit-ui"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("parseVerifierAffectedLayers = %v, want %v", got, want)
		}
	})
}
