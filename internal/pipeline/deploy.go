package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

// DeployRunOptions configures manual or automatic pipeline layer deployment.
type DeployRunOptions struct {
	LayerIDs         []string `json:"layerIds,omitempty"`
	Environment      string   `json:"environment,omitempty"` // "dev" | "staging" | "prod" (empty = layer default)
	ReleaseTag       string   `json:"releaseTag,omitempty"`  // optional semver tag for prod/release-tag deployments
	DryRun           bool     `json:"dryRun,omitempty"`
	SkipWaitForMerge bool     `json:"skipWaitForMerge,omitempty"`
	Async            bool     `json:"async,omitempty"`
}

// DeployRun executes the configured deployment strategy (SSH server deploy or GitLab CI status)
// for completed layers of a pipeline run.
func (e *Engine) DeployRun(ctx context.Context, workspaceID, runID string, layerIDs []string) ([]PipelineDeployLayerResult, error) {
	return e.DeployRunWithOptions(ctx, workspaceID, runID, DeployRunOptions{LayerIDs: layerIDs})
}

// StartAsyncDeploy launches DeployRunWithOptions in a background goroutine tracked by the engine
// so graceful daemon shutdown (AbortAllActive) cancels any waiting MR/CI poll cleanly.
func (e *Engine) StartAsyncDeploy(workspaceID, runID string, opts DeployRunOptions) error {
	opts.DryRun = false
	ctx, claim, release, err := e.beginDeploy(context.Background(), workspaceID, runID, opts)
	if err != nil {
		return err
	}
	go func() {
		defer release()
		_, _ = e.executeDeploy(ctx, workspaceID, runID, opts, claim)
	}()
	return nil
}

// DeployRunWithOptions executes (or previews when DryRun is true) the configured deployment
// strategy for completed layers of a pipeline run, including template variable expansion,
// optional wait-for-MR-merge + post-merge CI build polling, local pre-command, SSH remote deploy,
// post-deploy health check, automatic rollback on failed health check, and optional worktree cleanup.
func (e *Engine) DeployRunWithOptions(ctx context.Context, workspaceID, runID string, opts DeployRunOptions) ([]PipelineDeployLayerResult, error) {
	if opts.DryRun {
		return e.executeDeploy(ctx, workspaceID, runID, opts, nil)
	}
	deployCtx, claim, release, err := e.beginDeploy(ctx, workspaceID, runID, opts)
	if err != nil {
		return nil, err
	}
	defer release()
	return e.executeDeploy(deployCtx, workspaceID, runID, opts, claim)
}

// executeDeploy runs a deploy. claim is nil for dry-runs, which have no side effects.
func (e *Engine) executeDeploy(ctx context.Context, workspaceID, runID string, opts DeployRunOptions, claim *deployClaim) ([]PipelineDeployLayerResult, error) {
	if claim != nil {
		claim.awaitReplaced()
	}
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	if rt.activeCount > 0 {
		e.mu.RUnlock()
		return nil, errors.New("cannot deploy while layers are still running")
	}
	snap := cloneRun(rt.run)
	layerCfgs := make(map[string]config.LayerConfig, len(rt.layerConfigs))
	for k, v := range rt.layerConfigs {
		layerCfgs[k] = v
	}
	if e.store != nil {
		if ws, found := e.store.GetWorkspace(workspaceID); found {
			for _, lc := range ws.Layers {
				layerCfgs[lc.ID] = lc
			}
		}
	}
	sshStore := e.sshStore
	forgeSvc := e.forgeSvc
	e.mu.RUnlock()

	filterSet := make(map[string]bool)
	for _, id := range opts.LayerIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			filterSet[trimmed] = true
		}
	}

	results := make([]PipelineDeployLayerResult, 0, len(snap.LayerOrder))
	deployedCount := 0
	failedCount := 0
	wantAutoCleanup := false
	excludedByFilter := false

	for _, id := range snap.LayerOrder {
		le := snap.Layers[id]
		// Only ship work that completed successfully: never failed, blocked or skipped layers.
		if le == nil || le.Status != StateDone || isReadOnlyOrchestrator(le.Role, le.Access) {
			continue
		}
		if len(filterSet) > 0 && !filterSet[id] {
			excludedByFilter = true
			continue
		}

		cfg := layerCfgs[id]
		prof, hasProf := resolveDeployProfile(cfg, opts.Environment, opts.ReleaseTag)
		if !hasProf {
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(prof.Mode))
		if mode == "" || mode == "none" {
			continue
		}
		if cfg.AutoCleanupAfterDeploy && strings.EqualFold(prof.Environment, "dev") {
			wantAutoCleanup = true
		}

		workDir := strings.TrimSpace(le.WorkDir)
		if workDir == "" {
			workDir = strings.TrimSpace(le.RepoPath)
		}
		targetBranch := strings.TrimSpace(prof.TargetBranch)
		if targetBranch == "" {
			targetBranch = strings.TrimSpace(le.BaseBranch)
		}
		if targetBranch == "" {
			targetBranch = "main"
		}
		commitSHA := resolveShortHeadCommit(ctx, workDir)
		envName := strings.TrimSpace(prof.Environment)
		if envName == "" {
			envName = "dev"
		}
		releaseTag := strings.TrimSpace(opts.ReleaseTag)

		tmplVars := map[string]string{
			"branch":       strings.TrimSpace(le.Branch),
			"targetBranch": targetBranch,
			"commit":       commitSHA,
			"env":          envName,
			"layer":        id,
			"runId":        runID,
			"tag":          releaseTag,
		}
		expandedPre := expandDeployTemplate(strings.TrimSpace(prof.PreCommand), tmplVars)
		expandedCmd := expandDeployTemplate(strings.TrimSpace(prof.Command), tmplVars)
		expandedHealth := expandDeployTemplate(strings.TrimSpace(prof.HealthCheckURL), tmplVars)
		expandedRollback := expandDeployTemplate(strings.TrimSpace(prof.RollbackCommand), tmplVars)

		started := time.Now().UTC()
		res := PipelineDeployLayerResult{
			LayerID:         id,
			LayerName:       le.LayerName,
			Mode:            mode,
			Environment:     envName,
			Target:          strings.TrimSpace(prof.Target),
			TargetBranch:    targetBranch,
			PreCommand:      expandedPre,
			Command:         expandedCmd,
			HealthCheckURL:  expandedHealth,
			RollbackCommand: expandedRollback,
			DryRun:          opts.DryRun,
			PRURL:           strings.TrimSpace(le.PRURL),
			StartedAt:       started,
		}
		if res.LayerName == "" {
			res.LayerName = cfg.Name
		}

		templateErr := validateDeployTemplates(tmplVars, prof.PreCommand, prof.Command, prof.HealthCheckURL, prof.RollbackCommand)
		interrupted := ""
		if !opts.DryRun {
			interrupted = deployInterruptReason(ctx)
		}
		if templateErr != nil || interrupted != "" {
			res.Status = "failed"
			res.Phase = "done"
			res.ExitCode = 1
			res.Error = interrupted
			if templateErr != nil {
				res.Error = templateErr.Error()
			}
			res.FinishedAt = time.Now().UTC()
			failedCount++
			results = append(results, res)
			continue
		}

		switch mode {
		case "gitlab-ci":
			sourceBranch := strings.TrimSpace(cfg.TargetBranch)
			if sourceBranch == "" || strings.EqualFold(sourceBranch, targetBranch) {
				sourceBranch = strings.TrimSpace(le.Branch)
			}
			if opts.DryRun {
				res.Status = "dry_run"
				res.Phase = "done"
				if strings.EqualFold(envName, "prod") && sourceBranch != "" && !strings.EqualFold(sourceBranch, targetBranch) {
					res.Message = fmt.Sprintf("Dry-Run: Prod-Release MR %s → %s (Auto-Merge: %v, GitLab CI)", sourceBranch, targetBranch, prof.AutoMerge)
				} else {
					res.Message = fmt.Sprintf("Dry-Run: GitLab CI Deploy für %s (Ziel-Branch: %s, Auto-Merge: %v)", envName, targetBranch, prof.AutoMerge)
				}
			} else if strings.EqualFold(envName, "prod") && forgeSvc != nil && sourceBranch != "" && !strings.EqualFold(sourceBranch, targetBranch) {
				repoDir := strings.TrimSpace(le.RepoPath)
				if repoDir == "" {
					repoDir = workDir
				}
				title := fmt.Sprintf("chore(release): %s %s → %s", res.LayerName, sourceBranch, targetBranch)
				if releaseTag != "" {
					title = fmt.Sprintf("chore(release): %s %s (%s → %s)", res.LayerName, releaseTag, sourceBranch, targetBranch)
				}
				body := fmt.Sprintf("Automatischer Prod-Release aus Zenit Ops Pipeline `%s` (%s → %s).", runID, sourceBranch, targetBranch)
				pr, prErr := forgeSvc.CreatePRForWorktree(ctx, repoDir, targetBranch, sourceBranch, title, body, false)
				if prErr != nil {
					res.Status = "failed"
					res.Phase = "done"
					res.ExitCode = 1
					res.Error = fmt.Sprintf("Prod-Release MR (%s → %s) fehlgeschlagen: %v", sourceBranch, targetBranch, prErr)
					res.FinishedAt = time.Now().UTC()
					failedCount++
					break
				}
				res.PRURL = pr.URL
				autoMergeNote := ""
				if prof.AutoMerge && pr.Number > 0 {
					if amErr := forgeSvc.EnableAutoMergeForPR(ctx, repoDir, pr.Number, false); amErr == nil {
						autoMergeNote = " · Auto-Merge aktiv"
					} else {
						autoMergeNote = fmt.Sprintf(" · Auto-Merge nicht aktiviert: %v", amErr)
					}
				}
				res.Status = "ci_triggered"
				res.Phase = "done"
				res.Message = fmt.Sprintf("Prod-Release MR !%d (%s → %s) erstellt%s", pr.Number, sourceBranch, targetBranch, autoMergeNote)
			} else {
				res.Status = "ci_triggered"
				res.Phase = "done"
				if res.PRURL != "" {
					res.Message = fmt.Sprintf("GitLab CI / Auto-Merge aktiv (%s)", res.PRURL)
				} else {
					res.Message = fmt.Sprintf("Deploy erfolgt über GitLab CI nach Merge in %s", targetBranch)
				}
			}
			res.FinishedAt = time.Now().UTC()
			deployedCount++

		case "webhook":
			hookURL := strings.TrimSpace(prof.Target)
			if !strings.HasPrefix(strings.ToLower(hookURL), "http://") && !strings.HasPrefix(strings.ToLower(hookURL), "https://") {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("Ungültige Webhook-URL %q (erwartet http:// oder https://)", hookURL)
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if opts.DryRun {
				res.Status = "dry_run"
				res.Phase = "done"
				res.Message = fmt.Sprintf("Dry-Run: Webhook POST → %s (%s · %s)", hookURL, envName, targetBranch)
				res.FinishedAt = time.Now().UTC()
				deployedCount++
				break
			}
			payload := map[string]any{
				"event":        "pipeline_deploy",
				"runId":        runID,
				"workspaceId":  workspaceID,
				"layerId":      id,
				"layerName":    res.LayerName,
				"environment":  envName,
				"branch":       strings.TrimSpace(le.Branch),
				"targetBranch": targetBranch,
				"commit":       commitSHA,
				"tag":          releaseTag,
				"prUrl":        res.PRURL,
				"timestamp":    time.Now().UTC().Format(time.RFC3339),
			}
			rawBody, _ := json.Marshal(payload)
			wReq, wErr := http.NewRequestWithContext(ctx, http.MethodPost, hookURL, bytes.NewReader(rawBody))
			if wErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = wErr.Error()
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			wReq.Header.Set("Content-Type", "application/json")
			wClient := &http.Client{Timeout: 15 * time.Second}
			wResp, wErr := wClient.Do(wReq)
			if wErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("Webhook-Aufruf fehlgeschlagen: %v", wErr)
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			respBytes, _ := io.ReadAll(io.LimitReader(wResp.Body, 2000))
			_ = wResp.Body.Close()
			res.Stdout = strings.TrimSpace(string(respBytes))
			res.FinishedAt = time.Now().UTC()
			if wResp.StatusCode < 200 || wResp.StatusCode >= 300 {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("Webhook antwortete mit HTTP %d: %s", wResp.StatusCode, res.Stdout)
				failedCount++
				break
			}
			res.Status = "deployed"
			res.Phase = "done"
			res.Message = fmt.Sprintf("Webhook erfolgreich ausgelöst (HTTP %d → %s)", wResp.StatusCode, envName)
			deployedCount++

		case "release-tag":
			tag := releaseTag
			if tag == "" {
				tag = fmt.Sprintf("v0.0.0-%s-%s", time.Now().UTC().Format("20060102"), commitSHA)
			}
			if strings.HasPrefix(tag, "-") || strings.ContainsAny(tag, " \t\r\n\x00") {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("Ungültiger Release-Tag %q", tag)
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if opts.DryRun {
				res.Status = "dry_run"
				res.Phase = "done"
				res.Message = fmt.Sprintf("Dry-Run: Git Release-Tag %s auf %s erstellen & pushen (%s)", tag, targetBranch, envName)
				res.FinishedAt = time.Now().UTC()
				deployedCount++
				break
			}
			repoDir := strings.TrimSpace(le.RepoPath)
			if repoDir == "" {
				repoDir = workDir
			}
			if out, tagErr := gitCmd(ctx, repoDir, "tag", "-a", tag, "-m", fmt.Sprintf("Release %s (%s)", tag, envName)).CombinedOutput(); tagErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("git tag %s fehlgeschlagen: %s", tag, strings.TrimSpace(string(out)))
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if out, pushErr := gitCmd(ctx, repoDir, "push", "origin", tag).CombinedOutput(); pushErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = fmt.Sprintf("git push origin %s fehlgeschlagen: %s", tag, strings.TrimSpace(string(out)))
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			res.Status = "ci_triggered"
			res.Phase = "done"
			res.Message = fmt.Sprintf("Release-Tag %s erstellt & gepusht — GitLab CI Release-Pipeline gestartet", tag)
			res.FinishedAt = time.Now().UTC()
			deployedCount++

		case "ssh":
			if sshStore == nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = "SSH-Store nicht initialisiert"
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if res.Target == "" {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = "Kein SSH-Ziel (deployTarget) für diese Ebene konfiguriert"
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if res.Command == "" {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = "Kein Deploy-Befehl (deployCommand) für diese Ebene konfiguriert"
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}

			sshTarget, resolveErr := resolveDeploySSHTarget(sshStore, res.Target)
			resolvedLabel := sshTarget.label
			res.Host = resolvedLabel
			if resolveErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = resolveErr.Error()
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}

			if opts.DryRun {
				res.Status = "dry_run"
				res.Phase = "done"
				parts := []string{fmt.Sprintf("SSH-Ziel: %s (%s)", resolvedLabel, envName)}
				if prof.WaitForMerge && !opts.SkipWaitForMerge && res.PRURL != "" {
					parts = append(parts, "wartet auf MR-Merge + CI-Build")
				}
				if expandedPre != "" {
					parts = append(parts, "Pre-Cmd: "+truncateRunes(expandedPre, 80, "…"))
				}
				parts = append(parts, "Cmd: "+truncateRunes(expandedCmd, 100, "…"))
				if expandedHealth != "" {
					parts = append(parts, "Health: "+expandedHealth)
				}
				if expandedRollback != "" {
					parts = append(parts, "Auto-Rollback aktiv")
				}
				res.Message = "Dry-Run — " + strings.Join(parts, " · ")
				res.FinishedAt = time.Now().UTC()
				deployedCount++
				break
			}

			// Phase 1 (optional): wait for MR/PR merge + post-merge CI build pipeline on targetBranch.
			if prof.WaitForMerge && !opts.SkipWaitForMerge && res.PRURL != "" && forgeSvc != nil {
				if prNum, okNum := parsePRNumberFromURL(res.PRURL); okNum {
					var enableAutoMerge func() error
					autoMergeNote := ""
					if prof.AutoMerge {
						enableAutoMerge = func() error { return forgeSvc.EnableAutoMergeForPR(ctx, workDir, prNum, true) }
						autoMergeNote = " (mit Auto-Merge bei grüner CI)"
					}
					res.Status = "running"
					res.Phase = "waiting_for_mr"
					res.Message = fmt.Sprintf("Warte auf Merge von MR/PR #%d%s...", prNum, autoMergeNote)
					e.publishDeployPhase(workspaceID, runID, claim, res)

					if waitErr := waitForPRMerged(ctx, forgeSvc, workDir, prNum, 10*time.Minute, enableAutoMerge); waitErr != nil {
						res.Status = "failed"
						res.Phase = "done"
						res.ExitCode = 1
						res.Error = fmt.Sprintf("Warten auf MR/PR-Merge fehlgeschlagen: %v", waitErr)
						res.FinishedAt = time.Now().UTC()
						failedCount++
						break
					}

					// Wait for post-merge CI build pipeline on targetBranch (e.g. main) to finish green
					// so the artifact download fetches the freshly built binary rather than the prior build.
					mergeAt := time.Now().UTC()
					res.Phase = "waiting_for_ci"
					res.Message = fmt.Sprintf("MR #%d gemerged — warte auf grünen CI-Build auf %s...", prNum, targetBranch)
					e.publishDeployPhase(workspaceID, runID, claim, res)

					if ciErr := waitForBranchCIPipeline(ctx, forgeSvc, workDir, targetBranch, mergeAt, 10*time.Minute); ciErr != nil {
						res.Status = "failed"
						res.Phase = "done"
						res.ExitCode = 1
						res.Error = fmt.Sprintf("Post-Merge CI-Build auf %s fehlgeschlagen: %v", targetBranch, ciErr)
						res.FinishedAt = time.Now().UTC()
						failedCount++
						break
					}
				}
			}

			// From here on the deploy has side effects and can no longer be replaced by a newer one.
			e.mu.Lock()
			if claim != nil {
				claim.waiting = false
			}
			e.mu.Unlock()
			if reason := deployInterruptReason(ctx); reason != "" {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = reason
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}

			// Phase 2 (optional): local pre-deploy command.
			if expandedPre != "" {
				res.Status = "running"
				res.Phase = "pre_command"
				res.Message = "Führe lokalen Pre-Deploy-Befehl aus..."
				e.publishDeployPhase(workspaceID, runID, claim, res)

				preOut, preErr := runLocalPreDeployCommand(ctx, workDir, expandedPre)
				res.PreCommandOutput = truncateRunes(strings.TrimSpace(preOut), 2000, "\n... [gekürzt]")
				if preErr != nil {
					res.Status = "failed"
					res.Phase = "done"
					res.ExitCode = 1
					res.Error = fmt.Sprintf("Pre-Deploy-Befehl fehlgeschlagen: %v", preErr)
					res.FinishedAt = time.Now().UTC()
					failedCount++
					break
				}
			}

			// Phase 3: SSH remote deploy.
			res.Status = "running"
			res.Phase = "deploying_ssh"
			res.Message = fmt.Sprintf("Deploye per SSH auf %s (%s)...", resolvedLabel, envName)
			e.publishDeployPhase(workspaceID, runID, claim, res)

			execRes, matchedHost, execErr := executeSSHDeploy(ctx, sshStore, res.Target, expandedCmd)
			res.Host = matchedHost
			res.Stdout = truncateRunes(strings.TrimSpace(execRes.Output), 4000, "\n... [gekürzt]")

			if execErr != nil {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				res.Error = execErr.Error()
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}
			if !execRes.OK || execRes.Error != "" {
				res.Status = "failed"
				res.Phase = "done"
				res.ExitCode = 1
				if execRes.Error != "" {
					res.Error = execRes.Error
				} else {
					res.Error = "SSH Deploy-Befehl fehlgeschlagen"
				}
				res.FinishedAt = time.Now().UTC()
				failedCount++
				break
			}

			// Phase 4 (optional): post-deploy health check + automatic rollback on failure.
			if expandedHealth != "" {
				res.Phase = "health_check"
				res.Message = fmt.Sprintf("Prüfe Health-Check (%s)...", expandedHealth)
				e.publishDeployPhase(workspaceID, runID, claim, res)

				hcOK, hcOut := runPostDeployHealthCheck(ctx, sshStore, res.Target, expandedHealth)
				res.HealthCheckOutput = truncateRunes(strings.TrimSpace(hcOut), 1000, "…")
				if reason := deployInterruptReason(ctx); !hcOK && errors.Is(ctx.Err(), context.Canceled) {
					// The check was aborted, so nothing is known about the health of the new version.
					res.Status = "failed"
					res.Phase = "done"
					res.ExitCode = 1
					res.Error = "Deploy ausgeführt, Health-Check aber nicht abgeschlossen: " + reason
					res.FinishedAt = time.Now().UTC()
					failedCount++
					break
				}
				if !hcOK {
					res.HealthCheckStatus = "failed"
					res.ExitCode = 1
					if expandedRollback != "" {
						res.Phase = "rolling_back"
						res.Message = fmt.Sprintf("Health-Check fehlgeschlagen — führe automatischen Rollback auf %s aus...", matchedHost)
						e.publishDeployPhase(workspaceID, runID, claim, res)

						// The rollback gets its own deadline: a deploy that timed out needs it most.
						rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), deployRollbackTimeout)
						rbRes, _, rbErr := executeSSHDeploy(rbCtx, sshStore, res.Target, expandedRollback)
						rbCancel()
						res.RollbackOutput = truncateRunes(strings.TrimSpace(rbRes.Output), 2000, "…")
						if rbErr == nil && rbRes.OK && rbRes.Error == "" {
							res.RollbackStatus = "rolled_back"
							res.Status = "rolled_back"
							res.Error = fmt.Sprintf("Health-Check fehlgeschlagen (%s: %s) — automatischer Rollback auf %s erfolgreich", expandedHealth, res.HealthCheckOutput, matchedHost)
						} else {
							res.RollbackStatus = "rollback_failed"
							res.Status = "failed"
							rbErrMsg := rbRes.Error
							if rbErr != nil {
								rbErrMsg = rbErr.Error()
							}
							res.Error = fmt.Sprintf("Health-Check fehlgeschlagen (%s) UND Rollback fehlgeschlagen (%s)", res.HealthCheckOutput, rbErrMsg)
						}
					} else {
						res.Status = "failed"
						res.Error = fmt.Sprintf("Deploy ausgeführt, aber Health-Check fehlgeschlagen (%s): %s", expandedHealth, res.HealthCheckOutput)
					}
					res.Phase = "done"
					res.FinishedAt = time.Now().UTC()
					failedCount++
					break
				}
				res.HealthCheckStatus = "passed"
			}

			res.Status = "deployed"
			res.Phase = "done"
			res.FinishedAt = time.Now().UTC()
			if res.HealthCheckStatus == "passed" {
				res.Message = fmt.Sprintf("Erfolgreich per SSH auf %s (%s) deployed · Health-Check OK", matchedHost, envName)
			} else {
				res.Message = fmt.Sprintf("Erfolgreich per SSH auf %s (%s) deployed", matchedHost, envName)
			}
			deployedCount++

		default:
			res.Status = "skipped"
			res.Phase = "done"
			res.Message = fmt.Sprintf("Unbekannter Deploy-Modus %q", mode)
			res.FinishedAt = time.Now().UTC()
		}

		results = append(results, res)
	}

	if opts.DryRun {
		return results, nil
	}

	// Optional: automatic worktree cleanup after all configured layers deployed cleanly. Cleanup removes
	// the worktrees of every layer, so skip it while other layers are excluded or still deploying.
	if wantAutoCleanup && failedCount == 0 && deployedCount > 0 && !excludedByFilter && !e.hasOtherDeploys(runID, claim) {
		if _, cleanErr := e.CleanupWorktrees(ctx, workspaceID, runID); cleanErr == nil {
			for i := range results {
				results[i].CleanupDone = true
			}
		}
	}

	e.mu.Lock()
	var updatedSnap *PipelineRun
	if curRT, exists := e.runs[runID]; exists && curRT != nil && curRT.run != nil {
		curRT.run.DeployResults = mergeDeployResults(curRT.run.DeployResults, results)
		for _, r := range results {
			msg := fmt.Sprintf("Deploy (%s → %s): %s", r.Mode, r.Target, r.Message)
			if r.Status == "failed" || r.Status == "rolled_back" {
				msg = fmt.Sprintf("Deploy %s (%s → %s): %s", r.Status, r.Mode, r.Target, r.Error)
			}
			curRT.run.History = append(curRT.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   r.LayerID,
				State:     StateDone,
				Message:   msg,
			})
		}
		curRT.run.UpdatedAt = time.Now().UTC()
		e.persistRunLocked(curRT)
		updatedSnap = snapshotRunLocked(curRT)
	}
	e.mu.Unlock()

	if updatedSnap != nil && len(results) > 0 {
		evType := bus.EventHandoff
		msg := fmt.Sprintf("Pipeline-Deploy abgeschlossen: %d Ebene(n) verarbeitet", deployedCount)
		if failedCount > 0 {
			evType = bus.EventError
			msg = fmt.Sprintf("Pipeline-Deploy mit %d Fehler(n) (%d erfolgreich)", failedCount, deployedCount)
		}
		eventName := ""
		// A shutdown or a replacement by a newer deploy is not a deploy failure to react to.
		if !errors.Is(context.Cause(ctx), errDeployInterrupted) && (deployedCount > 0 || failedCount > 0) {
			if failedCount > 0 {
				eventName = "deploy.failed"
			} else {
				eventName = "deploy.succeeded"
			}
		}
		data := map[string]any{
			"pipelineRun":   updatedSnap,
			"deployResults": updatedSnap.DeployResults,
		}
		if eventName != "" {
			data["event"] = eventName
			data["environment"] = opts.Environment
			if origin := mergeAutomationOrigin(updatedSnap.AutomationOrigin, bus.AutomationOriginFrom(ctx)); len(origin) > 0 {
				data[bus.DataKeyAutomationOrigin] = origin
			}
		}
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "master",
			RunID:       runID,
			Type:        evType,
			Message:     msg,
			Data:        data,
		})
	}

	return results, nil
}

func (e *Engine) publishDeployPhase(workspaceID, runID string, claim *deployClaim, cur PipelineDeployLayerResult) {
	e.mu.Lock()
	if claim != nil {
		claim.waiting = strings.HasPrefix(cur.Phase, "waiting_")
	}
	var snap *PipelineRun
	if curRT, exists := e.runs[runID]; exists && curRT != nil && curRT.run != nil {
		curRT.run.DeployResults = mergeDeployResults(curRT.run.DeployResults, []PipelineDeployLayerResult{cur})
		curRT.run.UpdatedAt = time.Now().UTC()
		snap = snapshotRunLocked(curRT)
	}
	e.mu.Unlock()

	if snap != nil && e.bus != nil {
		e.bus.Publish(bus.Event{
			WorkspaceID: workspaceID,
			Provider:    "pipeline",
			AgentName:   "pipeline:" + cur.LayerID,
			RunID:       runID,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Deploy (%s · %s): %s", cur.LayerID, cur.Phase, cur.Message),
			Data: map[string]any{
				"pipelineRun":   snap,
				"deployResults": snap.DeployResults,
				"layerId":       cur.LayerID,
				"deployPhase":   cur.Phase,
			},
		})
	}
}

func mergeDeployResults(existing, incoming []PipelineDeployLayerResult) []PipelineDeployLayerResult {
	out := append([]PipelineDeployLayerResult(nil), existing...)
	for _, inc := range incoming {
		incEnv := strings.ToLower(strings.TrimSpace(inc.Environment))
		replaced := false
		for i := range out {
			curEnv := strings.ToLower(strings.TrimSpace(out[i].Environment))
			if out[i].LayerID == inc.LayerID && (curEnv == incEnv || curEnv == "" || incEnv == "") {
				out[i] = inc
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, inc)
		}
	}
	return out
}

// isAutoTriggerProfile reports whether p may be used without the user choosing its environment.
func isAutoTriggerProfile(p config.DeployProfile) bool {
	return p.AutoTrigger && !p.RequireApproval
}

// DeployFailed reports whether a layer deploy did not leave the new version running.
func (r PipelineDeployLayerResult) DeployFailed() bool {
	return r.Status == "failed" || r.Status == "rolled_back"
}

func mergeAutomationOrigin(lists ...[]string) []string {
	var out []string
	for _, list := range lists {
		for _, id := range list {
			if !containsStr(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// resolveDeployProfile selects the matching DeployProfile for requestedEnv (e.g. "dev", "staging", "prod"),
// falling back cleanly to legacy single-environment LayerConfig fields and sensible prod defaults.
func resolveDeployProfile(cfg config.LayerConfig, requestedEnv, releaseTag string) (config.DeployProfile, bool) {
	reqEnv := strings.ToLower(strings.TrimSpace(requestedEnv))

	// 1. Explicit match in cfg.DeployProfiles
	for _, p := range cfg.DeployProfiles {
		pEnv := strings.ToLower(strings.TrimSpace(p.Environment))
		if reqEnv == "" && isAutoTriggerProfile(p) && strings.TrimSpace(p.Mode) != "" && strings.ToLower(strings.TrimSpace(p.Mode)) != "none" {
			return p, true
		}
		if reqEnv != "" && pEnv == reqEnv && strings.TrimSpace(p.Mode) != "" && strings.ToLower(strings.TrimSpace(p.Mode)) != "none" {
			return p, true
		}
	}

	// 2. Fallback to primary LayerConfig fields (dev / default)
	primaryEnv := strings.ToLower(strings.TrimSpace(cfg.DeployEnvironment))
	if primaryEnv == "" {
		primaryEnv = "dev"
	}
	primaryMode := strings.ToLower(strings.TrimSpace(cfg.DeployMode))
	if primaryMode != "" && primaryMode != "none" && (reqEnv == "" || reqEnv == primaryEnv) {
		return config.DeployProfile{
			Environment:     primaryEnv,
			Mode:            primaryMode,
			TargetBranch:    cfg.TargetBranch,
			Target:          cfg.DeployTarget,
			PreCommand:      cfg.DeployPreCommand,
			Command:         cfg.DeployCommand,
			HealthCheckURL:  cfg.DeployHealthCheckURL,
			RollbackCommand: cfg.DeployRollbackCommand,
			AutoMerge:       cfg.AutoMergeWhenGreen,
			WaitForMerge:    cfg.DeployAfterMerge,
			AutoTrigger:     cfg.AutoDeploy,
			RequireApproval: primaryEnv == "prod",
		}, true
	}

	// 3. Sensible default Prod-Release profile when user clicks "Prod-Release auslösen"
	if reqEnv == "prod" {
		if primaryMode == "gitlab-ci" {
			return config.DeployProfile{
				Environment:     "prod",
				Mode:            "gitlab-ci",
				TargetBranch:    "main",
				AutoMerge:       true,
				RequireApproval: true,
			}, true
		}
		if primaryMode == "ssh" || strings.EqualFold(strings.TrimSpace(cfg.Role), "daemon") {
			return config.DeployProfile{
				Environment:     "prod",
				Mode:            "release-tag",
				TargetBranch:    "main",
				Target:          strings.TrimSpace(releaseTag),
				AutoMerge:       true,
				RequireApproval: true,
			}, true
		}
	}

	return config.DeployProfile{}, false
}

func isLayerWorktreeCleaned(run *PipelineRun, le *LayerExecution) bool {
	if le == nil {
		return false
	}
	if le.WorktreeCleaned {
		return true
	}
	if run != nil && !le.UsingWorktree && strings.TrimSpace(le.WorktreeRoot) == "" {
		for _, dr := range run.DeployResults {
			if dr.LayerID == le.LayerID && dr.CleanupDone {
				return true
			}
		}
	}
	return false
}

// expandDeployTemplate replaces {{branch}}, {{targetBranch}}, {{commit}}, {{env}}, {{layer}}, {{runId}}, {{tag}}
// in a single pass, so inserted values are never expanded again.
func expandDeployTemplate(raw string, vars map[string]string) string {
	pairs := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	return strings.NewReplacer(pairs...).Replace(raw)
}

func resolveShortHeadCommit(ctx context.Context, dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	out, err := gitCmd(ctx, dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func runLocalPreDeployCommand(ctx context.Context, dir, command string) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "sh", "-c", command)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// waitForPRMerged polls until the PR/MR is merged. enableAutoMerge (optional) is retried until it
// succeeds, because forges reject it while mergeability or CI results are still being computed.
func waitForPRMerged(ctx context.Context, forgeSvc *gitforge.Service, workDir string, prNumber int, timeout time.Duration, enableAutoMerge func() error) error {
	var autoMergeErr error
	deadline := time.Now().Add(timeout)
	for {
		state, err := forgeSvc.GetPullRequestState(ctx, workDir, prNumber)
		if err == nil {
			switch state {
			case "merged":
				return nil
			case "closed":
				return fmt.Errorf("MR/PR #%d wurde geschlossen ohne Merge", prNumber)
			case "open":
				if enableAutoMerge != nil {
					if autoMergeErr = enableAutoMerge(); autoMergeErr == nil {
						enableAutoMerge = nil
					}
				}
			}
		}
		if time.Now().After(deadline) {
			if autoMergeErr != nil {
				return fmt.Errorf("Timeout nach %s: Auto-Merge für MR/PR #%d nicht möglich: %w", timeout.Round(time.Second), prNumber, autoMergeErr)
			}
			return fmt.Errorf("Timeout nach %s beim Warten auf Merge von MR/PR #%d (aktuell: %s)", timeout.Round(time.Second), prNumber, state)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

// waitForBranchCIPipeline waits for the latest post-merge CI pipeline on branch to complete with status "success".
// A result from before the merge (or no pipeline at all) only counts once the forge had enough time to
// start the post-merge pipeline.
func waitForBranchCIPipeline(ctx context.Context, forgeSvc *gitforge.Service, workDir, branch string, mergedAt time.Time, timeout time.Duration) error {
	// Give GitLab/GitHub a brief moment to spawn the post-merge branch pipeline.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(4 * time.Second):
	}

	deadline := time.Now().Add(timeout)
	for {
		pipe, err := forgeSvc.GetLatestBranchPipeline(ctx, workDir, branch)
		if err == nil {
			settled := time.Since(mergedAt) >= postMergeCIGrace
			if pipe == nil {
				if settled {
					return nil
				}
			} else if settled || !isPipelineOlderThan(pipe, mergedAt.Add(-5*time.Second)) {
				switch st := strings.ToLower(strings.TrimSpace(pipe.Status)); st {
				case "success":
					return nil
				case "failed", "canceled":
					return fmt.Errorf("CI-Pipeline %s auf %s endete mit Status %q (%s)", pipe.ID, branch, st, pipe.URL)
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Timeout nach %s beim Warten auf CI-Pipeline auf %s", timeout.Round(time.Second), branch)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

// postMergeCIGrace is how long a forge may take to start the pipeline for a fresh merge commit.
const postMergeCIGrace = 20 * time.Second

func isPipelineOlderThan(pipe *gitforge.CIPipeline, t time.Time) bool {
	created, err := time.Parse(time.RFC3339, pipe.CreatedAt)
	return err == nil && created.Before(t)
}

func runPostDeployHealthCheck(ctx context.Context, sshStore *sshclient.Store, sshTarget, checkSpec string) (bool, string) {
	spec := strings.TrimSpace(checkSpec)
	if strings.HasPrefix(strings.ToLower(spec), "ssh:") {
		cmd := strings.TrimSpace(spec[4:])
		if cmd == "" {
			return true, ""
		}
		res, _, err := executeSSHDeploy(ctx, sshStore, sshTarget, cmd)
		if err != nil {
			return false, err.Error()
		}
		if !res.OK || res.Error != "" {
			if res.Error != "" {
				return false, res.Error
			}
			return false, strings.TrimSpace(res.Output)
		}
		return true, strings.TrimSpace(res.Output)
	}

	if strings.HasPrefix(strings.ToLower(spec), "http://") || strings.HasPrefix(strings.ToLower(spec), "https://") {
		client := &http.Client{Timeout: 8 * time.Second}
		var lastMsg string
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return false, ctx.Err().Error()
				case <-time.After(2 * time.Second):
				}
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec, nil)
			if err != nil {
				return false, err.Error()
			}
			resp, err := client.Do(req)
			if err != nil {
				lastMsg = err.Error()
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return true, fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
			}
			lastMsg = fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return false, lastMsg
	}

	return false, fmt.Sprintf("Unbekanntes Health-Check-Format %q (erwartet http(s)://... oder ssh:<befehl>)", spec)
}

func executeSSHDeploy(ctx context.Context, sshStore *sshclient.Store, target, command string) (sshclient.ExecResult, string, error) {
	resolved, err := resolveDeploySSHTarget(sshStore, target)
	if err != nil {
		return sshclient.ExecResult{OK: false}, resolved.label, err
	}
	if resolved.hostID != "" {
		return sshStore.ExecOnHost(ctx, resolved.hostID, command), resolved.label, nil
	}

	groupRes, err := sshStore.ExecOnGroup(ctx, resolved.groupID, "", command)
	if err != nil {
		return sshclient.ExecResult{OK: false, Error: err.Error()}, resolved.label, err
	}
	if len(groupRes) == 0 {
		err := errors.New("keine Hosts in SSH-Gruppe " + resolved.label)
		return sshclient.ExecResult{OK: false, Error: err.Error()}, resolved.label, err
	}
	var combinedOut []string
	allOK := true
	var firstErr string
	for _, r := range groupRes {
		if strings.TrimSpace(r.Output) != "" {
			combinedOut = append(combinedOut, fmt.Sprintf("[%s] %s", r.HostName, strings.TrimSpace(r.Output)))
		}
		if !r.OK {
			allOK = false
		}
		if r.Error != "" && firstErr == "" {
			firstErr = fmt.Sprintf("%s: %s", r.HostName, r.Error)
		}
	}
	return sshclient.ExecResult{
		HostName: resolved.label,
		OK:       allOK,
		Output:   strings.Join(combinedOut, "\n"),
		Error:    firstErr,
	}, resolved.label, nil
}

func (e *Engine) hasAutoDeployLayers(workspaceID, runID string) (needPRs bool, needDeploy bool) {
	needPRs, layerIDs := e.autoDeployLayers(workspaceID, runID)
	return needPRs, len(layerIDs) > 0
}

// autoDeployLayers returns the completed layers that opted in to automatic deploys, either via
// AutoDeploy or via an AutoTrigger deploy profile that does not require approval.
func (e *Engine) autoDeployLayers(workspaceID, runID string) (needPRs bool, layerIDs []string) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil {
		return false, nil
	}
	layerCfgs := make(map[string]config.LayerConfig, len(rt.layerConfigs))
	for k, v := range rt.layerConfigs {
		layerCfgs[k] = v
	}
	if e.store != nil {
		if ws, found := e.store.GetWorkspace(workspaceID); found {
			for _, lc := range ws.Layers {
				layerCfgs[lc.ID] = lc
			}
		}
	}
	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le == nil || le.Status != StateDone || isReadOnlyOrchestrator(le.Role, le.Access) {
			continue
		}
		cfg := layerCfgs[id]
		mode := strings.ToLower(strings.TrimSpace(cfg.DeployMode))
		if cfg.AutoMergeWhenGreen || mode == "gitlab-ci" {
			needPRs = true
		}
		autoDeploy := cfg.AutoDeploy && mode != "" && mode != "none"
		for _, p := range cfg.DeployProfiles {
			profMode := strings.ToLower(strings.TrimSpace(p.Mode))
			if isAutoTriggerProfile(p) && profMode != "" && profMode != "none" {
				autoDeploy = true
			}
		}
		if autoDeploy {
			layerIDs = append(layerIDs, id)
		}
	}
	return needPRs, layerIDs
}

func (e *Engine) autoDeployRun(workspaceID, runID string) {
	_, layerIDs := e.autoDeployLayers(workspaceID, runID)
	if len(layerIDs) == 0 {
		return
	}
	_, _ = e.DeployRunWithOptions(context.Background(), workspaceID, runID, DeployRunOptions{LayerIDs: layerIDs})
}
