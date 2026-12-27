package pipeline

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func wave4StartLocalSSHServer(
	t *testing.T,
	authorizedPub ssh.PublicKey,
	onExec func(ch ssh.Channel, cmd string) int,
) (host string, port int, stop func()) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("new host signer: %v", err)
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if authorizedPub != nil && bytes.Equal(key.Marshal(), authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, os.ErrPermission
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ssh: %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer c.Close()
				sConn, chans, reqs, hsErr := ssh.NewServerConn(c, cfg)
				if hsErr != nil {
					return
				}
				defer sConn.Close()
				go func() {
					for req := range reqs {
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
					}
				}()
				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, chErr := newCh.Accept()
					if chErr != nil {
						return
					}
					go func() {
						defer ch.Close()
						for req := range chReqs {
							if req.Type == "exec" {
								var cmdStr string
								if len(req.Payload) >= 4 {
									n := binary.BigEndian.Uint32(req.Payload[:4])
									if len(req.Payload) >= 4+int(n) {
										cmdStr = string(req.Payload[4 : 4+n])
									}
								}
								_ = req.Reply(true, nil)
								exitCode := 0
								if onExec != nil {
									exitCode = onExec(ch, cmdStr)
								}
								var statusPayload [4]byte
								binary.BigEndian.PutUint32(statusPayload[:], uint32(exitCode))
								_, _ = ch.SendRequest("exit-status", false, statusPayload[:])
								return
							}
							if req.WantReply {
								_ = req.Reply(true, nil)
							}
						}
					}()
				}
			}(raw)
		}
	}()

	h, pStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close()
		t.Fatalf("split host port: %v", err)
	}
	p, err := strconv.Atoi(pStr)
	if err != nil {
		_ = ln.Close()
		t.Fatalf("parse port: %v", err)
	}
	return h, p, func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func wave4ParseAuthorizedKey(t *testing.T, pubLine string) ssh.PublicKey {
	t.Helper()
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubLine))
	if err != nil {
		t.Fatalf("ParseAuthorizedKey: %v", err)
	}
	return pub
}

func wave4InitRepoWithBareOrigin(t *testing.T, fetchURL, branch string) (repoDir, bareDir string) {
	t.Helper()
	repoDir = t.TempDir()
	bareDir = filepath.Join(t.TempDir(), "origin.git")
	runPipelineGit(t, filepath.Dir(bareDir), "init", "--bare", bareDir)
	initPipelineGitRepo(t, repoDir)
	runPipelineGit(t, repoDir, "branch", "-M", "main")
	if fetchURL != "" {
		runPipelineGit(t, repoDir, "remote", "add", "origin", fetchURL)
		runPipelineGit(t, repoDir, "remote", "set-url", "--push", "origin", bareDir)
	} else {
		runPipelineGit(t, repoDir, "remote", "add", "origin", bareDir)
	}
	runPipelineGit(t, repoDir, "push", "-u", "origin", "main")
	if branch != "" && branch != "main" {
		runPipelineGit(t, repoDir, "checkout", "-b", branch)
		runPipelineGit(t, repoDir, "push", "-u", "origin", branch)
	}
	return repoDir, bareDir
}

func wave4NewTestEngineWithBudget(t *testing.T, layers []config.LayerConfig, sp providers.AgentProvider) (*Engine, config.Workspace) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("Wave4App", wsDir, "Core", "scripted")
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
	if sp != nil {
		reg.Register(sp)
	}
	eng := NewEngine(evBus, reg, store, tracker, guardian)
	eng.SetBranchEnsurer(func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: prefix + suffix, Created: true}, nil
	})
	t.Cleanup(func() {
		eng.AbortAllActive()
	})
	return eng, ws
}

func TestWave4OrchestratorGraphCachePrePlanAndHubContext(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "backend")
	feDir := filepath.Join(root, "frontend")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(feDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Build a Go backend with 17 routes so federated graph populates ProjectMatrix and APIConnections (>15 endpoints).
	var goSrc strings.Builder
	goSrc.WriteString("package main\nimport \"net/http\"\nfunc main() {\n")
	goSrc.WriteString("\thttp.HandleFunc(\"/api/orders\", ordersHandler)\n")
	for i := 1; i <= 16; i++ {
		fmt.Fprintf(&goSrc, "\thttp.HandleFunc(\"/api/item-%d\", ordersHandler)\n", i)
	}
	goSrc.WriteString("}\nfunc ordersHandler(w http.ResponseWriter, r *http.Request) { _ = r.URL.Path }\n")
	if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte(goSrc.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "orders_test.go"), []byte("package main\nimport \"testing\"\nfunc TestOrders(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	feSrc := "export async function loadOrders() {\n" +
		"  await fetch('/api/orders', { method: 'POST' });\n" +
		"  await fetch('/api/missing');\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(feDir, "app.ts"), []byte(feSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// Save & restore global graphCache so test is completely isolated.
	graphCacheMu.Lock()
	savedCache := make(map[string]cachedGraphEntry, len(graphCache))
	for k, v := range graphCache {
		savedCache[k] = v
	}
	graphCache = make(map[string]cachedGraphEntry)
	graphCacheMu.Unlock()
	t.Cleanup(func() {
		graphCacheMu.Lock()
		graphCache = savedCache
		graphCacheMu.Unlock()
	})

	// 1. loadGraphCached miss + cache hit
	g1, err := loadGraphCached(apiDir)
	if err != nil || g1 == nil || len(g1.Nodes) == 0 {
		t.Fatalf("loadGraphCached(apiDir) = (%v, %v), want non-empty graph", g1, err)
	}
	g2, err := loadGraphCached(apiDir)
	if err != nil || g2 != g1 {
		t.Fatalf("expected second loadGraphCached call to hit cache and return identical pointer")
	}

	// 2. loadGraphCached eviction when cache reaches maxGraphCacheEntries
	graphCacheMu.Lock()
	baseTime := time.Now().Add(-10 * time.Second)
	for i := 0; i < maxGraphCacheEntries; i++ {
		graphCache[fmt.Sprintf("/synthetic/oldest-%d", i)] = cachedGraphEntry{
			graph:     &codegraph.CodeGraphSummary{},
			fetchedAt: baseTime.Add(time.Duration(i) * time.Millisecond),
		}
	}
	graphCacheMu.Unlock()

	if _, err := loadGraphCached(feDir); err != nil {
		t.Fatalf("loadGraphCached(feDir) with full cache: %v", err)
	}
	graphCacheMu.Lock()
	_, oldestStillPresent := graphCache["/synthetic/oldest-0"]
	cacheLen := len(graphCache)
	graphCacheMu.Unlock()
	if oldestStillPresent {
		t.Fatalf("expected oldest synthetic entry to be evicted")
	}
	if cacheLen > maxGraphCacheEntries {
		t.Fatalf("expected cache len <= %d after eviction, got %d", maxGraphCacheEntries, cacheLen)
	}

	// 3. BuildGraphPrePlan with real codegraph + ws.Path subagent fallback
	ws := config.Workspace{
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "hub", Name: "Hub", Role: "orchestrator", Path: ""},
			{ID: "api", Name: "Backend API", Role: "backend", Path: apiDir},
			{ID: "fe", Name: "Frontend", Role: "frontend", Path: feDir},
		},
	}
	if _, err := config.SaveSubagentSpec(root, config.SubagentSpec{
		ID:     "backend",
		Name:   "backend",
		Access: config.AccessWorkspaceWrite,
		Body:   "Backend specialist persona.",
	}); err != nil {
		t.Fatalf("SaveSubagentSpec: %v", err)
	}
	plan := BuildGraphPrePlan(ws, "Fix orders handler endpoint")
	if !strings.HasPrefix(plan.Rationale, "Zero-LLM CodeGraph Pre-Plan:") {
		t.Fatalf("expected Zero-LLM CodeGraph rationale, got %q", plan.Rationale)
	}
	if len(plan.Tasks["api"].FocusFiles) == 0 {
		t.Fatalf("expected focus files populated for api layer, got %+v", plan.Tasks["api"])
	}

	// 4. buildSmartGraphContext returns packed markdown from cached graph
	smartCtx := buildSmartGraphContext(apiDir, "orders handler", plan.Tasks["api"].FocusFiles)
	if strings.TrimSpace(smartCtx) == "" {
		t.Fatalf("expected non-empty packed graph context for apiDir")
	}

	// 5. buildSteuererHubPromptContext with Plan, non-idle Layer status, ContractSnippet, and federated graph
	run := &PipelineRun{
		ID:     "pipe-hub-ctx",
		Ticket: "Update /api/orders handling",
		Plan: &OrchestratorPlan{
			Tasks: map[string]PlannedLayerTask{
				"api": {
					LayerID:        "api",
					FocusFiles:     []string{"main.go"},
					AffectedRoutes: []string{"/api/orders"},
					AffectedTests:  []string{"orders_test.go"},
				},
			},
		},
		Layers: map[string]*LayerExecution{
			"api": {
				LayerID:         "api",
				Status:          StateDone,
				Summary:         "Updated orders endpoint",
				ContractSnippet: "GET /api/orders -> []Order",
			},
			"fe": {LayerID: "fe", Status: StateIdle},
		},
	}
	hubCtx := buildSteuererHubPromptContext(ws, ws.Layers[0], run, false)
	for _, want := range []string{
		"CodeGraph Fokus-Dateien: main.go",
		"Betroffene Routen: /api/orders",
		"Relevante Tests: orders_test.go",
		"Aktueller Laufstatus: `DONE`",
		"Contract-Auszug:",
		"GET /api/orders -> []Order",
		"Cross-Repo API-Verbindungen",
	} {
		if !strings.Contains(hubCtx, want) {
			t.Errorf("hub context missing %q:\n%s", want, hubCtx)
		}
	}

	// 6. gitDiffRange two-dot fallback on orphan branch without merge-base
	orphanRepo := t.TempDir()
	initPipelineGitRepo(t, orphanRepo)
	runPipelineGit(t, orphanRepo, "branch", "-M", "main")
	runPipelineGit(t, orphanRepo, "checkout", "--orphan", "detached-feat")
	if err := os.WriteFile(filepath.Join(orphanRepo, "orphan.go"), []byte("package app\nfunc Orphan() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, orphanRepo, "add", "orphan.go")
	runPipelineGit(t, orphanRepo, "commit", "-m", "orphan root commit")
	diffOut := gitDiffRange(context.Background(), orphanRepo, "main")
	if !strings.Contains(diffOut, "orphan.go") {
		t.Fatalf("expected two-dot fallback diff on orphan branch to include orphan.go, got:\n%s", diffOut)
	}
}

func TestWave4OrchestratorPlanAndVerifierBranches(t *testing.T) {
	wsDir := t.TempDir()
	if _, err := config.SaveSubagentSpec(wsDir, config.SubagentSpec{
		ID:     "master",
		Name:   "master",
		Model:  "custom-master-model",
		Effort: "xhigh",
		Body:   "Custom master orchestrator instructions.",
	}); err != nil {
		t.Fatalf("SaveSubagentSpec(master): %v", err)
	}
	if _, err := config.SaveSubagentSpec(wsDir, config.SubagentSpec{
		ID:     "code-reviewer",
		Name:   "code-reviewer",
		Model:  "custom-verifier-model",
		Effort: "high",
		Body:   "Custom reviewer persona.",
	}); err != nil {
		t.Fatalf("SaveSubagentSpec(code-reviewer): %v", err)
	}

	// Create two git repos; repoA gets >30 changed files to cover the truncated file list in runVerifierAndSynthesize.
	repoA := t.TempDir()
	initPipelineGitRepo(t, repoA)
	runPipelineGit(t, repoA, "branch", "-M", "main")
	runPipelineGit(t, repoA, "checkout", "-b", "feat/many-files")
	for i := 0; i < 33; i++ {
		name := fmt.Sprintf("f_%02d.go", i)
		if err := os.WriteFile(filepath.Join(repoA, name), []byte(fmt.Sprintf("package app\nvar V%d = %d\n", i, i)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runPipelineGit(t, repoA, "add", "-A")
	runPipelineGit(t, repoA, "commit", "-m", "add 33 files")

	repoB := t.TempDir()
	initPipelineGitRepo(t, repoB)
	runPipelineGit(t, repoB, "branch", "-M", "main")
	runPipelineGit(t, repoB, "checkout", "-b", "feat/b")
	if err := os.WriteFile(filepath.Join(repoB, "b.go"), []byte("package app\nfunc B() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, repoB, "add", "b.go")
	runPipelineGit(t, repoB, "commit", "-m", "add b.go")

	var mu sync.Mutex
	var gotMasterModel, gotMasterEffort, gotVerifierModel, gotVerifierEffort, gotVerifierPrompt string
	var emitUsage bool

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			useTextUsage := emitUsage
			if req.Mode == "orchestrator" {
				gotMasterModel = req.Model
				gotMasterEffort = req.Effort
			} else if req.Mode == "verifier" {
				gotVerifierModel = req.Model
				gotVerifierEffort = req.Effort
				gotVerifierPrompt = req.Prompt
			}
			mu.Unlock()

			if useTextUsage {
				// Plain-text line parsed by telemetry.ParseUsageLine (Line.Usage == nil).
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "ok",
					Raw:       "Usage: 120 input, 40 output, total cost $0.04",
				})
			}
			if req.Mode == "orchestrator" {
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "```json\n{\"rationale\":\"custom master\",\"tasks\":{\"a\":{\"subtaskPrompt\":\"do a\"}}}\n```",
				})
			} else {
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "VERDICT: PASS\nLooks great.",
				})
			}
			return nil
		},
	}

	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "a", Name: "Layer A", Role: "backend", Path: repoA, Provider: "scripted"},
		{ID: "b", Name: "Layer B", Role: "frontend", Path: repoB, Provider: "scripted"},
	}, up)
	ws.Path = wsDir
	ws.DefaultProvider = "" // force fallback to store default & layer provider
	if err := eng.store.SetDefaultProvider("scripted"); err != nil {
		t.Fatalf("SetDefaultProvider: %v", err)
	}

	// 1. runOrchestratorPlan with custom master spec + store default provider fallback + ParseUsageLine
	emitUsage = true
	rtPlan := eng.buildRestoredRuntime(&PipelineRun{
		ID:          "pipe-w4-plan",
		WorkspaceID: ws.ID,
		Ticket:      "Test master overrides",
		StartLayer:  "a",
		AutoPlan:    true,
		Status:      RunRunning,
		LayerOrder:  []string{"a", "b"},
		Layers: map[string]*LayerExecution{
			"a": {LayerID: "a", LayerName: "Layer A", Provider: "scripted", Status: StateRunning},
			"b": {LayerID: "b", LayerName: "Layer B", Provider: "scripted", Status: StateIdle},
		},
	})
	rtPlan.workspace = ws
	rtPlan.layerConfigs["a"] = config.LayerConfig{ID: "a", Name: "Layer A", Role: "backend", Path: repoA, Provider: ""}
	defer rtPlan.cancel()
	plan := eng.runOrchestratorPlan(rtPlan)
	if plan == nil || plan.Mode != "hybrid-llm" {
		t.Fatalf("expected hybrid-llm plan, got %+v", plan)
	}
	mu.Lock()
	if gotMasterModel != "custom-master-model" || gotMasterEffort != "xhigh" {
		mu.Unlock()
		t.Fatalf("master spec override not applied: model=%q effort=%q", gotMasterModel, gotMasterEffort)
	}
	mu.Unlock()
	if rtPlan.runCostUSD < 0.039 {
		t.Fatalf("expected parsed text usage cost >= 0.04, got %f", rtPlan.runCostUSD)
	}

	// 2. runVerifierAndSynthesize with 2 repos (>30 files truncation), code-reviewer spec, ParseUsageLine, PASS verdict
	rtVerify := eng.buildRestoredRuntime(&PipelineRun{
		ID:             "pipe-w4-verify",
		WorkspaceID:    ws.ID,
		Ticket:         "Verify multi repo diffs",
		StartLayer:     "a",
		EnableVerifier: true,
		Status:         RunRunning,
		LayerOrder:     []string{"a", "b"},
		Layers: map[string]*LayerExecution{
			"a": {LayerID: "a", LayerName: "Layer A", Role: "backend", Provider: "scripted", WorkDir: repoA, RepoPath: repoA, Branch: "feat/many-files", BaseBranch: "main", UsingWorktree: true, Status: StateDone, Summary: "33 files"},
			"b": {LayerID: "b", LayerName: "Layer B", Role: "frontend", Provider: "scripted", WorkDir: repoB, RepoPath: repoB, Branch: "feat/b", BaseBranch: "main", Status: StateDone, Summary: "b.go"},
		},
	})
	rtVerify.workspace = ws
	defer rtVerify.cancel()
	rep := eng.runVerifierAndSynthesize(rtVerify)
	if rep.Verdict != "PASS" || rep.VerifierVerdict != "PASS" || rep.VerifierAgent != "code-reviewer" {
		t.Fatalf("unexpected verifier report: %+v", rep)
	}
	mu.Lock()
	if gotVerifierModel != "custom-verifier-model" || gotVerifierEffort != "high" {
		mu.Unlock()
		t.Fatalf("verifier spec override not applied: model=%q effort=%q", gotVerifierModel, gotVerifierEffort)
	}
	for _, want := range []string{"... (+", "AFFECTED_LAYERS:", "Custom reviewer persona", "feat/many-files", "b.go"} {
		if !strings.Contains(gotVerifierPrompt, want) {
			mu.Unlock()
			t.Fatalf("verifier prompt missing %q:\n%s", want, gotVerifierPrompt)
		}
	}
	mu.Unlock()

	// 3. Verifier fallback ref "verifier" + fallback cost estimation (no ParseUsageLine)
	emptyWsDir := t.TempDir()
	wsEmpty := ws
	wsEmpty.Path = emptyWsDir
	emitUsage = false
	rtVerifyFB := eng.buildRestoredRuntime(&PipelineRun{
		ID:             "pipe-w4-verify-fb",
		WorkspaceID:    ws.ID,
		Ticket:         "Fallback verifier",
		StartLayer:     "a",
		EnableVerifier: true,
		Status:         RunRunning,
		LayerOrder:     []string{"a"},
		Layers: map[string]*LayerExecution{
			"a": {LayerID: "a", LayerName: "Layer A", Role: "backend", Provider: "scripted", WorkDir: emptyWsDir, Status: StateDone},
		},
	})
	rtVerifyFB.workspace = wsEmpty
	defer rtVerifyFB.cancel()
	repFB := eng.runVerifierAndSynthesize(rtVerifyFB)
	if repFB.VerifierAgent != "verifier" || rtVerifyFB.runCostUSD <= 0 {
		t.Fatalf("expected fallback verifier agent and estimated cost, got agent=%q cost=%f", repFB.VerifierAgent, rtVerifyFB.runCostUSD)
	}

	// 4. Guardian budget exhausted blocks both runOrchestratorPlan (fallback zero-llm) and verifier call.
	if err := eng.store.SetBudget("scripted", config.BudgetLimit{DailyCostUSD: 0.01, AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	eng.tracker.Record(telemetry.UsageRecord{
		Timestamp:    time.Now().UTC(),
		WorkspaceID:  ws.ID,
		Provider:     "scripted",
		InputTokens:  1000,
		OutputTokens: 500,
		TotalTokens:  1500,
		CostUSD:      0.05,
	})
	rtPlanBlock := eng.buildRestoredRuntime(&PipelineRun{
		ID:          "pipe-w4-plan-block",
		WorkspaceID: ws.ID,
		Ticket:      "Blocked planner",
		StartLayer:  "a",
		AutoPlan:    true,
		Status:      RunRunning,
		LayerOrder:  []string{"a"},
		Layers:      map[string]*LayerExecution{"a": {LayerID: "a", LayerName: "Layer A", Provider: "scripted"}},
	})
	rtPlanBlock.workspace = ws
	defer rtPlanBlock.cancel()
	if p := eng.runOrchestratorPlan(rtPlanBlock); p == nil || p.Mode != "zero-llm" {
		t.Fatalf("expected zero-llm fallback when guardian blocks planner, got %+v", p)
	}

	rtVerifyBlock := eng.buildRestoredRuntime(&PipelineRun{
		ID:             "pipe-w4-verify-block",
		WorkspaceID:    ws.ID,
		Ticket:         "Blocked verifier",
		StartLayer:     "a",
		EnableVerifier: true,
		Status:         RunRunning,
		LayerOrder:     []string{"a"},
		Layers:         map[string]*LayerExecution{"a": {LayerID: "a", LayerName: "Layer A", Provider: "scripted", Status: StateDone}},
	})
	rtVerifyBlock.workspace = wsEmpty
	defer rtVerifyBlock.cancel()
	repBlock := eng.runVerifierAndSynthesize(rtVerifyBlock)
	if repBlock.VerifierVerdict != "" {
		t.Fatalf("expected empty VerifierVerdict when guardian blocks verifier, got %q", repBlock.VerifierVerdict)
	}
}

func TestWave4EngineExecutionRecoveryReadOnlyAndOutcomes(t *testing.T) {
	t.Run("panic recovery and pre-run guards", func(t *testing.T) {
		var mode atomic.Value
		mode.Store("panic")
		up := &usageProvider{
			handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				switch mode.Load().(string) {
				case "panic":
					panic("boom-panic")
				case "deadline":
					return context.DeadlineExceeded
				case "canceled":
					return context.Canceled
				case "err-non-transient":
					return errors.New("syntax error in input")
				case "transient-exhausted":
					return errors.New("503 service unavailable")
				case "stderr-transient":
					onLine(providers.ParsedLine{
						EventType: bus.EventStderr,
						Message:   "upstream 503 service unavailable",
						Raw:       `{"is_error":true}`,
					})
					return errors.New("exit status 1")
				case "failed-empty":
					return func() error {
						onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: FAILED"})
						return nil
					}()
				case "failed-reason":
					onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: FAILED\nREASON: Unit tests red"})
					return nil
				case "needs-review-empty":
					onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: NEEDS_REVIEW"})
					return nil
				case "blocked-empty":
					onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: BLOCKED"})
					return nil
				case "blocked-reason":
					onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: BLOCKED\nREASON: Need API key"})
					return nil
				default:
					onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE\nSUMMARY: ok"})
					return nil
				}
			},
		}

		eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
			{ID: "api", Name: "API", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
		}, up)

		// Unknown layer returns early via prepareLayerRun=false without panic.
		rtUnknown := seedControlRun(eng, ws, "run-unknown-layer", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtUnknown.activeCount = 1
		eng.runLayer(rtUnknown, "missing-layer")
		waitForActiveZero(t, eng, "run-unknown-layer")

		// Panic recovery
		mode.Store("panic")
		rtPanic := seedControlRun(eng, ws, "run-panic", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtPanic.activeCount = 1
		eng.runLayer(rtPanic, "api")
		if got, _ := eng.GetRun("run-panic"); got.Status != RunFailed || !strings.Contains(got.Layers["api"].LastError, "Auto-Recovery") {
			t.Fatalf("expected panic recovery RunFailed, got %+v", got)
		}

		// Pre-run maxCostUSD cap hit
		rtCost := seedControlRun(eng, ws, "run-precost", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtCost.run.MaxCostUSD = 0.50
		rtCost.runCostUSD = 0.50
		rtCost.activeCount = 1
		eng.runLayer(rtCost, "api")
		if got, _ := eng.GetRun("run-precost"); got.Status != RunBlocked || !strings.Contains(got.Layers["api"].LastError, "Kostenlimit") {
			t.Fatalf("expected pre-run cost cap RunBlocked, got %+v", got)
		}

		// Unregistered provider
		rtNoProv := seedControlRun(eng, ws, "run-noprov", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "ghost-prov"}})
		rtNoProv.activeCount = 1
		eng.runLayer(rtNoProv, "api")
		if got, _ := eng.GetRun("run-noprov"); got.Status != RunFailed || !strings.Contains(got.Layers["api"].LastError, "nicht registriert") {
			t.Fatalf("expected unregistered provider RunFailed, got %+v", got)
		}

		// DeadlineExceeded
		mode.Store("deadline")
		rtDead := seedControlRun(eng, ws, "run-deadline", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtDead.activeCount = 1
		eng.runLayer(rtDead, "api")
		if got, _ := eng.GetRun("run-deadline"); got.Status != RunFailed || !strings.Contains(got.Layers["api"].LastError, "inaktiv/stuck") {
			t.Fatalf("expected deadline RunFailed, got %+v", got)
		}

		// Canceled
		mode.Store("canceled")
		rtCancel := seedControlRun(eng, ws, "run-cancel", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtCancel.activeCount = 1
		eng.runLayer(rtCancel, "api")
		if got, _ := eng.GetRun("run-cancel"); got.Status != RunAborted || got.Layers["api"].Status != StateAborted {
			t.Fatalf("expected canceled RunAborted, got %+v", got)
		}

		// Non-transient error
		mode.Store("err-non-transient")
		rtErr := seedControlRun(eng, ws, "run-err", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtErr.activeCount = 1
		eng.runLayer(rtErr, "api")
		if got, _ := eng.GetRun("run-err"); got.Status != RunFailed {
			t.Fatalf("expected non-transient RunFailed, got %+v", got)
		}

		// Transient error with RetryCount already exhausted (>=2)
		mode.Store("transient-exhausted")
		rtExh := seedControlRun(eng, ws, "run-exh", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtExh.run.Layers["api"].RetryCount = 2
		rtExh.activeCount = 1
		eng.runLayer(rtExh, "api")
		if got, _ := eng.GetRun("run-exh"); got.Status != RunFailed {
			t.Fatalf("expected exhausted transient retry RunFailed, got %+v", got)
		}

		// Transient error detected via stderr/is_error enters auto-heal; cancel context immediately to avoid 5s backoff sleep.
		mode.Store("stderr-transient")
		ch, unsub := eng.bus.Subscribe(ws.ID)
		defer unsub()
		rtHeal := seedControlRun(eng, ws, "run-heal", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtHeal.activeCount = 1
		doneCh := make(chan struct{})
		go func() {
			defer close(doneCh)
			eng.runLayer(rtHeal, "api")
		}()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-ch:
				if ev.RunID == "run-heal" && strings.Contains(ev.Message, "Auto-Heal:") {
					rtHeal.cancel()
					goto healCanceled
				}
			case <-deadline:
				rtHeal.cancel()
				t.Fatalf("timed out waiting for auto-heal event")
			}
		}
	healCanceled:
		<-doneCh
		if got, _ := eng.GetRun("run-heal"); got.Status != RunAborted {
			t.Fatalf("expected RunAborted when canceled during auto-heal backoff, got %s", got.Status)
		}

		// Structured outcome branches
		outcomeCases := []struct {
			mode       string
			runStatus  RunStatus
			layerState LayerState
			wantSub    string
		}{
			{"failed-empty", RunFailed, StateFailed, "STATUS: FAILED"},
			{"failed-reason", RunFailed, StateFailed, "Unit tests red"},
			{"needs-review-empty", RunBlocked, StateNeedsReview, "STATUS: NEEDS_REVIEW"},
			{"blocked-empty", RunBlocked, StateBlocked, "STATUS: BLOCKED"},
			{"blocked-reason", RunBlocked, StateBlocked, "Need API key"},
		}
		for _, tc := range outcomeCases {
			mode.Store(tc.mode)
			id := "run-out-" + tc.mode
			rt := seedControlRun(eng, ws, id, RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
			rt.activeCount = 1
			eng.runLayer(rt, "api")
			got, _ := eng.GetRun(id)
			if got.Status != tc.runStatus || got.Layers["api"].Status != tc.layerState || !strings.Contains(got.Layers["api"].LastError, tc.wantSub) {
				t.Fatalf("outcome %s: got run=%s layer=%s err=%q", tc.mode, got.Status, got.Layers["api"].Status, got.Layers["api"].LastError)
			}
		}

		// Pre-run guardian budget blocked
		if err := eng.store.SetBudget("scripted", config.BudgetLimit{DailyCostUSD: 0.01, AutoPauseAt95: true}); err != nil {
			t.Fatal(err)
		}
		eng.tracker.Record(telemetry.UsageRecord{
			Timestamp:   time.Now().UTC(),
			WorkspaceID: ws.ID,
			Provider:    "scripted",
			TotalTokens: 1000,
			CostUSD:     0.05,
		})
		rtGuard := seedControlRun(eng, ws, "run-guard", RunRunning, []config.LayerConfig{{ID: "api", Name: "API", Provider: "scripted"}})
		rtGuard.activeCount = 1
		eng.runLayer(rtGuard, "api")
		if got, _ := eng.GetRun("run-guard"); got.Status != RunBlocked {
			t.Fatalf("expected guardian-blocked RunBlocked, got %s", got.Status)
		}
	})

	t.Run("self-healing read-only protection reverts unexpected writes", func(t *testing.T) {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		up := &usageProvider{
			handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "accidental.txt"), []byte("nope"), 0o644); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "app.go"), []byte("package app\n// mutated\n"), 0o644); err != nil {
					return err
				}
				onLine(providers.ParsedLine{EventType: bus.EventChat, Message: "STATUS: DONE\nSUMMARY: inspected"})
				return nil
			},
		}
		eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
			{ID: "ro", Name: "ReadOnly", Role: "reviewer", Access: config.AccessReadOnly, Path: repoDir, Provider: "scripted"},
		}, up)
		rt := seedControlRun(eng, ws, "run-ro-revert", RunRunning, []config.LayerConfig{
			{ID: "ro", Name: "ReadOnly", Role: "reviewer", Access: config.AccessReadOnly, Path: repoDir, Provider: "scripted"},
		})
		rt.run.Layers["ro"].Access = config.AccessReadOnly
		rt.activeCount = 1
		eng.runLayer(rt, "ro")

		got, _ := eng.GetRun("run-ro-revert")
		if got.Status != RunDone {
			t.Fatalf("expected RunDone after read-only self-heal revert, got %+v", got)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "accidental.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected accidental.txt to be removed by read-only protection, err=%v", err)
		}
		foundRevert := false
		for _, h := range got.History {
			if strings.Contains(h.Message, "Read-Only-Schutz") {
				foundRevert = true
				break
			}
		}
		if !foundRevert {
			t.Fatalf("expected Read-Only-Schutz history entry, got %+v", got.History)
		}
	})
}

func TestWave4RunLayerSessionUsagePreviewAndFallbackTokenWarn(t *testing.T) {
	dir := t.TempDir()
	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: dir, Provider: "scripted", MaxTokens: 5},
	}, &scriptedProvider{})

	// 1. liveUsage previews replaced cleanly by aggregate UsageHint, tool call counting, deferred step skipped.
	provPreview := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{
				EventType: bus.EventToolCall,
				ToolName:  "read_file",
				Message:   "reading file",
				Data: map[string]any{
					"stepType": "tool",
					"liveUsage": map[string]any{
						"inputTokens":  int64(100),
						"outputTokens": 50,
						"costUsd":      0.01,
					},
				},
			})
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "preview 2",
				Data: map[string]any{
					"liveUsage": map[string]any{
						"inputTokens":     float64(200),
						"outputTokens":    float64(100),
						"cacheReadTokens": float64(50),
						"costUsd":         0.02,
					},
				},
			})
			// Deferred step line with text usage must be skipped from ParseUsageLine.
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "deferred",
				Raw:       "Usage: 999 input, 999 output, cost $9.99",
				Data:      map[string]any{"stepType": "thought"},
			})
			// Aggregate terminal UsageHint reconciles previous live previews.
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "final",
				Usage: &providers.UsageHint{
					Model:        "claude-sonnet-4-6",
					InputTokens:  250,
					OutputTokens: 120,
					CostUSD:      0.03,
					IsAggregate:  true,
				},
			})
			return nil
		},
	}

	rt := seedControlRun(eng, ws, "run-live-preview", RunRunning, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: dir, Provider: "scripted"},
	})
	setup := layerRunSetup{
		layerID:    "api",
		layerCfg:   rt.layerConfigs["api"],
		le:         rt.run.Layers["api"],
		providerID: "scripted",
		repoDir:    dir,
		spanID:     "span-1",
		runCtx:     rt.ctx,
		wsID:       ws.ID,
		runID:      rt.run.ID,
		ticket:     "preview test",
	}
	res := eng.runLayerSession(rt, provPreview, dir, "prompt", nil, setup)
	if res.err != nil {
		t.Fatalf("runLayerSession preview: %v", res.err)
	}
	if rt.run.Layers["api"].ToolCallCount != 1 || !strings.Contains(rt.run.Layers["api"].LastActivityMsg, "final") {
		t.Fatalf("unexpected tool/activity tracking: %+v", rt.run.Layers["api"])
	}
	if rt.run.Layers["api"].TotalTokens != 370 {
		t.Fatalf("expected reconciled aggregate TotalTokens=370, got %d", rt.run.Layers["api"].TotalTokens)
	}
	if rt.runCostUSD < 0.029 || rt.runCostUSD > 0.031 {
		t.Fatalf("expected reconciled aggregate runCostUSD=0.03, got %f", rt.runCostUSD)
	}

	// 2. Fallback token budget warning when no exact usage is emitted and layerMaxTokens is small.
	provNoUsage := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: strings.Repeat("token word ", 40)})
			return nil
		},
	}
	rtFB := seedControlRun(eng, ws, "run-fb-tokwarn", RunRunning, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: dir, Provider: "scripted", MaxTokens: 5},
	})
	setupFB := layerRunSetup{
		layerID:    "api",
		layerCfg:   rtFB.layerConfigs["api"],
		le:         rtFB.run.Layers["api"],
		providerID: "scripted",
		repoDir:    dir,
		spanID:     "span-fb",
		runCtx:     rtFB.ctx,
		wsID:       ws.ID,
		runID:      rtFB.run.ID,
		ticket:     "fallback warn",
	}
	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()
	_ = eng.runLayerSession(rtFB, provNoUsage, dir, strings.Repeat("prompt word ", 20), nil, setupFB)
	sawWarn := false
	deadline := time.After(500 * time.Millisecond)
	for !sawWarn {
		select {
		case ev := <-ch:
			if ev.RunID == "run-fb-tokwarn" && ev.Type == bus.EventError && strings.Contains(ev.Message, "Token-Budget-Warnung") {
				sawWarn = true
			}
		case <-deadline:
			t.Fatalf("expected fallback Token-Budget-Warnung event")
		}
	}

	// 3. Plain-text ParseUsageLine inside runLayerSession.
	provText := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "done",
				Raw:       "Usage: 80 input, 20 output, total cost $0.07",
			})
			return nil
		},
	}
	rtText := seedControlRun(eng, ws, "run-text-usage", RunRunning, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: dir, Provider: "scripted"},
	})
	setupText := layerRunSetup{
		layerID:    "api",
		layerCfg:   rtText.layerConfigs["api"],
		le:         rtText.run.Layers["api"],
		providerID: "scripted",
		repoDir:    dir,
		spanID:     "span-txt",
		runCtx:     rtText.ctx,
		wsID:       ws.ID,
		runID:      rtText.run.ID,
		ticket:     "text usage",
	}
	_ = eng.runLayerSession(rtText, provText, dir, "p", nil, setupText)
	if rtText.run.Layers["api"].TotalTokens != 100 || rtText.runCostUSD < 0.069 {
		t.Fatalf("expected parsed text usage 100 tokens / $0.07, got tokens=%d cost=%f", rtText.run.Layers["api"].TotalTokens, rtText.runCostUSD)
	}
}

func TestWave4LayerSetupWorktreeBranchPromptAndHelpers(t *testing.T) {
	wsDir := t.TempDir()
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	// Dirty the repo so WorktreeResumeSummary captures something.
	if err := os.WriteFile(filepath.Join(repoDir, "dirty.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := config.SaveSubagentSpec(wsDir, config.SubagentSpec{
		ID:              "custom-role",
		Name:            "custom-role",
		Access:          config.AccessWorkspaceWrite,
		TimeoutSec:      77,
		AllowedMCPTools: []string{"zenit_code_search"},
		Body:            "Custom ws fallback persona.",
	}); err != nil {
		t.Fatalf("SaveSubagentSpec: %v", err)
	}

	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "hub", Name: "Hub", Role: "orchestrator", Path: wsDir, Provider: "scripted"},
	}, &scriptedProvider{})
	ws.Path = wsDir

	memStore, err := memory.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	if _, err := memStore.Create(ws.ID, memory.Entry{
		Type:    memory.TypeConvention,
		Title:   "Orders API",
		Content: "Use snake_case fields for orders responses",
		Tags:    []string{"orders"},
		Pinned:  true,
	}); err != nil {
		t.Fatalf("memStore.Create: %v", err)
	}
	eng.SetMemoryStore(memStore)

	sshStore, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	grp, err := sshStore.UpsertGroup(sshclient.SSHGroup{
		Name:       "ops-dev",
		AccessMode: sshclient.AccessReadWrite,
	})
	if err != nil {
		t.Fatalf("UpsertGroup: %v", err)
	}
	eng.SetSSHStore(sshStore)
	ws.SSHGroups = []string{grp.ID}

	// 1. prepareLayerRun: canceled ctx returns false; retry override, ws.Path subagent fallback, timeoutSec<0, orchestrator read-only, pendingInputs, plannedTask.
	rtCanceled := seedControlRun(eng, ws, "run-setup-cancel", RunRunning, []config.LayerConfig{{ID: "hub", Name: "Hub", Role: "orchestrator", Path: wsDir, Provider: "scripted"}})
	rtCanceled.cancel()
	if _, ok := eng.prepareLayerRun(rtCanceled, "hub"); ok {
		t.Fatalf("expected prepareLayerRun=false for canceled context")
	}

	hubCfg := config.LayerConfig{ID: "hub", Name: "Hub", Role: "orchestrator", AgentProfile: "custom-role", Path: wsDir, Provider: "scripted", TimeoutSec: -1}
	rt := seedControlRun(eng, ws, "run-setup-ok", RunRunning, []config.LayerConfig{hubCfg})
	rt.layerOverrides = map[string]layerRetryOverride{
		"hub": {Provider: "scripted", Effort: "medium"},
	}
	rt.pendingInputs["hub"] = []UpstreamArtifact{{FromLayer: "api", Summary: "api done"}}
	rt.run.Plan = &OrchestratorPlan{Tasks: map[string]PlannedLayerTask{"hub": {LayerID: "hub", SubtaskPrompt: "coordinate"}}}
	rt.run.Layers["hub"].Access = ""
	rt.run.Layers["hub"].SpanID = ""
	rt.resumeStack = []resumeFrame{{CallerLayerID: "api", TargetLayerID: "hub"}}

	setup, ok := eng.prepareLayerRun(rt, "hub")
	if !ok {
		t.Fatalf("expected prepareLayerRun=true")
	}
	if setup.timeoutSec != 0 || setup.resolvedEffort != "medium" || !strings.Contains(rt.run.Layers["hub"].RoutingReason, "Effort: medium") {
		t.Fatalf("unexpected setup overrides: timeout=%d effort=%q reason=%q", setup.timeoutSec, setup.resolvedEffort, rt.run.Layers["hub"].RoutingReason)
	}
	if len(setup.inputCtx.Artifacts) != 1 || setup.plannedTask == nil || setup.plannedTask.SubtaskPrompt != "coordinate" {
		t.Fatalf("expected merged artifacts and plannedTask, got %+v %+v", setup.inputCtx.Artifacts, setup.plannedTask)
	}
	// Plain orchestrator with empty Access and no subagent defaults to read-only.
	emptyWs := ws
	emptyWs.Path = t.TempDir()
	rtOrch := seedControlRun(eng, emptyWs, "run-setup-orch-ro", RunRunning, []config.LayerConfig{{ID: "hub2", Name: "Hub2", Role: "orchestrator", Path: emptyWs.Path, Provider: "scripted"}})
	rtOrch.run.Layers["hub2"].Access = ""
	if s2, ok2 := eng.prepareLayerRun(rtOrch, "hub2"); !ok2 || !s2.isReadOnly {
		t.Fatalf("expected plain orchestrator to default to read-only, ok=%v ro=%v", ok2, s2.isReadOnly)
	}

	// Build prompt for hub orchestrator with memory, SSH group (single-layer ws fallback), resumeStack mediation, and allowed MCP tools.
	prompt, allowedTools := eng.buildLayerPrompt(rt, wsDir, setup)
	if !reflect.DeepEqual(allowedTools, []string{"zenit_code_search"}) {
		t.Fatalf("unexpected allowedTools: %v", allowedTools)
	}
	for _, want := range []string{"Orders API", "ops-dev"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("single-layer prompt missing %q:\n%s", want, prompt)
		}
	}
	rt.workspace.Layers = []config.LayerConfig{hubCfg, {ID: "api", Name: "API", Role: "backend", Path: wsDir}}
	hubPrompt, _ := eng.buildLayerPrompt(rt, wsDir, setup)
	if !strings.Contains(hubPrompt, "Cross-Repo-Vermittlung") {
		t.Errorf("multi-layer hub prompt missing %q:\n%s", "Cross-Repo-Vermittlung", hubPrompt)
	}

	// Build prompt for non-read-only layer with RetryCount>0 to cover WorktreeResumeSummary.
	apiSetup := setup
	apiSetup.isReadOnly = false
	apiSetup.layerID = "api"
	apiSetup.layerCfg = config.LayerConfig{ID: "api", Name: "API", Role: "backend", Path: repoDir, SSHGroups: []string{grp.ID}}
	apiSetup.le = &LayerExecution{LayerID: "api", RetryCount: 1}
	apiPrompt, _ := eng.buildLayerPrompt(rt, repoDir, apiSetup)
	if !strings.Contains(apiPrompt, "dirty.go") {
		t.Fatalf("expected WorktreeResumeSummary containing dirty.go in resumed prompt:\n%s", apiPrompt)
	}

	// 2. prepareLayerWorktree error fallback and success
	wtSetup := apiSetup
	wtSetup.wantWorktree = true
	wtSetup.repoDir = repoDir
	wtSetup.worktreeFn = func(ctx context.Context, repoPath, wtBase, prefix, suffix string) (gitops.WorktreeResult, error) {
		return gitops.WorktreeResult{}, errors.New("not a git worktree")
	}
	gotDir, gotUsing := eng.prepareLayerWorktree(context.Background(), rt, wtSetup)
	if gotDir != repoDir || gotUsing {
		t.Fatalf("expected fallback to repoDir on worktreeFn error, got dir=%q using=%v", gotDir, gotUsing)
	}

	wtDir := filepath.Join(t.TempDir(), "wt-1")
	wtSetup.worktreeFn = func(ctx context.Context, repoPath, wtBase, prefix, suffix string) (gitops.WorktreeResult, error) {
		return gitops.WorktreeResult{WorkDir: wtDir, WorktreeRoot: wtDir, Branch: "feat/wt", BaseBranch: "main", Message: "wt ready"}, nil
	}
	gotDir, gotUsing = eng.prepareLayerWorktree(context.Background(), rt, wtSetup)
	if gotDir != wtDir || !gotUsing || !wtSetup.le.UsingWorktree {
		t.Fatalf("expected worktree success, got dir=%q using=%v le=%+v", gotDir, gotUsing, wtSetup.le)
	}

	// 3. prepareLayerBranchAndBaseline: DirtyWarning, error, and stale done file removal.
	staleDone := DoneFilePath(repoDir, "api")
	if err := os.MkdirAll(filepath.Dir(staleDone), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleDone, []byte("STATUS: DONE"), 0o644); err != nil {
		t.Fatal(err)
	}
	brSetup := apiSetup
	brSetup.layerCfg.AutoBranchPrefix = "feat/"
	brSetup.branchFn = func(ctx context.Context, rp, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{Branch: "feat/dirty", DirtyWarning: true, Message: "repo is dirty"}, nil
	}
	baseRef, _ := eng.prepareLayerBranchAndBaseline(context.Background(), rt, repoDir, false, brSetup)
	if baseRef == "" {
		t.Fatalf("expected HEAD SHA captured as baseRef")
	}
	if _, err := os.Stat(staleDone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale done file removed, err=%v", err)
	}
	brSetup.branchFn = func(ctx context.Context, rp, prefix, suffix string) (gitops.BranchResult, error) {
		return gitops.BranchResult{}, errors.New("branch error")
	}
	_, _ = eng.prepareLayerBranchAndBaseline(context.Background(), rt, repoDir, false, brSetup)

	// 4. captureHeadSHA edge cases
	if sha := captureHeadSHA(context.Background(), ""); sha != "" {
		t.Fatalf("captureHeadSHA empty = %q, want empty", sha)
	}
	if sha := captureHeadSHA(context.Background(), t.TempDir()); sha != "" {
		t.Fatalf("captureHeadSHA non-git = %q, want empty", sha)
	}
	if sha := captureHeadSHA(context.Background(), repoDir); len(sha) < 7 {
		t.Fatalf("captureHeadSHA git repo = %q, want SHA", sha)
	}
}

func TestWave4WorkerExitTransitionsAndAutoPR(t *testing.T) {
	// 1. effectiveMaxVerifierFixLoops bounds
	if got := effectiveMaxVerifierFixLoops(false, 2); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if got := effectiveMaxVerifierFixLoops(true, 0); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
	if got := effectiveMaxVerifierFixLoops(true, 2); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
	if got := effectiveMaxVerifierFixLoops(true, 10); got != 3 {
		t.Fatalf("got %d, want 3", got)
	}

	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	cleanRepo := t.TempDir()
	initPipelineGitRepo(t, cleanRepo)
	dirtyRepo := t.TempDir()
	initPipelineGitRepo(t, dirtyRepo)
	if err := os.WriteFile(filepath.Join(dirtyRepo, "change.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sp := &scriptedProvider{handler: func(string, int, providers.RunRequest) (string, error) {
		return "STATUS: DONE\nSUMMARY: fan-in ok", nil
	}}
	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: repoDir, Provider: "scripted"},
		{ID: "b", Name: "B", Role: "frontend", Path: repoDir, Provider: "scripted", DependsOn: []string{"a"}},
	}, sp)

	// 2. hasPendingApproval / hasBlocked / hasFailed transitions
	var lcMu sync.Mutex
	var lcEvents []RunStatus
	eng.SetRunLifecycleCallback(func(r *PipelineRun) {
		lcMu.Lock()
		lcEvents = append(lcEvents, r.Status)
		lcMu.Unlock()
	})

	rtApp := seedControlRun(eng, ws, "run-exit-approval", RunRunning, []config.LayerConfig{{ID: "a", Name: "A"}})
	rtApp.run.Layers["a"].Status = StateAwaitingApproval
	rtApp.activeCount = 1
	eng.onWorkerExit(rtApp, "a")
	if got, _ := eng.GetRun("run-exit-approval"); got.Status != RunAwaitingApproval {
		t.Fatalf("expected RunAwaitingApproval, got %s", got.Status)
	}

	rtBlk := seedControlRun(eng, ws, "run-exit-blocked", RunRunning, []config.LayerConfig{{ID: "a", Name: "A"}})
	rtBlk.run.Layers["a"].Status = StateBlocked
	rtBlk.activeCount = 1
	eng.onWorkerExit(rtBlk, "a")
	if got, _ := eng.GetRun("run-exit-blocked"); got.Status != RunBlocked {
		t.Fatalf("expected RunBlocked, got %s", got.Status)
	}

	rtFail := seedControlRun(eng, ws, "run-exit-failed", RunRunning, []config.LayerConfig{{ID: "a", Name: "A"}})
	rtFail.run.Layers["a"].Status = StateFailed
	rtFail.activeCount = 1
	eng.onWorkerExit(rtFail, "a")
	if got, _ := eng.GetRun("run-exit-failed"); got.Status != RunFailed {
		t.Fatalf("expected RunFailed, got %s", got.Status)
	}

	// 3. waitingUpstream wakes satisfied Fan-In layer with pendingInputs
	rtWake := seedControlRun(eng, ws, "run-exit-wake", RunRunning, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: repoDir, Provider: "scripted"},
		{ID: "b", Name: "B", Role: "frontend", Path: repoDir, Provider: "scripted", DependsOn: []string{"a"}},
	})
	rtWake.run.Layers["a"].Status = StateDone
	rtWake.run.Layers["b"].Status = StateWaitingUpstream
	rtWake.expectedParents = map[string][]string{"b": {"a"}}
	rtWake.completedParents = map[string]map[string]bool{"b": {"a": true}}
	rtWake.pendingInputs["b"] = []UpstreamArtifact{{FromLayer: "a", Summary: "done"}}
	rtWake.activeCount = 1
	eng.onWorkerExit(rtWake, "a")
	waitForStatus(t, eng, "run-exit-wake", RunDone)
	waitForActiveZero(t, eng, "run-exit-wake")

	// 4. waitingUpstream skips satisfied layer with no pendingInputs and synthesizes cleanly
	rtSkip := seedControlRun(eng, ws, "run-exit-skip", RunRunning, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: repoDir, Provider: "scripted"},
		{ID: "b", Name: "B", Role: "frontend", Path: repoDir, Provider: "scripted", DependsOn: []string{"a"}},
	})
	rtSkip.run.Layers["a"].Status = StateDone
	rtSkip.run.Layers["b"].Status = StateWaitingUpstream
	rtSkip.expectedParents = map[string][]string{"b": {"a"}}
	rtSkip.completedParents = map[string]map[string]bool{"b": {"a": true}}
	rtSkip.activeCount = 1
	eng.onWorkerExit(rtSkip, "a")
	if got, _ := eng.GetRun("run-exit-skip"); got.Status != RunDone || got.Layers["b"].Status != StateSkipped {
		t.Fatalf("expected RunDone with b SKIPPED, got %+v", got)
	}

	// 5. waitingUpstream blocked on resumeStack detects Upstream-Deadlock
	rtResDead := seedControlRun(eng, ws, "run-exit-resume-deadlock", RunRunning, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: repoDir, Provider: "scripted"},
	})
	rtResDead.run.Layers["a"].Status = StateWaitingUpstream
	rtResDead.resumeStack = []resumeFrame{{CallerLayerID: "a", TargetLayerID: "ghost"}}
	rtResDead.activeCount = 1
	eng.onWorkerExit(rtResDead, "a")
	if got, _ := eng.GetRun("run-exit-resume-deadlock"); got.Status != RunFailed || !strings.Contains(got.Layers["a"].LastError, "Upstream-Deadlock") {
		t.Fatalf("expected Upstream-Deadlock, got %+v", got)
	}

	// 5b. changesRequested with missing reviewLayerID falls back to CompletedLayers[len-1] and synthesis.Summary
	rtCrit := seedControlRun(eng, ws, "run-exit-missing-review-layer", RunRunning, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: repoDir, Provider: "scripted"},
	})
	rtCrit.run.Layers["a"].Status = StateDone
	rtCrit.run.Layers["a"].ReviewFindings = []reviewer.Finding{{Severity: "critical", Category: "secret", File: ".env", Message: "secret leaked"}}
	rtCrit.activeCount = 1
	eng.onWorkerExit(rtCrit, "ghost-layer")
	if got, _ := eng.GetRun("run-exit-missing-review-layer"); got.Status != RunBlocked || got.BlockedLayer != "a" || got.Layers["a"].Status != StateNeedsReview {
		t.Fatalf("expected fallback to CompletedLayers[len-1] 'a' NEEDS_REVIEW, got %+v", got)
	}

	// 6. autoCreateLinkedPRs paths
	// 6a. missing run records error gracefully
	eng.autoCreateLinkedPRs(ws.ID, "missing-run", false)

	// 6b. clean repo (ChangedRepos == 0) returns without error
	rtClean := seedControlRun(eng, ws, "run-autopr-clean", RunDone, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: cleanRepo, Provider: "scripted"},
	})
	rtClean.run.Layers["a"].Status = StateDone
	eng.autoCreateLinkedPRs(ws.ID, "run-autopr-clean", false)
	if got, _ := eng.GetRun("run-autopr-clean"); got.AutoPRError != "" {
		t.Fatalf("expected empty AutoPRError on clean repo, got %q", got.AutoPRError)
	}

	// 6c. top-level CreateLinkedPRs error (nil prCreator)
	rtDirty := seedControlRun(eng, ws, "run-autopr-dirty", RunDone, []config.LayerConfig{
		{ID: "a", Name: "A", Role: "backend", Path: dirtyRepo, Provider: "scripted"},
	})
	rtDirty.run.Layers["a"].Status = StateDone
	rtDirty.run.Layers["a"].Branch = "feat/dirty"
	eng.SetPRCreator(nil)
	eng.autoCreateLinkedPRs(ws.ID, "run-autopr-dirty", false)
	if got, _ := eng.GetRun("run-autopr-dirty"); !strings.Contains(got.AutoPRError, "not configured") {
		t.Fatalf("expected AutoPRError for nil prCreator, got %q", got.AutoPRError)
	}

	// 6d. per-item PR error
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		return gitops.PRResult{LayerID: "a", Error: "rate limited"}, nil
	})
	eng.autoCreateLinkedPRs(ws.ID, "run-autopr-dirty", false)
	if got, _ := eng.GetRun("run-autopr-dirty"); !strings.Contains(got.AutoPRError, "rate limited") {
		t.Fatalf("expected per-item AutoPRError, got %q", got.AutoPRError)
	}

	// 6e. skipped (0 created, 0 errors)
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		return gitops.PRResult{LayerID: "a", Skipped: true}, nil
	})
	eng.autoCreateLinkedPRs(ws.ID, "run-autopr-dirty", false)

	// 6f. success clears prior AutoPRError
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		return gitops.PRResult{LayerID: "a", URL: "https://example.local/pr/9", Created: true}, nil
	})
	eng.autoCreateLinkedPRs(ws.ID, "run-autopr-dirty", false)
	if got, _ := eng.GetRun("run-autopr-dirty"); got.AutoPRError != "" {
		t.Fatalf("expected AutoPRError cleared on success, got %q", got.AutoPRError)
	}

	lcMu.Lock()
	if len(lcEvents) < 3 {
		t.Fatalf("expected lifecycle callbacks recorded, got %v", lcEvents)
	}
	lcMu.Unlock()
}

func TestWave4ReviewPRWithMockForgeGitLabAndGitHub(t *testing.T) {
	ctx := context.Background()

	var (
		mu             sync.Mutex
		mergeFail      bool
		backlinkCalled bool
		glMRCount      int
	)
	var glSrvURL string
	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/merge_requests"):
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/merge_requests"):
			mu.Lock()
			glMRCount++
			num := 6 + glMRCount
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":           num,
				"title":         "MR",
				"state":         "opened",
				"source_branch": "feat/w4",
				"target_branch": "develop",
				"web_url":       fmt.Sprintf("%s/acme/repo/-/merge_requests/%d", glSrvURL, num),
			})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/merge"):
			mu.Lock()
			shouldFail := mergeFail
			mu.Unlock()
			if shouldFail {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"boom"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "merged"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/notes"):
			mu.Lock()
			backlinkCalled = true
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer glSrv.Close()
	glSrvURL = glSrv.URL

	var ghSrvURL string
	var ghFail atomic.Bool
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if ghFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"gh api error"}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/repos/acme/app"):
			_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "main", "full_name": "acme/app"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/pulls"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   12,
				"title":    "PR",
				"state":    "open",
				"html_url": ghSrvURL + "/acme/app/pull/12",
				"head":     map[string]string{"ref": "feat/gh"},
				"base":     map[string]string{"ref": "main"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()
	ghSrvURL = ghSrv.URL

	forgeSvc, err := gitforge.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	if _, err := forgeSvc.Store().Add(gitforge.InstanceConfig{
		Name:     "Mock GitLab",
		Provider: gitforge.ProviderGitLab,
		BaseURL:  glSrv.URL,
		Token:    "glpat-mock-token-1234",
	}); err != nil {
		t.Fatalf("Add GitLab: %v", err)
	}
	if _, err := forgeSvc.Store().Add(gitforge.InstanceConfig{
		Name:     "Mock GHE",
		Provider: gitforge.ProviderGitHub,
		BaseURL:  ghSrv.URL,
		Token:    "ghp-mock-token-1234",
	}); err != nil {
		t.Fatalf("Add GitHub: %v", err)
	}

	// Dirty GitLab repo 1 (includes ephemeral state/done_be.md which gets unstaged before commit).
	glRepo1, _ := wave4InitRepoWithBareOrigin(t, glSrv.URL+"/acme/be.git", "feat/w4-be")
	if err := os.WriteFile(filepath.Join(glRepo1, "be.go"), []byte("package app\nfunc BE() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(glRepo1, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(glRepo1, "state", "done_be.md"), []byte("STATUS: DONE\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Dirty GitLab repo 2.
	glRepo2, _ := wave4InitRepoWithBareOrigin(t, glSrv.URL+"/acme/fe.git", "feat/w4-fe")
	if err := os.WriteFile(filepath.Join(glRepo2, "fe.ts"), []byte("export const fe = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Use nil store so autoReviewCreatedPRsAsync returns immediately without spawning background goroutines.
	eng := &Engine{
		runs:      make(map[string]*runRuntime),
		bus:       bus.New(t.TempDir()),
		forgeSvc:  forgeSvc,
		prCreator: NewForgePRCreator(forgeSvc),
	}
	eng.runs["run-forge"] = &runRuntime{
		run: &PipelineRun{
			ID:          "run-forge",
			WorkspaceID: "ws-1",
			Ticket:      "Forge MR creation",
			LayerOrder:  []string{"be", "fe"},
			Layers: map[string]*LayerExecution{
				"be": {LayerID: "be", LayerName: "Backend", Role: "backend", Status: StateDone, RepoPath: glRepo1, WorkDir: glRepo1, Branch: "feat/w4-be", BaseBranch: "main"},
				"fe": {LayerID: "fe", LayerName: "Frontend", Role: "frontend", Status: StateDone, RepoPath: glRepo2, WorkDir: glRepo2, Branch: "feat/w4-fe", BaseBranch: "main"},
			},
		},
		layerConfigs: map[string]config.LayerConfig{
			"be": {ID: "be", Name: "Backend", Role: "backend", TargetBranch: "develop"},
			"fe": {ID: "fe", Name: "Frontend", Role: "frontend", TargetBranch: "develop"},
		},
	}

	autoMerge := true
	res, err := eng.CreateLinkedPRs(ctx, "ws-1", "run-forge", CreatePRsRequest{AutoMergeWhenGreen: &autoMerge})
	if err != nil {
		t.Fatalf("CreateLinkedPRs(forge): %v", err)
	}
	if len(res.Results) != 2 || !res.Results[0].Created || !strings.Contains(res.Results[0].Message, "GitLab Merge Request") || !strings.Contains(res.Results[0].Message, "Auto-Merge aktiv") {
		t.Fatalf("unexpected GitLab PR results: %+v", res.Results)
	}
	mu.Lock()
	if !backlinkCalled {
		mu.Unlock()
		t.Fatalf("expected postPRBacklinkBestEffort via forgeSvc to post note on upstream MR")
	}
	mu.Unlock()

	// Auto-merge warning branch when forge EnableAutoMergeForPR fails with non-retryable 500.
	mu.Lock()
	mergeFail = true
	mu.Unlock()
	eng.runs["run-forge-warn"] = &runRuntime{
		run: &PipelineRun{
			ID:          "run-forge-warn",
			WorkspaceID: "ws-1",
			Ticket:      "Warn test",
			LayerOrder:  []string{"be"},
			Layers: map[string]*LayerExecution{
				"be": {LayerID: "be", LayerName: "Backend", Role: "backend", Status: StateDone, RepoPath: glRepo1, WorkDir: glRepo1, Branch: "feat/w4-be", BaseBranch: "main"},
			},
		},
		layerConfigs: map[string]config.LayerConfig{
			"be": {ID: "be", Name: "Backend", Role: "backend", TargetBranch: "develop"},
		},
	}
	if err := os.WriteFile(filepath.Join(glRepo1, "be2.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	warnRes, err := eng.CreateLinkedPRs(ctx, "ws-1", "run-forge-warn", CreatePRsRequest{AutoMergeWhenGreen: &autoMerge})
	if err != nil || len(warnRes.Results) != 1 || !strings.Contains(warnRes.Results[0].Message, "Auto-Merge Warnung") {
		t.Fatalf("expected Auto-Merge Warnung, got res=%+v err=%v", warnRes, err)
	}

	// Already-merged branch skip check via rev-list origin/develop..HEAD == 0.
	mergedRepo, _ := wave4InitRepoWithBareOrigin(t, glSrv.URL+"/acme/merged.git", "feat/already-merged")
	runPipelineGit(t, mergedRepo, "update-ref", "refs/remotes/origin/develop", "HEAD")
	skipRes, err := createForgePRWithTarget(ctx, forgeSvc, mergedRepo, "develop", "feat/already-merged", "T", "B", "C", false)
	if err != nil || !skipRes.Skipped {
		t.Fatalf("expected already-merged branch skipped, got res=%+v err=%v", skipRes, err)
	}

	// GitHub Enterprise mock PR creation & non-github.com error branch.
	ghRepo, _ := wave4InitRepoWithBareOrigin(t, ghSrv.URL+"/acme/app.git", "feat/gh")
	if err := os.WriteFile(filepath.Join(ghRepo, "gh.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ghRes, err := NewForgePRCreator(forgeSvc)(ctx, ghRepo, "feat/gh", "GH PR", "body", "commit gh", false)
	if err != nil || !ghRes.Created || !strings.Contains(ghRes.Message, "GitHub Pull Request #12") {
		t.Fatalf("expected GitHub PR #12 created, got res=%+v err=%v", ghRes, err)
	}
	ghFail.Store(true)
	ghErrRes, ghErr := createForgePRWithTarget(ctx, forgeSvc, ghRepo, "main", "feat/gh", "Fail", "body", "c", false)
	if ghErr == nil || ghErrRes.Error == "" {
		t.Fatalf("expected non-github.com forge error, got res=%+v err=%v", ghErrRes, ghErr)
	}

	// postPRBacklinkBestEffort via forgeSvc with non-PR URL and unmatched dir returns nil.
	if err := postPRBacklinkBestEffort(ctx, glRepo1, "https://example.local/no-number", "hi", nil, forgeSvc, false); err != nil {
		t.Fatalf("expected nil for unparseable URL, got %v", err)
	}
	if err := postPRBacklinkBestEffort(ctx, t.TempDir(), glSrv.URL+"/acme/be/-/merge_requests/7", "hi", nil, forgeSvc, false); err != nil {
		t.Fatalf("expected nil for unmatched repo dir, got %v", err)
	}
}

func TestWave4ReviewMergeAndAutoMergeEdgeCases(t *testing.T) {
	ctx := context.Background()

	// 1. MergeRunWorktrees with ephemeral-only dirty files, node_modules symlink cleanup, and squash strategy.
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	runPipelineGit(t, repoDir, "branch", "-M", "main")
	if err := os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte("node_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, repoDir, "add", ".gitignore")
	runPipelineGit(t, repoDir, "commit", "-m", "ignore node_modules")
	wtDir := filepath.Join(t.TempDir(), "wt-squash")
	runPipelineGit(t, repoDir, "worktree", "add", "-b", "feat/squash", wtDir, "main")
	if err := os.WriteFile(filepath.Join(wtDir, "sq.go"), []byte("package app\nfunc Sq() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, wtDir, "add", "sq.go")
	runPipelineGit(t, wtDir, "commit", "-m", "add sq")
	// Leave an untracked ephemeral state/done_sq.md so MergeRunWorktrees hits onlyEphemeralPipelineFilesDirty -> forceDirtySource=true.
	if err := os.MkdirAll(filepath.Join(wtDir, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "state", "done_sq.md"), []byte("STATUS: DONE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Add node_modules symlink to verify unlink on cleanupAfterMerge.
	nmTarget := t.TempDir()
	if err := os.Symlink(nmTarget, filepath.Join(wtDir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	// Also create ff-only repo.
	ffRepo := t.TempDir()
	initPipelineGitRepo(t, ffRepo)
	runPipelineGit(t, ffRepo, "branch", "-M", "main")
	ffWT := filepath.Join(t.TempDir(), "wt-ff")
	runPipelineGit(t, ffRepo, "worktree", "add", "-b", "feat/ff", ffWT, "main")
	if err := os.WriteFile(filepath.Join(ffWT, "ff.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, ffWT, "add", "ff.go")
	runPipelineGit(t, ffWT, "commit", "-m", "add ff")

	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "sq", Name: "Squash", Role: "backend", Path: repoDir},
	}, &scriptedProvider{})

	rtSQ := seedControlRun(eng, ws, "run-merge-sq", RunDone, []config.LayerConfig{{ID: "sq", Name: "Squash", Role: "backend", Path: repoDir}})
	rtSQ.run.Layers["sq"] = &LayerExecution{
		LayerID: "sq", LayerName: "Squash", Role: "backend", Status: StateDone,
		RepoPath: repoDir, WorkDir: wtDir, WorktreeRoot: wtDir, UsingWorktree: true, Branch: "feat/squash", BaseBranch: "main",
	}
	sqRes, err := eng.MergeRunWorktrees(ctx, ws, "run-merge-sq", "squash", true)
	if err != nil || len(sqRes) != 1 || !sqRes[0].Merged {
		t.Fatalf("expected squash merge success, got res=%+v err=%v", sqRes, err)
	}

	rtFF := seedControlRun(eng, ws, "run-merge-ff", RunDone, []config.LayerConfig{{ID: "ff", Name: "FF", Role: "backend", Path: ffRepo}})
	rtFF.run.Layers["ff"] = &LayerExecution{
		LayerID: "ff", LayerName: "FF", Role: "backend", Status: StateDone,
		RepoPath: ffRepo, WorkDir: ffWT, WorktreeRoot: ffWT, UsingWorktree: true, Branch: "feat/ff", BaseBranch: "main",
	}
	ffRes, err := eng.MergeRunWorktrees(ctx, ws, "run-merge-ff", "ff-only", false)
	if err != nil || len(ffRes) != 1 || !ffRes[0].Merged {
		t.Fatalf("expected ff-only merge success, got res=%+v err=%v", ffRes, err)
	}

	// 2. AutoMergeRunToDevelop branch coverage: non-DONE, non-worktree, missing meta, source==target, dirty main repo on main, clean checkout develop + merge + switch back to main.
	devRepo := t.TempDir()
	initPipelineGitRepo(t, devRepo)
	runPipelineGit(t, devRepo, "branch", "-M", "main")
	if err := os.WriteFile(filepath.Join(devRepo, ".gitignore"), []byte("node_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, devRepo, "add", ".gitignore")
	runPipelineGit(t, devRepo, "commit", "-m", "ignore node_modules")
	runPipelineGit(t, devRepo, "branch", "develop")
	mainSHABefore := runPipelineGit(t, devRepo, "rev-parse", "refs/heads/main")
	devWT := filepath.Join(t.TempDir(), "wt-dev")
	runPipelineGit(t, devRepo, "worktree", "add", "-b", "feat/dev-merge", devWT, "develop")
	if err := os.WriteFile(filepath.Join(devWT, "dev.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, devWT, "add", "dev.go")
	runPipelineGit(t, devWT, "commit", "-m", "dev change")
	if err := os.Symlink(nmTarget, filepath.Join(devWT, "node_modules")); err != nil {
		t.Fatal(err)
	}

	dirtyMainRepo := t.TempDir()
	initPipelineGitRepo(t, dirtyMainRepo)
	runPipelineGit(t, dirtyMainRepo, "branch", "-M", "main")
	runPipelineGit(t, dirtyMainRepo, "branch", "develop")
	dirtyWT := filepath.Join(t.TempDir(), "wt-dirty-switch")
	runPipelineGit(t, dirtyMainRepo, "worktree", "add", "-b", "feat/dirty-switch", dirtyWT, "develop")
	if err := os.WriteFile(filepath.Join(dirtyWT, "x.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runPipelineGit(t, dirtyWT, "add", "x.go")
	runPipelineGit(t, dirtyWT, "commit", "-m", "x")
	if err := os.WriteFile(filepath.Join(dirtyMainRepo, "untracked.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}

	rtAM := seedControlRun(eng, ws, "run-am-matrix", RunDone, []config.LayerConfig{
		{ID: "notdone", Name: "NotDone"},
		{ID: "nowt", Name: "NoWT"},
		{ID: "nometa", Name: "NoMeta"},
		{ID: "same", Name: "Same"},
		{ID: "dirtymain", Name: "DirtyMain"},
		{ID: "good", Name: "Good"},
	})
	rtAM.run.AutoMergeToDevelop = true
	rtAM.run.UseWorktrees = true
	rtAM.run.Layers = map[string]*LayerExecution{
		"notdone":   {LayerID: "notdone", Status: StateFailed},
		"nowt":      {LayerID: "nowt", Status: StateDone, UsingWorktree: false},
		"nometa":    {LayerID: "nometa", Status: StateDone, UsingWorktree: true, RepoPath: ""},
		"same":      {LayerID: "same", Status: StateDone, UsingWorktree: true, RepoPath: devRepo, WorkDir: devRepo, Branch: "develop"},
		"dirtymain": {LayerID: "dirtymain", Status: StateDone, UsingWorktree: true, RepoPath: dirtyMainRepo, WorkDir: dirtyWT, Branch: "feat/dirty-switch", BaseBranch: "develop"},
		"good":      {LayerID: "good", Status: StateDone, UsingWorktree: true, RepoPath: devRepo, WorkDir: devWT, WorktreeRoot: devWT, Branch: "feat/dev-merge", BaseBranch: "develop"},
	}
	amRes, err := eng.AutoMergeRunToDevelop(ctx, ws.ID, "run-am-matrix")
	if err != nil {
		t.Fatalf("AutoMergeRunToDevelop: %v", err)
	}
	byID := make(map[string]PipelineMergeLayerResult, len(amRes))
	for _, r := range amRes {
		byID[r.LayerID] = r
	}
	if !byID["notdone"].Skipped || !byID["nowt"].Skipped || byID["nometa"].Error == "" || !byID["same"].Skipped || !byID["dirtymain"].Skipped || !byID["good"].Merged {
		t.Fatalf("unexpected auto-merge matrix: %+v", byID)
	}
	if gotMain := runPipelineGit(t, devRepo, "rev-parse", "refs/heads/main"); gotMain != mainSHABefore {
		t.Fatalf("main branch was touched: before=%s after=%s", mainSHABefore, gotMain)
	}
	if headBranch := runPipelineGit(t, devRepo, "rev-parse", "--abbrev-ref", "HEAD"); headBranch != "main" {
		t.Fatalf("expected repo switched back to main, got %q", headBranch)
	}

	// 3. recordAutoMergeHistory and autoMergeRunToDevelop wrapper
	if got := eng.recordAutoMergeHistory("nope", "develop", nil, nil); got != nil {
		t.Fatalf("expected nil for missing runID")
	}
	eng.recordAutoMergeHistory("run-am-matrix", "develop", nil, nil)
	eng.recordAutoMergeHistory("run-am-matrix", "develop", nil, errors.New("top err"))

	rtAMFail := seedControlRun(eng, ws, "run-am-wrap-fail", RunFailed, []config.LayerConfig{{ID: "good", Name: "Good"}})
	rtAMFail.run.AutoMergeToDevelop = true
	rtAMFail.run.UseWorktrees = true
	eng.autoMergeRunToDevelop(ws.ID, "run-am-wrap-fail")
	if got, _ := eng.GetRun("run-am-wrap-fail"); len(got.History) == 0 || !strings.Contains(got.History[len(got.History)-1].Message, "fehlgeschlagen") {
		t.Fatalf("expected failure history from autoMergeRunToDevelop, got %+v", got.History)
	}
}

func TestWave4DeploySSHGroupRollbackGitLabReleaseTagAndAsync(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()

	// 1. Setup local in-process SSH server & SSH store
	sshStore, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	key, err := sshStore.GenerateEd25519Key("Wave4 Key", "wave4@zenit")
	if err != nil {
		t.Fatalf("GenerateEd25519Key: %v", err)
	}
	authPub := wave4ParseAuthorizedKey(t, key.PublicKey)

	sshHost, sshPort, stopSSH := wave4StartLocalSSHServer(t, authPub, func(ch ssh.Channel, cmd string) int {
		switch {
		case strings.Contains(cmd, "deploy-fail"):
			_, _ = ch.Stderr().Write([]byte("deploy failed"))
			return 2
		case strings.Contains(cmd, "hc-ok"):
			_, _ = ch.Write([]byte("healthy"))
			return 0
		case strings.Contains(cmd, "hc-fail"):
			_, _ = ch.Stderr().Write([]byte("unhealthy"))
			return 1
		case strings.Contains(cmd, "rb-ok"):
			_, _ = ch.Write([]byte("rolled back"))
			return 0
		case strings.Contains(cmd, "rb-fail"):
			_, _ = ch.Stderr().Write([]byte("rollback boom"))
			return 4
		default:
			_, _ = ch.Write([]byte("ok:" + cmd))
			return 0
		}
	})
	defer stopSSH()

	h1, err := sshStore.Add(sshclient.Host{Name: "app-dev-1", Host: sshHost, Port: sshPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatalf("sshStore.Add h1: %v", err)
	}
	h2, err := sshStore.Add(sshclient.Host{Name: "app-dev-2", Host: sshHost, Port: sshPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatalf("sshStore.Add h2: %v", err)
	}
	grp, err := sshStore.UpsertGroup(sshclient.SSHGroup{
		Name:         "dev-cluster",
		HostIDs:      []string{h1.ID, h2.ID},
		DefaultKeyID: key.ID,
		AccessMode:   sshclient.AccessReadWrite,
	})
	if err != nil {
		t.Fatalf("UpsertGroup: %v", err)
	}
	emptyGrp, err := sshStore.UpsertGroup(sshclient.SSHGroup{
		Name:       "empty-cluster",
		AccessMode: sshclient.AccessReadWrite,
	})
	if err != nil {
		t.Fatalf("UpsertGroup(empty): %v", err)
	}

	// resolveSSHTargetLabel & executeSSHDeploy
	if lbl, err := resolveSSHTargetLabel(sshStore, h1.ID); err != nil || lbl != "app-dev-1" {
		t.Fatalf("resolveSSHTargetLabel(id) = (%q, %v)", lbl, err)
	}
	if lbl, err := resolveSSHTargetLabel(sshStore, sshHost); err != nil || lbl != "app-dev-1" {
		t.Fatalf("resolveSSHTargetLabel(host) = (%q, %v)", lbl, err)
	}
	if lbl, err := resolveSSHTargetLabel(sshStore, grp.ID); err != nil || lbl != "dev-cluster" {
		t.Fatalf("resolveSSHTargetLabel(group id) = (%q, %v)", lbl, err)
	}
	if lbl, err := resolveSSHTargetLabel(sshStore, "dev-clust"); err != nil || lbl != "dev-cluster" {
		t.Fatalf("resolveSSHTargetLabel(group substr) = (%q, %v)", lbl, err)
	}
	if _, _, err := executeSSHDeploy(ctx, sshStore, emptyGrp.ID, "echo hi"); err == nil {
		t.Fatalf("expected empty group error")
	}
	if gRes, gLabel, err := executeSSHDeploy(ctx, sshStore, grp.ID, "deploy-ok"); err != nil || !gRes.OK || gLabel != "dev-cluster" {
		t.Fatalf("expected group deploy OK, got res=%+v label=%q err=%v", gRes, gLabel, err)
	}
	if gRes, _, err := executeSSHDeploy(ctx, sshStore, grp.ID, "deploy-fail"); err != nil || gRes.OK || gRes.Error == "" {
		t.Fatalf("expected group deploy failure reported cleanly, got res=%+v err=%v", gRes, err)
	}

	// runPostDeployHealthCheck ssh: variants
	if ok, _ := runPostDeployHealthCheck(ctx, sshStore, h1.ID, "ssh:   "); !ok {
		t.Fatalf("empty ssh health check should pass")
	}
	if ok, out := runPostDeployHealthCheck(ctx, sshStore, h1.ID, "ssh:hc-ok"); !ok || out != "healthy" {
		t.Fatalf("expected ssh:hc-ok pass, got ok=%v out=%q", ok, out)
	}
	if ok, _ := runPostDeployHealthCheck(ctx, sshStore, h1.ID, "ssh:hc-fail"); ok {
		t.Fatalf("expected ssh:hc-fail to fail")
	}
	if ok, _ := runPostDeployHealthCheck(ctx, sshStore, "missing-host", "ssh:hc-ok"); ok {
		t.Fatalf("expected missing-host ssh health check to fail")
	}

	// HTTP health check with short canceled ctx during retry
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("err"))
	}))
	defer errSrv.Close()
	shortCtx, shortCancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer shortCancel()
	if ok, _ := runPostDeployHealthCheck(shortCtx, nil, "", errSrv.URL); ok {
		t.Fatalf("expected HTTP 500 health check to fail")
	}

	// 2. Setup mock GitLab server for prod MR, waitForPRMerged, and waitForBranchCIPipeline
	var (
		glFailCreate atomic.Bool
		mrState      atomic.Value
	)
	mrState.Store("closed")
	var glURL string
	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/merge_requests"):
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/merge_requests"):
			if glFailCreate.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"create failed"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":     9,
				"state":   "opened",
				"web_url": glURL + "/acme/svc/-/merge_requests/9",
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/merge_requests/9"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"iid":   9,
				"state": mrState.Load().(string),
			})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/merge"):
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "merged"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pipelines"):
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer glSrv.Close()
	glURL = glSrv.URL

	forgeSvc, err := gitforge.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := forgeSvc.Store().Add(gitforge.InstanceConfig{
		Name:     "Mock GL Deploy",
		Provider: gitforge.ProviderGitLab,
		BaseURL:  glSrv.URL,
		Token:    "glpat-deploy-1234",
	}); err != nil {
		t.Fatal(err)
	}

	svcRepo, _ := wave4InitRepoWithBareOrigin(t, glSrv.URL+"/acme/svc.git", "develop")
	tagRepo, _ := wave4InitRepoWithBareOrigin(t, "", "main")
	wtCleanRepo := t.TempDir()
	initPipelineGitRepo(t, wtCleanRepo)
	runPipelineGit(t, wtCleanRepo, "branch", "-M", "main")
	cleanWTDir := filepath.Join(t.TempDir(), "wt-clean-deploy")
	runPipelineGit(t, wtCleanRepo, "worktree", "add", "-b", "feat/clean-deploy", cleanWTDir, "main")

	eng, ws := wave4NewTestEngineWithBudget(t, []config.LayerConfig{
		{ID: "ssh-ok", Name: "SSH OK", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployEnvironment: "dev", DeployTarget: h1.ID, DeployPreCommand: "echo pre-ok", DeployCommand: "deploy-ok", DeployHealthCheckURL: "ssh:hc-ok", AutoCleanupAfterDeploy: true},
	}, &scriptedProvider{})
	eng.SetSSHStore(sshStore)
	eng.SetForgeService(forgeSvc)

	// waitForPRMerged & waitForBranchCIPipeline direct tests
	mrState.Store("merged")
	if err := waitForPRMerged(ctx, forgeSvc, svcRepo, 9, time.Second); err != nil {
		t.Fatalf("expected waitForPRMerged merged=nil, got %v", err)
	}
	mrState.Store("closed")
	if err := waitForPRMerged(ctx, forgeSvc, svcRepo, 9, time.Second); err == nil {
		t.Fatalf("expected waitForPRMerged closed error")
	}
	mrState.Store("open")
	if err := waitForPRMerged(ctx, forgeSvc, svcRepo, 9, -time.Second); err == nil {
		t.Fatalf("expected waitForPRMerged timeout error")
	}
	cCtx, cCancel := context.WithCancel(ctx)
	cCancel()
	if err := waitForBranchCIPipeline(cCtx, forgeSvc, svcRepo, "main", time.Now(), time.Second); err == nil {
		t.Fatalf("expected waitForBranchCIPipeline canceled ctx error")
	}

	// DeployRunWithOptions error guards
	if _, err := eng.DeployRunWithOptions(ctx, ws.ID, "missing", DeployRunOptions{}); err == nil {
		t.Fatalf("expected missing run error")
	}
	rtActive := seedControlRun(eng, ws, "run-dep-active", RunRunning, []config.LayerConfig{{ID: "a"}})
	rtActive.activeCount = 1
	if _, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-active", DeployRunOptions{}); err == nil {
		t.Fatalf("expected active layer error")
	}
	rtDup := seedControlRun(eng, ws, "run-dep-dup", RunDone, []config.LayerConfig{{ID: "a"}})
	rtDup.run.DeployResults = []PipelineDeployLayerResult{{LayerID: "a", Status: "running", Phase: "waiting_for_mr"}}
	if _, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-dup", DeployRunOptions{}); err == nil {
		t.Fatalf("expected duplicate running deploy error")
	}

	// Comprehensive SSH, Webhook, Release-Tag, GitLab-CI, Unknown Mode run
	badHookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gw"))
	}))
	defer badHookSrv.Close()
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closedLn.Addr().String()
	_ = closedLn.Close()

	rtAll := seedControlRun(eng, ws, "run-dep-all", RunDone, []config.LayerConfig{
		{ID: "ssh-ok", Name: "SSH OK", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployEnvironment: "dev", DeployTarget: h1.ID, DeployPreCommand: "echo pre", DeployCommand: "deploy-ok", DeployHealthCheckURL: "ssh:hc-ok", AutoCleanupAfterDeploy: true},
		{ID: "ssh-prefail", Name: "PreFail", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployTarget: h1.ID, DeployPreCommand: "exit 1", DeployCommand: "deploy-ok"},
		{ID: "ssh-cmdfail", Name: "CmdFail", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployTarget: h1.ID, DeployCommand: "deploy-fail"},
		{ID: "ssh-rb-ok", Name: "RbOK", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployTarget: h1.ID, DeployCommand: "deploy-ok", DeployHealthCheckURL: "ssh:hc-fail", DeployRollbackCommand: "rb-ok"},
		{ID: "ssh-rb-fail", Name: "RbFail", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployTarget: h1.ID, DeployCommand: "deploy-ok", DeployHealthCheckURL: "ssh:hc-fail", DeployRollbackCommand: "rb-fail"},
		{ID: "ssh-notarget", Name: "NoTgt", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployCommand: "deploy-ok"},
		{ID: "ssh-nocmd", Name: "NoCmd", Role: "daemon", Path: wtCleanRepo, DeployMode: "ssh", DeployTarget: h1.ID},
		{ID: "ssh-waitmr", Name: "WaitMR", Role: "daemon", Path: svcRepo, DeployMode: "ssh", DeployTarget: h1.ID, DeployCommand: "deploy-ok", DeployAfterMerge: true, AutoMergeWhenGreen: true},
		{ID: "wh-scheme", Name: "WHScheme", Role: "service", DeployProfiles: []config.DeployProfile{{Environment: "dev", Mode: "webhook", Target: "ftp://bad"}}},
		{ID: "wh-502", Name: "WH502", Role: "service", DeployProfiles: []config.DeployProfile{{Environment: "dev", Mode: "webhook", Target: badHookSrv.URL}}},
		{ID: "wh-conn", Name: "WHConn", Role: "service", DeployProfiles: []config.DeployProfile{{Environment: "dev", Mode: "webhook", Target: "http://" + closedAddr + "/hook"}}},
		{ID: "gl-nopurl", Name: "GLNoURL", Role: "backend", DeployMode: "gitlab-ci", TargetBranch: "develop"},
		{ID: "tag-bad", Name: "TagBad", Role: "daemon", Path: tagRepo, DeployProfiles: []config.DeployProfile{{Environment: "prod", Mode: "release-tag", TargetBranch: "main"}}},
		{ID: "unknown-mode", Name: "Unk", Role: "service", DeployMode: "magic-deploy"},
	})
	for id, le := range rtAll.run.Layers {
		le.Status = StateDone
		if id == "ssh-ok" {
			le.WorkDir = cleanWTDir
			le.WorktreeRoot = cleanWTDir
			le.UsingWorktree = true
			le.Branch = "feat/clean-deploy"
		}
		if id == "ssh-waitmr" {
			le.PRURL = glSrv.URL + "/acme/svc/-/merge_requests/9"
		}
	}

	// Live SSH deploy + auto-cleanup
	okRes, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"ssh-ok"}, Environment: "dev"})
	if err != nil || len(okRes) != 1 || okRes[0].Status != "deployed" || okRes[0].HealthCheckStatus != "passed" || !okRes[0].CleanupDone {
		t.Fatalf("expected ssh-ok deployed+healthy+cleaned, got res=%+v err=%v", okRes, err)
	}

	// Dry-run SSH with RollbackCommand, PreCommand, HealthCheckURL, WaitForMerge
	drySSH, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"ssh-rb-ok", "ssh-waitmr"}, DryRun: true})
	if err != nil || len(drySSH) != 2 || !strings.Contains(drySSH[0].Message, "Auto-Rollback aktiv") {
		t.Fatalf("unexpected SSH dry-run: %+v err=%v", drySSH, err)
	}

	// All remaining dev cases
	mrState.Store("closed")
	restRes, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{
		LayerIDs:    []string{"ssh-prefail", "ssh-cmdfail", "ssh-rb-ok", "ssh-rb-fail", "ssh-notarget", "ssh-nocmd", "ssh-waitmr", "wh-scheme", "wh-502", "wh-conn", "gl-nopurl", "unknown-mode"},
		Environment: "dev",
	})
	if err != nil {
		t.Fatalf("DeployRunWithOptions(rest): %v", err)
	}
	resMap := make(map[string]PipelineDeployLayerResult, len(restRes))
	for _, r := range restRes {
		resMap[r.LayerID] = r
	}
	if resMap["ssh-prefail"].Status != "failed" || resMap["ssh-cmdfail"].Status != "failed" {
		t.Fatalf("expected ssh-prefail/cmdfail failed, got %+v %+v", resMap["ssh-prefail"], resMap["ssh-cmdfail"])
	}
	if resMap["ssh-rb-ok"].Status != "rolled_back" || resMap["ssh-rb-fail"].RollbackStatus != "rollback_failed" {
		t.Fatalf("unexpected rollback statuses: ok=%+v fail=%+v", resMap["ssh-rb-ok"], resMap["ssh-rb-fail"])
	}
	if resMap["ssh-notarget"].Status != "failed" || resMap["ssh-nocmd"].Status != "failed" || resMap["ssh-waitmr"].Status != "failed" {
		t.Fatalf("unexpected ssh guard/waitmr results: %+v %+v %+v", resMap["ssh-notarget"], resMap["ssh-nocmd"], resMap["ssh-waitmr"])
	}
	if resMap["wh-scheme"].Status != "failed" || resMap["wh-502"].Status != "failed" || resMap["wh-conn"].Status != "failed" {
		t.Fatalf("unexpected webhook failures: %+v %+v %+v", resMap["wh-scheme"], resMap["wh-502"], resMap["wh-conn"])
	}
	if resMap["gl-nopurl"].Status != "ci_triggered" || resMap["unknown-mode"].Status != "skipped" {
		t.Fatalf("unexpected gl/unknown results: %+v %+v", resMap["gl-nopurl"], resMap["unknown-mode"])
	}

	// Nil sshStore guard
	engNoSSH := &Engine{bus: bus.New(t.TempDir()), runs: map[string]*runRuntime{"r1": rtAll}}
	if noSSHRes, err := engNoSSH.DeployRunWithOptions(ctx, ws.ID, "r1", DeployRunOptions{LayerIDs: []string{"ssh-ok"}, Environment: "dev"}); err != nil || noSSHRes[0].Error != "SSH-Store nicht initialisiert" {
		t.Fatalf("expected nil sshStore error, got %+v err=%v", noSSHRes, err)
	}

	// release-tag invalid, dry-run empty auto-tag, live push to bare origin, duplicate tag failure
	if r, _ := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"tag-bad"}, Environment: "prod", ReleaseTag: "-bad"}); r[0].Status != "failed" {
		t.Fatalf("expected invalid tag failure, got %+v", r)
	}
	if r, _ := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"tag-bad"}, Environment: "prod", DryRun: true}); r[0].Status != "dry_run" || !strings.Contains(r[0].Message, "v0.0.0-") {
		t.Fatalf("expected auto-generated dry-run tag, got %+v", r)
	}
	if r, _ := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"tag-bad"}, Environment: "prod", ReleaseTag: "v1.0.0-w4"}); r[0].Status != "ci_triggered" {
		t.Fatalf("expected live release-tag ci_triggered, got %+v", r)
	}
	if r, _ := eng.DeployRunWithOptions(ctx, ws.ID, "run-dep-all", DeployRunOptions{LayerIDs: []string{"tag-bad"}, Environment: "prod", ReleaseTag: "v1.0.0-w4"}); r[0].Status != "failed" {
		t.Fatalf("expected duplicate release-tag failure, got %+v", r)
	}

	// GitLab CI prod release MR creation success & failure
	rtGLProd := seedControlRun(eng, ws, "run-gl-prod", RunDone, []config.LayerConfig{
		{ID: "svc", Name: "Svc", Role: "backend", Path: svcRepo, TargetBranch: "develop", DeployMode: "gitlab-ci", DeployProfiles: []config.DeployProfile{{Environment: "prod", Mode: "gitlab-ci", TargetBranch: "main", AutoMerge: true}}},
	})
	rtGLProd.run.Layers["svc"].Status = StateDone
	rtGLProd.run.Layers["svc"].Branch = "develop"
	if r, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-gl-prod", DeployRunOptions{Environment: "prod", ReleaseTag: "v2.0.0"}); err != nil || r[0].Status != "ci_triggered" || !strings.Contains(r[0].Message, "Auto-Merge aktiv") {
		t.Fatalf("expected gitlab-ci prod MR ci_triggered, got %+v err=%v", r, err)
	}
	glFailCreate.Store(true)
	if r, err := eng.DeployRunWithOptions(ctx, ws.ID, "run-gl-prod", DeployRunOptions{Environment: "prod", ReleaseTag: "v2.0.1"}); err != nil || r[0].Status != "failed" {
		t.Fatalf("expected gitlab-ci prod MR failure, got %+v err=%v", r, err)
	}

	// 3. StartAsyncDeploy errors & normal launch (cancels prior cancelFunc cleanly)
	if err := eng.StartAsyncDeploy(ws.ID, "missing", DeployRunOptions{}); err == nil {
		t.Fatalf("expected StartAsyncDeploy missing run error")
	}
	if err := eng.StartAsyncDeploy(ws.ID, "run-dep-active", DeployRunOptions{}); err == nil {
		t.Fatalf("expected StartAsyncDeploy active layer error")
	}
	if err := eng.StartAsyncDeploy(ws.ID, "run-dep-dup", DeployRunOptions{}); err == nil {
		t.Fatalf("expected StartAsyncDeploy duplicate running error")
	}
	prevCanceled := false
	eng.mu.Lock()
	eng.deployCancels = map[string]*deployCancelEntry{"run-gl-prod": {cancel: func() { prevCanceled = true }}}
	eng.mu.Unlock()
	if err := eng.StartAsyncDeploy(ws.ID, "run-gl-prod", DeployRunOptions{Environment: "dev"}); err != nil {
		t.Fatalf("StartAsyncDeploy: %v", err)
	}
	if !prevCanceled {
		t.Fatalf("expected prior deploy cancel func to be called")
	}
	deadline := time.Now().Add(2 * time.Second)
	cleared := false
	for time.Now().Before(deadline) {
		eng.mu.RLock()
		_, still := eng.deployCancels["run-gl-prod"]
		eng.mu.RUnlock()
		if !still {
			cleared = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !cleared {
		t.Fatalf("timed out waiting for deployCancels[\"run-gl-prod\"] to clear")
	}

	// 4. autoDeployRun & helper functions
	eng.autoDeployRun(ws.ID, "run-gl-prod")
	if needPRs, needDeploy := eng.hasAutoDeployLayers(ws.ID, "missing"); needPRs || needDeploy {
		t.Fatalf("expected hasAutoDeployLayers(missing) = (false, false), got (%v, %v)", needPRs, needDeploy)
	}
	if _, ok := resolveDeployProfile(config.LayerConfig{DeployProfiles: []config.DeployProfile{{Environment: "staging", Mode: "ssh", AutoTrigger: true}}}, "", ""); !ok {
		t.Fatalf("expected AutoTrigger profile selected when requestedEnv empty")
	}
	if _, ok := resolveDeployProfile(config.LayerConfig{Role: "service"}, "staging", ""); ok {
		t.Fatalf("expected no match for unconfigured staging profile")
	}
	merged := mergeDeployResults(
		[]PipelineDeployLayerResult{{LayerID: "a", Environment: "dev", Status: "deployed"}},
		[]PipelineDeployLayerResult{
			{LayerID: "a", Environment: "dev", Status: "failed"},
			{LayerID: "a", Environment: "prod", Status: "ci_triggered"},
		},
	)
	if len(merged) != 2 || merged[0].Status != "failed" || merged[1].Environment != "prod" {
		t.Fatalf("unexpected mergeDeployResults: %+v", merged)
	}
	if got := resolveShortHeadCommit(ctx, ""); got != "" {
		t.Fatalf("expected empty commit for blank dir, got %q", got)
	}
	if got := resolveShortHeadCommit(ctx, t.TempDir()); got != "" {
		t.Fatalf("expected empty commit for non-git dir, got %q", got)
	}
	if out, err := runLocalPreDeployCommand(ctx, t.TempDir(), "echo hello-pre"); err != nil || !strings.Contains(out, "hello-pre") {
		t.Fatalf("runLocalPreDeployCommand ok = (%q, %v)", out, err)
	}
	if _, err := runLocalPreDeployCommand(ctx, t.TempDir(), "exit 7"); err == nil {
		t.Fatalf("expected runLocalPreDeployCommand failure")
	}
}
