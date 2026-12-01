package pipeline

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// HookRunner executes a layer's postHook command inside layerDir.
type HookRunner func(ctx context.Context, layerDir, command string) (string, error)

// BranchEnsurer switches/creates a feature branch if autoBranchPrefix is configured.
type BranchEnsurer func(ctx context.Context, repoPath, prefix, suffix string) (gitops.BranchResult, error)

// WorktreeEnsurer prepares an isolated git worktree for an agent session.
type WorktreeEnsurer func(ctx context.Context, repoPath, worktreeBaseDir, branchPrefix, suffix string) (gitops.WorktreeResult, error)

// PRCreator commits, pushes, and creates/reuses a GitHub Pull Request for one repo layer.
type PRCreator func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error)

type runRuntime struct {
	run          *PipelineRun
	workspace    config.Workspace
	layerConfigs map[string]config.LayerConfig
	resumeStack  []resumeFrame
	visitCount   map[string]int
	activeCount  int
	cancel       context.CancelFunc
	ctx          context.Context
	// Context injected into the next layer execution (contract diffs, upstream answers, retry logs, HITL answers)
	pendingContext map[string]layerInputContext
}

type layerInputContext struct {
	FromLayer       string
	ContractSummary string
	UpstreamRequest string
	UpstreamResult  string
	RetryErrorLog   string
	HumanAnswer     string
}

// Engine orchestrates ephemeral multi-layer agent sessions over the central EventBus
// with true parallel per-repo execution, isolated git worktrees, and human-in-the-loop resume.
type Engine struct {
	mu              sync.RWMutex
	runs            map[string]*runRuntime
	repoLocksMu     sync.Mutex
	repoLocks       map[string]*sync.Mutex
	bus             *bus.Bus
	registry        *providers.Registry
	store           *config.Store
	tracker         *telemetry.Tracker
	guardian        *telemetry.Guardian
	sshStore        *sshclient.Store
	memoryStore     *memory.Store
	hookRunner      HookRunner
	branchEnsurer   BranchEnsurer
	worktreeEnsurer WorktreeEnsurer
	prCreator       PRCreator
}

// NewEngine creates a Multi-Layer Pipeline Engine wired to existing Zenit Ops core services.
func NewEngine(
	eventBus *bus.Bus,
	registry *providers.Registry,
	store *config.Store,
	tracker *telemetry.Tracker,
	guardian *telemetry.Guardian,
) *Engine {
	return &Engine{
		runs:            make(map[string]*runRuntime),
		repoLocks:       make(map[string]*sync.Mutex),
		bus:             eventBus,
		registry:        registry,
		store:           store,
		tracker:         tracker,
		guardian:        guardian,
		hookRunner:      defaultHookRunner,
		branchEnsurer:   gitops.EnsureFeatureBranch,
		worktreeEnsurer: gitops.EnsureWorktree,
		prCreator:       gitops.CreateLinkedPR,
	}
}

// SetSSHStore attaches the SSH store so each pipeline layer receives ONLY its granted SSH groups.
func (e *Engine) SetSSHStore(s *sshclient.Store) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sshStore = s
}

// SetMemoryStore attaches the structured Long-Term Memory store for relevance-ranked prompt injection.
func (e *Engine) SetMemoryStore(m *memory.Store) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.memoryStore = m
}

// SetHookRunner overrides the shell postHook executor (primarily for unit tests).
func (e *Engine) SetHookRunner(fn HookRunner) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hookRunner = fn
}

// SetBranchEnsurer overrides the git auto-branch helper (primarily for unit tests).
func (e *Engine) SetBranchEnsurer(fn BranchEnsurer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.branchEnsurer = fn
}

// SetWorktreeEnsurer overrides the isolated git worktree helper (primarily for unit tests).
func (e *Engine) SetWorktreeEnsurer(fn WorktreeEnsurer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.worktreeEnsurer = fn
}

// SetPRCreator overrides the GitHub PR creator (primarily for unit tests).
func (e *Engine) SetPRCreator(fn PRCreator) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.prCreator = fn
}

func (e *Engine) acquireRepoLock(key string) func() {
	cleanKey := filepath.Clean(strings.TrimSpace(key))
	if cleanKey == "" || cleanKey == "." {
		return func() {}
	}
	e.repoLocksMu.Lock()
	m, ok := e.repoLocks[cleanKey]
	if !ok {
		m = &sync.Mutex{}
		e.repoLocks[cleanKey] = m
	}
	e.repoLocksMu.Unlock()

	m.Lock()
	return m.Unlock
}

// StartRun initializes and asynchronously launches a multi-layer pipeline run from startLayerID.
func (e *Engine) StartRun(ws config.Workspace, req StartRequest) (*PipelineRun, error) {
	startLayerID := strings.TrimSpace(req.StartLayer)
	ticket := strings.TrimSpace(req.Ticket)
	if ticket == "" {
		return nil, errors.New("ticket prompt is required")
	}
	if len(ws.Layers) == 0 {
		return nil, errors.New("workspace has no configured pipeline layers")
	}

	layerMap := make(map[string]config.LayerConfig, len(ws.Layers))
	order := make([]string, 0, len(ws.Layers))
	maxHops := 2
	anyLayerWorktree := false
	for _, l := range ws.Layers {
		layerMap[l.ID] = l
		order = append(order, l.ID)
		if l.UseWorktree {
			anyLayerWorktree = true
		}
	}

	if startLayerID == "" {
		startLayerID = order[0]
	}
	startCfg, ok := layerMap[startLayerID]
	if !ok {
		return nil, fmt.Errorf("start layer %q not found in workspace", startLayerID)
	}
	if startCfg.MaxHops > 0 {
		maxHops = startCfg.MaxHops
	}

	useWorktrees := anyLayerWorktree
	if req.UseWorktrees != nil {
		useWorktrees = *req.UseWorktrees
	}

	now := time.Now().UTC()
	runID := newPipelineID()
	execMap := make(map[string]*LayerExecution, len(ws.Layers))
	for _, l := range ws.Layers {
		prov := l.Provider
		if prov == "" {
			prov = ws.DefaultProvider
		}
		if prov == "" {
			prov = e.store.Snapshot().DefaultProvider
		}
		resolved := resolveLayerDir(ws.Path, l.Path)
		execMap[l.ID] = &LayerExecution{
			LayerID:   l.ID,
			LayerName: l.Name,
			Role:      l.Role,
			RepoPath:  resolved,
			WorkDir:   resolved,
			Status:    StateIdle,
			Provider:  prov,
			Model:     l.Model,
		}
	}

	run := &PipelineRun{
		ID:           runID,
		WorkspaceID:  ws.ID,
		Ticket:       ticket,
		StartLayer:   startLayerID,
		Status:       RunRunning,
		UseWorktrees: useWorktrees,
		ActiveLayers: []string{},
		HopCount:     0,
		MaxHops:      maxHops,
		AutoRetry:    req.AutoRetry,
		CreatedAt:    now,
		UpdatedAt:    now,
		LayerOrder:   order,
		Layers:       execMap,
		HumanAnswers: []HumanAnswerRecord{},
		History:      []TransitionRecord{},
	}

	ctx, cancel := context.WithCancel(context.Background())
	rt := &runRuntime{
		run:            run,
		workspace:      ws,
		layerConfigs:   layerMap,
		resumeStack:    []resumeFrame{},
		visitCount:     make(map[string]int),
		activeCount:    1,
		cancel:         cancel,
		ctx:            ctx,
		pendingContext: make(map[string]layerInputContext),
	}

	e.mu.Lock()
	e.runs[runID] = rt
	e.transitionLocked(rt, startLayerID, StateQueued, fmt.Sprintf("Pipeline %s gestartet auf Ebene %s", runID, startCfg.Name))
	snap := cloneRun(run)
	e.mu.Unlock()

	e.emitPipelineEvent(ws.ID, startLayerID, startCfg.Provider, StateQueued, fmt.Sprintf("Pipeline %s gestartet (%s): %s", runID, startCfg.Name, ticket), snap)

	go e.runLayer(rt, startLayerID)
	return snap, nil
}

// Approve releases or rejects an AWAITING_APPROVAL upstream layer request.
func (e *Engine) Approve(workspaceID, runID string, approved bool, note string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}
	if rt.run.PendingApproval == nil {
		e.mu.Unlock()
		return nil, errors.New("pipeline run is not awaiting approval")
	}

	approval := *rt.run.PendingApproval
	rt.run.PendingApproval = nil

	if !approved {
		reason := strings.TrimSpace(note)
		if reason == "" {
			reason = fmt.Sprintf("Upstream-Anforderung an %s wurde abgelehnt", approval.TargetLayer)
		}
		rt.run.Status = RunAborted
		rt.run.AbortReason = reason
		rt.run.FinishedAt = time.Now().UTC()
		e.transitionLocked(rt, approval.TargetLayer, StateAborted, reason)
		e.transitionLocked(rt, approval.FromLayer, StateAborted, reason)
		rt.cancel()
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		e.emitPipelineEvent(workspaceID, approval.TargetLayer, "pipeline", StateAborted, reason, snap)
		return snap, nil
	}

	if rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	rt.run.Status = RunRunning
	rt.activeCount++
	e.transitionLocked(rt, approval.TargetLayer, StateQueued, fmt.Sprintf("Freigabe erteilt für %s (angefordert von %s)", approval.TargetLayer, approval.FromLayer))
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, approval.TargetLayer, "pipeline", StateQueued, fmt.Sprintf("Freigabe erteilt: Starte %s auf Feature-Branch %s", approval.TargetLayer, approval.TargetBranch), snap)

	go e.runLayer(rt, approval.TargetLayer)
	return snap, nil
}

// RespondBlocked delivers a human answer to a BLOCKED agent layer and resumes it seamlessly
// without disturbing any other parallel layers in the same run.
func (e *Engine) RespondBlocked(workspaceID, runID, layerID, answer string) (*PipelineRun, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return nil, errors.New("answer is required")
	}

	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	targetID := strings.TrimSpace(layerID)
	if targetID == "" {
		targetID = rt.run.BlockedLayer
	}
	if targetID == "" {
		for _, id := range rt.run.LayerOrder {
			if rt.run.Layers[id].Status == StateBlocked {
				targetID = id
				break
			}
		}
	}
	if targetID == "" {
		e.mu.Unlock()
		return nil, errors.New("no blocked layer found")
	}

	le, exists := rt.run.Layers[targetID]
	if !exists || le.Status != StateBlocked {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q is not blocked", targetID)
	}

	question := le.LastError
	if question == "" {
		question = rt.run.BlockedReason
	}

	if rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	rt.run.HumanAnswers = append(rt.run.HumanAnswers, HumanAnswerRecord{
		Timestamp: time.Now().UTC(),
		LayerID:   targetID,
		Question:  question,
		Answer:    answer,
	})

	prevCtx := rt.pendingContext[targetID]
	prevCtx.HumanAnswer = answer
	rt.pendingContext[targetID] = prevCtx

	le.LastError = ""
	rt.run.Status = RunRunning
	rt.run.FinishedAt = time.Time{}
	if rt.run.BlockedLayer == targetID {
		rt.run.BlockedLayer = ""
		rt.run.BlockedReason = ""
	}
	rt.activeCount++
	prov := le.Provider
	layerName := le.LayerName

	e.transitionLocked(rt, targetID, StateQueued, fmt.Sprintf("Nutzer-Antwort erhalten — setze %s fort", layerName))
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.bus.Publish(bus.Event{
		WorkspaceID: workspaceID,
		Provider:    prov,
		AgentName:   "user",
		Type:        bus.EventChat,
		Message:     fmt.Sprintf("[Antwort an %s] %s", layerName, answer),
		Data:        map[string]any{"pipelineRun": snap, "layerId": targetID, "state": StateQueued},
	})

	go e.runLayer(rt, targetID)
	return snap, nil
}

// Retry re-runs a failed layer (e.g. FAILED_HOOK) with its last error/hook log injected into a fresh session.
func (e *Engine) Retry(workspaceID, runID, layerID string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	targetID := strings.TrimSpace(layerID)
	if targetID == "" {
		for _, id := range rt.run.LayerOrder {
			st := rt.run.Layers[id].Status
			if st == StateFailedHook || st == StateFailed || st == StateBlocked {
				targetID = id
				break
			}
		}
	}
	if targetID == "" {
		e.mu.Unlock()
		return nil, errors.New("no failed or blocked layer found to retry")
	}

	le, exists := rt.run.Layers[targetID]
	if !exists {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q not found in run", targetID)
	}

	errLog := le.HookOutput
	if errLog == "" {
		errLog = le.LastError
	}
	if errLog == "" {
		errLog = rt.run.BlockedReason
	}

	if rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	le.RetryCount++
	le.LastError = ""
	le.HookStatus = ""
	rt.run.Status = RunRunning
	rt.run.BlockedLayer = ""
	rt.run.BlockedReason = ""
	rt.run.FinishedAt = time.Time{}
	rt.activeCount++

	prevCtx := rt.pendingContext[targetID]
	prevCtx.RetryErrorLog = errLog
	rt.pendingContext[targetID] = prevCtx

	prov := le.Provider
	layerName := le.LayerName
	retryCnt := le.RetryCount

	e.transitionLocked(rt, targetID, StateQueued, fmt.Sprintf("Retry #%d für Ebene %s mit Fehler-Log gestartet", retryCnt, layerName))
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, targetID, prov, StateQueued, fmt.Sprintf("Retry #%d für %s mit Fehler-Log", retryCnt, layerName), snap)

	go e.runLayer(rt, targetID)
	return snap, nil
}

// Abort immediately cancels the pipeline run and any active agent/hook processes.
func (e *Engine) Abort(workspaceID, runID string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}
	rt.cancel()
	now := time.Now().UTC()
	rt.run.Status = RunAborted
	rt.run.AbortReason = "Pipeline durch Nutzer abgebrochen"
	rt.run.PendingApproval = nil
	rt.run.FinishedAt = now
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le.Status == StateRunning || le.Status == StateQueued || le.Status == StateHookRunning || le.Status == StateWaitingUpstream || le.Status == StateAwaitingApproval {
			e.transitionLocked(rt, id, StateAborted, "Abgebrochen durch Nutzer")
		}
	}
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, "", "pipeline", StateAborted, fmt.Sprintf("Pipeline %s wurde abgebrochen.", runID), snap)
	return snap, nil
}

// ListRuns returns all pipeline runs for a workspace (newest first).
func (e *Engine) ListRuns(workspaceID string) []*PipelineRun {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []*PipelineRun
	for _, rt := range e.runs {
		if rt.run.WorkspaceID == workspaceID {
			out = append(out, cloneRun(rt.run))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if out == nil {
		return []*PipelineRun{}
	}
	return out
}

// GetRun returns a thread-safe snapshot of a single pipeline run.
func (e *Engine) GetRun(runID string) (*PipelineRun, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	rt, ok := e.runs[runID]
	if !ok {
		return nil, false
	}
	return cloneRun(rt.run), true
}

func (e *Engine) onWorkerExit(rt *runRuntime, layerID string) {
	e.mu.Lock()
	if rt.activeCount > 0 {
		rt.activeCount--
	}
	refreshActiveLayersLocked(rt)

	var emitFinal bool
	var finalStatus RunStatus
	var finalState LayerState
	var finalMsg string
	var wsID string
	var snap *PipelineRun

	if rt.activeCount == 0 && rt.run.Status == RunRunning {
		hasPendingApproval := rt.run.PendingApproval != nil
		hasBlocked := false
		hasFailed := false
		hasInFlight := false
		for _, id := range rt.run.LayerOrder {
			st := rt.run.Layers[id].Status
			switch st {
			case StateAwaitingApproval:
				hasPendingApproval = true
			case StateBlocked:
				hasBlocked = true
			case StateFailed, StateFailedHook:
				hasFailed = true
			case StateQueued, StateRunning, StateHookRunning, StateWaitingUpstream:
				hasInFlight = true
			}
		}

		switch {
		case hasPendingApproval:
			rt.run.Status = RunAwaitingApproval
		case hasBlocked:
			rt.run.Status = RunBlocked
		case hasFailed:
			rt.run.Status = RunFailed
			rt.run.FinishedAt = time.Now().UTC()
		case !hasInFlight:
			rt.run.Status = RunDone
			rt.run.FinishedAt = time.Now().UTC()
			e.persistRunLocked(rt)
			emitFinal = true
			finalStatus = RunDone
			finalState = StateDone
			finalMsg = fmt.Sprintf("Pipeline %s erfolgreich abgeschlossen.", rt.run.ID)
			wsID = rt.workspace.ID
			snap = cloneRun(rt.run)
		}
	}
	e.mu.Unlock()

	if emitFinal && finalStatus == RunDone {
		e.emitPipelineEvent(wsID, layerID, "pipeline", finalState, finalMsg, snap)
	}
}

func (e *Engine) runLayer(rt *runRuntime, layerID string) {
	defer e.onWorkerExit(rt, layerID)

	e.mu.Lock()
	if rt.ctx.Err() != nil || rt.run.Status == RunAborted {
		e.mu.Unlock()
		return
	}
	layerCfg, ok := rt.layerConfigs[layerID]
	if !ok {
		e.mu.Unlock()
		return
	}
	le := rt.run.Layers[layerID]
	providerID := le.Provider
	resolvedModel, resolvedEffort, routingReason := ResolveExecutionModel(layerCfg, providerID, le.RetryCount)
	le.Model = resolvedModel
	le.Effort = resolvedEffort
	le.RoutingReason = routingReason
	repoDir := resolveLayerDir(rt.workspace.Path, layerCfg.Path)
	inputCtx := rt.pendingContext[layerID]
	delete(rt.pendingContext, layerID)
	runCtx := rt.ctx
	wsID := rt.workspace.ID
	runID := rt.run.ID
	ticket := rt.run.Ticket
	autoRetry := rt.run.AutoRetry
	wantWorktree := rt.run.UseWorktrees || layerCfg.UseWorktree

	le.StartedAt = time.Now().UTC()
	le.FinishedAt = time.Time{}
	le.LastError = ""
	le.HookStatus = ""
	le.HookOutput = ""
	rt.visitCount[layerID]++
	startLabel := providerID
	if resolvedModel != "" {
		startLabel = providerID + "/" + resolvedModel
		if resolvedEffort != "" {
			startLabel += "·" + resolvedEffort
		}
	}
	e.transitionLocked(rt, layerID, StateRunning, fmt.Sprintf("Starte ephemere Session für %s (%s)", layerCfg.Name, startLabel))
	refreshActiveLayersLocked(rt)
	snapStart := cloneRun(rt.run)
	branchFn := e.branchEnsurer
	worktreeFn := e.worktreeEnsurer
	hookFn := e.hookRunner
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, layerID, providerID, StateRunning, fmt.Sprintf("Ephemere Session für %s gestartet", layerCfg.Name), snapStart)

	// 1. Budget guardian check
	if allowed, budgetSt := e.guardian.AllowRun(providerID); !allowed {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, budgetSt.Reason)
		return
	}

	// 2. Prepare isolated git worktree OR auto-branch guard (protects main & user's editor)
	execDir := repoDir
	if wantWorktree && worktreeFn != nil {
		// Serialize only the git worktree metadata mutation on repoDir
		unlockMeta := e.acquireRepoLock("wt-meta:" + repoDir)
		wtBase := filepath.Join(e.store.DataDir(), "worktrees", runID)
		wtRes, wtErr := worktreeFn(runCtx, repoDir, wtBase, layerCfg.AutoBranchPrefix, runID+"-"+layerID)
		unlockMeta()

		if wtErr == nil && wtRes.WorkDir != "" {
			execDir = wtRes.WorkDir
			e.mu.Lock()
			le.WorkDir = wtRes.WorkDir
			le.WorktreeRoot = wtRes.WorktreeRoot
			le.UsingWorktree = true
			le.Branch = wtRes.Branch
			le.BaseBranch = wtRes.BaseBranch
			le.DirtyWarning = false
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   layerID,
				State:     StateRunning,
				Message:   wtRes.Message,
			})
			e.mu.Unlock()
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				Type:        bus.EventTask,
				Message:     wtRes.Message,
			})
		} else if wtErr != nil {
			// Graceful fallback to repoDir (e.g. non-git directory)
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Worktree-Fallback auf %s (%v)", repoDir, wtErr),
			})
		}
	}

	// Per-directory execution lock: different repos or distinct worktrees run 100% in parallel!
	unlockExec := e.acquireRepoLock("exec:" + execDir)
	defer unlockExec()

	if !le.UsingWorktree && layerCfg.AutoBranchPrefix != "" && branchFn != nil {
		brRes, brErr := branchFn(runCtx, execDir, layerCfg.AutoBranchPrefix, runID+"-"+layerID)
		e.mu.Lock()
		le.Branch = brRes.Branch
		le.DirtyWarning = brRes.DirtyWarning
		if brRes.DirtyWarning {
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   layerID,
				State:     StateRunning,
				Message:   brRes.Message,
			})
		}
		e.mu.Unlock()
		if brErr != nil {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Git Auto-Branch Warnung (%s): %v", layerCfg.Name, brErr),
			})
		} else if brRes.Message != "" {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				Type:        bus.EventTask,
				Message:     brRes.Message,
			})
		}
	}

	// 3. Remove any stale state/done_<layer>.md before starting fresh ephemeral session
	if execDir != "" {
		_ = os.Remove(DoneFilePath(execDir, layerID))
	}

	// 4. Resolve provider
	prov, ok := e.registry.Get(providerID)
	if !ok {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Provider %q nicht registriert", providerID))
		return
	}

	pol, polErr := e.store.GetPolicy(wsID)
	if polErr != nil {
		pol = config.DefaultPolicy()
	}
	e.mu.RLock()
	sshStore := e.sshStore
	memStore := e.memoryStore
	e.mu.RUnlock()
	memBlock := ""
	if memStore != nil {
		memBlock = memStore.RenderRelevantPromptBlock(wsID, ticket, 3000)
	}
	if memBlock == "" {
		memBlock = config.RenderMemoryPromptBlock(rt.workspace.Path)
	}
	sshBlock := ""
	if sshStore != nil {
		groups := layerCfg.SSHGroups
		if len(groups) == 0 && len(rt.workspace.Layers) <= 1 {
			groups = rt.workspace.SSHGroups
		}
		if len(groups) > 0 {
			sshBlock = sshStore.RenderAgentSSHContext(groups, wsID, layerID)
		}
	}
	prompt := buildEphemeralPrompt(layerCfg, ticket, pol, memBlock, sshBlock, inputCtx)
	if graphBlock := codegraph.RenderPromptGraphBlock(execDir, ticket, 1800); graphBlock != "" {
		prompt = graphBlock + "\n" + prompt
	}
	var outputBuf strings.Builder
	recordedExactUsage := false
	usageMeta := telemetry.UsageMeta{
		Model:       resolvedModel,
		Purpose:     "pipeline",
		AgentName:   "pipeline:" + layerID,
		LayerID:     layerID,
		TaskSummary: ticket,
		JobID:       runID,
	}

	err := prov.Run(runCtx, providers.RunRequest{
		WorkspaceID:   wsID,
		WorkspacePath: execDir,
		Prompt:        prompt,
		AgentName:     "pipeline:" + layerID,
		Mode:          "pipeline",
		Model:         resolvedModel,
		Effort:        resolvedEffort,
	}, func(line providers.ParsedLine) {
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')

		if line.Usage != nil {
			e.tracker.RecordFromHintWithMeta(wsID, providerID, line.Usage, usageMeta)
			recordedExactUsage = true
		} else if parsedRec, ok := telemetry.ParseUsageLine(wsID, providerID, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			e.tracker.Record(*parsedRec)
			recordedExactUsage = true
		}

		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    providerID,
			AgentName:   "pipeline:" + layerID,
			Type:        line.EventType,
			Message:     line.Message,
			Data:        map[string]any{"pipelineRunId": runID, "layerId": layerID},
		})
	})

	if !recordedExactUsage && (len(prompt) > 0 || outputBuf.Len() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(wsID, providerID, prompt, outputBuf.String(), usageMeta)
		e.tracker.Record(fallback)
	}

	if errors.Is(err, context.Canceled) || runCtx.Err() != nil {
		e.mu.Lock()
		if rt.run.Status != RunAborted {
			rt.run.Status = RunAborted
			rt.run.FinishedAt = time.Now().UTC()
		}
		le.FinishedAt = time.Now().UTC()
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
		e.transitionLocked(rt, layerID, StateAborted, "Session abgebrochen")
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, layerID, providerID, StateAborted, "Session abgebrochen", snap)
		return
	}

	if err != nil {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Agent-Session fehlgeschlagen: %v", err))
		return
	}

	// 5. Parse structured outcome (state/done_<layer>.md or stdout)
	outcome := ParseOutcome(execDir, layerID, outputBuf.String())

	switch outcome.Status {
	case OutcomeBlocked:
		reason := outcome.Reason
		if reason == "" {
			reason = outcome.Summary
		}
		if reason == "" {
			reason = "Agent meldet STATUS: BLOCKED ohne weitere Begründung."
		}
		e.mu.Lock()
		le.FinishedAt = time.Now().UTC()
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
		le.LastError = reason
		rt.run.Status = RunBlocked
		rt.run.BlockedLayer = layerID
		rt.run.BlockedReason = reason
		e.transitionLocked(rt, layerID, StateBlocked, reason)
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		// Master reports bundled question into WebUI chat (SPOC)
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    providerID,
			AgentName:   "master",
			Type:        bus.EventChat,
			Message:     fmt.Sprintf("[Pipeline %s · %s BLOCKED] %s", runID, layerCfg.Name, reason),
			Data:        map[string]any{"pipelineRun": snap, "layerId": layerID, "state": StateBlocked},
		})
		return

	case OutcomeNeedsUpstream:
		e.handleNeedsUpstream(rt, layerCfg, execDir, outcome)
		return

	default: // OutcomeDone
		e.handleDone(rt, layerCfg, execDir, outcome, hookFn, autoRetry)
	}
}

func (e *Engine) handleNeedsUpstream(rt *runRuntime, callerCfg config.LayerConfig, callerExecDir string, outcome SessionOutcome) {
	targetID := strings.TrimSpace(outcome.TargetLayer)
	reqText := strings.TrimSpace(outcome.Request)
	if reqText == "" {
		reqText = outcome.Summary
	}

	e.mu.Lock()
	le := rt.run.Layers[callerCfg.ID]
	le.FinishedAt = time.Now().UTC()
	le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	wsID := rt.workspace.ID
	prov := le.Provider

	// Validate target layer exists & is permitted by canRequest
	targetCfg, exists := rt.layerConfigs[targetID]
	if !exists || !containsStr(callerCfg.CanRequest, targetID) {
		msg := fmt.Sprintf("Upstream-Anforderung von %s an %q nicht erlaubt (canRequest: %v)", callerCfg.ID, targetID, callerCfg.CanRequest)
		le.LastError = msg
		rt.run.Status = RunFailed
		rt.run.FinishedAt = time.Now().UTC()
		e.transitionLocked(rt, callerCfg.ID, StateFailed, msg)
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, callerCfg.ID, prov, StateFailed, msg, snap)
		return
	}

	// Hard cycle protection: check hopCount < effective maxHops
	limit := rt.run.MaxHops
	if callerCfg.MaxHops > 0 && callerCfg.MaxHops < limit {
		limit = callerCfg.MaxHops
	}
	if limit <= 0 {
		limit = 2
	}
	if rt.run.HopCount >= limit {
		msg := fmt.Sprintf("Zyklusschutz ausgelöst: maxHops (%d/%d) bei Anforderung %s -> %s überschritten — Pipeline abgebrochen.", rt.run.HopCount, limit, callerCfg.ID, targetID)
		le.LastError = msg
		rt.run.Status = RunAborted
		rt.run.AbortReason = msg
		rt.run.FinishedAt = time.Now().UTC()
		e.transitionLocked(rt, callerCfg.ID, StateFailed, msg)
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, callerCfg.ID, prov, StateAborted, msg, snap)
		return
	}

	rt.run.HopCount++
	rt.resumeStack = append(rt.resumeStack, resumeFrame{
		CallerLayerID: callerCfg.ID,
		TargetLayerID: targetID,
		Request:       reqText,
	})
	rt.pendingContext[targetID] = layerInputContext{
		FromLayer:       callerCfg.ID,
		UpstreamRequest: reqText,
		ContractSummary: readContractExcerpt(callerExecDir, callerCfg.ContractFile),
	}

	targetExec := rt.run.Layers[targetID]
	targetExec.UpstreamRequest = reqText
	targetProv := targetExec.Provider

	e.transitionLocked(rt, callerCfg.ID, StateWaitingUpstream, fmt.Sprintf("Wartet auf Upstream %s: %s", targetCfg.Name, reqText))

	if targetCfg.RequireApproval {
		plannedBranch := ""
		if targetCfg.AutoBranchPrefix != "" {
			plannedBranch = targetCfg.AutoBranchPrefix + sanitizeFileToken(rt.run.ID+"-"+targetID)
		}
		rt.run.Status = RunAwaitingApproval
		rt.run.PendingApproval = &ApprovalRequest{
			ID:           newPipelineID(),
			FromLayer:    callerCfg.ID,
			TargetLayer:  targetID,
			Request:      reqText,
			TargetBranch: plannedBranch,
			CreatedAt:    time.Now().UTC(),
		}
		e.transitionLocked(rt, targetID, StateAwaitingApproval, fmt.Sprintf("Wartet auf Freigabe für Upstream-Anforderung von %s: %s", callerCfg.Name, reqText))
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		e.emitPipelineEvent(wsID, targetID, targetProv, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", targetCfg.Name, callerCfg.Name, targetCfg.Name, reqText), snap)
		return
	}

	rt.activeCount++
	e.transitionLocked(rt, targetID, StateQueued, fmt.Sprintf("Upstream %s direkt gestartet (Hop %d/%d)", targetCfg.Name, rt.run.HopCount, rt.run.MaxHops))
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, targetID, targetProv, StateQueued, fmt.Sprintf("Starte Upstream %s (Hop %d/%d)", targetCfg.Name, snap.HopCount, snap.MaxHops), snap)
	go e.runLayer(rt, targetID)
}

func (e *Engine) handleDone(
	rt *runRuntime,
	layerCfg config.LayerConfig,
	execDir string,
	outcome SessionOutcome,
	hookFn HookRunner,
	autoRetry bool,
) {
	e.mu.Lock()
	le := rt.run.Layers[layerCfg.ID]
	le.Summary = outcome.Summary
	wsID := rt.workspace.ID
	runCtx := rt.ctx
	prov := le.Provider
	e.mu.Unlock()

	// Run postHook if configured (enforcing workspace blockedCommands policy first)
	if strings.TrimSpace(layerCfg.PostHook) != "" && hookFn != nil {
		pol, polErr := e.store.GetPolicy(wsID)
		if polErr != nil {
			pol = config.DefaultPolicy()
		}
		if blockErr := config.CheckCommandAllowed(pol, layerCfg.PostHook); blockErr != nil {
			e.failLayer(rt, layerCfg.ID, StateFailedHook, RunFailed, blockErr.Error())
			return
		}
		e.mu.Lock()
		le.HookStatus = "RUNNING"
		e.transitionLocked(rt, layerCfg.ID, StateHookRunning, fmt.Sprintf("Führe postHook aus: %s", layerCfg.PostHook))
		snapHook := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateHookRunning, fmt.Sprintf("postHook gestartet: %s", layerCfg.PostHook), snapHook)

		hookOut, hookErr := hookFn(runCtx, execDir, layerCfg.PostHook)
		if errors.Is(hookErr, context.Canceled) || runCtx.Err() != nil {
			e.failLayer(rt, layerCfg.ID, StateAborted, RunAborted, "postHook abgebrochen")
			return
		}
		if hookErr != nil {
			fullErr := strings.TrimSpace(hookOut)
			if fullErr == "" {
				fullErr = hookErr.Error()
			}
			failMsg := fmt.Sprintf("postHook fehlgeschlagen (%s): %v", layerCfg.PostHook, hookErr)
			e.mu.Lock()
			le.HookStatus = "FAILED"
			le.HookOutput = fullErr
			le.LastError = failMsg
			le.FinishedAt = time.Now().UTC()
			le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()

			// Optional max 1 auto-retry on hook failure
			if autoRetry && le.RetryCount == 0 {
				le.RetryCount++
				rt.activeCount++
				rt.pendingContext[layerCfg.ID] = layerInputContext{
					RetryErrorLog: fullErr,
				}
				e.transitionLocked(rt, layerCfg.ID, StateQueued, "postHook fehlgeschlagen — automatischer Retry (1/1) mit Fehler-Log")
				snapRetry := cloneRun(rt.run)
				e.mu.Unlock()
				e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateQueued, "Auto-Retry (1/1) nach postHook-Fehler", snapRetry)
				go e.runLayer(rt, layerCfg.ID)
				return
			}

			rt.run.Status = RunFailed
			rt.run.FinishedAt = time.Now().UTC()
			e.transitionLocked(rt, layerCfg.ID, StateFailedHook, failMsg)
			refreshActiveLayersLocked(rt)
			snapFail := cloneRun(rt.run)
			e.mu.Unlock()

			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateFailedHook, failMsg, snapFail)
			return
		}

		e.mu.Lock()
		le.HookStatus = "PASSED"
		le.HookOutput = truncateText(hookOut, 2000)
		e.mu.Unlock()
	}

	// Extract real git API/Contract diff from this repository (never passing foreign internal source code)
	diffRes := gitops.ContractDiff(runCtx, execDir, layerCfg.ContractFile, layerCfg.WatchPatterns)
	contractChanged := diffRes.HasContractChange || strings.TrimSpace(outcome.ContractDiff) != ""
	contractExcerpt := strings.TrimSpace(outcome.ContractDiff)
	if diffRes.DiffExcerpt != "" {
		if contractExcerpt != "" {
			contractExcerpt += "\n\n"
		}
		contractExcerpt += fmt.Sprintf("Geänderte API-/Contract-Dateien (%s):\n%s", strings.Join(diffRes.ChangedFiles, ", "), diffRes.DiffExcerpt)
	}
	if contractExcerpt == "" {
		contractExcerpt = readContractExcerpt(execDir, layerCfg.ContractFile)
	}

	// Mark current layer DONE and decide next step: resume waiting caller OR parallel fan-out triggers
	e.mu.Lock()
	le.FinishedAt = time.Now().UTC()
	le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	le.ContractChanged = contractChanged
	le.ChangedAPIFiles = append([]string(nil), diffRes.ChangedFiles...)
	le.ContractSnippet = contractExcerpt
	doneMsg := fmt.Sprintf("Ebene %s abgeschlossen", layerCfg.Name)
	if len(diffRes.ChangedFiles) > 0 {
		doneMsg = fmt.Sprintf("Ebene %s abgeschlossen — API-/Contract-Änderung erkannt (%s)", layerCfg.Name, strings.Join(diffRes.ChangedFiles, ", "))
	}
	e.transitionLocked(rt, layerCfg.ID, StateDone, doneMsg)

	// Case A: Was this layer fulfilling a NEEDS_UPSTREAM request? Resume caller!
	for idx := len(rt.resumeStack) - 1; idx >= 0; idx-- {
		if rt.resumeStack[idx].TargetLayerID == layerCfg.ID {
			frame := rt.resumeStack[idx]
			rt.resumeStack = append(rt.resumeStack[:idx], rt.resumeStack[idx+1:]...)

			rt.pendingContext[frame.CallerLayerID] = layerInputContext{
				FromLayer:       layerCfg.ID,
				UpstreamResult:  fmt.Sprintf("Upstream %s hat deine Anforderung (%s) erfolgreich abgeschlossen. Zusammenfassung: %s", layerCfg.Name, frame.Request, outcome.Summary),
				ContractSummary: contractExcerpt,
			}
			rt.activeCount++
			e.transitionLocked(rt, frame.CallerLayerID, StateQueued, fmt.Sprintf("Wecke pausierte Ebene %s nach Abschluss von %s", frame.CallerLayerID, layerCfg.Name))
			refreshActiveLayersLocked(rt)
			snap := cloneRun(rt.run)
			e.mu.Unlock()

			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s abgeschlossen — starte frische Session für %s", layerCfg.Name, frame.CallerLayerID), snap)
			go e.runLayer(rt, frame.CallerLayerID)
			return
		}
	}

	// Case B: Optional smart skip when TriggerOnlyOnContractChange is active and no API/contract files changed
	if layerCfg.TriggerOnlyOnContractChange && !contractChanged && len(layerCfg.Triggers) > 0 {
		for _, trigID := range layerCfg.Triggers {
			if _, exists := rt.layerConfigs[trigID]; exists {
				e.transitionLocked(rt, trigID, StateSkipped, fmt.Sprintf("Übersprungen: Keine API-/Contract-Änderung in %s erkannt", layerCfg.Name))
			}
		}
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("Keine API-/Contract-Änderung in %s — nachgelagerte Ebenen übersprungen.", layerCfg.Name), snap)
		return
	}

	// Case C: Parallel fan-out to ALL configured downstream triggers (scales to N workers/daemons/frontends!)
	var nextTriggers []string
	for _, trigID := range layerCfg.Triggers {
		if _, exists := rt.layerConfigs[trigID]; !exists {
			continue
		}
		if rt.visitCount[trigID] > 0 {
			if rt.run.HopCount >= rt.run.MaxHops {
				msg := fmt.Sprintf("Zyklusschutz ausgelöst: Trigger-Schleife %s -> %s überschreitet maxHops (%d)", layerCfg.ID, trigID, rt.run.MaxHops)
				rt.run.Status = RunAborted
				rt.run.AbortReason = msg
				rt.run.FinishedAt = time.Now().UTC()
				e.transitionLocked(rt, trigID, StateAborted, msg)
				refreshActiveLayersLocked(rt)
				snap := cloneRun(rt.run)
				e.mu.Unlock()
				e.emitPipelineEvent(wsID, trigID, prov, StateAborted, msg, snap)
				return
			}
			rt.run.HopCount++
		}
		rt.pendingContext[trigID] = layerInputContext{
			FromLayer:       layerCfg.ID,
			ContractSummary: contractExcerpt,
			UpstreamResult:  outcome.Summary,
		}
		rt.activeCount++
		e.transitionLocked(rt, trigID, StateQueued, fmt.Sprintf("Parallel getriggert von %s", layerCfg.Name))
		nextTriggers = append(nextTriggers, trigID)
	}

	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	if len(nextTriggers) == 0 {
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, doneMsg, snap)
		return
	}

	if len(nextTriggers) > 1 {
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s abgeschlossen — starte %d Ebenen parallel: %s", layerCfg.Name, len(nextTriggers), strings.Join(nextTriggers, ", ")), snap)
	} else {
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s abgeschlossen — triggere %s", layerCfg.Name, nextTriggers[0]), snap)
	}

	for _, trigID := range nextTriggers {
		go e.runLayer(rt, trigID)
	}
}

func (e *Engine) failLayer(rt *runRuntime, layerID string, lState LayerState, rStatus RunStatus, reason string) {
	e.mu.Lock()
	le := rt.run.Layers[layerID]
	le.FinishedAt = time.Now().UTC()
	if !le.StartedAt.IsZero() {
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	}
	le.LastError = reason
	rt.run.Status = rStatus
	if rStatus == RunBlocked {
		rt.run.BlockedLayer = layerID
		rt.run.BlockedReason = reason
	} else {
		rt.run.FinishedAt = time.Now().UTC()
	}
	e.transitionLocked(rt, layerID, lState, reason)
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	wsID := rt.workspace.ID
	prov := le.Provider
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, layerID, prov, lState, reason, snap)
}

func (e *Engine) transitionLocked(rt *runRuntime, layerID string, state LayerState, msg string) {
	now := time.Now().UTC()
	if le, ok := rt.run.Layers[layerID]; ok {
		le.Status = state
	}
	rt.run.UpdatedAt = now
	rt.run.History = append(rt.run.History, TransitionRecord{
		Timestamp: now,
		LayerID:   layerID,
		State:     state,
		Message:   msg,
	})
	e.persistRunLocked(rt)
}

func refreshActiveLayersLocked(rt *runRuntime) {
	active := make([]string, 0)
	for _, id := range rt.run.LayerOrder {
		st := rt.run.Layers[id].Status
		if st == StateRunning || st == StateHookRunning || st == StateQueued {
			active = append(active, id)
		}
	}
	rt.run.ActiveLayers = active
}

func (e *Engine) emitPipelineEvent(wsID, layerID, provider string, state LayerState, msg string, snap *PipelineRun) {
	evType := bus.EventTask
	switch state {
	case StateFailed, StateFailedHook, StateAborted:
		evType = bus.EventError
	case StateDone, StateAwaitingApproval, StateWaitingUpstream:
		evType = bus.EventHandoff
	}
	agent := "pipeline"
	if layerID != "" {
		agent = "pipeline:" + layerID
	}
	e.bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    provider,
		AgentName:   agent,
		Type:        evType,
		Message:     msg,
		Data: map[string]any{
			"pipelineRun": snap,
			"layerId":     layerID,
			"state":       state,
		},
	})
}

func buildEphemeralPrompt(layer config.LayerConfig, ticket string, policy config.PolicyConfig, memoryBlock, sshBlock string, ctx layerInputContext) string {
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Multi-Layer Ephemeral Session]\n")
	sb.WriteString(config.RenderPolicyPromptBlock(policy))
	sb.WriteString("\n")
	if strings.TrimSpace(memoryBlock) != "" {
		sb.WriteString(memoryBlock)
		sb.WriteString("\n")
	}
	if strings.TrimSpace(sshBlock) != "" {
		sb.WriteString(sshBlock)
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "## Ebene: %s (%s)", layer.Name, layer.ID)
	if layer.Role != "" {
		fmt.Fprintf(&sb, " [Rolle: %s]", layer.Role)
	}
	sb.WriteString("\n")
	if strings.TrimSpace(layer.RolePrompt) != "" {
		fmt.Fprintf(&sb, "## Rollen-Anweisungen für diesen Agenten\n%s\n\n", strings.TrimSpace(layer.RolePrompt))
	}
	fmt.Fprintf(&sb, "## Ticket\n%s\n\n", ticket)

	if ctx.UpstreamRequest != "" {
		fmt.Fprintf(&sb, "## Konkrete Upstream-Anforderung (von %s)\n%s\n\n", ctx.FromLayer, ctx.UpstreamRequest)
	}
	if ctx.UpstreamResult != "" {
		fmt.Fprintf(&sb, "## Ergebnis der vorherigen Ebene (%s)\n%s\n\n", ctx.FromLayer, ctx.UpstreamResult)
	}
	if ctx.ContractSummary != "" {
		fmt.Fprintf(&sb, "## Contract-Auszug (kompakt, kein fremder Quellcode)\n%s\n\n", ctx.ContractSummary)
	}
	if ctx.HumanAnswer != "" {
		fmt.Fprintf(&sb, "## Antwort des Nutzers auf deine Rückfrage\n%s\n\n", ctx.HumanAnswer)
	}
	if ctx.RetryErrorLog != "" {
		fmt.Fprintf(&sb, "## Fehler-Log aus vorherigem postHook (bitte gezielt beheben)\n```\n%s\n```\n\n", truncateText(ctx.RetryErrorLog, 3000))
	}
	if len(layer.CanRequest) > 0 {
		fmt.Fprintf(&sb, "Erlaubte Upstream-Anforderungen (canRequest): %s\n\n", strings.Join(layer.CanRequest, ", "))
	}

	fmt.Fprintf(&sb, "## Strukturierter Abschluss (Pflicht)\n")
	fmt.Fprintf(&sb, "Schreibe am Ende deiner Arbeit `%s` (oder gib am Ende exakt einen der folgenden Blöcke aus):\n", filepath.ToSlash(filepath.Join("state", "done_"+sanitizeFileToken(layer.ID)+".md")))
	sb.WriteString("- Erfolg:\n  STATUS: DONE\n  SUMMARY: <kurze Diff-Zusammenfassung>\n")
	sb.WriteString("- Upstream benötigt:\n  STATUS: NEEDS_UPSTREAM\n  TARGET_LAYER: <erlaubte Layer-ID>\n  REQUEST: <konkrete Anforderung>\n")
	sb.WriteString("- Blockiert:\n  STATUS: BLOCKED\n  REASON: <klare Rückfrage an den Nutzer>\n")
	return sb.String()
}

func resolveLayerDir(workspacePath, layerPath string) string {
	p := strings.TrimSpace(layerPath)
	if p == "" {
		return workspacePath
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(workspacePath, p)
}

func readContractExcerpt(layerDir, contractFile string) string {
	cf := strings.TrimSpace(contractFile)
	if cf == "" || config.IsProtectedClaudePath(cf) {
		return ""
	}
	full := cf
	if !filepath.IsAbs(full) {
		full = filepath.Join(layerDir, cf)
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	return truncateText(strings.TrimSpace(string(raw)), 2500)
}

func defaultHookRunner(ctx context.Context, layerDir, command string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	if layerDir != "" {
		cmd.Dir = layerDir
	}
	cmd.Stdin = strings.NewReader("")
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func cloneRun(src *PipelineRun) *PipelineRun {
	cp := *src
	cp.LayerOrder = append([]string(nil), src.LayerOrder...)
	cp.ActiveLayers = append([]string(nil), src.ActiveLayers...)
	cp.Layers = make(map[string]*LayerExecution, len(src.Layers))
	for k, v := range src.Layers {
		lcp := *v
		if v.ChangedAPIFiles != nil {
			lcp.ChangedAPIFiles = append([]string(nil), v.ChangedAPIFiles...)
		}
		cp.Layers[k] = &lcp
	}
	if src.PendingApproval != nil {
		ap := *src.PendingApproval
		cp.PendingApproval = &ap
	}
	cp.HumanAnswers = append([]HumanAnswerRecord(nil), src.HumanAnswers...)
	cp.History = append([]TransitionRecord(nil), src.History...)
	return &cp
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n... [gekürzt]"
}

func newPipelineID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "pipe-" + hex.EncodeToString(b[:])
}
