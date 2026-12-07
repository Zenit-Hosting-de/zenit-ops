package pipeline

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/procgroup"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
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

// PRBacklinker posts a non-fatal cross-repo back-link comment on an already-created PR/MR.
type PRBacklinker func(ctx context.Context, workDir, prURL, commentBody string) error

type layerRetryOverride struct {
	Provider string
	Model    string
	Effort   string
}

type runRuntime struct {
	run          *PipelineRun
	workspace    config.Workspace
	layerConfigs map[string]config.LayerConfig
	resumeStack  []resumeFrame
	visitCount   map[string]int
	activeCount  int
	runCostUSD   float64
	cancel       context.CancelFunc
	ctx          context.Context
	// Context injected into the next layer execution (contract diffs, upstream answers, retry logs, HITL answers)
	pendingContext       map[string]layerInputContext
	pendingInputs        map[string][]UpstreamArtifact
	pendingUpstreamQueue map[string][]queuedUpstreamRequest
	expectedParents      map[string][]string
	completedParents     map[string]map[string]bool
	outputTail           map[string][]string
	hubParseWarning      string
	layerOverrides       map[string]layerRetryOverride
	// Auto-heal attempts per layer; kept apart from RetryCount so a transient retry does not escalate the model.
	transientHeals map[string]int
	// sha256 of the diffs the verifier last judged (see runVerifierAndSynthesize).
	lastVerifiedDiffHash string
}

const maxInMemoryRuns = 200

type layerInputContext = LayerInputContext

// Engine orchestrates ephemeral multi-layer agent sessions over the central EventBus
// with true parallel per-repo execution, isolated git worktrees, and human-in-the-loop resume.
type Engine struct {
	mu               sync.RWMutex
	runs             map[string]*runRuntime
	deployCancels    map[string]context.CancelFunc
	repoLocksMu      sync.Mutex
	repoLocks        map[string]*sync.Mutex
	bus              *bus.Bus
	registry         *providers.Registry
	store            *config.Store
	tracker          *telemetry.Tracker
	guardian         *telemetry.Guardian
	sshStore         *sshclient.Store
	memoryStore      *memory.Store
	hookRunner       HookRunner
	customHookRunner bool
	branchEnsurer    BranchEnsurer
	worktreeEnsurer  WorktreeEnsurer
	prCreator        PRCreator
	customPRCreator  bool
	forgeSvc         *gitforge.Service
	prBacklinker     PRBacklinker
	onRunLifecycle   func(run *PipelineRun)
	persist          runsPersister
}

// NewEngine creates a Multi-Layer Pipeline Engine wired to existing Zenit Ops core services.
func NewEngine(
	eventBus *bus.Bus,
	registry *providers.Registry,
	store *config.Store,
	tracker *telemetry.Tracker,
	guardian *telemetry.Guardian,
) *Engine {
	e := &Engine{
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
	e.persist.alert = func(path string, err error) {
		if e.bus == nil {
			return
		}
		e.bus.Publish(bus.Event{
			WorkspaceID: strings.TrimSuffix(filepath.Base(path), ".json"),
			Provider:    "pipeline",
			AgentName:   "pipeline",
			Type:        bus.EventError,
			Message:     fmt.Sprintf("Pipeline-Status kann nicht gespeichert werden (%v) — wird weiter versucht; bis dahin gehen Änderungen bei einem Neustart verloren.", err),
			Data:        map[string]any{"persistenceError": true},
		})
	}
	return e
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
	e.customHookRunner = true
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
	e.customPRCreator = true
}

// SetForgeService attaches the Git Forge service used for PR creation and best-effort cross-PR back-linking.
func (e *Engine) SetForgeService(svc *gitforge.Service) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.forgeSvc = svc
}

// SetPRBacklinker overrides the best-effort cross-PR back-link commenter (primarily for unit tests).
func (e *Engine) SetPRBacklinker(fn PRBacklinker) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.prBacklinker = fn
}

// SetRunLifecycleCallback registers an optional callback invoked on terminal
// (DONE, FAILED, ABORTED), blocked/approval (BLOCKED, AWAITING_APPROVAL), and
// PR-created transitions with a cloned PipelineRun snapshot.
func (e *Engine) SetRunLifecycleCallback(fn func(run *PipelineRun)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onRunLifecycle = fn
}

func (e *Engine) notifyRunLifecycle(snap *PipelineRun) {
	if e == nil || snap == nil {
		return
	}
	e.mu.RLock()
	cb := e.onRunLifecycle
	e.mu.RUnlock()
	if cb == nil {
		return
	}
	defer func() {
		_ = recover()
	}()
	cb(cloneRun(snap))
}

func (e *Engine) addRunCost(rt *runRuntime, delta float64) float64 {
	if e == nil || rt == nil || delta <= 0 {
		return 0
	}
	e.mu.Lock()
	rt.runCostUSD += delta
	rt.run.RunCostUSD = rt.runCostUSD
	total := rt.runCostUSD
	e.mu.Unlock()
	return total
}

func (e *Engine) pruneInMemoryRunsLocked() {
	if len(e.runs) <= maxInMemoryRuns {
		return
	}
	type finishedEntry struct {
		id string
		ts time.Time
	}
	var finished []finishedEntry
	for id, rt := range e.runs {
		if rt == nil || rt.run == nil {
			delete(e.runs, id)
			continue
		}
		if rt.activeCount > 0 {
			continue
		}
		st := rt.run.Status
		if st == RunDone || st == RunFailed || st == RunAborted {
			ts := rt.run.FinishedAt
			if ts.IsZero() {
				ts = rt.run.UpdatedAt
			}
			if ts.IsZero() {
				ts = rt.run.CreatedAt
			}
			finished = append(finished, finishedEntry{id: id, ts: ts})
		}
	}
	sort.Slice(finished, func(i, j int) bool {
		if !finished[i].ts.Equal(finished[j].ts) {
			return finished[i].ts.Before(finished[j].ts)
		}
		return finished[i].id < finished[j].id
	})
	for _, entry := range finished {
		if len(e.runs) <= maxInMemoryRuns {
			break
		}
		if rt := e.runs[entry.id]; rt != nil {
			if rt.cancel != nil {
				rt.cancel()
			}
			e.cleanupRunRepoLocksLocked(rt)
		}
		delete(e.runs, entry.id)
	}
}

func (e *Engine) cleanupRunRepoLocksLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	var keys []string
	for _, le := range rt.run.Layers {
		if le != nil && le.UsingWorktree && strings.TrimSpace(le.WorkDir) != "" {
			keys = append(keys, filepath.Clean("exec:"+strings.TrimSpace(le.WorkDir)))
		}
	}
	if len(keys) == 0 {
		return
	}
	e.repoLocksMu.Lock()
	for _, k := range keys {
		delete(e.repoLocks, k)
	}
	e.repoLocksMu.Unlock()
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
	return e.startRun(ws, req, false)
}

// StartRunByUser starts a run on behalf of a person who picked this start layer in the UI;
// that click is the approval a requireApproval start layer would otherwise wait for.
func (e *Engine) StartRunByUser(ws config.Workspace, req StartRequest) (*PipelineRun, error) {
	return e.startRun(ws, req, true)
}

// startRun starts a run; humanStart marks an explicit UI action on exactly this start layer,
// which already is the approval a requireApproval start layer would otherwise wait for.
func (e *Engine) startRun(ws config.Workspace, req StartRequest, humanStart bool) (*PipelineRun, error) {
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
		resolved := resolveLayerExecDir(ws, l)
		layerAccess := strings.TrimSpace(l.Access)
		if layerAccess == "" && config.IsOrchestratorRole(l.Role) {
			layerAccess = config.AccessReadOnly
		}
		execMap[l.ID] = &LayerExecution{
			LayerID:      l.ID,
			LayerName:    l.Name,
			Role:         l.Role,
			AgentProfile: l.AgentProfile,
			Access:       layerAccess,
			SpanID:       "span-" + runID + "-" + sanitizeFileToken(l.ID),
			RepoPath:     resolved,
			WorkDir:      resolved,
			Status:       StateIdle,
			Provider:     prov,
			Model:        l.Model,
			TimeoutSec:   l.TimeoutSec,
			DependsOn:    append([]string(nil), l.DependsOn...),
		}
	}

	run := &PipelineRun{
		ID:                    runID,
		WorkspaceID:           ws.ID,
		Ticket:                ticket,
		StartLayer:            startLayerID,
		Status:                RunRunning,
		UseWorktrees:          useWorktrees,
		AutoPlan:              req.AutoPlan,
		EnableVerifier:        req.EnableVerifier,
		VerifierAgent:         strings.TrimSpace(req.VerifierAgent),
		StrictOutcome:         req.StrictOutcome,
		MaxCostUSD:            req.MaxCostUSD,
		TimeoutSec:            req.TimeoutSec,
		ActiveLayers:          []string{},
		HopCount:              0,
		MaxHops:               maxHops,
		AutoRetry:             req.AutoRetry,
		AutoCreatePRs:         req.AutoCreatePRs,
		AutoPRDraft:           req.AutoPRDraft,
		AutoMergeToDevelop:    req.AutoMergeToDevelop,
		AutoMergeTargetBranch: strings.TrimSpace(req.AutoMergeTargetBranch),
		ProtectedBranches:     cleanBranchPatterns(req.ProtectedBranches),
		MaxVerifierFixLoops:   req.MaxVerifierFixLoops,
		CreatedAt:             now,
		UpdatedAt:             now,
		LayerOrder:            order,
		Layers:                execMap,
		HumanAnswers:          []HumanAnswerRecord{},
		History:               []TransitionRecord{},
	}

	ctx, cancel := context.WithCancel(context.Background())
	rt := &runRuntime{
		run:                  run,
		workspace:            ws,
		layerConfigs:         layerMap,
		resumeStack:          []resumeFrame{},
		visitCount:           make(map[string]int),
		activeCount:          1,
		cancel:               cancel,
		ctx:                  ctx,
		pendingContext:       make(map[string]layerInputContext),
		pendingInputs:        make(map[string][]UpstreamArtifact),
		pendingUpstreamQueue: make(map[string][]queuedUpstreamRequest),
		expectedParents:      computeReachableExpectedParents(layerMap, startLayerID, nil),
		completedParents:     make(map[string]map[string]bool),
		layerOverrides:       make(map[string]layerRetryOverride),
		transientHeals:       make(map[string]int),
	}

	// StartRun serves the UI and MCP alike (same HTTP endpoint) plus autopilot/automations, so it always gates.
	gateStart := startCfg.RequireApproval && !humanStart
	if gateStart {
		rt.activeCount = 0
		run.Status = RunAwaitingApproval
		run.PendingApprovals = map[string]*PendingApproval{startLayerID: {
			ID:          newPipelineID(),
			TargetLayer: startLayerID,
			Request:     ticket,
			CreatedAt:   now,
		}}
		syncPendingApprovalLocked(rt)
	}

	e.mu.Lock()
	e.runs[runID] = rt
	e.pruneInMemoryRunsLocked()
	if gateStart {
		msg := fmt.Sprintf("Pipeline %s wartet auf Freigabe vor Start von %s: %s", runID, startCfg.Name, truncateRunes(ticket, 200, "…"))
		e.transitionLocked(rt, startLayerID, StateAwaitingApproval, msg)
		snap := snapshotRunLocked(rt)
		e.mu.Unlock()
		e.emitPipelineEvent(ws.ID, startLayerID, startCfg.Provider, StateAwaitingApproval, msg, snap)
		return snap, nil
	}
	e.transitionLocked(rt, startLayerID, StateQueued, fmt.Sprintf("Pipeline %s gestartet auf Ebene %s", runID, startCfg.Name))
	snap := snapshotRunLocked(rt)
	e.mu.Unlock()

	e.emitPipelineEvent(ws.ID, startLayerID, startCfg.Provider, StateQueued, fmt.Sprintf("Pipeline %s gestartet (%s): %s", runID, startCfg.Name, ticket), snap)

	go e.launchFromStart(rt, startLayerID)
	return snap, nil
}

// CloneRun creates and starts a fresh pipeline run based on an existing run's configuration,
// applying any non-empty overrides from overrides without modifying the source run.
func (e *Engine) CloneRun(ws config.Workspace, sourceRunID string, overrides StartRequest) (*PipelineRun, error) {
	e.mu.RLock()
	rt, ok := e.runs[sourceRunID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != ws.ID {
		e.mu.RUnlock()
		return nil, errors.New("source pipeline run not found")
	}
	src := rt.run
	useWT := src.UseWorktrees
	req := StartRequest{
		StartLayer:            src.StartLayer,
		Ticket:                src.Ticket,
		AutoRetry:             src.AutoRetry,
		UseWorktrees:          &useWT,
		AutoPlan:              src.AutoPlan,
		EnableVerifier:        src.EnableVerifier,
		VerifierAgent:         src.VerifierAgent,
		StrictOutcome:         src.StrictOutcome,
		MaxCostUSD:            src.MaxCostUSD,
		TimeoutSec:            src.TimeoutSec,
		AutoCreatePRs:         src.AutoCreatePRs,
		AutoPRDraft:           src.AutoPRDraft,
		AutoMergeToDevelop:    src.AutoMergeToDevelop,
		AutoMergeTargetBranch: src.AutoMergeTargetBranch,
		ProtectedBranches:     append([]string(nil), src.ProtectedBranches...),
		MaxVerifierFixLoops:   src.MaxVerifierFixLoops,
	}
	e.mu.RUnlock()

	if trimmed := strings.TrimSpace(overrides.StartLayer); trimmed != "" {
		req.StartLayer = trimmed
	}
	if trimmed := strings.TrimSpace(overrides.Ticket); trimmed != "" {
		req.Ticket = trimmed
	}
	if overrides.UseWorktrees != nil {
		req.UseWorktrees = overrides.UseWorktrees
	}
	if overrides.AutoRetry {
		req.AutoRetry = true
	}
	if overrides.AutoPlan {
		req.AutoPlan = true
	}
	if overrides.EnableVerifier {
		req.EnableVerifier = true
	}
	if trimmed := strings.TrimSpace(overrides.VerifierAgent); trimmed != "" {
		req.VerifierAgent = trimmed
	}
	if overrides.StrictOutcome {
		req.StrictOutcome = true
	}
	if overrides.MaxCostUSD > 0 {
		req.MaxCostUSD = overrides.MaxCostUSD
	}
	if overrides.TimeoutSec != 0 {
		req.TimeoutSec = overrides.TimeoutSec
	}
	if overrides.AutoCreatePRs {
		req.AutoCreatePRs = true
	}
	if overrides.AutoPRDraft {
		req.AutoPRDraft = true
	}
	if overrides.AutoMergeToDevelop {
		req.AutoMergeToDevelop = true
	}
	if trimmed := strings.TrimSpace(overrides.AutoMergeTargetBranch); trimmed != "" {
		req.AutoMergeTargetBranch = trimmed
	}
	if len(overrides.ProtectedBranches) > 0 {
		req.ProtectedBranches = cleanBranchPatterns(overrides.ProtectedBranches)
	}
	if overrides.MaxVerifierFixLoops > 0 {
		req.MaxVerifierFixLoops = overrides.MaxVerifierFixLoops
	}

	if len(ws.Layers) == 0 && e.store != nil {
		if latestWS, exists := e.store.GetWorkspace(ws.ID); exists {
			ws = latestWS
		}
	}
	// Cloning is only offered in the UI, where the user picks the run and its start layer explicitly.
	return e.startRun(ws, req, true)
}

// ResumeRun recovers a FAILED, ABORTED, or BLOCKED multi-repo pipeline run from its last
// completed checkpoint. All DONE and SKIPPED layers remain intact (preserving their worktrees,
// summaries, PR URLs, and artifacts). Non-completed layers are reset to IDLE and the frontier
// layers whose dependencies are satisfied are launched immediately.
// CanResumeBudgetBlocked returns true when runID is currently BLOCKED due to a
// provider budget limit AND that provider's budget now allows running again.
func (e *Engine) CanResumeBudgetBlocked(runID string) bool {
	runID = strings.TrimSpace(runID)
	if runID == "" || e.guardian == nil {
		return false
	}
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.Status != RunBlocked {
		e.mu.RUnlock()
		return false
	}
	reason := strings.ToLower(strings.TrimSpace(rt.run.BlockedReason))
	if !strings.Contains(reason, "budget") {
		e.mu.RUnlock()
		return false
	}
	providerID := ""
	if rt.run.BlockedLayer != "" {
		if ls, exists := rt.run.Layers[rt.run.BlockedLayer]; exists && ls != nil {
			providerID = strings.TrimSpace(ls.Provider)
		}
	}
	if providerID == "" {
		for _, ls := range rt.run.Layers {
			if ls != nil && ls.Status == StateBlocked && strings.TrimSpace(ls.Provider) != "" {
				providerID = strings.TrimSpace(ls.Provider)
				break
			}
		}
	}
	e.mu.RUnlock()
	if providerID == "" {
		return false
	}
	// Check, not AllowRun: this only probes, the resumed layer is admitted when it starts.
	st := e.guardian.Check(providerID)
	return !st.Paused && !st.HardStopped
}

func (e *Engine) ResumeRun(ws config.Workspace, runID string) (*PipelineRun, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, errors.New("pipeline run id is required")
	}

	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != ws.ID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	if rt.activeCount > 0 {
		e.mu.Unlock()
		return nil, errors.New("Lauf hat noch laufende Ebenen – warten oder abbrechen")
	}
	switch rt.run.Status {
	case RunFailed, RunAborted, RunBlocked:
		// Resumable states.
	case RunRunning:
		e.mu.Unlock()
		return nil, errors.New("pipeline run is already running")
	case RunDone:
		e.mu.Unlock()
		return nil, errors.New("pipeline run is already completed")
	default:
		e.mu.Unlock()
		return nil, fmt.Errorf("pipeline run cannot be resumed from status %s", rt.run.Status)
	}

	// Refresh workspace & layer configs if available.
	if len(ws.Layers) > 0 {
		rt.workspace = ws
		if rt.layerConfigs == nil {
			rt.layerConfigs = make(map[string]config.LayerConfig, len(ws.Layers))
		}
		for _, l := range ws.Layers {
			rt.layerConfigs[l.ID] = l
		}
	} else if e.store != nil {
		if latestWS, wsOK := e.store.GetWorkspace(ws.ID); wsOK {
			rt.workspace = latestWS
			if rt.layerConfigs == nil {
				rt.layerConfigs = make(map[string]config.LayerConfig, len(latestWS.Layers))
			}
			for _, l := range latestWS.Layers {
				rt.layerConfigs[l.ID] = l
			}
		}
	}

	if rt.expectedParents == nil && len(rt.layerConfigs) > 0 {
		rt.expectedParents = computeReachableExpectedParents(rt.layerConfigs, rt.run.StartLayer, rt.run.Plan)
	}
	if rt.completedParents == nil {
		rt.completedParents = make(map[string]map[string]bool)
	}

	// Keep DONE and SKIPPED layers intact; reset all other non-idle layers to IDLE.
	wasInterrupted := make(map[string]bool)
	anyDone := false
	hasUnsettled := false
	lastDone := ""
	for _, id := range rt.run.LayerOrder {
		if le := rt.run.Layers[id]; le != nil {
			switch le.Status {
			case StateFailed, StateFailedHook, "HOOK_FAILED", StateBlocked, StateNeedsReview:
				hasUnsettled = true
			case StateDone:
				lastDone = id
			}
		}
	}
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		switch le.Status {
		case StateDone:
			anyDone = true
		case StateSkipped:
			// Preserve skipped layers intact.
		case StateIdle:
			// Already idle.
		default:
			if le.Status == StateFailed || le.Status == StateFailedHook || le.Status == "HOOK_FAILED" ||
				le.Status == StateAborted || le.Status == StateBlocked || le.Status == StateNeedsReview ||
				le.Status == StateRunning || le.Status == StateQueued || le.Status == StatePlanning ||
				le.Status == StateHookRunning || le.Status == StateWaitingUpstream {
				wasInterrupted[id] = true
			}
			le.Status = StateIdle
			le.LastError = ""
			le.HookStatus = ""
			le.CurrentPhase = ""
			le.FinishedAt = time.Time{}
		}
	}

	// Synchronize completedParents from preserved DONE/SKIPPED layers so Fan-In barriers stay consistent.
	for _, childID := range rt.run.LayerOrder {
		parents := rt.expectedParents[childID]
		for _, p := range parents {
			if ple := rt.run.Layers[p]; ple != nil && (ple.Status == StateDone || ple.Status == StateSkipped) {
				if rt.completedParents[childID] == nil {
					rt.completedParents[childID] = make(map[string]bool)
				}
				rt.completedParents[childID][p] = true
			}
		}
	}

	// Helper: checks whether all DependsOn and expectedParents of layerID are DONE or SKIPPED.
	depsSatisfied := func(layerID string) bool {
		le := rt.run.Layers[layerID]
		if le != nil {
			for _, dep := range le.DependsOn {
				dep = strings.TrimSpace(dep)
				if dep == "" || dep == layerID {
					continue
				}
				if depLE, exists := rt.run.Layers[dep]; exists && depLE != nil {
					if depLE.Status != StateDone && depLE.Status != StateSkipped {
						return false
					}
				}
			}
		}
		if cfg, exists := rt.layerConfigs[layerID]; exists {
			for _, dep := range cfg.DependsOn {
				dep = strings.TrimSpace(dep)
				if dep == "" || dep == layerID {
					continue
				}
				if depLE, ok := rt.run.Layers[dep]; ok && depLE != nil {
					if depLE.Status != StateDone && depLE.Status != StateSkipped {
						return false
					}
				}
			}
		}
		for _, parent := range rt.expectedParents[layerID] {
			if pLE, exists := rt.run.Layers[parent]; exists && pLE != nil {
				if pLE.Status != StateDone && pLE.Status != StateSkipped {
					return false
				}
			}
		}
		return true
	}

	// Determine frontier layers to launch.
	frontier := make([]string, 0)
	inFrontier := make(map[string]bool)
	addFrontier := func(id string) {
		if id == "" || inFrontier[id] {
			return
		}
		le := rt.run.Layers[id]
		if le == nil || le.Status != StateIdle {
			return
		}
		inFrontier[id] = true
		frontier = append(frontier, id)
	}

	if !anyDone {
		if startLE := rt.run.Layers[rt.run.StartLayer]; startLE != nil && startLE.Status == StateIdle {
			addFrontier(rt.run.StartLayer)
		}
	} else {
		// 1. Layers triggered by DONE layers or whose explicit DependsOn are all satisfied.
		triggeredByDone := make(map[string]bool)
		for _, id := range rt.run.LayerOrder {
			le := rt.run.Layers[id]
			if le == nil || le.Status != StateDone {
				continue
			}
			if cfg, exists := rt.layerConfigs[id]; exists {
				for _, trig := range cfg.Triggers {
					triggeredByDone[trig] = true
				}
			}
		}

		for _, id := range rt.run.LayerOrder {
			le := rt.run.Layers[id]
			if le == nil || le.Status != StateIdle {
				continue
			}
			hasExplicitDeps := len(le.DependsOn) > 0 || len(rt.expectedParents[id]) > 0
			if (wasInterrupted[id] || triggeredByDone[id] || hasExplicitDeps) && depsSatisfied(id) {
				addFrontier(id)
			}
		}
	}

	// Fallback: if no frontier was identified, launch any IDLE layer with satisfied dependencies,
	// or StartLayer if it is IDLE.
	if len(frontier) == 0 {
		for _, id := range rt.run.LayerOrder {
			if le := rt.run.Layers[id]; le != nil && le.Status == StateIdle && depsSatisfied(id) {
				addFrontier(id)
			}
		}
	}
	if len(frontier) == 0 {
		if startLE := rt.run.Layers[rt.run.StartLayer]; startLE != nil && startLE.Status == StateIdle {
			addFrontier(rt.run.StartLayer)
		}
	}
	finishOnly := len(frontier) == 0 && anyDone && !hasUnsettled && lastDone != ""
	if len(frontier) == 0 && !finishOnly {
		e.mu.Unlock()
		return nil, errors.New("no resumable frontier layers found in pipeline run")
	}

	if rt.ctx == nil || rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	rt.run.Status = RunRunning
	rt.run.FinishedAt = time.Time{}
	rt.run.AbortReason = ""
	if finishOnly {
		// All layers finished before the interruption: run synthesis/verifier/auto actions once.
		rt.activeCount++
		e.persistRunLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		go e.onWorkerExit(rt, lastDone)
		return snap, nil
	}
	rt.run.BlockedLayer = ""
	rt.run.BlockedReason = ""
	rt.run.BlockedLayers = nil
	rt.run.PendingApproval = nil
	rt.run.PendingApprovals = nil

	type launchMeta struct {
		layerID string
		prov    string
		msg     string
	}
	launches := make([]launchMeta, 0, len(frontier))
	for _, id := range frontier {
		le := rt.run.Layers[id]
		rt.activeCount++
		msg := fmt.Sprintf("Pipeline-Resume: Starte Frontier-Ebene %s (abgeschlossene Ebenen bleiben erhalten)", le.LayerName)
		e.transitionLocked(rt, id, StateQueued, msg)
		launches = append(launches, launchMeta{
			layerID: id,
			prov:    le.Provider,
			msg:     msg,
		})
	}

	refreshActiveLayersLocked(rt)
	refreshRunDerivedFieldsLocked(rt)
	e.persistRunLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	if e.bus != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "pipeline",
			AgentName:   "pipeline",
			RunID:       runID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Pipeline %s fortgesetzt (Resume) — Frontier-Ebenen: %s", runID, strings.Join(frontier, ", ")),
			Data: map[string]any{
				"pipelineRunId":  runID,
				"frontierLayers": frontier,
				"pipelineRun":    snap,
			},
		})
	}

	for _, lm := range launches {
		e.emitPipelineEvent(ws.ID, lm.layerID, lm.prov, StateQueued, lm.msg, snap)
		go e.runLayer(rt, lm.layerID)
	}
	return snap, nil
}

// DeleteRun removes a non-running pipeline run from memory, persisted history, and its blackboard artifact directory.
// It refuses to delete an active RUNNING run unless it has already reached a non-running state.
func (e *Engine) DeleteRun(wsID, runID string) error {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != wsID {
		e.mu.Unlock()
		return errors.New("pipeline run not found")
	}
	if rt.run.Status == RunRunning || rt.activeCount > 0 {
		e.mu.Unlock()
		return errors.New("cannot delete active running pipeline run; abort it first")
	}
	if rt.cancel != nil {
		rt.cancel()
	}
	e.cleanupRunRepoLocksLocked(rt)
	delete(e.runs, runID)
	e.SaveWorkspaceRunsLocked(wsID)
	dataDir := ""
	if e.store != nil {
		dataDir = e.store.DataDir()
	}
	e.mu.Unlock()

	if strings.TrimSpace(dataDir) != "" {
		if safeRunID := sanitizeFileToken(runID); safeRunID != "" {
			runsBase := filepath.Join(dataDir, "pipelines", "runs")
			target := filepath.Join(runsBase, safeRunID)
			if filepath.Dir(target) == runsBase {
				_ = os.RemoveAll(target)
			}
		}
	}
	return nil
}

func (e *Engine) launchFromStart(rt *runRuntime, startLayerID string) {
	e.mu.RLock()
	startCfg := rt.layerConfigs[startLayerID]
	startIsHub := config.IsOrchestratorRole(startCfg.Role)
	ws := rt.workspace
	runID := rt.run.ID
	ticket := rt.run.Ticket
	autoPlan := rt.run.AutoPlan
	e.mu.RUnlock()

	var plan *OrchestratorPlan
	if startIsHub {
		// When the start layer itself is a live Hub Orchestrator (e.g. "steuerer"),
		// build only the Zero-LLM graph pre-plan here so the visible Steuerer layer performs
		// live planning & task distribution without burning a duplicate hidden master LLM call.
		plan = BuildGraphPrePlan(ws, ticket)
		e.writeBlackboardArtifact(runID, "plan.json", plan)
	} else {
		if autoPlan {
			e.mu.Lock()
			e.transitionLocked(rt, startLayerID, StatePlanning, "Organisator-Agent erstellt Hybrid-Ausführungsplan")
			snapPlanStart := cloneRun(rt.run)
			e.mu.Unlock()
			e.emitPipelineEvent(rt.workspace.ID, startLayerID, "master", StatePlanning, "Organisator-Agent analysiert Ticket & Code-Graph", snapPlanStart)
		}
		plan = e.runOrchestratorPlan(rt)
	}

	// Immediately abort without launching layers if the run was canceled during planning.
	e.mu.Lock()
	abortedDuringPlan := rt.ctx.Err() != nil || rt.run.Status == RunAborted
	if abortedDuringPlan {
		if rt.run.Status != RunAborted {
			rt.run.Status = RunAborted
			rt.run.FinishedAt = time.Now().UTC()
		}
		if le := rt.run.Layers[startLayerID]; le != nil && isInFlightLayerState(le.Status) {
			e.transitionLocked(rt, startLayerID, StateAborted, "Planungsphase abgebrochen")
		}
		refreshActiveLayersLocked(rt)
		e.mu.Unlock()
		e.onWorkerExit(rt, startLayerID)
		return
	}
	costExceededAfterPlan := rt.run.MaxCostUSD > 0 && rt.runCostUSD >= rt.run.MaxCostUSD
	curCost := rt.runCostUSD
	maxCost := rt.run.MaxCostUSD
	e.mu.Unlock()

	if costExceededAfterPlan {
		e.failLayer(rt, startLayerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit nach Planungsphase erreicht ($%.2f / $%.2f) — Retry mit höherem Kostenlimit fortsetzen", curCost, maxCost))
		e.onWorkerExit(rt, startLayerID)
		return
	}

	if plan != nil {
		e.mu.Lock()
		rt.run.Plan = plan
		rt.expectedParents = computeReachableExpectedParents(rt.layerConfigs, startLayerID, plan)
		// When starting from a non-orchestrator spoke (e.g. "daemon") with an LLM hybrid plan,
		// any additional non-skipped concrete spoke that the Organisator explicitly scheduled
		// (non-empty SubtaskPrompt) but did not link via DependsOn/Triggers would otherwise stay
		// unreachable in IDLE while the run finishes as DONE. Chain such orphaned planned spokes
		// onto startLayerID so they execute cleanly with startLayerID's upstream artifact.
		if plan.Mode == "hybrid-llm" && !config.IsOrchestratorRole(rt.layerConfigs[startLayerID].Role) {
			chainedAny := false
			for _, id := range rt.run.LayerOrder {
				if id == startLayerID {
					continue
				}
				cfg := rt.layerConfigs[id]
				if config.IsOrchestratorRole(cfg.Role) {
					continue
				}
				task, exists := plan.Tasks[id]
				if !exists || task.Skip || strings.TrimSpace(task.SubtaskPrompt) == "" {
					continue
				}
				if len(rt.expectedParents[id]) > 0 {
					continue
				}
				if !slices.Contains(task.DependsOn, startLayerID) {
					task.DependsOn = append(append([]string(nil), task.DependsOn...), startLayerID)
					plan.Tasks[id] = task
					chainedAny = true
				}
			}
			if chainedAny {
				rt.expectedParents = computeReachableExpectedParents(rt.layerConfigs, startLayerID, plan)
			}
		}
		for id, task := range plan.Tasks {
			le, ok := rt.run.Layers[id]
			if !ok {
				continue
			}
			if task.Subagent != "" && le.AgentProfile == "" {
				le.AgentProfile = task.Subagent
			}
			if task.SubtaskPrompt != "" {
				le.SubtaskPrompt = task.SubtaskPrompt
			}
			if len(task.AcceptanceCriteria) > 0 {
				le.AcceptanceCriteria = append([]string(nil), task.AcceptanceCriteria...)
			}
			if len(task.DependsOn) > 0 {
				le.DependsOn = append([]string(nil), task.DependsOn...)
			}
			if task.Skip && id != startLayerID {
				reason := task.SkipReason
				if reason == "" {
					reason = "Übersprungen gemäß Organisator-Plan"
				}
				e.transitionLocked(rt, id, StateSkipped, reason)
			}
		}
		e.persistRunLocked(rt)
		snapPlanned := cloneRun(rt.run)
		e.mu.Unlock()
		if rt.run.AutoPlan {
			e.emitPipelineEvent(rt.workspace.ID, startLayerID, "master", StateQueued, fmt.Sprintf("Organisator-Plan bereit (%s): %s", plan.Mode, plan.Rationale), snapPlanned)
		}
	}

	e.runLayer(rt, startLayerID)
}

// Approve releases or rejects an AWAITING_APPROVAL upstream layer request.
func (e *Engine) Approve(workspaceID, runID string, approved bool, note string) (*PipelineRun, error) {
	return e.ApproveLayer(workspaceID, runID, "", approved, note)
}

// ApproveLayer releases or rejects a specific (or primary) AWAITING_APPROVAL upstream layer request
// without clobbering sibling parallel approval requests in PendingApprovals.
func (e *Engine) ApproveLayer(workspaceID, runID, targetLayerID string, approved bool, note string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	var chosen *ApprovalRequest
	wantedTarget := strings.TrimSpace(targetLayerID)
	if wantedTarget != "" {
		if ap, exists := rt.run.PendingApprovals[wantedTarget]; exists && ap != nil {
			cp := *ap
			chosen = &cp
		} else if rt.run.PendingApproval != nil && rt.run.PendingApproval.TargetLayer == wantedTarget {
			cp := *rt.run.PendingApproval
			chosen = &cp
		}
	} else if rt.run.PendingApproval != nil {
		cp := *rt.run.PendingApproval
		chosen = &cp
	} else if len(rt.run.PendingApprovals) > 0 {
		chosen = pickPrimaryApproval(rt.run.LayerOrder, rt.run.PendingApprovals)
	}
	if chosen == nil {
		e.mu.Unlock()
		return nil, errors.New("pipeline run is not awaiting approval")
	}

	approval := *chosen
	if rt.run.PendingApprovals != nil {
		delete(rt.run.PendingApprovals, approval.TargetLayer)
		if len(rt.run.PendingApprovals) == 0 {
			rt.run.PendingApprovals = nil
		}
	}
	syncPendingApprovalLocked(rt)

	if !approved {
		reason := strings.TrimSpace(note)
		if reason == "" {
			reason = fmt.Sprintf("Upstream-Anforderung an %s wurde abgelehnt", approval.TargetLayer)
		}
		rt.run.Status = RunAborted
		rt.run.AbortReason = reason
		rt.run.PendingApproval = nil
		rt.run.PendingApprovals = nil
		rt.run.FinishedAt = time.Now().UTC()
		e.transitionLocked(rt, approval.TargetLayer, StateAborted, reason)
		if from := rt.run.Layers[approval.FromLayer]; from != nil && from.Status != StateDone {
			e.transitionLocked(rt, approval.FromLayer, StateAborted, reason)
		}
		rt.cancel()
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		e.emitPipelineEvent(workspaceID, approval.TargetLayer, "pipeline", StateAborted, reason, snap)
		e.notifyRunLifecycle(snap)
		return snap, nil
	}

	if rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	rt.run.Status = RunRunning
	rt.activeCount++
	from := approval.FromLayer
	if from == "" {
		from = "Pipeline-Start"
	}
	e.transitionLocked(rt, approval.TargetLayer, StateQueued, fmt.Sprintf("Freigabe erteilt für %s (angefordert von %s)", approval.TargetLayer, from))
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, approval.TargetLayer, "pipeline", StateQueued, fmt.Sprintf("Freigabe erteilt: Starte %s auf Feature-Branch %s", approval.TargetLayer, approval.TargetBranch), snap)

	if approval.FromLayer == "" && approval.TargetLayer == snap.StartLayer {
		go e.launchFromStart(rt, approval.TargetLayer)
	} else {
		go e.runLayer(rt, approval.TargetLayer)
	}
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
	if targetID == "" && len(rt.run.BlockedLayers) > 0 {
		targetID, _ = pickPrimaryBlocked(rt.run.LayerOrder, rt.run.BlockedLayers)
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
	if question == "" && rt.run.BlockedLayers != nil {
		question = rt.run.BlockedLayers[targetID]
	}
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

	if rt.pendingContext == nil {
		rt.pendingContext = make(map[string]layerInputContext)
	}
	prevCtx := rt.pendingContext[targetID]
	prevCtx.HumanAnswer = answer
	rt.pendingContext[targetID] = prevCtx

	le.LastError = ""
	rt.run.Status = RunRunning
	rt.run.FinishedAt = time.Time{}
	if rt.run.BlockedLayers != nil {
		delete(rt.run.BlockedLayers, targetID)
		if len(rt.run.BlockedLayers) == 0 {
			rt.run.BlockedLayers = nil
		}
	}
	syncBlockedLayerLocked(rt)
	rt.activeCount++
	prov := le.Provider
	layerName := le.LayerName

	e.transitionLocked(rt, targetID, StateQueued, fmt.Sprintf("Nutzer-Antwort erhalten — setze %s fort", layerName))
	refreshActiveLayersLocked(rt)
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

// Retry re-runs or resumes a failed/blocked/aborted layer in the existing run and worktree.
func (e *Engine) Retry(workspaceID, runID, layerID string) (*PipelineRun, error) {
	return e.RetryWithNote(workspaceID, runID, layerID, "")
}

// RetryWithNote continues an existing pipeline run directly from a failed, hook-failed,
// blocked, aborted, or needs-review layer, reusing its isolated worktree and preserving
// all previous HumanAnswers plus an optional continuation note.
func (e *Engine) RetryWithNote(workspaceID, runID, layerID, note string) (*PipelineRun, error) {
	return e.RetryWithOptions(workspaceID, runID, RetryOptions{
		LayerID: layerID,
		Note:    note,
	})
}

// RetryWithOptions continues an existing pipeline run with granular controls:
// - LayerOnly: runs postHook + diff gate + updates run status without re-triggering downstream layers
// - AllFailed: retries every non-active layer currently in FAILED or FAILED_HOOK state in parallel
// - Provider / Model / Effort: per-retry overrides that never mutate workspace config
func (e *Engine) RetryWithOptions(workspaceID, runID string, opts RetryOptions) (*PipelineRun, error) {
	note := strings.TrimSpace(opts.Note)
	provOverride := strings.TrimSpace(opts.Provider)
	modelOverride := strings.TrimSpace(opts.Model)
	effortOverride := strings.TrimSpace(opts.Effort)

	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	// Refresh workspace & layer configs from store so restarted runs pick up updated paths/settings.
	if e.store != nil {
		if latestWS, wsOK := e.store.GetWorkspace(workspaceID); wsOK {
			rt.workspace = latestWS
			if rt.layerConfigs == nil {
				rt.layerConfigs = make(map[string]config.LayerConfig, len(latestWS.Layers))
			}
			for _, l := range latestWS.Layers {
				rt.layerConfigs[l.ID] = l
			}
		}
	}

	var targetIDs []string
	if opts.AllFailed {
		for _, id := range rt.run.LayerOrder {
			le := rt.run.Layers[id]
			if le == nil || isActiveWorkerState(le.Status) {
				continue
			}
			if le.Status == StateFailed || le.Status == StateFailedHook || le.Status == "HOOK_FAILED" {
				targetIDs = append(targetIDs, id)
			}
		}
		if len(targetIDs) == 0 {
			e.mu.Unlock()
			return nil, errors.New("no failed or hook-failed layers found to retry")
		}
	} else {
		targetID := strings.TrimSpace(opts.LayerID)
		if targetID == "" {
			for _, id := range rt.run.LayerOrder {
				st := rt.run.Layers[id].Status
				if st == StateFailedHook || st == "HOOK_FAILED" || st == StateFailed || st == StateBlocked || st == StateAborted || st == StateNeedsReview {
					targetID = id
					break
				}
			}
			if targetID == "" && rt.run.StartLayer != "" {
				if _, exists := rt.run.Layers[rt.run.StartLayer]; exists {
					targetID = rt.run.StartLayer
				}
			}
		}
		if targetID == "" {
			e.mu.Unlock()
			return nil, errors.New("no failed, blocked, aborted, or review layer found to continue")
		}
		le, exists := rt.run.Layers[targetID]
		if !exists {
			e.mu.Unlock()
			return nil, fmt.Errorf("layer %q not found in run", targetID)
		}
		if isActiveWorkerState(le.Status) {
			e.mu.Unlock()
			return nil, fmt.Errorf("layer %q is already active (%s)", targetID, le.Status)
		}
		targetIDs = []string{targetID}
	}

	if rt.ctx == nil || rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}
	if rt.pendingContext == nil {
		rt.pendingContext = make(map[string]layerInputContext)
	}
	if rt.layerOverrides == nil {
		rt.layerOverrides = make(map[string]layerRetryOverride)
	}

	type launchMeta struct {
		layerID string
		prov    string
		msg     string
	}
	launches := make([]launchMeta, 0, len(targetIDs))
	now := time.Now().UTC()

	rt.run.Status = RunRunning
	rt.run.AbortReason = ""
	rt.run.FinishedAt = time.Time{}
	if opts.MaxCostUSD > rt.run.MaxCostUSD {
		rt.run.MaxCostUSD = opts.MaxCostUSD
	}

	for _, tid := range targetIDs {
		le := rt.run.Layers[tid]
		hookErrLog := strings.TrimSpace(le.HookOutput)
		priorReason := strings.TrimSpace(le.LastError)
		if priorReason == "" && rt.run.BlockedLayers != nil {
			priorReason = strings.TrimSpace(rt.run.BlockedLayers[tid])
		}
		if priorReason == "" {
			priorReason = strings.TrimSpace(rt.run.BlockedReason)
		}
		if priorReason == "" {
			priorReason = strings.TrimSpace(rt.run.AbortReason)
		}

		if note != "" {
			rt.run.HumanAnswers = append(rt.run.HumanAnswers, HumanAnswerRecord{
				Timestamp: now,
				LayerID:   tid,
				Question:  "Fortsetzungshinweis des Nutzers",
				Answer:    note,
			})
		}

		le.RetryCount++
		le.LastError = ""
		le.HookStatus = ""
		le.CurrentPhase = ""
		le.LayerOnly = opts.LayerOnly

		if provOverride != "" || modelOverride != "" || effortOverride != "" {
			rt.layerOverrides[tid] = layerRetryOverride{
				Provider: provOverride,
				Model:    modelOverride,
				Effort:   effortOverride,
			}
			if provOverride != "" {
				le.Provider = provOverride
			}
			if modelOverride != "" {
				le.Model = modelOverride
			}
			if effortOverride != "" {
				le.Effort = effortOverride
			}
		} else {
			delete(rt.layerOverrides, tid)
		}

		if rt.run.BlockedLayers != nil {
			delete(rt.run.BlockedLayers, tid)
			if len(rt.run.BlockedLayers) == 0 {
				rt.run.BlockedLayers = nil
			}
		}
		rt.activeCount++

		prevCtx := rt.pendingContext[tid]
		if hookErrLog != "" {
			prevCtx.RetryErrorLog = hookErrLog
		} else {
			prevCtx.RetryErrorLog = ""
		}
		prevCtx.PriorErrorReason = priorReason
		if note != "" {
			prevCtx.ContinuationNote = note
		}
		rt.pendingContext[tid] = prevCtx

		prov := le.Provider
		layerName := le.LayerName
		retryCnt := le.RetryCount

		transitionMsg := fmt.Sprintf("Lauf auf Ebene %s direkt fortgesetzt (Versuch #%d, Worktree & Antworten bleiben erhalten)", layerName, retryCnt)
		if opts.LayerOnly {
			transitionMsg = fmt.Sprintf("Isolierter Layer-Only Retry #%d für Ebene %s gestartet", retryCnt, layerName)
		} else if hookErrLog != "" {
			transitionMsg = fmt.Sprintf("Retry #%d für Ebene %s mit Fehler-Log gestartet", retryCnt, layerName)
		}
		e.transitionLocked(rt, tid, StateQueued, transitionMsg)
		launches = append(launches, launchMeta{layerID: tid, prov: prov, msg: transitionMsg})
	}

	syncBlockedLayerLocked(rt)
	refreshActiveLayersLocked(rt)
	refreshRunDerivedFieldsLocked(rt)
	e.persistRunLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	for _, lm := range launches {
		e.emitPipelineEvent(workspaceID, lm.layerID, lm.prov, StateQueued, lm.msg, snap)
		go e.runLayer(rt, lm.layerID)
	}
	return snap, nil
}

// RetryHookOnly re-runs ONLY the configured postHook for a FAILED_HOOK (or FAILED) layer
// in its existing worktree without invoking any LLM, and on success executes handleDone
// (diff gate, contract diff, artifact persistence, and downstream continuation).
func (e *Engine) RetryHookOnly(workspaceID, runID, layerID string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	if e.store != nil {
		if latestWS, wsOK := e.store.GetWorkspace(workspaceID); wsOK {
			rt.workspace = latestWS
			if rt.layerConfigs == nil {
				rt.layerConfigs = make(map[string]config.LayerConfig, len(latestWS.Layers))
			}
			for _, l := range latestWS.Layers {
				rt.layerConfigs[l.ID] = l
			}
		}
	}

	targetID := strings.TrimSpace(layerID)
	if targetID == "" {
		for _, id := range rt.run.LayerOrder {
			if st := rt.run.Layers[id].Status; st == StateFailedHook || st == "HOOK_FAILED" {
				targetID = id
				break
			}
		}
		if targetID == "" {
			for _, id := range rt.run.LayerOrder {
				if rt.run.Layers[id].Status == StateFailed {
					targetID = id
					break
				}
			}
		}
	}
	if targetID == "" {
		e.mu.Unlock()
		return nil, errors.New("keine fehlgeschlagene Ebene für postHook-Retry gefunden")
	}

	le, exists := rt.run.Layers[targetID]
	if !exists {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q not found in run", targetID)
	}
	if isActiveWorkerState(le.Status) {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q is already active (%s)", targetID, le.Status)
	}
	if le.Status != StateFailedHook && le.Status != "HOOK_FAILED" && le.Status != StateFailed {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q is not in FAILED_HOOK or FAILED state (current: %s)", targetID, le.Status)
	}

	layerCfg, cfgOK := rt.layerConfigs[targetID]
	if !cfgOK {
		layerCfg = config.LayerConfig{ID: targetID, Name: le.LayerName, Role: le.Role, Path: le.RepoPath}
	}
	if strings.TrimSpace(layerCfg.PostHook) == "" {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q has no postHook configured", targetID)
	}

	if rt.ctx == nil || rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	execDir := strings.TrimSpace(le.WorkDir)
	if execDir == "" {
		execDir = strings.TrimSpace(le.RepoPath)
	}
	if execDir == "" {
		execDir = resolveLayerExecDir(rt.workspace, layerCfg)
	}
	baseRef := strings.TrimSpace(le.BaseBranch)
	summary := strings.TrimSpace(le.Summary)
	if summary == "" {
		summary = "Agenten-Ergebnis übernommen (postHook erneut ausgeführt)"
	}

	if le.StartedAt.IsZero() {
		le.StartedAt = time.Now().UTC()
	}
	le.HookStatus = "RUNNING"
	le.HookOutput = ""
	le.LastError = ""
	le.CurrentPhase = "post_hook"
	rt.run.Status = RunRunning
	rt.run.FinishedAt = time.Time{}
	rt.run.AbortReason = ""
	rt.activeCount++
	prov := le.Provider
	hookFn := e.hookRunner

	msg := fmt.Sprintf("Führe postHook auf Ebene %s erneut aus (ohne LLM): %s", le.LayerName, strings.TrimSpace(layerCfg.PostHook))
	e.transitionLocked(rt, targetID, StateHookRunning, msg)
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, targetID, prov, StateHookRunning, msg, snap)

	go func() {
		defer e.onWorkerExit(rt, targetID)
		defer func() {
			if rec := recover(); rec != nil {
				e.failLayer(rt, targetID, StateFailed, RunFailed, fmt.Sprintf("Interner Fehler abgefangen (Auto-Recovery): %v", rec))
			}
		}()
		// Pass autoRetry=false so RetryHookOnly NEVER invokes an LLM even if the hook fails again.
		e.handleDone(rt, layerCfg, execDir, baseRef, SessionOutcome{
			Status:  OutcomeDone,
			Summary: summary,
		}, "", layerInputContext{}, hookFn, false)
	}()
	return snap, nil
}

// SkipFailedHook accepts a layer that already completed its agent session but failed
// only on postHook (StateFailedHook), marks the hook as SKIPPED, and advances the
// pipeline (Diff-Gate, downstream triggers, SPOC synthesis) without re-running the LLM.
func (e *Engine) SkipFailedHook(workspaceID, runID, layerID string) (*PipelineRun, error) {
	e.mu.Lock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.Unlock()
		return nil, errors.New("pipeline run not found")
	}

	if e.store != nil {
		if latestWS, wsOK := e.store.GetWorkspace(workspaceID); wsOK {
			rt.workspace = latestWS
			if rt.layerConfigs == nil {
				rt.layerConfigs = make(map[string]config.LayerConfig, len(latestWS.Layers))
			}
			for _, l := range latestWS.Layers {
				rt.layerConfigs[l.ID] = l
			}
		}
	}

	targetID := strings.TrimSpace(layerID)
	if targetID == "" {
		for _, id := range rt.run.LayerOrder {
			if rt.run.Layers[id].Status == StateFailedHook {
				targetID = id
				break
			}
		}
	}
	if targetID == "" {
		e.mu.Unlock()
		return nil, errors.New("keine Ebene mit fehlgeschlagenem postHook gefunden")
	}
	le, exists := rt.run.Layers[targetID]
	if !exists {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q not found in run", targetID)
	}
	if isActiveWorkerState(le.Status) {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q is already active (%s)", targetID, le.Status)
	}
	if le.Status != StateFailedHook {
		e.mu.Unlock()
		return nil, fmt.Errorf("layer %q is not in FAILED_HOOK state (current: %s)", targetID, le.Status)
	}

	layerCfg, cfgOK := rt.layerConfigs[targetID]
	if !cfgOK {
		layerCfg = config.LayerConfig{ID: targetID, Name: le.LayerName, Role: le.Role, Path: le.RepoPath}
	}
	layerCfg.PostHook = "" // explicitly skipped

	if rt.ctx == nil || rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}

	execDir := strings.TrimSpace(le.WorkDir)
	if execDir == "" {
		execDir = resolveLayerDir(rt.workspace.Path, layerCfg.Path)
	}
	baseRef := strings.TrimSpace(le.BaseBranch)
	summary := strings.TrimSpace(le.Summary)
	if summary == "" {
		summary = "Agenten-Ergebnis übernommen (postHook übersprungen)"
	}

	le.HookStatus = "SKIPPED"
	le.LastError = ""
	rt.run.Status = RunRunning
	rt.run.FinishedAt = time.Time{}
	rt.activeCount++
	prov := le.Provider

	msg := fmt.Sprintf("postHook auf Ebene %s übersprungen — schließe Ebene als DONE ab", le.LayerName)
	e.transitionLocked(rt, targetID, StateRunning, msg)
	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, targetID, prov, StateRunning, msg, snap)

	go func() {
		defer e.onWorkerExit(rt, targetID)
		defer func() {
			if rec := recover(); rec != nil {
				e.failLayer(rt, targetID, StateFailed, RunFailed, fmt.Sprintf("Interner Fehler abgefangen (Auto-Recovery): %v", rec))
			}
		}()
		e.handleDone(rt, layerCfg, execDir, baseRef, SessionOutcome{
			Status:  OutcomeDone,
			Summary: summary,
		}, "", layerInputContext{}, nil, false)
	}()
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
	rt.run.PendingApprovals = nil
	rt.run.FinishedAt = now
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le.Status == StatePlanning || le.Status == StateRunning || le.Status == StateQueued || le.Status == StateHookRunning || le.Status == StateWaitingUpstream || le.Status == StateAwaitingApproval {
			e.transitionLocked(rt, id, StateAborted, "Abgebrochen durch Nutzer")
		}
	}
	refreshActiveLayersLocked(rt)
	refreshRunDerivedFieldsLocked(rt)
	e.persistRunLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, "", "pipeline", StateAborted, fmt.Sprintf("Pipeline %s wurde abgebrochen.", runID), snap)
	e.notifyRunLifecycle(snap)
	return snap, nil
}

// AbortAllActive cleanly cancels and persists all running or in-flight pipeline runs
// (intended for graceful daemon shutdown on SIGINT/SIGTERM).
func (e *Engine) AbortAllActive() int {
	if e == nil {
		return 0
	}
	const shutdownReason = "Pipeline durch Server-Shutdown abgebrochen"
	now := time.Now().UTC()
	var abortedSnaps []*PipelineRun
	affectedWS := make(map[string]bool)

	e.mu.Lock()
	for runID, cancelFn := range e.deployCancels {
		if cancelFn != nil {
			cancelFn()
		}
		delete(e.deployCancels, runID)
		if rt, ok := e.runs[runID]; ok && rt != nil && rt.run != nil {
			for i := range rt.run.DeployResults {
				if rt.run.DeployResults[i].Status == "running" {
					rt.run.DeployResults[i].Status = "failed"
					rt.run.DeployResults[i].Phase = "done"
					rt.run.DeployResults[i].Error = "Deploy durch Server-Shutdown abgebrochen"
					rt.run.DeployResults[i].FinishedAt = now
					affectedWS[rt.run.WorkspaceID] = true
				}
			}
		}
	}
	for _, rt := range e.runs {
		if rt == nil || rt.run == nil {
			continue
		}
		hasInFlight := false
		for _, le := range rt.run.Layers {
			if le != nil && isInFlightLayerState(le.Status) && (le.Status != StateWaitingUpstream || rt.run.Status == RunRunning) {
				hasInFlight = true
				break
			}
		}
		if rt.run.Status != RunRunning && rt.activeCount == 0 && !hasInFlight {
			continue
		}
		if rt.cancel != nil {
			rt.cancel()
		}
		rt.run.Status = RunAborted
		rt.run.AbortReason = shutdownReason
		rt.run.PendingApproval = nil
		rt.run.PendingApprovals = nil
		rt.run.FinishedAt = now
		rt.run.UpdatedAt = now
		for _, id := range rt.run.LayerOrder {
			le := rt.run.Layers[id]
			if le == nil {
				continue
			}
			if isInFlightLayerState(le.Status) || le.Status == StateAwaitingApproval {
				le.Status = StateAborted
				if le.FinishedAt.IsZero() {
					le.FinishedAt = now
				}
				if le.LastError == "" {
					le.LastError = shutdownReason
				}
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: now,
					LayerID:   id,
					State:     StateAborted,
					Message:   shutdownReason,
				})
			}
		}
		refreshActiveLayersLocked(rt)
		refreshRunDerivedFieldsLocked(rt)
		affectedWS[rt.run.WorkspaceID] = true
		abortedSnaps = append(abortedSnaps, cloneRun(rt.run))
	}
	for wsID := range affectedWS {
		e.SaveWorkspaceRunsLocked(wsID)
	}
	e.mu.Unlock()
	e.FlushPersistence()

	for _, snap := range abortedSnaps {
		if e.bus != nil {
			e.emitPipelineEvent(snap.WorkspaceID, "", "pipeline", StateAborted, fmt.Sprintf("Pipeline %s durch Shutdown abgebrochen.", snap.ID), snap)
		}
		e.notifyRunLifecycle(snap)
	}
	return len(abortedSnaps)
}

// ListRuns returns all pipeline runs for a workspace (newest first).
func (e *Engine) ListRuns(workspaceID string) []*PipelineRun {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []*PipelineRun
	for _, rt := range e.runs {
		if rt.run.WorkspaceID == workspaceID {
			out = append(out, snapshotRunLocked(rt))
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
	return snapshotRunLocked(rt), true
}

func (e *Engine) onWorkerExit(rt *runRuntime, layerID string) {
	e.mu.Lock()
	if rt.activeCount > 0 {
		rt.activeCount--
	}
	refreshActiveLayersLocked(rt)

	var shouldSynthesize bool
	var wsID string
	var wakeLayers []string
	var lifecycleSnap *PipelineRun
	var deadlockSnap *PipelineRun
	var deadlockLayerID string
	var deadlockMsg string

	if rt.activeCount == 0 && rt.run.Status == RunRunning {
		hasPendingApproval := rt.run.PendingApproval != nil || len(rt.run.PendingApprovals) > 0
		hasBlocked := len(rt.run.BlockedLayers) > 0
		hasFailed := false
		hasActiveStates := false
		var waitingUpstream []string
		for _, id := range rt.run.LayerOrder {
			st := rt.run.Layers[id].Status
			switch st {
			case StateAwaitingApproval:
				hasPendingApproval = true
			case StateBlocked, StateNeedsReview:
				hasBlocked = true
			case StateFailed, StateFailedHook:
				hasFailed = true
			case StatePlanning, StateQueued, StateRunning, StateHookRunning:
				hasActiveStates = true
			case StateWaitingUpstream:
				waitingUpstream = append(waitingUpstream, id)
			}
		}

		switch {
		case hasPendingApproval:
			syncPendingApprovalLocked(rt)
			rt.run.Status = RunAwaitingApproval
			refreshRunDerivedFieldsLocked(rt)
			e.persistRunLocked(rt)
			lifecycleSnap = cloneRun(rt.run)
		case hasBlocked:
			syncBlockedLayerLocked(rt)
			rt.run.Status = RunBlocked
			refreshRunDerivedFieldsLocked(rt)
			e.persistRunLocked(rt)
			lifecycleSnap = cloneRun(rt.run)
		case hasFailed:
			rt.run.Status = RunFailed
			rt.run.FinishedAt = time.Now().UTC()
			refreshRunDerivedFieldsLocked(rt)
			e.persistRunLocked(rt)
			lifecycleSnap = cloneRun(rt.run)
		case !hasActiveStates && len(waitingUpstream) > 0:
			// No active workers remain while layers are still in WAITING_UPSTREAM:
			// either wake satisfied Fan-In layers, skip layers whose parents were all skipped,
			// or fail fast on an unresolvable DAG deadlock instead of hanging forever in RUNNING.
			var toWake []string
			var toSkip []string
			var deadlocked []string
			for _, wid := range waitingUpstream {
				if isWaitingOnPendingResumeLocked(rt, wid) {
					deadlocked = append(deadlocked, wid)
					continue
				}
				if allParentsCompletedLocked(rt, wid) {
					if len(rt.pendingInputs[wid]) > 0 {
						toWake = append(toWake, wid)
					} else {
						toSkip = append(toSkip, wid)
					}
				} else {
					deadlocked = append(deadlocked, wid)
				}
			}
			for _, sid := range toSkip {
				e.transitionLocked(rt, sid, StateSkipped, "Übersprungen: Alle vorgelagerten Abhängigkeiten wurden ohne Trigger abgeschlossen/übersprungen")
			}
			if len(toWake) > 0 {
				for _, wid := range toWake {
					ensurePendingContextFromInputsLocked(rt, wid)
					rt.activeCount++
					e.transitionLocked(rt, wid, StateQueued, fmt.Sprintf("Fan-In bereit (alle Abhängigkeiten erfüllt: %s)", strings.Join(rt.expectedParents[wid], ", ")))
					wakeLayers = append(wakeLayers, wid)
				}
				refreshActiveLayersLocked(rt)
				wsID = rt.workspace.ID
			} else if len(deadlocked) > 0 {
				now := time.Now().UTC()
				var parts []string
				for _, did := range deadlocked {
					missing := unsatisfiedParentsLocked(rt, did)
					reason := fmt.Sprintf("Fan-In Deadlock erkannt: Ebene %s wartet auf nicht ausgeführte Abhängigkeiten (%s), aber keine aktiven Worker laufen mehr", did, strings.Join(missing, ", "))
					if len(missing) == 0 {
						reason = fmt.Sprintf("Upstream-Deadlock erkannt: Ebene %s wartet auf Upstream ohne aktive Worker", did)
					}
					if le := rt.run.Layers[did]; le != nil {
						le.LastError = reason
						le.FinishedAt = now
					}
					e.transitionLocked(rt, did, StateFailed, reason)
					parts = append(parts, reason)
				}
				rt.run.Status = RunFailed
				rt.run.FinishedAt = now
				refreshActiveLayersLocked(rt)
				refreshRunDerivedFieldsLocked(rt)
				e.persistRunLocked(rt)
				deadlockSnap = cloneRun(rt.run)
				deadlockLayerID = deadlocked[0]
				deadlockMsg = strings.Join(parts, "; ")
				wsID = rt.workspace.ID
			} else {
				// All waiting layers resolved to SKIPPED -> pipeline can synthesize & finish cleanly!
				shouldSynthesize = true
				wsID = rt.workspace.ID
			}
		case !hasActiveStates:
			shouldSynthesize = true
			wsID = rt.workspace.ID
		}
	}
	if shouldSynthesize && rt.run.EnableVerifier {
		if le := rt.run.Layers[layerID]; le != nil {
			le.CurrentPhase = "verifier"
		}
	}
	e.mu.Unlock()

	if len(wakeLayers) > 0 {
		for _, wid := range wakeLayers {
			go e.runLayer(rt, wid)
		}
		return
	}
	if deadlockSnap != nil {
		e.emitPipelineEvent(wsID, deadlockLayerID, "pipeline", StateFailed, deadlockMsg, deadlockSnap)
		e.notifyRunLifecycle(deadlockSnap)
		return
	}
	if lifecycleSnap != nil {
		e.notifyRunLifecycle(lifecycleSnap)
		return
	}
	if !shouldSynthesize {
		return
	}

	synthesis := e.runVerifierAndSynthesize(rt)

	changesRequested := synthesis != nil && (synthesis.Verdict == "CHANGES_REQUESTED" || synthesis.Verdict == "FAILED" || synthesis.VerifierVerdict == "CHANGES_REQUESTED")
	finalLayerState := StateDone
	reviewLayerID := layerID

	e.mu.Lock()
	var finalSnap *PipelineRun
	var fixTargets []string
	var fixSnap *PipelineRun
	var fixIter, fixMaxLoops int
	var fixFindings string
	runID := rt.run.ID
	if rt.run.Status == RunRunning && rt.activeCount == 0 && rt.ctx.Err() == nil {
		rt.run.Synthesis = synthesis
		if changesRequested {
			reason := strings.TrimSpace(synthesis.VerifierOutput)
			if reason == "" {
				reason = strings.TrimSpace(synthesis.Summary)
			}
			if reason == "" {
				reason = "Verifier meldet VERDICT: CHANGES_REQUESTED"
			}

			maxLoops := effectiveMaxVerifierFixLoops(rt.run.AutoRetry, rt.run.MaxVerifierFixLoops)
			withinBudget := rt.run.MaxCostUSD <= 0 || rt.runCostUSD < rt.run.MaxCostUSD
			if rt.run.AutoRetry && maxLoops > 0 && rt.run.VerifierFixCount < maxLoops && withinBudget {
				// Prefer targeted re-runs when the verifier identified specific AFFECTED_LAYERS
				// in a multi-repo run; otherwise fall back to all completed non-orchestrator layers.
				affectedSet := make(map[string]bool)
				if synthesis != nil {
					for _, aid := range synthesis.AffectedLayers {
						affectedSet[aid] = true
					}
				}
				collectTargets := func(filterAffected bool) []string {
					var targets []string
					for _, id := range rt.run.LayerOrder {
						if filterAffected && !affectedSet[id] {
							continue
						}
						le := rt.run.Layers[id]
						if le == nil || le.Status != StateDone {
							continue
						}
						if isReadOnlyOrchestrator(le.Role, le.Access) {
							continue
						}
						if cfg, ok := rt.layerConfigs[id]; ok && config.IsOrchestratorRole(cfg.Role) {
							continue
						}
						targets = append(targets, id)
					}
					return targets
				}
				if len(affectedSet) > 0 {
					fixTargets = collectTargets(true)
				}
				if len(fixTargets) == 0 {
					fixTargets = collectTargets(false)
				}
			}

			if len(fixTargets) > 0 {
				rt.run.VerifierFixCount++
				fixIter = rt.run.VerifierFixCount
				fixMaxLoops = maxLoops
				fixFindings = reason
				retryLog := fmt.Sprintf("[Verifier-Fix-Loop %d/%d — VERDICT: CHANGES_REQUESTED]\n%s", fixIter, fixMaxLoops, reason)
				for _, tid := range fixTargets {
					le := rt.run.Layers[tid]
					le.RetryCount++
					le.LastError = reason
					le.CurrentPhase = "verifier-fix"
					le.LayerOnly = true
					prevCtx := rt.pendingContext[tid]
					prevCtx.RetryErrorLog = retryLog
					prevCtx.PriorErrorReason = fmt.Sprintf("Verifier fordert Änderungen an (Fix-Loop %d/%d)", fixIter, fixMaxLoops)
					rt.pendingContext[tid] = prevCtx
					rt.activeCount++
					e.transitionLocked(rt, tid, StateQueued, fmt.Sprintf("Autonomer Verifier-Fix-Loop (%d/%d): behebe Verifier-Befunde auf %s", fixIter, fixMaxLoops, le.LayerName))
				}
				refreshActiveLayersLocked(rt)
				refreshRunDerivedFieldsLocked(rt)
				e.persistRunLocked(rt)
				fixSnap = cloneRun(rt.run)
			} else {
				finalLayerState = StateNeedsReview
				if _, exists := rt.run.Layers[reviewLayerID]; !exists {
					if len(synthesis.CompletedLayers) > 0 {
						reviewLayerID = synthesis.CompletedLayers[len(synthesis.CompletedLayers)-1]
					} else {
						reviewLayerID = rt.run.StartLayer
					}
				}
				if le := rt.run.Layers[reviewLayerID]; le != nil {
					le.LastError = reason
					le.CurrentPhase = "verifier"
				}
				rt.run.Status = RunBlocked
				if rt.run.BlockedLayers == nil {
					rt.run.BlockedLayers = make(map[string]string)
				}
				rt.run.BlockedLayers[reviewLayerID] = reason
				rt.run.BlockedLayer = reviewLayerID
				rt.run.BlockedReason = reason
				e.transitionLocked(rt, reviewLayerID, StateNeedsReview, fmt.Sprintf("Verifier fordert Änderungen an: %s", truncateRunes(reason, 400, "…")))
				finalSnap = cloneRun(rt.run)
			}
		} else {
			if le := rt.run.Layers[layerID]; le != nil && le.Status == StateDone {
				le.CurrentPhase = "done"
			}
			rt.run.Status = RunDone
			rt.run.FinishedAt = time.Now().UTC()
			if rt.run.AutoMergeToDevelop && rt.run.UseWorktrees && (synthesis == nil || synthesis.VerifierVerdict != VerifierVerdictUnverified) {
				rt.run.AutoMergeStatus = "pending"
				rt.run.AutoMergeError = ""
			}
			refreshRunDerivedFieldsLocked(rt)
			e.persistRunLocked(rt)
			finalSnap = cloneRun(rt.run)
		}
	}
	e.mu.Unlock()

	if len(fixTargets) > 0 {
		fixMsg := fmt.Sprintf("Autonomer Verifier→Builder Fix-Loop (%d/%d) gestartet für Ebenen: %s", fixIter, fixMaxLoops, strings.Join(fixTargets, ", "))
		e.emitPipelineEvent(wsID, fixTargets[0], "pipeline", StateQueued, fixMsg, fixSnap)
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			SpanID:      fmt.Sprintf("span-verifier-fix-%s-%d", runID, fixIter),
			Subagent:    "master",
			Type:        bus.EventHandoff,
			Message:     fixMsg,
			Data: map[string]any{
				"pipelineRun":         fixSnap,
				"synthesis":           synthesis,
				"verifierFixCount":    fixIter,
				"maxVerifierFixLoops": fixMaxLoops,
				"targetLayers":        fixTargets,
				"findings":            truncateRunes(fixFindings, 1200, "…"),
			},
		})
		for _, tid := range fixTargets {
			go e.runLayer(rt, tid)
		}
		return
	}

	if finalSnap == nil {
		return
	}

	finalMsg := fmt.Sprintf("Pipeline %s erfolgreich abgeschlossen.", runID)
	if changesRequested {
		finalMsg = fmt.Sprintf("Pipeline %s erfordert Änderungen (Verifier: CHANGES_REQUESTED).", runID)
	}
	if synthesis != nil && synthesis.Summary != "" {
		finalMsg = synthesis.Summary
	}
	e.emitPipelineEvent(wsID, reviewLayerID, "pipeline", finalLayerState, finalMsg, finalSnap)
	if synthesis != nil {
		data := map[string]any{"pipelineRun": finalSnap, "synthesis": synthesis}
		if finalSnap.Status == RunDone {
			// Scheduler automations with triggerEvent "pipeline.completed" key off these fields.
			data["event"] = "pipeline.completed"
			data["pipelineStatus"] = string(RunDone)
		}
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			SpanID:      "span-synthesis-" + runID,
			Subagent:    "master",
			Type:        bus.EventHandoff,
			Message:     synthesis.Summary,
			Data:        data,
		})
	}
	e.notifyRunLifecycle(finalSnap)

	if !changesRequested && finalSnap.Status == RunDone {
		needLayerPRs, needLayerDeploy := e.hasAutoDeployLayers(wsID, runID)
		shouldPR := finalSnap.AutoCreatePRs || needLayerPRs
		shouldMerge := finalSnap.AutoMergeToDevelop && finalSnap.UseWorktrees
		if (shouldPR || shouldMerge || needLayerDeploy) && synthesis != nil && synthesis.VerifierVerdict == VerifierVerdictUnverified {
			skipMsg := "Auto-Merge/Auto-PR/Auto-Deploy übersprungen: Verifier ohne gültiges Urteil (UNVERIFIED) — bitte manuell prüfen."
			skipSnap := finalSnap
			e.mu.Lock()
			if cur, ok := e.runs[runID]; ok && cur == rt {
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: time.Now().UTC(),
					LayerID:   rt.run.StartLayer,
					State:     StateDone,
					Message:   skipMsg,
				})
				if shouldMerge {
					rt.run.AutoMergeStatus = "skipped"
					rt.run.AutoMergeError = skipMsg
				}
				e.persistRunLocked(rt)
				skipSnap = cloneRun(rt.run)
			}
			e.mu.Unlock()
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    "pipeline",
				AgentName:   "master",
				RunID:       runID,
				Type:        bus.EventError,
				Message:     skipMsg,
				Data:        map[string]any{"pipelineRun": skipSnap, "synthesis": synthesis},
			})
			e.notifyRunLifecycle(skipSnap)
			return
		}
		if shouldPR || shouldMerge || needLayerDeploy {
			go func() {
				if shouldPR {
					e.autoCreateLinkedPRs(wsID, runID, finalSnap.AutoPRDraft)
				}
				if shouldMerge {
					e.autoMergeRunToDevelop(wsID, runID)
				}
				if needLayerDeploy {
					e.autoDeployRun(wsID, runID)
				}
			}()
		}
	}
}

func effectiveMaxVerifierFixLoops(autoRetry bool, configured int) int {
	if !autoRetry {
		return 0
	}
	if configured <= 0 {
		return 1
	}
	if configured > 3 {
		return 3
	}
	return configured
}

func (e *Engine) autoCreateLinkedPRs(workspaceID, runID string, draft bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	review, err := e.ReviewRunWithOptions(ctx, workspaceID, runID, true, "")
	if err != nil {
		e.recordAutoPRError(workspaceID, runID, fmt.Sprintf("Auto-PR Review fehlgeschlagen: %v", err), nil)
		return
	}
	if review == nil || review.ChangedRepos == 0 {
		return
	}

	autoMergeWhenGreen := !draft
	res, err := e.CreateLinkedPRs(ctx, workspaceID, runID, CreatePRsRequest{
		Draft:              draft,
		AutoMergeWhenGreen: &autoMergeWhenGreen,
	})
	var errMsgs []string
	if err != nil {
		errMsgs = append(errMsgs, err.Error())
	}
	createdCount := 0
	if res != nil {
		for _, item := range res.Results {
			if strings.TrimSpace(item.URL) != "" {
				createdCount++
			}
			if strings.TrimSpace(item.Error) != "" {
				errMsgs = append(errMsgs, fmt.Sprintf("%s: %s", item.LayerID, item.Error))
			}
		}
	}
	if len(errMsgs) > 0 {
		e.recordAutoPRError(workspaceID, runID, strings.Join(errMsgs, "; "), res)
		return
	}
	if createdCount == 0 {
		return
	}

	e.mu.Lock()
	var snap *PipelineRun
	if rt, ok := e.runs[runID]; ok && rt != nil && rt.run != nil {
		rt.run.AutoPRError = ""
		e.persistRunLocked(rt)
		snap = cloneRun(rt.run)
	}
	e.mu.Unlock()

	if snap != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Auto-PR abgeschlossen: %d verknüpfte(r) Pull Request(s) erstellt", createdCount),
			Data: map[string]any{
				"autoCreatePRs": true,
				"pipelineRun":   snap,
				"prResults":     res.Results,
			},
		})
	}
}

func (e *Engine) recordAutoPRError(workspaceID, runID, errMsg string, res *LinkedPRsResult) {
	e.mu.Lock()
	var snap *PipelineRun
	if rt, ok := e.runs[runID]; ok && rt != nil && rt.run != nil {
		rt.run.AutoPRError = errMsg
		rt.run.History = append(rt.run.History, TransitionRecord{
			Timestamp: time.Now().UTC(),
			LayerID:   rt.run.StartLayer,
			State:     StateDone,
			Message:   "Auto-PR Fehler: " + errMsg,
		})
		e.persistRunLocked(rt)
		snap = cloneRun(rt.run)
	}
	e.mu.Unlock()

	data := map[string]any{
		"autoCreatePRs": true,
		"error":         errMsg,
	}
	if snap != nil {
		data["pipelineRun"] = snap
	}
	if res != nil {
		data["prResults"] = res.Results
	}
	e.bus.Publish(bus.Event{
		WorkspaceID: workspaceID,
		Provider:    "pipeline",
		AgentName:   "master",
		RunID:       runID,
		Type:        bus.EventError,
		Message:     fmt.Sprintf("Auto-PR Fehler für Pipeline %s: %s", runID, errMsg),
		Data:        data,
	})
}

func (e *Engine) runLayer(rt *runRuntime, layerID string) {
	defer e.onWorkerExit(rt, layerID)
	defer func() {
		if rec := recover(); rec != nil {
			e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Interner Fehler auf Ebene %s abgefangen (Auto-Recovery): %v", layerID, rec))
		}
	}()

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
	if le == nil {
		// Layer added to the workspace after this run started: no execution record to run against.
		e.mu.Unlock()
		return
	}
	var retryOv layerRetryOverride
	var hasRetryOv bool
	if rt.layerOverrides != nil {
		retryOv, hasRetryOv = rt.layerOverrides[layerID]
		delete(rt.layerOverrides, layerID)
	}
	providerID := le.Provider
	if hasRetryOv && retryOv.Provider != "" {
		providerID = retryOv.Provider
		le.Provider = providerID
	}
	repoDir := resolveLayerExecDir(rt.workspace, layerCfg)

	// Resolve declarative subagent persona from .agent/agents/*.md (explicit profile -> plan -> role fallback).
	var subagentSpec *config.SubagentSpec
	profileRef := strings.TrimSpace(layerCfg.AgentProfile)
	if profileRef == "" {
		profileRef = strings.TrimSpace(le.AgentProfile)
	}
	if profileRef != "" {
		if sp, found := config.LoadSubagent(repoDir, profileRef); found {
			subagentSpec = &sp
		} else if sp, found := config.LoadSubagent(rt.workspace.Path, profileRef); found {
			subagentSpec = &sp
		}
	}
	if subagentSpec == nil {
		if sp, found := config.ResolveDefaultSubagentForRole(repoDir, layerCfg.Role); found {
			subagentSpec = &sp
		} else if sp, found := config.ResolveDefaultSubagentForRole(rt.workspace.Path, layerCfg.Role); found {
			subagentSpec = &sp
		}
	}
	if subagentSpec != nil {
		le.AgentProfile = subagentSpec.ID
		if le.Access == "" {
			le.Access = subagentSpec.Access
		}
	}

	resolvedModel, resolvedEffort, routingReason := ResolveExecutionModelWithSpec(layerCfg, subagentSpec, providerID, le.RetryCount)
	if hasRetryOv {
		if retryOv.Model != "" {
			resolvedModel = retryOv.Model
			routingReason = "Retry-Override (" + retryOv.Model + ")"
		}
		if retryOv.Effort != "" {
			resolvedEffort = retryOv.Effort
			if retryOv.Model == "" {
				routingReason = "Retry-Override (Effort: " + retryOv.Effort + ")"
			}
		}
	}
	le.Model = resolvedModel
	le.Effort = resolvedEffort
	le.RoutingReason = routingReason

	timeoutSec := layerCfg.TimeoutSec
	if timeoutSec == 0 && subagentSpec != nil && subagentSpec.TimeoutSec != 0 {
		timeoutSec = subagentSpec.TimeoutSec
	}
	if timeoutSec == 0 && rt.run.TimeoutSec != 0 {
		timeoutSec = rt.run.TimeoutSec
	}
	if timeoutSec == 0 {
		timeoutSec = defaultLayerTimeoutSec
	}
	if timeoutSec < 0 {
		timeoutSec = 0 // explicitly disabled
	}
	le.TimeoutSec = timeoutSec

	accessMode := strings.ToLower(strings.TrimSpace(le.Access))
	if accessMode == "" && config.IsOrchestratorRole(layerCfg.Role) {
		accessMode = config.AccessReadOnly
		le.Access = config.AccessReadOnly
	}
	isReadOnly := accessMode == config.AccessReadOnly
	spanID := le.SpanID
	if spanID == "" {
		spanID = "span-" + rt.run.ID + "-" + sanitizeFileToken(layerID)
		le.SpanID = spanID
	}

	inputCtx := rt.pendingContext[layerID]
	delete(rt.pendingContext, layerID)
	if mergedArtifacts := rt.pendingInputs[layerID]; len(mergedArtifacts) > 0 {
		inputCtx.Artifacts = append([]UpstreamArtifact(nil), mergedArtifacts...)
		delete(rt.pendingInputs, layerID)
	}
	var plannedTask *PlannedLayerTask
	if rt.run.Plan != nil {
		if pt, exists := rt.run.Plan.Tasks[layerID]; exists {
			cp := pt
			plannedTask = &cp
		}
	}

	runCtx := rt.ctx
	wsID := rt.workspace.ID
	runID := rt.run.ID
	ticket := rt.run.Ticket
	autoRetry := rt.run.AutoRetry
	strictOutcome := rt.run.StrictOutcome
	maxCostUSD := rt.run.MaxCostUSD
	currentRunCost := rt.runCostUSD
	wantWorktree := !isReadOnly && (rt.run.UseWorktrees || layerCfg.UseWorktree)

	le.StartedAt = time.Now().UTC()
	le.FinishedAt = time.Time{}
	le.LastError = ""
	le.HookStatus = ""
	le.HookOutput = ""
	le.CurrentPhase = "worktree"
	le.MissingOutcomeMarker = false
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
	agentProfile := le.AgentProfile
	usingWorktree := le.UsingWorktree
	branchFn := e.branchEnsurer
	worktreeFn := e.worktreeEnsurer
	hookFn := e.hookRunner
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, layerID, providerID, StateRunning, fmt.Sprintf("Ephemere Session für %s gestartet", layerCfg.Name), snapStart)

	// 1. Budget guardian & per-run cost cap check
	allowed, budgetSt, releaseBudget := e.guardian.AllowRun(providerID)
	defer releaseBudget()
	if !allowed {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, budgetSt.Reason)
		return
	}
	if maxCostUSD > 0 && currentRunCost >= maxCostUSD {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit erreicht ($%.2f / $%.2f) — Retry mit höherem Kostenlimit fortsetzen", currentRunCost, maxCostUSD))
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
			usingWorktree = true
			e.mu.Lock()
			le.WorkDir = wtRes.WorkDir
			le.WorktreeRoot = wtRes.WorktreeRoot
			le.UsingWorktree = true
			le.Branch = wtRes.Branch
			if strings.TrimSpace(le.BaseBranch) == "" {
				le.BaseBranch = wtRes.BaseBranch
			}
			le.DirtyWarning = false
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   layerID,
				State:     StateRunning,
				Message:   wtRes.Message,
			})
			e.persistRunLocked(rt)
			e.mu.Unlock()
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    agentProfile,
				Type:        bus.EventTask,
				Message:     wtRes.Message,
			})
		} else if wtErr != nil {
			// Graceful fallback to repoDir (e.g. non-git directory)
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    agentProfile,
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Worktree-Fallback auf %s (%v)", repoDir, wtErr),
			})
		}
	}

	// Per-directory execution lock: different repos or distinct worktrees run 100% in parallel!
	unlockExec := e.acquireRepoLock("exec:" + execDir)
	defer unlockExec()

	if !usingWorktree && !isReadOnly && layerCfg.AutoBranchPrefix != "" && branchFn != nil {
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
		e.persistRunLocked(rt)
		e.mu.Unlock()
		if brErr != nil {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    agentProfile,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Git Auto-Branch Warnung (%s): %v", layerCfg.Name, brErr),
			})
		} else if brRes.Message != "" {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    agentProfile,
				Type:        bus.EventTask,
				Message:     brRes.Message,
			})
		}
	}

	// Capture base ref for post-run committed diff-gate (baseBranch for worktrees, or pre-run HEAD SHA otherwise)
	e.mu.RLock()
	baseRef := strings.TrimSpace(le.BaseBranch)
	usingWT := le.UsingWorktree
	e.mu.RUnlock()
	if !usingWT || baseRef == "" {
		if sha := captureHeadSHA(runCtx, execDir); sha != "" {
			baseRef = sha
		}
	}

	// 3. Remove any stale state/done_<layer>.md before starting fresh ephemeral session
	if execDir != "" && !isReadOnly {
		_ = os.Remove(DoneFilePath(execDir, layerID))
	}

	// Capture git baseline if Read-Only mode is enforced for this layer
	var readOnlyBefore map[string]string
	if isReadOnly && execDir != "" {
		readOnlyBefore = gitops.SnapshotDirtyFiles(execDir)
	}

	// 4. Resolve provider & assemble ephemeral context
	e.mu.Lock()
	le.CurrentPhase = "context"
	e.mu.Unlock()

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
	personaBlock := ""
	var allowedTools []string
	if subagentSpec != nil {
		personaBlock = config.RenderSubagentPromptBlock(personaRulesDir(execDir, rt.workspace.Path), *subagentSpec, 3500)
		allowedTools = append([]string(nil), subagentSpec.AllowedMCPTools...)
	}

	e.mu.RLock()
	priorAnswers := append([]HumanAnswerRecord(nil), rt.run.HumanAnswers...)
	retryCount := le.RetryCount
	visitCnt := rt.visitCount[layerID]
	isHubOrchestrator := config.IsOrchestratorRole(layerCfg.Role) && len(rt.workspace.Layers) > 1
	var hubRunSnap *PipelineRun
	var multiRepoMapBlock string
	isHubMediation := inputCtx.UpstreamRequest != "" || inputCtx.UpstreamResult != ""
	if isHubOrchestrator {
		hubRunSnap = cloneRun(rt.run)
		if !isHubMediation {
			for _, fr := range rt.resumeStack {
				if fr.TargetLayerID == layerID {
					isHubMediation = true
					break
				}
			}
		}
	} else if len(rt.workspace.Layers) > 1 {
		multiRepoMapBlock = buildMultiRepoSiblingContextLocked(rt, layerID)
	}
	e.mu.RUnlock()
	if len(priorAnswers) > 0 {
		inputCtx.PriorAnswers = priorAnswers
	}
	if !isReadOnly && (retryCount > 0 || visitCnt > 1 || len(priorAnswers) > 0 || inputCtx.PriorErrorReason != "" || inputCtx.ContinuationNote != "") {
		inputCtx.WorktreeResumeSummary = buildWorktreeResumeSnapshot(execDir)
	}

	prompt := buildEphemeralPrompt(layerCfg, ticket, pol, personaBlock, memBlock, sshBlock, plannedTask, inputCtx)
	if isHubOrchestrator {
		if hubBlock := buildSteuererHubPromptContext(rt.workspace, layerCfg, hubRunSnap, isHubMediation); hubBlock != "" {
			prompt = hubBlock + "\n\n" + prompt
		}
	} else {
		var focusFiles []string
		if plannedTask != nil {
			focusFiles = plannedTask.FocusFiles
		}
		if graphBlock := buildSmartGraphContext(execDir, ticket, focusFiles); graphBlock != "" {
			prompt = graphBlock + "\n" + prompt
		}
		if multiRepoMapBlock != "" {
			prompt = multiRepoMapBlock + "\n\n" + prompt
		}
		if isoNotice := buildSpokeIsolationNotice(rt.workspace, layerCfg); isoNotice != "" {
			prompt = isoNotice + "\n\n" + prompt
		}
	}

	var outputBuf strings.Builder
	var errorOutBuf strings.Builder
	recordedExactUsage := false
	var livePartialIn, livePartialOut, livePartialCache, livePartialTotal int64
	var livePartialCost float64
	usageMeta := telemetry.UsageMeta{
		Model:       resolvedModel,
		Purpose:     "pipeline",
		AgentName:   "pipeline:" + layerID,
		LayerID:     layerID,
		TaskSummary: ticket,
		JobID:       runID,
	}

	var layerWatchdog *providers.IdleWatchdog
	layerCtx := runCtx
	if timeoutSec > 0 {
		layerWatchdog = providers.NewIdleWatchdog(runCtx, time.Duration(timeoutSec)*time.Second, execDir)
		layerCtx = layerWatchdog.Context()
		defer layerWatchdog.Stop()
	}
	layerRunCtx, layerRunCancel := context.WithCancel(layerCtx)
	defer layerRunCancel()

	var costLimitHit bool
	var costAtLimit float64
	var budgetStopReason string
	var openQuestions []map[string]any
	layerMaxTokens := layerCfg.MaxTokens
	tokenBudgetWarned := false

	e.mu.Lock()
	le.CurrentPhase = "agent"
	le.LastActivityAt = time.Now().UTC()
	le.LastActivityMsg = "Session gestartet"
	subagentName := le.AgentProfile
	e.mu.Unlock()

	stopLiveMonitor := e.startLayerLiveMonitor(layerRunCtx, rt, layerID, providerID, spanID, execDir, layerWatchdog)
	defer stopLiveMonitor()

	err := prov.Run(layerRunCtx, providers.RunRequest{
		WorkspaceID:   wsID,
		WorkspacePath: execDir,
		Prompt:        prompt,
		AgentName:     "pipeline:" + layerID,
		Mode:          "pipeline",
		Model:         resolvedModel,
		Effort:        resolvedEffort,
		ReadOnly:      isReadOnly,
		AllowedTools:  allowedTools,
	}, func(line providers.ParsedLine) {
		layerWatchdog.Touch()
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')
		if qs := providers.ExtractQuestionsFromParsedLine(line); len(qs) > 0 {
			openQuestions = qs
		} else if line.EventType == bus.EventChat && strings.TrimSpace(line.Message) != "" {
			openQuestions = nil // the agent kept working after asking, so the question was not its last turn
		}
		if line.EventType == bus.EventStderr || line.EventType == bus.EventError ||
			strings.Contains(line.Raw, `"type":"error"`) || strings.Contains(line.Raw, `"is_error":true`) {
			errorOutBuf.WriteString(line.Message)
			errorOutBuf.WriteByte('\n')
		}

		var usageRec *telemetry.UsageRecord
		usageIsAggregate := false
		usageIsLivePreview := false
		if line.Usage != nil {
			rec := e.tracker.RecordFromHintWithMeta(wsID, providerID, line.Usage, usageMeta)
			if rec.TotalTokens > 0 || rec.CostUSD > 0 {
				recordedExactUsage = true
				usageRec = &rec
				usageIsAggregate = line.Usage.IsAggregate
			}
		} else if liveMap, ok := line.Data["liveUsage"].(map[string]any); ok && len(liveMap) > 0 {
			// Cumulative per-step live preview from AntigravityAdapter.Run (never persisted to Tracker
			// so the terminal IsAggregate event remains the single source of billing truth).
			inTok := int64FromMap(liveMap, "inputTokens")
			outTok := int64FromMap(liveMap, "outputTokens")
			cacheRead := int64FromMap(liveMap, "cacheReadTokens")
			cacheWrite := int64FromMap(liveMap, "cacheWriteTokens")
			totTok := int64FromMap(liveMap, "totalTokens")
			costUSD := float64FromMap(liveMap, "costUsd")
			if totTok == 0 && (inTok > 0 || outTok > 0 || cacheRead > 0 || cacheWrite > 0) {
				totTok = inTok + outTok + cacheRead + cacheWrite
			}
			if totTok > 0 || costUSD > 0 {
				preview := telemetry.UsageRecord{
					InputTokens:      inTok,
					OutputTokens:     outTok,
					CacheReadTokens:  cacheRead,
					CacheWriteTokens: cacheWrite,
					TotalTokens:      totTok,
					CostUSD:          costUSD,
				}
				usageRec = &preview
				usageIsLivePreview = true
			}
		} else if !isDeferredStepLine(line) {
			if parsedRec, ok := telemetry.ParseUsageLine(wsID, providerID, line.Raw); ok {
				telemetry.ApplyMeta(parsedRec, usageMeta)
				rec := e.tracker.Record(*parsedRec)
				if rec.TotalTokens > 0 || rec.CostUSD > 0 {
					recordedExactUsage = true
					usageRec = &rec
				}
			}
		}

		if usageRec != nil && !usageIsLivePreview {
			releaseBudget()
			if budgetStopReason == "" {
				if ok, st := e.guardian.CheckMidRunBudget(providerID); !ok {
					budgetStopReason = st.Reason
					layerRunCancel()
				}
			}
		}

		nowLine := time.Now().UTC()
		activityLabel := strings.TrimSpace(line.Message)
		if line.ToolName != "" {
			activityLabel = "Tool: " + line.ToolName
		}
		activityLabel = truncateRunes(activityLabel, 160, "…")

		var triggerCostCancel bool
		var emitTokenWarn bool
		var usedTokensAtWarn int64
		var hasLiveUsage bool
		var liveRunCost, liveLayerCost float64
		var liveLayerTokens, liveRunTokens int64
		e.mu.Lock()
		if usageRec != nil {
			if (usageIsAggregate || usageIsLivePreview) && (livePartialTotal > 0 || livePartialCost > 0) {
				subtractLayerUsageLocked(rt, le, livePartialIn, livePartialOut, livePartialCache, livePartialTotal, livePartialCost)
				livePartialIn, livePartialOut, livePartialCache, livePartialTotal = 0, 0, 0, 0
				livePartialCost = 0
			}
			accumulateLayerUsageLocked(rt, le, *usageRec)
			if !usageIsAggregate {
				cacheTok := usageRec.CacheReadTokens + usageRec.CacheWriteTokens
				totTok := usageRec.TotalTokens
				if totTok == 0 && (usageRec.InputTokens > 0 || usageRec.OutputTokens > 0 || cacheTok > 0) {
					totTok = usageRec.InputTokens + usageRec.OutputTokens + cacheTok
				}
				livePartialIn += usageRec.InputTokens
				livePartialOut += usageRec.OutputTokens
				livePartialCache += cacheTok
				livePartialTotal += totTok
				livePartialCost += usageRec.CostUSD
			}
			hasLiveUsage = true
			liveRunCost = rt.runCostUSD
			liveLayerCost = le.CostUSD
			liveLayerTokens = le.TotalTokens
			liveRunTokens = rt.run.TotalTokens
			if maxCostUSD > 0 && rt.runCostUSD >= maxCostUSD && !costLimitHit {
				costLimitHit = true
				costAtLimit = rt.runCostUSD
				triggerCostCancel = true
			}
			if layerMaxTokens > 0 && le.TotalTokens > layerMaxTokens && !tokenBudgetWarned {
				tokenBudgetWarned = true
				emitTokenWarn = true
				usedTokensAtWarn = le.TotalTokens
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: nowLine,
					LayerID:   layerID,
					State:     StateRunning,
					Message:   fmt.Sprintf("Token-Budget überschritten (%d / %d Tokens)", usedTokensAtWarn, layerMaxTokens),
				})
			}
		}
		le.LastActivityAt = nowLine
		if activityLabel != "" {
			le.LastActivityMsg = activityLabel
		}
		le.EventCount++
		if line.ToolName != "" || line.EventType == bus.EventToolCall {
			le.ToolCallCount++
		}
		appendLayerOutputTailLocked(rt, layerID, line.Message)
		e.mu.Unlock()

		if emitTokenWarn {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    subagentName,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Token-Budget-Warnung auf Ebene %s: %d / %d Tokens überschritten", layerCfg.Name, usedTokensAtWarn, layerMaxTokens),
				Data: map[string]any{
					"pipelineRunId": runID,
					"layerId":       layerID,
					"warning":       "token_budget_exceeded",
					"usedTokens":    usedTokensAtWarn,
					"maxTokens":     layerMaxTokens,
				},
			})
		}

		if triggerCostCancel {
			layerRunCancel()
		}

		evData := map[string]any{"pipelineRunId": runID, "layerId": layerID}
		if line.ToolName != "" {
			evData["toolName"] = line.ToolName
		}
		if hasLiveUsage {
			evData["runCostUsd"] = liveRunCost
			evData["layerCostUsd"] = liveLayerCost
			evData["layerTokens"] = liveLayerTokens
			evData["totalTokens"] = liveRunTokens
		}
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    providerID,
			AgentName:   "pipeline:" + layerID,
			RunID:       runID,
			SpanID:      spanID,
			Subagent:    subagentName,
			Type:        line.EventType,
			Message:     line.Message,
			Data:        evData,
		})
	})
	stopLiveMonitor()

	if !recordedExactUsage && (len(prompt) > 0 || outputBuf.Len() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(wsID, providerID, prompt, outputBuf.String(), usageMeta)
		rec := e.tracker.Record(fallback)
		var emitTokenWarn bool
		var usedTokensAtWarn int64
		e.mu.Lock()
		accumulateLayerUsageLocked(rt, le, rec)
		if maxCostUSD > 0 && rt.runCostUSD >= maxCostUSD && !costLimitHit {
			costLimitHit = true
			costAtLimit = rt.runCostUSD
		}
		if layerMaxTokens > 0 && le.TotalTokens > layerMaxTokens && !tokenBudgetWarned {
			tokenBudgetWarned = true
			emitTokenWarn = true
			usedTokensAtWarn = le.TotalTokens
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   layerID,
				State:     StateRunning,
				Message:   fmt.Sprintf("Token-Budget überschritten (%d / %d Tokens)", usedTokensAtWarn, layerMaxTokens),
			})
		}
		e.mu.Unlock()
		if emitTokenWarn {
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    providerID,
				AgentName:   "pipeline:" + layerID,
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    subagentName,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Token-Budget-Warnung auf Ebene %s: %d / %d Tokens überschritten", layerCfg.Name, usedTokensAtWarn, layerMaxTokens),
				Data: map[string]any{
					"pipelineRunId": runID,
					"layerId":       layerID,
					"warning":       "token_budget_exceeded",
					"usedTokens":    usedTokensAtWarn,
					"maxTokens":     layerMaxTokens,
				},
			})
		}
	}

	if costLimitHit {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit während Ausführung erreicht ($%.2f / $%.2f) — Retry mit höherem Kostenlimit fortsetzen", costAtLimit, maxCostUSD))
		return
	}
	if budgetStopReason != "" && runCtx.Err() == nil {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, "Während der Ausführung gestoppt: "+budgetStopReason)
		return
	}

	if layerWatchdog.TimedOut() || errors.Is(err, context.DeadlineExceeded) {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Ebene %s ist inaktiv/stuck (Timeout nach %ds ohne Output oder Datei-Aktivität)", layerCfg.Name, timeoutSec))
		return
	}

	if errors.Is(err, context.Canceled) || runCtx.Err() != nil {
		e.mu.Lock()
		if rt.ctx != runCtx {
			// stale worker of a restarted run owns no state
			e.mu.Unlock()
			return
		}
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
		e.notifyRunLifecycle(snap)
		return
	}

	if err != nil {
		errContextOut := errorOutBuf.String()
		if strings.TrimSpace(errContextOut) == "" {
			errContextOut = outputBuf.String()
		}
		if isTransientProviderError(err, errContextOut) && runCtx.Err() == nil {
			e.mu.Lock()
			canHeal := rt.transientHeals[layerID] < 2
			attempt := rt.transientHeals[layerID] + 1
			e.mu.Unlock()
			if canHeal {
				backoff := 5 * time.Second
				if attempt >= 2 {
					backoff = 12 * time.Second
				}
				healMsg := fmt.Sprintf("Auto-Heal: vorübergehender Provider-Fehler (%v) — starte Versuch %d/2 nach %v neu", err, attempt, backoff)
				e.mu.Lock()
				e.transitionLocked(rt, layerID, StateQueued, healMsg)
				snapHeal := cloneRun(rt.run)
				e.mu.Unlock()
				e.emitPipelineEvent(wsID, layerID, providerID, StateQueued, healMsg, snapHeal)

				select {
				case <-runCtx.Done():
					e.mu.RLock()
					stale := rt.ctx != runCtx
					e.mu.RUnlock()
					if !stale {
						e.failLayer(rt, layerID, StateAborted, RunAborted, "Session während Auto-Heal abgebrochen")
					}
					return
				case <-time.After(backoff):
				}

				e.mu.Lock()
				if rt.ctx.Err() != nil || rt.run.Status == RunAborted {
					e.mu.Unlock()
					return
				}
				if rt.transientHeals == nil {
					rt.transientHeals = make(map[string]int)
				}
				rt.transientHeals[layerID]++
				rt.activeCount++
				// runLayer consumed the pending context; restore it so the heal keeps the upstream input.
				prevCtx := inputCtx
				prevCtx.PriorErrorReason = fmt.Sprintf("Vorübergehender Provider-Fehler: %v", err)
				rt.pendingContext[layerID] = prevCtx
				e.mu.Unlock()

				go e.runLayer(rt, layerID)
				return
			}
		}
		reason := fmt.Sprintf("Agent-Session fehlgeschlagen: %v", err)
		if strings.TrimSpace(errContextOut) != "" {
			reason += " — letzte Ausgabe: " + lastLines(errContextOut, 3, 500)
		}
		e.failLayer(rt, layerID, StateFailed, RunFailed, reason)
		return
	}

	// Self-healing Read-Only protection: ignore ephemeral/build/harness artifacts and
	// automatically revert any unexpected source writes instead of aborting the pipeline.
	if isReadOnly && readOnlyBefore != nil {
		after := gitops.SnapshotDirtyFiles(execDir)
		if violations := gitops.DiffDirtySnapshots(readOnlyBefore, after); len(violations) > 0 {
			backupDir := ""
			if e.store != nil {
				backupRoot := filepath.Join(e.store.DataDir(), "readonly-reverts")
				pruneReadOnlyBackups(backupRoot, runID, readOnlyBackupMaxAge, time.Now())
				backupDir = filepath.Join(backupRoot, runID, sanitizeFileToken(layerID), time.Now().UTC().Format("20060102-150405.000"))
			}
			reverted := revertReadOnlyViolations(execDir, backupDir, violations, readOnlyBefore, after)
			if len(reverted) > 0 {
				e.mu.Lock()
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: time.Now().UTC(),
					LayerID:   layerID,
					State:     StateRunning,
					Message:   fmt.Sprintf("Read-Only-Schutz: %d unerwartete Dateiänderung(en) auf Ebene %s automatisch zurückgesetzt (%s) — Sicherung: %s", len(reverted), layerCfg.Name, strings.Join(reverted, ", "), backupDir),
				})
				e.mu.Unlock()
			}
		}
	}

	// 5. Parse structured outcome (state/done_<layer>.md or stdout)
	outcome := ParseOutcome(execDir, layerID, outputBuf.String())
	if !outcome.ExplicitMarker && len(openQuestions) > 0 {
		outcome = SessionOutcome{Status: OutcomeBlocked, Reason: formatAgentQuestions(openQuestions), ExplicitMarker: true}
	}
	if !outcome.ExplicitMarker {
		e.mu.Lock()
		le.MissingOutcomeMarker = true
		e.mu.Unlock()
		if strictOutcome {
			e.failLayer(rt, layerID, StateNeedsReview, RunBlocked, fmt.Sprintf("Striktes Outcome-Protokoll: Ebene %s lieferte keinen expliziten STATUS-Block.", layerCfg.Name))
			return
		}
	}

	switch outcome.Status {
	case OutcomeFailed:
		reason := outcome.Reason
		if reason == "" {
			reason = outcome.Summary
		}
		if reason == "" {
			reason = "Agent meldet STATUS: FAILED."
		}
		e.failLayer(rt, layerID, StateFailed, RunFailed, reason)
		return

	case OutcomeNeedsReview:
		reason := outcome.Reason
		if reason == "" {
			reason = outcome.Summary
		}
		if reason == "" {
			reason = "Agent meldet STATUS: NEEDS_REVIEW."
		}
		e.failLayer(rt, layerID, StateNeedsReview, RunBlocked, reason)
		return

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
		if rt.run.BlockedLayers == nil {
			rt.run.BlockedLayers = make(map[string]string)
		}
		rt.run.BlockedLayers[layerID] = reason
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
			RunID:       runID,
			SpanID:      spanID,
			Subagent:    "master",
			Type:        bus.EventChat,
			Message:     fmt.Sprintf("[Pipeline %s · %s BLOCKED] %s", runID, layerCfg.Name, reason),
			Data:        map[string]any{"pipelineRun": snap, "layerId": layerID, "state": StateBlocked},
		})
		e.notifyRunLifecycle(snap)
		return

	case OutcomeNeedsUpstream:
		e.handleNeedsUpstream(rt, layerCfg, execDir, outcome)
		return

	default: // OutcomeDone
		e.handleDone(rt, layerCfg, execDir, baseRef, outcome, outputBuf.String(), inputCtx, hookFn, autoRetry)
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
	if !exists || !slices.Contains(callerCfg.CanRequest, targetID) {
		msg := fmt.Sprintf("Upstream-Anforderung von %s an %q nicht erlaubt (canRequest: %v)", callerCfg.ID, targetID, callerCfg.CanRequest)
		le.LastError = msg
		rt.run.Status = RunFailed
		rt.run.FinishedAt = time.Now().UTC()
		e.transitionLocked(rt, callerCfg.ID, StateFailed, msg)
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, callerCfg.ID, prov, StateFailed, msg, snap)
		e.notifyRunLifecycle(snap)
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
		e.notifyRunLifecycle(snap)
		return
	}

	rt.run.HopCount++
	frame := resumeFrame{
		CallerLayerID: callerCfg.ID,
		TargetLayerID: targetID,
		Request:       reqText,
	}
	upstreamCtx := layerInputContext{
		FromLayer:       callerCfg.ID,
		UpstreamRequest: reqText,
		ContractSummary: readContractExcerpt(callerExecDir, callerCfg.ContractFile),
	}

	targetExec := rt.run.Layers[targetID]
	targetProv := targetExec.Provider

	// If targetID (e.g. central Steuerer Hub or a busy spoke) is already active or awaiting upstream/approval,
	// queue this request cleanly instead of overwriting pendingContext or spawning a conflicting goroutine.
	targetBusy := isActiveWorkerState(targetExec.Status) || targetExec.Status == StateWaitingUpstream || targetExec.Status == StateAwaitingApproval
	if targetBusy {
		if rt.pendingUpstreamQueue == nil {
			rt.pendingUpstreamQueue = make(map[string][]queuedUpstreamRequest)
		}
		rt.pendingUpstreamQueue[targetID] = append(rt.pendingUpstreamQueue[targetID], queuedUpstreamRequest{
			Frame:   frame,
			Context: upstreamCtx,
		})
		e.transitionLocked(rt, callerCfg.ID, StateWaitingUpstream, fmt.Sprintf("Wartet in Warteschlange auf %s: %s", targetCfg.Name, reqText))
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, callerCfg.ID, prov, StateWaitingUpstream, fmt.Sprintf("%s wartet in Warteschlange auf %s (Hop %d/%d)", callerCfg.Name, targetCfg.Name, snap.HopCount, snap.MaxHops), snap)
		return
	}

	rt.resumeStack = append(rt.resumeStack, frame)
	rt.pendingContext[targetID] = upstreamCtx
	targetExec.UpstreamRequest = reqText

	e.transitionLocked(rt, callerCfg.ID, StateWaitingUpstream, fmt.Sprintf("Wartet auf Upstream %s: %s", targetCfg.Name, reqText))

	if targetCfg.RequireApproval {
		plannedBranch := ""
		if targetCfg.AutoBranchPrefix != "" {
			plannedBranch = targetCfg.AutoBranchPrefix + sanitizeFileToken(rt.run.ID+"-"+targetID)
		}
		ap := &ApprovalRequest{
			ID:           newPipelineID(),
			FromLayer:    callerCfg.ID,
			TargetLayer:  targetID,
			Request:      reqText,
			TargetBranch: plannedBranch,
			CreatedAt:    time.Now().UTC(),
		}
		rt.run.Status = RunAwaitingApproval
		if rt.run.PendingApprovals == nil {
			rt.run.PendingApprovals = make(map[string]*PendingApproval)
		}
		rt.run.PendingApprovals[targetID] = ap
		rt.run.PendingApproval = ap
		e.transitionLocked(rt, targetID, StateAwaitingApproval, fmt.Sprintf("Wartet auf Freigabe für Upstream-Anforderung von %s: %s", callerCfg.Name, reqText))
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		e.emitPipelineEvent(wsID, targetID, targetProv, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", targetCfg.Name, callerCfg.Name, targetCfg.Name, reqText), snap)
		e.notifyRunLifecycle(snap)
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
	baseRef string,
	outcome SessionOutcome,
	rawOutput string,
	inputCtx layerInputContext,
	hookFn HookRunner,
	autoRetry bool,
) {
	fromLayer := inputCtx.FromLayer
	e.mu.Lock()
	le := rt.run.Layers[layerCfg.ID]
	le.Summary = outcome.Summary
	wsID := rt.workspace.ID
	runCtx := rt.ctx
	prov := le.Provider
	leAccess := le.Access
	e.mu.Unlock()

	// Run postHook if configured (enforcing workspace blockedCommands policy first)
	if strings.TrimSpace(layerCfg.PostHook) != "" && hookFn != nil {
		e.mu.RLock()
		useCustomHook := e.customHookRunner
		runID := rt.run.ID
		spanID := le.SpanID
		subagentName := le.AgentProfile
		e.mu.RUnlock()

		hookDir := execDir
		hookCmd := strings.TrimSpace(layerCfg.PostHook)
		skipHook := false
		healNote := ""

		if !useCustomHook {
			healed := resolveAutoHealedHookWithBase(execDir, hookCmd, baseRef)
			hookDir = healed.Dir
			hookCmd = healed.Command
			skipHook = healed.Skip
			healNote = healed.Reason
		}

		if skipHook {
			e.mu.Lock()
			le.HookStatus = "SKIPPED"
			le.HookOutput = healNote
			e.transitionLocked(rt, layerCfg.ID, StateRunning, healNote)
			snapSkip := cloneRun(rt.run)
			e.mu.Unlock()
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateRunning, healNote, snapSkip)
		} else {
			pol, polErr := e.store.GetPolicy(wsID)
			if polErr != nil {
				pol = config.DefaultPolicy()
			}
			if blockErr := config.CheckCommandAllowed(pol, hookCmd); blockErr != nil {
				e.failLayer(rt, layerCfg.ID, StateFailedHook, RunFailed, blockErr.Error())
				return
			}
			startHookMsg := fmt.Sprintf("Führe postHook aus: %s", hookCmd)
			if healNote != "" {
				startHookMsg = healNote
			}
			hookStart := time.Now()
			e.mu.Lock()
			le.CurrentPhase = "post_hook"
			le.HookStatus = "RUNNING"
			le.LastActivityAt = time.Now().UTC()
			le.LastActivityMsg = "postHook: " + hookCmd
			e.transitionLocked(rt, layerCfg.ID, StateHookRunning, startHookMsg)
			snapHook := cloneRun(rt.run)
			e.mu.Unlock()
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateHookRunning, startHookMsg, snapHook)

			var hookOut string
			var hookErr error
			if useCustomHook {
				hookOut, hookErr = hookFn(runCtx, hookDir, hookCmd)
			} else {
				hookOut, hookErr = runStreamingHook(runCtx, hookDir, hookCmd, func(line string, isStderr bool) {
					evType := bus.EventStdout
					if isStderr {
						evType = bus.EventStderr
					}
					trimmed := strings.TrimSpace(line)
					e.mu.Lock()
					le.LastActivityAt = time.Now().UTC()
					le.LastActivityMsg = "postHook: " + truncateRunes(trimmed, 140, "…")
					le.EventCount++
					appendLayerOutputTailLocked(rt, layerCfg.ID, "[postHook] "+line)
					e.mu.Unlock()
					e.bus.Publish(bus.Event{
						WorkspaceID: wsID,
						Provider:    prov,
						AgentName:   "pipeline:" + layerCfg.ID,
						RunID:       runID,
						SpanID:      spanID,
						Subagent:    subagentName,
						Type:        evType,
						Message:     "[postHook] " + line,
						Data:        map[string]any{"pipelineRunId": runID, "layerId": layerCfg.ID, "postHook": true},
					})
				})
			}
			hookDurSec := time.Since(hookStart).Seconds()
			if errors.Is(hookErr, context.Canceled) || runCtx.Err() != nil {
				e.mu.Lock()
				le.HookRuntimeSec = hookDurSec
				stale := rt.ctx != runCtx
				e.mu.Unlock()
				if !stale {
					e.failLayer(rt, layerCfg.ID, StateAborted, RunAborted, "postHook abgebrochen")
				}
				return
			}
			if hookErr != nil {
				fullErr := strings.TrimSpace(hookOut)
				if fullErr == "" {
					fullErr = hookErr.Error()
				}
				failMsg := fmt.Sprintf("postHook fehlgeschlagen (%s): %v", hookCmd, hookErr)
				e.mu.Lock()
				le.HookRuntimeSec = hookDurSec
				le.HookStatus = "FAILED"
				le.HookOutput = tailText(fullErr, 8000)
				le.LastError = failMsg
				le.FinishedAt = time.Now().UTC()
				if !le.StartedAt.IsZero() {
					le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
				}

				// Optional max 1 auto-retry on hook failure
				if autoRetry && le.RetryCount == 0 {
					le.RetryCount++
					rt.activeCount++
					// runLayer consumed the pending context; restore it so the retry keeps the upstream input.
					prevCtx := inputCtx
					prevCtx.RetryErrorLog = fullErr
					rt.pendingContext[layerCfg.ID] = prevCtx
					e.transitionLocked(rt, layerCfg.ID, StateQueued, "postHook fehlgeschlagen — automatischer Retry (1/1) mit Fehler-Log")
					snapRetry := cloneRun(rt.run)
					e.mu.Unlock()
					e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateQueued, "Auto-Retry (1/1) nach postHook-Fehler", snapRetry)
					go e.runLayer(rt, layerCfg.ID)
					return
				}

				le.LayerOnly = false
				// Siblings still run: onWorkerExit settles the run to FAILED when the last one exits.
				settle := rt.activeCount <= 1
				if settle {
					rt.run.Status = RunFailed
					rt.run.FinishedAt = time.Now().UTC()
				}
				e.transitionLocked(rt, layerCfg.ID, StateFailedHook, failMsg)
				refreshActiveLayersLocked(rt)
				refreshRunDerivedFieldsLocked(rt)
				snapFail := cloneRun(rt.run)
				e.mu.Unlock()

				e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateFailedHook, failMsg, snapFail)
				if settle {
					e.notifyRunLifecycle(snapFail)
				}
				return
			}

			e.mu.Lock()
			le.HookRuntimeSec = hookDurSec
			le.HookStatus = "PASSED"
			le.HookOutput = truncateText(hookOut, 2000)
			e.mu.Unlock()
		}
	}

	// Deterministic Zero-LLM Static Diff-Review Gate (skipped for read-only layers)
	e.mu.Lock()
	le.CurrentPhase = "diff_gate"
	e.mu.Unlock()

	// A read-only layer cannot change its repo (edits are reverted): diffing its main checkout would
	// blame the user's own last commit or uncommitted work on the layer.
	isReadOnlyLayer := isReadOnlyOrchestrator(layerCfg.Role, leAccess) || strings.EqualFold(strings.TrimSpace(leAccess), config.AccessReadOnly)
	reviewSafe := true
	var reviewFindings []reviewer.Finding
	if !isReadOnlyLayer {
		reviewSafe, reviewFindings = runLayerDiffGate(runCtx, execDir, layerCfg.Name, baseRef)
	}
	e.mu.Lock()
	safeCopy := reviewSafe
	le.ReviewSafe = &safeCopy
	le.ReviewFindings = append([]reviewer.Finding(nil), reviewFindings...)
	e.mu.Unlock()
	if !reviewSafe {
		var critMsgs []string
		for _, f := range reviewFindings {
			if f.Severity == "critical" {
				critMsgs = append(critMsgs, fmt.Sprintf("%s: %s", f.File, f.Message))
			}
		}
		e.failLayer(rt, layerCfg.ID, StateFailed, RunFailed, fmt.Sprintf("Static Diff-Review Gate blockiert (%d kritisch): %s", len(critMsgs), strings.Join(critMsgs, "; ")))
		return
	}

	// Extract real git API/Contract diff from this repository (never passing foreign internal source code)
	var diffRes gitops.ContractDiffResult
	if !isReadOnlyLayer {
		diffRes = gitops.ContractDiff(runCtx, execDir, layerCfg.ContractFile, layerCfg.WatchPatterns)
	}
	contractChanged := diffRes.HasContractChange || strings.TrimSpace(outcome.ContractDiff) != ""
	contractExcerpt := strings.TrimSpace(outcome.ContractDiff)
	if diffRes.DiffExcerpt != "" {
		if contractExcerpt != "" {
			contractExcerpt += "\n\n"
		}
		contractExcerpt += fmt.Sprintf("Geänderte API-/Contract-Dateien (%s):\n%s", strings.Join(diffRes.ChangedFiles, ", "), diffRes.DiffExcerpt)
	}
	if contractExcerpt == "" && !isReadOnlyLayer {
		contractExcerpt = readContractExcerpt(execDir, layerCfg.ContractFile)
	}

	// Persist structured layer artifact into the Run Blackboard
	e.writeBlackboardArtifact(rt.run.ID, filepath.Join("artifacts", sanitizeFileToken(layerCfg.ID)+".json"), map[string]any{
		"layerId":         layerCfg.ID,
		"layerName":       layerCfg.Name,
		"status":          outcome.Status,
		"summary":         outcome.Summary,
		"contractChanged": contractChanged,
		"changedApiFiles": diffRes.ChangedFiles,
		"contractSnippet": contractExcerpt,
		"reviewSafe":      reviewSafe,
		"reviewFindings":  reviewFindings,
		"completedAt":     time.Now().UTC(),
	})

	// Mark current layer DONE and decide next step: resume waiting caller OR DAG fan-out/fan-in triggers
	e.mu.Lock()
	le.FinishedAt = time.Now().UTC()
	if !le.StartedAt.IsZero() {
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	}
	le.CurrentPhase = "done"
	le.ContractChanged = contractChanged
	le.ChangedAPIFiles = append([]string(nil), diffRes.ChangedFiles...)
	le.ContractSnippet = truncateText(contractExcerpt, 4000)
	layerOnlyRetry := le.LayerOnly
	le.LayerOnly = false
	doneMsg := fmt.Sprintf("Ebene %s abgeschlossen", layerCfg.Name)
	if len(diffRes.ChangedFiles) > 0 {
		doneMsg = fmt.Sprintf("Ebene %s abgeschlossen — API-/Contract-Änderung erkannt (%s)", layerCfg.Name, strings.Join(diffRes.ChangedFiles, ", "))
	}
	e.transitionLocked(rt, layerCfg.ID, StateDone, doneMsg)

	// Isolated Layer-Only retry: finish cleanly without re-triggering downstream layers.
	if layerOnlyRetry {
		refreshActiveLayersLocked(rt)
		refreshRunDerivedFieldsLocked(rt)
		e.persistRunLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, doneMsg+" (Layer-Only Retry — nachgelagerte Ebenen unverändert)", snap)
		return
	}

	// Case A: Was this layer fulfilling a NEEDS_UPSTREAM request? Resume caller!
	// Prefer matching CallerLayerID == fromLayer, else pick the oldest (FIFO) frame targeting this layer.
	resumeIdx := -1
	if fromLayer != "" {
		for idx := 0; idx < len(rt.resumeStack); idx++ {
			if rt.resumeStack[idx].TargetLayerID == layerCfg.ID && rt.resumeStack[idx].CallerLayerID == fromLayer {
				resumeIdx = idx
				break
			}
		}
	}
	if resumeIdx < 0 {
		for idx := 0; idx < len(rt.resumeStack); idx++ {
			if rt.resumeStack[idx].TargetLayerID == layerCfg.ID {
				resumeIdx = idx
				break
			}
		}
	}
	if resumeIdx >= 0 {
		frame := rt.resumeStack[resumeIdx]
		rt.resumeStack = append(rt.resumeStack[:resumeIdx], rt.resumeStack[resumeIdx+1:]...)

		rt.pendingContext[frame.CallerLayerID] = layerInputContext{
			FromLayer:       layerCfg.ID,
			UpstreamResult:  fmt.Sprintf("Upstream %s hat deine Anforderung (%s) erfolgreich abgeschlossen. Zusammenfassung: %s", layerCfg.Name, frame.Request, outcome.Summary),
			ContractSummary: contractExcerpt,
		}
		rt.activeCount++
		e.transitionLocked(rt, frame.CallerLayerID, StateQueued, fmt.Sprintf("Wecke pausierte Ebene %s nach Abschluss von %s", frame.CallerLayerID, layerCfg.Name))

		relaunchSelf, queuedApproval, _ := e.dequeueNextUpstreamLocked(rt, layerCfg.ID)
		refreshActiveLayersLocked(rt)
		refreshRunDerivedFieldsLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()

		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s abgeschlossen — starte frische Session für %s", layerCfg.Name, frame.CallerLayerID), snap)
		if queuedApproval != nil {
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", layerCfg.Name, queuedApproval.FromLayer, layerCfg.Name, queuedApproval.Request), snap)
		}
		go e.runLayer(rt, frame.CallerLayerID)
		if relaunchSelf {
			go e.runLayer(rt, layerCfg.ID)
		}
		return
	}

	// Dynamic Steuerer-Hub Dispatch Plan: when an orchestrator hub finishes its initial planning run,
	// parse its JSON tasks block and apply focused subtask prompts, acceptance criteria, dependsOn, and skips.
	var updatedHubPlan *OrchestratorPlan
	var hubParseWarn string
	if config.IsOrchestratorRole(layerCfg.Role) {
		updatedHubPlan, hubParseWarn = e.applyHubDispatchPlanLocked(rt, layerCfg.ID, rawOutput)
	}

	// Collect all downstream layers (explicit Triggers PLUS any layer whose DependsOn includes this layer).
	downstream := downstreamChildrenLocked(rt, layerCfg.ID)

	// Case B: Optional smart skip when TriggerOnlyOnContractChange is active and no API/contract files changed
	if layerCfg.TriggerOnlyOnContractChange && !contractChanged && len(downstream) > 0 {
		var readyAfterSkip []string
		readySeen := make(map[string]bool)
		addReady := func(id string) {
			if !readySeen[id] {
				readySeen[id] = true
				readyAfterSkip = append(readyAfterSkip, id)
			}
		}
		for _, trigID := range downstream {
			markParentCompletedLocked(rt, trigID, layerCfg.ID)
			childLE := rt.run.Layers[trigID]
			if childLE != nil && childLE.Status != StateIdle && childLE.Status != StateWaitingUpstream {
				continue
			}
			if !allParentsCompletedLocked(rt, trigID) {
				continue
			}
			// Multi-parent Fan-In: launch if at least one other parent delivered an artifact
			if len(rt.pendingInputs[trigID]) > 0 {
				ensurePendingContextFromInputsLocked(rt, trigID)
				rt.activeCount++
				e.transitionLocked(rt, trigID, StateQueued, fmt.Sprintf("Fan-In bereit nach Abschluss aller Abhängigkeiten (%s)", strings.Join(rt.expectedParents[trigID], ", ")))
				addReady(trigID)
			} else {
				e.transitionLocked(rt, trigID, StateSkipped, fmt.Sprintf("Übersprungen: Keine API-/Contract-Änderung in %s erkannt", layerCfg.Name))
				// Propagate skip satisfaction to downstream Fan-In children so diamond DAGs never deadlock.
				for _, woken := range e.propagateSkippedLayerLocked(rt, trigID) {
					addReady(woken)
				}
			}
		}
		relaunchSelf, queuedApproval, _ := e.dequeueNextUpstreamLocked(rt, layerCfg.ID)
		refreshActiveLayersLocked(rt)
		refreshRunDerivedFieldsLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		if updatedHubPlan != nil {
			e.writeBlackboardArtifact(rt.run.ID, "plan.json", updatedHubPlan)
		}
		if hubParseWarn != "" {
			e.emitHubParseWarning(wsID, layerCfg.ID, prov, hubParseWarn, snap)
		}
		if queuedApproval != nil {
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", layerCfg.Name, queuedApproval.FromLayer, layerCfg.Name, queuedApproval.Request), snap)
		}
		if len(readyAfterSkip) > 0 {
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s ohne Contract-Änderung — starte bereite Fan-In Ebenen: %s", layerCfg.Name, strings.Join(readyAfterSkip, ", ")), snap)
			for _, trigID := range readyAfterSkip {
				go e.runLayer(rt, trigID)
			}
			if relaunchSelf {
				go e.runLayer(rt, layerCfg.ID)
			}
			return
		}
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("Keine API-/Contract-Änderung in %s — nachgelagerte Ebenen übersprungen.", layerCfg.Name), snap)
		if relaunchSelf {
			go e.runLayer(rt, layerCfg.ID)
		}
		return
	}

	// Case C: Parallel fan-out with Fan-In barrier (Diamond Dependencies wait until ALL reachable parents finish!)
	artifact := UpstreamArtifact{
		FromLayer:       layerCfg.ID,
		Summary:         outcome.Summary,
		ContractSummary: contractExcerpt,
		ChangedAPIFiles: append([]string(nil), diffRes.ChangedFiles...),
	}
	var readyCandidates []string
	var waitingFanIn []string
	for _, trigID := range downstream {
		if childLE := rt.run.Layers[trigID]; childLE != nil && childLE.Status == StateSkipped {
			continue
		}
		// Merge upstream artifact without overwriting prior parents' contract diffs
		rt.pendingInputs[trigID] = append(rt.pendingInputs[trigID], artifact)
		markParentCompletedLocked(rt, trigID, layerCfg.ID)

		if childLE := rt.run.Layers[trigID]; childLE != nil && isActiveWorkerState(childLE.Status) {
			continue
		}

		// Check Fan-In barrier: wait until all reachable expected parents are satisfied!
		if !allParentsCompletedLocked(rt, trigID) {
			waitingFanIn = append(waitingFanIn, trigID)
			e.transitionLocked(rt, trigID, StateWaitingUpstream, fmt.Sprintf("Fan-In Wartepunkt: %s fertig, warte auf weitere Abhängigkeiten (%s)", layerCfg.Name, strings.Join(rt.expectedParents[trigID], ", ")))
			continue
		}

		readyCandidates = append(readyCandidates, trigID)
	}

	// Pass 2: Pre-validate MaxHops across all ready candidates BEFORE incrementing rt.activeCount
	// so a mid-loop cycle abort can never leak rt.activeCount for an earlier sibling!
	projectedHops := rt.run.HopCount
	for _, trigID := range readyCandidates {
		if rt.visitCount[trigID] > 0 {
			if projectedHops >= rt.run.MaxHops {
				msg := fmt.Sprintf("Zyklusschutz ausgelöst: Trigger-Schleife %s -> %s überschreitet maxHops (%d)", layerCfg.ID, trigID, rt.run.MaxHops)
				rt.cancel()
				rt.run.Status = RunAborted
				rt.run.AbortReason = msg
				rt.run.FinishedAt = time.Now().UTC()
				e.transitionLocked(rt, trigID, StateAborted, msg)
				refreshActiveLayersLocked(rt)
				refreshRunDerivedFieldsLocked(rt)
				snap := cloneRun(rt.run)
				e.mu.Unlock()
				e.emitPipelineEvent(wsID, trigID, prov, StateAborted, msg, snap)
				e.notifyRunLifecycle(snap)
				return
			}
			projectedHops++
		}
	}

	// Pass 3: All cycle guards passed — queue ready candidates (gating approval-protected layers cleanly).
	var nextTriggers []string
	var fanOutApprovals []*ApprovalRequest
	for _, trigID := range readyCandidates {
		if rt.visitCount[trigID] > 0 {
			rt.run.HopCount++
		}
		// Keep single-parent pendingContext populated for backward compatibility alongside merged Artifacts
		rt.pendingContext[trigID] = layerInputContext{
			FromLayer:       layerCfg.ID,
			ContractSummary: contractExcerpt,
			UpstreamResult:  outcome.Summary,
		}
		childCfg := rt.layerConfigs[trigID]
		if childCfg.RequireApproval {
			plannedBranch := ""
			if childCfg.AutoBranchPrefix != "" {
				plannedBranch = childCfg.AutoBranchPrefix + sanitizeFileToken(rt.run.ID+"-"+trigID)
			}
			reqDesc := outcome.Summary
			if leChild := rt.run.Layers[trigID]; leChild != nil && strings.TrimSpace(leChild.SubtaskPrompt) != "" {
				reqDesc = strings.TrimSpace(leChild.SubtaskPrompt)
			}
			if strings.TrimSpace(reqDesc) == "" {
				reqDesc = rt.run.Ticket
			}
			ap := &ApprovalRequest{
				ID:           newPipelineID(),
				FromLayer:    layerCfg.ID,
				TargetLayer:  trigID,
				Request:      reqDesc,
				TargetBranch: plannedBranch,
				CreatedAt:    time.Now().UTC(),
			}
			if rt.run.PendingApprovals == nil {
				rt.run.PendingApprovals = make(map[string]*PendingApproval)
			}
			rt.run.PendingApprovals[trigID] = ap
			syncPendingApprovalLocked(rt)
			e.transitionLocked(rt, trigID, StateAwaitingApproval, fmt.Sprintf("Wartet auf Freigabe für Auftrag von %s: %s", layerCfg.Name, truncateRunes(reqDesc, 200, "…")))
			fanOutApprovals = append(fanOutApprovals, ap)
			continue
		}

		rt.activeCount++
		triggerMsg := fmt.Sprintf("Parallel getriggert von %s", layerCfg.Name)
		if config.IsOrchestratorRole(layerCfg.Role) {
			triggerMsg = fmt.Sprintf("Vom Steuerer %s beauftragt", layerCfg.Name)
		}
		if len(rt.expectedParents[trigID]) > 1 {
			triggerMsg = fmt.Sprintf("Fan-In bereit (alle Abhängigkeiten erfüllt: %s)", strings.Join(rt.expectedParents[trigID], ", "))
		}
		e.transitionLocked(rt, trigID, StateQueued, triggerMsg)
		nextTriggers = append(nextTriggers, trigID)
	}

	relaunchSelf, queuedApproval, _ := e.dequeueNextUpstreamLocked(rt, layerCfg.ID)
	refreshActiveLayersLocked(rt)
	refreshRunDerivedFieldsLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	if updatedHubPlan != nil {
		e.writeBlackboardArtifact(rt.run.ID, "plan.json", updatedHubPlan)
	}
	if hubParseWarn != "" {
		e.emitHubParseWarning(wsID, layerCfg.ID, prov, hubParseWarn, snap)
	}
	for _, ap := range fanOutApprovals {
		targetProv := prov
		if leChild := snap.Layers[ap.TargetLayer]; leChild != nil && leChild.Provider != "" {
			targetProv = leChild.Provider
		}
		e.emitPipelineEvent(wsID, ap.TargetLayer, targetProv, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", ap.TargetLayer, layerCfg.Name, ap.TargetLayer, truncateRunes(ap.Request, 180, "…")), snap)
	}
	if queuedApproval != nil {
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateAwaitingApproval, fmt.Sprintf("Freigabe erforderlich für %s (%s -> %s): %s", layerCfg.Name, queuedApproval.FromLayer, layerCfg.Name, queuedApproval.Request), snap)
	}

	if len(nextTriggers) == 0 {
		msg := doneMsg
		if len(fanOutApprovals) > 0 {
			msg = fmt.Sprintf("%s abgeschlossen — Freigabe erforderlich für %d geschützte Ebene(n)", layerCfg.Name, len(fanOutApprovals))
		} else if len(waitingFanIn) > 0 {
			msg = fmt.Sprintf("%s abgeschlossen — %s wartet auf weitere Fan-In Abhängigkeiten", layerCfg.Name, strings.Join(waitingFanIn, ", "))
		}
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, msg, snap)
		if relaunchSelf {
			go e.runLayer(rt, layerCfg.ID)
		}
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
	if relaunchSelf {
		go e.runLayer(rt, layerCfg.ID)
	}
}

// dequeueNextUpstreamLocked pops the next queued NEEDS_UPSTREAM request targeting targetID (if any)
// and activates it cleanly on resumeStack + pendingContext (honoring RequireApproval if configured).
func (e *Engine) dequeueNextUpstreamLocked(rt *runRuntime, targetID string) (launchNow bool, approvalNeeded *ApprovalRequest, callerID string) {
	if rt == nil || rt.run == nil || rt.ctx.Err() != nil || rt.run.Status != RunRunning {
		return false, nil, ""
	}
	queue := rt.pendingUpstreamQueue[targetID]
	if len(queue) == 0 {
		return false, nil, ""
	}
	next := queue[0]
	if len(queue) == 1 {
		delete(rt.pendingUpstreamQueue, targetID)
	} else {
		rt.pendingUpstreamQueue[targetID] = queue[1:]
	}

	targetCfg := rt.layerConfigs[targetID]
	targetExec := rt.run.Layers[targetID]
	rt.resumeStack = append(rt.resumeStack, next.Frame)
	rt.pendingContext[targetID] = next.Context
	if targetExec != nil {
		targetExec.UpstreamRequest = next.Frame.Request
	}

	if targetCfg.RequireApproval {
		plannedBranch := ""
		if targetCfg.AutoBranchPrefix != "" {
			plannedBranch = targetCfg.AutoBranchPrefix + sanitizeFileToken(rt.run.ID+"-"+targetID)
		}
		ap := &ApprovalRequest{
			ID:           newPipelineID(),
			FromLayer:    next.Frame.CallerLayerID,
			TargetLayer:  targetID,
			Request:      next.Frame.Request,
			TargetBranch: plannedBranch,
			CreatedAt:    time.Now().UTC(),
		}
		if rt.run.PendingApprovals == nil {
			rt.run.PendingApprovals = make(map[string]*PendingApproval)
		}
		rt.run.PendingApprovals[targetID] = ap
		syncPendingApprovalLocked(rt)
		e.transitionLocked(rt, targetID, StateAwaitingApproval, fmt.Sprintf("Wartet auf Freigabe für Warteschlangen-Anforderung von %s: %s", next.Frame.CallerLayerID, next.Frame.Request))
		return false, ap, next.Frame.CallerLayerID
	}

	rt.activeCount++
	e.transitionLocked(rt, targetID, StateQueued, fmt.Sprintf("Nächste Warteschlangen-Anforderung von %s gestartet", next.Frame.CallerLayerID))
	return true, nil, next.Frame.CallerLayerID
}

// applyHubDispatchPlanLocked parses an orchestrator Hub layer's JSON task distribution block,
// updates rt.run.Plan and expectedParents, populates subtask prompts & acceptance criteria,
// and marks explicitly skipped spoke layers as StateSkipped. When the Hub output does not contain
// valid dispatch JSON with tasks, it records a clear parseWarning instead of silently fanning out.
func (e *Engine) applyHubDispatchPlanLocked(rt *runRuntime, hubLayerID, rawOutput string) (*OrchestratorPlan, string) {
	basePlan := rt.run.Plan
	if basePlan == nil {
		basePlan = &OrchestratorPlan{
			Mode:           "zero-llm",
			SelectedLayers: append([]string(nil), rt.run.LayerOrder...),
			Tasks:          make(map[string]PlannedLayerTask, len(rt.run.LayerOrder)),
			GeneratedAt:    time.Now().UTC(),
		}
		for _, id := range rt.run.LayerOrder {
			cfg := rt.layerConfigs[id]
			basePlan.Tasks[id] = PlannedLayerTask{
				LayerID:   id,
				Subagent:  strings.TrimSpace(cfg.AgentProfile),
				DependsOn: append([]string(nil), cfg.DependsOn...),
			}
		}
	}

	parsed := parseHubDispatchPlan(rawOutput, basePlan)
	if parsed == nil {
		warn := fmt.Sprintf("Steuerer (%s) lieferte keinen gültigen JSON-Verteilungsplan — falle auf Standard-Fan-Out zurück.", hubLayerID)
		rt.hubParseWarning = warn
		rt.run.History = append(rt.run.History, TransitionRecord{
			Timestamp: time.Now().UTC(),
			LayerID:   hubLayerID,
			State:     StateDone,
			Message:   "Warnung: " + warn,
		})
		refreshRunDerivedFieldsLocked(rt)
		e.persistRunLocked(rt)
		return nil, warn
	}

	rt.hubParseWarning = ""
	parsed.Mode = "steuerer-hub"
	parsed.GeneratedAt = time.Now().UTC()
	if hubTask, ok := parsed.Tasks[hubLayerID]; ok {
		hubTask.Skip = false
		parsed.Tasks[hubLayerID] = hubTask
	}

	rt.run.Plan = parsed
	rt.expectedParents = computeReachableExpectedParents(rt.layerConfigs, rt.run.StartLayer, parsed)

	for _, id := range rt.run.LayerOrder {
		if id == hubLayerID {
			continue
		}
		le := rt.run.Layers[id]
		task, ok := parsed.Tasks[id]
		if !ok || le == nil {
			continue
		}
		if task.Subagent != "" && le.AgentProfile == "" {
			le.AgentProfile = task.Subagent
		}
		if task.SubtaskPrompt != "" {
			le.SubtaskPrompt = task.SubtaskPrompt
		}
		if len(task.AcceptanceCriteria) > 0 {
			le.AcceptanceCriteria = append([]string(nil), task.AcceptanceCriteria...)
		}
		if len(task.DependsOn) > 0 {
			le.DependsOn = append([]string(nil), task.DependsOn...)
		}
		if task.Skip && le.Status == StateIdle {
			reason := strings.TrimSpace(task.SkipReason)
			if reason == "" {
				reason = fmt.Sprintf("Übersprungen gemäß Steuerer-Plan (%s)", hubLayerID)
			}
			e.transitionLocked(rt, id, StateSkipped, reason)
			e.propagateSkippedLayerLocked(rt, id)
		}
	}
	refreshRunDerivedFieldsLocked(rt)
	e.persistRunLocked(rt)
	return parsed, ""
}

func markParentCompletedLocked(rt *runRuntime, childID, parentID string) {
	if rt.completedParents == nil {
		rt.completedParents = make(map[string]map[string]bool)
	}
	if rt.completedParents[childID] == nil {
		rt.completedParents[childID] = make(map[string]bool)
	}
	rt.completedParents[childID][parentID] = true
}

func allParentsCompletedLocked(rt *runRuntime, childID string) bool {
	expected := rt.expectedParents[childID]
	if len(expected) == 0 {
		return true
	}
	doneSet := rt.completedParents[childID]
	for _, p := range expected {
		if doneSet[p] {
			continue
		}
		if le := rt.run.Layers[p]; le != nil && (le.Status == StateDone || le.Status == StateSkipped) {
			continue
		}
		return false
	}
	return true
}

func unsatisfiedParentsLocked(rt *runRuntime, childID string) []string {
	expected := rt.expectedParents[childID]
	doneSet := rt.completedParents[childID]
	var missing []string
	for _, p := range expected {
		if doneSet[p] {
			continue
		}
		if le := rt.run.Layers[p]; le != nil && (le.Status == StateDone || le.Status == StateSkipped) {
			continue
		}
		missing = append(missing, p)
	}
	return missing
}

func isWaitingOnPendingResumeLocked(rt *runRuntime, layerID string) bool {
	for _, fr := range rt.resumeStack {
		if fr.CallerLayerID == layerID {
			return true
		}
	}
	return false
}

// downstreamChildrenLocked returns all non-plan-skipped downstream layer IDs for parentID,
// combining explicit parent Triggers with any downstream layers whose DependsOn references parentID.
func downstreamChildrenLocked(rt *runRuntime, parentID string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(childID string) {
		if childID == "" || childID == parentID || seen[childID] {
			return
		}
		if _, exists := rt.layerConfigs[childID]; !exists || rt.run.Layers[childID] == nil {
			return
		}
		if rt.run.Plan != nil && rt.run.Plan.Tasks[childID].Skip {
			return
		}
		seen[childID] = true
		out = append(out, childID)
	}

	if cfg, ok := rt.layerConfigs[parentID]; ok {
		for _, trigID := range cfg.Triggers {
			add(trigID)
		}
	}
	for _, candID := range rt.run.LayerOrder {
		if candID == parentID {
			continue
		}
		if cfg, ok := rt.layerConfigs[candID]; ok && slices.Contains(cfg.DependsOn, parentID) {
			add(candID)
			continue
		}
		if le := rt.run.Layers[candID]; le != nil && slices.Contains(le.DependsOn, parentID) {
			add(candID)
			continue
		}
		if slices.Contains(rt.expectedParents[candID], parentID) {
			add(candID)
		}
	}
	return out
}

// propagateSkippedLayerLocked propagates StateSkipped satisfaction downstream across diamond DAGs,
// waking waiting Fan-In children that already received artifacts from sibling branches and
// skipping downstream nodes whose parents were all skipped.
func (e *Engine) propagateSkippedLayerLocked(rt *runRuntime, skippedRootID string) []string {
	queue := []string{skippedRootID}
	visitedSkipped := map[string]bool{skippedRootID: true}
	var readyToWake []string
	wokenSet := make(map[string]bool)

	for len(queue) > 0 {
		curSkipped := queue[0]
		queue = queue[1:]

		for _, childID := range downstreamChildrenLocked(rt, curSkipped) {
			markParentCompletedLocked(rt, childID, curSkipped)
			childLE := rt.run.Layers[childID]
			if childLE != nil && childLE.Status != StateIdle && childLE.Status != StateWaitingUpstream {
				continue
			}
			if !allParentsCompletedLocked(rt, childID) {
				continue
			}
			if len(rt.pendingInputs[childID]) > 0 {
				if !wokenSet[childID] {
					ensurePendingContextFromInputsLocked(rt, childID)
					rt.activeCount++
					e.transitionLocked(rt, childID, StateQueued, fmt.Sprintf("Fan-In bereit nach Überspringen von %s (alle Abhängigkeiten erfüllt: %s)", curSkipped, strings.Join(rt.expectedParents[childID], ", ")))
					readyToWake = append(readyToWake, childID)
					wokenSet[childID] = true
				}
			} else if !visitedSkipped[childID] {
				visitedSkipped[childID] = true
				e.transitionLocked(rt, childID, StateSkipped, fmt.Sprintf("Übersprungen: Vorgelagerte Ebene %s wurde übersprungen", curSkipped))
				queue = append(queue, childID)
			}
		}
	}
	return readyToWake
}

func ensurePendingContextFromInputsLocked(rt *runRuntime, layerID string) {
	if rt.pendingContext == nil {
		rt.pendingContext = make(map[string]layerInputContext)
	}
	if rt.pendingContext[layerID].FromLayer != "" {
		return
	}
	inputs := rt.pendingInputs[layerID]
	if len(inputs) == 0 {
		return
	}
	last := inputs[len(inputs)-1]
	rt.pendingContext[layerID] = layerInputContext{
		FromLayer:       last.FromLayer,
		ContractSummary: last.ContractSummary,
		UpstreamResult:  last.Summary,
	}
}

func (e *Engine) failLayer(rt *runRuntime, layerID string, lState LayerState, rStatus RunStatus, reason string) {
	e.mu.Lock()
	le := rt.run.Layers[layerID]
	le.FinishedAt = time.Now().UTC()
	if !le.StartedAt.IsZero() {
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	}
	le.LayerOnly = false
	le.LastError = reason
	if rStatus == RunFailed && rt.activeCount > 1 {
		// Siblings still run: onWorkerExit settles the run to FAILED when the last one exits.
		e.transitionLocked(rt, layerID, lState, reason)
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		wsID := rt.workspace.ID
		prov := le.Provider
		e.mu.Unlock()
		e.emitPipelineEvent(wsID, layerID, prov, lState, reason, snap)
		return
	}
	rt.run.Status = rStatus
	if rStatus == RunBlocked {
		if rt.run.BlockedLayers == nil {
			rt.run.BlockedLayers = make(map[string]string)
		}
		rt.run.BlockedLayers[layerID] = reason
		rt.run.BlockedLayer = layerID
		rt.run.BlockedReason = reason
	} else {
		rt.run.FinishedAt = time.Now().UTC()
	}
	e.transitionLocked(rt, layerID, lState, reason)
	refreshActiveLayersLocked(rt)
	refreshRunDerivedFieldsLocked(rt)
	snap := cloneRun(rt.run)
	wsID := rt.workspace.ID
	prov := le.Provider
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, layerID, prov, lState, reason, snap)
	e.notifyRunLifecycle(snap)
}

func (e *Engine) transitionLocked(rt *runRuntime, layerID string, state LayerState, msg string) {
	now := time.Now().UTC()
	if le, ok := rt.run.Layers[layerID]; ok {
		le.Status = state
		if state == StateSkipped && le.Summary == "" {
			le.Summary = msg
		}
	}
	rt.run.UpdatedAt = now
	rt.run.History = append(rt.run.History, TransitionRecord{
		Timestamp: now,
		LayerID:   layerID,
		State:     state,
		Message:   msg,
	})
	refreshRunDerivedFieldsLocked(rt)
	e.persistRunLocked(rt)
}

func (e *Engine) emitHubParseWarning(wsID, hubLayerID, provider, warn string, snap *PipelineRun) {
	if e == nil || e.bus == nil || strings.TrimSpace(warn) == "" {
		return
	}
	runID := ""
	spanID := ""
	subagent := ""
	if snap != nil {
		runID = snap.ID
		if le := snap.Layers[hubLayerID]; le != nil {
			spanID = le.SpanID
			subagent = le.AgentProfile
		}
	}
	e.bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    provider,
		AgentName:   "pipeline:" + hubLayerID,
		RunID:       runID,
		SpanID:      spanID,
		Subagent:    subagent,
		Type:        bus.EventError,
		Message:     warn,
		Data: map[string]any{
			"pipelineRunId": runID,
			"pipelineRun":   snap,
			"layerId":       hubLayerID,
			"warning":       true,
			"parseWarning":  warn,
		},
	})
}

// isDeferredStepLine reports whether a provider adapter intentionally stripped per-step usage
// from line.Usage because it emits a cumulative aggregate UsageHint at session end.
func int64FromMap(m map[string]any, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func float64FromMap(m map[string]any, key string) float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	default:
		return 0
	}
}

func isDeferredStepLine(line providers.ParsedLine) bool {
	return line.Data != nil && line.Data["stepType"] != nil
}

func subtractLayerUsageLocked(rt *runRuntime, le *LayerExecution, inTok, outTok, cacheTok, totalTok int64, costUSD float64) {
	if rt == nil || rt.run == nil {
		return
	}
	if le != nil {
		le.InputTokens = maxInt64(0, le.InputTokens-inTok)
		le.OutputTokens = maxInt64(0, le.OutputTokens-outTok)
		le.CacheTokens = maxInt64(0, le.CacheTokens-cacheTok)
		le.TotalTokens = maxInt64(0, le.TotalTokens-totalTok)
		le.CostUSD -= costUSD
		if le.CostUSD < 0 {
			le.CostUSD = 0
		}
	}
	if costUSD > 0 {
		rt.runCostUSD -= costUSD
		if rt.runCostUSD < 0 {
			rt.runCostUSD = 0
		}
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func accumulateLayerUsageLocked(rt *runRuntime, le *LayerExecution, rec telemetry.UsageRecord) {
	if rt == nil || rt.run == nil {
		return
	}
	cacheTokens := rec.CacheReadTokens + rec.CacheWriteTokens
	totalTokens := rec.TotalTokens
	if totalTokens == 0 && (rec.InputTokens > 0 || rec.OutputTokens > 0 || cacheTokens > 0) {
		totalTokens = rec.InputTokens + rec.OutputTokens + cacheTokens
	}
	if le != nil {
		le.InputTokens += rec.InputTokens
		le.OutputTokens += rec.OutputTokens
		le.CacheTokens += cacheTokens
		le.TotalTokens += totalTokens
		le.CostUSD += rec.CostUSD
	}
	if rec.CostUSD > 0 {
		rt.runCostUSD += rec.CostUSD
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
}

func computeRunTotalTokensLocked(run *PipelineRun) int64 {
	if run == nil {
		return 0
	}
	var sum int64
	for _, le := range run.Layers {
		if le != nil {
			sum += le.TotalTokens
		}
	}
	if sum == 0 && run.TotalTokens > 0 {
		return run.TotalTokens
	}
	return sum
}

func computeRunDurationSec(run *PipelineRun, now time.Time) float64 {
	if run == nil || run.CreatedAt.IsZero() {
		return 0
	}
	end := now
	if !run.FinishedAt.IsZero() {
		end = run.FinishedAt
	}
	wallSec := end.Sub(run.CreatedAt).Seconds()
	if wallSec < 0 {
		wallSec = 0
	}

	var activeLayerSec float64
	for _, le := range run.Layers {
		if le == nil {
			continue
		}
		if le.RuntimeSec > 0 {
			activeLayerSec += le.RuntimeSec
			continue
		}
		if le.FinishedAt.IsZero() && !le.StartedAt.IsZero() &&
			(le.Status == StateRunning || le.Status == StateHookRunning || le.Status == StatePlanning) {
			if d := now.Sub(le.StartedAt).Seconds(); d > 0 {
				activeLayerSec += d
			}
		}
	}

	if activeLayerSec > 0 {
		wasPausedOrResumed := run.Status == RunBlocked || run.Status == RunAwaitingApproval
		if !wasPausedOrResumed {
			for _, rec := range run.History {
				if rec.State == StateBlocked || rec.State == StateNeedsReview || strings.Contains(rec.Message, "Pipeline-Resume") {
					wasPausedOrResumed = true
					break
				}
			}
		}
		if (wasPausedOrResumed && wallSec > activeLayerSec) || wallSec > activeLayerSec*1.5+60 {
			return activeLayerSec
		}
	}

	return wallSec
}

// refreshRunDerivedFieldsLocked updates rt.run's derived observability fields (TotalTokens, DurationSec,
// CostSummary, HubView). Caller must hold e.mu.Lock().
func refreshRunDerivedFieldsLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	if rt.runCostUSD > 0 || rt.run.RunCostUSD == 0 {
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
	rt.run.DurationSec = computeRunDurationSec(rt.run, time.Now().UTC())
	cs := SummarizeRunModels(rt.run)
	rt.run.CostSummary = &cs
	rt.run.HubView = buildSteuererHubViewLocked(rt)
}

// snapshotRunLocked clones rt.run and refreshes derived observability fields onto the clone without
// mutating rt.run, making it safe to call under e.mu.RLock() or e.mu.Lock().
func snapshotRunLocked(rt *runRuntime) *PipelineRun {
	if rt == nil || rt.run == nil {
		return nil
	}
	snap := cloneRun(rt.run)
	if rt.runCostUSD > 0 || snap.RunCostUSD == 0 {
		snap.RunCostUSD = rt.runCostUSD
	}
	snap.TotalTokens = computeRunTotalTokensLocked(snap)
	snap.DurationSec = computeRunDurationSec(snap, time.Now().UTC())
	cs := SummarizeRunModels(snap)
	snap.CostSummary = &cs
	snap.HubView = buildSteuererHubViewLocked(rt)
	return snap
}

type hubDispatchTaskEntry struct {
	Subagent           string
	SubtaskPrompt      string
	AcceptanceCriteria []string
	FocusFiles         []string
	AffectedRoutes     []string
	AffectedTests      []string
	DependsOn          []string
	Skip               bool
	SkipReason         string
}

type hubDispatchPlanPayload struct {
	Rationale string
	Tasks     map[string]hubDispatchTaskEntry
}

type jsonObjectCandidate struct {
	raw    string
	fenced bool
}

// parseHubDispatchPlan robustly extracts and normalizes a Steuerer Hub JSON dispatch plan
// from raw agent output. It tolerates surrounding prose, trailing STATUS/SUMMARY markers,
// multiple Markdown code fences, and common top-level/per-task schema aliases.
func parseHubDispatchPlan(raw string, base *OrchestratorPlan) *OrchestratorPlan {
	if base == nil || strings.TrimSpace(raw) == "" {
		return nil
	}

	knownExact := make(map[string]string, len(base.Tasks))
	knownFold := make(map[string]string, len(base.Tasks))
	for id := range base.Tasks {
		knownExact[id] = id
		knownFold[strings.ToLower(strings.TrimSpace(id))] = id
	}
	resolveLayerID := func(rawID string) (string, bool) {
		trimmed := strings.TrimSpace(rawID)
		if trimmed == "" {
			return "", false
		}
		if id, ok := knownExact[trimmed]; ok {
			return id, true
		}
		if id, ok := knownFold[strings.ToLower(trimmed)]; ok {
			return id, true
		}
		return "", false
	}

	candidates := extractJSONObjectCandidates(raw)
	if len(candidates) == 0 {
		return nil
	}

	var best *hubDispatchPlanPayload
	bestMatched := -1
	bestFenced := false

	for _, cand := range candidates {
		payload, ok := parseHubDispatchPayload(cand.raw, knownFold)
		if !ok || len(payload.Tasks) == 0 {
			continue
		}
		matched := 0
		for rawID := range payload.Tasks {
			if _, exists := resolveLayerID(rawID); exists {
				matched++
			}
		}
		if len(base.Tasks) > 0 && matched == 0 {
			continue
		}
		if best == nil ||
			matched > bestMatched ||
			(matched == bestMatched && cand.fenced && !bestFenced) ||
			(matched == bestMatched && cand.fenced == bestFenced) {
			best = payload
			bestMatched = matched
			bestFenced = cand.fenced
		}
	}
	if best == nil {
		return nil
	}

	merged := *base
	merged.Tasks = make(map[string]PlannedLayerTask, len(base.Tasks))
	for id, baseTask := range base.Tasks {
		merged.Tasks[id] = baseTask
	}

	for rawID, override := range best.Tasks {
		id, ok := resolveLayerID(rawID)
		if !ok {
			continue
		}
		t := merged.Tasks[id]
		if override.Subagent != "" {
			t.Subagent = override.Subagent
		}
		if override.SubtaskPrompt != "" {
			t.SubtaskPrompt = override.SubtaskPrompt
		}
		if len(override.AcceptanceCriteria) > 0 {
			t.AcceptanceCriteria = append([]string(nil), override.AcceptanceCriteria...)
		}
		if len(override.FocusFiles) > 0 {
			t.FocusFiles = append([]string(nil), override.FocusFiles...)
		}
		if len(override.AffectedRoutes) > 0 {
			t.AffectedRoutes = append([]string(nil), override.AffectedRoutes...)
		}
		if len(override.AffectedTests) > 0 {
			t.AffectedTests = append([]string(nil), override.AffectedTests...)
		}
		if len(override.DependsOn) > 0 {
			deps := make([]string, 0, len(override.DependsOn))
			for _, dep := range override.DependsOn {
				if canonicalDep, found := resolveLayerID(dep); found {
					deps = append(deps, canonicalDep)
				} else if trimmedDep := strings.TrimSpace(dep); trimmedDep != "" {
					deps = append(deps, trimmedDep)
				}
			}
			if len(deps) > 0 {
				t.DependsOn = deps
			}
		}
		t.Skip = override.Skip
		t.SkipReason = override.SkipReason
		merged.Tasks[id] = t
	}

	if strings.TrimSpace(best.Rationale) != "" {
		merged.Rationale = strings.TrimSpace(best.Rationale)
	}

	selected := make([]string, 0, len(base.SelectedLayers))
	for _, id := range base.SelectedLayers {
		if !merged.Tasks[id].Skip {
			selected = append(selected, id)
		}
	}
	if len(selected) > 0 {
		merged.SelectedLayers = selected
	}
	return &merged
}

func extractJSONObjectCandidates(raw string) []jsonObjectCandidate {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	seen := make(map[string]struct{})
	var out []jsonObjectCandidate
	add := func(s string, fenced bool) {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || !json.Valid([]byte(trimmed)) {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, jsonObjectCandidate{raw: trimmed, fenced: fenced})
	}

	for _, block := range extractFencedCodeBlocks(normalized) {
		trimmed := strings.TrimSpace(block)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && json.Valid([]byte(trimmed)) {
			add(trimmed, true)
			continue
		}
		for _, obj := range scanBalancedJSONObjects(block) {
			add(obj, true)
		}
	}

	for _, obj := range scanBalancedJSONObjects(normalized) {
		add(obj, false)
	}
	return out
}

func extractFencedCodeBlocks(text string) []string {
	lines := strings.Split(text, "\n")
	var blocks []string
	inFence := false
	fenceTicks := 0
	var current []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ticks := leadingBacktickCount(trimmed); ticks >= 3 {
				inFence = true
				fenceTicks = ticks
				current = current[:0]
			}
			continue
		}
		if ticks := leadingBacktickCount(trimmed); ticks >= fenceTicks && strings.TrimSpace(trimmed[ticks:]) == "" {
			blocks = append(blocks, strings.Join(current, "\n"))
			inFence = false
			fenceTicks = 0
			current = current[:0]
			continue
		}
		current = append(current, line)
	}
	return blocks
}

func leadingBacktickCount(s string) int {
	n := 0
	for n < len(s) && s[n] == '`' {
		n++
	}
	return n
}

func scanBalancedJSONObjects(text string) []string {
	var out []string
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		end, ok := findMatchingJSONBrace(text, i)
		if !ok {
			continue
		}
		candidate := strings.TrimSpace(text[i : end+1])
		if json.Valid([]byte(candidate)) {
			out = append(out, candidate)
			i = end
		}
	}
	return out
}

func findMatchingJSONBrace(text string, start int) (int, bool) {
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return -1, false
}

func parseHubDispatchPayload(jsonStr string, knownFold map[string]string) (*hubDispatchPlanPayload, bool) {
	var topObj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jsonStr), &topObj); err != nil || len(topObj) == 0 {
		return nil, false
	}

	rationale := extractJSONStringField(topObj, "rationale", "reasoning", "summary", "reason", "notes")
	containerKeys := []string{"tasks", "layers", "delegations", "spokes", "dispatch", "assignments", "targets", "repos", "repositories"}
	wrapperKeys := []string{"plan", "dispatchPlan", "dispatch_plan", "distribution", "distributionPlan", "distribution_plan"}

	// 1. Check wrapper keys like "plan": { "tasks": ... } or "plan": { "backend": ... } or "plan": [...]
	if rawWrapper, ok := lookupRawJSONCI(topObj, wrapperKeys...); ok {
		var wrapperObj map[string]json.RawMessage
		if err := json.Unmarshal(rawWrapper, &wrapperObj); err == nil && len(wrapperObj) > 0 {
			if rationale == "" {
				rationale = extractJSONStringField(wrapperObj, "rationale", "reasoning", "summary", "reason", "notes")
			}
			if rawNested, hasNested := lookupRawJSONCI(wrapperObj, containerKeys...); hasNested {
				if tasks := parseHubTaskCollection(rawNested); len(tasks) > 0 {
					return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
				}
			}
		}
		if tasks := parseHubTaskCollection(rawWrapper); len(tasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
		}
	}

	// 2. Check direct container keys like "tasks", "layers", "delegations", etc.
	if rawContainer, ok := lookupRawJSONCI(topObj, containerKeys...); ok {
		if tasks := parseHubTaskCollection(rawContainer); len(tasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
		}
	}

	// 3. Fallback: top-level object directly maps known layer IDs to task entries.
	if len(knownFold) > 0 {
		directTasks := make(map[string]hubDispatchTaskEntry)
		for k, v := range topObj {
			if _, isKnown := knownFold[strings.ToLower(strings.TrimSpace(k))]; !isKnown {
				continue
			}
			if entry, ok := parseHubTaskEntry(v); ok {
				directTasks[strings.TrimSpace(k)] = entry
			}
		}
		if len(directTasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: directTasks}, true
		}
	}

	return nil, false
}

func parseHubTaskCollection(raw json.RawMessage) map[string]hubDispatchTaskEntry {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}

	tasks := make(map[string]hubDispatchTaskEntry)
	switch trimmed[0] {
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil
		}
		for k, v := range obj {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			vTrim := bytes.TrimSpace(v)
			if len(vTrim) == 0 {
				continue
			}
			// Ignore metadata strings inside a flat plan wrapper (e.g. rationale/summary/mode).
			if vTrim[0] != '{' && isHubPlanMetaKey(key) {
				continue
			}
			if entry, ok := parseHubTaskEntry(vTrim); ok {
				tasks[key] = entry
			}
		}
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil
		}
		for _, elem := range arr {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(elem, &obj); err != nil || len(obj) == 0 {
				continue
			}
			layerID := extractJSONStringField(obj, "layerId", "layer_id", "layer", "id", "target", "targetLayer", "target_layer", "spoke", "repo", "repository", "name")
			if layerID == "" {
				continue
			}
			if entry, ok := parseHubTaskEntry(elem); ok {
				tasks[layerID] = entry
			}
		}
	}
	return tasks
}

func isHubPlanMetaKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "rationale", "reasoning", "summary", "reason", "notes", "mode", "status", "version":
		return true
	default:
		return false
	}
}

func parseHubTaskEntry(raw json.RawMessage) (hubDispatchTaskEntry, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return hubDispatchTaskEntry{}, false
	}
	if trimmed[0] == '"' {
		var prompt string
		if err := json.Unmarshal(trimmed, &prompt); err != nil {
			return hubDispatchTaskEntry{}, false
		}
		prompt = strings.TrimSpace(prompt)
		if prompt == "" {
			return hubDispatchTaskEntry{}, false
		}
		return hubDispatchTaskEntry{SubtaskPrompt: prompt}, true
	}
	if trimmed[0] != '{' {
		return hubDispatchTaskEntry{}, false
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return hubDispatchTaskEntry{}, false
	}

	entry := hubDispatchTaskEntry{
		Subagent:           extractJSONStringField(obj, "subagent", "agent", "agentProfile", "agent_profile", "profile"),
		SubtaskPrompt:      extractJSONStringField(obj, "subtaskPrompt", "subtask_prompt", "prompt", "task", "instruction", "instructions", "description", "objective", "goal"),
		AcceptanceCriteria: extractJSONStringSliceField(obj, "acceptanceCriteria", "acceptance_criteria", "acceptance", "criteria", "checks", "verification"),
		FocusFiles:         extractJSONStringSliceField(obj, "focusFiles", "focus_files", "files", "targetFiles", "target_files", "paths", "relevantFiles", "relevant_files"),
		AffectedRoutes:     extractJSONStringSliceField(obj, "affectedRoutes", "affected_routes", "routes", "endpoints"),
		AffectedTests:      extractJSONStringSliceField(obj, "affectedTests", "affected_tests", "tests", "testFiles", "test_files"),
		DependsOn:          extractJSONStringSliceField(obj, "dependsOn", "depends_on", "dependencies", "after", "requires"),
		Skip:               extractJSONBoolField(obj, "skip", "skipped", "ignore", "disabled"),
		SkipReason:         extractJSONStringField(obj, "skipReason", "skip_reason"),
	}
	if !entry.Skip {
		status := strings.ToLower(extractJSONStringField(obj, "status", "action"))
		if status == "skip" || status == "skipped" {
			entry.Skip = true
		}
	}
	if entry.Skip && entry.SkipReason == "" {
		entry.SkipReason = extractJSONStringField(obj, "reason")
	}
	return entry, true
}

func lookupRawJSONCI(obj map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			return v, true
		}
	}
	for _, k := range keys {
		for actualKey, v := range obj {
			if strings.EqualFold(actualKey, k) {
				return v, true
			}
		}
	}
	return nil, false
}

func extractJSONStringField(obj map[string]json.RawMessage, keys ...string) string {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func extractJSONBoolField(obj map[string]json.RawMessage, keys ...string) bool {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return b
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.EqualFold(strings.TrimSpace(s), "true")
	}
	return false
}

func extractJSONStringSliceField(obj map[string]json.RawMessage, keys ...string) []string {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var slice []string
	if err := json.Unmarshal(trimmed, &slice); err == nil {
		out := make([]string, 0, len(slice))
		for _, item := range slice {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	var single string
	if err := json.Unmarshal(trimmed, &single); err == nil {
		if s := strings.TrimSpace(single); s != "" {
			return []string{s}
		}
	}
	return nil
}

func hubEdgeStatusForLayer(le *LayerExecution) string {
	if le == nil {
		return "pending"
	}
	switch le.Status {
	case StateSkipped:
		return "skipped"
	case StateDone:
		return "done"
	case StateRunning, StateHookRunning, StateQueued, StatePlanning:
		return "active"
	case StateAwaitingApproval:
		return "awaiting_approval"
	case StateWaitingUpstream:
		return "waiting"
	case StateBlocked, StateNeedsReview:
		return "blocked"
	case StateFailed, StateFailedHook, StateAborted:
		return "failed"
	default:
		return "pending"
	}
}

func buildSteuererHubViewLocked(rt *runRuntime) *SteuererHubView {
	if rt == nil || rt.run == nil || len(rt.run.Layers) == 0 {
		return nil
	}

	// Deterministic ordered layer IDs: LayerOrder first, then any extra map keys sorted.
	orderedIDs := make([]string, 0, len(rt.run.Layers))
	seenOrder := make(map[string]bool, len(rt.run.Layers))
	for _, id := range rt.run.LayerOrder {
		if _, ok := rt.run.Layers[id]; ok && !seenOrder[id] {
			orderedIDs = append(orderedIDs, id)
			seenOrder[id] = true
		}
	}
	if len(seenOrder) < len(rt.run.Layers) {
		var extra []string
		for id := range rt.run.Layers {
			if !seenOrder[id] {
				extra = append(extra, id)
			}
		}
		sort.Strings(extra)
		orderedIDs = append(orderedIDs, extra...)
	}

	hubID := ""
	for _, id := range orderedIDs {
		le := rt.run.Layers[id]
		cfg := rt.layerConfigs[id]
		if (le != nil && config.IsOrchestratorRole(le.Role)) || config.IsOrchestratorRole(cfg.Role) {
			hubID = id
			break
		}
	}
	if hubID == "" {
		return nil
	}

	parseWarning := strings.TrimSpace(rt.hubParseWarning)
	if parseWarning == "" && rt.run.HubView != nil {
		parseWarning = strings.TrimSpace(rt.run.HubView.ParseWarning)
	}
	rationale := ""
	if rt.run.Plan != nil {
		rationale = strings.TrimSpace(rt.run.Plan.Rationale)
	}

	view := &SteuererHubView{
		HubLayerID:    hubID,
		PlanRationale: rationale,
		ParseWarning:  parseWarning,
		Nodes:         make([]SteuererHubNode, 0, len(orderedIDs)),
		Edges:         make([]SteuererHubEdge, 0, len(orderedIDs)*2),
	}

	// 1. Nodes
	for _, id := range orderedIDs {
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		name := le.LayerName
		if name == "" {
			name = id
		}
		skippedReason := ""
		if le.Status == StateSkipped {
			if rt.run.Plan != nil {
				if task, ok := rt.run.Plan.Tasks[id]; ok {
					skippedReason = strings.TrimSpace(task.SkipReason)
				}
			}
			if skippedReason == "" {
				for i := len(rt.run.History) - 1; i >= 0; i-- {
					h := rt.run.History[i]
					if h.LayerID == id && h.State == StateSkipped && strings.TrimSpace(h.Message) != "" {
						skippedReason = strings.TrimSpace(h.Message)
						break
					}
				}
			}
		}
		view.Nodes = append(view.Nodes, SteuererHubNode{
			ID:            id,
			Name:          name,
			Role:          le.Role,
			Status:        string(le.Status),
			Access:        le.Access,
			SkippedReason: skippedReason,
		})
	}

	seenEdge := make(map[string]bool)
	addEdge := func(from, to, kind, status string) {
		if from == "" || to == "" || from == to {
			return
		}
		key := from + "->" + to + "|" + kind + "|" + status
		if seenEdge[key] {
			return
		}
		seenEdge[key] = true
		view.Edges = append(view.Edges, SteuererHubEdge{
			From:   from,
			To:     to,
			Kind:   kind,
			Status: status,
		})
	}

	// 2. Dispatch edges (Hub -> Spokes)
	hubCfg := rt.layerConfigs[hubID]
	dispatchTargets := make([]string, 0, len(hubCfg.Triggers))
	dispatchSeen := make(map[string]bool)
	for _, target := range hubCfg.Triggers {
		if target != hubID && rt.run.Layers[target] != nil && !dispatchSeen[target] {
			dispatchSeen[target] = true
			dispatchTargets = append(dispatchTargets, target)
		}
	}
	if len(dispatchTargets) == 0 {
		for _, id := range orderedIDs {
			if id == hubID {
				continue
			}
			if slices.Contains(rt.expectedParents[id], hubID) && !dispatchSeen[id] {
				dispatchSeen[id] = true
				dispatchTargets = append(dispatchTargets, id)
			}
		}
	}
	for _, target := range dispatchTargets {
		addEdge(hubID, target, "dispatch", hubEdgeStatusForLayer(rt.run.Layers[target]))
	}

	// 3. Explicit direct spoke-to-spoke edges (e.g. frontend -> zenit-ui)
	for _, id := range orderedIDs {
		if id == hubID {
			continue
		}
		cfg := rt.layerConfigs[id]
		for _, target := range cfg.CanRequest {
			if target == hubID || target == id || rt.run.Layers[target] == nil {
				continue
			}
			status := "allowed"
			if ap := rt.run.PendingApprovals[target]; ap != nil && ap.FromLayer == id {
				status = "awaiting_approval"
			} else {
				for _, fr := range rt.resumeStack {
					if fr.CallerLayerID == id && fr.TargetLayerID == target {
						status = "active"
						break
					}
				}
				if status == "allowed" {
					for _, q := range rt.pendingUpstreamQueue[target] {
						if q.Frame.CallerLayerID == id {
							status = "queued"
							break
						}
					}
				}
			}
			addEdge(id, target, "direct", status)
		}
		for _, target := range cfg.Triggers {
			if target == hubID || target == id || rt.run.Layers[target] == nil {
				continue
			}
			addEdge(id, target, "direct", hubEdgeStatusForLayer(rt.run.Layers[target]))
		}
	}

	// 4. Active mediation requests (resumeStack + PendingApprovals involving Hub)
	for _, fr := range rt.resumeStack {
		if fr.CallerLayerID == hubID || fr.TargetLayerID == hubID {
			status := "active"
			if ap := rt.run.PendingApprovals[fr.TargetLayerID]; ap != nil && ap.FromLayer == fr.CallerLayerID {
				status = "awaiting_approval"
			}
			addEdge(fr.CallerLayerID, fr.TargetLayerID, "mediation", status)
		}
	}
	if len(rt.run.PendingApprovals) > 0 {
		apKeys := make([]string, 0, len(rt.run.PendingApprovals))
		for k := range rt.run.PendingApprovals {
			apKeys = append(apKeys, k)
		}
		sort.Strings(apKeys)
		for _, k := range apKeys {
			ap := rt.run.PendingApprovals[k]
			if ap != nil && (ap.FromLayer == hubID || ap.TargetLayer == hubID) {
				addEdge(ap.FromLayer, ap.TargetLayer, "mediation", "awaiting_approval")
			}
		}
	}

	// 5. Queued mediation requests from rt.pendingUpstreamQueue
	if len(rt.pendingUpstreamQueue) > 0 {
		qKeys := make([]string, 0, len(rt.pendingUpstreamQueue))
		for k := range rt.pendingUpstreamQueue {
			qKeys = append(qKeys, k)
		}
		sort.Strings(qKeys)
		for _, targetID := range qKeys {
			for _, item := range rt.pendingUpstreamQueue[targetID] {
				view.QueuedMediations = append(view.QueuedMediations, QueuedMediation{
					FromLayerID:   item.Frame.CallerLayerID,
					TargetLayerID: item.Frame.TargetLayerID,
					Request:       item.Frame.Request,
				})
				addEdge(item.Frame.CallerLayerID, item.Frame.TargetLayerID, "mediation", "queued")
			}
		}
	}

	return view
}

func refreshActiveLayersLocked(rt *runRuntime) {
	active := make([]string, 0)
	for _, id := range rt.run.LayerOrder {
		st := rt.run.Layers[id].Status
		if st == StatePlanning || st == StateRunning || st == StateHookRunning || st == StateQueued {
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
	case StateDone, StateAwaitingApproval, StateWaitingUpstream, StateNeedsReview:
		evType = bus.EventHandoff
	}
	agent := "pipeline"
	if layerID != "" {
		agent = "pipeline:" + layerID
	}
	runID := ""
	spanID := ""
	subagent := ""
	if snap != nil {
		runID = snap.ID
		if le := snap.Layers[layerID]; le != nil {
			spanID = le.SpanID
			subagent = le.AgentProfile
		}
	}
	e.bus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    provider,
		AgentName:   agent,
		RunID:       runID,
		SpanID:      spanID,
		Subagent:    subagent,
		Type:        evType,
		Message:     msg,
		Data: map[string]any{
			"pipelineRun": snap,
			"layerId":     layerID,
			"state":       state,
		},
	})
}

// buildMultiRepoSiblingContextLocked renders a compact overview of sibling repositories
// participating in the current multi-repo pipeline run so each Spoke agent understands
// what other repos exist, which are active/completed/skipped, and which branches they use.
func buildMultiRepoSiblingContextLocked(rt *runRuntime, selfLayerID string) string {
	if rt == nil || rt.run == nil || len(rt.run.LayerOrder) <= 1 {
		return ""
	}
	var sb strings.Builder
	count := 0
	for _, id := range rt.run.LayerOrder {
		if id == selfLayerID {
			continue
		}
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		if count == 0 {
			sb.WriteString("## Multi-Repo Kontext (weitere Ebenen in diesem Pipeline-Run)\n")
		}
		count++
		role := strings.TrimSpace(le.Role)
		if role == "" {
			role = "repo"
		}
		fmt.Fprintf(&sb, "- `%s` (%s, Rolle: %s, Status: `%s`", le.LayerID, le.LayerName, role, le.Status)
		if strings.TrimSpace(le.Branch) != "" {
			fmt.Fprintf(&sb, ", Branch: `%s`", le.Branch)
		}
		sb.WriteString(")")
		if le.Status == StateDone && strings.TrimSpace(le.Summary) != "" {
			fmt.Fprintf(&sb, " — %s", truncateText(strings.TrimSpace(le.Summary), 160))
		} else if le.Status == StateSkipped && rt.run.Plan != nil {
			if task, ok := rt.run.Plan.Tasks[id]; ok && strings.TrimSpace(task.SkipReason) != "" {
				fmt.Fprintf(&sb, " — übersprungen: %s", truncateText(strings.TrimSpace(task.SkipReason), 120))
			}
		}
		sb.WriteByte('\n')
	}
	if count == 0 {
		return ""
	}
	return truncateText(strings.TrimSpace(sb.String()), 1400)
}

func buildEphemeralPrompt(
	layer config.LayerConfig,
	ticket string,
	policy config.PolicyConfig,
	personaBlock, memoryBlock, sshBlock string,
	plannedTask *PlannedLayerTask,
	ctx layerInputContext,
) string {
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Multi-Layer Ephemeral Session]\n")
	sb.WriteString(config.RenderPolicyPromptBlock(policy))
	sb.WriteString("\n")
	if strings.TrimSpace(personaBlock) != "" {
		sb.WriteString(personaBlock)
		sb.WriteString("\n\n")
	}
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
	if layer.MaxTokens > 0 {
		fmt.Fprintf(&sb, "## Token-Budget\nHalte deinen gesamten Token-Verbrauch auf dieser Ebene strikt innerhalb des Budgets von maximal %d Tokens. Arbeite fokussiert, vermeide unnötiges Einlesen großer Dateien und fasse Ausgaben prägnant zusammen.\n\n", layer.MaxTokens)
	}
	fmt.Fprintf(&sb, "## Ticket\n%s\n\n", ticket)

	if plannedTask != nil {
		if strings.TrimSpace(plannedTask.SubtaskPrompt) != "" {
			fmt.Fprintf(&sb, "## Fokussierter Teilauftrag (Organisator-Plan)\n%s\n\n", strings.TrimSpace(plannedTask.SubtaskPrompt))
		}
		if len(plannedTask.AcceptanceCriteria) > 0 {
			sb.WriteString("## Akzeptanzkriterien\n")
			for _, ac := range plannedTask.AcceptanceCriteria {
				fmt.Fprintf(&sb, "- %s\n", ac)
			}
			sb.WriteString("\n")
		}
		if len(plannedTask.FocusFiles) > 0 {
			fmt.Fprintf(&sb, "## Empfohlene Fokus-Dateien (CodeGraph)\n%s\n\n", strings.Join(plannedTask.FocusFiles, ", "))
		}
	}

	if ctx.UpstreamRequest != "" {
		fmt.Fprintf(&sb, "## Konkrete Upstream-Anforderung (von %s)\n%s\n\n", ctx.FromLayer, ctx.UpstreamRequest)
	}
	if len(ctx.Artifacts) > 1 {
		sb.WriteString("## Ergebnisse & Contracts aller vorgelagerten Ebenen (Fan-In)\n")
		for _, art := range ctx.Artifacts {
			fmt.Fprintf(&sb, "### Upstream: %s\n", art.FromLayer)
			if art.Summary != "" {
				fmt.Fprintf(&sb, "- Zusammenfassung: %s\n", art.Summary)
			}
			if art.ContractSummary != "" {
				fmt.Fprintf(&sb, "- Contract-Diff:\n%s\n", truncateText(art.ContractSummary, 2500))
			}
			sb.WriteString("\n")
		}
	} else {
		if ctx.UpstreamResult != "" {
			fmt.Fprintf(&sb, "## Ergebnis der vorherigen Ebene (%s)\n%s\n\n", ctx.FromLayer, truncateText(ctx.UpstreamResult, 2500))
		}
		if ctx.ContractSummary != "" {
			fmt.Fprintf(&sb, "## Contract-Auszug (kompakt, kein fremder Quellcode)\n%s\n\n", truncateText(ctx.ContractSummary, 3500))
		}
	}
	if ctx.WorktreeResumeSummary != "" || ctx.PriorErrorReason != "" || ctx.ContinuationNote != "" {
		sb.WriteString("## Fortsetzung eines bestehenden Laufs (Worktree-Stand beibehalten)\n")
		sb.WriteString("Du setzt einen bereits laufenden Pipeline-Run im bestehenden Worktree fort. Beginne NICHT von vorne und stelle bereits beantwortete Fragen NICHT erneut — prüfe zuerst den vorhandenen Stand und arbeite nahtlos weiter.\n")
		if ctx.PriorErrorReason != "" && ctx.RetryErrorLog == "" {
			fmt.Fprintf(&sb, "- Grund der vorherigen Unterbrechung: %s\n", truncateText(ctx.PriorErrorReason, 800))
		}
		if ctx.ContinuationNote != "" {
			fmt.Fprintf(&sb, "- Aktueller Fortsetzungshinweis des Nutzers: %s\n", ctx.ContinuationNote)
		}
		if ctx.WorktreeResumeSummary != "" {
			fmt.Fprintf(&sb, "\n### Aktueller Stand im wiederverwendeten Worktree\n%s\n", ctx.WorktreeResumeSummary)
		}
		sb.WriteString("\n")
	}
	if len(ctx.PriorAnswers) > 0 {
		contTrimmed := strings.TrimSpace(ctx.ContinuationNote)
		var renderedAnswers strings.Builder
		ansIdx := 0
		for _, qa := range ctx.PriorAnswers {
			q := strings.TrimSpace(qa.Question)
			a := strings.TrimSpace(qa.Answer)
			if a == "" {
				continue
			}
			// Avoid duplicating ContinuationNote when RetryWithOptions recorded it in both fields.
			if contTrimmed != "" && a == contTrimmed {
				continue
			}
			ansIdx++
			if q != "" {
				fmt.Fprintf(&renderedAnswers, "%d. [%s] Frage: %s\n   Antwort: %s\n", ansIdx, qa.LayerID, truncateText(q, 400), truncateText(a, 1200))
			} else {
				fmt.Fprintf(&renderedAnswers, "%d. [%s] Antwort: %s\n", ansIdx, qa.LayerID, truncateText(a, 1200))
			}
		}
		if ansIdx > 0 {
			sb.WriteString("## Bisherige Nutzer-Antworten in diesem Lauf (bereits geklärt — NICHT erneut fragen!)\n")
			sb.WriteString(renderedAnswers.String())
			sb.WriteString("\n")
		}
	} else if ctx.HumanAnswer != "" {
		fmt.Fprintf(&sb, "## Antwort des Nutzers auf deine Rückfrage\n%s\n\n", ctx.HumanAnswer)
	}
	if ctx.RetryErrorLog != "" {
		header := "Fehler-Log aus vorherigem postHook (bitte gezielt beheben)"
		if strings.HasPrefix(ctx.RetryErrorLog, "[Verifier-Fix-Loop") {
			header = "Verifier-Befunde (bitte gezielt beheben)"
		}
		fmt.Fprintf(&sb, "## %s\n```\n%s\n```\n\n", header, tailText(ctx.RetryErrorLog, 3000))
	}
	if len(layer.CanRequest) > 0 {
		fmt.Fprintf(&sb, "Erlaubte Upstream-Anforderungen (canRequest): %s\n\n", strings.Join(layer.CanRequest, ", "))
	}

	fmt.Fprintf(&sb, "## Strukturierter Abschluss (Pflicht)\n")
	fmt.Fprintf(&sb, "Schreibe am Ende deiner Arbeit `%s` (oder gib am Ende exakt einen der folgenden Blöcke aus):\n", filepath.ToSlash(filepath.Join("state", "done_"+sanitizeFileToken(layer.ID)+".md")))
	sb.WriteString("- Erfolg:\n  STATUS: DONE\n  SUMMARY: <kurze Diff-Zusammenfassung>\n")
	sb.WriteString("- Upstream benötigt:\n  STATUS: NEEDS_UPSTREAM\n  TARGET_LAYER: <erlaubte Layer-ID>\n  REQUEST: <konkrete Anforderung>\n")
	sb.WriteString("- Review nötig:\n  STATUS: NEEDS_REVIEW\n  REASON: <was geprüft werden muss>\n")
	sb.WriteString("- Blockiert:\n  STATUS: BLOCKED\n  REASON: <klare Rückfrage an den Nutzer>\n")
	sb.WriteString("- Fehlgeschlagen:\n  STATUS: FAILED\n  REASON: <klare Fehlerursache>\n")
	return sb.String()
}

func buildWorktreeResumeSnapshot(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var sb strings.Builder
	st := gitops.Status(ctx, dir)
	if st.IsGitRepo {
		if st.Branch != "" {
			fmt.Fprintf(&sb, "- Branch: `%s` (Pfad: `%s`)\n", st.Branch, dir)
		}
		if len(st.ChangedFiles) > 0 {
			limit := len(st.ChangedFiles)
			if limit > 25 {
				limit = 25
			}
			sb.WriteString("- Bereits geänderte/untracked Dateien im Worktree:\n")
			for i := 0; i < limit; i++ {
				ch := st.ChangedFiles[i]
				fmt.Fprintf(&sb, "  - [%s] %s\n", ch.Status, ch.Path)
			}
			if len(st.ChangedFiles) > limit {
				fmt.Fprintf(&sb, "  - ... (+%d weitere Dateien)\n", len(st.ChangedFiles)-limit)
			}
		} else {
			sb.WriteString("- Working Tree aktuell sauber (noch keine uncommitteten Änderungen).\n")
		}
		logCmd := gitCmd(ctx, dir, "log", "-n", "5", "--oneline")
		if out, err := logCmd.Output(); err == nil {
			lines := strings.TrimSpace(string(out))
			if lines != "" {
				fmt.Fprintf(&sb, "- Letzte Commits im Worktree:\n```\n%s\n```\n", truncateText(lines, 1000))
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

// revertReadOnlyViolations cleanly reverts unexpected file modifications created during
// a read-only phase so the repo stays clean without failing the pipeline run. Read-only layers
// run in the real checkout, so each path is first copied to backupDir (it may hold edits the
// user saved meanwhile); a path whose backup fails is left untouched.
func revertReadOnlyViolations(execDir, backupDir string, violations []string, before, after map[string]string) []string {
	if execDir == "" || backupDir == "" || len(violations) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var reverted []string
	for _, rel := range violations {
		rel = strings.TrimSpace(rel)
		if rel == "" || strings.Contains(rel, "..") {
			continue
		}
		st := strings.TrimSpace(after[rel])
		_, existedBefore := before[rel]
		abs := filepath.Join(execDir, filepath.FromSlash(rel))
		dst := filepath.Join(backupDir, filepath.FromSlash(rel))
		if err := backupPathTree(abs, dst); err != nil {
			// The original stays in place, so a partial copy (e.g. disk full mid-tree) is only wasted space.
			_ = os.RemoveAll(dst)
			continue
		}
		if !existedBefore && (st == "??" || strings.Contains(st, "?")) {
			if err := os.RemoveAll(abs); err == nil {
				reverted = append(reverted, rel)
			}
			continue
		}
		cmd := exec.CommandContext(ctx, "git", "checkout", "--", rel)
		cmd.Dir = execDir
		if err := cmd.Run(); err == nil {
			reverted = append(reverted, rel)
		}
	}
	return reverted
}

// readOnlyBackupMaxAge is how long read-only revert backups are kept before pruning.
const readOnlyBackupMaxAge = 14 * 24 * time.Hour

// pruneReadOnlyBackups best-effort removes per-run backup directories directly below root whose
// newest layer backup is older than maxAge. keepRunID (the run writing a backup now) is never
// pruned. Only real directories that are direct children of a non-symlink root are removed.
func pruneReadOnlyBackups(root, keepRunID string, maxAge time.Duration, now time.Time) {
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return
	}
	runs, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := now.Add(-maxAge)
	for _, r := range runs {
		if !r.IsDir() || r.Name() == keepRunID {
			continue
		}
		runDir := filepath.Join(root, r.Name())
		if newestDirModTime(runDir).Before(cutoff) {
			_ = os.RemoveAll(runDir)
		}
	}
}

// newestDirModTime is the latest mtime of dir and its direct subdirectories: a new
// <layer>/<timestamp> backup bumps its layer dir, not the run dir.
func newestDirModTime(dir string) time.Time {
	var newest time.Time
	if fi, err := os.Lstat(dir); err == nil {
		newest = fi.ModTime()
	}
	entries, _ := os.ReadDir(dir)
	for _, ent := range entries {
		if fi, err := ent.Info(); err == nil && ent.IsDir() && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	return newest
}

// personaRulesDir picks the directory whose .agent/rules feed the persona block. Worktrees live
// under the protected ~/.zenit-ops dir, so their rules are never listed: fall back to the workspace
// root like the runner does.
func personaRulesDir(execDir, wsRoot string) string {
	if wsRoot == "" || execDir == wsRoot {
		return execDir
	}
	if rules, err := config.ListRuleFiles(execDir); err != nil || len(rules) == 0 {
		return wsRoot
	}
	return execDir
}

// backupPathTree copies the file, symlink or directory tree at src to dst; a missing src needs no backup.
func backupPathTree(src, dst string) error {
	if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func resolveLayerDir(workspacePath, layerPath string) string {
	return config.ResolveLayerPath(workspacePath, layerPath)
}

func readContractExcerpt(layerDir, contractFile string) string {
	cf := strings.TrimSpace(contractFile)
	if cf == "" || config.IsProtectedPath(cf) {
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
	// Windows: no separate process group; Stop kills the tree via taskkill /T.
	if runtime.GOOS != "windows" {
		procgroup.Configure(cmd)
	}
	cmd.Cancel = func() error {
		return procgroup.Stop(cmd)
	}
	cmd.WaitDelay = 2 * time.Second
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func captureHeadSHA(ctx context.Context, dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	gitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := gitCmd(gitCtx, dir, "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func isActiveWorkerState(st LayerState) bool {
	return st == StatePlanning || st == StateQueued || st == StateRunning || st == StateHookRunning
}

func pickPrimaryApproval(layerOrder []string, m map[string]*PendingApproval) *ApprovalRequest {
	if len(m) == 0 {
		return nil
	}
	for _, id := range layerOrder {
		if ap, ok := m[id]; ok && ap != nil {
			cp := *ap
			return &cp
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if ap := m[k]; ap != nil {
			cp := *ap
			return &cp
		}
	}
	return nil
}

func pickPrimaryBlocked(layerOrder []string, m map[string]string) (string, string) {
	if len(m) == 0 {
		return "", ""
	}
	for _, id := range layerOrder {
		if reason, ok := m[id]; ok {
			return id, reason
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0], m[keys[0]]
}

func syncPendingApprovalLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	rt.run.PendingApproval = pickPrimaryApproval(rt.run.LayerOrder, rt.run.PendingApprovals)
}

func syncBlockedLayerLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	rt.run.BlockedLayer, rt.run.BlockedReason = pickPrimaryBlocked(rt.run.LayerOrder, rt.run.BlockedLayers)
}

func cloneLayerInputContext(v LayerInputContext) LayerInputContext {
	cp := v
	if v.PriorAnswers != nil {
		cp.PriorAnswers = append([]HumanAnswerRecord(nil), v.PriorAnswers...)
	}
	if v.Artifacts != nil {
		cp.Artifacts = make([]UpstreamArtifact, len(v.Artifacts))
		for i, art := range v.Artifacts {
			artCopy := art
			if art.ChangedAPIFiles != nil {
				artCopy.ChangedAPIFiles = append([]string(nil), art.ChangedAPIFiles...)
			}
			cp.Artifacts[i] = artCopy
		}
	}
	return cp
}

func clonePendingContextMap(src map[string]LayerInputContext) map[string]LayerInputContext {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]LayerInputContext, len(src))
	for k, v := range src {
		out[k] = cloneLayerInputContext(v)
	}
	return out
}

func clonePendingUpstreamQueue(src map[string][]queuedUpstreamRequest) map[string][]queuedUpstreamRequest {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string][]queuedUpstreamRequest, len(src))
	for k, list := range src {
		if len(list) == 0 {
			continue
		}
		copied := make([]queuedUpstreamRequest, len(list))
		for i, item := range list {
			copied[i] = queuedUpstreamRequest{
				Frame:   item.Frame,
				Context: cloneLayerInputContext(item.Context),
			}
		}
		out[k] = copied
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneRun(src *PipelineRun) *PipelineRun {
	cp := *src
	cp.LayerOrder = append([]string(nil), src.LayerOrder...)
	cp.ActiveLayers = append([]string(nil), src.ActiveLayers...)
	if len(src.ProtectedBranches) > 0 {
		cp.ProtectedBranches = append([]string(nil), src.ProtectedBranches...)
	} else {
		cp.ProtectedBranches = nil
	}
	cp.Layers = make(map[string]*LayerExecution, len(src.Layers))
	for k, v := range src.Layers {
		lcp := *v
		if v.ChangedAPIFiles != nil {
			lcp.ChangedAPIFiles = append([]string(nil), v.ChangedAPIFiles...)
		}
		if v.LiveChangedFiles != nil {
			lcp.LiveChangedFiles = append([]string(nil), v.LiveChangedFiles...)
		}
		if v.DependsOn != nil {
			lcp.DependsOn = append([]string(nil), v.DependsOn...)
		}
		if v.AcceptanceCriteria != nil {
			lcp.AcceptanceCriteria = append([]string(nil), v.AcceptanceCriteria...)
		}
		if v.ReviewFindings != nil {
			lcp.ReviewFindings = append([]reviewer.Finding(nil), v.ReviewFindings...)
		}
		if v.ReviewSafe != nil {
			s := *v.ReviewSafe
			lcp.ReviewSafe = &s
		}
		cp.Layers[k] = &lcp
	}
	if src.CostSummary != nil {
		cs := *src.CostSummary
		if src.CostSummary.Layers != nil {
			cs.Layers = append([]LayerModelSummary(nil), src.CostSummary.Layers...)
		}
		cp.CostSummary = &cs
	}
	if src.HubView != nil {
		hv := *src.HubView
		if src.HubView.Nodes != nil {
			hv.Nodes = append([]SteuererHubNode(nil), src.HubView.Nodes...)
		}
		if src.HubView.Edges != nil {
			hv.Edges = append([]SteuererHubEdge(nil), src.HubView.Edges...)
		}
		if src.HubView.QueuedMediations != nil {
			hv.QueuedMediations = append([]QueuedMediation(nil), src.HubView.QueuedMediations...)
		}
		cp.HubView = &hv
	}
	if src.Plan != nil {
		p := *src.Plan
		p.SelectedLayers = append([]string(nil), src.Plan.SelectedLayers...)
		if src.Plan.Tasks != nil {
			p.Tasks = make(map[string]PlannedLayerTask, len(src.Plan.Tasks))
			for tk, tv := range src.Plan.Tasks {
				tCopy := tv
				tCopy.AcceptanceCriteria = append([]string(nil), tv.AcceptanceCriteria...)
				tCopy.FocusFiles = append([]string(nil), tv.FocusFiles...)
				tCopy.AffectedRoutes = append([]string(nil), tv.AffectedRoutes...)
				tCopy.AffectedTests = append([]string(nil), tv.AffectedTests...)
				tCopy.DependsOn = append([]string(nil), tv.DependsOn...)
				p.Tasks[tk] = tCopy
			}
		}
		cp.Plan = &p
	}
	if src.Synthesis != nil {
		syn := *src.Synthesis
		syn.CompletedLayers = append([]string(nil), src.Synthesis.CompletedLayers...)
		syn.SkippedLayers = append([]string(nil), src.Synthesis.SkippedLayers...)
		syn.ContractLayers = append([]string(nil), src.Synthesis.ContractLayers...)
		cp.Synthesis = &syn
	}
	if src.PendingApproval != nil {
		ap := *src.PendingApproval
		cp.PendingApproval = &ap
	}
	if src.PendingApprovals != nil {
		cp.PendingApprovals = make(map[string]*PendingApproval, len(src.PendingApprovals))
		for k, v := range src.PendingApprovals {
			if v != nil {
				ap := *v
				cp.PendingApprovals[k] = &ap
			}
		}
	}
	if src.BlockedLayers != nil {
		cp.BlockedLayers = make(map[string]string, len(src.BlockedLayers))
		for k, v := range src.BlockedLayers {
			cp.BlockedLayers[k] = v
		}
	}
	cp.HumanAnswers = append([]HumanAnswerRecord(nil), src.HumanAnswers...)
	cp.History = append([]TransitionRecord(nil), src.History...)
	if src.ResumeStack != nil {
		cp.ResumeStack = append([]resumeFrame(nil), src.ResumeStack...)
	}
	if src.VisitCount != nil {
		cp.VisitCount = make(map[string]int, len(src.VisitCount))
		for k, v := range src.VisitCount {
			cp.VisitCount[k] = v
		}
	}
	if src.PendingContext != nil {
		cp.PendingContext = clonePendingContextMap(src.PendingContext)
	}
	if src.PendingInputs != nil {
		cp.PendingInputs = make(map[string][]UpstreamArtifact, len(src.PendingInputs))
		for k, v := range src.PendingInputs {
			cp.PendingInputs[k] = append([]UpstreamArtifact(nil), v...)
		}
	}
	if src.PendingUpstreamQueue != nil {
		cp.PendingUpstreamQueue = clonePendingUpstreamQueue(src.PendingUpstreamQueue)
	}
	if src.ExpectedParents != nil {
		cp.ExpectedParents = make(map[string][]string, len(src.ExpectedParents))
		for k, v := range src.ExpectedParents {
			cp.ExpectedParents[k] = append([]string(nil), v...)
		}
	}
	if src.CompletedParents != nil {
		cp.CompletedParents = make(map[string][]string, len(src.CompletedParents))
		for k, v := range src.CompletedParents {
			cp.CompletedParents[k] = append([]string(nil), v...)
		}
	}
	return &cp
}

func truncateText(s string, maxLen int) string {
	return truncateRunes(s, maxLen, "\n... [gekürzt]")
}

// tailText keeps the last n runes: build and test logs put the actual error at the end.
func tailText(s string, n int) string {
	runes := []rune(s)
	if n <= 0 || len(runes) <= n {
		return s
	}
	return "[gekürzt] …" + string(runes[len(runes)-n:])
}

// lastLines returns the last n non-empty lines of s, capped to maxRunes from the end.
func lastLines(s string, n, maxRunes int) string {
	var keep []string
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0 && len(keep) < n; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			keep = append([]string{l}, keep...)
		}
	}
	return tailText(strings.Join(keep, " | "), maxRunes)
}

func newPipelineID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "pipe-" + hex.EncodeToString(b[:])
}

// formatAgentQuestions renders a question tool call (e.g. AskUserQuestion) as the BLOCKED reason the user answers.
func formatAgentQuestions(qs []map[string]any) string {
	lines := make([]string, 0, len(qs))
	for _, q := range qs {
		text, _ := q["question"].(string)
		if h, _ := q["header"].(string); h != "" {
			text = h + ": " + text
		}
		opts, _ := q["options"].([]map[string]any)
		labels := make([]string, 0, len(opts))
		for _, o := range opts {
			if l, _ := o["label"].(string); l != "" {
				labels = append(labels, l)
			}
		}
		if len(labels) > 0 {
			text += " (Optionen: " + strings.Join(labels, " / ") + ")"
		}
		lines = append(lines, text)
	}
	return strings.Join(lines, "\n")
}
