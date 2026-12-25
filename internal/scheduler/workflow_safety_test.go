package scheduler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

func mustCreate(t *testing.T, eng *Engine, task Task) Task {
	t.Helper()
	task.Kind, task.Enabled = KindDeploy, true
	created, err := eng.Create("ws-1", task)
	if err != nil {
		t.Fatalf("Create %s: %v", task.Name, err)
	}
	return created
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestEventTasksAreNotScheduledAfterRestart(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	task := mustCreate(t, eng, Task{Name: "on failure", TriggerEvent: TriggerDeployFailed})

	reloaded, err := NewEngine(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reloaded.Get("ws-1", task.ID); !ok || got.NextRunAt != nil {
		t.Fatalf("event-driven task must not get a schedule on restart, got %+v", got)
	}
}

// Two automations that trigger each other through events must each run once, not forever.
func TestEventLoopBetweenAutomationsIsBroken(t *testing.T) {
	b := bus.New(t.TempDir())
	var pipelines, deploys atomic.Int32
	emit := func(ctx context.Context, name string) {
		b.Publish(bus.Event{WorkspaceID: "ws-1", Provider: "pipeline", Data: map[string]any{
			"event":                     name,
			bus.DataKeyAutomationOrigin: bus.AutomationOriginFrom(ctx),
		}})
	}
	eng, err := NewEngine(t.TempDir(), b, func(ctx context.Context, task Task) (string, error) {
		if task.Name == "deploy" {
			deploys.Add(1)
			emit(ctx, TriggerDeploySucceeded)
		} else {
			pipelines.Add(1)
			emit(ctx, TriggerPipelineCompleted)
		}
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mustCreate(t, eng, Task{Name: "deploy", TriggerEvent: TriggerPipelineCompleted})
	mustCreate(t, eng, Task{Name: "pipeline", TriggerEvent: TriggerDeploySucceeded})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	waitUntil(t, "subscription and first loop", func() bool {
		if deploys.Load() == 0 {
			emit(context.Background(), TriggerPipelineCompleted)
			time.Sleep(20 * time.Millisecond)
		}
		return pipelines.Load() > 0
	})
	time.Sleep(200 * time.Millisecond)
	eng.WaitIdle()
	if d, p := deploys.Load(), pipelines.Load(); d != 1 || p != 1 {
		t.Fatalf("expected one run each, got deploys=%d pipelines=%d", d, p)
	}
}

func TestCanceledTaskStartsNoFailureChain(t *testing.T) {
	started := make(chan struct{})
	var rollbacks atomic.Int32
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		if task.Name == "rollback" {
			rollbacks.Add(1)
			return "", nil
		}
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	rollback := mustCreate(t, eng, Task{Name: "rollback"})
	main := mustCreate(t, eng, Task{Name: "main", OnFailureTaskID: rollback.ID})

	done := make(chan error, 1)
	go func() {
		_, err := eng.RunNow(context.Background(), "ws-1", main.ID)
		done <- err
	}()
	<-started
	if !eng.CancelRunning("ws-1", main.ID) {
		t.Fatal("expected running task to be canceled")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	eng.WaitIdle()
	if rollbacks.Load() != 0 {
		t.Fatal("canceling a task must not start its failure chain")
	}
}

func TestShutdownEndsChainedTasks(t *testing.T) {
	chained := make(chan struct{})
	eng, err := NewEngine(t.TempDir(), nil, func(ctx context.Context, task Task) (string, error) {
		if task.Name == "second" {
			close(chained)
			<-ctx.Done()
			return "", ctx.Err()
		}
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	second := mustCreate(t, eng, Task{Name: "second"})
	first := mustCreate(t, eng, Task{Name: "first", OnSuccessTaskID: second.ID})

	ctx, cancel := context.WithCancel(context.Background())
	eng.Start(ctx)
	if _, err := eng.RunNow(context.Background(), "ws-1", first.ID); err != nil {
		t.Fatal(err)
	}
	<-chained
	cancel()
	select {
	case <-eng.stopDone:
	case <-time.After(5 * time.Second):
		t.Fatal("chained task kept running after shutdown")
	}
}

func TestDeleteRemovesWorkflowLinks(t *testing.T) {
	eng, err := NewEngine(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := mustCreate(t, eng, Task{Name: "target"})
	source := mustCreate(t, eng, Task{Name: "source", OnSuccessTaskID: target.ID, OnFailureTaskID: target.ID})
	if err := eng.Delete("ws-1", target.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := eng.Get("ws-1", source.ID); got.OnSuccessTaskID != "" || got.OnFailureTaskID != "" {
		t.Fatalf("expected links to the deleted task to be cleared, got %+v", got)
	}
}

func TestNotifyWebhookValidationAndFailureReporting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	b := bus.New(t.TempDir())
	eng, err := NewEngine(t.TempDir(), b, func(context.Context, Task) (string, error) { return "", errors.New("boom") })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Create("ws-1", Task{Name: "bad", Kind: KindDeploy, NotifyWebhookURL: "discord.com/x"}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("expected invalid webhook URL to be rejected, got %v", err)
	}

	unreachable := httptest.NewServer(nil)
	unreachable.Close()
	for _, base := range []string{srv.URL, unreachable.URL} {
		task := mustCreate(t, eng, Task{Name: "alert", NotifyWebhookURL: base + "/secret-token"})
		_, _ = eng.RunNow(context.Background(), "ws-1", task.ID)
	}
	eng.WaitIdle()
	reported := 0
	for _, ev := range b.History("ws-1", 50) {
		if strings.Contains(ev.Message, "konnte nicht zugestellt werden") {
			reported++
			if strings.Contains(ev.Message, "secret-token") {
				t.Fatalf("webhook secret leaked: %s", ev.Message)
			}
		}
	}
	if reported != 2 {
		t.Fatalf("expected 2 reported delivery failures, got %d", reported)
	}
}
