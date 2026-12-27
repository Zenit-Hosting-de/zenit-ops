package pipeline

import (
	"context"
	"log"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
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
}

const maxInMemoryRuns = 200

type layerInputContext = LayerInputContext

type deployCancelEntry struct {
	cancel context.CancelFunc
}

// Engine orchestrates ephemeral multi-layer agent sessions over the central EventBus
// with true parallel per-repo execution, isolated git worktrees, and human-in-the-loop resume.
type Engine struct {
	mu               sync.RWMutex
	runs             map[string]*runRuntime
	deployCancels    map[string]*deployCancelEntry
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
		if rec := recover(); rec != nil {
			log.Printf("[pipeline] panic recovered in run lifecycle callback for run %s: %v\n%s", snap.ID, rec, string(debug.Stack()))
		}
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

func (e *Engine) failLayer(rt *runRuntime, layerID string, lState LayerState, rStatus RunStatus, reason string) {
	e.mu.Lock()
	le := rt.run.Layers[layerID]
	le.FinishedAt = time.Now().UTC()
	if !le.StartedAt.IsZero() {
		le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
	}
	le.LayerOnly = false
	le.LastError = reason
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

func refreshActiveLayersLocked(rt *runRuntime) {
	active := make([]string, 0)
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		st := le.Status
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
