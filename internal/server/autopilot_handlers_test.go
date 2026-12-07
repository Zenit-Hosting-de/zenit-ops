package server

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func initTestGitRepo(t *testing.T, dir string, tag string, extraCommit string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "chore: initial commit")
	if tag != "" {
		runGit("tag", tag)
	}
	if extraCommit != "" {
		if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte(extraCommit+"\n"), 0o644); err != nil {
			t.Fatalf("write feature.txt: %v", err)
		}
		runGit("add", ".")
		runGit("commit", "-m", extraCommit)
	}
}

func TestAutopilotAndGoalsHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "test-autopilot-token")

	wsDir := t.TempDir()
	ws, err := env.store.AddWorkspace("Autopilot WS", wsDir, "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. GET /api/workspaces/{id}/autopilot (defaults)
	rawGet := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/autopilot", nil, http.StatusOK)
	snap := decodeJSON[struct {
		Autopilot   autopilot.WorkspaceConfig `json:"autopilot"`
		Goals       []autopilot.Goal          `json:"goals"`
		ActiveRuns  int                       `json:"activeRuns"`
		QueuedTasks int                       `json:"queuedTasks"`
	}](t, rawGet)
	if snap.Autopilot.Enabled {
		t.Fatalf("expected default autopilot enabled=false")
	}
	if snap.Autopilot.MaxConcurrentPipelines != 3 {
		t.Fatalf("expected default maxConcurrentPipelines=3, got %d", snap.Autopilot.MaxConcurrentPipelines)
	}

	// 2. PUT /api/workspaces/{id}/autopilot (partial merge preserves defaults)
	rawPut := env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/autopilot", map[string]any{
		"enabled":                true,
		"maxConcurrentPipelines": 2,
		"autoCreatePRs":          true,
	}, http.StatusOK)
	putResp := decodeJSON[struct {
		Autopilot autopilot.WorkspaceConfig `json:"autopilot"`
	}](t, rawPut)
	if !putResp.Autopilot.Enabled || putResp.Autopilot.MaxConcurrentPipelines != 2 || !putResp.Autopilot.AutoCreatePRs {
		t.Fatalf("unexpected updated autopilot config: %+v", putResp.Autopilot)
	}
	if !putResp.Autopilot.UseWorktrees || !putResp.Autopilot.EnableVerifier {
		t.Fatalf("expected partial PUT to preserve UseWorktrees/EnableVerifier defaults, got %+v", putResp.Autopilot)
	}

	// 3. POST /api/workspaces/{id}/autopilot/tick
	rawTick := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/autopilot/tick", map[string]any{}, http.StatusOK)
	tickRes := decodeJSON[autopilot.TickResult](t, rawTick)
	if tickRes.WorkspaceID != ws.ID {
		t.Fatalf("expected tick workspaceId=%s, got %s", ws.ID, tickRes.WorkspaceID)
	}

	// 4. POST /api/workspaces/{id}/goals (with autoDecompose="instant")
	rawCreate := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/goals", map[string]any{
		"title":            "Ship v2.0 Autopilot",
		"description":      "Full autonomous goal execution",
		"priority":         "high",
		"targetReleaseTag": "v2.0.0",
		"autoDecompose":    "instant",
	}, http.StatusCreated)
	createResp := decodeJSON[struct {
		Goal           autopilot.Goal `json:"goal"`
		Tasks          []tasks.Task   `json:"tasks"`
		DecomposeJobID string         `json:"decomposeJobId"`
	}](t, rawCreate)
	if createResp.Goal.ID == "" || createResp.Goal.Title != "Ship v2.0 Autopilot" {
		t.Fatalf("unexpected created goal: %+v", createResp.Goal)
	}
	if len(createResp.Tasks) != 3 {
		t.Fatalf("expected 3 decomposed tasks for single-repo workspace, got %d", len(createResp.Tasks))
	}
	if createResp.Goal.Progress.TotalTasks != 3 {
		t.Fatalf("expected goal progress totalTasks=3, got %+v", createResp.Goal.Progress)
	}

	goalID := createResp.Goal.ID

	// 5. GET /api/workspaces/{id}/goals
	rawList := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/goals", nil, http.StatusOK)
	listResp := decodeJSON[struct {
		Goals []autopilot.Goal `json:"goals"`
	}](t, rawList)
	if len(listResp.Goals) != 1 || listResp.Goals[0].ID != goalID {
		t.Fatalf("expected 1 goal with id %s, got %+v", goalID, listResp.Goals)
	}

	// 6. PUT /api/workspaces/{id}/goals/{goalId}
	rawUpd := env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/goals/"+goalID, map[string]any{
		"title":    "Ship v2.1 Autopilot",
		"priority": "critical",
	}, http.StatusOK)
	updGoal := decodeJSON[autopilot.Goal](t, rawUpd)
	if updGoal.Title != "Ship v2.1 Autopilot" || updGoal.Priority != tasks.PriorityCritical {
		t.Fatalf("unexpected updated goal: %+v", updGoal)
	}

	// 7. POST /api/workspaces/{id}/goals/{goalId}/start & pause
	rawStart := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/goals/"+goalID+"/start", map[string]any{}, http.StatusOK)
	startResp := decodeJSON[struct {
		Goal autopilot.Goal       `json:"goal"`
		Tick autopilot.TickResult `json:"tick"`
	}](t, rawStart)
	if startResp.Goal.Status != autopilot.GoalActive {
		t.Fatalf("expected goal status=active after start, got %s", startResp.Goal.Status)
	}

	rawPause := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/goals/"+goalID+"/pause", map[string]any{}, http.StatusOK)
	pauseResp := decodeJSON[struct {
		Goal autopilot.Goal `json:"goal"`
	}](t, rawPause)
	if pauseResp.Goal.Status != autopilot.GoalPaused {
		t.Fatalf("expected goal status=paused after pause, got %s", pauseResp.Goal.Status)
	}

	// 8. POST /api/workspaces/{id}/goals/{goalId}/decompose (instant)
	rawDecomp := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/goals/"+goalID+"/decompose", map[string]any{
		"mode": "instant",
	}, http.StatusOK)
	decompResp := decodeJSON[struct {
		Goal  autopilot.Goal `json:"goal"`
		Tasks []tasks.Task   `json:"tasks"`
	}](t, rawDecomp)
	if len(decompResp.Tasks) != 3 {
		t.Fatalf("expected 3 newly decomposed tasks, got %d", len(decompResp.Tasks))
	}

	// 9. POST /api/workspaces/{id}/tasks with goalId, dependsOn, releaseTag
	depTaskID := createResp.Tasks[0].ID
	rawTask := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/tasks", map[string]any{
		"title":      "Follow-up release verification",
		"priority":   "high",
		"goalId":     goalID,
		"dependsOn":  []string{depTaskID},
		"releaseTag": "v2.1.0",
	}, http.StatusCreated)
	createdTask := decodeJSON[tasks.Task](t, rawTask)
	if createdTask.GoalID != goalID || len(createdTask.DependsOn) != 1 || createdTask.DependsOn[0] != depTaskID || createdTask.ReleaseTag != "v2.1.0" {
		t.Fatalf("expected goalId/dependsOn/releaseTag on task, got %+v", createdTask)
	}

	// 10. DELETE /api/workspaces/{id}/goals/{goalId}?deleteTasks=true
	rawDel := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/goals/"+goalID+"?deleteTasks=true", nil, http.StatusOK)
	delResp := decodeJSON[struct {
		Deleted string `json:"deleted"`
	}](t, rawDel)
	if delResp.Deleted != goalID {
		t.Fatalf("expected deleted=%s, got %s", goalID, delResp.Deleted)
	}
	if remaining := env.srv.deps.Tasks.ListByGoal(ws.ID, goalID); len(remaining) != 0 {
		t.Fatalf("expected 0 tasks remaining for deleted goal, got %d", len(remaining))
	}
}

func TestPipelineResumeHandler(t *testing.T) {
	env := newIntegrationEnv(t, "test-resume-token")

	// Configure a fast custom provider that exits 0 immediately.
	customCfg := config.CustomProviderConfig{
		Label:   "mock-ok",
		Command: "sh",
		Args:    []string{"-c", "echo ok"},
	}
	if err := env.store.SetCustomProvider(customCfg); err != nil {
		t.Fatalf("SetCustomProvider: %v", err)
	}
	env.srv.deps.Registry.UpdateCustom(customCfg)

	wsDir := t.TempDir()
	backendDir := filepath.Join(wsDir, "backend")
	frontendDir := filepath.Join(wsDir, "frontend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatalf("mkdir backend: %v", err)
	}
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatalf("mkdir frontend: %v", err)
	}

	ws, err := env.store.AddWorkspace("Resume WS", wsDir, "custom", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	ws.Layers = []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: backendDir, Provider: "custom"},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: frontendDir, Provider: "custom", DependsOn: []string{"backend"}},
	}
	if _, err := env.store.SetLayers(ws.ID, ws.Layers); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Non-existent run returns 404.
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/nonexistent-run/resume", map[string]any{}, http.StatusNotFound)

	// Start a run, abort it, then resume it via HTTP endpoint.
	useWorktrees := false
	run, err := env.srv.deps.Pipeline.StartRun(ws, pipeline.StartRequest{
		StartLayer:   "backend",
		Ticket:       "Verify HTTP resume",
		UseWorktrees: &useWorktrees,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	// Wait briefly until run completes or abort it if still running; if it already completed,
	// test that resuming a DONE run returns 409 Conflict, and also test abort+resume with a slower run.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := env.srv.deps.Pipeline.GetWorkspaceRun(ws.ID, run.ID)
		if err == nil && cur.Status == pipeline.RunDone {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Configure a slightly slower provider so we can reliably abort before completion and resume via HTTP.
	slowCfg := config.CustomProviderConfig{
		Label:   "mock-slow",
		Command: "sh",
		Args:    []string{"-c", "sleep 0.4; echo ok"},
	}
	_ = env.store.SetCustomProvider(slowCfg)
	env.srv.deps.Registry.UpdateCustom(slowCfg)

	run2, err := env.srv.deps.Pipeline.StartRun(ws, pipeline.StartRequest{
		StartLayer:   "backend",
		Ticket:       "Abort and resume via HTTP",
		UseWorktrees: &useWorktrees,
	})
	if err != nil {
		t.Fatalf("StartRun 2: %v", err)
	}
	if _, err := env.srv.deps.Pipeline.Abort(ws.ID, run2.ID); err != nil {
		t.Fatalf("Abort: %v", err)
	}

	// Switch back to fast provider and resume via HTTP POST .../resume.
	_ = env.store.SetCustomProvider(customCfg)
	env.srv.deps.Registry.UpdateCustom(customCfg)

	// Resume is refused with 409 until the aborted worker has exited.
	resumePath := "/api/workspaces/" + ws.ID + "/pipeline/" + run2.ID + "/resume"
	var rawRes []byte
	for deadline := time.Now().Add(5 * time.Second); rawRes == nil; time.Sleep(25 * time.Millisecond) {
		resp, err := env.client.Post(env.ts.URL+resumePath, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("POST %s: %v", resumePath, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusAccepted:
			rawRes = body
		case resp.StatusCode != http.StatusConflict || time.Now().After(deadline):
			t.Fatalf("POST %s: got status %d, want 202; body=%s", resumePath, resp.StatusCode, body)
		}
	}
	resumed := decodeJSON[pipeline.PipelineRun](t, rawRes)
	if resumed.ID != run2.ID {
		t.Fatalf("expected resumed run ID %s, got %s", run2.ID, resumed.ID)
	}
	if resumed.Status != pipeline.RunRunning && resumed.Status != pipeline.RunDone {
		t.Fatalf("expected resumed run status running or done, got %s", resumed.Status)
	}

	// Wait for resumed run to finish cleanly before TempDir cleanup.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := env.srv.deps.Pipeline.GetWorkspaceRun(ws.ID, run2.ID)
		if err == nil && (cur.Status == pipeline.RunDone || cur.Status == pipeline.RunFailed || cur.Status == pipeline.RunAborted) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestMultiRepoReleasePlanHandler(t *testing.T) {
	env := newIntegrationEnv(t, "test-multi-release-token")

	forgeSvc, err := gitforge.NewService(env.dataDir)
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	env.srv.deps.Forge = forgeSvc

	wsDir := t.TempDir()
	uiLibDir := filepath.Join(wsDir, "ui-lib")
	backendDir := filepath.Join(wsDir, "backend")
	frontendDir := filepath.Join(wsDir, "frontend")
	orchDir := filepath.Join(wsDir, "orchestrator")

	initTestGitRepo(t, uiLibDir, "v1.0.0", "feat: add badge component")
	initTestGitRepo(t, backendDir, "v2.1.0", "fix: race condition in worker")
	initTestGitRepo(t, frontendDir, "v1.5.0", "")
	if err := os.MkdirAll(orchDir, 0o755); err != nil {
		t.Fatalf("mkdir orch: %v", err)
	}

	ws, err := env.store.AddWorkspace("Multi Release WS", wsDir, "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	// Intentionally register layers out of topological order to verify sorting.
	_, err = env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "steuerer", Name: "Steuerer", Role: "orchestrator", Path: orchDir, Access: config.AccessReadOnly},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: frontendDir},
		{ID: "backend", Name: "Backend", Role: "backend", Path: backendDir},
		{ID: "ui-lib", Name: "UI Lib", Role: "ui-lib", Path: uiLibDir},
	})
	if err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	raw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/forge/releases/multi-plan", map[string]any{}, http.StatusOK)
	resp := decodeJSON[struct {
		WorkspaceID string                      `json:"workspaceId"`
		Layers      []multiRepoReleaseLayerPlan `json:"layers"`
		AllReady    bool                        `json:"allReady"`
	}](t, raw)

	if resp.WorkspaceID != ws.ID {
		t.Fatalf("expected workspaceId=%s, got %s", ws.ID, resp.WorkspaceID)
	}
	if len(resp.Layers) != 3 {
		t.Fatalf("expected 3 non-orchestrator layers, got %d (%+v)", len(resp.Layers), resp.Layers)
	}
	// Verify topological order: ui-lib -> backend -> frontend
	if resp.Layers[0].LayerID != "ui-lib" || resp.Layers[1].LayerID != "backend" || resp.Layers[2].LayerID != "frontend" {
		t.Fatalf("unexpected topological layer order: [%s, %s, %s]", resp.Layers[0].LayerID, resp.Layers[1].LayerID, resp.Layers[2].LayerID)
	}
	if resp.Layers[0].CurrentTag != "v1.0.0" || resp.Layers[0].BumpType != "minor" || resp.Layers[0].CommitsCount != 1 {
		t.Fatalf("unexpected ui-lib release plan: %+v", resp.Layers[0])
	}
	if resp.Layers[1].CurrentTag != "v2.1.0" || resp.Layers[1].BumpType != "patch" || resp.Layers[1].CommitsCount != 1 {
		t.Fatalf("unexpected backend release plan: %+v", resp.Layers[1])
	}
	if resp.Layers[2].CurrentTag != "v1.5.0" || resp.Layers[2].BumpType != "none" || resp.Layers[2].CommitsCount != 0 {
		t.Fatalf("unexpected frontend release plan: %+v", resp.Layers[2])
	}
	if !resp.AllReady {
		t.Fatalf("expected allReady=true for clean git repos, got false (layers=%+v)", resp.Layers)
	}
}
