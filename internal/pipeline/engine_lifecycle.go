package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
		resolved := resolveLayerExecDir(ws, l)
		layerAccess := strings.TrimSpace(l.Access)
		if layerAccess == "" && isOrchestratorRole(l.Role) {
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
	}

	e.mu.Lock()
	e.runs[runID] = rt
	e.pruneInMemoryRunsLocked()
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
	return e.StartRun(ws, req)
}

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
	allowed, _ := e.guardian.AllowRun(providerID)
	return allowed
}

// ResumeRun recovers a FAILED, ABORTED, or BLOCKED multi-repo pipeline run from its last
// completed checkpoint. All DONE and SKIPPED layers remain intact (preserving their worktrees,
// summaries, PR URLs, and artifacts). Non-completed layers are reset to IDLE and the frontier
// layers whose dependencies are satisfied are launched immediately.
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
	if len(frontier) == 0 {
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
	startIsHub := isOrchestratorRole(startCfg.Role)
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
		e.failLayer(rt, startLayerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit nach Planungsphase erreicht ($%.2f / $%.2f)", curCost, maxCost))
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
		if plan.Mode == "hybrid-llm" && !isOrchestratorRole(rt.layerConfigs[startLayerID].Role) {
			chainedAny := false
			for _, id := range rt.run.LayerOrder {
				if id == startLayerID {
					continue
				}
				cfg := rt.layerConfigs[id]
				if isOrchestratorRole(cfg.Role) {
					continue
				}
				task, exists := plan.Tasks[id]
				if !exists || task.Skip || strings.TrimSpace(task.SubtaskPrompt) == "" {
					continue
				}
				if len(rt.expectedParents[id]) > 0 {
					continue
				}
				if !containsStr(task.DependsOn, startLayerID) {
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
