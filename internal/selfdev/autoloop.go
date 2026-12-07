package selfdev

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	defaultAutoLoopMaxIter = 3
	minAutoLoopMaxIter     = 1
	maxAutoLoopMaxIter     = 5
	maxFixDiagChars        = 6000
	maxAgentOutputBytes    = 32 * 1024
	deltaThrottleAfter     = 6
	deltaThrottleInterval  = 120 * time.Millisecond
)

// prepareAutoLoop resolves the provider and admits the loop against the budget; the returned
// release ends that budget reservation and must be called once the loop has finished.
func (m *Manager) prepareAutoLoop(ws config.Workspace, opts AutoLoopOptions) (string, providers.AgentProvider, int, func(), error) {
	if strings.TrimSpace(opts.Task) == "" {
		return "", nil, 0, nil, errors.New("task is required for auto-loop")
	}
	if !IsZenitOpsRepo(ws.Path) {
		return "", nil, 0, nil, ErrNotZenitOpsRepo
	}
	if m == nil || m.registry == nil {
		return "", nil, 0, nil, errors.New("provider registry is not configured")
	}

	providerID := strings.TrimSpace(opts.Provider)
	if providerID == "" {
		providerID = strings.TrimSpace(ws.DefaultProvider)
	}
	if providerID == "" {
		providerID = "claude-code"
	}

	prov, ok := m.registry.Get(providerID)
	if !ok || prov == nil {
		return "", nil, 0, nil, fmt.Errorf("provider %q not found in registry", providerID)
	}

	allowed, st, release := m.guardian.AllowRun(providerID)
	if !allowed {
		reason := strings.TrimSpace(st.Reason)
		if reason == "" {
			reason = fmt.Sprintf("Budget-Limit für Provider %s erreicht", providerID)
		}
		return "", nil, 0, nil, errors.New(reason)
	}

	maxIter := opts.MaxIterations
	if maxIter <= 0 {
		maxIter = defaultAutoLoopMaxIter
	}
	if maxIter < minAutoLoopMaxIter {
		maxIter = minAutoLoopMaxIter
	}
	if maxIter > maxAutoLoopMaxIter {
		maxIter = maxAutoLoopMaxIter
	}

	return providerID, prov, maxIter, release, nil
}

func (m *Manager) runAutoLoop(
	ctx context.Context,
	ws config.Workspace,
	run *Run,
	providerID string,
	prov providers.AgentProvider,
	maxIter int,
	opts AutoLoopOptions,
) (finalStatus, summary, errMsg string) {
	var lastFailure string

	for iter := 1; iter <= maxIter; iter++ {
		if ctx.Err() != nil {
			return StatusCanceled, "Auto-Loop abgebrochen", ctx.Err().Error()
		}

		if iter > 1 && m.guardian != nil {
			if allowed, st := m.guardian.CheckMidRunBudget(providerID); !allowed {
				reason := strings.TrimSpace(st.Reason)
				if reason == "" {
					reason = fmt.Sprintf("Mid-Run Budget-Limit für Provider %s erreicht", providerID)
				}
				return StatusFailed, "Auto-Loop wegen Budget-Limit gestoppt", reason
			}
		}

		m.updateRun(run, func(r *Run) {
			r.Iteration = iter
		}, "iteration_started", fmt.Sprintf("Starte Auto-Loop Runde %d/%d", iter, maxIter))

		var prompt string
		var stepName string
		if iter == 1 {
			prompt = buildInitialAutoLoopPrompt(ws.Path, opts.Task)
			stepName = "KI-Implementierung (Runde 1)"
		} else {
			prompt = buildFixAutoLoopPrompt(iter, maxIter, lastFailure)
			stepName = fmt.Sprintf("Auto-Fix nach Verifikationsfehler (Runde %d)", iter)
		}

		agentStepID := fmt.Sprintf("agent-iter-%d", iter)
		agentStep, ok := m.executeStep(ctx, run, agentStepID, stepName, "agent", iter, fmt.Sprintf("%s (self-improver)", providerID), func() (int, string, bool, error) {
			return m.executeAgentIteration(ctx, ws, run, providerID, prov, opts, iter, prompt)
		})
		if ctx.Err() != nil {
			return StatusCanceled, "Auto-Loop während KI-Ausführung abgebrochen", ctx.Err().Error()
		}
		if !ok {
			diag := formatStepFailure(agentStep)
			return StatusFailed, fmt.Sprintf("KI-Agent in Runde %d fehlgeschlagen", iter), diag
		}

		useFast := opts.FastVerify && iter < maxIter
		passed, failDiag := m.runVerifyPipeline(ctx, run, ws.Path, VerifyOptions{
			Fast:        useFast,
			WithBrowser: opts.WithBrowser,
			BrowserURL:  opts.BrowserURL,
		}, iter)
		if ctx.Err() != nil {
			return StatusCanceled, "Auto-Loop während Verifikation abgebrochen", ctx.Err().Error()
		}
		if !passed {
			lastFailure = failDiag
			continue
		}

		// When intermediate rounds used fast verification without -race, run a final
		// full -race test pass to guarantee 100% CI parity before completing or promoting.
		if useFast {
			finalArgs := []string{"test", "-count=1", "-race", "./..."}
			finalCmd := "go test -count=1 -race ./..."
			finalName := "Go Tests Final (-race)"
			if !supportsRaceDetector() {
				finalArgs = []string{"test", "-count=1", "./..."}
				finalCmd = "go test -count=1 ./..."
				finalName = "Go Tests Final"
			}
			finalTestStep, finalOK := m.executeStep(ctx, run, fmt.Sprintf("go-test-final-iter-%d", iter), finalName, "verify", iter, finalCmd, func() (int, string, bool, error) {
				res, err := m.runCmd(ctx, cmdSpec{
					Dir:  ws.Path,
					Name: "go",
					Args: finalArgs,
				})
				return res.ExitCode, res.Output, false, err
			})
			if ctx.Err() != nil {
				return StatusCanceled, "Auto-Loop während finalem Test-Gate abgebrochen", ctx.Err().Error()
			}
			if !finalOK {
				lastFailure = formatStepFailure(finalTestStep)
				continue
			}
		}

		// All compiler, test, and optional browser QA gates passed!
		if opts.AutoPromote {
			promOK, promMsg := m.runPromotePipeline(ctx, run, ws.Path, PromoteOptions{
				Port:                 opts.Port,
				SkipVerify:           true,
				InProcessSelfRestart: true,
			})
			if ctx.Err() != nil {
				return StatusCanceled, "Auto-Loop während Promote abgebrochen", ctx.Err().Error()
			}
			if !promOK {
				return StatusFailed, fmt.Sprintf("Verifikation in Runde %d bestanden, aber Safe Self-Promote fehlgeschlagen", iter), promMsg
			}
			return StatusPassed, fmt.Sprintf("Auto-Loop in Runde %d bestanden & erfolgreich promoted (%s)", iter, promMsg), ""
		}

		return StatusReadyToPromote,
			fmt.Sprintf("Alle Compiler-, Test- & QA-Gates in Runde %d bestanden — bereit für Safe Self-Promote!", iter),
			""
	}

	return StatusFailed,
		fmt.Sprintf("Verifikation nach %d/%d Runden nicht bestanden: %s", maxIter, maxIter, firstLine(lastFailure)),
		lastFailure
}

func (m *Manager) executeAgentIteration(
	ctx context.Context,
	ws config.Workspace,
	run *Run,
	providerID string,
	prov providers.AgentProvider,
	opts AutoLoopOptions,
	iteration int,
	prompt string,
) (int, string, bool, error) {
	m.mu.RLock()
	currentSessionID := run.SessionID
	m.mu.RUnlock()

	runReq := providers.RunRequest{
		WorkspaceID:   ws.ID,
		WorkspacePath: ws.Path,
		Prompt:        prompt,
		AgentName:     "self-improver",
		Mode:          "pipeline",
		Model:         strings.TrimSpace(opts.Model),
		Effort:        strings.TrimSpace(opts.Effort),
		SessionID:     currentSessionID,
	}
	if strings.EqualFold(providerID, "antigravity") {
		runReq.ExtraArgs = []string{"--output-format", "stream-json"}
	}

	var (
		lineMu           sync.Mutex
		iterOutput       strings.Builder
		stderrBuf        strings.Builder
		streamErrMsg     string
		capturedModel    = strings.TrimSpace(opts.Model)
		aggregateUsage   *providers.UsageHint
		sumUsage         providers.UsageHint
		hasSumUsage      bool
		streamedAnyText  bool
		deltaCount       int
		lastDeltaPublish time.Time
	)

	handleLine := func(line providers.ParsedLine) {
		if ctx.Err() != nil {
			return
		}

		if sid := providers.ExtractSessionID(line); sid != "" {
			m.updateRun(run, func(r *Run) {
				if r.SessionID != sid {
					r.SessionID = sid
				}
			}, "", "")
		}

		lineMu.Lock()
		if line.Data != nil {
			if mStr := stringAny(line.Data["model"]); mStr != "" {
				capturedModel = mStr
			}
		}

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
		} else if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, providerID, line.Raw); ok && parsedRec != nil {
			hasSumUsage = true
			sumUsage.InputTokens += parsedRec.InputTokens
			sumUsage.OutputTokens += parsedRec.OutputTokens
			sumUsage.CacheReadTokens += parsedRec.CacheReadTokens
			sumUsage.CacheWriteTokens += parsedRec.CacheWriteTokens
			sumUsage.CostUSD += parsedRec.CostUSD
			if sumUsage.Model == "" {
				sumUsage.Model = parsedRec.Model
			}
			if sumUsage.Source == "" {
				sumUsage.Source = parsedRec.Source
			}
		}

		var publishKind string
		var publishMsg string
		var publishExtra map[string]any

		switch line.EventType {
		case bus.EventStderr:
			if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
				if stderrBuf.Len() > 0 {
					stderrBuf.WriteByte('\n')
				}
				stderrBuf.WriteString(trimmed)
			}
			if line.Data != nil && boolAny(line.Data["resultEvent"]) {
				if errText := stringAny(line.Data["error"]); errText != "" {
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
			toolName := strings.TrimSpace(line.ToolName)
			if toolName == "" {
				toolName = strings.TrimSpace(line.Message)
			}
			publishKind = "agent_tool"
			publishMsg = "Tool: " + toolName
			publishExtra = map[string]any{
				"iteration": iteration,
				"toolName":  toolName,
				"detail":    strings.TrimSpace(line.Message),
			}

		case bus.EventStdout, bus.EventChat, bus.EventHandoff:
			isResultEvent := line.EventType == bus.EventHandoff ||
				(line.Data != nil && (boolAny(line.Data["resultEvent"]) || strings.EqualFold(stringAny(line.Data["type"]), "result")))
			isDelta := line.Data != nil && boolAny(line.Data["delta"])

			chunk := line.Message
			if isResultEvent && chunk == "" && line.Data != nil {
				chunk = stringAny(line.Data["finalResponse"])
			}
			if chunk != "" && !(isResultEvent && streamedAnyText) {
				if isDelta {
					iterOutput.WriteString(chunk)
				} else {
					if iterOutput.Len() > 0 && !strings.HasSuffix(iterOutput.String(), "\n") {
						iterOutput.WriteByte('\n')
					}
					iterOutput.WriteString(chunk)
				}
				streamedAnyText = true

				deltaCount++
				now := time.Now()
				if deltaCount <= deltaThrottleAfter || now.Sub(lastDeltaPublish) >= deltaThrottleInterval {
					lastDeltaPublish = now
					publishKind = "agent_delta"
					publishMsg = chunk
					publishExtra = map[string]any{
						"iteration": iteration,
						"delta":     chunk,
					}
				}
			}
		}

		currentOut := truncateTailString(iterOutput.String(), maxAgentOutputBytes)
		lineMu.Unlock()

		if publishKind == "agent_delta" {
			var snap Run
			m.mu.Lock()
			run.AgentOutput = currentOut
			run.LogTail = truncateTailString(currentOut, maxLogTailBytes)
			snap = cloneRun(*run)
			m.mu.Unlock()
			m.publishSelfDevEvent(snap, publishKind, publishMsg, publishExtra)
		} else if publishKind == "agent_tool" {
			m.mu.RLock()
			snap := cloneRun(*run)
			m.mu.RUnlock()
			m.publishSelfDevEvent(snap, publishKind, publishMsg, publishExtra)
		}
	}

	runErr := prov.Run(ctx, runReq, handleLine)

	// Compatibility fallback for older Antigravity CLI binaries without --output-format stream-json.
	if runErr != nil &&
		strings.EqualFold(providerID, "antigravity") &&
		len(runReq.ExtraArgs) > 0 &&
		ctx.Err() == nil &&
		!streamedAnyText &&
		isUnknownFlagErr(runErr, stderrBuf.String()) {
		lineMu.Lock()
		stderrBuf.Reset()
		streamErrMsg = ""
		aggregateUsage = nil
		sumUsage = providers.UsageHint{}
		hasSumUsage = false
		deltaCount = 0
		lastDeltaPublish = time.Time{}
		lineMu.Unlock()

		retryReq := runReq
		retryReq.ExtraArgs = nil
		runErr = prov.Run(ctx, retryReq, handleLine)
	}

	lineMu.Lock()
	finalText := strings.TrimSpace(iterOutput.String())
	finalStderr := strings.TrimSpace(stderrBuf.String())
	finalStreamErr := strings.TrimSpace(streamErrMsg)
	finalAgg := aggregateUsage
	finalSum := sumUsage
	hadSum := hasSumUsage
	finalModel := capturedModel
	lineMu.Unlock()

	if finalText != "" {
		m.updateRun(run, func(r *Run) {
			r.AgentOutput = truncateTailString(finalText, maxAgentOutputBytes)
		}, "", "")
	}

	// Record token/cost usage via telemetry.Tracker if wired.
	if m.tracker != nil {
		usageMeta := telemetry.UsageMeta{
			Model:       finalModel,
			Purpose:     "self_dev",
			AgentName:   "self-improver",
			TaskSummary: opts.Task,
			JobID:       run.ID,
		}
		var hint *providers.UsageHint
		if finalAgg != nil {
			u := *finalAgg
			if u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadTokens == 0 && u.CacheWriteTokens == 0 && hadSum {
				u.InputTokens = finalSum.InputTokens
				u.OutputTokens = finalSum.OutputTokens
				u.CacheReadTokens = finalSum.CacheReadTokens
				u.CacheWriteTokens = finalSum.CacheWriteTokens
			}
			if u.Model == "" {
				u.Model = finalModel
			}
			hint = &u
		} else if hadSum {
			u := finalSum
			if u.Model == "" {
				u.Model = finalModel
			}
			hint = &u
		}
		if hint != nil {
			m.tracker.RecordFromHintWithMeta(ws.ID, providerID, hint, usageMeta)
		} else if finalText != "" {
			fb := telemetry.EstimateFallbackWithMeta(ws.ID, providerID, prompt, finalText, usageMeta)
			m.tracker.Record(fb)
		}
	}

	combinedOut := finalText
	if finalStderr != "" {
		if combinedOut != "" {
			combinedOut += "\n\n[stderr]\n" + finalStderr
		} else {
			combinedOut = finalStderr
		}
	}

	if runErr != nil {
		if finalStreamErr != "" && !strings.Contains(combinedOut, finalStreamErr) {
			if combinedOut != "" {
				combinedOut += "\n" + finalStreamErr
			} else {
				combinedOut = finalStreamErr
			}
		}
		return 1, combinedOut, false, runErr
	}
	if finalStreamErr != "" && finalText == "" {
		return 1, finalStreamErr, false, errors.New(finalStreamErr)
	}
	return 0, combinedOut, false, nil
}

func buildInitialAutoLoopPrompt(repoPath, task string) string {
	var sb strings.Builder
	sb.WriteString("Du bist der autonome Self-Improvement-Agent für **Zenit Ops** (`zenit-ops`).\n")
	sb.WriteString(fmt.Sprintf("Repository: `%s`\n\n", repoPath))
	sb.WriteString("## Aufgabe\n")
	sb.WriteString(strings.TrimSpace(task))
	sb.WriteString("\n\n## Verbindliche Architektur- & Qualitäts-Invarianten (.agent/)\n")
	sb.WriteString("1. **Go 1.24 Backend (`internal/`, `cmd/`):** Keine Data Races (`go test -count=1 -race ./...`), atomare Datei-Writes (Temp-File + Rename), sauberer `context.Context`-Abbruch, Schutz sensibler Pfade (`config.IsProtectedPath`), keine Secret-Leaks.\n")
	sb.WriteString("2. **Angular 22 Frontend (`frontend/src/app/`):** Standalone Components, `ChangeDetectionStrategy.OnPush`, Signals (`signal`, `computed`, `effect`), typsichere Contracts.\n")
	sb.WriteString("3. **Strikte `zenit-ui` CSS-Regeln (`.agent/rules/01-zenit-ui-tokens.md`):** In `frontend/src/styles.css` und `frontend/src/app/` sind ausschließlich semantische `zenit-ui`-Tokens (`var(--bg)`, `var(--surface)`, `var(--surface-raised)`, `var(--text)`, `var(--text-muted)`, `var(--border)`, `var(--accent)`, `var(--success)`, `var(--warning)`, `var(--danger)`, `var(--info)`) erlaubt.\n")
	sb.WriteString("   VERBOTEN (Zero-Tolerance): Hex-Farben (`#fff`, `#123456`), `rgb()`/`rgba()`, `hsl()`/`hsla()`, `linear-gradient`, `radial-gradient`, `backdrop-filter`, `text-shadow`, `!important`, `@angular/material`, `::ng-deep` sowie undefinierte Tokens (`--border-subtle`, `--surface-1`, `--surface-2`, `--font-sans`, `--text-2xl`, `--text-lg`, `--text-xs`).\n")
	sb.WriteString("4. **Tests & Fokus:** Implementiere minimalinvasiv inkl. aussagekräftiger Unit-/Race-Tests für deine Änderungen.\n")
	sb.WriteString("5. **Kein manueller Promote:** Beende, überschreibe oder promote die produktive `:3333`-Instanz NICHT selbst — die Verifikations- und Promote-Pipeline läuft automatisch direkt nach deiner Änderung.\n")
	return sb.String()
}

func buildFixAutoLoopPrompt(iteration, maxIterations int, failureDiag string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Verifikation fehlgeschlagen — Auto-Fix Runde %d/%d\n\n", iteration, maxIterations))
	sb.WriteString("Die automatische Verifikations-Pipeline (CSS-Audit, `ngc`, Angular Build+Embed, `go vet`, `go test`, Binary-Smoke / Browser-QA) ist fehlgeschlagen.\n")
	sb.WriteString("Behebe **ausschließlich die konkreten Ursachen** der folgenden Fehler sauber und minimalinvasiv. Deaktiviere niemals Tests und umgehe keine Checks.\n\n")
	sb.WriteString("### Fehlerdiagnose\n```\n")
	sb.WriteString(truncateFailureDiagnostic(failureDiag, maxFixDiagChars))
	sb.WriteString("\n```\n\n")
	sb.WriteString("Führe nach dem Fix keinen manuellen Promote durch — die Pipeline verifiziert deine Korrektur sofort erneut.\n")
	return sb.String()
}

func truncateFailureDiagnostic(s string, maxChars int) string {
	trimmed := strings.TrimSpace(s)
	if maxChars <= 0 || len(trimmed) <= maxChars {
		return trimmed
	}
	// Preserve both the header (step name + exit code) and the trailing error lines.
	headLen := min(1200, maxChars/4)
	tailLen := maxChars - headLen - 40
	if tailLen <= 0 {
		return truncateTailString(trimmed, maxChars)
	}
	head := trimmed[:headLen]
	for len(head) > 0 && !utf8.ValidString(head) {
		head = head[:len(head)-1]
	}
	tail := truncateTailString(trimmed, tailLen)
	return head + "\n... [gekürzt] ...\n" + tail
}

func stringAny(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func boolAny(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func isUnknownFlagErr(runErr error, stderr string) bool {
	combined := strings.ToLower(stderr)
	if runErr != nil {
		combined += " " + strings.ToLower(runErr.Error())
	}
	return strings.Contains(combined, "unknown flag") ||
		strings.Contains(combined, "unknown option") ||
		strings.Contains(combined, "unrecognized option") ||
		strings.Contains(combined, "flag provided but not defined")
}
