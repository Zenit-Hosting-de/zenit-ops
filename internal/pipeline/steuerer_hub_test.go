package pipeline

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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
	workspaceDir := t.TempDir()
	backendDir := filepath.Join(workspaceDir, "backend")
	frontendDir := filepath.Join(workspaceDir, "frontend")
	daemonDir := filepath.Join(workspaceDir, "node-daemon")
	uiDir := filepath.Join(workspaceDir, "ui-lib")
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
	return workspaceDir, layers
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
					"  \"rationale\": \"Prüfe Daemon-Integration über Backend, Daemon und Frontend; ui-lib unverändert\",\n" +
					"  \"tasks\": {\n" +
					"    \"backend\": { \"subtaskPrompt\": \"Prüfe /api/v1/nodes Endpunkte für Daemon\", \"acceptanceCriteria\": [\"Node-Heartbeat-Schema passt\"], \"skip\": false },\n" +
					"    \"frontend\": { \"subtaskPrompt\": \"Prüfe Node-Status-Anzeige im Dashboard\", \"acceptanceCriteria\": [\"Status-Badge aktuell\"], \"skip\": false },\n" +
					"    \"daemon\": { \"subtaskPrompt\": \"Prüfe Daemon Heartbeat-Client gegen Backend\", \"acceptanceCriteria\": [\"Reconnect & Auth ok\"], \"skip\": false },\n" +
					"    \"ui-lib\": { \"subtaskPrompt\": \"\", \"skip\": true, \"skipReason\": \"Keine neuen Design-System-Komponenten benötigt\" }\n" +
					"  }\n" +
					"}\n" +
					"```\n" +
					"STATUS: DONE\n" +
					"SUMMARY: Aufgaben an backend, frontend und daemon verteilt; ui-lib übersprungen.", nil
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " erfolgreich geprüft.", nil
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Überprüfe die Daemon-Integration",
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
	if !strings.Contains(hubReq.Prompt, "Steuerer-Hub") || !strings.Contains(hubReq.Prompt, "node-daemon") {
		t.Fatalf("expected Hub context with sibling repo paths in steuerer prompt")
	}

	// Verify selective skip + focused prompts + isolation notices on spokes
	if final.Layers["ui-lib"].Status != StateSkipped {
		t.Fatalf("expected ui-lib StateSkipped, got %s", final.Layers["ui-lib"].Status)
	}
	if _, ranUI := capturedReqs["ui-lib"]; ranUI {
		t.Fatalf("ui-lib must not execute when skipped by steuerer")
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
	if !strings.Contains(capturedReqs["daemon"].Prompt, "Prüfe Daemon Heartbeat-Client gegen Backend") {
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
					"{\"tasks\": {\"backend\": {\"skip\": true}, \"frontend\": {\"skip\": true}, \"ui-lib\": {\"skip\": true}, \"daemon\": {\"subtaskPrompt\": \"Check daemon\", \"skip\": false}}}\n" +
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
						"{\"tasks\": {\"backend\": {\"skip\": true}, \"frontend\": {\"skip\": true}, \"ui-lib\": {\"skip\": true}, \"daemon\": {\"subtaskPrompt\": \"Prüfe Daemon Protokoll\", \"skip\": false}}}\n" +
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
				return "STATUS: DONE\nSUMMARY: nodedaemon Heartbeat inkl. protocolVersion verifiziert.", nil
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
		Ticket:     "nodedaemon protocolVersion abgleichen",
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
					"{\"tasks\": {\"backend\": {\"skip\": true}, \"daemon\": {\"skip\": true}, \"ui-lib\": {\"skip\": true}, \"frontend\": {\"subtaskPrompt\": \"Neue Server-Card bauen\", \"skip\": false}}}\n" +
					"```\nSTATUS: DONE\nSUMMARY: Starte frontend.", nil
			case "frontend":
				if callNum == 1 {
					// Explicit allowed exception: frontend -> ui-lib directly!
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: ui-lib\nREQUEST: Neue Variante status-pill hinzufügen", nil
				}
				if !strings.Contains(req.Prompt, "status-pill exportiert") {
					t.Errorf("expected ui-lib summary in resumed frontend prompt")
				}
				return "STATUS: DONE\nSUMMARY: Frontend nutzt status-pill aus ui-lib.", nil
			case "ui-lib":
				return "STATUS: DONE\nSUMMARY: status-pill exportiert.", nil
			default:
				return "STATUS: DONE\nSUMMARY: ok", nil
			}
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Frontend nutzt neue ui-lib Komponente",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// ui-lib has requireApproval=true, so pipeline pauses for human approval
	awaiting := waitForRunStatus(t, eng, ws.ID, run.ID, RunAwaitingApproval, 5*time.Second)
	if awaiting.PendingApproval == nil || awaiting.PendingApproval.FromLayer != "frontend" || awaiting.PendingApproval.TargetLayer != "ui-lib" {
		t.Fatalf("expected approval frontend -> ui-lib, got %+v", awaiting.PendingApproval)
	}

	if _, err := eng.ApproveLayer(ws.ID, run.ID, "ui-lib", true, "freigegeben"); err != nil {
		t.Fatalf("ApproveLayer: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["frontend"].Status != StateDone || final.Layers["ui-lib"].Status != StateDone {
		t.Fatalf("expected frontend and ui-lib DONE, got frontend=%s ui-lib=%s", final.Layers["frontend"].Status, final.Layers["ui-lib"].Status)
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
						"{\"tasks\": {\"backend\": {\"skip\": true}, \"ui-lib\": {\"skip\": true}, \"frontend\": {\"subtaskPrompt\": \"Check FE\", \"skip\": false}, \"daemon\": {\"subtaskPrompt\": \"Check Daemon\", \"skip\": false}}}\n" +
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
					"{\"tasks\": {\"backend\": {\"subtaskPrompt\": \"API fertigstellen\", \"skip\": false}, \"ui-lib\": {\"subtaskPrompt\": \"Neuen Token ergänzen\", \"skip\": false}, \"frontend\": {\"skip\": true}, \"daemon\": {\"skip\": true}}}\n" +
					"```\nSTATUS: DONE\nSUMMARY: Starte backend & ui-lib.", nil
			}
			return "STATUS: DONE\nSUMMARY: " + layerID + " fertig", nil
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "steuerer",
		Ticket:     "Backend + ui-lib direkt vom Steuerer",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	awaiting := waitForRunStatus(t, eng, ws.ID, run.ID, RunAwaitingApproval, 5*time.Second)
	if awaiting.Layers["backend"].Status != StateDone {
		t.Fatalf("expected backend DONE while ui-lib awaits approval, got %s", awaiting.Layers["backend"].Status)
	}
	if awaiting.Layers["ui-lib"].Status != StateAwaitingApproval {
		t.Fatalf("expected ui-lib StateAwaitingApproval, got %s", awaiting.Layers["ui-lib"].Status)
	}

	if _, err := eng.ApproveLayer(ws.ID, run.ID, "ui-lib", true, "ok"); err != nil {
		t.Fatalf("ApproveLayer: %v", err)
	}

	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)
	if final.Layers["ui-lib"].Status != StateDone {
		t.Fatalf("expected ui-lib StateDone after approval, got %s", final.Layers["ui-lib"].Status)
	}
	skipMsg := ""
	for _, h := range final.History {
		if h.LayerID == "frontend" && h.State == StateSkipped {
			skipMsg = h.Message
		}
	}
	if skipMsg == "" || final.Layers["frontend"].Summary != skipMsg {
		t.Fatalf("skipped layer must carry its skip reason as summary, got %q (history %q)", final.Layers["frontend"].Summary, skipMsg)
	}
}

func TestSteuererHubPromptIncludesSpeedRule(t *testing.T) {
	hubDir := t.TempDir()
	_, layers := makeSteuererHubTestLayers(t, hubDir)
	ws := config.Workspace{
		ID:     "ws-speed",
		Name:   "SpeedTest",
		Path:   hubDir,
		Layers: layers,
	}
	hubCfg := layers[0]

	planPrompt := buildSteuererHubPromptContext(ws, hubCfg, nil, false)
	for _, want := range []string{
		"SPEED-REGEL",
		"dotnet test",
		"go test ./...",
		"ng test",
		"npm test",
		"CodeGraph",
		`"skip": true`,
		"tasks",
	} {
		if !strings.Contains(planPrompt, want) {
			t.Fatalf("expected steuerer planning prompt to contain %q, got:\n%s", want, planPrompt)
		}
	}

	mediationPrompt := buildSteuererHubPromptContext(ws, hubCfg, nil, true)
	if !strings.Contains(mediationPrompt, "Cross-Repo-Vermittlung") {
		t.Fatalf("expected mediation prompt to preserve mediation instructions")
	}
}

type liveUsageStreamingProvider struct {
	id         string
	midRunGate chan struct{}
	midRunHit  chan struct{}
}

func (p *liveUsageStreamingProvider) ID() string     { return p.id }
func (p *liveUsageStreamingProvider) Name() string   { return "LiveUsageProvider" }
func (p *liveUsageStreamingProvider) Binary() string { return "live-usage-mock" }
func (p *liveUsageStreamingProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.Name(), Found: true}
}
func (p *liveUsageStreamingProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *liveUsageStreamingProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventChat, Message: line}
}
func (p *liveUsageStreamingProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	// 1. Emit deferred antigravity step_update line (Usage=nil, raw has usage JSON): must NOT be double-counted via ParseUsageLine.
	onLine(providers.ParsedLine{
		EventType: bus.EventChat,
		AgentName: req.AgentName,
		Message:   "step 1 thinking",
		Raw:       `{"type":"step_update","usage":{"input_tokens":9999,"output_tokens":9999}}`,
		Data:      map[string]any{"stepType": "thinking", "stepIndex": int64(1)},
	})
	// 2. Emit empty UsageHint (0 tokens, 0 cost): must NOT falsely mark exact usage if nothing else arrives.
	onLine(providers.ParsedLine{
		EventType: bus.EventChat,
		AgentName: req.AgentName,
		Message:   "empty hint",
		Usage:     &providers.UsageHint{Model: "claude-sonnet-4-6", Source: "stream-json"},
	})
	// 3. Emit live per-turn incremental UsageHint (IsAggregate=false).
	onLine(providers.ParsedLine{
		EventType: bus.EventChat,
		AgentName: req.AgentName,
		Message:   "turn 1 progress",
		Usage: &providers.UsageHint{
			Model:        "claude-sonnet-4-6",
			InputTokens:  600,
			OutputTokens: 150,
			CostUSD:      0.04,
			Source:       "stream-json",
			IsAggregate:  false,
		},
	})
	// Signal test to inspect live snapshot mid-run before completion.
	close(p.midRunHit)
	select {
	case <-p.midRunGate:
	case <-ctx.Done():
		return ctx.Err()
	}
	// 4. Emit final aggregate UsageHint (IsAggregate=true) covering the whole session (turn 1 + turn 2).
	onLine(providers.ParsedLine{
		EventType: bus.EventHandoff,
		AgentName: req.AgentName,
		Message:   "STATUS: DONE\nSUMMARY: Live usage verified",
		Usage: &providers.UsageHint{
			Model:           "claude-sonnet-4-6",
			InputTokens:     1000,
			OutputTokens:    300,
			CacheReadTokens: 200,
			CostUSD:         0.09,
			Source:          "stream-json",
			IsAggregate:     true,
		},
	})
	return nil
}

func TestLiveUsageStreamingAndAggregateReconciliation(t *testing.T) {
	prov := &liveUsageStreamingProvider{
		id:         "live-usage-prov",
		midRunGate: make(chan struct{}),
		midRunHit:  make(chan struct{}),
	}
	layers := []config.LayerConfig{
		{
			ID:       "backend",
			Name:     "Backend",
			Path:     ".",
			Role:     "backend",
			Provider: prov.id,
		},
	}
	eng, ws, _, _, _ := newTestEngineWithProviders(t, layers, prov)
	useWT := false
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:   "backend",
		Ticket:       "Verify live usage streaming and aggregate reconciliation",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// Wait until turn 1 live usage has been emitted while layer is still RUNNING.
	select {
	case <-prov.midRunHit:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for mid-run usage emission")
	}

	live, err := eng.GetLiveSnapshot(ws.ID, run.ID)
	if err != nil {
		t.Fatalf("GetLiveSnapshot mid-run: %v", err)
	}
	if live.TotalTokens != 750 {
		t.Fatalf("expected live mid-run TotalTokens=750 (600+150), got %d", live.TotalTokens)
	}
	if live.RunCostUSD < 0.039 || live.RunCostUSD > 0.041 {
		t.Fatalf("expected live mid-run RunCostUSD≈0.04, got %.5f", live.RunCostUSD)
	}
	if len(live.Layers) != 1 || live.Layers[0].TotalTokens != 750 || live.Layers[0].CostUSD < 0.039 {
		t.Fatalf("expected live layer metrics populated mid-run, got %+v", live.Layers)
	}

	// Unblock final aggregate emission and wait for run completion.
	close(prov.midRunGate)
	final := waitForRunStatus(t, eng, ws.ID, run.ID, RunDone, 5*time.Second)

	le := final.Layers["backend"]
	if le.InputTokens != 1000 || le.OutputTokens != 300 || le.CacheTokens != 200 || le.TotalTokens != 1500 {
		t.Fatalf("expected exact reconciled aggregate tokens (1000/300/200/1500), got in=%d out=%d cache=%d total=%d",
			le.InputTokens, le.OutputTokens, le.CacheTokens, le.TotalTokens)
	}
	if le.CostUSD < 0.089 || le.CostUSD > 0.091 {
		t.Fatalf("expected exact reconciled layer CostUSD≈0.09, got %.5f", le.CostUSD)
	}
	if final.RunCostUSD < 0.089 || final.RunCostUSD > 0.091 {
		t.Fatalf("expected exact reconciled RunCostUSD≈0.09, got %.5f", final.RunCostUSD)
	}
	if final.TotalTokens != 1500 {
		t.Fatalf("expected final run TotalTokens=1500, got %d", final.TotalTokens)
	}

	// Ensure NO char-fallback record was persisted since stream-json delivered exact tokens.
	_, _, _, _, _, recs := eng.tracker.Aggregate(time.Now().UTC())
	if len(recs) == 0 {
		t.Fatalf("expected recorded telemetry entries for stream-json usage")
	}
	for _, rec := range recs {
		if rec.Source == "char-fallback" || rec.Estimated {
			t.Fatalf("unexpected char-fallback usage record when stream-json delivered exact tokens: %+v", rec)
		}
	}
}
