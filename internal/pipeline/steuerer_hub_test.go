package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func waitForRunStatus(t *testing.T, eng *Engine, wsID, runID string, want RunStatus, timeout time.Duration) *PipelineRun {
	t.Helper()
	_ = wsID
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if r, ok := eng.GetRun(runID); ok && r.Status == want {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, _ := eng.GetRun(runID)
	t.Fatalf("timed out waiting for run %s status %s (last=%+v)", runID, want, r)
	return nil
}

func makeSteuererHubTestLayers(t *testing.T, hubPath string) (string, []config.LayerConfig) {
	t.Helper()
	hostingDir := t.TempDir()
	backendDir := filepath.Join(hostingDir, "backend")
	frontendDir := filepath.Join(hostingDir, "frontend")
	daemonDir := filepath.Join(hostingDir, "zenitd")
	uiDir := filepath.Join(hostingDir, "zenit-ui")
	for _, d := range []string{backendDir, frontendDir, daemonDir, uiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll %s: %v", d, err)
		}
	}
	layers := SteuererHubPresetLayers(hubPath, backendDir, frontendDir, uiDir, daemonDir)
	for i := range layers {
		layers[i].Provider = "scripted"
		layers[i].UseWorktree = false
		layers[i].PostHook = ""
	}
	return hostingDir, layers
}

func TestSteuererHubSelectiveDispatchAndPromptInjection(t *testing.T) {
	hostingDir, layers := makeSteuererHubTestLayers(t, "")

	var mu sync.Mutex
	capturedReqs := make(map[string]providers.RunRequest)
	masterCalls := 0

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			if req.AgentName == "master" {
				masterCalls++
			}
			capturedReqs[layerID] = req
			mu.Unlock()

			if layerID == "steuerer" {
				return "Analysiere alle 4 Repos read-only...\n" +
					"```json\n" +
					"{\n" +
					"  \"rationale\": \"Prüfe zenitd Integration über Backend, Daemon und Frontend; zenit-ui unverändert\",\n" +
					"  \"tasks\": {\n" +
					"    \"backend\": { \"subtaskPrompt\": \"Prüfe /api/v1/nodes Endpunkte für zenitd\", \"acceptanceCriteria\": [\"Node-Heartbeat-Schema passt\"], \"skip\": false },\n" +
					"    \"frontend\": { \"subtaskPrompt\": \"Prüfe Node-Status-Anzeige im Dashboard\", \"acceptanceCriteria\": [\"Status-Badge aktuell\"], \"skip\": false },\n" +
					"    \"daemon\": { \"subtaskPrompt\": \"Prüfe zenitd Heartbeat-Client gegen Backend\", \"acceptanceCriteria\": [\"Reconnect & Auth ok\"], \"skip\": false },\n" +
					"    \"zenit-ui\": { \"subtaskPrompt\": \"\", \"skip\": true, \"skipReason\": \"Keine neuen Design-System-Komponenten benötigt\" }\n" +
					"  }\n" +
					"}\n" +
					"```\n" +
					"STATUS: DONE\n" +
					"SUMMARY: Aufgaben an backend, frontend und daemon verteilt; zenit-ui übersprungen.", nil
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " erfolgreich geprüft.", nil
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Überprüfe die zenitd Integration",
		AutoPlan:   true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

	mu.Lock()
	defer mu.Unlock()

	if masterCalls != 0 {
		t.Fatalf("expected 0 hidden master LLM calls when starting at live Steuerer Hub, got %d", masterCalls)
	}
	hubReq, ok := capturedReqs["steuerer"]
	if !ok {
		t.Fatalf("steuerer was never executed")
	}
	if !hubReq.ReadOnly {
		t.Fatalf("expected steuerer to run strictly ReadOnly")
	}
	if filepath.Clean(hubReq.WorkspacePath) != filepath.Clean(hostingDir) {
		t.Fatalf("expected steuerer WorkspacePath=%q (common parent dir), got %q", hostingDir, hubReq.WorkspacePath)
	}
	if !strings.Contains(hubReq.Prompt, "Steuerer-Hub") || !strings.Contains(hubReq.Prompt, "zenitd") {
		t.Fatalf("expected Hub context with sibling repo paths in steuerer prompt")
	}

	// Verify selective skip + focused prompts + isolation notices on spokes
	if final.Layers["zenit-ui"].Status != StateSkipped {
		t.Fatalf("expected zenit-ui StateSkipped, got %s", final.Layers["zenit-ui"].Status)
	}
	if _, ranUI := capturedReqs["zenit-ui"]; ranUI {
		t.Fatalf("zenit-ui must not execute when skipped by steuerer")
	}
	for _, id := range []string{"backend", "frontend", "daemon"} {
		if final.Layers[id].Status != StateDone {
			t.Fatalf("expected %s StateDone, got %s", id, final.Layers[id].Status)
		}
		req, ran := capturedReqs[id]
		if !ran {
			t.Fatalf("expected %s to run", id)
		}
		if !strings.Contains(req.Prompt, "Hub-and-Spoke Isolationsregel") {
			t.Fatalf("expected Hub-and-Spoke isolation notice in %s prompt", id)
		}
	}
	if !strings.Contains(capturedReqs["daemon"].Prompt, "Prüfe zenitd Heartbeat-Client gegen Backend") {
		t.Fatalf("expected steuerer subtaskPrompt injected into daemon prompt")
	}
	if final.Plan == nil || final.Plan.Mode != "steuerer-hub" {
		t.Fatalf("expected Plan.Mode=steuerer-hub, got %+v", final.Plan)
	}

	// ReviewRun must skip read-only steuerer Hub layer
	rev, err := eng.ReviewRun(context.Background(), ws.ID, run.ID)
	if err != nil {
		t.Fatalf("ReviewRun: %v", err)
	}
	for _, lr := range rev.Layers {
		if lr.LayerID == "steuerer" {
			t.Fatalf("ReviewRun must exclude read-only steuerer hub layer")
		}
	}
}

func TestSteuererHubStrictIsolationRejectsDirectDaemonToBackend(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			switch layerID {
			case "steuerer":
				return "```json\n" +
					"{\"tasks\": {\"backend\": {\"skip\": true}, \"frontend\": {\"skip\": true}, \"zenit-ui\": {\"skip\": true}, \"daemon\": {\"subtaskPrompt\": \"Check zenitd\", \"skip\": false}}}\n" +
					"```\nSTATUS: DONE\nSUMMARY: Nur daemon prüfen.", nil
			case "daemon":
				// Forbidden direct spoke-to-spoke call!
				return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: backend\nREQUEST: Bitte direkt API ändern", nil
			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Isolations-Test daemon -> backend",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunFailed, 5*time.Second)
	if final.Layers["daemon"].Status != StateFailed {
		t.Fatalf("expected daemon StateFailed, got %s", final.Layers["daemon"].Status)
	}
	if !strings.Contains(final.Layers["daemon"].LastError, "nicht erlaubt") {
		t.Fatalf("expected canRequest rejection error, got %q", final.Layers["daemon"].LastError)
	}
}

func TestSteuererHubMediatedDelegationDaemonViaSteuererToBackend(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")

	var mu sync.Mutex
	sequence := []string{}

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			mu.Lock()
			sequence = append(sequence, layerID)
			mu.Unlock()

			switch layerID {
			case "steuerer":
				switch callNum {
				case 1:
					// Initial dispatch: only daemon runs first
					return "```json\n" +
						"{\"tasks\": {\"backend\": {\"skip\": true}, \"frontend\": {\"skip\": true}, \"zenit-ui\": {\"skip\": true}, \"daemon\": {\"subtaskPrompt\": \"Prüfe zenitd Protokoll\", \"skip\": false}}}\n" +
						"```\nSTATUS: DONE\nSUMMARY: Starte daemon-Prüfung.", nil
				case 2:
					// Woken by daemon NEEDS_UPSTREAM -> delegate to backend!
					if !strings.Contains(req.Prompt, "protocolVersion") {
						t.Errorf("expected daemon upstream request in steuerer mediation prompt")
					}
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: backend\nREQUEST: Ergänze protocolVersion im Heartbeat-Response", nil
				default:
					// Resumed after backend finished -> return answer to daemon!
					if !strings.Contains(req.Prompt, "protocolVersion ergänzt") {
						t.Errorf("expected backend result in steuerer post-delegation prompt")
					}
					return "STATUS: DONE\nSUMMARY: Backend hat protocolVersion ergänzt; daemon kann jetzt validieren.", nil
				}
			case "daemon":
				if callNum == 1 {
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: steuerer\nREQUEST: Backend fehlt Feld protocolVersion im Heartbeat", nil
				}
				if !strings.Contains(req.Prompt, "Backend hat protocolVersion ergänzt") {
					t.Errorf("expected steuerer mediation result in resumed daemon prompt")
				}
				return "STATUS: DONE\nSUMMARY: zenitd Heartbeat inkl. protocolVersion verifiziert.", nil
			case "backend":
				if !strings.Contains(req.Prompt, "Ergänze protocolVersion") {
					t.Errorf("expected steuerer delegated request in backend prompt")
				}
				return "STATUS: DONE\nSUMMARY: protocolVersion ergänzt.", nil
			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "zenitd protocolVersion abgleichen",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["daemon"].Status != StateDone || final.Layers["backend"].Status != StateDone {
		t.Fatalf("expected daemon and backend DONE, got daemon=%s backend=%s", final.Layers["daemon"].Status, final.Layers["backend"].Status)
	}

	mu.Lock()
	gotSeq := strings.Join(sequence, "->")
	mu.Unlock()
	wantSeq := "steuerer->daemon->steuerer->backend->steuerer->daemon"
	if gotSeq != wantSeq {
		t.Fatalf("unexpected Hub-mediated execution sequence: got %q, want %q", gotSeq, wantSeq)
	}
}

func TestSteuererHubFrontendDirectZenitUIException(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			switch layerID {
			case "steuerer":
				return "```json\n" +
					"{\"tasks\": {\"backend\": {\"skip\": true}, \"daemon\": {\"skip\": true}, \"zenit-ui\": {\"skip\": true}, \"frontend\": {\"subtaskPrompt\": \"Neue Server-Card bauen\", \"skip\": false}}}\n" +
					"```\nSTATUS: DONE\nSUMMARY: Starte frontend.", nil
			case "frontend":
				if callNum == 1 {
					// Explicit allowed exception: frontend -> zenit-ui directly!
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: zenit-ui\nREQUEST: Neue Variante z-status-pill hinzufügen", nil
				}
				if !strings.Contains(req.Prompt, "z-status-pill exportiert") {
					t.Errorf("expected zenit-ui summary in resumed frontend prompt")
				}
				return "STATUS: DONE\nSUMMARY: Frontend nutzt z-status-pill aus zenit-ui.", nil
			case "zenit-ui":
				return "STATUS: DONE\nSUMMARY: z-status-pill exportiert.", nil
			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Frontend nutzt neue zenit-ui Komponente",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// zenit-ui has requireApproval=true, so pipeline pauses for human approval
	awaiting := waitForRunStatus(t, eng, ws.ID, run.ID, RunAwaitingApproval, 5*time.Second)
	if awaiting.PendingApproval == nil || awaiting.PendingApproval.FromLayer != "frontend" || awaiting.PendingApproval.TargetLayer != "zenit-ui" {
		t.Fatalf("expected approval frontend -> zenit-ui, got %+v", awaiting.PendingApproval)
	}

	if _, err := eng.ApproveLayer(ws.ID, run.ID, "zenit-ui", true, "freigegeben"); err != nil {
		t.Fatalf("ApproveLayer: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["frontend"].Status != StateDone || final.Layers["zenit-ui"].Status != StateDone {
		t.Fatalf("expected frontend and zenit-ui DONE, got frontend=%s zenit-ui=%s", final.Layers["frontend"].Status, final.Layers["zenit-ui"].Status)
	}
}

func TestSteuererHubConcurrentSpokeRequestsQueuedCleanly(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")

	var mu sync.Mutex
	bothStarted := make(chan struct{})
	startedCount := 0
	resumedPrompts := make(map[string]string)

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			switch layerID {
			case "steuerer":
				if callNum == 1 {
					return "```json\n" +
						"{\"tasks\": {\"backend\": {\"skip\": true}, \"zenit-ui\": {\"skip\": true}, \"frontend\": {\"subtaskPrompt\": \"Check FE\", \"skip\": false}, \"daemon\": {\"subtaskPrompt\": \"Check Daemon\", \"skip\": false}}}\n" +
						"```\nSTATUS: DONE\nSUMMARY: Starte frontend & daemon parallel.", nil
				}
				// Slow slightly so the second spoke hits pendingUpstreamQueue while steuerer is busy!
				time.Sleep(40 * time.Millisecond)
				if strings.Contains(req.Prompt, "FE_QUESTION") {
					return "STATUS: DONE\nSUMMARY: FE_ANSWER_FROM_HUB", nil
				}
				if strings.Contains(req.Prompt, "DAEMON_QUESTION") {
					return "STATUS: DONE\nSUMMARY: DAEMON_ANSWER_FROM_HUB", nil
				}
				return "STATUS: DONE\nSUMMARY: GENERIC_ANSWER", nil

			case "frontend":
				if callNum == 1 {
					mu.Lock()
					startedCount++
					if startedCount == 2 {
						close(bothStarted)
					}
					mu.Unlock()
					<-bothStarted
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: steuerer\nREQUEST: FE_QUESTION", nil
				}
				mu.Lock()
				resumedPrompts["frontend"] = req.Prompt
				mu.Unlock()
				return "STATUS: DONE\nSUMMARY: frontend fertig", nil

			case "daemon":
				if callNum == 1 {
					mu.Lock()
					startedCount++
					if startedCount == 2 {
						close(bothStarted)
					}
					mu.Unlock()
					<-bothStarted
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: steuerer\nREQUEST: DAEMON_QUESTION", nil
				}
				mu.Lock()
				resumedPrompts["daemon"] = req.Prompt
				mu.Unlock()
				return "STATUS: DONE\nSUMMARY: daemon fertig", nil

			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Parallele Hub-Rückfragen",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["frontend"].Status != StateDone || final.Layers["daemon"].Status != StateDone {
		t.Fatalf("expected both frontend and daemon DONE, got fe=%s daemon=%s", final.Layers["frontend"].Status, final.Layers["daemon"].Status)
	}

	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(resumedPrompts["frontend"], "FE_ANSWER_FROM_HUB") {
		t.Fatalf("frontend received wrong Hub answer: %s", resumedPrompts["frontend"])
	}
	if !strings.Contains(resumedPrompts["daemon"], "DAEMON_ANSWER_FROM_HUB") {
		t.Fatalf("daemon received wrong Hub answer: %s", resumedPrompts["daemon"])
	}
}

func TestSteuererHubDirectFanOutApprovalGateForZenitUI(t *testing.T) {
	_, layers := makeSteuererHubTestLayers(t, "")

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "steuerer" {
				return "```json\n" +
					"{\"tasks\": {\"backend\": {\"subtaskPrompt\": \"API fertigstellen\", \"skip\": false}, \"zenit-ui\": {\"subtaskPrompt\": \"Neuen Token ergänzen\", \"skip\": false}, \"frontend\": {\"skip\": true}, \"daemon\": {\"skip\": true}}}\n" +
					"```\nSTATUS: DONE\nSUMMARY: Starte backend & zenit-ui.", nil
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " fertig", nil
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Backend + zenit-ui direkt vom Steuerer",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	awaiting := waitForRunStatus(t, eng, ws.ID, run.ID, RunAwaitingApproval, 5*time.Second)
	if awaiting.Layers["backend"].Status != StateDone {
		t.Fatalf("expected backend DONE while zenit-ui awaits approval, got %s", awaiting.Layers["backend"].Status)
	}
	if awaiting.Layers["zenit-ui"].Status != StateAwaitingApproval {
		t.Fatalf("expected zenit-ui StateAwaitingApproval, got %s", awaiting.Layers["zenit-ui"].Status)
	}

	if _, err := eng.ApproveLayer(ws.ID, run.ID, "zenit-ui", true, "ok"); err != nil {
		t.Fatalf("ApproveLayer: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["zenit-ui"].Status != StateDone {
		t.Fatalf("expected zenit-ui StateDone after approval, got %s", final.Layers["zenit-ui"].Status)
	}
}
