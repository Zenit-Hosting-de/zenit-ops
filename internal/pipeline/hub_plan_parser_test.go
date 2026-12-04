package pipeline

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func makeTestHubBasePlan() *OrchestratorPlan {
	layers := []string{"steuerer", "backend", "frontend", "daemon", "zenit-ui"}
	tasks := make(map[string]PlannedLayerTask, len(layers))
	for _, id := range layers {
		tasks[id] = PlannedLayerTask{LayerID: id}
	}
	return &OrchestratorPlan{
		Mode:           "zero-llm",
		SelectedLayers: layers,
		Tasks:          tasks,
		GeneratedAt:    time.Now().UTC(),
	}
}

func TestParseHubDispatchPlan_ProseBracesAndStatusSummary(t *testing.T) {
	base := makeTestHubBasePlan()

	raw := `Ich habe /api/v1/nodes/{id} und /api/v1/servers/{serverId} read-only analysiert.
Hinweis: { ungeschlossene Klammer im Fließtext vor dem JSON.

{
  "rationale": "Backend + Daemon + Frontend prüfen; zenit-ui unverändert",
  "tasks": {
    "backend": {
      "subtaskPrompt": "Prüfe /api/v1/nodes/{id} Handler",
      "acceptance": ["Unit-Tests grün", "Contract unverändert"],
      "files": ["internal/api/nodes.go", "internal/api/nodes_test.go"],
      "skip": false
    },
    "frontend": {
      "prompt": "Dashboard-Status prüfen",
      "acceptance": "Status-Badge korrekt",
      "depends_on": ["backend"],
      "skip": false
    },
    "daemon": {
      "task": "Heartbeat-Client verifizieren",
      "skip": false
    },
    "zenit-ui": {
      "skip": true,
      "reason": "Keine UI-Bibliotheksänderung nötig"
    }
  }
}

STATUS: DONE
SUMMARY: Plan verteilt an {backend, frontend, daemon}; zenit-ui übersprungen.`

	parsed := parseHubDispatchPlan(raw, base)
	if parsed == nil {
		t.Fatalf("expected valid parsed plan, got nil")
	}
	if !extractHubDispatchHasTasks(raw) {
		t.Fatalf("expected extractHubDispatchHasTasks to return true")
	}
	if parsed.Rationale != "Backend + Daemon + Frontend prüfen; zenit-ui unverändert" {
		t.Fatalf("unexpected rationale: %q", parsed.Rationale)
	}

	be := parsed.Tasks["backend"]
	if be.SubtaskPrompt != "Prüfe /api/v1/nodes/{id} Handler" {
		t.Fatalf("unexpected backend prompt: %q", be.SubtaskPrompt)
	}
	if !reflect.DeepEqual(be.AcceptanceCriteria, []string{"Unit-Tests grün", "Contract unverändert"}) {
		t.Fatalf("unexpected backend acceptance: %#v", be.AcceptanceCriteria)
	}
	if !reflect.DeepEqual(be.FocusFiles, []string{"internal/api/nodes.go", "internal/api/nodes_test.go"}) {
		t.Fatalf("unexpected backend focusFiles: %#v", be.FocusFiles)
	}

	fe := parsed.Tasks["frontend"]
	if fe.SubtaskPrompt != "Dashboard-Status prüfen" {
		t.Fatalf("unexpected frontend prompt: %q", fe.SubtaskPrompt)
	}
	if !reflect.DeepEqual(fe.AcceptanceCriteria, []string{"Status-Badge korrekt"}) {
		t.Fatalf("unexpected frontend acceptance: %#v", fe.AcceptanceCriteria)
	}
	if !reflect.DeepEqual(fe.DependsOn, []string{"backend"}) {
		t.Fatalf("unexpected frontend dependsOn: %#v", fe.DependsOn)
	}

	ui := parsed.Tasks["zenit-ui"]
	if !ui.Skip || ui.SkipReason != "Keine UI-Bibliotheksänderung nötig" {
		t.Fatalf("expected zenit-ui skipped with reason, got %+v", ui)
	}
}

func TestParseHubDispatchPlan_MultipleCodeFencesSelectsValidPlanBlock(t *testing.T) {
	base := makeTestHubBasePlan()

	raw := "Analyse-Beispiel der aktuellen API-Antwort:\n" +
		"```json\n" +
		"{\"status\": \"ok\", \"nodes\": [{\"id\": \"n1\"}]}\n" +
		"```\n\n" +
		"Verteilungsplan:\n" +
		"```JSON\n" +
		"{\n" +
		"  \"rationale\": \"Nur Backend und Daemon betroffen\",\n" +
		"  \"tasks\": {\n" +
		"    \"backend\": {\"subtaskPrompt\": \"API prüfen\", \"acceptanceCriteria\": [\"go test grün\"]},\n" +
		"    \"daemon\": {\"subtaskPrompt\": \"Client prüfen\"},\n" +
		"    \"frontend\": {\"skip\": true, \"skipReason\": \"Kein Frontend-Bezug\"},\n" +
		"    \"zenit-ui\": {\"skip\": true, \"skipReason\": \"Kein UI-Bezug\"}\n" +
		"  }\n" +
		"}\n" +
		"```\n\n" +
		"Abschließendes Diagnose-Snippet:\n" +
		"```\n" +
		"{\"checked\": true, \"warnings\": 0}\n" +
		"```\n" +
		"STATUS: DONE\n" +
		"SUMMARY: Plan erfolgreich erstellt.\n"

	parsed := parseHubDispatchPlan(raw, base)
	if parsed == nil {
		t.Fatalf("expected valid plan from middle JSON fence, got nil")
	}
	if parsed.Tasks["backend"].SubtaskPrompt != "API prüfen" {
		t.Fatalf("unexpected backend prompt: %q", parsed.Tasks["backend"].SubtaskPrompt)
	}
	if !parsed.Tasks["frontend"].Skip || !parsed.Tasks["zenit-ui"].Skip {
		t.Fatalf("expected frontend and zenit-ui skipped, got fe=%+v ui=%+v", parsed.Tasks["frontend"], parsed.Tasks["zenit-ui"])
	}
	if parsed.Tasks["daemon"].Skip {
		t.Fatalf("expected daemon not skipped")
	}
}

func TestParseHubDispatchPlan_TopLevelSchemaVariants(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "layers_map",
			raw: "```\n" + `{
  "summary": "Aufteilung über layers-Key",
  "layers": {
    "backend": {"instructions": "Handler anpassen", "acceptance": ["API ok"], "files": ["api.go"]},
    "zenit-ui": {"skip": true, "skip_reason": "Unverändert"}
  }
}` + "\n```\nSTATUS: DONE\nSUMMARY: ok",
		},
		{
			name: "delegations_array",
			raw: "```json\n" + `{
  "reasoning": "Aufteilung über delegations-Array",
  "delegations": [
    {"target": "backend", "description": "Handler anpassen", "acceptance": ["API ok"], "targetFiles": ["api.go"]},
    {"target": "zenit-ui", "status": "skipped", "reason": "Unverändert"}
  ]
}` + "\n```\nSTATUS: DONE",
		},
		{
			name: "plan_wrapper_with_tasks",
			raw: "```json\n" + `{
  "plan": {
    "rationale": "Verschachtelter plan.tasks Wrapper",
    "tasks": {
      "backend": {"subtask_prompt": "Handler anpassen", "acceptance_criteria": ["API ok"], "focus_files": ["api.go"]},
      "zenit-ui": {"skip": true, "skipReason": "Unverändert"}
    }
  }
}` + "\n```\nSTATUS: DONE",
		},
		{
			name: "plan_flat_map",
			raw: "```json\n" + `{
  "rationale": "Flache plan-Map",
  "plan": {
    "backend": {"prompt": "Handler anpassen", "acceptance": ["API ok"], "files": ["api.go"]},
    "zenit-ui": {"skipped": true, "reason": "Unverändert"}
  }
}` + "\n```\nSTATUS: DONE",
		},
		{
			name: "direct_top_level_layer_map",
			raw: "```json\n" + `{
  "rationale": "Direkte Layer-Keys auf Top-Level",
  "backend": {"prompt": "Handler anpassen", "acceptance": ["API ok"], "files": ["api.go"]},
  "zenit-ui": {"skip": true, "skipReason": "Unverändert"}
}` + "\n```\nSTATUS: DONE",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := makeTestHubBasePlan()
			parsed := parseHubDispatchPlan(tc.raw, base)
			if parsed == nil {
				t.Fatalf("expected parsed plan for variant %s, got nil", tc.name)
			}
			be := parsed.Tasks["backend"]
			if be.SubtaskPrompt != "Handler anpassen" {
				t.Fatalf("variant %s: unexpected backend prompt %q", tc.name, be.SubtaskPrompt)
			}
			if !reflect.DeepEqual(be.AcceptanceCriteria, []string{"API ok"}) {
				t.Fatalf("variant %s: unexpected backend acceptance %#v", tc.name, be.AcceptanceCriteria)
			}
			if !reflect.DeepEqual(be.FocusFiles, []string{"api.go"}) {
				t.Fatalf("variant %s: unexpected backend focusFiles %#v", tc.name, be.FocusFiles)
			}
			ui := parsed.Tasks["zenit-ui"]
			if !ui.Skip || ui.SkipReason != "Unverändert" {
				t.Fatalf("variant %s: expected zenit-ui skipped with reason, got %+v", tc.name, ui)
			}
		})
	}
}

func TestParseHubDispatchPlan_InvalidAndUnrelatedOutputsReturnNil(t *testing.T) {
	base := makeTestHubBasePlan()

	cases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "plain_prose", raw: "Keine JSON-Ausgabe.\nSTATUS: DONE\nSUMMARY: fertig"},
		{name: "unrelated_json", raw: "```json\n{\"status\": \"ok\", \"count\": 3}\n```\nSTATUS: DONE"},
		{name: "empty_tasks", raw: "```json\n{\"rationale\": \"leer\", \"tasks\": {}}\n```\nSTATUS: DONE"},
		{name: "unknown_layers_only", raw: "```json\n{\"tasks\": {\"nonexistent\": {\"subtaskPrompt\": \"x\"}}}\n```\nSTATUS: DONE"},
		{name: "malformed_json", raw: "```json\n{\"tasks\": {\"backend\": {\"subtaskPrompt\": \"unterminated}\n```"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseHubDispatchPlan(tc.raw, base); got != nil {
				t.Fatalf("expected nil for %s, got %+v", tc.name, got)
			}
		})
	}
}

func TestSteuererHubEngine_AcceptsAlternativeSchemaPlanWithoutFallbackWarning(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")
	for i := range layers {
		layers[i].RequireApproval = false
	}

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "steuerer" {
				return "Read-Only Analyse über /api/v1/nodes/{id} abgeschlossen.\n" +
					"```json\n" +
					"{\n" +
					"  \"rationale\": \"Delegation an Backend, Frontend und Daemon; ui-lib überspringen\",\n" +
					"  \"delegations\": [\n" +
					"    {\"layer\": \"backend\", \"prompt\": \"Backend-Endpunkte prüfen\", \"acceptance\": [\"Handler getestet\"], \"files\": [\"internal/nodes.go\"]},\n" +
					"    {\"layer\": \"frontend\", \"prompt\": \"Frontend-Ansicht prüfen\", \"acceptance\": [\"UI aktuell\"]},\n" +
					"    {\"layer\": \"daemon\", \"prompt\": \"Daemon-Sync prüfen\", \"acceptance\": [\"Reconnect ok\"]},\n" +
					"    {\"layer\": \"ui-lib\", \"skip\": true, \"reason\": \"Keine neuen Design-Tokens\"}\n" +
					"  ]\n" +
					"}\n" +
					"```\n" +
					"STATUS: DONE\n" +
					"SUMMARY: Verteilungsplan erfolgreich an 3 Repos delegiert; ui-lib übersprungen.\n", nil
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " erledigt.", nil
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Node-Synchronisation prüfen",
		AutoPlan:   true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

	if final.HubView == nil {
		t.Fatalf("expected HubView on orchestrator run")
	}
	if strings.TrimSpace(final.HubView.ParseWarning) != "" {
		t.Fatalf("expected empty ParseWarning, got %q", final.HubView.ParseWarning)
	}
	if final.Layers["ui-lib"].Status != StateSkipped {
		t.Fatalf("expected ui-lib StateSkipped, got %s", final.Layers["ui-lib"].Status)
	}
	if final.Layers["backend"].SubtaskPrompt != "Backend-Endpunkte prüfen" {
		t.Fatalf("unexpected backend SubtaskPrompt: %q", final.Layers["backend"].SubtaskPrompt)
	}
	if !reflect.DeepEqual(final.Layers["backend"].AcceptanceCriteria, []string{"Handler getestet"}) {
		t.Fatalf("unexpected backend AcceptanceCriteria: %#v", final.Layers["backend"].AcceptanceCriteria)
	}
	for _, id := range []string{"backend", "frontend", "daemon"} {
		if final.Layers[id].Status != StateDone {
			t.Fatalf("expected %s StateDone, got %s", id, final.Layers[id].Status)
		}
	}
}
