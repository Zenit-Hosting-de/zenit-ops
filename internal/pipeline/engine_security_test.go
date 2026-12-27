package pipeline

import (
	"slices"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestEngineSecurityRefreshActiveLayersSkipsNilEntries(t *testing.T) {
	rt := &runRuntime{
		run: &PipelineRun{
			LayerOrder: []string{
				"nil-entry",
				"missing-entry",
				"planning",
				"running",
				"hook",
				"queued",
				"waiting",
				"approval",
				"done",
				"failed",
			},
			Layers: map[string]*LayerExecution{
				"nil-entry": nil,
				"planning":  {LayerID: "planning", Status: StatePlanning},
				"running":   {LayerID: "running", Status: StateRunning},
				"hook":      {LayerID: "hook", Status: StateHookRunning},
				"queued":    {LayerID: "queued", Status: StateQueued},
				"waiting":   {LayerID: "waiting", Status: StateWaitingUpstream},
				"approval":  {LayerID: "approval", Status: StateAwaitingApproval},
				"done":      {LayerID: "done", Status: StateDone},
				"failed":    {LayerID: "failed", Status: StateFailed},
			},
		},
	}

	refreshActiveLayersLocked(rt)

	want := []string{"planning", "running", "hook", "queued"}
	if !slices.Equal(rt.run.ActiveLayers, want) {
		t.Fatalf("refreshActiveLayersLocked() = %v, want %v", rt.run.ActiveLayers, want)
	}

	// Ensure AbortAllActive calling refreshActiveLayersLocked and cloneRun with both a missing
	// LayerOrder entry and a literal nil value in Layers does not panic.
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: DONE", nil
		},
	}
	layers := []config.LayerConfig{
		{ID: "only", Name: "Only", Provider: "scripted"},
	}
	eng, ws := newTestEngine(t, layers, sp)
	seeded := seedControlRun(eng, ws, "pipe-sec-abort-nil", RunRunning, layers)
	eng.mu.Lock()
	seeded.run.LayerOrder = append(seeded.run.LayerOrder, "nil-layer", "missing-layer")
	seeded.run.Layers["nil-layer"] = nil
	seeded.run.Layers["only"].Status = StateRunning
	cloned := cloneRun(seeded.run)
	eng.mu.Unlock()

	if _, hasNil := cloned.Layers["nil-layer"]; hasNil {
		t.Fatalf("cloneRun() retained nil layer entry in Layers: %+v", cloned.Layers)
	}
	if cloned.Layers["only"] == nil || cloned.Layers["only"].LayerID != "only" {
		t.Fatalf("cloneRun() did not preserve non-nil layer entry: %+v", cloned.Layers)
	}

	if got := eng.AbortAllActive(); got != 1 {
		t.Fatalf("AbortAllActive() = %d, want 1", got)
	}
	eng.mu.Lock()
	activeAfter := slices.Clone(seeded.run.ActiveLayers)
	eng.mu.Unlock()
	if len(activeAfter) != 0 {
		t.Fatalf("expected no active layers after AbortAllActive, got %v", activeAfter)
	}
}

func TestEngineSecurityReadOnlyEphemeralPaths(t *testing.T) {
	sensitive := []string{
		".agent/AGENTS.md",
		".agent/rules/01-policy.md",
		"sub/.agent/hooks.json",
		".claude/settings.json",
		".cursor/rules/default.mdc",
		"bin/zenit-ops",
		"app/bin/run.sh",
		"dist/index.js",
		"frontend/dist/main.js",
		"obj/debug/net8.0/app.dll",
		"node_modules/pkg/index.js",
		"state/../.agent/AGENTS.md",
		"logs/../src/main.go",
		"sub/state/../.claude/settings.json",
		"foo/coverage/../../dist/app.js",
	}
	for _, p := range sensitive {
		if isEphemeralReadOnlyPath(p) {
			t.Fatalf("expected sensitive path %q NOT to be exempted as ephemeral", p)
		}
	}

	ephemeral := []string{
		"",
		"   ",
		".",
		"./",
		"HANDOFF.md",
		"CONTRACTS.md",
		".DS_Store",
		"Thumbs.db",
		"state/runtime.json",
		"logs/app.out",
		"work.tmp",
		"debug.log",
		"trace.jsonl",
		"app.pid",
		"old.bak",
		".zenit-graph/index.json",
		".angular/cache/item",
		".cache/data",
		"coverage/lcov.info",
		"testresults/report.xml",
	}
	for _, p := range ephemeral {
		if !isEphemeralReadOnlyPath(p) {
			t.Fatalf("expected ephemeral path %q to remain exempted", p)
		}
	}

	after := map[string]string{
		".agent/AGENTS.md":          "M",
		".claude/settings.json":     "??",
		".cursor/rules.md":          "M",
		"bin/evil":                  "??",
		"dist/bundle.js":            "M",
		"obj/debug/app.dll":         "??",
		"node_modules/pkg/index.js": "M",
		"state/../.agent/AGENTS.md": "M",
		"state/runtime.json":        "M",
		"logs/debug.log":            "??",
		".zenit-graph/cache.json":   "M",
		"work.tmp":                  "??",
	}
	violations := diffPipelineDirtySnapshots(map[string]string{}, after)
	want := []string{
		".agent/AGENTS.md",
		".claude/settings.json",
		".cursor/rules.md",
		"bin/evil",
		"dist/bundle.js",
		"node_modules/pkg/index.js",
		"obj/debug/app.dll",
		"state/../.agent/AGENTS.md",
	}
	if strings.Join(violations, ",") != strings.Join(want, ",") {
		t.Fatalf("unexpected read-only violations: got=%v want=%v", violations, want)
	}
}
