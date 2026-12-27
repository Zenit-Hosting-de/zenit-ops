package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func TestRunnerEnqueueFallbacksContextLayersAndErrors(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	layerDir := filepath.Join(wsDir, "backend")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layerDir, "service.go"), []byte("package backend\nfunc HandleOrder() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Put verifier persona only in workspace root to cover cross-layer fallback lookup.
	agentsDir := filepath.Join(wsDir, ".agent", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	verifierMD := "---\nid: verifier\nprovider: custom-p\nmodel: m-ver\neffort: high\naccess: read-only\ntimeout_sec: 45\n---\n# Verifier\nCheck everything.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "verifier.md"), []byte(verifierMD), 0o644); err != nil {
		t.Fatal(err)
	}

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	mock := &mockSubagentProvider{id: "custom-p"}
	storeDefault := &mockSubagentProvider{id: "store-default"}
	layerProv := &mockSubagentProvider{id: "layer-prov"}
	r.registry.Register(mock)
	r.registry.Register(storeDefault)
	r.registry.Register(layerProv)

	if err := store.SetDefaultProvider("store-default"); err != nil {
		t.Fatalf("SetDefaultProvider: %v", err)
	}

	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	host, err := sshStore.Add(sshclient.Host{Name: "AppNode", Host: "10.0.0.5", Port: 22, User: "ops"})
	if err != nil {
		t.Fatalf("sshStore.Add: %v", err)
	}
	grp, err := sshStore.UpsertGroup(sshclient.SSHGroup{
		Name:       "BackendOps",
		HostIDs:    []string{host.ID},
		AccessMode: sshclient.AccessReadOnly,
	})
	if err != nil {
		t.Fatalf("sshStore.UpsertGroup: %v", err)
	}
	r.SetSSHStore(sshStore)

	ws, err := store.AddWorkspace("LayerRepo", wsDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	layers := []config.LayerConfig{{
		ID:        "be",
		Name:      "Backend",
		Role:      "backend",
		Path:      "backend",
		Provider:  "layer-prov",
		SSHGroups: []string{grp.ID},
	}}
	if _, err := store.SetLayers(ws.ID, layers); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Unknown provider error
	if _, err := r.EnqueueWithOptions(ws, EnqueueOptions{Provider: "does-not-exist", Prompt: "hi"}); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Fatalf("expected unknown provider error, got %v", err)
	}

	// Fallback to store.Snapshot().DefaultProvider when ws.DefaultProvider and opts.Provider are empty
	jDefault, err := r.EnqueueWithOptions(ws, EnqueueOptions{Prompt: "use store default"})
	if err != nil {
		t.Fatalf("store default enqueue: %v", err)
	}
	if jDefault.Provider != "store-default" || jDefault.Mode != "chat" || jDefault.AgentName != "master" {
		t.Fatalf("unexpected default job metadata: provider=%q mode=%q agent=%q", jDefault.Provider, jDefault.Mode, jDefault.AgentName)
	}
	_, _, _ = r.WaitJob(context.Background(), jDefault.ID)

	// Layer loaded from storedWS.Layers + matchedLayer.Provider + SSH group override + codegraph + IncludePolicies=false
	jLayer, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		LayerID: "be",
		Prompt:  "Inspect HandleOrder",
		Context: ContextOptions{
			IncludePolicies: boolPtr(false),
			IncludeSSH:      boolPtr(true),
			IncludeGraph:    boolPtr(true),
			IncludeMemory:   boolPtr(false),
		},
	})
	if err != nil {
		t.Fatalf("layer enqueue: %v", err)
	}
	if jLayer.Provider != "layer-prov" {
		t.Fatalf("expected layer-prov, got %q", jLayer.Provider)
	}
	if !strings.Contains(jLayer.Prompt, "AppNode") && !strings.Contains(jLayer.Prompt, "BackendOps") {
		t.Fatalf("expected SSH group context in prompt, got %q", jLayer.Prompt)
	}
	if strings.Contains(jLayer.Prompt, "[MODE: ROUND]") {
		t.Fatalf("unexpected mode preamble when IncludePolicies=false")
	}
	_, _, _ = r.WaitJob(context.Background(), jLayer.ID)

	// mode == "verifier" loads verifier persona from wsRootPath when layer lacks it
	jVer, err := r.EnqueueWithOptions(ws, EnqueueOptions{
		LayerID: "be",
		Mode:    "verifier",
		Prompt:  "verify backend",
	})
	if err != nil {
		t.Fatalf("verifier enqueue: %v", err)
	}
	if jVer.Provider != "custom-p" || jVer.Model != "m-ver" || jVer.Effort != "high" || jVer.Access != "read-only" || jVer.TimeoutSec != 45 || jVer.AgentName != "subagent:verifier" {
		t.Fatalf("unexpected verifier job fields: %+v", jVer)
	}
	_, _, _ = r.WaitJob(context.Background(), jVer.ID)

	// Direct SubagentSpec without Subagent ref populates allowed tools, agent name, mode=subagent, and handles missing workspace policy
	spec := &config.SubagentSpec{
		ID:              "direct-spec",
		Provider:        "custom-p",
		Model:           "m-spec",
		Effort:          "low",
		Access:          config.AccessWorkspaceWrite,
		TimeoutSec:      30,
		AllowedMCPTools: []string{"zenit_status"},
	}
	missingWS := config.Workspace{ID: "ws-not-in-store", Path: wsDir, DefaultProvider: "custom-p"}
	jSpec, err := r.EnqueueWithOptions(missingWS, EnqueueOptions{
		SubagentSpec: spec,
		Prompt:       "run direct spec",
	})
	if err != nil {
		t.Fatalf("direct spec enqueue: %v", err)
	}
	if jSpec.Subagent != "direct-spec" || jSpec.Mode != "subagent" || jSpec.AgentName != "subagent:direct-spec" || len(jSpec.AllowedTools) != 1 {
		t.Fatalf("unexpected direct spec job: %+v", jSpec)
	}
	_, _, _ = r.WaitJob(context.Background(), jSpec.ID)

	// Verify agentName == "master->verifier" when verifier mode has no persona file
	wsNoPersonaDir := t.TempDir()
	wsNoPersona, err := store.AddWorkspace("NoPersona", wsNoPersonaDir, "Core", "store-default")
	if err != nil {
		t.Fatal(err)
	}
	jPlainVer, err := r.EnqueueWithOptions(wsNoPersona, EnqueueOptions{Mode: "verifier", Prompt: "check"})
	if err != nil {
		t.Fatal(err)
	}
	if jPlainVer.AgentName != "master->verifier" {
		t.Fatalf("expected agentName master->verifier, got %q", jPlainVer.AgentName)
	}
	_, _, _ = r.WaitJob(context.Background(), jPlainVer.ID)
}

func TestRunnerBudgetWarningQueuedBlockAndStateMetrics(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	r, store, evBus, tracker := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("BudgetRepo", wsDir, "Core", "mock-b")
	if err != nil {
		t.Fatal(err)
	}

	mock := &mockBlockingProvider{
		id:        "mock-b",
		startedCh: make(chan string, 4),
		releaseCh: make(chan struct{}),
	}
	r.registry.Register(mock)

	if err := store.SetBudget("mock-b", config.BudgetLimit{
		DailyTokenLimit: 1000,
		AutoPauseAt95:   true,
	}); err != nil {
		t.Fatal(err)
	}

	evCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	// 80% usage -> Warning event emitted, run still allowed
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "mock-b",
		InputTokens:  700,
		OutputTokens: 100,
		TotalTokens:  800,
		Source:       "stream-json",
	})

	j1, err := r.Enqueue(ws, "mock-b", "chat", "first job", "master")
	if err != nil {
		t.Fatalf("expected job1 allowed at 80%%, got %v", err)
	}
	select {
	case <-mock.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("job1 did not start")
	}

	sawWarning := false
	deadline := time.Now().Add(300 * time.Millisecond)
	for !sawWarning && time.Now().Before(deadline) {
		select {
		case ev := <-evCh:
			if ev.Type == bus.EventMetric && ev.AgentName == "budget-guardian" {
				sawWarning = true
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	if !sawWarning {
		t.Fatal("expected budget-guardian warning EventMetric at 80%")
	}

	// Queue job2 while job1 is running and still at 80%
	j2, err := r.Enqueue(ws, "mock-b", "chat", "second job", "master")
	if err != nil {
		t.Fatalf("expected job2 queued at 80%%, got %v", err)
	}

	// Check AllStates and SystemMetrics while job1 is active and job2 is queued
	all := r.AllStates([]string{ws.ID, "other-ws"})
	if len(all) != 2 || all[ws.ID].Status != StatusRunning || all["other-ws"].Status != StatusIdle {
		t.Fatalf("unexpected AllStates: %+v", all)
	}
	metrics := r.SystemMetrics()
	if metrics.QueueLength < 1 || len(metrics.ActiveRuns) < 1 {
		t.Fatalf("expected active run and queue length >= 1, got active=%d queue=%d", len(metrics.ActiveRuns), metrics.QueueLength)
	}

	// Push usage to 100% before job2 starts so processLane blocks job2 on re-check
	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "mock-b",
		InputTokens:  150,
		OutputTokens: 50,
		TotalTokens:  200,
		Source:       "stream-json",
	})

	close(mock.releaseCh)
	if _, ok, err := r.WaitJob(context.Background(), j1.ID); !ok || err != nil {
		t.Fatalf("WaitJob j1 failed: ok=%v err=%v", ok, err)
	}
	j2Done, ok, err := r.WaitJob(context.Background(), j2.ID)
	if !ok || err != nil {
		t.Fatalf("WaitJob j2 failed: ok=%v err=%v", ok, err)
	}
	if j2Done.Status != JobFailed || j2Done.Error == "" {
		t.Fatalf("expected job2 failed due to budget re-check, got %+v", j2Done)
	}

	st := r.State(ws.ID)
	if st.Status != StatusBlocked || st.BlockReason == "" {
		t.Fatalf("expected workspace StatusBlocked with reason, got %+v", st)
	}
}

func TestRunnerExecuteJobPanicUsageLineProviderErrorAndCancel(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	r, store, evBus, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("ExecRepo", wsDir, "Core", "panic-p")
	if err != nil {
		t.Fatal(err)
	}

	// Unknown provider passed directly to executeJob
	if res := r.executeJob(context.Background(), Job{ID: "j-missing", Provider: "missing"}); res.status != JobFailed || res.errMsg != "provider not found" {
		t.Fatalf("expected provider not found failure, got %+v", res)
	}

	// Panic recovery
	r.registry.Register(&mockSubagentProvider{
		id: "panic-p",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			panic("boom")
		},
	})
	jPanic, err := r.Enqueue(ws, "panic-p", "chat", "panic now", "agent-p")
	if err != nil {
		t.Fatal(err)
	}
	resPanic, ok, err := r.WaitJob(context.Background(), jPanic.ID)
	if !ok || err != nil || resPanic.Status != JobFailed || !strings.Contains(resPanic.Error, "Auto-Recovery") {
		t.Fatalf("expected recovered panic failure, got ok=%v err=%v job=%+v", ok, err, resPanic)
	}

	// Usage line parsed via telemetry.ParseUsageLine from line.Raw
	r.registry.Register(&mockSubagentProvider{
		id: "usage-p",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "done",
				Raw:       "Tokens: 120 in, 30 out, cost $0.05",
			})
			return nil
		},
	})
	jUsage, err := r.Enqueue(ws, "usage-p", "chat", "measure", "agent-u")
	if err != nil {
		t.Fatal(err)
	}
	resUsage, ok, err := r.WaitJob(context.Background(), jUsage.ID)
	if !ok || err != nil || resUsage.Status != JobCompleted || resUsage.TotalTokens != 150 {
		t.Fatalf("expected completed job with 150 parsed tokens, got %+v (ok=%v err=%v)", resUsage, ok, err)
	}

	// Generic provider error -> JobFailed
	r.registry.Register(&mockSubagentProvider{
		id: "err-p",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			return errors.New("provider boom")
		},
	})
	jErr, err := r.Enqueue(ws, "err-p", "chat", "fail", "agent-e")
	if err != nil {
		t.Fatal(err)
	}
	resErr, ok, err := r.WaitJob(context.Background(), jErr.ID)
	if !ok || err != nil || resErr.Status != JobFailed || resErr.Error != "provider boom" {
		t.Fatalf("expected provider error JobFailed, got %+v", resErr)
	}

	// CancelJob on queued and running jobs, WaitJob canceled ctx, WaitJob unknown job
	if _, found, wErr := r.WaitJob(context.Background(), "nonexistent"); found || wErr != nil {
		t.Fatalf("expected WaitJob unknown -> false, nil; got %v, %v", found, wErr)
	}
	blocker := &mockBlockingProvider{
		id:        "block-c",
		startedCh: make(chan string, 4),
		releaseCh: make(chan struct{}),
	}
	r.registry.Register(blocker)
	jRun, err := r.Enqueue(ws, "block-c", "chat", "run", "agent-b")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocker.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("blocker did not start")
	}
	jQueued, err := r.Enqueue(ws, "block-c", "chat", "queued", "agent-b")
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancelWait := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancelWait()
	if _, found, wErr := r.WaitJob(waitCtx, jRun.ID); !found || !errors.Is(wErr, context.DeadlineExceeded) {
		t.Fatalf("expected WaitJob DeadlineExceeded, got found=%v err=%v", found, wErr)
	}
	if !r.CancelJob(ws.ID, jQueued.ID) {
		t.Fatal("expected CancelJob to cancel queued job")
	}
	if !r.CancelJob(ws.ID, jRun.ID) {
		t.Fatal("expected CancelJob to cancel running job")
	}
	if r.CancelJob(ws.ID, "no-such-job") {
		t.Fatal("expected CancelJob to return false for missing job")
	}
	if _, _, _ = r.WaitJob(context.Background(), jRun.ID); evBus == nil {
		t.Fatal("unexpected nil bus")
	}

	// notifyJobLifecycle edge cases: nil runner, output summary fallback, taskSummary fallback, panic recovery
	var nilRunner *Runner
	nilRunner.notifyJobLifecycle(Job{ID: "x"})
	var gotSummaries []string
	r.SetJobLifecycleCallback(func(wsID, jobID, status, summary string) {
		gotSummaries = append(gotSummaries, summary)
		if jobID == "panic-cb" {
			panic("cb panic")
		}
	})
	r.notifyJobLifecycle(Job{ID: "out-only", Output: "first line\nSUMMARY: from output"})
	r.notifyJobLifecycle(Job{ID: "task-only", TaskSummary: "from task"})
	r.notifyJobLifecycle(Job{ID: "panic-cb", Error: "boom"})
	if len(gotSummaries) != 3 || gotSummaries[0] != "from output" || gotSummaries[1] != "from task" || gotSummaries[2] != "boom" {
		t.Fatalf("unexpected lifecycle summaries: %#v", gotSummaries)
	}

	// updateTrackedJob with unknown ID is a safe no-op
	r.updateTrackedJob(Job{ID: "does-not-exist"}, true)

	// Helper unit checks
	if k := makeLaneKey("ws1", ""); k != "ws1" {
		t.Fatalf("expected lane key ws1, got %q", k)
	}
	if k := makeLaneKey("ws1", "."); k != "ws1" {
		t.Fatalf("expected lane key ws1 for dot, got %q", k)
	}
	for _, p := range []string{"", "   ", "debug.log", "work.tmp", "trace.jsonl", "app.pid", "old.bak"} {
		if !isEphemeralReadOnlyPath(p) {
			t.Fatalf("expected %q to be ephemeral read-only path", p)
		}
	}
	pol := config.DefaultPolicy()
	if got := buildSPOCPrompt(pol, "verifier", ""); !strings.Contains(got, "[MODE: VERIFIER]") || !strings.Contains(got, "PASS/FAIL") {
		t.Fatalf("unexpected verifier default prompt: %q", got)
	}
	if got := buildSPOCPrompt(pol, "new_round", ""); !strings.Contains(got, "[MODE: NEW_ROUND]") || !strings.Contains(got, "HANDOFF.md") {
		t.Fatalf("unexpected new_round default prompt: %q", got)
	}
}

func TestRunnerHistoryErrorsAndEdgeCases(t *testing.T) {
	var nilRunner *Runner
	if nilRunner.historyStore() != nil {
		t.Fatal("expected nil historyStore for nil runner")
	}
	nilRunner.RecordJobHistory(Job{ID: "x", WorkspaceID: "ws"})
	if hist := nilRunner.JobHistory("ws", 10); hist == nil || len(hist) != 0 {
		t.Fatalf("expected empty slice for nil runner, got %#v", hist)
	}
	if _, ok := nilRunner.GetHistoryJob("ws", "x"); ok {
		t.Fatal("expected false for nil runner GetHistoryJob")
	}

	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)
	for _, badWS := range []string{"", ".", "..", "a/b", `a\b`} {
		r.RecordJobHistory(Job{ID: "bad", WorkspaceID: badWS})
		if got := r.JobHistory(badWS, 5); len(got) != 0 {
			t.Fatalf("expected empty history for bad ws %q", badWS)
		}
		if _, ok := r.GetHistoryJob(badWS, "bad"); ok {
			t.Fatalf("expected false for bad ws %q", badWS)
		}
	}
	if _, ok := r.GetHistoryJob("ws-ok", "   "); ok {
		t.Fatal("expected false for empty jobID")
	}

	// GetHistoryJob finds in-memory tracked job before disk
	r.mu.Lock()
	r.jobs["mem-job"] = &jobTrackerEntry{
		job:  Job{ID: "mem-job", WorkspaceID: "ws-mem", Status: JobRunning},
		done: make(chan struct{}),
	}
	r.mu.Unlock()
	if got, ok := r.GetHistoryJob("ws-mem", "mem-job"); !ok || got.Status != JobRunning {
		t.Fatalf("expected in-memory job lookup hit, got ok=%v job=%+v", ok, got)
	}

	// Deduplication in record()
	r.RecordJobHistory(Job{ID: "dup-1", WorkspaceID: "ws-dup", TaskSummary: "v1"})
	r.RecordJobHistory(Job{ID: "dup-1", WorkspaceID: "ws-dup", TaskSummary: "v2"})
	dupHist := r.JobHistory("ws-dup", 10)
	if len(dupHist) != 1 || dupHist[0].TaskSummary != "v2" {
		t.Fatalf("expected deduplicated history [v2], got %+v", dupHist)
	}

	// ensureLoadedLocked edge cases: empty dir, corrupt JSON, JSON null, >60 entries, directory read error
	inMem := newJobHistoryStore("")
	if got := inMem.list("ws", 5); len(got) != 0 {
		t.Fatalf("expected empty list for empty dir, got %+v", got)
	}
	if err := inMem.saveWorkspaceLocked("ws", nil); err != nil {
		t.Fatalf("expected nil save error for empty dir, got %v", err)
	}

	jobsDir := filepath.Join(dataDir, "edge-jobs")
	if err := os.MkdirAll(jobsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(jobsDir, "corrupt.json"), []byte("{not-json"), 0o600)
	_ = os.WriteFile(filepath.Join(jobsDir, "nullws.json"), []byte("null"), 0o600)
	if err := os.Mkdir(filepath.Join(jobsDir, "dirws.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	many := make([]Job, 65)
	for i := range many {
		many[i] = Job{ID: fmt.Sprintf("j-%d", i), WorkspaceID: "bigws"}
	}
	rawMany, _ := json.Marshal(many)
	_ = os.WriteFile(filepath.Join(jobsDir, "bigws.json"), rawMany, 0o600)

	edgeStore := newJobHistoryStore(jobsDir)
	if got := edgeStore.list("corrupt", 10); len(got) != 0 {
		t.Fatalf("expected empty list for corrupt json, got %+v", got)
	}
	if got := edgeStore.list("nullws", 10); len(got) != 0 {
		t.Fatalf("expected empty list for null json, got %+v", got)
	}
	if got := edgeStore.list("dirws", 10); len(got) != 0 {
		t.Fatalf("expected empty list for directory read error, got %+v", got)
	}
	if got := edgeStore.list("bigws", 100); len(got) != maxJobHistoryPerWorkspace {
		t.Fatalf("expected capped %d entries, got %d", maxJobHistoryPerWorkspace, len(got))
	}

	// saveWorkspaceLocked nil slice and MkdirAll failure when parent path is a file
	if err := edgeStore.saveWorkspaceLocked("nil-slice-ws", nil); err != nil {
		t.Fatalf("saveWorkspaceLocked nil slice: %v", err)
	}
	blockerFile := filepath.Join(dataDir, "not-a-dir")
	_ = os.WriteFile(blockerFile, []byte("x"), 0o600)
	badStore := newJobHistoryStore(filepath.Join(blockerFile, "jobs"))
	if err := badStore.saveWorkspaceLocked("ws", []Job{{ID: "1"}}); err == nil {
		t.Fatal("expected saveWorkspaceLocked MkdirAll error")
	}

	// truncateRunesWithSuffix with maxRunes smaller than suffix length
	if got := truncateRunesWithSuffix("abcdefghijklmnopqrstuvwxyz", 3); got != promptTruncatedSuffix {
		t.Fatalf("expected suffix-only when keep<0, got %q", got)
	}
}

func TestRunnerAutoHandoffCooldownMemoriesEventsAndModels(t *testing.T) {
	var nilRunner *Runner
	if nilRunner.handoffState() != nil {
		t.Fatal("expected nil handoffState for nil runner")
	}
	nilRunner.SetHandoffStore(nil)
	if _, ok := nilRunner.MaybeAutoHandoff(config.Workspace{ID: "ws"}, "m"); ok {
		t.Fatal("expected false for nil runner MaybeAutoHandoff")
	}

	cases := map[string]string{
		"antigravity": "gemini-4-neon",
		"claude-code": "claude-sonnet-4-6",
		"codex":       "gpt-5.4",
		"gemini-cli":  "gemini-2.5-pro",
		"custom":      "custom",
		"other":       "other",
	}
	for prov, want := range cases {
		if got := resolveAutoHandoffModel(config.Workspace{DefaultProvider: prov}, ""); got != want {
			t.Fatalf("resolveAutoHandoffModel(%q) = %q, want %q", prov, got, want)
		}
	}

	dataDir := t.TempDir()
	repoDir := t.TempDir()
	initHardeningGitRepo(t, repoDir)
	for i := 0; i < 28; i++ {
		name := fmt.Sprintf("file_%02d.txt", i)
		if err := os.WriteFile(filepath.Join(repoDir, name), []byte("dirty\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	r, store, evBus, tracker := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("AutoFull", repoDir, "Core", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.MaybeAutoHandoff(config.Workspace{ID: "  "}, "m"); ok {
		t.Fatal("expected false for blank workspace ID")
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	for i := 0; i < 12; i++ {
		if _, err := memStore.Create(ws.ID, memory.Entry{
			Type:    "adr",
			Title:   fmt.Sprintf("Decision %d", i),
			Content: "keep",
			Pinned:  i%2 == 0,
		}); err != nil {
			t.Fatal(err)
		}
	}
	r.SetMemoryStore(memStore)

	longMsg := strings.Repeat("x", 200)
	for i := 0; i < 10; i++ {
		evBus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			AgentName:   "agent",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("ev-%d-%s", i, longMsg),
		})
	}

	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hStore.Create(handoff.CreateInput{
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		RepoPath:      repoDir,
		Title:         "Old Handoff",
		Summary:       "older than cooldown",
	}); err != nil {
		t.Fatal(err)
	}
	// Backdate the stored handoff past the 10-minute cooldown and reload the store.
	handoffFile := filepath.Join(dataDir, "handoffs", ws.ID+".json")
	raw, err := os.ReadFile(handoffFile)
	if err != nil {
		t.Fatal(err)
	}
	var records []handoff.HandoffRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		t.Fatal(err)
	}
	records[0].CreatedAt = time.Now().UTC().Add(-20 * time.Minute)
	updated, _ := json.MarshalIndent(records, "", "  ")
	if err := os.WriteFile(handoffFile, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	hStoreReloaded, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	r.SetHandoffStore(hStoreReloaded)

	tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "claude-code",
		Model:        "claude-sonnet-4-6",
		InputTokens:  150_000,
		OutputTokens: 20_000,
		TotalTokens:  170_000,
		Source:       "stream-json",
	})

	rec, triggered := r.MaybeAutoHandoff(ws, "claude-sonnet-4-6")
	if !triggered || rec == nil {
		t.Fatal("expected auto-handoff to trigger after cooldown elapsed")
	}
	if len(rec.ChangedFiles) != 25 {
		t.Fatalf("expected changed files capped at 25, got %d", len(rec.ChangedFiles))
	}
	if len(rec.KeyDecisions) != 10 {
		t.Fatalf("expected key decisions capped at 10, got %d", len(rec.KeyDecisions))
	}
	if !strings.Contains(rec.Markdown, "…") || strings.Count(rec.Markdown, "[agent] ") != 8 {
		t.Fatalf("expected 8 truncated recent events in markdown, got count=%d", strings.Count(rec.Markdown, "[agent] "))
	}
}

func TestRunnerContextPreviewDefaultsAndLayerMemoryFallback(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	layerDir := filepath.Join(wsDir, "frontend")
	if err := os.MkdirAll(filepath.Join(wsDir, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, ".agent", "memory.md"), []byte("# Memory\nRoot fallback note.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("PreviewWS", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}
	ws.Layers = []config.LayerConfig{{ID: "fe", Name: "Frontend", Role: "frontend", Path: "frontend"}}

	bd := r.PreviewContext(ws, "   ", "hello", "fe", ContextOptions{
		IncludePolicies: boolPtr(true),
		IncludeMemory:   boolPtr(true),
		IncludeGraph:    boolPtr(false),
		IncludeSSH:      boolPtr(false),
	})
	if bd.LayerID != "fe" || bd.MemoryTokens == 0 {
		t.Fatalf("expected root memory fallback tokens > 0 for layer fe, got %+v", bd)
	}
}

func TestRunnerSubagentErrorsLimitsAndHelpers(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	initHardeningGitRepo(t, repoDir)

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("SubWS", repoDir, "Core", "sub-mock")
	if err != nil {
		t.Fatal(err)
	}
	r.registry.Register(&mockSubagentProvider{id: "sub-mock"})

	// SetMaxParallelSubagents clamping & maxParallelSubagentsLocked fallback
	r.SetMaxParallelSubagents(0)
	if r.MaxParallelSubagents() != 1 {
		t.Fatalf("expected clamp to 1, got %d", r.MaxParallelSubagents())
	}
	r.SetMaxParallelSubagents(999)
	if r.MaxParallelSubagents() != maxAllowedParallelSubagents {
		t.Fatalf("expected clamp to %d, got %d", maxAllowedParallelSubagents, r.MaxParallelSubagents())
	}
	r.subagentsMu.Lock()
	r.maxParallelSubagents = 0
	if got := r.maxParallelSubagentsLocked(); got != defaultMaxParallelSubagents {
		r.subagentsMu.Unlock()
		t.Fatalf("expected default %d, got %d", defaultMaxParallelSubagents, got)
	}
	r.maxParallelSubagents = 100
	if got := r.maxParallelSubagentsLocked(); got != maxAllowedParallelSubagents {
		r.subagentsMu.Unlock()
		t.Fatalf("expected capped %d, got %d", maxAllowedParallelSubagents, got)
	}
	r.maxParallelSubagents = defaultMaxParallelSubagents
	r.subagentsMu.Unlock()

	// Validation errors
	if _, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{Prompt: "  "}); err == nil {
		t.Fatal("expected empty prompt error")
	}
	if _, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{Prompt: "hi", LayerID: "nope"}); err == nil {
		t.Fatal("expected missing layer error")
	}

	// Nil store rejects worktree-write subagent
	rNoStore := New(r.bus, r.registry, nil, r.tracker, r.guardian, r.collector)
	rNoStore.reservedSubagents = nil
	rNoStore.subagentDone = nil
	if _, err := rNoStore.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{Prompt: "write", Access: config.AccessWorktreeWrite}); err == nil {
		t.Fatal("expected nil store worktree-write error")
	}

	// Enqueue failure cleans up worktree
	if _, err := r.SpawnSubagent(context.Background(), ws, SpawnSubagentRequest{
		Prompt:   "bad provider",
		Provider: "missing-provider",
		Access:   config.AccessWorktreeWrite,
	}); err == nil {
		t.Fatal("expected enqueue failure for missing provider")
	}

	// Wait: true with nil context and default subagent ("builder") + default access (worktree-write)
	run, err := r.SpawnSubagent(nil, ws, SpawnSubagentRequest{Prompt: "build nothing", Wait: true})
	if err != nil {
		t.Fatalf("SpawnSubagent nil ctx: %v", err)
	}
	if run.SubagentID != "builder" || !run.WorktreeCleaned {
		t.Fatalf("expected builder with cleaned empty worktree, got %+v", run)
	}

	// Wait: true with canceled ctx returns ctx.Err()
	slow := &mockBlockingProvider{id: "slow-sub", startedCh: make(chan string, 2), releaseCh: make(chan struct{})}
	r.registry.Register(slow)
	waitCtx, cancelWait := context.WithCancel(context.Background())
	go func() {
		select {
		case <-slow.startedCh:
			cancelWait()
		case <-time.After(2 * time.Second):
			cancelWait()
		}
	}()
	srSlow, err := r.SpawnSubagent(waitCtx, ws, SpawnSubagentRequest{
		Subagent: "slow-worker",
		Provider: "slow-sub",
		Access:   config.AccessReadOnly,
		Prompt:   "wait forever",
		Wait:     true,
	})
	if !errors.Is(err, context.Canceled) || srSlow == nil {
		t.Fatalf("expected context.Canceled with non-nil snapshot, got sr=%+v err=%v", srSlow, err)
	}
	if got := r.activeSubagentCount(ws.ID); got < 1 {
		t.Fatalf("expected activeSubagentCount >= 1, got %d", got)
	}
	if got, ok := r.GetSubagentRun(ws.ID, srSlow.ID); !ok || got.Status != JobRunning {
		t.Fatalf("expected live JobRunning status, got ok=%v sr=%+v", ok, got)
	}
	if got := r.ListSubagentRuns("other-ws"); len(got) != 0 {
		t.Fatalf("expected empty list for other-ws, got %+v", got)
	}
	if got := r.GetSubagentRunOrNil("other-ws", srSlow.ID); got != nil {
		t.Fatalf("expected nil for wrong workspace, got %+v", got)
	}
	if _, err := r.CancelSubagentRun("other-ws", srSlow.ID); err == nil {
		t.Fatal("expected error canceling wrong workspace run")
	}
	if canceled, err := r.CancelSubagentRun(ws.ID, srSlow.ID); err != nil || canceled.Status != JobCanceled {
		t.Fatalf("expected canceled subagent run, got %+v err=%v", canceled, err)
	}

	// Helpers
	var nilRunner *Runner
	if nilRunner.subagentWorktreeBaseDir("s1") != "" || r.subagentWorktreeBaseDir("") != "" {
		t.Fatal("expected empty subagentWorktreeBaseDir")
	}
	if got := subagentGitDiffRange(context.Background(), repoDir, ""); got != "" {
		t.Fatalf("expected empty diff range for blank base, got %q", got)
	}
	if got := subagentGitDiffRange(context.Background(), repoDir, "-bad"); got != "" {
		t.Fatalf("expected empty diff range for leading dash base, got %q", got)
	}
	if got := extractSubagentSummary(strings.Repeat("a", 400), ""); !strings.HasPrefix(got, "…") {
		t.Fatalf("expected truncated summary with leading ellipsis, got len=%d", len(got))
	}
	if got := truncateRunSummary("hello", 0); got != "" {
		t.Fatalf("expected empty summary for maxLen=0, got %q", got)
	}
	if got := truncateRunSummary("hello world", 5); got != "hello…" {
		t.Fatalf("expected hello…, got %q", got)
	}
}

func TestRunnerSubagentDiffMergeStrategiesAndErrors(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	initHardeningGitRepo(t, repoDir)

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("MergeWS", repoDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}

	// DiffSubagentWorktree error paths
	if _, err := r.DiffSubagentWorktree(ws.ID, "missing"); err == nil {
		t.Fatal("expected not found error")
	}
	r.subagentsMu.Lock()
	r.subagents["no-wt"] = &SubagentRun{ID: "no-wt", WorkspaceID: ws.ID, UsingWorktree: false, Status: JobCompleted}
	r.subagents["gone-wt"] = &SubagentRun{ID: "gone-wt", WorkspaceID: ws.ID, UsingWorktree: true, WorkDir: filepath.Join(dataDir, "missing-dir"), Status: JobCompleted}
	nonGitDir := t.TempDir()
	r.subagents["nongit-wt"] = &SubagentRun{ID: "nongit-wt", WorkspaceID: ws.ID, UsingWorktree: true, WorkDir: nonGitDir, Status: JobCompleted}
	r.subagents["running-wt"] = &SubagentRun{ID: "running-wt", WorkspaceID: ws.ID, UsingWorktree: true, WorkDir: repoDir, Branch: "b", Status: JobRunning}
	r.subagents["same-branch"] = &SubagentRun{ID: "same-branch", WorkspaceID: ws.ID, RepoPath: repoDir, UsingWorktree: true, WorkDir: repoDir, Branch: strings.TrimSpace(runGitInDir(t, repoDir, "rev-parse", "--abbrev-ref", "HEAD")), Status: JobCompleted}
	r.subagentsMu.Unlock()

	if _, err := r.DiffSubagentWorktree(ws.ID, "no-wt"); err == nil {
		t.Fatal("expected no active worktree error")
	}
	if _, err := r.DiffSubagentWorktree(ws.ID, "gone-wt"); err == nil {
		t.Fatal("expected unavailable dir error")
	}
	if _, err := r.DiffSubagentWorktree(ws.ID, "nongit-wt"); err == nil {
		t.Fatal("expected non-git diff error")
	}

	// MergeSubagentWorktree guard errors
	if _, err := r.MergeSubagentWorktree(nil, ws, "missing", ""); err == nil {
		t.Fatal("expected not found error")
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "running-wt", "merge"); err == nil {
		t.Fatal("expected still running error")
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "no-wt", "merge"); err == nil {
		t.Fatal("expected no active worktree error")
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "same-branch", "bogus"); err == nil {
		t.Fatal("expected invalid strategy error")
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "nongit-wt", "merge"); err == nil {
		t.Fatal("expected non-git worktree error")
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "same-branch", "merge"); err == nil {
		t.Fatal("expected same-branch error")
	}

	// Helper to register a real worktree run
	registerWT := func(id, filename, content string, commit bool) *SubagentRun {
		wtBase := filepath.Join(dataDir, "worktrees", "subagents", id)
		wtRes, err := gitops.EnsureWorktree(context.Background(), repoDir, wtBase, "subagent/", id)
		if err != nil {
			t.Fatalf("EnsureWorktree %s: %v", id, err)
		}
		if err := os.WriteFile(filepath.Join(wtRes.WorkDir, filename), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if commit {
			runGitInDir(t, wtRes.WorkDir, "add", filename)
			runGitInDir(t, wtRes.WorkDir, "commit", "-m", "change "+filename)
		}
		sr := &SubagentRun{
			ID:            id,
			WorkspaceID:   ws.ID,
			SubagentID:    "worker",
			RepoPath:      repoDir,
			WorkDir:       wtRes.WorkDir,
			WorktreeRoot:  wtRes.WorktreeRoot,
			UsingWorktree: true,
			Branch:        wtRes.Branch,
			BaseBranch:    wtRes.BaseBranch,
			Status:        JobCompleted,
		}
		r.subagentsMu.Lock()
		r.subagents[id] = sr
		r.subagentsMu.Unlock()
		return sr
	}

	// 1. ff-only success with auto-commit fallback message (empty Summary & Prompt)
	registerWT("ff-run", "ff.txt", "fast forward\n", false)
	if res, err := r.MergeSubagentWorktree(context.Background(), ws, "ff-run", "ff-only"); err != nil || !res.Merged || !res.AutoCommit {
		t.Fatalf("expected ff-only merge success with auto-commit, got res=%+v err=%v", res, err)
	}

	// 2. Dirty main repo blocks merge
	dirtyFile := filepath.Join(repoDir, "dirty.tmp")
	_ = os.WriteFile(dirtyFile, []byte("dirty"), 0o644)
	registerWT("dirty-block", "db.txt", "x\n", true)
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "dirty-block", "merge"); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("expected dirty target repo error, got %v", err)
	}
	_ = os.Remove(dirtyFile)

	// 3. cherry-pick success with empty BaseBranch fallback
	cpRun := registerWT("cp-run", "cp.txt", "cherry picked\n", true)
	r.subagentsMu.Lock()
	r.subagents[cpRun.ID].BaseBranch = ""
	r.subagentsMu.Unlock()
	if res, err := r.MergeSubagentWorktree(context.Background(), ws, "cp-run", "cherry-pick"); err != nil || !res.Merged {
		t.Fatalf("expected cherry-pick merge success, got res=%+v err=%v", res, err)
	}

	// 4. Conflicts across merge, squash, and cherry-pick abort cleanly
	conflictRun := registerWT("conflict-run", "main.go", "package main\nfunc main() { println(\"subagent\") }\n", true)
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\nfunc main() { println(\"main\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitInDir(t, repoDir, "add", "main.go")
	runGitInDir(t, repoDir, "commit", "-m", "main diverge")
	for _, strat := range []string{"merge", "squash", "cherry-pick"} {
		if _, err := r.MergeSubagentWorktree(context.Background(), ws, conflictRun.ID, strat); err == nil {
			t.Fatalf("expected %s conflict error", strat)
		}
	}

	// 5. Detached HEAD rejects merge
	runGitInDir(t, repoDir, "checkout", "--detach", "HEAD")
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, conflictRun.ID, "merge"); err == nil || !strings.Contains(err.Error(), "detached HEAD") {
		t.Fatalf("expected detached HEAD error, got %v", err)
	}
}

func TestRunnerSubagentCleanupPruneAndEviction(t *testing.T) {
	var nilRunner *Runner
	if got := nilRunner.PruneSubagentWorktrees(time.Hour); got != 0 {
		t.Fatalf("expected 0 from nil runner prune, got %d", got)
	}

	dataDir := t.TempDir()
	repoDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)
	subagentsRoot := filepath.Join(dataDir, "worktrees", "subagents")
	if err := os.MkdirAll(subagentsRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	// CleanupSubagentWorktree edge cases
	r.subagentsMu.Lock()
	r.subagents["c-running"] = &SubagentRun{ID: "c-running", WorkspaceID: "ws1", Status: JobRunning}
	r.subagents["c-nowt"] = &SubagentRun{ID: "c-nowt", WorkspaceID: "ws1", Status: JobCompleted, UsingWorktree: false}
	r.subagentsMu.Unlock()

	if err := r.CleanupSubagentWorktree("ws1", "missing"); err == nil {
		t.Fatal("expected not found error")
	}
	if err := r.CleanupSubagentWorktree("wrong", "c-nowt"); err == nil {
		t.Fatal("expected wrong workspace error")
	}
	if err := r.CleanupSubagentWorktree("ws1", "c-running"); err == nil {
		t.Fatal("expected running cleanup error")
	}
	if err := r.CleanupSubagentWorktree("ws1", "c-nowt"); err != nil {
		t.Fatalf("expected nil cleanup error when no worktree, got %v", err)
	}

	// PruneSubagentWorktrees: active run, 15 inactive retained worktrees (some with zero FinishedAt), stale orphan, fresh orphan, plain file
	now := time.Now().UTC()
	r.subagentsMu.Lock()
	r.subagents["active-wt"] = &SubagentRun{ID: "active-wt", WorkspaceID: "ws1", Status: JobRunning, UsingWorktree: true, WorktreeRoot: filepath.Join(subagentsRoot, "active-wt"), CreatedAt: now}
	for i := 0; i < maxRetainedSubagentWorktrees+3; i++ {
		id := fmt.Sprintf("wt-%02d", i)
		wtPath := filepath.Join(subagentsRoot, id)
		_ = os.MkdirAll(wtPath, 0o755)
		fin := now.Add(-time.Duration(i+1) * time.Minute)
		if i == 0 {
			fin = time.Time{} // exercise FinishedAt.IsZero() -> CreatedAt fallback
		}
		if i == 1 {
			fin = now.Add(-48 * time.Hour) // expired
		}
		r.subagents[id] = &SubagentRun{
			ID:            id,
			WorkspaceID:   "ws1",
			RepoPath:      repoDir,
			Status:        JobCompleted,
			UsingWorktree: true,
			WorktreeRoot:  wtPath,
			CreatedAt:     now.Add(-time.Duration(i+1) * time.Minute),
			FinishedAt:    fin,
		}
	}
	r.subagentsMu.Unlock()

	_ = os.MkdirAll(filepath.Join(subagentsRoot, "active-wt"), 0o755)
	freshOrphan := filepath.Join(subagentsRoot, "fresh-orphan")
	staleOrphan := filepath.Join(subagentsRoot, "stale-orphan")
	plainFile := filepath.Join(subagentsRoot, "README.txt")
	_ = os.MkdirAll(freshOrphan, 0o755)
	_ = os.MkdirAll(staleOrphan, 0o755)
	_ = os.Chtimes(staleOrphan, now.Add(-48*time.Hour), now.Add(-48*time.Hour))
	_ = os.WriteFile(plainFile, []byte("keep"), 0o644)

	removed := r.PruneSubagentWorktrees(24 * time.Hour)
	if removed < 4 {
		t.Fatalf("expected at least 4 pruned items (expired+excess+stale orphan), got %d", removed)
	}
	if _, err := os.Stat(staleOrphan); !os.IsNotExist(err) {
		t.Fatal("expected stale orphan directory to be removed")
	}
	if _, err := os.Stat(freshOrphan); err != nil {
		t.Fatal("expected fresh orphan directory to be preserved")
	}
	if _, err := os.Stat(plainFile); err != nil {
		t.Fatal("expected plain file to be skipped")
	}

	// pruneSubagentRunsLocked evicts oldest inactive runs (>100) including worktree cleanup targets
	r.subagentsMu.Lock()
	for i := 0; i < maxTrackedSubagentRuns+5; i++ {
		id := fmt.Sprintf("evict-%03d", i)
		r.subagents[id] = &SubagentRun{
			ID:            id,
			WorkspaceID:   "ws1",
			RepoPath:      repoDir,
			Status:        JobCompleted,
			UsingWorktree: i == 0,
			WorktreeRoot:  filepath.Join(subagentsRoot, id),
			CreatedAt:     now.Add(-time.Duration(200-i) * time.Minute),
		}
	}
	evicted := r.pruneSubagentRunsLocked()
	remaining := len(r.subagents)
	r.subagentsMu.Unlock()
	if remaining > maxTrackedSubagentRuns {
		t.Fatalf("expected <= %d tracked subagents after prune, got %d", maxTrackedSubagentRuns, remaining)
	}
	if len(evicted) == 0 {
		t.Fatal("expected evicted worktree cleanup target")
	}
}

func TestRunnerConcurrentAccess(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("ConcWS", wsDir, "Core", "conc-mock")
	if err != nil {
		t.Fatal(err)
	}
	r.registry.Register(&mockSubagentProvider{id: "conc-mock"})

	var wg sync.WaitGroup
	var idsMu sync.Mutex
	var jobIDs []string
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			j, err := r.EnqueueWithOptions(ws, EnqueueOptions{Prompt: fmt.Sprintf("task %d", idx)})
			if err == nil {
				idsMu.Lock()
				jobIDs = append(jobIDs, j.ID)
				idsMu.Unlock()
				_, _ = r.GetJob(j.ID)
				r.RecordJobHistory(Job{ID: j.ID, WorkspaceID: ws.ID, Status: JobCompleted, TaskSummary: "ok"})
			}
			_ = r.State(ws.ID)
			_ = r.AllStates([]string{ws.ID})
			_ = r.SystemMetrics()
			_ = r.JobHistory(ws.ID, 10)
			r.SetMaxParallelSubagents(idx + 1)
			_ = r.MaxParallelSubagents()
			_ = r.ListSubagentRuns(ws.ID)
			_ = r.activeSubagentCount(ws.ID)
		}(i)
	}
	wg.Wait()
	for _, id := range jobIDs {
		_, _, _ = r.WaitJob(context.Background(), id)
	}
}
