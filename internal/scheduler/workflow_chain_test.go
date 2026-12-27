package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkflowChainingSuccessFailureAndCycleGuard(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	var executed []string
	doneCh := make(chan string, 10)

	eng, err := NewEngine(dir, nil, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		executed = append(executed, task.Name)
		mu.Unlock()
		doneCh <- task.Name
		if task.Name == "FailingStep" {
			return "boom", errors.New("simulated failure")
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Create downstream tasks first.
	step2, err := eng.Create("ws-1", Task{Name: "Step2", Kind: KindWebhook, Enabled: true})
	if err != nil {
		t.Fatalf("Create Step2: %v", err)
	}
	errHandler, err := eng.Create("ws-1", Task{Name: "ErrorHandler", Kind: KindWebhook, Enabled: true})
	if err != nil {
		t.Fatalf("Create ErrorHandler: %v", err)
	}

	// Step1 -> Step2 (on success); Step2 -> Step1 (cycle should be blocked!)
	step1, err := eng.Create("ws-1", Task{
		Name:            "Step1",
		Kind:            KindWebhook,
		Enabled:         true,
		OnSuccessTaskID: step2.ID,
	})
	if err != nil {
		t.Fatalf("Create Step1: %v", err)
	}
	_, err = eng.Update("ws-1", step2.ID, TaskPatch{OnSuccessTaskID: &step1.ID})
	if err != nil {
		t.Fatalf("Update Step2 cycle link: %v", err)
	}

	if _, err := eng.RunNow(context.Background(), "ws-1", step1.ID); err != nil {
		t.Fatalf("RunNow Step1: %v", err)
	}
	eng.WaitIdle()

	mu.Lock()
	got := append([]string(nil), executed...)
	executed = nil
	mu.Unlock()

	if len(got) != 2 || got[0] != "Step1" || got[1] != "Step2" {
		t.Fatalf("expected [Step1 Step2] with cycle guard, got %v", got)
	}

	// FailingStep -> ErrorHandler (on failure)
	failing, err := eng.Create("ws-1", Task{
		Name:            "FailingStep",
		Kind:            KindWebhook,
		Enabled:         true,
		OnFailureTaskID: errHandler.ID,
	})
	if err != nil {
		t.Fatalf("Create FailingStep: %v", err)
	}

	_, _ = eng.RunNow(context.Background(), "ws-1", failing.ID)
	eng.WaitIdle()

	mu.Lock()
	gotFail := append([]string(nil), executed...)
	mu.Unlock()

	if len(gotFail) != 2 || gotFail[0] != "FailingStep" || gotFail[1] != "ErrorHandler" {
		t.Fatalf("expected [FailingStep ErrorHandler], got %v", gotFail)
	}
}

func TestCompletionWebhookNotifyAndEventTrigger(t *testing.T) {
	dir := t.TempDir()

	var mu sync.Mutex
	var received []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var triggered []string
	eng, err := NewEngine(dir, nil, func(ctx context.Context, task Task) (string, error) {
		mu.Lock()
		triggered = append(triggered, task.Name)
		mu.Unlock()
		return "healthy", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	eventTask, err := eng.Create("ws-1", Task{
		Name:             "Post-Deploy SSH Check",
		Kind:             KindSSHCheck,
		Enabled:          true,
		TriggerEvent:     TriggerDeploySucceeded,
		NotifyWebhookURL: srv.URL,
		NotifyOn:         NotifyOnAlways,
	})
	if err != nil {
		t.Fatalf("Create eventTask: %v", err)
	}
	if eventTask.NextRunAt != nil {
		t.Fatalf("expected event-driven task NextRunAt to be nil, got %v", eventTask.NextRunAt)
	}

	// Disabled or non-matching tasks should NOT fire on deploy.succeeded.
	_, _ = eng.Create("ws-1", Task{
		Name:         "Deploy Failed Alert",
		Kind:         KindWebhook,
		Enabled:      true,
		TriggerEvent: TriggerDeployFailed,
	})

	count := eng.TriggerEvent(context.Background(), "ws-1", TriggerDeploySucceeded)
	if count != 1 {
		t.Fatalf("expected 1 dispatched task, got %d", count)
	}
	eng.WaitIdle()

	// Wait briefly if needed (WaitIdle already waits for fireCompletionNotify goroutine).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(triggered) != 1 || triggered[0] != "Post-Deploy SSH Check" {
		t.Fatalf("expected [Post-Deploy SSH Check], got %v", triggered)
	}
	if len(received) != 1 {
		t.Fatalf("expected 1 webhook alert, got %d", len(received))
	}
	if received[0]["event"] != "automation.ok" || received[0]["taskName"] != "Post-Deploy SSH Check" {
		t.Fatalf("unexpected webhook payload: %#v", received[0])
	}
}

func TestKindDeployIsValidAndExecutesDeployRunner(t *testing.T) {
	if !IsValidKind(KindDeploy) {
		t.Fatalf("expected KindDeploy to be valid")
	}
	dir := t.TempDir()
	var calledSpec string
	eng, err := NewEngine(dir, nil, func(ctx context.Context, task Task) (string, error) {
		if task.Kind != KindDeploy {
			return "", errors.New("unexpected kind")
		}
		calledSpec = task.Prompt
		return "Deploy [dev (Dry-Run)] OK", nil
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	task, err := eng.Create("ws-1", Task{
		Name:         "Auto-Dev-Deploy",
		Kind:         KindDeploy,
		Enabled:      true,
		TriggerEvent: TriggerPipelineCompleted,
		Prompt:       "dev:dry-run",
	})
	if err != nil {
		t.Fatalf("Create KindDeploy: %v", err)
	}
	updated, err := eng.RunNow(context.Background(), "ws-1", task.ID)
	if err != nil {
		t.Fatalf("RunNow KindDeploy: %v", err)
	}
	if calledSpec != "dev:dry-run" || updated.LastStatus != StatusOK {
		t.Fatalf("unexpected deploy result: spec=%q status=%q", calledSpec, updated.LastStatus)
	}
}

func TestFireCompletionNotify_SSRFBlocked(t *testing.T) {
	var selfHits atomic.Int32
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	RegisterSelfListenAddr("")
	RegisterSelfListenAddr(selfSrv.URL)
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	var okHits atomic.Int32
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	eng, err := NewEngine(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		selfSrv.URL + "/api/health",
	}
	for _, target := range blocked {
		eng.fireCompletionNotify(Task{
			ID:               "task-ssrf",
			WorkspaceID:      "ws-1",
			Name:             "SSRF Test",
			Kind:             KindWebhook,
			NotifyWebhookURL: target,
		}, true, "ok", 0.1)
	}

	// Redirect to self port must also be blocked.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, selfSrv.URL+"/api/system/info", http.StatusFound)
	}))
	defer redirSrv.Close()
	eng.fireCompletionNotify(Task{
		ID:               "task-redir",
		WorkspaceID:      "ws-1",
		Name:             "Redirect SSRF Test",
		Kind:             KindWebhook,
		NotifyWebhookURL: redirSrv.URL,
	}, true, "ok", 0.1)

	// Legitimate loopback webhook on another port must still work.
	eng.fireCompletionNotify(Task{
		ID:               "task-ok",
		WorkspaceID:      "ws-1",
		Name:             "Allowed Loopback",
		Kind:             KindWebhook,
		NotifyWebhookURL: okSrv.URL,
	}, true, "ok", 0.1)

	eng.WaitIdle()

	if selfHits.Load() != 0 {
		t.Fatalf("expected 0 completion notify hits to registered self server, got %d", selfHits.Load())
	}
	if okHits.Load() != 1 {
		t.Fatalf("expected 1 completion notify hit to allowed loopback server, got %d", okHits.Load())
	}
}
