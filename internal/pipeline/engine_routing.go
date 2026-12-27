package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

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
	fromLayer string,
	hookFn HookRunner,
	autoRetry bool,
) {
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
				e.mu.Unlock()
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
				le.HookRuntimeSec = hookDurSec
				le.HookStatus = "FAILED"
				le.HookOutput = truncateText(fullErr, 8000)
				le.LastError = failMsg
				le.FinishedAt = time.Now().UTC()
				if !le.StartedAt.IsZero() {
					le.RuntimeSec = le.FinishedAt.Sub(le.StartedAt).Seconds()
				}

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

				le.LayerOnly = false
				rt.run.Status = RunFailed
				rt.run.FinishedAt = time.Now().UTC()
				e.transitionLocked(rt, layerCfg.ID, StateFailedHook, failMsg)
				refreshActiveLayersLocked(rt)
				refreshRunDerivedFieldsLocked(rt)
				snapFail := cloneRun(rt.run)
				e.mu.Unlock()

				e.emitPipelineEvent(wsID, layerCfg.ID, prov, StateFailedHook, failMsg, snapFail)
				e.notifyRunLifecycle(snapFail)
				return
			}

			e.mu.Lock()
			le.HookRuntimeSec = hookDurSec
			le.HookStatus = "PASSED"
			le.HookOutput = truncateText(hookOut, 2000)
			e.mu.Unlock()
		}
	}

	// Deterministic Zero-LLM Static Diff-Review Gate (skipped for read-only Hub/Orchestrator layers)
	e.mu.Lock()
	le.CurrentPhase = "diff_gate"
	e.mu.Unlock()

	isReadOnlyHub := isReadOnlyOrchestrator(layerCfg.Role, leAccess)
	reviewSafe := true
	var reviewFindings []reviewer.Finding
	if !isReadOnlyHub {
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
	if !isReadOnlyHub {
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
	if contractExcerpt == "" && !isReadOnlyHub {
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
	if isOrchestratorRole(layerCfg.Role) {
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
		if isOrchestratorRole(layerCfg.Role) {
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
		if _, exists := rt.layerConfigs[childID]; !exists {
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
		if cfg, ok := rt.layerConfigs[candID]; ok && containsStr(cfg.DependsOn, parentID) {
			add(candID)
			continue
		}
		if le := rt.run.Layers[candID]; le != nil && containsStr(le.DependsOn, parentID) {
			add(candID)
			continue
		}
		if containsStr(rt.expectedParents[candID], parentID) {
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
