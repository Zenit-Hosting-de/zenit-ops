package runner

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// Enqueue submits a new job for a workspace. If the workspace is idle, execution begins immediately;
// otherwise the job waits in the workspace's FIFO queue.
func (r *Runner) Enqueue(ws config.Workspace, providerID, mode, prompt, agentName string) (*Job, error) {
	return r.EnqueueWithOptions(ws, EnqueueOptions{
		Provider:  providerID,
		Mode:      mode,
		Prompt:    prompt,
		AgentName: agentName,
	})
}

// EnqueueWithOptions submits a job with optional model, effort, subagent persona, layer, timeout, trace, and task attribution metadata.
func (r *Runner) EnqueueWithOptions(ws config.Workspace, opts EnqueueOptions) (*Job, error) {
	providerID := strings.TrimSpace(opts.Provider)
	mode := strings.TrimSpace(opts.Mode)
	prompt := opts.Prompt
	agentName := strings.TrimSpace(opts.AgentName)
	subagentRef := strings.TrimSpace(opts.Subagent)
	accessMode := strings.ToLower(strings.TrimSpace(opts.Access))
	model := strings.TrimSpace(opts.Model)
	effort := strings.TrimSpace(opts.Effort)
	layerID := strings.TrimSpace(opts.LayerID)
	timeoutSec := opts.TimeoutSec
	allowedTools := append([]string(nil), opts.AllowedTools...)
	taskSummary := strings.TrimSpace(opts.TaskSummary)
	if taskSummary == "" {
		taskSummary = strings.TrimSpace(prompt)
	}

	// Determine canonical workspace root and resolve opts.LayerID to its layer directory
	// if ws.Path has not already been narrowed by the caller (e.g. isolated worktree sandbox).
	workDir := ws.Path
	wsRootPath := ws.Path
	var storedWS config.Workspace
	hasStoredWS := false
	if r.store != nil && strings.TrimSpace(ws.ID) != "" {
		if loaded, ok := r.store.GetWorkspace(ws.ID); ok {
			storedWS = loaded
			hasStoredWS = true
			if strings.TrimSpace(loaded.Path) != "" {
				wsRootPath = loaded.Path
			}
		}
	}

	var matchedLayer *config.LayerConfig
	if layerID != "" {
		layers := ws.Layers
		if len(layers) == 0 && hasStoredWS {
			layers = storedWS.Layers
		}
		for i := range layers {
			if layers[i].ID == layerID {
				cp := layers[i]
				matchedLayer = &cp
				break
			}
		}
		alreadyNarrowed := hasStoredWS && strings.TrimSpace(storedWS.Path) != "" &&
			filepath.Clean(strings.TrimSpace(ws.Path)) != filepath.Clean(strings.TrimSpace(storedWS.Path))
		if matchedLayer != nil && !alreadyNarrowed {
			if resolved := config.ResolveLayerPath(wsRootPath, matchedLayer.Path, matchedLayer.Role); resolved != "" {
				workDir = resolved
			}
		}
	}

	// Resolve declarative subagent persona from passed spec or .agent/agents/*.md
	// (checking workDir first, then workspace root fallback for cross-layer subagents).
	var subagentSpec *config.SubagentSpec
	if opts.SubagentSpec != nil {
		cp := *opts.SubagentSpec
		subagentSpec = &cp
		if subagentRef == "" {
			subagentRef = cp.ID
		}
	} else {
		lookupRef := subagentRef
		if lookupRef == "" && mode == "verifier" {
			lookupRef = "verifier"
		}
		if lookupRef != "" {
			if sp, ok := config.LoadSubagent(workDir, lookupRef); ok {
				subagentSpec = &sp
				subagentRef = sp.ID
			} else if wsRootPath != "" && wsRootPath != workDir {
				if sp, ok := config.LoadSubagent(wsRootPath, lookupRef); ok {
					subagentSpec = &sp
					subagentRef = sp.ID
				}
			}
		}
	}

	if subagentSpec != nil {
		if providerID == "" && subagentSpec.Provider != "" {
			providerID = subagentSpec.Provider
		}
		if model == "" && subagentSpec.Model != "" {
			model = subagentSpec.Model
		}
		if effort == "" && subagentSpec.Effort != "" {
			effort = subagentSpec.Effort
		}
		if accessMode == "" && subagentSpec.Access != "" {
			accessMode = subagentSpec.Access
		}
		if timeoutSec <= 0 && subagentSpec.TimeoutSec > 0 {
			timeoutSec = subagentSpec.TimeoutSec
		}
		if len(allowedTools) == 0 && len(subagentSpec.AllowedMCPTools) > 0 {
			allowedTools = append([]string(nil), subagentSpec.AllowedMCPTools...)
		}
	}

	if providerID == "" && matchedLayer != nil && strings.TrimSpace(matchedLayer.Provider) != "" {
		providerID = strings.TrimSpace(matchedLayer.Provider)
	}
	if providerID == "" {
		providerID = ws.DefaultProvider
	}
	if strings.TrimSpace(providerID) == "" {
		providerID = r.store.Snapshot().DefaultProvider
	}
	if _, ok := r.registry.Get(providerID); !ok {
		return nil, fmt.Errorf("unknown provider: %s", providerID)
	}

	if agentName == "" {
		switch {
		case subagentRef != "":
			agentName = "subagent:" + subagentRef
		case mode == "verifier":
			agentName = "master->verifier"
		default:
			agentName = "master"
		}
	}
	if mode == "" {
		if subagentRef != "" {
			mode = "subagent"
		} else {
			mode = "chat"
		}
	}

	// Budget Guardian check (75% warning / 95% auto-pause)
	allowed, budgetSt := r.guardian.AllowRun(providerID)
	if !allowed {
		lane := r.getLane(ws.ID, workDir)
		lane.mu.Lock()
		lane.blocked = true
		lane.blockReason = budgetSt.Reason
		lane.mu.Unlock()

		now := time.Now().UTC()
		blockedJob := Job{
			ID:            newJobID(),
			WorkspaceID:   ws.ID,
			WorkspacePath: workDir,
			Provider:      providerID,
			Model:         model,
			Effort:        effort,
			AgentName:     agentName,
			Subagent:      subagentRef,
			Access:        accessMode,
			LayerID:       layerID,
			Mode:          mode,
			Prompt:        prompt,
			RawPrompt:     prompt,
			Context:       cloneContextOptions(opts.Context),
			TaskSummary:   taskSummary,
			RunID:         strings.TrimSpace(opts.RunID),
			SpanID:        strings.TrimSpace(opts.SpanID),
			ParentSpanID:  strings.TrimSpace(opts.ParentSpanID),
			Status:        JobFailed,
			Error:         budgetSt.Reason,
			CreatedAt:     now,
			FinishedAt:    now,
		}
		r.RecordJobHistory(blockedJob)
		r.notifyJobLifecycle(blockedJob)

		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerID,
			AgentName:   "budget-guardian",
			RunID:       opts.RunID,
			Type:        bus.EventError,
			Message:     budgetSt.Reason,
			Data:        map[string]any{"budget": budgetSt, "jobId": blockedJob.ID},
		})
		return nil, errors.New(budgetSt.Reason)
	}
	if budgetSt.Warning {
		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerID,
			AgentName:   "budget-guardian",
			RunID:       opts.RunID,
			Type:        bus.EventMetric,
			Message:     budgetSt.Reason,
			Data:        map[string]any{"budget": budgetSt},
		})
	}

	rawPrompt := prompt
	capturedContext := cloneContextOptions(opts.Context)

	pol, err := r.store.GetPolicy(ws.ID)
	if err != nil {
		pol = config.DefaultPolicy()
	}
	var fullPrompt string
	if boolOrTrue(opts.Context.IncludePolicies) {
		fullPrompt = buildSPOCPrompt(pol, mode, prompt)
	} else {
		fullPrompt = prompt
	}
	if subagentSpec != nil {
		personaDir := workDir
		if workDir != wsRootPath && wsRootPath != "" {
			if rules, rErr := config.ListRuleFiles(workDir); rErr != nil || len(rules) == 0 {
				personaDir = wsRootPath
			}
		}
		if personaBlock := config.RenderSubagentPromptBlock(personaDir, *subagentSpec, 4000); personaBlock != "" {
			fullPrompt = personaBlock + "\n\n" + fullPrompt
		}
	}
	r.mu.Lock()
	sshStore := r.sshStore
	memStore := r.memoryStore
	r.mu.Unlock()
	if boolOrTrue(opts.Context.IncludeMemory) {
		memBlock := ""
		if memStore != nil {
			memBlock = memStore.RenderRelevantPromptBlock(ws.ID, prompt, 3000)
		}
		if memBlock == "" {
			memBlock = config.RenderMemoryPromptBlock(workDir)
		}
		if memBlock == "" && wsRootPath != "" && wsRootPath != workDir {
			memBlock = config.RenderMemoryPromptBlock(wsRootPath)
		}
		if memBlock != "" {
			fullPrompt = memBlock + "\n" + fullPrompt
		}
	}
	if boolOrTrue(opts.Context.IncludeSSH) && sshStore != nil {
		sshGroups := ws.SSHGroups
		if matchedLayer != nil && len(matchedLayer.SSHGroups) > 0 {
			sshGroups = matchedLayer.SSHGroups
		}
		if len(sshGroups) > 0 {
			if sshBlock := sshStore.RenderAgentSSHContext(sshGroups, ws.ID, layerID); sshBlock != "" {
				fullPrompt = sshBlock + "\n" + fullPrompt
			}
		}
	}
	if boolOrTrue(opts.Context.IncludeGraph) {
		if graphBlock := codegraph.RenderPromptGraphBlock(workDir, prompt, 1800); graphBlock != "" {
			fullPrompt = graphBlock + "\n" + fullPrompt
		}
	}
	if mode != "handoff" {
		isReadOnlyJob := strings.EqualFold(accessMode, config.AccessReadOnly) || strings.EqualFold(mode, "verifier")
		_, _ = r.maybeAutoHandoff(ws, model, !isReadOnlyJob)
	}
	contextChars := len(fullPrompt) - len(prompt)
	var contextTokens int64
	if contextChars > 0 {
		contextTokens = int64((contextChars + 3) / 4)
	}

	jobID := newJobID()
	spanID := strings.TrimSpace(opts.SpanID)
	if spanID == "" {
		spanID = "span-" + strings.TrimPrefix(jobID, "job-")
	}
	runID := strings.TrimSpace(opts.RunID)
	if runID == "" {
		runID = jobID
	}

	job := &Job{
		ID:            jobID,
		WorkspaceID:   ws.ID,
		WorkspacePath: workDir,
		Provider:      providerID,
		Model:         model,
		Effort:        effort,
		AgentName:     agentName,
		Subagent:      subagentRef,
		Access:        accessMode,
		LayerID:       layerID,
		Mode:          mode,
		Prompt:        fullPrompt,
		RawPrompt:     rawPrompt,
		Context:       capturedContext,
		TaskSummary:   taskSummary,
		ContextTokens: contextTokens,
		TimeoutSec:    timeoutSec,
		RunID:         runID,
		SpanID:        spanID,
		ParentSpanID:  strings.TrimSpace(opts.ParentSpanID),
		AllowedTools:  allowedTools,
		Status:        JobQueued,
		CreatedAt:     time.Now().UTC(),
	}

	trackerEntry := &jobTrackerEntry{
		job:  *job,
		done: make(chan struct{}),
	}
	r.mu.Lock()
	r.jobs[job.ID] = trackerEntry
	if len(r.jobs) > 250 {
		// Opportunistically prune finished jobs to keep memory bounded.
	pruneLoop:
		for id, e := range r.jobs {
			if id == job.ID {
				continue
			}
			select {
			case <-e.done:
				delete(r.jobs, id)
				if len(r.jobs) <= 200 {
					break pruneLoop
				}
			default:
			}
		}
	}
	r.mu.Unlock()

	lane := r.getLane(ws.ID, workDir)
	lane.mu.Lock()
	lane.blocked = false
	lane.blockReason = ""
	lane.queue = append(lane.queue, job)
	shouldStart := !lane.workerBusy
	if shouldStart {
		lane.workerBusy = true
	}
	queuePos := len(lane.queue)
	cp := *job
	lane.mu.Unlock()

	r.bus.Publish(bus.Event{
		WorkspaceID:  ws.ID,
		Provider:     providerID,
		AgentName:    "user",
		RunID:        cp.RunID,
		SpanID:       cp.SpanID,
		ParentSpanID: cp.ParentSpanID,
		Subagent:     cp.Subagent,
		Type:         bus.EventChat,
		Message:      prompt,
		Data:         map[string]any{"jobId": cp.ID, "mode": mode, "queuePosition": queuePos, "subagent": cp.Subagent},
	})

	if shouldStart {
		r.laneWG.Add(1)
		go r.processLane(ws.ID, lane)
	} else {
		r.bus.Publish(bus.Event{
			WorkspaceID:  ws.ID,
			Provider:     providerID,
			AgentName:    "runner",
			RunID:        cp.RunID,
			SpanID:       cp.SpanID,
			ParentSpanID: cp.ParentSpanID,
			Subagent:     cp.Subagent,
			Type:         bus.EventTask,
			Message:      fmt.Sprintf("Auftrag %s in Warteschlange eingereiht (Position %d)", cp.ID, queuePos),
			Data:         map[string]any{"jobId": cp.ID, "queuePosition": queuePos},
		})
	}

	return &cp, nil
}

func buildSPOCPrompt(policy config.PolicyConfig, mode, userPrompt string) string {
	preamble := config.RenderPolicyPromptBlock(policy) + "\n"
	switch mode {
	case "round":
		if strings.TrimSpace(userPrompt) == "" {
			userPrompt = "Lies HANDOFF.md, CONTRACTS.md und AGENTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md."
		}
		return preamble + "[MODE: ROUND]\n" + userPrompt
	case "verifier":
		if strings.TrimSpace(userPrompt) == "" {
			userPrompt = "Prüfe als Verifier Build, Tests, git status/diff und Einhaltung von CONTRACTS.md. Liefere einen strukturierten PASS/FAIL Bericht an den Master."
		}
		return preamble + "[MODE: VERIFIER]\n" + userPrompt
	case "new_round":
		if strings.TrimSpace(userPrompt) == "" {
			userPrompt = "Bereite eine neue Arbeitsrunde vor: fasse den aktuellen Git- und HANDOFF.md-Stand zusammen und schlage die nächsten konkreten Schritte vor."
		}
		return preamble + "[MODE: NEW_ROUND]\n" + userPrompt
	default:
		return preamble + userPrompt
	}
}
