package pipeline

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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
