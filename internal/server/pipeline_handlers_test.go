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

// UI button starts (allowed Origin) count as the start-layer approval; requests without Origin keep the gate.
func TestUIStartsSkipStartApprovalGate(t *testing.T) {
	env := newIntegrationEnv(t, "start-gate-token")
	prov := &dxScriptedProvider{
		id: "start-gate-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		},
	}
	env.srv.deps.Registry.Register(prov)

	dir := t.TempDir()
	ws, err := env.store.AddWorkspace("Start Gate WS", dir, "Core", prov.ID())
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{{
		ID: "core", Name: "Core", Role: "backend", Path: dir, Provider: prov.ID(), RequireApproval: true,
	}}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	start := func(r *http.Request) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		env.srv.handleStartPipeline(rr, r)
		return rr
	}
	launch := func(r *http.Request) *httptest.ResponseRecorder {
		task, err := env.srv.deps.Tasks.Create(ws.ID, tasks.Task{Title: "Gate check", Status: tasks.StatusBacklog})
		if err != nil {
			t.Fatalf("Create task: %v", err)
		}
		r.SetPathValue("taskId", task.ID)
		rr := httptest.NewRecorder()
		env.srv.handleLaunchTask(rr, r)
		return rr
	}

	useWT := false
	startBody, _ := json.Marshal(map[string]any{"startLayer": "core", "ticket": "Gate check", "useWorktrees": useWT})
	launchBody, _ := json.Marshal(map[string]any{"mode": "pipeline", "useWorktrees": useWT})

	cases := []struct {
		name     string
		path     string
		body     []byte
		call     func(*http.Request) *httptest.ResponseRecorder
		origin   string
		wantGate bool
	}{
		{"start/ui", "/pipeline/start", startBody, start, "http://127.0.0.1:3333", false},
		{"start/no-origin", "/pipeline/start", startBody, start, "", true},
		{"launch/ui", "/tasks/x/launch", launchBody, launch, "http://127.0.0.1:3333", false},
		{"launch/no-origin", "/tasks/x/launch", launchBody, launch, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+tc.path, bytes.NewReader(tc.body))
			req.Host = "127.0.0.1:3333"
			req.SetPathValue("id", ws.ID)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rr := tc.call(req)
			if rr.Code != http.StatusAccepted {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			var resp struct {
				Run pipeline.PipelineRun `json:"run"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || resp.Run.ID == "" {
				t.Fatalf("decode run: %v body=%s", err, rr.Body.String())
			}
			t.Cleanup(func() { _, _ = env.srv.deps.Pipeline.Abort(ws.ID, resp.Run.ID) })
			if tc.wantGate {
				if resp.Run.Status != pipeline.RunAwaitingApproval {
					t.Fatalf("expected AWAITING_APPROVAL, got %s", resp.Run.Status)
				}
				return
			}
			waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, resp.Run.ID, func(r *pipeline.PipelineRun) bool {
				le := r.Layers["core"]
				return le != nil && le.Status == pipeline.StateRunning
			})
		})
	}
}
