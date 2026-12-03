package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

type dxScriptedProvider struct {
	id      string
	handler func(ctx context.Context, req providers.RunRequest) (string, error)
}

func (p *dxScriptedProvider) ID() string     { return p.id }
func (p *dxScriptedProvider) Name() string   { return p.id }
func (p *dxScriptedProvider) Binary() string { return p.id }
func (p *dxScriptedProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.id, Found: true}
}
func (p *dxScriptedProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *dxScriptedProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line}
}
func (p *dxScriptedProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	out, err := p.handler(ctx, req)
	if out != "" && onLine != nil {
		onLine(providers.ParsedLine{EventType: bus.EventChat, Message: out})
	}
	return err
}

func waitForPipelineState(t *testing.T, eng *pipeline.Engine, wsID, runID string, pred func(*pipeline.PipelineRun) bool) *pipeline.PipelineRun {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if run, err := eng.GetWorkspaceRun(wsID, runID); err == nil && pred(run) {
			return run
		}
		time.Sleep(20 * time.Millisecond)
	}
	run, _ := eng.GetWorkspaceRun(wsID, runID)
	t.Fatalf("timed out waiting for pipeline %s predicate; last run=%+v", runID, run)
	return nil
}

func TestGlobalSearchAcrossDomainsAndHotGraphOnly(t *testing.T) {
	env := newIntegrationEnv(t, "dx-token")

	// Workspace 1: prebuilt CodeGraph + custom subagent + task + pipeline + memory
	ws1Dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws1Dir, "alpha_handler.go"), []byte(`package main

import "net/http"

func AlphaSpecialHandler(w http.ResponseWriter, r *http.Request) {}

func register() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/alpha-special", AlphaSpecialHandler)
}
`), 0o644); err != nil {
		t.Fatalf("write go file: %v", err)
	}
	if _, err := env.srv.deps.GraphEngine.Rebuild(ws1Dir); err != nil {
		t.Fatalf("Rebuild graph for ws1: %v", err)
	}

	// Workspace 2: NO .zenit-graph/graph.json -> search must NOT trigger cold build
	ws2Dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws2Dir, "cold_only.go"), []byte("package main\nfunc ColdUnbuiltSymbol() {}\n"), 0o644); err != nil {
		t.Fatalf("write cold go file: %v", err)
	}

	ws1, err := env.store.AddWorkspace("AlphaPlatform", ws1Dir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace ws1: %v", err)
	}
	ws2, err := env.store.AddWorkspace("ColdRepo", ws2Dir, "Other", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace ws2: %v", err)
	}

	// Add custom subagent inside ws1
	if err := config.SaveSubagent(ws1Dir, "alpha-specialist.md", "---\nid: alpha-specialist\ntitle: Alpha Specialist Agent\ndescription: Handles alpha platform workflows\ncategory: engineering\ntags: [alpha, core]\n---\n\nFocus on alpha."); err != nil {
		t.Fatalf("SaveSubagent: %v", err)
	}

	// Add task
	if _, err := env.srv.deps.Tasks.Create(ws1.ID, tasks.Task{
		Title:       "Alpha billing migration",
		Description: "Migrate alpha invoices to v2 schema",
		Priority:    tasks.PriorityHigh,
		TargetLayer: "backend",
	}); err != nil {
		t.Fatalf("Tasks.Create: %v", err)
	}

	// Add memory entry
	if _, err := env.srv.deps.Memory.Create(ws1.ID, memory.Entry{
		Type:    memory.TypeADR,
		Title:   "Alpha caching ADR",
		Content: "Always keep alpha hot cache bounded",
		Tags:    []string{"alpha", "cache"},
		Pinned:  true,
	}); err != nil {
		t.Fatalf("Memory.Create: %v", err)
	}

	// Add saved template
	if _, err := env.srv.getDXStore().UpsertTemplate(config.SavedTemplate{
		Kind:        config.TemplateKindPrompt,
		Title:       "Alpha Release Checklist",
		Description: "Structured checklist for alpha releases",
		Prompt:      "Verify alpha deployment and smoke tests.",
		WorkspaceID: ws1.ID,
	}); err != nil {
		t.Fatalf("UpsertTemplate: %v", err)
	}

	// Add a completed pipeline run on ws1
	prov := &dxScriptedProvider{
		id: "dx-search-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			return "STATUS: DONE\nSUMMARY: Alpha pipeline finished", nil
		},
	}
	env.srv.deps.Registry.Register(prov)
	env.srv.deps.Pipeline.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix}, nil
	})
	if _, err := env.store.SetLayers(ws1.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: ws1Dir, Provider: prov.ID()},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	ws1Refreshed, _ := env.store.GetWorkspace(ws1.ID)
	useWT := false
	run, err := env.srv.deps.Pipeline.StartRun(ws1Refreshed, pipeline.StartRequest{
		StartLayer:   "backend",
		Ticket:       "Alpha search telemetry pipeline",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForPipelineState(t, env.srv.deps.Pipeline, ws1.ID, run.ID, func(r *pipeline.PipelineRun) bool {
		return r.Status == pipeline.RunDone
	})

	// 1. Unified search for "alpha" should hit all domains
	raw := env.doJSON(t, http.MethodGet, "/api/search?q=alpha", nil, http.StatusOK)
	resp := decodeJSON[GlobalSearchResponse](t, raw)
	if resp.Query != "alpha" {
		t.Fatalf("expected query=alpha, got %q", resp.Query)
	}
	if len(resp.Results) == 0 || len(resp.Hits) != len(resp.Results) {
		t.Fatalf("expected non-empty matching results & hits, got results=%d hits=%d", len(resp.Results), len(resp.Hits))
	}

	foundTypes := make(map[string]bool)
	for _, r := range resp.Results {
		foundTypes[r.Type] = true
		if r.Kind != r.Type {
			t.Fatalf("expected kind==type, got kind=%q type=%q", r.Kind, r.Type)
		}
		if r.Route == "" {
			t.Fatalf("expected non-empty route on hit %+v", r)
		}
	}
	for _, want := range []string{"workspace", "task", "pipeline", "agent", "template", "memory", "symbol", "route", "file"} {
		if !foundTypes[want] {
			t.Fatalf("expected search results to contain type %q, got types=%v (results=%+v)", want, foundTypes, resp.Results)
		}
	}

	// Verify descending score ordering
	for i := 1; i < len(resp.Results); i++ {
		if resp.Results[i].Score > resp.Results[i-1].Score {
			t.Fatalf("expected results sorted by score descending, got %d before %d", resp.Results[i-1].Score, resp.Results[i].Score)
		}
	}

	// 2. Builtin subagent catalog hit ("security")
	catRaw := env.doJSON(t, http.MethodGet, "/api/search?q=security-auditor&types=agent", nil, http.StatusOK)
	catResp := decodeJSON[GlobalSearchResponse](t, catRaw)
	if len(catResp.Results) == 0 || catResp.Results[0].Type != "agent" {
		t.Fatalf("expected builtin catalog agent hit for security-auditor, got %+v", catResp.Results)
	}

	// 3. Searching cold workspace must NOT build .zenit-graph/graph.json
	coldRaw := env.doJSON(t, http.MethodGet, "/api/search?q=ColdUnbuiltSymbol&workspaceId="+ws2.ID, nil, http.StatusOK)
	coldResp := decodeJSON[GlobalSearchResponse](t, coldRaw)
	if len(coldResp.Results) != 0 {
		t.Fatalf("expected 0 hits for unbuilt cold workspace symbol, got %+v", coldResp.Results)
	}
	if _, statErr := os.Stat(filepath.Join(ws2Dir, ".zenit-graph", "graph.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("search must NOT trigger cold CodeGraph build for %s; statErr=%v", ws2Dir, statErr)
	}

	// 4. Empty query returns clean empty response
	emptyRaw := env.doJSON(t, http.MethodGet, "/api/search?q=", nil, http.StatusOK)
	emptyResp := decodeJSON[GlobalSearchResponse](t, emptyRaw)
	if len(emptyResp.Results) != 0 || emptyResp.Total != 0 {
		t.Fatalf("expected empty search response, got %+v", emptyResp)
	}
}

func TestSystemDoctorEndpoint(t *testing.T) {
	env := newIntegrationEnv(t, "doctor-token")
	wsDir := t.TempDir()
	ws, err := env.store.AddWorkspace("DoctorWS", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	raw := env.doJSON(t, http.MethodGet, "/api/system/doctor", nil, http.StatusOK)
	rep := decodeJSON[doctor.Report](t, raw)
	if rep.CheckedAt.IsZero() {
		t.Fatalf("expected non-zero checkedAt in doctor report")
	}
	if len(rep.Checks) == 0 {
		t.Fatalf("expected non-empty doctor checks")
	}
	if rep.Summary.Pass+rep.Summary.Warn+rep.Summary.Fail != len(rep.Checks) {
		t.Fatalf("summary counts %+v do not match len(checks)=%d", rep.Summary, len(rep.Checks))
	}
	foundWS := false
	for _, c := range rep.Checks {
		if c.ID == "workspace-"+ws.ID && c.Status == doctor.StatusPass {
			foundWS = true
		}
	}
	if !foundWS {
		t.Fatalf("expected passing workspace check for %s in doctor report, got %+v", ws.ID, rep.Checks)
	}
}

func TestDXStoreCRUDTemplatesFavoritesRecentsAndJobRerun(t *testing.T) {
	env := newIntegrationEnv(t, "crud-token")
	wsDir := t.TempDir()
	ws, err := env.store.AddWorkspace("DXWorkspace", wsDir, "Core", "dx-rerun-prov")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// --- Templates CRUD ---
	listTplRaw := env.doJSON(t, http.MethodGet, "/api/templates", nil, http.StatusOK)
	listTpl := decodeJSON[struct {
		Templates []config.SavedTemplate `json:"templates"`
	}](t, listTplRaw)
	if len(listTpl.Templates) == 0 {
		t.Fatalf("expected curated built-in templates")
	}
	var builtinID string
	for _, tpl := range listTpl.Templates {
		if tpl.Builtin {
			builtinID = tpl.ID
			break
		}
	}
	if builtinID == "" {
		t.Fatalf("expected at least one builtin template")
	}

	// Deleting builtin template returns 403 Forbidden
	env.doJSON(t, http.MethodDelete, "/api/templates/"+builtinID, nil, http.StatusForbidden)

	// Save custom template
	saveTplRaw := env.doJSON(t, http.MethodPost, "/api/templates", map[string]any{
		"kind":        "prompt",
		"title":       "Custom Smoke Test",
		"description": "Run smoke suite",
		"prompt":      "Run all smoke tests and report failures.",
		"workspaceId": ws.ID,
	}, http.StatusOK)
	savedTpl := decodeJSON[struct {
		Template config.SavedTemplate `json:"template"`
	}](t, saveTplRaw).Template
	if savedTpl.ID == "" || savedTpl.Title != "Custom Smoke Test" {
		t.Fatalf("unexpected saved template: %+v", savedTpl)
	}

	// Delete custom template
	delTplRaw := env.doJSON(t, http.MethodDelete, "/api/templates/"+savedTpl.ID, nil, http.StatusOK)
	delTpl := decodeJSON[map[string]any](t, delTplRaw)
	if delTpl["deleted"] != savedTpl.ID {
		t.Fatalf("expected deleted=%q, got %+v", savedTpl.ID, delTpl)
	}
	// Deleting again returns 404
	env.doJSON(t, http.MethodDelete, "/api/templates/"+savedTpl.ID, nil, http.StatusNotFound)

	// --- Favorites CRUD ---
	addFavRaw := env.doJSON(t, http.MethodPost, "/api/user/favorites", map[string]any{
		"kind":        "workspace",
		"workspaceId": ws.ID,
		"label":       "DXWorkspace",
		"route":       "/cockpit",
	}, http.StatusOK)
	fav := decodeJSON[struct {
		Favorite config.UserFavorite `json:"favorite"`
	}](t, addFavRaw).Favorite
	if fav.ID == "" || fav.Label != "DXWorkspace" {
		t.Fatalf("unexpected favorite: %+v", fav)
	}

	listFavRaw := env.doJSON(t, http.MethodGet, "/api/user/favorites", nil, http.StatusOK)
	listFav := decodeJSON[struct {
		Favorites []config.UserFavorite `json:"favorites"`
	}](t, listFavRaw).Favorites
	if len(listFav) != 1 || listFav[0].ID != fav.ID {
		t.Fatalf("expected 1 favorite, got %+v", listFav)
	}

	env.doJSON(t, http.MethodDelete, "/api/user/favorites/"+fav.ID, nil, http.StatusOK)
	env.doJSON(t, http.MethodDelete, "/api/user/favorites/"+fav.ID, nil, http.StatusNotFound)

	// --- Recents CRUD ---
	rec1Raw := env.doJSON(t, http.MethodPost, "/api/user/recents", map[string]any{
		"kind":        "route",
		"workspaceId": ws.ID,
		"label":       "Pipelines",
		"route":       "/pipelines",
	}, http.StatusOK)
	rec1 := decodeJSON[struct {
		Recent  config.UserRecent   `json:"recent"`
		Recents []config.UserRecent `json:"recents"`
	}](t, rec1Raw)
	if rec1.Recent.Route != "/pipelines" || len(rec1.Recents) != 1 {
		t.Fatalf("unexpected recordRecent response: %+v", rec1)
	}
	env.doJSON(t, http.MethodPost, "/api/user/recents", map[string]any{
		"kind":        "route",
		"workspaceId": ws.ID,
		"label":       "Tasks",
		"route":       "/tasks",
	}, http.StatusOK)

	listRecRaw := env.doJSON(t, http.MethodGet, "/api/user/recents?limit=1", nil, http.StatusOK)
	listRec := decodeJSON[struct {
		Recents []config.UserRecent `json:"recents"`
	}](t, listRecRaw).Recents
	if len(listRec) != 1 || listRec[0].Route != "/tasks" {
		t.Fatalf("expected newest recent /tasks with limit=1, got %+v", listRec)
	}

	// --- Job Rerun ---
	var seenPromptMu sync.Mutex
	var seenPrompt string
	var ranCount atomic.Int32
	prov := &dxScriptedProvider{
		id: "dx-rerun-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			seenPromptMu.Lock()
			seenPrompt = req.Prompt
			seenPromptMu.Unlock()
			ranCount.Add(1)
			return "rerun done", nil
		},
	}
	env.srv.deps.Registry.Register(prov)

	includeGraphFalse := false
	env.wsRunner.RecordJobHistory(runner.Job{
		ID:          "hist-job-1",
		WorkspaceID: ws.ID,
		Provider:    prov.ID(),
		Mode:        "chat",
		AgentName:   "master",
		Prompt:      "Decorated system prompt wrapper...",
		RawPrompt:   "Fix flaky SSE reconnect logic",
		TaskSummary: "Fix flaky SSE reconnect logic",
		Context: runner.ContextOptions{
			IncludeGraph: &includeGraphFalse,
		},
		Status: runner.JobCompleted,
	})

	// Missing job -> 404
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/jobs/nonexistent/rerun", nil, http.StatusNotFound)

	rerunRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/jobs/hist-job-1/rerun", nil, http.StatusAccepted)
	rerunResp := decodeJSON[struct {
		Job     runner.Job                   `json:"job"`
		Runtime runner.WorkspaceRuntimeState `json:"runtime"`
	}](t, rerunRaw)
	if rerunResp.Job.ID == "" || rerunResp.Job.ID == "hist-job-1" {
		t.Fatalf("expected fresh rerun job ID, got %+v", rerunResp.Job)
	}
	if rerunResp.Job.RawPrompt != "Fix flaky SSE reconnect logic" {
		t.Fatalf("expected rerun to use original RawPrompt, got %q", rerunResp.Job.RawPrompt)
	}
	if rerunResp.Job.Context.IncludeGraph == nil || *rerunResp.Job.Context.IncludeGraph != false {
		t.Fatalf("expected rerun to preserve original Context options, got %+v", rerunResp.Job.Context)
	}

	// Wait for job worker goroutine to finish BOTH execution AND history persistence
	// so t.TempDir() cleanup never races with <dataDir>/jobs/<wsId>.json writes.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if ranCount.Load() > 0 && env.srv.deps.Runner.State(ws.ID).Status == runner.StatusIdle {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if ranCount.Load() == 0 {
		t.Fatalf("expected rerun job to execute on provider")
	}
	seenPromptMu.Lock()
	gotPrompt := seenPrompt
	seenPromptMu.Unlock()
	if !strings.Contains(gotPrompt, "Fix flaky SSE reconnect logic") {
		t.Fatalf("expected provider to receive original RawPrompt, got %q", gotPrompt)
	}
}

func TestEventsSSEHeadersReplayFilteringAndWSFilter(t *testing.T) {
	env := newIntegrationEnv(t, "sse-token")
	eventBus := env.srv.deps.Bus

	// Publish historical events before connecting
	ev1 := eventBus.Publish(bus.Event{
		WorkspaceID: "ws-sse",
		Provider:    "test",
		AgentName:   "agent-a",
		RunID:       "run-1",
		Type:        bus.EventTask,
		Message:     "first task",
	})
	_ = eventBus.Publish(bus.Event{
		WorkspaceID: "ws-sse",
		Provider:    "test",
		AgentName:   "metrics",
		RunID:       "run-1",
		Type:        bus.EventMetric,
		Message:     "cpu metric should be excluded",
	})
	ev3 := eventBus.Publish(bus.Event{
		WorkspaceID: "ws-sse",
		Provider:    "test",
		AgentName:   "agent-a",
		RunID:       "run-1",
		Type:        bus.EventChat,
		Message:     "replayed after ev1",
	})

	// 1. SSE with Last-Event-ID header + excludeTypes=metric
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.ts.URL+"/api/events/stream?workspaceId=ws-sse&excludeTypes=metric", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer sse-token")
	req.Header.Set("Last-Event-ID", ev1.ID)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE GET: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("expected X-Accel-Buffering: no, got %q", got)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected Content-Type: %q", resp.Header.Get("Content-Type"))
	}

	type sseFrame struct {
		retry string
		id    string
		event string
		data  string
	}
	framesCh := make(chan sseFrame, 16)
	go func() {
		defer close(framesCh)
		scanner := bufio.NewScanner(resp.Body)
		var cur sseFrame
		hasFields := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if hasFields {
					framesCh <- cur
					cur = sseFrame{}
					hasFields = false
				}
				continue
			}
			hasFields = true
			switch {
			case strings.HasPrefix(line, "retry: "):
				cur.retry = strings.TrimPrefix(line, "retry: ")
			case strings.HasPrefix(line, "id: "):
				cur.id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				cur.event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()

	readFrame := func() sseFrame {
		t.Helper()
		select {
		case f, ok := <-framesCh:
			if !ok {
				t.Fatalf("SSE stream closed unexpectedly")
			}
			return f
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for SSE frame")
			return sseFrame{}
		}
	}

	// First frame must be retry: 3000
	f0 := readFrame()
	if f0.retry != "3000" {
		t.Fatalf("expected initial retry: 3000 frame, got %+v", f0)
	}

	// Second frame must be replayed ev3 (metric was excluded, ev1 was before Last-Event-ID)
	f1 := readFrame()
	if f1.id != ev3.ID || f1.event != string(bus.EventChat) {
		t.Fatalf("expected replayed ev3 (%s/chat), got %+v", ev3.ID, f1)
	}
	var decoded1 bus.Event
	if err := json.Unmarshal([]byte(f1.data), &decoded1); err != nil || decoded1.Message != "replayed after ev1" {
		t.Fatalf("unexpected replayed payload: %q err=%v", f1.data, err)
	}

	// Publish live metric (excluded) + live task (delivered)
	eventBus.Publish(bus.Event{
		WorkspaceID: "ws-sse",
		Type:        bus.EventMetric,
		Message:     "live metric excluded",
	})
	evLive := eventBus.Publish(bus.Event{
		WorkspaceID: "ws-sse",
		Provider:    "test",
		AgentName:   "agent-a",
		RunID:       "run-1",
		Type:        bus.EventTask,
		Message:     "live task delivered",
	})

	f2 := readFrame()
	if f2.id != evLive.ID || f2.event != string(bus.EventTask) {
		t.Fatalf("expected live evLive (%s/task), got %+v", evLive.ID, f2)
	}
	cancel()

	// 2. SSE with ?lastEventId= query param (used by Angular stream.service.ts on reconnect)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodGet, env.ts.URL+"/api/events/stream?workspaceId=ws-sse&lastEventId="+ev3.ID+"&excludeTypes=metric", nil)
	req2.Header.Set("Authorization", "Bearer sse-token")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("SSE lastEventId GET: %v", err)
	}
	defer resp2.Body.Close()

	sc2 := bufio.NewScanner(resp2.Body)
	var lines2 []string
	for sc2.Scan() {
		line := sc2.Text()
		lines2 = append(lines2, line)
		if strings.Contains(line, evLive.ID) && strings.HasPrefix(line, "data: ") {
			break
		}
	}
	joined2 := strings.Join(lines2, "\n")
	if !strings.Contains(joined2, "retry: 3000") || !strings.Contains(joined2, "id: "+evLive.ID) {
		t.Fatalf("expected ?lastEventId= replay of %s, got:\n%s", evLive.ID, joined2)
	}
	if strings.Contains(joined2, "live metric excluded") {
		t.Fatalf("metric event leaked through excludeTypes=metric:\n%s", joined2)
	}
	cancel2()

	// 3. WebSocket stream filtering (excludeTypes=metric + runId=run-ws)
	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=ws-sse&runId=run-ws&excludeTypes=metric&token=sse-token"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket dial: %v", err)
	}
	defer conn.Close()

	// Give subscription a moment, then emit non-matching + matching events
	time.Sleep(30 * time.Millisecond)
	eventBus.Publish(bus.Event{WorkspaceID: "ws-sse", RunID: "run-ws", Type: bus.EventMetric, Message: "skip metric"})
	eventBus.Publish(bus.Event{WorkspaceID: "ws-sse", RunID: "other-run", Type: bus.EventTask, Message: "skip other run"})
	wantWS := eventBus.Publish(bus.Event{WorkspaceID: "ws-sse", RunID: "run-ws", Type: bus.EventTask, Message: "matched ws event"})

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var gotWS bus.Event
	if err := conn.ReadJSON(&gotWS); err != nil {
		t.Fatalf("ReadJSON from filtered WS: %v", err)
	}
	if gotWS.ID != wantWS.ID || gotWS.Message != "matched ws event" {
		t.Fatalf("expected filtered WS event %s, got %+v", wantWS.ID, gotWS)
	}
}

func TestSelectTaskPipelineLayerPrioritizesSteuererHub(t *testing.T) {
	wsWithHub := config.Workspace{
		ID: "ws-hub",
		Layers: []config.LayerConfig{
			{ID: "frontend", Name: "Frontend", Role: "frontend"},
			{ID: "backend", Name: "Backend", Role: "backend"},
			{ID: "steuerer", Name: "Steuerer", Role: "orchestrator"},
		},
	}

	// 1. No explicit or task target -> orchestrator/steuerer wins over backend & layers[0]
	if got := selectTaskPipelineLayer(wsWithHub, "", ""); got != "steuerer" {
		t.Fatalf("expected orchestrator hub 'steuerer', got %q", got)
	}

	// 2. Role == orchestrator with custom ID still wins over backend
	wsCustomHub := config.Workspace{
		ID: "ws-custom-hub",
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Backend", Role: "backend"},
			{ID: "chief-hub", Name: "Chief", Role: "orchestrator"},
		},
	}
	if got := selectTaskPipelineLayer(wsCustomHub, "", ""); got != "chief-hub" {
		t.Fatalf("expected custom orchestrator 'chief-hub', got %q", got)
	}

	// 3. Explicit layer override wins
	if got := selectTaskPipelineLayer(wsWithHub, "frontend", "backend"); got != "frontend" {
		t.Fatalf("expected explicit layer 'frontend', got %q", got)
	}

	// 4. Valid taskTargetLayer wins when explicit is empty
	if got := selectTaskPipelineLayer(wsWithHub, "", "backend"); got != "backend" {
		t.Fatalf("expected task target layer 'backend', got %q", got)
	}

	// 5. Fallback to backend when no orchestrator exists
	wsNoHub := config.Workspace{
		ID: "ws-no-hub",
		Layers: []config.LayerConfig{
			{ID: "frontend", Name: "Frontend", Role: "frontend"},
			{ID: "backend", Name: "Backend", Role: "backend"},
		},
	}
	if got := selectTaskPipelineLayer(wsNoHub, "", ""); got != "backend" {
		t.Fatalf("expected fallback 'backend', got %q", got)
	}
}

func TestDeleteWorkspaceAbortsActivePipeline(t *testing.T) {
	env := newIntegrationEnv(t, "del-token")
	repoDir := t.TempDir()

	started := make(chan struct{})
	canceled := make(chan struct{})
	var closeStartedOnce sync.Once
	var closeCanceledOnce sync.Once

	prov := &dxScriptedProvider{
		id: "dx-blocking-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			closeStartedOnce.Do(func() { close(started) })
			<-ctx.Done()
			closeCanceledOnce.Do(func() { close(canceled) })
			return "", ctx.Err()
		},
	}
	env.srv.deps.Registry.Register(prov)
	env.srv.deps.Pipeline.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix}, nil
	})

	ws, err := env.store.AddWorkspace("DeleteMeWS", repoDir, "Core", prov.ID())
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: prov.ID()},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	ws, _ = env.store.GetWorkspace(ws.ID)

	useWT := false
	run, err := env.srv.deps.Pipeline.StartRun(ws, pipeline.StartRequest{
		StartLayer:   "backend",
		Ticket:       "Long running job to abort on delete",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for pipeline layer to start")
	}

	// Delete workspace via HTTP -> must call Pipeline.Abort(id, run.ID) with correct arg order
	env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID, nil, http.StatusOK)

	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected active pipeline context to be canceled when workspace was deleted")
	}

	gotRun, ok := env.srv.deps.Pipeline.GetRun(run.ID)
	if !ok {
		t.Fatalf("expected run %s to remain inspectable", run.ID)
	}
	if gotRun.Status != pipeline.RunAborted {
		t.Fatalf("expected pipeline run status ABORTED after workspace delete, got %s", gotRun.Status)
	}
}

func TestPipelineHTTPHandlersApproveLayerRetryHookArtifactsCloneDelete(t *testing.T) {
	env := newIntegrationEnv(t, "pipe-token")

	backendDir := t.TempDir()
	frontendDir := t.TempDir()
	uiDir := t.TempDir()

	var hookFailOnce atomic.Bool
	hookFailOnce.Store(true)

	prov := &dxScriptedProvider{
		id: "dx-pipe-prov",
		handler: func(ctx context.Context, req providers.RunRequest) (string, error) {
			switch req.WorkspacePath {
			case frontendDir:
				if strings.Contains(req.Prompt, "UPSTREAM_RESULT") || strings.Contains(req.Prompt, "Backend endpoint ready") || strings.Contains(req.Prompt, "UI button ready") {
					return "STATUS: DONE\nSUMMARY: Frontend integrated", nil
				}
				return "STATUS: NEEDS_UPSTREAM\nTARGET_LAYER: backend\nREQUEST: Add search endpoint", nil
			case backendDir:
				return "STATUS: DONE\nSUMMARY: Backend endpoint ready", nil
			case uiDir:
				return "STATUS: DONE\nSUMMARY: UI button ready", nil
			default:
				return "STATUS: DONE\nSUMMARY: Generic layer done", nil
			}
		},
	}
	env.srv.deps.Registry.Register(prov)
	env.srv.deps.Pipeline.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix}, nil
	})
	env.srv.deps.Pipeline.SetHookRunner(func(ctx context.Context, dir, cmd string) (string, error) {
		if dir == backendDir && hookFailOnce.CompareAndSwap(true, false) {
			return "test failed once", errors.New("exit status 1")
		}
		return "all hooks ok", nil
	})

	ws, err := env.store.AddWorkspace("PipeOpsWS", frontendDir, "Core", prov.ID())
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{
			ID:         "frontend",
			Name:       "Frontend",
			Role:       "frontend",
			Path:       frontendDir,
			Provider:   prov.ID(),
			CanRequest: []string{"backend", "ui"},
		},
		{
			ID:              "backend",
			Name:            "Backend",
			Role:            "backend",
			Path:            backendDir,
			Provider:        prov.ID(),
			RequireApproval: true,
			PostHook:        "go test ./...",
		},
		{
			ID:              "ui",
			Name:            "UI Kit",
			Role:            "ui-lib",
			Path:            uiDir,
			Provider:        prov.ID(),
			RequireApproval: true,
		},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// 1. Start pipeline via HTTP
	useWT := false
	startRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/start", map[string]any{
		"startLayer":   "frontend",
		"ticket":       "Implement unified search bar",
		"useWorktrees": useWT,
		"autoRetry":    false,
	}, http.StatusAccepted)
	startedRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, startRaw).Run

	// Wait for AWAITING_APPROVAL on backend
	waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, startedRun.ID, func(r *pipeline.PipelineRun) bool {
		return r.Status == pipeline.RunAwaitingApproval && r.PendingApproval != nil && r.PendingApproval.TargetLayer == "backend"
	})

	// 2. GET /api/workspaces/{id}/pipeline/{runId}
	getRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID, nil, http.StatusOK)
	gotRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, getRaw).Run
	if gotRun.ID != startedRun.ID || gotRun.Status != pipeline.RunAwaitingApproval {
		t.Fatalf("unexpected single run response: %+v", gotRun)
	}

	// 3. POST /api/workspaces/{id}/pipeline/{runId}/approve targeting specific layerId="backend"
	approveRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/approve", map[string]any{
		"approved": true,
		"reason":   "Looks good",
		"layerId":  "backend",
	}, http.StatusOK)
	approvedRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, approveRaw).Run
	if approvedRun.ID != startedRun.ID {
		t.Fatalf("unexpected approve response: %+v", approvedRun)
	}

	// Backend postHook fails on first execution -> FAILED_HOOK
	waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, startedRun.ID, func(r *pipeline.PipelineRun) bool {
		le := r.Layers["backend"]
		return r.Status == pipeline.RunFailed && le != nil && le.Status == pipeline.StateFailedHook
	})

	// 4. POST /api/workspaces/{id}/pipeline/{runId}/retry-hook -> re-runs hook only and completes pipeline!
	retryHookRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/retry-hook", map[string]any{
		"layerId": "backend",
	}, http.StatusAccepted)
	retryHookRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, retryHookRaw).Run
	if retryHookRun.ID != startedRun.ID {
		t.Fatalf("unexpected retry-hook response: %+v", retryHookRun)
	}

	waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, startedRun.ID, func(r *pipeline.PipelineRun) bool {
		return r.Status == pipeline.RunDone
	})

	// 5. GET /api/workspaces/{id}/pipeline/{runId}/artifacts
	artRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/artifacts", nil, http.StatusOK)
	artResp := decodeJSON[struct {
		RunID       string                 `json:"runId"`
		WorkspaceID string                 `json:"workspaceId"`
		Artifacts   []pipelineArtifactItem `json:"artifacts"`
	}](t, artRaw)
	if artResp.RunID != startedRun.ID || artResp.WorkspaceID != ws.ID {
		t.Fatalf("unexpected artifacts metadata: %+v", artResp)
	}
	if len(artResp.Artifacts) == 0 {
		t.Fatalf("expected persisted layer artifacts, got empty slice")
	}

	// 6. GET /api/workspaces/{id}/pipeline/{runId}/review?statOnly=true&layerId=backend
	revRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/review?statOnly=true&layerId=backend", nil, http.StatusOK)
	revResp := decodeJSON[pipeline.PipelineReview](t, revRaw)
	if revResp.RunID != startedRun.ID || len(revResp.Layers) != 1 || revResp.Layers[0].LayerID != "backend" {
		t.Fatalf("expected filtered statOnly review for backend only, got %+v", revResp)
	}

	// 7. POST /api/workspaces/{id}/pipeline/{runId}/prs with dryRun=true
	prRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/prs", map[string]any{
		"dryRun": true,
	}, http.StatusOK)
	prResp := decodeJSON[pipeline.LinkedPRsResult](t, prRaw)
	if !prResp.DryRun || prResp.RunID != startedRun.ID {
		t.Fatalf("expected dryRun linked PR preview response, got %+v", prResp)
	}

	// 8. POST /api/workspaces/{id}/pipeline/{runId}/merge (no git changes -> skipped, allOk=true)
	mergeRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/merge", map[string]any{
		"strategy":          "merge",
		"cleanupAfterMerge": false,
	}, http.StatusOK)
	mergeResp := decodeJSON[struct {
		Strategy string                              `json:"strategy"`
		AllOk    bool                                `json:"allOk"`
		Merged   []pipeline.PipelineMergeLayerResult `json:"merged"`
		Results  []pipeline.PipelineMergeLayerResult `json:"results"`
	}](t, mergeRaw)
	if mergeResp.Strategy != "no-ff" || !mergeResp.AllOk || len(mergeResp.Merged) != len(mergeResp.Results) {
		t.Fatalf("unexpected merge response: %+v", mergeResp)
	}

	// 9. POST /api/workspaces/{id}/pipeline/{runId}/clone with ticket override
	cloneRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+startedRun.ID+"/clone", map[string]any{
		"startLayer": "backend",
		"ticket":     "Cloned follow-up ticket",
	}, http.StatusAccepted)
	clonedRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, cloneRaw).Run
	if clonedRun.ID == "" || clonedRun.ID == startedRun.ID || clonedRun.Ticket != "Cloned follow-up ticket" {
		t.Fatalf("unexpected cloned run: %+v", clonedRun)
	}
	waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, clonedRun.ID, func(r *pipeline.PipelineRun) bool {
		return r.Status == pipeline.RunDone
	})

	// 10. POST /api/workspaces/{id}/pipeline/{runId}/retry with layerOnly + model/effort overrides
	retryRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/pipeline/"+clonedRun.ID+"/retry", map[string]any{
		"layerId":   "backend",
		"note":      "Verify layer-only retry with explicit model/effort",
		"layerOnly": true,
		"provider":  prov.ID(),
		"model":     "custom-model-v1",
		"effort":    "high",
	}, http.StatusAccepted)
	retriedRun := decodeJSON[struct {
		Run pipeline.PipelineRun `json:"run"`
	}](t, retryRaw).Run
	if retriedRun.ID != clonedRun.ID {
		t.Fatalf("unexpected retried run: %+v", retriedRun)
	}
	doneRetried := waitForPipelineState(t, env.srv.deps.Pipeline, ws.ID, clonedRun.ID, func(r *pipeline.PipelineRun) bool {
		le := r.Layers["backend"]
		return r.Status == pipeline.RunDone && le != nil && le.Model == "custom-model-v1"
	})
	if doneRetried.Layers["backend"].Effort != "high" {
		t.Fatalf("expected effort='high' on retried backend layer, got %+v", doneRetried.Layers["backend"])
	}

	// 11. DELETE /api/workspaces/{id}/pipeline/{runId}
	delRaw := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/pipeline/"+clonedRun.ID, nil, http.StatusOK)
	delResp := decodeJSON[map[string]any](t, delRaw)
	if delResp["deleted"] != true {
		t.Fatalf("expected deleted: true, got %+v", delResp)
	}
	// Fetching deleted run returns 404
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/pipeline/"+clonedRun.ID, nil, http.StatusNotFound)
}
