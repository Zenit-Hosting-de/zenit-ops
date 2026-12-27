package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type layerRunSetup struct {
	layerID        string
	layerCfg       config.LayerConfig
	le             *LayerExecution
	providerID     string
	repoDir        string
	subagentSpec   *config.SubagentSpec
	resolvedModel  string
	resolvedEffort string
	timeoutSec     int
	isReadOnly     bool
	spanID         string
	inputCtx       layerInputContext
	plannedTask    *PlannedLayerTask
	runCtx         context.Context
	wsID           string
	runID          string
	ticket         string
	autoRetry      bool
	strictOutcome  bool
	maxCostUSD     float64
	currentRunCost float64
	wantWorktree   bool
	agentProfile   string
	usingWorktree  bool
	branchFn       BranchEnsurer
	worktreeFn     WorktreeEnsurer
	hookFn         HookRunner
}

func (e *Engine) prepareLayerRun(rt *runRuntime, layerID string) (layerRunSetup, bool) {
	e.mu.Lock()
	if rt.ctx.Err() != nil || rt.run.Status == RunAborted {
		e.mu.Unlock()
		return layerRunSetup{}, false
	}
	layerCfg, ok := rt.layerConfigs[layerID]
	if !ok {
		e.mu.Unlock()
		return layerRunSetup{}, false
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

	setup := layerRunSetup{
		layerID:        layerID,
		layerCfg:       layerCfg,
		le:             le,
		providerID:     providerID,
		repoDir:        repoDir,
		subagentSpec:   subagentSpec,
		resolvedModel:  resolvedModel,
		resolvedEffort: resolvedEffort,
		timeoutSec:     timeoutSec,
		isReadOnly:     isReadOnly,
		spanID:         spanID,
		inputCtx:       inputCtx,
		plannedTask:    plannedTask,
		runCtx:         rt.ctx,
		wsID:           rt.workspace.ID,
		runID:          rt.run.ID,
		ticket:         rt.run.Ticket,
		autoRetry:      rt.run.AutoRetry,
		strictOutcome:  rt.run.StrictOutcome,
		maxCostUSD:     rt.run.MaxCostUSD,
		currentRunCost: rt.runCostUSD,
		wantWorktree:   !isReadOnly && (rt.run.UseWorktrees || layerCfg.UseWorktree),
		branchFn:       e.branchEnsurer,
		worktreeFn:     e.worktreeEnsurer,
		hookFn:         e.hookRunner,
	}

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
	setup.agentProfile = le.AgentProfile
	setup.usingWorktree = le.UsingWorktree
	e.mu.Unlock()

	e.emitPipelineEvent(setup.wsID, layerID, providerID, StateRunning, fmt.Sprintf("Ephemere Session für %s gestartet", layerCfg.Name), snapStart)
	return setup, true
}

func (e *Engine) prepareLayerWorktree(ctx context.Context, rt *runRuntime, s layerRunSetup) (string, bool) {
	execDir := s.repoDir
	usingWorktree := s.usingWorktree
	if !s.wantWorktree || s.worktreeFn == nil {
		return execDir, usingWorktree
	}

	// Serialize only the git worktree metadata mutation on repoDir
	unlockMeta := e.acquireRepoLock("wt-meta:" + s.repoDir)
	wtBase := filepath.Join(e.store.DataDir(), "worktrees", s.runID)
	wtRes, wtErr := s.worktreeFn(ctx, s.repoDir, wtBase, s.layerCfg.AutoBranchPrefix, s.runID+"-"+s.layerID)
	unlockMeta()

	if wtErr == nil && wtRes.WorkDir != "" {
		execDir = wtRes.WorkDir
		usingWorktree = true
		e.mu.Lock()
		s.le.WorkDir = wtRes.WorkDir
		s.le.WorktreeRoot = wtRes.WorktreeRoot
		s.le.UsingWorktree = true
		s.le.Branch = wtRes.Branch
		s.le.BaseBranch = wtRes.BaseBranch
		s.le.DirtyWarning = false
		rt.run.History = append(rt.run.History, TransitionRecord{
			Timestamp: time.Now().UTC(),
			LayerID:   s.layerID,
			State:     StateRunning,
			Message:   wtRes.Message,
		})
		e.persistRunLocked(rt)
		e.mu.Unlock()
		e.bus.Publish(bus.Event{
			WorkspaceID: s.wsID,
			Provider:    s.providerID,
			AgentName:   "pipeline:" + s.layerID,
			RunID:       s.runID,
			SpanID:      s.spanID,
			Subagent:    s.agentProfile,
			Type:        bus.EventTask,
			Message:     wtRes.Message,
		})
	} else if wtErr != nil {
		// Graceful fallback to repoDir (e.g. non-git directory)
		e.bus.Publish(bus.Event{
			WorkspaceID: s.wsID,
			Provider:    s.providerID,
			AgentName:   "pipeline:" + s.layerID,
			RunID:       s.runID,
			SpanID:      s.spanID,
			Subagent:    s.agentProfile,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Worktree-Fallback auf %s (%v)", s.repoDir, wtErr),
		})
	}
	return execDir, usingWorktree
}

func (e *Engine) prepareLayerBranchAndBaseline(ctx context.Context, rt *runRuntime, execDir string, usingWorktree bool, s layerRunSetup) (string, map[string]string) {
	if !usingWorktree && !s.isReadOnly && s.layerCfg.AutoBranchPrefix != "" && s.branchFn != nil {
		brRes, brErr := s.branchFn(ctx, execDir, s.layerCfg.AutoBranchPrefix, s.runID+"-"+s.layerID)
		e.mu.Lock()
		s.le.Branch = brRes.Branch
		s.le.DirtyWarning = brRes.DirtyWarning
		if brRes.DirtyWarning {
			rt.run.History = append(rt.run.History, TransitionRecord{
				Timestamp: time.Now().UTC(),
				LayerID:   s.layerID,
				State:     StateRunning,
				Message:   brRes.Message,
			})
		}
		e.persistRunLocked(rt)
		e.mu.Unlock()
		if brErr != nil {
			e.bus.Publish(bus.Event{
				WorkspaceID: s.wsID,
				Provider:    s.providerID,
				AgentName:   "pipeline:" + s.layerID,
				RunID:       s.runID,
				SpanID:      s.spanID,
				Subagent:    s.agentProfile,
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Git Auto-Branch Warnung (%s): %v", s.layerCfg.Name, brErr),
			})
		} else if brRes.Message != "" {
			e.bus.Publish(bus.Event{
				WorkspaceID: s.wsID,
				Provider:    s.providerID,
				AgentName:   "pipeline:" + s.layerID,
				RunID:       s.runID,
				SpanID:      s.spanID,
				Subagent:    s.agentProfile,
				Type:        bus.EventTask,
				Message:     brRes.Message,
			})
		}
	}

	// Capture base ref for post-run committed diff-gate (baseBranch for worktrees, or pre-run HEAD SHA otherwise)
	e.mu.RLock()
	baseRef := strings.TrimSpace(s.le.BaseBranch)
	usingWT := s.le.UsingWorktree
	e.mu.RUnlock()
	if !usingWT || baseRef == "" {
		if sha := captureHeadSHA(ctx, execDir); sha != "" {
			baseRef = sha
		}
	}

	// 3. Remove any stale state/done_<layer>.md before starting fresh ephemeral session
	if execDir != "" && !s.isReadOnly {
		_ = os.Remove(DoneFilePath(execDir, s.layerID))
	}

	// Capture git baseline if Read-Only mode is enforced for this layer
	var readOnlyBefore map[string]string
	if s.isReadOnly && execDir != "" {
		readOnlyBefore = snapshotPipelineDirtyFiles(execDir)
	}
	return baseRef, readOnlyBefore
}

func (e *Engine) buildLayerPrompt(rt *runRuntime, execDir string, s layerRunSetup) (string, []string) {
	pol, polErr := e.store.GetPolicy(s.wsID)
	if polErr != nil {
		pol = config.DefaultPolicy()
	}
	e.mu.RLock()
	sshStore := e.sshStore
	memStore := e.memoryStore
	e.mu.RUnlock()
	memBlock := ""
	if memStore != nil {
		memBlock = memStore.RenderRelevantPromptBlock(s.wsID, s.ticket, 3000)
	}
	if memBlock == "" {
		memBlock = config.RenderMemoryPromptBlock(rt.workspace.Path)
	}
	sshBlock := ""
	if sshStore != nil {
		groups := s.layerCfg.SSHGroups
		if len(groups) == 0 && len(rt.workspace.Layers) <= 1 {
			groups = rt.workspace.SSHGroups
		}
		if len(groups) > 0 {
			sshBlock = sshStore.RenderAgentSSHContext(groups, s.wsID, s.layerID)
		}
	}
	personaBlock := ""
	var allowedTools []string
	if s.subagentSpec != nil {
		personaBlock = config.RenderSubagentPromptBlock(execDir, *s.subagentSpec, 3500)
		allowedTools = append([]string(nil), s.subagentSpec.AllowedMCPTools...)
	}

	e.mu.RLock()
	priorAnswers := append([]HumanAnswerRecord(nil), rt.run.HumanAnswers...)
	retryCount := s.le.RetryCount
	visitCnt := rt.visitCount[s.layerID]
	isHubOrchestrator := isOrchestratorRole(s.layerCfg.Role) && len(rt.workspace.Layers) > 1
	var hubRunSnap *PipelineRun
	var multiRepoMapBlock string
	isHubMediation := s.inputCtx.UpstreamRequest != "" || s.inputCtx.UpstreamResult != ""
	if isHubOrchestrator {
		hubRunSnap = cloneRun(rt.run)
		if !isHubMediation {
			for _, fr := range rt.resumeStack {
				if fr.TargetLayerID == s.layerID {
					isHubMediation = true
					break
				}
			}
		}
	} else if len(rt.workspace.Layers) > 1 {
		multiRepoMapBlock = buildMultiRepoSiblingContextLocked(rt, s.layerID)
	}
	e.mu.RUnlock()
	if len(priorAnswers) > 0 {
		s.inputCtx.PriorAnswers = priorAnswers
	}
	if !s.isReadOnly && (retryCount > 0 || visitCnt > 1 || len(priorAnswers) > 0 || s.inputCtx.PriorErrorReason != "" || s.inputCtx.ContinuationNote != "") {
		s.inputCtx.WorktreeResumeSummary = buildWorktreeResumeSnapshot(execDir)
	}

	prompt := buildEphemeralPrompt(s.layerCfg, s.ticket, pol, personaBlock, memBlock, sshBlock, s.plannedTask, s.inputCtx)
	if isHubOrchestrator {
		if hubBlock := buildSteuererHubPromptContext(rt.workspace, s.layerCfg, hubRunSnap, isHubMediation); hubBlock != "" {
			prompt = hubBlock + "\n\n" + prompt
		}
	} else {
		var focusFiles []string
		if s.plannedTask != nil {
			focusFiles = s.plannedTask.FocusFiles
		}
		if graphBlock := buildSmartGraphContext(execDir, s.ticket, focusFiles); graphBlock != "" {
			prompt = graphBlock + "\n" + prompt
		}
		if multiRepoMapBlock != "" {
			prompt = multiRepoMapBlock + "\n\n" + prompt
		}
		if isoNotice := buildSpokeIsolationNotice(rt.workspace, s.layerCfg); isoNotice != "" {
			prompt = isoNotice + "\n\n" + prompt
		}
	}
	return prompt, allowedTools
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
