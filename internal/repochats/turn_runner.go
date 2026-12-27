package repochats

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func (m *Manager) executeTurn(launch pendingLaunch) {
	defer m.wg.Done()
	defer launch.cancel()

	startedAt := time.Now().UTC()
	runKey := makeRunKey(launch.wsID, launch.layerID)

	prov, ok := m.registry.Get(launch.providerID)
	if !ok || prov == nil {
		m.finishTurn(launch, runKey, startedAt, 0, 0, "", fmt.Sprintf("unbekannter Provider: %s", launch.providerID))
		return
	}

	runReq := providers.RunRequest{
		WorkspaceID:   launch.wsID,
		WorkspacePath: launch.repoPath,
		Prompt:        launch.prompt,
		AgentName:     "chat:" + launch.layerID,
		Mode:          "chat",
		Model:         launch.model,
		Effort:        launch.effort,
		ReadOnly:      launch.readOnly,
		SessionID:     launch.resumeSessionID,
	}
	if strings.EqualFold(launch.providerID, "antigravity") {
		runReq.ExtraArgs = []string{"--output-format", "stream-json"}
	}

	var (
		stderrBuf        strings.Builder
		streamErrMsg     string
		capturedModel    = launch.model
		aggregateUsage   *providers.UsageHint
		sumUsage         providers.UsageHint
		hasSumUsage      bool
		streamedAnyText  bool
		deltaCount       int
		lastDeltaPublish time.Time
	)

	handleLine := func(line providers.ParsedLine) {
		if launch.ctx.Err() != nil {
			return
		}

		// Capture model hint if reported in stream metadata.
		if line.Data != nil {
			if mStr := stringFromAny(line.Data["model"]); mStr != "" {
				capturedModel = mStr
			}
		}

		// Capture native provider session / conversation / thread ID.
		if sid := extractSessionID(line); sid != "" {
			m.mu.Lock()
			if m.runSeq[runKey] == launch.gen {
				if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil && sess.ProviderSessionID != sid {
					sess.ProviderSessionID = sid
					sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, sid, sess.Model, sess.Effort)
					sess.UpdatedAt = time.Now().UTC()
				}
			}
			m.mu.Unlock()
		}

		// Extract structured clarifying questions from native tool call data (e.g. AskUserQuestion / ask_question).
		if toolQs := ExtractQuestionsFromToolData(line.Data); len(toolQs) > 0 {
			m.mu.Lock()
			var qSnap Session
			var mergedQs []ChatQuestion
			qChanged := false
			if m.runSeq[runKey] == launch.gen {
				if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil {
					if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
						merged, changed := mergeQuestions(sess.Messages[idx].Questions, toolQs)
						if changed {
							sess.Messages[idx].Questions = merged
							sess.PendingQuestions = collectUnansweredQuestions(merged)
							sess.UpdatedAt = time.Now().UTC()
							mergedQs = cloneQuestions(merged)
							qSnap = cloneSession(sess)
							qChanged = true
						}
					}
				}
			}
			m.mu.Unlock()

			if qChanged {
				m.publish(bus.Event{
					WorkspaceID: launch.wsID,
					Provider:    launch.providerID,
					AgentName:   "chat:" + launch.layerID,
					Type:        bus.EventChat,
					Message:     fmt.Sprintf("%d Rückfrage(n) erkannt", len(mergedQs)),
					Data: map[string]any{
						"repoChat":  true,
						"layerId":   launch.layerID,
						"sessionId": launch.sessionID,
						"messageId": launch.assistantMsgID,
						"kind":      "questions",
						"questions": mergedQs,
						"session":   qSnap,
					},
				})
			}
		}

		// Track token & cost usage (reconciling per-turn/per-step deltas against aggregate totals).
		if line.Usage != nil {
			u := *line.Usage
			if u.Model != "" {
				capturedModel = u.Model
			}
			if u.IsAggregate {
				aggregateUsage = &u
			} else {
				hasSumUsage = true
				sumUsage.InputTokens += u.InputTokens
				sumUsage.OutputTokens += u.OutputTokens
				sumUsage.CacheReadTokens += u.CacheReadTokens
				sumUsage.CacheWriteTokens += u.CacheWriteTokens
				sumUsage.CostUSD += u.CostUSD
				if sumUsage.Model == "" {
					sumUsage.Model = u.Model
				}
				if sumUsage.Source == "" {
					sumUsage.Source = u.Source
				}
			}
		} else if parsedRec, ok := telemetry.ParseUsageLine(launch.wsID, launch.providerID, line.Raw); ok && parsedRec != nil {
			u := providers.UsageHint{
				InputTokens:      parsedRec.InputTokens,
				OutputTokens:     parsedRec.OutputTokens,
				CacheReadTokens:  parsedRec.CacheReadTokens,
				CacheWriteTokens: parsedRec.CacheWriteTokens,
				CostUSD:          parsedRec.CostUSD,
				Model:            parsedRec.Model,
				Source:           parsedRec.Source,
			}
			hasSumUsage = true
			sumUsage.InputTokens += u.InputTokens
			sumUsage.OutputTokens += u.OutputTokens
			sumUsage.CacheReadTokens += u.CacheReadTokens
			sumUsage.CacheWriteTokens += u.CacheWriteTokens
			sumUsage.CostUSD += u.CostUSD
			if sumUsage.Model == "" {
				sumUsage.Model = u.Model
			}
			if sumUsage.Source == "" {
				sumUsage.Source = u.Source
			}
		}

		switch line.EventType {
		case bus.EventStderr:
			if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
				if stderrBuf.Len() > 0 {
					stderrBuf.WriteByte('\n')
				}
				stderrBuf.WriteString(trimmed)
			}
			// Antigravity stream-json ERROR result frames emit EventStderr with resultEvent=true.
			if line.Data != nil && boolFromAny(line.Data["resultEvent"]) {
				if errText := stringFromAny(line.Data["error"]); errText != "" {
					streamErrMsg = errText
				} else if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
					streamErrMsg = trimmed
				}
			}

		case bus.EventError:
			if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
				streamErrMsg = trimmed
			}

		case bus.EventToolCall:
			tc := buildToolCallFromLine(line)
			m.mu.Lock()
			if m.runSeq[runKey] != launch.gen {
				m.mu.Unlock()
				return
			}
			sess := m.sessions[launch.wsID][launch.layerID]
			if sess == nil {
				m.mu.Unlock()
				return
			}
			if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
				tcs := sess.Messages[idx].ToolCalls
				if n := len(tcs); n > 0 && tcs[n-1].Name == tc.Name && tcs[n-1].Detail == tc.Detail && tc.Status != "" && tcs[n-1].Status != tc.Status {
					tcs[n-1].Status = tc.Status
					tcs[n-1].Timestamp = tc.Timestamp
					sess.Messages[idx].ToolCalls = tcs
				} else {
					sess.Messages[idx].ToolCalls = append(tcs, tc)
				}
			}
			sess.UpdatedAt = time.Now().UTC()
			snap := cloneSession(sess)
			m.mu.Unlock()

			m.publish(bus.Event{
				WorkspaceID: launch.wsID,
				Provider:    launch.providerID,
				AgentName:   "chat:" + launch.layerID,
				Type:        bus.EventChat,
				Message:     "Tool: " + tc.Name,
				Data: map[string]any{
					"repoChat":  true,
					"layerId":   launch.layerID,
					"sessionId": launch.sessionID,
					"messageId": launch.assistantMsgID,
					"kind":      "tool",
					"toolCall":  tc,
					"session":   snap,
				},
			})

		case bus.EventStdout, bus.EventChat, bus.EventHandoff:
			isResultEvent := line.EventType == bus.EventHandoff ||
				(line.Data != nil && (boolFromAny(line.Data["resultEvent"]) || strings.EqualFold(stringFromAny(line.Data["type"]), "result")))
			isDelta := line.Data != nil && boolFromAny(line.Data["delta"])

			chunk := line.Message
			if isResultEvent {
				if chunk == "" && line.Data != nil {
					chunk = stringFromAny(line.Data["finalResponse"])
				}
				if isSyntheticResultSummary(line, chunk) {
					return
				}
			} else if isIgnoredStatusEnvelope(line, chunk) {
				return
			}

			if chunk == "" {
				return
			}

			m.mu.Lock()
			if m.runSeq[runKey] != launch.gen {
				m.mu.Unlock()
				return
			}
			sess := m.sessions[launch.wsID][launch.layerID]
			if sess == nil {
				m.mu.Unlock()
				return
			}
			idx := findMessageIndex(sess.Messages, launch.assistantMsgID)
			if idx < 0 {
				m.mu.Unlock()
				return
			}
			existing := sess.Messages[idx].Content
			if isResultEvent && strings.TrimSpace(existing) != "" {
				// Avoid duplicating final text when deltas already streamed.
				m.mu.Unlock()
				return
			}
			if isDelta {
				sess.Messages[idx].Content = existing + chunk
			} else if existing == "" {
				sess.Messages[idx].Content = chunk
			} else if strings.HasSuffix(existing, "\n") {
				sess.Messages[idx].Content = existing + chunk
			} else {
				sess.Messages[idx].Content = existing + "\n" + chunk
			}
			streamedAnyText = true
			currentContent := sess.Messages[idx].Content
			currentProvSessID := sess.ProviderSessionID
			currentResumeCmd := sess.ResumeCommand
			sess.UpdatedAt = time.Now().UTC()
			m.mu.Unlock()

			deltaCount++
			now := time.Now()
			shouldPublish := deltaCount <= deltaThrottleAfter || now.Sub(lastDeltaPublish) >= deltaThrottleInterval
			if shouldPublish {
				lastDeltaPublish = now
				m.publish(bus.Event{
					WorkspaceID: launch.wsID,
					Provider:    launch.providerID,
					AgentName:   "chat:" + launch.layerID,
					Type:        bus.EventChat,
					Message:     chunk,
					Data: map[string]any{
						"repoChat":          true,
						"layerId":           launch.layerID,
						"sessionId":         launch.sessionID,
						"messageId":         launch.assistantMsgID,
						"kind":              "delta",
						"delta":             chunk,
						"content":           currentContent,
						"providerSessionId": currentProvSessID,
						"resumeCommand":     currentResumeCmd,
					},
				})
			}
		}
	}

	runErr := prov.Run(launch.ctx, runReq, handleLine)

	// Automatic compatibility fallback for older Antigravity CLI binaries that do not
	// yet support `--output-format stream-json`.
	if runErr != nil &&
		strings.EqualFold(launch.providerID, "antigravity") &&
		len(runReq.ExtraArgs) > 0 &&
		launch.ctx.Err() == nil &&
		!streamedAnyText &&
		isUnknownFlagError(runErr, stderrBuf.String()) {
		stderrBuf.Reset()
		streamErrMsg = ""
		aggregateUsage = nil
		sumUsage = providers.UsageHint{}
		hasSumUsage = false
		deltaCount = 0
		lastDeltaPublish = time.Time{}

		retryReq := runReq
		retryReq.ExtraArgs = nil
		runErr = prov.Run(launch.ctx, retryReq, handleLine)
	}

	// Reconcile final usage & record with telemetry tracker if configured.
	var finalHint *providers.UsageHint
	if aggregateUsage != nil {
		u := *aggregateUsage
		if u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadTokens == 0 && u.CacheWriteTokens == 0 && hasSumUsage {
			u.InputTokens = sumUsage.InputTokens
			u.OutputTokens = sumUsage.OutputTokens
			u.CacheReadTokens = sumUsage.CacheReadTokens
			u.CacheWriteTokens = sumUsage.CacheWriteTokens
		}
		if u.Model == "" {
			u.Model = capturedModel
		}
		finalHint = &u
	} else if hasSumUsage {
		u := sumUsage
		if u.Model == "" {
			u.Model = capturedModel
		}
		finalHint = &u
	}

	var turnTokens int64
	var turnCost float64
	usageMeta := telemetry.UsageMeta{
		Model:       capturedModel,
		Purpose:     "chat",
		AgentName:   "chat:" + launch.layerID,
		LayerID:     launch.layerID,
		TaskSummary: launch.rawMessage,
		JobID:       launch.assistantMsgID,
	}

	if finalHint != nil {
		if m.tracker != nil {
			rec := m.tracker.RecordFromHintWithMeta(launch.wsID, launch.providerID, finalHint, usageMeta)
			turnTokens = rec.TotalTokens
			turnCost = rec.CostUSD
		} else {
			turnTokens = finalHint.InputTokens + finalHint.OutputTokens + finalHint.CacheReadTokens + finalHint.CacheWriteTokens
			turnCost = finalHint.CostUSD
			if turnCost == 0 && turnTokens > 0 {
				turnCost = telemetry.EstimateCostUSDForModel(
					launch.providerID,
					firstNonEmpty(finalHint.Model, capturedModel),
					finalHint.InputTokens,
					finalHint.OutputTokens,
					finalHint.CacheReadTokens,
					finalHint.CacheWriteTokens,
				)
			}
		}
	} else if m.tracker != nil && streamedAnyText {
		m.mu.Lock()
		var outText string
		if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil {
			if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
				outText = sess.Messages[idx].Content
			}
		}
		m.mu.Unlock()
		if outText != "" {
			fb := telemetry.EstimateFallbackWithMeta(launch.wsID, launch.providerID, launch.prompt, outText, usageMeta)
			rec := m.tracker.Record(fb)
			turnTokens = rec.TotalTokens
			turnCost = rec.CostUSD
		}
	}

	errText := ""
	if runErr != nil {
		errText = formatRunError(runErr, streamErrMsg, stderrBuf.String())
	} else if streamErrMsg != "" && !streamedAnyText {
		errText = streamErrMsg
	}

	m.finishTurn(launch, runKey, startedAt, turnTokens, turnCost, capturedModel, errText)
}

func (m *Manager) finishTurn(
	launch pendingLaunch,
	runKey string,
	startedAt time.Time,
	turnTokens int64,
	turnCost float64,
	capturedModel string,
	errText string,
) {
	finishedAt := time.Now().UTC()
	durationSec := math.Round(finishedAt.Sub(startedAt).Seconds()*100) / 100

	m.mu.Lock()
	if m.runSeq[runKey] != launch.gen {
		// Session was already stopped or reset by the user; do not overwrite state.
		m.mu.Unlock()
		return
	}
	delete(m.cancels, runKey)

	sess := m.sessions[launch.wsID][launch.layerID]
	if sess == nil {
		m.mu.Unlock()
		return
	}

	var finalContent string
	if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
		sess.Messages[idx].DurationSec = durationSec
		sess.Messages[idx].Tokens = turnTokens
		sess.Messages[idx].CostUSD = roundUSD(turnCost)
		if sess.Messages[idx].Model == "" && capturedModel != "" {
			sess.Messages[idx].Model = capturedModel
		}
		if errText != "" {
			sess.Messages[idx].Error = errText
		} else {
			if len(sess.Messages[idx].Questions) == 0 && strings.TrimSpace(sess.Messages[idx].Content) != "" {
				if mdQs := ExtractQuestionsFromMarkdown(sess.Messages[idx].Content); len(mdQs) > 0 {
					sess.Messages[idx].Questions = mdQs
				}
			}
			sess.PendingQuestions = collectUnansweredQuestions(sess.Messages[idx].Questions)
		}
		finalContent = sess.Messages[idx].Content
	}

	sess.TotalTokens += turnTokens
	sess.TotalCostUSD = roundUSD(sess.TotalCostUSD + turnCost)
	sess.ActiveMessageID = ""
	sess.UpdatedAt = finishedAt
	sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, sess.ProviderSessionID, sess.Model, sess.Effort)

	kind := "done"
	evMessage := finalContent
	if errText != "" {
		sess.Status = StatusError
		sess.LastError = errText
		kind = "error"
		evMessage = errText
	} else {
		sess.Status = StatusIdle
		sess.LastError = ""
	}

	_ = m.saveWorkspaceLocked(launch.wsID)
	snap := cloneSession(sess)
	m.mu.Unlock()

	data := map[string]any{
		"repoChat":          true,
		"layerId":           launch.layerID,
		"sessionId":         launch.sessionID,
		"messageId":         launch.assistantMsgID,
		"kind":              kind,
		"providerSessionId": snap.ProviderSessionID,
		"resumeCommand":     snap.ResumeCommand,
		"session":           snap,
	}
	if len(snap.PendingQuestions) > 0 {
		data["questions"] = snap.PendingQuestions
	}
	if errText != "" {
		data["error"] = errText
	}

	m.publish(bus.Event{
		WorkspaceID: launch.wsID,
		Provider:    launch.providerID,
		AgentName:   "chat:" + launch.layerID,
		Type:        bus.EventChat,
		Message:     evMessage,
		Data:        data,
	})
}
