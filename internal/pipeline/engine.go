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
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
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

type runRuntime struct {
	run              *PipelineRun
	workspace        config.Workspace
	layerConfigs     map[string]config.LayerConfig
	resumeStack      []resumeFrame
	visitCount       map[string]int
	activeCount      int
	runCostUSD       float64
	cancel           context.CancelFunc
	ctx              context.Context
	// Context injected into the next layer execution (contract diffs, upstream answers, retry logs, HITL answers)
	pendingContext   map[string]layerInputContext
	pendingInputs    map[string][]UpstreamArtifact
	expectedParents  map[string][]string
	completedParents map[string]map[string]bool
	outputTail       map[string][]string
}

type layerInputContext struct {
	FromLayer             string
	ContractSummary       string
	UpstreamRequest       string
	UpstreamResult        string
	RetryErrorLog         string
	PriorErrorReason      string
	HumanAnswer           string
	ContinuationNote      string
	PriorAnswers          []HumanAnswerRecord
	WorktreeResumeSummary string
	Artifacts             []UpstreamArtifact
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
	hookRunner       HookRunner
	customHookRunner bool
	branchEnsurer    BranchEnsurer
	worktreeEnsurer  WorktreeEnsurer
	prCreator        PRCreator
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
			LayerID:      l.ID,
			LayerName:    l.Name,
			Role:         l.Role,
			AgentProfile: l.AgentProfile,
			Access:       l.Access,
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
		ID:             runID,
		WorkspaceID:    ws.ID,
		Ticket:         ticket,
		StartLayer:     startLayerID,
		Status:         RunRunning,
		UseWorktrees:   useWorktrees,
		AutoPlan:       req.AutoPlan,
		EnableVerifier: req.EnableVerifier,
		VerifierAgent:  strings.TrimSpace(req.VerifierAgent),
		StrictOutcome:  req.StrictOutcome,
		MaxCostUSD:     req.MaxCostUSD,
		TimeoutSec:     req.TimeoutSec,
		ActiveLayers:   []string{},
		HopCount:       0,
		MaxHops:        maxHops,
		AutoRetry:      req.AutoRetry,
		CreatedAt:      now,
		UpdatedAt:      now,
		LayerOrder:     order,
		Layers:         execMap,
		HumanAnswers:   []HumanAnswerRecord{},
		History:        []TransitionRecord{},
	}

	ctx, cancel := context.WithCancel(context.Background())
	rt := &runRuntime{
		run:              run,
		workspace:        ws,
		layerConfigs:     layerMap,
		resumeStack:      []resumeFrame{},
		visitCount:       make(map[string]int),
		activeCount:      1,
		cancel:           cancel,
		ctx:              ctx,
		pendingContext:   make(map[string]layerInputContext),
		pendingInputs:    make(map[string][]UpstreamArtifact),
		expectedParents:  computeReachableExpectedParents(layerMap, startLayerID, nil),
		completedParents: make(map[string]map[string]bool),
	}

	e.mu.Lock()
	e.runs[runID] = rt
	e.transitionLocked(rt, startLayerID, StateQueued, fmt.Sprintf("Pipeline %s gestartet auf Ebene %s", runID, startCfg.Name))
	snap := cloneRun(run)
	e.mu.Unlock()

	e.emitPipelineEvent(ws.ID, startLayerID, startCfg.Provider, StateQueued, fmt.Sprintf("Pipeline %s gestartet (%s): %s", runID, startCfg.Name, ticket), snap)

	go e.launchFromStart(rt, startLayerID)
	return snap, nil
}

func (e *Engine) launchFromStart(rt *runRuntime, startLayerID string) {
	if rt.run.AutoPlan {
		e.mu.Lock()
		e.transitionLocked(rt, startLayerID, StatePlanning, "Organisator-Agent erstellt Hybrid-Ausführungsplan")
		snapPlanStart := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(rt.workspace.ID, startLayerID, "master", StatePlanning, "Organisator-Agent analysiert Ticket & Code-Graph", snapPlanStart)
	}

	plan := e.runOrchestratorPlan(rt)
	if plan != nil {
		e.mu.Lock()
		rt.run.Plan = plan
		rt.expectedParents = computeReachableExpectedParents(rt.layerConfigs, startLayerID, plan)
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

// Retry re-runs or resumes a failed/blocked/aborted layer in the existing run and worktree.
func (e *Engine) Retry(workspaceID, runID, layerID string) (*PipelineRun, error) {
	return e.RetryWithNote(workspaceID, runID, layerID, "")
}

// RetryWithNote continues an existing pipeline run directly from a failed, hook-failed,
// blocked, aborted, or needs-review layer, reusing its isolated worktree and preserving
// all previous HumanAnswers plus an optional continuation note.
func (e *Engine) RetryWithNote(workspaceID, runID, layerID, note string) (*PipelineRun, error) {
	note = strings.TrimSpace(note)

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

	targetID := strings.TrimSpace(layerID)
	if targetID == "" {
		for _, id := range rt.run.LayerOrder {
			st := rt.run.Layers[id].Status
			if st == StateFailedHook || st == StateFailed || st == StateBlocked || st == StateAborted || st == StateNeedsReview {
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

	hookErrLog := strings.TrimSpace(le.HookOutput)
	priorReason := strings.TrimSpace(le.LastError)
	if priorReason == "" {
		priorReason = strings.TrimSpace(rt.run.BlockedReason)
	}
	if priorReason == "" {
		priorReason = strings.TrimSpace(rt.run.AbortReason)
	}

	if rt.ctx == nil || rt.ctx.Err() != nil {
		ctx, cancel := context.WithCancel(context.Background())
		rt.ctx = ctx
		rt.cancel = cancel
	}
	if rt.pendingContext == nil {
		rt.pendingContext = make(map[string]layerInputContext)
	}

	if note != "" {
		rt.run.HumanAnswers = append(rt.run.HumanAnswers, HumanAnswerRecord{
			Timestamp: time.Now().UTC(),
			LayerID:   targetID,
			Question:  "Fortsetzungshinweis des Nutzers",
			Answer:    note,
		})
	}

	le.RetryCount++
	le.LastError = ""
	le.HookStatus = ""
	rt.run.Status = RunRunning
	rt.run.BlockedLayer = ""
	rt.run.BlockedReason = ""
	rt.run.AbortReason = ""
	rt.run.FinishedAt = time.Time{}
	rt.activeCount++

	prevCtx := rt.pendingContext[targetID]
	if hookErrLog != "" {
		prevCtx.RetryErrorLog = hookErrLog
	} else {
		prevCtx.RetryErrorLog = ""
	}
	prevCtx.PriorErrorReason = priorReason
	if note != "" {
		prevCtx.ContinuationNote = note
	}
	rt.pendingContext[targetID] = prevCtx

	prov := le.Provider
	layerName := le.LayerName
	retryCnt := le.RetryCount

	transitionMsg := fmt.Sprintf("Lauf auf Ebene %s direkt fortgesetzt (Versuch #%d, Worktree & Antworten bleiben erhalten)", layerName, retryCnt)
	if hookErrLog != "" {
		transitionMsg = fmt.Sprintf("Retry #%d für Ebene %s mit Fehler-Log gestartet", retryCnt, layerName)
	}
	e.transitionLocked(rt, targetID, StateQueued, transitionMsg)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	e.emitPipelineEvent(workspaceID, targetID, prov, StateQueued, transitionMsg, snap)

	go e.runLayer(rt, targetID)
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
		e.handleDone(rt, layerCfg, execDir, SessionOutcome{
			Status:  OutcomeDone,
			Summary: summary,
		}, nil, false)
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

	var shouldSynthesize bool
	var wsID string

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
			case StateBlocked, StateNeedsReview:
				hasBlocked = true
			case StateFailed, StateFailedHook:
				hasFailed = true
			case StatePlanning, StateQueued, StateRunning, StateHookRunning, StateWaitingUpstream:
				hasInFlight = true
			}
		}

		switch {
		case hasPendingApproval:
			rt.run.Status = RunAwaitingApproval
			e.persistRunLocked(rt)
		case hasBlocked:
			rt.run.Status = RunBlocked
			e.persistRunLocked(rt)
		case hasFailed:
			rt.run.Status = RunFailed
			rt.run.FinishedAt = time.Now().UTC()
			e.persistRunLocked(rt)
		case !hasInFlight:
			shouldSynthesize = true
			wsID = rt.workspace.ID
		}
	}
	e.mu.Unlock()

	if !shouldSynthesize {
		return
	}

	synthesis := e.runVerifierAndSynthesize(rt)

	e.mu.Lock()
	if rt.run.Status == RunRunning && rt.activeCount == 0 {
		rt.run.Synthesis = synthesis
		rt.run.Status = RunDone
		rt.run.FinishedAt = time.Now().UTC()
		e.persistRunLocked(rt)
	}
	snap := cloneRun(rt.run)
	runID := rt.run.ID
	e.mu.Unlock()

	finalMsg := fmt.Sprintf("Pipeline %s erfolgreich abgeschlossen.", runID)
	if synthesis != nil && synthesis.Summary != "" {
		finalMsg = synthesis.Summary
	}
	e.emitPipelineEvent(wsID, layerID, "pipeline", StateDone, finalMsg, snap)
	if synthesis != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			SpanID:      "span-synthesis-" + runID,
			Subagent:    "master",
			Type:        bus.EventHandoff,
			Message:     synthesis.Summary,
			Data:        map[string]any{"pipelineRun": snap, "synthesis": synthesis},
		})
	}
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
	providerID := le.Provider
	repoDir := resolveLayerDir(rt.workspace.Path, layerCfg.Path)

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
	branchFn := e.branchEnsurer
	worktreeFn := e.worktreeEnsurer
	hookFn := e.hookRunner
	e.mu.Unlock()

	e.emitPipelineEvent(wsID, layerID, providerID, StateRunning, fmt.Sprintf("Ephemere Session für %s gestartet", layerCfg.Name), snapStart)

	// 1. Budget guardian & per-run cost cap check
	if allowed, budgetSt := e.guardian.AllowRun(providerID); !allowed {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, budgetSt.Reason)
		return
	}
	if maxCostUSD > 0 && currentRunCost >= maxCostUSD {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit erreicht ($%.2f / $%.2f)", currentRunCost, maxCostUSD))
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
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    le.AgentProfile,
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
				Subagent:    le.AgentProfile,
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Worktree-Fallback auf %s (%v)", repoDir, wtErr),
			})
		}
	}

	// Per-directory execution lock: different repos or distinct worktrees run 100% in parallel!
	unlockExec := e.acquireRepoLock("exec:" + execDir)
	defer unlockExec()

	if !le.UsingWorktree && !isReadOnly && layerCfg.AutoBranchPrefix != "" && branchFn != nil {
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
				RunID:       runID,
				SpanID:      spanID,
				Subagent:    le.AgentProfile,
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
				Subagent:    le.AgentProfile,
				Type:        bus.EventTask,
				Message:     brRes.Message,
			})
		}
	}

	// 3. Remove any stale state/done_<layer>.md before starting fresh ephemeral session
	if execDir != "" && !isReadOnly {
		_ = os.Remove(DoneFilePath(execDir, layerID))
	}

	// Capture git baseline if Read-Only mode is enforced for this layer
	var readOnlyBefore map[string]string
	if isReadOnly && execDir != "" {
		readOnlyBefore = snapshotPipelineDirtyFiles(execDir)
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
	personaBlock := ""
	var allowedTools []string
	if subagentSpec != nil {
		personaBlock = config.RenderSubagentPromptBlock(execDir, *subagentSpec, 3500)
		allowedTools = append([]string(nil), subagentSpec.AllowedMCPTools...)
	}

	e.mu.RLock()
	priorAnswers := append([]HumanAnswerRecord(nil), rt.run.HumanAnswers...)
	retryCount := le.RetryCount
	visitCnt := rt.visitCount[layerID]
	e.mu.RUnlock()
	if len(priorAnswers) > 0 {
		inputCtx.PriorAnswers = priorAnswers
	}
	if retryCount > 0 || visitCnt > 1 || len(priorAnswers) > 0 || inputCtx.PriorErrorReason != "" || inputCtx.ContinuationNote != "" {
		inputCtx.WorktreeResumeSummary = buildWorktreeResumeSnapshot(execDir)
	}

	prompt := buildEphemeralPrompt(layerCfg, ticket, pol, personaBlock, memBlock, sshBlock, plannedTask, inputCtx)
	var focusFiles []string
	if plannedTask != nil {
		focusFiles = plannedTask.FocusFiles
	}
	if graphBlock := buildSmartGraphContext(execDir, ticket, focusFiles); graphBlock != "" {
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

	var layerWatchdog *providers.IdleWatchdog
	layerCtx := runCtx
	if timeoutSec > 0 {
		layerWatchdog = providers.NewIdleWatchdog(runCtx, time.Duration(timeoutSec)*time.Second, execDir)
		layerCtx = layerWatchdog.Context()
		defer layerWatchdog.Stop()
	}

	e.mu.Lock()
	le.LastActivityAt = time.Now().UTC()
	le.LastActivityMsg = "Session gestartet"
	subagentName := le.AgentProfile
	e.mu.Unlock()

	stopLiveMonitor := e.startLayerLiveMonitor(layerCtx, rt, layerID, providerID, spanID, execDir, layerWatchdog)
	defer stopLiveMonitor()

	err := prov.Run(layerCtx, providers.RunRequest{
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

		var costDelta float64
		if line.Usage != nil {
			rec := e.tracker.RecordFromHintWithMeta(wsID, providerID, line.Usage, usageMeta)
			recordedExactUsage = true
			costDelta = rec.CostUSD
		} else if parsedRec, ok := telemetry.ParseUsageLine(wsID, providerID, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			rec := e.tracker.Record(*parsedRec)
			recordedExactUsage = true
			costDelta = rec.CostUSD
		}

		nowLine := time.Now().UTC()
		activityLabel := strings.TrimSpace(line.Message)
		if line.ToolName != "" {
			activityLabel = "Tool: " + line.ToolName
		}
		if len(activityLabel) > 160 {
			activityLabel = activityLabel[:160] + "…"
		}

		e.mu.Lock()
		if costDelta > 0 {
			rt.runCostUSD += costDelta
			rt.run.RunCostUSD = rt.runCostUSD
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

		evData := map[string]any{"pipelineRunId": runID, "layerId": layerID}
		if line.ToolName != "" {
			evData["toolName"] = line.ToolName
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
		e.mu.Lock()
		rt.runCostUSD += rec.CostUSD
		rt.run.RunCostUSD = rt.runCostUSD
		e.mu.Unlock()
	}

	if layerWatchdog.TimedOut() || errors.Is(err, context.DeadlineExceeded) {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Ebene %s ist inaktiv/stuck (Timeout nach %ds ohne Output oder Datei-Aktivität)", layerCfg.Name, timeoutSec))
		return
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
		if isTransientProviderError(err, outputBuf.String()) && runCtx.Err() == nil {
			e.mu.Lock()
			canHeal := le.RetryCount < 2
			attempt := le.RetryCount + 1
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
					e.failLayer(rt, layerID, StateAborted, RunAborted, "Session während Auto-Heal abgebrochen")
					return
				case <-time.After(backoff):
				}

				e.mu.Lock()
				if rt.ctx.Err() != nil || rt.run.Status == RunAborted {
					e.mu.Unlock()
					return
				}
				le.RetryCount++
				rt.activeCount++
				prevCtx := rt.pendingContext[layerID]
				prevCtx.PriorErrorReason = fmt.Sprintf("Vorübergehender Provider-Fehler: %v", err)
				rt.pendingContext[layerID] = prevCtx
				e.mu.Unlock()

				go e.runLayer(rt, layerID)
				return
			}
		}
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Agent-Session fehlgeschlagen: %v", err))
		return
	}

	// Enforce Read-Only verification if this layer is read-only
	if isReadOnly && readOnlyBefore != nil {
		after := snapshotPipelineDirtyFiles(execDir)
		if violations := diffPipelineDirtySnapshots(readOnlyBefore, after); len(violations) > 0 {
			e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Read-Only-Verletzung auf Ebene %s: unerlaubte Änderungen (%s)", layerCfg.Name, strings.Join(violations, ", ")))
			return
		}
	}

	// 5. Parse structured outcome (state/done_<layer>.md or stdout)
	outcome := ParseOutcome(execDir, layerID, outputBuf.String())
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
			healed := resolveAutoHealedHook(execDir, hookCmd)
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
			e.mu.Lock()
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
					if len(trimmed) > 140 {
						le.LastActivityMsg = "postHook: " + trimmed[:140] + "…"
					} else {
						le.LastActivityMsg = "postHook: " + trimmed
					}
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
			if errors.Is(hookErr, context.Canceled) || runCtx.Err() != nil {
				e.failLayer(rt, layerCfg.ID, StateAborted, RunAborted, "postHook abgebrochen")
				return
			}
			if hookErr != nil {
				fullErr := strings.TrimSpace(hookOut)
				if fullErr == "" {
					fullErr = hookErr.Error()
				}
				failMsg := fmt.Sprintf("postHook fehlgeschlagen (%s): %v", hookCmd, hookErr)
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
	}

	// Deterministic Zero-LLM Static Diff-Review Gate (secrets, protected paths, debug leftovers)
	reviewSafe, reviewFindings := runLayerDiffGate(runCtx, execDir, layerCfg.Name)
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
		var readyAfterSkip []string
		for _, trigID := range layerCfg.Triggers {
			if _, exists := rt.layerConfigs[trigID]; !exists {
				continue
			}
			markParentCompletedLocked(rt, trigID, layerCfg.ID)
			expected := rt.expectedParents[trigID]
			if len(expected) <= 1 {
				e.transitionLocked(rt, trigID, StateSkipped, fmt.Sprintf("Übersprungen: Keine API-/Contract-Änderung in %s erkannt", layerCfg.Name))
				continue
			}
			// Multi-parent Fan-In: only launch if all parents are done AND at least one parent delivered an artifact
			if allParentsCompletedLocked(rt, trigID) {
				if len(rt.pendingInputs[trigID]) > 0 {
					rt.activeCount++
					e.transitionLocked(rt, trigID, StateQueued, fmt.Sprintf("Fan-In bereit nach Abschluss aller Abhängigkeiten (%s)", strings.Join(expected, ", ")))
					readyAfterSkip = append(readyAfterSkip, trigID)
				} else {
					e.transitionLocked(rt, trigID, StateSkipped, fmt.Sprintf("Übersprungen: Keine API-/Contract-Änderung in %s erkannt", layerCfg.Name))
				}
			}
		}
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		if len(readyAfterSkip) > 0 {
			e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("%s ohne Contract-Änderung — starte bereite Fan-In Ebenen: %s", layerCfg.Name, strings.Join(readyAfterSkip, ", ")), snap)
			for _, trigID := range readyAfterSkip {
				go e.runLayer(rt, trigID)
			}
			return
		}
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, fmt.Sprintf("Keine API-/Contract-Änderung in %s — nachgelagerte Ebenen übersprungen.", layerCfg.Name), snap)
		return
	}

	// Case C: Parallel fan-out with Fan-In barrier (Diamond Dependencies wait until ALL reachable parents finish!)
	artifact := UpstreamArtifact{
		FromLayer:       layerCfg.ID,
		Summary:         outcome.Summary,
		ContractSummary: contractExcerpt,
		ChangedAPIFiles: append([]string(nil), diffRes.ChangedFiles...),
	}
	var nextTriggers []string
	var waitingFanIn []string
	for _, trigID := range layerCfg.Triggers {
		if _, exists := rt.layerConfigs[trigID]; !exists {
			continue
		}
		if rt.run.Plan != nil && rt.run.Plan.Tasks[trigID].Skip {
			continue
		}

		// Merge upstream artifact without overwriting prior parents' contract diffs
		rt.pendingInputs[trigID] = append(rt.pendingInputs[trigID], artifact)
		markParentCompletedLocked(rt, trigID, layerCfg.ID)

		// Check Fan-In barrier: if trigID has multiple reachable parents, wait until all are done!
		if !allParentsCompletedLocked(rt, trigID) {
			waitingFanIn = append(waitingFanIn, trigID)
			e.transitionLocked(rt, trigID, StateWaitingUpstream, fmt.Sprintf("Fan-In Wartepunkt: %s fertig, warte auf weitere Abhängigkeiten (%s)", layerCfg.Name, strings.Join(rt.expectedParents[trigID], ", ")))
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
		// Keep single-parent pendingContext populated for backward compatibility alongside merged Artifacts
		rt.pendingContext[trigID] = layerInputContext{
			FromLayer:       layerCfg.ID,
			ContractSummary: contractExcerpt,
			UpstreamResult:  outcome.Summary,
		}
		rt.activeCount++
		triggerMsg := fmt.Sprintf("Parallel getriggert von %s", layerCfg.Name)
		if len(rt.expectedParents[trigID]) > 1 {
			triggerMsg = fmt.Sprintf("Fan-In bereit (alle Abhängigkeiten erfüllt: %s)", strings.Join(rt.expectedParents[trigID], ", "))
		}
		e.transitionLocked(rt, trigID, StateQueued, triggerMsg)
		nextTriggers = append(nextTriggers, trigID)
	}

	refreshActiveLayersLocked(rt)
	snap := cloneRun(rt.run)
	e.mu.Unlock()

	if len(nextTriggers) == 0 {
		msg := doneMsg
		if len(waitingFanIn) > 0 {
			msg = fmt.Sprintf("%s abgeschlossen — %s wartet auf weitere Fan-In Abhängigkeiten", layerCfg.Name, strings.Join(waitingFanIn, ", "))
		}
		e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateDone, msg, snap)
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
	if len(expected) <= 1 {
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
				fmt.Fprintf(&sb, "- Contract-Diff:\n%s\n", art.ContractSummary)
			}
			sb.WriteString("\n")
		}
	} else {
		if ctx.UpstreamResult != "" {
			fmt.Fprintf(&sb, "## Ergebnis der vorherigen Ebene (%s)\n%s\n\n", ctx.FromLayer, ctx.UpstreamResult)
		}
		if ctx.ContractSummary != "" {
			fmt.Fprintf(&sb, "## Contract-Auszug (kompakt, kein fremder Quellcode)\n%s\n\n", ctx.ContractSummary)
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
		sb.WriteString("## Bisherige Nutzer-Antworten in diesem Lauf (bereits geklärt — NICHT erneut fragen!)\n")
		for idx, qa := range ctx.PriorAnswers {
			q := strings.TrimSpace(qa.Question)
			a := strings.TrimSpace(qa.Answer)
			if a == "" {
				continue
			}
			if q != "" {
				fmt.Fprintf(&sb, "%d. [%s] Frage: %s\n   Antwort: %s\n", idx+1, qa.LayerID, truncateText(q, 400), a)
			} else {
				fmt.Fprintf(&sb, "%d. [%s] Antwort: %s\n", idx+1, qa.LayerID, a)
			}
		}
		sb.WriteString("\n")
	} else if ctx.HumanAnswer != "" {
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
		logCmd := exec.CommandContext(ctx, "git", "log", "-n", "5", "--oneline")
		logCmd.Dir = dir
		if out, err := logCmd.Output(); err == nil {
			lines := strings.TrimSpace(string(out))
			if lines != "" {
				fmt.Fprintf(&sb, "- Letzte Commits im Worktree:\n```\n%s\n```\n", truncateText(lines, 1000))
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

func snapshotPipelineDirtyFiles(dir string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo {
		return nil
	}
	out := make(map[string]string, len(st.ChangedFiles))
	for _, ch := range st.ChangedFiles {
		out[ch.Path] = ch.Status
	}
	return out
}

func diffPipelineDirtySnapshots(before, after map[string]string) []string {
	var changed []string
	for p, st := range after {
		if prev, ok := before[p]; !ok || prev != st {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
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
	if src.PendingInputs != nil {
		cp.PendingInputs = make(map[string][]UpstreamArtifact, len(src.PendingInputs))
		for k, v := range src.PendingInputs {
			cp.PendingInputs[k] = append([]UpstreamArtifact(nil), v...)
		}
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
