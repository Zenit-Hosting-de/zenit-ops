package pipeline

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// scriptedProvider returns scripted responses per layer & invocation index.
type scriptedProvider struct {
	mu      sync.Mutex
	calls   map[string]int
	prompts []string
	handler func(layerID string, callNum int, req providers.RunRequest) (string, error)
}

func (s *scriptedProvider) ID() string     { return "scripted" }
func (s *scriptedProvider) Name() string   { return "Scripted Mock" }
func (s *scriptedProvider) Binary() string { return "scripted" }
func (s *scriptedProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: "scripted", Name: "Scripted Mock", Found: true}
}
func (s *scriptedProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (s *scriptedProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventChat, Message: line}
}
func (s *scriptedProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	layerID := strings.TrimPrefix(req.AgentName, "pipeline:")
	s.mu.Lock()
	if s.calls == nil {
		s.calls = make(map[string]int)
	}
	s.calls[layerID]++
	callNum := s.calls[layerID]
	s.prompts = append(s.prompts, req.Prompt)
	s.mu.Unlock()

	out, err := s.handler(layerID, callNum, req)
	if out != "" {
		for _, line := range strings.Split(out, "\n") {
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: line})
		}
	}
	return err
}

func newTestEngine(t *testing.T, layers []config.LayerConfig, sp *scriptedProvider) (*Engine, config.Workspace) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("FullstackApp", wsDir, "Core", "scripted")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, layers); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	ws, _ = store.GetWorkspace(ws.ID)

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(sp)

	eng := NewEngine(evBus, reg, store, tracker, guardian)
	eng.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix, Created: true}, nil
	})
	return eng, ws
}

func waitForStatus(t *testing.T, eng *Engine, runID string, want RunStatus) *PipelineRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := eng.GetRun(runID); ok && run.Status == want {
			return run
		}
		time.Sleep(15 * time.Millisecond)
	}
	run, _ := eng.GetRun(runID)
	t.Fatalf("timed out waiting for run %s status %s (current: %+v)", runID, want, run)
	return nil
}

// 1. Normal flow: Backend -> postHook -> Frontend -> DONE
func TestPipelineNormalFlowBackendToFrontend(t *testing.T) {
	backendDir := t.TempDir()
	frontendDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(backendDir, "CONTRACTS.md"), []byte("GET /api/v2/servers -> ServerDTO[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	var frontendReceivedContract bool
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "backend" {
				// Write state/done_backend.md to verify file-based outcome parsing too
				stateDir := filepath.Join(req.WorkspacePath, "state")
				_ = os.MkdirAll(stateDir, 0o755)
				_ = os.WriteFile(filepath.Join(stateDir, "done_backend.md"), []byte("STATUS: DONE\nSUMMARY: Endpoint /api/v2/servers implementiert\n"), 0o644)
				return "Backend work complete", nil
			}
			if layerID == "frontend" {
				if strings.Contains(req.Prompt, "GET /api/v2/servers -> ServerDTO[]") {
					frontendReceivedContract = true
				}
				return "STATUS: DONE\nSUMMARY: Frontend Tabelle angebunden", nil
			}
			return "STATUS: DONE", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:               "backend",
			Name:             "Backend",
			Path:             backendDir,
			Provider:         "scripted",
			PostHook:         "go test ./...",
			ContractFile:     "CONTRACTS.md",
			Triggers:         []string{"frontend"},
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
		{
			ID:       "frontend",
			Name:     "Frontend",
			Path:     frontendDir,
			Provider: "scripted",
			PostHook: "npm run build",
			MaxHops:  2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	var hooksRun []string
	var hooksMu sync.Mutex
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		hooksMu.Lock()
		hooksRun = append(hooksRun, command)
		hooksMu.Unlock()
		return "ok", nil
	})

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Server-Liste v2 anbinden",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.Layers["backend"].Status != StateDone || final.Layers["frontend"].Status != StateDone {
		t.Fatalf("expected both backend & frontend DONE: backend=%s frontend=%s", final.Layers["backend"].Status, final.Layers["frontend"].Status)
	}
	if final.Layers["backend"].HookStatus != "PASSED" || final.Layers["frontend"].HookStatus != "PASSED" {
		t.Fatalf("expected both postHooks PASSED")
	}
	if !strings.HasPrefix(final.Layers["backend"].Branch, "feat/agent-") {
		t.Fatalf("expected auto-branch prefix on backend, got %q", final.Layers["backend"].Branch)
	}
	if !frontendReceivedContract {
		t.Fatal("expected frontend ephemeral prompt to receive backend contract excerpt")
	}
	hooksMu.Lock()
	if len(hooksRun) != 2 {
		t.Fatalf("expected 2 postHooks executed, got %v", hooksRun)
	}
	hooksMu.Unlock()
}

// 2. Upstream Request with requireApproval: Frontend -> AWAITING_APPROVAL -> Approve -> zenit-ui -> Resume Frontend -> DONE
func TestPipelineUpstreamApprovalAndResume(t *testing.T) {
	frontendDir := t.TempDir()
	uiDir := t.TempDir()

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "frontend" && callNum == 1 {
				return `{"status":"NEEDS_UPSTREAM","targetLayer":"zenit-ui","request":"Neue Prop variant='danger' in zenit-ui/Button"}`, nil
			}
			if layerID == "zenit-ui" {
				if !strings.Contains(req.Prompt, "variant='danger'") {
					return "", errors.New("zenit-ui did not receive upstream request")
				}
				return "STATUS: DONE\nSUMMARY: variant='danger' in ZButton ergänzt", nil
			}
			if layerID == "frontend" && callNum == 2 {
				if !strings.Contains(req.Prompt, "erfolgreich abgeschlossen") {
					return "", errors.New("resumed frontend did not receive upstream completion confirmation")
				}
				return "STATUS: DONE\nSUMMARY: Danger-Button im Frontend eingebunden", nil
			}
			return "STATUS: DONE", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:         "frontend",
			Name:       "Frontend",
			Path:       frontendDir,
			Provider:   "scripted",
			CanRequest: []string{"zenit-ui"},
			MaxHops:    2,
		},
		{
			ID:               "zenit-ui",
			Name:             "zenit-ui",
			Path:             uiDir,
			Provider:         "scripted",
			PostHook:         "npm run build:lib",
			RequireApproval:  true,
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "built zenit-ui", nil
	})

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "frontend",
		Ticket:     "Delete-Dialog mit Danger-Button",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// Must pause at AWAITING_APPROVAL
	paused := waitForStatus(t, eng, run.ID, RunAwaitingApproval)
	if paused.PendingApproval == nil || paused.PendingApproval.TargetLayer != "zenit-ui" {
		t.Fatalf("expected pending approval for zenit-ui, got %+v", paused.PendingApproval)
	}
	if paused.Layers["frontend"].Status != StateWaitingUpstream || paused.Layers["zenit-ui"].Status != StateAwaitingApproval {
		t.Fatalf("unexpected paused states: frontend=%s zenit-ui=%s", paused.Layers["frontend"].Status, paused.Layers["zenit-ui"].Status)
	}
	if paused.HopCount != 1 {
		t.Fatalf("expected hopCount=1, got %d", paused.HopCount)
	}

	// Approve upstream zenit-ui session
	if _, err := eng.Approve(ws.ID, run.ID, true, ""); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.Layers["zenit-ui"].Status != StateDone || final.Layers["frontend"].Status != StateDone {
		t.Fatalf("expected both layers DONE after resume: frontend=%s zenit-ui=%s", final.Layers["frontend"].Status, final.Layers["zenit-ui"].Status)
	}
	if final.Layers["zenit-ui"].HookStatus != "PASSED" {
		t.Fatalf("expected zenit-ui postHook PASSED")
	}
}

// 3. Hard Cycle Protection: Abort when maxHops is exceeded
func TestPipelineMaxHopsCycleProtection(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "frontend" {
				// Always keeps requesting zenit-ui (simulated ping-pong loop)
				return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: zenit-ui\nREQUEST: Noch eine Änderung #" + string(rune('0'+callNum)), nil
			}
			return "STATUS: DONE\nSUMMARY: erledigt", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:         "frontend",
			Name:       "Frontend",
			Path:       t.TempDir(),
			Provider:   "scripted",
			CanRequest: []string{"zenit-ui"},
			MaxHops:    2,
		},
		{
			ID:              "zenit-ui",
			Name:            "zenit-ui",
			Path:            t.TempDir(),
			Provider:        "scripted",
			RequireApproval: false,
			MaxHops:         2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "frontend",
		Ticket:     "Ping-Pong Schutz testen",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	aborted := waitForStatus(t, eng, run.ID, RunAborted)
	if aborted.HopCount != 2 {
		t.Fatalf("expected hopCount to cap at 2, got %d", aborted.HopCount)
	}
	if !strings.Contains(aborted.AbortReason, "maxHops") {
		t.Fatalf("expected cycle protection abort reason mentioning maxHops, got %q", aborted.AbortReason)
	}
}

// 4. Failed postHook aborts cleanly into FAILED_HOOK and allows Retry with error log
func TestPipelineFailedPostHookAndRetry(t *testing.T) {
	var sawHookErrorOnRetry bool
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if callNum == 2 && strings.Contains(req.Prompt, "FAIL: TestServerHandler") {
				sawHookErrorOnRetry = true
			}
			return "STATUS: DONE\nSUMMARY: Fix angewendet", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:       "backend",
			Name:     "Backend",
			Path:     t.TempDir(),
			Provider: "scripted",
			PostHook: "go test ./...",
			MaxHops:  2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	hookCalls := 0
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		hookCalls++
		if hookCalls == 1 {
			return "--- FAIL: TestServerHandler (0.01s)\nexpected 200 got 500", errors.New("exit status 1")
		}
		return "PASS\nok ./...", nil
	})

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Handler reparieren",
		AutoRetry:  false,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	failed := waitForStatus(t, eng, run.ID, RunFailed)
	if failed.Layers["backend"].Status != StateFailedHook {
		t.Fatalf("expected FAILED_HOOK, got %s", failed.Layers["backend"].Status)
	}
	if !strings.Contains(failed.Layers["backend"].HookOutput, "FAIL: TestServerHandler") {
		t.Fatalf("expected hook output preserved, got %q", failed.Layers["backend"].HookOutput)
	}

	// Retry with captured error log
	if _, err := eng.Retry(ws.ID, run.ID, "backend"); err != nil {
		t.Fatalf("Retry: %v", err)
	}

	done := waitForStatus(t, eng, run.ID, RunDone)
	if done.Layers["backend"].Status != StateDone || done.Layers["backend"].HookStatus != "PASSED" {
		t.Fatalf("expected backend DONE + PASSED after retry: %+v", done.Layers["backend"])
	}
	if !sawHookErrorOnRetry {
		t.Fatal("expected retried ephemeral session prompt to contain previous postHook error log")
	}
}

// 5. Multi-Repo API-Change: Backend repo edits api/ -> Frontend gets real API diff; internal edit skips Frontend
func TestPipelineMultiRepoAPIChangeAndSmartSkip(t *testing.T) {
	backendRepo := t.TempDir()
	frontendRepo := t.TempDir()

	gitRun := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}

	gitRun(backendRepo, "init")
	_ = os.MkdirAll(filepath.Join(backendRepo, "api"), 0o755)
	_ = os.MkdirAll(filepath.Join(backendRepo, "internal"), 0o755)
	_ = os.WriteFile(filepath.Join(backendRepo, "api", "servers.go"), []byte("package api\ntype Server struct { ID string }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(backendRepo, "internal", "cache.go"), []byte("package internal\nvar Size = 10\n"), 0o644)
	gitRun(backendRepo, "add", "-A")
	gitRun(backendRepo, "commit", "-m", "init backend")

	var frontendPrompt string
	var mu sync.Mutex
	changeAPI := false

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if layerID == "backend" {
				if changeAPI {
					_ = os.WriteFile(filepath.Join(backendRepo, "api", "servers.go"), []byte("package api\ntype Server struct { ID string; Region string }\n"), 0o644)
					return "STATUS: DONE\nSUMMARY: Region-Feld zur Server-API ergänzt", nil
				}
				_ = os.WriteFile(filepath.Join(backendRepo, "internal", "cache.go"), []byte("package internal\nvar Size = 20\n"), 0o644)
				return "STATUS: DONE\nSUMMARY: Internen Cache optimiert", nil
			}
			if layerID == "frontend" {
				mu.Lock()
				frontendPrompt = req.Prompt
				mu.Unlock()
				return "STATUS: DONE\nSUMMARY: Region-Spalte im Frontend angebunden", nil
			}
			return "STATUS: DONE", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:                          "backend",
			Name:                        "Zenit Backend",
			Role:                        "backend",
			Path:                        backendRepo,
			Provider:                    "scripted",
			WatchPatterns:               []string{"api/"},
			TriggerOnlyOnContractChange: true,
			Triggers:                    []string{"frontend"},
			CanRequest:                  []string{}, // Backend does NOT depend on zenit-ui
			MaxHops:                     2,
		},
		{
			ID:         "frontend",
			Name:       "Zenit Frontend",
			Role:       "frontend",
			Path:       frontendRepo,
			Provider:   "scripted",
			CanRequest: []string{"zenit-ui"},
			MaxHops:    2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)

	// Run 1: Internal backend change only -> Frontend must be SKIPPED
	r1, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "Cache-Tuning"})
	if err != nil {
		t.Fatal(err)
	}
	done1 := waitForStatus(t, eng, r1.ID, RunDone)
	if done1.Layers["frontend"].Status != StateSkipped {
		t.Fatalf("expected frontend SKIPPED when no API changed, got %s", done1.Layers["frontend"].Status)
	}

	// Run 2: API file modified in Backend repo -> Frontend MUST run and receive real git API diff
	changeAPI = true
	r2, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "Region-Feld ergänzen"})
	if err != nil {
		t.Fatal(err)
	}
	done2 := waitForStatus(t, eng, r2.ID, RunDone)
	if done2.Layers["frontend"].Status != StateDone {
		t.Fatalf("expected frontend DONE after API change, got %s", done2.Layers["frontend"].Status)
	}
	if !done2.Layers["backend"].ContractChanged || len(done2.Layers["backend"].ChangedAPIFiles) != 1 {
		t.Fatalf("expected backend ContractChanged=true with api/servers.go, got %+v", done2.Layers["backend"])
	}
	mu.Lock()
	gotPrompt := frontendPrompt
	mu.Unlock()
	if !strings.Contains(gotPrompt, "Region string") {
		t.Fatalf("expected frontend agent to receive exact API diff, got prompt:\n%s", gotPrompt)
	}
}

// 6. Strict dependency isolation: Backend cannot request zenit-ui when only Frontend has zenit-ui in canRequest
func TestPipelineStrictDependencyIsolationBackendCannotRequestUI(t *testing.T) {
	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: zenit-ui\nREQUEST: Unzulässige UI-Anforderung vom Backend", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:         "backend",
			Name:       "Backend",
			Role:       "backend",
			Path:       t.TempDir(),
			Provider:   "scripted",
			CanRequest: []string{},
			MaxHops:    2,
		},
		{
			ID:         "zenit-ui",
			Name:       "zenit-ui",
			Role:       "ui-lib",
			Path:       t.TempDir(),
			Provider:   "scripted",
			MaxHops:    2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "Isolation testen"})
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForStatus(t, eng, run.ID, RunFailed)
	if !strings.Contains(failed.Layers["backend"].LastError, "nicht erlaubt") {
		t.Fatalf("expected policy rejection for unauthorized upstream request, got %q", failed.Layers["backend"].LastError)
	}
}

