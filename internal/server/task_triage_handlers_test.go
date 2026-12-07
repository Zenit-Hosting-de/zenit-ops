package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

type triageMockProvider struct {
	id     string
	mu     sync.Mutex
	output string
	runErr error
	reqs   []providers.RunRequest
}

func (p *triageMockProvider) ID() string     { return p.id }
func (p *triageMockProvider) Name() string   { return "Triage Mock" }
func (p *triageMockProvider) Binary() string { return "triage-mock" }
func (p *triageMockProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.Name(), Binary: p.Binary(), Found: true}
}
func (p *triageMockProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *triageMockProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (p *triageMockProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	out := p.output
	err := p.runErr
	p.mu.Unlock()

	if err != nil {
		return err
	}
	onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: out})
	return nil
}
func (p *triageMockProvider) setBehavior(output string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.output = output
	p.runErr = err
}
func (p *triageMockProvider) lastRequest() (providers.RunRequest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.reqs) == 0 {
		return providers.RunRequest{}, false
	}
	return p.reqs[len(p.reqs)-1], true
}

func waitForTaskTriageTerminal(t *testing.T, env *integrationEnv, wsID, taskID string) tasks.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tk, ok := env.srv.deps.Tasks.Get(wsID, taskID)
		if ok && (tk.TriageStatus == tasks.TriageStatusDone || tk.TriageStatus == tasks.TriageStatusFailed) {
			return tk
		}
		time.Sleep(15 * time.Millisecond)
	}
	tk, _ := env.srv.deps.Tasks.Get(wsID, taskID)
	t.Fatalf("timed out waiting for task %s triage terminal state; last state=%+v", taskID, tk)
	return tasks.Task{}
}

func waitForPipelineTerminal(t *testing.T, env *integrationEnv, wsID, runID string) *pipeline.PipelineRun {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		run, err := env.srv.deps.Pipeline.GetWorkspaceRun(wsID, runID)
		if err == nil && run != nil {
			switch run.Status {
			case pipeline.RunDone, pipeline.RunFailed, pipeline.RunAborted:
				return run
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, _ = env.srv.deps.Pipeline.Abort(wsID, runID)
	run, _ := env.srv.deps.Pipeline.GetWorkspaceRun(wsID, runID)
	return run
}

func TestTaskAssistEndpoint(t *testing.T) {
	env := newIntegrationEnv(t, "assist-token")
	repoDir := t.TempDir()
	ws, err := env.store.AddWorkspace("AssistWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend API", Role: "backend", Path: "."},
		{ID: "frontend", Name: "Frontend UI", Role: "frontend", Path: "frontend"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Empty input -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks/assist", map[string]any{
		"input": "   ",
	}, http.StatusBadRequest)

	// Valid bug input -> 200 with structured draft
	raw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks/assist", map[string]any{
		"input": "HTTP 500 panic in internal/server/auth.go:88 when token is missing",
	}, http.StatusOK)
	resp := decodeJSON[struct {
		Draft tasks.TaskAssistDraft `json:"draft"`
	}](t, raw)

	if resp.Draft.Category != tasks.CategoryBug {
		t.Fatalf("expected draft category 'bug', got %q", resp.Draft.Category)
	}
	if !resp.Draft.AutoTriage {
		t.Fatal("expected draft autoTriage=true")
	}
	if resp.Draft.TargetLayer != "backend" {
		t.Fatalf("expected targetLayer 'backend', got %q", resp.Draft.TargetLayer)
	}
	if len(resp.Draft.AffectedFiles) == 0 || resp.Draft.AffectedFiles[0] != "internal/server/auth.go" {
		t.Fatalf("expected extracted affected file internal/server/auth.go, got %#v", resp.Draft.AffectedFiles)
	}
}

func TestTaskAutoTriageOnCreateAndManualTriage(t *testing.T) {
	env := newIntegrationEnv(t, "triage-token")
	mockProv := &triageMockProvider{
		id: "triage-mock",
		output: "Analyse fertig:\n```json\n" +
			`{"summary":"Session-Handler prüft nil-Header nicht","rootCause":"Nil-Dereferenzierung in verifyHeader","fixPlan":"1. Nil-Guard einbauen\n2. Unit-Test ergänzen","affectedFiles":["internal/server/auth.go","internal/server/auth_test.go"]}` +
			"\n```",
	}
	env.srv.deps.Registry.Register(mockProv)

	repoDir := t.TempDir()
	ws, err := env.store.AddWorkspace("TriageWS", repoDir, "Core", "triage-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. Create task with autoTriage=true -> immediately starts background triage.
	createRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks", map[string]any{
		"title":       "Auth panic on missing header",
		"description": "HTTP 500 in auth handler",
		"category":    "bug",
		"source":      "wizard",
		"autoTriage":  true,
		"priority":    "high",
	}, http.StatusCreated)
	created := decodeJSON[tasks.Task](t, createRaw)
	if created.Category != tasks.CategoryBug || created.Source != "wizard" || !created.AutoTriage {
		t.Fatalf("unexpected created unified task fields: %+v", created)
	}
	if created.TriageStatus != tasks.TriageStatusRunning && created.TriageStatus != tasks.TriageStatusDone {
		t.Fatalf("expected triageStatus running or done immediately after autoTriage create, got %q", created.TriageStatus)
	}

	triaged := waitForTaskTriageTerminal(t, env, ws.ID, created.ID)
	if triaged.TriageStatus != tasks.TriageStatusDone {
		t.Fatalf("expected triageStatus 'done', got %q (err=%q)", triaged.TriageStatus, triaged.TriageError)
	}
	if triaged.TriageSummary != "Session-Handler prüft nil-Header nicht" {
		t.Fatalf("unexpected triageSummary: %q", triaged.TriageSummary)
	}
	if triaged.TriageRootCause != "Nil-Dereferenzierung in verifyHeader" {
		t.Fatalf("unexpected triageRootCause: %q", triaged.TriageRootCause)
	}
	if !strings.Contains(triaged.TriageFixPlan, "Nil-Guard") {
		t.Fatalf("unexpected triageFixPlan: %q", triaged.TriageFixPlan)
	}
	if len(triaged.TriageAffectedFiles) != 2 {
		t.Fatalf("expected 2 affected files, got %#v", triaged.TriageAffectedFiles)
	}
	if triaged.TriageUpdatedAt == nil || triaged.TriageUpdatedAt.IsZero() {
		t.Fatal("expected TriageUpdatedAt to be set")
	}

	// Verify provider was invoked in strict read-only mode.
	req, ok := mockProv.lastRequest()
	if !ok || !req.ReadOnly || req.Mode != "verifier" {
		t.Fatalf("expected read-only verifier triage request, got ok=%v req=%+v", ok, req)
	}

	// 2. Manual POST /triage with provider error -> triageStatus="failed" + triageError.
	mockProv.setBehavior("", errors.New("provider rate limited"))
	triageRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks/"+created.ID+"/triage", map[string]any{
		"provider": "triage-mock",
	}, http.StatusAccepted)
	triageResp := decodeJSON[struct {
		Task tasks.Task `json:"task"`
	}](t, triageRaw)
	if triageResp.Task.TriageStatus != tasks.TriageStatusRunning && triageResp.Task.TriageStatus != tasks.TriageStatusFailed {
		t.Fatalf("expected running/failed status on manual triage, got %q", triageResp.Task.TriageStatus)
	}

	failedTask := waitForTaskTriageTerminal(t, env, ws.ID, created.ID)
	if failedTask.TriageStatus != tasks.TriageStatusFailed || !strings.Contains(failedTask.TriageError, "provider rate limited") {
		t.Fatalf("expected failed triage with error, got %+v", failedTask)
	}
}

func TestTaskTriageCodeGraphFallbackWhenNoProviderAvailable(t *testing.T) {
	env := newIntegrationEnv(t, "fallback-token")
	// Replace registry with an empty registry so no AI provider is available.
	env.srv.deps.Registry = nil

	repoDir := t.TempDir()
	goCode := "package billing\n\nfunc CalculateInvoice(cents int) int {\n\treturn cents\n}\n"
	if err := os.WriteFile(filepath.Join(repoDir, "invoice.go"), []byte(goCode), 0o644); err != nil {
		t.Fatalf("write invoice.go: %v", err)
	}

	ws, err := env.store.AddWorkspace("FallbackWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	createRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks", map[string]any{
		"title":       "Fix CalculateInvoice rounding bug",
		"description": "CalculateInvoice returns wrong value in invoice.go",
		"category":    "bug",
		"autoTriage":  true,
	}, http.StatusCreated)
	created := decodeJSON[tasks.Task](t, createRaw)

	triaged := waitForTaskTriageTerminal(t, env, ws.ID, created.ID)
	if triaged.TriageStatus != tasks.TriageStatusDone {
		t.Fatalf("expected CodeGraph fallback triage to succeed, got %q (err=%q)", triaged.TriageStatus, triaged.TriageError)
	}
	if strings.TrimSpace(triaged.TriageSummary) == "" || strings.TrimSpace(triaged.TriageRootCause) == "" || strings.TrimSpace(triaged.TriageFixPlan) == "" {
		t.Fatalf("expected non-empty CodeGraph fallback fields, got %+v", triaged)
	}
	if len(triaged.TriageAffectedFiles) == 0 {
		t.Fatalf("expected CodeGraph fallback to identify invoice.go, got %#v", triaged.TriageAffectedFiles)
	}
}

func TestTaskOneClickFixEndpointStartsPipelineWithTriageContextAndAutopilotDefaults(t *testing.T) {
	env := newIntegrationEnv(t, "fix-token")
	mockProv := &triageMockProvider{
		id:     "fix-mock",
		output: "SUMMARY: Fix applied and verified.",
	}
	env.srv.deps.Registry.Register(mockProv)

	repoDir := t.TempDir()
	ws, err := env.store.AddWorkspace("FixWS", repoDir, "Core", "fix-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "fix-mock"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Configure Autopilot defaults to verify /fix inherits them.
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/autopilot", map[string]any{
		"useWorktrees":          false,
		"enableVerifier":        false,
		"autoPlan":              false,
		"autoMergeToDevelop":    true,
		"autoMergeTargetBranch": "develop",
	}, http.StatusOK)

	// Create task with triage findings already populated.
	now := time.Now().UTC()
	created, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{
		Title:               "Fix timeout in orders handler",
		Description:         "Requests hang under load",
		Category:            tasks.CategoryBug,
		Priority:            tasks.PriorityHigh,
		TargetLayer:         "backend",
		TriageStatus:        tasks.TriageStatusDone,
		TriageSummary:       "Handler fehlt Request-Timeout",
		TriageRootCause:     "context.Background() ohne Deadline verwendet",
		TriageFixPlan:       "1. context.WithTimeout hinzufügen\n2. Test ergänzen",
		TriageAffectedFiles: []string{"internal/orders/handler.go"},
		TriageUpdatedAt:     &now,
	})
	if err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}

	// Trigger 1-click fix via POST /api/workspaces/{id}/tasks/{taskId}/fix.
	fixRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks/"+created.ID+"/fix", map[string]any{}, http.StatusAccepted)
	fixResp := decodeJSON[struct {
		Task tasks.Task           `json:"task"`
		Run  pipeline.PipelineRun `json:"run"`
	}](t, fixRaw)

	t.Cleanup(func() {
		waitForPipelineTerminal(t, env, ws.ID, fixResp.Run.ID)
	})

	if fixResp.Run.ID == "" {
		t.Fatal("expected started pipeline run ID")
	}
	if fixResp.Task.Status != tasks.StatusInProgress {
		t.Fatalf("expected task status 'in_progress', got %q", fixResp.Task.Status)
	}
	if fixResp.Task.PipelineRunID != fixResp.Run.ID {
		t.Fatalf("expected task pipelineRunId=%q, got %q", fixResp.Run.ID, fixResp.Task.PipelineRunID)
	}
	if !fixResp.Run.AutoMergeToDevelop || fixResp.Run.AutoMergeTargetBranch != "develop" {
		t.Fatalf("expected /fix to inherit Autopilot autoMerge defaults, got autoMerge=%v branch=%q", fixResp.Run.AutoMergeToDevelop, fixResp.Run.AutoMergeTargetBranch)
	}
	if fixResp.Run.UseWorktrees {
		t.Fatalf("expected /fix to inherit Autopilot useWorktrees=false, got true")
	}
	for _, want := range []string{"[BUG] Fix timeout in orders handler", "KI-Triage-Befund", "Handler fehlt Request-Timeout", "context.Background() ohne Deadline verwendet", "internal/orders/handler.go"} {
		if !strings.Contains(fixResp.Run.Ticket, want) {
			t.Fatalf("expected pipeline run ticket to contain %q, got:\n%s", want, fixResp.Run.Ticket)
		}
	}

	waitForPipelineTerminal(t, env, ws.ID, fixResp.Run.ID)
}

// blockingRunProvider keeps every run active until its context is canceled.
type blockingRunProvider struct{ triageMockProvider }

func (p *blockingRunProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "sleep", "30"), nil
}
func (p *blockingRunProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestTaskSecondLaunchWhileRunActiveIsRejected(t *testing.T) {
	env := newIntegrationEnv(t, "double-launch-token")
	env.srv.deps.Registry.Register(&blockingRunProvider{triageMockProvider{id: "block-mock"}})

	repoDir := t.TempDir()
	ws, err := env.store.AddWorkspace("DoubleLaunch", repoDir, "Core", "block-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "block-mock"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/autopilot", map[string]any{
		"useWorktrees": false, "enableVerifier": false, "autoPlan": false,
	}, http.StatusOK)
	created, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Slow task", TargetLayer: "backend"})
	if err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}

	base := "/api/workspaces/" + ws.ID + "/tasks/" + created.ID
	first := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, env.doJSON(t, http.MethodPost, base+"/fix", map[string]any{}, http.StatusAccepted))
	t.Cleanup(func() { waitForPipelineTerminal(t, env, ws.ID, first.Run.ID) })

	deadline := time.Now().Add(5 * time.Second)
	for {
		run, err := env.srv.deps.Pipeline.GetWorkspaceRun(ws.ID, first.Run.ID)
		if err == nil && run.Status == pipeline.RunRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("first run never became RUNNING: %+v %v", run, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	env.doJSON(t, http.MethodPost, base+"/fix", map[string]any{}, http.StatusConflict)
	env.doJSON(t, http.MethodPost, base+"/launch", map[string]any{"mode": "pipeline"}, http.StatusConflict)
	if got, _ := env.srv.deps.Tasks.Get(ws.ID, created.ID); got.PipelineRunID != first.Run.ID {
		t.Fatalf("task relinked to %q, want %q", got.PipelineRunID, first.Run.ID)
	}
	if n := len(env.srv.deps.Pipeline.ListRuns(ws.ID)); n != 1 {
		t.Fatalf("expected exactly 1 pipeline run, got %d", n)
	}

	if _, err := env.srv.deps.Pipeline.Abort(ws.ID, first.Run.ID); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	waitForPipelineTerminal(t, env, ws.ID, first.Run.ID)
	env.doJSON(t, http.MethodPost, base+"/fix", map[string]any{}, http.StatusAccepted)
	for _, run := range env.srv.deps.Pipeline.ListRuns(ws.ID) {
		_, _ = env.srv.deps.Pipeline.Abort(ws.ID, run.ID)
		waitForPipelineTerminal(t, env, ws.ID, run.ID)
	}
}

func TestTaskSecondAgentLaunchWhileJobActiveIsRejected(t *testing.T) {
	env := newIntegrationEnv(t, "double-agent-launch-token")
	env.srv.deps.Registry.Register(&blockingRunProvider{triageMockProvider{id: "block-agent-mock"}})
	ws, err := env.store.AddWorkspace("DoubleAgentLaunch", t.TempDir(), "Core", "block-agent-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	created, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Slow agent task"})
	if err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}
	base := "/api/workspaces/" + ws.ID + "/tasks/" + created.ID
	first := decodeJSON[struct {
		Job runner.Job `json:"job"`
	}](t, env.doJSON(t, http.MethodPost, base+"/launch", map[string]any{"mode": "agent"}, http.StatusAccepted))
	t.Cleanup(func() {
		env.srv.deps.Runner.StopWorkspace(ws.ID, true)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _, _ = env.srv.deps.Runner.WaitJob(ctx, first.Job.ID)
	})
	env.doJSON(t, http.MethodPost, base+"/launch", map[string]any{"mode": "agent"}, http.StatusConflict)
	if n := len(env.srv.deps.Runner.JobHistory(ws.ID, 10)); n > 1 {
		t.Fatalf("expected at most 1 job, got %d", n)
	}
}

func TestTaskTriageRetriggerWhileRunningIsRejected(t *testing.T) {
	env := newIntegrationEnv(t, "triage-inflight-token")
	env.srv.deps.Registry.Register(&triageMockProvider{id: "inflight-mock", output: "ok"})
	ws, err := env.store.AddWorkspace("TriageInFlight", t.TempDir(), "Core", "inflight-mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	created, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Flaky login"})
	if err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}
	path := "/api/workspaces/" + ws.ID + "/tasks/" + created.ID + "/triage"
	key := ws.ID + "/" + created.ID

	// A run holds the key while the task shows "running": a second trigger must not start another AI run.
	running := tasks.TriageStatusRunning
	if _, err := env.srv.deps.Tasks.Update(ws.ID, created.ID, tasks.TaskPatch{TriageStatus: &running}); err != nil {
		t.Fatal(err)
	}
	tok := &triageToken{}
	env.srv.triageInFlight.Store(key, tok)
	env.doJSON(t, http.MethodPost, path, map[string]any{}, http.StatusConflict)

	// A run that just took the key has not yet marked the task "running": a concurrent trigger must still be refused.
	done := tasks.TriageStatusDone
	if _, err := env.srv.deps.Tasks.Update(ws.ID, created.ID, tasks.TaskPatch{TriageStatus: &done}); err != nil {
		t.Fatal(err)
	}
	env.doJSON(t, http.MethodPost, path, map[string]any{}, http.StatusConflict)

	// Once that run has persisted its result, a re-trigger may take over even before it released the key.
	tok.done.Store(true)
	env.doJSON(t, http.MethodPost, path, map[string]any{}, http.StatusAccepted)
	waitForTaskTriageTerminal(t, env, ws.ID, created.ID)
}
