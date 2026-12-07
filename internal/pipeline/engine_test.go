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
	t.Cleanup(func() {
		// Wait briefly for final async bus/persist writes before TempDir RemoveAll runs (LIFO).
		time.Sleep(60 * time.Millisecond)
		eng.FlushPersistence()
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
			Name:                        "Backend",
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
			Name:       "Frontend",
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
			ID:       "zenit-ui",
			Name:     "zenit-ui",
			Role:     "ui-lib",
			Path:     t.TempDir(),
			Provider: "scripted",
			MaxHops:  2,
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

// 7. Acme-Platform 4+ Agent Workflow: Backend triggers Frontend + Daemon + Worker-2 in TRUE PARALLEL
// inside isolated git worktrees, while Frontend requests zenit-ui (Approval), followed by Cross-Repo Review & Linked PRs.
func TestPipelineZenitHostingParallelWorkersWorktreeAndLinkedPRs(t *testing.T) {
	initGitRepo := func(name string, files map[string]string) string {
		dir := t.TempDir()
		runGit := func(args ...string) {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=Test",
				"GIT_AUTHOR_EMAIL=test@zenit.local",
				"GIT_COMMITTER_NAME=Test",
				"GIT_COMMITTER_EMAIL=test@zenit.local",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v (%s) failed: %v (%s)", args, name, err, string(out))
			}
		}
		runGit("init")
		for rel, content := range files {
			full := filepath.Join(dir, rel)
			_ = os.MkdirAll(filepath.Dir(full), 0o755)
			_ = os.WriteFile(full, []byte(content), 0o644)
		}
		runGit("add", "-A")
		runGit("commit", "-m", "init "+name)
		return dir
	}

	backendRepo := initGitRepo("backend", map[string]string{"api/nodes.go": "package api\ntype NodeDTO struct { ID string }\n"})
	frontendRepo := initGitRepo("frontend", map[string]string{"src/nodes.ts": "export interface NodeDTO { id: string }\n"})
	daemonRepo := initGitRepo("daemon", map[string]string{"cmd/daemon.go": "package main\nfunc main() {}\n"})
	workerRepo := initGitRepo("worker-billing", map[string]string{"worker.go": "package main\nfunc sync() {}\n"})
	uiRepo := initGitRepo("zenit-ui", map[string]string{"src/badge.ts": "export const badge = 1;\n"})

	// Verify parallel execution across frontend + daemon + worker-billing via concurrency counter
	var concMu sync.Mutex
	inFlight := 0
	maxParallel := 0

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			switch layerID {
			case "backend":
				_ = os.WriteFile(filepath.Join(req.WorkspacePath, "api", "nodes.go"), []byte("package api\ntype NodeDTO struct { ID string; Region string }\n"), 0o644)
				return "STATUS: DONE\nSUMMARY: Region-Feld im Backend API ergänzt", nil

			case "daemon", "worker-billing":
				concMu.Lock()
				inFlight++
				if inFlight > maxParallel {
					maxParallel = inFlight
				}
				concMu.Unlock()
				time.Sleep(60 * time.Millisecond)
				concMu.Lock()
				inFlight--
				concMu.Unlock()

				if layerID == "daemon" {
					_ = os.WriteFile(filepath.Join(req.WorkspacePath, "cmd", "daemon.go"), []byte("package main\nfunc main() { println(\"region\") }\n"), 0o644)
				} else {
					_ = os.WriteFile(filepath.Join(req.WorkspacePath, "worker.go"), []byte("package main\nfunc sync() { println(\"region\") }\n"), 0o644)
				}
				return "STATUS: DONE\nSUMMARY: " + layerID + " auf Region umgestellt", nil

			case "frontend":
				concMu.Lock()
				inFlight++
				if inFlight > maxParallel {
					maxParallel = inFlight
				}
				concMu.Unlock()
				time.Sleep(60 * time.Millisecond)
				concMu.Lock()
				inFlight--
				concMu.Unlock()

				if callNum == 1 {
					return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: zenit-ui\nREQUEST: RegionBadge-Variante in zenit-ui ergänzen", nil
				}
				_ = os.WriteFile(filepath.Join(req.WorkspacePath, "src", "nodes.ts"), []byte("export interface NodeDTO { id: string; region: string }\n"), 0o644)
				return "STATUS: DONE\nSUMMARY: Frontend nutzt Region + RegionBadge", nil

			case "zenit-ui":
				_ = os.WriteFile(filepath.Join(req.WorkspacePath, "src", "badge.ts"), []byte("export const badge = 'region';\n"), 0o644)
				return "STATUS: DONE\nSUMMARY: RegionBadge in zenit-ui ergänzt", nil
			}
			return "STATUS: DONE\nSUMMARY: ok", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:                          "backend",
			Name:                        "Backend",
			Role:                        "backend",
			RolePrompt:                  "Du bist der Backend-API-Spezialist.",
			Path:                        backendRepo,
			Provider:                    "scripted",
			WatchPatterns:               []string{"api/"},
			TriggerOnlyOnContractChange: true,
			UseWorktree:                 true,
			Triggers:                    []string{"frontend", "daemon", "worker-billing"},
			CanRequest:                  []string{},
			AutoBranchPrefix:            "feat/agent-",
			MaxHops:                     2,
		},
		{
			ID:               "frontend",
			Name:             "Frontend",
			Role:             "frontend",
			Path:             frontendRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			CanRequest:       []string{"zenit-ui", "backend"},
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
		{
			ID:               "daemon",
			Name:             "Service Daemon",
			Role:             "daemon",
			Path:             daemonRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			CanRequest:       []string{"backend"},
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
		{
			ID:               "worker-billing",
			Name:             "Billing Worker",
			Role:             "worker",
			Path:             workerRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			CanRequest:       []string{"backend"},
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
		{
			ID:               "zenit-ui",
			Name:             "zenit-ui",
			Role:             "ui-lib",
			Path:             uiRepo,
			Provider:         "scripted",
			UseWorktree:      true,
			RequireApproval:  true,
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	// Use real gitops.EnsureWorktree so isolated worktrees are actually created and verified!
	eng.SetWorktreeEnsurer(gitops.EnsureWorktree)

	useWT := true
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:   "backend",
		Ticket:       "Region-Support über Backend, Frontend, Daemon & Worker ausrollen",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Wait until frontend requests zenit-ui approval (daemon & worker-billing run in parallel!)
	awaiting := waitForStatus(t, eng, run.ID, RunAwaitingApproval)
	if awaiting.PendingApproval == nil || awaiting.PendingApproval.TargetLayer != "zenit-ui" {
		t.Fatalf("expected pending approval for zenit-ui, got %+v", awaiting.PendingApproval)
	}

	// Approve zenit-ui
	if _, err := eng.Approve(ws.ID, run.ID, true, ""); err != nil {
		t.Fatalf("Approve failed: %v", err)
	}

	done := waitForStatus(t, eng, run.ID, RunDone)
	for _, id := range []string{"backend", "frontend", "daemon", "worker-billing", "zenit-ui"} {
		le := done.Layers[id]
		if le.Status != StateDone {
			t.Fatalf("expected layer %s DONE, got %s", id, le.Status)
		}
		if !le.UsingWorktree {
			t.Fatalf("expected layer %s to execute in isolated git worktree", id)
		}
	}

	concMu.Lock()
	gotMaxParallel := maxParallel
	concMu.Unlock()
	if gotMaxParallel < 2 {
		t.Fatalf("expected true parallel execution (maxParallel >= 2) across frontend/daemon/worker, got %d", gotMaxParallel)
	}

	// Verify user's primary backend working tree remained 100% untouched!
	origBackend, _ := os.ReadFile(filepath.Join(backendRepo, "api", "nodes.go"))
	if strings.Contains(string(origBackend), "Region string") {
		t.Fatalf("agent edit leaked into user's primary backend repo!")
	}

	// Verify Cross-Repo Review Center aggregates all 5 changed repos
	rev, err := eng.ReviewRun(context.Background(), ws.ID, run.ID)
	if err != nil {
		t.Fatalf("ReviewRun failed: %v", err)
	}
	if rev.ChangedRepos != 5 {
		t.Fatalf("expected 5 changed repos in review, got %d", rev.ChangedRepos)
	}

	// Verify 1-click Linked GitHub PR creation orders upstream (zenit-ui, backend) first and cross-links downstream PRs
	var prOrder []string
	var frontendPRBody string
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		prOrder = append(prOrder, title)
		if strings.Contains(title, "Frontend") {
			frontendPRBody = body
		}
		return gitops.PRResult{
			RepoPath: workDir,
			Branch:   branch,
			Title:    title,
			URL:      "https://github.com/Zenit-Hosting-de/mock/pull/" + branch,
			Created:  true,
		}, nil
	})

	prs, err := eng.CreateLinkedPRs(context.Background(), ws.ID, run.ID, CreatePRsRequest{Draft: true})
	if err != nil {
		t.Fatalf("CreateLinkedPRs failed: %v", err)
	}
	if len(prs.Results) != 5 {
		t.Fatalf("expected 5 PR results, got %d", len(prs.Results))
	}
	if !strings.Contains(prOrder[0], "zenit-ui") || !strings.Contains(prOrder[1], "Backend") {
		t.Fatalf("expected upstream PRs (zenit-ui, backend) to be created first, got order: %v", prOrder)
	}
	if !strings.Contains(frontendPRBody, "Verknüpfte Upstream-PRs") || !strings.Contains(frontendPRBody, "zenit-ui") {
		t.Fatalf("expected frontend PR body to link upstream PRs, got:\n%s", frontendPRBody)
	}

	// Verify worktree cleanup works cleanly
	removed, err := eng.CleanupWorktrees(context.Background(), ws.ID, run.ID)
	if err != nil || removed != 5 {
		t.Fatalf("expected 5 worktrees cleaned up, got removed=%d err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(eng.store.DataDir(), "worktrees", run.ID)); !os.IsNotExist(err) {
		t.Fatalf("empty run worktree dir must be removed after cleanup, stat err=%v", err)
	}
}

// 8. Interactive Human-in-the-Loop: BLOCKED agent asks a question, user responds via RespondBlocked, agent resumes & completes.
func TestPipelineHumanInTheLoopRespondBlocked(t *testing.T) {
	var mu sync.Mutex
	resumedPrompt := ""

	sp := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			if callNum == 1 {
				return "STATUS: BLOCKED\nREASON: Soll der Daemon-Heartbeat alle 5s oder 10s laufen?", nil
			}
			mu.Lock()
			resumedPrompt = req.Prompt
			mu.Unlock()
			return "STATUS: DONE\nSUMMARY: Heartbeat auf 5s mit Backoff implementiert", nil
		},
	}

	layers := []config.LayerConfig{
		{
			ID:         "daemon",
			Name:       "Service Daemon",
			Role:       "daemon",
			RolePrompt: "Du bist der Node-Daemon-Agent.",
			Path:       t.TempDir(),
			Provider:   "scripted",
			MaxHops:    2,
		},
	}

	eng, ws := newTestEngine(t, layers, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "daemon", Ticket: "Heartbeat konfigurieren"})
	if err != nil {
		t.Fatal(err)
	}

	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	if blocked.BlockedLayer != "daemon" || !strings.Contains(blocked.BlockedReason, "Heartbeat") {
		t.Fatalf("expected blocked daemon with heartbeat question, got %+v", blocked)
	}

	if _, err := eng.RespondBlocked(ws.ID, run.ID, "daemon", "Nutze 5s mit exponential backoff"); err != nil {
		t.Fatalf("RespondBlocked failed: %v", err)
	}

	done := waitForStatus(t, eng, run.ID, RunDone)
	if len(done.HumanAnswers) != 1 || done.HumanAnswers[0].Answer != "Nutze 5s mit exponential backoff" {
		t.Fatalf("expected HumanAnswers audit record, got %+v", done.HumanAnswers)
	}

	mu.Lock()
	gotPrompt := resumedPrompt
	mu.Unlock()
	if !strings.Contains(gotPrompt, "Nutze 5s mit exponential backoff") || !strings.Contains(gotPrompt, "Node-Daemon-Agent") {
		t.Fatalf("expected resumed prompt to contain human answer and rolePrompt, got:\n%s", gotPrompt)
	}
}

func waitForLayerStatus(t *testing.T, eng *Engine, runID, layerID string, want LayerState) *PipelineRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := eng.GetRun(runID); ok && run.Layers[layerID] != nil && run.Layers[layerID].Status == want {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	run, _ := eng.GetRun(runID)
	t.Fatalf("timed out waiting for layer %s status %s (run: %+v)", layerID, want, run)
	return nil
}

func doneLine(onLine func(providers.ParsedLine)) {
	onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE\nSUMMARY: ok"})
}

func TestStaleCancelledWorkerDoesNotSettleRetriedRun(t *testing.T) {
	started := make(chan struct{}, 1)
	up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if callNum == 1 {
			started <- struct{}{}
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond)
			return context.Canceled
		}
		doneLine(onLine)
		return nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("provider never started")
	}
	if _, err := eng.Abort(ws.ID, run.ID); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	retrySnap, err := eng.Retry(ws.ID, run.ID, "backend")
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	for _, h := range final.History[len(retrySnap.History):] {
		if strings.Contains(h.Message, "Session abgebrochen") {
			t.Fatalf("stale worker wrote %q after the retry", h.Message)
		}
	}
	if final.AutoMergeStatus != "" || final.AutoMergeError != "" {
		t.Fatalf("run without auto-merge must leave the merge outcome empty, got %q/%q", final.AutoMergeStatus, final.AutoMergeError)
	}
}

func TestFailingSiblingDoesNotSettleRunWhileOtherLayerRuns(t *testing.T) {
	bStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		switch layerID {
		case "a":
			return "", errors.New("boom")
		case "b":
			bStarted <- struct{}{}
			<-release
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "backend", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"a", "b"}},
		{ID: "a", Name: "A", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
		{ID: "b", Name: "B", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "hub", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	select {
	case <-bStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("layer b never started")
	}
	mid := waitForLayerStatus(t, eng, run.ID, "a", StateFailed)
	if mid.Status != RunRunning {
		t.Fatalf("run must stay RUNNING while b is in flight, got %s", mid.Status)
	}
	if _, err := eng.ResumeRun(ws, run.ID); err == nil || !strings.Contains(err.Error(), "laufende Ebenen") {
		t.Fatalf("ResumeRun while b runs must be refused, got %v", err)
	}
	close(release)
	final := waitForStatus(t, eng, run.ID, RunFailed)
	if final.Layers["b"].Status != StateDone {
		t.Fatalf("expected b DONE, got %s", final.Layers["b"].Status)
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.calls["b"] != 1 {
		t.Fatalf("expected b's provider to be called once, got %d", sp.calls["b"])
	}
}

func TestFailingSiblingPostHookDoesNotSettleRunWhileOtherLayerRuns(t *testing.T) {
	bStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if layerID == "b" {
			bStarted <- struct{}{}
			<-release
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "backend", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"a", "b"}},
		{ID: "a", Name: "A", Role: "backend", Path: t.TempDir(), Provider: "scripted", PostHook: "make check"},
		{ID: "b", Name: "B", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "lint failed", errors.New("exit status 2")
	})
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "hub", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	<-bStarted
	mid := waitForLayerStatus(t, eng, run.ID, "a", StateFailedHook)
	if mid.Status != RunRunning {
		close(release)
		t.Fatalf("run must stay RUNNING while b is in flight, got %s", mid.Status)
	}
	close(release)
	final := waitForStatus(t, eng, run.ID, RunFailed)
	if final.Layers["b"].Status != StateDone {
		t.Fatalf("expected b DONE, got %s", final.Layers["b"].Status)
	}
}

func TestProviderErrorKeepsStderrTailInLastError(t *testing.T) {
	up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		onLine(providers.ParsedLine{EventType: bus.EventStderr, Message: "invalid model xyz"})
		return errors.New("exit status 1")
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunFailed)
	if got := final.Layers["backend"].LastError; !strings.Contains(got, "invalid model xyz") {
		t.Fatalf("LastError must carry the provider's stderr, got %q", got)
	}
}

func TestTailTextKeepsTheEnd(t *testing.T) {
	long := strings.Repeat("x", 10*1024) + "\nFAIL: TestLast"
	got := tailText(long, 3000)
	if !strings.HasSuffix(got, "FAIL: TestLast") || !strings.HasPrefix(got, "[gekürzt] …") {
		t.Fatalf("tailText must keep the last line behind a cut marker, got prefix %q suffix %q", got[:20], got[len(got)-20:])
	}
	if tailText("short", 3000) != "short" {
		t.Fatal("short input must pass unchanged")
	}
}

func TestPostHookAutoRetryKeepsUpstreamResult(t *testing.T) {
	var mu sync.Mutex
	retryPrompt := ""
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if layerID == "down" && callNum == 2 {
			mu.Lock()
			retryPrompt = req.Prompt
			mu.Unlock()
		}
		return "STATUS: DONE\nSUMMARY: " + layerID + " erledigt", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "up", Name: "Up", Role: "backend", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"down"}},
		{ID: "down", Name: "Down", Role: "frontend", Path: t.TempDir(), Provider: "scripted", PostHook: "make check"},
	}, sp)
	hookCalls := 0
	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		hookCalls++
		if hookCalls == 1 {
			return "lint failed", errors.New("exit status 2")
		}
		return "ok", nil
	})
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "up", Ticket: "x", AutoRetry: true})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunDone)
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(retryPrompt, "## Ergebnis der vorherigen Ebene") || !strings.Contains(retryPrompt, "lint failed") {
		t.Fatalf("postHook retry prompt must keep the upstream result and the hook log, got:\n%s", retryPrompt)
	}
}

func TestTransientHealKeepsModelAndRetryCount(t *testing.T) {
	var mu sync.Mutex
	var models []string
	healPrompt := ""
	up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if layerID == "up" {
			doneLine(onLine)
			return nil
		}
		mu.Lock()
		models = append(models, req.Model)
		if callNum == 2 {
			healPrompt = req.Prompt
		}
		mu.Unlock()
		if callNum == 1 {
			return errors.New("429 Too Many Requests")
		}
		doneLine(onLine)
		return nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "up", Name: "Up", Role: "backend", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"backend"}},
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted", Model: "base-model", RetryModel: "big-model"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "up", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var final *PipelineRun
	for time.Now().Before(deadline) {
		if r, ok := eng.GetRun(run.ID); ok && r.Status == RunDone {
			final = r
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if final == nil {
		t.Fatal("run did not finish after the transient heal")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(models) != 2 || models[0] != "base-model" || models[1] != "base-model" {
		t.Fatalf("transient retry must keep the model, got %v", models)
	}
	if rc := final.Layers["backend"].RetryCount; rc != 0 {
		t.Fatalf("transient heal must not bump RetryCount, got %d", rc)
	}
	if !strings.Contains(healPrompt, "## Ergebnis der vorherigen Ebene") {
		t.Fatalf("healed attempt must keep the upstream result, got:\n%s", healPrompt)
	}
}

func TestVerifierIsCancelledAtRunCostCap(t *testing.T) {
	var mu sync.Mutex
	cancelled := false
	up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if req.Mode != "verifier" {
			doneLine(onLine)
			return nil
		}
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "VERDICT: PASS", Usage: &providers.UsageHint{InputTokens: 1000, OutputTokens: 100, CostUSD: 5}})
		select {
		case <-ctx.Done():
			mu.Lock()
			cancelled = true
			mu.Unlock()
			return ctx.Err()
		case <-time.After(3 * time.Second):
			return nil
		}
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", EnableVerifier: true, MaxCostUSD: 1})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	mu.Lock()
	defer mu.Unlock()
	if !cancelled {
		t.Fatal("verifier must be cancelled once the run cost cap is reached")
	}
	if final.Synthesis == nil || final.Synthesis.VerifierVerdict != VerifierVerdictUnverified || !strings.Contains(final.Synthesis.Summary, "Kostenlimit während Verifier erreicht") {
		t.Fatalf("expected UNVERIFIED with cost-cap note, got %+v", final.Synthesis)
	}
}

func TestRetryCanRaiseRunCostCap(t *testing.T) {
	up := &usageProvider{handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
		if callNum == 1 {
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE\nSUMMARY: teuer", Usage: &providers.UsageHint{InputTokens: 1000, OutputTokens: 100, CostUSD: 2}})
			return nil
		}
		doneLine(onLine)
		return nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", MaxCostUSD: 1})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	if !strings.Contains(blocked.Layers["backend"].LastError, "Retry mit höherem Kostenlimit fortsetzen") {
		t.Fatalf("cap message must point at the retry, got %q", blocked.Layers["backend"].LastError)
	}
	if _, err := eng.RetryWithOptions(ws.ID, run.ID, RetryOptions{LayerID: "backend", MaxCostUSD: 10}); err != nil {
		t.Fatalf("RetryWithOptions: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.MaxCostUSD != 10 {
		t.Fatalf("expected raised cap 10, got %v", final.MaxCostUSD)
	}
}

func TestRejectKeepsDoneRequesterAndResumeSkipsIt(t *testing.T) {
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		return "STATUS: DONE\nSUMMARY: " + layerID + " ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: t.TempDir(), Provider: "scripted", Triggers: []string{"b"}},
		{ID: "b", Name: "B", Role: "frontend", Path: t.TempDir(), Provider: "scripted", RequireApproval: true},
	}, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "a", Ticket: "x"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunAwaitingApproval)
	rejected, err := eng.ApproveLayer(ws.ID, run.ID, "b", false, "nein")
	if err != nil {
		t.Fatalf("ApproveLayer: %v", err)
	}
	if rejected.Layers["a"].Status != StateDone {
		t.Fatalf("reject must keep the DONE requester, got %s", rejected.Layers["a"].Status)
	}
	if _, err := eng.ResumeRun(ws, run.ID); err != nil {
		t.Fatalf("ResumeRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunDone)
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.calls["a"] != 1 {
		t.Fatalf("DONE requester must not run again, got %d calls", sp.calls["a"])
	}
}

func TestRetryOnReusedWorktreeKeepsBaseBranch(t *testing.T) {
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if callNum == 1 {
			return "", errors.New("boom")
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	wtDir := t.TempDir()
	var mu sync.Mutex
	ensures := 0
	eng.SetWorktreeEnsurer(func(ctx context.Context, repoPath, worktreeBaseDir, branchPrefix, suffix string) (gitops.WorktreeResult, error) {
		mu.Lock()
		defer mu.Unlock()
		ensures++
		base := "main"
		if ensures > 1 {
			base = "feat/x" // a reused worktree reports its own branch as base
		}
		return gitops.WorktreeResult{WorktreeRoot: wtDir, WorkDir: wtDir, Branch: "feat/x", BaseBranch: base, Reused: ensures > 1}, nil
	})
	useWT := true
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", UseWorktrees: &useWT})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunFailed)
	if _, err := eng.Retry(ws.ID, run.ID, "backend"); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	if got := final.Layers["backend"].BaseBranch; got != "main" {
		t.Fatalf("retry must keep the original base branch, got %q", got)
	}
}
