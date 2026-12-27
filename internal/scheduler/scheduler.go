package scheduler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

// Engine manages persistent scheduled automations, background execution, and event emission.
type Engine struct {
	mu           sync.RWMutex
	path         string
	bus          *bus.Bus
	exec         ExecutorFunc
	tasks        []Task
	running      map[string]bool
	cancelFuncs  map[string]runningCancel
	sem          chan struct{}
	activeWG     sync.WaitGroup
	started      bool
	stopDone     chan struct{}
	tickInterval time.Duration
	retryBackoff time.Duration
	nowFn        func() time.Time
}

// NewEngine loads or initializes the persistent scheduler engine backed by <dataDir>/schedules.json.
func NewEngine(dataDir string, eventBus *bus.Bus, exec ExecutorFunc) (*Engine, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalidTask)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create scheduler data dir: %w", err)
	}

	e := &Engine{
		path:         filepath.Join(dataDir, "schedules.json"),
		bus:          eventBus,
		exec:         exec,
		tasks:        []Task{},
		running:      make(map[string]bool),
		cancelFuncs:  make(map[string]runningCancel),
		sem:          make(chan struct{}, maxConcurrentTickTasks),
		tickInterval: DefaultTickInterval,
		retryBackoff: defaultRetryBackoff,
		nowFn:        func() time.Time { return time.Now().UTC() },
	}
	if err := e.load(); err != nil {
		return nil, err
	}
	return e, nil
}

// CancelRunning cancels an actively executing (or queued) scheduled task cleanly without
// stopping the scheduler daemon. Returns true if a matching running task was canceled.
func (e *Engine) CancelRunning(wsID, taskID string) bool {
	wsID = strings.TrimSpace(wsID)
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false
	}

	e.mu.Lock()
	entry, ok := e.cancelFuncs[taskID]
	if !ok || (wsID != "" && entry.wsID != wsID) {
		e.mu.Unlock()
		return false
	}
	delete(e.cancelFuncs, taskID)
	e.mu.Unlock()

	entry.cancel()
	return true
}

// SetExecutor attaches or replaces the task execution function in a thread-safe manner.
func (e *Engine) SetExecutor(exec ExecutorFunc) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exec = exec
}

// WaitIdle blocks until all asynchronously dispatched tick tasks have completed.
func (e *Engine) WaitIdle() {
	e.activeWG.Wait()
}

// Start launches the background scheduler loop checking due enabled tasks every 30 seconds.
// The loop stops cleanly when ctx is canceled. Calling Start while already running is a no-op.
func (e *Engine) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return
	}
	e.started = true
	interval := e.tickInterval
	if interval <= 0 {
		interval = DefaultTickInterval
	}
	done := make(chan struct{})
	e.stopDone = done
	e.mu.Unlock()

	go func() {
		defer func() {
			e.activeWG.Wait()
			e.mu.Lock()
			e.started = false
			e.mu.Unlock()
			close(done)
		}()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		var busCh <-chan bus.Event
		var unsub func()
		if e.bus != nil {
			busCh, unsub = e.bus.Subscribe("")
			defer unsub()
		}

		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				e.Tick(ctx, now.UTC())
			case ev, ok := <-busCh:
				if !ok {
					busCh = nil
					continue
				}
				e.handleBusEvent(ctx, ev)
			}
		}
	}()
}

// List returns all scheduled tasks for workspaceID (or all workspaces if workspaceID is empty).
// The returned slice is always non-nil.
func (e *Engine) List(workspaceID string) []Task {
	wsID := strings.TrimSpace(workspaceID)

	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]Task, 0, len(e.tasks))
	for _, t := range e.tasks {
		if wsID != "" && t.WorkspaceID != wsID {
			continue
		}
		out = append(out, cloneTask(t))
	}
	return out
}

// Get retrieves a single scheduled task by workspaceID and task ID.
func (e *Engine) Get(workspaceID, id string) (Task, bool) {
	wsID := strings.TrimSpace(workspaceID)
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, false
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	for _, t := range e.tasks {
		if t.ID == id && (wsID == "" || t.WorkspaceID == wsID) {
			return cloneTask(t), true
		}
	}
	return Task{}, false
}

// Create validates, normalizes, and persists a new scheduled automation task.
func (e *Engine) Create(workspaceID string, input Task) (Task, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return Task{}, fmt.Errorf("%w: workspaceId is required", ErrInvalidTask)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return Task{}, fmt.Errorf("%w: name is required", ErrInvalidTask)
	}
	kind := AutomationKind(strings.TrimSpace(string(input.Kind)))
	if !IsValidKind(kind) {
		return Task{}, fmt.Errorf("%w: unsupported automation kind %q", ErrInvalidTask, input.Kind)
	}

	cronExpr := strings.TrimSpace(input.CronExpr)
	if cronExpr != "" {
		if _, err := ParseCron(cronExpr); err != nil {
			return Task{}, fmt.Errorf("%w: invalid cronExpr: %v", ErrInvalidTask, err)
		}
	}

	interval := clampInterval(input.IntervalMinutes)
	timeoutMin := clampTimeoutMinutes(input.TimeoutMinutes)
	maxRetries := clampMaxRetries(input.MaxRetries)
	now := e.now()

	task := Task{
		ID:               newTaskID(),
		WorkspaceID:      wsID,
		Name:             name,
		Kind:             kind,
		IntervalMinutes:  interval,
		CronExpr:         cronExpr,
		TimeoutMinutes:   timeoutMin,
		MaxRetries:       maxRetries,
		Enabled:          input.Enabled,
		LayerID:          strings.TrimSpace(input.LayerID),
		Prompt:           strings.TrimSpace(input.Prompt),
		ScriptID:         strings.TrimSpace(input.ScriptID),
		Subagent:         strings.TrimSpace(input.Subagent),
		Provider:         strings.TrimSpace(input.Provider),
		Model:            strings.TrimSpace(input.Model),
		Effort:           strings.TrimSpace(input.Effort),
		TriggerEvent:     normalizeTriggerEvent(input.TriggerEvent),
		OnSuccessTaskID:  strings.TrimSpace(input.OnSuccessTaskID),
		OnFailureTaskID:  strings.TrimSpace(input.OnFailureTaskID),
		NotifyWebhookURL: strings.TrimSpace(input.NotifyWebhookURL),
		NotifyOn:         normalizeNotifyOn(input.NotifyOn),
		RunCount:         0,
		CreatedAt:        now,
	}
	if task.Enabled && task.TriggerEvent == "" {
		next, err := computeNextRun(task, now)
		if err != nil {
			return Task{}, fmt.Errorf("%w: %v", ErrInvalidTask, err)
		}
		task.NextRunAt = &next
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	nextTasks := make([]Task, len(e.tasks)+1)
	copy(nextTasks, e.tasks)
	nextTasks[len(e.tasks)] = task
	if err := e.saveTasksLocked(nextTasks); err != nil {
		return Task{}, err
	}
	e.tasks = nextTasks
	return cloneTask(task), nil
}

// Update applies partial updates from patch to an existing scheduled task and persists atomically.
func (e *Engine) Update(workspaceID, id string, patch TaskPatch) (Task, error) {
	wsID := strings.TrimSpace(workspaceID)
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, ErrNotFound
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	idx := e.findIndexLocked(wsID, id)
	if idx < 0 {
		return Task{}, ErrNotFound
	}

	updated := cloneTask(e.tasks[idx])
	now := e.now()
	wasEnabled := updated.Enabled
	scheduleChanged := false

	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return Task{}, fmt.Errorf("%w: name cannot be empty", ErrInvalidTask)
		}
		updated.Name = name
	}
	if patch.IntervalMinutes != nil {
		clamped := clampInterval(*patch.IntervalMinutes)
		if clamped != updated.IntervalMinutes {
			updated.IntervalMinutes = clamped
			scheduleChanged = true
		}
	}
	if patch.CronExpr != nil {
		cronExpr := strings.TrimSpace(*patch.CronExpr)
		if cronExpr != "" {
			if _, err := ParseCron(cronExpr); err != nil {
				return Task{}, fmt.Errorf("%w: invalid cronExpr: %v", ErrInvalidTask, err)
			}
		}
		if cronExpr != updated.CronExpr {
			updated.CronExpr = cronExpr
			scheduleChanged = true
		}
	}
	if patch.TimeoutMinutes != nil {
		updated.TimeoutMinutes = clampTimeoutMinutes(*patch.TimeoutMinutes)
	}
	if patch.MaxRetries != nil {
		updated.MaxRetries = clampMaxRetries(*patch.MaxRetries)
	}
	if patch.Enabled != nil {
		updated.Enabled = *patch.Enabled
	}
	if patch.LayerID != nil {
		updated.LayerID = strings.TrimSpace(*patch.LayerID)
	}
	if patch.Prompt != nil {
		updated.Prompt = strings.TrimSpace(*patch.Prompt)
	}
	if patch.ScriptID != nil {
		updated.ScriptID = strings.TrimSpace(*patch.ScriptID)
	}
	if patch.Subagent != nil {
		updated.Subagent = strings.TrimSpace(*patch.Subagent)
	}
	if patch.Provider != nil {
		updated.Provider = strings.TrimSpace(*patch.Provider)
	}
	if patch.Model != nil {
		updated.Model = strings.TrimSpace(*patch.Model)
	}
	if patch.Effort != nil {
		updated.Effort = strings.TrimSpace(*patch.Effort)
	}
	if patch.TriggerEvent != nil {
		norm := normalizeTriggerEvent(*patch.TriggerEvent)
		if norm != updated.TriggerEvent {
			updated.TriggerEvent = norm
			scheduleChanged = true
		}
	}
	if patch.OnSuccessTaskID != nil {
		updated.OnSuccessTaskID = strings.TrimSpace(*patch.OnSuccessTaskID)
	}
	if patch.OnFailureTaskID != nil {
		updated.OnFailureTaskID = strings.TrimSpace(*patch.OnFailureTaskID)
	}
	if patch.NotifyWebhookURL != nil {
		updated.NotifyWebhookURL = strings.TrimSpace(*patch.NotifyWebhookURL)
	}
	if patch.NotifyOn != nil {
		updated.NotifyOn = normalizeNotifyOn(*patch.NotifyOn)
	}

	if !updated.Enabled || updated.TriggerEvent != "" {
		updated.NextRunAt = nil
	} else if !wasEnabled || scheduleChanged || updated.NextRunAt == nil {
		next, err := computeNextRun(updated, now)
		if err != nil {
			return Task{}, fmt.Errorf("%w: %v", ErrInvalidTask, err)
		}
		updated.NextRunAt = &next
	}

	nextTasks := make([]Task, len(e.tasks))
	copy(nextTasks, e.tasks)
	nextTasks[idx] = updated
	if err := e.saveTasksLocked(nextTasks); err != nil {
		return Task{}, err
	}
	e.tasks = nextTasks
	return cloneTask(updated), nil
}

// Delete removes a scheduled task and persists the updated schedule list atomically.
func (e *Engine) Delete(workspaceID, id string) error {
	wsID := strings.TrimSpace(workspaceID)
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrNotFound
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	idx := e.findIndexLocked(wsID, id)
	if idx < 0 {
		return ErrNotFound
	}

	nextTasks := make([]Task, 0, len(e.tasks)-1)
	nextTasks = append(nextTasks, e.tasks[:idx]...)
	nextTasks = append(nextTasks, e.tasks[idx+1:]...)
	if err := e.saveTasksLocked(nextTasks); err != nil {
		return err
	}
	e.tasks = nextTasks
	return nil
}

// RunNow executes a scheduled task synchronously, updates execution metadata & history (capped at 15),
// persists atomically, and publishes a bus event.
func (e *Engine) RunNow(ctx context.Context, workspaceID, id string) (Task, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	wsID := strings.TrimSpace(workspaceID)
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, ErrNotFound
	}

	e.mu.Lock()
	idx := e.findIndexLocked(wsID, id)
	if idx < 0 {
		e.mu.Unlock()
		return Task{}, ErrNotFound
	}
	if e.running[e.tasks[idx].ID] {
		snap := cloneTask(e.tasks[idx])
		e.mu.Unlock()
		return snap, ErrAlreadyRunning
	}
	execFn := e.exec
	if execFn == nil {
		snap := cloneTask(e.tasks[idx])
		e.mu.Unlock()
		return snap, ErrNoExecutor
	}

	taskID := e.tasks[idx].ID
	taskWSID := e.tasks[idx].WorkspaceID
	taskCtx, taskCancel := context.WithCancel(ctx)
	e.running[taskID] = true
	e.cancelFuncs[taskID] = runningCancel{wsID: taskWSID, cancel: taskCancel}
	e.tasks[idx].LastStatus = StatusRunning
	taskSnap := cloneTask(e.tasks[idx])
	e.mu.Unlock()

	return e.executeReservedTask(taskCtx, taskCancel, taskSnap, execFn, time.Time{})
}

// Tick checks all enabled tasks whose NextRunAt is due at or before now, reserves their per-task
// e.running[taskID] guard atomically, and dispatches them asynchronously without blocking the ticker
// loop. Returns the number of due tasks dispatched.
func (e *Engine) Tick(ctx context.Context, now time.Time) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return 0
	}
	if now.IsZero() {
		now = e.now()
	} else {
		now = now.UTC()
	}

	type dispatchedTask struct {
		task       Task
		prevStatus string
		ctx        context.Context
		cancel     context.CancelFunc
	}

	e.mu.Lock()
	execFn := e.exec
	if execFn == nil {
		e.mu.Unlock()
		return 0
	}

	dispatched := make([]dispatchedTask, 0)
	for i := range e.tasks {
		t := &e.tasks[i]
		if !t.Enabled || t.NextRunAt == nil || t.NextRunAt.After(now) {
			continue
		}
		if e.running[t.ID] {
			continue
		}
		taskCtx, taskCancel := context.WithCancel(ctx)
		prevStatus := t.LastStatus
		e.running[t.ID] = true
		e.cancelFuncs[t.ID] = runningCancel{wsID: t.WorkspaceID, cancel: taskCancel}
		t.LastStatus = StatusRunning
		dispatched = append(dispatched, dispatchedTask{
			task:       cloneTask(*t),
			prevStatus: prevStatus,
			ctx:        taskCtx,
			cancel:     taskCancel,
		})
	}
	e.mu.Unlock()

	if len(dispatched) == 0 {
		return 0
	}

	for _, item := range dispatched {
		e.activeWG.Add(1)
		go func(d dispatchedTask) {
			defer e.activeWG.Done()
			select {
			case e.sem <- struct{}{}:
				defer func() { <-e.sem }()
			case <-d.ctx.Done():
				d.cancel()
				e.mu.Lock()
				delete(e.running, d.task.ID)
				delete(e.cancelFuncs, d.task.ID)
				if curIdx := e.findIndexLocked(d.task.WorkspaceID, d.task.ID); curIdx >= 0 && e.tasks[curIdx].LastStatus == StatusRunning {
					e.tasks[curIdx].LastStatus = d.prevStatus
				}
				e.mu.Unlock()
				return
			}

			_, _ = e.executeReservedTask(d.ctx, d.cancel, d.task, execFn, now)
		}(item)
	}

	return len(dispatched)
}

func (e *Engine) executeReservedTask(taskCtx context.Context, taskCancel context.CancelFunc, taskSnap Task, execFn ExecutorFunc, refNow time.Time) (Task, error) {
	taskID := taskSnap.ID
	wsID := taskSnap.WorkspaceID

	defer func() {
		if taskCancel != nil {
			taskCancel()
		}
		e.mu.Lock()
		delete(e.running, taskID)
		delete(e.cancelFuncs, taskID)
		e.mu.Unlock()
	}()

	timeout := time.Duration(clampTimeoutMinutes(taskSnap.TimeoutMinutes)) * time.Minute
	runCtx, cancel := context.WithTimeout(taskCtx, timeout)
	defer cancel()

	maxRetries := clampMaxRetries(taskSnap.MaxRetries)
	e.mu.RLock()
	backoff := e.retryBackoff
	e.mu.RUnlock()

	start := e.now()
	var summary string
	var execErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			if runCtx.Err() != nil {
				execErr = runCtx.Err()
				break
			}
			if backoff > 0 {
				timer := time.NewTimer(backoff)
				select {
				case <-timer.C:
				case <-runCtx.Done():
					timer.Stop()
					execErr = runCtx.Err()
				}
				if runCtx.Err() != nil {
					break
				}
			}
		}
		summary, execErr = execFn(runCtx, taskSnap)
		if execErr == nil {
			break
		}
		if runCtx.Err() != nil || errors.Is(execErr, context.Canceled) || errors.Is(execErr, context.DeadlineExceeded) {
			break
		}
	}
	finished := e.now()
	durSec := roundSec(finished.Sub(start))
	if durSec < 0 {
		durSec = 0
	}

	effectiveTime := finished
	if !refNow.IsZero() && refNow.After(effectiveTime) {
		effectiveTime = refNow.UTC()
	}

	summary = strings.TrimSpace(summary)
	if execErr != nil && summary == "" {
		summary = execErr.Error()
	}
	if execErr == nil && summary == "" {
		summary = "Abgeschlossen"
	}

	entry := RunLog{
		Timestamp:   effectiveTime,
		OK:          execErr == nil,
		Summary:     summary,
		DurationSec: durSec,
	}

	var updated Task
	var saveErr error

	e.mu.Lock()
	curIdx := e.findIndexLocked(wsID, taskID)
	if curIdx >= 0 {
		t := cloneTask(e.tasks[curIdx])
		lastRun := effectiveTime
		t.LastRunAt = &lastRun
		if t.Enabled && t.TriggerEvent == "" {
			if nextRun, err := computeNextRun(t, effectiveTime); err == nil {
				t.NextRunAt = &nextRun
			} else {
				fallback := effectiveTime.Add(time.Duration(clampInterval(t.IntervalMinutes)) * time.Minute)
				t.NextRunAt = &fallback
			}
		} else {
			t.NextRunAt = nil
		}
		if execErr == nil {
			t.LastStatus = StatusOK
		} else {
			t.LastStatus = StatusError
		}
		t.LastSummary = summary
		t.RunCount++
		t.History = append(t.History, entry)
		if len(t.History) > MaxHistoryEntries {
			t.History = append([]RunLog(nil), t.History[len(t.History)-MaxHistoryEntries:]...)
		}

		e.tasks[curIdx] = t
		saveErr = e.saveTasksLocked(e.tasks)
		updated = cloneTask(t)
	} else {
		// Task was deleted while running; synthesize the completed snapshot without re-inserting.
		updated = taskSnap
		lastRun := effectiveTime
		updated.LastRunAt = &lastRun
		updated.NextRunAt = nil
		if execErr == nil {
			updated.LastStatus = StatusOK
		} else {
			updated.LastStatus = StatusError
		}
		updated.LastSummary = summary
		updated.RunCount++
		updated.History = append(updated.History, entry)
		if len(updated.History) > MaxHistoryEntries {
			updated.History = append([]RunLog(nil), updated.History[len(updated.History)-MaxHistoryEntries:]...)
		}
	}
	e.mu.Unlock()

	if e.bus != nil {
		if execErr == nil {
			e.bus.Publish(bus.Event{
				WorkspaceID: updated.WorkspaceID,
				Provider:    "zenit-ops",
				AgentName:   "scheduler",
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Automation %q (%s) abgeschlossen: %s", updated.Name, updated.Kind, summary),
				Data: map[string]any{
					"taskId":      updated.ID,
					"taskName":    updated.Name,
					"kind":        updated.Kind,
					"ok":          true,
					"durationSec": durSec,
					"runCount":    updated.RunCount,
				},
			})
		} else {
			e.bus.Publish(bus.Event{
				WorkspaceID: updated.WorkspaceID,
				Provider:    "zenit-ops",
				AgentName:   "scheduler",
				Type:        bus.EventError,
				Message:     fmt.Sprintf("Automation %q (%s) fehlgeschlagen: %s", updated.Name, updated.Kind, summary),
				Data: map[string]any{
					"taskId":      updated.ID,
					"taskName":    updated.Name,
					"kind":        updated.Kind,
					"ok":          false,
					"durationSec": durSec,
					"runCount":    updated.RunCount,
					"error":       execErr.Error(),
				},
			})
		}
	}

	// Fire optional per-task completion webhook notification (Discord/Slack/n8n compatible).
	if strings.TrimSpace(updated.NotifyWebhookURL) != "" && shouldNotify(updated.NotifyOn, execErr == nil) {
		e.fireCompletionNotify(updated, execErr == nil, summary, durSec)
	}

	// Trigger optional n8n-style downstream workflow node (OnSuccessTaskID / OnFailureTaskID).
	nextTaskID := ""
	if execErr == nil {
		nextTaskID = strings.TrimSpace(updated.OnSuccessTaskID)
	} else {
		nextTaskID = strings.TrimSpace(updated.OnFailureTaskID)
	}
	if nextTaskID != "" && nextTaskID != updated.ID {
		cs := chainStateFromContext(taskCtx)
		if cs.depth < maxChainDepth && !cs.visited[nextTaskID] {
			nextVisited := make(map[string]bool, len(cs.visited)+2)
			for k, v := range cs.visited {
				nextVisited[k] = v
			}
			nextVisited[updated.ID] = true
			nextVisited[nextTaskID] = true
			e.dispatchChainedTask(updated.WorkspaceID, nextTaskID, chainState{
				depth:   cs.depth + 1,
				visited: nextVisited,
			})
		}
	}

	if execErr != nil {
		return updated, execErr
	}
	if saveErr != nil {
		return updated, saveErr
	}
	return updated, nil
}
