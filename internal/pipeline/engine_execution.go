package pipeline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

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
						if cfg, ok := rt.layerConfigs[id]; ok && isOrchestratorRole(cfg.Role) {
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
		e.bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			SpanID:      "span-synthesis-" + runID,
			Subagent:    "master",
			Type:        bus.EventHandoff,
			Message:     synthesis.Summary,
			Data:        map[string]any{"pipelineRun": finalSnap, "synthesis": synthesis},
		})
	}
	e.notifyRunLifecycle(finalSnap)

	if !changesRequested && finalSnap.Status == RunDone {
		needLayerPRs, needLayerDeploy := e.hasAutoDeployLayers(wsID, runID)
		shouldPR := finalSnap.AutoCreatePRs || needLayerPRs
		shouldMerge := finalSnap.AutoMergeToDevelop && finalSnap.UseWorktrees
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
	if accessMode == "" && isOrchestratorRole(layerCfg.Role) {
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
			usingWorktree = true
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
		readOnlyBefore = snapshotPipelineDirtyFiles(execDir)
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
		personaBlock = config.RenderSubagentPromptBlock(execDir, *subagentSpec, 3500)
		allowedTools = append([]string(nil), subagentSpec.AllowedMCPTools...)
	}

	e.mu.RLock()
	priorAnswers := append([]HumanAnswerRecord(nil), rt.run.HumanAnswers...)
	retryCount := le.RetryCount
	visitCnt := rt.visitCount[layerID]
	isHubOrchestrator := isOrchestratorRole(layerCfg.Role) && len(rt.workspace.Layers) > 1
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
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit während Ausführung erreicht ($%.2f / $%.2f)", costAtLimit, maxCostUSD))
		return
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

	// Self-healing Read-Only protection: ignore ephemeral/build/harness artifacts and
	// automatically revert any unexpected source writes instead of aborting the pipeline.
	if isReadOnly && readOnlyBefore != nil {
		after := snapshotPipelineDirtyFiles(execDir)
		if violations := diffPipelineDirtySnapshots(readOnlyBefore, after); len(violations) > 0 {
			reverted := revertReadOnlyViolations(execDir, violations, readOnlyBefore, after)
			if len(reverted) > 0 {
				e.mu.Lock()
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: time.Now().UTC(),
					LayerID:   layerID,
					State:     StateRunning,
					Message:   fmt.Sprintf("Read-Only-Schutz: %d unerwartete Dateiänderung(en) auf Ebene %s automatisch zurückgesetzt (%s)", len(reverted), layerCfg.Name, strings.Join(reverted, ", ")),
				})
				e.mu.Unlock()
			}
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
		e.handleDone(rt, layerCfg, execDir, baseRef, outcome, outputBuf.String(), inputCtx.FromLayer, hookFn, autoRetry)
	}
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
	configureHookProcessGroup(cmd)
	cmd.Cancel = func() error {
		return killHookProcessGroup(cmd)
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
