package autopilot

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

const defaultTickInterval = 5 * time.Second

// Engine runs the autonomous Goal & Backlog execution loop, coordinating persisted Goals,
// Kanban tasks, and the Multi-Layer Pipeline Engine.
type Engine struct {
	store        *Store
	wsStore      *config.Store
	taskStore    *tasks.Store
	pipeEngine   *pipeline.Engine
	bus          *bus.Bus
	notifyCh     chan string
	stopCh       chan struct{}
	tickInterval time.Duration

	mu       sync.Mutex
	started  bool
	stopped  bool
	wg       sync.WaitGroup
	wsTickMu sync.Map // map[string]*sync.Mutex
}

// NewEngine creates a new Autopilot Engine backed by <dataDir>/autopilot.
func NewEngine(
	dataDir string,
	wsStore *config.Store,
	taskStore *tasks.Store,
	pipeEngine *pipeline.Engine,
	eventBus *bus.Bus,
) (*Engine, error) {
	store, err := NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	return &Engine{
		store:        store,
		wsStore:      wsStore,
		taskStore:    taskStore,
		pipeEngine:   pipeEngine,
		bus:          eventBus,
		notifyCh:     make(chan string, 64),
		stopCh:       make(chan struct{}),
		tickInterval: defaultTickInterval,
	}, nil
}

// Start launches the background Autopilot loop (5s periodic tick + instant workspace wakeups).
// Safe to call multiple times; subsequent calls are no-ops.
func (e *Engine) Start() {
	e.mu.Lock()
	if e.started || e.stopped {
		e.mu.Unlock()
		return
	}
	e.started = true
	interval := e.tickInterval
	if interval <= 0 {
		interval = defaultTickInterval
	}
	e.wg.Add(1)
	e.mu.Unlock()

	go func() {
		defer e.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-e.stopCh:
				return
			case wsID := <-e.notifyCh:
				if strings.TrimSpace(wsID) != "" {
					e.TickWorkspace(wsID)
				}
			case <-ticker.C:
				e.tickAllWorkspaces()
			}
		}
	}()
}

// Stop gracefully shuts down the background Autopilot loop and waits for it to exit.
func (e *Engine) Stop() {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.stopped = true
	close(e.stopCh)
	e.mu.Unlock()
	e.wg.Wait()
}

// NotifyWorkspace triggers an immediate non-blocking wakeup for wsID on the background loop.
func (e *Engine) NotifyWorkspace(wsID string) {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return
	}
	select {
	case e.notifyCh <- wsID:
	default:
	}
}

func (e *Engine) tickAllWorkspaces() {
	if e.wsStore == nil {
		return
	}
	for _, ws := range e.wsStore.ListWorkspaces() {
		select {
		case <-e.stopCh:
			return
		default:
		}
		e.TickWorkspace(ws.ID)
	}
}

func (e *Engine) lockWorkspaceTick(wsID string) func() {
	v, _ := e.wsTickMu.LoadOrStore(wsID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// ComputeGoalProgress calculates live Kanban task progress for a goal.
func (e *Engine) ComputeGoalProgress(wsID, goalID string) GoalProgress {
	if e.taskStore == nil {
		return GoalProgress{}
	}
	list := e.taskStore.ListByGoal(wsID, goalID)
	p := GoalProgress{
		TotalTasks: len(list),
	}
	for _, t := range list {
		switch t.Status {
		case tasks.StatusDone:
			p.CompletedTasks++
		case tasks.StatusReview:
			p.ReviewTasks++
		case tasks.StatusInProgress:
			p.InProgressTasks++
		default:
			p.BacklogTasks++
		}
	}
	if p.TotalTasks > 0 {
		// Completed and review tasks both represent pipeline-finished work.
		doneCount := p.CompletedTasks + p.ReviewTasks
		p.Percent = (doneCount * 100) / p.TotalTasks
	}
	return p
}

// TickWorkspace evaluates goal progress, completes finished goals, and dispatches ready tasks
// up to the workspace's concurrency limit when Autopilot is enabled or an active goal exists.
func (e *Engine) TickWorkspace(wsID string) TickResult {
	wsID = strings.TrimSpace(wsID)
	res := TickResult{
		WorkspaceID: wsID,
		Started:     []string{},
		RunIDs:      []string{},
	}
	if wsID == "" || e.wsStore == nil || e.taskStore == nil {
		res.Message = "Autopilot nicht vollständig initialisiert"
		return res
	}

	unlock := e.lockWorkspaceTick(wsID)
	defer unlock()

	ws, ok := e.wsStore.GetWorkspace(wsID)
	if !ok {
		res.Message = fmt.Sprintf("Workspace %q nicht gefunden", wsID)
		return res
	}

	cfg := e.store.GetConfig(wsID)
	goals := e.store.ListGoals(wsID)
	now := time.Now().UTC()

	// 1. Recompute goal progresses and mark completed active goals.
	activeGoals := make([]Goal, 0)
	goalByID := make(map[string]Goal, len(goals))
	for i := range goals {
		g := goals[i]
		g.Progress = e.ComputeGoalProgress(wsID, g.ID)
		if g.Status == GoalActive && g.Progress.TotalTasks > 0 && (g.Progress.CompletedTasks+g.Progress.ReviewTasks) == g.Progress.TotalTasks {
			completedStatus := GoalCompleted
			completedAt := now
			if updated, err := e.store.UpdateGoal(wsID, g.ID, GoalPatch{
				Status:      &completedStatus,
				CompletedAt: &completedAt,
			}); err == nil {
				g = updated
				g.Progress = e.ComputeGoalProgress(wsID, g.ID)
			} else {
				g.Status = GoalCompleted
				g.CompletedAt = &completedAt
			}
			e.publishEvent(bus.Event{
				WorkspaceID: wsID,
				Provider:    "autopilot",
				AgentName:   "autopilot",
				Type:        bus.EventHandoff,
				Message:     fmt.Sprintf("Autopilot-Ziel abgeschlossen: %s (%d/%d Tasks)", g.Title, g.Progress.TotalTasks, g.Progress.TotalTasks),
				Data: map[string]any{
					"goalId":   g.ID,
					"status":   g.Status,
					"progress": g.Progress,
				},
			})
		}
		goals[i] = g
		goalByID[g.ID] = g
		if g.Status == GoalActive {
			activeGoals = append(activeGoals, g)
		}
	}

	// 1b. Reconcile orphaned or shutdown-aborted in_progress tasks so restarts never leave
	// tasks stuck permanently in "In Arbeit" blocking dependent backlog tasks.
	allTasks := e.taskStore.List(wsID)
	var allRuns []*pipeline.PipelineRun
	runsByID := make(map[string]*pipeline.PipelineRun)
	if e.pipeEngine != nil {
		allRuns = e.pipeEngine.ListRuns(wsID)
		for _, r := range allRuns {
			if r != nil {
				runsByID[r.ID] = r
			}
		}
		if e.reconcileOrphanedInProgressTasks(wsID, allTasks, runsByID, goalByID, now) > 0 {
			allTasks = e.taskStore.List(wsID)
		}
	}

	// Count queued backlog tasks for observability.
	for _, t := range allTasks {
		if t.Status == tasks.StatusBacklog {
			res.QueuedTasks++
		}
	}

	// Build task lookup by PipelineRunID so stale blocked runs for already-completed tasks
	// never starve concurrency slots.
	taskByRunID := make(map[string]tasks.Task, len(allTasks))
	for _, t := range allTasks {
		if strings.TrimSpace(t.PipelineRunID) != "" {
			taskByRunID[t.PipelineRunID] = t
		}
	}

	// 2. Auto-recover budget-blocked runs once budget limits are lifted, and count active runs.
	activeRuns := 0
	if e.pipeEngine != nil {
		for _, r := range allRuns {
			if r == nil {
				continue
			}
			if r.Status == pipeline.RunBlocked {
				if linked, ok := taskByRunID[r.ID]; ok && (linked.Status == tasks.StatusDone || linked.Status == tasks.StatusReview) {
					continue
				}
				if (cfg.Enabled || len(activeGoals) > 0) && e.pipeEngine.CanResumeBudgetBlocked(r.ID) {
					if resumed, err := e.pipeEngine.ResumeRun(ws, r.ID); err == nil && resumed != nil {
						r = resumed
						e.publishEvent(bus.Event{
							WorkspaceID: wsID,
							Provider:    "autopilot",
							AgentName:   "autopilot",
							RunID:       r.ID,
							Type:        bus.EventTask,
							Message:     fmt.Sprintf("Autopilot setzt zuvor budget-blockierten Run %s automatisch fort", r.ID),
						})
					}
				}
			}
			switch r.Status {
			case pipeline.RunRunning, pipeline.RunAwaitingApproval:
				activeRuns++
			case pipeline.RunBlocked:
				// Stale blocked runs (>30m without progress and not budget-resumable)
				// must not permanently starve concurrency slots for independent tasks.
				if r.UpdatedAt.IsZero() || now.Sub(r.UpdatedAt) <= 30*time.Minute {
					activeRuns++
				}
			}
		}
	}
	res.ActiveRuns = activeRuns

	// 3. Determine if we should dispatch anything.
	shouldDispatch := cfg.Enabled || len(activeGoals) > 0
	if !shouldDispatch {
		res.Message = "Autopilot pausiert und keine aktiven Ziele"
		return res
	}

	maxConcurrent := cfg.MaxConcurrentPipelines
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	for _, g := range activeGoals {
		if g.MaxConcurrentRuns > maxConcurrent {
			maxConcurrent = g.MaxConcurrentRuns
		}
	}
	if maxConcurrent > 10 {
		maxConcurrent = 10
	}

	// Sort active goals by priority descending, then CreatedAt ascending (oldest first).
	sort.Slice(activeGoals, func(i, j int) bool {
		wi, wj := priorityWeight(activeGoals[i].Priority), priorityWeight(activeGoals[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !activeGoals[i].CreatedAt.Equal(activeGoals[j].CreatedAt) {
			return activeGoals[i].CreatedAt.Before(activeGoals[j].CreatedAt)
		}
		return activeGoals[i].ID < activeGoals[j].ID
	})

	cfgDirty := false
	tickAt := now
	cfg.LastTickAt = &tickAt
	cfgDirty = true

	if e.pipeEngine == nil {
		res.Message = "Pipeline-Engine nicht verfügbar"
		e.saveTickStatus(wsID, cfg)
		return res
	}

	for activeRuns < maxConcurrent {
		task, goalPtr, found := e.pickNextTask(wsID, activeGoals, cfg.Enabled)
		if !found {
			break
		}

		req, err := e.buildStartRequest(ws, task, goalPtr, cfg)
		if err != nil {
			cfg.LastError = err.Error()
			res.Message = err.Error()
			break
		}

		run, err := e.pipeEngine.StartRun(ws, req)
		if err != nil {
			cfg.LastError = err.Error()
			res.Message = fmt.Sprintf("Pipeline-Start fehlgeschlagen: %v", err)
			break
		}

		inProg := tasks.StatusInProgress
		runID := run.ID
		emptyErr := ""
		updatedTask, updateErr := e.taskStore.Update(wsID, task.ID, tasks.TaskPatch{
			Status:        &inProg,
			PipelineRunID: &runID,
			LastError:     &emptyErr,
		})
		if updateErr != nil {
			updatedTask = task
			updatedTask.Status = tasks.StatusInProgress
			updatedTask.PipelineRunID = run.ID
		}

		activeRuns++
		res.ActiveRuns = activeRuns
		res.Started = append(res.Started, task.ID)
		res.RunIDs = append(res.RunIDs, run.ID)
		cfg.LastError = ""
		cfg.LastAction = fmt.Sprintf("Task %q gestartet (Run %s)", task.Title, run.ID)

		e.publishEvent(bus.Event{
			WorkspaceID: wsID,
			Provider:    "autopilot",
			AgentName:   "autopilot",
			RunID:       run.ID,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Autopilot startet Task %q (Run %s)", task.Title, run.ID),
			Data: map[string]any{
				"taskId":        updatedTask.ID,
				"goalId":        updatedTask.GoalID,
				"pipelineRunId": run.ID,
				"status":        updatedTask.Status,
			},
		})
	}

	if cfgDirty {
		e.saveTickStatus(wsID, cfg)
	}

	if res.Message == "" {
		if len(res.Started) > 0 {
			res.Message = fmt.Sprintf("%d Task(s) gestartet", len(res.Started))
		} else if activeRuns >= maxConcurrent {
			res.Message = fmt.Sprintf("Ausgelastet (%d/%d aktive Pipelines)", activeRuns, maxConcurrent)
		} else {
			res.Message = "Keine startbereiten Tasks in der Warteschlange"
		}
	}
	return res
}

func isServerShutdownAbort(run *pipeline.PipelineRun) bool {
	if run == nil {
		return false
	}
	combined := strings.ToLower(strings.TrimSpace(run.AbortReason) + " " + extractRunError(run))
	return strings.Contains(combined, "server-shutdown") ||
		strings.Contains(combined, "graceful shutdown") ||
		strings.Contains(combined, "server wird beendet") ||
		strings.Contains(combined, "vor neustart beendet") ||
		strings.Contains(combined, "server-neustart")
}

func (e *Engine) reconcileOrphanedInProgressTasks(
	wsID string,
	allTasks []tasks.Task,
	runsByID map[string]*pipeline.PipelineRun,
	goalByID map[string]Goal,
	now time.Time,
) int {
	const orphanGrace = 2 * time.Minute
	healed := 0
	for _, t := range allTasks {
		if t.Status != tasks.StatusInProgress {
			continue
		}
		runID := strings.TrimSpace(t.PipelineRunID)
		if runID == "" {
			// Task is in_progress without any linked pipeline run (orphaned).
			if t.LastError != "" || (!t.UpdatedAt.IsZero() && now.Sub(t.UpdatedAt) < orphanGrace) {
				continue
			}
			backlog := tasks.StatusBacklog
			msg := "Autopilot: Verwaister Task ohne aktiven Pipeline-Run zurück in Backlog gesetzt"
			if _, err := e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
				Status:    &backlog,
				LastError: &msg,
			}); err == nil {
				healed++
				e.publishEvent(bus.Event{
					WorkspaceID: wsID,
					Provider:    "autopilot",
					AgentName:   "autopilot",
					Type:        bus.EventTask,
					Message:     fmt.Sprintf("Autopilot: Verwaister Task %q ohne Pipeline-Run zurück in Backlog gesetzt", t.Title),
					Data: map[string]any{
						"taskId": t.ID,
						"status": tasks.StatusBacklog,
					},
				})
			}
			continue
		}

		run, exists := runsByID[runID]
		if !exists {
			// LastError marks a task parked after exhausted retries or a manual abort; its run aging out
			// of persistence (or a restart) must not requeue it.
			if t.LastError != "" || (!t.UpdatedAt.IsZero() && now.Sub(t.UpdatedAt) < orphanGrace) {
				continue
			}
			backlog := tasks.StatusBacklog
			emptyRun := ""
			msg := fmt.Sprintf("Autopilot: Verknüpfter Pipeline-Run %s existiert nicht mehr — zurück in Backlog", runID)
			if _, err := e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
				Status:        &backlog,
				PipelineRunID: &emptyRun,
				LastError:     &msg,
			}); err == nil {
				healed++
			}
			continue
		}

		switch run.Status {
		case pipeline.RunDone:
			nextStatus := tasks.StatusReview
			lastErr := ""
			if run.AutoMergeToDevelop && !isChangesRequested(run) {
				var wait bool
				if nextStatus, lastErr, wait = autoMergeTaskOutcome(run); wait {
					// A restart mid-merge leaves "pending" persisted forever; the merge itself times out within minutes.
					if run.FinishedAt.IsZero() || now.Sub(run.FinishedAt) < staleAutoMergeAfter {
						continue
					}
					nextStatus, lastErr = tasks.StatusReview, "Auto-Merge-Ergebnis unbekannt (Neustart während des Merges?) — bitte manuell prüfen"
				}
			}
			if _, err := e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
				Status:    &nextStatus,
				LastError: &lastErr,
			}); err == nil {
				healed++
			}
		case pipeline.RunAborted:
			if !isServerShutdownAbort(run) {
				continue
			}
			backlog := tasks.StatusBacklog
			emptyRun := ""
			msg := fmt.Sprintf("Autopilot: Nach Server-Neustart (Run %s) automatisch wieder in Backlog eingereiht", run.ID)
			if _, err := e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
				Status:        &backlog,
				PipelineRunID: &emptyRun,
				LastError:     &msg,
			}); err == nil {
				healed++
				e.publishEvent(bus.Event{
					WorkspaceID: wsID,
					Provider:    "autopilot",
					AgentName:   "autopilot",
					RunID:       run.ID,
					Type:        bus.EventTask,
					Message:     fmt.Sprintf("Autopilot: Task %q nach Server-Neustart automatisch wieder in Backlog eingereiht", t.Title),
					Data: map[string]any{
						"taskId": t.ID,
						"status": tasks.StatusBacklog,
					},
				})
			}
		case pipeline.RunFailed:
			maxRetries := 1
			if g, ok := goalByID[t.GoalID]; ok {
				maxRetries = g.MaxRetriesPerTask
			}
			if t.AutoRetryCount < maxRetries {
				nextRetry := t.AutoRetryCount + 1
				backlog := tasks.StatusBacklog
				emptyRun := ""
				errMsg := extractRunError(run)
				if _, err := e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status:         &backlog,
					PipelineRunID:  &emptyRun,
					AutoRetryCount: &nextRetry,
					LastError:      &errMsg,
				}); err == nil {
					healed++
				}
			}
		}
	}
	return healed
}

func (e *Engine) pickNextTask(wsID string, activeGoals []Goal, allowStandalone bool) (tasks.Task, *Goal, bool) {
	// 1. Prefer ready tasks from active goals in priority order.
	for i := range activeGoals {
		g := activeGoals[i]
		if t, ok := e.taskStore.FindNextReady(wsID, g.ID); ok {
			cp := g
			return t, &cp, true
		}
	}
	if !allowStandalone {
		return tasks.Task{}, nil, false
	}

	// 2. Fallback: standalone workspace backlog tasks (GoalID == "") when workspace autopilot is enabled.
	all := e.taskStore.List(wsID)
	byID := make(map[string]tasks.Status, len(all))
	for _, t := range all {
		byID[t.ID] = t.Status
	}
	var candidates []tasks.Task
	for _, t := range all {
		if t.Status != tasks.StatusBacklog || t.GoalID != "" {
			continue
		}
		ready := true
		for _, depID := range t.DependsOn {
			depID = strings.TrimSpace(depID)
			if depID == "" || depID == t.ID {
				continue
			}
			if st, exists := byID[depID]; exists && st != tasks.StatusReview && st != tasks.StatusDone {
				ready = false
				break
			}
		}
		if ready {
			candidates = append(candidates, t)
		}
	}
	if len(candidates) == 0 {
		return tasks.Task{}, nil, false
	}
	sort.Slice(candidates, func(i, j int) bool {
		wi, wj := priorityWeight(candidates[i].Priority), priorityWeight(candidates[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0], nil, true
}

func (e *Engine) buildStartRequest(ws config.Workspace, task tasks.Task, goal *Goal, cfg WorkspaceConfig) (pipeline.StartRequest, error) {
	if len(ws.Layers) == 0 {
		return pipeline.StartRequest{}, fmt.Errorf("workspace %q hat keine konfigurierten Pipeline-Layer", ws.ID)
	}

	startLayer := strings.TrimSpace(task.TargetLayer)
	if startLayer == "" {
		startLayer = strings.TrimSpace(cfg.DefaultStartLayer)
	}
	if startLayer != "" && !hasLayer(ws.Layers, startLayer) {
		startLayer = ""
	}
	if startLayer == "" {
		for _, l := range ws.Layers {
			if !isOrchestratorHubLayer(l) {
				startLayer = l.ID
				break
			}
		}
	}
	if startLayer == "" {
		startLayer = ws.Layers[0].ID
	}

	var ticketBuilder strings.Builder
	ticketBuilder.WriteString(task.Title)
	if strings.TrimSpace(task.Description) != "" {
		ticketBuilder.WriteString("\n\n")
		ticketBuilder.WriteString(strings.TrimSpace(task.Description))
	}
	if goal != nil {
		fmt.Fprintf(&ticketBuilder, "\n\n[Autopilot-Ziel: %s (%s)]", goal.Title, goal.ID)
	}

	useWorktrees := cfg.UseWorktrees
	autoPlan := cfg.AutoPlan
	enableVerifier := cfg.EnableVerifier
	autoCreatePRs := cfg.AutoCreatePRs
	autoPRDraft := cfg.AutoPRDraft
	autoMergeToDevelop := cfg.AutoMergeToDevelop
	autoMergeTargetBranch := strings.TrimSpace(cfg.AutoMergeTargetBranch)
	protectedBranches := append([]string(nil), cfg.ProtectedBranches...)
	maxFixLoops := cfg.MaxVerifierFixLoops

	if goal != nil {
		useWorktrees = goal.UseWorktrees
		autoPlan = goal.AutoPlan
		enableVerifier = goal.EnableVerifier
		autoCreatePRs = goal.AutoCreatePRs
		autoPRDraft = goal.AutoPRDraft
		autoMergeToDevelop = goal.AutoMergeToDevelop
		if trimmed := strings.TrimSpace(goal.AutoMergeTargetBranch); trimmed != "" {
			autoMergeTargetBranch = trimmed
		}
		if len(goal.ProtectedBranches) > 0 {
			protectedBranches = append([]string(nil), goal.ProtectedBranches...)
		}
		maxFixLoops = goal.MaxVerifierFixLoops
	}

	return pipeline.StartRequest{
		StartLayer:            startLayer,
		Ticket:                ticketBuilder.String(),
		AutoRetry:             true,
		UseWorktrees:          &useWorktrees,
		AutoPlan:              autoPlan,
		EnableVerifier:        enableVerifier,
		AutoCreatePRs:         autoCreatePRs,
		AutoPRDraft:           autoPRDraft,
		AutoMergeToDevelop:    autoMergeToDevelop,
		AutoMergeTargetBranch: autoMergeTargetBranch,
		ProtectedBranches:     protectedBranches,
		MaxVerifierFixLoops:   maxFixLoops,
	}, nil
}

func hasLayer(layers []config.LayerConfig, id string) bool {
	for _, l := range layers {
		if l.ID == id {
			return true
		}
	}
	return false
}

// OnPipelineUpdate handles terminal pipeline lifecycle callbacks (RunDone, RunFailed, RunAborted).
// It finalizes completed tasks (promoting AutoMergeToDevelop runs to done without overwriting
// already-done tasks), prevents auto-retry loops on manually aborted runs, performs automatic
// retries on RunFailed up to MaxRetriesPerTask, pauses goals/autopilot on exhausted failures
// when configured, and wakes the workspace loop to advance the queue.
func (e *Engine) OnPipelineUpdate(run *pipeline.PipelineRun) {
	if e == nil || run == nil {
		return
	}
	switch run.Status {
	case pipeline.RunDone, pipeline.RunFailed, pipeline.RunAborted:
	default:
		return
	}

	wsID := strings.TrimSpace(run.WorkspaceID)
	if wsID == "" || e.taskStore == nil {
		return
	}

	switch run.Status {
	case pipeline.RunDone:
		changesRequested := isChangesRequested(run)
		allTasks := e.taskStore.List(wsID)
		for _, t := range allTasks {
			if t.PipelineRunID != run.ID {
				continue
			}
			// Never downgrade or overwrite a task that is already marked done.
			if t.Status == tasks.StatusDone {
				continue
			}
			if run.AutoMergeToDevelop && !changesRequested {
				next, lastErr, wait := autoMergeTaskOutcome(run)
				if wait {
					continue
				}
				_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status:    &next,
					LastError: &lastErr,
				})
			} else if t.Status != tasks.StatusReview {
				review := tasks.StatusReview
				_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status: &review,
				})
			}
		}
		e.NotifyWorkspace(wsID)
		return

	case pipeline.RunAborted:
		shutdownAbort := isServerShutdownAbort(run)
		// Manual abort must NEVER trigger an automatic retry or reset the task to backlog.
		// Server-shutdown aborts, however, automatically requeue the task so restarts never leave
		// tasks permanently stuck in "In Arbeit".
		abortMsg := "Pipeline manuell abgebrochen"
		if reason := strings.TrimSpace(run.AbortReason); reason != "" && !strings.EqualFold(reason, abortMsg) {
			abortMsg = fmt.Sprintf("Pipeline manuell abgebrochen (%s)", reason)
		}
		allTasks := e.taskStore.List(wsID)
		for _, t := range allTasks {
			if t.PipelineRunID != run.ID {
				continue
			}
			// Preserve already completed or in-review tasks.
			if t.Status == tasks.StatusDone || t.Status == tasks.StatusReview {
				continue
			}
			if shutdownAbort {
				backlog := tasks.StatusBacklog
				emptyRun := ""
				requeueMsg := "Nach Server-Neustart automatisch wieder in Backlog eingereiht"
				_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status:        &backlog,
					PipelineRunID: &emptyRun,
					LastError:     &requeueMsg,
				})
				e.publishEvent(bus.Event{
					WorkspaceID: wsID,
					Provider:    "autopilot",
					AgentName:   "autopilot",
					RunID:       run.ID,
					Type:        bus.EventTask,
					Message:     fmt.Sprintf("Task %q nach Server-Neustart automatisch wieder in Backlog eingereiht", t.Title),
					Data: map[string]any{
						"taskId": t.ID,
						"goalId": t.GoalID,
						"status": tasks.StatusBacklog,
					},
				})
				continue
			}
			// Keep the task out of backlog (in_progress with LastError) so Autopilot will not
			// immediately re-dispatch it after a manual abort.
			inProg := tasks.StatusInProgress
			_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
				Status:    &inProg,
				LastError: &abortMsg,
			})
			e.publishEvent(bus.Event{
				WorkspaceID: wsID,
				Provider:    "autopilot",
				AgentName:   "autopilot",
				RunID:       run.ID,
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Pipeline %s für Task %q manuell abgebrochen — kein Auto-Retry", run.ID, t.Title),
				Data: map[string]any{
					"taskId":    t.ID,
					"goalId":    t.GoalID,
					"lastError": abortMsg,
				},
			})
		}
		return

	case pipeline.RunFailed:
		errMsg := extractRunError(run)
		allTasks := e.taskStore.List(wsID)
		cfg := e.store.GetConfig(wsID)

		for _, t := range allTasks {
			if t.PipelineRunID != run.ID {
				continue
			}
			if t.Status == tasks.StatusDone || t.Status == tasks.StatusReview {
				continue
			}

			maxRetries := 1
			var goal Goal
			hasGoal := false
			if t.GoalID != "" {
				if g, ok := e.store.GetGoal(wsID, t.GoalID); ok {
					goal = g
					hasGoal = true
					maxRetries = g.MaxRetriesPerTask
				}
			}

			if t.AutoRetryCount < maxRetries {
				nextRetry := t.AutoRetryCount + 1
				backlog := tasks.StatusBacklog
				emptyRun := ""
				_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status:         &backlog,
					PipelineRunID:  &emptyRun,
					AutoRetryCount: &nextRetry,
					LastError:      &errMsg,
				})
				e.publishEvent(bus.Event{
					WorkspaceID: wsID,
					Provider:    "autopilot",
					AgentName:   "autopilot",
					RunID:       run.ID,
					Type:        bus.EventTask,
					Message:     fmt.Sprintf("Autopilot plant Auto-Retry #%d/%d für Task %q nach Fehler: %s", nextRetry, maxRetries, t.Title, errMsg),
					Data: map[string]any{
						"taskId":         t.ID,
						"goalId":         t.GoalID,
						"autoRetryCount": nextRetry,
						"lastError":      errMsg,
					},
				})
			} else {
				// The lifecycle hook already moved the task to backlog; take it out of the ready set like a manual abort.
				inProg := tasks.StatusInProgress
				_, _ = e.taskStore.Update(wsID, t.ID, tasks.TaskPatch{
					Status:    &inProg,
					LastError: &errMsg,
				})
				if hasGoal && goal.StopOnFailure && goal.Status == GoalActive {
					paused := GoalPaused
					_, _ = e.store.UpdateGoal(wsID, goal.ID, GoalPatch{
						Status: &paused,
					})
					e.publishEvent(bus.Event{
						WorkspaceID: wsID,
						Provider:    "autopilot",
						AgentName:   "autopilot",
						RunID:       run.ID,
						Type:        bus.EventHandoff,
						Message:     fmt.Sprintf("Autopilot-Ziel %q nach Fehler pausiert (Retries erschöpft): %s", goal.Title, errMsg),
						Data: map[string]any{
							"goalId": goal.ID,
							"status": GoalPaused,
						},
					})
				} else if cfg.PauseOnFailure && cfg.Enabled {
					cfg.Enabled = false
					cfg.LastError = errMsg
					cfg.LastAction = fmt.Sprintf("Autopilot nach Fehler in Task %q pausiert", t.Title)
					_, _ = e.store.UpdateConfig(wsID, func(c *WorkspaceConfig) {
						c.Enabled, c.LastError, c.LastAction = false, cfg.LastError, cfg.LastAction
					})
				}
			}
		}
		e.NotifyWorkspace(wsID)
	}
}

// staleAutoMergeAfter bounds how long a task waits on a "pending" auto-merge (PR + merge each time out after 2 min).
const staleAutoMergeAfter = 15 * time.Minute

// autoMergeTaskOutcome maps a finished auto-merge run to the task status; wait is true while the
// merge is still pending. An empty status (runs from before the field existed) counts as merged.
func autoMergeTaskOutcome(run *pipeline.PipelineRun) (status tasks.Status, lastErr string, wait bool) {
	switch run.AutoMergeStatus {
	case "pending":
		return "", "", true
	case "failed", "skipped":
		lastErr = strings.TrimSpace(run.AutoMergeError)
		if lastErr == "" {
			lastErr = "Auto-Merge nicht durchgeführt (" + run.AutoMergeStatus + ")"
		}
		return tasks.StatusReview, lastErr, false
	}
	return tasks.StatusDone, "", false
}

func isChangesRequested(run *pipeline.PipelineRun) bool {
	if run == nil || run.Synthesis == nil {
		return false
	}
	// UNVERIFIED blocks the engine's auto-merge, so the task must stay in review like CHANGES_REQUESTED.
	return run.Synthesis.Verdict == "CHANGES_REQUESTED" ||
		run.Synthesis.Verdict == "FAILED" ||
		run.Synthesis.VerifierVerdict == "CHANGES_REQUESTED" ||
		run.Synthesis.VerifierVerdict == pipeline.VerifierVerdictUnverified
}

func extractRunError(run *pipeline.PipelineRun) string {
	if run == nil {
		return "pipeline failed"
	}
	if s := strings.TrimSpace(run.AbortReason); s != "" {
		return s
	}
	if s := strings.TrimSpace(run.BlockedReason); s != "" {
		return s
	}
	for _, id := range run.LayerOrder {
		le := run.Layers[id]
		if le == nil {
			continue
		}
		if s := strings.TrimSpace(le.LastError); s != "" {
			return fmt.Sprintf("%s: %s", id, s)
		}
	}
	return fmt.Sprintf("pipeline %s ended with status %s", run.ID, run.Status)
}

func (e *Engine) publishEvent(ev bus.Event) {
	if e.bus != nil {
		e.bus.Publish(ev)
	}
}

// --- Clean Facade Methods ---

// GetConfig returns the workspace Autopilot configuration.
func (e *Engine) GetConfig(wsID string) WorkspaceConfig {
	return e.store.GetConfig(wsID)
}

// SetConfig updates the workspace Autopilot configuration and wakes the loop if enabled.
func (e *Engine) SetConfig(wsID string, cfg WorkspaceConfig) (WorkspaceConfig, error) {
	return e.UpdateConfig(wsID, func(c *WorkspaceConfig) { *c = cfg })
}

// UpdateConfig atomically applies mutate to the workspace Autopilot configuration and wakes the loop if enabled.
func (e *Engine) UpdateConfig(wsID string, mutate func(*WorkspaceConfig)) (WorkspaceConfig, error) {
	saved, err := e.store.UpdateConfig(wsID, mutate)
	if err != nil {
		return WorkspaceConfig{}, err
	}
	if saved.Enabled {
		e.NotifyWorkspace(wsID)
	}
	return saved, nil
}

// ListGoalsWithProgress returns all goals for wsID enriched with live task progress.
func (e *Engine) ListGoalsWithProgress(wsID string) []Goal {
	goals := e.store.ListGoals(wsID)
	for i := range goals {
		goals[i].Progress = e.ComputeGoalProgress(wsID, goals[i].ID)
	}
	return goals
}

// GetGoalWithProgress returns a single goal enriched with live task progress.
func (e *Engine) GetGoalWithProgress(wsID, goalID string) (Goal, bool) {
	g, ok := e.store.GetGoal(wsID, goalID)
	if !ok {
		return Goal{}, false
	}
	g.Progress = e.ComputeGoalProgress(wsID, g.ID)
	return g, true
}

// CreateGoal creates a new goal in wsID and returns it with computed progress.
func (e *Engine) CreateGoal(wsID string, goal Goal) (Goal, error) {
	created, err := e.store.CreateGoal(wsID, goal)
	if err != nil {
		return Goal{}, err
	}
	created.Progress = e.ComputeGoalProgress(wsID, created.ID)
	if created.Status == GoalActive {
		e.NotifyWorkspace(wsID)
	}
	return created, nil
}

// UpdateGoal partially updates an existing goal and returns it with live progress.
func (e *Engine) UpdateGoal(wsID, goalID string, patch GoalPatch) (Goal, error) {
	updated, err := e.store.UpdateGoal(wsID, goalID, patch)
	if err != nil {
		return Goal{}, err
	}
	updated.Progress = e.ComputeGoalProgress(wsID, updated.ID)
	if updated.Status == GoalActive {
		e.NotifyWorkspace(wsID)
	}
	return updated, nil
}

// DeleteGoal removes a goal and optionally deletes all Kanban tasks belonging to that goal.
func (e *Engine) DeleteGoal(wsID, goalID string, deleteTasks bool) error {
	if err := e.store.DeleteGoal(wsID, goalID); err != nil {
		return err
	}
	if deleteTasks && e.taskStore != nil {
		if _, err := e.taskStore.DeleteByGoal(wsID, goalID); err != nil {
			return err
		}
	}
	return nil
}

// DecomposeGoalInstant deterministically decomposes goalID into dependency-ordered Kanban tasks.
func (e *Engine) DecomposeGoalInstant(wsID, goalID string) ([]tasks.Task, error) {
	if e.wsStore == nil || e.taskStore == nil {
		return nil, fmt.Errorf("%w: workspace or task store unavailable", ErrInvalidGoal)
	}
	ws, ok := e.wsStore.GetWorkspace(wsID)
	if !ok {
		return nil, fmt.Errorf("workspace %q not found", wsID)
	}
	goal, ok := e.store.GetGoal(wsID, goalID)
	if !ok {
		return nil, ErrNotFound
	}
	drafts := DecomposeInstant(ws, goal)
	return MaterializeTickets(e.taskStore, wsID, goalID, drafts)
}

// StartGoal transitions a goal to active, records StartedAt if unset, and wakes the workspace loop.
func (e *Engine) StartGoal(wsID, goalID string) (Goal, error) {
	g, ok := e.store.GetGoal(wsID, goalID)
	if !ok {
		return Goal{}, ErrNotFound
	}
	active := GoalActive
	patch := GoalPatch{
		Status: &active,
	}
	if g.StartedAt == nil {
		now := time.Now().UTC()
		patch.StartedAt = &now
	}
	updated, err := e.store.UpdateGoal(wsID, goalID, patch)
	if err != nil {
		return Goal{}, err
	}
	updated.Progress = e.ComputeGoalProgress(wsID, updated.ID)
	e.NotifyWorkspace(wsID)
	return updated, nil
}

// PauseGoal transitions a goal to paused so no new tasks are dispatched for it.
func (e *Engine) PauseGoal(wsID, goalID string) (Goal, error) {
	paused := GoalPaused
	updated, err := e.store.UpdateGoal(wsID, goalID, GoalPatch{
		Status: &paused,
	})
	if err != nil {
		return Goal{}, err
	}
	updated.Progress = e.ComputeGoalProgress(wsID, updated.ID)
	return updated, nil
}

// saveTickStatus persists only the tick's status fields: the tick read cfg before slow work, and
// writing all of it back would revert settings the user saved in the meantime.
func (e *Engine) saveTickStatus(wsID string, cfg WorkspaceConfig) {
	_, _ = e.store.UpdateConfig(wsID, func(c *WorkspaceConfig) {
		c.LastTickAt, c.LastAction, c.LastError = cfg.LastTickAt, cfg.LastAction, cfg.LastError
	})
}
