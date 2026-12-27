package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type layerSessionResult struct {
	output       string
	errOut       string
	err          error
	timedOut     bool
	costLimitHit bool
	costAtLimit  float64
}

func (e *Engine) runLayer(rt *runRuntime, layerID string) {
	defer e.onWorkerExit(rt, layerID)
	defer func() {
		if rec := recover(); rec != nil {
			e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Interner Fehler auf Ebene %s abgefangen (Auto-Recovery): %v", layerID, rec))
		}
	}()

	setup, ok := e.prepareLayerRun(rt, layerID)
	if !ok {
		return
	}

	// 1. Budget guardian & per-run cost cap check
	if allowed, budgetSt := e.guardian.AllowRun(setup.providerID); !allowed {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, budgetSt.Reason)
		return
	}
	if setup.maxCostUSD > 0 && setup.currentRunCost >= setup.maxCostUSD {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit erreicht ($%.2f / $%.2f)", setup.currentRunCost, setup.maxCostUSD))
		return
	}

	// 2. Prepare isolated git worktree OR auto-branch guard (protects main & user's editor)
	execDir, usingWorktree := e.prepareLayerWorktree(setup.runCtx, rt, setup)

	// Per-directory execution lock: different repos or distinct worktrees run 100% in parallel!
	unlockExec := e.acquireRepoLock("exec:" + execDir)
	defer unlockExec()

	baseRef, readOnlyBefore := e.prepareLayerBranchAndBaseline(setup.runCtx, rt, execDir, usingWorktree, setup)

	// 4. Resolve provider & assemble ephemeral context
	e.mu.Lock()
	setup.le.CurrentPhase = "context"
	e.mu.Unlock()

	prov, ok := e.registry.Get(setup.providerID)
	if !ok {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Provider %q nicht registriert", setup.providerID))
		return
	}

	prompt, allowedTools := e.buildLayerPrompt(rt, execDir, setup)
	res := e.runLayerSession(rt, prov, execDir, prompt, allowedTools, setup)

	if res.costLimitHit {
		e.failLayer(rt, layerID, StateBlocked, RunBlocked, fmt.Sprintf("Per-Run Kostenlimit während Ausführung erreicht ($%.2f / $%.2f)", res.costAtLimit, setup.maxCostUSD))
		return
	}

	if res.timedOut || errors.Is(res.err, context.DeadlineExceeded) {
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Ebene %s ist inaktiv/stuck (Timeout nach %ds ohne Output oder Datei-Aktivität)", setup.layerCfg.Name, setup.timeoutSec))
		return
	}

	if errors.Is(res.err, context.Canceled) || setup.runCtx.Err() != nil {
		e.mu.Lock()
		if rt.run.Status != RunAborted {
			rt.run.Status = RunAborted
			rt.run.FinishedAt = time.Now().UTC()
		}
		setup.le.FinishedAt = time.Now().UTC()
		setup.le.RuntimeSec = setup.le.FinishedAt.Sub(setup.le.StartedAt).Seconds()
		e.transitionLocked(rt, layerID, StateAborted, "Session abgebrochen")
		refreshActiveLayersLocked(rt)
		snap := cloneRun(rt.run)
		e.mu.Unlock()
		e.emitPipelineEvent(setup.wsID, layerID, setup.providerID, StateAborted, "Session abgebrochen", snap)
		e.notifyRunLifecycle(snap)
		return
	}

	if res.err != nil {
		errContextOut := res.errOut
		if strings.TrimSpace(errContextOut) == "" {
			errContextOut = res.output
		}
		if isTransientProviderError(res.err, errContextOut) && setup.runCtx.Err() == nil {
			e.mu.Lock()
			canHeal := setup.le.RetryCount < 2
			attempt := setup.le.RetryCount + 1
			e.mu.Unlock()
			if canHeal {
				backoff := 5 * time.Second
				if attempt >= 2 {
					backoff = 12 * time.Second
				}
				healMsg := fmt.Sprintf("Auto-Heal: vorübergehender Provider-Fehler (%v) — starte Versuch %d/2 nach %v neu", res.err, attempt, backoff)
				e.mu.Lock()
				e.transitionLocked(rt, layerID, StateQueued, healMsg)
				snapHeal := cloneRun(rt.run)
				e.mu.Unlock()
				e.emitPipelineEvent(setup.wsID, layerID, setup.providerID, StateQueued, healMsg, snapHeal)

				select {
				case <-setup.runCtx.Done():
					e.failLayer(rt, layerID, StateAborted, RunAborted, "Session während Auto-Heal abgebrochen")
					return
				case <-time.After(backoff):
				}

				e.mu.Lock()
				if rt.ctx.Err() != nil || rt.run.Status == RunAborted {
					e.mu.Unlock()
					return
				}
				setup.le.RetryCount++
				rt.activeCount++
				prevCtx := rt.pendingContext[layerID]
				prevCtx.PriorErrorReason = fmt.Sprintf("Vorübergehender Provider-Fehler: %v", res.err)
				rt.pendingContext[layerID] = prevCtx
				e.mu.Unlock()

				go e.runLayer(rt, layerID)
				return
			}
		}
		e.failLayer(rt, layerID, StateFailed, RunFailed, fmt.Sprintf("Agent-Session fehlgeschlagen: %v", res.err))
		return
	}

	// Self-healing Read-Only protection: ignore ephemeral/build/harness artifacts and
	// automatically revert any unexpected source writes instead of aborting the pipeline.
	if setup.isReadOnly && readOnlyBefore != nil {
		after := snapshotPipelineDirtyFiles(execDir)
		if violations := diffPipelineDirtySnapshots(readOnlyBefore, after); len(violations) > 0 {
			reverted := revertReadOnlyViolations(execDir, violations, readOnlyBefore, after)
			if len(reverted) > 0 {
				e.mu.Lock()
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: time.Now().UTC(),
					LayerID:   layerID,
					State:     StateRunning,
					Message:   fmt.Sprintf("Read-Only-Schutz: %d unerwartete Dateiänderung(en) auf Ebene %s automatisch zurückgesetzt (%s)", len(reverted), setup.layerCfg.Name, strings.Join(reverted, ", ")),
				})
				e.mu.Unlock()
			}
		}
	}

	// 5. Parse structured outcome (state/done_<layer>.md or stdout)
	outcome := ParseOutcome(execDir, layerID, res.output)
	if !outcome.ExplicitMarker {
		e.mu.Lock()
		setup.le.MissingOutcomeMarker = true
		e.mu.Unlock()
		if setup.strictOutcome {
			e.failLayer(rt, layerID, StateNeedsReview, RunBlocked, fmt.Sprintf("Striktes Outcome-Protokoll: Ebene %s lieferte keinen expliziten STATUS-Block.", setup.layerCfg.Name))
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
		setup.le.FinishedAt = time.Now().UTC()
		setup.le.RuntimeSec = setup.le.FinishedAt.Sub(setup.le.StartedAt).Seconds()
		setup.le.LastError = reason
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
			WorkspaceID: setup.wsID,
			Provider:    setup.providerID,
			AgentName:   "master",
			RunID:       setup.runID,
			SpanID:      setup.spanID,
			Subagent:    "master",
			Type:        bus.EventChat,
			Message:     fmt.Sprintf("[Pipeline %s · %s BLOCKED] %s", setup.runID, setup.layerCfg.Name, reason),
			Data:        map[string]any{"pipelineRun": snap, "layerId": layerID, "state": StateBlocked},
		})
		e.notifyRunLifecycle(snap)
		return

	case OutcomeNeedsUpstream:
		e.handleNeedsUpstream(rt, setup.layerCfg, execDir, outcome)
		return

	default: // OutcomeDone
		e.handleDone(rt, setup.layerCfg, execDir, baseRef, outcome, res.output, setup.inputCtx.FromLayer, setup.hookFn, setup.autoRetry)
	}
}

func (e *Engine) runLayerSession(rt *runRuntime, prov providers.AgentProvider, execDir, prompt string, allowedTools []string, s layerRunSetup) layerSessionResult {
	var outputBuf strings.Builder
	var errorOutBuf strings.Builder
	recordedExactUsage := false
	var livePartialIn, livePartialOut, livePartialCache, livePartialTotal int64
	var livePartialCost float64
	usageMeta := telemetry.UsageMeta{
		Model:       s.resolvedModel,
		Purpose:     "pipeline",
		AgentName:   "pipeline:" + s.layerID,
		LayerID:     s.layerID,
		TaskSummary: s.ticket,
		JobID:       s.runID,
	}

	var layerWatchdog *providers.IdleWatchdog
	layerCtx := s.runCtx
	if s.timeoutSec > 0 {
		layerWatchdog = providers.NewIdleWatchdog(s.runCtx, time.Duration(s.timeoutSec)*time.Second, execDir)
		layerCtx = layerWatchdog.Context()
		defer layerWatchdog.Stop()
	}
	layerRunCtx, layerRunCancel := context.WithCancel(layerCtx)
	defer layerRunCancel()

	var costLimitHit bool
	var costAtLimit float64
	layerMaxTokens := s.layerCfg.MaxTokens
	tokenBudgetWarned := false

	e.mu.Lock()
	s.le.CurrentPhase = "agent"
	s.le.LastActivityAt = time.Now().UTC()
	s.le.LastActivityMsg = "Session gestartet"
	subagentName := s.le.AgentProfile
	e.mu.Unlock()

	stopLiveMonitor := e.startLayerLiveMonitor(layerRunCtx, rt, s.layerID, s.providerID, s.spanID, execDir, layerWatchdog)
	defer stopLiveMonitor()

	err := prov.Run(layerRunCtx, providers.RunRequest{
		WorkspaceID:   s.wsID,
		WorkspacePath: execDir,
		Prompt:        prompt,
		AgentName:     "pipeline:" + s.layerID,
		Mode:          "pipeline",
		Model:         s.resolvedModel,
		Effort:        s.resolvedEffort,
		ReadOnly:      s.isReadOnly,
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
			rec := e.tracker.RecordFromHintWithMeta(s.wsID, s.providerID, line.Usage, usageMeta)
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
			if parsedRec, ok := telemetry.ParseUsageLine(s.wsID, s.providerID, line.Raw); ok {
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
				subtractLayerUsageLocked(rt, s.le, livePartialIn, livePartialOut, livePartialCache, livePartialTotal, livePartialCost)
				livePartialIn, livePartialOut, livePartialCache, livePartialTotal = 0, 0, 0, 0
				livePartialCost = 0
			}
			accumulateLayerUsageLocked(rt, s.le, *usageRec)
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
			liveLayerCost = s.le.CostUSD
			liveLayerTokens = s.le.TotalTokens
			liveRunTokens = rt.run.TotalTokens
			if s.maxCostUSD > 0 && rt.runCostUSD >= s.maxCostUSD && !costLimitHit {
				costLimitHit = true
				costAtLimit = rt.runCostUSD
				triggerCostCancel = true
			}
			if layerMaxTokens > 0 && s.le.TotalTokens > layerMaxTokens && !tokenBudgetWarned {
				tokenBudgetWarned = true
				emitTokenWarn = true
				usedTokensAtWarn = s.le.TotalTokens
				rt.run.History = append(rt.run.History, TransitionRecord{
					Timestamp: nowLine,
					LayerID:   s.layerID,
					State:     StateRunning,
					Message:   fmt.Sprintf("Token-Budget überschritten (%d / %d Tokens)", usedTokensAtWarn, layerMaxTokens),
				})
			}
		}
		s.le.LastActivityAt = nowLine
		if activityLabel != "" {
			s.le.LastActivityMsg = activityLabel
		}
		s.le.EventCount++
		if line.ToolName != "" || line.EventType == bus.EventToolCall {
			s.le.ToolCallCount++
		}
		appendLayerOutputTailLocked(rt, s.layerID, line.Message)
		e.mu.Unlock()

		if emitTokenWarn {
			e.bus.Publish(bus.Event{
				WorkspaceID: s.wsID,
				Provider:    s.providerID,
				AgentName:   "pipeline:" + s.layerID,
				RunID:       s.runID,
				SpanID:      s.spanID,
				Subagent:    subagentName,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Token-Budget-Warnung auf Ebene %s: %d / %d Tokens überschritten", s.layerCfg.Name, usedTokensAtWarn, layerMaxTokens),
				Data: map[string]any{
					"pipelineRunId": s.runID,
					"layerId":       s.layerID,
					"warning":       "token_budget_exceeded",
					"usedTokens":    usedTokensAtWarn,
					"maxTokens":     layerMaxTokens,
				},
			})
		}

		if triggerCostCancel {
			layerRunCancel()
		}

		evData := map[string]any{"pipelineRunId": s.runID, "layerId": s.layerID}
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
			WorkspaceID: s.wsID,
			Provider:    s.providerID,
			AgentName:   "pipeline:" + s.layerID,
			RunID:       s.runID,
			SpanID:      s.spanID,
			Subagent:    subagentName,
			Type:        line.EventType,
			Message:     line.Message,
			Data:        evData,
		})
	})
	stopLiveMonitor()

	if !recordedExactUsage && (len(prompt) > 0 || outputBuf.Len() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(s.wsID, s.providerID, prompt, outputBuf.String(), usageMeta)
		rec := e.tracker.Record(fallback)
		var emitTokenWarn bool
		var usedTokensAtWarn int64
		e.mu.Lock()
		accumulateLayerUsageLocked(rt, s.le, rec)
		if s.maxCostUSD > 0 && rt.runCostUSD >= s.maxCostUSD && !costLimitHit {
			costLimitHit = true
			costAtLimit = rt.runCostUSD
		}
		if layerMaxTokens > 0 && s.le.TotalTokens > layerMaxTokens && !tokenBudgetWarned {
			tokenBudgetWarned = true
			emitTokenWarn = true
			usedTokensAtWarn = s.le.TotalTokens
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   s.layerID,
				State:     StateRunning,
				Message:   fmt.Sprintf("Token-Budget überschritten (%d / %d Tokens)", usedTokensAtWarn, layerMaxTokens),
			})
		}
		e.mu.Unlock()
		if emitTokenWarn {
			e.bus.Publish(bus.Event{
				WorkspaceID: s.wsID,
				Provider:    s.providerID,
				AgentName:   "pipeline:" + s.layerID,
				RunID:       s.runID,
				SpanID:      s.spanID,
				Subagent:    subagentName,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Token-Budget-Warnung auf Ebene %s: %d / %d Tokens überschritten", s.layerCfg.Name, usedTokensAtWarn, layerMaxTokens),
				Data: map[string]any{
					"pipelineRunId": s.runID,
					"layerId":       s.layerID,
					"warning":       "token_budget_exceeded",
					"usedTokens":    usedTokensAtWarn,
					"maxTokens":     layerMaxTokens,
				},
			})
		}
	}

	return layerSessionResult{
		output:       outputBuf.String(),
		errOut:       errorOutBuf.String(),
		err:          err,
		timedOut:     layerWatchdog.TimedOut(),
		costLimitHit: costLimitHit,
		costAtLimit:  costAtLimit,
	}
}
