package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
		e.transitionLocked(rt, approval.FromLayer, StateAborted, reason)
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
	e.transitionLocked(rt, approval.TargetLayer, StateQueued, fmt.Sprintf("Freigabe erteilt für %s (angefordert von %s)", approval.TargetLayer, approval.FromLayer))
	refreshActiveLayersLocked(rt)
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
		}, "", "", hookFn, false)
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
		}, "", "", nil, false)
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
	for runID, entry := range e.deployCancels {
		if entry != nil && entry.cancel != nil {
			entry.cancel()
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
			if le != nil && isInFlightLayerState(le.Status) {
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

	for _, snap := range abortedSnaps {
		if e.bus != nil {
			e.emitPipelineEvent(snap.WorkspaceID, "", "pipeline", StateAborted, fmt.Sprintf("Pipeline %s durch Shutdown abgebrochen.", snap.ID), snap)
		}
		e.notifyRunLifecycle(snap)
	}
	return len(abortedSnaps)
}
