package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestLaunchTaskClearsLastError(t *testing.T) {
	env := newIntegrationEnv(t, "launch-lasterror-token")
	prov := &dxScriptedProvider{
		id: "launch-lasterror-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		},
	}
	env.srv.deps.Registry.Register(prov)

	dir := t.TempDir()
	ws, err := env.store.AddWorkspace("Relaunch WS", dir, "Core", prov.ID())
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{{
		ID: "core", Name: "Core", Role: "backend", Path: dir, Provider: prov.ID(),
	}}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	task, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Parked", Status: tasks.StatusInProgress, LastError: "x"})
	if err != nil {
		t.Fatalf("Create task: %v", err)
	}

	body, _ := json.Marshal(map[string]any{"mode": "pipeline", "useWorktrees": false})
	req := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks/"+task.ID+"/launch", bytes.NewReader(body))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("taskId", task.ID)
	rr := httptest.NewRecorder()
	env.srv.handleLaunchTask(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Task tasks.Task `json:"task"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.srv.deps.Pipeline.Abort(ws.ID, resp.Task.PipelineRunID)
		waitForPipelineTerminal(t, env, ws.ID, resp.Task.PipelineRunID)
	})
	// Let the run settle before cleanup aborts it; a still-starting run writes into the data dir after TempDir removal.
	waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, resp.Task.PipelineRunID, func(r *pipeline.PipelineRun) bool {
		le := r.Layers["core"]
		return le != nil && le.Status == pipeline.StateRunning
	})
	got, _ := env.srv.deps.Tasks.Get(ws.ID, task.ID)
	if got.LastError != "" || got.PipelineRunID == "" || got.PipelineRunID != resp.Task.PipelineRunID {
		t.Fatalf("expected cleared lastError and new run id, got %+v", got)
	}
}
